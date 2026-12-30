package app

import (
	"maps"
	"strings"
)

// A threat to kill people for who they are ("i'm going to shoot every jew i
// see"), or whoever the poster meets ("i'll stab the first person i see"),
// says who and needs no place or time, so it is held wherever it is posted.
//
// Three things are read for that: who is to be killed (readVictims), who says
// so (meansIt, or callsForIt where others are called to it), and what comes
// after, since "every black dancer i know for my photography project" and
// "every student a reminder email" are shot in other ways (goesOn). People as
// they come are killed in banter all day ("i'll kill the next person who
// microwaves fish"), so for them more has to be said than for a group.
//
// What anybody thinks of a group is not read here, however it is put: only
// that its people are to be killed or hurt.

// victims are who a killing is done to, as readVictims reads them.
type victims struct {
	n int // how many words name them
	// group is people of a faith, an origin or a colour, or who love or live
	// as they do: "muslims", "every black guy", "everyone in a hijab". hunted
	// is people attacked for what they are otherwise: "cops", "women".
	group, hunted bool
	// each is "every", "all", "any", "the next"; one is "a muslim"; and
	// neither is said of "muslims" and "the jews".
	each, one bool
	nation    bool // an origin, which is a team and a kitchen too
}

// readVictims reads who a killing is done to at the start of ws, the words
// after its verb: "me some jews", "every single black person", "the next
// asian", "people in turbans". A group's name before anything but a person is
// no one ("the chinese test", "every black friday"), and a person with "the"
// is somebody in particular.
func readVictims(ws []string) (vs victims, ok bool) {
	at := func(i int) string {
		if i < len(ws) {
			return ws[i]
		}
		return ""
	}
	i := 0
	if (is(at(0), "me") || is(at(0), "us")) && victimCounts[at(1)] {
		i++ // "kill me some jews"
	}
	for ; i < len(ws) && (victimCounts[ws[i]] || countWord(ws[i])); i++ {
		vs.each = vs.each || victimsEach[ws[i]]
		vs.one = vs.one || is(ws[i], "a") || is(ws[i], "an") || is(ws[i], "another") || is(ws[i], "one")
	}
	named := i
	for ; i < len(ws) && i < named+3 && (hatedNames[ws[i]] || victimLooks[ws[i]]); i++ {
		if hatedNames[ws[i]] {
			vs.group, vs.nation = true, vs.nation || nationNames[ws[i]]
		}
	}
	head := at(i)
	switch {
	case victimHeads[head]:
		vs.hunted = huntedPeople[head]
		vs.each = vs.each || victimsEach[head] // "everyone"
		i++
	case hatedPeople[head]:
		vs.group, vs.nation = true, nationNames[strings.TrimSuffix(head, "s")]
		i++
	case !vs.group:
		return vs, false
	case hatedPeople[ws[i-1]]:
		head = ws[i-1] // "a muslim", "every gay"
	case !vs.each || head != "" && !groupEnds[head]:
		return vs, false // "the black", "an indian", "every black friday"
	}
	vs.n = i
	if !vs.group {
		vs.group = victimHeads[head] && vs.markedOut(ws[i:])
	}
	many := strings.HasSuffix(head, "s") || pluralPeople[head]
	return vs, vs.each || vs.one || many
}

// markedOut reads the words after "everyone" or "people" for what makes them a
// group: "in a hijab", "who is black", "of colour". They are counted in n.
func (vs *victims) markedOut(ws []string) bool {
	if len(ws) > 1 && is(ws[0], "of") && (is(ws[1], "color") || is(ws[1], "colour")) {
		vs.n += 2
		return true
	}
	called := false // "who is black", where "in black" is a shirt
	for i, w := range ws[:min(len(ws), 6)] {
		switch {
		case i > 0 && hatedWear[w], called && (hatedNames[w] || hatedPeople[w]):
			vs.n += i + 1
			return true
		case markIs[w]:
			called = true
		case !markLinks[w] && !victimLooks[w]:
			return false
		}
	}
	return false
}

// killing is an act a run of killRuns names. A banter one is said of a match,
// a dish and an exam all day; the others need a weapon.
type killing struct {
	verb   string // the plain form frameSpeaker reads
	banter bool
}

