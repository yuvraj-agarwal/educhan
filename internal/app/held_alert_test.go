package app

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/token"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// deploy/first-deploy.sh can have Google Cloud email a moderator when a post
// is held (deploy/README.md section 2.11). The alert goes by the line that the
// request leaves in the log. Were the app to log something else, the filter
// would match nothing, and nobody would be told: not of the threat that is
// waiting, and not that the alert is dead. So these tests hold the filter and
// the app together.

// heldAlertTerm is one comparison of the alert's log filter.
type heldAlertTerm struct{ field, op, value string }

// heldAlertFilter reads the alert's log filter from first-deploy.sh. It is the
// part that every alert on the log has, with this one's own in place of $2.
func heldAlertFilter(t *testing.T) []heldAlertTerm {
	t.Helper()
	script := repositoryFile(t, "deploy/first-deploy.sh")
	shared := regexp.MustCompile(`conditionMatchedLog:\n +filter: >-\n((?: +.*\n)+?)[a-zA-Z]`).FindStringSubmatch(script)
	own := regexp.MustCompile(`\n +alert_policy held-posts "[^"]+" "\$\(when_logged "[^"]+" \\\n +'([^']+)'\)"`).FindStringSubmatch(script)
	if shared == nil || own == nil {
		t.Fatal("deploy/first-deploy.sh has no log filter for the held-post alert that this test can read")
	}
	filter := strings.NewReplacer("${SERVICE}", "educhan", "$2", own[1]).
		Replace(strings.Join(strings.Fields(shared[1]), " "))
	comparison := regexp.MustCompile(`^([A-Za-z_.]+)(!=|=)("[^"]*"|\d+)$`)
	var terms []heldAlertTerm
	for _, term := range strings.Split(filter, " AND ") {
		m := comparison.FindStringSubmatch(term)
		if m == nil {
			t.Fatalf("this test cannot read %q in the held-post alert's filter", term)
		}
		terms = append(terms, heldAlertTerm{m[1], m[2], strings.Trim(m[3], `"`)})
	}
	return terms
}

// heldAlertGoesOut reports whether the filter matches a line of the app's log,
// as Cloud Logging holds one: Cloud Run puts a line of JSON in jsonPayload, and
// names the service on the entry's resource.
func heldAlertGoesOut(t *testing.T, filter []heldAlertTerm, line string) bool {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal([]byte(line), &payload); err != nil {
		t.Fatalf("log line %q: %v", line, err)
	}
	entry := map[string]any{
		"resource": map[string]any{
			"type":   "cloud_run_revision",
			"labels": map[string]any{"service_name": "educhan"},
		},
		"jsonPayload": payload,
	}
	matched := true
	for _, term := range filter {
		var at any = entry
		for _, key := range strings.Split(term.field, ".") {
			fields, _ := at.(map[string]any)
			value, ok := fields[key]
			if !ok {
				t.Fatalf("the held-post alert's filter reads %s, which the app's log line has not got: %s", term.field, line)
			}
			at = value
		}
		if (fmt.Sprint(at) == term.value) != (term.op == "=") {
			matched = false
		}
	}
	return matched
}

