package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// legalHold has whoever holds the key put a post under a legal hold (POST) or
// lift the one it is under (DELETE).
func (h *harness) legalHold(method, board string, threadNo, postNo int64) (int, map[string]any) {
	h.t.Helper()
	var out map[string]any
	path := fmt.Sprintf("/api/boards/%s/threads/%d/posts/%d/legal-hold", board, threadNo, postNo)
	return h.withKey(method, path, nil, &out), out
}

// marked puts posts of one thread under a legal hold.
func (h *harness) marked(board string, threadNo int64, postNos ...int64) {
	h.t.Helper()
	for _, no := range postNos {
		if status, out := h.legalHold(http.MethodPost, board, threadNo, no); status != http.StatusOK || out["legal_hold"] != true || out["post_no"] != float64(no) {
			h.t.Fatalf("legal hold on /%s/ No. %d: status %d (%v), want 200 and legal_hold", board, no, status, out)
		}
	}
}

// unmarked lifts them.
func (h *harness) unmarked(board string, threadNo int64, postNos ...int64) {
	h.t.Helper()
	for _, no := range postNos {
		if status, out := h.legalHold(http.MethodDelete, board, threadNo, no); status != http.StatusOK || out["legal_hold"] != false {
			h.t.Fatalf("lift the legal hold on /%s/ No. %d: status %d (%v), want 200 and no legal_hold", board, no, status, out)
		}
	}
}