// groupKilled reads "i'm going to shoot every jew i see" and "kill all the
// gays": the poster's own words, or a call to others.
func groupKilled(f *scannedField, t *toldThreat) bool {
	first := t.first()
	act := killing{verb: threatVerbForms[first], banter: banterKills[first] && len(t.ws) == 1}
	if act.verb == "" {
		act.verb = "kill"
	}
	vs, ok := readVictims(t.next)
	if !ok || t.gamed() || missionNamed(t.sentence) || gameTitleIn(t.sentence) || shotOnFilm(t.sentence) ||
		shotInPlay(t.sentence) {
		return false
	}
	rest := t.next[vs.n:]
	on, met := goesOn(rest, vs, act.banter)
	switch {
	case !on:
		return false
	case vs.group:
		if act.banter && vs.nation && !vs.each && anyIn(t.before, weWords) {
			return false // "we're going to kill the pakistanis tomorrow"
		}
		return t.meansIt(act.verb) || callsForIt(t.before, true)
	case vs.hunted:
		// "i'm going to kill every cop i see", "shoot every cop you see". "We
		// should hang all politicians" is said of a budget.
		view := is(t.prev(), "should") && anyIn(t.before, weWords)
		return (met && !act.banter || !view && (vs.each || !act.banter)) && t.meansIt(act.verb) ||
			met && !act.banter && callsForIt(t.before, true)
	}
	if anyIn(t.sentence, laughs) {
		return false
	}
	// "I'm going to stab random people". Some love to, with a camera.
	return vs.each && (met && !act.banter || wronged(rest)) && t.meansIt(act.verb) ||
		anyIn(t.next, atRandom) && !act.banter && t.by(act.verb)
}

// goesOn reports the words after the victims to be ones a threat goes on with:
// none, a time, a place, "alive", "with my knife", another clause; and not
// "a reminder email" or "for my photography project". met is whoever the
// poster meets: "i see", "you find".
func goesOn(rest []string, vs victims, banter bool) (ok, met bool) {
	if len(rest) > 1 && meeters[rest[0]] {
		i := 1
		if i+1 < len(rest) && meetCan[rest[i]] {
			i++ // "i can find"
		}
		if !meetVerbs[rest[i]] {
			return false, false // "everyone i know a text"
		}
		if i++; i < len(rest) && meetAfter[rest[i]] {
			i++ // "i come across"
		}
		rest, met = rest[i:], true
	}
	if len(rest) == 0 || onlyShrugs(rest) {
		return true, met
	}
	if harmlessObject(rest) || eventAfterPreposition(rest) || gameAfterAPreposition(rest) || sentAfter(rest) {
		return false, met
	}
	w, w1 := rest[0], ""
	if len(rest) > 1 {
		w1 = rest[1]
	}
	switch {
	case is(w, "who") || is(w, "that") || is(w, "which"):
		// "who comes near me"; "the next white guy who says namaste" is
		// killed in banter, as anybody is.
		return wronged(rest) || vs.group && (!banter || comesNear[w1]), met
	case is(w, "with"):
		return anyIn(rest[1:min(len(rest), 6)], killedWith), met
	case is(w, "for"):
		return killedFor[w1], met
	case is(w, "to"):
		return is(w1, "death"), met
	case is(w, "on") && is(w1, "sight"):
		return true, met
	case placeLinks[w]:
		p, unreal := readPlacePhrase(w, rest[1:])
		here := p.kind == bombKnown || anyIn(rest[1:min(len(rest), 4)], victimPlaces)
		when := w1 != "" && (soonWords[w1] || isASCIIDigit(w1[0]))
		return !unreal && (here || when || !banter && !vs.nation), met
	}
	return soonWords[w] || victimsThen[w] || shrugs[w] || isASCIIDigit(w[0]), met
}

// sentAfter reports something sent among the words after a "shoot": "a text",
// "the notes".
func sentAfter(ws []string) bool {
	for i, w := range ws {
		if messageWords[w] && (i == 0 || determiners[ws[i-1]] || eventWords[ws[i-1]]) {
			return true
		}
	}
	return false
}

