package app

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const day = 24 * time.Hour

// keyDecides has whoever holds the moderation key do action about a post:
// approve it, remove it or put it back.
func (h *harness) keyDecides(action, board string, threadNo, postNo int64) (int, map[string]any) {
	h.t.Helper()
	var out map[string]any
	path := fmt.Sprintf("/api/boards/%s/threads/%d/posts/%d/%s", board, threadNo, postNo, action)
	return h.withKey(http.MethodPost, path, nil, &out), out
}

// rejected holds a reply that has marker in it and has a moderator reject it.
func (h *harness) rejected(v volunteer, board string, threadNo int64, marker string) HeldPost {
	h.t.Helper()
	held := h.hold(board, threadNo, "kys "+marker)
	if status, out := v.decide("reject", board, threadNo, held.No); status != http.StatusOK || out["rejected"] != true {
		h.t.Fatalf("reject %q: status %d (%v), want 200 and rejected", marker, status, out)
	}
	return held
}

// removedFor makes a post that was removed one that was removed that long ago.
func (h *harness) removedFor(board string, postNo int64, ago time.Duration) {
	h.t.Helper()
	tag, err := h.app.pool.Exec(context.Background(), `
		UPDATE posts SET removed_at = now() - $3 * interval '1 second'
		WHERE no = $2 AND removed_at IS NOT NULL AND board_id = (SELECT id FROM boards WHERE slug = $1)`,
		board, postNo, int64(ago.Seconds()))
	if err != nil || tag.RowsAffected() != 1 {
		h.t.Fatalf("make /%s/ No. %d removed %v ago: %d posts (%v), want 1", board, postNo, ago, tag.RowsAffected(), err)
	}
}

// removedNos is a moderator's list of what was removed, by number.
func removedNos(q modQueue) []int64 {
	nos := []int64{}
	for _, p := range q.Posts {
		nos = append(nos, p.No)
	}
	return nos
}

/* Removing, and undoing it ------------------------------------------------- */

// Rejecting a held post deletes nothing. It stays out of every public view, and
// its picture with it, and any moderator can undo the rejection: a reply then
// takes its place in its thread, and a thread goes on the board as a new one
// does.
func TestARejectedPostIsKeptAndCanBePutBack(t *testing.T) {
	h := modServer(t)
	h.addBoard("rej")
	img := pngBytes(t, 12, 12)
	thread := h.createThread("rej", "", "", "op")
	for path, body := range map[string]string{
		repliesPath("rej", thread.ThreadNo): "kys markerreply",
		threadsPath("rej"):                  "i will shoot up the school markerthread",
	} {
		if status, out := h.uploadMap(path, map[string]string{"body": body}, "a.png", img); status != http.StatusAccepted {
			t.Fatalf("%q: status %d (%v), want it held", body, status, out)
		}
	}
	after := h.reply("rej", thread.ThreadNo, "", "a reply after it", false)
	newest := h.createThread("rej", "", "", "the newest thread")
	reply, op := heldNumber(t, h.heldQueue(), "markerreply"), heldNumber(t, h.heldQueue(), "markerthread")
	asha, ben := h.volunteer("Asha"), h.volunteer("Ben")
	before, stored := readersSee(t, h, "rej"), h.postCount()

	for _, p := range []HeldPost{reply, op} {
		if status, out := asha.decide("reject", "rej", p.ThreadNo, p.No); status != http.StatusOK || out["rejected"] != true {
			t.Fatalf("reject post %d: status %d (%v), want 200 and rejected", p.No, status, out)
		}
	}
	if got := h.postCount(); got != stored {
		t.Errorf("after two rejections %d posts are stored, want all %d", got, stored)
	}
	if now := readersSee(t, h, "rej"); now != before {
		t.Errorf("a rejection changed what readers see:\n%s\nwas\n%s", now, before)
	}
	_, never := h.rawGet("/api/boards/rej/posts/999")
	for _, p := range []HeldPost{reply, op} {
		if status, body := h.rawGet(fmt.Sprintf("/api/boards/rej/posts/%d", p.No)); status != http.StatusNotFound || body != never {
			t.Errorf("resolving rejected post %d: %d %q, want what a number nobody has answers, %q", p.No, status, body, never)
		}
		for _, url := range []string{p.Attachment.URL, p.Attachment.ThumbURL} {
			if status := h.mod(http.MethodGet, url, "", "", nil); status != http.StatusNotFound {
				t.Errorf("%s for a reader: status %d, want 404", url, status)
			}
			if status := h.mod(http.MethodGet, url, "X-Mod-Key", testModKey, nil); status != http.StatusOK {
				t.Errorf("%s with the key: status %d, want it still there", url, status)
			}
		}
	}
	if _, q := asha.queue(""); q.Total != 0 || q.Removed == nil || *q.Removed != 2 {
		t.Errorf("after both rejections the queue is %+v, want nothing waiting and 2 removed", q)
	}

	for _, p := range []HeldPost{reply, op} {
		if status, out := ben.decide("put-back", "rej", p.ThreadNo, p.No); status != http.StatusOK || out["put_back"] != true || out["post_no"] != float64(p.No) {
			t.Fatalf("put post %d back: status %d (%v), want 200 and put_back", p.No, status, out)
		}
	}
	var shown []int64
	for _, p := range fetchThread(t, h, "rej", thread.ThreadNo).Posts {
		shown = append(shown, p.No)
	}
	if want := []int64{thread.No, reply.No, after.No}; !slices.Equal(shown, want) {
		t.Errorf("the thread shows %v, want the reply back in its place in %v", shown, want)
	}
	if got, want := liveThreadNos(t, h, "rej"), []int64{op.ThreadNo, newest.ThreadNo, thread.ThreadNo}; !slices.Equal(got, want) {
		t.Errorf("the board lists %v, want %v, the thread nobody had seen on top", got, want)
	}
	for _, url := range []string{reply.Attachment.URL, op.Attachment.ThumbURL} {
		if status := h.mod(http.MethodGet, url, "", "", nil); status != http.StatusOK {
			t.Errorf("%s once it was put back: status %d, want 200", url, status)
		}
	}
	if _, q := asha.queue("?reason=removed"); q.Total != 0 || len(q.Posts) != 0 || *q.Removed != 0 {
		t.Errorf("after both were put back the list is %+v, want it empty", q)
	}
	var want []string
	for _, entry := range []string{"Asha reject", "Ben put_back"} {
		for _, p := range []HeldPost{reply, op} {
			want = append(want, fmt.Sprintf("%s /rej/%d/%d", entry, p.ThreadNo, p.No))
		}
	}
	if got := h.record(); !slices.Equal(got, want) {
		t.Errorf("the record is %q, want %q", got, want)
	}
}

