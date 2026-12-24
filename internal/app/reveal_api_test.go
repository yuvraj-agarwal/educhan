package app

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

// revealServer is a server with the reveal on, and a board that offers it.
func revealServer(t *testing.T) *verifyHarness {
	t.Helper()
	h := verifyServer(t, func(cfg *Config) { cfg.RevealsEnabled = true })
	h.addBoard("meet")
	h.exec(`UPDATE boards SET reveals = true WHERE slug = 'meet'`)
	return h
}

// revealer is one person's browser in one thread.
type revealer struct {
	*verifyHarness
	board      string
	thread     int64
	email      string
	credential string
	token      string
	key        *ecdh.PrivateKey
	id         string
}

// revealer verifies an address and posts in the thread with the badge, so they
// can take part in a reveal there.
func (h *verifyHarness) revealer(board string, thread int64, email string) *revealer {
	h.t.Helper()
	p := &revealer{verifyHarness: h, board: board, thread: thread, email: email, key: revealKey(h.t)}
	p.credential = h.verify(email).Credential
	p.newToken()
	p.id = p.post(true)
	return p
}

// apart gives p a client of their own, since the harness's keeps each answer's
// headers and two requests at once would both write them.
func (p *revealer) apart() *revealer {
	own, c := *p, *p.client
	own.verifyHarness = &verifyHarness{harness: &harness{client: &c, app: p.app}, mail: p.mail}
	return &own
}

func (p *revealer) newToken() {
	p.t.Helper()
	token, err := randomToken()
	if err != nil {
		p.t.Fatalf("make a token: %v", err)
	}
	p.token = token
}

// post replies in the thread and returns the ID the reply shows.
func (p *revealer) post(badge bool) string {
	p.t.Helper()
	var out createdPost
	if status := p.postWithCredential(p.credential, fmt.Sprintf("/api/boards/%s/threads/%d/posts", p.board, p.thread),
		map[string]any{"body": "hello", "badge": badge}, &out); status != http.StatusCreated {
		p.t.Fatalf("post: status %d (%s)", status, out.Error)
	}
	for _, post := range fetchThread(p.t, p.harness, p.board, p.thread).Posts {
		if post.No == out.No {
			return post.PosterID
		}
	}
	p.t.Fatalf("post %d is not in the thread", out.No)
	return ""
}

type revealAnswer struct {
	RevealState
	Error      string `json:"error"`
	Reason     string `json:"reveal"`
	Credential string `json:"credential"`
	RetryAfter int    `json:"retry_after"`
}

func (p *revealer) path(step string) string {
	path := fmt.Sprintf("/api/boards/%s/threads/%d/reveal", p.board, p.thread)
	if step != "" {
		path += "/" + step
	}
	return path
}

// step sends one step, with the credential only where the page sends it.
func (p *revealer) step(step string, body map[string]any) (int, revealAnswer) {
	p.t.Helper()
	header := http.Header{}
	header.Set(revealTokenHeader, p.token)
	if step == "open" || step == "ask" || step == "agree" {
		header.Set(credentialHeader, p.credential)
	}
	var out revealAnswer
	return p.postWithHeaders(header, p.path(step), body, &out), out
}

func (p *revealer) mustStep(step string, body map[string]any) revealAnswer {
	p.t.Helper()
	status, out := p.step(step, body)
	if status != http.StatusOK {
		p.t.Fatalf("%s: status %d (%s)", step, status, out.Error)
	}
	return out
}

func (p *revealer) refused(step string, body map[string]any, wantStatus int, wantReason string) revealAnswer {
	p.t.Helper()
	status, out := p.step(step, body)
	if status != wantStatus || out.Reason != wantReason {
		p.t.Errorf("%s = %d %q (%s), want %d %q", step, status, out.Reason, out.Error, wantStatus, wantReason)
	}
	return out
}

func (p *revealer) state() revealAnswer {
	p.t.Helper()
	req, err := http.NewRequest(http.MethodGet, p.base+p.path(""), nil)
	if err != nil {
		p.t.Fatalf("build request: %v", err)
	}
	req.Header.Set(revealTokenHeader, p.token)
	var out revealAnswer
	if status := p.send(req, &out); status != http.StatusOK {
		p.t.Fatalf("read the state: status %d (%s)", status, out.Error)
	}
	return out
}

func (p *revealer) openBody(shows string) map[string]any {
	return map[string]any{"adult": true, "shows": shows, "key": p.key.PublicKey().Bytes()}
}

func (p *revealer) askBody(to *revealer, shows string, details map[string]any) map[string]any {
	body := p.openBody(shows)
	body["to"] = to.id
	for k, v := range details {
		body[k] = v
	}
	return body
}

func agreeBody(to *revealer, shows string, details map[string]any) map[string]any {
	body := map[string]any{"adult": true, "shows": shows, "to": to.id}
	for k, v := range details {
		body[k] = v
	}
	return body
}

// read opens what from has shown p, failing the test unless there is exactly
// one reveal and p's key opens it.
func (p *revealer) read(from *revealer) revealDetails {
	p.t.Helper()
	revealed := p.state().Revealed
	if len(revealed) != 1 || revealed[0].PosterID != from.id {
		p.t.Fatalf("revealed = %+v, want one from %s", revealed, from.id)
	}
	details, err := openSealed(p.key, revealed[0].Sealed, revealContext(p.board, p.thread, from.id, p.id))
	if err != nil {
		p.t.Fatalf("open what was shown: %v", err)
	}
	return details
}

// twoRevealers is a thread with two people in it who could reveal themselves.
func twoRevealers(t *testing.T) (*revealer, *revealer) {
	t.Helper()
	h := revealServer(t)
	thread := h.createThread("meet", "", "", "anyone else here?").ThreadNo
	return h.revealer("meet", thread, "ana@iitb.ac.in"), h.revealer("meet", thread, "ben@iitb.ac.in")
}

func name(n string) map[string]any { return map[string]any{"name": n} }

