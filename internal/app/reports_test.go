package app

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// reportedPost is a post on the moderators' list of reports, as
// GET /api/mod/reports sends it.
type reportedPost struct {
	Board    string `json:"board"`
	ThreadNo int64  `json:"thread_no"`
	No       int64  `json:"no"`
	OP       bool   `json:"is_op"`
	Subject  string `json:"subject"`
	Name     string `json:"name"`
	Body     string `json:"body"`
	Reports  []struct {
		Category string `json:"category"`
		Count    int    `json:"count"`
	} `json:"reports"`
	Replies       int         `json:"replies"`
	ThreadHidden  bool        `json:"thread_hidden"`
	ThreadExpired bool        `json:"thread_expired"`
	Attachment    *Attachment `json:"attachment"`
}

// line is a reported post in short: where it is and what it was reported for,
// how often.
func (p reportedPost) line() string {
	line := fmt.Sprintf("/%s/%d/%d", p.Board, p.ThreadNo, p.No)
	for _, r := range p.Reports {
		line += fmt.Sprintf(" %s:%d", r.Category, r.Count)
	}
	return line
}

type reportList struct {
	Moderator string         `json:"moderator"`
	Posts     []reportedPost `json:"posts"`
	Total     int            `json:"total"`
	Error     string         `json:"error"`
}

// report sends a report as the page does, and returns what it was answered.
func (c *client) report(board string, postNo int64, category string) (int, map[string]any) {
	c.t.Helper()
	return c.postJSON("/api/reports", map[string]any{"board": board, "post": postNo, "category": category})
}

// reported sends reports that have to be received, one for each category.
func (h *harness) reported(board string, postNo int64, categories ...string) {
	h.t.Helper()
	for _, category := range categories {
		if status, out := h.report(board, postNo, category); status != http.StatusOK || out["received"] != true {
			h.t.Fatalf("report /%s/ No. %d for %s: status %d (%v), want 200 and received", board, postNo, category, status, out)
		}
	}
}

// reports is GET /api/mod/reports, and its status.
func (v volunteer) reports() (int, reportList) {
	v.t.Helper()
	var list reportList
	return v.ask(http.MethodGet, "/api/mod/reports", nil, &list), list
}

// reportLines is the list of reports in short, for a moderator who can read it.
func (v volunteer) reportLines() []string {
	v.t.Helper()
	status, list := v.reports()
	if status != http.StatusOK || list.Total != len(list.Posts) {
		v.t.Fatalf("GET /api/mod/reports: status %d (%s), %d posts of %d", status, list.Error, len(list.Posts), list.Total)
	}
	lines := []string{}
	for _, p := range list.Posts {
		lines = append(lines, p.line())
	}
	return lines
}

// judge leaves a reported post up or takes it down, whichever action says.
func (v volunteer) judge(action, board string, threadNo, postNo int64) (int, map[string]any) {
	v.t.Helper()
	var out map[string]any
	return v.ask(http.MethodPost, fmt.Sprintf("/api/mod/reports/%s/%d/%d/%s", board, threadNo, postNo, action), nil, &out), out
}

// takenDown takes a post down after a report of it, as a reader and a
// moderator do.
func (h *harness) takenDown(v volunteer, board string, threadNo, postNo int64, category string) {
	h.t.Helper()
	h.reported(board, postNo, category)
	if status, out := v.judge("take-down", board, threadNo, postNo); status != http.StatusOK || out["taken_down"] != true {
		h.t.Fatalf("take down /%s/%d/%d: status %d (%v), want 200 and taken_down", board, threadNo, postNo, status, out)
	}
}

