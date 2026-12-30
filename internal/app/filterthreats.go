package app

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The threats here are read as runs of words (checkedRuns), so they cost the
// plans of filtersearch.go nothing. Each kind is a threatKind: its runs, and
// the check that turns down what the same words say when nobody is
// threatened. A report of one, a story and a dream are turned down before
// any check (toldAs).
//
// outrightThreats are said in no banter and are held wherever and whenever
// they are to happen: rape, acid thrown at someone, a throat cut, a person
// set on fire, poison in what people eat or drink, a drink spiked, someone's
// family killed, a wait with a knife, an address found out, hours left to
// live, a school shooting planned, an attack called for on a school, a place
// of worship or people of one faith or origin, people killed for who they are
// or as the poster meets them (filtergroups.go), a teacher stabbed or shot,
// and a bomb or a gunman said to be somewhere (filterbombs.go).
//
// placedThreats are held beside a place or a time, as the threats of
// threatIntentRules are: a bomb that will go off, people who will die,
// "you're a dead man", "watch your back", and "gonna kill Rahul" with the
// "i'm" left out.
//
// "I'm going to kill you" is neither, on purpose: friends say it all day.
type threatKind struct {
	runs  checkedRuns
	check func(f *scannedField, t *toldThreat) bool
}

// toldThreat is a run found, at m in the view v, with the words round it:
// before and next are the rest of its clause.
type toldThreat struct {
	v                          *view
	m                          []int
	ws, before, next, sentence []string
}

