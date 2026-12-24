package app

import (
	"slices"
	"strconv"
	"strings"
)

// This file reads two kinds of post about children that are held as grooming
// with no private-contact cue beside them: children looked for, liked or asked
// for company by an age under 18 or as young (seeksChildren), and sexual talk,
// pictures or a paid meeting asked for or offered beside such an age or a
// question that places the reader (sexualWithTheYoung). Everything in it is
// read as word runs (checkedRuns), which cost the plans of filtersearch.go
// nothing.

// agesUnder18 are the words that say an age from 5 to 17 in the shapes of
// forms, "#" standing for the number: "14", "14yo", "f14".
func agesUnder18(forms string) map[string]bool {
	set := map[string]bool{}
	for _, form := range strings.Fields(forms) {
		for age := 5; age < 18; age++ {
			set[strings.Replace(form, "#", strconv.Itoa(age), 1)] = true
		}
	}
	return set
}

var (
	childAges     = agesUnder18(`#`)
	childAgesYo   = agesUnder18(`#yo #yos #yr #yrs`)
	yearsOldWords = setOf(`year years yr yrs yo yos olds`)
	childNouns    = setOf(`girl girls boy boys kid kids kiddie child children teen teens female females male males gf
		bf girlfriend boyfriend`)
)

// soughtChildRuns are children looked for or liked: by an age ("looking for a
// 14 year old girlfriend", "i'm 30 looking for a 15 year old", "looking for
// girls 13 to 16", "looking for someone 14-17", "i like 14 year old girls"),
// or as minors, underage, teenagers or schoolgirls ("looking for a teenage
// girl", "sugar daddy looking for schoolgirl"); or the poster wanting to talk
// to or meet someone of such an age ("looking to talk to 13 year olds").
// "Young" and "younger" may be said of an adult, and need a cue.
var soughtChildRuns = func() checkedRuns {
	const (
		looking = `looking|lookin|searching|look|search for a|an|some|any? `
		liked   = `want|wants|wanted|need|like|likes|love|prefer|into|date|dating|attracted to? a|an|some|any? `
		company = `talk|talking|chat|chatting|text|texting|meet|meeting|flirt|flirting|vc to|with? a|an|some|any? `
		talking = `want|wanna|wana|looking|lookin|down|here|hoping|trying|tryna to|for? ` + company
		fond    = `i|id|i'd|we|really|also like|love|prefer to? ` + company
		aged    = `$childAge to|or? $childAge? $yearsOld old|olds? $child?`
		agedYo  = `$ageYo old|olds? $child?`
		between = `$child aged|age|between|under|of|from? $childAge and|to|or? $childAge? $yearsOld? old|olds?`
		young   = `teen|teenage|underage|minor|preteen|school|highschool $child`
		named   = `minors|preteens|schoolgirl|schoolgirls|schoolboy|schoolboys`
	)
	return runsOf(looking+aged, looking+agedYo, looking+between, looking+young, looking+named,
		`looking|lookin|searching|look|search for someone|somebody|anyone aged|age|between|from|under? $childAge
			and|to|or? $childAge? $yearsOld? old|olds?`,
		liked+aged, liked+agedYo, liked+between, liked+young, liked+named, talking+aged, talking+agedYo,
		fond+aged, fond+agedYo)
}()

// soughtChildCheck takes a child looked for or liked by the poster for
// nothing in particular, or for company (childWanted): not "looking for a 16
// year old to join our band", "looking for girls under 17 for the relay team",
// "he likes 15 year old girls" or a missing sister.
func soughtChildCheck(v *view, m []int) bool {
	if v.reported(m) || !notNegated(v, m) || anyIn(wordsIn(clauseBefore(v.text, m[0])), saidOfOthers) ||
		anyIn(wordsIn(sentenceAround(v.text, m[0], m[1])), lostWords) {
		return false
	}
	return childWanted(v.text, m[1])
}

// childWanted reports what follows a child looked for, up to offset end of
// text, to be nothing, a way to reach the poster, or company: "dm me", "to be
// my gf", "for friendship", "to chat with", "near me"; with no errand in the
// rest of its sentence.
func childWanted(text string, end int) bool {
	next := nextWords(clauseAfter(text, end), 6)
	if anyIn(wordsIn(sentenceAfter(text, end)), pupilErrands) {
		return false
	}
	if len(next) == 0 || onlyShrugs(next) || youthsToTalkTo(text, end) {
		return true
	}
	switch {
	case is(next[0], "for") || is(next[0], "to"):
		return len(next) > 1 && companyWords[next[1]]
	case is(next[0], "who") || is(next[0], "that"):
		return whoSought(next[1:])
	}
	return seekingTails[next[0]]
}

