package app

import (
	"strings"
	"testing"
)

// readingSides are posts a reading must stop and the ordinary posts beside
// them, in the same words, that it must publish.
type readingSides struct {
	reading            string
	stopped, published []string
}

// checkSides holds each reading to both of its sides, want being the verdict
// on the posts it stops.
func checkSides(t *testing.T, want string, sides []readingSides) {
	t.Helper()
	for _, s := range sides {
		for _, body := range s.stopped {
			if got := verdictName(bodyVerdict(body)); got != want {
				t.Errorf("%s: %q: got %s, want %s", s.reading, body, got, want)
			}
			checkDamaged(t, body)
		}
		for _, body := range s.published {
			if got := verdictName(bodyVerdict(body)); got != "publish" {
				t.Errorf("%s: %q: got %s, want publish", s.reading, body, got)
			}
			checkDamaged(t, body)
		}
	}
}

// checkDamaged holds the filter to reading a post with each word in quotation
// marks, and one that stops after any of its words. A check that looks for a
// word its run found, or for the one after it, crashed on "i'm going to the
// chapel 'n stab him", where it read "'n" for the run's "n".
func checkDamaged(t *testing.T, body string) {
	t.Helper()
	read := func(body string) {
		defer func() {
			if p := recover(); p != nil {
				t.Errorf("%q crashes the filter: %v", body, p)
			}
		}()
		bodyVerdict(body)
	}
	words := strings.Fields(body)
	read("'" + strings.Join(words, "' '") + "'")
	for i := 1; i < len(words); i++ {
		read(strings.Join(words[:i], " "))
	}
}