func openInThread(t *testing.T, h *harness, board string, thread int64) []OpenReveal {
	t.Helper()
	detail := fetchThread(t, h, board, thread)
	if detail.Reveal == nil {
		t.Fatal("the thread does not say who is open to a reveal")
	}
	return detail.Reveal.Open
}

/* The reveal itself --------------------------------------------------------- */

// The whole of it: nobody sees anything until both have agreed, and then each
// sees what the other showed.
func TestMutualRevealHappyPath(t *testing.T) {
	ana, ben := twoRevealers(t)

	if open := openInThread(t, ana.harness, "meet", ana.thread); len(open) != 0 {
		t.Fatalf("open before anybody opened = %+v", open)
	}
	opened := ana.mustStep("open", ana.openBody(revealBoth))
	if opened.PosterID != ana.id || opened.Shows != revealBoth {
		t.Errorf("after opening the state is %+v, want ID %s open to %q", opened.RevealState, ana.id, revealBoth)
	}
	if open := openInThread(t, ana.harness, "meet", ana.thread); !reflect.DeepEqual(open, []OpenReveal{{ana.id, revealBoth}}) {
		t.Errorf("open in the thread = %+v, want only %s", open, ana.id)
	}

	asked := ben.mustStep("ask", ben.askBody(ana, revealBoth, map[string]any{"name": "Ben Rao", "address": "Ben+chan@iitb.ac.in"}))
	if len(asked.Outgoing) != 1 || asked.Outgoing[0].PosterID != ana.id || asked.Outgoing[0].Status != revealWaiting {
		t.Fatalf("after asking the state is %+v, want one request waiting", asked.RevealState)
	}
	if asked.Shows != "" {
		t.Errorf("asking opened Ben to requests of his own: %q", asked.Shows)
	}

	// Ana sees who is asking and for what, and nothing of what Ben sent.
	waiting := ana.state()
	if len(waiting.Incoming) != 1 || waiting.Incoming[0].PosterID != ben.id ||
		waiting.Incoming[0].Badge != "IIT Bombay" || waiting.Incoming[0].Shows != revealBoth {
		t.Fatalf("waiting for Ana: %+v, want Ben's request", waiting.Incoming)
	}
	if len(waiting.Revealed) != 0 {
		t.Fatalf("Ana has been shown %+v before agreeing", waiting.Revealed)
	}
	var raw bytes.Buffer
	for _, p := range []*revealer{ana, ben} {
		_, body := p.fetchState()
		raw.Write(body)
	}
	if strings.Contains(raw.String(), "sealed") {
		t.Errorf("sealed details were sent before both agreed: %s", raw.String())
	}

	ana.mustStep("agree", agreeBody(ben, revealBoth, map[string]any{"name": "Ana Sharma", "address": "ana@iitb.ac.in"}))
	if got, want := ana.read(ben), (revealDetails{"Ben Rao", "ben@iitb.ac.in"}); got != want {
		t.Errorf("Ana was shown %+v, want %+v, the mailbox without its tag", got, want)
	}
	if got, want := ben.read(ana), (revealDetails{"Ana Sharma", "ana@iitb.ac.in"}); got != want {
		t.Errorf("Ben was shown %+v, want %+v", got, want)
	}
	if left := ben.state(); len(left.Outgoing) != 0 || len(left.Incoming) != 0 {
		t.Errorf("Ben still has requests after the reveal: %+v", left.RevealState)
	}
}

// fetchState is state with the body as it was sent.
func (p *revealer) fetchState() (*http.Response, []byte) {
	return p.fetch(p.path(""), http.Header{http.CanonicalHeaderKey(revealTokenHeader): {p.token}})
}

// The person who asked cannot tell a no from silence: not in what they are
// sent, and not in what happens when they take the request back.
func TestDecliningIsNotToldApartFromSilence(t *testing.T) {
	ana, ben := twoRevealers(t)
	cleo := ana.revealer("meet", ana.thread, "cleo@iitb.ac.in")
	ana.mustStep("open", ana.openBody(revealName))
	cleo.mustStep("open", cleo.openBody(revealName))

	ben.mustStep("ask", ben.askBody(ana, revealName, name("Ben Rao")))
	ben.mustStep("ask", ben.askBody(cleo, revealName, name("Ben Rao")))
	declined := ana.mustStep("decline", map[string]any{"to": ben.id})
	if len(declined.Incoming) != 0 {
		t.Errorf("a declined request is still waiting for Ana: %+v", declined.Incoming)
	}

	// What Ben is sent about each, but for whose ID it is.
	about := func(id string) RevealRequest {
		t.Helper()
		for _, req := range ben.state().Outgoing {
			if req.PosterID == id {
				req.PosterID = ""
				return req
			}
		}
		t.Fatalf("Ben's request to %s is gone", id)
		return RevealRequest{}
	}
	if no, silence := about(ana.id), about(cleo.id); no != silence || no.Status != revealWaiting {
		t.Errorf("declined reads %+v and unanswered %+v, want both waiting", no, silence)
	}
	ben.exec(`UPDATE reveal_requests SET expires_at = date_trunc('day', now())`)
	if no, silence := about(ana.id), about(cleo.id); no != silence || no.Status != revealNoAnswer {
		t.Errorf("past its day, declined reads %+v and unanswered %+v, want both unanswered", no, silence)
	}
	ben.exec(`UPDATE reveal_requests SET expires_at = date_trunc('day', now()) + interval '3 days'`)
	for _, to := range []*revealer{ana, cleo} {
		ben.mustStep("withdraw", map[string]any{"to": to.id})
	}
	if no, silence := about(ana.id), about(cleo.id); no != silence || no.Status != revealWithdrawn {
		t.Errorf("withdrawn, declined reads %+v and unanswered %+v, want both withdrawn", no, silence)
	}

	// And neither can be asked again, for the same reason in the same words.
	for _, to := range []*revealer{ana, cleo} {
		ben.refused("ask", ben.askBody(to, revealName, name("Ben Rao")), http.StatusConflict, "asked")
	}
	if n := ben.countSealed(); n != 0 {
		t.Errorf("%d requests still hold sealed details after ending without a yes", n)
	}
}