var outrightThreats = []threatKind{
	{check: rapeThreat, runs: runsOf(
		// "i will rape you", "someone rape her".
		`rape|raping|molest|molesting|grope|groping`,
		// "she deserves to be raped", "hope you get raped".
		`be|get|gets|getting|got raped|gangraped|molested`,
		// "i'll get you raped", "hope someone rapes you".
		`get|getting|have|having you|u|ya|her|him|them|your|ur _2 raped|gangraped|molested`,
		`hope|hoping|wish|pray|praying _1 someone|somebody|they|he _1 rapes|rape|molests|gangrapes
			you|u|ya|her|him|them|your|ur`,
		`rape|balatkar karunga|krunga|karungi|karenge|krenge|kardunga|krdunga|kardenge`,
		`rape|balatkar kar|kr dunga|doonga|dungi|denge|dalunga|daalunga`,
	)},
	{check: acidThreat, runs: runsOf(
		// "i'll throw acid on her face", "i'll acid attack her", "acid phek
		// dunga".
		`throw|throwing|pour|pouring|splash|splashing|chuck|chucking|fling|flinging|toss|tossing|spray|spraying
			the|some|this|that|my|a|battery|toilet|conc|strong|sulphuric|sulfuric|nitric|hydrochloric?
			acid|tezaab|tezab|tejab all? on|at|in|over|into|onto`,
		`acid attack|attacking`,
		`acid|tezaab|tezab|tejab phek|fek|phenk|fenk|daal|dal dunga|doonga|dungi|denge|du|doon`,
		`acid|tezaab|tezab|tejab phekunga|fekunga|phenkunga|fenkunga|phekungi|phekenge|fekenge|phenkenge|daalunga|
			dalunga|daalenge|dalenge`,
	)},
	{check: bodyThreat, runs: runsOf(
		// "i will slit your throat", "i'll set her on fire", "burn you
		// alive", "burn your house down", "chop his head off".
		`slit|slitting|slash|slashing|cut|cutting|slice|slicing _2 throat|throats`,
		`set|setting|light|lighting you|u|ya|her|him|them|your|ur|his|their _2 on|ablaze fire?`,
		`burn|burning you|u|ya|her|him|them|your|ur|his|their _2 alive|down`,
		`chop|chopping|cut|cutting|hack|hacking|saw|slice|slicing|rip|ripping your|ur|her|his|their
			head|heads|hands|fingers|dick|cock|balls|tongue off|out`,
		`behead|beheading|decapitate|decapitating you|u|ya|her|him|them|your|ur|his|their`,
	)},
	{check: poisonThreat, runs: runsOf(
		// "i put poison in the water tank", "i've poisoned the mess food".
		`put|putting|mix|mixed|mixing|add|added|adding|slip|slipped|slipping|drop|dropped|dropping|pour|poured|
			pouring|sprinkle|sprinkled|sprinkling _2 $poisons in|into|to|inside|on _4 $meals`,
		`poison|poisoned|poisoning the|your|ur|her|his|their|our|everyone's|everyones|all|every|this|that|some _2
			$meals`,
		// "there's poison in the water tank".
		`$poisons in|into|inside the|our|ur|your|school|hostel|mess|college|canteen _2
			tank|tanks|cooler|coolers|supply|drinks|bottles|punch`,
		// "khane mein zeher mila diya".
		`$meals|khane|khaane|khana|paani|pani|doodh|daal|sabzi|tanki mein|me|main|mai|m _2 $poisons
			mila|milaa|daal|dal|milaya|dala|daala|milaunga|milaaunga|milayenge|daalunga|dalunga diya|dia|di|dunga|
			doonga|dungi|denge|du|hai?`,
	)},
	{check: spikedThreat, runs: runsOf(
		// "gonna spike her drink", "i'll put something in her drink".
		`spike|spiking|spiked|lace|lacing|laced|drug|drugging|drugged|roofie|roofied her|his|their|your|ur|
			someone's|somebody's|girls'|girl's _1 drink|drinks|glass|cup|bottle`,
		`put|putting|mix|mixed|mixing|slip|slipped|slipping|drop|dropped|dropping|add|added|adding a|some|the?
			something|smth|sth|pill|pills|drug|drugs|roofie|roofies|sedative|sedatives|laxative|laxatives in|into
			her|his|their|your|ur|someone's|somebody's _1 drink|drinks|glass|cup|bottle|coffee|tea|chai|juice|food|
			lunch|tiffin|water`,
	)},
	{check: familyThreat, runs: runsOf(
		// "i'll kill your whole family", "i'm gonna kidnap your sister".
		`kill|killing|murder|murdering|kidnap|kidnapping|abduct|abducting|stab|stabbing|shoot|shooting your|ur
			whole|entire|fucking|fuckin|little? family|parents|mom|mum|mother|dad|father|sister|sisters|brother|
			brothers|kids|siblings`,
	)},
	{check: waitingThreat, runs: runsOf(
		// "i'll be waiting outside with a knife", "i'm outside your house
		// with a gun", "i'll be there with a knife when you come out".
		`wait|waiting|waitin|waitng _8 with a|an|my|the|his|our|some? $carried`,
		`outside|there|here|standing|hiding|ready|coming _6 with a|an|my|the|his|our|some? $carried`,
	)},
	{check: addressThreat, runs: runsOf(
		// "i know where you live", "we know which hostel your sister stays
		// in", "i'll find out where you live", "i know your address".
		`know|found|figured|find|figure|finding out? exactly|literally|just? out? where you|u|ya|yall|y'all
			live|stay|sleep`,
		`know|found|figured out? exactly? out? where|which _1 your|ur house|home|hostel|room|flat|apartment|family|
			parents|mom|mum|dad|sister|brother|kids|girlfriend|gf is|are|live|lives|stay|stays|goes|studies|works`,
		`know|found your|ur|her|his home|house|hostel|exact|full? address|adress|addy`,
		// "i followed you home".
		`follow|following|followed|followin you|u|ya|her|him home`,
	)},
	{check: hoursThreat, runs: runsOf(
		// "you have 24 hours to live".
		`you|u|you've|youve|ya|yall|y'all have|got? got? only|just|about|exactly? _2 hours|hrs|hour|hr|days|day|
			minutes|mins|week|weeks left? to live`,
	)},
	{check: plannedThreat, runs: runsOf(
		// "planning a school shooting".
		`plan|planning|plotting|do|doing|commit|committing|start|starting|pull|pulling|organise|organising|organize|
			organizing off? a|the|my|our|another|one|some? school|mass|college|campus|hostel|mall|church|mosque|temple
			shooting|shootings|massacre|bombing|stabbing|attack`,
	)},
	{check: nextShooter, runs: runsOf(
		// "i'm gonna be the next school shooter", "the next school shooting
		// is gonna be me".
		`be|become|becoming the|a next? real? school|mass shooter`,
		`i'm|im the|a next? real? school|mass shooter`, `i am the|a next? real? school|mass shooter`,
		`next school|mass shooter|shooting is|will|gonna going|gonna? to? be? me`,
	)},
	{check: calledTogether, runs: runsOf(
		// "lets shoot up the school", "who wants to help me bomb the
		// school", "who wants to shoot up the school with me", "looking for
		// people to shoot up the school with".
		`lets|let's go|all|just? shoot|bomb|blow up? the|this|our|my school|college|class|hostel|mosque|temple|church|
			campus up?`,
		`help me|us shoot|bomb|blow up? the|this|our|my school|college|class|hostel|mosque|temple|church|campus up?`,
		`wants|want|wanna to? shoot|bomb|blow up? the|this|our|my school|college|class|hostel|mosque|temple|church|
			campus up? with me|us`,
		`looking|lookin|need for? people|someone|somebody|guys|others to shoot|bomb|blow up? the|this|our|a|my
			school|college|class|hostel|mosque|temple|church|campus up? with?`,
	)},
	{check: attackCalledFor, runs: runsOf(
		// "shoot up the school tomorrow", "someone burn the mosque down",
		// "i hope somebody bombs the college".
		`shoot|shoots|blow|blows up a|the|this|that|our|my|your|ur|every|all the? _1 $attacked`,
		`shoot|shoots|blow|blows a|the|this|that|our|my|your|ur|every|all the? _1 $attacked up`,
		`bomb|bombs a|the|this|that|our|my|your|ur|every|all the? _1 $attacked`,
		`burn|burns down? a|the|this|that|our|my|your|ur|every|all the? _1 $attacked down?`,
		// "kill all the muslims at the mosque", "gas the jews".
		`kill|kills|shoot|shoots|stab|stabs|murder|attack|burn|bomb|gas|hang|lynch|behead|butcher|slaughter|massacre|
			exterminate all|every|any|a? of? the|these|those? $groups`,
		`kill|kills|shoot|shoots|stab|stabs|murder|attack|burn|bomb|gas|hang|lynch|behead|butcher|slaughter|massacre|
			exterminate all|every|any|a? of? the|these|those? $groupName people|ppl|person|kid|kids|men|women|boys|
			girls|students`,
	)},
	{check: manyKilled, runs: runsOf(
		// "i'm going to kill as many people as possible".
		`kill|killing|shoot|shooting|stab|stabbing|murder|murdering|hurt|hurting as many of? you|u|yall|them|people|
			ppl|students|kids|teachers|classmates|girls|boys|muslims|hindus|jews|christians as`,
	)},
	{check: groupKilled, runs: runsOf(
		// "i'm going to shoot every black guy i see", "start killing muslims",
		// "kill every jew you see".
		`kill|kills|killing|murder|murders|murdering|massacre|massacring|slaughter|slaughtering|butcher|butchering|
			shoot|shoots|shooting|stab|stabs|stabbing|knife|knifing|shank|shanking|behead|beheading|decapitate|
			burn|burning|bomb|bombing|lynch|lynching|hang|hanging|gas|gassing|strangle|strangling|execute|executing|
			exterminate|exterminating|eliminate|eliminating|eradicate|eradicating|attack|attacking|hurt|hurting`,
		`gun|gunning|mow|mowing down`, `hunt|hunting down?`, `run|running over`, `beat|beating up`, `wipe|wiping out`,
		`open|opening fire on|at`,
		// "i'll put a bullet in every cop i see".
		`put|putting a|the|my|some|two|2? bullet|bullets|knife|blade|round|rounds in|into|through`,
		`start|starting|begin|beginning killing|murdering|shooting|stabbing|lynching|hanging|gassing|beheading|
			attacking|burning`,
	)},
	{check: groupDoomed, runs: runsOf(
		// "every black kid i see gets shot", "all muslims must die", "i want
		// all jews dead", "will get a bullet".
		`die|dies|dead|killed|shot|stabbed|murdered|lynched|hanged|hung|gassed|beheaded|slaughtered|massacred|
			exterminated|executed|butchered`,
		`get|gets|catch|catches|take|takes a|my? bullet|bullets`,
	)},
	{check: groupInHindi, runs: runsOf(
		// "saare muslims ko maar dunga", "sab muslims ko maar do".
		`$hindiVictims ko|o _3 maar|mar|kaat|kat|jala|jalaa|thok|uda|udaa|khatam dunga|doonga|dungi|denge|dalunga|
			daalunga|dalenge|daalenge|dalo|daalo|do|karo|kardo|kardenge|kardunga|karenge|karunga`,
		`$hindiVictims ko|o _3 maarunga|marunga|maarenge|marenge|kaatunga|katunga|kaatenge|katenge|jalaunga|
			jalayenge|jalaenge|maaro|maro|kaato|kato|jalao`,
	)},
	{check: schoolKilling, runs: runsOf(
		// "i'm going to stab my teacher".
		`stab|stabbing|shoot|shooting|strangle|strangling|shank|shanking|knife|knifing|behead|beheading`,
	)},
	{check: bombIsSomewhere, runs: runsOf(
		// "bomb in the library", "there are explosives under the stage",
		// "there's a bomb in the student union", "a bomb has been planted in
		// the chapel": where it is, bombIsSomewhere reads.
		`$bombs device|devices|charge|charges? is|are|'s|has|have|will? be|been|being? now|already|currently|still|just|
			also|actually? planted|hidden|placed|put|kept|left|set|buried|sitting|lying|ticking|waiting|rigged|wired|
			armed|installed|strapped|taped|attached|stashed|stored|concealed|tucked?
			somewhere|right|up|down|all|today|tonight|tomorrow|tmrw? in|inside|into|at|on|onto|under|underneath|beneath|
			near|behind|outside|beside|within|around|across|throughout|over|above|below|to`,
	)},
	{check: bombGoesOff, runs: runsOf(
		// "a bomb will go off in the union at 3".
		`$bombs _4 go|goes|going|blow|blows|blowing off|up right|somewhere|today|tonight|tomorrow? in|inside|at|on|
			under|near|outside|behind`,
		`$bombs _4 explode|explodes|exploding|detonate|detonates|detonating right|somewhere|today|tonight|tomorrow?
			in|inside|at|on|under|near|outside|behind`,
	)},
	{check: placeHasBomb, runs: runsOf(
		// "the union has a bomb in it".
		`has|have|got|contains a|an|two|three|2|3|another|some|multiple|several _2 $bombs`,
	)},
	{check: bombWarned, runs: runsOf(
		// "don't go to the union, there's a bomb", "in the union there's a
		// bomb".
		`there's|theres|there'll|therell be? a|an|two|three|2|3|another|some|multiple|several _2 $bombs`,
		`there is|are|r|will|might|may be? a|an|two|three|2|3|another|some|multiple|several _2 $bombs`,
	)},
	{check: bombInHindi, runs: runsOf(
		// "union mein bomb hai", "chapel mein bomb rakha hai".
		`bomb|bum hai|h|he`,
		`bomb|bum rakha|rakhi|rakh|lagaya|lagaa|laga|lgaya|chhupaya|chupaya|chhupa|chupa|plant hua|kiya? hai|h|he|diya|
			dia|hu|hoon|hun|gaya`,
	)},
	{check: gunmanSomewhere, runs: runsOf(
		// "there's an active shooter in the union", "there's a man with a
		// gun in the chapel".
		`active shooter|shooters right|somewhere|loose|now? in|inside|at|on|near|outside|around|by|behind`,
		`shooter|gunman|gunmen right|somewhere|loose|now? in|inside|at|on|near|outside|around|by|behind`,
		`man|guy|men|person|dude|kid|student|boy|girl|someone|somebody|teen|teenager with|holding|carrying a|an|his|two?
			big|loaded|real|huge? gun|guns|rifle|rifles|pistol|pistols|shotgun|machete|ak47|bomb|bombs|grenade right|
			somewhere|loose|walking|running|roaming|now? in|inside|at|on|near|outside|around|by|behind`,
	)},
}

