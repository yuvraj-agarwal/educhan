package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
)

// deploy/moderators.sh also has whoever runs a deployed site act on one post with
// the moderation key: take it out of sight, put it back, mark it for the police,
// or delete it for good (deploy/README.md section 2.11). As for its other
// commands, these tests run the script itself against the app.

// address is a post's own, as the site and the moderators' page link to it.
func (h *harness) address(board string, threadNo, postNo int64) string {
	if institution, ok := strings.CutPrefix(board, "u-"); ok {
		board = "u/" + institution
	}
	return fmt.Sprintf("%s/%s/thread/%d#p%d", h.base, board, threadNo, postNo)
}

// forPost is the command that does action about the post at an address, on a line
// of its own so that it can be copied whole.
func forPost(action, address string) string {
	return "\n  bash deploy/moderators.sh the-project " + action + " " + address + "\n"
}

// refuses runs the script on the project, and wants it to end with this code and
// to complain of these things. It returns what the script said besides.
func (o *operator) refuses(code int, complaints []string, args ...string) string {
	o.t.Helper()
	stdout, stderr, ended := o.run(append([]string{"the-project"}, args...)...)
	if ended != code {
		o.t.Errorf("moderators.sh the-project %q ended with %d, want %d, and said:\n%s%s", args, ended, code, stdout, stderr)
	}
	for _, complaint := range complaints {
		if !strings.Contains(stderr, complaint) {
			o.t.Errorf("moderators.sh the-project %q complained:\n%s\nwant %q in that", args, stderr, complaint)
		}
	}
	if strings.Contains(stderr, "Traceback") || strings.Contains(stderr, testModKey) {
		o.t.Errorf("moderators.sh the-project %q complained:\n%s\nwant words, and never the key", args, stderr)
	}
	return stdout
}

// says fails unless the script said all of these things, in this order.
func says(t *testing.T, after, said string, wanted ...string) {
	t.Helper()
	rest := said
	for _, want := range wanted {
		_, later, ok := strings.Cut(rest, want)
		if !ok {
			t.Errorf("%s the script said:\n%s\nwant %q in that, in the order of %q", after, said, want, wanted)
			return
		}
		rest = later
	}
}

// saysNot fails if the script said one of these things.
func saysNot(t *testing.T, after, said string, unwanted ...string) {
	t.Helper()
	for _, not := range unwanted {
		if strings.Contains(said, not) {
			t.Errorf("%s the script said:\n%s\nwant no %q in that", after, said, not)
		}
	}
}

