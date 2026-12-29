package app

import (
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// These tests hold the reader's half of reports in the page: the button every
// post has, the dialog it opens, what a report sends, and what becomes of a post
// that its report hid. CI runs no browser, so they read app.js, as those in
// web_invariants_test.go do, and an edit that trips one needs a browser check
// before the test is changed to match.

// reportScript is the part of app.js that reports a post, comments left out:
// the whole section, so that a function added to it is read as well.
func reportScript(t *testing.T) string {
	t.Helper()
	_, section, found := strings.Cut(appScript(t), "\n/* Reports -")
	if !found {
		t.Fatal("app.js has no section for reports; this test reads it")
	}
	section, _, _ = strings.Cut(section, "\n/* ")
	return withoutComments(section)
}

// A reader, the server and a moderator mean the same thing by a reason. The page
// offers exactly the reasons the server takes, in the server's order, child
// abuse first and by itself, and a moderator reads the very words the reader
// chose.
func TestAReportsReasonsAreTheSameEverywhere(t *testing.T) {
	block := withoutComments(jsBlock(t, appScript(t), "const REPORT_REASONS = [", "];"))
	kinds := jsBlock(t, modPageFile(t, "mod.js"), "const KINDS = [", "];")
	var offered []string
	for _, reason := range regexp.MustCompile(`\{ category: "([^"]*)", name: "([^"]*)" \},`).FindAllStringSubmatch(block, -1) {
		category, name := reason[1], reason[2]
		offered = append(offered, category)
		read := regexp.MustCompile(`\n    reported: "` + regexp.QuoteMeta(category) + `",\n(?:    urgent: true,\n)?    name: "([^"]*)",\n`).
			FindStringSubmatch(kinds)
		if read == nil || read[1] != name {
			t.Errorf("a reader reports a post for %q, and a moderator does not read those words: %q", name, read)
		}
	}
	if !slices.Equal(offered, reportCategories) {
		t.Errorf("the page offers the reasons %q; the server takes %q", offered, reportCategories)
	}
	if n := strings.Count(block, "category:"); n != len(offered) {
		t.Errorf("the page lists %d reasons, and this test can read %d of them", n, len(offered))
	}
}

// Every post on a page can be reported, whoever is reading and whatever state
// its thread is in. The button names its board as well as its number, because
// the numbers start again on every board. A quote's preview is a copy of a post
// that cannot be pressed, so it shows no button.
func TestEveryPostHasAReportButton(t *testing.T) {
	script := appScript(t)
	post := withoutComments(jsFunction(t, script, "postHTML"))
	const button = `<button class="report" type="button" data-report="${post.no}" data-board="${esc(slug)}" ` +
		`aria-haspopup="dialog" aria-label="Report post ${post.no}">Report</button>`
	_, tools, _ := strings.Cut(post, "\n  head.push(`<span class=\"post-tools\">")
	tools, _, _ = strings.Cut(tools, "</span>`);\n")
	if !strings.HasSuffix(squash(tools), "</a> "+button) {
		t.Errorf("postHTML does not give every post, right after its number and with nothing deciding about it, the button\n%s", button)
	}
	if n := strings.Count(withoutComments(script), "data-report="); n != 1 {
		t.Errorf("app.js writes a Report button in %d places; want one, in postHTML", n)
	}
	style, err := fs.ReadFile(webFS(), "app.css")
	if err != nil {
		t.Fatalf("reading app.css: %v", err)
	}
	if !strings.Contains(string(style), "\n.quote-preview .report { display: none; }\n") {
		t.Error("a quote's preview shows the Report button of the post it is a copy of")
	}
}

// The dialog chooses nothing for the reader, asks for nothing but a reason, and
// is drawn afresh each time it opens. It is outside <main>, so a page that was
// still loading as it opened does not take it away. Back closes it, because the
// post it asks about goes with its page, and Escape closes it alone: the page's
// own Escape would fold up an image left open behind it.
func TestTheReportDialogAsksForOneReasonOnly(t *testing.T) {
	script := appScript(t)
	form := squash(withoutComments(jsFunction(t, script, "reportFormHTML")))
	if got := regexp.MustCompile(`<(?:input|textarea|select)\b[^>]*>`).FindAllString(form, -1); !slices.Equal(got,
		[]string{`<input type="radio" name="category" value="${category}">`}) {
		t.Errorf("the report form asks for more than a reason, or chooses one itself: %q", got)
	}
	for _, want := range []string{
		`<h2 class="report-title" id="report-title">Report post No.&nbsp;${no}</h2>`,
		`<legend>What's wrong with it?</legend>`,
		`<p class="muted">Nothing about you is saved with a report.</p>`,
		`<button class="btn primary" type="submit">Send report</button>`,
		`<button class="btn secondary" type="button" data-action="report-close">Cancel</button>`,
	} {
		if !strings.Contains(form, want) {
			t.Errorf("the report form is missing %s", want)
		}
	}

	section := squash(reportScript(t))
	for what, want := range map[string]string{
		"is outside <main>":             "document.body.append(reportDialog);",
		"is named by its title":         `reportDialog.setAttribute("aria-labelledby", "report-title");`,
		"keeps Escape to itself":        `if (event.key === "Escape") event.stopPropagation();`,
		"is drawn afresh on opening":    `drawReport(reportFormHTML(reporting), "input");`,
		"knows when it was last drawn":  "reportDrawnAt = performance.now();",
		"tidies up however it closes":   `reportDialog.addEventListener("close", reportClosed);`,
		"asks for a reason before send": `sayReportError("Choose a reason first.");`,
	} {
		if !strings.Contains(section, want) {
			t.Errorf("the report dialog no longer %s: no %s", what, want)
		}
	}

	back := squash(withoutComments(jsBlock(t, script, `window.addEventListener("popstate", () => {`, "});")))
	if !strings.HasPrefix(back, `window.addEventListener("popstate", () => { closeReport();`) {
		t.Error("Back leaves the report dialog open over another page")
	}
	listener := squash(withoutComments(pageClickListener(t, script)))
	inOrder(t, "the page's click listener", listener,
		"if (pressedTooSoon(event)) {",
		`const reportPost = event.target.closest("[data-report]"); if (reportPost) { event.preventDefault(); `+
			`hideQuotePreview(); openReport(reportPost); return; }`,
		`if (event.target.closest('[data-action="report-close"]')) { event.preventDefault(); closeReport(); return; }`)
}

// A report says which post it is about and why, with the anti-spam check's
// answer while the check is on, and nothing about who sends it: no name, badge
// or post key goes with it, and nothing of it stays in the browser. The board
// and the post are in the body and not in the address, so no request log names
// them.
func TestAReportSaysNothingAboutWhoSendsIt(t *testing.T) {
	code := withoutComments(appScript(t))
	send := withoutComments(jsFunction(t, appScript(t), "sendReport"))
	if got, want := jsLines(jsBraced(t, send, "(answer) => {")), []string{
		"(answer) => {",
		"const request = { board: sent.board, post: sent.no, category };",
		"if (answer) {",
		"request.captcha = answer;",
		"}",
		`return api("/api/reports", {`,
		`method: "POST",`,
		"signal: verifyDeadline(),",
		"body: JSON.stringify(request),",
		"});",
		"}",
	}; !slices.Equal(got, want) {
		t.Errorf("a report is sent by\n\t%s\nwant\n\t%s", strings.Join(got, "\n\t"), strings.Join(want, "\n\t"))
	}
	if n := strings.Count(code, `"/api/reports"`); n != 1 {
		t.Errorf("app.js sends reports from %d places; want one", n)
	}
	section := reportScript(t)
	for _, banned := range []string{"torage", "indexedDB", "document.cookie", "headers", "posterKey", "badge", "redential",
		"NAME_", "location", "referrer", "userAgent"} {
		if strings.Contains(section, banned) {
			t.Errorf("the page's reports have something to do with %q", banned)
		}
	}
}

// A reader who closes the dialog while the anti-spam puzzle is still being
// solved has called their report off, and it is not sent. Cancel can be pressed
// until then, and not while a report is on its way.
func TestAReportCalledOffIsNotSent(t *testing.T) {
	inOrder(t, "sendReport", squash(withoutComments(jsFunction(t, appScript(t), "sendReport"))),
		"const onScreen = () => reporting === sent && reportDialog.open;",
		`const sending = (solving) => { button.textContent = solving ? "Checking…" : "Sending…"; cancel.disabled = !solving; };`,
		"const said = await sendWithCaptcha( () => state.site.captcha, (answer) => {",
		"}, sending, onScreen );")
}

// A report that hid its post takes it off the page too: the post alone, or the
// whole thread for the post that opened one, with a note in its place. The rest
// of the page stays as it is, with whatever the reader has written on it, so
// nothing is drawn again. The post goes even when the reader has closed the
// dialog since, and then the note has the focus that went with the post.
func TestAPostItsReportHidLeavesThePage(t *testing.T) {
	script := appScript(t)
	inOrder(t, "sendReport", squash(withoutComments(jsFunction(t, script, "sendReport"))),
		"const sent = reporting;",
		"const onScreen = () => reporting === sent && reportDialog.open;",
		"if (said.hidden) { sent.note = hideReported(sent); }",
		`if (onScreen()) { drawReport(reportSentHTML(sent, category, said.hidden), "#report-title"); }`)
	hide := squash(withoutComments(jsFunction(t, script, "hideReported")))
	inOrder(t, "hideReported", hide,
		"const button = reportButton(sent);",
		"if (!button) { return null; }",
		`const gone = button.closest(sent.opening ? ".thread" : ".post");`,
		"const focused = gone.contains(document.activeElement);",
		"if (expandedLink && gone.contains(expandedLink)) { expandedLink = null; }",
		"note.tabIndex = -1;",
		"note.textContent = hiddenWords(sent);",
		"gone.replaceChildren(note);",
		"if (focused) { note.focus({ preventScroll: true }); }",
		"return note;")
	if strings.Contains(reportScript(t), "render(") {
		t.Error("a report draws the page again, and with it goes whatever the reader has done on it")
	}
	// The board too: the numbers start again on every one.
	button := squash(withoutComments(jsFunction(t, script, "reportButton")))
	if !strings.Contains(button, "Number(button.dataset.report) === no && button.dataset.board === board") {
		t.Error("a reported post is found on the page by its number alone")
	}
	closed := squash(withoutComments(jsFunction(t, script, "reportClosed")))
	inOrder(t, "reportClosed", closed,
		"if (reportDialog.open || !reporting) { return; }",
		"const next = note && note.isConnected ? note : reportButton(reporting);",
		"reporting = null;",
		`reportDialog.innerHTML = "";`,
		"if (next) { next.focus({ preventScroll: true }); }")
}

// The thank-you says what happens to the post, and promises no time, because
// two volunteers cannot keep one. It says who to call if somebody is in danger,
// and gives the helplines after the reasons that may be about the reader. A
// reader who wants an answer is sent to the contact page, which gives them a
// number, on a site that has the page: the footer's link says whether it does.
func TestTheThankYouSaysWhatHappensNext(t *testing.T) {
	script := appScript(t)
	sent := squash(withoutComments(jsFunction(t, script, "reportSentHTML")))
	for _, want := range []string{
		"A moderator will look at this post as soon as they can. It stays up until then.",
		"hidden ? hiddenWords(sent) :",
		"${REPORT_HELPLINES.has(category) ? HELPLINES_HTML : DANGER_HTML}",
		"hasContactPage() ?",
		`We can't reply to a report, because we don't know who sent it. If you want an answer, <a href="/contact" ` +
			`target="_blank" rel="noopener">write to us<span class="sr-only"> (opens in a new tab)</span></a>. Every message ` +
			`gets a reference number.`,
	} {
		if !strings.Contains(sent, want) {
			t.Errorf("the thank-you no longer has %s", want)
		}
	}
	if words := squash(withoutComments(jsFunction(t, script, "hiddenWords"))); !strings.Contains(words,
		"return `${opening ? \"This thread\" : \"This post\"} is hidden until a moderator has looked at it.`;") {
		t.Errorf("the page no longer says what is hidden, and until when: %s", words)
	}
	// Reasons that may be about the reader, or about somebody they fear for.
	if want := `const REPORT_HELPLINES = new Set(["child_abuse", "self_harm", "about_me", "harassment"]);`; !strings.Contains(
		withoutComments(script), "\n"+want+"\n") {
		t.Errorf("the helplines no longer follow a report for the reasons that may be about the reader: no %s", want)
	}
	helplines := squash(jsBlock(t, script, "const HELPLINES_HTML = `", "  </ul>`;"))
	if !strings.HasPrefix(helplines, "const HELPLINES_HTML = ` ${DANGER_HTML} <p>") || !strings.Contains(squash(script),
		` const DANGER_HTML = '<p class="callout">If someone is in danger right now, call your local emergency number.</p>'; `) {
		t.Error("the helplines no longer start with who to call if someone is in danger, as the thank-you does")
	}
	if promise := regexp.MustCompile(`(?i)\b(?:\d+|one|two|few|within)[ -](?:minutes?|hours?|days?)\b|\btoday\b|\btomorrow\b`).
		FindString(reportScript(t)); promise != "" {
		t.Errorf("the page tells a reader when their report will be read: %q", promise)
	}

	// The contact page and the footer's link to it arrive together.
	page, err := fs.ReadFile(webFS(), "index.html")
	if err != nil {
		t.Fatalf("reading index.html: %v", err)
	}
	_, footer, _ := strings.Cut(string(page), `<footer class="site-footer">`)
	_, missing := fs.Stat(webFS(), "contact.html")
	if has := strings.Contains(footer, `<a href="/contact"`); has != (missing == nil) {
		t.Errorf("the footer links the contact page: %v, and the site has one: %v; the thank-you goes by the footer", has, missing == nil)
	}
}

// India's list has its helpline for children beside the one for everybody: 1098
// is the number of the ministry's Child Helpline.
func TestTheHelplinesHaveIndiasForChildren(t *testing.T) {
	lines := squash(jsBlock(t, appScript(t), "const HELPLINES_HTML = `", "  </ul>`;"))
	if want := `<li><strong>India:</strong> Tele-MANAS, <a href="tel:14416">14416</a>, and Child Helpline, ` +
		`<a href="tel:1098">1098</a></li>`; !strings.Contains(lines, want) {
		t.Errorf("the helplines are missing %s", want)
	}
}

// A report's refusals are said in the dialog, about a report: how long to wait,
// that nothing was sent, or that the post has gone. The reason stays chosen, so
// the next press sends it.
func TestAReportsRefusalsAreAboutTheReport(t *testing.T) {
	script := appScript(t)
	message := squash(withoutComments(jsFunction(t, script, "errorMessage")))
	for _, want := range []string{
		"if (action === \"report\") { return `Reports can't be sent that often. Wait ${wait}, then send it again.`; }",
		`if (action === "report") { return "The anti-spam check didn't go through, so nothing was sent. Send it again."; }`,
	} {
		if !strings.Contains(message, want) {
			t.Errorf("errorMessage has no words for a report that was refused: no %s", want)
		}
	}
	send := squash(withoutComments(jsFunction(t, script, "sendReport")))
	_, refused, _ := strings.Cut(send, "} catch (err) {")
	inOrder(t, "sendReport, refused", refused,
		"if (!onScreen()) { return; }",
		`if (err.status === 404) { drawReport( reportEndHTML("That post has gone", "It isn't on the site any more, so `+
			`there's nothing to report."), "#report-title" ); return; }`,
		"reasons.disabled = false;",
		"button.disabled = false;",
		"cancel.disabled = false;",
		`button.textContent = "Send report";`,
		`sayReportError(errorMessage(err, { action: "report", hasText: false, hasImage: false }));`,
		"button.focus();")
	if strings.Contains(refused, "checked") || strings.Contains(refused, "reportFormHTML") {
		t.Error("a refused report loses the reason the reader chose")
	}
}

// faqEntry is one question of the FAQ with its answer, as app.js has it.
func faqEntry(t *testing.T, id string) string {
	t.Helper()
	faq := jsBlock(t, appScript(t), "const FAQ_SECTIONS = [", "];")
	_, entry, found := strings.Cut(faq, "\n    id: \""+id+"\",\n")
	if !found {
		t.Fatalf("the FAQ has no question %q", id)
	}
	entry, _, _ = strings.Cut(entry, "\n    id: \"")
	return squash(withoutComments(entry))
}

// The FAQ says what a report saves and what it does to the post, and how long a
// post is kept once a moderator has removed it, with the server's own numbers
// and in the words the reader presses.
func TestTheFAQSaysWhatAReportDoes(t *testing.T) {
	inDays := func(d time.Duration) string { return fmt.Sprintf("%d days", int(d/day)) }
	answer := faqEntry(t, "faq-report")
	about := regexp.MustCompile(`\{ category: "` + aboutMe + `", name: "([^"]*)" \},`).FindStringSubmatch(appScript(t))
	if about == nil {
		t.Fatal("the page has no words for a report by somebody the post is about")
	}
	if hiddenByReports != 5 {
		t.Errorf("reports hide %d posts at most, and the FAQ says five", hiddenByReports)
	}
	for _, want := range []string{
		"Press <strong>Report</strong>",
		"Which post it was, the reason you picked, how often it was reported for that, and since when it has been waiting.",
		"Until then it stays up, however many people report it.",
		"a post you report as <strong>" + about[1] + "</strong> is usually hidden at once,",
		`At most five posts${ communitiesOn() ? " on the topic boards, and five in each university's community," : "" }` +
			" are hidden that way at a time, and one that a moderator puts back isn't hidden that way again.",
		"kept out of sight for " + inDays(removedKeptFor) + ",",
		"For the first " + inDays(undoFor) + " any moderator can put it back;",
	} {
		if !strings.Contains(answer, want) {
			t.Errorf("the FAQ's answer on reports does not say %q", want)
		}
	}
	for _, said := range regexp.MustCompile(`\d+\s+days`).FindAllString(answer, -1) {
		if said != inDays(removedKeptFor) && said != inDays(undoFor) {
			t.Errorf("the FAQ's answer on reports says %q, which is none of the server's times", said)
		}
	}
	if promise := regexp.MustCompile(`(?i)\bwithin\b|\bhours?\b|\bminutes?\b`).FindString(answer); promise != "" {
		t.Errorf("the FAQ says when a report will be read: %q", promise)
	}

	// The rest of what the site says about itself knows of reports too.
	for id, wants := range map[string][]string{
		"faq-checks":    {`you can <a href="#faq-report">report</a> a post that breaks them`},
		"faq-anonymity": {`When you open a page, send a post, report one, ask for a badge code or start the <a href="#faq-check">anti-spam check</a>, the server holds your IP address in its memory, and only there`},
		"faq-threads":   {`Posts a moderator took down are kept out of sight for longer (<a href="#faq-report">why, and how long</a>)`},
	} {
		for _, want := range wants {
			if entry := faqEntry(t, id); !strings.Contains(entry, want) {
				t.Errorf("the FAQ's answer %s does not say %q", id, want)
			}
		}
	}
}

// The rules say how to report a post that breaks them, and nothing on the site
// still says that it can't be done.
func TestTheRulesSayHowToReportAPost(t *testing.T) {
	script := appScript(t)
	rules := squash(jsFunction(t, script, "renderRules"))
	for _, want := range []string{
		"press <strong>Report</strong> on it and pick what's wrong.",
		`<a href="/faq#faq-report">`,
		"Moderators can take down posts and whole threads",
	} {
		if !strings.Contains(rules, want) {
			t.Errorf("the rules do not say %q", want)
		}
	}
	if stale := regexp.MustCompile(`(?i)no report button|moderators can (?:still )?delete`).FindString(squash(script)); stale != "" {
		t.Errorf("the page still says %q", stale)
	}
}

// Somebody who wants an answer, or their own post back, is sent to the contact
// page from the thank-you, the rules, the FAQ and the age screen alike, on a site
// that has one.
func TestTheContactPageIsOfferedWhereThereIsOne(t *testing.T) {
	script := appScript(t)
	if got := squash(withoutComments(jsFunction(t, script, "hasContactPage"))); got !=
		`function hasContactPage() { return Boolean(document.querySelector('.site-footer a[href="/contact"]')); }` {
		t.Errorf("hasContactPage is %s", got)
	}
	for what, source := range map[string]string{
		"the thank-you":            squash(withoutComments(jsFunction(t, script, "reportSentHTML"))),
		"the rules":                squash(jsFunction(t, script, "renderRules")),
		"the FAQ's answer on that": faqEntry(t, "faq-report"),
		"the age screen":           squash(jsFunction(t, script, "ageQuestionHTML")),
	} {
		before, _, found := strings.Cut(source, `<a href="/contact"`)
		if !found {
			t.Errorf("%s does not offer the contact page", what)
			continue
		}
		if at := strings.LastIndex(before, "hasContactPage() ?"); at < 0 || len(before)-at > 400 {
			t.Errorf("%s offers the contact page on a site that has none: …%s", what, before[max(len(before)-160, 0):])
		}
	}
	// Whatever else links it would be a dead end on a site without the page.
	if n := strings.Count(script, `href="/contact"`); n != 5 {
		t.Errorf("app.js names the contact page %d times, want the footer's link it looks for and four links", n)
	}
}
