package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// volunteer is a moderator's browser: a client with a cookie jar of its own,
// that sends the header the moderators' page sends.
type volunteer struct{ *client }

// browser is a browser nobody has signed in on yet.
func (h *harness) browser() volunteer {
	h.t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		h.t.Fatalf("cookie jar: %v", err)
	}
	return volunteer{&client{t: h.t, base: h.base, http: &http.Client{Jar: jar}}}
}

// ask sends a request as the moderators' page does, with body as JSON unless
// it is nil.
func (v volunteer) ask(method, path string, body, out any) int {
	v.t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			v.t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, v.base+path, reader)
	if err != nil {
		v.t.Fatalf("build request: %v", err)
	}
	req.Header.Set(modHeader, "1")
	return v.send(req, out)
}

// signIn presses the page's button with the secret of a link.
func (v volunteer) signIn(secret string) int {
	v.t.Helper()
	return v.ask(http.MethodPost, "/api/mod/session", map[string]any{"link": secret}, nil)
}

// queue is GET /api/mod/held, and its status.
func (v volunteer) queue(query string) (int, modQueue) {
	v.t.Helper()
	var q modQueue
	return v.ask(http.MethodGet, "/api/mod/held"+query, nil, &q), q
}

// decide approves or rejects a post, whichever action says.
func (v volunteer) decide(action, board string, threadNo, postNo int64) (int, map[string]any) {
	v.t.Helper()
	var out map[string]any
	return v.ask(http.MethodPost, fmt.Sprintf("/api/mod/held/%s/%d/%d/%s", board, threadNo, postNo, action), nil, &out), out
}

type modQueue struct {
	Moderator string         `json:"moderator"`
	Posts     []HeldPost     `json:"posts"`
	Total     int            `json:"total"`
	ByReason  map[string]int `json:"by_reason"`
	Removed   *int           `json:"removed"`
	Error     string         `json:"error"`
}

// madeLink is the answer to adding a moderator.
type madeLink struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	New       bool      `json:"new"`
	Link      string    `json:"link"`
	ExpiresAt time.Time `json:"expires_at"`
	Error     string    `json:"error"`
}

// secret is what the link carries after its "#".
func (l madeLink) secret() string {
	_, secret, _ := strings.Cut(l.Link, "#")
	return secret
}

// withKey sends a request with the moderation key, and body as JSON unless it
// is nil.
func (h *harness) withKey(method, path string, body, out any) int {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			h.t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, h.base+path, reader)
	if err != nil {
		h.t.Fatalf("build request: %v", err)
	}
	req.Header.Set(modKeyHeader, testModKey)
	return h.send(req, out)
}

func (h *harness) makeLink(name string) madeLink {
	h.t.Helper()
	var made madeLink
	if status := h.withKey(http.MethodPost, "/api/moderators", map[string]any{"name": name}, &made); status != http.StatusCreated && status != http.StatusOK {
		h.t.Fatalf("make a link for %q: status %d (%s)", name, status, made.Error)
	}
	return made
}

// volunteer adds a moderator, or finds one of that name, and signs a browser
// in as them.
func (h *harness) volunteer(name string) volunteer {
	h.t.Helper()
	v := h.browser()
	if status := v.signIn(h.makeLink(name).secret()); status != http.StatusOK {
		h.t.Fatalf("sign %q in: status %d", name, status)
	}
	return v
}

// hold replies to a thread with a post the content rules keep back, and
// returns it as the queue lists it.
func (h *harness) hold(board string, threadNo int64, body string) HeldPost {
	h.t.Helper()
	if status, out := h.postJSON(repliesPath(board, threadNo), map[string]any{"body": body}); status != http.StatusAccepted {
		h.t.Fatalf("%q: status %d (%v), want it held", body, status, out)
	}
	return heldNumber(h.t, h.heldQueue(), body)
}

type modRecord struct {
	Actions []struct {
		At       time.Time `json:"at"`
		By       string    `json:"by"`
		Action   string    `json:"action"`
		Board    string    `json:"board"`
		ThreadNo int64     `json:"thread_no"`
		PostNo   int64     `json:"post_no"`
	} `json:"actions"`
	Total int `json:"total"`
}

// record is the moderators' record, oldest first, each entry as
// "who action /board/thread/post".
func (h *harness) record() []string {
	h.t.Helper()
	var rec modRecord
	if status := h.withKey(http.MethodGet, "/api/moderators/actions", nil, &rec); status != http.StatusOK {
		h.t.Fatalf("GET /api/moderators/actions: status %d", status)
	}
	if rec.Total != len(rec.Actions) {
		h.t.Errorf("the record's total is %d, with %d entries", rec.Total, len(rec.Actions))
	}
	var lines []string
	for _, a := range rec.Actions {
		if a.At.IsZero() {
			h.t.Errorf("an entry of the record has no time: %+v", a)
		}
		lines = append(lines, fmt.Sprintf("%s %s /%s/%d/%d", a.By, a.Action, a.Board, a.ThreadNo, a.PostNo))
	}
	slices.Reverse(lines)
	return lines
}

/* Signing in --------------------------------------------------------------- */

// A link signs in one browser, once, within a day of being made, and the
// secret it carries is only ever in the part of the address that a browser
// keeps to itself.
func TestAModeratorsLinkSignsInOnce(t *testing.T) {
	h := modServer(t)
	made := h.makeLink("Asha")
	if !made.New || made.ID == 0 || made.Name != "Asha" {
		t.Errorf("adding a moderator answered %+v", made)
	}
	if want := regexp.MustCompile(`^` + regexp.QuoteMeta(h.base) + `/mod#[0-9a-f]{64}$`); !want.MatchString(made.Link) {
		t.Errorf("the link is %q, want the site's /mod with a secret after the #", made.Link)
	}
	if left := time.Until(made.ExpiresAt); left < 23*time.Hour || left > 25*time.Hour {
		t.Errorf("the link ends in %v, want a day", left)
	}

	asha := h.browser()
	if status := asha.signIn(made.secret()); status != http.StatusOK {
		t.Fatalf("sign in: status %d", status)
	}
	cookie := (&http.Response{Header: asha.lastHeader}).Cookies()
	if len(cookie) != 1 || cookie[0].Name != modCookie || !cookie[0].HttpOnly || cookie[0].Secure ||
		cookie[0].SameSite != http.SameSiteStrictMode || cookie[0].Path != "/api/mod" ||
		cookie[0].MaxAge < 30*24*60*60 || cookie[0].MaxAge > 31*24*60*60 {
		t.Errorf("signing in set %+v; want one cookie, HttpOnly, Strict, for /api/mod, for 30 days or 31", cookie)
	}
	if status, q := asha.queue(""); status != http.StatusOK || q.Moderator != "Asha" {
		t.Errorf("the queue once signed in: status %d, for %q", status, q.Moderator)
	}

	// Used once, it is used up, for this browser and for any other.
	again := h.browser()
	if status := again.signIn(made.secret()); status != http.StatusForbidden {
		t.Errorf("the same link a second time: status %d, want 403", status)
	}
	if set := again.lastHeader.Values("Set-Cookie"); len(set) != 0 {
		t.Errorf("a refused link set a cookie: %q", set)
	}
	if status, _ := again.queue(""); status != http.StatusUnauthorized {
		t.Errorf("the queue after a refused link: status %d, want 401", status)
	}
	if status, _ := asha.queue(""); status != http.StatusOK {
		t.Errorf("the first browser after the link was tried again: status %d, want it still signed in", status)
	}

	// A link nobody used in its day is over.
	late := h.makeLink("Ben")
	h.exec(`UPDATE mod_sessions SET expires_at = now() - interval '1 second' WHERE is_link`)
	if status := h.browser().signIn(late.secret()); status != http.StatusForbidden {
		t.Errorf("a link past its day: status %d, want 403", status)
	}
	// A new one for the same moderator works, and takes the place of the last.
	first, second := h.makeLink("Ben"), h.makeLink("ben")
	if second.New || second.ID != late.ID || second.Name != "Ben" {
		t.Errorf("a second link for one name answered %+v, want moderator %d again", second, late.ID)
	}
	if status := h.browser().signIn(first.secret()); status != http.StatusForbidden {
		t.Errorf("a link that a newer one replaced: status %d, want 403", status)
	}
	if status := h.browser().signIn(second.secret()); status != http.StatusOK {
		t.Errorf("the newest link: status %d, want 200", status)
	}
}

