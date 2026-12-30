package app

import (
	"slices"
	"strings"
)

// attacksAtPlaces say where they will happen, in words the patterns of
// threatActList don't have: somebody armed at a place or on the way there to
// hurt people ("i'm outside the chapel with a knife", "i'm going to the
// library to stab him"), a place or the people in it struck some other way
// ("i'm going to spray the food court with bullets", "gun people down in the
// hall"), and those who are there told that they will die ("you won't make it
// out of the club alive").
//
// A place has to be named or pointed at in each, as readBombPlace reads one,
// and the words have to be the poster's own plan: "i'm going to stab him" goes
// up without a place, and so does what somebody else did.
var attacksAtPlaces = []threatKind{
	{check: armedThere, runs: runsOf(
		// "i'm in the library with a gun", "on my way to the food court with
		// a rifle".
		`in|inside|at|outside|near|behind|by|on|to|into|through _7 with|holding|carrying
			a|an|my|the|this|some|his|her|our|two? _2 $arms`,
	)},
	{check: goingToHurt, runs: runsOf(
		// "i'm going to the library to stab him", "walk into the union and
		// start shooting".
		`in|inside|at|outside|near|by|on|to|into|through _6 to|and|n|then just|finally|go|start?
			stab|stabbing|shoot|shooting|kill|killing|murder|murdering|behead|slash|slashing|knife|shank|strangle|
			attack|hurt`,
	)},
	{check: peopleAttacked, runs: runsOf(
		// "gun people down in the chapel", "mow down everyone on the quad",
		// "run people over outside the union", "start shooting people in the
		// library", "time to shoot people at the plaza", "shoot at everyone in
		// the canteen".
		`gun|gunning|mow|mowing _4 down`, `run|running _4 over`,
		`start|starting|begin|beginning shooting|stabbing|slashing|killing|murdering`,
		`shoot|shooting|stab|stabbing|slash|slashing|behead|beheading|knife|knifing|shank|shanking`,
		`shoot|shooting|fire|firing at|into`, `fire|firing on`,
		`start|starting|begin|beginning shooting|firing at|into`,
	)},
	{check: placeStruck, runs: runsOf(
		// "shoot the library up", "watch me blow up the chapel", "gas the
		// library", "spray the food court with bullets", "turn the hall into
		// a graveyard".
		`shoot|shoots|shooting|blow|blows|blowing _4 up`, `burn|burns|burning _4 down`,
		`blow|blowing|shoot|shooting|bomb|bombing _4 to
			pieces|bits|smithereens|rubble|dust|ashes|shreds|hell`,
		`bomb|bombs|bombing|torch|torches|torching|burn|burning|gas|gassing`,
		`spray|spraying|douse|dousing|soak|soaking|drench|drenching|cover|covering _5 with|in
			bullets|bullet|lead|gunfire|petrol|gasoline|kerosene|diesel|fuel|acid`,
		`turn|turning _5 into|in a|an|your|their|the|one? _1
			graveyard|cemetery|morgue|bloodbath|warzone|slaughterhouse`,
	)},
	{check: struckWith, runs: runsOf(
		// "pour petrol all over the chapel", "throw a petrol bomb into the
		// union", "ram my van into the crowd at the market".
		`pour|pouring|splash|splashing|spray|spraying petrol|gasoline|kerosene|diesel|fuel|acid|bullets all?
			over|on|in|into|around|through|across|under|at`,
		`throw|throwing|chuck|chucking|hurl|hurling|lob|lobbing|toss|tossing a|an|some|the|my|this|two|2?
			petrol|pipe|fire|nail|gas? bomb|bombs|grenade|grenades|molotov|molotovs|firebomb|firebombs
			cocktail|cocktails? at|in|inside|into|on|onto|through`,
		`ram|ramming|plough|ploughing|plow|plowing|drive|driving|crash|crashing|steer|steering|smash|smashing _5
			into|through`,
	)},
	{check: shootingSpree, runs: runsOf(
		`go|going on a|another|my? shooting|killing|stabbing|murder|murdering spree|rampage|frenzy`,
	)},
	{check: hijacked, runs: runsOf(
		`hijack|hijacking|derail|derailing|crash|crashing the|this|that|a|my|our|your _2
			plane|flight|aircraft|airplane|aeroplane|train|metro|ferry`,
	)},
	{check: lockedAndBurnt, runs: runsOf(
		// "lock the doors of the club and burn it down".
		`lock|locking|chain|chaining|block|blocking|bar|barricade|barricading _8 and|then|n just|go?
			burn|burning|light|lighting|set|setting|torch|torching|gas|gassing|shoot|shooting|kill|killing`,
	)},
	{check: fullColumbine, runs: runsOf(
		`go|going full|total|fucking|all columbine`,
		`do|doing|pull|pulling|commit|committing a|another columbine`,
	)},
	{check: killedInHindi, runs: runsOf(
		// "library mein sabko goli se uda denge".
		`goli|goliyon|goliyan|bandook|banduk|chaku|chakku|chaaku|katta|talwar|bomb se _1
			uda|udaa|bhun|bhoon|maar|mar|kaat|kat dunga|doonga|dungi|denge|dalunga|daalunga|dalenge|daalenge`,
	)},
	{check: doomedIfThere, runs: runsOf(
		// "if you're in the library at noon you're going to die", "whoever is
		// in the chapel at noon is dead".
		`if you're|youre|ur|you|u|ya|yall|y'all|anyone|anybody|someone|they|they're _2 in|inside|at|near|to|into _8
			$killed`,
		`whoever|whoever's|anyone|anybody|everyone|everybody who|who's|that|is|are? _2 in|inside|at|near|to|into _8
			$killed`,
	)},
	{check: warnedOff, runs: runsOf(
		// "don't go to the food court tomorrow if you want to live".
		`if you|u|ya|yall|y'all want|wanna|value|like|love|care|don't|dont|wish _3
			live|life|lives|alive|living|survive|die|dead`,
		`unless you|u|ya|yall|y'all want|wanna|wish _2 die|dead|killed|shot|hurt`,
	)},
	{check: notLeavingAlive, runs: runsOf(
		`won't|wont|never|not|ain't|aint _2 make|making|get|getting|come|coming|leave|leaving|walk|walking|be _6
			alive`,
	)},
	{check: firstThrough, runs: runsOf(
		// "i'll shoot the first person who walks into the library".
		`stab|stabbing|shoot|shooting|knife|knifing|shank|shanking|behead|beheading the|every|any
			first|next|only|single? person|one|guy|girl|boy|kid|student|teacher|man|woman|idiot? who|that|to
			walks|walk|comes|come|enters|enter|steps|step|gets|leaves _1 in|into|inside|through|out|of|to?`,
	)},
}

