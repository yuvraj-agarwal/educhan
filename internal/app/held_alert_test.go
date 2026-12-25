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

// deploy/first-deploy.sh can have Google Cloud email a moderator when a post is
// held, and when a reader's report is urgent (deploy/README.md section 2.11).
// Each of the two alerts goes by a line that the app leaves in the log. Were the
// app to log something else, the filter would match nothing, and nobody would be
// told: not of the threat that is waiting, and not that the alert is dead. So
// these tests hold the filters and the app together. The script's third alert, for
// a flood of traffic, goes by what Cloud Run counts and needs nothing of the app.

// The labels by which the script knows the two alerts that go by the log.
const (
	heldPostAlert     = "held-posts"
	urgentReportAlert = "urgent-reports"
)

// alertInScript is one alert as first-deploy.sh sets it up: the log filter it
// goes by, and the text of its email.
type alertInScript struct {
	filter []alertTerm
	email  string
}

// alertTerm is one comparison of an alert's log filter.
type alertTerm struct{ field, op, value string }

// scriptAlert reads the alert with this label from first-deploy.sh. Its filter
// is the part that both alerts have, with the alert's own in place of $2.
func scriptAlert(t *testing.T, label string) alertInScript {
	t.Helper()
	script := repositoryFile(t, "deploy/first-deploy.sh")
	shared := regexp.MustCompile(`conditionMatchedLog:\n +filter: >-\n((?: +.*\n)+?)[a-zA-Z]`).FindStringSubmatch(script)
	own := regexp.MustCompile(`\n +alert_policy ` + label + ` "[^"]+" "\$\(when_logged "[^"]+" \\\n +'([^']+)'\)" \\\n` +
		` +<<EOF \|\| failed=1\n((?:.*\n)+?)EOF\n`).FindStringSubmatch(script)
	if shared == nil || own == nil {
		t.Fatalf("deploy/first-deploy.sh has no alert %s that this test can read", label)
	}
	filter := strings.NewReplacer("${SERVICE}", "educhan", "$2", own[1]).
		Replace(strings.Join(strings.Fields(shared[1]), " "))
	comparison := regexp.MustCompile(`^([A-Za-z_.]+)(!=|=)("[^"]*"|\d+|true|false)$`)
	alert := alertInScript{email: own[2]}
	for _, term := range strings.Split(filter, " AND ") {
		m := comparison.FindStringSubmatch(term)
		if m == nil {
			t.Fatalf("this test cannot read %q in the filter of the alert %s", term, label)
		}
		alert.filter = append(alert.filter, alertTerm{m[1], m[2], strings.Trim(m[3], `"`)})
	}
	return alert
}

// goesOut reports whether the alert's filter matches a line of the app's log, as
// Cloud Logging holds one: Cloud Run puts a line of JSON in jsonPayload, and
// names the service on the entry's resource. A comparison with a field that the
// line has not got never matches there, whether it is = or !=.
func (a alertInScript) goesOut(t *testing.T, line string) bool {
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
	for _, term := range a.filter {
		var at any = entry
		for _, key := range strings.Split(term.field, ".") {
			fields, _ := at.(map[string]any)
			value, ok := fields[key]
			if !ok {
				return false
			}
			at = value
		}
		if (fmt.Sprint(at) == term.value) != (term.op == "=") {
			return false
		}
	}
	return true
}

// logLines is what the app has logged since the log was this long.
func logLines(logs *syncBuffer, since int) []string {
	return strings.FieldsFunc(logs.String()[since:], func(r rune) bool { return r == '\n' })
}

func TestHeldPostAlertGoesOutForHeldPostsAlone(t *testing.T) {
	held, urgent := scriptAlert(t, heldPostAlert), scriptAlert(t, urgentReportAlert)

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
		emails := 0
		lines := logLines(&logs, before)
		for _, line := range lines {
			if held.goesOut(t, line) {
				emails++
			}
			if urgent.goesOut(t, line) {
				t.Errorf("%s: the email about an urgent report goes out, by the line %s", tc.what, line)
			}
		}
		want := 0
		if tc.email {
			want = 1
		}
		if emails != want {
			t.Errorf("%s: %d lines have an email go out, want %d of %q, by the filter %v", tc.what, emails, want, lines, held.filter)
		}
	}

	// Reading the queue and deciding a post are a moderator's own requests.
	before := len(logs.String())
	for _, p := range h.heldQueue() {
		h.approve("alert", p.ThreadNo, p.No)
	}
	for _, line := range logLines(&logs, before) {
		if held.goesOut(t, line) || urgent.goesOut(t, line) {
			t.Errorf("an email goes out for a moderator's own request: %s", line)
		}
	}
}

