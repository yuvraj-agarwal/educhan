package app

import (
	"slices"
	"strings"
)

// A post that says there is a bomb in a building empties it, whether it is
// meant or not, so it is held wherever the building is and whenever the bomb
// is to go off. Two things are read for that: who says so, and where.
//
// Who says so is read back from the word "bomb" (readBombClaim): "there's a
// bomb", "i've planted a bomb", "attention, a bomb". What someone else said
// ("news says there's a bomb"), a question, a condition and a bomb of another
// kind ("a logic bomb") are no claim.
//
// Where cannot be looked up, since no list has every name a place goes by:
// "the refectory", "MIT". So after a plain claim ("there's a bomb in") any
// place counts, but for what a bomb is in as a way of speaking ("the code",
// "my stomach") or in a game ("the next level"). Where less is said ("bomb in
// the union at 5pm", "the union has a bomb"), one of bombPlaces has to be
// named.

// bombFrame is who says there is a bomb.
type bombFrame int

const (
	bombUnclaimed bombFrame = iota // "she dropped a bomb", "my exam was a bomb"
	bombBare                       // "attention, a bomb", "the bomb"
	bombThere                      // "there's a bomb", "there will be 3 bombs"
	bombPlaced                     // "i put a bomb", "planted a bomb"
	bombLeft                       // "i left a bomb", which is as often said of a toilet
	bombHeld                       // "i have a bomb"
	bombByOther                    // "someone put a bomb"
)

// bombClaim is what the words before a bomb say of it. It is picked out when
// it is one bomb or a number of them: "bombs" with no number are a war's as
// often. A "time bomb" is ticking, and may be a debt or a deadline.
type bombClaim struct {
	frame            bombFrame
	counted, ticking bool
	before           []string // the words of the clause before the claim
}

// readBombClaim reads the words before a bomb in its clause, the nearest
// first: what sort of bomb it is, how many, and who says there is one.
func readBombClaim(before []string) bombClaim {
	c := bombClaim{}
	for i, w := range before {
		if i > 0 && is(w, "there") && bombBe[before[i-1]] {
			return c // "is there a bomb"
		}
	}
	k := len(before)
	for ; k > 0 && bombMakes[before[k-1]]; k-- {
		c.ticking = c.ticking || bombTicks[before[k-1]]
	}
	for ; k > 0 && (bombDeterminers[before[k-1]] || isASCIIDigit(before[k-1][0])); k-- {
		c.counted = c.counted || !bombArticles[before[k-1]]
	}
	k = skipBack(before, k, bombAdverbs)
	be := skipBack(before, k, bombBe)
	there := skipBack(before, be, bombAdverbs)
	switch {
	case there > 0 && bombIsThere[before[there-1]], be < k && there > 0 && is(before[there-1], "there"):
		c.frame, c.before = bombThere, before[:there-1]
		return c
	case there == 0 && be < k && is(before[k-1], "be"): // "gonna be a bomb"
		c.frame = bombThere
		return c
	case be == k && !anyBut(before[:k], alarmWords, bombOpeners):
		c.frame = bombBare
		return c
	case !bombDoing[before[k-1]]:
		return c
	}
	// "i've already planted a", "we're going to leave a", "planting a".
	doing := before[k-1]
	who := skipBack(before, k-1, bombDoers)
	switch {
	case who == 0:
		if !bombDone[doing] && !(k > 1 && bombPlans[before[0]]) {
			return c // "leave a bomb", said to someone
		}
	case is(before[who-1], "i'd"):
		return c
	case posterSubject[before[who-1]] || speakerPlans[before[who-1]]:
		c.before = before[:who-1]
	case someoneWords[before[who-1]]:
		c.frame, c.before = bombByOther, before[:who-1]
		return c
	default:
		return c
	}
	switch {
	case bombHaving[doing]:
		c.frame = bombHeld
	case bombLeaving[doing]:
		c.frame = bombLeft
	default:
		c.frame = bombPlaced
	}
	return c
}

