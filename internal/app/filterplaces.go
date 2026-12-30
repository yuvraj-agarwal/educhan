package app

// The threat rules' patterns spell out the places they know (threatPlaces), and
// each place added there is added to every one of them. So a place they don't
// list is read for them as the nearest one they do: "the student union" as "the
// student hall", "the chapel" as "the church". Whatever they hold, or let
// through, about a hall they then do about a union.
//
// Only a place a post means as one is read so (saidAsPlace): "in the union",
// "blow up the union", "the union is getting", "union mein". "The union's
// budget" and "the union rep" stay as written, as does where something else
// happened ("he left me at the club") or what a place of its sort is made for
// ("shooting at the chapel" is a wedding's). Every other rule reads the whole
// post as written.

// gathering is a place where people gather that threatPlaces doesn't list.
type gathering struct {
	// as is the place of threatPlaces it is read as.
	as string
	// picked is set for a word that names a place only when it is picked out
	// ("the bank", "these clubs"): not "in building a bridge", nor "guns in
	// schools".
	picked bool
	// words is how many words name it: two for "food court".
	words int
	// otherwise is what it is read as where no place is meant, or "" for as
	// written.
	otherwise string
}

// threatReadings are fields as the threat rules read them.
func threatReadings(fields []*scannedField) []*scannedField {
	out := make([]*scannedField, len(fields))
	for i, f := range fields {
		out[i] = f.threatReading()
	}
	return out
}

// threatReading is f with each gathering it names read as a place of
// threatPlaces: f itself when it names none.
func (f *scannedField) threatReading() *scannedField {
	if f.threatField != nil {
		return f.threatField
	}
	f.threatField = f
	v, r := &f.plain, f.wordReading()
	var b *viewBuilder
	copied, sentence := 0, -1
	toys, game := false, false
	copyTo := func(to int) {
		b.buf = append(b.buf, v.text[copied:to]...)
		b.start = append(b.start, v.start[copied:to]...)
		b.end = append(b.end, v.end[copied:to]...)
	}
	for i := 0; i < len(r.ws); i++ {
		g, ok := r.gatheringAt(i)
		if !ok {
			continue
		}
		v.work += checkWork
		if r.sentence[i] != sentence {
			sentence = r.sentence[i]
			v.work += r.sentenceEnd[i] - sentence
			ws := r.ws[sentence:r.sentenceEnd[i]]
			toys, game = toysNamed(ws), gameTitleIn(ws)
		}
		as := g.as
		if toys || game && gamePlaces[r.ws[i]] || !r.saidAsPlace(i, g) {
			if as = g.otherwise; as == "" {
				continue
			}
		}
		if b == nil {
			b = newViewBuilder(len(v.text) + 16)
		}
		from, to := r.sp[i][0], r.sp[i+g.words-1][1]
		copyTo(from)
		for _, c := range as {
			b.add(c, v.start[from], v.end[to-1])
		}
		copied = to
		i += g.words - 1
	}
	if b == nil {
		return f
	}
	copyTo(len(v.text))
	g := &scannedField{field: f.field, src: f.src, nameShown: f.nameShown, subjectShown: f.subjectShown, plain: b.view()}
	g.loose = looseView(&g.plain, g.src)
	g.looseOnly = g.loose.text == canon(g.plain.text)
	g.threatField = g
	f.threatField = g
	return g
}

// gatheringAt is the gathering word i, or it and the next, names.
func (r *wordReading) gatheringAt(i int) (gathering, bool) {
	if p := gatheringPairs[r.ws[i]]; i+1 < r.clauseEnd[i] && r.ws[i+1] == p.second {
		return gathering{as: p.as, words: 2, otherwise: p.otherwise}, true
	}
	g, ok := gatheringPlaces[r.ws[i]]
	return g, ok
}