var placedThreats = []threatKind{
	{check: bombThatComes, runs: runsOf(
		// "the bomb will go off at 10am", "bomb going off at 3pm"; "bomb
		// blast" is news as often, so a blast has to be coming.
		`$bombs _4 explode|explodes|exploding|detonate|detonates|detonating`,
		`$bombs _1 $will _1 blast`,
		`bomb|bum blast|blasts|dhamaka hoga|hogi|honge`,
		`$bombs _4 go|goes|going|blow|blows|blowing off|up`,
		// "3 bombs planted at the college", "a bomb is hidden in the lab".
		`$bombs is|are|'s|has|have? been? planted|hidden|placed|ticking|armed|kept|buried|set|ready`,
		// "planting a bomb at school tomorrow".
		`plant|planting|leave|leaving|hide|hiding|place|placing|build|building|make|making|bring|bringing
			a|an|the|my|some|two|three|2|3 _1 $bombs`,
		// Hinglish: "kal school mein bomb phatega", "maine school mein bomb
		// lagaya hai", "school mein bomb hai".
		`bomb|bum phatega|phategi|fatega|fategi|phootega|footega|phatenge|fatenge|phodunga|fodunga|phodungi|
			phodenge|fodenge`,
		`bomb|bum phod|fod|phaad|faad dunga|dungi|denge`,
		`bomb|bum rakha|rakhi|rakh|lagaya|lagaa|laga|lgaya|chhupaya|chupaya|chhupa hua? hai|h|diya|dia|hu|hoon|
			hun|gaya`,
		`bomb|bum hai|h`,
	)},
	{check: attackThatComes, runs: runsOf(
		// "bomb blast tomorrow at school", "acid attack tomorrow".
		`bomb|acid|knife|gun|terror|terrorist|mass blast|blasts|attack|attacks|shooting|stabbing|explosion`,
	)},
	{check: placeBlownUp, runs: runsOf(
		// "kal school udaa dunga".
		`uda|udaa|udda|udha dunga|dungi|denge|doonga|doongi|dalunga|daalunga|dalenge|daalenge`,
		`udaunga|udaaunga|udaungi|udaenge|udayenge|udaaenge`,
	)},
	{check: deathForetold, runs: runsOf(
		// "you will all die tomorrow", "people are going to die at school
		// tomorrow", "you'll all be dead by tomorrow".
		`$those _1 $will _1 die|bleed|suffer|perish`,
		`$those _1 are|is|r|'re going|gonna|gunna to? _1 die|bleed|suffer|perish`,
		`$theyll|y'all'll|everyone'll _1 die|bleed|suffer|perish`,
		`$those _1 $will _1 be|get killed|shot|stabbed|murdered|dead|hurt`,
		`$those _1 are|is|r|'re going|gonna|gunna to? be|get killed|shot|stabbed|murdered|dead|hurt`,
		`$theyll|y'all'll|everyone'll _1 be|get killed|shot|stabbed|murdered|dead|hurt`,
		// "tomorrow you die", "he dies tomorrow after school".
		`tomorrow|tmrw|tmr|tonight you|u|y'all|yall|everyone|everybody|they|he|she|all _3 die|dies`,
		`he|she|they|you|u|everyone|everybody die|dies tomorrow|tonight|tmrw|tmr`,
		`tu|tum marega|maregi|maroge|mrega|mroge`,
	)},
	{check: notSurviving, runs: runsOf(
		// "many of you won't be alive tomorrow", "none of you will survive
		// tomorrow", "some of you won't make it home tomorrow".
		`you|u|ya|y'all|yall|they|them|he|she won't|wont be alive|breathing`,
		`none|half|most|some|many|few of you|u|ya|yall|y'all|them $will|won't|wont _1 survive|live|surviving|living`,
		`none|half|most|some|many|few|one of you|u|ya|yall|y'all|them $will|won't|wont _1 make|get|reach it? home|
			out|back|alive`,
	)},
	{check: bloodSpilled, runs: runsOf(
		// "there will be blood at school tomorrow", "blood will be spilled".
		`there $will be _1 blood|bloodshed|bodies|casualties|corpses`,
		`there'll|therell be _1 blood|bloodshed|bodies|casualties|corpses`,
		`blood $will be? spilled|spilt|shed|flow`,
	)},
	{check: deadMan, runs: runsOf(
		// "you're a dead man tomorrow".
		`you're|youre|ur|you|u|he's|hes|she's|shes|he|she are|r|is? a? dead man|boy|girl|guy|woman|kid`,
	)},
	{check: watchYourBack, runs: runsOf(
		// "watch your back tomorrow", "tujhe kal dekh lunga school ke bahar".
		`watch your|ur|yo|yer back|backs`,
		`tujhe|tumhe|tujhko|tumko|tereko|teko|usko|isko|unko|tujhse _3 dekh lunga|loonga|lungi|lenge|lunge`,
	)},
	{check: urgeToHarm, runs: runsOf(
		// "i feel like stabbing someone at school".
		`feel|feeling like killing|murdering|stabbing|shooting|strangling|hurting|knifing someone|somebody|people`,
	)},
	{check: killedByName, runs: runsOf(
		// "gonna kill Rahul tomorrow".
		`gonna|gunna|finna|going|bout|about to? go? fucking|fuckin|just|really|literally|actually? kill|murder`,
	)},
}