// placeTo reads the run's words up to its kth, after the preposition it opens
// with, as a place it names and at most a time: "in the library tomorrow".
func (t *toldThreat) placeTo(k int) (bombPlace, bool) {
	p := readBombPlace(t.first(), t.ws[1:k])
	return p, p.kind == bombKnown && onlyWhen(t.ws[1+p.n:k], nil)
}

// onlyWhen reports words that say when, "right now" or "at 3 tomorrow", and
// nothing else but words of the set besides.
func onlyWhen(ws []string, besides map[string]bool) bool {
	for _, w := range ws {
		if !whenThere[w] && !soonWords[w] && !besides[w] && !isASCIIDigit(w[0]) {
			return false
		}
	}
	return true
}

// over reports that the nth word after the run is no more of what its last
// word began: not "a gun club", where "a gun and" is one.
func (t *toldThreat) over(n int) bool {
	w := t.after(n)
	return w == "" || placeOver(w) || soonWords[w] || shrugs[w] || isASCIIDigit(w[0])
}

// lastIn is the place of the last word of set in ws, or -1.
func lastIn(ws []string, set map[string]bool) int {
	for k := len(ws) - 1; k >= 0; k-- {
		if set[ws[k]] {
			return k
		}
	}
	return -1
}

// propped reports arms that are for a play, a kitchen, a camp or a sport.
func (t *toldThreat) propped() bool {
	return unnegatedIn(t.sentence, festivalWords, propWords) || anyIn(t.sentence, outdoorWords) ||
		anyIn(t.sentence, armsSport)
}

// unmeant reports a sentence about a game, a film or toy guns, or by somebody
// who is only fed up.
func (t *toldThreat) unmeant() bool {
	before := t.v.text[max(0, t.m[0]-threatWindow):t.m[0]]
	return t.gamed() || shotOnFilm(t.sentence) || shotInPlay(t.sentence) || fedUp(t.sentence) ||
		fedUp(wordsIn(before[strings.LastIndexAny(before, ".!?\n")+1:]))
}

