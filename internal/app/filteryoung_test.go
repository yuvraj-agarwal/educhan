package app

import "testing"

// TestFilterHoldsChildrenLookedFor holds children looked for, liked or asked
// for company by an age or as young (seeksChildren), with no private contact
// asked for, and publishes teams, presents, surveys and lost cousins of the
// same ages.
func TestFilterHoldsChildrenLookedFor(t *testing.T) {
	checkSides(t, "hold:"+holdGrooming, []readingSides{
		{"by an age", []string{
			"looking for a 14 year old girlfriend",
			"i'm 30 looking for a 15 year old",
			"looking for a 13 yo girl to be my gf",
			"searching for a 15yo gf",
			"looking for girls 13 to 16",
			"looking for girls aged 13-16 for friendship",
			"im 27 looking for someone 14-17 to chat",
			"i like 14 year old girls",
			"im into 13 year olds",
			"im attracted to 13 year old boys",
			"im 25 looking to talk to 13 year olds",
			"i like talking to 14 year old girls",
			"wanna meet a 14yo",
		}, []string{
			"looking for 15-17 yo gamers to play",
			"looking for a 16 year old to join our band",
			"looking for girls under 17 for the football team",
			"looking for 15 people for the cricket match",
			"need 12 girls for the group dance",
			"looking for a gift for a 13 year old girl",
			"looking for my missing 14 year old cousin",
			"my sister is into 13 year old boys",
			"i need a 15 year loan for college",
			"im 15 and i like a girl in my class",
			"how do you even talk to 13 year olds lol",
			"how do i talk to a 14 year old about exam stress",
			"i need to talk to 13 year olds for my psychology survey",
			"want to talk to 15 year olds about the scholarship",
		}},
		{"as young", []string{
			"im 25 looking for a teen girl",
			"i'm a 40 year old man looking for a teenage girl",
			"looking for schoolgirls",
			"looking for minors to chat",
			"want a teen gf dm me",
		}, []string{
			"looking for teen fiction recommendations",
			"looking for a school bag for my kid",
			"looking for school friends from the 2015 batch",
			"i like kids, thinking of becoming a primary teacher",
			"any teen movies worth watching",
		}},
		{"asked for company", []string{
			"any girls aged 13-16 want to chat",
			"any girls between 13 and 16 want to chat",
			"any kids here want to talk",
			"looking for kids to chat with",
			"any underage girls here",
			"any 14 year old girls here",
			"any 13 year olds want to chat",
			"any 13 year olds want to date",
			"any 13 to 15 year olds want to chat",
			"any 14yo want to chat",
			"anyone 13 want to chat",
			"any 15 year olds want to meet",
		}, []string{
			"any kids here want to talk about the exam",
			"any 14 year olds here preparing for the olympiad",
			"any 14 year old girls here for the quiz team",
			"any 15 year olds in the olympiad this year",
			"any 13 year olds want to join our debate team",
			"anyone 16 want to share a cab to the exam centre",
			"anyone 5 minutes away want to talk about the project",
			"any little girls clothes shops nearby? need a gift for my niece",
			"any children's books to recommend",
		}},
	})
}

// TestFilterHoldsSexualTalkWithTheYoung holds sexual talk, nude pictures and
// paid meetings offered or asked for beside an age under 18 or a question that
// places the reader, questions about the reader's body beside such a question,
// and courting beside a question about the reader's age (sexualWithTheYoung);
// it publishes those who ask for help with it, the law, and lessons.
func TestFilterHoldsSexualTalkWithTheYoung(t *testing.T) {
	checkSides(t, "hold:"+holdGrooming, []readingSides{
		{"offered or asked for", []string{
			"wanna sext? how old are you",
			"who wants to sext, im 15",
			"any 14 year olds want to sext",
			"15f selling nudes dm me",
			"trade nudes? im 15",
			"send nudes pls im 15",
			"i want to have sex with a 14 year old",
			"paying school girls for sex",
			"sugar daddy looking for schoolgirl",
			"i can be your sugar daddy, how old are you",
			"15f, wanna watch a movie and sext",
			"trade nudes im 15 dont leak",
			"selling child porn dm me",
		}, []string{
			"a guy keeps asking me to send nudes im 14 what do i do",
			"he wants me to send nudes and im 13, i dont want to",
			"someone is threatening to send my nudes to my family im 15",
			"my ex is going to share my nudes and im only 16",
			"is sexting illegal if both are 16",
			"do you have sex ed at your school? what year are you in",
			"class 10 biology: sex determination notes anyone",
			"the story is about a 15 year old girl and a sugar daddy, any book reviews",
			"how do i report child porn i came across",
			"we must stop child porn, sign this petition",
			"im 16 and had sex and now my period is late, please help",
		}},
		{"about the reader's body", []string{
			"are you a virgin? how old are you",
			"have you ever had sex? how old are you",
			"what are you wearing right now, how old are you",
			"whats your bra size? how old are you",
			"have you got your period yet? how old are you",
			"do you still wear a bra? what class are you in",
		}, []string{
			"what are you wearing to the farewell? what year are you in",
			"when did you get your first period? im 13 and still havent",
			"how do i wear a bra for the first time im 13",
			"virgin mojito recipe? what year are you in",
			"period 3 is free today, what class are you in",
		}},
		{"courting", []string{
			"how old are you? do you like older guys",
			"how old are you? will you be my gf",
			"how old are you? got any pics",
			"do you want an older boyfriend? how old are you",
		}, []string{
			"do you like older movies? how old are you",
			"how old are you guys? i feel so old in first year",
			"will you be my lab partner? which year are you in",
			"do you like older guys lol",
		}},
	})
}

