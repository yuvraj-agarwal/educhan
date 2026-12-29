package app

import (
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// requestWindow is the period EDUCHAN_REQUEST_LIMIT counts requests over.
	requestWindow = time.Minute
	// fileRequests is how many requests for anything but the API count as one
	// (requestLimiter). Opening the site takes more of them than of requests to
	// the API, and they cost far less.
	fileRequests = 10
	// requestBytes is how much an answer may send before it counts as more
	// than one request. A full board is under half of it, and the largest
	// script on the page, as browsers get it, just under all of it.
	requestBytes = 128 << 10
	// requestMemory is the longest an address owes for what it asked, and so
	// is held for, however much it was sent.
	requestMemory = 2 * time.Minute
	// requestAddresses is the most addresses held at once, about 15 MB.
	requestAddresses = 100_000
)

// requestLimiter bounds how much one client address can ask of this server, so
// that a flood of page loads from one address takes neither the processor and
// the database from every other reader nor much of what is paid for the data
// the server sends. The cooldowns and budgets in ratelimit.go count what a
// client writes; this counts every request, before anything else is done with
// it.
//
// An address has an allowance of a minute's requests. It may use all of it at
// one moment, as a class opening the site together behind one campus address
// does, and it comes back evenly, so an address that has used it up is served
// as fast as it comes back. A request to the API takes one share of it. One for
// anything else takes a tenth of a share (fileRequests): the site's files come
// from memory, and mostly the browser has them and is sent none. An answer
// larger than requestBytes takes one share for each requestBytes, in
// proportion, once it has been sent. A refused request takes nothing.
//
// It holds one time for each address, the moment the address will have made up
// for everything it asked. Its keys are client addresses, so it keeps one only
// until then: a cooldownSweep drops it within cooldownSweepInterval.
type requestLimiter struct {
	// share is what one request takes of the window, and 0 with the limit off.
	share time.Duration
	// most is the most addresses held at once.
	most int
	now  func() time.Time
	log  *slog.Logger

	mu    sync.Mutex
	until map[string]time.Time
	// refused counts the requests refused since the last sweep.
	refused int
}

// newRequestLimiter allows perMinute requests a minute from each client
// address; zero or less turns the limit off.
func newRequestLimiter(perMinute int, log *slog.Logger) *requestLimiter {
	l := &requestLimiter{most: requestAddresses, now: time.Now, log: log, until: map[string]time.Time{}}
	if perMinute > 0 {
		l.share = requestWindow / time.Duration(perMinute)
	}
	return l
}

// take takes price out of key's allowance, or reports how long it must wait
// for that much to have come back.
func (l *requestLimiter) take(key string, price time.Duration) (retryAfter time.Duration, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	until := l.owed(key, now).Add(price)
	if wait := until.Sub(now) - requestWindow; wait > 0 {
		l.refused++
		return wait, false
	}
	l.hold(key, until)
	return 0, true
}

// add takes extra out of key's allowance, whether or not that much is left,
// for an answer that turned out to be worth more than its request.
func (l *requestLimiter) add(key string, extra time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	until := l.owed(key, now).Add(extra)
	if last := now.Add(requestMemory); until.After(last) {
		until = last
	}
	l.hold(key, until)
}

// owed is when key will have made up for what it has asked, which is now for
// one that already has. Callers must hold the mutex.
func (l *requestLimiter) owed(key string, now time.Time) time.Time {
	if until := l.until[key]; until.After(now) {
		return until
	}
	return now
}

// hold notes when key will have made up for what it has asked. With most
// addresses held already, a new one takes the place of another, whichever comes
// first: only a flood from that many addresses within a minute or two gets
// there, and a limit for each address could not stop it anyway. Callers must
// hold the mutex.
func (l *requestLimiter) hold(key string, until time.Time) {
	if _, held := l.until[key]; !held && len(l.until) >= l.most {
		for other := range l.until {
			delete(l.until, other)
			break
		}
	}
	l.until[key] = until
}

// sweepExpired drops every address that has made up for what it asked, and logs
// how many requests were refused since the last sweep: one line however many
// they were, so a flood does not fill the log, and with no address in it.
func (l *requestLimiter) sweepExpired() {
	l.mu.Lock()
	now := l.now()
	for key, until := range l.until {
		if !until.After(now) {
			delete(l.until, key)
		}
	}
	refused := l.refused
	l.refused = 0
	l.mu.Unlock()

	if refused > 0 {
		l.log.Warn("requests refused", "count", refused)
	}
}

// tooManyRequests is what a refused request is told.
const tooManyRequests = "Too many requests are coming from your network. Wait a few seconds, then try again."

// limitRequests refuses what a client address asks past its allowance (l), with
// a 429 and before anything else is done with the request: it reaches no
// handler, so it costs no query, and nothing below this logs a line for it.
func limitRequests(l *requestLimiter, trustedHops int) middleware {
	return func(next http.Handler) http.Handler {
		if l == nil || l.share <= 0 {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			api := strings.HasPrefix(r.URL.Path, "/api/")
			price := l.share
			if !api {
				price /= fileRequests
			}
			key := clientIP(r, trustedHops)
			if wait, ok := l.take(key, price); !ok {
				w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
				if api {
					writeError(w, http.StatusTooManyRequests, tooManyRequests)
					return
				}
				w.Header().Set("Cache-Control", "no-store")
				http.Error(w, tooManyRequests, http.StatusTooManyRequests)
				return
			}
			sent := &byteCounter{ResponseWriter: w}
			next.ServeHTTP(sent, r)
			if worth := time.Duration(float64(l.share) * float64(sent.n) / requestBytes); worth > price {
				l.add(key, worth-price)
			}
		})
	}
}

// byteCounter counts the bytes of an answer's body.
type byteCounter struct {
	http.ResponseWriter
	n int64
}

func (c *byteCounter) Write(b []byte) (int, error) {
	n, err := c.ResponseWriter.Write(b)
	c.n += int64(n)
	return n, err
}

// Unwrap gives an http.ResponseController the connection behind the count.
func (c *byteCounter) Unwrap() http.ResponseWriter { return c.ResponseWriter }
