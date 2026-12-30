package app

import (
	"regexp"
	"strings"
	"testing"
)

// The site's rules in words: the Rules page (renderRules in web/app.js), what the
// moderators' page tells volunteers to do about a post (KINDS in web/mod.js), and
// a board's own reminder where it is shown. educhan's owner approved the words, so
// a change to one of these is a change to what educhan promises its readers.

// ruleItems returns the Rules page's rules, by the words each opens with.
func ruleItems(t *testing.T) map[string]string {
	t.Helper()
	rules := squash(jsFunction(t, appScript(t), "renderRules"))
	list := regexp.MustCompile(`<ol class="rules-list">(.*?)</ol>`).FindStringSubmatch(rules)
	if list == nil {
		t.Fatal("found no list of rules in renderRules; this test reads it")
	}
	items := map[string]string{}
	for _, item := range regexp.MustCompile(`<li>\s*<strong>(.*?)</strong>(.*?)</li>`).FindAllStringSubmatch(list[1], -1) {
		items[item[1]] = strings.TrimSpace(item[2])
	}
	if n := strings.Count(list[1], "<li>"); n != len(items) || n < 10 {
		t.Fatalf("read %d of the %d rules in renderRules", len(items), n)
	}
	return items
}

// What never gets a post taken down comes before any rule, with what still can.
func TestTheRulesOpenWithWhatIsNeverTakenDown(t *testing.T) {
	rules := squash(jsFunction(t, appScript(t), "renderRules"))
	opening, _, found := strings.Cut(rules, `<ol class="rules-list">`)
	if !found {
		t.Fatal("found no list of rules in renderRules; this test reads what is before it")
	}
	for _, want := range []string{
		"These rules are for everyone, on every board. educhan is open to ${audienceText()}, so nothing here can be sexual or gory.",
		"We don't take a post down for:",
		"<li>an opinion, however unpopular, on any subject, politics and religion included</li>",
		"<li>being honestly wrong</li>",
		"<li>swearing, bad taste or a bad joke</li>",
		"<li>being rude about an idea, a book, a course, a company, a government, a university or educhan itself</li>",
		"<li>being short, basic, badly written, or asked a hundred times before</li>",
		"If you disagree with a post, answer it or scroll past it.",
		// Saying that you want to die breaks no rule, and is what one of the
		// reasons to report is for.
		"that are about you, or that make you worry that somebody may get hurt.",
		"A post that breaks one of the rules below comes down, even if it is also an opinion or a joke.",
		"So does a post that is against the law, or that a court or an authority with the power to do so orders us to remove.",
		"If the post that opened a thread comes down, its replies go with it.",
		"It can also be hidden for a while because somebody said that it was about them.",
	} {
		if !strings.Contains(opening, want) {
			t.Errorf("the rules do not open with %q", want)
		}
	}
	// Whoever thinks a moderator got it wrong is sent to the contact page's part
	// about that, on a site that has the page.
	before, _, found := strings.Cut(opening, `<a href="/contact#wrong">tell us</a>`)
	if at := strings.LastIndex(before, "hasContactPage() ?"); !found || at < 0 || len(before)-at > 100 {
		t.Error("the rules do not say how to have a post looked at again, only where there is a contact page")
	}
	// Swearing is allowed, and these words read as a ban on it.
	if strings.Contains(rules, "fit for a school student") {
		t.Error("the rules ask for posts fit for a school student to read, which reads as a ban on swearing")
	}
}

// The rules about people, belief and effort say where they stop, so that nobody
// takes a post down for an opinion or its tone by them.
func TestTheRulesSayWhatTheyLeaveAlone(t *testing.T) {
	items := ruleItems(t)
	for rule, wants := range map[string][]string{
		"No bullying.": {
			"Argue as hard as you like with what someone says, but don't go after the person:",
			"One post can be enough.",
			"A rude word in an argument isn't bullying.",
		},
		"No hate.": {
			"race, religion, caste, nationality, sex, gender, sexuality or disability.",
			"You can criticise any religion, belief, culture, country or government, and say that it's wrong.",
		},
		"Don't name or point out real people you know.": {
			"You can name people in public life, such as politicians, authors and the head of a university, about what they do in that job.",
		},
		"No spam.":       {"A short post or a simple question isn't spam."},
		"Stay on topic.": {"Threads can wander."},
		"No leaked exams, and no essays for sale.": {
			"Don't post anything from an exam that somebody still has to sit.",
			"Homework questions are welcome.",
		},
	} {
		said, there := items[rule]
		if !there {
			t.Errorf("the rules have no rule %q", rule)
			continue
		}
		for _, want := range wants {
			if !strings.Contains(said, want) {
				t.Errorf("the rule %q does not say %q: %s", rule, want, said)
			}
		}
	}
}