// A post under a legal hold stays what it is, whoever tries what: nobody
// approves it, rejects it, puts it back or deletes it, nor the thread it is in.
// The one thing left is to take it out of sight when it is up. Once the hold is
// lifted all of it works again.
func TestAPostUnderALegalHoldStaysAsItIs(t *testing.T) {
	h := modServer(t)
	h.addBoard("lawful")
	asha := h.volunteer("Asha")
	thread := h.createThread("lawful", "", "", "op")
	waiting := h.hold("lawful", thread.ThreadNo, "kys and it waits")
	rejected := h.rejected(asha, "lawful", thread.ThreadNo, "and it was rejected")
	down := h.reply("lawful", thread.ThreadNo, "", "a reply that was taken down", false)
	h.takenDown(asha, "lawful", thread.ThreadNo, down.No, "threat")
	public := h.reply("lawful", thread.ThreadNo, "", "a reply that is up", false)
	alsoPublic := h.reply("lawful", thread.ThreadNo, "", "another that is up", false)
	before, record, stored := readersSee(t, h, "lawful"), h.record(), h.storedPosts("lawful")

	all := []int64{waiting.No, rejected.No, down.No, public.No, alsoPublic.No}
	h.marked("lawful", thread.ThreadNo, all...)
	h.marked("lawful", thread.ThreadNo, all...) // Twice is as good as once.
	unchanged := func(when string) {
		t.Helper()
		if now := readersSee(t, h, "lawful"); now != before {
			t.Errorf("%s readers see\n%s\nand saw\n%s", when, now, before)
		}
		if got := h.record(); !slices.Equal(got, record) {
			t.Errorf("%s the record is %q, want it as it was, %q", when, got, record)
		}
		if got := h.storedPosts("lawful"); !slices.Equal(got, stored) {
			t.Errorf("%s the board has %v, want %v", when, got, stored)
		}
	}
	unchanged("under a legal hold")

	key := func(method, path string) (int, map[string]any) {
		var out map[string]any
		return h.withKey(method, fmt.Sprintf("/api/boards/lawful/threads/%d%s", thread.ThreadNo, path), nil, &out), out
	}
	refused := []struct{ method, path string }{
		{http.MethodPost, fmt.Sprintf("/posts/%d/approve", waiting.No)},
		{http.MethodPost, fmt.Sprintf("/posts/%d/remove", waiting.No)},
		{http.MethodPost, fmt.Sprintf("/posts/%d/remove", down.No)},
		{http.MethodPost, fmt.Sprintf("/posts/%d/put-back", rejected.No)},
		{http.MethodPost, fmt.Sprintf("/posts/%d/put-back", down.No)},
		{http.MethodDelete, fmt.Sprintf("/posts/%d", thread.No)},
		{http.MethodDelete, ""},
	}
	for _, no := range all {
		refused = append(refused, struct{ method, path string }{http.MethodDelete, fmt.Sprintf("/posts/%d", no)})
	}
	for _, r := range refused {
		if status, out := key(r.method, r.path); status != http.StatusConflict || out["error"] != "post is under a legal hold" {
			t.Errorf("the key, %s %q: status %d (%v), want 409 and why", r.method, r.path, status, out)
		}
	}
	// A moderator is told what they would be of a post that is not there.
	for _, r := range []struct {
		action string
		no     int64
	}{{"approve", waiting.No}, {"reject", waiting.No}, {"put-back", rejected.No}, {"put-back", down.No}} {
		if status, out := asha.decide(r.action, "lawful", thread.ThreadNo, r.no); status != http.StatusNotFound || out["error"] != "not found" {
			t.Errorf("a moderator, %s post %d: status %d (%v), want 404", r.action, r.no, status, out)
		}
	}
	unchanged("after everything was refused")

	// One that is up can still be reported and left up, and taken out of sight.
	h.reported("lawful", public.No, "spam")
	if status, out := asha.judge("keep", "lawful", thread.ThreadNo, public.No); status != http.StatusOK {
		t.Errorf("leave up a post under a legal hold: status %d (%v), want 200", status, out)
	}
	h.takenDown(asha, "lawful", thread.ThreadNo, public.No, "threat")
	if status, out := h.keyDecides("remove", "lawful", thread.ThreadNo, alsoPublic.No); status != http.StatusOK {
		t.Errorf("remove a post that is up under a legal hold: status %d (%v), want 200", status, out)
	}
	if posts := fetchThread(t, h, "lawful", thread.ThreadNo).Posts; len(posts) != 1 {
		t.Errorf("the thread shows %d posts, want its opening post alone", len(posts))
	}

	h.unmarked("lawful", thread.ThreadNo, all...)
	h.unmarked("lawful", thread.ThreadNo, all...)
	if status, out := asha.decide("approve", "lawful", thread.ThreadNo, waiting.No); status != http.StatusOK {
		t.Errorf("approve once the hold is lifted: status %d (%v), want 200", status, out)
	}
	for _, no := range []int64{rejected.No, down.No, public.No, alsoPublic.No} {
		if status, out := asha.decide("put-back", "lawful", thread.ThreadNo, no); status != http.StatusOK {
			t.Errorf("put post %d back once the hold is lifted: status %d (%v), want 200", no, status, out)
		}
	}
	if status, out := key(http.MethodDelete, fmt.Sprintf("/posts/%d", down.No)); status != http.StatusOK {
		t.Errorf("delete a post once the hold is lifted: status %d (%v), want 200", status, out)
	}
	if status, out := key(http.MethodDelete, ""); status != http.StatusOK || h.postCount() != 0 {
		t.Errorf("delete the thread once the holds are lifted: status %d (%v), and %d posts are left", status, out, h.postCount())
	}
}

// A hold is on one post. What would take that post along is refused, and a reply
// beside it is deleted as ever.
func TestALegalHoldLeavesTheRepliesBesideItAlone(t *testing.T) {
	h := modServer(t)
	h.addBoard("beside")
	thread := h.createThread("beside", "", "", "op")
	held := h.reply("beside", thread.ThreadNo, "", "one under a legal hold", false)
	other := h.reply("beside", thread.ThreadNo, "", "one beside it", false)
	h.marked("beside", thread.ThreadNo, held.No)
	h.modAction(http.MethodDelete, fmt.Sprintf("/api/boards/beside/threads/%d/posts/%d", thread.ThreadNo, other.No))
	if got := h.storedPosts("beside"); !slices.Equal(got, []int64{thread.No, held.No}) {
		t.Errorf("the board has %v, want %v", got, []int64{thread.No, held.No})
	}
}