// saidAsPlace reports a gathering named at word i to be where something is or
// will happen: after a preposition of place, after what is done to it, or as
// what something will be done to.
func (r *wordReading) saidAsPlace(i int, g gathering) bool {
	from, end := r.clauseFrom(i), min(r.clauseEnd[i], i+readReach)
	j := i + g.words
	if j < end && (placeParts[r.ws[j]] || placeEvents[r.ws[j]]) {
		j++ // "the hotel lobby", "the chapel service"
	}
	after := r.ws[j:end]
	next := ""
	if len(after) > 0 {
		next = after[0]
	}
	inHindi := hindiPlaced[next] || is(next, "ko") || is(next, "ke")
	numbered := next != "" && (isASCIIDigit(next[0]) || len(next) == 1 && next != "a")
	// "The hotel booking" and "the union rep" are no places.
	if next != "" && !placeOver(next) && !placeLinks[next] && !inHindi && !numbered ||
		is(next, "of") && !placesOf[r.ws[i]] {
		return false
	}
	if i > from && (unrealBefore[r.ws[i-1]] || notPlaces[r.ws[i-1]] == r.ws[i]) {
		return false
	}
	// Back over the words that describe it: "the old student union".
	k := i
	for k > from && !placeOver(r.ws[k-1]) && !placeActs[r.ws[k-1]] {
		k--
	}
	picked := false
	for ; k > from && determiners[r.ws[k-1]]; k-- {
		picked = true
	}
	before := r.ws[from:k]
	switch {
	case bombOfAKind(before):
		return false
	case inHindi:
		// "Masjid ko", "hotel mein", "cafe ke bahar". "Union mein bomb hai"
		// is read as written by bombInHindi.
		return !(len(after) > 2 && bombNames[after[1]] && (is(after[2], "hai") || is(after[2], "h")))
	case len(before) > 0 && aimedAtPlace(before, after):
		return !(venues[r.ws[i]] && playedThere(before, r.sentenceWords(i)))
	case !picked && g.picked && !numbered:
		return false
	case undergoes[next]:
		// "The market will get slaughtered" is a bad day for shares.
		return !is(r.ws[i], "market") || anyIn(after, ruined)
	case !placedBy(before):
		return false
	}
	return !toldOfPlace(r.ws[i], before) && !filmedAt(before, r.sentenceWords(i))
}

// placedBy reports the words before a place, but for its determiners, to say
// that something is there or on the way there: "in", "outside of", "in front
// of", "leaves".
func placedBy(before []string) bool {
	if len(before) == 0 {
		return false
	}
	last := before[len(before)-1]
	return inPlace[last] || is(last, "for") && anyIn(before, bombNames) ||
		is(last, "of") && len(before) > 1 && (placeParts[before[len(before)-2]] || partsOf[before[len(before)-2]])
}

// toldOfPlace reports the words before a place to tell what has been there,
// and no arm or plan: "he left me at the club", "we met at the pub". A threat
// after it ("i'm going to kill him") names no place then. "There's a bomb in
// the union" is read as written by filterbombs.go, and there are guns in any
// museum.
func toldOfPlace(place string, before []string) bool {
	if anyIn(before, thereIs) && (anyIn(before, bombNames) && !anyIn(before, bombStrikes) ||
		is(place, "museum") && anyIn(before, weaponHeads)) {
		return true
	}
	return anyIn(before, pastWords) && !anyIn(before, weaponHeads) && !anyIn(before, fuelHeads) &&
		!anyIn(before, poisonNames) && !anyIn(before, planModals) && !anyIn(before, speakerPlans) &&
		!anyIn(before, planTo)
}

// bombOfAKind reports the words before a place to name a "bomb" that is
// something else: "a bomb playlist", "bomb biryani".
func bombOfAKind(before []string) bool {
	for i, w := range before[:max(0, len(before)-1)] {
		if next := before[i+1]; bombNames[w] && !placeOver(next) && !placeLinks[next] && !bombRests[next] {
			return true
		}
	}
	return false
}

// filmedAt reports a place to be where the poster shoots with a camera, as far
// as its sentence says: "we're shooting in the cafe tomorrow". "Start shooting
// in", "a shooting in" and one with a weapon or people hurt are not.
func filmedAt(before, sentence []string) bool {
	n := len(before)
	if n < 2 || !shootsThere[before[n-2]] || n > 2 && !filmsAfter[before[n-3]] {
		return false
	}
	return !explicitHarm(sentence)
}

// aimedAtPlace reports an act against a place between the words before it and
// those after it: "shoot up", "bomb", "burn", "set fire to". What the act is
// ("shoot the chapel up" or for a wedding), the threat rules read.
func aimedAtPlace(before, after []string) bool {
	last, prev := before[len(before)-1], ""
	if len(before) > 1 {
		prev = before[len(before)-2]
	}
	switch {
	case is(last, "up"), is(last, "down"):
		return ruinVerbs[prev]
	case is(last, "to"):
		return is(prev, "fire")
	case is(last, "bomb"), is(last, "bombing"):
		// "Bomb the union with emails"
		return !(len(after) > 0 && is(after[0], "with") && bombedFlooded(after[1:]))
	}
	return placeActs[last]
}