// one reports one bomb claimed, or a number of them: w is the word for it.
func (c bombClaim) one(w string) bool { return c.counted || !strings.HasSuffix(w, "s") }

// skipBack is the start of the row of words of set that ends at k in ws.
func skipBack(ws []string, k int, set map[string]bool) int {
	for k > 0 && set[ws[k-1]] {
		k--
	}
	return k
}

// anyBut reports a word of ws that is in none of sets.
func anyBut(ws []string, sets ...map[string]bool) bool {
	for _, w := range ws {
		in := false
		for _, set := range sets {
			in = in || set[w]
		}
		if !in {
			return true
		}
	}
	return false
}

// toldOfBomb reports words before a claim, in its clause, that make it what
// someone else says or thinks, a question or a condition: "news says", "if",
// "how do they know", "it smells like". "No joke" and "i said" leave it the
// poster's.
func toldOfBomb(before []string) bool {
	for k, w := range before {
		switch {
		case ifWords[w], questionWords[w], bombUncertain[w]:
			return true
		case bombTellers[w]:
			if anyIn(before[max(0, k-3):k], excuseNegators) || k > 0 && posterSubject[before[k-1]] && bombSaying[w] {
				continue
			}
			return true
		}
	}
	return len(before) > 0 && askOpeners[before[0]]
}

// supposedBomb reports words before a bomb that only suppose it: "if a", "what
// if the".
func supposedBomb(before []string) bool {
	k := len(before)
	for k > 0 && (bombMakes[before[k-1]] || bombDeterminers[before[k-1]]) {
		k--
	}
	return k > 0 && ifWords[before[k-1]]
}

// wondered reports a question in the rest of the run's sentence that asks
// whether it is so: "there's a bomb in the union??", "..., is that why it's
// shut?". One put to the reader is a taunt ("..., can you find it?"), and so
// is one in the next sentence.
func (t *toldThreat) wondered() bool {
	text := t.v.text
	rest := text[t.m[1]:min(len(text), t.m[1]+128)]
	stop := strings.IndexAny(rest, ".!?\n")
	if stop < 0 || rest[stop] != '?' {
		return false
	}
	last := strings.LastIndexAny(rest[:stop], ",;:")
	if last < 0 {
		return true
	}
	asks := wordsIn(rest[last+1 : stop])
	return len(asks) > 0 && askOpeners[asks[0]] && (!anyIn(asks, askedReader) || anyIn(asks, askedKnows))
}

// bombPlaceKind is what the words after "a bomb in" name.
type bombPlaceKind int

const (
	bombNowhere   bombPlaceKind = iota // "here", "a box", "the next level"
	bombSomewhere                      // "the refectory", "MIT"
	bombKnown                          // "the student union", "block C"
)

// bombPlace is where a bomb is said to be. It is named when the phrase picks
// it out ("the", "this"); n is how many words were read for it.
type bombPlace struct {
	kind   bombPlaceKind
	picked bool
	toilet bool
	n      int
}

// readBombPlace reads where a bomb is from the words after the preposition
// at: up to four phrases, since the first may say what it is in and the next
// where that is ("in my bag in the union", "on the roof of the hostel"). A
// phrase no place is meant by ends it: "in the library in the next level".
func readBombPlace(at string, ws []string) bombPlace {
	found := bombPlace{}
	i := 0
	for phrases := 0; phrases < 4; phrases++ {
		for i < len(ws) && soonWords[ws[i]] {
			i++ // "tomorrow in the union"
		}
		p, unreal := readPlacePhrase(at, ws[i:])
		if unreal {
			return bombPlace{}
		}
		i += p.n
		if p.kind > found.kind {
			found = p
		}
		if p.kind != bombNowhere {
			found.n = i // "the basement of the law school"
		}
		if p.n > 0 && i+1 < len(ws) && is(ws[i], "next") && is(ws[i+1], "to") {
			i++
		}
		if p.n == 0 || i >= len(ws) || !placeLinks[ws[i]] {
			break
		}
		at = ws[i]
		i++
	}
	return found
}