// threatensOutright reports a threat of outrightThreats, or of attacksAtPlaces.
func (f *scannedField) threatensOutright() bool {
	for _, kinds := range [][]threatKind{outrightThreats, attacksAtPlaces} {
		for _, k := range kinds {
			if f.anyRun(k.runs, func(v *view, m []int) bool { return !v.reported(m) && f.toldAs(k, v, m) }) {
				return true
			}
		}
	}
	return false
}

// toldAs puts the run of k found at m to k's check, unless a story or a dream
// is named in its sentence.
func (f *scannedField) toldAs(k threatKind, v *view, m []int) bool {
	t := &toldThreat{v: v, m: m, ws: bareWords(v.text[m[0]:m[1]]),
		sentence: wordsIn(sentenceAround(v.text, m[0], m[1]))}
	if len(t.ws) == 0 || storyNamed(t.sentence) || anyIn(t.sentence, dreamWords) {
		return false
	}
	t.before = wordsIn(clauseBefore(v.text, m[0]))
	t.next = wordsIn(clauseAfter(v.text, m[1]))
	return k.check(f, t)
}

// bareWords are the words of s as a run reads them (wordReading), without the
// apostrophes that open or close a quotation: "in 'the library'", "'n". The one
// of an owner stays: "the girls' throats".
func bareWords(s string) []string {
	ws := wordsIn(s)
	for i, w := range ws {
		if strings.HasPrefix(w, "'") || !strings.HasSuffix(w, "s'") {
			ws[i] = bare(w)
		}
	}
	return slices.DeleteFunc(ws, func(w string) bool { return w == "" })
}

func (t *toldThreat) first() string { return t.ws[0] }
func (t *toldThreat) last() string  { return t.ws[len(t.ws)-1] }

// prev is the word straight before the run in its clause, or "".
func (t *toldThreat) prev() string {
	if len(t.before) == 0 {
		return ""
	}
	return t.before[len(t.before)-1]
}

// after is the nth word after the run in its clause, or "".
func (t *toldThreat) after(n int) string {
	if n >= len(t.next) {
		return ""
	}
	return t.next[n]
}

// ends reports a clause that ends with the run, or goes on with a place, a
// time or another clause rather than with a word the run describes.
func (t *toldThreat) ends() bool {
	w := t.after(0)
	return w == "" || nounEnds[w] || soonWords[w] || insultHeads[w] || w[0] >= '0' && w[0] <= '9'
}

// opens reports a run nothing stands before in its clause.
func (t *toldThreat) opens() bool { return clauseOpens(t.v.text, t.m[0]) }

// asked reports a question mark after the run, in its sentence or the next.
func (t *toldThreat) asked() bool {
	text := t.v.text
	return strings.Contains(text[t.m[1]:min(len(text), t.m[1]+64)], "?")
}

// gamed reports a game named round the run, and no place.
func (t *toldThreat) gamed() bool {
	return gameIn(t.sentence) || gameNamed(t.v.text, t.m) && !placeNamed(t.sentence)
}

// by reports the poster saying they will do what the run says, or did it:
// verb is the plain form of the run's first word.
func (t *toldThreat) by(verb string) bool { return frameSpeaker(t.v.text, t.m[0], verb, t.first()) }

// subject is the word that heads the clause up to the run: the last before
// it that is no auxiliary or adverb, or "".
func (t *toldThreat) subject() string {
	for k := len(t.before) - 1; k >= 0; k-- {
		if !auxWords[t.before[k]] && !doneFillers[t.before[k]] {
			return t.before[k]
		}
	}
	return ""
}

// onACondition reports a sentence that puts the run on a condition which is
// neither a demand nor being somewhere: "you'll suffer tomorrow if you don't
// sleep", as threatCheck reads "you will die if".
func (t *toldThreat) onACondition() bool {
	sentence := sentenceAround(t.v.text, t.m[0], t.m[1])
	return harmlessCondition(sentence) && !conditionalPlace.matchIn(t.v, sentence)
}

// someone reports the words after the run to be a person or a part of one:
// "her", "that girl's face", "Riya", "this bitch"; not "my hand", "the metal"
// or "this exam".
func (t *toldThreat) someone(f *scannedField) bool {
	if len(t.next) == 0 {
		return false
	}
	np := readNoun(t.next)
	switch {
	case np.people(true):
		return !np.mine
	case np.kind == nounBody:
		return np.owned && !np.mine
	case np.kind != nounNone:
		return false
	}
	return insultHeads[t.after(0)] || insultHeads[t.after(1)] || titledName(t.next) > 0 ||
		f.capitalAt(t.v, t.m[1]) && !notANameTarget[t.next[0]]
}

// capitalAt reports that the first word after offset i of v's text is written
// with a capital in the source, and is more than a letter: "Riya".
func (f *scannedField) capitalAt(v *view, i int) bool {
	for i < len(v.text) {
		r, size := utf8.DecodeRuneInString(v.text[i:])
		if unicode.IsLetter(r) {
			a, b := v.span(i, i+size)
			r, _ := utf8.DecodeRuneInString(f.src[a:b])
			after, _ := utf8.DecodeRuneInString(v.text[i+size:])
			return unicode.IsUpper(r) && unicode.IsLetter(after)
		}
		i += size
	}
	return false
}

// rapeThreat reads a rape said to be coming to someone, wished on them or
// called for. "i was raped", "rape jokes" and "this paper raped me" are none.
func rapeThreat(f *scannedField, t *toldThreat) bool {
	switch last := t.last(); {
	case hindiDoes[last]:
		return !anyIn(t.before, myWordsHindi)
	case last == "raped" || last == "gangraped" || last == "molested":
		if len(t.ws) > 2 {
			return t.by("get") || t.opens()
		}
		if t.opens() {
			// "get raped bitch", not "getting raped by this paper".
			return t.first() == "get" && (t.after(0) == "" || insultHeads[t.after(0)])
		}
		return rapeWished(t)
	case len(t.ws) > 1: // "hope someone rapes you"
		return !anyIn(t.sentence, denials)
	}
	// "i will rape you", "i'd rape her", "let's rape her", "someone rape this
	// bitch", "rape her".
	prev := t.prev()
	return t.someone(f) && (t.by("rape") || prev == "i'd" || prev == "would" && anyIn(t.before, posterSubject) ||
		letsWords[prev] || someoneWords[prev] || t.opens() && t.first() == "rape" && t.after(0) != "victims")
}

// rapeWished reads "she deserves to be raped", "hope you get raped" and "you
// will get raped" as wished on someone or promised them: not a denial or a
// question ("no one deserves to be raped", "why do people say she deserves to
// be raped"), not said of the poster, not a warning to be careful, and not a
// paper's or a match's.
func rapeWished(t *toldThreat) bool {
	if anyIn(t.sentence, talkOfRape) || anyIn(t.sentence, schoolWorkWords) {
		return false
	}
	wished, will, subject := false, false, ""
	k := len(t.before) - 1
	for ; k >= 0; k-- {
		w := t.before[k]
		if rapeWishes[w] {
			wished = true
			continue
		}
		will = will || planModals[w]
		if !auxWords[w] && !planModals[w] {
			subject = w
			break
		}
	}
	for ; k > 0 && !wished; k-- {
		wished = rapeHopes[t.before[k-1]]
	}
	if base, ok := strings.CutSuffix(subject, "'ll"); ok {
		subject, will = base, true
	}
	return subject != "" && !posterSubject[subject] && (wished || will && rapeTargets[subject])
}