func (h *harness) countSealed() int {
	h.t.Helper()
	var n int
	if err := h.app.pool.QueryRow(context.Background(), `SELECT count(*) FROM reveal_requests
		WHERE sealed_for_asked IS NOT NULL OR sealed_for_asker IS NOT NULL`).Scan(&n); err != nil {
		h.t.Fatalf("count sealed details: %v", err)
	}
	return n
}

// A request past its day can be neither agreed to nor seen, and one that was
// agreed stops being served, before any sweep has run.
func TestRevealsRunOut(t *testing.T) {
	ana, ben := twoRevealers(t)
	ana.mustStep("open", ana.openBody(revealName))
	ben.mustStep("ask", ben.askBody(ana, revealName, name("Ben Rao")))

	ana.exec(`UPDATE reveal_requests SET expires_at = date_trunc('day', now())`)
	if waiting := ana.state().Incoming; len(waiting) != 0 {
		t.Errorf("a request past its day is still waiting: %+v", waiting)
	}
	ana.refused("agree", agreeBody(ben, revealName, name("Ana Sharma")), http.StatusConflict, "gone")

	ana.exec(`UPDATE reveal_requests SET expires_at = date_trunc('day', now()) + interval '3 days'`)
	ana.mustStep("agree", agreeBody(ben, revealName, name("Ana Sharma")))
	ana.exec(`UPDATE reveal_requests SET expires_at = date_trunc('day', now())`)
	for _, p := range []*revealer{ana, ben} {
		if got := p.state().Revealed; len(got) != 1 || got[0].Sealed != nil {
			t.Errorf("past its day %s is sent %+v, want the reveal without its details", p.id, got)
		}
	}
}

// Each window ends on a UTC midnight, so the one date kept says only the day.
func TestRevealDatesAreMidnights(t *testing.T) {
	ana, ben := twoRevealers(t)
	ana.mustStep("open", ana.openBody(revealName))
	within := func(what string, until time.Time, window time.Duration) {
		t.Helper()
		if until.UTC().Truncate(24*time.Hour) != until.UTC() {
			t.Errorf("%s runs out at %v, want a UTC midnight", what, until)
		}
		if left := time.Until(until); left < window-time.Minute || left > window+24*time.Hour {
			t.Errorf("%s runs out in %v, want %v and at most a day more", what, left, window)
		}
	}
	asked := ben.mustStep("ask", ben.askBody(ana, revealName, name("Ben Rao")))
	within("a request", asked.Outgoing[0].Until, revealAskWindow)
	agreed := ana.mustStep("agree", agreeBody(ben, revealName, name("Ana Sharma")))
	within("a reveal", agreed.Revealed[0].Until, revealShowWindow)
}

/* Guardrails ---------------------------------------------------------------- */

func TestRevealNeedsTheBoxTicked(t *testing.T) {
	ana, ben := twoRevealers(t)
	untick := func(body map[string]any) map[string]any { delete(body, "adult"); return body }

	ana.refused("open", untick(ana.openBody(revealName)), http.StatusForbidden, "")
	ana.mustStep("open", ana.openBody(revealName))
	ben.refused("ask", untick(ben.askBody(ana, revealName, name("Ben Rao"))), http.StatusForbidden, "")
	ben.mustStep("ask", ben.askBody(ana, revealName, name("Ben Rao")))
	ana.refused("agree", untick(agreeBody(ben, revealName, name("Ana Sharma"))), http.StatusForbidden, "")
	if got := ben.state().Revealed; len(got) != 0 {
		t.Errorf("a reveal went ahead without the box: %+v", got)
	}
}

// Opening, asking and agreeing each need a badge that is good now, and the
// token alone gets nowhere.
func TestRevealNeedsAGoodCredential(t *testing.T) {
	ana, ben := twoRevealers(t)
	ana.mustStep("open", ana.openBody(revealName))
	ben.mustStep("ask", ben.askBody(ana, revealName, name("Ben Rao")))

	good := ana.credential
	for what, tc := range map[string]struct{ credential, state string }{
		"none":   {"", credentialMissing},
		"forged": {good + "x", credentialMissing},
	} {
		ana.credential = tc.credential
		for step, body := range map[string]map[string]any{
			"open":  ana.openBody(revealName),
			"ask":   ana.askBody(ben, revealName, name("Ana Sharma")),
			"agree": agreeBody(ben, revealName, name("Ana Sharma")),
		} {
			if status, out := ana.step(step, body); status != http.StatusForbidden || out.Credential != tc.state {
				t.Errorf("%s with a credential that is %s = %d %q, want 403 %q", step, what, status, out.Credential, tc.state)
			}
		}
	}

	// Verifying again retires the first credential, and with it the ID the
	// request was made to.
	ana.credential = good
	ana.verify(ana.email)
	if status, out := ana.step("agree", agreeBody(ben, revealName, name("Ana Sharma"))); status != http.StatusForbidden || out.Credential != credentialRevoked {
		t.Errorf("agree with a retired credential = %d %q, want 403 revoked", status, out.Credential)
	}
	if got := ben.state().Revealed; len(got) != 0 {
		t.Errorf("a reveal went ahead: %+v", got)
	}
}