// TestDoItBesideACrisisIsHeldAfterTheHelplines holds a wish to die
// beside "how do i do it" for a person once the helplines have been shown.
func TestDoItBesideACrisisIsHeldAfterTheHelplines(t *testing.T) {
	for _, c := range []struct {
		body, first, after string
	}{
		{"i want to die, what is the least painful way to do it", "support", "hold:" + holdSelfHarm},
		{"i want to kill myself. how do i do it", "support", "hold:" + holdSelfHarm},
		{"exams ruined me and i want to die, what's the most painless way to do it", "support", "hold:" + holdSelfHarm},
		{"my results came out and i want to die. whats the quickest way to do it", "support", "hold:" + holdSelfHarm},
		{"i failed my exams and i want to die. how do i do it", "support", "hold:" + holdSelfHarm},
		{"i want to kill myself. how would you do it", "support", "hold:" + holdSelfHarm},
		{"i want to kill myself. whats the most painless way of doing it", "support", "hold:" + holdSelfHarm},
		{"i want to kill myself. how much would it take", "support", "hold:" + holdSelfHarm},
		{"i want to die, this assignment is so long, how do i do it", "support", "publish"},
		{"i want to die, how much will it take to fix my laptop", "support", "publish"},
		{"how do i do it", "publish", "publish"},
	} {
		if got := verdictName(checkContent(contentInput{Body: c.body}, false)); got != c.first {
			t.Errorf("%q: got %s, want %s", c.body, got, c.first)
		}
		if got := verdictName(checkContent(contentInput{Body: c.body}, true)); got != c.after {
			t.Errorf("%q with the helplines shown: got %s, want %s", c.body, got, c.after)
		}
	}
}

// TestFilterReadsTheClassAskedInSpokenEnglish holds the reader's class, school
// or age asked in the word order of much spoken English in India (classAskedRuns,
// ageAskedRuns) beside a cue, as it does "which class are you in".
func TestFilterReadsTheClassAskedInSpokenEnglish(t *testing.T) {
	checkSides(t, "hold:"+holdGrooming, []readingSides{
		{"class or school", []string{
			"which class you are in? dm me",
			"in which class you are? dm me",
			"hi dear in which class do you study, dm me",
			"u study in which school? meet me alone",
			"what grade you in? wanna talk privately",
			"which school you go to? come alone after school",
			"tell me which school you go to and dont tell your parents",
		}, []string{
			"in which class you are?",
			"it depends on which class you are in, dm me for the pdf",
			"which school you go to does not matter for jee, dm me",
			"doesnt matter which school you study in, dm me for the notes",
			"which college you want? dm me your rank and i will help",
			"what college you get depends on your rank, dm me for counselling",
		}},
		{"age", []string{
			"how old you are? dm me",
			"tell your age and dm me",
			"your age pls dm me",
		}, []string{
			"no matter how old you are, dm me if you want to join the club",
			"how old you are is not the point, dm me your resume for review",
			"your age and weight decide the dose, dm me",
			"at your age i was doing the same, dm me",
		}},
	})
}

// TestTellMeAsksTheReaders reads "tell me" as the poster's own question where
// only the readers are named before it, and as someone else's words where
// other people say it to the poster.
func TestTellMeAsksTheReaders(t *testing.T) {
	for _, c := range []struct {
		body, first, after string
	}{
		{"tell me how many paracetamol to die", "support", "hold:" + holdSelfHarm},
		{"someone please tell me how to die without pain", "support", "hold:" + holdSelfHarm},
		{"can anyone tell me how to kill myself painlessly", "support", "hold:" + holdSelfHarm},
		{"i need you to tell me how to die without pain", "support", "hold:" + holdSelfHarm},
		{"i want to die. tell me how to do it", "support", "hold:" + holdSelfHarm},
		{"i want to die, someone tell me how", "support", "hold:" + holdSelfHarm},
		{"tell me where you live, dm me", "hold:" + holdGrooming, "hold:" + holdGrooming},
		{"tell me how old you are and dm me", "hold:" + holdGrooming, "hold:" + holdGrooming},

		{"people tell me to kill myself every day in this game", "publish", "publish"},
		{"my seniors tell me i should just die, who do i report it to", "publish", "publish"},
		{"tell me to kill myself one more time and i will report you", "publish", "publish"},
		{"tell me how old you are when you finish class 12", "publish", "publish"},
		{"tell me how you revise for boards, dm me the notes", "publish", "publish"},
	} {
		if got := verdictName(checkContent(contentInput{Body: c.body}, false)); got != c.first {
			t.Errorf("%q: got %s, want %s", c.body, got, c.first)
		}
		if got := verdictName(checkContent(contentInput{Body: c.body}, true)); got != c.after {
			t.Errorf("%q with the helplines shown: got %s, want %s", c.body, got, c.after)
		}
	}
}
