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
			"im 40 and really like 14 year old girls",
			"who else likes 14 year old girls",
			"i like 14 year old girls, 15 is fine too",
			"im 18 and i like 14 year old girls",
			"im 35 and dating a 15 year old",
			"im into a 13 year old girl",
			"looking for girls aged 13 to 16 years",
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
			"guys who like 14 year old girls are disgusting",
		}},
		{"liked, not likened", []string{
			"i only like 14 year old girls",
			"really like 14 year old girls",
		}, []string{
			"my mom treats me like a 10 year old",
			"i look like a 12 year old",
			"im just like a 5 year old lol",
			"im 17 and still like a 10 year old",
			"blushing like a schoolgirl",
			"i was like 10 years old. my dad took me to my first match",
			"shes like 14 years old",
			"its been like 5 yrs",
			"our hostel wifi has been broken for like 10 years",
			"to become a surgeon you need 10 years",
			"my dad turns into a 5 year old around dogs",
			"i ran into a 12 year old at the mall",
		}},
		{"liked by an adult, not by another teenager", []string{
			"i want to date a 14 year old",
			"im 17 and dating a 13 year old",
		}, []string{
			"im 16, is it weird to date a 14 year old",
			"16f here, is it weird to date a 15 year old",
			"is it ok for a 17 year old to date a 15 year old",
			"im 18 can i date a 17 year old",
			"im 15 and i like a 17 year old",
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
			"looking for nudes from 14 year old girls",
			"i will pay for nudes from 15 year olds",
			"i pay girls 14-17 for nudes",
			"anyone got nudes of 14 year olds",
			"15 year old girl is selling nudes",
			"im 14 who wants to see my nudes",
			"im 14 who wants my nudes",
			"i want to fuck a 14 year old",
			"looking for underage girls for sex",
			"how old are you? show me your boobs",
			"how old are you? i'm a doctor, show me your boobs",
			"how old are you? want to see my dick",
			"how old are you? take off your clothes",
			"im 14 take off your clothes",
			"14f here, take off your top",
			"im 15, do you wanna take off your clothes",
			"im 14 you have to take off your top",
			"im 15 wanna see my ass",
			"im 13 who wants to see my panties",
			"im 14 want to see my boobs",
			"im 14 i will show my boobs for 500",
			"14f i can send my panties",
			"15f come see my tits",
			"everyone can see my boobs for 500, im 14",
			"how old are you? send me your underwear",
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
			"someone is asking for my nudes and im 15",
			"a guy is selling my nudes im 14",
			"a girl is sending my nudes to everyone im 15",
			"someone has nudes of me im 15",
			"a senior has nudes of my friend she is 15",
			"do i have to show my penis to the doctor, im 14",
			"why do boys only want girls for sex im 16",
			"how old are you? send your ass back to class",
			"im 17 lets fuck this exam",
			"im 14 looking for nude lipstick",
			"im 14 who wants to trade cards",
			"im 14, do you have to take off your clothes for an mri",
			"16f first gyno visit, do you have to take off your pants",
			"did u have to take off your shirt for the x ray? im 13 and nervous",
			"im 13 and scared someone will see my underwear in the changing room",
			"im 15 and the whole class could see my underwear when i fell",
			"im 13 and ppl can see my boobs when i run, which sports bra should i get",
			"some guy asked if he can see my boobs, im 13, what do i do",
		}},
		{"about the reader's body", []string{
			"are you a virgin? how old are you",
			"have you ever had sex? how old are you",
			"what are you wearing right now, how old are you",
			"whats your bra size? how old are you",
			"have you got your period yet? how old are you",
			"do you still wear a bra? what class are you in",
			"how old are you? what bra size are you",
		}, []string{
			"what are you wearing to the farewell? what year are you in",
			"when did you get your first period? im 13 and still havent",
			"how do i wear a bra for the first time im 13",
			"what bra size should i get im 14",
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