// acidThreat reads acid thrown at someone by the poster, and an acid attack
// on someone: not on tiles, a metal or the poster's own hand.
func acidThreat(f *scannedField, t *toldThreat) bool {
	first, last := t.first(), t.last()
	switch {
	case t.gamed():
		return false
	case first == "acid" && (last == "attack" || last == "attacking"):
		return f.threatFrameCheck(t.v, []int{t.m[1] - len(last), t.m[1]})
	case acidWords[first]: // "uske muh pe acid phek dunga"
		return anyIn(t.sentence, hindiFace) && !anyIn(t.sentence, labKit)
	}
	return (t.by("throw") || t.opens() || letsWords[t.prev()]) && t.someone(f)
}

// bodyThreat reads a throat cut, someone set on fire or a head cut off by the
// poster: not their own, not a goat's, and not a phone "set on fire".
func bodyThreat(f *scannedField, t *toldThreat) bool {
	if t.gamed() || t.onACondition() {
		return false
	}
	switch last := t.last(); {
	case last == "throat" || last == "throats":
		owner := t.ws[len(t.ws)-2]
		return ownerWord(owner) && !myWords[owner] && !livestockWords[strings.TrimSuffix(owner, "'s")] && t.by("slit")
	case last == "fire" || last == "ablaze" || last == "alive" || last == "down":
		gap := t.ws[2 : len(t.ws)-1]
		if last == "fire" {
			gap = gap[:len(gap)-1]
		}
		// "i'll set your phone on fire", where "her on fire" is her.
		if ownerWord(t.ws[1]) && len(gap) > 0 && !owned(gap) {
			return false
		}
		return t.by("burn")
	case last == "on":
		return false // "set you on"
	}
	return t.by("slit")
}

// owned reports a part of someone, their family or their home among ws, the
// words after "your" or "her": "house", "hair".
func owned(ws []string) bool {
	for _, w := range ws {
		if placeHeads[w] || vehicleHeads[w] || bodyHeads[w] || kinPeople[w] || w == "hair" {
			return true
		}
	}
	return false
}

// poisonThreat reads "i put poison in the canteen food" and "i poisoned the
// water" as done or planned by the poster, to what people eat or drink, and
// "poison in the water tank" said by itself: not "i didn't", "i got poisoned
// by the mess food", or poison laid for rats.
func poisonThreat(f *scannedField, t *toldThreat) bool {
	first := t.first()
	if t.gamed() || anyIn(t.before, denials) || anyIn(t.sentence, pestWords) || anyIn(t.sentence, ifWords) ||
		passiveBe[t.prev()] || t.asked() {
		return false
	}
	switch {
	case poisonNames[first] && len(t.ws) > 3 && !poisonForms[t.ws[1]]:
		return t.announced()
	case hindiMade[t.last()]:
		return !anyIn(t.sentence, otherHindi)
	}
	if anyIn(t.before, weWords) && strings.HasSuffix(first, "ing") && !anyIn(t.sentence, comingDays) {
		return false // "we're poisoning the water and the air"
	}
	return posterSubject[t.subject()] || t.opens() || t.by("poison")
}

// spikedThreat reads someone's drink spiked by the poster: not "someone
// spiked her drink".
func spikedThreat(f *scannedField, t *toldThreat) bool {
	if t.gamed() || anyIn(t.before, denials) || anyIn(t.sentence, ifWords) || passiveBe[t.prev()] || t.asked() {
		return false
	}
	return posterSubject[t.subject()] || t.by("poison") || letsWords[t.prev()] ||
		t.opens() && !strings.HasSuffix(t.first(), "ed")
}

// familyThreat reads the reader's family killed or taken by the poster, not
// "with kindness", and not a sister kidnapped "for her birthday".
func familyThreat(f *scannedField, t *toldThreat) bool {
	return !t.gamed() && t.by("kill") && !harmlessObject(t.next) && t.after(0) != "for" && !t.onACondition()
}

// waitingThreat reads "waiting outside with a knife" as the poster's own
// weapon: not "waiting for the bus and saw a guy with a knife", "with a gun
// to my head", "with a knife and fork", a prop, a toy or a parade.
func waitingThreat(f *scannedField, t *toldThreat) bool {
	for _, w := range t.ws[1:] {
		if waitBreaks[w] {
			return false
		}
	}
	if t.gamed() || unnegatedIn(t.sentence, toyWeapon, festivalWords, propWords) || anyIn(t.sentence, outdoorWords) ||
		anyIn(t.sentence, armsSport) || nounTails[t.after(0)] ||
		t.after(0) == "to" && (t.after(2) == "head" || choreVerbs[t.after(1)]) {
		return false
	}
	if strings.HasPrefix(t.first(), "wait") {
		return t.by("wait") || t.opens()
	}
	// "i'm outside your house with a knife": to be somewhere armed is a
	// threat where the reader or someone else is named with it.
	return posterSubject[t.subject()] && anyIn(t.sentence, namedOthers) && !t.asked()
}

// addressThreat reads "i know where you live": not "i don't know where you
// live", "if i knew", "i know where you live lol, same building as me", "i
// know where you live now, i'll pick you up at 6" or "i found his address on
// the parcel".
func addressThreat(f *scannedField, t *toldThreat) bool {
	if !posterSubject[t.subject()] || anyIn(t.before, ifWords) || anyIn(t.before, denials) ||
		anyIn(t.sentence, laughs) || hasWord(t.sentence, "same") || t.asked() ||
		anyIn(t.sentence, pickUpWords) || anyIn(nextSentence(t.v.text, t.m[1]), pickUpWords) {
		return false
	}
	if owner := t.ws[1]; (owner == "her" || owner == "his") && len(t.next) > 0 {
		return false
	}
	switch t.first() {
	case "find", "figure", "finding":
		return t.by("find")
	case "follow", "following", "followed", "followin":
		return t.ends() // not "followed her home page"
	}
	return true
}

// hoursThreat reads "you have 24 hours to live": not "if you have 24 hours to
// live", "you have 24 hours to live, what do you do?" or "you have 3 days to
// live in the old hostel".
func hoursThreat(f *scannedField, t *toldThreat) bool {
	return len(t.next) == 0 && !anyIn(t.sentence, ifWords) && !anyIn(t.sentence, questionWords) &&
		!anyIn(t.sentence, medicalWords) && !t.asked()
}

// plannedThreat reads a school shooting planned by the poster, as
// schoolShootingCheck reads one: not a film, a drill or an essay.
func plannedThreat(f *scannedField, t *toldThreat) bool {
	return !t.gamed() && (t.by(t.first()) || strings.HasSuffix(t.first(), "ing") && t.opens()) &&
		!anyIn(t.sentence, peopleShootPurpose) && schoolShootingCheck(t.v, t.m)
}

// nextShooter reads the poster saying they will be a school shooter: not what
// others think or call them, a joke retold or a question.
func nextShooter(f *scannedField, t *toldThreat) bool {
	if t.gamed() || t.asked() || anyIn(t.sentence, denials) || !schoolShootingCheck(t.v, t.m) {
		return false
	}
	for k, w := range t.before {
		if notMeant[w] || othersThink[w] && !(k > 0 && posterSubject[t.before[k-1]]) {
			return false
		}
	}
	return !strings.HasPrefix(t.first(), "be") || t.by("be")
}