func TestHeldPostAlertGoesOutForHeldPostsAlone(t *testing.T) {
	filter := heldAlertFilter(t)

	var logs syncBuffer
	h := testServerLogging(t, func(cfg *Config) {
		cfg.ModKey = testModKey
		cfg.VerifySecret = "test-verification-secret"
		cfg.VerifyCodeTTL = defaultVerifyCodeTTL
		cfg.VerifyCredentialTTL = defaultVerifyCredentialTTL
		cfg.Sender = &captureSender{}
	}, &logs)
	h.addBoard("alert")
	thread := h.createThread("alert", "", "", "op")
	reply := repliesPath("alert", thread.ThreadNo)

	for _, tc := range []struct {
		what   string
		path   string
		body   map[string]any
		status int
		email  bool
	}{
		{"a held thread", threadsPath("alert"), map[string]any{"body": "i will bring a gun to school"}, http.StatusAccepted, true},
		{"a held reply", reply, map[string]any{"body": "asl? we should talk privately"}, http.StatusAccepted, true},
		{"a held reply, by the thread's id", fmt.Sprintf("/api/threads/%d/posts", h.threadID("alert", thread.ThreadNo)),
			map[string]any{"body": "go die"}, http.StatusAccepted, true},
		{"a published thread", threadsPath("alert"), map[string]any{"body": "hello"}, http.StatusCreated, false},
		{"a published reply", reply, map[string]any{"body": "hello"}, http.StatusCreated, false},
		{"a refused reply", reply, map[string]any{"body": "call 9876543210"}, http.StatusUnprocessableEntity, false},
		{"a request for a badge code", "/api/verify/request",
			map[string]any{"email": "madeup.ana@iitb.ac.in", "adult": true}, http.StatusAccepted, false},
	} {
		before := len(logs.String())
		if status, out := h.postJSON(tc.path, tc.body); status != tc.status {
			t.Fatalf("%s: status %d (%v), want %d", tc.what, status, out, tc.status)
		}
		var lines []string
		for _, line := range strings.Split(logs.String()[before:], "\n") {
			if strings.Contains(line, `"msg":"request"`) {
				lines = append(lines, line)
			}
		}
		if len(lines) != 1 {
			t.Fatalf("%s left %d request lines in the log, want 1: %q", tc.what, len(lines), lines)
		}
		if got := heldAlertGoesOut(t, filter, lines[0]); got != tc.email {
			t.Errorf("%s: an email goes out = %v, want %v, by the line %s", tc.what, got, tc.email, lines[0])
		}
	}

	// Reading the queue and deciding a post are a moderator's own requests.
	before := len(logs.String())
	for _, p := range h.heldQueue() {
		h.approve("alert", p.ThreadNo, p.No)
	}
	for _, line := range strings.Split(strings.TrimSpace(logs.String()[before:]), "\n") {
		if strings.Contains(line, `"msg":"request"`) && heldAlertGoesOut(t, filter, line) {
			t.Errorf("an email goes out for a moderator's own request: %s", line)
		}
	}
}

// The filter takes every POST answered 202 for a held post, but for the paths
// it leaves out. So a new handler that answers 202 and holds no post would send
// an email for each of its requests, and use up the twenty that Google sends in
// a day.
func TestHeldPostAlertKnowsEveryHandlerThatAnswers202(t *testing.T) {
	got := funcsReferencing(t, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			return n.Sel.Name == "StatusAccepted"
		case *ast.BasicLit:
			return n.Kind == token.INT && n.Value == "202"
		}
		return false
	})
	want := []string{"createPost", "handleCreateThread", "handleVerifyRequest"}
	if !slices.Equal(got, want) {
		t.Errorf("functions that answer 202 = %v, want exactly %v\n"+
			"The email alert for held posts takes every POST answered 202 for one, but for the paths that its filter "+
			"leaves out. If the new one holds no post, leave its path out of the filter in deploy/first-deploy.sh, "+
			"add its request to TestHeldPostAlertGoesOutForHeldPostsAlone, and only then name it here.", got, want)
	}
}