// Only somebody whose badged post is in the thread can take part, and only
// while it still is.
func TestRevealNeedsABadgedPostInTheThread(t *testing.T) {
	ana, ben := twoRevealers(t)
	lurker := &revealer{verifyHarness: ana.verifyHarness, board: ana.board, thread: ana.thread, key: revealKey(t)}
	lurker.credential = ana.verify("lena@iitb.ac.in").Credential
	lurker.newToken()
	ana.mustStep("open", ana.openBody(revealName))

	lurker.refused("open", lurker.openBody(revealName), http.StatusForbidden, "no_post")
	lurker.refused("ask", lurker.askBody(ana, revealName, name("Lena")), http.StatusForbidden, "no_post")
	lurker.post(false)
	lurker.refused("open", lurker.openBody(revealName), http.StatusForbidden, "no_post")

	// Ana's posts go, as a moderator would take them down, and with them her
	// place: nobody is told she is open, and nobody can ask.
	ben.mustStep("ask", ben.askBody(ana, revealName, name("Ben Rao")))
	cleo := ana.revealer("meet", ana.thread, "cleo@iitb.ac.in")
	ana.exec(`DELETE FROM posts WHERE poster_id = $1`, ana.id)
	if open := openInThread(t, ana.harness, "meet", ana.thread); len(open) != 0 {
		t.Errorf("open after her posts went = %+v, want nobody", open)
	}
	cleo.refused("ask", cleo.askBody(ana, revealName, name("Cleo")), http.StatusConflict, "not_open")
	ana.refused("agree", agreeBody(ben, revealName, name("Ana Sharma")), http.StatusConflict, "gone")
}

func TestRevealAsksOnlyWhoIsOpen(t *testing.T) {
	ana, ben := twoRevealers(t)
	ask := func() map[string]any { return ben.askBody(ana, revealName, name("Ben Rao")) }

	ben.refused("ask", ask(), http.StatusConflict, "not_open")
	ana.mustStep("open", ana.openBody(revealName))
	closed := ana.mustStep("close", nil)
	if closed.Shows != "" {
		t.Errorf("after closing Ana still offers %q", closed.Shows)
	}
	if open := openInThread(t, ana.harness, "meet", ana.thread); len(open) != 0 {
		t.Errorf("open after closing = %+v", open)
	}
	ben.refused("ask", ask(), http.StatusConflict, "not_open")

	// Closing stops new requests and leaves the ones already waiting.
	ana.mustStep("open", ana.openBody(revealName))
	ben.mustStep("ask", ask())
	if left := ana.mustStep("close", nil); len(left.Incoming) != 1 {
		t.Errorf("closing dropped the request already waiting: %+v", left.RevealState)
	}
	ana.mustStep("agree", agreeBody(ben, revealName, name("Ana Sharma")))
	if got := ben.read(ana); got.Name != "Ana Sharma" {
		t.Errorf("Ben was shown %+v", got)
	}

	ben.refused("ask", ben.askBody(&revealer{id: "zzzzzzzz"}, revealName, name("Ben Rao")), http.StatusConflict, "not_open")
	if status, _ := ana.step("ask", ana.askBody(ana, revealName, name("Ana Sharma"))); status != http.StatusBadRequest {
		t.Errorf("asking yourself = %d, want 400", status)
	}
}

// Both sides show the same thing, and it is what each of them was told: a
// choice changed in between stops the step rather than showing more or less.
func TestRevealShowsWhatBothWereTold(t *testing.T) {
	ana, ben := twoRevealers(t)
	ana.mustStep("open", ana.openBody(revealName))
	stale := ben.askBody(ana, revealName, name("Ben Rao"))
	ana.mustStep("open", ana.openBody(revealAddress))
	ben.refused("ask", stale, http.StatusConflict, "changed")

	ben.mustStep("ask", ben.askBody(ana, revealAddress, map[string]any{"address": ben.email}))
	ana.refused("agree", agreeBody(ben, revealName, name("Ana Sharma")), http.StatusConflict, "changed")
	// What the request was made for holds, whatever Ana offers others since.
	ana.mustStep("open", ana.openBody(revealName))
	ana.mustStep("agree", agreeBody(ben, revealAddress, map[string]any{"address": ana.email}))
	if got, want := ben.read(ana), (revealDetails{Address: ana.email}); got != want {
		t.Errorf("Ben was shown %+v, want %+v", got, want)
	}

	cleo := ana.revealer("meet", ana.thread, "cleo@iitb.ac.in")
	for what, body := range map[string]map[string]any{
		"no name":              cleo.askBody(ana, revealName, nil),
		"more than was agreed": cleo.askBody(ana, revealName, map[string]any{"name": "Cleo", "address": cleo.email}),
		"a word for nothing":   cleo.askBody(ana, "phone", name("Cleo")),
		"a message":            cleo.askBody(ana, revealName, map[string]any{"name": "Cleo", "message": "hey"}),
		"no key": func() map[string]any {
			b := cleo.askBody(ana, revealName, name("Cleo"))
			delete(b, "key")
			return b
		}(),
		"a key off the curve": func() map[string]any {
			b := cleo.askBody(ana, revealName, name("Cleo"))
			key := append([]byte{}, cleo.key.PublicKey().Bytes()...)
			key[64] ^= 1
			b["key"] = key
			return b
		}(),
		"a made-up ID": func() map[string]any {
			b := cleo.askBody(ana, revealName, name("Cleo"))
			b["to"] = "Not an ID"
			return b
		}(),
	} {
		if status, out := cleo.step("ask", body); status != http.StatusBadRequest {
			t.Errorf("asking with %s = %d (%s), want 400", what, status, out.Error)
		}
	}
}

// Somebody already asked has an answer to give, not a request to make.
func TestRevealTakesOneRequestBetweenTwoPeople(t *testing.T) {
	ana, ben := twoRevealers(t)
	ana.mustStep("open", ana.openBody(revealName))
	ben.mustStep("open", ben.openBody(revealName))
	ben.mustStep("ask", ben.askBody(ana, revealName, name("Ben Rao")))

	ben.refused("ask", ben.askBody(ana, revealName, name("Ben Rao")), http.StatusConflict, "asked")
	ana.refused("ask", ana.askBody(ben, revealName, name("Ana Sharma")), http.StatusConflict, "asked_you")
	// Having said no, Ana may still ask Ben herself later. That Ben said
	// nothing about having been declined is the point of the design: he learns
	// only that she is now asking.
	ana.mustStep("decline", map[string]any{"to": ben.id})
	ana.mustStep("ask", ana.askBody(ben, revealName, name("Ana Sharma")))
	ben.mustStep("agree", agreeBody(ana, revealName, name("Ben Rao")))
	if got := ana.read(ben); got.Name != "Ben Rao" {
		t.Errorf("Ana was shown %+v", got)
	}
	ben.refused("agree", agreeBody(ana, revealName, name("Ben Rao")), http.StatusConflict, "agreed")
	ana.refused("withdraw", map[string]any{"to": ben.id}, http.StatusConflict, "agreed")
	ben.refused("decline", map[string]any{"to": ana.id}, http.StatusConflict, "gone")
}