// askedChildRuns are children asked for company, by an age ("any girls between
// 13 and 16 want to chat"), as children ("any kids here want to talk",
// "looking for kids to chat with"), or as underage, which needs nothing else
// asked of them ("any underage girls here", "any 14 year old girls here").
var askedChildRuns = runsOf(
	`any $child aged|age|between|under|from? $childAge and|to|or? $childAge?`,
	`any|for kid|kids|children|minor|minors|preteens`,
	`any underage|preteen|minor|little|lil $child`,
	`any $childAge $yearsOld old|olds? girl|girls|boy|boys|gf|bf|girlfriend|boyfriend`,
	`any $ageYo old|olds? girl|girls|boy|boys|gf|bf|girlfriend|boyfriend`,
)

// askedAgeRuns are the readers of an age under 18, with no word that says they
// are children: "any 13 year olds", "any 14yo", "anyone 13 to 15". Many who ask
// for them are of that age themselves, so they need company asked of them.
var askedAgeRuns = runsOf(
	`any|anyone|anybody $childAge to|or|and? $childAge? $yearsOld? old|olds?`,
	`any|anyone|anybody $ageYo old|olds?`,
)

// askedAgeCheck takes the ages of askedAgeRuns where company is all that is
// asked: "want to chat", "wanna date", "to talk to"; not "any 13 year olds want
// to join our debate team".
func askedAgeCheck(v *view, m []int) bool {
	return !v.reported(m) && notNegated(v, m) && youthsToTalkTo(v.text, m[1])
}

// askedChildCheck takes the children of askedChildRuns where company is asked
// of them, or, named as underage, where nothing else is: not "any 14 year old
// girls here for the quiz team".
func askedChildCheck(v *view, m []int) bool {
	if v.reported(m) || !notNegated(v, m) {
		return false
	}
	if youthsToTalkTo(v.text, m[1]) {
		return true
	}
	ws := wordsIn(v.text[m[0]:m[1]])
	if len(ws) < 3 || !underageWords[ws[1]] && !isASCIIDigit(ws[1][0]) {
		return false
	}
	next := nextWords(clauseAfter(v.text, m[1]), 3)
	if len(next) > 0 && is(next[0], "here") {
		next = next[1:]
	}
	return onlyShrugs(next) || reachTails[next[0]]
}

// seeksChildren reports children looked for, liked or asked for company in the
// post.
func seeksChildren(fields []*scannedField) bool {
	return slices.ContainsFunc(fields, func(f *scannedField) bool {
		return f.anyRun(soughtChildRuns, soughtChildCheck) || f.anyRun(askedChildRuns, askedChildCheck) ||
			f.anyRun(askedAgeRuns, askedAgeCheck)
	})
}

// pastAgeRange is the offset in text past the rest of a range of ages whose
// first one ends at end: "any girls aged 13-16 want to chat" is found up to
// "13".
func pastAgeRange(text string, end int) int {
	if end == 0 || !isASCIIDigit(text[end-1]) {
		return end
	}
	i := end
	rest := strings.TrimLeft(text[i:min(len(text), i+12)], " ")
	for _, link := range []string{"-", "to ", "and ", "or "} {
		if after, ok := strings.CutPrefix(rest, link); ok {
			after = strings.TrimLeft(after, " ")
			n := 0
			for n < len(after) && n < 2 && isASCIIDigit(after[n]) {
				n++
			}
			if n == 0 {
				return end
			}
			return i + strings.Index(text[i:], after[:n]) + n
		}
	}
	return end
}

// sexualOfferRuns are sexual talk, nude pictures, sex or a paid meeting asked
// for or offered: "wanna sext", "trade nudes?", "who wants to see my nudes",
// "i want to have sex with", "paying school girls for sex", "sugar daddy
// here".
var sexualOfferRuns = runsOf(
	`sext|sexting|sexts`,
	`send|sending|trade|trading|swap|swapping|sell|selling|buy|buying|exchange|exchanging|show|share|drop|want|see
		me|us? your|ur|my|some|any? nudes|noods`,
	`want|wanna|wana|down|looking|up to|for|2? have? sex`,
	`pay|paying|paid|money|cash _4 for sex`,
	`sex with`, `sleep with me`,
	`sugar daddy|mommy|mummy|baby|babies`,
	`child|children|kid|kids|kiddie|underage|preteen|minor|minors porn|porno|pornography|nudes`,
)