func TestTheScriptHidesAPostAndPutsItBack(t *testing.T) {
	h := communityServer(t, "iitb")
	h.addBoard("notes")
	o := newOperator(t, h.base)
	thread := h.createThread("notes", "", "", "a thread")
	reply := h.reply("notes", thread.ThreadNo, "", "the words in question\nand more of them", false)
	other := h.reply("notes", thread.ThreadNo, "", "somebody else", false)
	campus := h.createThread("u-iitb", "", "", "a thread on campus")
	at, campusAt := h.address("notes", thread.ThreadNo, reply.No), h.address("u-iitb", campus.ThreadNo, campus.ThreadNo)

	says(t, "with nothing hidden", o.does("hidden"), "No post is hidden")

	said := o.does("hide", at)
	if h.shows("notes", thread.ThreadNo, reply.No) || !h.shows("notes", thread.ThreadNo, other.No) {
		t.Errorf("after hiding /notes/ No. %d a reader sees it, or no longer sees No. %d", reply.No, other.No)
	}
	says(t, "hiding a reply", said, at, days(undoFor), days(removedKeptFor), forPost("put-back", at))
	saysNot(t, "hiding a reply", said, "whole thread")

	says(t, "hiding an opening post", o.does("hide", campusAt), campusAt, "whole thread", forPost("put-back", campusAt))
	if status := h.threadStatus("u-iitb", campus.ThreadNo); status != http.StatusNotFound {
		t.Errorf("a thread whose opening post was hidden answers %d, want 404", status)
	}

	// The one that was hidden last comes first, and each has its words.
	says(t, "with two posts hidden", o.does("hidden"),
		campusAt+"\n", "\n  | a thread on campus\n", at+"\n", "\n  | the words in question\n  | and more of them\n")

	// Hidden is what it was to be, whoever hid it.
	says(t, "hiding a reply twice", o.does("hide", at), "already", forPost("put-back", at))

	says(t, "putting a reply back", o.does("put-back", at), at)
	if !h.shows("notes", thread.ThreadNo, reply.No) {
		t.Errorf("/notes/ No. %d was put back, and no reader sees it", reply.No)
	}
	said = o.does("hidden")
	says(t, "with one of two put back", said, campusAt)
	saysNot(t, "with one of two put back", said, at)

	// No volunteer can put one back after so long, and whoever has the key can.
	h.removedFor("u-iitb", campus.ThreadNo, undoFor+day)
	o.does("put-back", campusAt)
	if status := h.threadStatus("u-iitb", campus.ThreadNo); status != http.StatusOK {
		t.Errorf("a thread whose opening post is back answers %d, want 200", status)
	}

	// Neither one that is up nor one that waits is there to be put back.
	waiting := h.hold("notes", thread.ThreadNo, "kys and it waits")
	waitingAt := h.address("notes", thread.ThreadNo, waiting.No)
	for _, address := range []string{at, waitingAt} {
		if said := o.refuses(1, []string{"not hidden", h.base + "/mod"}, "put-back", address); said != "" {
			t.Errorf("putting back a post that is not hidden said:\n%s", said)
		}
	}
	if h.shows("notes", thread.ThreadNo, waiting.No) {
		t.Errorf("/notes/ No. %d waits for a moderator, and readers see it", waiting.No)
	}
	o.does("hide", waitingAt)
	says(t, "with a held post hidden", o.does("hidden"), waitingAt, "  | kys and it waits\n")

	// Nor can one be whose thread has left the archive. The script does not say of it
	// that there is no such post, because it is still on the list.
	h.archiveThread("notes", thread.ThreadNo, 100*day)
	if n, err := h.app.store.ExpireHeld(context.Background(), time.Now()); err != nil || n != 1 {
		t.Fatalf("expired %d threads (%v), want one", n, err)
	}
	if said := o.refuses(1, []string{"left the archive", waitingAt}, "put-back", waitingAt); said != "" {
		t.Errorf("putting back a post whose thread is gone said:\n%s", said)
	}
	says(t, "with a post whose thread is gone", o.does("hidden"), waitingAt, "cannot be put back")
}