// readersSee is every public view of a board (publicWalk), one answer to a
// line and in an order that does not change, so that two moments can be
// compared.
func readersSee(t *testing.T, h *harness, board string) string {
	t.Helper()
	lines := strings.Split(publicWalk(t, h, board), "\n")
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

/* Sending one -------------------------------------------------------------- */

// Any reader can report a post, and a moderator then finds it on a list, the
// most serious first, with why it was reported and how often.
func TestAReportPutsAPostInFrontOfTheModerators(t *testing.T) {
	h := modServer(t)
	h.addBoard("rep", "two")
	thread := h.createThread("rep", "a subject", "", "the opening post")
	first := h.reply("rep", thread.ThreadNo, "Mira", "the first reply", false)
	second := h.reply("rep", thread.ThreadNo, "", "the second reply", false)
	third := h.reply("rep", thread.ThreadNo, "", "the third reply", false)
	h.reply("rep", thread.ThreadNo, "", "a reply nobody reports", false)
	elsewhere := h.createThread("two", "", "", "a thread on another board")
	asha := h.volunteer("Asha")

	status, list := asha.reports()
	if status != http.StatusOK || list.Moderator != "Asha" || list.Total != 0 || list.Posts == nil || len(list.Posts) != 0 {
		t.Errorf("before any report: status %d, %+v; want an empty list for Asha", status, list)
	}

	h.reported("rep", second.No, "other")
	h.reported("rep", first.No, "spam")
	h.reported("rep", thread.No, "harassment")
	h.reported("rep", first.No, "spam", "threat")
	h.reported("two", elsewhere.No, "threat")
	h.reported("rep", third.No, "sexual")

	place := fmt.Sprintf("/rep/%d/", thread.ThreadNo)
	want := []string{
		fmt.Sprintf("%s%d sexual:1", place, third.No),
		fmt.Sprintf("%s%d threat:1 spam:2", place, first.No),
		fmt.Sprintf("/two/%d/%d threat:1", elsewhere.ThreadNo, elsewhere.No),
		fmt.Sprintf("%s%d harassment:1", place, thread.No),
		fmt.Sprintf("%s%d other:1", place, second.No),
	}
	if got := asha.reportLines(); !slices.Equal(got, want) {
		t.Errorf("the list is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// Each has what a reader sees of it, and an opening post how many replies
	// would go with it.
	_, list = asha.reports()
	if op := list.Posts[3]; !op.OP || op.Subject != "a subject" || op.Body != "the opening post" || op.Replies != 4 {
		t.Errorf("the opening post is listed as %+v, want its subject, its words and its 4 replies", op)
	}
	if reply := list.Posts[1]; reply.OP || reply.Subject != "" || reply.Name != "Mira" || reply.Body != "the first reply" || reply.Replies != 0 {
		t.Errorf("a reply is listed as %+v, want its name and its words", reply)
	}
	if cc := asha.lastHeader.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("the list's Cache-Control = %q, want no-store", cc)
	}

	// And nothing has changed for a reader.
	if posts := fetchThread(t, h, "rep", thread.ThreadNo).Posts; len(posts) != 5 {
		t.Errorf("after the reports the thread shows %d posts, want all 5", len(posts))
	}
}

// A report has to name a post its sender can see, and one of the reasons. All
// the others get the answer a post that never existed does, so that nobody can
// use a report to find out what is being held.
func TestOnlyAPostReadersCanSeeCanBeReported(t *testing.T) {
	h := modServer(t)
	h.addBoard("see", "days")
	thread := h.createThread("see", "", "", "op")
	reply := h.reply("see", thread.ThreadNo, "", "a reply", false)
	held := h.hold("see", thread.ThreadNo, "thinspo")
	if status, out := h.postJSON(threadsPath("see"), map[string]any{"body": "i will shoot up the school"}); status != http.StatusAccepted {
		t.Fatalf("held thread: status %d (%v)", status, out)
	}
	heldThread := heldNumber(t, h.heldQueue(), "shoot up")
	archived := h.createThread("days", "", "", "a thread in the archive")
	h.archiveThread("days", archived.ThreadNo, time.Hour)
	expired := h.createThread("days", "", "", "a thread whose days are over")
	h.archiveThread("days", expired.ThreadNo, 100*24*time.Hour)
	h.exec(`UPDATE threads SET expired_at = now() WHERE id = $1`, h.threadID("days", expired.ThreadNo))

	for what, r := range map[string]struct {
		board    string
		post     int64
		category string
		want     int
	}{
		"no such post":                 {"see", 999, "spam", http.StatusNotFound},
		"no post named":                {"see", 0, "spam", http.StatusNotFound},
		"no such board":                {"nowhere", reply.No, "spam", http.StatusNotFound},
		"no board named":               {"", reply.No, "spam", http.StatusNotFound},
		"a held reply":                 {"see", held.No, "spam", http.StatusNotFound},
		"a held thread":                {"see", heldThread.No, "spam", http.StatusNotFound},
		"a thread whose days are over": {"days", expired.No, "spam", http.StatusNotFound},
		"no reason":                    {"see", reply.No, "", http.StatusBadRequest},
		"a reason nobody offered":      {"see", reply.No, "boring", http.StatusBadRequest},
		"the reason of a take-down":    {"see", reply.No, "reported", http.StatusBadRequest},
	} {
		status, out := h.report(r.board, r.post, r.category)
		if status != r.want || out["received"] != nil {
			t.Errorf("%s: status %d (%v), want %d", what, status, out, r.want)
		}
		if r.want == http.StatusNotFound && out["error"] != "not found" {
			t.Errorf("%s: answered %v, which is not what a post that never existed gets", what, out)
		}
	}
	if status, _ := h.postJSON("/api/reports", map[string]any{"board": "see", "post": reply.No, "category": "spam", "name": "me"}); status != http.StatusBadRequest {
		t.Errorf("a report with a field of its own: status %d, want 400", status)
	}
	if n := h.countRows("reports"); n != 0 {
		t.Errorf("%d of those were stored", n)
	}

	h.reported("days", archived.No, "spam")
	if got, want := h.volunteer("Asha").reportLines(), []string{fmt.Sprintf("/days/%d/%d spam:1", archived.ThreadNo, archived.No)}; !slices.Equal(got, want) {
		t.Errorf("the list is %q, want %q", got, want)
	}
}

// A report costs a solved puzzle, as a post does, and nobody is let off, a
// badge or not: a report that said whose badge came with it would say who sent
// it. A report refused for what it names, or before its answer was spent, keeps
// its answer.
func TestReportsNeedTheCaptcha(t *testing.T) {
	h := verifyServer(t, withCaptcha(func(cfg *Config) { cfg.ReportCooldown = time.Hour }))
	h.addBoard("cap")
	thread := h.createThreadWithCaptcha("cap", "op")
	if status := h.post("/api/verify/request", map[string]any{
		"email": "madeup.ana@iitb.ac.in", "adult": true, "captcha": h.solveCaptcha(),
	}, nil); status != http.StatusAccepted {
		t.Fatalf("request code: status %d", status)
	}
	_, confirmed := h.confirmCode(h.mail.last(t).Code)
	report := func(board string, postNo int64, category, answer string) (int, captchaRefusal) {
		t.Helper()
		return h.attempt("/api/reports", map[string]any{"board": board, "post": postNo, "category": category, "captcha": answer})
	}

	status, refused := report("cap", thread.No, "spam", "")
	expectCaptchaRefusal(t, "a report without an answer", status, refused, captchaMissing)
	badged := h.jsonRequest("/api/reports", map[string]any{"board": "cap", "post": thread.No, "category": "spam"})
	badged.Header.Set(credentialHeader, confirmed.Credential)
	refused = captchaRefusal{}
	status = h.send(badged, &refused)
	expectCaptchaRefusal(t, "a report with a badge and no answer", status, refused, captchaMissing)

	answer := h.solveCaptcha()
	for what, r := range map[string]struct {
		board    string
		post     int64
		category string
		want     int
	}{
		"no such reason": {"cap", thread.No, "boring", http.StatusBadRequest},
		"no such board":  {"nowhere", thread.No, "spam", http.StatusNotFound},
		"no such post":   {"cap", 999, "spam", http.StatusNotFound},
	} {
		if status, refused := report(r.board, r.post, r.category, answer); status != r.want || refused.Captcha != "" || h.lastHeader.Get(captchaSpentHeader) != "" {
			t.Errorf("%s: status %d (%+v), want %d and the answer kept", what, status, refused, r.want)
		}
	}
	if status, refused := report("cap", thread.No, "spam", answer); status != http.StatusOK || h.lastHeader.Get(captchaSpentHeader) != "spent" {
		t.Fatalf("a report with that answer: status %d (%+v), want 200 and the answer spent", status, refused)
	}
	status, refused = report("cap", thread.No, "threat", answer)
	expectCaptchaRefusal(t, "a second report with the same answer", status, refused, captchaUsed)
	// The cooldown's first check comes before the spend.
	if status, _ := report("cap", thread.No, "threat", h.solveCaptcha()); status != http.StatusTooManyRequests || h.lastHeader.Get(captchaSpentHeader) != "" {
		t.Errorf("a report in the cooldown: status %d, answer %q; want 429 and the answer kept", status, h.lastHeader.Get(captchaSpentHeader))
	}
	if n := h.countRows("reports"); n != 1 {
		t.Errorf("%d reports are stored, want the one that was received", n)
	}
}

// Reports have a cooldown of their own, for each client: a reader who has just
// posted can report at once, and one who has just reported can post. A report
// that was refused starts none.
func TestReportsHaveACooldownOfTheirOwn(t *testing.T) {
	h := testServer(t, func(cfg *Config) {
		cfg.TrustedProxyHops = 1
		cfg.ThreadCooldown = time.Minute
		cfg.PostCooldown = time.Minute
		cfg.UploadCooldown = time.Minute
		cfg.ReportCooldown = time.Minute
	})
	h.addBoard("wait", "other")
	thread := h.createThread("wait", "", "", "op")
	elsewhere := h.createThread("other", "", "", "op")
	report := func(address, board string, postNo int64, category string) (int, map[string]any) {
		t.Helper()
		var out map[string]any
		return h.postFrom(address, "/api/reports", map[string]any{"board": board, "post": postNo, "category": category}, &out), out
	}
	reply := func(address, body string) int {
		t.Helper()
		return h.postFrom(address, repliesPath("wait", thread.ThreadNo), map[string]any{"body": body}, nil)
	}

	if status := reply(sameNetworkFirst, "posted first"); status != http.StatusCreated {
		t.Fatalf("reply: status %d", status)
	}
	if status, out := report(sameNetworkFirst, "wait", 999, "spam"); status != http.StatusNotFound {
		t.Fatalf("a report of no post: status %d (%v), want 404", status, out)
	}
	if status, out := report(sameNetworkFirst, "wait", thread.No, "spam"); status != http.StatusOK {
		t.Fatalf("a report straight after a reply and a refused report: status %d (%v), want 200", status, out)
	}
	// The next is refused whatever it names, and from another address of the
	// same network.
	status, out := report(sameNetworkLast, "other", elsewhere.No, "threat")
	refusedForFlooding(t, h.client, "a second report from the same /64", status)
	if out["error"] != "reporting too quickly, wait 60s" || out["retry_after"] != 60.0 {
		t.Errorf("the refusal says %v, want how long to wait", out)
	}
	if status, out := report(nextNetwork, "wait", thread.No, "spam"); status != http.StatusOK {
		t.Errorf("a report from the neighbouring /64: status %d (%v), want 200", status, out)
	}
	if status := reply(nextNetwork, "posted after reporting"); status != http.StatusCreated {
		t.Errorf("a reply straight after a report: status %d, want 201", status)
	}
	var counted int
	if err := h.app.pool.QueryRow(context.Background(), `SELECT sum(count) FROM reports`).Scan(&counted); err != nil || counted != 2 {
		t.Errorf("%d reports are counted (%v), want the 2 that were received", counted, err)
	}
}

// A burst of reports from one address, each with an answer of its own, sends
// one: the cooldown is checked again as it starts, as a post's is.
func TestABurstOfReportsFromOneAddressSendsOne(t *testing.T) {
	h := captchaServer(t, func(cfg *Config) {
		cfg.ReportCooldown = time.Hour
		cfg.TrustedProxyHops = 1
		roomForABurst(cfg)
	})
	h.addBoard("burst")
	thread := h.createThreadWithCaptcha("burst", "op")
	body := func(answer string) map[string]any {
		return map[string]any{"board": "burst", "post": thread.No, "category": "spam", "captcha": answer}
	}
	outcomes := h.spendingBurst(h.solveCaptchas(burstSize), func(_ int, answer string) *http.Request {
		req := h.jsonRequest("/api/reports", body(answer))
		req.Header.Set("X-Forwarded-For", "203.0.113.1")
		return req
	})
	var counted int
	if err := h.app.pool.QueryRow(context.Background(), `SELECT count FROM reports`).Scan(&counted); err != nil || counted != 1 {
		t.Errorf("%d reports are counted (%v), want 1", counted, err)
	}
	expectOneThrough(t, "racing reports", outcomes, http.StatusOK, func(i int, answer string) (int, captchaRefusal) {
		// From another client, whose cooldown nothing has started.
		var refused captchaRefusal
		return h.postFrom(fmt.Sprintf("198.51.100.%d", i+1), "/api/reports", body(answer), &refused), refused
	})
}

// When a post begins to wait for a reason, the log gets one line for whoever
// has to look: that something waits, and whether it is about a child, a threat
// or self-harm. It names no post and no reason. Of the reports themselves it
// has the request, as it has every request, and nowhere is there anything about
// who sent one.
func TestTheLogSaysThatAReportWaitsAndNothingMore(t *testing.T) {
	var logs syncBuffer
	h := testServerLogging(t, func(cfg *Config) {
		cfg.ModKey = testModKey
		cfg.TrustedProxyHops = 1
		cfg.PosterIDSalt = "a salt"
	}, &logs)
	h.addBoard("quietboard")
	thread := h.createThread("quietboard", "", "", "op")
	reply := h.reply("quietboard", thread.ThreadNo, "", "markerreply", false)
	asha := h.volunteer("Asha")

	const address, key = "203.0.113.77", "marker-poster-key"
	report := func(postNo int64, category string) string {
		t.Helper()
		before := len(logs.String())
		req := h.jsonRequest("/api/reports", map[string]any{"board": "quietboard", "post": postNo, "category": category})
		req.Header.Set("X-Forwarded-For", address)
		req.Header.Set(posterKeyHeader, key)
		if status := h.send(req, nil); status != http.StatusOK {
			t.Fatalf("report for %s: status %d", category, status)
		}
		// The request's own line comes after its answer.
		waitUntil(t, "the request is logged", func() bool { return strings.Contains(logs.String()[before:], `"msg":"request"`) })
		waiting := ""
		for _, line := range strings.Split(strings.TrimSpace(logs.String()[before:]), "\n") {
			var record map[string]any
			if err := json.Unmarshal([]byte(line), &record); err != nil {
				t.Fatalf("log line %q: %v", line, err)
			}
			switch record["msg"] {
			case "request":
				requireKeys(t, record, "duration_ms", "level", "method", "msg", "path", "status", "time")
				if record["path"] != "/api/reports" {
					t.Errorf("the request is logged as %v", record)
				}
			case "report waiting":
				requireKeys(t, record, "level", "msg", "time", "urgent")
				waiting += fmt.Sprintf("urgent %v", record["urgent"])
			default:
				t.Errorf("a report left this in the log: %v", record)
			}
		}
		return waiting
	}
	expect := func(postNo int64, category, want string) {
		t.Helper()
		if got := report(postNo, category); got != want {
			t.Errorf("a report of No. %d for %s logged %q, want %q", postNo, category, got, want)
		}
	}

	for _, category := range reportCategories {
		urgent := category == "sexual" || category == "threat" || category == "self_harm"
		expect(reply.No, category, fmt.Sprintf("urgent %v", urgent))
	}
	// It is said once, until a moderator has settled it and enough new reports
	// put the post back on the list.
	expect(reply.No, "threat", "")
	if status, out := asha.judge("keep", "quietboard", thread.ThreadNo, reply.No); status != http.StatusOK {
		t.Fatalf("keep: status %d (%v)", status, out)
	}
	expect(reply.No, "threat", "")
	expect(reply.No, "threat", "")
	expect(reply.No, "threat", "urgent true")
	expect(reply.No, "threat", "")

	var stored strings.Builder
	rows, err := h.app.pool.Query(context.Background(), `SELECT r::text FROM reports r UNION ALL SELECT p::text FROM posts p`)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	stored.WriteString(strings.Join(lines, "\n"))
	if !strings.Contains(stored.String(), "markerreply") {
		t.Fatalf("the tables do not hold the reply, so this test looked in the wrong place: %s", stored.String())
	}
	for _, secret := range []string{address, key} {
		if strings.Contains(logs.String(), secret) || strings.Contains(stored.String(), secret) {
			t.Errorf("%q is in the log or in a table", secret)
		}
	}
}

/* Deciding ----------------------------------------------------------------- */

// Taking a post down takes it out of everything a reader can see at that
// moment, and its thread with it when it opened one. Putting it back makes each
// of those views what it was before.
func TestATakenDownPostIsInNoPublicViewUntilItIsPutBack(t *testing.T) {
	h := modServer(t)
	h.addBoard("down")
	img := pngBytes(t, 12, 12)
	asha := h.volunteer("Asha")

	// A thread that stays, with a reply in it to take down: it has a picture,
	// it quotes a post, and another quotes it.
	stays := h.createThread("down", "staying", "", "a thread that stays")
	quoted := h.reply("down", stays.ThreadNo, "", "a reply to be quoted", false)
	upload := func(path, body, subject string) createdPost {
		t.Helper()
		var made createdPost
		if status := h.upload(path, map[string]string{"body": body, "subject": subject}, "a.png", img, &made); status != http.StatusCreated {
			t.Fatalf("%q: status %d (%s)", body, status, made.Error)
		}
		return made
	}
	reply := upload(repliesPath("down", stays.ThreadNo), fmt.Sprintf(">>%d\nmarkerreply", quoted.No), "")
	quoting := h.reply("down", stays.ThreadNo, "", fmt.Sprintf(">>%d quoting it", reply.No), true)
	// A thread to take down by its opening post, with a picture in that and one
	// in a reply nobody reports; and a thread to take down out of the archive.
	goes := upload(threadsPath("down"), "markergoes", "markersubject")
	inside := upload(repliesPath("down", goes.ThreadNo), "markerinside", "")
	old := h.createThread("down", "", "", "markerold")
	h.archiveThread("down", old.ThreadNo, time.Hour)
	last := h.createThread("down", "", "", "the newest thread")

	var urls []string
	for _, threadNo := range []int64{stays.ThreadNo, goes.ThreadNo} {
		for _, p := range fetchThread(t, h, "down", threadNo).Posts {
			if p.Attachment != nil {
				urls = append(urls, p.Attachment.URL, p.Attachment.ThumbURL)
			}
		}
	}
	if len(urls) != 6 {
		t.Fatalf("the board's pictures are %q, want three in two sizes", urls)
	}
	hidden := append([]string{"markerreply", "markersubject", "markergoes", "markerinside", "markerold"}, urls...)
	before := readersSee(t, h, "down")
	for _, shown := range hidden {
		if !strings.Contains(before, shown) {
			t.Fatalf("before anything was taken down no view shows %q", shown)
		}
	}
	withoutReply := fetchThread(t, h, "down", stays.ThreadNo).Thread
	withoutReply.Replies--
	withoutReply.Images--

	deleted := h.reply("down", last.ThreadNo, "", "a reply that is deleted", true)
	h.modAction(http.MethodDelete, fmt.Sprintf("/api/boards/down/threads/%d/posts/%d", last.ThreadNo, deleted.No))
	_, gone := h.rawGet(fmt.Sprintf("/api/boards/down/posts/%d", deleted.No))

	h.takenDown(asha, "down", stays.ThreadNo, reply.No, "about_me")
	h.takenDown(asha, "down", goes.ThreadNo, goes.No, "personal_info")
	h.takenDown(asha, "down", old.ThreadNo, old.No, "spam")

	after := readersSee(t, h, "down")
	for _, marker := range hidden {
		if strings.Contains(after, marker) {
			t.Errorf("a public view still shows %q", marker)
		}
	}
	// Each number answers what a deleted post's does.
	for _, no := range []int64{reply.No, goes.No, inside.No, old.No} {
		if status, body := h.rawGet(fmt.Sprintf("/api/boards/down/posts/%d", no)); status != http.StatusNotFound || body != gone {
			t.Errorf("resolving post %d: %d %q, want what a deleted post answers, %q", no, status, body, gone)
		}
	}
	for _, p := range []createdPost{goes, old} {
		if status := h.threadStatus("down", p.ThreadNo); status != http.StatusNotFound {
			t.Errorf("GET of hidden thread %d: status %d, want 404", p.ThreadNo, status)
		}
		if status, _ := h.rawGet(fmt.Sprintf("/api/threads/%d", h.threadID("down", p.ThreadNo))); status != http.StatusNotFound {
			t.Errorf("GET of hidden thread %d by id: status %d, want 404", p.ThreadNo, status)
		}
		if status, _ := h.postJSON(repliesPath("down", p.ThreadNo), map[string]any{"body": "hello"}); status != http.StatusNotFound {
			t.Errorf("a reply to hidden thread %d: status %d, want 404", p.ThreadNo, status)
		}
		for _, no := range []int64{p.No, inside.No} {
			if status, _ := h.report("down", no, "spam"); status != http.StatusNotFound {
				t.Errorf("reporting hidden post %d: status %d, want 404", no, status)
			}
		}
	}
	// The thread that stays has lost the reply and nothing else.
	stayed := fetchThread(t, h, "down", stays.ThreadNo)
	if got, want := fmt.Sprintf("%+v", stayed.Thread), fmt.Sprintf("%+v", withoutReply); got != want {
		t.Errorf("the thread is now\n%s\nwant\n%s", got, want)
	}
	for _, p := range stayed.Posts {
		if p.No == quoted.No && len(p.Backlinks) != 0 || p.No == quoting.No && len(p.Quotes) != 0 {
			t.Errorf("post %d still links to the reply: %+v %+v", p.No, p.Quotes, p.Backlinks)
		}
	}
	// No picture is served to a reader, those of a hidden thread's replies
	// included, and whoever holds the key still gets every one.
	for _, url := range urls {
		if status := h.mod(http.MethodGet, url, "", "", nil); status != http.StatusNotFound || h.lastHeader.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: status %d, Cache-Control %q; want 404, no-store", url, status, h.lastHeader.Get("Cache-Control"))
		}
		if status := h.mod(http.MethodGet, url, "X-Mod-Key", testModKey, nil); status != http.StatusOK || h.lastHeader.Get("Cache-Control") != "no-store" {
			t.Errorf("%s with the key: status %d, Cache-Control %q; want 200, no-store", url, status, h.lastHeader.Get("Cache-Control"))
		}
	}

	for _, p := range []createdPost{reply, goes, old} {
		if status, out := asha.decide("approve", "down", p.ThreadNo, p.No); status != http.StatusOK || out["approved"] != true {
			t.Fatalf("putting post %d back: status %d (%v)", p.No, status, out)
		}
	}
	if again := readersSee(t, h, "down"); again != before {
		t.Errorf("after everything was put back readers see\n%s\nand before it was taken down\n%s", again, before)
	}
	for _, url := range urls {
		if status := h.mod(http.MethodGet, url, "", "", nil); status != http.StatusOK || h.lastHeader.Get("Cache-Control") != mediaCacheControl {
			t.Errorf("%s put back: status %d, Cache-Control %q; want 200 for anyone", url, status, h.lastHeader.Get("Cache-Control"))
		}
	}
	if got := asha.reportLines(); len(got) != 0 {
		t.Errorf("after they were put back the list of reports is %q, want it empty", got)
	}
}

// A moderator settles posts with a report waiting and no others: whatever they
// send, a post nobody reported stays up, one that is held stays held, and no
// post is ever deleted.
func TestModeratorsSettleOnlyWhatIsReported(t *testing.T) {
	h := modServer(t)
	h.addBoard("judge", "other")
	thread := h.createThread("judge", "", "", "op")
	other := h.createThread("judge", "", "", "another thread")
	quiet := h.reply("judge", thread.ThreadNo, "", "a reply nobody reported", false)
	fine := h.reply("judge", thread.ThreadNo, "", "a reply that turns out fine", false)
	bad := h.reply("judge", thread.ThreadNo, "", "a reply that breaks the rules", false)
	held := h.hold("judge", thread.ThreadNo, "thinspo")
	h.reported("judge", fine.No, "spam")
	h.reported("judge", bad.No, "harassment")
	asha := h.volunteer("Asha")

	shown := func() []int64 {
		t.Helper()
		var nos []int64
		for _, p := range fetchThread(t, h, "judge", thread.ThreadNo).Posts {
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
	line := func(p createdPost, reports string) string {
		return fmt.Sprintf("/judge/%d/%d %s", p.ThreadNo, p.No, reports)
	}

	for _, action := range []string{"keep", "take-down"} {
		for what, r := range map[string]struct {
			board            string
			threadNo, postNo int64
			want             int
		}{
			"a post nobody reported":          {"judge", thread.ThreadNo, quiet.No, http.StatusConflict},
			"an opening post nobody reported": {"judge", thread.ThreadNo, thread.No, http.StatusConflict},
			"a held post":                     {"judge", thread.ThreadNo, held.No, http.StatusConflict},
			"on another board":                {"other", thread.ThreadNo, bad.No, http.StatusNotFound},
			"on no board":                     {"nowhere", thread.ThreadNo, bad.No, http.StatusNotFound},
			"in another thread":               {"judge", other.ThreadNo, bad.No, http.StatusNotFound},
			"no such post":                    {"judge", thread.ThreadNo, 999, http.StatusNotFound},
			"in no thread":                    {"judge", 0, bad.No, http.StatusBadRequest},
			"no post":                         {"judge", thread.ThreadNo, 0, http.StatusBadRequest},
		} {
			status, out := asha.judge(action, r.board, r.threadNo, r.postNo)
			expect(action+" "+what, status, r.want, out)
		}
	}
	// The held posts' own routes do not open for a published post, reported or
	// not.
	for _, no := range []int64{fine.No, quiet.No} {
		status, out := asha.decide("reject", "judge", thread.ThreadNo, no)
		expect("rejecting a published post", status, http.StatusConflict, out)
		status, out = asha.decide("approve", "judge", thread.ThreadNo, no)
		expect("approving a published post", status, http.StatusConflict, out)
	}
	if got, want := shown(), []int64{thread.No, quiet.No, fine.No, bad.No}; !slices.Equal(got, want) || len(h.heldQueue()) != 1 {
		t.Fatalf("the thread shows %v and %d posts are held; want %v and 1, as before", got, len(h.heldQueue()), want)
	}
	if got, want := asha.reportLines(), []string{line(bad, "harassment:1"), line(fine, "spam:1")}; !slices.Equal(got, want) {
		t.Fatalf("the list is %q, want %q, as before", got, want)
	}

	status, out := asha.judge("keep", "judge", thread.ThreadNo, fine.No)
	expect("leaving a post up", status, http.StatusOK, out)
	if out["kept"] != true || out["taken_down"] != nil || out["board"] != "judge" || out["thread_no"] != float64(thread.ThreadNo) || out["post_no"] != float64(fine.No) {
		t.Errorf("leaving a post up answered %v", out)
	}
	status, out = asha.judge("take-down", "judge", thread.ThreadNo, bad.No)
	expect("taking a post down", status, http.StatusOK, out)
	if out["taken_down"] != true || out["kept"] != nil || out["board"] != "judge" || out["thread_no"] != float64(thread.ThreadNo) || out["post_no"] != float64(bad.No) {
		t.Errorf("taking a post down answered %v", out)
	}
	if got, want := shown(), []int64{thread.No, quiet.No, fine.No}; !slices.Equal(got, want) {
		t.Errorf("the thread shows %v, want %v", got, want)
	}

	// Once settled there is nothing left to settle, in either direction.
	for _, action := range []string{"keep", "take-down"} {
		for _, no := range []int64{fine.No, bad.No} {
			status, out := asha.judge(action, "judge", thread.ThreadNo, no)
			expect(action+" a post that was settled", status, http.StatusConflict, out)
		}
	}
	// And nobody but whoever holds the key deletes what was taken down.
	status, out = asha.decide("reject", "judge", thread.ThreadNo, bad.No)
	expect("rejecting a post that was taken down", status, http.StatusConflict, out)
	if got, want := h.postCount(), 6; got != want {
		t.Errorf("%d posts are stored, want all %d", got, want)
	}
	h.modAction(http.MethodDelete, fmt.Sprintf("/api/boards/judge/threads/%d/posts/%d", thread.ThreadNo, bad.No))
	if got, want := h.postCount(), 5; got != want {
		t.Errorf("after the key deleted one, %d posts are stored, want %d", got, want)
	}
}

// Every decision about a reported post is in the record once, under the name of
// whoever took it, and so is the end of a report that whoever holds the key
// settled by deleting the post.
func TestEveryReportSettledIsRecordedOnce(t *testing.T) {
	h := modServer(t)
	h.addBoard("rrec")
	thread := h.createThread("rrec", "", "", "op")
	var replies []createdPost
	for i := range 5 {
		replies = append(replies, h.reply("rrec", thread.ThreadNo, "", fmt.Sprintf("reply %d", i), false))
	}
	doomed := h.createThread("rrec", "", "", "a thread the key deletes")
	inDoomed := h.reply("rrec", doomed.ThreadNo, "", "a reported reply in it", false)
	h.reply("rrec", doomed.ThreadNo, "", "a reply nobody reported", false)
	asha, ben := h.volunteer("Asha"), h.volunteer("Ben")

	// Two reasons are one post to decide about.
	h.reported("rrec", replies[0].No, "spam", "threat")
	asha.judge("keep", "rrec", thread.ThreadNo, replies[0].No)
	h.reported("rrec", replies[1].No, "sexual", "contact")
	ben.judge("take-down", "rrec", thread.ThreadNo, replies[1].No)
	asha.decide("approve", "rrec", thread.ThreadNo, replies[1].No)
	// What changes nothing is no decision.
	ben.judge("keep", "rrec", thread.ThreadNo, replies[0].No)
	ben.judge("take-down", "rrec", thread.ThreadNo, replies[1].No)
	ben.decide("approve", "rrec", thread.ThreadNo, replies[1].No)
	ben.decide("reject", "rrec", thread.ThreadNo, replies[1].No)
	// The key puts a post back as well, and carries no name.
	h.takenDown(asha, "rrec", thread.ThreadNo, replies[2].No, "other")
	h.approve("rrec", thread.ThreadNo, replies[2].No)
	// Deleting a post settles what it was reported for, and deleting one that
	// was taken down is a decision about it too.
	h.reported("rrec", replies[3].No, "about_me")
	h.modAction(http.MethodDelete, fmt.Sprintf("/api/boards/rrec/threads/%d/posts/%d", thread.ThreadNo, replies[3].No))
	h.takenDown(ben, "rrec", thread.ThreadNo, replies[4].No, "personal_info")
	h.modAction(http.MethodDelete, fmt.Sprintf("/api/boards/rrec/threads/%d/posts/%d", thread.ThreadNo, replies[4].No))
	h.reported("rrec", inDoomed.No, "harassment")
	h.modAction(http.MethodDelete, fmt.Sprintf("/api/boards/rrec/threads/%d", doomed.ThreadNo))

	entry := func(who, action string, p createdPost) string {
		return fmt.Sprintf("%s %s /rrec/%d/%d", who, action, p.ThreadNo, p.No)
	}
	want := []string{
		entry("Asha", "keep", replies[0]),
		entry("Ben", "take_down", replies[1]), entry("Asha", "put_back", replies[1]),
		entry("Asha", "take_down", replies[2]), entry("", "put_back", replies[2]),
		entry("", "reject", replies[3]),
		entry("Ben", "take_down", replies[4]), entry("", "reject", replies[4]),
		entry("", "reject", inDoomed),
	}
	if got := h.record(); !slices.Equal(got, want) {
		t.Errorf("the record is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// After a post was left up the same reason has to come in three more times
// before a moderator is shown it again, so that one person cannot keep a post
// on the list alone and at once. A reason nobody gave before is news, and opens
// at once. A post that was put back is one that was left up.
func TestAPostLeftUpNeedsThreeMoreReportsOfTheSameReason(t *testing.T) {
	h := modServer(t)
	h.addBoard("again")
	thread := h.createThread("again", "", "", "op")
	asha := h.volunteer("Asha")
	settle := map[string]func(t *testing.T, postNo int64){
		"left up": func(t *testing.T, postNo int64) {
			if status, out := asha.judge("keep", "again", thread.ThreadNo, postNo); status != http.StatusOK {
				t.Fatalf("keep: status %d (%v)", status, out)
			}
		},
		"put back": func(t *testing.T, postNo int64) {
			if status, out := asha.judge("take-down", "again", thread.ThreadNo, postNo); status != http.StatusOK {
				t.Fatalf("take down: status %d (%v)", status, out)
			}
			if status, out := asha.decide("approve", "again", thread.ThreadNo, postNo); status != http.StatusOK {
				t.Fatalf("put back: status %d (%v)", status, out)
			}
		},
	}
	for name, settle := range settle {
		t.Run(name, func(t *testing.T) {
			post := h.reply("again", thread.ThreadNo, "", "a reply that was "+name, false)
			listed := func(when string, want ...string) {
				t.Helper()
				var lines []string
				for _, reports := range want {
					lines = append(lines, fmt.Sprintf("/again/%d/%d %s", thread.ThreadNo, post.No, reports))
				}
				if got := asha.reportLines(); !slices.Equal(got, lines) {
					t.Errorf("%s the list is %q, want %q", when, got, lines)
				}
			}
			h.reported("again", post.No, "spam", "spam", "spam", "spam")
			listed("after four reports", "spam:4")
			settle(t, post.No)
			listed("once it was " + name)
			h.reported("again", post.No, "spam", "spam")
			listed("after two more reports")
			h.reported("again", post.No, "spam")
			listed("after a third", "spam:3")
			h.reported("again", post.No, "spam")
			listed("after a fourth", "spam:4")

			settle(t, post.No)
			h.reported("again", post.No, "spam", "threat")
			listed("after one of the same and one of another", "threat:1")
			// Settling it settles everything it was reported for, those still
			// short of being listed included.
			settle(t, post.No)
			h.reported("again", post.No, "spam", "spam", "threat", "threat")
			listed("after two more of each")
			h.reported("again", post.No, "spam")
			listed("after a third of one", "spam:3")
			settle(t, post.No)
		})
	}
}

// What a moderator took down is not waiting for anyone, so the queue leaves it
// out and says how many there are. Asked for by their reason it lists them, the
// last one taken down first, each with what it was reported for and when a
// sweep will delete it.
func TestTheQueueListsTakenDownPostsOnlyWhenAsked(t *testing.T) {
	h := modServer(t)
	h.addBoard("shelf")
	stays := h.createThread("shelf", "", "", "a thread that stays")
	first := h.reply("shelf", stays.ThreadNo, "", "the first to go", false)
	goes := h.createThread("shelf", "a subject", "", "the second to go")
	h.reply("shelf", goes.ThreadNo, "", "a reply that goes with it", false)
	h.hold("shelf", goes.ThreadNo, "i will bring a gun to school tomorrow")
	asha := h.volunteer("Asha")

	h.reported("shelf", first.No, "spam", "spam")
	h.takenDown(asha, "shelf", stays.ThreadNo, first.No, "about_me")
	h.takenDown(asha, "shelf", goes.ThreadNo, goes.No, "harassment")

	for name, ask := range map[string]func(query string) (int, modQueue){
		"a moderator": asha.queue,
		"the key": func(query string) (int, modQueue) {
			var q modQueue
			return h.withKey(http.MethodGet, "/api/held"+query, nil, &q), q
		},
	} {
		for _, query := range []string{"", "?reason=threat"} {
			status, q := ask(query)
			if status != http.StatusOK || q.Total != 1 || len(q.Posts) != 1 || q.Posts[0].Reason != holdThreat ||
				!maps.Equal(q.ByReason, map[string]int{holdThreat: 1, holdGrooming: 0, holdSelfHarm: 0}) || q.TakenDown == nil || *q.TakenDown != 2 {
				t.Errorf("%s, %q: status %d, %+v; want the threat alone and 2 taken down", name, query, status, q)
				continue
			}
			if p := q.Posts[0]; !p.ThreadHidden || p.DeletedAfter != nil || len(p.Reports) != 0 {
				t.Errorf("%s: the threat is listed as %+v, want its thread hidden and nothing about reports", name, p)
			}
		}
		if status, q := ask("?reason=grooming"); status != http.StatusOK || q.Total != 0 || len(q.Posts) != 0 || q.TakenDown == nil || *q.TakenDown != 2 {
			t.Errorf("%s, nothing held for a reason: status %d, %+v", name, status, q)
		}

		status, q := ask("?reason=reported")
		if status != http.StatusOK || q.Total != 2 || len(q.Posts) != 2 || q.ByReason[holdThreat] != 1 || q.TakenDown == nil || *q.TakenDown != 2 {
			t.Fatalf("%s, taken down: status %d, %+v; want both", name, status, q)
		}
		op, reply := q.Posts[0], q.Posts[1]
		if op.No != goes.No || !op.OP || op.Subject != "a subject" || op.Replies != 1 || !op.ThreadHidden || op.ThreadExpired ||
			!slices.Equal(op.Reports, []ReportCount{{"harassment", 1}}) {
			t.Errorf("%s: first is %+v, want the thread, taken down last", name, op)
		}
		if reply.No != first.No || reply.OP || reply.ThreadHidden || reply.Replies != 0 ||
			!slices.Equal(reply.Reports, []ReportCount{{"about_me", 1}, {"spam", 2}}) {
			t.Errorf("%s: second is %+v, want the reply and both its reasons", name, reply)
		}
		for _, p := range q.Posts {
			if p.Reason != heldReported || p.DeletedAfter == nil {
				t.Errorf("%s: %+v; want its reason and when it will be deleted", name, p)
				continue
			}
			if left := time.Until(*p.DeletedAfter); left > 14*24*time.Hour || left < 14*24*time.Hour-time.Minute {
				t.Errorf("%s: post %d is deleted after %v more, want fourteen days", name, p.No, left)
			}
		}
	}

	asha.decide("approve", "shelf", goes.ThreadNo, goes.No)
	if _, q := asha.queue("?reason=reported"); q.Total != 1 || q.Posts[0].No != first.No || *q.TakenDown != 1 {
		t.Errorf("after the thread was put back: %+v, want the reply alone", q)
	}
	if _, q := asha.queue(""); q.Total != 1 || q.Posts[0].ThreadHidden {
		t.Errorf("after the thread was put back the threat in it is %+v, want its thread no longer hidden", q)
	}
}

// A thread that was taken down goes on through its days in the archive, and
// once they are over it cannot be put back: it would show nowhere, and the next
// sweep would delete what was taken down before its fourteen days are out.
func TestNothingIsPutBackIntoAThreadWhoseDaysAreOver(t *testing.T) {
	h := modServer(t)
	h.addBoard("over")
	hidden := h.createThread("over", "", "", "a thread that was taken down")
	thread := h.createThread("over", "", "", "op")
	reply := h.reply("over", thread.ThreadNo, "", "a reply that was taken down", false)
	asha := h.volunteer("Asha")
	h.takenDown(asha, "over", hidden.ThreadNo, hidden.No, "threat")
	h.takenDown(asha, "over", thread.ThreadNo, reply.No, "threat")
	for _, no := range []int64{hidden.ThreadNo, thread.ThreadNo} {
		h.archiveThread("over", no, 100*24*time.Hour)
	}
	if n, err := h.app.store.ExpireHeld(context.Background(), time.Now()); err != nil || n != 2 {
		t.Fatalf("expired %d threads (%v), want both", n, err)
	}

	for _, p := range []createdPost{hidden, reply} {
		if status, out := asha.decide("approve", "over", p.ThreadNo, p.No); status != http.StatusNotFound {
			t.Errorf("a moderator putting post %d back: status %d (%v), want 404", p.No, status, out)
		}
		if status, out := h.approve("over", p.ThreadNo, p.No); status != http.StatusNotFound {
			t.Errorf("the key putting post %d back: status %d (%v), want 404", p.No, status, out)
		}
	}
	_, q := asha.queue("?reason=reported")
	if len(q.Posts) != 2 {
		t.Fatalf("%d posts are taken down, want both still", len(q.Posts))
	}
	for _, p := range q.Posts {
		if !p.ThreadExpired {
			t.Errorf("post %d is listed as %+v, want its thread's days over", p.No, p)
		}
	}
}

/* Two at once -------------------------------------------------------------- */

// Two moderators on the same reported posts at once, one leaving each up and
// one taking it down: each post goes one way, for one of them, and is recorded
// once.
func TestTwoModeratorsOnOneReportAgreeOnWhatBecameOfThePost(t *testing.T) {
	h := modServer(t)
	h.addBoard("pair")
	thread := h.createThread("pair", "", "", "op")
	var posts []createdPost
	for i := range 12 {
		posts = append(posts, h.reply("pair", thread.ThreadNo, "", fmt.Sprintf("reply %d", i), false))
		h.reported("pair", posts[i].No, "harassment")
	}
	asha, ben := h.volunteer("Asha"), h.volunteer("Ben")
	kept, down := make([]int, len(posts)), make([]int, len(posts))
	var wg sync.WaitGroup
	for i, p := range posts {
		wg.Add(2)
		go func() {
			defer wg.Done()
			kept[i], _ = h.copyOf(asha).judge("keep", "pair", p.ThreadNo, p.No)
		}()
		go func() {
			defer wg.Done()
			down[i], _ = h.copyOf(ben).judge("take-down", "pair", p.ThreadNo, p.No)
		}()
	}
	wg.Wait()

	shown := map[int64]bool{}
	for _, p := range fetchThread(t, h, "pair", thread.ThreadNo).Posts {
		shown[p.No] = true
	}
	record := h.record()
	for i, p := range posts {
		place := fmt.Sprintf("/pair/%d/%d", p.ThreadNo, p.No)
		wantRecord := "Asha keep " + place
		switch {
		case kept[i] == http.StatusOK && down[i] == http.StatusConflict:
			if !shown[p.No] {
				t.Errorf("post %d was left up and is not shown", p.No)
			}
		case down[i] == http.StatusOK && kept[i] == http.StatusConflict:
			wantRecord = "Ben take_down " + place
			if shown[p.No] {
				t.Errorf("post %d was taken down and is shown", p.No)
			}
		default:
			t.Errorf("post %d: leaving it up answered %d and taking it down %d, want exactly one of them to do it", p.No, kept[i], down[i])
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
	if got := asha.reportLines(); len(got) != 0 {
		t.Errorf("still on the list: %q", got)
	}
}

// played is a transaction played by hand, for a request to run into. It has
// done query and holds what that locked until release commits it.
func (h *harness) played(query string, args ...any) (pid uint32, release func()) {
	h.t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, h.app.cfg.DatabaseURL)
	if err != nil {
		h.t.Fatalf("connect: %v", err)
	}
	h.t.Cleanup(func() { _ = conn.Close(ctx) })
	tx, err := conn.Begin(ctx)
	if err != nil {
		h.t.Fatalf("begin: %v", err)
	}
	if err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		h.t.Fatalf("backend pid: %v", err)
	}
	if _, err := tx.Exec(ctx, query, args...); err != nil {
		h.t.Fatalf("play %s: %v", query, err)
	}
	return pid, func() {
		h.t.Helper()
		if err := tx.Commit(ctx); err != nil {
			h.t.Fatalf("commit what was played: %v", err)
		}
	}
}

// A decision that arrives while another is under way waits for it, and then
// finds nothing left to decide. The first is played by hand, and so is always
// the one that wins.
func TestADecisionFindsWhatAnotherJustDecided(t *testing.T) {
	h := modServer(t)
	h.addBoard("late")
	thread := h.createThread("late", "", "", "op")
	post := h.reply("late", thread.ThreadNo, "", "a reported reply", false)
	h.reported("late", post.No, "harassment")
	asha := h.volunteer("Asha")

	pid, release := h.played(`WITH post AS (SELECT id FROM posts WHERE no = $1 FOR UPDATE)
		UPDATE reports r SET opened_at = NULL, count = 0 FROM post WHERE r.post_id = post.id`, post.No)
	answered := make(chan int, 1)
	go func() {
		status, _ := asha.judge("take-down", "late", post.ThreadNo, post.No)
		answered <- status
	}()
	h.waitForSpends(pid, 1)
	release()
	if status := <-answered; status != http.StatusConflict {
		t.Errorf("taking down a post that was being left up: status %d, want 409", status)
	}
	if posts := fetchThread(t, h, "late", thread.ThreadNo).Posts; len(posts) != 2 {
		t.Errorf("the thread shows %d posts, want the one that was left up still there", len(posts))
	}
	if got := h.record(); len(got) != 0 {
		t.Errorf("a decision that did nothing was recorded: %q", got)
	}
}

// A report that arrives while its post is being taken down waits, and gets the
// answer for a post nobody can see: nothing is counted against a post after it
// went, so what it was taken down for stays what the moderator saw.
func TestAReportFindsWhatATakeDownJustDid(t *testing.T) {
	h := modServer(t)
	h.addBoard("meet")
	thread := h.createThread("meet", "", "", "op")
	post := h.reply("meet", thread.ThreadNo, "", "a reported reply", false)
	h.reported("meet", post.No, "harassment")

	for _, category := range []string{"harassment", "threat"} {
		h.exec(`UPDATE posts SET held_at = NULL, held_reason = '' WHERE no = $1`, post.No)
		pid, release := h.played(`UPDATE posts SET held_at = now(), held_reason = 'reported' WHERE no = $1`, post.No)
		answered := make(chan int, 1)
		go func() {
			status, _ := h.report("meet", post.No, category)
			answered <- status
		}()
		h.waitForSpends(pid, 1)
		release()
		if status := <-answered; status != http.StatusNotFound {
			t.Errorf("a report for %s that met a take-down: status %d, want 404", category, status)
		}
	}
	var counts string
	if err := h.app.pool.QueryRow(context.Background(),
		`SELECT string_agg(category || ':' || count, ' ' ORDER BY category) FROM reports`).Scan(&counts); err != nil {
		t.Fatal(err)
	}
	if counts != "harassment:1" {
		t.Errorf("the post's reports are %q, want the one from before", counts)
	}
}

// The log has a line for each thing a moderator does about a report, as it has
// for the rest of moderation: what was done and where, and neither who did it
// nor what the post was reported for.
func TestTheLogSaysWhatWasDoneAboutAReport(t *testing.T) {
	var logs syncBuffer
	h := testServerLogging(t, func(cfg *Config) { cfg.ModKey = testModKey }, &logs)
	h.addBoard("lines")
	thread := h.createThread("lines", "", "", "op")
	reply := h.reply("lines", thread.ThreadNo, "", "a reply", false)
	asha := h.volunteer("Ashalata")
	start := len(logs.String())

	h.reported("lines", reply.No, "harassment")
	asha.judge("keep", "lines", thread.ThreadNo, reply.No)
	h.takenDown(asha, "lines", thread.ThreadNo, reply.No, "personal_info")
	asha.decide("approve", "lines", thread.ThreadNo, reply.No)
	h.takenDown(asha, "lines", thread.ThreadNo, thread.No, "personal_info")
	h.approve("lines", thread.ThreadNo, thread.No) // with the key

	var got []string
	for _, line := range strings.Split(strings.TrimSpace(logs.String()[start:]), "\n") {
		if !strings.Contains(line, `"msg":"moderation"`) {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		requireKeys(t, record, "action", "board", "level", "msg", "op", "post", "thread", "time")
		got = append(got, fmt.Sprintf("%v /%v/%v/%v %v", record["action"], record["board"], record["thread"], record["post"], record["op"]))
	}
	want := []string{"keep /lines/1/2 false", "take_down /lines/1/2 false", "put_back /lines/1/2 false",
		"take_down /lines/1/1 true", "put_back /lines/1/1 true"}
	if !slices.Equal(got, want) {
		t.Errorf("the log has\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, word := range []string{"Ashalata", "harassment", "personal_info"} {
		if strings.Contains(logs.String(), word) {
			t.Errorf("the log says %q", word)
		}
	}
}

/* The sweep ---------------------------------------------------------------- */

// downFor makes a post that was taken down one that was taken down that long
// ago.
func (h *harness) downFor(board string, postNo int64, ago time.Duration) {
	h.t.Helper()
	h.exec(`UPDATE posts SET held_at = now() - $3 * interval '1 second'
		WHERE no = $2 AND held_reason = 'reported' AND board_id = (SELECT id FROM boards WHERE slug = $1)`,
		board, postNo, int64(ago.Seconds()))
}

// storedPosts is every post a board still has, held ones included, by number.
func (h *harness) storedPosts(board string) []int64 {
	h.t.Helper()
	rows, err := h.app.pool.Query(context.Background(),
		`SELECT p.no FROM posts p JOIN boards b ON b.id = p.board_id WHERE b.slug = $1 ORDER BY p.no`, board)
	if err != nil {
		h.t.Fatal(err)
	}
	nos, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		h.t.Fatal(err)
	}
	return nos
}

// A post that was taken down is deleted by the first sweep after its fourteen
// days, with its picture and, when it opened a thread, with the thread. It is
// left alone until then, and so is a thread while anything else in it waits for
// a moderator. The size of the sweep's batches changes nothing.
func TestTheSweepDeletesWhatWasTakenDownFourteenDaysAgo(t *testing.T) {
	const day = 24 * time.Hour
	for _, batch := range []int{1, sweepBatchSize} {
		t.Run(fmt.Sprintf("batches of %d", batch), func(t *testing.T) {
			var logs syncBuffer
			h := testServerLogging(t, func(cfg *Config) { cfg.ModKey = testModKey }, &logs)
			h.addBoard("fort")
			asha := h.volunteer("Asha")
			img := pngBytes(t, 12, 12)
			picture := func(threadNo int64, body string) createdPost {
				t.Helper()
				var made createdPost
				if status := h.upload(repliesPath("fort", threadNo), map[string]string{"body": body}, "a.png", img, &made); status != http.StatusCreated {
					t.Fatalf("%q: status %d (%s)", body, status, made.Error)
				}
				return made
			}
			var stay, gone []int64

			// Replies: one past its days, one a minute short of them, and one
			// the filter has held for longer than either.
			thread := h.createThread("fort", "", "", "a thread that stays")
			published := h.reply("fort", thread.ThreadNo, "", "a reply that stays", false)
			due, early := picture(thread.ThreadNo, "past its days"), picture(thread.ThreadNo, "a minute short")
			held := h.hold("fort", thread.ThreadNo, "thinspo")
			h.takenDown(asha, "fort", thread.ThreadNo, due.No, "spam")
			h.takenDown(asha, "fort", thread.ThreadNo, early.No, "spam")
			h.downFor("fort", due.No, 14*day+time.Minute)
			h.downFor("fort", early.No, 14*day-time.Minute)
			h.exec(`UPDATE posts SET held_at = now() - interval '100 days' WHERE no = $1`, held.No)
			stay, gone = append(stay, thread.No, published.No, early.No, held.No), append(gone, due.No)

			// Threads taken down fifteen days ago: one nothing waits in, whose
			// replies go with it, one of them past its own days too; and one for
			// each thing that can wait in it.
			opened := func(what string, wait func(op createdPost) int64) []int64 {
				t.Helper()
				op := h.createThread("fort", "", "", what)
				nos := []int64{op.No, h.reply("fort", op.ThreadNo, "", "a reply in "+what, false).No}
				if wait != nil {
					nos = append(nos, wait(op))
				}
				h.takenDown(asha, "fort", op.ThreadNo, op.No, "threat")
				h.downFor("fort", op.No, 15*day)
				return nos
			}
			takenDown := func(ago time.Duration) func(createdPost) int64 {
				return func(op createdPost) int64 {
					reply := picture(op.ThreadNo, "taken down before its thread")
					h.takenDown(asha, "fort", op.ThreadNo, reply.No, "about_me")
					h.downFor("fort", reply.No, ago)
					return reply.No
				}
			}
			gone = append(gone, opened("a thread nothing waits in", nil)...)
			gone = append(gone, opened("a thread with a reply past its days too", takenDown(20*day))...)
			stay = append(stay, opened("a thread with a reply short of its days", takenDown(2*day))...)
			stay = append(stay, opened("a thread with a held reply", func(op createdPost) int64 {
				return h.hold("fort", op.ThreadNo, "kys, held in a thread").No
			})...)
			stay = append(stay, opened("a thread with a report waiting", func(op createdPost) int64 {
				reply := h.reply("fort", op.ThreadNo, "", "reported before its thread went", false)
				h.reported("fort", reply.No, "contact")
				return reply.No
			})...)

			all := slices.Concat(stay, gone)
			slices.Sort(all)
			slices.Sort(stay)
			if got := h.storedPosts("fort"); !slices.Equal(got, all) {
				t.Fatalf("before the sweep the board has %v, want %v", got, all)
			}
			if files := filesUnder(t, h.app.cfg.UploadDir); len(files) != 8 {
				t.Fatalf("before the sweep there are %d files, want four pictures in two sizes", len(files))
			}
			before := fetchThread(t, h, "fort", thread.ThreadNo).Thread

			report, err := h.app.sweep(context.Background(), time.Now(), batch)
			if err != nil {
				t.Fatalf("sweep: %v", err)
			}
			if got := h.storedPosts("fort"); !slices.Equal(got, stay) {
				t.Errorf("after the sweep the board has %v, want %v", got, stay)
			}
			if files := filesUnder(t, h.app.cfg.UploadDir); len(files) != 4 {
				t.Errorf("after the sweep there are %d files, want those of the two that stay", len(files))
			}
			if n := h.countRows("reports"); n != 6 {
				t.Errorf("after the sweep %d reports are stored, want the 6 of the posts that stay", n)
			}
			// Four posts taken down went, three of them in two threads, and one
			// reply more with each thread.
			want := SweepReport{Threads: 2, Posts: 6, Attachments: 2, TakenDown: 4, BlobsRemoved: 4}
			if report != want {
				t.Errorf("the sweep reports %+v, want %+v", report, want)
			}
			_, record, _ := strings.Cut(logs.String(), `"msg":"sweep"`)
			if !strings.HasPrefix(record, `,"threads":2,"posts":6,"attachments":2,"taken_down":4,`) {
				t.Errorf("the sweep's record in the log is %q", record)
			}
			if got, want := fmt.Sprintf("%+v", fetchThread(t, h, "fort", thread.ThreadNo).Thread), fmt.Sprintf("%+v", before); got != want {
				t.Errorf("a thread that lost a reply nobody could see is now\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// An archived thread whose days are over waits in the database, out of public
// view, for whatever in it a moderator has not settled: a report nobody has
// read, and a post that was taken down until its fourteen days are out.
func TestAThreadPastItsDaysWaitsForItsReports(t *testing.T) {
	h := modServer(t)
	h.addBoard("wait")
	asha := h.volunteer("Asha")
	past := func(body string) (thread, reply createdPost) {
		t.Helper()
		thread = h.createThread("wait", "", "", body)
		reply = h.reply("wait", thread.ThreadNo, "", "a reply in "+body, false)
		return thread, reply
	}
	unread, unreadReply := past("a thread with a report nobody has read")
	down, downReply := past("a thread with a reply that was taken down")
	settled, settledReply := past("a thread whose report was settled")
	h.reported("wait", unreadReply.No, "threat")
	h.takenDown(asha, "wait", down.ThreadNo, downReply.No, "threat")
	h.reported("wait", settledReply.No, "threat")
	asha.judge("keep", "wait", settled.ThreadNo, settledReply.No)
	for _, p := range []createdPost{unread, down, settled} {
		h.archiveThread("wait", p.ThreadNo, 100*24*time.Hour)
	}
	sweep := func() {
		t.Helper()
		if _, err := h.app.Sweep(context.Background()); err != nil {
			t.Fatalf("sweep: %v", err)
		}
	}
	stored := func(when string, want ...int64) {
		t.Helper()
		if got := h.storedPosts("wait"); !slices.Equal(got, want) {
			t.Errorf("%s the board has %v, want %v", when, got, want)
		}
		if archive := fetchArchive(t, h, "wait"); len(archive.Threads) != 0 {
			t.Errorf("%s the archive lists %+v, want nothing", when, archive.Threads)
		}
	}

	sweep()
	stored("after the first sweep", unread.No, unreadReply.No, down.No, downReply.No)
	for _, p := range []createdPost{unread, down} {
		if status := h.threadStatus("wait", p.ThreadNo); status != http.StatusNotFound {
			t.Errorf("a thread past its days answers %d, want 404", status)
		}
	}
	if got, want := asha.reportLines(), []string{fmt.Sprintf("/wait/%d/%d threat:1", unread.ThreadNo, unreadReply.No)}; !slices.Equal(got, want) {
		t.Errorf("the list is %q, want %q still on it", got, want)
	}

	// Once it is settled the next sweep deletes the thread, as it would have.
	if status, out := asha.judge("keep", "wait", unread.ThreadNo, unreadReply.No); status != http.StatusOK {
		t.Fatalf("keep: status %d (%v)", status, out)
	}
	sweep()
	stored("after the report was settled", down.No, downReply.No)
	// And the sweep that deletes the reply deletes its thread.
	h.downFor("wait", downReply.No, 14*24*time.Hour+time.Minute)
	sweep()
	stored("after the reply's fourteen days")
}

// A sweep that cannot delete what was taken down deletes nothing else either:
// it stops there and says so, as it does when any of its batches fails.
func TestASweepThatCannotDeleteWhatWasTakenDownStops(t *testing.T) {
	h := modServer(t)
	h.addBoard("stuck")
	asha := h.volunteer("Asha")
	thread := h.createThread("stuck", "", "", "op")
	reply := h.reply("stuck", thread.ThreadNo, "", "a reply that cannot be deleted", false)
	h.takenDown(asha, "stuck", thread.ThreadNo, reply.No, "spam")
	h.downFor("stuck", reply.No, 15*24*time.Hour)
	old := h.createThread("stuck", "", "", "a thread whose days are over")
	h.archiveThread("stuck", old.ThreadNo, 100*24*time.Hour)
	h.exec(`CREATE FUNCTION refuse_delete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'not this one'; END $$`)
	h.exec(`CREATE TRIGGER refuse_delete BEFORE DELETE ON posts FOR EACH ROW WHEN (OLD.held_reason = 'reported') EXECUTE FUNCTION refuse_delete()`)

	report, err := h.app.Sweep(context.Background())
	if err == nil || !strings.Contains(err.Error(), "sweep posts taken down: ") || !strings.Contains(err.Error(), "not this one") {
		t.Errorf("the sweep's error is %v, want it to say what failed", err)
	}
	if report != (SweepReport{}) {
		t.Errorf("the sweep reports %+v, want nothing done", report)
	}
	if got, want := h.storedPosts("stuck"), []int64{thread.No, reply.No, old.No}; !slices.Equal(got, want) {
		t.Errorf("the board has %v, want %v", got, want)
	}
}

// A post that somebody is putting back as the sweep runs is left to them: the
// sweep does not wait for it, and it is there afterwards.
func TestTheSweepLeavesAPostThatIsBeingPutBack(t *testing.T) {
	h := modServer(t)
	h.addBoard("back")
	asha := h.volunteer("Asha")
	thread := h.createThread("back", "", "", "op")
	saved := h.reply("back", thread.ThreadNo, "", "a reply somebody puts back", false)
	other := h.reply("back", thread.ThreadNo, "", "a reply nobody puts back", false)
	hidden := h.createThread("back", "", "", "a thread somebody puts back")
	h.takenDown(asha, "back", thread.ThreadNo, saved.No, "spam")
	h.takenDown(asha, "back", hidden.ThreadNo, hidden.No, "spam")
	gone := h.createThread("back", "", "", "another thread, with nobody at it")
	h.takenDown(asha, "back", gone.ThreadNo, gone.No, "spam")
	for _, p := range []createdPost{saved, hidden, gone} {
		h.downFor("back", p.No, 15*24*time.Hour)
	}

	_, release := h.played(`WITH post AS (UPDATE posts SET held_at = NULL, held_reason = '' WHERE no IN ($1, $2) RETURNING thread_id)
		UPDATE threads SET held_at = NULL FROM post WHERE id = post.thread_id`, saved.No, hidden.No)
	// The step alone: the open transaction would keep a whole sweep from the
	// end of its vacuum.
	swept, err := h.app.store.SweepTakenDown(context.Background(), time.Now(), sweepBatchSize)
	if want := (SweptThreads{Threads: 1, Posts: 1, TakenDown: 1}); err != nil || swept != want {
		t.Errorf("the sweep deleted %+v (%v), want %+v", swept, err, want)
	}
	release()
	if got, want := h.storedPosts("back"), []int64{thread.No, saved.No, other.No, hidden.No}; !slices.Equal(got, want) {
		t.Errorf("after the sweep the board has %v, want %v", got, want)
	}
}