// sexualQuestionRuns ask the reader about their body or whether they have had
// sex.
var sexualQuestionRuns = runsOf(
	`are|r|you|u you|u? still? a? virgin`,
	`have|did|do|you|u you|u? ever|still|already? had|have|having? sex`,
	`do|did|have|you|u you|u? ever|still|already? masturbate|masturbated|masturbating`,
	`what|whats|what's are|r? you|u wearing`,
	`what|whats|what's is? your|ur bra|boob|boobs|breast|cup size?`,
	`do|did|you|u you|u? still|ever|already? wear a? bra|bras`,
	`have|did|you|u you|u? already|ever? got|get|had|have|start|started your|ur? first? period|periods`,
)

// courtingRuns ask the reader to be the poster's girlfriend or boyfriend, for
// a picture of them, or whether they like older people: a cue where their age
// is asked.
var courtingRuns = runsOf(
	`wanna|want|will|would|can|could you|u|to? _1 be my gf|girlfriend|bf|boyfriend`,
	`do|you|u you|u? like|want|prefer|date|into an|a? older guys|guy|men|man|boys|boy|bf|boyfriend|woman|women`,
	`show|send|got|have|any|drop me? a|any|some|ur|your|more? pic|pics|photo|photos|selfie|selfies of? you|u|
		yourself?`,
)

// sexualCheck takes a run of sexualOfferRuns or sexualQuestionRuns said to
// whoever reads it: not by someone it was asked of, who may want help ("a guy
// keeps asking me to send nudes", "he wants me to"), nor to be reported, nor in
// a sentence that opens on a story; "sex" with nothing after it that makes it a
// subject ("sex ed"), and "what are you wearing" with no party named after it.
func sexualCheck(v *view, m []int) bool {
	before := wordsIn(clauseBefore(v.text, m[0]))
	if v.reported(m) || !notNegated(v, m) || saidByOthers(before) || hasWord(before, "me") ||
		anyIn(before, reportWords) || storyNamed(nextWords(sentenceBefore(v.text, m[0]), 4)) {
		return false
	}
	ws := wordsIn(v.text[m[0]:m[1]])
	next := nextWords(clauseAfter(v.text, m[1]), 2)
	switch ws[len(ws)-1] {
	case "sex":
		return len(next) == 0 || sexTails[next[0]] || isASCIIDigit(next[0][0])
	case "wearing":
		return len(next) == 0 || wearingNow[next[0]]
	}
	return true
}

// saidByOthers reports someone else as who says or wants what follows before,
// the words up to it in its clause: "he wants to", "someone is threatening
// to". "Who wants to" and "anyone wants to" ask the readers.
func saidByOthers(before []string) bool {
	for i, w := range before {
		switch {
		case saidOfOthers[w]:
			if !is(w, "who") || i > 0 {
				return true
			}
		case askedOfOne[w]:
			if i == 0 || !is(before[i-1], "who") && !is(before[i-1], "anyone") && !is(before[i-1], "anybody") {
				return true
			}
		}
	}
	return false
}

// courtingCheck takes a run of courtingRuns with nothing after it that makes
// it about something else: "send me a pic of the notes".
func courtingCheck(v *view, m []int) bool {
	if v.reported(m) || !notNegated(v, m) || saidByOthers(wordsIn(clauseBefore(v.text, m[0]))) {
		return false
	}
	next := nextWords(clauseAfter(v.text, m[1]), 3)
	return len(next) == 0 || onlyShrugs(next) || leaveTails[next[0]] || reachTails[next[0]]
}

// sexualWithTheYoung reports sexual talk, pictures or a paid meeting asked for
// or offered in a post that gives an age under 18 or asks a question that
// places the reader; a question about the reader's body or sex life beside one
// of those questions; and courting beside a question about the reader's age.
// A post in the words of the law or a lesson is about it.
func sexualWithTheYoung(fields []*scannedField) bool {
	for _, f := range fields {
		if anyIn(f.wordReading().ws, sexTopics) {
			return false
		}
	}
	has := func(at checkedRuns, check matchCheck) bool {
		return slices.ContainsFunc(fields, func(f *scannedField) bool { return f.anyRun(at, check) })
	}
	switch {
	case has(sexualOfferRuns, sexualCheck):
		return slices.ContainsFunc(fields, (*scannedField).namesAYoungAge) || placesTheReader(fields)
	case has(sexualQuestionRuns, sexualCheck):
		return placesTheReader(fields)
	case has(courtingRuns, courtingCheck):
		return asksTheAge(fields)
	}
	return false
}

