package app

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// limitedSite is a request limit with a clock of its own and a stub behind it,
// which answers any path with as many bytes as its query asks for (?bytes=N).
type limitedSite struct {
	t       *testing.T
	limiter *requestLimiter
	handler http.Handler
	now     time.Time
	logs    syncBuffer
}

func newLimitedSite(t *testing.T, perMinute int) *limitedSite {
	s := &limitedSite{t: t, now: time.Now()}
	s.limiter = newRequestLimiter(perMinute, slog.New(slog.NewJSONHandler(&s.logs, nil)))
	s.limiter.now = func() time.Time { return s.now }
	s.serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
		_, _ = w.Write(make([]byte, n))
	}))
	return s
}

// serve puts next behind the limit.
func (s *limitedSite) serve(next http.Handler) {
	s.handler = limitRequests(s.limiter, 1)(next)
}

// ask sends one request from address, as the proxy in front would forward it.
func (s *limitedSite) ask(address, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("X-Forwarded-For", address)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	return rec
}

// served asks for path from address until it is refused, at one moment, and
// says how many requests were answered.
func (s *limitedSite) served(address, path string) int {
	s.t.Helper()
	for n := 0; n < 100_000; n++ {
		if s.ask(address, path).Code == http.StatusTooManyRequests {
			return n
		}
	}
	s.t.Fatalf("%s from %s is never refused", path, address)
	return 0
}

// held lists the addresses the limit holds in memory.
func (s *limitedSite) held() []string {
	return requestKeys(s.limiter)
}