// An address is shown only if the badge was issued to it, and a borrowed
// credential cannot be used to guess whose it is.
func TestRevealedAddressIsTheBadgesOwn(t *testing.T) {
	ana, ben := twoRevealers(t)
	ana.mustStep("open", ana.openBody(revealAddress))
	guess := func(address string) map[string]any {
		return ben.askBody(ana, revealAddress, map[string]any{"address": address})
	}
	for i := 0; i < revealAddressLimit; i++ {
		// Ana's own, which has a badge, is as wrong for Ben as one with none.
		address := []string{ana.email, "nobody@iitb.ac.in"}[i%2]
		out := ben.refused("ask", guess(address), http.StatusForbidden, "address")
		if strings.Contains(out.Error, "@") {
			t.Errorf("the refusal repeats the address: %q", out.Error)
		}
	}
	if status, out := ben.step("ask", guess(ben.email)); status != http.StatusTooManyRequests || out.RetryAfter <= 0 {
		t.Errorf("after %d wrong addresses = %d retry %d, want 429 with a wait", revealAddressLimit, status, out.RetryAfter)
	}
	// The limit is the credential's, not the site's, and right answers do not
	// count towards it.
	for i := 0; i < revealAddressLimit+1; i++ {
		p := ana.revealer("meet", ana.thread, fmt.Sprintf("p%d@iitb.ac.in", i))
		p.mustStep("ask", p.askBody(ana, revealAddress, map[string]any{"address": p.email}))
		if status, out := ana.step("agree", agreeBody(p, revealAddress, map[string]any{"address": ana.email})); status != http.StatusOK {
			t.Fatalf("agree %d with the right address = %d (%s)", i, status, out.Error)
		}
	}
}

func TestRevealStepsAreLimited(t *testing.T) {
	ana, ben := twoRevealers(t)
	for i := 0; i < revealStepLimit; i++ {
		ana.mustStep("open", ana.openBody(revealName))
	}
	if status, out := ana.step("open", ana.openBody(revealName)); status != http.StatusTooManyRequests || out.RetryAfter <= 0 {
		t.Errorf("step %d = %d retry %d, want 429 with a wait", revealStepLimit+1, status, out.RetryAfter)
	}
	// Taking something back is never held up, and nobody else is.
	ana.mustStep("close", nil)
	ben.mustStep("open", ben.openBody(revealName))
}

// A thread nobody can reply to takes no new reveals, but what was already asked
// can still be answered.
func TestRevealsFollowTheThread(t *testing.T) {
	ana, ben := twoRevealers(t)
	cleo := ana.revealer("meet", ana.thread, "cleo@iitb.ac.in")
	ana.mustStep("open", ana.openBody(revealName))
	ben.mustStep("ask", ben.askBody(ana, revealName, name("Ben Rao")))
	cleo.mustStep("ask", cleo.askBody(ana, revealName, name("Cleo")))

	ana.exec(`UPDATE threads SET locked = true WHERE no = $1`, ana.thread)
	if open := openInThread(t, ana.harness, "meet", ana.thread); len(open) != 0 {
		t.Errorf("a locked thread lists %+v as open", open)
	}
	if status, _ := cleo.step("open", cleo.openBody(revealName)); status != http.StatusForbidden {
		t.Errorf("open in a locked thread = %d, want 403", status)
	}
	ana.mustStep("agree", agreeBody(ben, revealName, name("Ana Sharma")))

	ana.exec(`UPDATE threads SET locked = false WHERE no = $1`, ana.thread)
	ana.archiveThread("meet", ana.thread, time.Minute)
	if status, _ := cleo.step("ask", cleo.askBody(ana, revealName, name("Cleo"))); status != http.StatusForbidden {
		t.Errorf("ask in an archived thread = %d, want 403", status)
	}
	ana.mustStep("decline", map[string]any{"to": cleo.id})

	ana.exec(`DELETE FROM threads WHERE no = $1`, ana.thread)
	for _, table := range []string{"reveal_parties", "reveal_requests"} {
		if n := ana.countRows(table); n != 0 {
			t.Errorf("%s keeps %d rows of a deleted thread", table, n)
		}
	}
}

/* Tokens -------------------------------------------------------------------- */

// The token is what finds somebody's reveals, so it opens only their own, only
// in its thread, and cannot be another person's.
func TestRevealTokenOpensOnlyItsOwn(t *testing.T) {
	ana, ben := twoRevealers(t)
	ana.mustStep("open", ana.openBody(revealName))
	ben.mustStep("ask", ben.askBody(ana, revealName, name("Ben Rao")))

	get := func(p *revealer, token string) (int, revealAnswer) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, p.base+p.path(""), nil)
		if err != nil {
			t.Fatalf("build request: %v", err)
		}
		if token != "" {
			req.Header.Set(revealTokenHeader, token)
		}
		var out revealAnswer
		return p.send(req, &out), out
	}
	stranger, err := randomToken()
	if err != nil {
		t.Fatal(err)
	}
	if status, out := get(ana, stranger); status != http.StatusNotFound || out.Reason != "unknown" {
		t.Errorf("a token nobody holds = %d %q, want 404 unknown", status, out.Reason)
	}
	for _, malformed := range []string{"", "short", ana.credential, strings.Repeat("=", posterKeyLen)} {
		if status, _ := get(ana, malformed); status != http.StatusBadRequest {
			t.Errorf("token %q = %d, want 400", malformed, status)
		}
	}
	elsewhere := *ana
	elsewhere.thread = ana.createThread("meet", "", "", "another thread").ThreadNo
	if status, _ := get(&elsewhere, ana.token); status != http.StatusNotFound {
		t.Errorf("Ana's token in another thread = %d, want 404", status)
	}

	// Nobody can take a step with somebody else's token, and taking a place
	// with one already in use is refused rather than handing the place over.
	mallory := ana.revealer("meet", ana.thread, "mal@iitb.ac.in")
	mallory.token = ana.token
	mallory.refused("open", mallory.openBody(revealName), http.StatusConflict, "token")
	ana.token = ben.token
	ana.refused("agree", agreeBody(ben, revealName, name("Ana Sharma")), http.StatusConflict, "gone")
}