// The email has none of the post's words, so its links are what a moderator has
// to go on. The first opens the page where the held posts are, and a wrong
// address there would cost somebody who was just told of a threat the time to
// find the right one.
func TestHeldPostAlertOpensTheModeratorsPage(t *testing.T) {
	script := repositoryFile(t, "deploy/first-deploy.sh")
	link := regexp.MustCompile(`page="https://\$\{DOMAIN\}(/[^"]*)"`).FindStringSubmatch(script)
	words := regexp.MustCompile(`page="the site's address, with (/\S*) after it"`).FindStringSubmatch(script)
	if link == nil || words == nil {
		t.Fatal("deploy/first-deploy.sh has no moderators' page in the held-post alert's email that this test can read")
	}
	if words[1] != link[1] {
		t.Errorf("the held-post alert's email gives the moderators' page as %s with a domain, and as %s without one", link[1], words[1])
	}
	rec := httptest.NewRecorder()
	(&App{log: slog.New(slog.NewTextHandler(io.Discard, nil))}).Routes().
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, link[1], nil))
	if rec.Code != http.StatusOK || rec.Body.String() != modPageFile(t, "mod.html") {
		t.Errorf("the held-post alert's email links to %s, which answers %d and not with the moderators' page: %.60q",
			link[1], rec.Code, rec.Body.String())
	}
}

// Each alert's email links to a section of the deploy guide. The held posts' says
// what to do about a post that could be real, and how to read the held posts with
// the moderation key. The one about a flood says how to tell a crowd from an
// attack, and how to close the site and open it again.
func TestAlertEmailsLinkToTheGuide(t *testing.T) {
	script := repositoryFile(t, "deploy/first-deploy.sh")
	var sections []string
	for _, link := range regexp.MustCompile(`https://github\.com/yuvraj-agarwal/educhan/blob/main/(\S+)#(\S+)`).FindAllStringSubmatch(script, -1) {
		sections = append(sections, link[2])
		// A heading's anchor on GitHub: lower case, punctuation gone, a hyphen for a space.
		var anchors []string
		for _, heading := range regexp.MustCompile(`(?m)^#+ (.+)$`).FindAllStringSubmatch(repositoryFile(t, link[1]), -1) {
			anchor := regexp.MustCompile(`[^a-z0-9 _-]`).ReplaceAllString(strings.ToLower(heading[1]), "")
			anchors = append(anchors, strings.ReplaceAll(anchor, " ", "-"))
		}
		if !slices.Contains(anchors, link[2]) {
			t.Errorf("an alert's email links to %s#%s, and no heading there has that anchor", link[1], link[2])
		}
	}
	if want := []string{"211-held-posts", "213-when-the-site-is-flooded"}; !slices.Equal(sections, want) {
		t.Errorf("the alerts' emails link to the sections %v, want %v", sections, want)
	}
}

// Both the script and the guide give a command that logs a line like a held
// post's, to see an email arrive. A line that the filter does not match would
// have the operator take an alert that works for a broken one. So would one that
// Cloud Logging refuses: it asks for every label that the resource's type has.
func TestHeldPostAlertAnswersToItsTestLine(t *testing.T) {
	filter := heldAlertFilter(t)
	command := regexp.MustCompile(`gcloud logging write educhan-alert-test '([^']+)' \\+\n` +
		` +--payload-type=json --monitored-resource-type=cloud_run_revision \\+\n` +
		` +--monitored-resource-labels=(\S+)\n`)
	labels := []string{"configuration_name", "location", "project_id", "revision_name", "service_name"}
	for _, name := range []string{"deploy/first-deploy.sh", "deploy/README.md"} {
		m := command.FindStringSubmatch(repositoryFile(t, name))
		if m == nil {
			t.Errorf("%s has no command that this test can read to try the held-post alert with", name)
			continue
		}
		if !heldAlertGoesOut(t, filter, m[1]) {
			t.Errorf("%s tries the held-post alert with a line that its filter does not match: %s", name, m[1])
		}
		var given []string
		for _, label := range strings.Split(m[2], ",") {
			key, value, _ := strings.Cut(label, "=")
			given = append(given, key)
			if key == "service_name" && value != "educhan" && value != "${SERVICE}" {
				t.Errorf("%s tries the held-post alert for the service %s", name, value)
			}
		}
		slices.Sort(given)
		if !slices.Equal(given, labels) {
			t.Errorf("%s tries the held-post alert with the labels %v, want all of a Cloud Run revision's: %v", name, given, labels)
		}
	}
}
