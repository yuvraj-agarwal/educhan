package app

import (
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// revealScript is the page's half of the mutual reveal, as served.
func revealScript(t *testing.T) string {
	t.Helper()
	src, err := fs.ReadFile(webFS(), "reveal.js")
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

// The page opens what the server sealed, so the two have to agree on every
// name and length that goes into a seal. A mismatch would show as every reveal
// failing to open, after both people had agreed.
func TestRevealPageAgreesWithTheServer(t *testing.T) {
	script := revealScript(t)
	for _, want := range []string{
		`const TOKEN_HEADER = "` + revealTokenHeader + `";`,
		`const SEAL_INFO = "` + revealSealInfo + `";`,
		"const PUBLIC_KEY_LENGTH = 65;",
		"const NONCE_LENGTH = 12;",
		`{ name: "ECDH", namedCurve: "P-256" }`,
		`{ name: "HKDF", hash: "SHA-256", salt, info: text.encode(SEAL_INFO) }`,
		`const place = [SEAL_INFO, p.slug, p.no, from, p.state.poster_id].join("\n");`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("reveal.js no longer has %s, which reveal.go relies on", want)
		}
	}
}

// Each step that shows somebody something asks for the reader's word that they
// are 18 or over. The box is never ticked for them, and never carried from one
// step's terms to another's.
func TestRevealAgeBoxIsNeverTickedForTheReader(t *testing.T) {
	script := withoutComments(revealScript(t))
	boxes := regexp.MustCompile(`<input[^>]*type="checkbox"[^>]*>`).FindAllString(script, -1)
	if len(boxes) != 1 {
		t.Fatalf("reveal.js draws %d checkboxes; want the one", len(boxes))
	}
	if regexp.MustCompile(`\s(checked|required|name)\b`).MatchString(boxes[0]) {
		t.Errorf("the box is ticked in advance, checked by the browser, or named: %s", boxes[0])
	}
	if n := strings.Count(script, ".checked = "); n != 1 ||
		!strings.Contains(script, `const terms = (box) => [box.id, box.form.dataset.badge].join(" ");`) ||
		!strings.Contains(script, "if (ticked.has(terms(box))) box.checked = true;") {
		t.Errorf("the box is ticked in %d places; want only where the reader's own tick is kept over the same terms", n)
	}
	// Every word of the steps' own says 18.
	ticks := jsBraced(t, script, "const TICK = {")
	for _, step := range []string{"open", "ask", "agree"} {
		if !strings.Contains(ticks, step+`: "I'm 18 or over`) {
			t.Errorf("the box on %q no longer says 18 or over", step)
		}
	}
	// What is typed is kept in memory for a redraw; the box is not.
	if !strings.Contains(script, `field.type !== "checkbox"`) {
		t.Error("the page keeps the box with what is typed")
	}
}

// What somebody types for a reveal is their real name: no field of it carries a
// name the browser would remember it by, or asks to be filled in.
func TestRevealFieldsAreNotRemembered(t *testing.T) {
	script := withoutComments(revealScript(t))
	for _, field := range regexp.MustCompile(`(?s)<(?:input|select|form)\b[^>]*>`).FindAllString(script, -1) {
		if regexp.MustCompile(`\sname=`).MatchString(field) {
			t.Errorf("a field is named: %s", field)
		}
		typed := strings.Contains(field, `type="text"`) || strings.Contains(field, `type="email"`) || strings.HasPrefix(field, "<form")
		if typed && !strings.Contains(field, `autocomplete="off"`) {
			t.Errorf("a field asks to be filled in: %s", field)
		}
	}
	// Nor is any of it stored: the one thing kept is the thread's entry.
	if n := strings.Count(script, "storageKeep("); n != 2 {
		t.Errorf("reveal.js stores something in %d places; want an entry as it is made, and put back", n)
	}
	for _, line := range strings.Split(script, "\n") {
		if strings.Contains(line, "storageKeep(") && !strings.Contains(line, "app.storageKeep(storageKey(p), JSON.stringify(") {
			t.Errorf("reveal.js stores something besides a thread's entry: %s", strings.TrimSpace(line))
		}
	}
	for _, banned := range []string{"sessionStorage", "document.cookie", "indexedDB", "localStorage.setItem", "fetch(", "console."} {
		if strings.Contains(script, banned) {
			t.Errorf("reveal.js uses %s", banned)
		}
	}
}

// A look at the thread's reveals carries the token and never the credential,
// which goes only with opening, asking and agreeing.
func TestRevealSendsTheCredentialOnlyWithAStep(t *testing.T) {
	script := withoutComments(revealScript(t))
	send := jsFunction(t, script, "send")
	if strings.Count(script, "withBadge(") != 1 || !strings.Contains(send, "app.withBadge(badge, ") {
		t.Error("the credential is sent from somewhere besides a step")
	}
	if strings.Contains(script, "X-Educhan-Credential") || strings.Contains(script, "CREDENTIAL") {
		t.Error("reveal.js names the credential itself; app.js's withBadge is the one way it sends one")
	}
	// The three steps that need no badge are taken with none.
	pressed := jsFunction(t, script, "pressed")
	if !strings.Contains(squash(pressed), `case "close": case "withdraw": case "decline": if (p.entry) take(p, action, `+
		`button.dataset.to ? { to: button.dataset.to } : undefined, null, null);`) {
		t.Error("closing, withdrawing or declining now takes a badge")
	}
}

// The key a step was taken with is the only one that opens what comes of it, so
// the page lets go of it only when the server has refused the step: not when it
// is not known there yet, which is what another tab hears while the step is on
// its way, and not when the server failed, which it can do after taking it.
func TestRevealKeepsItsKeyUntilTheStepIsRefused(t *testing.T) {
	script := withoutComments(revealScript(t))
	if n := strings.Count(script, "storageRemove("); n != 1 {
		t.Errorf("reveal.js removes something stored in %d places; want a refused step's alone", n)
	}
	want := `const refused = err.status && err.status < 500; const kept = readEntry(p); ` +
		`if (fresh && refused && kept && kept.token === entry.token) { ` +
		`if (before) app.storageKeep(storageKey(p), JSON.stringify(before)); ` +
		`else app.storageRemove(storageKey(p)); }`
	if !strings.Contains(squash(jsFunction(t, script, "send")), want) {
		t.Error("a step's key is dropped by something besides the server's refusal of it")
	}
	if strings.Contains(jsFunction(t, script, "refresh"), "p.entry = ") {
		t.Error("a look at the thread's reveals lets go of the entry it was made with")
	}
	// After a server's failure the page looks at what became of the step.
	if !strings.Contains(squash(jsFunction(t, script, "take")), `if (behind || failed.status >= 500) await catchUp(p);`) {
		t.Error("the page no longer looks again after the server failed")
	}
}

// An ID stays open for everybody to see when its badge has run out or been
// replaced, so the way to shut the door is offered whatever badge is held.
func TestRevealDoorCanBeShutWithoutItsBadge(t *testing.T) {
	script := withoutComments(revealScript(t))
	if !strings.Contains(squash(jsFunction(t, script, "sectionHTML")),
		`const isOpen = Boolean(state && state.open); parts.push(othersHTML(p, posted ? badge : null)); `+
			`if (isOpen) parts.push(openDoorHTML(p)); if (!badge) {`) {
		t.Error("whether an open door can be shut depends on the badge held now")
	}
	if n := strings.Count(jsFunction(t, script, "openDoorHTML"), "${stop}"); n != 2 {
		t.Errorf("an open door is drawn with a way to shut it in %d of its 2 forms", n)
	}
}

// Everything the server says is somebody's words by the time it is on the
// page, so every one of them goes through esc or a function that does.
func TestRevealEscapesWhatItIsTold(t *testing.T) {
	script := withoutComments(revealScript(t))
	told := regexp.MustCompile(`\$\{([^{}]*(?:poster_id|\.name|\.message|\.said|\.problem|\.badge|label|\.number|\bto\b)[^{}]*)\}`)
	allowed := regexp.MustCompile(`^(app\.esc\([^()]*(\([^()]*\))?\)|app\.badgeHTML\([\w.]+\)|who\(.*\))$`)
	for _, m := range told.FindAllStringSubmatch(script, -1) {
		expr := strings.TrimSpace(m[1])
		if !allowed.MatchString(expr) && !strings.HasPrefix(expr, "request.badge ? ") && expr != "to" &&
			expr != `p.said ? "" : " hidden"` {
			t.Errorf("reveal.js puts ${%s} in the page unescaped", expr)
		}
	}
	// `to` bare is only in an element's id looked up, never in markup.
	for _, line := range strings.Split(script, "\n") {
		if strings.Contains(line, "${to}") && !strings.Contains(line, "document.getElementById(`") {
			t.Errorf("reveal.js uses a poster ID unescaped: %s", strings.TrimSpace(line))
		}
	}
}

// Forgetting the browser takes every key and token a reveal keeps, in every
// thread, and what is on screen of them.
func TestForgettingTheBrowserForgetsItsReveals(t *testing.T) {
	script := withoutComments(revealScript(t))
	if !strings.Contains(script, `const STORAGE_PREFIX = "educhan:reveal:";`) ||
		!strings.Contains(jsFunction(t, script, "storageKey"), "return `${STORAGE_PREFIX}") {
		t.Error("a reveal's entry is no longer kept under the prefix a forget removes")
	}
	forget := squash(jsBlock(t, script, "export function forgetReveals(", "}"))
	inOrder(t, "forgetReveals", forget, "forgets += 1;", "if (stored) {",
		"if (key && key.startsWith(STORAGE_PREFIX)) localStorage.removeItem(key);", "page.section.remove();", "page = null;")
	app := withoutComments(appScript(t))
	if n := strings.Count(app, "forgetReveals({ stored: true });"); n != 2 {
		t.Errorf("app.js forgets what reveals keep in %d places; want forgetting the browser and forgetting the badge", n)
	}
	// Every answer waited for is dropped if the browser was forgotten meanwhile.
	for _, name := range []string{"refresh", "send", "take", "catchUp"} {
		if !strings.Contains(jsFunction(t, script, name), "const at = forgets;") {
			t.Errorf("%s no longer notices a forget while it waits", name)
		}
	}
}

// The rules, the FAQ and the page all speak of the reveal, and only where a
// site might have it: a site that says it is off is told nothing of it.
func TestRevealIsSpokenOfOnlyWhereItMayBeOn(t *testing.T) {
	script := appScript(t)
	if got := squash(withoutComments(jsFunction(t, script, "revealsPossible"))); got !=
		"function revealsPossible() { return state.site.reveals !== false; }" {
		t.Errorf("revealsPossible is %s", got)
	}
	faq := script[strings.Index(script, "const FAQ_SECTIONS = ["):]
	at := strings.Index(faq, `id: "faq-reveal"`)
	if at < 0 || !strings.Contains(faq[at:at+200], "shown: revealsPossible,") {
		t.Error("the FAQ's question about the reveal is shown whether or not the site has it")
	}
	// Outside that answer, each mention sits in a branch of its own.
	end := at + strings.Index(faq[at:], `id: "faq-check"`)
	rest := withoutComments(script[:strings.Index(script, "const FAQ_SECTIONS = [")] + faq[:at] + faq[end:])
	mentions := regexp.MustCompile(`mutual reveal</a>`).FindAllStringIndex(rest, -1)
	if len(mentions) < 4 {
		t.Errorf("the rules and FAQ speak of the reveal %d times; want the rules' two, and the answers on messages, "+
			"anonymity and the badge", len(mentions))
	}
	for _, m := range mentions {
		before := rest[max(m[0]-900, 0):m[0]]
		if !strings.Contains(before, "revealsPossible()") {
			t.Errorf("the reveal is spoken of on a site that has it off: …%s", rest[max(m[0]-120, 0):m[1]])
		}
	}
}

// What the server refuses a step for, the page either brings itself up to date
// for or has nothing to; none is a word the server no longer uses.
func TestRevealPageKnowsTheServersRefusals(t *testing.T) {
	goSrc, err := os.ReadFile("reveal.go")
	if err != nil {
		t.Fatal(err)
	}
	script := revealScript(t)
	list := regexp.MustCompile(`const behind = \[([^\]]*)\]\.includes\(reason\.reveal\);`).FindStringSubmatch(script)
	if list == nil {
		t.Fatal("the page no longer lists the refusals it catches up on")
	}
	var reasons []string
	for _, m := range regexp.MustCompile(`"(\w+)"`).FindAllStringSubmatch(list[1], -1) {
		reasons = append(reasons, m[1])
	}
	slices.Sort(reasons)
	if want := []string{"agreed", "asked", "asked_you", "gone", "not_open"}; !slices.Equal(reasons, want) {
		t.Errorf("the page catches up on %v; want %v", reasons, want)
	}
	// The refusals about a field put the reader back in it.
	if !strings.Contains(script, `const REFUSED_FIELDS = { name: "name", support: "name" };`) {
		t.Error("the page no longer takes the reader back to the field a refusal is about")
	}
	// Crisis language in a name is met with help and blocks nobody: only the
	// name the help was shown over goes on, and only at another press.
	for _, want := range []string{
		`if (reason.reveal === "support") { p.helped = body.name; offerHelp(p); }`,
		`if (body.name && body.name === p.helped) body.support_seen = true;`,
		`href="/faq#faq-help"`,
	} {
		if !strings.Contains(squash(withoutComments(script)), want) {
			t.Errorf("reveal.js no longer has %s", want)
		}
	}
	for _, reason := range append(reasons, "token", "name", "support") {
		if !strings.Contains(string(goSrc), `"`+reason+`"`) {
			t.Errorf("reveal.go no longer refuses with %q", reason)
		}
	}
}

// A reveal shows a name and never a way to be reached: nobody is asked for the
// address their badge was issued to, and there is no box to put one in.
func TestRevealPageAsksForANameAlone(t *testing.T) {
	script := withoutComments(revealScript(t))
	var fields []string
	for _, m := range regexp.MustCompile(`data-field="(\w+)"\s`).FindAllStringSubmatch(script, -1) {
		fields = append(fields, m[1])
	}
	slices.Sort(fields)
	if want := []string{"adult", "name"}; !slices.Equal(fields, want) {
		t.Errorf("reveal.js draws the fields %v; want %v", fields, want)
	}
	for _, banned := range []string{`type="email"`, "<select", "<textarea"} {
		if strings.Contains(script, banned) {
			t.Errorf("reveal.js draws %s", banned)
		}
	}
}