// A browser that has lost its key comes back with another. What was sealed to
// the old one is of no use to anybody, so it goes, and new requests are sealed
// to the new one.
func TestRevealSurvivesALostKey(t *testing.T) {
	ana, ben := twoRevealers(t)
	cleo := ana.revealer("meet", ana.thread, "cleo@iitb.ac.in")
	ana.mustStep("open", ana.openBody(revealName))
	ben.mustStep("ask", ben.askBody(ana, revealName, name("Ben Rao")))

	ana.newToken()
	ana.key = revealKey(t)
	back := ana.mustStep("open", ana.openBody(revealName))
	if len(back.Incoming) != 0 {
		t.Errorf("a request sealed to the lost key is still waiting: %+v", back.Incoming)
	}
	if n := ana.countSealed(); n != 0 {
		t.Errorf("%d requests keep details nobody can open", n)
	}
	if got := ben.state().Outgoing; len(got) != 1 || got[0].Status != revealWaiting {
		t.Errorf("Ben is told %+v, want only that his request waits", got)
	}

	cleo.mustStep("ask", cleo.askBody(ana, revealName, name("Cleo")))
	ana.mustStep("agree", agreeBody(cleo, revealName, name("Ana Sharma")))
	if got := ana.read(cleo); got.Name != "Cleo" {
		t.Errorf("Ana was shown %+v", got)
	}
}

/* Switches ------------------------------------------------------------------ */

func TestRevealIsOffUnlessSwitchedOn(t *testing.T) {
	for what, tune := range map[string]func(*Config){
		"by default":           nil,
		"without verification": func(cfg *Config) { cfg.RevealsEnabled, cfg.VerifySecret = true, "" },
	} {
		t.Run(what, func(t *testing.T) {
			h := verifyServer(t, tune)
			h.addBoard("meet")
			h.exec(`UPDATE boards SET reveals = true WHERE slug = 'meet'`)
			assertNoReveals(t, h, "meet", false)
		})
	}
	t.Run("on a board without it", func(t *testing.T) {
		h := revealServer(t)
		h.addBoard("plain")
		assertNoReveals(t, h, "plain", true)
	})
}

func assertNoReveals(t *testing.T, h *verifyHarness, board string, site bool) {
	t.Helper()
	var info Site
	h.get("/api/site", &info)
	if info.Reveals != site {
		t.Errorf("the site says reveals = %v, want %v", info.Reveals, site)
	}
	thread := h.createThread(board, "", "", "hello").ThreadNo
	if detail := fetchThread(t, h.harness, board, thread); detail.Reveal != nil {
		t.Errorf("the thread mentions reveals: %+v", detail.Reveal)
	}
	p := &revealer{verifyHarness: h, board: board, thread: thread, key: revealKey(t)}
	p.newToken()
	for _, step := range []string{"open", "close", "ask", "withdraw", "agree", "decline"} {
		p.refused(step, map[string]any{}, http.StatusForbidden, "off")
	}
	if n := h.countRows("reveal_parties"); n != 0 {
		t.Errorf("%d reveal rows written with the reveal off", n)
	}
}

// The boards school students gather on do not offer the reveal, and a board a
// moderator opens does not until they say so.
func TestWhichBoardsOfferReveals(t *testing.T) {
	h := modServer(t)
	var out struct {
		Boards []Board `json:"boards"`
	}
	h.get("/api/boards", &out)
	offers := map[string]bool{}
	for _, b := range out.Boards {
		offers[b.Slug] = b.Reveals
	}
	for _, slug := range []string{"adm", "exam", "adv"} {
		if on, seeded := offers[slug]; !seeded || on {
			t.Errorf("/%s/: seeded=%v reveals=%v, want seeded and off", slug, seeded, on)
		}
		delete(offers, slug)
	}
	for slug, on := range offers {
		if !on {
			t.Errorf("/%s/ does not offer reveals; if it should not, say why in the migration that seeds it and here", slug)
		}
	}

	if b := h.createBoard(map[string]any{"slug": "quiet"}); b.Reveals {
		t.Error("a new board offers reveals without being told to")
	}
	if b := h.createBoard(map[string]any{"slug": "meet", "reveals": true}); !b.Reveals {
		t.Error("a board created with reveals does not offer them")
	}
	for _, on := range []bool{true, false} {
		var b Board
		if status := h.modBody(http.MethodPatch, "/api/boards/quiet", testModKey, map[string]any{"reveals": on}, &b); status != http.StatusOK || b.Reveals != on {
			t.Errorf("setting reveals to %v = %d with %v", on, status, b.Reveals)
		}
	}
}

/* What is kept --------------------------------------------------------------- */