func requestKeys(l *requestLimiter) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var keys []string
	for key := range l.until {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func setRequestClock(l *requestLimiter, now func() time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = now
}

// An address can ask for a minute's worth at one moment, as a class opening the
// site together does, and is refused what it asks past that. Another address
// has an allowance of its own.
func TestAnAddressCanAskForAMinutesWorthAtOnce(t *testing.T) {
	s := newLimitedSite(t, 60)
	for _, address := range []string{"198.51.100.7", "198.51.100.8"} {
		if got := s.served(address, "/api/boards"); got != 60 {
			t.Errorf("%s was served %d requests at one moment, want 60, a minute's worth", address, got)
		}
	}
}

// The allowance comes back evenly rather than all together, so an address that
// has used it up waits for one request's share of the minute and not for the
// rest of it.
func TestTheRequestAllowanceComesBackEvenly(t *testing.T) {
	s := newLimitedSite(t, 60)
	s.served("198.51.100.7", "/api/boards")

	s.now = s.now.Add(time.Second - time.Millisecond)
	if got := s.served("198.51.100.7", "/api/boards"); got != 0 {
		t.Errorf("just before a second has passed %d requests are served, want none", got)
	}
	s.now = s.now.Add(time.Millisecond)
	if got := s.served("198.51.100.7", "/api/boards"); got != 1 {
		t.Errorf("after a second %d requests are served, want 1", got)
	}
	s.now = s.now.Add(10 * time.Second)
	if got := s.served("198.51.100.7", "/api/boards"); got != 10 {
		t.Errorf("after ten more seconds %d requests are served, want 10", got)
	}
	// However long it stays away, it can ask for one minute's worth at once.
	s.now = s.now.Add(time.Hour)
	if got := s.served("198.51.100.7", "/api/boards"); got != 60 {
		t.Errorf("after an hour away %d requests are served, want 60", got)
	}
}

// A refused request takes nothing from the allowance, so an address that keeps
// asking is served as soon as one that waits.
func TestARefusedRequestTakesNothing(t *testing.T) {
	s := newLimitedSite(t, 60)
	s.served("198.51.100.7", "/api/boards")
	for i := 0; i < 1000; i++ {
		s.ask("198.51.100.7", "/api/boards")
	}
	s.now = s.now.Add(time.Second)
	if got := s.served("198.51.100.7", "/api/boards"); got != 1 {
		t.Errorf("a second after 1000 refusals %d requests are served, want 1", got)
	}
}

// Opening the site takes more files than requests to the API, and a file comes
// from memory or is not sent at all (304), so whatever is not the API counts as
// a tenth of a request.
func TestAFileCountsAsATenthOfARequest(t *testing.T) {
	for _, path := range []string{"/", "/app.js", "/math/thread/12", "/media/thumb/a.png", "/healthz"} {
		s := newLimitedSite(t, 60)
		if got := s.served("198.51.100.7", path); got != 600 {
			t.Errorf("%s is served %d times at one moment, want 600, ten for each request", path, got)
		}
	}
	// The two come out of one allowance.
	s := newLimitedSite(t, 60)
	for i := 0; i < 300; i++ {
		s.ask("198.51.100.7", "/app.js")
	}
	if got := s.served("198.51.100.7", "/api/boards"); got != 30 {
		t.Errorf("after 300 files %d requests to the API are served, want 30", got)
	}
}

// What an answer sends counts too, once it is sent: the server is billed for
// it, and one address asking for the largest answers over and over would
// otherwise draw many times what the same number of pages does.
func TestALargeAnswerCountsAsMoreThanOneRequest(t *testing.T) {
	for _, tc := range []struct {
		path string
		want int
	}{
		// Up to requestBytes, an answer costs what its request did.
		{"/api/boards?bytes=" + strconv.Itoa(requestBytes), 60},
		{"/app.js?bytes=" + strconv.Itoa(requestBytes/10), 600},
		// Past that, one more for each requestBytes, in proportion. The last
		// of them needs only its own share left, and runs over.
		{"/api/boards?bytes=" + strconv.Itoa(requestBytes*5/2), 24},
		{"/app.js?bytes=" + strconv.Itoa(requestBytes*5/2), 24},
	} {
		s := newLimitedSite(t, 60)
		if got := s.served("198.51.100.7", tc.path); got != tc.want {
			t.Errorf("%s is served %d times at one moment, want %d", tc.path, got, tc.want)
		}
	}
}

// An address is held in memory for what it still owes, so what it can owe has a
// bound: two minutes, however much it was sent.
func TestWhatAnAddressOwesHasABound(t *testing.T) {
	s := newLimitedSite(t, 60)
	s.ask("198.51.100.7", "/api/boards?bytes="+strconv.Itoa(1000*requestBytes))
	if got := s.served("198.51.100.7", "/api/boards"); got != 0 {
		t.Errorf("%d requests are served right after an answer worth 1000, want none", got)
	}
	s.now = s.now.Add(2*time.Minute - time.Nanosecond)
	s.limiter.sweepExpired()
	if got := s.held(); len(got) != 1 {
		t.Errorf("just before two minutes the limit holds %v, want the address", got)
	}
	s.now = s.now.Add(time.Nanosecond)
	s.limiter.sweepExpired()
	if got := s.held(); len(got) != 0 {
		t.Errorf("two minutes on the limit still holds %v", got)
	}
}

// The sweep forgets an address as soon as it has made up for what it asked,
// and keeps one that has not.
func TestTheRequestLimitForgetsAnAddressItCannotRefuse(t *testing.T) {
	s := newLimitedSite(t, 60)
	s.ask("198.51.100.7", "/api/boards")
	for i := 0; i < 30; i++ {
		s.ask("198.51.100.8", "/api/boards")
	}
	s.now = s.now.Add(time.Second)
	s.limiter.sweepExpired()
	if got := s.held(); !slices.Equal(got, []string{"198.51.100.8"}) {
		t.Errorf("a second on the limit holds %v, want 198.51.100.8 alone", got)
	}
	s.now = s.now.Add(29 * time.Second)
	s.limiter.sweepExpired()
	if got := s.held(); len(got) != 0 {
		t.Errorf("half a minute on the limit holds %v, want nothing", got)
	}
}

// A flood from very many addresses cannot fill the memory: past the most it
// holds, the limit forgets one address for each new one.
func TestTheRequestLimitHoldsSoManyAddresses(t *testing.T) {
	s := newLimitedSite(t, 60)
	s.limiter.most = 3
	for i := 1; i <= 50; i++ {
		address := "198.51.100." + strconv.Itoa(i)
		s.ask(address, "/api/boards")
		if got := s.held(); len(got) != min(i, 3) || !slices.Contains(got, address) {
			t.Fatalf("after %d addresses the limit holds %v, want %d with the newest among them", i, got, min(i, 3))
		}
	}
	// One it holds already takes nobody's place.
	before := s.held()
	s.ask(before[0], "/api/boards")
	if got := s.held(); !slices.Equal(got, before) {
		t.Errorf("asking again changed the addresses held from %v to %v", before, got)
	}
}

// Refusals are logged as one count with each sweep, never one by one, or a
// flood would fill the log, and never with an address.
func TestRefusedRequestsAreLoggedAsOneCount(t *testing.T) {
	s := newLimitedSite(t, 60)
	for i := 0; i < 60+25; i++ {
		s.ask("198.51.100.7", "/api/boards")
	}
	for i := 0; i < 600+15; i++ {
		s.ask("2001:db8:1:2::7", "/app.js")
	}
	if got := s.logs.String(); got != "" {
		t.Errorf("refusals are logged before the sweep:\n%s", got)
	}

	s.limiter.sweepExpired()
	var line map[string]any
	if err := json.Unmarshal([]byte(s.logs.String()), &line); err != nil {
		t.Fatalf("want one line in the log, got %q: %v", s.logs.String(), err)
	}
	if line["msg"] != "requests refused" || line["level"] != "WARN" || line["count"] != 40.0 {
		t.Errorf("the line is %v, want a warning that 40 requests were refused", line)
	}
	delete(line, "time")
	if len(line) != 3 {
		t.Errorf("the line says more than how many were refused: %v", line)
	}

	// Nothing refused since, nothing to say.
	s.limiter.sweepExpired()
	if got := strings.Count(s.logs.String(), "\n"); got != 1 {
		t.Errorf("a sweep with nothing refused logs another line:\n%s", s.logs.String())
	}
}

// The limit counts what an answer sends, and the handler can still do to the
// connection what it could without the limit, such as moving a deadline.
func TestTheRequestLimitLeavesTheConnectionToTheHandler(t *testing.T) {
	s := newLimitedSite(t, 60)
	s.serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute)); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	}))
	srv := httptest.NewServer(s.handler)
	defer srv.Close()
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if body, _ := io.ReadAll(res.Body); res.StatusCode != http.StatusOK {
		t.Errorf("the handler could not move the write deadline: %s", body)
	}
}

