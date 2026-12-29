package app

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// communitiesScript is what a community's pages say besides any board's, as
// served.
func communitiesScript(t *testing.T) string {
	t.Helper()
	src, err := fs.ReadFile(webFS(), "communities.js")
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

// unexported is a module with its functions written as app.js's are, for
// jsFunction to find.
func unexported(module string) string {
	return strings.ReplaceAll(module, "\nexport function ", "\nfunction ")
}

// plainWords is markup as it reads: the tags gone, the spaces single.
func plainWords(markup string) string {
	words := regexp.MustCompile(`</?[a-z][^>]*>`).ReplaceAllString(markup, "")
	return squash(strings.NewReplacer("&ldquo;", `"`, "&rdquo;", `"`).Replace(words))
}

// What every community says was approved by whoever runs the site, word for word:
// the notice, the line above the button and the four rules. A change of any of
// them has to be approved again before it is made here.
func TestTheApprovedWordsOfACommunity(t *testing.T) {
	words := plainWords(communitiesScript(t))
	for _, want := range []string{
		"${app.esc(board.community.full_name)} doesn't run this page and isn't connected with it. " +
			"${app.whoCanPost} can post here, so a post doesn't show that its writer studies there.",
		"Not run by the university. Anyone can post here, so a post doesn't show that its writer studies here. " +
			"Don't name anyone, or describe them so people could tell who they are. Don't say where you'll be and when.",
		"Leave people out of it. Don't name or describe a student, a teacher or anyone else there, even kindly, and don't " +
			"guess about somebody who has died. You can name the head of the whole university, such as its president, " +
			"vice-chancellor or director, about how they run it, but not about their private life, family or looks. " +
			"Why: they can be found in person, and they can't answer an anonymous post.",
		`No threats and no scares, even as a joke. "Don't come to campus tomorrow" counts. If you have heard of a real ` +
			"danger, call campus security or the police. Don't pass it on here, because nobody can check it. " +
			"Why: nobody can tell that it's a joke.",
		"Don't speak for the university. Don't post anything that looks like an official notice, and don't make up news " +
			"about exams or closures. If you have news, say where you read it. Why: people miss exams over a fake notice.",
		"No private meet-ups and no deals. An event open to everyone, such as an open day, is fine. Don't ask anyone to " +
			"meet you alone or come to your room, don't arrange to meet at all if either of you is under 18, and don't " +
			"buy or sell anything. Why: you can't know who is answering, and some readers are 13.",
		"Applying to a university? More people can answer on",
	} {
		if !strings.Contains(words, want) {
			t.Errorf("communities.js no longer says %q", want)
		}
	}
	if who := "whoCanPost: MIN_AGE > 0 ? `Anyone aged ${MIN_AGE} or over` : \"Anyone\","; !strings.Contains(appScript(t), who) {
		t.Errorf("app.js no longer gives the notice who can post: %s", who)
	}

	// The rules are written down once, for the community's own page, the posting
	// page and /rules.
	rules := regexp.MustCompile("(?s)export const SHARED_RULES = `(.*?)`;").FindStringSubmatch(communitiesScript(t))
	if rules == nil || strings.Count(rules[1], "<li>") != 4 {
		t.Fatal("the shared rules are no longer the four that were approved")
	}
	for name, script := range map[string]string{"app.js": appScript(t), "compose.js": composeScript(t)} {
		if strings.Contains(script, "Leave people out of it") {
			t.Errorf("%s has the communities' rules a second time", name)
		}
	}

	// Nothing that could pass for the university's word, or for a badge.
	outside := strings.Replace(withoutComments(communitiesScript(t)), rules[1], "", 1)
	for _, banned := range []string{"official", "verified", "students of", "crest", "logo", "motto", "badge verified", "<img", "<svg"} {
		if strings.Contains(strings.ToLower(outside), banned) {
			t.Errorf("communities.js has %q", banned)
		}
	}
}

// The notice is on every page of a community, over the rules, and the line over
// the button is on every form that posts to one.
func TestACommunitysNoticeIsAlwaysInSight(t *testing.T) {
	script := withoutComments(appScript(t))
	head := squash(jsFunction(t, script, "boardHeadHTML"))
	inOrder(t, "boardHeadHTML", head,
		"if (board.community) { rules = communityRules(board); }",
		`<div class="board-head">`,
		"</nav>",
		`${board.community ? communityNotice(board) : ""}`,
		"${rules}",
		"</div>")
	for _, page := range []string{"renderIndex", "renderCatalog", "renderThread", "renderArchive"} {
		if n := strings.Count(jsFunction(t, script, page), "${boardHeadHTML(board, "); n != 1 {
			t.Errorf("%s draws the board's head %d times, want once: the notice is in it", page, n)
		}
	}
	if notice := jsFunction(t, unexported(communitiesScript(t)), "communityNotice"); regexp.MustCompile(`<details|<button|hidden|sr-only`).MatchString(notice) {
		t.Errorf("the notice can be out of sight:\n%s", notice)
	}

	form := squash(jsFunction(t, script, "formHTML"))
	inOrder(t, "formHTML", form,
		"if (community && community.closed) { return communityClosed(); }",
		`${image} ${reminder}${community ? communityFormNote() : ""}`,
		"data-form-notice",
		`<button class="btn primary" type="submit">`)
	for page, want := range map[string]string{
		"renderIndex":  `${formHTML({ kind: "thread", slug: board.slug, open: index.threads.length === 0, community: board.community })}`,
		"renderThread": `${formHTML({ kind: "reply", slug: board.slug, thread: detail, open: true, community: board.community })}`,
	} {
		if !strings.Contains(squash(jsFunction(t, script, page)), want) {
			t.Errorf("%s no longer tells its form of the community: %s", page, want)
		}
	}
	rules := squash(jsFunction(t, unexported(withoutComments(composeScript(t))), "topicRulesHTML"))
	if !strings.Contains(rules, "if (board && board.community) return communityFormNote() + communityRules(board);") {
		t.Error("the posting page no longer says over its button what a community's own form does")
	}
}

// Nothing on the site speaks of communities while there are none to open: the
// home page, the posting page, the rules and the FAQ.
func TestNothingSpeaksOfCommunitiesWhileThereAreNone(t *testing.T) {
	script := withoutComments(appScript(t))
	if !strings.Contains(squash(jsFunction(t, script, "communitiesOn")), "return state.communities.length > 0;") {
		t.Error("communitiesOn no longer asks whether there is a community")
	}
	if !strings.Contains(squash(jsFunction(t, unexported(withoutComments(communitiesScript(t))), "communityCards")), `if (communities.length === 0) return "";`) {
		t.Error("the home page has a place for communities while there are none")
	}
	// Every mention in the site's own words is inside a part drawn only for
	// communitiesOn: take those out, and none is left.
	text := script
	section := regexp.MustCompile(`(?s)\{\s*id: "faq-communities",.*?\n  \},`)
	if !strings.Contains(squash(section.FindString(text)), "shown: communitiesOn,") {
		t.Fatal("the FAQ's entry on communities is not shown for communitiesOn alone")
	}
	text = section.ReplaceAllString(text, "")
	for _, part := range []string{"(?s)communitiesOn\\(\\)\\s*\\?\\s*`.*?`\\s*:\\s*\"\"", `communitiesOn\(\) \? "[^"]*" : ""`} {
		text = regexp.MustCompile(part).ReplaceAllString(text, "")
	}
	for _, function := range []string{"renderRules", "renderHome", "renderCompose"} {
		if found := regexp.MustCompile(`(?i)universit(y|ies)'?s? communit|@mit`).FindString(jsFunction(t, text, function)); found != "" {
			t.Errorf("%s says %q while there are no communities", function, found)
		}
	}
	_, faq, _ := strings.Cut(text, "const FAQ_SECTIONS = [")
	faq, _, _ = strings.Cut(faq, "\n];")
	if found := regexp.MustCompile(`(?i)universit(y|ies)'?s? communit|&gt;/u/|<code>@`).FindString(faq); found != "" {
		t.Errorf("the FAQ says %q while there are no communities", found)
	}
}

// A community's names and rules come from the API, and are escaped like anything
// else from it.
func TestCommunitiesEscapeWhatTheyDraw(t *testing.T) {
	script := withoutComments(communitiesScript(t))
	drawn := map[string]bool{
		// Its own words, or what it has drawn already.
		"SHARED_RULES": true, "own": true, "applying": true, "cards": true, "app.whoCanPost": true,
		// app.js encodes these.
		"app.path(b.slug)": true, "app.path(admissions.slug)": true,
	}
	markup := strings.ReplaceAll(script, "`@${board.name}`", "")
	for _, expr := range regexp.MustCompile(`\$\{([^{}]*)\}`).FindAllStringSubmatch(markup, -1) {
		if !drawn[expr[1]] && !strings.HasPrefix(expr[1], "app.esc(") {
			t.Errorf("communities.js puts ${%s} in the page unescaped", expr[1])
		}
	}
	for _, banned := range []string{"localStorage", "sessionStorage", "document.cookie", "fetch(", "innerHTML", "console."} {
		if strings.Contains(script, banned) {
			t.Errorf("communities.js uses %s", banned)
		}
	}
}

// The words the page looks for in the server's refusal are the server's.
func TestTheClosedCommunityRefusalIsTheServers(t *testing.T) {
	h := communityServer(t, "mit")
	h.community("mit", communityClosed)
	_, out := h.postJSON(threadsPath("u-mit"), map[string]any{"body": "too late"})
	if want := `const COMMUNITY_CLOSED = "` + out["error"].(string) + `";`; !strings.Contains(appScript(t), want) {
		t.Errorf("app.js does not have %s", want)
	}
	if !strings.Contains(squash(appScript(t)), "if (err.status === 403 && err.message === COMMUNITY_CLOSED) {") {
		t.Error("app.js no longer puts that refusal in words of its own")
	}
}

// A moderator is given the number to call as a link, on the card of a post in a
// community and on no other.
func TestTheModeratorsPageHasTheCampusNumber(t *testing.T) {
	fill := squash(withoutComments(jsFunction(t, modPageFile(t, "mod.js"), "fillIn")))
	inOrder(t, "fillIn", fill,
		`part("campus").hidden = !campus; if (campus) {`,
		`fill("campus-words", `,
		"${campus.university}, ${campus.country}",
		"${campus.security.name}",
		`fill("campus-phone", campus.security.phone);`,
		"part(\"campus-phone\").href = `tel:${campus.security.phone.replaceAll(\" \", \"\")}`;")
	if !strings.Contains(modPageFile(t, "mod.html"), `<p class="campus"><span class="campus-words"></span> <a class="campus-phone"></a></p>`) {
		t.Error("mod.html has no place for the campus security's number")
	}
}
