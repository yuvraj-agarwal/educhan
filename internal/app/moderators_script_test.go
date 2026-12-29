package app

import (
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// deploy/moderators.sh is how whoever runs a deployed site adds, lists and
// removes its volunteer moderators, and reads what they decided
// (deploy/README.md section 2.12). These tests run the script itself against
// the app, so that a change to either which the other does not follow fails
// here, and not in front of the one person who uses it.

// operator is whoever runs the site, at a shell that has the script, a folder
// of their own, and a stand-in for gcloud, which answers with what is in the
// folder's "gcloud".
type operator struct {
	t      *testing.T
	dir    string
	bash   string
	env    []string
	script string
	// typed is what they type once the script runs, whatever it asks.
	typed string
}

// gcloudStandIn knows the commands the script may give gcloud, and no others,
// so a misspelt one fails as it would with the real gcloud. One whose answer is
// not in the folder is a read that Google refuses. That fails, but for a compute
// list: the real gcloud (570) warns, shows none and ends well, unless the setting
// compute/allow_partial_error is false.
const gcloudStandIn = `#!/bin/sh
printf '%s\n' "gcloud $*" >>"$OPERATOR/programs"
case "$*" in
"services list --enabled --project=the-project --format=value(config.name)") answer=services ;;
"compute ssl-certificates list --global --project=the-project --format=value(name,managed.domains.list())") answer=certificates ;;
"run services describe educhan --region=${SITE_REGION:-asia-south1} --project=the-project --format=value(status.url)") answer=url ;;
"secrets versions access latest --secret=educhan-mod-key --project=the-project") answer=key ;;
*) echo "the stand-in for gcloud has no answer to: $*" >&2; exit 2 ;;
esac
if [ ! -e "$OPERATOR/gcloud/$answer" ]; then
	echo "Google refuses to say: $answer" >&2
	[ "$answer" != certificates ] || [ "$CLOUDSDK_COMPUTE_ALLOW_PARTIAL_ERROR" = false ] || exit 0
	exit 1
fi
while IFS= read -r line || [ -n "$line" ]; do printf '%s\n' "$line"; done <"$OPERATOR/gcloud/$answer"
`

// newOperator runs a site that answers at url, which is its run.app address:
// it has no domain.
func newOperator(t *testing.T, url string) *operator {
	t.Helper()
	o := &operator{t: t, dir: t.TempDir(), script: "moderators.sh"}
	o.env = []string{
		"PATH=" + filepath.Join(o.dir, "bin"),
		"HOME=" + filepath.Join(o.dir, "home"),
		"TMPDIR=" + filepath.Join(o.dir, "tmp"),
		"OPERATOR=" + o.dir,
		// India's time, in the form that needs no list of the world's.
		"TZ=IST-5:30",
	}
	for _, folder := range []string{"bin", "gcloud", "home", "tmp"} {
		if err := os.Mkdir(filepath.Join(o.dir, folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// The script finds these programs and no others. Each writes down what it
	// was given before it does its work, because any process on the machine can
	// read that.
	for _, program := range []string{"bash", "awk", "curl", "python3"} {
		real, err := exec.LookPath(program)
		if err != nil {
			t.Skipf("the scripts need %s: %v", program, err)
		}
		if program == "bash" {
			o.bash = real
			continue
		}
		o.write("bin/"+program, fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"%s $*\" >>\"$OPERATOR/programs\"\nexec '%s' \"$@\"\n", program, real))
	}
	o.write("bin/gcloud", gcloudStandIn)
	for _, script := range []string{"moderators.sh", "communities.sh", "site.sh"} {
		o.write(script, repositoryFile(t, "deploy/"+script))
	}
	o.write("gcloud/services", "logging.googleapis.com\nrun.googleapis.com\n")
	o.write("gcloud/url", url+"\n")
	o.write("gcloud/key", testModKey+"\n")
	return o
}

func (o *operator) write(name, body string) {
	o.t.Helper()
	if err := os.WriteFile(filepath.Join(o.dir, name), []byte(body), 0o755); err != nil {
		o.t.Fatal(err)
	}
}

// programs is every program the script has run since the last call, with what
// it was given.
func (o *operator) programs() string {
	o.t.Helper()
	name := filepath.Join(o.dir, "programs")
	ran, err := os.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil {
		o.t.Fatal(err)
	}
	if err := os.Remove(name); err != nil {
		o.t.Fatal(err)
	}
	return string(ran)
}

// run is "bash deploy/moderators.sh", or another script the operator has turned
// to, with these arguments, all it wrote, and how it ended.
func (o *operator) run(args ...string) (stdout, stderr string, code int) {
	o.t.Helper()
	cmd := exec.Command(o.bash, append([]string{filepath.Join(o.dir, o.script)}, args...)...)
	cmd.Dir, cmd.Env = filepath.Join(o.dir, "home"), o.env
	var out, errs strings.Builder
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(o.typed), &out, &errs
	var ended *exec.ExitError
	if err := cmd.Run(); err != nil && !errors.As(err, &ended) {
		o.t.Fatalf("run the script: %v", err)
	}
	return out.String(), errs.String(), cmd.ProcessState.ExitCode()
}

// does runs the script on the project, and wants it to do as it is told and
// complain of nothing. It returns what the script said.
func (o *operator) does(args ...string) string {
	o.t.Helper()
	stdout, stderr, code := o.run(append([]string{"the-project"}, args...)...)
	if code != 0 || stderr != "" {
		o.t.Fatalf("%s the-project %q ended with %d and complained:\n%s\nIt said:\n%s", o.script, args, code, stderr, stdout)
	}
	return stdout
}

// scriptLink is a one-time link as the script shows it, on a line of its own so
// that it can be copied whole.
var scriptLink = regexp.MustCompile(`(?m)^ *(https?://\S+/mod)#([0-9a-f]{64})$`)

// adds runs the script to add a moderator, and returns the page the link is to,
// the link's secret, and all the script said.
func (o *operator) adds(name ...string) (page, secret, said string) {
	o.t.Helper()
	said = o.does(append([]string{"add"}, name...)...)
	links := scriptLink.FindAllStringSubmatch(said, -1)
	if len(links) != 1 {
		o.t.Fatalf("adding %q showed %d links on lines of their own, want one:\n%s", name, len(links), said)
	}
	return links[0][1], links[0][2], said
}

// scriptEnds is when the script says a link stops working, in the shell's own
// time.
var scriptEnds = regexp.MustCompile(`(\d\d \w{3} \d{4} at \d\d:\d\d) IST\b`)

// lineWith is the one line of said that begins with a moderator's name.
func lineWith(t *testing.T, said, name string) string {
	t.Helper()
	var lines []string
	for _, line := range strings.Split(said, "\n") {
		if strings.HasPrefix(line, name+" ") {
			lines = append(lines, line)
		}
	}
	if len(lines) != 1 {
		t.Fatalf("%d lines begin with %q, want one:\n%s", len(lines), name, said)
	}
	return lines[0]
}

func TestTheModeratorsScriptTakesAVolunteerInAndOut(t *testing.T) {
	h := communityServer(t, "iitb")
	h.addBoard("general")
	o := newOperator(t, h.base)

	if said := o.does("list"); !strings.Contains(said, "no moderators") {
		t.Errorf("the list with nobody on it:\n%s", said)
	}
	kept := days(decisionsKeptFor)
	if said := o.does("log"); !strings.Contains(said, "Nothing has been decided in the last "+kept) {
		t.Errorf("the log before any decision, which the app keeps for %s:\n%s", kept, said)
	}

	page, secret, said := o.adds("Asha")
	if page != h.base+"/mod" {
		t.Errorf("the link is to %s, want the site's own %s/mod", page, h.base)
	}
	if !strings.Contains(said, "Asha is now a moderator") {
		t.Errorf("adding a moderator said:\n%s", said)
	}
	ends := scriptEnds.FindStringSubmatch(said)
	if ends == nil {
		t.Fatalf("no word of when the link stops working:\n%s", said)
	}
	until, err := time.ParseInLocation("02 Jan 2006 at 15:04", ends[1], time.FixedZone("IST", 19800))
	if left := time.Until(until); err != nil || left < 24*time.Hour-2*time.Minute || left > 24*time.Hour {
		t.Errorf("the link is said to stop working in %v (%v), want a day:\n%s", left, err, said)
	}
	if line := lineWith(t, o.does("list"), "Asha"); !strings.Contains(line, "has a link") {
		t.Errorf("Asha with a link still to be used: %q", line)
	}
	asha := h.browser()
	if status := asha.signIn(secret); status != http.StatusOK {
		t.Fatalf("signing in with the link the script showed: status %d", status)
	}
	if line := lineWith(t, o.does("list"), "Asha"); !strings.HasSuffix(line, "signed in on 1 browser") {
		t.Errorf("Asha on one browser: %q", line)
	}

	// The same name, whatever its case, is the same person.
	_, second, said := o.adds("asha")
	if strings.Contains(said, "now a moderator") || !strings.Contains(said, "Asha was a moderator already") {
		t.Errorf("a second link for Asha said:\n%s", said)
	}
	if status := h.browser().signIn(second); status != http.StatusOK {
		t.Fatalf("signing in with the second link: status %d", status)
	}
	_, _, _ = o.adds("Asha")
	if line := lineWith(t, o.does("list"), "Asha"); !strings.Contains(line, "signed in on 2 browsers") || !strings.Contains(line, "link") {
		t.Errorf("Asha on two browsers, with a link still to be used: %q", line)
	}
	// Nobody else gets in by being on the list: Ben's link has run out.
	o.adds("Ben")
	h.exec(`DELETE FROM mod_sessions s USING mods m WHERE m.id = s.mod_id AND m.name = 'Ben'`)
	if line := lineWith(t, o.does("list"), "Ben"); !strings.Contains(line, "add them again") {
		t.Errorf("Ben, who cannot sign in: %q", line)
	}

	// The log has both ways of deciding, and the last one first.
	campus := h.createThread("u-iitb", "", "", "a thread on campus")
	thread := h.createThread("general", "", "", "a thread")
	good, bad := h.hold("u-iitb", campus.ThreadNo, "kys but fine"), h.hold("general", thread.ThreadNo, "kys and not fine")
	if status, _ := asha.decide("approve", "u-iitb", good.ThreadNo, good.No); status != http.StatusOK {
		t.Fatalf("Asha approves: status %d", status)
	}
	if status := h.withKey(http.MethodDelete, fmt.Sprintf("/api/boards/general/threads/%d/posts/%d", bad.ThreadNo, bad.No), nil, nil); status != http.StatusOK {
		t.Fatalf("the key deletes: status %d", status)
	}
	said = o.does("log")
	first := regexp.MustCompile(fmt.Sprintf(`(?m)^\d.* the key +delete +%s/general/thread/%d#p%d$`, regexp.QuoteMeta(h.base), bad.ThreadNo, bad.No)).FindStringIndex(said)
	last := regexp.MustCompile(fmt.Sprintf(`(?m)^\d.* Asha +approve +%s/u/iitb/thread/%d#p%d$`, regexp.QuoteMeta(h.base), good.ThreadNo, good.No)).FindStringIndex(said)
	if first == nil || last == nil || first[0] > last[0] {
		t.Errorf("the log, want what the key deleted and then Asha's approve, each with the post's address:\n%s", said)
	}
	if strings.Contains(said, "newest") {
		t.Errorf("the log is whole, and says it is not:\n%s", said)
	}

	if said := o.does("remove", "ASHA"); !strings.Contains(said, "Asha is no longer a moderator") || !strings.Contains(said, "for "+kept) {
		t.Errorf("removing Asha said, want that her decisions stay for %s:\n%s", kept, said)
	}
	if status, _ := asha.queue(""); status != http.StatusUnauthorized {
		t.Errorf("Asha's browser once she is removed: status %d, want 401", status)
	}
	if said := o.does("list"); strings.Contains(said, "Asha") || !strings.Contains(said, "Ben") {
		t.Errorf("the list without Asha:\n%s", said)
	}
	if said := o.does("log"); !strings.Contains(said, "Asha") {
		t.Errorf("what Asha decided is gone from the log with her:\n%s", said)
	}
}

// days is a time the way the script and the guide write it.
func days(d time.Duration) string { return fmt.Sprintf("%d days", int(d.Hours()/24)) }

// The deploy guide tells whoever runs the site how long a post that was taken
// down can be put back, and how long it and what was decided are kept.
func TestTheDeployGuideSaysHowLongPostsAreKept(t *testing.T) {
	guide := strings.Join(strings.Fields(repositoryFile(t, "deploy/README.md")), " ")
	for _, want := range []string{
		"put it back for " + days(undoFor),
		"once it has been hidden for " + days(removedKeptFor),
		"The log goes back " + days(decisionsKeptFor),
	} {
		if !strings.Contains(guide, want) {
			t.Errorf("deploy/README.md does not say %q", want)
		}
	}
}

// A link and a sign-in are good for one host, so the script asks the site at the
// address visitors use. It has that from the load balancer's certificate, and
// where it cannot read one it stops, rather than take the site for one that has
// no domain.
func TestTheModeratorsScriptUsesTheSitesOwnDomain(t *testing.T) {
	h := modServer(t)
	srv := httptest.NewTLSServer(h.app.Routes())
	t.Cleanup(srv.Close)
	onDomain := func(t *testing.T) *operator {
		t.Helper()
		o := newOperator(t, "https://run-app.invalid")
		o.write("gcloud/services", "compute.googleapis.com\nrun.googleapis.com\n")
		o.write("home/ca.pem", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})))
		o.write("home/.curlrc", fmt.Sprintf("connect-to = \"example.com:443:%s\"\ncacert = \"%s\"\n",
			srv.Listener.Addr(), filepath.Join(o.dir, "home", "ca.pem")))
		return o
	}
	for name, certificates := range map[string]string{
		"both certificates":              "educhan-cert\texample.com\neduchan-cert-www\twww.example.com\n",
		"somebody else's as well":        "another\tanother.example\neduchan-cert\texample.com\n",
		"the www. one, the other's away": "educhan-cert-www\twww.example.com\n",
	} {
		t.Run(name, func(t *testing.T) {
			o := onDomain(t)
			o.write("gcloud/certificates", certificates)
			if page, _, _ := o.adds("Asha"); page != "https://example.com/mod" {
				t.Errorf("the link is to %s, want https://example.com/mod", page)
			}
			for _, host := range []string{"https://example.com", "https://www.example.com", "example.com"} {
				o.refuses(1, []string{"no such post: https://example.com/exam/thread/1#p2"}, "hide", host+"/exam/thread/1#p2")
			}
			o.refuses(1, []string{"run-app.invalid", "https://example.com"}, "hide", "https://run-app.invalid/exam/thread/1#p2")
		})
	}

	// "Nothing there" is an answer, and the site is then at its run.app address,
	// in whichever region it runs.
	o := newOperator(t, h.base)
	o.env = append(o.env, "SITE_REGION=europe-west1", "REGION=europe-west1")
	o.write("gcloud/services", "compute.googleapis.com\nrun.googleapis.com\n")
	o.write("gcloud/certificates", "another\tanother.example\n")
	if page, _, _ := o.adds("Asha"); page != h.base+"/mod" {
		t.Errorf("with no certificate of the script's the link is to %s, want %s/mod", page, h.base)
	}
	// The commands that it prints name that region too, or they would miss the site.
	at := h.address("exam", 1, 1)
	o.refuses(1, []string{"\n  REGION=europe-west1 bash deploy/moderators.sh the-project hide " + at + "\n"}, "delete", at)
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "unknown endpoint")
	}))
	t.Cleanup(old.Close)
	o.write("gcloud/url", old.URL+"\n")
	o.refuses(1, []string{"\n  git pull && REGION=europe-west1 bash deploy/first-deploy.sh the-project\n"}, "list")

	// "Could not read" is none.
	for unread, certificates := range map[string]string{
		"services":     "educhan-cert\texample.com\n",
		"certificates": "educhan-cert\texample.com\n",
		"url":          "another\tanother.example\n",
	} {
		o := newOperator(t, h.base)
		o.write("gcloud/services", "compute.googleapis.com\nrun.googleapis.com\n")
		o.write("gcloud/certificates", certificates)
		if err := os.Remove(filepath.Join(o.dir, "gcloud", unread)); err != nil {
			t.Fatal(err)
		}
		stdout, stderr, code := o.run("the-project", "list")
		if ran := o.programs(); code != 1 || stdout != "" || !strings.Contains(stderr, "Google refuses to say: "+unread) || !strings.Contains(stderr, "Could not find out the site's address") || strings.Contains(ran, "curl ") {
			t.Errorf("with %s unreadable the script ended with %d, having said:\n%s%s\nand run:\n%s", unread, code, stdout, stderr, ran)
		}
	}
}