// Whoever holds the key can take any post out of sight, reported or not, and a
// held one without waiting for a volunteer. It is kept as whatever a volunteer
// removes is. The record has it without a name, and the log says what was done
// and where.
func TestTheKeyRemovesAnyPostAndPutsItBack(t *testing.T) {
	var logs syncBuffer
	h := testServerLogging(t, func(cfg *Config) { cfg.ModKey = testModKey }, &logs)
	h.addBoard("keyrm", "other")
	thread := h.createThread("keyrm", "", "", "op")
	quiet := h.reply("keyrm", thread.ThreadNo, "", "a reply nobody reported", false)
	reported := h.reply("keyrm", thread.ThreadNo, "", "a reported reply", false)
	held := h.hold("keyrm", thread.ThreadNo, "kys")
	goes := h.createThread("keyrm", "", "", "a whole thread")
	inside := h.reply("keyrm", goes.ThreadNo, "", "a reply in it", false)
	h.reported("keyrm", reported.No, "spam")
	asha := h.volunteer("Asha")
	start := len(logs.String())

	for _, action := range []string{"remove", "put-back"} {
		for what, r := range map[string]struct {
			board            string
			threadNo, postNo int64
			want             int
		}{
			"on another board":  {"other", thread.ThreadNo, quiet.No, http.StatusNotFound},
			"on no board":       {"nowhere", thread.ThreadNo, quiet.No, http.StatusNotFound},
			"in another thread": {"keyrm", goes.ThreadNo, quiet.No, http.StatusNotFound},
			"no such post":      {"keyrm", thread.ThreadNo, 999, http.StatusNotFound},
			"in no thread":      {"keyrm", 0, quiet.No, http.StatusBadRequest},
			"no post":           {"keyrm", thread.ThreadNo, 0, http.StatusBadRequest},
		} {
			if status, out := h.keyDecides(action, r.board, r.threadNo, r.postNo); status != r.want {
				t.Errorf("%s %s: status %d (%v), want %d", action, what, status, out, r.want)
			}
		}
	}

	stored := h.postCount()
	removed := []createdPost{quiet, reported, {ThreadNo: held.ThreadNo, No: held.No}, goes}
	for _, p := range removed {
		if status, out := h.keyDecides("remove", "keyrm", p.ThreadNo, p.No); status != http.StatusOK || out["removed"] != true || out["post_no"] != float64(p.No) {
			t.Errorf("remove post %d: status %d (%v), want 200 and removed", p.No, status, out)
		}
	}
	if posts := fetchThread(t, h, "keyrm", thread.ThreadNo).Posts; len(posts) != 1 {
		t.Errorf("the thread shows %d posts, want its opening post alone", len(posts))
	}
	for _, no := range []int64{goes.No, inside.No} {
		if status, _ := h.rawGet(fmt.Sprintf("/api/boards/keyrm/posts/%d", no)); status != http.StatusNotFound {
			t.Errorf("post %d of the removed thread answers %d, want 404", no, status)
		}
	}
	if got := h.postCount(); got != stored {
		t.Errorf("%d posts are stored, want all %d", got, stored)
	}
	if got := asha.reportLines(); len(got) != 0 || len(h.heldQueue()) != 0 {
		t.Errorf("still waiting: %q, and %d held posts", got, len(h.heldQueue()))
	}
	for name, ask := range h.bothQueues(asha) {
		if _, q := ask("?reason=removed"); !slices.Equal(removedNos(q), []int64{goes.No, held.No, reported.No, quiet.No}) {
			t.Errorf("%s: the list of what was removed is %v, want all four, the last one first", name, removedNos(q))
		}
	}

	for _, p := range removed {
		if status, out := h.keyDecides("put-back", "keyrm", p.ThreadNo, p.No); status != http.StatusOK || out["put_back"] != true {
			t.Errorf("put post %d back: status %d (%v), want 200 and put_back", p.No, status, out)
		}
	}
	if posts := fetchThread(t, h, "keyrm", thread.ThreadNo).Posts; len(posts) != 4 {
		t.Errorf("the thread shows %d posts, want all four", len(posts))
	}

	what := []string{"take_down", "take_down", "reject", "take_down", "put_back", "put_back", "put_back", "put_back"}
	var wantRecord, wantLog []string
	for i, p := range append(slices.Clone(removed), removed...) {
		place := fmt.Sprintf("/keyrm/%d/%d", p.ThreadNo, p.No)
		wantRecord = append(wantRecord, " "+what[i]+" "+place)
		wantLog = append(wantLog, fmt.Sprintf("%s %s %v", what[i], place, p.No == goes.No))
	}
	if got := h.record(); !slices.Equal(got, wantRecord) {
		t.Errorf("the record is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(wantRecord, "\n"))
	}
	if got := moderationLines(t, logs.String()[start:]); !slices.Equal(got, wantLog) {
		t.Errorf("the log has\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(wantLog, "\n"))
	}
}

// moderationLines is each decision about a post that the log has, in short:
// what was done, where, and whether the post opened its thread.
func moderationLines(t *testing.T, logs string) []string {
	t.Helper()
	lines := []string{}
	for _, line := range strings.Split(strings.TrimSpace(logs), "\n") {
		if !strings.Contains(line, `"msg":"moderation"`) {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		requireKeys(t, record, "action", "board", "level", "msg", "op", "post", "thread", "time")
		lines = append(lines, fmt.Sprintf("%v /%v/%v/%v %v", record["action"], record["board"], record["thread"], record["post"], record["op"]))
	}
	return lines
}

// A decision taken on a screen that is out of date undoes nothing. Approving a
// post that another moderator has rejected would publish it, so putting a post
// back is a thing of its own, and works on what was removed and nothing else.
func TestARemovedPostIsPutBackOnlyOnPurpose(t *testing.T) {
	h := modServer(t)
	h.addBoard("stale")
	thread := h.createThread("stale", "", "", "op")
	published := h.reply("stale", thread.ThreadNo, "", "a published reply", false)
	down := h.reply("stale", thread.ThreadNo, "", "a reply that was taken down", false)
	asha := h.volunteer("Asha")
	rejected := h.rejected(asha, "stale", thread.ThreadNo, "rejected")
	h.takenDown(asha, "stale", thread.ThreadNo, down.No, "spam")
	waiting := h.hold("stale", thread.ThreadNo, "kys and nobody has read it")
	before, record := readersSee(t, h, "stale"), h.record()

	volunteer := func(action string, no int64) (int, map[string]any) {
		return asha.decide(action, "stale", thread.ThreadNo, no)
	}
	key := func(action string, no int64) (int, map[string]any) {
		return h.keyDecides(action, "stale", thread.ThreadNo, no)
	}
	for _, c := range []struct {
		who    string
		decide func(string, int64) (int, map[string]any)
		action string
		posts  []int64
		want   string
	}{
		{"a moderator", volunteer, "approve", []int64{rejected.No, down.No}, "post is already removed"},
		{"a moderator", volunteer, "reject", []int64{rejected.No, down.No}, "post is already removed"},
		{"a moderator", volunteer, "put-back", []int64{published.No, waiting.No}, "post is not removed"},
		{"the key", key, "approve", []int64{rejected.No, down.No}, "post is already removed"},
		{"the key", key, "remove", []int64{rejected.No, down.No}, "post is already removed"},
		{"the key", key, "put-back", []int64{published.No, waiting.No}, "post is not removed"},
	} {
		for _, no := range c.posts {
			if status, out := c.decide(c.action, no); status != http.StatusConflict || out["error"] != c.want {
				t.Errorf("%s, %s post %d: status %d (%v), want 409 and %q", c.who, c.action, no, status, out, c.want)
			}
		}
	}
	if now := readersSee(t, h, "stale"); now != before {
		t.Errorf("readers now see\n%s\nand saw\n%s", now, before)
	}
	if got := h.record(); !slices.Equal(got, record) {
		t.Errorf("the record is now %q, want it as it was, %q", got, record)
	}
}

// A thread's counts are taken again as it comes into view: while the filter held
// it, its opening post counted for nothing, and what was removed from a thread
// that was out of sight is not in it any more.
func TestAThreadComesIntoViewWithItsCountsRight(t *testing.T) {
	h := modServer(t)
	h.addBoard("count")
	asha := h.volunteer("Asha")
	requireCounts := func(what string, threadNo int64, replies, images int) {
		t.Helper()
		thread := fetchThread(t, h, "count", threadNo)
		if thread.Replies != replies || thread.Images != images || len(thread.Posts) != replies+1 ||
			!thread.LastPostAt.Equal(thread.Posts[replies].CreatedAt) {
			t.Errorf("%s: %d replies, %d pictures, the last post at %v, and the posts %+v; want %d and %d, and the time of the last one",
				what, thread.Replies, thread.Images, thread.LastPostAt, thread.Posts, replies, images)
		}
	}

	status, out := h.uploadMap(threadsPath("count"), map[string]string{"body": "kys"}, "a.png", pngBytes(t, 12, 12))
	requireHeld(t, status, out, "count", 0)
	held := h.heldQueue()[0]
	if status, out := asha.decide("approve", "count", held.ThreadNo, held.No); status != http.StatusOK {
		t.Fatalf("approve: status %d (%v)", status, out)
	}
	requireCounts("approved", held.ThreadNo, 0, 1)

	thread := h.imageThread("count", "an opening post with a picture")
	h.picture("count", thread.ThreadNo, "a reply that stays")
	removed := h.picture("count", thread.ThreadNo, "a reply that is removed")
	requireCounts("before", thread.ThreadNo, 2, 3)
	h.takenDown(asha, "count", thread.ThreadNo, thread.No, "spam")
	if status, out := h.keyDecides("remove", "count", thread.ThreadNo, removed.No); status != http.StatusOK {
		t.Fatalf("removing a reply from a hidden thread: status %d (%v)", status, out)
	}
	if status, out := asha.decide("put-back", "count", thread.ThreadNo, thread.No); status != http.StatusOK {
		t.Fatalf("put back: status %d (%v)", status, out)
	}
	requireCounts("put back", thread.ThreadNo, 1, 2)
}

// An approval that arrives while a rejection is under way waits for it, finds
// the post removed, and leaves it so.
func TestAnApprovalFindsWhatARejectionJustDid(t *testing.T) {
	h := modServer(t)
	h.addBoard("arace")
	thread := h.createThread("arace", "", "", "op")
	held := h.hold("arace", thread.ThreadNo, "kys at the same time")
	asha := h.volunteer("Asha")

	pid, release := h.played(`UPDATE posts SET removed_at = now() WHERE no = $1`, held.No)
	approved := make(chan int, 1)
	go func() {
		status, _ := asha.decide("approve", "arace", held.ThreadNo, held.No)
		approved <- status
	}()
	h.waitForSpends(pid, 1)
	release()
	if status := <-approved; status != http.StatusConflict {
		t.Errorf("an approval that met a rejection: status %d, want 409", status)
	}
	if posts := fetchThread(t, h, "arace", thread.ThreadNo).Posts; len(posts) != 1 {
		t.Errorf("the thread shows %d posts, want the rejected one still out of sight", len(posts))
	}
	if got := h.record(); len(got) != 0 {
		t.Errorf("an approval that did nothing was recorded: %q", got)
	}
}

// bothQueues is the queue as a moderator and as the key ask for it.
func (h *harness) bothQueues(v volunteer) map[string]func(query string) (int, modQueue) {
	return map[string]func(query string) (int, modQueue){
		"a moderator": v.queue,
		"the key": func(query string) (int, modQueue) {
			var q modQueue
			return h.withKey(http.MethodGet, "/api/held"+query, nil, &q), q
		},
	}
}

// What was removed waits for nobody, so the queue leaves it out and says how
// many there are. Asked for, it lists them, the last one removed first, each
// with why, what it was reported for, until when a moderator can put it back
// and when a sweep will delete it.
func TestTheQueueListsRemovedPostsOnlyWhenAsked(t *testing.T) {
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
	rejected := h.rejected(asha, "shelf", stays.ThreadNo, "the third to go")

	for name, ask := range h.bothQueues(asha) {
		for _, query := range []string{"", "?reason=threat"} {
			status, q := ask(query)
			if status != http.StatusOK || q.Total != 1 || len(q.Posts) != 1 || q.Posts[0].Reason != holdThreat ||
				!maps.Equal(q.ByReason, map[string]int{holdThreat: 1, holdGrooming: 0, holdSelfHarm: 0, holdLink: 0}) || q.Removed == nil || *q.Removed != 3 {
				t.Errorf("%s, %q: status %d, %+v; want the threat alone and 3 removed", name, query, status, q)
				continue
			}
			if p := q.Posts[0]; !p.ThreadHidden || p.RemovedAt != nil || p.UndoUntil != nil || p.DeletedAfter != nil || len(p.Reports) != 0 {
				t.Errorf("%s: the threat is listed as %+v, want its thread hidden and nothing about reports or a removal", name, p)
			}
		}
		if status, q := ask("?reason=self_harm"); status != http.StatusOK || q.Total != 0 || len(q.Posts) != 0 || q.Removed == nil || *q.Removed != 3 {
			t.Errorf("%s, nothing waiting for a reason: status %d, %+v", name, status, q)
		}

		status, q := ask("?reason=removed")
		if status != http.StatusOK || q.Total != 3 || !slices.Equal(removedNos(q), []int64{rejected.No, goes.No, first.No}) ||
			q.ByReason[holdThreat] != 1 || q.ByReason[holdSelfHarm] != 0 || q.Removed == nil || *q.Removed != 3 {
			t.Fatalf("%s, removed: status %d, %+v; want all three, the last one first", name, status, q)
		}
		held, op, reply := q.Posts[0], q.Posts[1], q.Posts[2]
		if held.Reason != holdSelfHarm || held.ThreadHidden || len(held.Reports) != 0 {
			t.Errorf("%s: the rejected post is listed as %+v, want what it was held for", name, held)
		}
		if op.Reason != heldTakenDown || !op.OP || op.Subject != "a subject" || op.Replies != 1 || !op.ThreadHidden || op.ThreadExpired ||
			!slices.Equal(op.Reports, []ReportCount{{"harassment", 1}}) {
			t.Errorf("%s: the thread is listed as %+v, want what it was reported for", name, op)
		}
		if reply.Reason != heldTakenDown || reply.OP || reply.ThreadHidden || reply.Replies != 0 ||
			!slices.Equal(reply.Reports, []ReportCount{{"about_me", 1}, {"spam", 2}}) {
			t.Errorf("%s: the reply is listed as %+v, want both its reasons", name, reply)
		}
		for _, p := range q.Posts {
			if p.RemovedAt == nil || time.Since(*p.RemovedAt) < 0 || time.Since(*p.RemovedAt) > time.Minute {
				t.Errorf("%s: post %d was removed at %v, want just now", name, p.No, p.RemovedAt)
			}
			for what, times := range map[string]struct {
				until *time.Time
				after time.Duration
			}{"can be put back": {p.UndoUntil, undoFor}, "is kept": {p.DeletedAfter, removedKeptFor}} {
				if times.until == nil {
					t.Errorf("%s: post %d does not say how long it %s", name, p.No, what)
				} else if left := time.Until(*times.until); left > times.after || left < times.after-time.Minute {
					t.Errorf("%s: post %d %s for %v more, want %v", name, p.No, what, left, times.after)
				}
			}
		}
	}

	asha.decide("put-back", "shelf", goes.ThreadNo, goes.No)
	if _, q := asha.queue("?reason=removed"); !slices.Equal(removedNos(q), []int64{rejected.No, first.No}) || *q.Removed != 2 {
		t.Errorf("after the thread was put back: %+v, want the two replies", q)
	}
	if _, q := asha.queue(""); q.Total != 1 || q.Posts[0].ThreadHidden {
		t.Errorf("after the thread was put back the threat in it is %+v, want its thread no longer hidden", q)
	}
}

// Any moderator can undo a removal for fourteen days, whoever's it was, and
// their list has what they can still undo and no more. Whoever holds the key
// sees and can put back everything that is still kept.
func TestAModeratorCanUndoForAFortnightAndTheKeyForLonger(t *testing.T) {
	h := modServer(t)
	h.addBoard("undo")
	thread := h.createThread("undo", "", "", "op")
	asha, ben := h.volunteer("Asha"), h.volunteer("Ben")
	var early, late []int64
	for _, when := range []struct {
		nos *[]int64
		ago time.Duration
	}{{&late, undoFor + time.Minute}, {&early, undoFor - time.Minute}} {
		down := h.reply("undo", thread.ThreadNo, "", "a published reply", false)
		h.takenDown(asha, "undo", thread.ThreadNo, down.No, "spam")
		*when.nos = append(*when.nos, down.No, h.rejected(asha, "undo", thread.ThreadNo, fmt.Sprintf("held for %v", when.ago)).No)
		for i, no := range *when.nos {
			h.removedFor("undo", no, when.ago-time.Duration(i)*time.Second)
		}
	}

	if _, q := ben.queue("?reason=removed"); !slices.Equal(removedNos(q), []int64{early[1], early[0]}) || q.Total != 2 || *q.Removed != 2 {
		t.Errorf("a moderator's list has %v (%d, %d), want the two of less than fourteen days", removedNos(q), q.Total, *q.Removed)
	}
	if _, q := h.bothQueues(ben)["the key"]("?reason=removed"); len(q.Posts) != 4 || q.Total != 4 || *q.Removed != 4 {
		t.Errorf("the key's list has %v (%d, %d), want all four", removedNos(q), q.Total, *q.Removed)
	}
	for _, no := range late {
		if status, out := ben.decide("put-back", "undo", thread.ThreadNo, no); status != http.StatusNotFound {
			t.Errorf("a moderator putting post %d back after fourteen days: status %d (%v), want 404", no, status, out)
		}
		if status, out := h.keyDecides("put-back", "undo", thread.ThreadNo, no); status != http.StatusOK {
			t.Errorf("the key putting post %d back after fourteen days: status %d (%v), want 200", no, status, out)
		}
	}
	for _, no := range early {
		if status, out := ben.decide("put-back", "undo", thread.ThreadNo, no); status != http.StatusOK {
			t.Errorf("a moderator putting post %d back within fourteen days: status %d (%v), want 200", no, status, out)
		}
	}
}

// A thread that was removed goes on through its days in the archive, and once
// they are over it cannot be put back, and nor can a reply in any thread whose
// days are over: it would show nowhere, and the next sweep would delete what
// was removed before its time.
func TestNothingIsPutBackIntoAThreadWhoseDaysAreOver(t *testing.T) {
	h := modServer(t)
	h.addBoard("over")
	hidden := h.createThread("over", "", "", "a thread that was taken down")
	thread := h.createThread("over", "", "", "op")
	reply := h.reply("over", thread.ThreadNo, "", "a reply that was taken down", false)
	asha := h.volunteer("Asha")
	h.takenDown(asha, "over", hidden.ThreadNo, hidden.No, "threat")
	h.takenDown(asha, "over", thread.ThreadNo, reply.No, "threat")
	rejected := h.rejected(asha, "over", thread.ThreadNo, "a reply that was rejected")
	for _, no := range []int64{hidden.ThreadNo, thread.ThreadNo} {
		h.archiveThread("over", no, 100*day)
	}
	if n, err := h.app.store.ExpireHeld(context.Background(), time.Now()); err != nil || n != 2 {
		t.Fatalf("expired %d threads (%v), want both", n, err)
	}

	for _, p := range []createdPost{hidden, reply, {ThreadNo: thread.ThreadNo, No: rejected.No}} {
		if status, out := asha.decide("put-back", "over", p.ThreadNo, p.No); status != http.StatusNotFound {
			t.Errorf("a moderator putting post %d back: status %d (%v), want 404", p.No, status, out)
		}
		if status, out := h.keyDecides("put-back", "over", p.ThreadNo, p.No); status != http.StatusNotFound {
			t.Errorf("the key putting post %d back: status %d (%v), want 404", p.No, status, out)
		}
	}
	_, q := asha.queue("?reason=removed")
	if len(q.Posts) != 3 {
		t.Fatalf("%d posts are removed, want all three still", len(q.Posts))
	}
	for _, p := range q.Posts {
		if !p.ThreadExpired {
			t.Errorf("post %d is listed as %+v, want its thread's days over", p.No, p)
		}
	}
}

/* The sweep ---------------------------------------------------------------- */

// collect reads the one column that a query finds.
func collect[T any](h *harness, query string, args ...any) []T {
	h.t.Helper()
	rows, err := h.app.pool.Query(context.Background(), query, args...)
	if err != nil {
		h.t.Fatal(err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[T])
	if err != nil {
		h.t.Fatal(err)
	}
	return found
}

// storedPosts is every post a board still has, held and removed ones included,
// by number.
func (h *harness) storedPosts(board string) []int64 {
	h.t.Helper()
	return collect[int64](h, `SELECT p.no FROM posts p JOIN boards b ON b.id = p.board_id WHERE b.slug = $1 ORDER BY p.no`, board)
}

// picture replies to a thread with one.
func (h *harness) picture(board string, threadNo int64, body string) createdPost {
	h.t.Helper()
	var made createdPost
	if status := h.upload(repliesPath(board, threadNo), map[string]string{"body": body}, "a.png", pngBytes(h.t, 12, 12), &made); status != http.StatusCreated {
		h.t.Fatalf("%q: status %d (%s)", body, status, made.Error)
	}
	return made
}

// A removed post is deleted by the first sweep after it has been kept for long
// enough, with its picture and, when it opened a thread, with the thread. It is
// left alone until then, and so is a thread while anything else in it has to
// stay. The size of the sweep's batches changes nothing.
func TestTheSweepDeletesWhatWasRemovedOnceItsTimeIsOver(t *testing.T) {
	for _, batch := range []int{1, sweepBatchSize} {
		t.Run(fmt.Sprintf("batches of %d", batch), func(t *testing.T) {
			var logs syncBuffer
			h := testServerLogging(t, func(cfg *Config) { cfg.ModKey = testModKey }, &logs)
			h.addBoard("time")
			asha := h.volunteer("Asha")
			var stay, gone []int64

			// Replies: two past their time, one taken down and one rejected; one
			// of each a minute short of it; and one the filter has held for
			// longer than any, unread.
			thread := h.createThread("time", "", "", "a thread that stays")
			published := h.reply("time", thread.ThreadNo, "", "a reply that stays", false)
			due, early := h.picture("time", thread.ThreadNo, "past its time"), h.picture("time", thread.ThreadNo, "a minute short")
			h.takenDown(asha, "time", thread.ThreadNo, due.No, "spam")
			h.takenDown(asha, "time", thread.ThreadNo, early.No, "spam")
			dueHeld, earlyHeld := h.rejected(asha, "time", thread.ThreadNo, "past its time"), h.rejected(asha, "time", thread.ThreadNo, "a minute short")
			unread := h.hold("time", thread.ThreadNo, "thinspo")
			for _, no := range []int64{due.No, dueHeld.No} {
				h.removedFor("time", no, removedKeptFor+time.Minute)
			}
			for _, no := range []int64{early.No, earlyHeld.No} {
				h.removedFor("time", no, removedKeptFor-time.Minute)
			}
			h.exec(`UPDATE posts SET held_at = now() - interval '10 years' WHERE no IN ($1, $2)`, unread.No, earlyHeld.No)
			stay = append(stay, thread.No, published.No, early.No, earlyHeld.No, unread.No)
			gone = append(gone, due.No, dueHeld.No)

			// Threads past their time: one with nothing else to it than replies,
			// one of them past its own time too; one nobody ever saw; and one
			// for each thing that has to stay.
			opened := func(what string, inside func(op createdPost) int64) []int64 {
				t.Helper()
				op := h.createThread("time", "", "", what)
				nos := []int64{op.No, h.reply("time", op.ThreadNo, "", "a reply in "+what, false).No}
				if inside != nil {
					nos = append(nos, inside(op))
				}
				h.takenDown(asha, "time", op.ThreadNo, op.No, "threat")
				h.removedFor("time", op.No, removedKeptFor+day)
				return nos
			}
			before := func(ago time.Duration) func(createdPost) int64 {
				return func(op createdPost) int64 {
					reply := h.picture("time", op.ThreadNo, "removed before its thread")
					h.takenDown(asha, "time", op.ThreadNo, reply.No, "about_me")
					h.removedFor("time", reply.No, ago)
					return reply.No
				}
			}
			gone = append(gone, opened("a thread with nothing else in it", nil)...)
			gone = append(gone, opened("a thread with a reply past its time too", before(removedKeptFor+5*day))...)
			if status, out := h.postJSON(threadsPath("time"), map[string]any{"body": "i will shoot up the school"}); status != http.StatusAccepted {
				t.Fatalf("held thread: status %d (%v)", status, out)
			}
			unseen := heldNumber(t, h.heldQueue(), "shoot up")
			asha.decide("reject", "time", unseen.ThreadNo, unseen.No)
			h.removedFor("time", unseen.No, removedKeptFor+day)
			gone = append(gone, unseen.No)
			stay = append(stay, opened("a thread with a reply short of its time", before(2*day))...)
			stay = append(stay, opened("a thread with an unread reply", func(op createdPost) int64 {
				return h.hold("time", op.ThreadNo, "kys, held in a thread").No
			})...)
			stay = append(stay, opened("a thread with an unread report", func(op createdPost) int64 {
				reply := h.reply("time", op.ThreadNo, "", "reported before its thread went", false)
				h.reported("time", reply.No, "contact")
				return reply.No
			})...)

			all := slices.Concat(stay, gone)
			slices.Sort(all)
			slices.Sort(stay)
			if got := h.storedPosts("time"); !slices.Equal(got, all) {
				t.Fatalf("before the sweep the board has %v, want %v", got, all)
			}
			if files := filesUnder(t, h.app.cfg.UploadDir); len(files) != 8 {
				t.Fatalf("before the sweep there are %d files, want four pictures in two sizes", len(files))
			}
			shown := fetchThread(t, h, "time", thread.ThreadNo).Thread

			report, err := h.app.sweep(context.Background(), time.Now(), batch)
			if err != nil {
				t.Fatalf("sweep: %v", err)
			}
			if got := h.storedPosts("time"); !slices.Equal(got, stay) {
				t.Errorf("after the sweep the board has %v, want %v", got, stay)
			}
			if files := filesUnder(t, h.app.cfg.UploadDir); len(files) != 4 {
				t.Errorf("after the sweep there are %d files, want those of the two that stay", len(files))
			}
			if n := h.countRows("reports"); n != 6 {
				t.Errorf("after the sweep %d reports are stored, want the 6 of the posts that stay", n)
			}
			// Six removed posts went, two of them alone and four with three
			// threads, and so did one reply more in each of the two threads that
			// had any.
			want := SweepReport{Threads: 3, Posts: 8, Attachments: 2, Removed: 6, BlobsRemoved: 4}
			if report != want {
				t.Errorf("the sweep reports %+v, want %+v", report, want)
			}
			_, record, _ := strings.Cut(logs.String(), `"msg":"sweep"`)
			if !strings.HasPrefix(record, `,"threads":3,"posts":8,"attachments":2,"removed":6,`) {
				t.Errorf("the sweep's record in the log is %q", record)
			}
			if got, want := fmt.Sprintf("%+v", fetchThread(t, h, "time", thread.ThreadNo).Thread), fmt.Sprintf("%+v", shown); got != want {
				t.Errorf("a thread that lost replies nobody could see is now\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// When an archived thread's days are over, everything in it goes that no
// moderator removed: the words and the pictures of everybody else are not kept
// for longer because one reply was. A thread whose opening post was removed is
// kept whole, since that is what was removed, and so is one in which something
// still waits for a moderator, who may need the rest to decide.
func TestAThreadPastItsDaysKeepsOnlyWhatWasRemoved(t *testing.T) {
	for _, batch := range []int{1, sweepBatchSize} {
		t.Run(fmt.Sprintf("batches of %d", batch), func(t *testing.T) {
			h := modServer(t)
			h.addBoard("trim")
			asha := h.volunteer("Asha")
			// tells is what a thread's own row says about the posts in it.
			tells := func(threadNo int64) string {
				t.Helper()
				return collect[string](h, `
					SELECT concat_ws(' ', subject, reply_count, image_count,
					                 CASE WHEN last_post_at > created_at THEN 'and a last post' END)
					FROM threads WHERE no = $1`, threadNo)[0]
			}
			made := func(what string) createdPost {
				t.Helper()
				op := h.createThread("trim", what, "", "the opening post of "+what)
				h.picture("trim", op.ThreadNo, "a published reply")
				return op
			}
			removedIn := func(op createdPost) int64 {
				t.Helper()
				reply := h.picture("trim", op.ThreadNo, "a reply that was taken down")
				h.takenDown(asha, "trim", op.ThreadNo, reply.No, "spam")
				return reply.No
			}

			nothing := made("nothing removed")
			replies := []createdPost{made("replies removed"), made("replies removed too")}
			var kept []int64
			for _, op := range replies {
				kept = append(kept, removedIn(op), h.rejected(asha, "trim", op.ThreadNo, "a rejected reply").No)
			}
			whole := made("opening post removed")
			h.takenDown(asha, "trim", whole.ThreadNo, whole.No, "threat")
			kept = append(kept, whole.No, whole.No+1)
			waits := made("a reply nobody has read")
			removed := removedIn(waits)
			unread := h.hold("trim", waits.ThreadNo, "kys and nobody has read it")
			for _, op := range append([]createdPost{nothing, whole, waits}, replies...) {
				h.archiveThread("trim", op.ThreadNo, 100*day)
			}
			sweep := func(want SweepReport) {
				t.Helper()
				if report, err := h.app.sweep(context.Background(), time.Now(), batch); err != nil || report != want {
					t.Errorf("the sweep reports %+v (%v), want %+v", report, err, want)
				}
			}
			stored := func(when string, want ...int64) {
				t.Helper()
				slices.Sort(want)
				if got := h.storedPosts("trim"); !slices.Equal(got, want) {
					t.Errorf("%s the board has %v, want %v", when, got, want)
				}
			}

			// Of the thread with nothing removed both posts go, and so do the two
			// published ones of each thread that had replies removed.
			sweep(SweepReport{Threads: 1, Posts: 6, Attachments: 3, BlobsRemoved: 6})
			stored("after the first sweep", append(slices.Clone(kept), waits.No, waits.No+1, removed, unread.No)...)
			for _, op := range replies {
				if got := tells(op.ThreadNo); got != " 0 0" {
					t.Errorf("a thread whose published posts are gone still says %q, want no subject and no posts", got)
				}
			}
			for op, want := range map[createdPost]string{
				whole: "opening post removed 1 1 and a last post", waits: "a reply nobody has read 1 1 and a last post",
			} {
				if got := tells(op.ThreadNo); got != want {
					t.Errorf("a thread that is kept whole says %q, want %q", got, want)
				}
			}
			if archive := fetchArchive(t, h, "trim"); len(archive.Threads) != 0 {
				t.Errorf("the archive lists %+v, want nothing", archive.Threads)
			}
			if _, q := asha.queue("?reason=removed"); len(q.Posts) != 6 || !q.Posts[0].ThreadExpired {
				t.Errorf("the list of what was removed is %v, want all six still on it", removedNos(q))
			}
			sweep(SweepReport{})

			// Once the last thing in a thread is decided, the rest of it goes.
			asha.decide("reject", "trim", waits.ThreadNo, unread.No)
			sweep(SweepReport{Posts: 2, Attachments: 1, BlobsRemoved: 2})
			kept = append(kept, removed, unread.No)
			stored("after the last one was read", kept...)

			// And once the time of what was removed is over, nothing is left.
			for _, no := range kept {
				if no != whole.No+1 {
					h.removedFor("trim", no, removedKeptFor+time.Minute)
				}
			}
			sweep(SweepReport{Threads: 4, Posts: 8, Attachments: 4, Removed: 7, BlobsRemoved: 8})
			if n := h.countRows("threads"); n != 0 {
				t.Errorf("%d threads are left, want none", n)
			}
		})
	}
}

// An archived thread whose days are over waits in the database, out of public
// view, for a report in it that nobody has read.
func TestAThreadPastItsDaysWaitsForItsReports(t *testing.T) {
	h := modServer(t)
	h.addBoard("wait")
	asha := h.volunteer("Asha")
	past := func(body string) (thread, reply createdPost) {
		t.Helper()
		thread = h.createThread("wait", "", "", body)
		reply = h.reply("wait", thread.ThreadNo, "", "a reply in "+body, false)
		h.reported("wait", reply.No, "threat")
		return thread, reply
	}
	unread, unreadReply := past("a thread with a report nobody has read")
	settled, settledReply := past("a thread whose report was settled")
	asha.judge("keep", "wait", settled.ThreadNo, settledReply.No)
	for _, p := range []createdPost{unread, settled} {
		h.archiveThread("wait", p.ThreadNo, 100*day)
	}
	sweep := func(when string, want ...int64) {
		t.Helper()
		if _, err := h.app.Sweep(context.Background()); err != nil {
			t.Fatalf("sweep: %v", err)
		}
		if got := h.storedPosts("wait"); !slices.Equal(got, want) {
			t.Errorf("%s the board has %v, want %v", when, got, want)
		}
		if archive := fetchArchive(t, h, "wait"); len(archive.Threads) != 0 {
			t.Errorf("%s the archive lists %+v, want nothing", when, archive.Threads)
		}
	}

	sweep("after the first sweep", unread.No, unreadReply.No)
	if status := h.threadStatus("wait", unread.ThreadNo); status != http.StatusNotFound {
		t.Errorf("a thread past its days answers %d, want 404", status)
	}
	if got, want := asha.reportLines(), []string{fmt.Sprintf("/wait/%d/%d threat:1", unread.ThreadNo, unreadReply.No)}; !slices.Equal(got, want) {
		t.Errorf("the list is %q, want %q still on it", got, want)
	}
	// Once it is settled the next sweep deletes the thread, as it would have.
	if status, out := asha.judge("keep", "wait", unread.ThreadNo, unreadReply.No); status != http.StatusOK {
		t.Fatalf("keep: status %d (%v)", status, out)
	}
	sweep("after the report was settled")
}

// A sweep that cannot delete what was removed deletes nothing else either: it
// stops there and says so, as it does when any of its batches fails. So does
// one that cannot empty a thread past its days, at its last step.
func TestASweepThatCannotDeleteWhatWasRemovedStops(t *testing.T) {
	h := modServer(t)
	h.addBoard("stuck")
	asha := h.volunteer("Asha")
	thread := h.createThread("stuck", "", "", "op")
	reply := h.reply("stuck", thread.ThreadNo, "", "a reply that cannot be deleted", false)
	h.takenDown(asha, "stuck", thread.ThreadNo, reply.No, "spam")
	h.removedFor("stuck", reply.No, removedKeptFor+day)
	old := h.createThread("stuck", "", "", "a thread whose days are over")
	h.archiveThread("stuck", old.ThreadNo, 100*day)
	h.exec(`CREATE FUNCTION refuse_delete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'not this one'; END $$`)
	refuse := func(when string) {
		h.exec(`CREATE OR REPLACE TRIGGER refuse_delete BEFORE DELETE ON posts FOR EACH ROW WHEN (` + when + `) EXECUTE FUNCTION refuse_delete()`)
	}
	sweep := func(step string, want SweepReport, left ...int64) {
		t.Helper()
		report, err := h.app.Sweep(context.Background())
		if err == nil || !strings.HasPrefix(err.Error(), step+": ") || !strings.Contains(err.Error(), "not this one") {
			t.Errorf("the sweep's error is %v, want %q and why", err, step)
		}
		if report != want {
			t.Errorf("the sweep reports %+v, want %+v", report, want)
		}
		if got := h.storedPosts("stuck"); !slices.Equal(got, left) {
			t.Errorf("the board has %v, want %v", got, left)
		}
	}

	refuse(`OLD.removed_at IS NOT NULL`)
	sweep("sweep removed posts", SweepReport{}, thread.No, reply.No, old.No)

	h.removedFor("stuck", reply.No, day)
	h.archiveThread("stuck", thread.ThreadNo, 100*day)
	refuse(fmt.Sprintf(`OLD.no = %d`, thread.No))
	sweep("sweep expired threads", SweepReport{Threads: 1, Posts: 1}, thread.No, reply.No)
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
		h.removedFor("back", p.No, removedKeptFor+day)
	}

	_, release := h.played(`WITH post AS (UPDATE posts SET held_at = NULL, held_reason = '', removed_at = NULL
			WHERE no IN ($1, $2) RETURNING thread_id)
		UPDATE threads SET held_at = NULL FROM post WHERE id = post.thread_id`, saved.No, hidden.No)
	// The step alone: the open transaction would keep a whole sweep from the
	// end of its vacuum.
	swept, err := h.app.store.SweepRemoved(context.Background(), time.Now(), sweepBatchSize)
	if want := (SweptThreads{Threads: 1, Posts: 1, Removed: 1}); err != nil || swept != want {
		t.Errorf("the sweep deleted %+v (%v), want %+v", swept, err, want)
	}
	release()
	if got, want := h.storedPosts("back"), []int64{thread.No, saved.No, other.No, hidden.No}; !slices.Equal(got, want) {
		t.Errorf("after the sweep the board has %v, want %v", got, want)
	}
}