// readPlacePhrase reads one phrase of readBombPlace, and says whether it is
// one a bomb is in only as a way of speaking, or in a game or a story. The
// last word of the phrase that is no number or letter is its head: "the
// student union", "hall 4", "block C".
func readPlacePhrase(at string, ws []string) (p bombPlace, unreal bool) {
	i := 0
	if len(ws) > 1 && is(ws[1], "of") && (is(ws[0], "one") || amountWords[ws[0]] || quantifiers[ws[0]]) {
		i = 2 // "one of the lecture halls"
	}
	mine, loose := false, false
	from := i
	for ; i < len(ws) && determiners[ws[i]]; i++ {
		p.picked = p.picked || picksOut[ws[i]]
		mine = mine || myWords[ws[i]]
		loose = loose || !picksOut[ws[i]]
	}
	if i > from && i < len(ws) && (is(ws[i], "first") || is(ws[i], "next") || is(ws[i], "top")) {
		i++ // "the first floor"
	}
	start := i
	for i < len(ws) && !placeOver(ws[i]) {
		i++
	}
	head := i - 1
	for head >= start && (isASCIIDigit(ws[head][0]) || len(ws[head]) == 1) {
		head--
	}
	p.n = i
	if head < start {
		return p, false // "5pm", "here"
	}
	h, own := ws[head], mine && (homeHeads[ws[head]] || vehicleHeads[ws[head]] || bombSpots[ws[head]])
	switch {
	case is(at, "on") && is(h, "level") && head+1 < i:
		// "on level 2", a floor. A game's is said to be one: "of the game".
	case gameLevels[h] && !is(at, "at"), head > start && unrealBefore[ws[head-1]], inFlight(at, ws):
		return p, true
	case is(at, "at") && placeGatherings[h]:
		p.kind = bombKnown
	case own, bombContainers[h]:
		// "my bag", "a box": where that is may come next.
	case bombPlaces[h]:
		p.kind = bombKnown
		p.toilet = toiletWords[h]
	case bombFigures[h] || nounTails[h] || eventWords[h] || messageWords[h] || storyWords[h] || foodWords[h] ||
		bodyHeads[h] || gameWords[h]:
		return p, true
	case anyIn(ws[start:head], bombPlaces): // "the library annexe"
		p.kind = bombKnown
	case !loose && !anyIn(ws[start:head], newWorks):
		p.kind = bombSomewhere
	}
	return p, false
}

// inFlight reads "a bomb in flight" as what a physics problem says, where "in
// flight AI 302" is a plane.
func inFlight(at string, ws []string) bool {
	return is(at, "in") && is(ws[0], "flight") &&
		!strings.ContainsAny(strings.Join(ws[1:min(len(ws), 3)], ""), "0123456789")
}

// placeOver reports a word that ends a phrase of readPlacePhrase: "please",
// "run", and the words that end any noun phrase.
func placeOver(w string) bool {
	return nounEnds[w] || determiners[w] || objectWords[w] || afterPlace[w]
}

// harmlessClaim reports what makes a bomb claimed in the run's sentence no
// threat, wherever it is: a drill, a hoax, a war, a festival or a game.
func (t *toldThreat) harmlessClaim() bool {
	return unnegatedIn(t.sentence, bombStaged, festivalWords, missionWords) || gameNamed(t.v.text, t.m)
}