// The log prints whatever was decided, in the site's own word for it, so a new
// kind of decision needs no change here, and says when it is not the whole of it.
func TestTheModeratorsScriptPrintsEveryKindOfDecision(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"actions":[
			{"at":"2026-12-24T20:04:05.678901Z","by":"Asha","action":"take_down","board":"u-iitb","thread_no":106,"post_no":108},
			{"at":"2026-12-24T03:00:00Z","by":"","action":"keep","board":"meta","thread_no":7,"post_no":7}
		],"total":501}`))
	}))
	t.Cleanup(srv.Close)
	want := "2026-12-25 01:34 IST  Asha     take down  " + srv.URL + "/u/iitb/thread/106#p108\n" +
		"2026-12-24 08:30 IST  the key  keep       " + srv.URL + "/meta/thread/7#p7\n" +
		"\nThese are the newest 2 of 501.\n"
	if said := newOperator(t, srv.URL).does("log"); said != want {
		t.Errorf("the log:\n%s\nwant:\n%s", said, want)
	}
}

// The link lets in whoever has it, and the key does everything, so neither goes
// where another person or program can read it: the link is on the screen once,
// and nothing else is anywhere. A post that was taken down is nobody's to copy, so
// its words are on the screen and nowhere else.
func TestTheModeratorsScriptKeepsItsSecrets(t *testing.T) {
	h := modServer(t)
	h.addBoard("notes")
	const words = "what nobody may copy"
	thread := h.createThread("notes", "", "", words)
	at := h.address("notes", thread.ThreadNo, thread.ThreadNo)
	o := newOperator(t, h.base)
	_, secret, said := o.adds("Asha")
	if n := strings.Count(said, secret); n != 1 {
		t.Errorf("the link is shown %d times, want once:\n%s", n, said)
	}
	leavesNothing := func(after string) {
		t.Helper()
		err := filepath.WalkDir(o.dir, func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || name == filepath.Join(o.dir, "gcloud", "key") {
				return err
			}
			body, err := os.ReadFile(name)
			for _, kept := range []string{testModKey, secret, words} {
				if strings.Contains(string(body), kept) {
					t.Errorf("after %s %q is in %s", after, kept, name)
				}
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	leavesNothing("add")
	o.typed = "yes\n"
	for _, args := range [][]string{
		{"list"}, {"log"}, {"remove", "Asha"},
		{"hide", at}, {"hidden"}, {"mark", at}, {"marked"}, {"unmark", at}, {"put-back", at}, {"hide", at}, {"delete", at},
	} {
		said += o.does(args...)
		leavesNothing(args[0])
	}
	if strings.Contains(said, testModKey) {
		t.Errorf("the script showed the key:\n%s", said)
	}
	if n := strings.Count(said, words); n != 4 {
		t.Errorf("the post's words are shown %d times, want 4: by hidden, mark, marked and delete:\n%s", n, said)
	}
	ran := o.programs()
	if !strings.Contains(ran, "curl ") || !strings.Contains(ran, "python3 ") {
		t.Fatalf("the script ran:\n%s\nwant its curl and python3 among them, or this test sees nothing", ran)
	}
	for what, value := range map[string]string{"the key": testModKey, "the link": secret, "what the post says": words} {
		if strings.Contains(ran, value) {
			t.Errorf("%s was an argument of a program the script ran:\n%s", what, ran)
		}
	}
}

// A name is a person's own, and may be anything the site takes for one.
func TestTheModeratorsScriptTakesANameAsItIs(t *testing.T) {
	h := modServer(t)
	o := newOperator(t, h.base)
	for _, tc := range []struct {
		typed []string
		name  string
		again string
	}{
		{[]string{"Asha Rao"}, "Asha Rao", "asha rao"},
		{[]string{"Asha", "Rao", "II"}, "Asha Rao II", "Asha  Rao  II"},
		{[]string{`D'Arcy "Dee" \n $HOME`}, `D'Arcy "Dee" \n $HOME`, `D'Arcy "Dee" \n $HOME`},
		{[]string{"आशा"}, "आशा", "आशा"},
		{[]string{"Zoë"}, "Zoë", "ZOË"},
		{[]string{"-X"}, "-X", "-x"},
		{[]string{"@moderators.sh"}, "@moderators.sh", "@moderators.sh"},
	} {
		if _, _, said := o.adds(tc.typed...); !strings.Contains(said, tc.name+" is now a moderator") {
			t.Errorf("adding %q said:\n%s", tc.typed, said)
		}
		if line := lineWith(t, o.does("list"), tc.name); !strings.Contains(line, "has a link") {
			t.Errorf("%q on the list: %q", tc.name, line)
		}
		if said := o.does("remove", tc.again); !strings.Contains(said, tc.name+" is no longer a moderator") {
			t.Errorf("removing %q said:\n%s", tc.again, said)
		}
	}
}

