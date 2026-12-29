package app

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// composeScript is the posting page's choice of topic, as served.
func composeScript(t *testing.T) string {
	t.Helper()
	src, err := fs.ReadFile(webFS(), "compose.js")
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

// A post made from the posting page goes to the board its reader chose and to
// no other. None is chosen for them: the page opens with the one they came
// from, or none, and a press with none chosen is refused before anything is
// sent, whatever is written.
func TestAPostGoesOnlyWhereItsReaderChose(t *testing.T) {
	script := appScript(t)
	submit := squash(withoutComments(submitHandler(t, script)))
	inOrder(t, "the submit handler", submit,
		// A topic typed into the message is settled before the form is read.
		`const composing = form.hasAttribute("data-compose"); if (composing) { settleTopic(form); }`,
		"const data = new FormData(form);",
		"if (!body.trim() && !file) {",
		// The board goes in the path alone, not in a multipart body too.
		`const topic = String(data.get("board") || ""); data.delete("board"); if (composing && !topic) { refuseUnsent(form,`,
		"askForTopic(form); return; }",
		"composing ? topic : route.slug",
		"const release = holdForm(form);",
	)
	if n := strings.Count(submit, "topic"); n != 3 {
		t.Errorf("the submit handler names topic %d times; want it read once from the form, asked for and sent to", n)
	}

	// The address chooses only a board this site has, and no closed community.
	compose := squash(withoutComments(jsFunction(t, script, "renderCompose")))
	inOrder(t, "renderCompose", compose,
		"const known = postable().some((b) => b.slug === route.to);",
		`formHTML({ kind: "thread", slug: known ? route.to : "", compose: true })`)

	module := withoutComments(composeScript(t))
	if n := strings.Count(module, " checked"); n != 1 || !strings.Contains(module, `${board.slug === chosen ? " checked" : ""}`) {
		t.Error("compose.js draws a topic as chosen besides the one it is told")
	}
	if n := strings.Count(module, ".checked = "); n != 1 {
		t.Errorf("compose.js chooses a topic in %d places; want chooseTopic alone", n)
	}
	settle := squash(jsBraced(t, module, "export function settleTopic(form) {"))
	inOrder(t, "settleTopic", settle,
		"if (chosenTopic(form)) return;",
		"if (found.length === 0 || found.some((topic) => topic.board !== found[0].board)) return;",
		"choose(form, found[0].board);")
}

// What is typed on the posting page is neither sent nor kept by the choice of
// topic, which looks for one in it.
func TestComposeKeepsAndSendsNothing(t *testing.T) {
	script := withoutComments(composeScript(t))
	for _, banned := range []string{
		"localStorage", "sessionStorage", "document.cookie", "indexedDB", "fetch(", "XMLHttpRequest", "sendBeacon",
		"console.", "history.", "location", "storageSet",
	} {
		if strings.Contains(script, banned) {
			t.Errorf("compose.js uses %s", banned)
		}
	}
	// And what it is handed by app.js cannot do either.
	helpers := squash(withoutComments(jsBraced(t, appScript(t), "connectCompose({")))
	if want := "connectCompose({ main: el.main, esc, label: boardLabel, boards: () => state.boards, communities: openCommunities, reminder: reminderHTML, chosen: rewordRefusal, }"; helpers != want {
		t.Errorf("compose.js is handed %s; want %s", helpers, want)
	}
}

// A board's name, description, slug and rules are a moderator's words, escaped
// like anything else from the API.
func TestComposeEscapesWhatItDraws(t *testing.T) {
	script := withoutComments(composeScript(t))
	drawn := map[string]bool{
		// The words this file sets out itself, or what it has drawn already.
		"usualHint()": true, "legend": true, "topics": true, `board.slug === chosen ? " checked" : ""`: true,
	}
	for _, line := range strings.Split(script, "\n") {
		// Patterns and heights, and what is set as text (below).
		if strings.Contains(line, "new RegExp(") || strings.Contains(line, "minHeight") ||
			strings.Contains(line, "say(") || strings.Contains(line, "text.lastIndexOf(") {
			continue
		}
		for _, expr := range regexp.MustCompile(`\$\{([^{}]*)\}`).FindAllStringSubmatch(line, -1) {
			if !drawn[expr[1]] && !strings.HasPrefix(expr[1], "esc(") && !strings.HasPrefix(expr[1], "app.esc(") {
				t.Errorf("compose.js puts ${%s} in the page unescaped", expr[1])
			}
		}
	}
	if n := strings.Count(script, "innerHTML"); n != 1 || !strings.Contains(script, ".innerHTML = topicRulesHTML(chosenTopic(form));") {
		t.Errorf("compose.js writes innerHTML in %d places; want the board's rules, which topicRulesHTML escapes", n)
	}
	if !strings.Contains(script, `const legend = app.communities().length > 0 ? "Topic or university" : "Topic";`) ||
		!strings.Contains(squash(jsFunction(t, script, "usualHint")), "return app.communities().length > 0 ? HINT_WITH_COMMUNITIES : HINT;") {
		t.Error("compose.js puts something besides its own words over the choice of topic")
	}
	// What it says as the reader types is set as text.
	if say := squash(jsFunction(t, script, "say")); !strings.Contains(say, "hint.textContent = words;") {
		t.Error("compose.js no longer sets its hint as text")
	}
}

// The header's Post button puts the reader in the message, which is what they
// pressed it for; that starts the captcha's puzzle, so nothing else that draws
// the page may do it. The press is noted by the click alone, and spent by the
// render it begins, whatever that goes on to draw.
func TestPostTakesTheReaderToWrite(t *testing.T) {
	script := appScript(t)
	code := withoutComments(script)
	render := squash(withoutComments(jsFunction(t, script, "render")))
	if !strings.HasPrefix(render, "async function render({ draft = captureDraft() } = {}) { "+
		"const pressed = postPressed; postPressed = false; ") {
		t.Error("render no longer takes the press of Post it was begun for before anything else")
	}
	if !strings.HasSuffix(render, `focusHash(); if (pressed && route.view === "compose") { focusMessage(); } }`) {
		t.Error("render puts the cursor in the message for something besides a press of Post that drew the posting page")
	}
	if n := strings.Count(code, "postPressed = true;"); n != 1 || strings.Count(code, "postPressed") != 4 {
		t.Errorf("a press of Post is noted in %d places; want the click on the header's button alone", n)
	}
	click := squash(withoutComments(pageClickListener(t, script)))
	inOrder(t, "the page's click listener", click,
		"if (anchor === el.post) { if (postHere()) { event.preventDefault(); return; } postPressed = true; }",
		"navigate(anchor.href);")

	// Something half written on another page is not left behind at the first
	// press, nor is a post already on its way pressed again. With the support
	// panel open, a press shows the panel: it is never one of the panel's answers.
	here := squash(withoutComments(jsFunction(t, script, "postHere")))
	inOrder(t, "postHere", here,
		`if (form.hasAttribute("data-compose")) { if (state.route.view !== "compose") { return false; }`,
		`const support = form.querySelector("[data-support]"); if (support) {`,
		"return true; } if (written && !heldForms.has(form)) {",
		"send.click(); return true; }",
		"if (!written || heldForms.has(form) || noticeSaid() === NOT_POSTED_YET) { return false; } showNotice(NOT_POSTED_YET);",
		"focusMessage(); return true; }")

	// It is on every page, in the header, once.
	shell, err := fs.ReadFile(webFS(), "index.html")
	if err != nil {
		t.Fatal(err)
	}
	header, _, found := strings.Cut(string(shell), "</header>")
	if !found || !strings.Contains(header, `<a class="post-link" href="/post" data-page="compose" data-post>Post</a>`) ||
		strings.Count(string(shell), "data-post>") != 1 {
		t.Error("index.html no longer has the one Post button, in the header")
	}
}

// What counts as a topic in a message: /, # or @ at the start of a word. The
// patterns are read from compose.js and tried here, in Go's syntax, which
// writes them the same but for the lookahead that ends the last.
func TestTopicsAreReadOnlyWhereAWordStarts(t *testing.T) {
	script := composeScript(t)
	typed := regexp.MustCompile(`const TYPED = "([^"]*)";`).FindStringSubmatch(script)
	being := regexp.MustCompile(`const BEING_TYPED = /(.*)/u;`).FindStringSubmatch(script)
	just := regexp.MustCompile("const JUST_TYPED = new RegExp\\(`([^`]*)`, \"u\"\\);").FindStringSubmatch(script)
	if typed == nil || being == nil || just == nil {
		t.Fatal("compose.js no longer has the patterns this test reads")
	}
	word := strings.ReplaceAll(typed[1], `\\`, `\`)
	typing := regexp.MustCompile(being[1])
	done := regexp.MustCompile(strings.ReplaceAll(strings.ReplaceAll(just[1], `\\`, `\`), "${TYPED}", word))

	for _, c := range []struct {
		text   string
		typing string // the topic being typed at the end of text
		done   string // the one just finished there
	}{
		{text: "/ma", typing: "/ma"},
		{text: "What is a limit? #ma", typing: "#ma"},
		{text: "a line\n#grad-s", typing: "#grad-s"},
		{text: "#", typing: "#"},
		{text: "#math ", done: "#math"},
		{text: "/math/ ", done: "/math"},
		{text: "I like #math. ", done: "#math"},
		{text: "what's #maths?\n", done: "#maths"},
		{text: "Is the food any good? @", typing: "@"},
		{text: "@mi", typing: "@mi"},
		{text: "@mit, how is it ", done: ""},
		{text: "I start at @mit. ", done: "@mit"},
		{text: "somebody@mit"}, {text: "somebody@mit.example "}, {text: "@ "},
		// Not at the start of a word.
		{text: "and/or"}, {text: "and/or "},
		{text: "https://example.org/math"}, {text: "https://example.org/math "},
		{text: ">>>/math"}, {text: ">>>/math/ "},
		{text: "C# "}, {text: "3/4 "}, {text: "[/math"},
		// Nothing after the sign, and more than a word after it.
		{text: "# "}, {text: "/ "}, {text: "/usr/bin "}, {text: "/usr/bin"},
	} {
		got := func(re *regexp.Regexp) string {
			if m := re.FindStringSubmatch(c.text); m != nil {
				return m[1]
			}
			return ""
		}
		if g := got(typing); g != c.typing {
			t.Errorf("typing %q: topic %q; want %q", c.text, g, c.typing)
		}
		if g := got(done); g != c.done {
			t.Errorf("typed %q: topic %q; want %q", c.text, g, c.done)
		}
	}
	// A lookbehind is a syntax error in Safari before 16.4, and would take the
	// whole page down with it, since app.js imports this file.
	if strings.Contains(withoutComments(script), "(?<") {
		t.Error("compose.js uses a lookbehind or a named group, which older Safari cannot read")
	}
}