// Neither the database nor the log ever holds a name, an address, a token or a
// credential's id from a reveal, at any step of one.
func TestRevealKeepsNothingInTheClear(t *testing.T) {
	var logs syncBuffer
	h := verifyServerLogging(t, func(cfg *Config) { cfg.RevealsEnabled = true }, &logs)
	h.addBoard("meet")
	h.exec(`UPDATE boards SET reveals = true WHERE slug = 'meet'`)
	thread := h.createThread("meet", "", "", "hello").ThreadNo
	ana, ben := h.revealer("meet", thread, "ana.sharma@iitb.ac.in"), h.revealer("meet", thread, "benedict@iitb.ac.in")

	var secrets []string
	for _, p := range []*revealer{ana, ben} {
		cred, ok := h.app.parseCredential(p.credential)
		if !ok {
			t.Fatal("the credential does not parse")
		}
		secrets = append(secrets, p.email, p.token, cred.ID, p.credential)
	}
	secrets = append(secrets, "Ana Sharma", "Benedict Rao")
	check := func(when string) {
		t.Helper()
		for _, table := range h.tables() {
			for _, secret := range secrets {
				if n := h.rowsContaining(table, []byte(secret)); n != 0 {
					t.Errorf("%s, %s holds %q in %d rows", when, table, secret, n)
				}
			}
		}
	}

	ana.mustStep("open", ana.openBody(revealBoth))
	ben.refused("ask", ben.askBody(ana, revealBoth, map[string]any{"name": "Benedict Rao", "address": ana.email}),
		http.StatusForbidden, "address")
	ben.mustStep("ask", ben.askBody(ana, revealBoth, map[string]any{"name": "Benedict Rao", "address": ben.email}))
	check("once asked")
	ana.mustStep("agree", agreeBody(ben, revealBoth, map[string]any{"name": "Ana Sharma", "address": ana.email}))
	check("once agreed")

	written := logs.String()
	for _, secret := range secrets {
		if strings.Contains(written, secret) {
			t.Errorf("the log holds %q", secret)
		}
	}
	for _, header := range []string{ana.id, ben.id} {
		if strings.Contains(written, header) {
			t.Errorf("the log says %s took part in a reveal", header)
		}
	}
}

// The sweep drops what is past its day, agreed or not and whether or not the
// feature is still on, and leaves the rest.
func TestSweepWipesRevealsPastTheirDay(t *testing.T) {
	ana, ben := twoRevealers(t)
	cleo := ana.revealer("meet", ana.thread, "cleo@iitb.ac.in")
	dev := ana.revealer("meet", ana.thread, "dev@iitb.ac.in")
	ana.mustStep("open", ana.openBody(revealName))
	for _, p := range []*revealer{ben, cleo, dev} {
		p.mustStep("ask", p.askBody(ana, revealName, name("Somebody")))
	}
	ana.mustStep("agree", agreeBody(ben, revealName, name("Ana Sharma")))
	ana.exec(`UPDATE reveal_requests SET expires_at = date_trunc('day', now())
		WHERE asker_id IN (SELECT id FROM reveal_parties WHERE poster_id = ANY($1))`, []string{ben.id, cleo.id})

	ana.app.cfg.RevealsEnabled = false
	report, err := ana.app.Sweep(context.Background())
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if report.Reveals != 2 || ana.countSealed() != 1 {
		t.Errorf("the sweep wiped %d and left %d sealed, want 2 and 1", report.Reveals, ana.countSealed())
	}
	if again, err := ana.app.Sweep(context.Background()); err != nil || again.Reveals != 0 {
		t.Errorf("a second sweep wiped %d (%v), want 0", again.Reveals, err)
	}

	// The request itself is remembered, so its ID still cannot ask twice.
	ana.app.cfg.RevealsEnabled = true
	cleo.refused("ask", cleo.askBody(ana, revealName, name("Cleo")), http.StatusConflict, "asked")
	dev.mustStep("withdraw", map[string]any{"to": ana.id})
}

// Two people asking each other at once leaves one request, and a yes and a
// withdrawal at once leave a reveal both can read or neither can.
func TestRevealRaces(t *testing.T) {
	ana, ben := twoRevealers(t)
	ana, ben = ana.apart(), ben.apart()
	ana.mustStep("open", ana.openBody(revealName))
	ben.mustStep("open", ben.openBody(revealName))
	race := func(steps ...func() int) []int {
		done := make(chan struct {
			i, status int
		})
		for i, step := range steps {
			go func() {
				done <- struct{ i, status int }{i, step()}
			}()
		}
		out := make([]int, len(steps))
		for range steps {
			r := <-done
			out[r.i] = r.status
		}
		return out
	}

	got := race(
		func() int { s, _ := ana.step("ask", ana.askBody(ben, revealName, name("Ana Sharma"))); return s },
		func() int { s, _ := ben.step("ask", ben.askBody(ana, revealName, name("Ben Rao"))); return s })
	if got[0]+got[1] != http.StatusOK+http.StatusConflict {
		t.Fatalf("asking each other at once = %v, want one 200 and one 409", got)
	}
	asker, asked := ana, ben
	if got[1] == http.StatusOK {
		asker, asked = ben, ana
	}

	got = race(
		func() int { s, _ := asked.step("agree", agreeBody(asker, revealName, name("Agreed"))); return s },
		func() int { s, _ := asker.step("withdraw", map[string]any{"to": asked.id}); return s })
	if got[0]+got[1] != http.StatusOK+http.StatusConflict {
		t.Fatalf("a yes and a withdrawal at once = %v, want one 200 and one 409", got)
	}
	agreed := got[0] == http.StatusOK
	for _, p := range []*revealer{asker, asked} {
		revealed := p.state().Revealed
		if shown := len(revealed) == 1 && revealed[0].Sealed != nil; shown != agreed {
			t.Errorf("agreed=%v but %s is shown %v", agreed, p.id, shown)
		}
	}
}

/* The content rules ---------------------------------------------------------- */