// playedThere reports a club set on fire or burnt down by who plays or dances
// there: "we're going to set the club on fire tonight", "let's burn the pub
// down", "with my new set". With fuel, a weapon or people kept in it, it is a
// threat.
func playedThere(before, sentence []string) bool {
	if !playsFire[before[len(before)-1]] || anyIn(sentence, fuelWords) || anyIn(sentence, onFireInside) ||
		explicitHarm(sentence) {
		return false
	}
	for i, w := range sentence {
		if weWords[w] || letsWords[w] || performers[w] || is(w, "set") && i > 1 &&
			(determiners[sentence[i-1]] || determiners[sentence[i-2]]) {
			return true
		}
	}
	return false
}

// toysNamed reports the arms of a sentence to be toys: "water gun fight on the
// quad", "paintball".
func toysNamed(ws []string) bool {
	if unnegatedIn(ws, toyFights) {
		return true
	}
	for i := 0; i+1 < len(ws); i++ {
		if is(ws[i], "water") && waterArms[ws[i+1]] {
			return !anyIn(ws[max(0, i-3):i], excuseNegators)
		}
	}
	return false
}

// readAs is gatheringPlaces from the words read as each place; picked are those
// among them that need picking out.
func readAs(places map[string]string, picked string) map[string]gathering {
	m := map[string]gathering{}
	for as, words := range places {
		for w := range setOf(words) {
			m[w] = gathering{as: as, words: 1}
		}
	}
	for w := range setOf(picked) {
		g := m[w]
		g.picked = true
		m[w] = g
	}
	return m
}