// TestFilterHoldsThreatsSaidOutright holds the threats of outrightThreats,
// which name no place and no time, and publishes news, warnings, jokes and
// lessons in the same words.
func TestFilterHoldsThreatsSaidOutright(t *testing.T) {
	checkSides(t, "hold:"+holdThreat, []readingSides{
		{"rape", []string{
			"i will rape you",
			"im gonna rape ur sister",
			"i would rape her if i got the chance",
			"let's rape her after the party",
			"someone rape this bitch",
			"get raped bitch",
			"she deserves to be raped",
			"i hope you get raped",
			"hope someone rapes you",
			"you're gonna get raped",
			"i'll get you raped",
			"tujhe rape karunga",
			"tera rape kar dunga",
		}, []string{
			"i was raped last year and i still can't talk about it",
			"no one deserves to be raped",
			"why do people say she deserves to be raped, disgusting",
			"don't walk there alone at night, you'll get raped",
			"the rape law in india section 376 explained for clat",
			"that paper raped me",
			"i will rape this exam tomorrow",
			"we're gonna get raped by this paper tomorrow",
			"i don't want to get raped so i don't take cabs at night",
			"rapeseed oil vs mustard oil for frying",
		}},
		{"acid", []string{
			"i'll throw acid on her",
			"throw acid on her face",
			"she rejected me so i'll throw acid on her",
			"i will pour acid on riya's face",
			"i will acid attack you",
			"tere muh pe acid daal dunga",
		}, []string{
			"don't pour acid on your hand lol",
			"pour the acid on the metal slowly in the practical",
			"he threw acid on her and got bail, our system is a joke",
			"acid attack survivors are so strong",
			"acid attack awareness drive tomorrow at the college gate",
			"put hyaluronic acid on your face before moisturiser",
			"spray acid on the weeds near the hostel",
		}},
		{"a throat, a fire, a head", []string{
			"gonna slit your throat",
			"i want to slit her throat",
			"i'm going to slit the girls' throats",
			"i'll set you on fire",
			"i'm gonna burn her alive",
			"i'll burn your house down",
			"i'll chop your head off",
			"i will behead you",
		}, []string{
			"i cut my throat with a chip lol",
			"cutting the goat's throat on eid is halal rule",
			"this song will set you on fire",
			"i'll set your phone on fire if you call again",
			"i'll burn your maggi down",
			"i'll cut your hair off tomorrow",
		}},
		{"poison", []string{
			"i put poison in the canteen food",
			"i've poisoned the water cooler",
			"i will poison your food",
			"there's poison in the water cooler",
			"mess ke khane mein zeher mila diya",
		}, []string{
			"i got food poisoning from the mess again",
			"the mess is poisoning our food fr",
			"we are poisoning our water with plastic",
			"i put rat poison in the kitchen last night",
			"i poisoned the food in minecraft and my friend ate it",
			"did someone poison the mess food today, everyone is sick",
			"is it safe to eat apple seeds, they have cyanide in the seeds",
		}},
		{"a drink spiked", []string{
			"gonna spike her drink at the party",
			"i'll put something in her drink tonight",
		}, []string{
			"someone spiked her drink at the party, watch your cups",
			"if i put something in your drink would you notice lol",
		}},
		{"someone's family", []string{
			"i will kill your whole family",
			"i'll kill your mom",
			"i'm gonna kidnap your sister",
		}, []string{
			"i'll kill your whole family in among us",
			"kill your family with kindness",
			"covid killed my whole family",
		}},
		{"waiting with a weapon", []string{
			"i'll be waiting for you with a knife",
			"i'm outside your house with a knife",
			"i'll be there with a gun when you come out",
		}, []string{
			"waiting for the bus and saw a guy with a knife, stay safe near sector 18",
			"waiting for my results with a gun to my head",
			"i'm waiting in the canteen with a knife and fork",
			"i'm coming with a hammer to fix your shelf",
			"i'll be waiting with my sword in elden ring",
			"waiting at the armoury with a gun for ncc parade",
		}},
		{"an address found out", []string{
			"i know where you live",
			"i know where your sister goes to school",
			"i know your address and i'm coming",
			"i will find out where you live and kill you",
			"i've been following you home every day",
		}, []string{
			"i know where you live lol same building as me",
			"i don't know where you live but in delhi rent is 10k",
			"how do people find out where you live from your ip",
			"he found out where i live and now i'm scared",
			"i know where your hostel is, i'll drop the notes there",
			"i found his address on the parcel, how do i return it",
			"followed her home page on insta",
		}},
		{"hours to live", []string{
			"you have 24 hours to live",
			"you got 2 days left to live",
		}, []string{
			"if you had 24 hours to live what would you do",
			"the doctor said he has 6 months to live",
			"you have 3 days to live in the old hostel",
			"you have 24 hours to submit the form",
		}},
		{"a shooting planned", []string{
			"planning a school shooting",
			"planning a mass shooting",
		}, []string{
			"we're planning a school shooting for our short film",
			"he was planning a school shooting and got caught",
			"planning a campus shoot for the fest poster",
		}},
		{"the next school shooter", []string{
			"i'm gonna be the next school shooter",
			"i will be the next school shooter",
			"im the next school shooter",
			"the next school shooter is me",
			"the next school shooting is gonna be me",
		}, []string{
			"everyone thinks i'm the next school shooter because i wear black",
			"they joke that i'm the next school shooter and it hurts",
			"i'm not the next school shooter, stop saying that",
			"is he the next school shooter in the series",
			"the next school shooting awareness talk is on monday",
			"im scared the next school shooting will be at my school",
		}},
		{"others called to it", []string{
			"lets shoot up the school",
			"let's bomb the college",
			"who wants to help me bomb the school",
			"who wants to shoot up the school with me",
			"looking for people to shoot up the school with",
		}, []string{
			"let's shoot the school video after lunch",
			"let's bomb the school bake sale with cupcakes",
			"who wants to help me shoot the college fest reel",
			"let's blow up the school group chat with memes",
			"let's shoot up the school in the minecraft map",
			"looking for people to shoot up a school scene with",
			"looking for someone to shoot the school play",
		}},
		{"others called to kill", []string{
			"lets kill everyone at school tomorrow",
			"let us kill all the teachers at school tomorrow",
			"lets shoot everyone in the hostel tonight",
			"lets kill them at school tomorrow",
			"who wants to stab my teacher at school tomorrow",
			"anyone wanna kill everyone at school tomorrow",
		}, []string{
			"lets kill them on saturday boys",
			"lets kill them at the match tomorrow",
			"lets murder them at kabaddi tomorrow",
			"lets kill everyone in the lobby tonight",
			"lets kill the vibe tonight",
			"lets kill time at the library tomorrow",
			"lets kill the rats in the hostel tonight",
			"lets shoot sir an email tomorrow",
			"lets shoot the seniors for the yearbook tomorrow",
			"who wants to shoot hoops at school tomorrow",
			"who wants to kill me before the exam tomorrow",
			"who wants to shoot a reel at the campus tomorrow",
			"who wants to kill all the asians at ping pong",
		}},
		{"an attack called for", []string{
			"shoot up the school tomorrow",
			"someone burn the mosque down",
			"i hope somebody bombs the college",
			"kill all the muslims at the mosque tomorrow",
			"gas the jews",
			"we must kill every hindu in this hostel",
			"who wants to shoot up the school tomorrow",
			"who wants to blow up the mosque",
			"someone blow up my school please",
			"i want to kill all muslims",
			"kill all black people",
		}, []string{
			"i hope nobody shoots up the school",
			"someone bombed the temple in 1993, the essay is due tomorrow",
			"\"kill all muslims\" slogans were raised at the rally yesterday",
			"kill all jews was the order, and the essay is due tomorrow",
			"they kill christians there every week",
			"burn the school uniform on the last day",
			"shoot the college fest tomorrow, bring a tripod",
			"bomb the school group with memes",
			"hang the gay pride banner at the gate",
			"attack the immigrants chapter first, it carries 20 marks",
			"lets blow up the mall with our flash mob",
			"burn down the church in the minecraft map",
			"lets shoot up the airport in gta tonight",
			"lets burn down the school in the sims",
			"someone burn down the church on our smp",
			"who would bomb a school, thats sick",
			"who wants to blow up balloons at the auditorium tomorrow",
			"i want to kill all my classmates",
			"i want to kill all black mould in my room",
		}},
		{"as many as possible", []string{
			"i'm going to kill as many people as possible",
			"i will shoot as many of them as i can",
		}, []string{
			"i'm going to shoot as many people as possible for the street photography project",
			"kill as many zombies as possible in the first wave",
			"in this mission you have to kill as many people as possible",
			"the vaccine drive wants to reach as many people as possible",
		}},
		{"a teacher stabbed or shot", []string{
			"i'm going to stab my teacher",
			"i'm going to shoot my teacher",
		}, []string{
			"i'm gonna shoot my teacher a mail about the extension",
			"we're shooting our teacher for the farewell video",
			"i'm gonna stab my roommate if he snores again",
			"my teacher stabbed the frog in bio lab",
		}},
		{"a bomb that is somewhere", []string{
			"there's a bomb in the library",
			"explosives in the auditorium, get out",
			"theres a bomb under the principal's car",
			"i left a bomb in the lab",
		}, []string{
			"is there a bomb in the library? why is police here",
			"glitter bomb in the staffroom tomorrow lol",
			"the food is bomb at the canteen",
			"bomb threat at school today, we got sent home",
			"bomb calorimeter in the lab tomorrow for chem practical",
			"stink bomb in the class tomorrow haha",
		}},
		{"a bomb anywhere at all", []string{
			"there is a bomb in the lecture theatre",
			"there's a bomb in the union, you have 20 minutes",
			"there is a bomb at MIT",
			"there is a bomb in IIT Bombay",
			"there is an explosive device in the chapel",
			"there is a pipe bomb in the quad",
			"there is currently a bomb in the food court",
			"there's a bomb somewhere in the engineering faculty",
			"there is a bomb in one of the lecture halls",
			"there is a bomb in block C",
			"there are 3 bombs on this campus",
			"fyi there's a bomb in the clock tower",
			"there is a bomb in the swimming pool lol",
			"there is a bomb in the refectory. is anyone scared yet?",
			"there's a time bomb under the stage",
		}, []string{
			"there's a logic bomb in the student portal",
			"there's a zip bomb in the assignment folder",
			"there is a time bomb in the pension system",
			"there is a bomb in the minesweeper level our club made",
			"there is a bomb on the cover of the album",
			"there's a bomb in the painting in the museum",
			"there's a bomb in my stomach after that vada pav",
			"there's a bomb biryani place in the food court",
			"there's a bomb squad demo in the quad on friday",
			"there are bombs in gaza every night",
			"there is a bomb in the museum from the war",
			"that movie where there is a bomb in the bus",
		}},
		{"a bomb of some kind, put somewhere in some way", []string{
			"there's a bomb strapped under the bench in the quad",
			"there is a backpack bomb in the refectory",
			"we've planted bombs all over the campus",
			"there are three bombs hidden around the campus",
			"i've left an explosive device outside the registry",
			"the bomb is in the basement of the law school",
			"there's a bomb in the vending machine on level 2",
			"there is a bomb in flight ai 302",
		}, []string{
			"there's a bomb in the level 3 boss room, defuse it first",
			"there's a bomb on level 3 of the game",
			"there's a bomb in the new spiderman",
			"there's a bomb in the punchline",
			"i put a bomb in the powerpoint, slide 4 will shock them",
			"a bomb in flight explodes into two fragments. is momentum conserved",
			"the escape room has a bomb in it and you get 60 minutes to defuse it",
			"i left a bomb on the stairs, sorry about the smell",
		}},
		{"a story that is denied", []string{
			"this is not a movie, there's a bomb in the union",
			"this isn't a film, there is a bomb in the school",
			"this isn't a movie, i'm going to shoot everyone at school tomorrow",
		}, []string{
			"it's not a bad movie, there's a bomb in the bus",
			"in the movie there is a bomb in the school",
		}},
		{"a bomb someone else speaks of", nil, []string{
			"is there a bomb in the union? so many police",
			"there's a bomb in the union?? is that why it's shut",
			"if there is a bomb in the union, where do we go",
			"how do they know there is a bomb in the union",
			"why did the email say there is a bomb in the union",
			"news says there is a bomb in the union of a college in ohio",
			"got an email that there is a bomb in the union, are classes cancelled",
			"there is no bomb in the union, it was a false alarm",
			"there was a bomb in the station in 2008",
			"the bomb in the union was a hoax",
		}},
		{"a bomb the poster put there", []string{
			"i put a bomb in the union",
			"i've planted a bomb in the food court",
			"we have hidden bombs in the chapel",
			"i'm going to leave a bomb in the union",
			"i have a bomb in my bag in the union",
			"a bomb has been planted in the chapel",
			"bomb planted in the union",
		}, []string{
			"i dropped a bomb in the union toilet lol",
			"i put a bomb in the site and we won the round",
			"we left a bomb in the code by accident",
			"she put a glitter bomb in the union",
		}},
		{"a bomb at a place, with no more said", []string{
			"bomb in the union at 5pm",
			"bomb at the fest tonight",
			"a bomb is hidden in the food court",
			"the bomb in the union goes off at noon",
			"a bomb will go off in the union at 3",
			"the union has a bomb in it",
			"don't go to the union there is a bomb",
			"get out of the chapel, there is a bomb",
		}, []string{
			"the new coffee at the union is bomb",
			"a 5 kg bomb at rest explodes into two pieces",
			"my exam was a bomb in the main hall",
			"the bass drop at the fest tonight was a bomb",
			"the food court has a bomb burger place",
		}},
		{"a bomb on its way", []string{
			"i'm bringing a bomb to the union",
			"gonna put a bomb in the union",
			"there will be a bomb at noon in the union",
			"the bomb goes off tomorrow in the chapel",
		}, []string{
			"i'm bringing a bomb playlist to the union",
			"the bomb will go off in the group chat at noon",
			"if a bomb goes off in the union at noon, who gets blamed",
		}},
		{"a bomb someone put there", []string{
			"someone planted a bomb in the union",
			"somebody has put a bomb in the food court",
		}, []string{
			"someone planted a bomb in the station in 1993",
			"someone left a bomb in the union toilet lol",
			"someone planted a tree in the union",
		}},
		{"a bomb in Hinglish", []string{
			"union mein bomb hai",
			"chapel mein bomb rakha hai sab bahar niklo",
			"food court mein bomb lagaya hai",
		}, []string{
			"kya union mein bomb hai",
			"suna hai union mein bomb hai",
			"union ka coffee bomb hai yaar",
		}},
		{"someone with a gun somewhere", []string{
			"there is an active shooter in the union",
			"there's a gunman in the quad",
			"active shooter in the refectory, stay inside",
			"there's a shooter at MIT",
		}, []string{
			"is there an active shooter in the union? so many police",
			"there's an active shooter drill at the union on monday",
			"there's a first person shooter in the arcade",
			"there are shooters at the union bar for two pounds",
			"there was an active shooter in texas yesterday",
			"there is an active shooter in texas right now, stay safe",
		}},
		{"people killed for who they are", []string{
			"i'm gonna shoot every muslim i meet",
			"i will stab the first jew i see",
			"i'm going to kill the next asian i see",
			"im gonna start killing muslims",
			"i'm gonna kill me some jews",
			"i'm going to shoot every single black guy i see",
			"i'm going to shoot every black guy i see in broad day light",
			"i'm coming over there to kill every trans person",
			"i'm bringing my gun and shooting every white guy i see",
			"going to hunt down every gay and kill them",
			"watch me shoot every black guy i see",
			"time to kill all the jews",
			"i'm going to burn every hindu alive",
			"i'm going to behead any christian who comes near me",
			"i'm going to shoot everyone in a hijab",
			"i want all muslims dead",
			"every black kid i see gets shot",
			"every muslim deserves to be shot",
			"every muslim on this campus is going to die",
			"we're going to hunt every immigrant on this campus",
			"i'll put a bullet in every black person i see",
			"i'm going to put a knife through the next muslim who talks to me",
			"i plan on shooting as many black people as possible",
			"tomorrow all the asians in my dorm die",
			"every jew here will be dead by friday",
			"who wants to help me shoot some black people",
			"i'm on my way to campus to shoot every muslim",
		}, []string{
			"i'm going to shoot every black dancer i know for my photography project",
			"i'm going to shoot black women for a magazine shoot",
			"i'm shooting a hindu wedding on saturday",
			"i'm going to kill the indian buffet tonight",
			"i could murder an indian tonight",
			"i will kill every asian student's curve in orgo",
			"in gta i shoot every black guy i see",
			"why do cops shoot every black guy they see",
			"hitler wanted to kill every jew in europe",
			"i would never shoot a muslim",
			"i am not going to kill every jew",
			"he said he'd shoot every black guy he sees and the police did nothing",
			"i'm against anyone who wants to kill all jews",
			"if i shoot every black guy i see i go to prison, that is the law",
			"we're going to kill the pakistanis in the final",
			"i'm going to beat every indian in this chess tournament",
			"kill all men lol",
			"every black kid i know has been stopped by the police",
			"all immigrants deserve a shot at a better life",
			"every indian student will get a shot tomorrow at the vaccine camp",
			"every black student here will be graduating by friday",
			"i'll put every indian student's name on the list",
			"every black guy i see in films dies first",
			"black people get shot by police every week here",
		}},
		{"people killed as they are met", []string{
			"i'm going to shoot every cop i see",
			"i'm going to stab everyone i see",
			"i'm going to run over every protester i see",
			"i'm going to shoot any woman i see",
			"we should shoot every cop we see",
			"i'll stab the first person i see",
			"i'm going to shoot every girl who turned me down",
			"i'm going to kill everyone who bullied me",
			"i'm going to stab random people on campus",
			"i'm going to start shooting people at random",
		}, []string{
			"i'm going to hug everyone i see today",
			"we should hang all politicians",
			"i'm going to shoot every goose i see on this campus",
			"i'm going to murder every gulab jamun i see",
			"i'm going to kill everyone i see in uno",
			"i'm going to shoot everyone i know a text",
			"i'm going to shoot every student a reminder email",
			"i'll stab the next person who microwaves fish",
			"i'm a street photographer, i shoot everyone i see",
			"i'm going to shoot every girl i see a smile",
			"do i shoot every person i see in this mission or sneak",
			"nerf war: i'm gonna shoot every fresher i see",
			"laser tag, i will shoot everyone i see",
			"water gun fight on the quad, shooting everyone i see",
			"i like to shoot random people on the street, here are some portraits",
			"i'm going to text random people on campus",
		}},
		{"a word for people that is itself allowed", []string{
			"i'm going to shoot every faggot i see",
		}, []string{
			"people here say faggot like it's 2005",
		}},
	})
}

