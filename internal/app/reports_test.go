package app

import (
	"context"
	"encoding/json"
	"fmt"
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
	Replies       int             `json:"replies"`
	Hidden        bool            `json:"hidden"`
	ThreadHidden  bool            `json:"thread_hidden"`
	ThreadExpired bool            `json:"thread_expired"`
	Attachment    *Attachment     `json:"attachment"`
	Campus        *CampusSecurity `json:"campus"`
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

// A post can be reported for these reasons and no others, listed with what can
// least wait first. Child abuse has one of its own, which nothing else shares,
// so that nobody has to look for it under another name.
func TestWhatAPostCanBeReportedFor(t *testing.T) {
	want := []string{"child_abuse", "threat", "self_harm", "about_me", "sexual",
		"contact", "personal_info", "harassment", "spam", "other"}
	if !slices.Equal(reportCategories, want) {
		t.Errorf("a post can be reported for %q, want %q", reportCategories, want)
	}
	if !slices.Equal(urgentReports, want[:4]) {
		t.Errorf("urgent are %q, want the first four, %q", urgentReports, want[:4])
	}
}

// Any reader can report a post, and a moderator then finds it on a list, the
// most serious first and the longest waiting before the others, with why it was
// reported and how often.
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
	h.reported("two", elsewhere.No, "threat")
	h.reported("rep", first.No, "spam")
	h.reported("rep", thread.No, "harassment")
	h.reported("rep", first.No, "spam", "threat")
	h.reported("rep", third.No, "child_abuse")

	place := fmt.Sprintf("/rep/%d/", thread.ThreadNo)
	want := []string{
		fmt.Sprintf("%s%d child_abuse:1", place, third.No),
		fmt.Sprintf("/two/%d/%d threat:1", elsewhere.ThreadNo, elsewhere.No),
		fmt.Sprintf("%s%d threat:1 spam:2", place, first.No),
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
	if reply := list.Posts[2]; reply.OP || reply.Subject != "" || reply.Name != "Mira" || reply.Body != "the first reply" || reply.Replies != 0 {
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
		"the reason of a take-down":    {"see", reply.No, heldTakenDown, http.StatusBadRequest},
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
// has to look: that something waits, and whether it is urgent, which a child, a
// threat, a life and what is about the reader themselves are. It names no post
// and no reason. Of the reports themselves it has the request, as it has every
// request, and nowhere is there anything about who sent one.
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
	posts := map[string]createdPost{}
	for _, category := range reportCategories {
		posts[category] = h.reply("quietboard", thread.ThreadNo, "", "a reply for "+category, false)
	}
	asha := h.volunteer("Asha")
	waitUntil(t, "the sign-in is logged", func() bool { return strings.Contains(logs.String(), "/api/mod/session") })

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

	urgent := []string{"child_abuse", "threat", "self_harm", "about_me"}
	for category, post := range posts {
		expect(post.No, category, fmt.Sprintf("urgent %v", slices.Contains(urgent, category)))
	}
	// It is said once, until a moderator has settled it and enough new reports
	// put the post back on the list.
	expect(reply.No, "threat", "urgent true")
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
	// it quotes a post, and another quotes it. A reply in the thread that goes
	// quotes that same post, and is quoted from here in its turn.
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
	inside := upload(repliesPath("down", goes.ThreadNo), fmt.Sprintf(">>%d\nmarkerinside", quoted.No), "")
	across := h.reply("down", stays.ThreadNo, "", fmt.Sprintf(">>%d quoting the other thread", inside.No), true)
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
	// links counts the links that three posts of the thread that stays have to
	// others and from others.
	links := func() (found []int) {
		t.Helper()
		for _, p := range fetchThread(t, h, "down", stays.ThreadNo).Posts {
			if p.No == quoted.No || p.No == quoting.No || p.No == across.No {
				found = append(found, len(p.Quotes)+len(p.Backlinks))
			}
		}
		return found
	}
	if got := links(); !slices.Equal(got, []int{2, 1, 1}) {
		t.Fatalf("before anything was taken down the three posts have %v links, want 2, 1 and 1", got)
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
	if got := links(); !slices.Equal(got, []int{0, 0, 0}) {
		t.Errorf("the three posts still have %v links to what is hidden, want none", got)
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
		if status, out := asha.decide("put-back", "down", p.ThreadNo, p.No); status != http.StatusOK || out["put_back"] != true {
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
	// And nobody but whoever holds the key deletes a post.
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
	asha.decide("put-back", "rrec", thread.ThreadNo, replies[1].No)
	// What changes nothing is no decision.
	ben.judge("keep", "rrec", thread.ThreadNo, replies[0].No)
	ben.judge("take-down", "rrec", thread.ThreadNo, replies[1].No)
	ben.decide("approve", "rrec", thread.ThreadNo, replies[1].No)
	ben.decide("reject", "rrec", thread.ThreadNo, replies[1].No)
	// The key puts a post back as well, and carries no name.
	h.takenDown(asha, "rrec", thread.ThreadNo, replies[2].No, "other")
	h.keyDecides("put-back", "rrec", thread.ThreadNo, replies[2].No)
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
		entry("", "delete", replies[3]),
		entry("Ben", "take_down", replies[4]), entry("", "delete", replies[4]),
		entry("", "delete", inDoomed),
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
			if status, out := asha.decide("put-back", "again", thread.ThreadNo, postNo); status != http.StatusOK {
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

// A post that was taken down goes on saying what it was reported for when the
// moderator read it. Reports that were still too few to be shown are not among
// that.
func TestATakenDownPostSaysWhatTheModeratorWasShown(t *testing.T) {
	h := modServer(t)
	h.addBoard("shown")
	thread := h.createThread("shown", "", "", "op")
	post := h.reply("shown", thread.ThreadNo, "", "a reply", false)
	asha := h.volunteer("Asha")
	h.reported("shown", post.No, "spam")
	if status, out := asha.judge("keep", "shown", thread.ThreadNo, post.No); status != http.StatusOK {
		t.Fatalf("keep: status %d (%v)", status, out)
	}
	h.reported("shown", post.No, "spam", "spam", "harassment", "harassment")
	if got, want := asha.reportLines(), fmt.Sprintf("/shown/%d/%d harassment:2", thread.ThreadNo, post.No); !slices.Equal(got, []string{want}) {
		t.Fatalf("the list of reports is %q, want %q", got, want)
	}
	if status, out := asha.judge("take-down", "shown", thread.ThreadNo, post.No); status != http.StatusOK {
		t.Fatalf("take down: status %d (%v)", status, out)
	}
	if _, q := asha.queue("?reason=removed"); len(q.Posts) != 1 || !slices.Equal(q.Posts[0].Reports, []ReportCount{{"harassment", 2}}) {
		t.Errorf("the removed posts are %+v, want the one, reported for harassment twice", q.Posts)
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
		h.exec(`UPDATE posts SET held_at = NULL, held_reason = '', removed_at = NULL WHERE no = $1`, post.No)
		pid, release := h.played(`UPDATE posts SET held_at = now(), held_reason = $2, removed_at = now() WHERE no = $1`,
			post.No, heldTakenDown)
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
	asha.decide("put-back", "lines", thread.ThreadNo, reply.No)
	h.takenDown(asha, "lines", thread.ThreadNo, thread.No, "personal_info")
	h.keyDecides("put-back", "lines", thread.ThreadNo, thread.No)

	got := moderationLines(t, logs.String()[start:])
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