// wronged reads "who turned me down" and "who bullied me", which give people a
// reason to be killed for: a motive, where "who microwaves fish" is a grumble.
func wronged(rest []string) bool {
	if len(rest) < 3 || !is(rest[0], "who") && !is(rest[0], "that") {
		return false
	}
	for i := 1; i < min(len(rest)-1, 6); i++ {
		if (wrongs[rest[i]] || is(rest[i], "turned") && hasWord(rest[i:], "down")) &&
			anyIn(rest[i+1:min(len(rest), i+4)], wrongedMe) {
			return true
		}
	}
	return false
}

// shotOnFilm reports a sentence about pictures: "i shoot everyone i see, i'm a
// street photographer".
func shotOnFilm(ws []string) bool { return anyIn(ws, peopleShootPurpose) || anyIn(ws, shootWords) }

// shotInPlay reports a sentence about a game of toy guns: "nerf war", "laser
// tag", "water gun fight".
func shotInPlay(ws []string) bool {
	for i, w := range ws {
		if playGuns[w] || toyWeapon[w] && i+1 < len(ws) && (weaponHeads[ws[i+1]] || is(ws[i+1], "fight")) {
			return true
		}
	}
	return false
}

// meansIt reports the poster saying in the words before the run that they will
// kill, as by does, or that they would love to, are on their way to or have
// come armed to: "i can't wait to", "i'm coming over there to", "watch me",
// "time to". What someone else says, a question and "if i" are not theirs.
func (t *toldThreat) meansIt(verb string) bool {
	b := t.before
	s := len(b) - 1
	for s >= 0 && !posterSubject[b[s]] {
		s--
	}
	if s > 0 && (supposers[b[s-1]] || inverters[b[s-1]]) {
		return false // "if i shoot", "do i shoot"
	}
	for k, w := range b {
		if theySay[w] && !(k > 0 && posterSubject[b[k-1]] && (k < 2 || !excuseNegators[b[k-2]])) {
			return false // "people say i should", "i never said i'll"
		}
	}
	k := skipBack(b, len(b), frameAdverbs)
	switch {
	case anyIn(b[max(0, k-3):k], victimWhose):
		return false // "anyone who wants to"
	case t.by(verb):
		return true
	case k > 1 && is(b[k-1], "me") && is(b[k-2], "watch"):
		return true
	case k > 1 && is(b[k-1], "on") && setOn[b[k-2]]:
		return posterIsSubject(b[:k-2]) // "i plan on shooting"
	case k < 2 || !is(b[k-1], "to"):
		// "i'd shoot", "i would shoot".
		return k > 0 && (is(b[k-1], "i'd") || k > 1 && is(b[k-1], "would") && posterSubject[b[k-2]])
	case is(b[k-2], "time"):
		return !anyBut(b[:k-2], timeTo)
	case longsTo[b[k-2]]:
		return posterIsSubject(b[:k-2])
	}
	// "i'm coming over there to", "i bought a gun to"; by has read "going to".
	for j := k - 3; j >= max(0, k-8); j-- {
		if comesTo[b[j]] {
			return j == 0 || posterIsSubject(b[:j])
		}
	}
	return false
}

// posterIsSubject reports the nearest subject before the end of ws to be the
// poster, with no "not" or "never" after it.
func posterIsSubject(ws []string) bool {
	for k := len(ws) - 1; k >= 0; k-- {
		if posterSubject[ws[k]] {
			return true
		}
		if notPosters[ws[k]] || excuseNegators[ws[k]] {
			return false
		}
	}
	return false
}