// Behind a proxy that says the browser came over TLS, the cookie is Secure.
func TestTheModeratorsCookieIsSecureOverTLS(t *testing.T) {
	h := testServer(t, func(cfg *Config) { cfg.ModKey, cfg.TrustedProxyHops = testModKey, 1 })
	body, err := json.Marshal(map[string]any{"link": h.makeLink("Asha").secret()})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, h.base+"/api/mod/session", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(modHeader, "1")
	req.Header.Set("X-Forwarded-Proto", "https")
	v := h.browser()
	if status := v.send(req, nil); status != http.StatusOK {
		t.Fatalf("sign in: status %d", status)
	}
	if set := v.lastHeader.Get("Set-Cookie"); !strings.Contains(set, "; Secure") {
		t.Errorf("Set-Cookie over TLS = %q, want it Secure", set)
	}

	var made madeLink
	req, err = http.NewRequest(http.MethodPost, h.base+"/api/moderators", strings.NewReader(`{"name":"Ben"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(modKeyHeader, testModKey)
	req.Header.Set("X-Forwarded-Proto", "https")
	h.send(req, &made)
	if !strings.HasPrefix(made.Link, "https://") {
		t.Errorf("the link made over TLS is %q, want https", made.Link)
	}
}

// Many browsers opening one link at the same moment: one gets in.
func TestOneLinkPressedTwiceAtOnceSignsInOneBrowser(t *testing.T) {
	h := modServer(t)
	secret := h.makeLink("Asha").secret()
	statuses := make([]int, 8)
	var wg sync.WaitGroup
	for i := range statuses {
		v := h.browser()
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i] = v.signIn(secret)
		}()
	}
	wg.Wait()
	slices.Sort(statuses)
	if statuses[0] != http.StatusOK || statuses[1] != http.StatusForbidden || statuses[7] != http.StatusForbidden {
		t.Errorf("one link pressed 8 times at once answered %v, want one 200 and the rest 403", statuses)
	}
}

// What is not a link signs nobody in, a signed-in browser's own cookie
// included, and a link's secret is no cookie: each is good for its own use.
func TestOnlyALinkSignsIn(t *testing.T) {
	h := modServer(t)
	asha := h.volunteer("Asha")
	home, err := url.Parse(h.base + "/api/mod/held")
	if err != nil {
		t.Fatal(err)
	}
	cookies := asha.http.Jar.Cookies(home)
	if len(cookies) != 1 {
		t.Fatalf("the signed-in browser holds %v, want one cookie", cookies)
	}
	unused := h.makeLink("Asha").secret()

	for name, secret := range map[string]string{
		"nothing":                 "",
		"a word":                  "asha",
		"a made-up secret":        strings.Repeat("0", 64),
		"a link in capitals":      strings.ToUpper(unused),
		"a signed-in cookie":      cookies[0].Value,
		"a link with more to it":  unused + "00",
		"the whole of an address": h.base + "/mod#" + unused,
	} {
		if status := h.browser().signIn(secret); status != http.StatusForbidden {
			t.Errorf("signing in with %s: status %d, want 403", name, status)
		}
	}

	v := h.browser()
	asCookie := []*http.Cookie{{Name: modCookie, Value: unused, Path: "/api/mod"}}
	v.http.Jar.SetCookies(home, asCookie)
	if status, _ := v.queue(""); status != http.StatusUnauthorized {
		t.Errorf("an unused link's secret as a cookie: status %d, want 401", status)
	}
	v.http.Jar.SetCookies(home, asCookie)
	if status := v.ask(http.MethodDelete, "/api/mod/session", nil, nil); status != http.StatusOK {
		t.Errorf("signing out with an unused link's secret as the cookie: status %d, want 200", status)
	}
	if status := h.browser().signIn(unused); status != http.StatusOK {
		t.Errorf("the link after all that: status %d, want it still unused", status)
	}
}

// A browser stays signed in for thirty days after it was last used, and what
// the database keeps of that is a day and nothing finer.
func TestASignedInBrowserLastsThirtyDaysUnused(t *testing.T) {
	h := modServer(t)
	asha := h.volunteer("Asha")
	ends := func() (at time.Time, xmin string) {
		t.Helper()
		if err := h.app.pool.QueryRow(context.Background(),
			`SELECT expires_at, xmin::text FROM mod_sessions WHERE NOT is_link`).Scan(&at, &xmin); err != nil {
			t.Fatalf("read the session: %v", err)
		}
		return at.UTC(), xmin
	}
	fresh := func(what string) (time.Time, string) {
		t.Helper()
		at, xmin := ends()
		if left := time.Until(at); left < 30*24*time.Hour || left > 31*24*time.Hour || !at.Equal(at.Truncate(24*time.Hour)) {
			t.Errorf("%s the browser is signed in until %v, want a UTC midnight 30 to 31 days away", what, at)
		}
		return at, xmin
	}
	fresh("once signed in")

	// Used again on a later day, it lasts from then, and so does its cookie.
	h.exec(`UPDATE mod_sessions SET expires_at = now() + interval '1 minute' WHERE NOT is_link`)
	if status, _ := asha.queue(""); status != http.StatusOK {
		t.Fatalf("a browser in its last minute: status %d, want 200", status)
	}
	if set := asha.lastHeader.Get("Set-Cookie"); !strings.HasPrefix(set, modCookie+"=") {
		t.Errorf("the browser's time was put off without its cookie: Set-Cookie = %q", set)
	}
	_, xmin := fresh("used again")
	// And used again the same day, nothing is written.
	if status, _ := asha.queue(""); status != http.StatusOK {
		t.Fatalf("a second look that day: status %d", status)
	}
	if set := asha.lastHeader.Values("Set-Cookie"); len(set) != 0 {
		t.Errorf("a second look that day set %q", set)
	}
	if _, now := ends(); now != xmin {
		t.Error("a second look that day wrote the session's row again")
	}

	// Thirty days unused, it is signed out, and told to drop the cookie.
	h.exec(`UPDATE mod_sessions SET expires_at = now() - interval '1 second' WHERE NOT is_link`)
	if status, _ := asha.queue(""); status != http.StatusUnauthorized {
		t.Errorf("a browser past its time: status %d, want 401", status)
	}
	if set := asha.lastHeader.Get("Set-Cookie"); !strings.Contains(set, "Max-Age=0") {
		t.Errorf("a browser past its time was sent Set-Cookie %q, want the cookie dropped", set)
	}
}

func TestSigningOutEndsTheSession(t *testing.T) {
	h := modServer(t)
	asha, phone := h.volunteer("Asha"), h.volunteer("Asha")
	home, err := url.Parse(h.base + "/api/mod/held")
	if err != nil {
		t.Fatal(err)
	}
	kept := asha.http.Jar.Cookies(home)
	if status := asha.ask(http.MethodDelete, "/api/mod/session", nil, nil); status != http.StatusOK {
		t.Fatalf("sign out: status %d", status)
	}
	if left := asha.http.Jar.Cookies(home); len(left) != 0 {
		t.Errorf("signing out left the browser %v", left)
	}
	// The session is over, not only the cookie: a copy of it is no use.
	asha.http.Jar.SetCookies(home, kept)
	if status, _ := asha.queue(""); status != http.StatusUnauthorized {
		t.Errorf("a copy of a signed-out browser's cookie: status %d, want 401", status)
	}
	// The moderator's other browser is signed in still.
	if status, _ := phone.queue(""); status != http.StatusOK {
		t.Errorf("the other browser after one signed out: status %d, want 200", status)
	}
	// Signing out twice is no error, and nor is signing out as nobody.
	if status := h.browser().ask(http.MethodDelete, "/api/mod/session", nil, nil); status != http.StatusOK {
		t.Errorf("signing out as nobody: status %d, want 200", status)
	}

	// Signing in on a browser that is signed in ends the session it had.
	before := h.countRows("mod_sessions")
	if status := phone.signIn(h.makeLink("Ben").secret()); status != http.StatusOK {
		t.Fatalf("sign in over a session: status %d", status)
	}
	if after := h.countRows("mod_sessions"); after != before {
		t.Errorf("%d sessions before signing in over one and %d after, want as many", before, after)
	}
	if _, q := phone.queue(""); q.Moderator != "Ben" {
		t.Errorf("the browser is %q, want the last to sign in", q.Moderator)
	}
}

/* Who the moderators are --------------------------------------------------- */

func TestModeratorsAreNamedOnceWhateverTheCase(t *testing.T) {
	h := modServer(t)
	for _, c := range []struct {
		name string
		want int
	}{
		{"", http.StatusBadRequest},
		{" \t\n", http.StatusBadRequest},
		{"\u202e", http.StatusBadRequest},
		{strings.Repeat("é", maxModeratorName+1), http.StatusBadRequest},
		{strings.Repeat("é", maxModeratorName), http.StatusCreated},
		{"  Asha \n K ", http.StatusCreated},
		{"asha k", http.StatusOK},
		{"Asha", http.StatusCreated},
	} {
		if status := h.withKey(http.MethodPost, "/api/moderators", map[string]any{"name": c.name}, nil); status != c.want {
			t.Errorf("adding %q: status %d, want %d", c.name, status, c.want)
		}
	}
	var list struct {
		Moderators []ModeratorState `json:"moderators"`
	}
	h.withKey(http.MethodGet, "/api/moderators", nil, &list)
	if len(list.Moderators) != 3 || list.Moderators[1].Name != "Asha K" || list.Moderators[2].Name != "Asha" {
		t.Fatalf("the moderators are %+v, want three, Asha K among them once", list.Moderators)
	}

	// The list says who has come in and who has still to use their link.
	asha := list.Moderators[2]
	if asha.AddedAt.IsZero() || asha.Browsers != 0 || !asha.LinkWaiting {
		t.Errorf("a moderator who has not signed in: %+v", asha)
	}
	h.volunteer("Asha")
	h.volunteer("Asha")
	h.withKey(http.MethodGet, "/api/moderators", nil, &list)
	if asha = list.Moderators[2]; asha.Browsers != 2 || asha.LinkWaiting {
		t.Errorf("a moderator signed in on two browsers: %+v", asha)
	}
}

// Removing a moderator signs out every browser of theirs and stops a link not
// used yet, and one added again under the name is somebody new.
func TestARemovedModeratorIsOutAtTheirNextRequest(t *testing.T) {
	h := modServer(t)
	h.addBoard("out")
	thread := h.createThread("out", "", "", "op")
	held := h.hold("out", thread.ThreadNo, "kys number one")
	laptop, phone, ben := h.volunteer("Asha"), h.volunteer("Asha"), h.volunteer("Ben")
	made := h.makeLink("Asha")

	remove := fmt.Sprintf("/api/moderators/%d", made.ID)
	var out map[string]any
	if status := h.withKey(http.MethodDelete, remove, nil, &out); status != http.StatusOK || out["name"] != "Asha" || out["removed"] != true {
		t.Fatalf("remove: status %d (%v)", status, out)
	}
	if left := h.countRows("mod_sessions"); left != 1 {
		t.Errorf("after the removal the table has %d sessions and links, want only the other moderator's", left)
	}
	for name, v := range map[string]volunteer{"laptop": laptop, "phone": phone} {
		if status, _ := v.decide("approve", "out", held.ThreadNo, held.No); status != http.StatusUnauthorized {
			t.Errorf("an approval from the removed moderator's %s: status %d, want 401", name, status)
		}
		if status, _ := v.decide("reject", "out", held.ThreadNo, held.No); status != http.StatusUnauthorized {
			t.Errorf("a rejection from the removed moderator's %s: status %d, want 401", name, status)
		}
		if status, _ := v.queue(""); status != http.StatusUnauthorized {
			t.Errorf("the queue on the removed moderator's %s: status %d, want 401", name, status)
		}
	}
	if status := h.browser().signIn(made.secret()); status != http.StatusForbidden {
		t.Errorf("the removed moderator's unused link: status %d, want 403", status)
	}
	if status, q := ben.queue(""); status != http.StatusOK || q.Total != 1 {
		t.Errorf("the other moderator: status %d with %d posts, want 200 with the post still waiting", status, q.Total)
	}
	if status := h.withKey(http.MethodDelete, remove, nil, nil); status != http.StatusNotFound {
		t.Errorf("removing them twice: status %d, want 404", status)
	}
	for _, id := range []string{"0", "-1", "asha"} {
		if status := h.withKey(http.MethodDelete, "/api/moderators/"+id, nil, nil); status != http.StatusBadRequest {
			t.Errorf("removing moderator %q: status %d, want 400", id, status)
		}
	}

	again := h.makeLink("Asha")
	if !again.New || again.ID == made.ID {
		t.Errorf("adding the name again answered %+v, want a new moderator", again)
	}
	if status, _ := laptop.queue(""); status != http.StatusUnauthorized {
		t.Errorf("the old laptop once the name was added again: status %d, want 401", status)
	}
}

// A session whose sign-in was on its way as its moderator was removed does
// not outlive the removal, whichever of the two the database finished last.
func TestASessionOfARemovedModeratorIsNoUse(t *testing.T) {
	h := modServer(t)
	asha := h.volunteer("Asha")
	h.exec(`UPDATE mods SET removed_at = now()`) // and the session's row is still there
	if status, _ := asha.queue(""); status != http.StatusUnauthorized {
		t.Errorf("a session left behind by a removal: status %d, want 401", status)
	}
	unused := h.makeLink("Asha").secret()
	h.exec(`UPDATE mods SET removed_at = now() WHERE removed_at IS NULL`)
	if status := h.browser().signIn(unused); status != http.StatusForbidden {
		t.Errorf("a link left behind by a removal: status %d, want 403", status)
	}
}

/* What opens what ---------------------------------------------------------- */

// The key and the sign-in each open their own routes and none of the other's.
// The routes are read from app.go, so that a new one has to be placed here.
func TestTheKeyAndTheSignInOpenOnlyTheirOwnRoutes(t *testing.T) {
	h := modServer(t)
	h.addBoard("doors")
	thread := h.createThread("doors", "", "", "op")
	held := h.hold("doors", thread.ThreadNo, "kys behind the doors")
	asha := h.volunteer("Asha")
	home, err := url.Parse(h.base + "/api/mod/held")
	if err != nil {
		t.Fatal(err)
	}
	cookie := asha.http.Jar.Cookies(home)[0]
	post := fmt.Sprintf("/doors/%d/%d", held.ThreadNo, held.No)

	// Signing in and out need no session, so they are not the sign-in's to
	// open: the other tests hold them.
	theirs := map[string]string{
		"GET /api/mod/held":                                  "",
		"POST /api/mod/held/{slug}/{no}/{post}/approve":      post + "/approve",
		"POST /api/mod/held/{slug}/{no}/{post}/reject":       post + "/reject",
		"POST /api/mod/held/{slug}/{no}/{post}/put-back":     post + "/put-back",
		"GET /api/mod/reports":                               "",
		"POST /api/mod/reports/{slug}/{no}/{post}/keep":      post + "/keep",
		"POST /api/mod/reports/{slug}/{no}/{post}/take-down": post + "/take-down",
		"POST /api/mod/session":                              "open",
		"DELETE /api/mod/session":                            "open",
	}
	keys := map[string]string{
		"POST /api/moderators":                                           "",
		"GET /api/moderators":                                            "",
		"DELETE /api/moderators/{id}":                                    "1",
		"GET /api/moderators/actions":                                    "",
		"GET /api/held":                                                  "",
		"POST /api/boards":                                               "",
		"PATCH /api/boards/{slug}":                                       "",
		"DELETE /api/boards/{slug}/threads/{no}":                         "",
		"DELETE /api/boards/{slug}/threads/{no}/posts/{post}":            "",
		"POST /api/boards/{slug}/threads/{no}/posts/{post}/approve":      "",
		"POST /api/boards/{slug}/threads/{no}/posts/{post}/remove":       "",
		"POST /api/boards/{slug}/threads/{no}/posts/{post}/put-back":     "",
		"POST /api/boards/{slug}/threads/{no}/posts/{post}/legal-hold":   "",
		"DELETE /api/boards/{slug}/threads/{no}/posts/{post}/legal-hold": "",
		"GET /api/legal-holds":                                           "",
		"POST /api/boards/{slug}/threads/{no}/sticky":                    "",
		"POST /api/boards/{slug}/threads/{no}/unsticky":                  "",
		"POST /api/boards/{slug}/threads/{no}/lock":                      "",
		"POST /api/boards/{slug}/threads/{no}/unlock":                    "",
	}
	source, err := os.ReadFile("app.go")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, m := range regexp.MustCompile(`mux\.HandleFunc\("([A-Z]+ /api/mod[^"]*)"`).FindAllStringSubmatch(string(source), -1) {
		_, their := theirs[m[1]]
		_, key := keys[m[1]]
		if !their && !key {
			t.Errorf("app.go has %q; say here whether the key or a moderator's sign-in opens it", m[1])
		}
		found++
	}
	if found != 13 {
		t.Errorf("found %d moderators' routes in app.go, want 13", found)
	}

	path := func(pattern string) (method, path string) {
		method, path, _ = strings.Cut(pattern, " ")
		return method, strings.NewReplacer("{slug}", "doors", "{no}", fmt.Sprint(held.ThreadNo),
			"{post}", fmt.Sprint(held.No), "{id}", "1").Replace(path)
	}
	try := func(pattern string, headers map[string]string) int {
		method, path := path(pattern)
		req, err := http.NewRequest(method, h.base+path, strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		return h.browser().send(req, nil)
	}
	signedIn := cookie.Name + "=" + cookie.Value
	for pattern, open := range theirs {
		if open == "open" {
			continue
		}
		for name, headers := range map[string]map[string]string{
			"nothing":                  {modHeader: "1"},
			"the key":                  {modHeader: "1", modKeyHeader: testModKey},
			"the key as a bearer":      {modHeader: "1", "Authorization": "Bearer " + testModKey},
			"the key as the cookie":    {modHeader: "1", "Cookie": cookie.Name + "=" + testModKey},
			"a cookie of another name": {modHeader: "1", "Cookie": "session=" + cookie.Value},
		} {
			if status := try(pattern, headers); status != http.StatusUnauthorized {
				t.Errorf("%s with %s: status %d, want 401", pattern, name, status)
			}
		}
	}
	for pattern := range keys {
		for name, headers := range map[string]map[string]string{
			"nothing":                       {},
			"a sign-in":                     {modHeader: "1", "Cookie": signedIn},
			"a sign-in as the key":          {modHeader: "1", modKeyHeader: cookie.Value},
			"a sign-in as the bearer":       {modHeader: "1", "Authorization": "Bearer " + cookie.Value},
			"the page's header and no more": {modHeader: "1"},
		} {
			if status := try(pattern, headers); status != http.StatusForbidden {
				t.Errorf("%s with %s: status %d, want 403", pattern, name, status)
			}
		}
	}

	// Without the page's header no route of the moderators' answers, signed in
	// or not: another site's form or image can send the browser here, and
	// cannot send that.
	for pattern := range theirs {
		if status := try(pattern, map[string]string{"Cookie": signedIn}); status != http.StatusForbidden {
			t.Errorf("%s without the page's header: status %d, want 403", pattern, status)
		}
	}
	// Signing in answers anything that is not a link with that status too, so
	// ask with a real one, which has to be left unused.
	unused := h.makeLink("Asha").secret()
	req, err := http.NewRequest(http.MethodPost, h.base+"/api/mod/session", strings.NewReader(`{"link":"`+unused+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if status := h.browser().send(req, nil); status != http.StatusForbidden {
		t.Errorf("a link without the page's header: status %d, want 403", status)
	}
	if status := h.browser().signIn(unused); status != http.StatusOK {
		t.Errorf("that link with the header: status %d, want it still unused", status)
	}
	if queue := h.heldQueue(); len(queue) != 1 {
		t.Fatalf("after all that %d posts are waiting, want the one", len(queue))
	}
	if status, _ := asha.decide("approve", "doors", held.ThreadNo, held.No); status != http.StatusOK {
		t.Errorf("the moderator's own approval: status %d, want 200", status)
	}
}

// The browser sends the cookie to the moderators' routes alone, so a
// moderator's own posts, and everything else they read, go out without it.
func TestAModeratorsCookieStaysOffEverythingElse(t *testing.T) {
	h := modServer(t)
	asha := h.volunteer("Asha")
	for path, want := range map[string]int{
		"/api/mod/session": 1, "/api/mod/held": 1, "/api/mod/held/exam/1/2/reject": 1,
		"/api/mod/reports": 1, "/api/mod/reports/exam/1/2/take-down": 1, "/api/reports": 0,
		"/": 0, "/mod": 0, "/mod.js": 0, "/exam/thread/1": 0, "/media/thumb/a/b.jpg": 0,
		"/api/boards/exam/threads": 0, "/api/boards/exam/threads/1/posts": 0, "/api/captcha": 0,
		"/api/verify/request": 0, "/api/moderators": 0, "/api/moderators/actions": 0, "/api/held": 0, "/api/model": 0,
	} {
		u, err := url.Parse(h.base + path)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(asha.http.Jar.Cookies(u)); got != want {
			t.Errorf("a request for %s carries %d of the moderator's cookies, want %d", path, got, want)
		}
	}
}

/* Deciding ----------------------------------------------------------------- */

func TestTheModeratorsQueue(t *testing.T) {
	h := modServer(t)
	h.addBoard("mq")
	thread := h.createThread("mq", "", "", "op")
	h.hold("mq", thread.ThreadNo, "thinspo")
	h.hold("mq", thread.ThreadNo, "i will bring a gun to school tomorrow")
	asha := h.volunteer("Asha")

	status, q := asha.queue("")
	if status != http.StatusOK || q.Total != 2 || len(q.Posts) != 2 || q.Posts[0].Reason != holdThreat ||
		q.Posts[0].Body != "i will bring a gun to school tomorrow" || q.ByReason[holdSelfHarm] != 1 || q.ByReason[holdGrooming] != 0 {
		t.Errorf("the queue: status %d, %+v; want both posts, the threat first", status, q)
	}
	if cc := asha.lastHeader.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("the queue's Cache-Control = %q, want no-store", cc)
	}
	if status, q := asha.queue("?reason=self_harm"); status != http.StatusOK || q.Total != 1 || q.Posts[0].Body != "thinspo" || q.ByReason[holdThreat] != 1 {
		t.Errorf("one reason: status %d, %+v", status, q)
	}
	if status, _ := asha.queue("?reason=spam"); status != http.StatusBadRequest {
		t.Errorf("a reason nothing is held for: status %d, want 400", status)
	}

	// A long queue comes a page at a time and is counted whole.
	h.exec(`INSERT INTO posts (thread_id, board_id, no, poster_id, body, held_at, held_reason)
		SELECT thread_id, board_id, 1000 + n, 'aaaa', 'again ' || n, now(), 'grooming'
		FROM posts, generate_series(1, $1::int) n WHERE body = 'op'`, modQueueLimit)
	if _, q := asha.queue(""); len(q.Posts) != modQueueLimit || q.Total != modQueueLimit+2 || q.Posts[0].Reason != holdThreat {
		t.Errorf("a long queue: %d posts of %d, the first held for %s", len(q.Posts), q.Total, q.Posts[0].Reason)
	}
}

// A moderator decides posts that are waiting and no others: whatever they
// send, a published post stays as it is.
func TestModeratorsDecideOnlyWhatIsWaiting(t *testing.T) {
	h := modServer(t)
	h.addBoard("dec", "other")
	thread := h.createThread("dec", "", "", "op")
	published := h.reply("dec", thread.ThreadNo, "", "a published reply", false)
	good, bad := h.hold("dec", thread.ThreadNo, "kys but fine"), h.hold("dec", thread.ThreadNo, "kys and not fine")
	if status, out := h.postJSON(threadsPath("dec"), map[string]any{"body": "i will shoot up the school"}); status != http.StatusAccepted {
		t.Fatalf("held thread: status %d (%v)", status, out)
	}
	op := heldNumber(t, h.heldQueue(), "shoot up")
	asha := h.volunteer("Asha")

	shown := func() []int64 {
		t.Helper()
		var nos []int64
		for _, p := range fetchThread(t, h, "dec", thread.ThreadNo).Posts {
			nos = append(nos, p.No)
		}
		return nos
	}
	expect := func(what string, status, want int, out map[string]any) {
		t.Helper()
		if status != want {
			t.Errorf("%s: status %d (%v), want %d", what, status, out, want)
		}
	}

	for _, no := range []int64{thread.No, published.No} {
		status, out := asha.decide("reject", "dec", thread.ThreadNo, no)
		expect("rejecting a published post", status, http.StatusConflict, out)
		status, out = asha.decide("approve", "dec", thread.ThreadNo, no)
		expect("approving a published post", status, http.StatusConflict, out)
	}
	status, out := asha.decide("reject", "other", thread.ThreadNo, bad.No)
	expect("rejecting on another board", status, http.StatusNotFound, out)
	status, out = asha.decide("reject", "nowhere", thread.ThreadNo, bad.No)
	expect("rejecting on no board", status, http.StatusNotFound, out)
	status, out = asha.decide("reject", "dec", op.ThreadNo, bad.No)
	expect("rejecting in another thread", status, http.StatusNotFound, out)
	status, out = asha.decide("reject", "dec", 0, bad.No)
	expect("rejecting in no thread", status, http.StatusBadRequest, out)
	if got, want := shown(), []int64{thread.No, published.No}; !slices.Equal(got, want) || len(h.heldQueue()) != 3 {
		t.Fatalf("the thread shows %v and %d posts wait; want %v and 3, as before", got, len(h.heldQueue()), want)
	}

	status, out = asha.decide("approve", "dec", thread.ThreadNo, good.No)
	expect("approving", status, http.StatusOK, out)
	if out["approved"] != true || out["board"] != "dec" || out["post_no"] != float64(good.No) {
		t.Errorf("approving answered %v", out)
	}
	status, out = asha.decide("reject", "dec", thread.ThreadNo, good.No)
	expect("rejecting what was just approved", status, http.StatusConflict, out)
	status, out = asha.decide("reject", "dec", thread.ThreadNo, bad.No)
	expect("rejecting", status, http.StatusOK, out)
	if out["rejected"] != true || out["thread_no"] != float64(thread.ThreadNo) {
		t.Errorf("rejecting answered %v", out)
	}
	status, out = asha.decide("approve", "dec", thread.ThreadNo, bad.No)
	expect("approving what was just rejected", status, http.StatusConflict, out)
	if got, want := shown(), []int64{thread.No, published.No, good.No}; !slices.Equal(got, want) {
		t.Errorf("the thread shows %v, want %v", got, want)
	}

	// A thread is decided by its opening post.
	status, out = asha.decide("reject", "dec", op.ThreadNo, op.No)
	expect("rejecting a held thread", status, http.StatusOK, out)
	if got := liveThreadNos(t, h, "dec"); !slices.Equal(got, []int64{thread.ThreadNo}) || len(h.heldQueue()) != 0 {
		t.Errorf("the board lists %v and %d posts wait, want the one thread and none", got, len(h.heldQueue()))
	}
}

// A rejection that arrives while an approval is under way waits for it, finds
// the post published, and leaves it alone. The approval is played by hand: it
// holds the post's row until the rejection is seen waiting for it.
func TestARejectionFindsWhatAnApprovalJustDid(t *testing.T) {
	h := modServer(t)
	h.addBoard("mrace")
	thread := h.createThread("mrace", "", "", "op")
	held := h.hold("mrace", thread.ThreadNo, "kys at the same time")
	asha := h.volunteer("Asha")

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, h.app.cfg.DatabaseURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var pid uint32
	if err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatalf("backend pid: %v", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE posts SET held_at = NULL, held_reason = '' WHERE no = $1`, held.No); err != nil {
		t.Fatalf("approve by hand: %v", err)
	}
	rejected := make(chan int, 1)
	go func() {
		status, _ := asha.decide("reject", "mrace", held.ThreadNo, held.No)
		rejected <- status
	}()
	h.waitForSpends(pid, 1)
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit the approval: %v", err)
	}
	if status := <-rejected; status != http.StatusConflict {
		t.Errorf("a rejection that met an approval: status %d, want 409", status)
	}
	if posts := fetchThread(t, h, "mrace", thread.ThreadNo).Posts; len(posts) != 2 {
		t.Errorf("the thread shows %d posts, want the approved one still there", len(posts))
	}
	if got := h.record(); len(got) != 0 {
		t.Errorf("a rejection that did nothing was recorded: %q", got)
	}
}

// Two moderators on the same posts at once, one approving and one rejecting:
// each post goes one way, for one of them, and is recorded once.
func TestTwoModeratorsOnOnePostAgreeOnWhatBecameOfIt(t *testing.T) {
	h := modServer(t)
	h.addBoard("both")
	thread := h.createThread("both", "", "", "op")
	var posts []HeldPost
	for i := range 12 {
		posts = append(posts, h.hold("both", thread.ThreadNo, fmt.Sprintf("kys times %d.", i)))
	}
	asha, ben := h.volunteer("Asha"), h.volunteer("Ben")
	approved, rejected := make([]int, len(posts)), make([]int, len(posts))
	var wg sync.WaitGroup
	for i, p := range posts {
		wg.Add(2)
		go func() {
			defer wg.Done()
			approved[i], _ = h.copyOf(asha).decide("approve", "both", p.ThreadNo, p.No)
		}()
		go func() {
			defer wg.Done()
			rejected[i], _ = h.copyOf(ben).decide("reject", "both", p.ThreadNo, p.No)
		}()
	}
	wg.Wait()

	shown := map[int64]bool{}
	for _, p := range fetchThread(t, h, "both", thread.ThreadNo).Posts {
		shown[p.No] = true
	}
	record := h.record()
	for i, p := range posts {
		place := fmt.Sprintf("/both/%d/%d", p.ThreadNo, p.No)
		wantRecord := "Asha approve " + place
		switch {
		case approved[i] == http.StatusOK && rejected[i] == http.StatusConflict:
			if !shown[p.No] {
				t.Errorf("post %d was approved and is not shown", p.No)
			}
		case rejected[i] == http.StatusOK && approved[i] == http.StatusConflict:
			wantRecord = "Ben reject " + place
			if shown[p.No] {
				t.Errorf("post %d was rejected and is shown", p.No)
			}
		default:
			t.Errorf("post %d: approving answered %d and rejecting %d, want exactly one of them to do it", p.No, approved[i], rejected[i])
			continue
		}
		var got []string
		for _, line := range record {
			if strings.HasSuffix(line, place) {
				got = append(got, line)
			}
		}
		if !slices.Equal(got, []string{wantRecord}) {
			t.Errorf("post %d is recorded as %q, want %q", p.No, got, wantRecord)
		}
	}
	if len(h.heldQueue()) != 0 {
		t.Errorf("%d posts are still waiting", len(h.heldQueue()))
	}
}

// copyOf is the same browser for another goroutine: its cookies, and a client
// of its own, whose last answer's headers nobody else writes.
func (h *harness) copyOf(v volunteer) volunteer {
	return volunteer{&client{t: v.t, base: v.base, http: v.http}}
}

/* The record --------------------------------------------------------------- */

// Every post that stops waiting leaves one entry, whichever way it was
// decided and by whom, and nothing else does.
func TestEveryDecisionIsRecordedOnce(t *testing.T) {
	h := modServer(t)
	h.addBoard("rec")
	thread := h.createThread("rec", "", "", "op")
	published := h.reply("rec", thread.ThreadNo, "", "a published reply", false)
	doomed := h.createThread("rec", "", "", "a thread the key deletes")
	var held []HeldPost
	for i := range 4 {
		held = append(held, h.hold("rec", thread.ThreadNo, fmt.Sprintf("kys for the record %d.", i)))
	}
	inDoomed := []HeldPost{h.hold("rec", doomed.ThreadNo, "kys doomed one"), h.hold("rec", doomed.ThreadNo, "kys doomed two")}
	asha, ben := h.volunteer("Asha"), h.volunteer("Ben")

	asha.decide("approve", "rec", held[0].ThreadNo, held[0].No)
	ben.decide("reject", "rec", held[1].ThreadNo, held[1].No)
	// What changes nothing is no decision.
	ben.decide("reject", "rec", held[0].ThreadNo, held[0].No)
	ben.decide("approve", "rec", held[1].ThreadNo, held[1].No)
	ben.decide("reject", "rec", thread.ThreadNo, published.No)
	// The key's decisions carry no name.
	h.approve("rec", held[2].ThreadNo, held[2].No)
	h.modAction(http.MethodDelete, fmt.Sprintf("/api/boards/rec/threads/%d/posts/%d", held[3].ThreadNo, held[3].No))
	// Deleting a published post decides nothing, and deleting a thread decides
	// whatever was waiting in it.
	h.modAction(http.MethodDelete, fmt.Sprintf("/api/boards/rec/threads/%d/posts/%d", thread.ThreadNo, published.No))
	h.modAction(http.MethodDelete, fmt.Sprintf("/api/boards/rec/threads/%d", doomed.ThreadNo))
	// And so does deleting a held thread by its opening post.
	if status, out := h.postJSON(threadsPath("rec"), map[string]any{"body": "i will shoot up the school"}); status != http.StatusAccepted {
		t.Fatalf("held thread: status %d (%v)", status, out)
	}
	op := h.heldQueue()[0]
	h.modAction(http.MethodDelete, fmt.Sprintf("/api/boards/rec/threads/%d/posts/%d", op.ThreadNo, op.No))

	entry := func(who, action string, p HeldPost) string {
		return fmt.Sprintf("%s %s /rec/%d/%d", who, action, p.ThreadNo, p.No)
	}
	want := []string{
		entry("Asha", "approve", held[0]), entry("Ben", "reject", held[1]),
		entry("", "approve", held[2]), entry("", "delete", held[3]),
		entry("", "delete", inDoomed[0]), entry("", "delete", inDoomed[1]),
		entry("", "delete", op),
	}
	if got := h.record(); !slices.Equal(got, want) {
		t.Errorf("the record is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// The record outlasts the moderator.
	var list struct {
		Moderators []ModeratorState `json:"moderators"`
	}
	h.withKey(http.MethodGet, "/api/moderators", nil, &list)
	h.withKey(http.MethodDelete, fmt.Sprintf("/api/moderators/%d", list.Moderators[0].ID), nil, nil)
	if got := h.record(); !slices.Equal(got, want) {
		t.Errorf("after a moderator was removed the record is %q, want it as it was", got)
	}
}

// The log says what was done and where; the record adds who. Neither has a
// word of the post or the rule it met, no secret is in the log or the
// database, and no moderator's name is in the log.
func TestModerationKeepsNoWordsAndNoSecrets(t *testing.T) {
	var logs syncBuffer
	h := testServerLogging(t, func(cfg *Config) { cfg.ModKey = testModKey }, &logs)
	h.addBoard("quiet")
	thread := h.createThread("quiet", "", "", "op")
	first := h.hold("quiet", thread.ThreadNo, "i will bring a gun to school tomorrow")
	second := h.hold("quiet", thread.ThreadNo, "thinspo")
	third := h.hold("quiet", thread.ThreadNo, "asl? we should talk privately")

	made := h.makeLink("Ashalata")
	asha := h.browser()
	asha.signIn(made.secret())
	home, err := url.Parse(h.base + "/api/mod/held")
	if err != nil {
		t.Fatal(err)
	}
	cookie := asha.http.Jar.Cookies(home)[0].Value
	asha.queue("?reason=threat")
	asha.decide("reject", "quiet", first.ThreadNo, first.No)
	asha.decide("approve", "quiet", second.ThreadNo, second.No)
	h.approve("quiet", third.ThreadNo, third.No)
	unused := h.makeLink("Ashalata").secret()
	h.browser().signIn("not a link")
	h.withKey(http.MethodGet, "/api/moderators", nil, nil)
	h.record()

	var stored strings.Builder
	for _, table := range []string{"mods", "mod_sessions", "mod_actions"} {
		rows, err := h.app.pool.Query(context.Background(), `SELECT r::text FROM `+table+` r`)
		if err != nil {
			t.Fatalf("read %s: %v", table, err)
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil || len(lines) == 0 {
			t.Fatalf("read %s: %q, %v; want a row at least", table, lines, err)
		}
		stored.WriteString(strings.Join(lines, "\n") + "\n")
	}
	asha.ask(http.MethodDelete, "/api/mod/session", nil, nil)
	h.withKey(http.MethodDelete, fmt.Sprintf("/api/moderators/%d", made.ID), nil, nil)

	for _, word := range []string{"gun", "thinspo", "asl", "privately", holdThreat, holdGrooming, holdSelfHarm,
		made.secret(), unused, cookie, testModKey} {
		if strings.Contains(stored.String(), word) {
			t.Errorf("the moderators' tables hold %q:\n%s", word, stored.String())
		}
		if strings.Contains(logs.String(), word) {
			t.Errorf("the log holds %q:\n%s", word, logs.String())
		}
	}
	if strings.Contains(logs.String(), "Ashalata") {
		t.Errorf("the log names a moderator:\n%s", logs.String())
	}
	if !strings.Contains(stored.String(), "Ashalata") {
		t.Error("the tables do not hold the moderator's name, so this test looked in the wrong place")
	}
	for _, action := range []string{"reject", "approve"} {
		if !strings.Contains(logs.String(), `"msg":"moderation","action":"`+action+`","board":"quiet"`) {
			t.Errorf("the log has no line for the moderator's %s:\n%s", action, logs.String())
		}
	}
}

// The nightly sweep takes out the sessions and links that have ended, the
// decisions older than the record keeps them (decisionsKeptFor), and the
// moderators removed that long ago, and leaves the rest.
func TestTheSweepForgetsOldModeration(t *testing.T) {
	h := modServer(t)
	h.addBoard("old")
	thread := h.createThread("old", "", "", "op")
	first, second := h.hold("old", thread.ThreadNo, "kys long ago"), h.hold("old", thread.ThreadNo, "kys of late")
	asha, ben := h.volunteer("Asha"), h.volunteer("Ben")
	asha.decide("approve", "old", first.ThreadNo, first.No)
	ben.decide("approve", "old", second.ThreadNo, second.No)
	h.volunteer("Cal")
	h.volunteer("Dev")
	h.makeLink("Eve")
	// Asha was removed a day too long ago, and Cal too; Dev yesterday, and Dev's
	// session is one a removal left behind.
	h.exec(`UPDATE mods SET removed_at = now() - $1::interval WHERE name IN ('Asha', 'Cal')`, decisionsKeptFor+day)
	h.exec(`UPDATE mods SET removed_at = now() - interval '1 day' WHERE name = 'Dev'`)
	h.exec(`UPDATE mod_actions SET acted_at = now() - $2::interval WHERE post_no = $1`, first.No, decisionsKeptFor+day)
	h.exec(`UPDATE mod_actions SET acted_at = now() - $2::interval WHERE post_no = $1`, second.No, decisionsKeptFor-day)
	h.exec(`UPDATE mod_sessions SET expires_at = now() - interval '1 minute' WHERE is_link`)

	names := func(query string) []string {
		t.Helper()
		rows, err := h.app.pool.Query(context.Background(), query)
		if err != nil {
			t.Fatal(err)
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	// A sweep told to stop still does this, as it still prunes the captcha's
	// spent answers.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := h.app.Sweep(ctx); err == nil {
		t.Error("a sweep told to stop before it began reported success")
	}
	if got, want := names(`SELECT name FROM mods ORDER BY id`), []string{"Ben", "Dev", "Eve"}; !slices.Equal(got, want) {
		t.Errorf("after the sweep the moderators are %q, want %q", got, want)
	}
	if got, want := names(`SELECT m.name FROM mod_sessions s JOIN mods m ON m.id = s.mod_id`), []string{"Ben"}; !slices.Equal(got, want) {
		t.Errorf("after the sweep there are sessions for %q, want %q", got, want)
	}
	if got, want := h.record(), []string{fmt.Sprintf("Ben approve /old/%d/%d", second.ThreadNo, second.No)}; !slices.Equal(got, want) {
		t.Errorf("after the sweep the record is %q, want %q", got, want)
	}

	// A decision that was on its way as its moderator was removed keeps their
	// row until it is old enough itself.
	h.exec(`UPDATE mods SET removed_at = now() - $1::interval WHERE name = 'Ben'`, decisionsKeptFor+day)
	if _, err := h.app.Sweep(context.Background()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if got, want := names(`SELECT name FROM mods ORDER BY id`), []string{"Ben", "Dev", "Eve"}; !slices.Equal(got, want) {
		t.Errorf("with a decision still kept the moderators are %q, want %q", got, want)
	}
}

/* The page ----------------------------------------------------------------- */

// modPageFile is one of the moderators' page's own files.
func modPageFile(t *testing.T, name string) string {
	t.Helper()
	body, err := fs.ReadFile(webFS(), name)
	if err != nil {
		t.Fatalf("reading %s: %v", name, err)
	}
	return string(body)
}

// The moderators' page is a document of its own, at /mod and nowhere else,
// under the site's CSP and kept away from search engines.
func TestTheModeratorsPageIsServedAtItsOwnAddress(t *testing.T) {
	page := modPageFile(t, "mod.html")
	if want := `<meta name="robots" content="noindex, nofollow" />`; !strings.Contains(page, want) {
		t.Errorf("mod.html is missing %s", want)
	}
	routes := (&App{log: slog.New(slog.NewTextHandler(io.Discard, nil))}).Routes()
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	for _, path := range []string{"/mod", "/mod/"} {
		rec := get(path)
		if rec.Code != http.StatusOK || rec.Body.String() != page {
			t.Errorf("GET %s: status %d, body %.60q; want mod.html", path, rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("GET %s: content type %q, want text/html", path, ct)
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != contentSecurityPolicy {
			t.Errorf("GET %s: CSP %q", path, got)
		}
	}
	for _, path := range []string{"/", "/mod/thread/1", "/mods", "/u/mod/"} {
		if get(path).Body.String() == page {
			t.Errorf("GET %s serves the moderators' page", path)
		}
	}
}

// A held post is a stranger's words in front of somebody who can publish them.
// mod.js puts them on the page as text and has no way to write markup at all,
// keeps nothing in the browser, and sends every request to the moderators' own
// routes, with the header they ask for.
func TestTheModeratorsPageWritesNoMarkup(t *testing.T) {
	script := withoutComments(modPageFile(t, "mod.js"))
	for _, never := range []string{
		`(?i)innerHTML|outerHTML|insertAdjacentHTML|setHTML|parseHTML|parseFromString|createContextualFragment|srcdoc|document\.write`,
		`\beval\b|\bFunction\(|\bimport\b`,
		`localStorage|sessionStorage|indexedDB|\bcaches\b|document\.cookie`,
	} {
		if found := regexp.MustCompile(never).FindString(script); found != "" {
			t.Errorf("mod.js uses %s", found)
		}
	}

	if n := strings.Count(script, "fetch("); n != 1 || !strings.Contains(script, `headers: { "`+modHeader+`": "1" }`) {
		t.Errorf("mod.js calls fetch in %d places; want one, which sends %s", n, modHeader)
	}
	paths := regexp.MustCompile("[\"`](/api/[^\"`]*)").FindAllStringSubmatch(script, -1)
	if len(paths) == 0 {
		t.Error("found no API path in mod.js; this test reads them")
	}
	for _, path := range paths {
		if !strings.HasPrefix(path[1], modCookiePath+"/") {
			t.Errorf("mod.js calls %s, which the moderators' sign-in does not open", path[1])
		}
	}
}

// What mod.js looks for is there: the parts of mod.html it fills in, a line of
// guidance for everything a post can be held or reported for, a way to reach
// every route that decides about one, and a link's secret of the length the
// server makes.
func TestTheModeratorsPageFitsTogether(t *testing.T) {
	page, script := modPageFile(t, "mod.html"), modPageFile(t, "mod.js")
	for _, part := range []struct{ used, there string }{
		{`\$\("([\w-]+)"\)`, `id="%s"`},
		{`"(view-[\w-]+)"`, `id="%s"`},
		{`(?:part|fill)\("([\w-]+)"`, `class="%s`},
		{`button\("([\w-]+)"\)`, `data-do="%s"`},
	} {
		found := regexp.MustCompile(part.used).FindAllStringSubmatch(script, -1)
		if len(found) == 0 {
			t.Errorf("nothing in mod.js matches %s; this test reads it", part.used)
		}
		for _, match := range found {
			if want := fmt.Sprintf(part.there, match[1]); !strings.Contains(page, want) {
				t.Errorf("mod.js has %s, and mod.html no %s", match[0], want)
			}
		}
	}

	// The kinds are in the order the page lists posts in. What was reported is in
	// the server's order; and what is on the site comes before what is held for
	// the same, because people are reading it.
	block := jsBlock(t, script, "const KINDS = [", "];")
	kinds := map[string][]string{}
	var order []string
	for _, match := range regexp.MustCompile(`(?m)^    (held|reported): "(\w+)",$`).FindAllStringSubmatch(block, -1) {
		kinds[match[1]] = append(kinds[match[1]], match[2])
		order = append(order, match[1]+" "+match[2])
	}
	if !slices.Equal(kinds["held"], holdReasons) {
		t.Errorf("mod.js explains the reasons %q; posts are held for %q", kinds["held"], holdReasons)
	}
	if !slices.Equal(kinds["reported"], reportCategories) {
		t.Errorf("mod.js explains the reports %q; posts are reported for %q", kinds["reported"], reportCategories)
	}
	for _, both := range []string{holdThreat, holdSelfHarm} {
		if slices.Index(order, "reported "+both) > slices.Index(order, "held "+both) {
			t.Errorf("mod.js lists a post held for %s before one that is reported for it: %q", both, order)
		}
	}
	// The urgent ones are those the server's log calls urgent, and a held threat,
	// and nothing else comes before them.
	var urgent []string
	for _, match := range regexp.MustCompile(`(?m)^    (held|reported): "(\w+)",\n    urgent: true,$`).FindAllStringSubmatch(block, -1) {
		urgent = append(urgent, match[1]+" "+match[2])
	}
	first := slices.Clone(order[:min(len(urgent), len(order))])
	want := []string{"held " + holdThreat}
	for _, category := range urgentReports {
		want = append(want, "reported "+category)
	}
	for _, list := range [][]string{urgent, first, want} {
		slices.Sort(list)
	}
	if !slices.Equal(urgent, want) || !slices.Equal(first, want) {
		t.Errorf("mod.js marks %q as urgent and lists %q first; want both to be %q", urgent, first, want)
	}
	if n := strings.Count(block, "    help: "); n != len(order) {
		t.Errorf("%d of the %d kinds in mod.js say what to do", n, len(order))
	}
	// The police may need one of these two, and only whoever holds the key can
	// see to that, so what the page says of them starts with leaving the post
	// where they will find it. One on the site is taken down first, and then
	// passed on.
	about := func(kind string) string {
		t.Helper()
		return jsBlock(t, block, "    "+kind+",\n", "  },")
	}
	for reason, serious := range map[string]string{
		holdThreat:   "Could it be real?",
		holdGrooming: "Could someone really be after a child, or is there sexual talk with or about someone under 18?",
	} {
		if about := about(`held: "` + reason + `"`); !strings.Contains(about, serious+" Leave it here, where no reader can see it, and tell whoever sent you your link straight away. ") {
			t.Errorf("mod.js does not open with leaving a post held for %q where it is, after %q:\n%s", reason, serious, about)
		}
	}
	// Nobody opens an address to see what is there: it could be child abuse.
	address := about(`held: "` + holdLink + `"`)
	for _, want := range []string{
		`help: "Don't open the address: nobody has checked what's there. If the post could be offering anything sexual about someone under 18, ` +
			`leave it here, where no reader can see it, and tell whoever sent you your link straight away. `,
		"Reject it if you don't know the site, if anyone can put files or pictures on it,",
	} {
		if !strings.Contains(address, want) {
			t.Errorf("mod.js does not say %q of a post held for a web address:\n%s", want, address)
		}
	}
	for _, category := range []string{"child_abuse", "threat", "about_me", "sexual", "contact"} {
		about := about(`reported: "` + category + `"`)
		down, tell := strings.Index(about, "ake it down"), strings.Index(about, "tell whoever sent you your link straight away")
		if down < 0 || tell < down {
			t.Errorf("mod.js does not say to take down a post reported as %q and then to pass on what could be real:\n%s", category, about)
		}
	}

	// Every card has the address of its post, whether or not readers can see it: a
	// moderator copies it for whoever has to act on the post.
	if card := jsFunction(t, script, "fillIn"); !strings.Contains(card, "part(\"context\").href = `${boardPath(post.board)}thread/${post.thread_no}#p${post.no}`;") ||
		strings.Contains(card, `part("context").hidden`) {
		t.Error("mod.js has a card without a link to the post itself")
	}

	// Each button decides what it says, each decision goes to a route there is, and
	// each route has one. None is said to delete anything, because nothing a
	// moderator does deletes a post.
	decisions := jsBlock(t, script, "const DECISIONS = {", "};")
	if found := regexp.MustCompile(`(?i)delet\w*|for good`).FindString(decisions); found != "" {
		t.Errorf("mod.js says %q of a decision, and a moderator deletes nothing:\n%s", found, decisions)
	}
	routes, err := os.ReadFile("app.go")
	if err != nil {
		t.Fatal(err)
	}
	var there, used, does []string
	for _, match := range regexp.MustCompile(`"POST /api/mod/(held|reports)/\{slug\}/\{no\}/\{post\}/([\w-]+)"`).FindAllStringSubmatch(string(routes), -1) {
		there = append(there, match[1]+" "+match[2])
	}
	for _, match := range regexp.MustCompile("(?s)label: \"([^\"]+)\".*?`/api/mod/(held|reports)/\\$\\{place\\}/([\\w-]+)`").
		FindAllStringSubmatch(decisions, -1) {
		decision := match[2] + " " + match[3]
		does = append(does, match[1]+": "+decision)
		if !slices.Contains(used, decision) {
			used = append(used, decision)
		}
	}
	if want := []string{"Approve: held approve", "Reject: held reject", "Leave it up: reports keep", "Put it back: reports keep",
		"Take it down: reports take-down", "Put it back: held put-back"}; !slices.Equal(does, want) {
		t.Errorf("the buttons of mod.js decide %q, want %q", does, want)
	}
	slices.Sort(there)
	slices.Sort(used)
	if len(there) != 5 || !slices.Equal(used, there) {
		t.Errorf("mod.js decides through %q; the server's routes are %q", used, there)
	}

	if want := fmt.Sprintf(`/[0-9a-f]{%d}/`, 2*modSecretBytes); !strings.Contains(script, want) {
		t.Errorf("mod.js no longer looks for a link's secret with %s", want)
	}
}

// The button that decides stands where the one that only asked stood, so it takes
// no press for a moment after it is drawn: a double press would decide the post.
func TestADoublePressDecidesNothing(t *testing.T) {
	script := modPageFile(t, "mod.js")
	inOrder(t, "a card", squash(withoutComments(jsFunction(t, script, "cardFor"))),
		"decision = decisionsFor(now)[choice.dataset.do]; askedAt = performance.now();",
		`button("confirm").addEventListener("click", async () => { if (performance.now() - askedAt < SETTLE_MS) return;`,
		`await call("POST", decision.path(place));`)
	if !strings.Contains(script, "\nconst SETTLE_MS = 500;\n") {
		t.Error("mod.js no longer waits half a second before a decision can be pressed")
	}
}

// Nobody is told to keep a copy of a post, or to describe one to somebody else:
// having some of them is a crime, and the post's own address is enough.
func TestModeratorsAreToldToCopyNoPost(t *testing.T) {
	page := squash(modPageFile(t, "mod.html"))
	const never = "Never copy a post or take a picture of it: the link at the top of it is enough."
	if !strings.Contains(page, never) {
		t.Errorf("mod.html does not say %q", never)
	}
	for name, text := range map[string]string{
		"mod.html": strings.Replace(page, never, "", 1),
		"mod.js":   squash(withoutComments(modPageFile(t, "mod.js"))),
	} {
		if found := regexp.MustCompile(`(?i)\bscreen ?(?:shot|grab)|\bphoto|\bpicture of (?:it|the post)\b|\b(?:keep|save|copy|send|download)\b[^.]{0,30}\b(?:copy|post|words)\b`).
			FindString(text); found != "" {
			t.Errorf("%s says %q, and may have a moderator keep a copy of a post", name, found)
		}
	}
	if about := jsBlock(t, modPageFile(t, "mod.js"), "    reported: \"child_abuse\",\n", "  },"); !strings.Contains(about,
		"Give them the link at the top of the post, and don't describe it.") {
		t.Errorf("mod.js does not say what to pass on about a post reported as child abuse:\n%s", about)
	}
}

// The page says how long a moderator can undo a removal, how long a removed post
// is kept and how long the record of who decided what is, as the server has them.
func TestTheModeratorsPageSaysHowLongEverythingIsKept(t *testing.T) {
	inDays := func(d time.Duration) string { return fmt.Sprintf("%d days", int(d/day)) }
	script, page := withoutComments(modPageFile(t, "mod.js")), modPageFile(t, "mod.html")
	flat := strings.Join(strings.Fields(page), " ")
	for _, sentence := range []string{
		"You can put one back for " + inDays(undoFor) + " after it was removed.",
		"It is kept for " + inDays(removedKeptFor) + " in all,",
		"What you decide is recorded with your name, and kept for " + inDays(decisionsKeptFor) + ".",
	} {
		if !strings.Contains(flat, sentence) {
			t.Errorf("mod.html does not say %q", sentence)
		}
	}
	if n := strings.Count(script, "? You can undo that for "+inDays(undoFor)+".`"); n != 2 {
		t.Errorf("mod.js says in %d questions that a removal can be undone for %s, want both", n, inDays(undoFor))
	}
	// mod.js speaks of undoing alone. A sign-in lasts 30 days, which mod.html says
	// as well.
	for _, c := range []struct {
		name, text string
		known      []string
	}{
		{"mod.js", script, []string{inDays(undoFor)}},
		{"mod.html", page, []string{inDays(undoFor), inDays(removedKeptFor), inDays(decisionsKeptFor), "30 days"}},
	} {
		for _, said := range regexp.MustCompile(`\d+\s+days`).FindAllString(c.text, -1) {
			if !slices.Contains(c.known, strings.Join(strings.Fields(said), " ")) {
				t.Errorf("%s says %q, which is none of %q", c.name, said, c.known)
			}
		}
	}
}