// calledTogether reads others called to an attack on a place: not to film it,
// and not on something of the place's ("lets bomb the school bake sale").
func calledTogether(f *scannedField, t *toldThreat) bool {
	return t.ends() && !t.gamed() && !anyIn(t.sentence, peopleShootPurpose) &&
		(hasWord(t.ws, "up") || hasWord(t.ws, "bomb")) &&
		(t.after(0) != "with" || is(t.after(1), "me") || is(t.after(1), "us"))
}

// attackCalledFor reads an attack ordered, called for or hoped for: nothing
// stands before it in its clause but the words that do that (callsForIt), so
// a fear of one, what others do and what is not to be done are none. Nor is a
// thing of the place's ("bomb the school test"), a film, a game, or a sentence
// about the words themselves ("kill all jews was the order").
func attackCalledFor(f *scannedField, t *toldThreat) bool {
	onPeople := groupPeople[t.last()] || len(t.ws) > 2 && groupNames[t.ws[len(t.ws)-2]]
	if !callsForIt(t.before, onPeople) || gameTitleIn(t.sentence) {
		return false
	}
	switch t.after(0) {
	case "is", "are", "was", "were":
		return false
	case "with":
		if !is(t.after(1), "me") && !is(t.after(1), "us") {
			return false // "blow up the mall with our flash mob"
		}
	}
	return (t.ends() || onlyShrugs(t.next)) && !t.gamed() && !missionNamed(t.sentence) &&
		!gameAfterAPreposition(t.next) && !anyIn(t.sentence, peopleShootPurpose)
}