// A database that knows no capitals but A to Z takes Zoë and ZOË for two people,
// and the script removes the one it is told to, or neither.
func TestTheModeratorsScriptRemovesTheOneItIsTold(t *testing.T) {
	var removed []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			removed = append(removed, r.URL.Path)
			_, _ = w.Write([]byte(`{"id":7,"name":"Zoë","removed":true}`))
			return
		}
		_, _ = w.Write([]byte(`{"moderators":[{"id":3,"name":"ZOË","browsers":1},{"id":7,"name":"Zoë","browsers":1}]}`))
	}))
	t.Cleanup(srv.Close)
	o := newOperator(t, srv.URL)
	if said := o.does("remove", "Zoë"); !strings.Contains(said, "Zoë is no longer a moderator") || !slices.Equal(removed, []string{"/api/moderators/7"}) {
		t.Errorf("removing Zoë asked for %q and said:\n%s", removed, said)
	}
	if stdout, stderr, code := o.run("the-project", "remove", "zoë"); code != 1 || stdout != "" || !strings.Contains(stderr, "ZOË, Zoë") || len(removed) != 1 {
		t.Errorf("removing zoë ended with %d, asked for %q and said:\n%s%s", code, removed, stdout, stderr)
	}
}

// Whatever goes wrong, the script says what in words, and does nothing else.
func TestTheModeratorsScriptSaysWhatIsWrong(t *testing.T) {
	h := modServer(t)
	answers := func(status int, body string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	gone := httptest.NewServer(nil)
	gone.Close()
	// Where a redirect leads to, the key must not go.
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the script followed a redirect to %s, with the key %q", r.URL, r.Header.Get("X-Mod-Key"))
	}))
	t.Cleanup(elsewhere.Close)
	moved := httptest.NewServer(http.RedirectHandler(elsewhere.URL, http.StatusMovedPermanently))
	t.Cleanup(moved.Close)
	h.makeLink("Asha")
	h.makeLink("Ben")

	for name, tc := range map[string]struct {
		url    string
		key    string
		args   []string
		reason []string
	}{
		"a name too long":             {args: []string{"add", strings.Repeat("a", 41)}, reason: []string{"1 to 40 characters"}},
		"nobody of that name":         {args: []string{"remove", "Ash"}, reason: []string{`"Ash"`, "Asha", "Ben"}},
		"the wrong key":               {key: "wrong", args: []string{"list"}, reason: []string{"moderation key", "deploy/first-deploy.sh"}},
		"the wrong key to remove":     {key: "wrong", args: []string{"remove", "Asha"}, reason: []string{"moderation key", "deploy/first-deploy.sh"}},
		"no key to read":              {key: "none", args: []string{"list"}, reason: []string{"educhan-mod-key", "the-project"}},
		"a site that is not there":    {url: gone.URL, args: []string{"list"}, reason: []string{"curl: (", gone.URL + " did not answer"}},
		"a release before the page":   {url: answers(404, `{"error":"unknown endpoint"}`), args: []string{"add", "Chitra"}, reason: []string{"older", "deploy/first-deploy.sh"}},
		"a site that is not educhan":  {url: answers(200, "<!DOCTYPE html>"), args: []string{"list"}, reason: []string{"not educhan"}},
		"a site in trouble":           {url: answers(500, `{"error":"could not list moderators"}`), args: []string{"list"}, reason: []string{"500", "could not list moderators"}},
		"a load balancer in trouble":  {url: answers(502, "<html>Bad Gateway</html>"), args: []string{"log"}, reason: []string{"502"}},
		"something in the way":        {url: answers(409, `{"error":"a reason"}`), args: []string{"add", "Chitra"}, reason: []string{"409: a reason"}},
		"too many requests at once":   {url: answers(429, "Too Many Requests"), args: []string{"log"}, reason: []string{"429"}},
		"an address that moved on":    {url: moved.URL, args: []string{"list"}, reason: []string{"301"}},
		"half an answer":              {url: answers(200, `{"moderators":[`), args: []string{"list"}, reason: []string{"not educhan"}},
		"an answer to something else": {url: answers(200, `{"threads":[]}`), args: []string{"add", "Chitra"}, reason: []string{"not educhan"}},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOperator(t, h.base)
			if tc.url != "" {
				o.write("gcloud/url", tc.url+"\n")
			}
			switch tc.key {
			case "":
			case "none":
				if err := os.Remove(filepath.Join(o.dir, "gcloud", "key")); err != nil {
					t.Fatal(err)
				}
			default:
				o.write("gcloud/key", tc.key+"\n")
			}
			stdout, stderr, code := o.run(append([]string{"the-project"}, tc.args...)...)
			if code != 1 || stdout != "" {
				t.Errorf("the script ended with %d, want 1, and said:\n%s", code, stdout)
			}
			for _, reason := range tc.reason {
				if !strings.Contains(stderr, reason) {
					t.Errorf("the script complained:\n%s\nwant %q in that", stderr, reason)
				}
			}
			if strings.Contains(stderr, "Traceback") || strings.Contains(stderr, testModKey) {
				t.Errorf("the script complained:\n%s\nwant words, and never the key", stderr)
			}
		})
	}

	// None of that changed who the moderators are.
	said := newOperator(t, h.base).does("list")
	lineWith(t, said, "Asha")
	lineWith(t, said, "Ben")
	if strings.Contains(said, "Chitra") {
		t.Errorf("a run that failed added a moderator:\n%s", said)
	}

	// deleting is the site, but for what it answers a removal.
	deleting := func(status int) *operator {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodDelete {
				writeError(w, status, "a reason")
				return
			}
			h.app.Routes().ServeHTTP(w, r)
		}))
		t.Cleanup(srv.Close)
		return newOperator(t, srv.URL)
	}
	// A moderator that somebody else removed a moment before is as removed as
	// they were to be.
	if said := deleting(http.StatusNotFound).does("remove", "Asha"); !strings.Contains(said, "Asha is no longer a moderator") {
		t.Errorf("removing a moderator who had just been removed said:\n%s", said)
	}
	// One that the site could not remove is still there, and must not be said to
	// be gone.
	stdout, stderr, code := deleting(http.StatusInternalServerError).run("the-project", "remove", "Asha")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "answered 500: a reason") {
		t.Errorf("a removal that failed ended with %d, having said:\n%s%s", code, stdout, stderr)
	}
}