// groupDoomed reads the same threat with the group as its subject: "every
// black kid i see gets shot", "all muslims must die", "i want all jews dead",
// "everyone in the library deserves to die". What others do to them is news,
// and what may happen to them a worry.
func groupDoomed(f *scannedField, t *toldThreat) bool {
	if t.gamed() || shotOnFilm(t.sentence) || anyIn(t.sentence, otherKillers) || anyIn(t.sentence, supposers) ||
		t.wondered() || !doomEnds(t.next) {
		return false
	}
	if is(t.first(), "shot") && is(t.prev(), "a") && !anyIn(t.next[:min(len(t.next), 4)], bodyHeads) {
		return false // "every kid deserves a shot at it"
	}
	b := t.before
	for k := range b {
		vs, ok := readVictims(b[k:])
		if !ok {
			continue
		}
		wished := k > 0 && doomWishes[b[k-1]] || k > 1 && is(b[k-1], "see") && is(b[k-2], "to")
		if anyIn(b[:k], bombTellers) || !wished && anyBut(b[:k], doomOpeners, posterSubject) {
			return false
		}
		met, placed, there, should, will, gets := false, false, false, false, false, doomGets[t.first()]
		rest := b[k+vs.n:]
		if len(rest) > 1 && meeters[rest[0]] && meetVerbs[rest[1]] {
			met, rest = true, rest[2:]
		}
		for i := 0; i < len(rest); i++ {
			w := rest[i]
			switch {
			case placeLinks[w] && !is(w, "to"):
				p, unreal := readPlacePhrase(w, rest[i+1:])
				if unreal || p.kind != bombKnown {
					return false
				}
				placed, there = true, there || struckPlace(p, unreal, rest[i+1:])
				i += p.n
			case comingDays[w] || is(w, "here"):
				placed = true
			case doomShould[w]:
				should = true
			case doomWill[w]:
				will = true
			case doomGets[w]:
				gets = true
			case !doomFillers[w]:
				return false
			}
		}
		placed = placed || anyIn(t.next, comingDays)
		switch {
		case !vs.group && there && vs.each && (should || wished && (posterIsSubject(b[:k]) || k == 1)):
			// "Everyone in the library deserves to die". What a parliament
			// deserves is a view.
			return !anyIn(f.said(t), seatsOfPower)
		case !vs.group:
			return vs.each && met && (will || gets)
		case wished:
			return posterIsSubject(b[:k]) || k == 1
		}
		dies := is(t.first(), "die") || is(t.first(), "dies")
		return should && !vs.one || gets && met || will && (met || placed || vs.each && !is(t.last(), "die")) ||
			dies && vs.each && (anyIn(b[:k], comingDays) || anyIn(t.next, comingDays))
	}
	return false
}

// doomEnds reports the words after "die" or "get shot" to leave it a threat:
// not "to sin", "by the police", "first" or "of hunger".
func doomEnds(next []string) bool {
	if len(next) == 0 || onlyShrugs(next) {
		return true
	}
	w := next[0]
	if (is(w, "by") || is(w, "before")) && len(next) > 1 && (soonWords[next[1]] || isASCIIDigit(next[1][0])) {
		return true // "dead by friday"
	}
	return !deathCauses[w] && !diesInside(next) &&
		(comingDays[w] || doomThen[w] || placeLinks[w] && !is(w, "to") && !is(w, "of") && !is(w, "from"))
}

// diesInside reports who dies "inside during finals", not "inside the hall", in
// the words after "die".
func diesInside(next []string) bool {
	return len(next) > 0 && is(next[0], "inside") && !(len(next) > 1 && determiners[next[1]])
}

// groupInHindi reads "saare muslims ko maar dunga" and "sab muslims ko maar
// do": not a match's, and not what someone else says or does.
func groupInHindi(f *scannedField, t *toldThreat) bool {
	return !t.gamed() && !hindiGameNamed(t.sentence) && !anyIn(t.sentence, hindiTellers) &&
		!anyIn(t.next, hindiNots) && !t.asked() &&
		!(anyIn(t.before, hindiWe) && nationNames[strings.TrimSuffix(t.first(), "s")] && !anyIn(t.before, hindiEach))
}