func TestTheRequestLimitCanBeSwitchedOff(t *testing.T) {
	s := newLimitedSite(t, 0)
	for i := 0; i < 5000; i++ {
		if got := s.ask("198.51.100.7", "/api/boards?bytes=10").Code; got != http.StatusOK {
			t.Fatalf("request %d with the limit off: status %d", i+1, got)
		}
	}
	if got := s.held(); len(got) != 0 {
		t.Errorf("the limit is off and holds %v", got)
	}
}

// openingRequests is what a browser asks for to open a page: the page, the
// files it names and the ones that its scripts import, and then the four
// requests to the API that the script makes for a board.
func openingRequests(t *testing.T) (files, api []string) {
	t.Helper()
	assets, err := webAssets()
	if err != nil {
		t.Fatal(err)
	}
	files = []string{"/math/"}
	for _, m := range regexp.MustCompile(`(?:href|src)="(/[^"]+\.(?:css|js))"`).FindAllSubmatch(assets["index.html"].body, -1) {
		files = append(files, string(m[1]))
	}
	imports := regexp.MustCompile(`(?m)^import [^;]* from "\.?(/[^"]+)";$`)
	for i := 0; i < len(files); i++ {
		if !strings.HasSuffix(files[i], ".js") {
			continue
		}
		for _, m := range imports.FindAllSubmatch(assets[files[i][1:]].body, -1) {
			if name := string(m[1]); !slices.Contains(files, name) {
				files = append(files, name)
			}
		}
	}
	return files, []string{"/api/site", "/api/verify", "/api/boards", "/api/boards/math/threads?page=1"}
}