// The line that the other alert goes by says only that an urgent report came. So
// its email says what a reader can have meant, and exactly the reasons that it
// names have it go out: once for a post and a reason, however many report it.
func TestUrgentReportAlertGoesOutForUrgentReportsAlone(t *testing.T) {
	held, urgent := scriptAlert(t, heldPostAlert), scriptAlert(t, urgentReportAlert)
	named := map[string]string{
		"child_abuse": "child abuse",
		"threat":      "a threat",
		"self_harm":   "somebody may hurt or kill themselves",
		"about_me":    "the post is about them",
	}
	email := strings.Join(strings.Fields(urgent.email), " ")
	for category, words := range named {
		if !strings.Contains(email, words) {
			t.Errorf("the email about an urgent report does not say %q, for the reason %s:\n%s", words, category, urgent.email)
		}
	}

	var logs syncBuffer
	h := testServerLogging(t, nil, &logs)
	h.addBoard("alert")
	thread := h.createThread("alert", "", "", "op")
	for _, category := range reportCategories {
		post := h.reply("alert", thread.ThreadNo, "", "a reply for "+category, false)
		before, emails, want := len(logs.String()), 0, 0
		h.reported("alert", post.No, category)
		h.report("alert", post.No, category) // of a post that the first one may have hidden
		lines := logLines(&logs, before)
		for _, line := range lines {
			if urgent.goesOut(t, line) {
				emails++
			}
			if held.goesOut(t, line) {
				t.Errorf("a report for %s: the email about a held post goes out, by the line %s", category, line)
			}
		}
		if named[category] != "" {
			want = 1
		}
		if emails != want {
			t.Errorf("two reports for %s: %d lines have an email go out, want %d of %q, by the filter %v", category, emails, want, lines, urgent.filter)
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

// The emails have none of a post's words, so their links are what a moderator
// has to go on. The first opens the page where the posts are, and a wrong address
// there would cost somebody who was just told of a threat the time to find the
// right one.
func TestTheAlertsOpenTheModeratorsPage(t *testing.T) {
	script := repositoryFile(t, "deploy/first-deploy.sh")
	link := regexp.MustCompile(`page="https://\$\{DOMAIN\}(/[^"]*)"`).FindStringSubmatch(script)
	words := regexp.MustCompile(`page="the site's address, with (/\S*) after it"`).FindStringSubmatch(script)
	if link == nil || words == nil {
		t.Fatal("deploy/first-deploy.sh has no moderators' page for the alerts' emails that this test can read")
	}
	if words[1] != link[1] {
		t.Errorf("the alerts' emails give the moderators' page as %s with a domain, and as %s without one", link[1], words[1])
	}
	for _, label := range []string{heldPostAlert, urgentReportAlert} {
		if email := scriptAlert(t, label).email; !strings.Contains(email, "\n${page}\n") {
			t.Errorf("the email of the alert %s does not give the moderators' page:\n%s", label, email)
		}
	}
	rec := httptest.NewRecorder()
	(&App{log: slog.New(slog.NewTextHandler(io.Discard, nil))}).Routes().
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, link[1], nil))
	if rec.Code != http.StatusOK || rec.Body.String() != modPageFile(t, "mod.html") {
		t.Errorf("the alerts' emails link to %s, which answers %d and not with the moderators' page: %.60q",
			link[1], rec.Code, rec.Body.String())
	}
}

// Each alert's email links to a section of the deploy guide. The one for held and
// reported posts says what to do about a post that could be real, and how to read
// them with the moderation key. The one about a flood says how to tell a crowd from
// an attack, and how to close the site and open it again.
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
	if want := []string{"211-held-posts", "211-held-posts", "213-when-the-site-is-flooded"}; !slices.Equal(sections, want) {
		t.Errorf("the alerts' emails link to the sections %v, want %v", sections, want)
	}
}

// Both the script and the guide give a command that logs a line like a held
// post's and one like an urgent report's, to see both emails arrive. A line that
// its alert does not match would have the operator take an alert that works for a
// broken one. So would one that Cloud Logging refuses: it asks for every label
// that the resource's type has.
func TestTheAlertsAnswerToTheirTestLines(t *testing.T) {
	held, urgent := scriptAlert(t, heldPostAlert), scriptAlert(t, urgentReportAlert)
	command := regexp.MustCompile(`for line in '([^']+)' \\+\n +'([^']+)'; do\n` +
		` +gcloud logging write educhan-alert-test "\\?\$line" \\+\n` +
		` +--payload-type=json --monitored-resource-type=cloud_run_revision \\+\n` +
		` +--monitored-resource-labels=(\S+)\n`)
	labels := []string{"configuration_name", "location", "project_id", "revision_name", "service_name"}
	for _, name := range []string{"deploy/first-deploy.sh", "deploy/README.md"} {
		m := command.FindStringSubmatch(repositoryFile(t, name))
		if m == nil {
			t.Errorf("%s has no command that this test can read to try the alerts with", name)
			continue
		}
		for _, tc := range []struct {
			what  string
			line  string
			alert alertInScript
			other alertInScript
		}{
			{"the held-post alert", m[1], held, urgent},
			{"the urgent-report alert", m[2], urgent, held},
		} {
			if !tc.alert.goesOut(t, tc.line) {
				t.Errorf("%s tries %s with a line that its filter does not match: %s", name, tc.what, tc.line)
			}
			if tc.other.goesOut(t, tc.line) {
				t.Errorf("%s tries %s with a line that sends the other email too: %s", name, tc.what, tc.line)
			}
		}
		var given []string
		for _, label := range strings.Split(m[3], ",") {
			key, value, _ := strings.Cut(label, "=")
			given = append(given, key)
			if key == "service_name" && value != "educhan" && value != "${SERVICE}" {
				t.Errorf("%s tries the alerts for the service %s", name, value)
			}
		}
		slices.Sort(given)
		if !slices.Equal(given, labels) {
			t.Errorf("%s tries the alerts with the labels %v, want all of a Cloud Run revision's: %v", name, given, labels)
		}
	}
}