func TestTheScriptMarksAPostForThePolice(t *testing.T) {
	h := modServer(t)
	h.addBoard("notes")
	o := newOperator(t, h.base)
	thread := h.createThread("notes", "", "", "a thread")
	up := h.reply("notes", thread.ThreadNo, "Ravi", "a threat that is up", false)
	held := h.hold("notes", thread.ThreadNo, "kys and held")
	upAt, heldAt := h.address("notes", thread.ThreadNo, up.No), h.address("notes", thread.ThreadNo, held.No)
	threadAt := h.address("notes", thread.ThreadNo, thread.ThreadNo)
	const visible, unseen = "Readers can still see", "No reader can see it"

	says(t, "with nothing marked", o.does("marked"), "No post is marked")

	// It shows what the police have to be told, and that a mark hides nothing.
	posts := fetchThread(t, h, "notes", thread.ThreadNo).Posts
	public := posts[slices.IndexFunc(posts, func(p Post) bool { return p.No == up.No })]
	posted := func(at time.Time) string {
		return "posted on " + at.In(time.FixedZone("IST", 19800)).Format("02 Jan 2006 at 15:04:05") + " IST by "
	}
	says(t, "marking a post that is up", o.does("mark", upAt),
		upAt, posted(public.CreatedAt)+"Ravi, ID: "+public.PosterID+"\n", "\n  | a threat that is up\n", visible, forPost("hide", upAt))
	if !h.shows("notes", thread.ThreadNo, up.No) {
		t.Errorf("marking /notes/ No. %d hid it", up.No)
	}
	said := o.does("mark", heldAt)
	says(t, "marking a held post", said, heldAt, posted(held.CreatedAt)+"Anonymous", "\n  | kys and held\n", unseen)
	saysNot(t, "marking a held post", said, visible, "hide "+heldAt, upAt)
	// Marked is what it was to be.
	says(t, "marking a held post twice", o.does("mark", heldAt), heldAt, "\n  | kys and held\n")

	// The one that was marked first comes first.
	said = o.does("marked")
	says(t, "with two posts marked", said, upAt+"\n", "\n  | a threat that is up\n", visible, heldAt+"\n", "\n  | kys and held\n", unseen)
	if n := strings.Count(said, visible); n != 1 {
		t.Errorf("of two marked posts readers can see one, and the script says so of %d:\n%s", n, said)
	}

	// Nothing deletes it, whatever is typed, and nothing takes its thread.
	o.typed = "yes\n"
	marked := []string{"marked for the police", "Nothing was deleted", forPost("marked", "")[:len(forPost("marked", ""))-2]}
	o.refuses(1, marked, "delete", upAt)
	o.refuses(1, marked, "delete", heldAt)
	o.does("hide", threadAt)
	o.refuses(1, marked, "delete", threadAt)
	if stored := h.storedPosts("notes"); !slices.Equal(stored, []int64{thread.ThreadNo, up.No, held.No}) {
		t.Errorf("the board has %v left, want all three posts", stored)
	}
	o.does("put-back", threadAt)

	// It can be hidden while it is marked, and then stays hidden. No other days are
	// counted for it.
	for _, said := range []string{o.does("hide", upAt), o.does("hide", upAt)} {
		says(t, "hiding a marked post", said, upAt, "marked for the police", forPost("unmark", upAt))
		saysNot(t, "hiding a marked post", said, " days", "put-back")
	}
	if h.shows("notes", thread.ThreadNo, up.No) {
		t.Errorf("/notes/ No. %d is marked and was hidden, and readers see it", up.No)
	}
	saysNot(t, "with both marked posts out of sight", o.does("marked"), visible)
	if said := o.refuses(1, []string{"marked for the police", forPost("unmark", upAt)}, "put-back", upAt); said != "" {
		t.Errorf("putting back a marked post said:\n%s", said)
	}

	says(t, "unmarking a post", o.does("unmark", upAt), upAt, days(removedKeptFor))
	said = o.does("marked")
	says(t, "with one of two unmarked", said, heldAt)
	saysNot(t, "with one of two unmarked", said, upAt)
	o.does("put-back", upAt)
	if !h.shows("notes", thread.ThreadNo, up.No) {
		t.Errorf("/notes/ No. %d was unmarked and put back, and no reader sees it", up.No)
	}
}

// Once the site has done as it was asked, the script says so, whatever becomes of
// what it asks next.
func TestTheScriptSaysWhatIsDoneAlsoWhenTheRestFails(t *testing.T) {
	const broken = `{"error":"could not list the legal holds"`
	for _, tc := range []struct{ action, list, done, complaint string }{
		{"mark", `{"posts":[],"total":501}`, "Marked for the police", "not among the first"},
		{"mark", broken, "Marked for the police", "not educhan's"},
		{"hide", broken, "Hidden", "not educhan's"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				_, _ = w.Write([]byte(`{"board":"exam","thread_no":398,"post_no":412,"removed":true,"legal_hold":true}`))
				return
			}
			_, _ = w.Write([]byte(tc.list))
		}))
		t.Cleanup(srv.Close)
		at := srv.URL + "/exam/thread/398#p412"
		says(t, "though the list was "+tc.list, newOperator(t, srv.URL).refuses(1, []string{tc.complaint}, tc.action, at), tc.done, at)
	}
}