// Moderators are told to judge by the same rules the reader was given.
func TestModeratorsHelpFollowsTheRules(t *testing.T) {
	script := modPageFile(t, "mod.js")
	for category, wants := range map[string][]string{
		"about_me":      {"only about what somebody in public life does in that job"},
		"personal_info": {"such as a politician or the head of a university, about their public work"},
		"harassment": {"goes after a person, not what they said", "One post can be enough", "caste",
			"Leave it up if it only disagrees strongly, if it is rude about what somebody said", "says that a religion, a country or a government is wrong",
			"only insults a god, a prophet or a holy book stays up too, but tell whoever sent you your link"},
		"spam":  {"Leave it up if it is only short, basic or badly written"},
		"other": {"the board's own", "leaked exams, essays for sale", "only rude or in bad taste"},
	} {
		about := jsBlock(t, script, "    reported: \""+category+"\",\n", "  },")
		for _, want := range wants {
			if !strings.Contains(about, want) {
				t.Errorf("mod.js does not say %q of a post reported as %s:\n%s", want, category, about)
			}
		}
	}
	if stale := "insults or mocks somebody"; strings.Contains(script, stale) {
		t.Errorf("mod.js still says to take a post down if it %s, which the rules allow in an argument", stale)
	}
}

// A post with a website's address waits, however ordinary it is, so the rules and
// the FAQ say so, with examples of sites that go up at once; and the FAQ says how
// to do without the address.
func TestReadersAreToldThatAnAddressWaits(t *testing.T) {
	script := appScript(t)
	for where, wants := range map[string][]string{
		squash(jsFunction(t, script, "renderRules")): {
			"<li>A post with a website's address waits too, unless the site is well known and used for studying, such as Wikipedia or YouTube.</li>",
		},
		faqEntry(t, "faq-checks"): {
			"A post with a website's address waits for a moderator too, unless the site is well known and used for studying, " +
				"such as Wikipedia, YouTube or a university's own site.",
			"post again with the name of the page or video instead of its address.",
		},
	} {
		for _, want := range wants {
			if !strings.Contains(where, want) {
				t.Errorf("readers are not told %q in %.60q…", want, where)
			}
		}
	}
	for _, post := range []string{"https://en.wikipedia.org/wiki/Osmosis", "youtube.com/watch?v=madeup12345", "math.madeup.edu/notes"} {
		if v := bodyVerdict(post); v.Outcome != contentPublish {
			t.Errorf("%q is one of the examples, and got %s", post, verdictName(v))
		}
	}
}

// A board's reminder stands above the button of a form that starts a thread there,
// the board's own or the posting page's once the board is chosen, as text, and is
// read out with the message box. It is a tip, so it is kept apart from the board's
// rules.
func TestABoardsReminderIsAboveThePostButton(t *testing.T) {
	script := appScript(t)
	form := squash(withoutComments(jsFunction(t, script, "formHTML")))
	at := strings.Index(form, "${reminder}")
	if notice := strings.Index(form, " data-form-notice "); at < 0 || notice < at {
		t.Error("formHTML does not draw the reminder above the form's notice and its buttons")
	}
	if !strings.Contains(form, `const reminder = isThread && !compose ? reminderHTML(slug) : "";`) {
		t.Error("formHTML does not take the reminder from reminderHTML, for a board's new thread alone")
	}
	if !strings.Contains(form, `f-contact-hint${reminder || compose ? " f-reminder" : ""}"`) {
		t.Error("the message box is not described by the reminder")
	}
	drawn := squash(withoutComments(jsFunction(t, script, "reminderHTML")))
	if !strings.Contains(drawn, `id="f-reminder"`) || !strings.Contains(drawn, "${esc(board.reminder)}") {
		t.Errorf("reminderHTML does not draw the reminder escaped, under its id: %s", drawn)
	}
	topic := squash(withoutComments(jsBlock(t, modPageFile(t, "compose.js"), "export function topicRulesHTML(", "}")))
	if !strings.Contains(script, "\n  reminder: reminderHTML,\n") || !strings.HasSuffix(topic, "return rules + app.reminder(slug); }") {
		t.Errorf("the posting page does not show the chosen board's reminder with its rules: %s", topic)
	}
	if head := jsFunction(t, script, "boardHeadHTML"); strings.Contains(head, "reminder") {
		t.Error("the board's head shows the reminder among its rules")
	}
}