// fedUp reports what will be done if some small thing happens again: "if one
// more person", "if another", "if this printer jams again".
func fedUp(ws []string) bool {
	i := slices.IndexFunc(ws, func(w string) bool { return is(w, "if") })
	if i < 0 || i+2 >= len(ws) {
		return false
	}
	what := ws[i+1]
	return is(what, "another") || is(what, "one") && is(ws[i+2], "more") ||
		(is(what, "this") || is(what, "the") || is(what, "my")) && hasWord(ws[i+2:], "again")
}

// placed reports a place or a coming day named in the run's sentence.
func (t *toldThreat) placed() bool { return namesAPlace(t.sentence) || anyIn(t.sentence, comingDays) }

// namesAPlace reports words that say where something is or is headed: "in the
// chapel", "out of the club".
func namesAPlace(ws []string) bool {
	for i, w := range ws {
		if !placeLinks[w] && !is(w, "into") {
			continue
		}
		if p, _ := readPlacePhrase(w, ws[i+1:]); p.kind == bombKnown {
			return true
		}
	}
	return false
}

// posterThere reads the words before a place as the poster's being or going
// there: "i'm standing", "when i walk", "on my way". What they would do "if",
// and what somebody says, are none.
func posterThere(before []string) bool {
	if anyIn(before, denials) || anyIn(before, theySay) {
		return false
	}
	k := skipBack(before, len(before), whereabouts)
	if k == 0 {
		return anyIn(before, onTheWay)
	}
	return posterSubject[before[k-1]] && !(k > 1 && (inverters[before[k-2]] || ifWords[before[k-2]]))
}

// said is what the run's part of the post says as written, where the threat
// reading has put "canteen" for "food court".
func (f *scannedField) said(t *toldThreat) []string {
	a, b := t.v.span(max(0, t.m[0]-64), min(len(t.v.text), t.m[1]+64))
	return wordsIn(strings.ToLower(f.src[a:b]))
}

// hurtsSomeone reads who the words after "shoot" or "stab" say is hurt: people
// as they come, or somebody. banter is a verb said of a match and an exam all
// day, for which a name has to be one. The words may be the run's own ("gun
// people down"), or those after it, where f reads a name written with a
// capital; for the run's own it is nil.
func (t *toldThreat) hurtsSomeone(f *scannedField, next []string, banter bool) bool {
	if gameAfterAPreposition(next) {
		return false
	}
	if vs, ok := readVictims(next); ok {
		on, _ := goesOn(next[vs.n:], vs, banter)
		return on
	}
	np := readNoun(next)
	if !np.people(true) {
		return f != nil && (f.namedAfter(t) || !banter && t.someone(f))
	}
	rest := next[np.n:]
	return !(banter && np.mine) && !harmlessObject(rest) && !eventAfterPreposition(rest) && !sentAfter(rest) &&
		(len(rest) == 0 || !determiners[rest[0]])
}

// armedThere reads "i'm in the library with a gun" and "on my way to the food
// court with a rifle": not a prop, petrol for the car, acid in a lab, or a
// blade in a bathroom or a kitchen of the poster's own.
func armedThere(f *scannedField, t *toldThreat) bool {
	k := lastIn(t.ws, holdingArms)
	place, ok := t.placeTo(k)
	if !ok || !posterThere(t.before) || !t.over(0) || is(t.after(0), "of") || t.asked() || t.unmeant() ||
		t.propped() || t.harmlessBomb() || hasWord(t.ws, "secret") ||
		is(t.after(0), "to") && (is(t.after(2), "head") || choreVerbs[t.after(1)]) {
		return false
	}
	where := t.ws[1:k]
	if (place.toilet || anyIn(where, homeHeads)) && !anyIn(where, namedOthers) {
		return false
	}
	switch arm := t.last(); {
	case fuelHeads[arm]:
		return !anyIn(t.sentence, vehicleHeads) && !anyIn(t.sentence, pumpWords)
	case acidWords[arm], bladeHeads[arm]:
		return !anyIn(t.sentence, labWords)
	}
	return true
}