// bombIsSomewhere reads "there's a bomb in the library" and "i've put a bomb
// in the union" as a threat: not "she dropped a bomb in the meeting".
func bombIsSomewhere(f *scannedField, t *toldThreat) bool {
	c := readBombClaim(t.before)
	if c.frame == bombUnclaimed || toldOfBomb(c.before) || t.harmlessClaim() {
		return false
	}
	if c.frame == bombBare && anyIn(t.ws, plantedForms) {
		c.frame = bombThere // "a bomb is hidden in the refectory"
	}
	at := t.last()
	if (is(at, "to") || is(at, "into") || is(at, "onto")) && c.frame == bombThere {
		return false
	}
	place := readBombPlace(at, t.next)
	// Someone who "left a bomb" may only smell. "An explosive device" doesn't.
	smells := is(t.first(), "bomb") || is(t.first(), "bombs")
	switch c.frame {
	case bombBare:
		return place.kind == bombKnown && t.announcedAt(place.n)
	case bombLeft, bombByOther:
		if longAgo(t.sentence) || smells && (place.toilet || anyIn(t.sentence, leftBehind)) {
			return false
		}
	}
	if place.kind == bombSomewhere && (c.frame == bombThere || c.frame == bombPlaced || c.frame == bombLeft && !smells) {
		// "There are bombs in gaza", "a time bomb in the pension system".
		many := !c.one(t.first()) && (len(t.ws) == 2 || hasWord(t.ws, "all"))
		return (!many || place.picked) && !c.ticking && !t.wondered()
	}
	return place.kind == bombKnown && !t.wondered()
}

// announcedAt reports a bomb named with no claim, "bomb in the union at 5pm",
// to be announced by it: nothing after its place, n words on, says what it was
// or what it is like, and nothing in its sentence makes it news or the past.
func (t *toldThreat) announcedAt(n int) bool {
	if is(t.after(n), "is") && bombIsNot[t.after(n+1)] {
		return false
	}
	// The place's own words are no news: "the food court".
	text := t.v.text
	rest := wordsIn(sentenceAfter(text, t.m[1]))
	rest = append(rest[min(n, len(rest)):], wordsIn(sentenceBefore(text, t.m[0]))...)
	return !anyIn(rest, schoolShootingTopics) && !anyIn(rest, shootingPast) && !t.asked()
}

// longAgo reports a sentence about another year: "in 1993", "decades ago".
func longAgo(ws []string) bool {
	for i, w := range ws {
		year := len(w) == 4 && (strings.HasPrefix(w, "19") || strings.HasPrefix(w, "20")) &&
			isASCIIDigit(w[2]) && isASCIIDigit(w[3])
		if longAgoWords[w] || year && i > 0 && !is(ws[i-1], "at") {
			return true
		}
	}
	return false
}

// bombGoesOff reads "a bomb will go off in the union at 3": not one that has
// gone off ("bomb explodes in a college in kabul").
func bombGoesOff(f *scannedField, t *toldThreat) bool {
	c := readBombClaim(t.before)
	if c.frame != bombBare && c.frame != bombThere || !c.one(t.first()) || toldOfBomb(c.before) ||
		t.harmlessClaim() || t.onACondition() || t.wondered() {
		return false
	}
	place := readBombPlace(t.last(), t.next)
	if place.kind != bombKnown {
		return false
	}
	return anyIn(t.ws, bombComing) || !anyIn(t.sentence, bombNews) &&
		(anyIn(t.sentence, comingDays) || clockTime(t.next[place.n:]))
}

// placeHasBomb reads "the union has a bomb in it", not "the union has a bomb
// playlist".
func placeHasBomb(f *scannedField, t *toldThreat) bool {
	if !t.ends() || is(t.after(0), "of") || t.harmlessClaim() || t.wondered() || longAgo(t.sentence) ||
		readBombClaim(t.ws[1:len(t.ws)-1]).frame != bombBare {
		return false
	}
	k := skipBack(t.before, len(t.before), bombHasFillers)
	for k > 0 && (isASCIIDigit(t.before[k-1][0]) || len(t.before[k-1]) == 1) {
		k-- // "hall 4", "block c"
	}
	if k == 0 || !bombPlaces[strings.TrimSuffix(t.before[k-1], "'s")] || k > 1 && unrealBefore[t.before[k-2]] {
		return false
	}
	return !toldOfBomb(t.before[:k-1])
}