// A hold is on a post of the board and the thread that the request names, and
// the log says where it was placed and lifted.
func TestALegalHoldIsPlacedWhereItSays(t *testing.T) {
	var logs syncBuffer
	h := testServerLogging(t, func(cfg *Config) { cfg.ModKey = testModKey }, &logs)
	h.addBoard("where", "other")
	thread := h.createThread("where", "", "", "op")
	other := h.createThread("where", "", "", "another thread")
	reply := h.reply("where", thread.ThreadNo, "", "a reply", false)

	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		for what, r := range map[string]struct {
			board            string
			threadNo, postNo int64
			want             int
		}{
			"on another board":  {"other", thread.ThreadNo, reply.No, http.StatusNotFound},
			"on no board":       {"nowhere", thread.ThreadNo, reply.No, http.StatusNotFound},
			"in another thread": {"where", other.ThreadNo, reply.No, http.StatusNotFound},
			"no such post":      {"where", thread.ThreadNo, 999, http.StatusNotFound},
			"in no thread":      {"where", 0, reply.No, http.StatusBadRequest},
			"no post":           {"where", thread.ThreadNo, 0, http.StatusBadRequest},
		} {
			if status, out := h.legalHold(method, r.board, r.threadNo, r.postNo); status != r.want {
				t.Errorf("%s %s: status %d (%v), want %d", method, what, status, out, r.want)
			}
		}
	}
	if n := h.countRows("legal_holds"); n != 0 {
		t.Errorf("%d posts are under a legal hold, want none", n)
	}

	start := len(logs.String())
	h.marked("where", thread.ThreadNo, reply.No)
	h.unmarked("where", thread.ThreadNo, reply.No)
	var got []string
	for _, line := range strings.Split(strings.TrimSpace(logs.String()[start:]), "\n") {
		if !strings.Contains(line, `"msg":"moderation"`) {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		requireKeys(t, record, "action", "board", "level", "msg", "post", "thread", "time", "value")
		got = append(got, fmt.Sprintf("%v /%v/%v/%v %v", record["action"], record["board"], record["thread"], record["post"], record["value"]))
	}
	place := fmt.Sprintf("/where/%d/%d", thread.ThreadNo, reply.No)
	if want := []string{"legal hold " + place + " true", "legal hold " + place + " false"}; !slices.Equal(got, want) {
		t.Errorf("the log has %q, want %q", got, want)
	}
}