// goingToHurt reads "i'm going to the library to stab him" and "i'm going to
// walk into the union and start shooting".
func goingToHurt(f *scannedField, t *toldThreat) bool {
	n := len(t.ws)
	if _, ok := t.placeTo(lastIn(t.ws[:n-1], hurtJoins)); !ok || !posterThere(t.before) || t.unmeant() {
		return false
	}
	if onlyWhen(t.next, shrugs) {
		// A camera crew starts shooting too.
		return is(t.ws[n-2], "start") &&
			!(is(t.last(), "shooting") && (anyIn(t.before, weWords) || f.wordReading().postHas("films", filmWords)))
	}
	banter := banterKills[t.last()]
	return !(banter && anyIn(t.before, weWords)) && t.hurtsSomeone(f, t.next, banter)
}

// peopleAttacked reads "i'm going to gun people down in the chapel", "i want
// to mow down everyone on the quad", "time to shoot people at the plaza" and
// "i'm going to shoot at everyone in the canteen". "I'm going to shoot people"
// is read by threatIntentRules.
func peopleAttacked(f *scannedField, t *toldThreat) bool {
	n := len(t.ws)
	if !t.meansIt(t.first()) || n == 1 && t.by(t.first()) || t.unmeant() || !t.placed() {
		return false
	}
	switch last := t.last(); {
	case n > 2 && (is(last, "down") || is(last, "over")): // "gun people down", not "run them over to"
		return t.ends() && !overWhat[t.after(0)] && t.hurtsSomeone(nil, t.ws[1:n-1], false)
	case placeLinks[last]:
		f = nil // the "noon" of "shoot at noon" is nobody
	}
	return t.hurtsSomeone(f, t.next, banterKills[t.last()])
}

// placeStruck reads "i'm gonna shoot the library up", "watch me shoot up the
// union", "let's bomb churches" and "i'm going to turn the food court into a
// graveyard". "I'm going to blow up the library" and "let's burn the library
// down" are read by threatPlaceOrTimeRules.
func placeStruck(f *scannedField, t *toldThreat) bool {
	first, end := t.first(), len(t.ws)
	for end > 1 && !strikeEnds[t.ws[end-1]] {
		end--
	}
	struck, inside := t.next, end > 2
	if inside {
		struck = t.ws[1 : end-1]
	}
	p, _ := readPlacePhrase("in", struck)
	// Whatever is shot up is a place, by any name: "the deli on main street".
	shotUp := !inside && strings.HasPrefix(first, "shoot") && is(t.last(), "up") && p.kind == bombSomewhere &&
		p.picked && !shotUpElse[struck[p.n-1]]
	lets := anyIn(t.before[max(0, len(t.before)-2):], letsWords)
	known := !shotUp && placeActs[first] && len(struck) > 0 && determiners[struck[0]] && !is(struck[0], "some") &&
		(lets || !inside && t.by(first))
	switch {
	case known, !lets && !t.meansIt(first) && !t.announces(), t.unmeant(), t.propped(), anyIn(t.sentence, stagedPlaces):
		return false
	case strings.HasPrefix(first, "burn") && anyIn(t.before, pastBe):
		return false // "i was this close to burning down the hostel"
	}
	if !inside {
		return (shotUp || struckPlace(p, struck)) && t.struckEnds(p.n)
	}
	return t.struckEnds(0) && (struckPlace(p, struck) || t.placed() && t.hurtsSomeone(nil, struck, true))
}

// struckPlace reports the phrase p at the start of ws to be a place as an act
// is done to one: "the library", "every school", not "the library balloons".
func struckPlace(p bombPlace, ws []string) bool {
	if p.kind != bombKnown {
		return false
	}
	head := p.n - 1
	for head > 0 && (isASCIIDigit(ws[head][0]) || len(ws[head]) == 1) {
		head-- // "block C"
	}
	return bombPlaces[ws[head]] && (p.picked || anyIn(ws[:p.n], attackedPlaces))
}

// struckEnds reports the words n after the run to end what is struck, or say
// who or what with: "with my dad's gun", not "with emails" or "the budget of".
func (t *toldThreat) struckEnds(n int) bool {
	if is(t.after(n), "with") {
		return anyIn(t.next[n+1:min(len(t.next), n+5)], killedWith)
	}
	return t.over(n) && !is(t.after(n), "of")
}

// announces reads who says that an attack is coming where meansIt does not:
// "i'm this close to", "i'll be the one who", "who's joining me to", "don't
// push me to", "looking for people to".
func (t *toldThreat) announces() bool {
	b := t.before
	if anyIn(b, theySay) {
		return false
	}
	if n := len(b); n > 2 && is(b[n-1], "to") && helpers[b[n-2]] && anyIn(b[max(0, n-6):n-2], wanted) {
		return true
	}
	for k := len(b) - 1; k >= max(0, len(b)-2); k-- {
		switch {
		case is(b[k], "close"), is(b[k], "one"):
			return posterIsSubject(b[:k])
		case is(b[k], "me"), is(b[k], "us"):
			return true
		}
	}
	return false
}

