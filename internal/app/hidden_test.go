package app

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// aboutMe reports a post as being about whoever sends the report, and returns
// whether that hid it.
func (h *harness) aboutMe(board string, postNo int64) bool {
	h.t.Helper()
	status, out := h.report(board, postNo, "about_me")
	hidden, said := out["hidden"].(bool)
	if status != http.StatusOK || out["received"] != true || !said {
		h.t.Fatalf("report /%s/ No. %d as about me: status %d (%v), want 200, received, and whether it is hidden", board, postNo, status, out)
	}
	return hidden
}

// hiddenLines is the list of reports in short, those a reader cannot see while
// they wait marked with a star.
func (v volunteer) hiddenLines() []string {
	v.t.Helper()
	status, list := v.reports()
	if status != http.StatusOK || list.Total != len(list.Posts) {
		v.t.Fatalf("GET /api/mod/reports: status %d (%s), %d posts of %d", status, list.Error, len(list.Posts), list.Total)
	}
	lines := []string{}
	for _, p := range list.Posts {
		line := p.line()
		if p.Hidden {
			line = "*" + line
		}
		lines = append(lines, line)
	}
	return lines
}

// The first report that says a post is about the reader who sends it takes the
// post out of everything readers can see, with its thread if it opened one, and
// it waits on the list of reports, for nothing else can be done about it. A
// moderator who leaves it up makes each of those views what it was before, and
// the same report does not hide it a second time. No other reason hides
// anything.
func TestTheFirstReportThatAPostIsAboutItsReaderHidesIt(t *testing.T) {
	h := modServer(t)
	h.addBoard("mine")
	img := pngBytes(t, 12, 12)
	asha := h.volunteer("Asha")
	stays := h.createThread("mine", "staying", "", "a thread that stays")
	quoted := h.reply("mine", stays.ThreadNo, "", "a reply to be quoted", false)
	var reply createdPost
	if status := h.upload(repliesPath("mine", stays.ThreadNo), map[string]string{"body": fmt.Sprintf(">>%d\nmarkerreply", quoted.No)}, "a.png", img, &reply); status != http.StatusCreated {
		t.Fatalf("reply with a picture: status %d (%s)", status, reply.Error)
	}
	h.reply("mine", stays.ThreadNo, "", fmt.Sprintf(">>%d quoting it", reply.No), true)
	goes := h.createThread("mine", "markersubject", "", "markergoes")
	inside := h.reply("mine", goes.ThreadNo, "", "markerinside", false)
	old := h.createThread("mine", "", "", "markerold")
	h.archiveThread("mine", old.ThreadNo, time.Hour)
	h.createThread("mine", "", "", "the newest thread")
	fine := h.reply("mine", stays.ThreadNo, "", "a reply reported for everything else", true)
	picture := h.pictureOf("mine", stays.ThreadNo, reply.No)

	before := readersSee(t, h, "mine")
	_, never := h.rawGet("/api/boards/mine/posts/999")
	for _, category := range reportCategories {
		if category == "about_me" {
			continue
		}
		if status, out := h.report("mine", fine.No, category); status != http.StatusOK || out["received"] != true || out["hidden"] != false {
			t.Errorf("a report for %s: status %d (%v), want it received and nothing hidden", category, status, out)
		}
	}
	if now := readersSee(t, h, "mine"); now != before {
		t.Errorf("reports for the other reasons changed what readers see:\n%s\nwas\n%s", now, before)
	}
	asha.judge("keep", "mine", fine.ThreadNo, fine.No)

	posts := []createdPost{reply, goes, old}
	for _, p := range posts {
		if !h.aboutMe("mine", p.No) {
			t.Errorf("the first report that post %d is about somebody did not hide it", p.No)
		}
	}
	after := readersSee(t, h, "mine")
	for _, marker := range []string{"markerreply", "markersubject", "markergoes", "markerinside", "markerold", picture} {
		if !strings.Contains(before, marker) {
			t.Fatalf("before the reports no view shows %q", marker)
		}
		if strings.Contains(after, marker) {
			t.Errorf("a public view still shows %q", marker)
		}
	}
	for _, no := range []int64{reply.No, goes.No, inside.No, old.No} {
		if status, body := h.rawGet(fmt.Sprintf("/api/boards/mine/posts/%d", no)); status != http.StatusNotFound || body != never {
			t.Errorf("resolving post %d: %d %q, want what a number nobody has answers, %q", no, status, body, never)
		}
		if status, out := h.report("mine", no, "about_me"); status != http.StatusNotFound {
			t.Errorf("reporting post %d once it is hidden: status %d (%v), want 404", no, status, out)
		}
	}
	if status := h.mod(http.MethodGet, picture, "", "", nil); status != http.StatusNotFound {
		t.Errorf("the hidden reply's picture: status %d, want 404", status)
	}

	want := []string{
		fmt.Sprintf("*/mine/%d/%d about_me:1", stays.ThreadNo, reply.No),
		fmt.Sprintf("*/mine/%d/%d about_me:1", goes.ThreadNo, goes.No),
		fmt.Sprintf("*/mine/%d/%d about_me:1", old.ThreadNo, old.No),
	}
	if got := asha.hiddenLines(); !slices.Equal(got, want) {
		t.Errorf("the list is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for name, ask := range h.bothQueues(asha) {
		if status, q := ask(""); status != http.StatusOK || q.Total != 0 || len(q.Posts) != 0 || q.Removed == nil || *q.Removed != 0 ||
			!maps.Equal(q.ByReason, map[string]int{holdThreat: 0, holdGrooming: 0, holdSelfHarm: 0, holdLink: 0}) {
			t.Errorf("%s: status %d, %+v; want none of them among what the content filter holds", name, status, q)
		}
	}

	for _, p := range posts {
		if status, out := asha.judge("keep", "mine", p.ThreadNo, p.No); status != http.StatusOK || out["kept"] != true {
			t.Fatalf("leave post %d up: status %d (%v), want 200 and kept", p.No, status, out)
		}
	}
	if again := readersSee(t, h, "mine"); again != before {
		t.Errorf("after they were left up readers see\n%s\nand before the reports\n%s", again, before)
	}
	for range 3 {
		if h.aboutMe("mine", reply.No) {
			t.Error("a post that was left up was hidden again")
		}
	}
	if got, want := asha.hiddenLines(), []string{fmt.Sprintf("/mine/%d/%d about_me:3", stays.ThreadNo, reply.No)}; !slices.Equal(got, want) {
		t.Errorf("after three more reports the list is %q, want %q", got, want)
	}
}

// pictureOf is the address of a post's picture, as its thread gives it.
func (h *harness) pictureOf(board string, threadNo, postNo int64) string {
	h.t.Helper()
	for _, p := range fetchThread(h.t, h, board, threadNo).Posts {
		if p.No == postNo && p.Attachment != nil {
			return p.Attachment.URL
		}
	}
	h.t.Fatalf("/%s/ No. %d shows no picture", board, postNo)
	return ""
}

// While a report hides a post, a moderator can leave it up or take it down, and
// whoever holds the key can remove it or delete it. It is not one that the
// content filter holds, nor one that was removed, so nothing that is about those
// moves it. Taken down, it is a removed post like any other.
func TestAPostHiddenByAReportIsDecidedAsAReportedOne(t *testing.T) {
	h := modServer(t)
	h.addBoard("decide")
	thread := h.createThread("decide", "", "", "op")
	down := h.reply("decide", thread.ThreadNo, "", "one a moderator takes down", false)
	byKey := h.reply("decide", thread.ThreadNo, "", "one the key removes", false)
	deleted := h.reply("decide", thread.ThreadNo, "", "one the key deletes", false)
	asha := h.volunteer("Asha")
	before := readersSee(t, h, "decide")
	posts := []createdPost{down, byKey, deleted}
	for _, p := range posts {
		if !h.aboutMe("decide", p.No) {
			t.Fatalf("post %d was not hidden", p.No)
		}
	}
	hidden := readersSee(t, h, "decide")

	for _, p := range posts {
		for _, action := range []string{"approve", "reject", "put-back"} {
			if status, out := asha.decide(action, "decide", p.ThreadNo, p.No); status != http.StatusConflict {
				t.Errorf("a moderator, %s post %d: status %d (%v), want 409", action, p.No, status, out)
			}
		}
		for _, action := range []string{"approve", "put-back"} {
			if status, out := h.keyDecides(action, "decide", p.ThreadNo, p.No); status != http.StatusConflict {
				t.Errorf("the key, %s post %d: status %d (%v), want 409", action, p.No, status, out)
			}
		}
	}
	if now := readersSee(t, h, "decide"); now != hidden || len(h.record()) != 0 {
		t.Errorf("after all of that was refused readers see\n%s\nand saw\n%s\nand the record is %q", now, hidden, h.record())
	}

	if status, out := asha.judge("take-down", "decide", down.ThreadNo, down.No); status != http.StatusOK || out["taken_down"] != true {
		t.Fatalf("take down: status %d (%v), want 200 and taken_down", status, out)
	}
	if status, out := h.keyDecides("remove", "decide", byKey.ThreadNo, byKey.No); status != http.StatusOK || out["removed"] != true {
		t.Fatalf("remove with the key: status %d (%v), want 200 and removed", status, out)
	}
	h.modAction(http.MethodDelete, fmt.Sprintf("/api/boards/decide/threads/%d/posts/%d", deleted.ThreadNo, deleted.No))
	if now := readersSee(t, h, "decide"); now != hidden {
		t.Errorf("once they are decided readers see\n%s\nand saw\n%s", now, hidden)
	}
	if got := asha.hiddenLines(); len(got) != 0 {
		t.Errorf("still on the list: %q", got)
	}
	_, q := asha.queue("?reason=removed")
	if !slices.Equal(removedNos(q), []int64{byKey.No, down.No}) {
		t.Fatalf("the removed posts are %v, want %v", removedNos(q), []int64{byKey.No, down.No})
	}
	for _, p := range q.Posts {
		if p.Reason != heldTakenDown || !slices.Equal(p.Reports, []ReportCount{{"about_me", 1}}) {
			t.Errorf("post %d is listed as %+v, want it taken down for the report", p.No, p)
		}
		if status, out := asha.decide("put-back", "decide", p.ThreadNo, p.No); status != http.StatusOK {
			t.Errorf("put post %d back: status %d (%v), want 200", p.No, status, out)
		}
	}
	entry := func(who, action string, p createdPost) string {
		return fmt.Sprintf("%s %s /decide/%d/%d", who, action, p.ThreadNo, p.No)
	}
	want := []string{
		entry("Asha", "take_down", down), entry("", "take_down", byKey), entry("", "delete", deleted),
		entry("Asha", "put_back", byKey), entry("Asha", "put_back", down),
	}
	if got := h.record(); !slices.Equal(got, want) {
		t.Errorf("the record is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if h.aboutMe("decide", down.No) {
		t.Error("a post that was put back was hidden again")
	}
	h.modAction(http.MethodDelete, fmt.Sprintf("/api/boards/decide/threads/%d/posts/%d", byKey.ThreadNo, byKey.No))
	h.modAction(http.MethodDelete, fmt.Sprintf("/api/boards/decide/threads/%d/posts/%d", down.ThreadNo, down.No))
	if got := len(fetchThread(t, h, "decide", thread.ThreadNo).Posts); got != 1 {
		t.Errorf("the thread shows %d posts, want its opening post alone; before anything it was\n%s", got, before)
	}
}

// At most five posts are hidden this way at any moment, so that nobody can empty
// a board with reports. One more stays up until a moderator has decided, which
// is what every other reported post does, and only a post's first such report
// can hide it. A decision makes room, and so does a legal hold, which takes the
// post off the list. A pinned thread is never hidden: whoever holds the key has
// read it.
func TestReportsHideFivePostsAtMost(t *testing.T) {
	h := modServer(t)
	h.addBoard("five")
	thread := h.createThread("five", "", "", "op")
	pinned := h.createThread("five", "", "", "a pinned thread")
	h.modAction(http.MethodPost, fmt.Sprintf("/api/boards/five/threads/%d/sticky", pinned.ThreadNo))
	inPinned := h.reply("five", pinned.ThreadNo, "", "a reply in it", false)
	var posts []createdPost
	for i := range 10 {
		posts = append(posts, h.reply("five", thread.ThreadNo, "", fmt.Sprintf("reply %d", i), false))
	}
	asha := h.volunteer("Asha")
	expect := func(p createdPost, want bool, why string) {
		t.Helper()
		if got := h.aboutMe("five", p.No); got != want {
			t.Errorf("%s: hidden %v, want %v", why, got, want)
		}
		if got := h.shows("five", p.ThreadNo, p.No); got == want {
			t.Errorf("%s: a reader sees it: %v", why, got)
		}
	}

	expect(pinned, false, "a pinned thread")
	expect(inPinned, true, "a reply in it, the first post hidden")
	for i, p := range posts[:4] {
		expect(p, true, fmt.Sprintf("post %d", i+2))
	}
	expect(posts[4], false, "a sixth post")
	if status, _ := asha.judge("keep", "five", posts[0].ThreadNo, posts[0].No); status != http.StatusOK {
		t.Fatalf("keep: status %d", status)
	}
	expect(posts[4], false, "a second report of the sixth")
	expect(posts[5], true, "the next one, once a moderator has decided about one")
	expect(posts[6], false, "one more")
	h.marked("five", posts[1].ThreadNo, posts[1].No)
	expect(posts[7], true, "the next one, once one is under a legal hold")
	expect(posts[8], false, "one more again")

	// The one under a legal hold is off the list, and not for a moderator to
	// decide.
	for _, line := range asha.hiddenLines() {
		if strings.Contains(line, fmt.Sprintf("/%d about_me", posts[1].No)) {
			t.Errorf("a post under a legal hold is on the list: %s", line)
		}
	}
	for _, action := range []string{"keep", "take-down"} {
		if status, out := asha.judge(action, "five", posts[1].ThreadNo, posts[1].No); status != http.StatusNotFound {
			t.Errorf("%s one under a legal hold: status %d (%v), want 404", action, status, out)
		}
	}
	h.unmarked("five", posts[1].ThreadNo, posts[1].No)
	if status, out := asha.judge("keep", "five", posts[1].ThreadNo, posts[1].No); status != http.StatusOK {
		t.Errorf("keep it once the hold is lifted: status %d (%v), want 200", status, out)
	}
}

// shows says whether a reader finds a post in its thread.
func (h *harness) shows(board string, threadNo, postNo int64) bool {
	h.t.Helper()
	if h.threadStatus(board, threadNo) != http.StatusOK {
		return false
	}
	return slices.ContainsFunc(fetchThread(h.t, h, board, threadNo).Posts, func(p Post) bool { return p.No == postNo })
}

// Reports that arrive together hide no more posts than ones that come one after
// another, and each is told what became of its own.
func TestReportsAtOnceHideFivePostsAtMost(t *testing.T) {
	h := modServer(t)
	h.addBoard("rush")
	var posts []createdPost
	for i := range 16 {
		// A thread each, so that no two wait for each other's.
		posts = append(posts, h.createThread("rush", "", "", fmt.Sprintf("thread %d", i)))
	}
	told := make([]bool, len(posts))
	var wg sync.WaitGroup
	for i, p := range posts {
		reader := h.browser()
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, out := reader.report("rush", p.No, "about_me")
			told[i], _ = out["hidden"].(bool)
		}()
	}
	wg.Wait()
	hidden := 0
	for i, p := range posts {
		if told[i] == h.shows("rush", p.ThreadNo, p.No) {
			t.Errorf("thread %d: its report was told that it is hidden: %v; and a reader sees it: %v", p.ThreadNo, told[i], !told[i])
		}
		if told[i] {
			hidden++
		}
	}
	if hidden != hiddenByReports || hiddenByReports != 5 {
		t.Errorf("%d threads were hidden, want %d, which is to be 5", hidden, hiddenByReports)
	}
}

// A report that arrives while another is taking the last free place waits, and
// then finds it taken. The first is played by hand, and so is always the one
// that gets it.
func TestAReportFindsTheLastPlaceJustTaken(t *testing.T) {
	h := modServer(t)
	h.addBoard("last")
	for i := range hiddenByReports - 1 {
		if !h.aboutMe("last", h.createThread("last", "", "", fmt.Sprintf("thread %d", i)).No) {
			t.Fatalf("report %d hid nothing", i+1)
		}
	}
	first := h.createThread("last", "", "", "reported first")
	second := h.createThread("last", "", "", "reported a moment later")

	pid, release := h.played(`WITH turn AS (SELECT pg_advisory_xact_lock($1))
		UPDATE posts SET held_at = now(), held_reason = $2 FROM turn WHERE no = $3`,
		int64(hideReportedLockID), heldReported, first.No)
	hidden := make(chan any, 1)
	go func() {
		_, out := h.report("last", second.No, "about_me")
		hidden <- out["hidden"]
	}()
	h.waitForSpends(pid, 1)
	release()
	if got := <-hidden; got != false || !h.shows("last", second.ThreadNo, second.No) {
		t.Errorf("the report was told that its post is hidden: %v; want no, with the post still up", got)
	}
}