// The posts under a legal hold are on a list of their own, for the key alone,
// the longest held first, each with everything the site has about it. What is
// out of sight is on no other list and in no count, because there is nothing
// for a moderator to decide about it; what is up is still on the list of what
// readers reported.
func TestLegalHoldsAreOnAListOfTheirOwn(t *testing.T) {
	h := modServer(t)
	h.addBoard("list")
	asha := h.volunteer("Asha")
	thread := h.createThread("list", "a subject", "", "op")
	waiting := h.hold("list", thread.ThreadNo, "i will bring a gun to school tomorrow")
	rejected := h.rejected(asha, "list", thread.ThreadNo, "and it was rejected")
	public := h.reply("list", thread.ThreadNo, "", "a reply that is up", false)
	h.reported("list", public.No, "threat", "threat")
	left := h.hold("list", thread.ThreadNo, "thinspo")
	alsoLeft := h.rejected(asha, "list", thread.ThreadNo, "and nobody needs it")

	under := func() modQueue {
		t.Helper()
		var q modQueue
		if status := h.withKey(http.MethodGet, "/api/legal-holds", nil, &q); status != http.StatusOK {
			t.Fatalf("list the legal holds: status %d (%s)", status, q.Error)
		}
		return q
	}
	if q := under(); q.Total != 0 || q.Posts == nil || len(q.Posts) != 0 {
		t.Errorf("before any was placed the list is %+v, want it empty", q)
	}
	for i, no := range []int64{public.No, waiting.No, rejected.No} {
		h.marked("list", thread.ThreadNo, no)
		h.exec(`UPDATE legal_holds SET placed_at = now() - $2 * interval '1 day'
			WHERE post_id = (SELECT id FROM posts WHERE no = $1)`, no, 3-i)
	}
	h.marked("list", thread.ThreadNo, public.No) // Since when is since the first time.

	q := under()
	if !slices.Equal(removedNos(q), []int64{public.No, waiting.No, rejected.No}) || q.Total != 3 {
		t.Fatalf("the list has %v (%d), want the one that is up, the one that waits and the rejected one", removedNos(q), q.Total)
	}
	for i, p := range q.Posts {
		if p.LegalHoldSince == nil || time.Since(*p.LegalHoldSince).Round(time.Hour) != time.Duration(3-i)*day {
			t.Errorf("post %d is under a hold since %v, want %d days", p.No, p.LegalHoldSince, 3-i)
		}
		if p.Board != "list" || p.ThreadNo != thread.ThreadNo || p.Body == "" || p.PosterID == "" || p.CreatedAt.IsZero() {
			t.Errorf("post %d is listed as %+v, want everything the site has about it", p.No, p)
		}
	}
	if p := q.Posts[0]; p.Reason != "" || p.RemovedAt != nil || p.UndoUntil != nil || p.DeletedAfter != nil || !slices.Equal(p.Reports, []ReportCount{{"threat", 2}}) {
		t.Errorf("the one that is up is listed as %+v, want its reports and nothing about a removal", p)
	}
	if p := q.Posts[1]; p.Reason != holdThreat || p.RemovedAt != nil || p.UndoUntil != nil || p.DeletedAfter != nil {
		t.Errorf("the one that waits is listed as %+v, want what it is held for", p)
	}
	if p := q.Posts[2]; p.Reason != holdSelfHarm || p.RemovedAt == nil || p.DeletedAfter == nil {
		t.Errorf("the rejected one is listed as %+v, want what it was held for, since when it is removed and when its time is over", p)
	}

	for name, ask := range h.bothQueues(asha) {
		if _, q := ask(""); !slices.Equal(removedNos(q), []int64{left.No}) || q.Total != 1 || q.ByReason[holdThreat] != 0 || q.ByReason[holdSelfHarm] != 1 || *q.Removed != 1 {
			t.Errorf("%s: the queue is %+v, want the one that is under no hold, and one removed", name, q)
		}
		if _, q := ask("?reason=threat"); q.Total != 0 {
			t.Errorf("%s: the list of threats is %+v, want it empty", name, q)
		}
		if _, q := ask("?reason=removed"); !slices.Equal(removedNos(q), []int64{alsoLeft.No}) || q.Total != 1 || q.Posts[0].LegalHoldSince != nil {
			t.Errorf("%s: the list of what was removed is %+v, want the one that is under no hold", name, q)
		}
	}
	if got, want := asha.reportLines(), []string{fmt.Sprintf("/list/%d/%d threat:2", thread.ThreadNo, public.No)}; !slices.Equal(got, want) {
		t.Errorf("the reported posts are %q, want %q", got, want)
	}

	h.unmarked("list", thread.ThreadNo, public.No, waiting.No, rejected.No)
	if q := under(); q.Total != 0 {
		t.Errorf("once they were lifted the list is %+v, want it empty", q)
	}
	if _, q := asha.queue(""); q.Total != 2 || q.ByReason[holdThreat] != 1 || *q.Removed != 2 {
		t.Errorf("once they were lifted the queue is %+v, want both waiting and both removed", q)
	}
}