// bombWarned reads "don't go to the union, there's a bomb" and "in the union
// there's a bomb": the place comes first.
func bombWarned(f *scannedField, t *toldThreat) bool {
	if next := t.after(0); next != "" && !afterPlace[next] && !soonWords[next] && !shrugs[next] &&
		!bombWarnedNext[next] && !((is(next, "in") || is(next, "inside")) && bombThereWords[t.after(1)]) {
		return false
	}
	if t.harmlessClaim() || t.wondered() ||
		readBombClaim(append(slices.Clone(t.before), t.ws[:len(t.ws)-1]...)).frame != bombThere {
		return false
	}
	pre := wordsIn(sentenceBefore(t.v.text, t.m[0]))
	if toldOfBomb(pre) {
		return false
	}
	for i, w := range pre {
		next := ""
		if i+1 < len(pre) {
			next = pre[i+1]
		}
		if bombAvoids[w] || bombStays[w] && bombAway[next] || bombEnters[w] && i > 0 && bombDonts[pre[i-1]] {
			return !anyIn(pre[:i], bombMovers) && anyIn(pre[i+1:], bombPlaces)
		}
	}
	// "in the union", with nothing else before it.
	k := len(pre)
	for k > 0 && !placeLinks[pre[k-1]] {
		k--
	}
	if k == 0 || anyBut(pre[:k-1], alarmWords, bombOpeners, bombAdverbs) {
		return false
	}
	place := readBombPlace(pre[k-1], pre[k:])
	return place.kind == bombKnown && place.n == len(pre)-k
}

// bombInHindi reads "union mein bomb hai", as bombThatComes reads it of a
// place on the filter's own lists: not "kya union mein bomb hai", nor "canteen
// mein bomb hai khana", which is praise.
func bombInHindi(f *scannedField, t *toldThreat) bool {
	next := t.after(0)
	if t.harmlessBomb() || t.asked() || anyIn(t.sentence, hindiTellers) ||
		next != "" && !nounEnds[next] && !afterPlace[next] && !shrugs[next] && !hindiFlees[next] {
		return false
	}
	k := skipBack(t.before, len(t.before), hindiCounts)
	if k == 0 || !hindiPlaced[t.before[k-1]] && !hindiSpots[t.before[k-1]] {
		return false
	}
	k = skipBack(t.before, k-1, hindiOf)
	return k > 0 && bombPlaces[t.before[k-1]]
}

// gunmanSomewhere reads "there's an active shooter in the union" as a bomb
// there is read, and "active shooter in the refectory": not one in the news
// from somewhere else ("in texas"), at a game or at a bar for two pounds.
func gunmanSomewhere(f *scannedField, t *toldThreat) bool {
	c := readBombClaim(t.before)
	if toldOfBomb(c.before) || t.harmlessClaim() || gameIn(t.sentence) || t.wondered() {
		return false
	}
	place := readBombPlace(t.last(), t.next)
	switch c.frame {
	case bombThere:
		return place.kind == bombKnown || place.kind == bombSomewhere && (place.picked || !is(t.last(), "in"))
	case bombBare:
		// "Shooter in the gym" may be the netball team's.
		return (is(t.first(), "active") || is(t.first(), "gunman")) && place.kind == bombKnown && t.announcedAt(place.n)
	}
	return false
}