func TestTheScriptDeletesForGoodOnlyAfterAYes(t *testing.T) {
	h := modServer(t)
	h.addBoard("notes")
	o := newOperator(t, h.base)
	thread := h.createThread("notes", "", "", "a thread")
	reply := h.reply("notes", thread.ThreadNo, "", "call me on five five five", false)
	other := h.reply("notes", thread.ThreadNo, "", "somebody else", false)
	at, threadAt := h.address("notes", thread.ThreadNo, reply.No), h.address("notes", thread.ThreadNo, thread.ThreadNo)

	// Hiding can be undone, so it comes first, and the words are read once more
	// before they are gone.
	o.typed = "yes\n"
	o.refuses(1, []string{"not hidden", "Nothing was deleted", forPost("hide", at)}, "delete", at)
	o.does("hide", at)
	for _, typed := range []string{"", "\n", "y\n", "no\n", "YES\n", "yes please\n", "yes"} {
		o.typed = typed
		says(t, "asking before it deletes", o.refuses(1, []string{"Nothing was deleted"}, "delete", at), at, "\n  | call me on five five five\n", "for good", "Type yes")
	}
	if stored := h.storedPosts("notes"); !slices.Equal(stored, []int64{thread.ThreadNo, reply.No, other.No}) {
		t.Fatalf("without a yes the board has %v left, want all three posts", stored)
	}

	o.typed = "yes\n"
	said := o.does("delete", at)
	says(t, "deleting a reply", said, at, "\n  | call me on five five five\n", "for good", "mark "+at, "Type yes", "Deleted", "backups")
	saysNot(t, "deleting a reply", said, "thread goes")
	if stored := h.storedPosts("notes"); !slices.Equal(stored, []int64{thread.ThreadNo, other.No}) {
		t.Errorf("the board has %v left, want the opening post and the other reply", stored)
	}
	o.refuses(1, []string{"not hidden", "Nothing was deleted"}, "delete", at)

	// The site lists so many hidden posts and no more, and the script says so.
	long := listed(t, 501, removedPost("Anonymous", "words"))
	o.refuses(1, []string{"not hidden"}, "delete", threadAt)
	newOperator(t, long.URL).refuses(1, []string{"not among the newest 1 hidden posts", "Nothing was deleted"}, "delete", long.URL+"/exam/thread/398#p413")

	o.does("hide", threadAt)
	says(t, "deleting an opening post", o.does("delete", threadAt), threadAt, "\n  | a thread\n", "whole thread goes", "1 reply", "Type yes", "Deleted")
	if stored := h.storedPosts("notes"); len(stored) != 0 {
		t.Errorf("the board has %v left, want nothing", stored)
	}
}

// A post's address is taken as the site gives it, and nothing that is only like
// one: a number that was cut short or left out is somebody else's post.
func TestTheScriptTakesAPostsOwnAddress(t *testing.T) {
	var asked syncBuffer
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(&asked, "%s %s\n", r.Method, r.URL.Path)
		_, _ = w.Write([]byte(`{"board":"exam","thread_no":398,"post_no":412,"legal_hold":false}`))
	}))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	o := newOperator(t, srv.URL)

	for typed, want := range map[string]string{
		srv.URL + "/exam/thread/398#p412":              "exam/threads/398/posts/412",
		host + "/exam/thread/398#p412":                 "exam/threads/398/posts/412",
		srv.URL + "/exam/thread/398#p398":              "exam/threads/398/posts/398",
		"http://www." + host + "/exam/thread/398#p412": "exam/threads/398/posts/412",
		"WWW." + host + "/exam/thread/398#p412":        "exam/threads/398/posts/412",
		srv.URL + "/comp-sci/thread/7#p8":              "comp-sci/threads/7/posts/8",
		srv.URL + "/u/iitb/thread/5#p9":                "u-iitb/threads/5/posts/9",
		srv.URL + "/u/iit-bombay-2/thread/50#p90":      "u-iit-bombay-2/threads/50/posts/90",
	} {
		before := len(asked.String())
		o.does("unmark", typed)
		if now := asked.String()[before:]; now != "DELETE /api/boards/"+want+"/legal-hold\n" {
			t.Errorf("unmark %q asked the site for %q, want the mark off %s", typed, now, want)
		}
	}

	before := len(asked.String())
	o.programs()
	for _, typed := range []string{
		srv.URL + "/exam/thread/398",
		srv.URL + "/exam/thread/398#",
		srv.URL + "/exam/thread/398#412",
		srv.URL + "/exam/thread/398#p",
		srv.URL + "/exam/thread/398#p0",
		srv.URL + "/exam/thread/398#p-1",
		srv.URL + "/exam/thread/398#p41x",
		srv.URL + "/exam/thread/398#p" + strings.Repeat("9", 30),
		srv.URL + "/exam/thread/398#p412 or so",
		srv.URL + "/exam/thread/398#p412\n",
		srv.URL + "/exam/thread/398?x#p412",
		srv.URL + "/exam/thread/398/../9#p412",
		srv.URL + "/exam/thread/#p412",
		srv.URL + "/exam/#p412",
		srv.URL + "/thread/398#p412",
		srv.URL + "/EXAM/thread/398#p412",
		srv.URL + "/a/b/thread/398#p412",
		srv.URL + "/../thread/398#p412",
		"/exam/thread/398#p412",
		"412",
		"Asha",
	} {
		for _, action := range []string{"hide", "put-back", "mark", "unmark", "delete"} {
			if said := o.refuses(2, []string{"#p"}, action, typed); said != "" {
				t.Errorf("%s %q said:\n%s", action, typed, said)
			}
			if ran := o.programs(); ran != "" {
				t.Errorf("%s %q, which is no post's address, ran:\n%s", action, typed, ran)
			}
		}
	}
	// One of another site, or of this one before it moved.
	for _, typed := range []string{
		"https://educhan.example/exam/thread/398#p412",
		"http://" + host + ".educhan.example/exam/thread/398#p412",
		"http://educhan.example@" + host + "/exam/thread/398#p412",
	} {
		o.refuses(1, []string{srv.URL}, "hide", typed)
	}
	if now := asked.String()[before:]; now != "" {
		t.Errorf("for addresses that it does not take the script asked the site for %q", now)
	}
}