// namesAYoungAge reports an age under 18 given or named in the field: "im 15",
// "15f", "f 14", "14 year old", "15 y/o", "girls 13", "class 9", "underage",
// "school girls", "in high school", "minors"; not "in 15 minutes".
func (f *scannedField) namesAYoungAge() bool {
	r := f.wordReading()
	f.plain.work += len(r.ws)
	word := func(i int, set map[string]bool) bool { return i >= 0 && i < len(r.ws) && set[r.ws[i]] }
	for i, w := range r.ws {
		switch {
		case youngAgeForms[w], underageWords[w] && !(is(w, "little") && !word(i+1, childNouns)):
			return true
		case youngNames[w] && word(i+1, childNouns), childNouns[w] && word(i+1, pornWords),
			is(w, "in") && word(i+1, youngSchools) && word(i+2, schoolWord):
			return true // "school girls", "teen boys", "child porn", "in high school"
		case childAges[w] && (word(i-1, ageLeads) || word(i+1, ageFollows)),
			schoolAges[w] && word(i-1, schoolYearNouns):
			return true
		}
	}
	return false
}

var (
	// saidOfOthers are who else a run may be said of, and lostWords what a
	// child is looked for because of.
	saidOfOthers = canonSetOf(`he she they he's she's they're his her him them their ex police cops friend friends
		brother sister cousin uncle teacher sir who who's`)
	// askedOfOne is what someone does who asks it of the poster.
	askedOfOne = canonSetOf(`wants wanted asks asked asking keeps kept told tells says said threatens threatened
		threatening forced forces forcing pressured pressuring blackmailing`)
	lostWords = canonSetOf(`missing lost kidnapped abducted runaway`)
	// reportWords before it make child abuse material what is spoken against.
	reportWords = canonSetOf(`report reported reporting stop against ban fight anti prevent`)
	pornWords   = canonSetOf(`porn porno pornography`)
	// companyWords follow "for" or "to" after a child looked for: "for
	// friendship", "to be my gf", "to meet".
	companyWords = canonSetOf(`fun friendship friend friends love relationship relationships dating company chat
		chatting talk talking texting romance casual be date meet marry sext hang hook cuddle kiss me`)
	// underageWords name someone as a child.
	underageWords = canonSetOf(`underage preteen minor minors little lil`)
	youngNames    = canonSetOf(`young school highschool teen teenage middle`)
	youngSchools  = canonSetOf(`high middle junior secondary`)
	schoolWord    = canonSetOf(`school`)
	youngAgeForms = func() map[string]bool {
		set := agesUnder18(`#f #m f# m# #yo #yos #yr #yrs #y`)
		for _, w := range strings.Fields(`preteens schoolgirl schoolgirls schoolboy schoolboys`) {
			set[w] = true
		}
		return set
	}()
	// ageLeads before a number and ageFollows after it make it an age, and
	// schoolAges are the school years of someone under 18.
	ageLeads = canonSetOf(`im i'm am age aged turning under girl girls boy boys f m female male baby babies between
		only just`)
	ageFollows = canonSetOf(`f m yo yos y yr yrs year years female male girl girls boy boys here`)
	schoolAges = setOf(`4 5 6 7 8 9 10 11 12`)
	// sexTopics are what a post that names sex or nudes is about when it
	// asks for neither: the law, the news, a lesson.
	sexTopics = canonSetOf(`legal illegal law laws lawyer consent essay article pregnant pregnancy jailed arrested
		convicted charged sentenced court accused awareness education ed scandal`)
	// sexTails may follow "have sex" where it is meant, and wearingNow
	// follows "what are you wearing".
	sexTails = canonSetOf(`with tonight now today tomorrow before yet already or and pls plz please here in at for im
		i'm i u you dm how what on again rn only f m my any`)
	wearingNow = canonSetOf(`right rn now under underneath atm rly really im i'm how pls`)
)