// The default is meant for a campus behind one address: a class of 200 can open
// the site at the same moment, every one of them for the first time.
func TestAClassOf200CanOpenTheSiteAtOnce(t *testing.T) {
	files, api := openingRequests(t)
	if want := []string{"/math/", "/app.css", "/compose.css", "/reveal.css",
		"/app.js", "/communities.js", "/compose.js", "/reveal.js"}; !slices.Equal(files, want) {
		t.Fatalf("opening the site takes %v, and this test knows %v", files, want)
	}

	s := newLimitedSite(t, defaultRequestLimit)
	site := (&App{}).webHandler()
	s.serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			site.ServeHTTP(w, r)
			return
		}
		// A full board's answer is about half of this.
		_, _ = w.Write(make([]byte, requestBytes))
	}))
	for person := 1; person <= 200; person++ {
		for _, path := range slices.Concat(files, api) {
			if rec := s.ask("198.51.100.7", path); rec.Code != http.StatusOK {
				t.Fatalf("person %d of 200 asked for %s and got status %d: %s", person, path, rec.Code, rec.Body)
			}
		}
	}
}

// limitedApp is the whole application behind one proxy with a limit of perMinute
// requests, and a clock for it that stands still, so that no request's share
// comes back while a test runs.
func limitedApp(t *testing.T, perMinute int, logs io.Writer) *harness {
	t.Helper()
	h := testServerLogging(t, func(cfg *Config) {
		cfg.RequestLimit = perMinute
		cfg.TrustedProxyHops = 1
	}, logs)
	now := time.Now()
	setRequestClock(h.app.requestLimiter, func() time.Time { return now })
	return h
}

// requestFrom sends a request with no body from address, and returns the
// answer and all of what it says.
func (h *harness) requestFrom(address, method, path string) (*http.Response, string) {
	h.t.Helper()
	req, err := http.NewRequest(method, h.base+path, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("X-Forwarded-For", address)
	res, err := h.http.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		h.t.Fatal(err)
	}
	return res, string(body)
}

// Whatever a request past the limit is for, it is refused before anything is
// done with it: it asks the database nothing and leaves no line in the log. It
// says how long to wait, in words a reader can use, and is an answer like any
// other otherwise.
func TestARequestPastTheLimitGetsNoFurther(t *testing.T) {
	var logs syncBuffer
	h := limitedApp(t, 4, &logs)
	h.addBoard("general")

	const address = "198.51.100.7"
	for i := 0; i < 4; i++ {
		if res, body := h.requestFrom(address, http.MethodGet, "/api/boards"); res.StatusCode != http.StatusOK {
			t.Fatalf("request %d of 4: status %d: %s", i+1, res.StatusCode, body)
		}
	}

	queries, lines := h.app.pool.Stat().AcquireCount(), logs.String()
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/boards"},
		{http.MethodGet, "/api/boards/general/threads"},
		{http.MethodPost, "/api/boards/general/threads"},
		{http.MethodGet, "/api/captcha"},
		{http.MethodGet, "/api/held"},
		{http.MethodGet, "/api/nothing-here"},
		{http.MethodGet, "/media/original/a.png"},
		{http.MethodGet, "/healthz"},
		{http.MethodGet, "/"},
		{http.MethodGet, "/app.js"},
	} {
		what := tc.method + " " + tc.path
		res, body := h.requestFrom(address, tc.method, tc.path)
		if res.StatusCode != http.StatusTooManyRequests {
			t.Errorf("%s: status %d, want 429", what, res.StatusCode)
			continue
		}
		for name, want := range map[string]string{
			// A request's share of the minute is 15 seconds, a file's 1.5.
			"Retry-After":             map[bool]string{true: "15", false: "2"}[strings.HasPrefix(tc.path, "/api/")],
			"Cache-Control":           "no-store",
			"X-Content-Type-Options":  "nosniff",
			"Referrer-Policy":         "no-referrer",
			"Content-Security-Policy": contentSecurityPolicy,
		} {
			if got := res.Header.Get(name); got != want {
				t.Errorf("%s: %s is %q, want %q", what, name, got, want)
			}
		}
		// The page's script reads an error out of JSON; a page or a file is
		// read by a person. Neither is told of a cooldown (retry_after), which
		// the script words as a post sent too soon after another.
		want := tooManyRequests + "\n"
		if strings.HasPrefix(tc.path, "/api/") {
			want = `{"error":"` + tooManyRequests + `"}` + "\n"
		}
		if body != want {
			t.Errorf("%s says %q, want %q", what, body, want)
		}
	}
	if got := h.app.pool.Stat().AcquireCount(); got != queries {
		t.Errorf("the refused requests used the database %d times", got-queries)
	}
	if got := logs.String(); got != lines {
		t.Errorf("the refused requests are in the log:\n%s", strings.TrimPrefix(got, lines))
	}

	// Everybody else is served as before.
	if res, body := h.requestFrom("198.51.100.8", http.MethodGet, "/api/boards"); res.StatusCode != http.StatusOK {
		t.Errorf("another address: status %d: %s", res.StatusCode, body)
	}
}