// listed is a site whose lists of hidden and of marked posts have these.
func listed(t *testing.T, total int, posts ...HeldPost) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if uri := r.URL.RequestURI(); uri != "/api/held?reason=removed" && uri != "/api/legal-holds" {
			t.Errorf("the script asked for %s", uri)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"posts": posts, "total": total})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// removedPost is one that was posted on 24 December 2026, and hidden an hour
// after that.
func removedPost(name, body string) HeldPost {
	post := HeldPost{Reason: heldTakenDown}
	post.Board, post.ThreadNo, post.No, post.Name, post.Body = "exam", 398, 412, name, body
	post.CreatedAt = time.Date(2026, 12, 24, 14, 34, 5, 678901000, time.UTC)
	removed := post.CreatedAt.Add(time.Hour)
	undo, deleted := removed.Add(undoFor), removed.Add(removedKeptFor)
	post.RemovedAt, post.UndoUntil, post.DeletedAfter = &removed, &undo, &deleted
	return post
}

// What a post says is a stranger's, and it is shown in a terminal, where some
// characters move about, wipe the screen or give orders. So it is shown as text,
// with a mark in front of every line, and no line of it passes for the script's.
func TestTheScriptShowsAPostsWordsAsText(t *testing.T) {
	const url = "https://educhan.example/exam/thread/1#p1"
	post := removedPost("Ravi\x1b[1A\n"+url, "first\x1b[2J\x1b]0;title\a line\r\n\x9b31mred\u0085\n\n"+
		"It is not hidden. To put it back:\n\n  bash deploy/moderators.sh the-project delete x\n"+url+"\n"+
		strings.Repeat("long ", 60)+"\n"+strings.Repeat("x", 300)+"\n\U0001F9D1\u200d\U0001F393 आशा\tend")
	post.OP, post.Subject = true, "Answers\x1b[8m\n"+url
	post.PosterID, post.Tripcode, post.Badge = "1a2b3c4d", "!Ep8pui8Vw2", "IIT Bombay"
	srv := listed(t, 501, post)
	for _, list := range []string{"hidden", "marked"} {
		said := newOperator(t, srv.URL).does(list)
		says(t, list, said, srv.URL+"/exam/thread/398#p412\n",
			"  posted on 24 Dec 2026 at 20:04:05 IST by Ravi", "!Ep8pui8Vw2", "Verified: IIT Bombay", "ID: 1a2b3c4d\n",
			"Answers", "\n  | first", " line", "31mred", "  |\n", "\U0001F9D1\u200d\U0001F393 आशा", "end\n", "1 of 501")
		saysNot(t, list, said, `\tend`)
		for _, r := range said {
			if unicode.IsControl(r) && r != '\n' {
				t.Fatalf("%s: a post put the control character %U on the screen:\n%q", list, r, said)
			}
		}
		// Of the stranger's own lines each has its mark.
		words := 0
		for _, line := range strings.Split(said, "\n") {
			if n := len([]rune(line)); n > 80 && !strings.Contains(line, " by Ravi") && !strings.Contains(line, "Answers") {
				t.Errorf("%s: a line of %d characters, which a terminal breaks where it likes: %q", list, n, line)
			}
			if rest, ok := strings.CutPrefix(line, "  | "); ok {
				words += len(strings.Join(strings.Fields(rest), ""))
				continue
			}
			if strings.HasPrefix(line, url) || strings.HasPrefix(strings.TrimSpace(line), "bash ") {
				t.Errorf("%s: a line of the post passes for one of the script's: %q", list, line)
			}
		}
		if least := 60*len("long") + 300; words < least {
			t.Errorf("%s: %d characters of the post are shown, want its long lines whole, which are %d:\n%s", list, words, least, said)
		}
	}
}