// No sweep deletes a post under a legal hold, whatever would have deleted it,
// nor the thread around it: what the police need of a reply can be the words it
// answers. The thread leaves public view when its days are over all the same.
// Once the hold is lifted, the next sweep does what this one could not.
func TestNoSweepDeletesWhatIsUnderALegalHold(t *testing.T) {
	for _, batch := range []int{1, sweepBatchSize} {
		t.Run(fmt.Sprintf("batches of %d", batch), func(t *testing.T) {
			h := modServer(t)
			h.addBoard("keep")
			asha := h.volunteer("Asha")
			made := func(what string) (op, reply createdPost) {
				t.Helper()
				op = h.createThread("keep", what, "", "the opening post of "+what)
				return op, h.reply("keep", op.ThreadNo, "", "a reply in "+what, false)
			}
			down := func(p createdPost, ago time.Duration) {
				t.Helper()
				h.takenDown(asha, "keep", p.ThreadNo, p.No, "threat")
				h.removedFor("keep", p.No, ago)
			}
			over := removedKeptFor + day

			// On the board: a removed reply past its time, and beside it one
			// that is under no hold; a removed thread past its time, held; and
			// one with a published reply that is held.
			live, held := made("a thread that is up")
			due := h.reply("keep", live.ThreadNo, "", "past its time and under no hold", false)
			down(held, over)
			down(due, over)
			gone, _ := made("a removed thread")
			down(gone, over)
			around, inside := made("a removed thread around a held reply")
			down(around, over)
			// In the archive, past their days: one with a published reply that is
			// held, one with a removed one, and one with nothing to keep it.
			public, publicReply := made("an archived thread with a held reply")
			partly, partlyReply := made("an archived thread with a removed reply")
			down(partlyReply, 2*day)
			nothing, nothingReply := made("an archived thread with nothing to keep it")
			for _, p := range []createdPost{public, partly, nothing} {
				h.archiveThread("keep", p.ThreadNo, 100*day)
			}
			for _, p := range []createdPost{held, gone, inside, publicReply, partlyReply} {
				h.marked("keep", p.ThreadNo, p.No)
			}
			sweep := func(when string, want ...int64) {
				t.Helper()
				if _, err := h.app.sweep(context.Background(), time.Now(), batch); err != nil {
					t.Fatalf("%s: %v", when, err)
				}
				if got := h.storedPosts("keep"); !slices.Equal(got, want) {
					t.Errorf("%s the board has %v, want %v", when, got, want)
				}
				if archive := fetchArchive(t, h, "keep"); len(archive.Threads) != 0 {
					t.Errorf("%s the archive lists %+v, want nothing", when, archive.Threads)
				}
			}

			all := h.storedPosts("keep")
			var stays []int64
			for _, no := range all {
				if !slices.Contains([]int64{due.No, nothing.No, nothingReply.No}, no) {
					stays = append(stays, no)
				}
			}
			sweep("with the holds on,", stays...)
			if status := h.threadStatus("keep", public.ThreadNo); status != http.StatusNotFound {
				t.Errorf("a held thread past its days answers %d, want 404", status)
			}
			if status := h.threadStatus("keep", live.ThreadNo); status != http.StatusOK {
				t.Errorf("a thread on the board with a held reply answers %d, want 200", status)
			}

			for _, p := range []createdPost{held, gone, inside, publicReply, partlyReply} {
				h.unmarked("keep", p.ThreadNo, p.No)
			}
			sweep("with the holds lifted,", live.No, partlyReply.No)
		})
	}
}

// The record keeps what was decided about a post for as long as the post is
// under a legal hold, with the name of whoever decided it.
func TestTheRecordKeepsWhatWasDecidedAboutAPostUnderALegalHold(t *testing.T) {
	h := modServer(t)
	h.addBoard("paper")
	thread := h.createThread("paper", "", "", "op")
	asha := h.volunteer("Asha")
	held := h.rejected(asha, "paper", thread.ThreadNo, "needed")
	free := h.rejected(asha, "paper", thread.ThreadNo, "not needed")
	h.marked("paper", thread.ThreadNo, held.No)
	h.exec(`UPDATE mod_actions SET acted_at = now() - $1::interval`, decisionsKeptFor+day)
	h.exec(`UPDATE mods SET removed_at = now() - $1::interval`, decisionsKeptFor+day)

	sweep := func(when string, want ...string) {
		t.Helper()
		if _, err := h.app.Sweep(context.Background()); err != nil {
			t.Fatalf("sweep: %v", err)
		}
		if got := h.record(); !slices.Equal(got, want) {
			t.Errorf("%s the record is %q, want %q", when, got, want)
		}
	}
	sweep("with the hold on", fmt.Sprintf("Asha reject /paper/%d/%d", thread.ThreadNo, held.No))
	h.unmarked("paper", thread.ThreadNo, held.No)
	sweep("with the hold lifted")
	if got := h.storedPosts("paper"); !slices.Equal(got, []int64{thread.No, held.No, free.No}) {
		t.Errorf("the board has %v, want all three posts, whose own time is not over", got)
	}
}