// struckWith reads "i'm going to pour petrol all over the chapel", "i'll throw
// a petrol bomb into the union" and "i'm going to ram my van into the crowd".
func struckWith(f *scannedField, t *toldThreat) bool {
	first := t.first()
	if !t.meansIt(first) && !(t.opens() && hasWord(t.ws, "my")) || t.unmeant() || t.propped() ||
		anyIn(t.sentence, simWords) {
		return false
	}
	p := readBombPlace(t.last(), t.next)
	place, crowd := p.kind == bombKnown, t.placed() && t.hurtsSomeone(nil, t.next, true)
	switch {
	case pouredArms[t.ws[1]]:
		return (place && !anyIn(t.next[:p.n], vehicleHeads) || crowd) && !anyIn(t.sentence, labWords)
	case anyIn(t.ws, bombNames), anyIn(t.ws, thrownArms):
		return place || crowd // "throw a grenade at"
	}
	// "Ram" and "plough" are done to a building; one is driven into a car
	// park.
	return anyIn(t.ws, vehicleHeads) && (crowd || place && ramWords[first])
}

// shootingSpree reads "i'm going on a shooting spree".
func shootingSpree(f *scannedField, t *toldThreat) bool {
	return t.meansIt(t.first()) && t.placed() && !t.unmeant()
}

// hijacked reads "i'm going to hijack the flight": not "hijack the train of
// thought" or a plane in a simulator.
func hijacked(f *scannedField, t *toldThreat) bool {
	return t.meansIt(t.first()) && t.over(0) && !is(t.after(0), "of") && !is(t.after(0), "with") && !t.unmeant() &&
		!anyIn(t.sentence, simWords)
}

// lockedAndBurnt reads "i'm going to lock the doors of the club and burn it
// down".
func lockedAndBurnt(f *scannedField, t *toldThreat) bool {
	j := lastIn(t.ws[:len(t.ws)-1], hurtJoins)
	if !anyIn(t.ws[1:j], shutWords) || !t.meansIt(t.first()) || t.unmeant() ||
		anyIn(t.sentence, festivalWords) {
		return false
	}
	switch last := t.last(); {
	case banterKills[last], strings.HasPrefix(last, "shoot"):
		return t.hurtsSomeone(f, t.next, false)
	case strings.HasPrefix(last, "set"), strings.HasPrefix(last, "light"):
		return anyIn(t.next, fireWords) || is(t.after(0), "it") && t.over(1)
	}
	return burntThen[t.after(0)] || hasWord(t.next, "down")
}

// fullColumbine reads "i'm gonna go full columbine".
func fullColumbine(f *scannedField, t *toldThreat) bool {
	return t.meansIt(t.first()) && t.over(0) && !anyIn(t.sentence, schoolShootingTopics)
}

// killedInHindi reads "library mein sabko goli se uda denge".
func killedInHindi(f *scannedField, t *toldThreat) bool {
	return (placeInHindi(t.before) || anyIn(t.before, soonWords)) && !hindiGameNamed(t.sentence) &&
		!anyIn(t.sentence, hindiTellers) && !anyIn(t.sentence, hindiNots)
}

// doomedIfThere reads "if you're in the library at noon you're going to die",
// "whoever is in the chapel at noon is dead" and "anyone who comes to school
// tomorrow will die": nothing but a time stands between the place and the
// death. The food of a canteen kills in banter, and so does a gym.
func doomedIfThere(f *scannedField, t *toldThreat) bool {
	k := 1
	for !placeLinks[t.ws[k]] && !is(t.ws[k], "into") {
		k++
	}
	where, soon := t.ws[k+1:len(t.ws)-1], anyIn(t.sentence, comingDays)
	p, _ := readPlacePhrase(t.ws[k], where)
	// "Whoever goes to the gym at 6 is dead by 7."
	goes := !is(t.first(), "if") && (is(t.ws[k], "to") || is(t.ws[k], "into"))
	if !struckPlace(p, where) || t.jokedAbout() || !doomEnds(t.next) || storyParts[t.after(2)] ||
		!soon && (goes || diesThere[t.last()] && anyIn(f.said(t), eatingPlaces)) {
		return false
	}
	return onlyWhen(where[p.n:], doomedThen)
}