// Each list says of a post what else has to be known of it.
func TestTheScriptSaysWhatBecomesOfAPost(t *testing.T) {
	hidden := removedPost("Anonymous", "words")
	says(t, "of a hidden post", newOperator(t, listed(t, 1, hidden).URL).does("hidden"), "hidden on 24 Dec 2026", "22 Jun 2027")
	saysNot(t, "of a hidden post", newOperator(t, listed(t, 1, hidden).URL).does("hidden"), "picture", "cannot be put back", "1 of")
	hidden.ThreadExpired, hidden.Attachment = true, &Attachment{}
	says(t, "of a hidden post with a picture in an old thread", newOperator(t, listed(t, 1, hidden).URL).does("hidden"), "cannot be put back", "picture")

	since := time.Date(2026, 12, 25, 1, 2, 3, 0, time.UTC)
	const visible, unseen = "Readers can still see", "No reader can see it"
	for state, change := range map[string]func(p *HeldPost){
		visible:                      func(p *HeldPost) {},
		"held":                       func(p *HeldPost) { p.Reason = "threat" },
		"a reply in a hidden thread": func(p *HeldPost) { p.ThreadHidden = true },
		"in a thread that is gone":   func(p *HeldPost) { p.ThreadExpired = true },
	} {
		marked := removedPost("Anonymous", "words")
		marked.Reason, marked.RemovedAt, marked.UndoUntil, marked.DeletedAfter = "", nil, nil, nil
		marked.LegalHoldSince = &since
		change(&marked)
		said := newOperator(t, listed(t, 1, marked).URL).does("marked")
		says(t, "of a marked post", said, "marked on 25 Dec 2026")
		if strings.Contains(said, visible) != (state == visible) || strings.Contains(said, unseen) != (state != visible) {
			t.Errorf("of a marked post (%s) the script said:\n%s", state, said)
		}
	}
}