// The limit counts the client flood control counts: the address the proxy in
// front saw, whatever the client claims before it, and one /64 as one client.
func TestTheRequestLimitCountsTheClientBehindTheProxy(t *testing.T) {
	h := limitedApp(t, 4, io.Discard)
	for _, address := range []string{
		"2001:db8:1:2::1", "203.0.113.9, 2001:db8:1:2::2", "2001:db8:1:2:ffff::3", "2001:db8:1:2:a:b:c:d",
	} {
		if res, _ := h.requestFrom(address, http.MethodGet, "/api/site"); res.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d, want its /64 served four times", address, res.StatusCode)
		}
	}
	if res, _ := h.requestFrom("2001:db8:1:2::5", http.MethodGet, "/api/site"); res.StatusCode != http.StatusTooManyRequests {
		t.Errorf("a fifth request from the same /64: status %d, want 429", res.StatusCode)
	}
	for _, address := range []string{"2001:db8:1:3::1", "203.0.113.9"} {
		if res, _ := h.requestFrom(address, http.MethodGet, "/api/site"); res.StatusCode != http.StatusOK {
			t.Errorf("%s: status %d, want it served, for it has asked for nothing yet", address, res.StatusCode)
		}
	}
	if got, want := requestKeys(h.app.requestLimiter), []string{"2001:db8:1:2::", "2001:db8:1:3::", "203.0.113.9"}; !slices.Equal(got, want) {
		t.Errorf("the limit holds %v, want %v", got, want)
	}
}

// An overdue sweep runs before the limit looks at a request, so the count of
// refusals reaches the log during a flood that has every request refused, on a
// host that gives the server no time of its own for the sweep.
func TestRefusalsReachTheLogDuringTheFlood(t *testing.T) {
	const every = 20 * time.Millisecond
	var logs syncBuffer
	h := testServerLogging(t, func(cfg *Config) {
		cfg.RequestLimit = 5
		cfg.cooldownSweepEvery = every
	}, &logs)
	h.app.stopCooldownSweep()
	now := time.Now()
	setRequestClock(h.app.requestLimiter, func() time.Time { return now })

	for i := 0; i < 5+3; i++ {
		h.do(http.MethodGet, "/api/site", nil, nil)
	}
	time.Sleep(every)
	if status := h.do(http.MethodGet, "/api/site", nil, nil); status != http.StatusTooManyRequests {
		t.Fatalf("the flood goes on: status %d, want 429", status)
	}
	if got := logs.String(); !strings.Contains(got, `"level":"WARN","msg":"requests refused","count":`) {
		t.Errorf("the log says nothing of the refusals:\n%s", got)
	}
}