// The database holds two of these rules by itself, against code that forgets
// them one day: a post under a legal hold cannot be deleted, by itself or with
// its thread or its board, and one that was removed cannot be brought into view
// as if it had not been.
func TestTheDatabaseRefusesWhatWouldLoseOrShowARemovedPost(t *testing.T) {
	h := modServer(t)
	h.addBoard("guard")
	thread := h.createThread("guard", "", "", "op")
	marked := h.reply("guard", thread.ThreadNo, "", "a reply the police need", false)
	h.marked("guard", thread.ThreadNo, marked.No)
	removed := h.reply("guard", thread.ThreadNo, "", "a reply that was removed", false)
	h.keyDecides("remove", "guard", thread.ThreadNo, removed.No)
	for _, change := range []struct {
		what, query string
		no          int64
		constraint  string
	}{
		{"deleting a post under a legal hold", `DELETE FROM posts WHERE no = $1`, marked.No, "legal_holds_post_id_fkey"},
		{"deleting its thread", `DELETE FROM threads WHERE no = $1`, thread.ThreadNo, "legal_holds_post_id_fkey"},
		{"deleting its board", `DELETE FROM boards WHERE id = (SELECT board_id FROM posts WHERE no = $1)`, marked.No, "legal_holds_post_id_fkey"},
		{"showing a removed post", `UPDATE posts SET held_at = NULL, held_reason = '' WHERE no = $1`, removed.No, "posts_removed_hidden"},
	} {
		_, err := h.app.pool.Exec(context.Background(), change.query, change.no)
		if refusal := (*pgconn.PgError)(nil); !errors.As(err, &refusal) || refusal.ConstraintName != change.constraint {
			t.Errorf("%s: %v, want it refused by %s", change.what, err, change.constraint)
		}
	}
}

// A hold that arrives while its post is being deleted waits, and then answers
// that there is no such post: whoever places it has to know that nothing was
// kept. The deletion is played by hand, and so always comes first.
func TestALegalHoldFindsItsPostJustDeleted(t *testing.T) {
	h := modServer(t)
	h.addBoard("gone")
	thread := h.createThread("gone", "", "", "op")
	reply := h.reply("gone", thread.ThreadNo, "", "a reply", false)
	pid, release := h.played(`DELETE FROM posts WHERE no = $1`, reply.No)
	placed := make(chan int, 1)
	go func() {
		status, _ := h.legalHold(http.MethodPost, "gone", thread.ThreadNo, reply.No)
		placed <- status
	}()
	h.waitForSpends(pid, 1)
	release()
	if status := <-placed; status != http.StatusNotFound {
		t.Errorf("a legal hold on a post that was being deleted: status %d, want 404", status)
	}
}

// Whatever arrives while a legal hold is being placed waits for it and finds it
// there. The placing is played by hand, and so always comes first.
func TestADeletionFindsALegalHoldJustPlaced(t *testing.T) {
	h := modServer(t)
	h.addBoard("lrace")
	thread := h.createThread("lrace", "", "", "op")
	held := h.hold("lrace", thread.ThreadNo, "kys at the same time")
	base := fmt.Sprintf("/api/boards/lrace/threads/%d", thread.ThreadNo)
	for _, r := range []struct{ method, path string }{
		{http.MethodDelete, base},
		{http.MethodDelete, fmt.Sprintf("%s/posts/%d", base, thread.No)},
		{http.MethodDelete, fmt.Sprintf("%s/posts/%d", base, held.No)},
		{http.MethodPost, fmt.Sprintf("%s/posts/%d/approve", base, held.No)},
		{http.MethodPost, fmt.Sprintf("%s/posts/%d/remove", base, held.No)},
	} {
		pid, release := h.played(`
			WITH locked AS (
			    SELECT p.id FROM threads t JOIN posts p ON p.thread_id = t.id
			    WHERE p.no = $1 FOR UPDATE OF t, p)
			INSERT INTO legal_holds (post_id) SELECT id FROM locked`, held.No)
		done := make(chan int, 1)
		go func() { done <- h.mod(r.method, r.path, "X-Mod-Key", testModKey, nil) }()
		h.waitForSpends(pid, 1)
		release()
		if status := <-done; status != http.StatusConflict {
			t.Errorf("%s %s while a legal hold was being placed: status %d, want 409", r.method, r.path, status)
		}
		h.unmarked("lrace", thread.ThreadNo, held.No)
	}
	if got := h.storedPosts("lrace"); !slices.Equal(got, []int64{thread.No, held.No}) {
		t.Errorf("the board has %v, want both posts", got)
	}
}