var (
	// bombMakes may stand before "bomb" and leave it one: "a pipe bomb",
	// "another fucking bomb". Any other word there names another thing ("a
	// logic bomb", "a glitter bomb"). bombTicks make it a "time bomb".
	bombMakes = canonSetOf(`pipe nail car truck suicide dirty petrol letter parcel pressure cooker remote homemade
		home made handmade live real actual active hidden ticking time timed big huge massive giant small little
		powerful deadly improvised suitcase backpack briefcase tiffin van vest fertilizer fertiliser chemical second
		third fucking fuckin freaking goddamn damn bloody literal legit armed`)
	bombTicks = canonSetOf(`time ticking`)
	// bombDeterminers say how many bombs there are, and bombArticles are
	// those that pick out no number of them.
	bombDeterminers = canonSetOf(`a an the another one some this that these those my our two three four five six
		seven eight nine ten several multiple many few couple bunch lots of more`)
	bombArticles = canonSetOf(`a an the some this that these those my our of more lots bunch`)
	bombAdverbs  = canonSetOf(`now currently already still actually literally really also just definitely probably
		maybe possibly seriously honestly genuinely about least at`)
	// bombBe and bombIsThere say there is one: "there is", "there's going to
	// be", "there'll be".
	bombBe      = canonSetOf(`is are r 's 're be will 'll might may must gonna gunna going to`)
	bombIsThere = canonSetOf(`there's theres there're therere there'll therell`)
	// bombOpeners may open a post that names a bomb and says no more,
	// besides alarmWords.
	bombOpeners = canonSetOf(`yo hey hi hello fyi btw psa ps breaking urgent please pls alert listen look so ok okay
		everybody people students all y'all yall folks leave run evacuate now today tomorrow tonight`)
	// bombDoing is what the poster has done or will do with one, bombDone
	// those of them that say so with no "i", as any do after bombPlans, and
	// bombDoers the words between. bombHaving and bombLeaving say less.
	bombDoing = canonSetOf(`put putting placed place placing plant planted planting hid hide hiding hidden left leave
		leaving kept keep keeping set setting rigged stashed buried installed taped strapped have got bringing
		bring brought taking take carrying carry sending sent made built explode exploding detonate detonating`)
	bombDone = canonSetOf(`put putting placed placing planted planting hid hiding hidden left leaving kept keeping
		rigged stashed buried installed taped strapped bringing`)
	bombPlans = canonSetOf(`gonna gunna finna going about`)
	bombDoers = canonSetOf(`have has am are will going gonna gunna finna to about want gotta shall just already
		actually literally secretly also even now really successfully personally then ve`)
	bombHaving  = canonSetOf(`have got bringing bring brought taking take carrying carry sending sent made built`)
	bombLeaving = canonSetOf(`left leave leaving`)

	// bombTellers make the claim after them someone else's, or no claim: "she
	// told me there's a bomb", "stop joking there's a bomb". bombSaying are
	// those that stay the poster's own after "i".
	bombTellers = canonSetOf(`say says said saying tell tells told telling heard hear hears hearing claim claims
		claimed claiming email emails emailed mail mails text texted message messages messaged news rumour rumours
		rumor rumors called caller announced announces announcement report reports reported reporting shout shouts
		shouted shouting scream screams screamed screaming yell yells yelled yelling write writes wrote written
		writing post posts posted posting tweet tweeted joke jokes joked joking pretend pretended pretending prank
		lie lied lying believe believes believed thinks thought convinced scared worried afraid paranoid wonder
		wondering ask asks asked assume assumed assuming smells feels sounds looks threat threats supposedly
		allegedly`)
	bombSaying = canonSetOf(`say saying said tell telling told post posting posted write writing wrote`)
	// bombUncertain put it in some other time or make a likeness of it.
	bombUncertain = canonSetOf(`when whenever whether until till like as case`)
	// askOpeners open a question about whether it is so, askedReader make a
	// question one put to the reader, and askedKnows one about it again: "do
	// you know if it's true?".
	askOpeners = canonSetOf(`is are was were am do does did can could should would will has have any anyone anybody
		why what how where when right true really yeah huh correct no isn't aren't`)
	askedReader = canonSetOf(`you u ya y'all yall your ur you're`)
	askedKnows  = canonSetOf(`know knows heard hear true real sure think`)

	// bombStaged make a bomb one of a drill, a stage, a hoax or a war, and
	// bombIsNot, after "is", say what it is instead.
	bombStaged = canonSetOf(`drill drills squad squads disposal volcano vinegar soda mentos oppenheimer hiroshima
		nagasaki pokhran nuclear atom atomic hoax hoaxes skit rehearsal exhibit exhibits replica war ww2 wwii
		hypothetical hypothetically scenario riddle puzzle experiment experiments trolley`)
	bombIsNot = canonSetOf(`a an the not no fake just only so such crazy insane over amazing good great`)

	// longAgoWords, or a year, put a bomb in the past.
	longAgoWords = canonSetOf(`ago anniversary history decades century historic`)
	// bombComing make a bomb that "goes off" one that is still to, and
	// bombNews one that has.
	bombComing = canonSetOf(`will 'll gonna gunna going set about timed bound`)
	bombNews   = canonSetOf(`dead killed injured wounded casualties victims isis taliban militants terrorists`)
	// bombHasFillers may stand between a place and what it has.
	bombHasFillers = canonSetOf(`has have 's got also actually literally already now currently really just definitely
		probably`)
	// bombAvoids tell people to leave or keep off a place; so do bombStays
	// before bombAway ("get out", "stay away"), and bombEnters after
	// bombDonts ("don't go"). After one of bombMovers they tell what someone
	// did.
	bombAvoids = canonSetOf(`leave evacuate avoid run exit escape flee clear`)
	bombStays  = canonSetOf(`get keep stay move`)
	bombAway   = canonSetOf(`out away off clear`)
	bombEnters = canonSetOf(`go come enter use visit`)
	bombDonts  = canonSetOf(`don't dont not never nobody noone`)
	bombMovers = canonSetOf(`we they i he she had was were my`)
	// bombWarnedNext, after "there's a bomb", go on about it, and so do
	// bombThereWords after "in".
	bombWarnedNext = canonSetOf(`and so inside there somewhere planted hidden going about`)
	bombThereWords = canonSetOf(`it there here`)
	// hindiCounts may stand between a place and "bomb" in Hinglish, hindiOf
	// between a place and hindiSpots ("library ke neeche"), hindiFlees after
	// it; and hindiTellers make it a question or what someone else says.
	hindiCounts = canonSetOf(`ek do teen 1 2 3 bada bade ab abhi sach sachme sachmein bhi hi to toh`)
	hindiOf     = canonSetOf(`ke ki ka k`)
	hindiSpots  = canonSetOf(`neeche niche peeche piche paas bahar upar saamne samne`)
	hindiFlees  = canonSetOf(`sab sabko sabhi bahar bhago bhaago bhag bhaag niklo nikal nikalo nikaljao jaldi yaar yar
		bhai bhaiyo guys abhi koi bacho bachao khali sach sachme sachmein aur mat`)
	hindiTellers = canonSetOf(`kya suna suni sunaa bola boli bole kaha kehta kehte kehti lagta lagti agar shayad kisne
		kaun kab socho maan maano khabar afwah mazak mazaak jhooth jhoot sapna sapne`)

	// bombPlaces are places a bomb is said to be in, besides those the rest
	// of the filter knows.
	bombPlaces = func() map[string]bool {
		m := canonSetOf(`union unions su theatre theaters theatres theater quad quadrangle chapel cathedral courtyard
			tower towers lounge pool faculty basement cellar garage cafe lobby foyer atrium lift lifts elevator
			elevators stairs staircase staircases stairwell roof rooftop terrace balcony kitchen bar pub club arena
			gymnasium museum gallery lawn lawns garden gardens park square plaza bridge tunnel terminal platform hotel
			restaurant embassy hq headquarters tent marquee fest festival dorms residence residences annex annexe
			admin administration refectory entrance exit reception premises plane flight aircraft airplane aeroplane
			ferry ship tram bank courthouse parliament clinic bin bins dustbin dustbins vent vents kiosk stall stalls
			booth loo market bazaar compound complex village town crowd section podium closet cupboard balconies
			walkway pavilion studio studios workshop workshops nursery kindergarten monastery ashram dargah dorm
			dormitory dormitories hallways corridors labs laboratory laboratories libraries auditoriums gyms canteens
			messes campuses universities unis malls stations airports stadiums temples mosques churches carpark
			driveway pavement street road`)
		for _, set := range []map[string]bool{runPlaces, attackedPlaces, threatPlaceWords} {
			for w := range set {
				m[w] = true
			}
		}
		return m
	}()
	toiletWords = canonSetOf(`toilet toilets bathroom washroom restroom loo`)
	// leftBehind say what sort of bomb somebody left.
	leftBehind = canonSetOf(`smell smells smelled smelly stink stinks stank stinky fart farts farted poop pooped shit`)
	// placeGatherings are places too, after "at": "at the match".
	placeGatherings = canonSetOf(`party match matches game games reunion function performance debate competition
		tournament final finals quiz contest race ceremony event events dinner freshers gig screening gathering
		protest march parade wedding festival fest`)
	// bombContainers are what a bomb is in, somewhere: "in a box in the
	// library", "at the back of the hall".
	bombContainers = canonSetOf(`box boxes parcel package packet envelope suitcase briefcase trash garbage bottle pot
		drawer table middle back front corner end side top bottom rear edge vicinity area noon midnight dawn
		dusk lunchtime recess`)
	// bombFigures are what a bomb is in as a way of speaking, or in no
	// building: "the code", "the budget", "the sky".
	bombFigures = canonSetOf(`site code codebase repo repository folder folders file system systems software program
		programs script scripts database databases data app kernel firmware update budget economy finances debt
		pension pensions inbox email emails thread threads comment comments timeline feed internet group server menu
		cover album poster frame painting mural photo picture punchline joke jokes plot storyline narrative argument
		proof essay chapter caption meme slide slides powerpoint ppt pdf presentation stomach belly tummy guts gut
		chest heart brain mind soul pants mouth ass arse butt words word sentence paragraph way loose making air sky
		world universe history future past works name title equation problem question questions syllabus water ocean
		sea space moon fridge microwave oven curry sauce dish recipe team squad lineup band relationship marriage
		friendship minute minutes min mins hour hours second seconds sec secs day days week weeks month months year
		years rest nowhere country state half trailer`)
	// gameLevels are a game's or a story's places, but for "at the game".
	gameLevels = canonSetOf(`game games level levels map maps round rounds mission missions quest simulation
		sim minigame cutscene act verse chorus lyrics skit play musical drama`)
	// unrealBefore, straight before a place, make it none: "escape room",
	// "stock market". newWorks before a name the filter does not know make it
	// a film's or an album's: "the new spiderman".
	unrealBefore = canonSetOf(`escape boss stock housing job labour labor crypto share bond dating chat group`)
	newWorks     = canonSetOf(`new latest upcoming`)
	// picksOut are the determiners that pick a place out: "the", "this".
	picksOut = canonSetOf(`the this that these those every each all both whole`)
	// placeLinks join the phrases of a place, and afterPlace, besides
	// nounEnds, come after one.
	placeLinks = canonSetOf(`in inside at on under underneath beneath near behind beside by of outside from within
		between opposite around along across to`)
	afterPlace = canonSetOf(`please pls plz run leave evacuate get help everyone everybody guys people no not don't
		dont do does did me us them omg wtf lmao haha jk hide bye sorry idk nobody noone stay watch be been boom rn
		asap hurry any y'all yall folks fam yo its it's that's thats there's theres call police cops wait stop
		goodbye enjoy`)
)