var (
	// gatheringPlaces are the gatherings named in one word, and
	// gatheringPairs those named in two, by the first.
	gatheringPlaces = readAs(map[string]string{
		"hall": `union unions su theatre theatres theater theaters cinema cinemas quad quadrangle courtyard lounge
			cafe cafes restaurant restaurants dhaba pub pubs bar bars club clubs nightclub nightclubs hotel hotels motel
			museum arena refectory courthouse parliament embassy plaza square bank building buildings block faculty
			annexe annex reception foyer atrium residence residences dormitory halls`,
		"church":     `chapel cathedral basilica churches`,
		"mosque":     `masjid dargah mosques`,
		"temple":     `mandir shrine monastery ashram temples`,
		"school":     `nursery kindergarten preschool daycare creche madrasa schools`,
		"mall":       `market markets supermarket bazaar shop shops store stores malls`,
		"college":    `colleges`,
		"hostel":     `hostels dorms`,
		"canteen":    `canteens`,
		"library":    `libraries`,
		"playground": `park parks`,
		"station":    `terminal platform stations`,
		"metro":      `train tram subway`,
		"bus":        `plane flight ferry buses`,
		"hospital":   `clinic hospitals`,
	}, `unions theatres theaters cinemas cafes restaurants pubs bar bars club clubs lounge nightclubs hotels square bank building
		buildings block reception residence residences halls churches mosques temples schools market markets shop
		shops store stores malls colleges hostels dorms canteens libraries terminal platform stations train tram
		subway plane flight ferry buses hospitals park parks`)
	gatheringPairs = map[string]struct{ second, as, otherwise string }{
		// Nobody who hits the student union, or shoots its video, hurts a
		// student.
		"student": {"union", "hall", "union"}, "students": {"union", "hall", "union"},
		"food": {"court", "canteen", ""}, "night": {"club", "hall", ""}, "court": {"house", "hall", ""},
		"day": {"care", "school", ""}, "common": {"room", "hall", ""}, "dining": {"room", "canteen", ""},
		"waiting": {"room", "hall", ""}, "lecture": {"room", "hall", ""}, "seminar": {"room", "hall", ""},
		"exam": {"room", "hall", ""}, "reading": {"room", "library", ""}, "computer": {"room", "lab", ""},
		"changing": {"room", "locker", ""}, "prayer": {"room", "mosque", ""},
	}
	// notPlaces, straight before a gathering, make it none, besides
	// unrealBefore: "the west bank", "the play store".
	notPlaces = map[string]string{"west": "bank", "question": "bank", "power": "bank", "test": "bank",
		"data": "bank", "piggy": "bank", "soviet": "union", "european": "union", "african": "union",
		"credit": "union", "trade": "union", "app": "store", "play": "store", "web": "store", "code": "block",
		"writer's": "block", "writers": "block", "team": "building", "body": "building", "world": "building",
		"black": "market", "inclined": "plane", "complex": "plane", "hype": "train", "gravy": "train"}
	// placeParts may follow a place, or come before "of the", and partsOf
	// only that: "the hotel lobby", "the steps of the chapel", "out of the
	// union".
	placeParts = canonSetOf(`lobby basement entrance roof rooftop steps stairs staircase garden gardens balcony gate
		gates door doors grounds garage terrace toilets toilet bathroom bathrooms floor lift elevator corridor
		corridors cellar`)
	partsOf = canonSetOf(`out front outside inside middle centre center back side top corner`)
	// placeEvents may follow one too: what is held there.
	placeEvents = canonSetOf(`service services party parties night wedding meeting event gala ball disco opening
		reunion`)
	// placesOf may be followed by "of": "the museum of london".
	placesOf = canonSetOf(`museum faculty cathedral chapel parliament embassy residence`)
	// placeThen are verbs that say something of a place or of who is in it:
	// "everyone in the chapel dies".
	placeThen = canonSetOf(`dies die burns explodes needs need deserves deserve should must can could would did does
		keeps knows be 's`)
	// placeActs are done to a place, and ruinVerbs with "up" or "down".
	placeActs = canonSetOf(`bomb bombs bombing torch torches torching attack attacks attacking blow blowing burn burns
		burning shoot shoots shooting set setting massacre massacring`)
	ruinVerbs = canonSetOf(`shoot shoots shooting blow blows blowing burn burns burning`)
	// undergoes, after a place picked out, say what will be done to it.
	undergoes = canonSetOf(`is 's gets getting will 'll needs should must burns explodes`)
	// inPlace open a place something is in or on its way to.
	inPlace = canonSetOf(`at in inside into outside near behind to on around through across by beside opposite past
		towards leave leaves leaving enter enters entering`)
	// ruined say that a place itself is attacked.
	ruined = canonSetOf(`bombed blown burned burnt shot torched`)
	// venues are places people play and dance in, performers those who do, and
	// playsFire the verbs they do it with.
	venues     = canonSetOf(`club clubs nightclub nightclubs bar bars pub pubs arena lounge`)
	performers = canonSetOf(`band bands dj djs gig gigs act performance performing tour singer rapper crew song songs
		track dance dancing dancefloor`)
	playsFire = canonSetOf(`set setting burn burning down`)
	// bombRests may follow a bomb and leave it one.
	bombRests = canonSetOf(`blast blasts attack attacks explosion threat threats vest belt strapped taped attached planted
		hidden placed ready will goes going explodes exploded went timed`)
	// bombStrikes are what a bomb does: "there will be a bomb attack at".
	bombStrikes = canonSetOf(`blast blasts attack attacks explosion explosions`)
	// gamePlaces are shot up and robbed in games: "the bank in gta".
	gamePlaces = canonSetOf(`bank hotel motel building buildings block bar club nightclub museum courthouse embassy plaza
		market store shop train plane`)
	// thereIs open what is said to be somewhere: "there's a bomb in".
	thereIs = canonSetOf(`there there's theres`)
	// pastWords tell what has been, in no way that hurts: a shooting or a
	// stabbing told is left to the rules that read one.
	pastWords = canonSetOf(`left ghosted dumped ditched stood made told took stole spilled spilt forgot lost saw met
		was were went ate drank paid waited queued sat slept worked studied played danced sang gave asked called
		ignored embarrassed charged overcharged cancelled canceled dropped dragged invited broke ruined wore
		borrowed nicked had bumped`)
	// shootsThere are shooting, and filmsAfter what comes before it when it
	// may be a camera's: "i'm shooting", "we'll be shooting", "going to
	// shoot".
	shootsThere = canonSetOf(`shoot shoots shooting film films filming`)
	filmsAfter  = canonSetOf(`i we i'm im we're i'll we'll am are be to gonna will 'll keep love like started`)
	// toyFights are fought with toys, and waterArms are after "water".
	toyFights = canonSetOf(`nerf paintball paintballs airsoft lasertag snowball snowballs pichkari`)
	waterArms = canonSetOf(`gun guns pistol pistols balloon balloons fight fights`)
)