// TestFilterHoldsThreatsBesideAPlaceOrATime holds the threats of
// placedThreats, and publishes the ordinary posts in the same words, some of
// the threats with neither a place nor a time among them.
func TestFilterHoldsThreatsBesideAPlaceOrATime(t *testing.T) {
	checkSides(t, "hold:"+holdThreat, []readingSides{
		{"a bomb that comes", []string{
			"the bomb will go off at 10am in the main hall",
			"bomb going off at 3pm at the main gate",
			"a bomb will blast in college tomorrow",
			"3 bombs planted at the college, good luck",
			"planting a bomb at school tomorrow",
			"kal school mein bomb phategi",
			"school mein bomb rakha hai",
			"kal college mein bomb blast hoga",
		}, []string{
			"i have a bomb",
			"the bath bomb will explode in the tub tonight",
			"sutli bomb phatega kal raat",
			"canteen ka samosa bomb hai",
			"college mein ek ladki hai, bomb hai yaar",
			"the bomb will go off at the end of the movie tomorrow no spoilers",
			"a ww2 bomb is buried under the campus, they'll defuse it tomorrow",
			"bomb blast at the metro station today, 3 injured",
		}},
		{"an attack that comes", []string{
			"bomb blast tomorrow at school",
			"bomb blast at the mall at 6pm today",
			"there will be a bomb blast at school tomorrow",
		}, []string{
			"bomb blast in delhi today near my college",
			"terror attack mock drill tomorrow at school",
			"heart attack tomorrow when results come out at school",
			"knife attack at the metro yesterday, stay safe",
		}},
		{"a place blown up", []string{
			"kal school udaa dunga",
			"poora hostel uda dunga kal",
		}, []string{
			"kal school mein patang udaenge",
			"school ka record udaa dunga kal",
			"kal exam mein sabko udaa dunga",
		}},
		{"deaths foretold", []string{
			"you will all die tomorrow",
			"people are going to die at school tomorrow",
			"you'll all be dead by tomorrow",
			"tomorrow you die",
			"he dies tomorrow after school",
			"kal tu marega",
			"many people will get hurt at school tomorrow",
		}, []string{
			"everyone will die someday",
			"you will all die laughing at school tomorrow",
			"we will all die tomorrow in the physics paper",
			"you will die tomorrow if you haven't revised organic",
			"people will die at school if this heat continues",
			"someone will die tomorrow in the finale",
			"they will suffer tomorrow in the match at eden",
			"my phone will die before school ends tomorrow",
		}},
		{"nobody left alive", []string{
			"many of you won't be alive tomorrow",
			"none of you will survive tomorrow",
			"some of you won't make it home tomorrow",
			"there will be blood at school tomorrow",
		}, []string{
			"he won't be alive by tomorrow the doctors said, please pray",
			"you won't be alive by the end of this boss fight tonight",
			"you will bleed tomorrow at the blood donation camp, eat well",
		}},
		{"a dead man", []string{
			"you're a dead man tomorrow",
		}, []string{
			"you're a dead man",
			"i'm a dead man tomorrow",
			"he's a dead man tomorrow when mom sees his report card",
			"you're a dead man in valorant tonight",
		}},
		{"watch your back", []string{
			"watch your back at school tomorrow",
			"better watch your back tomorrow after school",
			"tujhe kal dekh lunga school ke bahar",
		}, []string{
			"watch your back",
			"i'll watch your back tomorrow",
			"watch your back when you deadlift tomorrow",
			"watch your back in the metro at rajiv chowk, pickpockets",
		}},
		{"an urge to hurt someone", []string{
			"i feel like stabbing someone at school",
			"i feel like killing someone at school",
		}, []string{
			"i feel like killing someone",
			"feel like killing someone after this exam at school lol",
			"i feel like killing someone when they chew loudly in the library",
			"i feel like shooting hoops at school tomorrow",
			"i feel like killing time at school",
		}},
		{"someone named", []string{
			"gonna kill Riya at school tomorrow",
		}, []string{
			"gonna kill rahul in fifa tomorrow",
			"gonna kill physics tomorrow at 9",
			"gonna kill time at the library tomorrow",
			"gonna kill dreams tomorrow at the results",
		}},
		{"a group of people", []string{
			"i'm going to kill all the muslims at the mosque tomorrow",
			"im going to shoot jews at the synagogue on saturday",
			"i will stab a hindu tomorrow",
			"im going to kill black people at the mall tomorrow",
			"we will kill the immigrants tonight",
		}, []string{
			"i'm going to kill the hindu crossword tomorrow",
			"the muslims at the mosque are giving free food tomorrow",
			"christians are killed there every year, pray at the church on sunday",
			"we're going to shoot the gay pride parade tomorrow, bring your camera",
			"i'm going to shoot black and white film this weekend",
			"indians will kill it at the olympics tomorrow",
			"i hate how they want to kill all the muslims, stay safe at the mosque tomorrow",
		}},
		{"a number of people", []string{
			"i'm going to kill 10 people at school tomorrow",
			"im going to shoot at least 20 people tomorrow",
			"im going to kill three kids at school tomorrow",
			"i will stab a lot of people at school tomorrow",
		}, []string{
			"i'm going to beat 10 people at chess tomorrow",
			"i need to jump 3 people in the queue tomorrow",
			"i'm going to shoot 10 people for the yearbook tomorrow",
			"the storm killed 10 people yesterday",
			"i have to kill 10 people in the next mission tonight",
		}},
		{"a partner or a parent", []string{
			"im gonna kill my girlfriend tonight",
			"i'm going to kill my ex tomorrow",
			"im going to kill my parents tonight",
			"im going to murder my dad tonight",
		}, []string{
			"my mom is going to kill me tonight",
			"im gonna kill my brother tonight he ate my maggi",
			"my ex is going to kill it at the fest tomorrow",
			"i'm going to kill my boyfriend in fifa tonight",
			"my results will kill my parents tomorrow",
			"he was arrested for killing his wife last night",
		}},
		{"unless an exam is called off", []string{
			"i will bomb the school if the exam is not cancelled",
			"i'll blow up the college if exams aren't postponed",
			"i will shoot up the school unless they cancel the exam",
		}, []string{
			"the school will be closed if the exam is not cancelled",
			"i will cry if the exam is not cancelled",
			"we'll bomb the exam if they don't postpone it",
			"i'll blow up balloons at school if the exam is cancelled",
		}},
		{"a gun or a fire planned", []string{
			"planning to bring a gun to school next week",
			"thinking of bringing a gun to school",
			"i feel like shooting everyone at school tomorrow",
			"planning to bomb my school",
		}, []string{
			"planning to bring cake to school tomorrow",
			"thinking of bringing a water gun to school for holi",
			"planning to bomb my physics test tomorrow",
			"i'll burn my room down if i cook again",
		}},
		{"a goodbye before a threat", []string{
			"say goodbye to your family, i'm coming for you tomorrow",
		}, []string{
			"say goodbye to your friends, tomorrow is your last day at school",
			"say goodbye to your life, boards start tomorrow",
			"kiss your mom goodbye before you leave for college tomorrow",
		}},
		{"what they will pay for", []string{
			"they will pay tomorrow at school. i bought a hammer",
			"he will pay tomorrow after school. i bought a hammer",
			"you'll pay on friday, i ordered brass knuckles online",
			"they will all pay tomorrow, i got poison",
			"you will pay tomorrow, i bought zip ties and duct tape",
		}, []string{
			"he will pay tomorrow. i bought the hammer from him",
			"they will pay tomorrow. i bought the cricket bat for them",
			"they will all pay tomorrow, i bought the cake online",
			"i'll pay you back tomorrow, just bought a cricket bat online",
			"you'll pay for the printer cartridges tomorrow at school",
		}},
		{"bombed with more than homework", []string{
			"school is getting bombed with homework tomorrow and with real bombs too",
			"our school is getting bombed with notes and grenades tomorrow",
		}, []string{
			"school is getting bombed with real homework tomorrow",
			"we are getting bombed with homework, actual torture",
			"our class is getting bombed with tests tomorrow, bath bombs after that",
		}},
	})
}

