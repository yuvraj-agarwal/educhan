package app

import (
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// legalPage is the source of a static page, by the name it is served under.
func legalPage(t *testing.T, name string) string {
	t.Helper()
	body, err := fs.ReadFile(webFS(), name+".html")
	if err != nil {
		t.Fatalf("reading %s.html: %v", name, err)
	}
	return string(body)
}

// pageText is a page's words as a reader meets them: no tags, one space between
// words.
func pageText(page string) string {
	return strings.Join(strings.Fields(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(page, " ")), " ")
}

// sorted is the distinct values of list, in order.
func sorted(list []string) []string {
	list = slices.Clone(list)
	slices.Sort(list)
	return slices.Compact(list)
}

// The privacy policy and the contact page have to be readable by anyone: before
// the age screen is answered, and with JavaScript off. So they are documents of
// their own with no script, not views of the app.
func TestLegalPagesAreDocumentsWithoutScript(t *testing.T) {
	routes := (&App{log: slog.New(slog.NewTextHandler(io.Discard, nil))}).Routes()
	for _, name := range staticPages {
		page := legalPage(t, name)
		if strings.Contains(strings.ToLower(page), "<script") {
			t.Errorf("%s.html has a script; it has to read the same with JavaScript off", name)
		}
		for _, path := range []string{"/" + name, "/" + name + "/"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Accept", "text/html,application/xhtml+xml")
			rec := httptest.NewRecorder()
			routes.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("GET %s: status = %d, want 200", path, rec.Code)
			}
			if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
				t.Errorf("GET %s: content type = %q, want text/html", path, ct)
			}
			if rec.Body.String() != page {
				t.Errorf("GET %s did not answer with %s.html: %.80q", path, name, rec.Body.String())
			}
			if rec.Header().Get("Content-Security-Policy") == "" {
				t.Errorf("GET %s went out without its CSP", path)
			}
		}
		if !reservedBoardSlugs[name] {
			t.Errorf("%q is a page but not a reserved board slug; a board could hide behind it", name)
		}
	}
}

// Every page of the site leads to both documents, the app's shell included, which
// is what India's IT Rules mean by publishing them prominently: on the home page
// or one step from it. app.js leaves those links to the browser; if it took one,
// the reader would get the not-found view.
func TestEveryPageLinksToTheLegalPages(t *testing.T) {
	pages := map[string]string{"index": legalPage(t, "index")}
	for _, name := range staticPages {
		pages[name] = legalPage(t, name)
	}
	for name, page := range pages {
		_, footer, ok := strings.Cut(page, `<footer class="site-footer">`)
		if !ok {
			t.Fatalf("%s.html has no footer", name)
		}
		for _, href := range []string{"/rules", "/faq", "/privacy", "/contact"} {
			if !strings.Contains(footer, `<a href="`+href+`"`) {
				t.Errorf("the footer of %s.html does not link to %s", name, href)
			}
		}
		if !strings.Contains(pageText(footer), "Grievance Officer") {
			t.Errorf("the footer of %s.html does not name the Grievance Officer", name)
		}
	}

	script := appScript(t)
	list := regexp.MustCompile(`const STATIC_PATHS = new Set\(\[(.*?)\]\);`).FindStringSubmatch(script)
	if list == nil {
		t.Fatal("app.js has no STATIC_PATHS set; this test reads it")
	}
	var client, server []string
	for _, m := range regexp.MustCompile(`"([^"]*)"`).FindAllStringSubmatch(list[1], -1) {
		client = append(client, m[1])
	}
	for _, name := range staticPages {
		server = append(server, "/"+name)
	}
	if !slices.Equal(sorted(client), sorted(server)) {
		t.Errorf("STATIC_PATHS is %v and staticPages gives %v; the two have to agree", client, server)
	}
	if !strings.Contains(script, "if (!isInternalLink(anchor) || STATIC_PATHS.has(anchor.pathname)) {") {
		t.Error("the click handler no longer leaves links to STATIC_PATHS to the browser")
	}
	// The age screen makes the footer under it impossible to reach, and somebody
	// with a complaint should not have to answer it first.
	for _, href := range []string{"/privacy", "/contact"} {
		if !strings.Contains(jsFunction(t, script, "ageQuestionHTML"), `<a href="`+href+`">`) {
			t.Errorf("the age screen's question does not link to %s", href)
		}
	}
	if !strings.Contains(jsFunction(t, script, "ageAgreeHTML"), `<a href="/privacy">`) {
		t.Error("the age screen's last step does not link to the privacy policy")
	}
}