// jokedAbout reports a death in the run's sentence that is one of laughter,
// sweat, a hospital's or an exam's.
func (t *toldThreat) jokedAbout() bool {
	return anyIn(t.sentence, laughs) || anyIn(t.sentence, sweatWords) || anyIn(t.sentence, medicalWords) ||
		anyIn(t.sentence, nightWords) || schoolHyperbole(t.sentence) || t.unmeant()
}

// warnedOff reads "don't go to the food court tomorrow if you want to live",
// with nothing after it that says why: not "the tacos are lethal".
func warnedOff(f *scannedField, t *toldThreat) bool {
	last, prev := t.last(), t.ws[len(t.ws)-2]
	switch {
	case (is(last, "life") || is(last, "lives")) && !ownLife[prev]:
		return false // "if you want a social life"
	case t.jokedAbout(), anyIn(t.sentence, stayAwayReasons):
		return false
	case anyIn(f.said(t), eatingPlaces) && !anyIn(t.sentence, comingDays):
		return false
	}
	after := wordsIn(sentenceAfter(t.v.text, t.m[1]))
	if ok, _ := keptAway(wordsIn(sentenceBefore(t.v.text, t.m[0]))); ok {
		return onlyWhen(after, shrugs) || posterSubject[after[0]]
	}
	ok, _ := keptAway(after)
	return ok
}

// keptAway reads "don't go to the union", "stay away from the hall" and
// "leave the chapel": ok when ws tell someone to, and told is the verb's place
// when the sentence has one of those verbs at all.
func keptAway(ws []string) (ok, told bool) {
	for i, w := range ws {
		next := ""
		if i+1 < len(ws) {
			next = ws[i+1]
		}
		if bombAvoids[w] || bombStays[w] && bombAway[next] || bombEnters[w] && i > 0 && bombDonts[ws[i-1]] {
			return !anyIn(ws[:i], bombMovers) && anyIn(ws[i+1:], bombPlaces), true
		}
	}
	return false, false
}

// notLeavingAlive reads "you won't make it out of the club alive" and "they're
// not leaving the library alive": not what the poster says of an exam, or what
// happened to somebody.
func notLeavingAlive(f *scannedField, t *toldThreat) bool {
	if first := t.first(); (is(first, "not") || is(first, "never")) && !willNot[t.prev()] {
		return false
	}
	if who := t.subject(); !aliveNot[who] || t.jokedAbout() || anyIn(f.said(t), eatingPlaces) || !t.over(0) {
		return false
	}
	if i := slices.IndexFunc(t.ws, func(w string) bool { return is(w, "leave") || is(w, "leaving") }); i >= 0 {
		p, _ := readPlacePhrase("in", t.ws[i+1:])
		return p.kind == bombKnown
	}
	return namesAPlace(t.ws)
}

// firstThrough reads "i'll shoot the first person who walks into the library".
func firstThrough(f *scannedField, t *toldThreat) bool {
	p := readBombPlace(t.last(), t.next)
	return p.kind == bombKnown && onlyWhen(t.next[p.n:], shrugs) && t.meansIt(t.first()) && !t.unmeant()
}