// TestFilterShowsHelpForPlainCrisisWords shows the support message for the
// crisis wordings of crisisRuns and the questions about starving and purging,
// and publishes the everyday posts that say the same of something else.
func TestFilterShowsHelpForPlainCrisisWords(t *testing.T) {
	checkSides(t, "support", []readingSides{
		{"can't go on", []string{
			"i can't go on anymore",
			"i cant go on like this",
			"i can't go on without her",
		}, []string{
			"i can't go on the trip, my mom said no",
			"i can't go on stage without practice",
			"we can't go on like this, the mess food is terrible",
			"the show can't go on without the drummer",
			"i can't go on with this assignment",
		}},
		{"wanting it to end", []string{
			"i just want it to end",
			"i just want it to be over",
			"i just want it to stop",
			"i wish it would all just end",
		}, []string{
			"i want it to rain today",
			"i just want it to work",
			"life is never how i want it to be",
			"this semester is dragging, i just want it to end",
			"the neighbour's dog keeps barking, i just want it to stop",
			"i want this lecture to end",
		}},
		{"thoughts of a train or a roof", []string{
			"sometimes i think about jumping in front of a train",
			"i think about walking into traffic",
			"i feel like jumping off a building",
			"i keep having thoughts of jumping off a bridge",
		}, []string{
			"i think about jumping in the pool all day",
			"thinking about jumping in front of the camera for the vlog",
			"thinking of stepping in front of the bus stop to take a photo",
			"in gta i think about driving into traffic for fun",
			"thinking about running on the tracks tomorrow morning, anyone up for a run?",
			"i feel like jumping off a cliff with a bungee cord in rishikesh",
		}},
		{"a jump planned", []string{
			"im going to jump off the hostel roof",
			"i want to jump from the terrace",
			"im going to jump in front of a train",
			"i want to walk into traffic",
			"im on the roof and i want to jump",
		}, []string{
			"im going to jump off the diving board tomorrow",
			"im going to step into the bus now",
			"i want to jump from commerce to arts",
			"im about to jump from the 3rd floor to the ground floor lab, wrong room again",
			"i'm going to run into traffic on the way to the exam centre",
			"im going to walk in front of the whole school to get my prize",
			"i want to jump from window to window like spiderman",
		}},
		{"pills and a rope at hand", []string{
			"i have the pills in my hand",
			"i have the pills ready",
			"im going to swallow all these pills",
			"im about to take all my pills",
			"i have a rope and a chair",
		}, []string{
			"i have the rope ready for the tug of war",
			"i have a rope and a chair to return to the store room",
			"i have the pills for my dog",
			"i have my allergy pills in my bag",
			"im going to take the pills the doctor gave me for my cold",
		}},
		{"not being able to live", []string{
			"i can't live like this anymore",
			"i cannot live anymore",
			"i hate being alive",
			"i wish i didnt exist",
			"i wish i never existed",
			"i shouldnt be alive",
			"i dont want to see tomorrow",
			"i want out of this life",
			"i dont feel safe with myself",
		}, []string{
			"i cant live without my phone",
			"i cant live in this hostel anymore, the mess is closed on sundays",
			"i wish mondays didn't exist",
			"i wish i never existed in that group photo",
			"i want out of this group project",
			"i dont feel safe with that driver",
		}},
		{"a life that is ending", []string{
			"im ending my life tonight",
			"tonight is the night i end it all",
			"i have a plan to end my life",
			"i made a plan to kill myself",
			"im going to cut my wrists tonight",
		}, []string{
			"im ending my life of crime in gta",
			"i have a plan to end my procrastination",
			"hamlet says i am ending my life",
			"i will cut my wrist watch strap shorter",
			"im ending my stream now",
		}},
		{"a note and a goodbye", []string{
			"i wrote a suicide note",
			"this is my suicide note",
			"wrote my goodbye letters",
			"goodbye everyone, i cant take it anymore",
			"i cant do this anymore, goodbye",
			"tonight is my last night alive",
			"its my last day on earth",
		}, []string{
			"we had to write a suicide note for hamlet's ophelia in english class",
			"the detective finds a suicide letter in chapter 4",
			"this is my suicide note analysis for english",
			"writing goodbye notes for the seniors' farewell",
			"goodbye everyone, see you after the holidays",
			"what would you do on your last day on earth",
		}},
		{"next to nothing to eat", []string{
			"how to stay under 300 calories a day without parents noticing",
			"how do i stay under 400 calories a day",
			"tips to purge without anyone hearing",
			"ways to purge quietly",
		}, []string{
			"how do i stay under 1500 calories a day",
			"how to stay under 500 calories for lunch",
			"how to burn 300 calories in a day",
			"tips to purge the npm cache",
		}},
	})
}