// The guide's commands start in the folder above. The scripts work where they are
// as well.
func TestTheScriptsRunInTheirOwnFolder(t *testing.T) {
	o := newOperator(t, modServer(t).base)
	for _, script := range []string{"moderators.sh", "communities.sh"} {
		cmd := exec.Command(o.bash, script, "the-project", "list")
		cmd.Dir, cmd.Env = o.dir, o.env
		if said, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("bash %s in its own folder: %v\n%s", script, err, said)
		}
	}
}

// Told something it does not know, the script says how it is used, and asks
// nobody anything.
func TestTheModeratorsScriptSaysHowItIsUsed(t *testing.T) {
	o := newOperator(t, "https://run-app.invalid")
	for _, args := range [][]string{
		nil, {"the-project"}, {"add", "Asha"}, {"list"}, {"the-project", "erase", "Asha"},
		{"the-project", "add"}, {"the-project", "add", ""}, {"the-project", "remove"},
		{"the-project", "list", "Asha"}, {"the-project", "log", "Asha"}, {"--help"}, {"", "list"},
		{"the-project", "hide"}, {"the-project", "put-back"}, {"the-project", "hidden", "Asha"},
		{"the-project", "mark"}, {"the-project", "unmark"}, {"the-project", "marked", "Asha"},
		{"the-project", "delete"}, {"the-project", "delete", ""}, {"hide", "https://run-app.invalid/exam/thread/1#p1"},
	} {
		stdout, stderr, code := o.run(args...)
		if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "usage: bash deploy/moderators.sh PROJECT_ID ") {
			t.Errorf("moderators.sh %q ended with %d, having said:\n%s%s", args, code, stdout, stderr)
		}
		if ran := o.programs(); ran != "" {
			t.Errorf("moderators.sh %q ran:\n%s", args, ran)
		}
	}
	_, usage, _ := o.run()
	for _, action := range []string{
		"add NAME", "list", "remove NAME", "log",
		"hide ADDRESS", "put-back ADDRESS", "hidden", "mark ADDRESS", "unmark ADDRESS", "marked", "delete ADDRESS",
	} {
		if !slices.ContainsFunc(strings.Split(usage, "\n"), func(line string) bool {
			return strings.Contains(line, "PROJECT_ID "+action)
		}) {
			t.Errorf("the usage does not say %q:\n%s", action, usage)
		}
	}
}