// The policy lists what the site puts in a reader's browser, by name. A key or a
// cookie added to the code without a row there makes the policy false, and so does
// a row for one that is gone.
func TestPrivacyPolicyListsWhatTheBrowserKeeps(t *testing.T) {
	policy := legalPage(t, "privacy")

	// A name for other tabs to listen on (BroadcastChannel), which stores nothing.
	notStored := []string{"educhan:forget-browser"}

	var stored []string
	err := fs.WalkDir(webFS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path+"/" == vendorDir {
			return fs.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".js") {
			return nil
		}
		body, err := fs.ReadFile(webFS(), path)
		if err != nil {
			return err
		}
		code := withoutComments(string(body))
		for _, m := range regexp.MustCompile("[\"'`](educhan:[a-z0-9:-]+)").FindAllStringSubmatch(code, -1) {
			if !slices.Contains(notStored, m[1]) {
				stored = append(stored, m[1])
			}
		}
		// Storage under any other name, or of another kind, would slip past the
		// search above.
		if m := regexp.MustCompile(`localStorage\.setItem\(\s*["'` + "`" + `]`).FindString(code); m != "" {
			t.Errorf("%s stores under a name written in the call (%q); name it in a constant that starts with educhan:", path, m)
		}
		if m := regexp.MustCompile(`\b(?:sessionStorage|indexedDB|cookieStore|document\.cookie|caches\.open)\b`).FindString(code); m != "" {
			t.Errorf("%s uses %s; the privacy policy says nothing about it, and neither does this test", path, m)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking web assets: %v", err)
	}
	if len(stored) == 0 {
		t.Fatal("found no storage keys in the site's scripts; this test reads them")
	}
	var listed []string
	for _, m := range regexp.MustCompile(`<code>(educhan:[a-z0-9:-]+)</code>`).FindAllStringSubmatch(policy, -1) {
		listed = append(listed, m[1])
	}
	if got, want := sorted(listed), sorted(stored); !slices.Equal(got, want) {
		t.Errorf("privacy.html lists the browser keys %v, and the site stores %v", got, want)
	}

	var cookies []string
	for _, file := range goSources(t) {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		// Every cookie's name is a constant called something with "cookie" in it, and
		// starts with educhan_, which a cookie's path does not.
		for _, m := range regexp.MustCompile(`(?i)cookie[a-z]*\s*=\s*"(educhan_[^"]+)"`).FindAllStringSubmatch(string(body), -1) {
			cookies = append(cookies, m[1])
		}
	}
	if len(cookies) == 0 {
		t.Fatal("found no cookie names in the server; this test reads them")
	}
	var named []string
	for _, m := range regexp.MustCompile(`<code>(educhan_[a-z0-9_]+)</code>`).FindAllStringSubmatch(policy, -1) {
		named = append(named, m[1])
	}
	if got, want := sorted(named), sorted(cookies); !slices.Equal(got, want) {
		t.Errorf("privacy.html names the cookies %v, and the server sets %v", got, want)
	}
}

// goSources is the package's own source files, without its tests.
func goSources(t *testing.T) []string {
	t.Helper()
	files, err := fs.Glob(os.DirFS("."), "*.go")
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(files, func(name string) bool { return strings.HasSuffix(name, "_test.go") })
}

// Every table has to be accounted for in the policy's list of what is kept and for
// how long. The row names its tables in a data-tables attribute, for this test
// alone: a reader sees what the row says about them.
func TestPrivacyPolicyAccountsForEveryTable(t *testing.T) {
	files, err := fs.Glob(migrationsFS, "migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found (%v); this test reads them", err)
	}
	slices.Sort(files)
	tables := map[string]bool{}
	change := regexp.MustCompile(`(?im)^\s*(create|drop)\s+(?:unlogged\s+)?table\s+(?:if\s+(?:not\s+)?exists\s+)?([a-z_0-9]+)`)
	for _, file := range files {
		body, err := fs.ReadFile(migrationsFS, file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range change.FindAllStringSubmatch(string(body), -1) {
			if strings.EqualFold(m[1], "create") {
				tables[m[2]] = true
			} else {
				delete(tables, m[2])
			}
		}
	}

	listed := map[string]bool{}
	for _, m := range regexp.MustCompile(`<tr data-tables="([^"]+)">`).FindAllStringSubmatch(legalPage(t, "privacy"), -1) {
		for _, table := range strings.Fields(m[1]) {
			listed[table] = true
		}
	}
	for table := range tables {
		if !listed[table] {
			t.Errorf("the table %s is in no row of privacy.html's list of what is kept, and for how long", table)
		}
	}
	for table := range listed {
		if !tables[table] {
			t.Errorf("privacy.html has a row for the table %s, which the migrations don't create", table)
		}
	}
}

// The figures the policy gives are the ones the code and the deploy script run on.
func TestPrivacyPolicyGivesTheRealFigures(t *testing.T) {
	policy := pageText(legalPage(t, "privacy"))
	minAge := regexp.MustCompile(`(?m)^const MIN_AGE = (\d+);`).FindStringSubmatch(appScript(t))
	if minAge == nil {
		t.Fatal("app.js has no MIN_AGE; this test reads it")
	}
	for _, want := range []string{
		"educhan is for people aged " + minAge[1] + " and over",
		"If you're under " + minAge[1] + ", educhan isn't for you",
		"the number of days the archive page shows, usually " + strconv.Itoa(defaultBoardArchiveDays),
		"It lasts " + strconv.Itoa(int(defaultVerifyCodeTTL/time.Minute)) + " minutes at most",
		"It stops working after " + strconv.Itoa(int(defaultVerifyCodeTTL/time.Minute)) + " minutes",
		"It runs out after " + strconv.Itoa(int(defaultVerifyCredentialTTL/(24*time.Hour))) + " days",
		"For " + strconv.Itoa(int(undoFor/(24*time.Hour))) + " days any moderator can put them back",
		"They are deleted for good after " + strconv.Itoa(int(removedKeptFor/(24*time.Hour))) + " days",
		"Each decision for " + strconv.Itoa(int(decisionsKeptFor/(24*time.Hour))) + " days",
	} {
		if !strings.Contains(policy, want) {
			t.Errorf("privacy.html does not say %q", want)
		}
	}
	if contact := pageText(legalPage(t, "contact")); hiddenByReports != 5 || !strings.Contains(contact, "At most five posts are hidden that way at a time") {
		t.Errorf("contact.html does not say that a report hides %d posts at most", hiddenByReports)
	}

	// An address is held for the longest that anything counts it, and until the
	// sweep after that.
	if longest := max(requestMemory, defaultVerifyCooldown, refusalWindow, captchaWindow) + cooldownSweepInterval; longest != 3*time.Minute ||
		!strings.Contains(policy, "within three minutes at the most") {
		t.Errorf("privacy.html does not say that an IP address is held in memory for %s at most", longest)
	}

	script, err := os.ReadFile("../../deploy/first-deploy.sh")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(script), "--retained-backups-count=7") || !strings.Contains(policy, "We make one a day and keep the last seven") {
		t.Error("privacy.html and first-deploy.sh disagree on how many daily backups are kept")
	}
	for _, want := range []string{`${REGION:-asia-south1}`, `BACKUP_LOCATION="$REGION"`, `--backup-location="$BACKUP_LOCATION"`} {
		if !strings.Contains(string(script), want) {
			t.Errorf("first-deploy.sh no longer has %s, so check where privacy.html says the server, the database and the backups are", want)
		}
	}
	if !strings.Contains(policy, "The server, the database and its backups are in Mumbai, India") {
		t.Error("privacy.html does not say that the server, the database and its backups are in Mumbai, which is where first-deploy.sh puts them")
	}
}

// Whatever the owner still has to choose for these pages, such as a name or a
// date, is written as "[… to be decided]" until then. This test fails while one is
// left, on purpose: it is what keeps an unfinished page off the site.
func TestLegalPagesAreFilledIn(t *testing.T) {
	blank := regexp.MustCompile(`\[[a-z]+ to be decided\]`)
	for _, name := range append([]string{"index"}, staticPages...) {
		if left := sorted(blank.FindAllString(pageText(legalPage(t, name)), -1)); len(left) > 0 {
			t.Errorf("%s.html still has %s", name, strings.Join(left, ", "))
		}
	}
}