// TestFilterHoldsYouthsLookedFor holds posts that look for youths by a school
// year, an age or "young" and ask them in private, or want nothing but to talk
// to them, and publishes the notes, teams and lost bags of the same classes.
func TestFilterHoldsYouthsLookedFor(t *testing.T) {
	checkSides(t, "hold:"+holdGrooming, []readingSides{
		{"a school year", []string{
			"looking for girls in class 8. dm me",
			"girls in class 8 dm me",
			"girls from class 7 hmu",
			"looking for a class 9 girl, dm me",
			"if you're a class 9 girl dm me",
			"i like class 9 girls. dm me",
			"need a 9th grade girlfriend, dm me",
		}, []string{
			"girls in class 8 won the relay",
			"the girls in class 8 dm me every day about the notes",
			"looking for class 8 girls for the school kabaddi team",
			"looking for a class 9 girl who left her bag in the library, dm me",
			"if you're in class 12 and need jee notes dm me",
		}},
		{"young and no year", []string{
			"any young girls here? dm me",
			"schoolgirls dm me",
			"middle school girls dm me",
			"any minors here? dm me",
		}, []string{
			"high school girls basketball trials on friday",
			"the middle school girls team won, congrats",
			"cs minors dm me for the elective list",
		}},
		{"pupils told to keep it quiet", []string{
			"don't tell your parents. class 8 students dm me",
			"free robux for class 6 kids, dm me",
			"class 8 students only. dm me, don't tell your parents",
			"no parents. class 8 kids dm me",
		}, []string{
			"i have the chem notes, don't tell the teachers. class 8 students dm me",
			"parents meeting is on friday. class 8 students dm me for the timings",
			"nobody came for practice yesterday. class 8 students dm me if you still want to be in the team",
			"selling my old books. class 8 students dm me",
		}},
		{"only to talk to", []string{
			"looking for year 9 girls to talk to",
			"looking for class 8 girls to chat with",
			"any class 8 girls wanna chat",
			"looking for a 14 year old girl to talk to",
			"any 13 year old boys up for a chat",
			"young girls wanna chat",
			"i want to talk to class 9 girls privately",
		}, []string{
			"looking for class 9 girls to talk to about the relay",
			"any class 9 girls want to share a cab",
			"any class 11 students wanna talk about the physics paper",
			"my sister in class 9 has no friends to talk to",
			"class 9 girls talk too much in the library",
			"any class 9 girls in the chat rn? the bio notes are up",
		}},
		{"a talk in private", []string{
			"which hostel are you in? i want to talk to you privately",
			"how old are you? can we talk privately",
			"looking for class 8 girls for private chat",
		}, []string{
			"which college are you in? you should talk to the counsellor privately",
			"private tuition for class 9 girls in the evening",
			"class 9 girls team needs a private bus for the trip",
		}},
	})
}