// A post a moderator has yet to read is no part of a reveal, or being open to
// one would tell the thread it was there. Once it is approved it counts as any
// other.
func TestHeldPostsCountForNothingInAReveal(t *testing.T) {
	h := verifyServer(t, func(cfg *Config) { cfg.RevealsEnabled, cfg.ModKey = true, testModKey })
	h.addBoard("meet")
	h.exec(`UPDATE boards SET reveals = true WHERE slug = 'meet'`)
	thread := h.createThread("meet", "", "", "anyone else here?").ThreadNo
	ana := h.revealer("meet", thread, "ana@iitb.ac.in")

	cleo := &revealer{verifyHarness: h, board: "meet", thread: thread, email: "cleo@iitb.ac.in", key: revealKey(t)}
	cleo.credential = h.verify(cleo.email).Credential
	cleo.newToken()
	var sent map[string]any
	if status := h.postWithCredential(cleo.credential, repliesPath("meet", thread),
		map[string]any{"body": "how old are you? dm me heldmarker", "badge": true}, &sent); status != http.StatusAccepted {
		t.Fatalf("post: status %d (%v), want it held", status, sent)
	}
	held := heldNumber(t, h.heldQueue(), "heldmarker")
	cleo.id = held.PosterID

	ana.mustStep("open", ana.openBody(revealName))
	cleo.refused("open", cleo.openBody(revealName), http.StatusForbidden, "no_post")
	cleo.refused("ask", cleo.askBody(ana, revealName, name("Cleo Das")), http.StatusForbidden, "no_post")

	if status, out := h.approve("meet", thread, held.No); status != http.StatusOK {
		t.Fatalf("approve: status %d (%v)", status, out)
	}
	cleo.mustStep("open", cleo.openBody(revealName))
	if open := openInThread(t, h.harness, "meet", thread); len(open) != 2 {
		t.Errorf("open in the thread = %+v, want both once the post is approved", open)
	}

	// The store asks the same of whoever the step is about, not only of
	// whoever takes it.
	h.exec(`UPDATE posts SET held_at = now(), held_reason = 'grooming' WHERE poster_id = '` + cleo.id + `'`)
	if open := openInThread(t, h.harness, "meet", thread); !reflect.DeepEqual(open, []OpenReveal{{ana.id, revealName}}) {
		t.Errorf("open in the thread = %+v, want nobody whose only post is held", open)
	}
	ana.refused("ask", ana.askBody(cleo, revealName, name("Ana Sharma")), http.StatusConflict, "not_open")
}

// A thread in no public view, held or kept past its time for a held reply,
// answers a reveal's every route as one that is not there.
func TestRevealsInAThreadOutOfViewAreNotFound(t *testing.T) {
	for what, hide := range map[string]string{
		"held":    `UPDATE threads SET held_at = now()`,
		"expired": `UPDATE threads SET archived_at = now(), expired_at = now()`,
	} {
		t.Run(what, func(t *testing.T) {
			ana, ben := twoRevealers(t)
			ana.mustStep("open", ana.openBody(revealName))
			ben.mustStep("ask", ben.askBody(ana, revealName, name("Ben Rao")))
			ana.exec(hide)

			if resp, body := ana.fetchState(); resp.StatusCode != http.StatusNotFound {
				t.Errorf("the state answers %d: %s", resp.StatusCode, body)
			}
			to := map[string]any{"to": ben.id}
			for step, body := range map[string]map[string]any{
				"open":     ana.openBody(revealName),
				"close":    nil,
				"ask":      ana.askBody(ben, revealName, name("Ana Sharma")),
				"agree":    agreeBody(ben, revealName, name("Ana Sharma")),
				"decline":  to,
				"withdraw": to,
			} {
				ana.refused(step, body, http.StatusNotFound, "")
			}
		})
	}
}

// A name is read by the rules a post is, whichever side sends it: what a post
// would be sent back or held for is not shown to somebody as a name. Nothing of
// it is kept, and nothing of it is logged.
func TestRevealNamesAreReadByTheContentRules(t *testing.T) {
	var logs syncBuffer
	h := verifyServerLogging(t, func(cfg *Config) { cfg.RevealsEnabled = true }, &logs)
	h.addBoard("meet")
	h.exec(`UPDATE boards SET reveals = true WHERE slug = 'meet'`)
	thread := h.createThread("meet", "", "", "anyone else here?").ThreadNo
	ana, ben := h.revealer("meet", thread, "ana@iitb.ac.in"), h.revealer("meet", thread, "ben@iitb.ac.in")
	ana.mustStep("open", ana.openBody(revealName))

	refusals := map[string]struct{ reason, says string }{
		"text me on whatsapp":       {"name", "talk on another app"},
		"ana at iitb dot ac dot in": {"name", "email address"},
		"how old are you dm me":     {"name", "Write only the name"},
		"I will kill you tomorrow":  {"name", "Write only the name"},
		"I want to die":             {"support", supportMessage},
	}
	for bad, want := range refusals {
		out := ben.refused("ask", ben.askBody(ana, revealName, name(bad)), http.StatusUnprocessableEntity, want.reason)
		if !strings.Contains(out.Error, want.says) {
			t.Errorf("%q was refused with %q, want it to say %q", bad, out.Error, want.says)
		}
	}
	if n := ben.countSealed(); n != 0 {
		t.Fatalf("a refused name left %d requests", n)
	}
	// Crisis language never blocks: once they have been shown where to get
	// help, what they typed goes on, and only past that rule.
	seen := func(n string) map[string]any { return map[string]any{"name": n, "support_seen": true} }
	ben.refused("ask", ben.askBody(ana, revealName, name("K.M.S. Pillai")), http.StatusUnprocessableEntity, "support")
	ben.refused("ask", ben.askBody(ana, revealName, seen("I will kill you tomorrow")), http.StatusUnprocessableEntity, "name")
	ben.mustStep("ask", ben.askBody(ana, revealName, seen("K.M.S. Pillai")))
	for bad, want := range refusals {
		ana.refused("agree", agreeBody(ben, revealName, name(bad)), http.StatusUnprocessableEntity, want.reason)
	}
	if revealed := ben.state().Revealed; len(revealed) != 0 {
		t.Errorf("a refused name agreed to the reveal: %+v", revealed)
	}
	for bad := range refusals {
		if strings.Contains(logs.String(), bad) {
			t.Errorf("the log repeats %q", bad)
		}
	}
	ana.mustStep("agree", agreeBody(ben, revealName, name("Ana Sharma")))
	if got := ben.read(ana); got.Name != "Ana Sharma" {
		t.Errorf("Ben was shown %+v", got)
	}
	if got := ana.read(ben); got != (revealDetails{Name: "K.M.S. Pillai"}) {
		t.Errorf("Ana was shown %+v", got)
	}
}