// What the site refuses is said in words that fit what was asked, and nothing is
// said to be done.
func TestTheScriptSaysWhatIsWrongWithAPost(t *testing.T) {
	h := modServer(t)
	h.addBoard("notes")
	thread := h.createThread("notes", "", "", "a thread")
	answers := func(status int, body string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	refused := func(o *operator, complaints []string, args ...string) {
		t.Helper()
		o.typed = "yes\n"
		if said := o.refuses(1, complaints, args...); said != "" {
			t.Errorf("%q, which was refused, said:\n%s", args, said)
		}
	}
	for _, action := range []string{"hide", "put-back", "mark", "unmark", "delete"} {
		o := newOperator(t, h.base)
		if action != "delete" {
			refused(o, []string{"no such post"}, action, h.address("notes", thread.ThreadNo, 999))
			refused(o, []string{"no such post"}, action, h.address("nowhere", 1, 1))
		}
		o.write("gcloud/key", "wrong\n")
		refused(o, []string{"moderation key", "deploy/first-deploy.sh"}, action, h.address("notes", thread.ThreadNo, thread.ThreadNo))

		for _, tc := range []struct {
			status     int
			body       string
			complaints []string
		}{
			{http.StatusNotFound, `{"error":"unknown endpoint"}`, []string{"older release", "deploy/first-deploy.sh"}},
			{http.StatusNotFound, "<html><title>Error: Page not found</title></html>", []string{"404", "closed"}},
			{http.StatusBadGateway, "<html>Bad Gateway</html>", []string{"502"}},
			{http.StatusInternalServerError, `{"error":"a reason"}`, []string{"500: a reason"}},
			{http.StatusOK, "<!DOCTYPE html>", []string{"not educhan's"}},
			{http.StatusOK, `{"posts":[`, []string{"not educhan's"}},
		} {
			url := answers(tc.status, tc.body)
			refused(newOperator(t, url), tc.complaints, action, url+"/exam/thread/1#p1")
		}
	}
	for _, list := range []string{"hidden", "marked"} {
		for _, body := range []string{"<!DOCTYPE html>", `{"posts":[{"board":"exam"}`, `{"posts":[{"board":"exam"}],"total":1}`, `{"threads":[]}`} {
			refused(newOperator(t, answers(http.StatusOK, body)), []string{"not educhan's"}, list)
		}
		refused(newOperator(t, answers(http.StatusNotFound, `{"error":"unknown endpoint"}`)), []string{"older release"}, list)
	}
	// A release that kept no removed posts has the list, and not this part of it.
	refused(newOperator(t, answers(http.StatusBadRequest, `{"error":"reason must be one of threat, self_harm, grooming"}`)), []string{"older release"}, "hidden")
}

// A post in a university's community can be acted on while the community is off,
// comes with who to ring there, and is not said to be in anybody's sight for sure.
func TestTheScriptActsOnAPostInACommunity(t *testing.T) {
	h := communityServer(t, "mit")
	o := newOperator(t, h.base)
	thread := h.createThread("u-mit", "", "", "a thread on campus")
	at := h.address("u-mit", thread.ThreadNo, thread.ThreadNo)
	desk := campusSecurity("u-mit").Security
	ring, off := "campus security: "+desk.Name+", "+desk.Phone+"\n", "its community is off"

	h.switched(communityOff)
	says(t, "marking one", o.does("mark", at), at, ring, "  | a thread on campus\n", off, forPost("hide", at))
	o.does("unmark", at)
	o.does("hide", at)
	says(t, "with one hidden", o.does("hidden"), at, ring)
	says(t, "putting one back", o.does("put-back", at), at, off)

	h.addBoard("notes")
	thread = h.createThread("notes", "", "", "a thread")
	at = h.address("notes", thread.ThreadNo, thread.ThreadNo)
	for _, action := range []string{"mark", "unmark", "hide", "put-back"} {
		saysNot(t, action+", for a post on a board about a subject,", o.does(action, at), "campus", off)
	}
}

// The deploy guide has a command for all that the script does, and each is one
// that the script takes.
func TestTheDeployGuideHasTheScriptsCommands(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	o := newOperator(t, gone.URL)
	inUse := map[string]bool{}
	_, usage, _ := o.run()
	for _, action := range regexp.MustCompile(`PROJECT_ID ([a-z-]+)`).FindAllStringSubmatch(usage, -1) {
		inUse[action[1]] = false
	}
	for _, line := range strings.Split(repositoryFile(t, "deploy/README.md"), "\n") {
		typed, ok := strings.CutPrefix(strings.TrimSpace(line), "bash deploy/moderators.sh YOUR_PROJECT_ID ")
		if !ok {
			continue
		}
		typed, _, _ = strings.Cut(typed, " #")
		args := strings.Fields(typed)
		inUse[args[0]] = true
		if _, stderr, code := o.run(append([]string{"the-project"}, args...)...); code != 1 || strings.Contains(stderr, "usage:") {
			t.Errorf("the guide's %q ended with %d, and complained:\n%s\nwant the site not to be there", line, code, stderr)
		}
	}
	for action, guided := range inUse {
		if !guided {
			t.Errorf("deploy/README.md has no command for %q", action)
		}
	}
}
