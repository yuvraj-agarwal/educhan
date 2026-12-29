package app

import (
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// cooldownSweepThreshold is the number of tracked keys after which recording a
// new one sweeps expired entries first, keeping the map bounded under a burst
// between two periodic sweeps. Past it, record sweeps again only once the map
// has doubled since the last sweep (cooldownLimiter.sweepAt).
const cooldownSweepThreshold = 4096

// cooldownSweepInterval is how often a cooldownSweep drops every entry whose
// cooldown has passed. The keys are client addresses, and so are those of the
// refusal budget, the captcha meter and the request limit. For the first two a
// cooldown here is their one-minute window, and for the request limit it is the
// time an address takes to make up for what it asked, two minutes at most
// (requestMemory). So this is the bound on how long the server remembers an
// address while the process has CPU: it is held in memory no longer than the
// longest cooldown that applies to it plus one minute, counted from its last
// request (in the refusal budget, from the first refusal in its window), however
// quiet the server is. A host that gives the process CPU only while it answers a
// request, which is Cloud Run's default, holds the timer back while the instance
// is idle; there the sweep runs before the instance answers its next request, so
// an idle instance keeps expired entries until then or until it is shut down.
// The address is never written anywhere else.
const cooldownSweepInterval = time.Minute

// cooldownLimiter enforces a minimum interval between two actions from the same
// key. It is the flood control every imageboard needs: cheap, per-process, and
// good enough to stop a single client from spamming a board.
//
// Its keys carry client addresses, so it keeps an entry only while the entry
// can still refuse something: a cooldownSweep drops it within
// cooldownSweepInterval of its cooldown running out.
//
// A distributed deployment would move this to shared storage; the interface is
// kept small so that swap is contained.
type cooldownLimiter struct {
	interval time.Duration
	now      func() time.Time

	mu   sync.Mutex
	seen map[string]time.Time
	// sweepAt is twice what the last sweep left, and 0 until there has been
	// one: record sweeps once the map holds that many keys, or
	// cooldownSweepThreshold if that is more. A map of live cooldowns, which a
	// sweep cannot shrink, is then swept once each time it doubles rather than
	// on every record, so a record costs a few map operations on average,
	// inside admission as anywhere.
	sweepAt int
}

func newCooldownLimiter(interval time.Duration) *cooldownLimiter {
	return &cooldownLimiter{
		interval: interval,
		now:      time.Now,
		seen:     map[string]time.Time{},
	}
}

// cooldown pairs a limiter with the key an action is counted against.
type cooldown struct {
	limiter *cooldownLimiter
	key     string
}

// admission is held by every allowAll from its check to its start, so no
// cooldown starts anywhere between the two.
var admission sync.Mutex

// allowAll reports whether an action is permitted, applying several cooldowns
// as one decision, and starts them all when it is. When it is not, the caller
// is told how long to wait: the longest of the outstanding waits.
//
// A cooldown starts on every limiter only once all of them allow the action. A
// request one cooldown refuses must not consume another, or a reply carrying an
// image would be charged for both and the two limits would compound into a wait
// neither of them describes. Nothing is recorded for a refused action either, so
// a rejected caller cannot extend its own cooldown by retrying.
//
// The check and the start are one step: allowAll holds admission across both,
// so of simultaneous requests for one key at most one is admitted, and a
// request is refused only by a cooldown an admitted action started. It can be
// none: requests that share one key may each need another that an admitted
// request took first (two image threads to one board, refused by the upload
// cooldown an image reply elsewhere started). Holding one lock for every
// admission, rather than each limiter's own lock in turn, needs no order
// between limiters that are not always applied together. An admission is a few
// map operations, and a sweep of a limiter when record finds its map at the
// larger of sweepAt, twice what its last sweep left, and
// cooldownSweepThreshold, so requests barely wait for it.
//
// A handler that spends a captcha answer checks first with longestWait, which
// starts nothing, so a request it finds has to wait keeps its answer, and calls
// allowAll only once the answer is spent, so a request refused for its answer
// starts no cooldown.
func allowAll(cooldowns ...cooldown) (retryAfter time.Duration, ok bool) {
	admission.Lock()
	defer admission.Unlock()

	if wait := longestWait(cooldowns...); wait > 0 {
		return wait, false
	}
	for _, c := range cooldowns {
		c.limiter.record(c.key)
	}
	return 0, true
}

// longestWait is the longest of the waits the cooldowns still impose, recording
// nothing: what allowAll would refuse with, for a caller that wants to know
// before it does anything else with a request.
func longestWait(cooldowns ...cooldown) time.Duration {
	var longest time.Duration
	for _, c := range cooldowns {
		if wait := c.limiter.peek(c.key); wait > longest {
			longest = wait
		}
	}
	return longest
}

// peek reports how long key must wait, recording nothing.
func (l *cooldownLimiter) peek(key string) time.Duration {
	if l == nil || l.interval <= 0 {
		return 0
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	last, tracked := l.seen[key]
	if !tracked {
		return 0
	}
	return max(l.interval-l.now().Sub(last), 0)
}

// record starts key's cooldown. allowAll calls it, under admission, once
// nothing refuses the action.
func (l *cooldownLimiter) record(key string) {
	if l == nil || l.interval <= 0 {
		return
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	if len(l.seen) >= max(l.sweepAt, cooldownSweepThreshold) {
		l.sweep(now)
	}
	l.seen[key] = now
}

// sweep drops entries whose cooldown has elapsed, and notes twice what it left
// (sweepAt), which record weighs against cooldownSweepThreshold to tell when to
// sweep next. Callers must hold the mutex.
func (l *cooldownLimiter) sweep(now time.Time) {
	for key, last := range l.seen {
		if now.Sub(last) >= l.interval {
			delete(l.seen, key)
		}
	}
	l.sweepAt = 2 * len(l.seen)
}

// sweepExpired drops every entry whose cooldown has elapsed by the limiter's
// clock.
func (l *cooldownLimiter) sweepExpired() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep(l.now())
}

// refusalWindow is the period a refusalBudget counts refusals over.
const refusalWindow = time.Minute

// refusalBudget counts, per client, the posts the content rules sent back, and
// stops checking that client's posts once it has had limit of them in one
// window. A refused post costs no cooldown, so that a poster told to take a
// phone number out can post again at once; without a budget it would also cost
// the client nothing, and the rules are the most expensive thing a post does
// before it is stored. A person correcting a post is refused once or twice; a
// script is refused as often as it can send.
//
// The window is fixed rather than sliding: it starts at a client's first
// refusal and the count starts again once it has passed. That allows twice the
// limit across a window's edge, which is still a bound, and keeps one time and
// one count per client. Its keys are client addresses, swept with the
// cooldowns once their window has passed.
type refusalBudget struct {
	limit  int
	window time.Duration
	now    func() time.Time

	mu   sync.Mutex
	seen map[string]refusalCount
	// sweepAt is twice what the last sweep left, as in cooldownLimiter: a map
	// of windows still running, which a sweep cannot shrink, is swept once each
	// time it doubles rather than for every new client.
	sweepAt int
}

type refusalCount struct {
	since time.Time
	n     int
}

// newRefusalBudget allows limit refusals per client per window; a limit of
// zero or less turns the budget off.
func newRefusalBudget(limit int, window time.Duration) *refusalBudget {
	return &refusalBudget{limit: limit, window: window, now: time.Now, seen: map[string]refusalCount{}}
}

// peek reports how long key must wait before its posts are checked again,
// recording nothing.
func (b *refusalBudget) peek(key string) time.Duration {
	if b == nil || b.limit <= 0 {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	c, tracked := b.seen[key]
	if !tracked || c.n < b.limit {
		return 0
	}
	return max(b.window-b.now().Sub(c.since), 0)
}

// record counts one refusal against key.
func (b *refusalBudget) record(key string) {
	if b == nil || b.limit <= 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	c, tracked := b.seen[key]
	if !tracked || now.Sub(c.since) >= b.window {
		if !tracked && len(b.seen) >= max(b.sweepAt, cooldownSweepThreshold) {
			b.sweep(now)
		}
		b.seen[key] = refusalCount{since: now, n: 1}
		return
	}
	c.n++
	b.seen[key] = c
}

// sweep drops entries whose window has passed, and notes twice what it left
// (sweepAt). Callers must hold the mutex.
func (b *refusalBudget) sweep(now time.Time) {
	for key, c := range b.seen {
		if now.Sub(c.since) >= b.window {
			delete(b.seen, key)
		}
	}
	b.sweepAt = 2 * len(b.seen)
}

// sweepExpired drops every entry whose window has passed by the budget's
// clock.
func (b *refusalBudget) sweepExpired() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sweep(b.now())
}

// cooldownSweep drops the expired entries of a set of limiters once each
// period. Two things run it. A goroutine of its own does, on a timer, so a
// quiet server forgets without a request arriving to prompt it. And every
// request first checks whether a sweep is overdue and runs it if so, because a
// host that gives the process CPU only while it answers a request — Cloud
// Run's default — holds the timer back while the instance is idle, and the
// next request is the first moment the process is sure to run again.
type cooldownSweep struct {
	every    time.Duration
	limiters []expiring
	// last is when the most recent sweep began, in Unix nanoseconds.
	last atomic.Int64
}

// expiring is anything a cooldownSweep keeps short-lived: the cooldown
// limiters, the refusal budget, the request limit, the captcha's challenge
// meter, and the mutual reveal's meter of steps.
type expiring interface {
	sweepExpired()
}

func newCooldownSweep(every time.Duration, limiters ...expiring) *cooldownSweep {
	s := &cooldownSweep{every: every, limiters: limiters}
	s.last.Store(time.Now().UnixNano())
	return s
}

// run sweeps every limiter, noting when it began.
func (s *cooldownSweep) run(at time.Time) {
	s.last.Store(at.UnixNano())
	for _, l := range s.limiters {
		l.sweepExpired()
	}
}

// runIfDue sweeps every limiter if a whole period has passed by now since the
// last sweep began, which with the timer running happens only when it has been
// held back. Of several requests that find a sweep due at once, one runs it.
func (s *cooldownSweep) runIfDue(now time.Time) {
	if s == nil {
		return
	}
	last := s.last.Load()
	if now.UnixNano()-last < int64(s.every) || !s.last.CompareAndSwap(last, now.UnixNano()) {
		return
	}
	for _, l := range s.limiters {
		l.sweepExpired()
	}
}

// beforeEachRequest runs an overdue sweep before the request is handled.
func (s *cooldownSweep) beforeEachRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.runIfDue(time.Now())
		next.ServeHTTP(w, r)
	})
}

// start runs the sweep once each period on a goroutine of its own, until stop
// is called. stop returns once that goroutine has finished, and calling it
// again does nothing, so an App closed twice, or a test that stops it early,
// leaves nothing running.
func (s *cooldownSweep) start() (stop func()) {
	ticker := time.NewTicker(s.every)
	quit := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				s.run(time.Now())
			case <-quit:
				return
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() { close(quit) })
		<-finished
	}
}