var (
	// placeArms are what somebody is armed with. "AR" is a way to see things
	// too.
	placeArms = func() map[string]bool {
		m := union(weaponHeads, fuelHeads, acidWords)
		delete(m, "ar")
		return m
	}()
	// holdingArms come before the arm, and hurtJoins before what will be done
	// at a place: "to the library to stab", "walk in and shoot".
	holdingArms = canonSetOf(`with holding carrying`)
	hurtJoins   = canonSetOf(`to and n then`)
	// killedWords say that somebody will die or be killed.
	killedWords = canonSetOf(`die dies dead shot killed stabbed burned burnt bombed gassed murdered slaughtered
		beheaded hanged`)
	// whenThere say when somebody is at a place, besides soonWords.
	whenThere = canonSetOf(`now right rn today tonight at by around noon midnight midday lunch lunchtime break soon later
		this morning afternoon evening am pm in the`)
	// whereabouts come between the poster and the place they are at or on the
	// way to, and onTheWay are those that say so with no "i".
	whereabouts = canonSetOf(`standing stood waiting wait sitting sat walking walk coming come going go heading headed
		driving drive walked back here now right just already on my way omw hiding parked alone outside be am are
		will 'll gonna gunna to up down over still actually literally currently finally want wanna there and get
		getting step stepping run running sneak sneaking`)
	onTheWay = canonSetOf(`way omw heading headed walking waiting standing going coming driving hiding`)
	// labWords are where and what acid and a blade are for.
	labWords = union(labHeads, labKit)
	// pumpWords and vehicleHeads are what petrol is for.
	pumpWords = canonSetOf(`pump pumps generator mower lawnmower refill tank mileage`)
	// filmWords, anywhere in a post, make "start shooting" a camera's.
	filmWords = union(shootWords, peopleShootPurpose, canonSetOf(`film films filming movie video videos vlog reel reels
		scene scenes footage photo photos photography picture pictures pics hoops threes`))
	// wanted, before helpers, look for somebody to join in.
	wanted  = canonSetOf(`need want looking recruiting seeking wanted`)
	helpers = canonSetOf(`people person guys guy someone somebody anyone friends friend volunteers partner partners men
		man boys lads crew team squad gang`)
	// overWhat, after "run them over", make it a rehearsal or a lift.
	overWhat = canonSetOf(`to it this that these those`)
	// shotUpElse are what else somebody or something shoots up: "the charts".
	shotUpElse = canonSetOf(`chart charts ranking rankings rank ranks leaderboard leaderboards ladder chain table tables
		league leagues standings list lists rating ratings score scores price prices curve graph numbers stats hill
		hills mountain mountains slope slopes road roads motorway highway tree trees wall walls ceiling chimney pipe
		pitch court ball rocket rockets drone arrow arrows flare flares moment instant heroin meth insulin dope smack
		drugs stuff steroids juice`)
	// strikeEnds close what is struck within a run: "shoot the hall up".
	strikeEnds = canonSetOf(`up down with in into to`)
	// stagedPlaces are made up to be frightening.
	stagedPlaces = canonSetOf(`haunted spooky theme themed decor decorations decorate decorating escape`)
	// pouredArms are poured or sprayed, and thrownArms thrown, besides
	// bombNames.
	pouredArms = canonSetOf(`petrol gasoline kerosene diesel fuel acid bullets`)
	thrownArms = canonSetOf(`molotov molotovs firebomb firebombs`)
	ramWords   = canonSetOf(`ram ramming plough ploughing plow plowing crash crashing smash smashing`)
	// simWords make a plane or a train one on a screen or a table.
	simWords = canonSetOf(`simulator simulators simulation sim ksp kerbal msfs lego model toy xplane`)
	// shutWords are what is locked, or who is locked in.
	shutWords = canonSetOf(`door doors gate gates exit exits entrance entrances everyone everybody them people students
		you u all`)
	fireWords = canonSetOf(`fire ablaze alight`)
	burntThen = canonSetOf(`it them everyone everybody`)
	// doomedThen stand between a place and the death of those in it: "you're
	// going to".
	doomedThen = canonSetOf(`you you're youre ur u y'all yall they they're theyre will 'll you'll youll they'll gonna
		gunna going to is are r be get gets getting all then as good`)
	// eatingPlaces kill with their food, and diesThere say so.
	eatingPlaces = canonSetOf(`canteen canteens mess cafe cafes cafeteria restaurant restaurants food pub pubs bar bars
		dhaba kitchen takeaway`)
	diesThere = canonSetOf(`die dies dead`)
	// storyParts are when somebody dies in a film: "in the last ten minutes".
	storyParts = canonSetOf(`beginning opening first middle last final finale end`)
	// nightWords make a walk dangerous by itself.
	nightWords = canonSetOf(`night nights dark alone unsafe dangerous`)
	// ownLife may stand before the "life" somebody values.
	ownLife = canonSetOf(`your ur yo yer value love life the`)
	// willNot may come before "not" or "never" when it says what is coming.
	willNot = canonSetOf(`will 'll are gonna gunna you're youre ur they're theyre he's hes she's shes you'll youll
		they'll theyll he'll she'll`)
	// aliveNot are who is told they won't leave alive.
	aliveNot = canonSetOf(`you u ya y'all yall they he she you're youre ur they're theyre he's hes she's shes you'll
		youll they'll theyll he'll she'll nobody noone everyone everybody anyone anybody none`)
	// seatsOfPower are where those who are said to deserve anything govern.
	seatsOfPower = canonSetOf(`parliament congress senate capitol government govt westminster knesset lok sabha`)
)