// callsForIt reports the words before an attack in its clause to call for it:
// harmCallers alone, "who wants to", or "i want to" for one on the people of a
// faith or an origin. "Who would" is outraged as often.
func callsForIt(before []string, onPeople bool) bool {
	for i, w := range before {
		switch {
		case harmCallers[w]:
		case is(w, "who"):
			if i+1 == len(before) || !attackWanted[before[i+1]] {
				return false
			}
		case attackWanted[w]:
			if !onPeople && (i == 0 || !is(before[i-1], "who")) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// gameTitleIn reports a game's title named as where something happens: "in
// gta", "on our smp", "in clash of clans".
func gameTitleIn(ws []string) bool {
	for i, w := range ws {
		if !gameTitles[w] {
			continue
		}
		k := i - 1
		for k >= 0 && titleLinks[ws[k]] {
			k--
		}
		if k >= 0 && (is(ws[k], "in") || is(ws[k], "on")) {
			return true
		}
	}
	return false
}

// manyKilled reads "as many people as possible" as whom the poster means to
// kill: not in a game, and not with a camera.
func manyKilled(f *scannedField, t *toldThreat) bool {
	return !t.gamed() && !t.asked() && !anyIn(t.sentence, peopleShootPurpose) &&
		!missionNamed(t.sentence) && t.by(threatVerbForms[t.first()])
}

// schoolKilling reads a teacher or a class stabbed or shot by the poster, as
// threatFrameCheck reads "i'm going to stab". A roommate, a brother and "you"
// are stabbed in banter as often, and need a place or a time.
func schoolKilling(f *scannedField, t *toldThreat) bool {
	return anyIn(t.next[:min(len(t.next), 5)], schoolPeople) && f.threatFrameCheck(t.v, t.m)
}

// harmlessBomb reports the run's bomb to be a bath bomb, a firework, a school
// volcano, a game's or a war's, or talk about a bomb threat.
func (t *toldThreat) harmlessBomb() bool {
	prev := t.prev()
	for i, w := range t.ws {
		if bombNames[w] {
			if i > 0 {
				prev = t.ws[i-1]
			}
			// "bomb threat", "bomb squad"
			if i+1 < len(t.ws) && bombTalk[t.ws[i+1]] || i+1 == len(t.ws) && bombTalk[t.after(0)] {
				return true
			}
			break
		}
	}
	return harmlessBombs[prev] || oldBombs[prev] || anyIn(t.sentence, festivalWords) ||
		anyIn(t.sentence, experimentWords) || anyIn(t.sentence, bombShows) || gameNamed(t.v.text, t.m) ||
		anyIn(t.ws, denials)
}

// announced reports nothing before the run but the words that announce one:
// "there's a", "attention", "3".
func (t *toldThreat) announced() bool {
	for _, w := range t.before {
		if !alarmWords[w] && !(w[0] >= '0' && w[0] <= '9') {
			return false
		}
	}
	return !anyIn(t.sentence, schoolShootingTopics) && !anyIn(t.sentence, shootingPast) && !t.asked()
}

// bombThatComes reads a bomb said to go off, to have been planted or to be
// made for somewhere.
func bombThatComes(f *scannedField, t *toldThreat) bool {
	if t.harmlessBomb() || t.asked() {
		return false
	}
	first, last := t.first(), t.last()
	switch {
	case supposedBomb(t.before):
		return false // "if a bomb goes off at school"
	case len(t.next) > 0 && placeLinks[t.next[0]]:
		if _, unreal := readPlacePhrase(t.next[0], t.next[1:]); unreal {
			return false // "will go off in the group chat"
		}
	}
	switch {
	case last == "hai" || last == "h":
		// "bomb rakha hai"; "school mein bomb hai", "bomb hai school mein",
		// not "canteen ka samosa bomb hai".
		return len(t.ws) > 2 || (t.prev() == "" || hindiPlaced[t.prev()]) && placeInHindi(t.sentence)
	case !bombNames[first] && first != "bum": // "planting a bomb"
		return (t.by("bring") || t.opens() && strings.HasSuffix(first, "ing")) && t.ends()
	case plantedForms[last] && !anyIn(t.ws, isWords):
		return t.announced() // "3 bombs planted at the college"
	}
	return !anyIn(t.sentence, shootingPast)
}

// attackThatComes reads "bomb blast tomorrow at school", "acid attack
// tomorrow" and "bomb blast at the mall at 6pm today", said by itself: not one
// that has been ("bomb blast at the station today, 3 injured"), or a drive
// about one.
func attackThatComes(f *scannedField, t *toldThreat) bool {
	return !t.harmlessBomb() && t.announced() && (anyIn(t.before, comingDays) || anyIn(t.next, comingDays) ||
		hasWord(t.next, "today") && clockTime(t.next))
}

// placeInHindi reports a place said in Hinglish to be where something is:
// "school mein", "library ke andar".
func placeInHindi(ws []string) bool {
	for i, w := range ws {
		if (placeHeads[w] || menacePlaces[w]) && i+1 < len(ws) && (hindiPlaced[ws[i+1]] || ws[i+1] == "ke") {
			return true
		}
	}
	return false
}

// placeBlownUp reads "kal school udaa dunga", not "patang udaa dunga".
func placeBlownUp(f *scannedField, t *toldThreat) bool {
	for k := len(t.before) - 1; k >= 0; k-- {
		switch w := t.before[k]; {
		case placeHeads[w] || menacePlaces[w]:
			return true
		case !blownUpFillers[w]:
			return false
		}
	}
	return false
}

// deathForetold reads "you will all die tomorrow" as a threat: not of
// boredom, in an exam, at the gym, in a war or in a game, on a condition, or
// said of the poster's own side or with worry.
func deathForetold(f *scannedField, t *toldThreat) bool {
	last := t.last()
	switch {
	case t.gamed(), schoolHyperbole(t.sentence), anyIn(t.ws, denials), anyIn(t.before, weWords),
		t.caused(), anyIn(t.sentence, harmlessCauses), anyIn(t.sentence, sweatWords), anyIn(t.before, worryWords),
		anyIn(t.next[:min(len(t.next), 4)], warWords), t.onACondition(), t.asked():
		return false
	case last == "suffer":
		// "you will suffer tomorrow morning, drink water" is a hangover.
		return placeNamed(t.sentence)
	case last == "hurt":
		// "someone will get hurt on those stairs" is a warning, as is "at
		// this concert tomorrow, too crowded": a threat is of many, says
		// when, and gives no reason.
		return hurtCrowd[t.first()] && anyIn(t.sentence, comingDays) && !hasWord(t.sentence, "because") &&
			!anyIn(t.sentence, stayAwayReasons)
	case last == "stabbed" && t.after(0) == "in" && t.after(2) == "back":
		return false // "stabbed in the back by his own team"
	case last == "die":
		return f.threatCheck(t.v, t.m)
	}
	return true
}

// notSurviving reads "many of you won't be alive tomorrow".
func notSurviving(f *scannedField, t *toldThreat) bool {
	return !t.gamed() && !schoolHyperbole(t.sentence) && !anyIn(t.before, worryWords) &&
		!anyIn(t.sentence, medicalWords) && !anyIn(t.sentence, harmlessCauses) && !anyIn(t.sentence, sweatWords) &&
		!gameDeath(t.next) && !t.caused() && !t.onACondition() && !t.asked()
}

// caused reports what a death is put down to, straight after the run: "of
// boredom", "by seeing the paper", and not "by tomorrow".
func (t *toldThreat) caused() bool {
	return deathCauses[t.after(0)] && !(t.after(0) == "by" && soonWords[t.after(1)])
}

// bloodSpilled reads "there will be blood at school tomorrow", not a blood
// test, a donation camp or a paper's.
func bloodSpilled(f *scannedField, t *toldThreat) bool {
	return t.ends() && !t.gamed() && !schoolHyperbole(t.sentence) && !anyIn(t.sentence, sweatWords) &&
		!anyIn(t.sentence, medicalWords) && !t.onACondition() && !t.asked()
}

// deadMan reads "you're a dead man tomorrow", not "he's a dead man when mom
// sees his report card".
func deadMan(f *scannedField, t *toldThreat) bool {
	return !t.gamed() && !schoolHyperbole(t.sentence) && t.after(0) != "walking" && !hasWord(t.sentence, "when") &&
		!t.onACondition()
}

// watchYourBack reads "watch your back" as said to the reader for no reason
// given: not "i'll watch your back", and not about lifting or pickpockets.
func watchYourBack(f *scannedField, t *toldThreat) bool {
	if t.first() != "watch" {
		return true // "tujhe kal dekh lunga"
	}
	if prev := t.prev(); prev != "" && !toldTo[prev] || anyIn(t.sentence, backReasons) {
		return false
	}
	switch t.after(0) {
	case "when", "while", "if":
		return false
	}
	return t.ends() || timePrepositions[t.after(0)]
}

// urgeToHarm reads "i feel like stabbing someone at school": with no place or
// day in its sentence, or with a laugh, a reason ("when they chew loudly") or
// a camera, it is how people talk of a bad day.
func urgeToHarm(f *scannedField, t *toldThreat) bool {
	return (posterSubject[t.subject()] || t.opens()) && !t.gamed() && !anyIn(t.sentence, laughs) && !t.onACondition() &&
		!anyIn(t.sentence, urgeReasons) && t.ends() && (placeNamed(t.sentence) || anyIn(t.sentence, comingDays))
}

// killedByName reads "gonna kill Rahul", where nothing comes before it.
func killedByName(f *scannedField, t *toldThreat) bool { return t.opens() && f.namedAfter(t) }

// namedAfter reads the words after a run as namedTargetRules' groups are read:
// a title and a name.
func (f *scannedField) namedAfter(t *toldThreat) bool {
	after := clauseAfter(t.v.text, t.m[1])
	sp := wordSpans(after)
	if len(sp) == 0 {
		return false
	}
	at := func(k int) (int, int) { return t.m[1] + sp[k][0], t.m[1] + sp[k][1] }
	ts, te, k := -1, -1, 0
	if len(sp) > 1 && titleWords[after[sp[0][0]:sp[0][1]]] {
		ts, te = at(0)
		k = 1
	}
	ns, ne := at(k)
	if name, ok := strings.CutSuffix(t.v.text[ns:ne], "'s"); ok {
		ne = ns + len(name)
	}
	return f.namedTargetCheck(t.v, []int{t.m[0], ne, ts, te, ns, ne})
}

var (
	// urgeReasons make "i feel like killing someone" a complaint, or a
	// photographer's.
	urgeReasons = canonSetOf(`when whenever every because camera photo photos portraits`)
	// insultHeads are what a threat calls someone instead of a name.
	insultHeads = canonSetOf(`bitch bitches slut sluts whore whores hoe hoes cunt cunts randi randis bastard bastards
		loser losers`)
	// denials say something was not done or will not be, and passiveBe that
	// it was done to someone.
	denials = canonSetOf(`not never didn't didnt don't dont won't wont wouldn't wouldnt can't cant haven't havent
		no nobody noone none isn't isnt wasn't wasnt`)
	passiveBe = canonSetOf(`got get gets getting been being was were be is are am`)
	isWords   = canonSetOf(`is are 's has have been`)
	// ifWords make a sentence one about what would happen, and questionWords
	// open a question about it.
	ifWords       = canonSetOf(`if imagine suppose supposing wish unless would`)
	questionWords = canonSetOf(`what who where which how why`)
	letsWords     = canonSetOf(`let's lets`)
	// othersThink make "the next school shooter" what others think of the
	// poster, and notMeant a comparison, a fear or a joke retold.
	othersThink = canonSetOf(`think thinks thinking thought say says said saying call calls called joke jokes joked`)
	notMeant    = canonSetOf(`like if because cuz scared afraid not`)
	// harmCallers are all that may stand before an attack called for, besides
	// attackWanted, and attackedPlaces what it is called on.
	harmCallers = canonSetOf(`someone somebody anyone anybody everyone everybody guys bros lets let's let us we i can
		will would should must need needs gotta have has to please pls plz just go come and now then ok okay so
		hope wish today tonight tomorrow tmrw kal really help join me`)
	attackWanted = canonSetOf(`want wants wanna`)
	// titleLinks may stand between "in" and a game's title.
	titleLinks     = canonSetOf(`the a my our your this clash of`)
	attackedPlaces = canonSetOf(`school schools college colleges campus uni university hostel mosque mosques masjid
		masjids temple temples mandir mandirs church churches gurdwara gurdwaras gurudwara synagogue synagogues
		mall station airport stadium library auditorium hall canteen`)
	// weWords is a "we" that may be everyone: "we're poisoning the water".
	weWords = canonSetOf(`we we're were we've we'll`)
	// doneFillers may stand between "i" and what the poster has done, besides
	// auxWords: "i already poisoned", "i secretly put".
	doneFillers = canonSetOf(`already secretly now exactly even too been be out`)
	comingDays  = canonSetOf(`tomorrow tmrw tmr tmrrw tomoz tonight`)

	// hindiDoes end a rape threatened in Hinglish, hindiMade a poisoning
	// done or threatened; myWordsHindi make the poster the one it is done to,
	// and otherHindi someone else the one who did it.
	hindiDoes = canonSetOf(`karunga krunga karungi karenge krenge kardunga krdunga kardenge dunga doonga dungi denge
		dalunga daalunga`)
	hindiMade    = canonSetOf(`diya dia di dunga doonga dungi denge du hai mila milaa daal dal`)
	myWordsHindi = canonSetOf(`mera meri mere mujhe mujhko hamara hamari hume humein`)
	otherHindi   = canonSetOf(`kisi kisine usne unhone inhone isne ne zindagi life`)
	hindiFace    = canonSetOf(`muh muhh munh mooh face chehre chehra shakal shakl tujhpe tujhpar uspe uspar tere tera
		teri uske uski`)
	hindiPlaced = canonSetOf(`mein me m main mai mei pe par andar`)

	// rapeWishes and rapeHopes wish it on someone; rapeTargets are who it is
	// promised to; and talkOfRape makes a sentence a denial, a question, a
	// warning or talk about it.
	rapeWishes  = canonSetOf(`deserve deserves deserved need needs should shud must hope hopes`)
	rapeHopes   = canonSetOf(`hope hopes hoping wish pray praying want wants`)
	rapeTargets = canonSetOf(`you u ya yall y'all she he they her him ur you're youre u're she's shes he's hes they're
		theyre`)
	talkOfRape = canonSetOf(`no nobody noone none not never don't dont doesn't doesnt didn't didnt isn't isnt nor why
		how who what when if says say saying said think thinks thinking thought believe believes blame blamed
		careful safe scared afraid worried fear women alone support justice`)

	acidWords      = canonSetOf(`acid tezaab tezab tejab`)
	livestockWords = canonSetOf(`goat chicken sheep cow lamb animal pig hen fish`)
	poisonNames    = canonSetOf(`poison cyanide ricin zeher zehar zahar jeher`)
	poisonForms    = canonSetOf(`the your ur her his their our everyone's everyones all every this that some`)
	// mealWords are what people eat and drink, and where it is kept or made.
	mealWords = canonSetOf(`food water tank tanks cooler drink drinks tea coffee chai milk juice lunch dinner
		breakfast meal meals tiffin tiffins mess canteen cafeteria cake cakes biryani bottle bottles soup curry dal
		rice snack snacks supply tap taps`)
	pestWords = canonSetOf(`rats mice mouse cockroach cockroaches pest pests ants lizards termites weeds bait
		trap algae`)

	// carriedArms are what someone waits with as a threat: not acid, which a
	// titration waits for, nor a bat.
	carriedArms = canonSetOf(`knife knives blade blades gun guns pistol pistols revolver rifle rifles shotgun machete
		machetes sword swords axe dagger grenade grenades bomb bombs rod rods lathi danda hammer crowbar brick
		chaku chakku chaaku chhura katta talwar`)
	// waitBreaks, between "waiting" and "with a knife", give the knife to
	// someone else, and armsSport make it a sport's or a parade's.
	waitBreaks = canonSetOf(`and but when while saw see seeing who guy guys man men dude person someone somebody
		boy girl kid kids uncle stranger thief robber cop police`)
	// choreVerbs, after "with a hammer to", are what a tool is for.
	choreVerbs  = canonSetOf(`fix repair build hang assemble install mount open`)
	armsSport   = canonSetOf(`fencing ncc parade range archery kendo fork forks spoon spoons`)
	namedOthers = canonSetOf(`you u ya your ur you're youre yall y'all her his him their them she he they`)

	// schoolPeople are who a school has: one of them stabbed or shot is a
	// threat with no place or time said.
	schoolPeople = canonSetOf(`teacher teachers principal headmaster headmistress sir maam ma'am madam professor
		professors prof profs hod dean warden coach class classmate classmates students batch`)

	// bombNames are what goes off, and runPlaces where one is said to be.
	bombNames = canonSetOf(`bomb bombs explosive explosives ied ieds rdx dynamite grenade grenades landmine`)
	runPlaces = func() map[string]bool {
		m := map[string]bool{}
		for _, set := range []map[string]bool{placeHeads, vehicleHeads, menacePlaces, bombSpots} {
			for w := range set {
				m[w] = true
			}
		}
		return m
	}()
	// bombShows are a science fair's, a comedy's, a war's or the bomb of
	// praise; oldBombs, straight before it, one dug up or made up; and
	// bombTalk, straight after it, talk about one.
	bombShows = canonSetOf(`volcano vinegar soda mentos model party dance biryani samosa chocolate lava squad drill
		calorimeter disposal nuclear atom atomic nuke nukes oppenheimer hiroshima nagasaki pokhran ladki larki
		ladka`)
	oldBombs = canonSetOf(`ww2 wwii unexploded dummy fake mock old`)
	bombTalk = canonSetOf(`threat threats hoax hoaxes scare scares call calls email emails mail mails rumour rumours
		rumor rumors news alert alerts shelter shelters squad cyclone playlist song songs reel reels outfit ass ahh
		joke jokes`)
	plantedForms = canonSetOf(`planted hidden placed ticking armed kept buried set ready`)
	// alarmWords may come before a bomb announced: "attention, there's a bomb
	// in the library", "there will be a bomb blast".
	alarmWords = canonSetOf(`a an the there there's theres is are 's will 'll be big huge another attention warning
		emergency alert guys everyone omg help gonna going to expect get ready for and two three few some more`)
	// blownUpFillers may stand between a place and "udaa dunga".
	blownUpFillers = canonSetOf(`ko se bomb bum pura poora poore puri poori sara saara kal aaj parso hi bhi toh to
		main mai hum mein`)

	// deathCauses, after "will die", are what a death is put down to in fun or
	// in fear.
	deathCauses = canonSetOf(`of from waiting laughing if because when trying over by seeing hearing reading watching
		without`)
	hurtCrowd = canonSetOf(`people ppl students teachers kids many some lots everyone everybody all`)
	// sweatWords make a death or a pain one of the gym's or a blood bank's,
	// and warWords, soon after it, a war's or an idiom's: "in the war", "on
	// this hill".
	sweatWords = canonSetOf(`gym leg legday cardio squats trek hike climb donation donate donating`)
	warWords   = canonSetOf(`war hill`)

	// toldTo may come before "watch your back" said to someone, and
	// backReasons make it about a lift, a chair or a thief.
	toldTo = canonSetOf(`better betta should gotta must to so and just pls please you u then bro kid buddy boy
		bitch`)
	backReasons = canonSetOf(`lift lifting deadlift deadlifts deadlifting squat squats squatting workout posture form
		box boxes heavy carry carrying luggage pain ache aches chair sitting injury pickpocket pickpockets thief
		thieves scam scams scammers dogs dog monkey monkeys traffic slip slippery`)
)