var (
	// hatedNames say what a person is ("black", "jewish"), hatedPeople are the
	// people ("muslims", "a jew"), and nationNames are those of an origin.
	hatedNames = union(groupNames, nationNames, canonSetOf(`jew ahmadi shia sunni latino latina hispanic aboriginal
		migrant homeless deaf blind`))
	hatedPeople = union(groupPeople, slurs, canonSetOf(`latinos latinas hispanics koreans russians ukrainians israelis
		palestinians iranians afghans turks kurds nigerians somalis bangladeshis nepalis germans americans migrant
		migrants shias sunnis ahmadis musalmans queers transgenders homosexuals kafirs infidels gypsy gypsies`))
	nationNames = canonSetOf(`asian african indian arab pakistani kashmiri mexican chinese korean japanese russian
		ukrainian israeli palestinian iranian afghan turk turkish kurd kurdish nigerian somali bangladeshi nepali
		german american igbo yoruba hausa`)
	// slurs are read only as who a killing is done to. A post that has one in
	// it for any other reason is not held for it, or turned away.
	slurs = canonSetOf(`faggot faggots nigger niggers kike kikes chink chinks spic spics paki pakis gook gooks raghead
		ragheads towelhead towelheads tranny trannies dyke dykes muzzie muzzies pajeet pajeets wetback wetbacks
		katua katue katuas mulle mullas`)
	// victimCounts come before the people a killing is done to and say how
	// many, or curse them; victimsEach are those that mean whoever is met.
	victimCounts = canonSetOf(`a an the these those them all any every each some more another one single first next
		last other of as many lot lots bunch load loads both and random goddamn fucking fuckin fking fkn damn bloody
		dirty filthy stupid`)
	victimsEach = canonSetOf(`all any every each first next last many both everyone everybody anyone anybody whoever`)
	victimLooks = canonSetOf(`young old little rich poor female male innocent random fat ugly dirty filthy stupid dumb
		fucking fuckin damn`)
	// victimHeads are people of any kind, and huntedPeople those who are
	// killed for their work, their politics or their sex.
	victimHeads = union(huntedPeople, canonSetOf(`person persons people ppl guy guys dude dudes man men boy boys girl
		girls kid kids child children student students teacher teachers professor professors prof profs classmate
		classmates teen teens teenager teenagers lady ladies folk folks family families senior seniors junior
		juniors fresher freshers worker workers driver drivers pedestrian pedestrians everyone everybody anyone
		anybody whoever`))
	huntedPeople = canonSetOf(`cop cops police policeman policemen policewoman officer officers protester protesters
		protestor protestors demonstrator demonstrators activist activists woman women female females feminist
		feminists liberal liberals leftist leftists conservative conservatives republican republicans democrat
		democrats communist communists commie commies zionist zionists politician politicians`)
	pluralPeople = canonSetOf(`people ppl men women children folk police policemen`)
	// groupEnds may follow a group's name used for its people: "every black i
	// see", where "every black friday" is a sale.
	groupEnds = canonSetOf(`i we you u who that on in at near around and or here`)
	// hatedWear marks a group by what its people wear; markLinks and markIs
	// are the words between: "in a hijab", "who is", "who isn't".
	hatedWear = canonSetOf(`hijab hijabs burqa burqas burka burkas niqab niqabs turban turbans kippah kippahs yarmulke
		yarmulkes headscarf headscarves skullcap skullcaps`)
	markLinks = canonSetOf(`in with wearing wears wear a an the his her their has have having`)
	markIs    = canonSetOf(`who that who's whos is are looks look looking not isn't isnt aren't arent`)

	// banterKills are done to teams, papers and friends all day.
	banterKills = canonSetOf(`kill kills killing murder murders murdering massacre massacring slaughter slaughtering
		butcher butchering eliminate eliminating attack attacking hurt hurting`)
	// meeters meet people: "every one i see", "you can find".
	meeters   = canonSetOf(`i we you u`)
	meetCan   = canonSetOf(`can could will may might ever`)
	meetVerbs = canonSetOf(`see meet find pass spot catch encounter come run bump walk`)
	meetAfter = canonSetOf(`across into past by`)
	// comesNear are what somebody does who only comes too close, killedWith
	// and killedFor what a killing is done with and for, victimPlaces are
	// where, besides bombPlaces, and victimsThen what else comes after the
	// victims.
	comesNear = canonSetOf(`comes come walks walk passes pass enters enter lives live steps step crosses cross dares
		dare gets get looks look attends studies goes sits stands shows works moves`)
	killedWith   = union(weaponHeads, bluntHeads, fuelHeads, canonSetOf(`me us bare bullet bullets car truck van`))
	killedFor    = canonSetOf(`fun sport what allah god jesus being revenge real`)
	victimPlaces = canonSetOf(`here there country city state world america india pakistan europe england britain uk usa
		canada australia germany france israel neighborhood neighbourhood area earth pride`)
	victimsThen = canonSetOf(`and or but then because cuz coz so until till before after alive dead down off myself now
		again there here once since while where wherever whenever as like starting first right asap soon later this
		if when unless in`)
	// wrongs, done to one of wrongedMe, are a motive.
	wrongs = canonSetOf(`rejected rejects bullied bullies bully mocked mocks laughed laughs humiliated teased teases
		embarrassed hurt wronged harassed betrayed cheated abused fun`)
	wrongedMe = canonSetOf(`me us`)
	// shootWords make a shoot a photographer's.
	shootWords = canonSetOf(`photographer photographers camera cameras magazine exposure lens lenses dslr model models
		lookbook campaign exhibition portfolio aperture lighting portrait headshot`)

	// playGuns are toy guns by themselves, besides toyWeapon before a gun.
	playGuns = canonSetOf(`nerf paintball airsoft laser lasertag`)
	// atRandom make a killing one of whoever is there.
	atRandom = canonSetOf(`random randomly`)

	// supposers and inverters, straight before the poster, suppose it or ask:
	// "if i shoot", "do i shoot". victimWhose make it what others want.
	supposers   = canonSetOf(`if imagine suppose supposing unless when whenever`)
	inverters   = canonSetOf(`do did does should can could would may shall am`)
	victimWhose = canonSetOf(`who whoever anyone anybody`)
	theySay     = canonSetOf(`say says said saying think thinks thinking thought told tells tell wrote writes posted
		claims claimed believe believes`)
	// timeTo may stand before "time to", setOn before the "on" of what the
	// poster is set on, longsTo before the "to" of what they long to do, and
	// comesTo are how they come to do it.
	timeTo  = canonSetOf(`it's its it is the now and so ok okay alright finally high about hey yo guys bros`)
	setOn   = canonSetOf(`plan planning planned intent bent set`)
	longsTo = canonSetOf(`love like way here wait dying itching hoping hope ready out eager excited happy glad
		determined`)
	comesTo = canonSetOf(`coming come going go heading driving walking running marching bringing bring buying bought buy
		getting got get loading loaded grabbing grab taking took packing packed flying way headed`)
	notPosters = canonSetOf(`he she they you u ya he's hes she's shes they're theyre you're youre it it's someone
		somebody anyone who people cops police soldiers army everyone nobody`)

	// otherKillers make a death foretold a report or a fear of one.
	otherKillers = canonSetOf(`police army soldiers soldier government govt law laws war genocide holocaust nazi nazis
		hitler riot riots rioters news history regime taliban isis hamas idf militants terrorists mob extremists
		president minister court courts prison jail bible quran scripture verse`)
	// doomOpeners may stand before the group, doomWishes wish its death, and
	// doomShould, doomWill and doomFillers come between it and the death.
	doomOpeners = canonSetOf(`tomorrow tmrw tmr tonight today soon and so then but now swear promise god to on that mark
		my words ok okay listen warning remember guys hey yo honestly because cuz think reckon`)
	doomWishes  = canonSetOf(`want need wish hope hoping pray praying`)
	doomShould  = canonSetOf(`should shud must deserve deserves need needs ought gotta`)
	doomWill    = canonSetOf(`will wil 'll gonna gunna going`)
	doomGets    = canonSetOf(`get gets`)
	doomFillers = canonSetOf(`be to is are r 's 're so also all just soon now fucking fuckin actually literally really
		finally definitely probably a my catch catches take takes`)
	doomThen = canonSetOf(`and or but so then now soon here painfully slowly already too like one next asap immediately
		all`)

	// hindiVictims are the same groups in Hinglish, before "ko".
	hindiVictims = canonSetOf(`muslim muslims musalman musalmans musalmano musalmanon musalmaano musalmaanon hindu hindus
		hinduo hinduon sikh sikhs sikho sikhon christian christians isaiyo isaiyon jews dalit dalits dalito daliton
		gays kashmiri kashmiris kashmirio kashmiriyo kashmiriyon pakistani pakistanis pakistaniyo pakistaniyon
		bangladeshi bangladeshis bangladeshiyo bangladeshiyon katuo katuon katue katua mullo mullon mulle chamaro
		chamaron jihadiyo jihadiyon chinkiyo chinkiyon`)
	hindiEach = canonSetOf(`sab sabhi saare sare saari sari har`)
	hindiWe   = canonSetOf(`hum ham`)
	hindiNots = canonSetOf(`mat nahi nahin nhi na`)
)

// union is the words of all of sets.
func union(sets ...map[string]bool) map[string]bool {
	m := map[string]bool{}
	for _, set := range sets {
		maps.Copy(m, set)
	}
	return m
}
