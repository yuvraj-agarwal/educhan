package app

import (
	_ "embed"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// A web address can lead anywhere, pictures of child abuse included, and what
// is there can change after it is posted. So a post waits for a moderator
// unless every address in it is on known_sites.txt. Addresses show as plain
// text, which a reader has to copy, so one a reader can put together
// ("madeupnotes [.] com") counts like one that works as it stands.
//
// An address is easy to tell with its scheme or its "www." on, and by an ending
// nothing else has (".com"). Most of the endings there are, though, are words,
// and ordinary posts miss a space ("i passed.now what", "we have a test.today i
// slept"), name files ("main.py") and hold code ("node.next", "df.info()").
// After those endings something beside it has to say that it is one: signed
// lists what.
//
// It can't find every address. "hotpics (at) top" gets through, as do letters
// spaced out and, in the middle of a sentence, a short name with an ending that
// is a word ("madeup.live has it"). Reports are for those.

/* The sites that are known ---------------------------------------------------- */

//go:embed known_sites.txt
var knownSitesFile string

// siteList is known_sites.txt read: the sites known with everything under them,
// those known for their front page alone, and the parts of the first that are not
// known after all.
type siteList struct{ sites, fronts, except map[string]bool }

// knownSites is the built-in list, with the universities whose addresses earn a
// badge. It does not follow EDUCHAN_VERIFY_DOMAINS, which says who gets a badge
// and not what is safe to open.
var knownSites = func() *siteList {
	list, err := parseKnownSites(knownSitesFile)
	if err != nil {
		panic("known_sites.txt: " + err.Error())
	}
	badged, err := parseDomainAllowlist(defaultVerifyDomains)
	if err != nil {
		panic("verify_domains.txt: " + err.Error())
	}
	for domain := range badged.institutions {
		list.sites[domain] = true
	}
	for suffix := range badged.suffixes {
		list.sites[suffix] = true
	}
	return list
}()

func parseKnownSites(source string) (*siteList, error) {
	list := &siteList{sites: map[string]bool{}, fronts: map[string]bool{}, except: map[string]bool{}}
	for n, line := range strings.Split(source, "\n") {
		line, _, _ = strings.Cut(line, "#")
		for _, entry := range strings.Fields(line) {
			domain, kind := entry, list.sites
			if part, ok := strings.CutPrefix(entry, "!"); ok {
				domain, kind = part, list.except
			} else if site, ok := strings.CutSuffix(entry, "/"); ok {
				domain, kind = site, list.fronts
			}
			switch {
			case !suffixPattern.MatchString(domain):
				return nil, fmt.Errorf("line %d: %q is not a domain", n+1, entry)
			case list.sites[domain] || list.fronts[domain] || list.except[domain]:
				return nil, fmt.Errorf("line %d: %s is listed twice", n+1, domain)
			}
			kind[domain] = true
		}
	}
	return list, nil
}

// knows reports a host that is on the list, or under a site on it; one listed
// for its front page alone only when front says that the address leads there.
// It looks up the last four labels at most, which is more than any entry has.
func (l *siteList) knows(labels []string, front bool) bool {
	host := strings.Join(labels[max(0, len(labels)-4):], ".")
	if front && len(labels) <= 4 && l.fronts[strings.TrimPrefix(host, "www.")] {
		return true
	}
	for host != "" && !l.except[host] {
		if l.sites[host] {
			return true
		}
		_, host, _ = strings.Cut(host, ".")
	}
	return false
}

/* Finding addresses ----------------------------------------------------------- */

// unknownAddress reports a web address in the post that is not on the list.
func unknownAddress(fields []*scannedField) bool {
	return slices.ContainsFunc(fields, (*scannedField).unknownAddress)
}

func (f *scannedField) unknownAddress() bool {
	text := addressReader{v: &f.plain, t: f.plain.text, src: f.src}
	defer func() { f.plain.work += text.work }()
	if f.field == fieldBody {
		for _, blk := range markupBlocks(f.src) {
			inner := f.src[blk.inner[0]:blk.inner[1]]
			switch blk.kind {
			case blockCode:
				text.code = append(text.code, blk.inner)
			case blockMath, blockEqn:
				// The plain view reads maths as one blank, so its source is
				// read here, as code is.
				v := plainView(inner, nil)
				maths := addressReader{v: &v, t: v.text, src: inner, code: [][2]int{{0, len(inner)}}}
				unknown := maths.unknown()
				text.work += maths.work
				if unknown {
					return true
				}
			}
		}
	}
	return text.unknown()
}

// addressReader goes through a text once, from host to host. A host is labels
// joined by dots: "en.wikipedia.org" is three.
type addressReader struct {
	v   *view
	t   string // v's text
	src string // what v is a view of
	// code are the stretches of src that are code, in order.
	code [][2]int
	// labels are the labels of the host being read.
	labels []addressLabel
	// inside is where the address of a site on the list ends, and query where
	// its "?" is: a host inside it is mostly the name of a page.
	inside, query int
	// lineFrom, lineTo and lineCode are what line found last.
	lineFrom, lineTo int
	lineCode         bool
	// work counts what reading cost, in the steps searchIndex counts.
	work int
}

type addressLabel struct {
	from, to int
	dot      dotKind // what joins it to the label before it
}

// dotKind is how the dot between two labels is written.
type dotKind int

const (
	noDot        dotKind = iota
	dotPlain             // "madeupnotes.com"
	dotBracketed         // "madeupnotes[.]com", "madeupnotes (dot) com"
	dotSpelled           // "madeupnotes dot com", "madeupnotes-dot-com", "madeupnotesdotcom"
	dotAfterGap          // "madeupnotes .com", "madeupnotes . com"
	dotBeforeGap         // "madeupnotes. com"
)

// unknown reports an address that is not on the list.
func (r *addressReader) unknown() bool {
	r.work += len(r.t)
	for i := 0; i < len(r.t); {
		if !inLabel(r.t, i) || r.t[i] == '-' || r.t[i] == '_' {
			i++
			continue
		}
		next, unknown := r.readFrom(i)
		if unknown {
			return true
		}
		i = next
	}
	return false
}

// readFrom reads what starts with the label at i, and returns where to go on.
func (r *addressReader) readFrom(i int) (next int, unknown bool) {
	word := r.t[i:labelEnd(r.t, i)]
	after := i + len(word)
	if carriesItself(word, r.head(after)) {
		return after, true
	}
	if at, ok := pastScheme(word, r.t, after); ok {
		return r.readAuthority(at)
	}
	r.readHost(i)
	for e := len(r.labels) - 1; e > 0; e-- {
		name, suffix := r.ending(e)
		if suffix == "" || !r.isAddress(e, name, suffix) {
			continue
		}
		if !r.known(e) {
			return after, true
		}
		r.enter(r.labels[e].to)
		break
	}
	return r.labels[len(r.labels)-1].to, r.publicNumber()
}

// head is what is read at i of something that can be as long as the post: the
// name and password before the "@" of an address, or its path.
func (r *addressReader) head(i int) string { return r.t[i:min(len(r.t), i+300)] }

// carriesItself reports an address that no list of sites can know, because it
// doesn't name one: a picture written out ("data:image/png;base64,…"), a
// torrent, a file in a shared network, a chat opened in an app. rest is what
// follows its scheme.
func carriesItself(scheme, rest string) bool {
	switch scheme {
	case "magnet":
		return strings.HasPrefix(rest, ":?")
	case "data":
		kind, _, encoded := strings.Cut(rest, ";base64,")
		return encoded && kind[:min(len(kind), 1)] == ":" && !strings.ContainsAny(kind, " \n")
	case "ipfs", "ipns", "ed2k", "tg":
		return strings.HasPrefix(rest, "://") && len(rest) > 3 && rest[3] != ' ' && rest[3] != '\n'
	}
	return false
}

// webSchemes are the schemes of pages and files, with the ways they are written
// so that they don't open by themselves.
var webSchemes = setOf(`http https hxxp hxxps htp htps ttp ttps ftp ftps sftp fxp`)

// pastScheme returns where the host starts when word is a scheme and what goes
// with one follows it at i: "https://", "https:/", "https//", "https:\\",
// "hxxps[:]//", "https%3A%2F%2F". A word that is no scheme of a page's needs its
// "://" in full. It reads no further than these need, because a post can be
// nothing but "%2f" over and over.
func pastScheme(word, t string, i int) (int, bool) {
	web := webSchemes[word]
	colon, slashes, brackets := false, 0, 0
	for end := min(len(t), i+60); i < end; {
		c, size := t[i], 1
		if c == '%' {
			c, size = percentDecoded(t[i:])
		}
		switch {
		case c == ':' && slashes == 0:
			colon = true
		case c == '/' || c == '\\':
			slashes++
		case strings.IndexByte("[({", c) >= 0 && slashes < 2 && brackets == 0,
			strings.IndexByte("])}", c) >= 0 && brackets == 1:
			brackets++
		case c == ' ' && web && (colon || slashes > 0):
			// "https:// madeupnotes.com"
		default:
			return i, colon && slashes >= 2 || web && (colon || slashes >= 2)
		}
		i += size
	}
	return i, false
}

// percentDecoded is the character that the "%2f" at the start of s stands for,
// or a "%252f", encoded twice, and how long that is written. It is 0 when s
// starts with neither.
func percentDecoded(s string) (c byte, size int) {
	const digits = "0123456789abcdef"
	if !strings.HasPrefix(s, "%") {
		return 0, 1
	}
	i := 1
	for strings.HasPrefix(s[i:], "25") {
		i += 2
	}
	if len(s) < i+2 {
		return 0, 1
	}
	high, low := strings.IndexByte(digits, s[i]), strings.IndexByte(digits, s[i+1])
	if high < 0 || low < 0 {
		return 0, 1
	}
	return byte(high<<4 | low), i + 2
}

// readAuthority reads the host at i, after a scheme, which makes it an address
// whatever its ending.
func (r *addressReader) readAuthority(i int) (next int, unknown bool) {
	head := r.head(i)
	if end := strings.IndexAny(head, "/\\?# \n\"<>"); end >= 0 {
		head = head[:end]
	}
	// "https://wikipedia.org:@madeupnotes.com" leads to madeupnotes.com.
	i += strings.LastIndexByte(head, '@') + 1
	if number, bracketed := strings.CutPrefix(r.head(i), "["); bracketed {
		number, _, _ = strings.Cut(number, "]")
		addr, err := netip.ParseAddr(number)
		return i + 1, err == nil && !harmlessNumber(addr)
	}
	if !inLabel(r.t, i) {
		return i, false
	}
	r.readHost(i)
	last := len(r.labels) - 1
	end := r.labels[last].to
	if c, _ := percentDecoded(r.head(end)); strings.HasPrefix(r.head(end), "%") &&
		strings.IndexByte("/\\?#&: \"'()<>,", c) < 0 {
		// "https://wikipedia.org%2emadeupnotes.com": what is encoded doesn't
		// end the host, as it does in an address that is encoded whole.
		return end, true
	}
	for e := last; e > 0; e-- {
		if _, suffix := r.ending(e); suffix != "" {
			r.enter(r.labels[e].to)
			return end, !r.known(e)
		}
	}
	if last == 0 && webSchemes[r.t[i:end]] {
		return i, false // "https:https://madeupnotes.com"
	}
	return end, r.publicNumber() || last == 0 && oddNumber(r.t[i:end])
}

// readHost reads the labels of the host at i.
func (r *addressReader) readHost(i int) {
	r.labels = append(r.labels[:0], addressLabel{from: i, to: labelEnd(r.t, i)})
	for {
		r.work += 8
		last := r.labels[len(r.labels)-1]
		dot, next := dotAt(r.t, last.to)
		if dot == noDot || dot > dotBracketed && r.inCode(last.from) {
			break
		}
		end := labelEnd(r.t, next)
		if dot >= dotAfterGap && !gapEndings[r.t[next:end]] {
			break
		}
		r.labels = append(r.labels, addressLabel{from: next, to: end, dot: dot})
	}
	last := &r.labels[len(r.labels)-1]
	for _, ending := range []string{"com", "org"} {
		if name, ok := strings.CutSuffix(r.t[last.from:last.to], "dot"+ending); ok && name != "" {
			to := last.to
			last.to = last.from + len(name)
			r.labels = append(r.labels, addressLabel{from: to - len(ending), to: to, dot: dotSpelled})
			break
		}
	}
}

// gapEndings are the endings read with a blank beside the dot.
var gapEndings = setOf(`com org edu gov xyz onion`)

// inLabel reports a character of a label at t[i]: a letter of any script, a
// digit, "-" or "_".
func inLabel(t string, i int) bool {
	if i >= len(t) {
		return false
	}
	if c := t[i]; c < utf8.RuneSelf {
		return 'a' <= c && c <= 'z' || isASCIIDigit(c) || c == '-' || c == '_'
	}
	r, _ := utf8.DecodeRuneInString(t[i:])
	return unicode.IsLetter(r)
}

// labelEnd returns where the label at t[i] ends, which is also at a dot spelled
// "-dot-".
func labelEnd(t string, i int) int {
	from := i
	for inLabel(t, i) {
		if (t[i] == '-' || t[i] == '_') && i > from {
			if dot, _ := dotAt(t, i); dot == dotSpelled {
				break
			}
		}
		_, size := utf8.DecodeRuneInString(t[i:])
		i += size
	}
	return i
}

// dotAt reads the dot at t[i], after a label, and returns where the label after
// it starts. It is noDot when there is no dot, or no label after it.
func dotAt(t string, i int) (dotKind, int) {
	if strings.HasPrefix(t[i:], "\u3002") && i+3 < len(t) && isASCIILetterByte(t[i+3]) {
		return dotPlain, i + 3 // "madeupnotes。com", not two sentences in Chinese
	}
	j := i
	for j < len(t) && j < i+3 && t[j] == ' ' {
		j++
	}
	if j == len(t) {
		return noDot, i
	}
	dot, next := noDot, i
	switch c := t[j]; {
	case c == '.':
		dot, next = dotPlain, j+1
		if strings.HasPrefix(t[next:], " ") {
			dot, next = dotBeforeGap, next+1
		}
		if j > i {
			dot = dotAfterGap
		}
	case strings.IndexByte("[({<", c) >= 0:
		in := strings.TrimLeft(t[j+1:min(len(t), j+8)], " ")
		for _, word := range []string{".", "dot", "d0t"} {
			rest, ok := strings.CutPrefix(in, word)
			rest = strings.TrimLeft(rest, " ")
			if ok && rest != "" && strings.IndexByte("])}>", rest[0]) >= 0 {
				dot, next = dotBracketed, j+1+strings.IndexByte(t[j+1:], rest[0])+1
				for strings.HasPrefix(t[next:], " ") {
					next++
				}
				break
			}
		}
	case j > i || c == '-' || c == '_':
		if j == i {
			j++
		}
		if word := t[j:min(len(t), j+3)]; word != "dot" && word != "d0t" {
			break
		}
		next = j + 3
		for next < len(t) && next < j+6 && strings.IndexByte(" -_", t[next]) >= 0 {
			next++
		}
		// "madeupnotes dotcom", but no other word that starts so.
		if joined := t[next:min(len(t), next+3)]; next > j+3 || (joined == "com" || joined == "org") && !inLabel(t, next+3) {
			dot = dotSpelled
		}
	}
	if dot == noDot || !inLabel(t, next) {
		return noDot, i
	}
	return dot, next
}

/* The ending ------------------------------------------------------------------ */

// ending reads label e of the host as its ending. suffix is that ending as the
// public suffix list has it ("com", "co.uk"), or "" when it is none or has no
// name before it; name is the label before it.
func (r *addressReader) ending(e int) (name, suffix string) {
	typed := r.t[r.labels[e].from:r.labels[e].to]
	if utf8.RuneCountInString(typed) < 2 || strings.Trim(typed, "0123456789-") == "" {
		return "", "" // "a.m.", "3.75"
	}
	r.work += 48
	last := r.endingText(e)
	if last == "" {
		return "", ""
	}
	n := e - 1
	if !hiddenNetworks[last] {
		domain := last
		for i := e - 1; i >= max(0, e-2); i-- {
			domain = r.t[r.labels[i].from:r.labels[i].to] + "." + domain
		}
		listed := false
		suffix, listed = publicsuffix.PublicSuffix(domain)
		if !listed {
			// A company's own, under one that is everybody's: "github.io".
			if !strings.Contains(suffix, ".") {
				return "", ""
			}
			suffix = last
		}
		n -= strings.Count(suffix, ".")
	} else {
		suffix = last
	}
	if n < 0 {
		return "", ""
	}
	return r.nameOf(n), suffix
}

// hiddenNetworks are the endings of sites that only a browser made for them
// opens.
var hiddenNetworks = setOf(`onion i2p loki`)

// endingText is label e as an ending: without what is stuck to it ("com-a",
// "org的"), with the digit of "c0m" read as a letter, and in another script in
// the form it is looked up in ("xn--p1ai").
func (r *addressReader) endingText(e int) string {
	l := r.labels[e]
	s := r.t[l.from:l.to]
	if typed := r.typed(l); len(typed) < 64 && strings.IndexFunc(typed, notASCII) >= 0 {
		coded, err := idna.Lookup.ToASCII(typed)
		if _, listed := publicsuffix.PublicSuffix("a." + coded); err == nil && listed {
			return coded
		}
	}
	if strings.HasPrefix(s, "xn--") {
		return s
	}
	i := 0
	for i < len(s) && (isASCIILetterByte(s[i]) || isASCIIDigit(s[i])) {
		i++
	}
	if strings.Trim(s[i:], "_") != "" && strings.HasPrefix(s[i:], "_") {
		return ""
	}
	return readTLD(s[:i])
}

// typed is a label as the poster typed it.
func (r *addressReader) typed(l addressLabel) string {
	from, to := r.v.span(l.from, l.to)
	return r.src[from:to]
}

// nameOf is label n. It leaves out the words of a script written without blanks
// that run on into the host: "看这里madeupnotes.com".
func (r *addressReader) nameOf(n int) string {
	l := &r.labels[n]
	s := r.t[l.from:l.to]
	if n == 0 && s[len(s)-1] < utf8.RuneSelf {
		if i := strings.LastIndexFunc(s, unspaced); i >= 0 {
			_, size := utf8.DecodeRuneInString(s[i:])
			l.from += i + size
		}
	}
	return r.t[l.from:l.to]
}

func notASCII(c rune) bool { return c >= utf8.RuneSelf }

func unspaced(c rune) bool {
	return notASCII(c) && unicode.In(c, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao,
		unicode.Khmer, unicode.Myanmar)
}

// known reports that the host up to its ending e is on the list, as it was
// typed and not as it reads: "wikipediа.org" with a Cyrillic "а" is another
// site.
func (r *addressReader) known(e int) bool {
	labels := make([]string, 0, 5)
	for i := max(0, e-4); i <= e; i++ {
		l := r.labels[i]
		if i == e {
			l.to = min(l.to, l.from+len(r.endingText(e)))
		}
		labels = append(labels, strings.ToLower(r.typed(l)))
	}
	rest := r.rest(r.labels[e].to)
	return knownSites.knows(labels, rest == "" || rest == "/") || exampleDomain(strings.Join(labels, "."))
}

// rest is what of an address follows the host that ends at i: "/a", "?p=notes",
// "#top", ":8080/a", " slash a". It is "" when nothing does.
func (r *addressReader) rest(i int) string {
	t := r.head(i)
	if strings.HasPrefix(t, " slash ") {
		return t
	}
	if end := strings.IndexAny(t, " \n\"<>"); end >= 0 {
		t = t[:end]
	}
	if t = strings.TrimRight(t, ".,;:!?)]}'*_~|"); t == "" {
		return ""
	}
	digits := len(t) - 1 - len(strings.TrimLeft(t[1:], "0123456789"))
	c, _ := percentDecoded(t)
	switch {
	case t[0] == '/' || t[0] == '\\',
		t[0] == '?' && strings.Contains(t, "="),
		t[0] == '#' && inLabel(t, 1),
		t[0] == '%' && (c == '/' || c == '?' || c == '#'),
		t[0] == ':' && (digits == 4 || digits == 5 || digits > 1 && strings.HasPrefix(t[1+digits:], "/")):
		return t
	}
	return ""
}

// enter goes into the address of a site on the list, whose host ends at i.
func (r *addressReader) enter(i int) {
	if i < r.inside {
		return
	}
	rest := r.t[i:]
	if end := strings.IndexAny(rest, " \n\"<>"); end >= 0 {
		rest = rest[:end]
	}
	r.inside, r.query = i+len(rest), i+len(rest)
	if at := strings.IndexByte(rest, '?'); at >= 0 {
		r.query = i + at
	}
}

/* An address without its scheme ----------------------------------------------- */

// isAddress reports that a host written without a scheme is one, as far as its
// label e: the ending suffix, after name.
func (r *addressReader) isAddress(e int, name, suffix string) bool {
	from, to, dot := r.labels[0].from, r.labels[e].to, r.labels[e].dot
	first, www := strings.CutPrefix(r.t[from:r.labels[0].to], "www")
	www = www && e > 1 && strings.Trim(first, "0123456789") == ""
	sure := sureEnding(suffix)
	if from < r.inside && !www {
		// "?q=madeupnotes.com" and "?to=//madeupnotes.top" lead there, and
		// "wiki/Amazon.com" doesn't.
		if strings.HasSuffix(r.t[:from], "//") {
			return true
		}
		if from < r.query || !sure {
			return false
		}
	}
	rest := r.rest(to)
	switch {
	case www:
		return true
	case hiddenNetworks[suffix]:
		return suffix != "onion" || len(name) >= 16 && strings.Trim(name, "abcdefghijklmnopqrstuvwxyz234567") == ""
	case shortLinks[name+"."+suffix] && strings.Trim(rest, "/0123456789") != "":
		return true
	case strings.Contains(name, "_"), utf8.RuneCountInString(name) < 2,
		len(name) < 3 && strings.Trim(name, "0123456789") == "",
		strings.HasSuffix(r.t[:from], "@") && rest == "":
		// "obj_name.com", "B.Com", "i got 5.net force", "only @gmail.com".
		return false
	case dot >= dotSpelled:
		return r.isSpelled(name, suffix, rest, dot, to)
	case sure:
		return rest != "" || !r.notASite(name, suffix, to)
	}
	return e == len(r.labels)-1 && r.signed(e, name, suffix, rest)
}

// shortLinks are the hosts of short links whose name is too short, or too common
// a word, to be taken for a site's.
var shortLinks = setOf(`x.com t.co t.me t.ly v.gd is.gd u.to g.co j.mp s.id a.co n.pr m.me u.nu v.ht tiny.cc`)

// sureEnding reports an ending hardly anything else has: "com", or a country's
// after a part that says what it is for, as in "co.uk".
func sureEnding(suffix string) bool {
	kind, _, two := strings.Cut(suffix, ".")
	return two && countryParts[kind] || sureEndings[suffix]
}

var (
	sureEndings  = setOf(`com org net edu gov mil int`)
	countryParts = setOf(`com co org net edu ac gov gob gouv go mil nic res sch nhs police ltd plc`)
)

// notASite reports what ends like a site and is none: a piece of a program
// ("self.net"), "vb.net", or a sentence that goes on with "net force" or "org
// chem".
func (r *addressReader) notASite(name, suffix string, to int) bool {
	next := r.wordAfter(to)
	switch {
	case codeOwners[name] || codeWords[name] && r.inCode(r.labels[0].from):
		return true
	case suffix == "net":
		return dotNets[name] || netThings[next] || strings.HasPrefix(r.t[to:], "(")
	case suffix == "org":
		return orgThings[next]
	}
	return false
}

var (
	dotNets   = setOf(`asp vb ado ml system csharp`)
	netThings = setOf(`force forces income worth profit loss gain charge work torque displacement salary run result
		amount energy flux field ionic area weight`)
	orgThings = setOf(`chem chemistry reactions reaction compounds mechanisms`)
)

// isSpelled reports an address whose dot is spelled or has a blank beside it:
// not "the dot com bubble", "why is a .com dearer" nor "i failed. com sci is
// hard".
func (r *addressReader) isSpelled(name, suffix, rest string, dot dotKind, to int) bool {
	switch {
	case smallWords[name] || domainTalk[name] || rest == "" && r.notASite(name, suffix, to):
		return false
	case dot == dotBeforeGap:
		return suffix == "com" && !everyday(name)
	case dot == dotSpelled && suffix == "net", !sureEnding(suffix) && !siteEndings[suffix]:
		return rest != ""
	}
	return true
}

// domainTalk are the words before an ending that is only talked about.
var domainTalk = setOf(`domain domains extension extensions ending endings tld register registered buy buys bought
	buying cheap cheaper sell sells sold early late first last old new big famous failed internet tech nineties
	era 90s 2000s quantum polka red`)

// signed reports that something beside a host says that it is an address, and
// not two words with the space between them missed, a file or a piece of a
// program.
func (r *addressReader) signed(e int, name, suffix, rest string) bool {
	from, to := r.labels[0].from, r.labels[e].to
	word, code := everyday(name) || codeWords[name] || codeOwners[name], r.inCode(from)
	switch {
	case neverEndings[suffix] || r.inPath(from) || r.looksLatin(e, suffix):
		return false
	case rest != "":
		return pathOfASite(rest, suffix, word, code)
	case word || code || fileEndings[suffix] || r.capitalAfterDot(e) || r.codeGoesOn(to) || r.nameInAProgram(e):
		return false
	case siteEndings[suffix] || r.labels[e].dot == dotBracketed ||
		r.aloneOnLine(from, to) || r.besideSiteWord(from, to) || r.threeParts(e):
		return true
	}
	next := r.wordAfter(to)
	if after, small := sentenceStarts[suffix]; small {
		// "i failed.so, what now"
		return next == "" && !strings.HasPrefix(r.t[to:], ",") || slices.Contains(strings.Fields(after), next)
	}
	return (next == "" || goesOnAfter[next]) && r.afterWhereTo(from) || oddName(name)
}

var (
	// siteEndings end hardly anything but a site in a sentence. In a program
	// they do ("sklearn.io", "df.info").
	siteEndings = setOf(`ai app biz co cx cyou fm hk icu info io jp kz lt lu ly mobi nl nz porn ru sbs sexy su tk
		tube tv ua vn webcam website ws xxx xyz za`)
	// neverEndings are units and short forms far more often than the ending of
	// a site: "kg.cm", "5.pm", "Sr.No".
	neverEndings = setOf(`cm mm km kg mg ml ms pm aq no`)
	// fileEndings end the names of files: "main.py", "notes.zip".
	fileEndings = setOf(`py rs sh md pl cc ps zip mov pt tf gs mk map java bz sc cab cfd la`)
	// sentenceStarts are the endings that are the small words a sentence starts
	// with. After each are the words that can't follow it there: "madeupnotes.in
	// is good", not "ok.in class we did this".
	sentenceStarts = map[string]string{
		"in": "is has was and or but because works for", "is": "is has was and or but because works for",
		"at": "is has was and or but because works for", "to": "is has was and or but because works for",
		"by": "is has was and or but because works for", "be": "is has was and or but because works for",
		"do": "is has was and or but because works for", "my": "is has was and or but because works for",
		"am": "is has was and or but because works for", "as": "has was and or but works", "so": "and or but works",
		"me": "is has was works", "us": "is has was works", "it": "",
	}
	goesOnAfter = setOf(`and or for if because but its instead too also there`)
)

// looksLatin reports an ending that is a word in Russian or Greek and only looks
// like one: "был в школе.со мной" is a sentence. "co" with one letter changed is
// an address in disguise.
func (r *addressReader) looksLatin(e int, suffix string) bool {
	return !strings.HasPrefix(suffix, "xn--") && strings.IndexFunc(r.typed(r.labels[e]), func(c rune) bool {
		return !unicode.In(c, unicode.Cyrillic, unicode.Greek)
	}) < 0
}

// inPath reports that what starts at t[i] follows a "/" or a "\": it is a file in
// a folder, or the second of two words.
func (r *addressReader) inPath(i int) bool {
	before := r.t[max(0, i-2):i]
	return strings.HasSuffix(before, "\\") || strings.HasSuffix(before, "/") && before != "//"
}

// capitalAfterDot reports a capital straight after the dot before label e where
// the name has none: "i passed.Now what", not "MadeUpNotes.Club".
func (r *addressReader) capitalAfterDot(e int) bool {
	name, last := r.typed(r.labels[e-1]), r.typed(r.labels[e])
	first, _ := utf8.DecodeRuneInString(last)
	return unicode.IsUpper(first) && strings.IndexFunc(name, unicode.IsUpper) < 0
}

// nameInAProgram reports a host up to its label e that is written as the names in
// a program are: "parseResult.data", "this.options.host", "org.apache.io",
// "libmadeup.so".
func (r *addressReader) nameInAProgram(e int) bool {
	first, name := r.t[r.labels[0].from:r.labels[0].to], r.typed(r.labels[e-1])
	start, _ := utf8.DecodeRuneInString(name)
	return e > 1 && (packageRoots[first] || codeOwners[first]) ||
		unicode.IsLower(start) && strings.IndexFunc(name, unicode.IsUpper) >= 0 ||
		strings.HasPrefix(name, "lib") && r.t[r.labels[e].from:r.labels[e].to] == "so"
}

// codeGoesOn reports what a program has after a name at t[i]: "df.info()",
// "x.name[0]", "node.next = y".
func (r *addressReader) codeGoesOn(i int) bool {
	after := r.head(i)
	return strings.HasPrefix(after, "(") || strings.HasPrefix(after, "[") ||
		strings.HasPrefix(strings.TrimLeft(after, " "), "=")
}

// pathOfASite reports that what follows a host is what an address has there:
// "madeupnotes.club/a", not "yes.maybe/no" nor "img.data/255". word says that
// the name is a word, and code that this is code.
func pathOfASite(rest, suffix string, word, code bool) bool {
	first, _, deeper := strings.Cut(strings.TrimPrefix(rest, "/"), "/")
	switch {
	case fieldEndings[suffix] && (code || word || strings.Trim(rest, "/0123456789") == ""):
		return false
	case fileEndings[suffix]:
		return !word && !strings.Contains(first, ".")
	case word || code && first == "":
		return deeper || strings.ContainsAny(rest, "0123456789_=-") && strings.Trim(rest, "/0123456789.") != ""
	}
	return true
}

// fieldEndings are also what a value is called in a program.
var fieldEndings = setOf(`data name id map info next link style page date top color host zone media video audio game
	group space run stream watch show open call select box in is as to do at be by`)

// aloneOnLine reports a host that is all its line says: "- madeupnotes.fun".
func (r *addressReader) aloneOnLine(from, to int) bool {
	a, b, _ := r.line(from)
	return from-a <= 8 && b-to <= 8 && strings.Trim(r.t[a:from], " -*•>\"([<:0123456789.)") == "" &&
		strings.Trim(r.t[to:b], " \"!.)]>*:") == ""
}

// line finds the line t[i] is on, and whether it looks like code.
func (r *addressReader) line(i int) (from, to int, code bool) {
	if i < r.lineFrom || i >= r.lineTo {
		r.lineFrom = strings.LastIndexByte(r.t[:i], '\n') + 1
		r.lineTo = len(r.t)
		if end := strings.IndexByte(r.t[i:], '\n'); end >= 0 {
			r.lineTo = i + end
		}
		r.work += r.lineTo - r.lineFrom
		r.lineCode = strings.ContainsAny(r.t[r.lineFrom:r.lineTo], "=;{}")
	}
	return r.lineFrom, r.lineTo, r.lineCode
}

// inCode reports that t[i] is in a code block or in maths.
func (r *addressReader) inCode(i int) bool {
	at := r.v.start[i]
	_, found := slices.BinarySearchFunc(r.code, at, func(blk [2]int, at int) int {
		switch {
		case blk[1] <= at:
			return -1
		case blk[0] > at:
			return 1
		}
		return 0
	})
	return found
}

// threeParts reports a host of three labels or more: "files.madeupnotes.club",
// not "com.madeup.app", "window.location.host" nor "what.is.this".
func (r *addressReader) threeParts(e int) bool {
	first := r.t[r.labels[0].from:r.labels[0].to]
	if _, _, code := r.line(r.labels[0].from); e < 2 || code || codeWords[first] || codeOwners[first] {
		return false
	}
	return !slices.ContainsFunc(r.labels[:e], func(l addressLabel) bool {
		label := r.t[l.from:l.to]
		return utf8.RuneCountInString(label) < 2 || l.dot > dotBracketed || everyday(label)
	})
}

// besideSiteWord reports a word for a site beside the host: "visit
// madeupnotes.club", "link: madeupnotes.fun", "madeupnotes.club website".
func (r *addressReader) besideSiteWord(from, to int) bool {
	ws, _ := r.clauseTo(from)
	for len(ws) > 0 && siteFillers[ws[len(ws)-1]] {
		ws = ws[:len(ws)-1]
	}
	return len(ws) > 0 && siteWords[ws[len(ws)-1]] || siteWordsAfter[r.wordAfter(to)] ||
		strings.HasSuffix(r.t[:from], "www. ")
}

var (
	siteWords = setOf(`visit visiting visited browse browsing site sites website websites webpage webpages url urls
		link links domain address homepage portal blog forum mirror`)
	siteFillers    = setOf(`is are was were called named titled like to for on at the this that a an my our new here`)
	siteWordsAfter = setOf(`website site webpage link url page domain portal blog forum homepage pe par pr kholo`)
)

// afterWhereTo reports a word that says where to go or what to open before the
// host: "go to madeupnotes.live", "here: madeupnotes.store".
func (r *addressReader) afterWhereTo(from int) bool {
	ws, colon := r.clauseTo(from)
	_, _, code := r.line(from)
	return colon && !code || len(ws) > 0 && whereTo[ws[len(ws)-1]]
}

var whereTo = setOf(`to on at from via into through in called named try tried trying use used using check search
	searched google type enter see open opened join joined read watch watched download load`)

// clauseTo are the last words before t[i] in its clause, and whether a colon
// stands between them and it.
func (r *addressReader) clauseTo(i int) (ws []string, colon bool) {
	before := r.t[max(0, i-48):i]
	if cut := strings.LastIndexAny(before, ".!?;\n"); cut >= 0 {
		before = before[cut+1:]
	}
	return wordsIn(before), strings.HasSuffix(strings.TrimRight(before, " \"'(["), ":")
}

// wordAfter is the word after t[i] in the same clause, or "" when the clause
// ends there.
func (r *addressReader) wordAfter(i int) string {
	after := strings.TrimLeft(r.t[i:min(len(r.t), i+32)], " \"'")
	if !inLabel(after, 0) || strings.HasPrefix(after, "-") {
		return ""
	}
	return after[:labelEnd(after, 0)]
}

// oddName reports a name that no word looks like: "madeup-notes",
// "madeup4notes", or one of ten letters or more that doesn't end as long words
// do. A number at its end says nothing: "covid-19".
func oddName(name string) bool {
	name = strings.TrimRight(name, "-0123456789")
	if strings.Contains(name, "-") {
		return true
	}
	if i := strings.IndexAny(name, "0123456789"); i >= 0 {
		return len(strings.TrimLeft(name[i:], "0123456789")) >= 4
	}
	word := strings.TrimSuffix(name, "s")
	return len(name) >= 10 && strings.IndexFunc(name, notASCII) < 0 &&
		!slices.ContainsFunc(longWordEnds, func(end string) bool {
			return strings.HasSuffix(name, end) || strings.HasSuffix(word, end)
		})
}

// longWordEnds are how long words end, and Indian cities.
var longWordEnds = strings.Fields(`ing tion sion ment ness ity itie ly ance ence ancy ency acy able ible ology ic ical
	ial ual ntal ional ural ship ised ized ated ism ist ithm ive ous ful less ward ure ary arie ery erie ory orie ed er
	ent ant ate ibute ise ize ique iple ium sis hood some scope graph graphy metry ular ator ctor ssor butor worthy
	abad pur garh khand`)

/* An address in numbers ------------------------------------------------------- */

// publicNumber reports that the host is a number on the public internet with
// something to open there: "240.0.0.1/a", not "240.0.0.1/24" nor "1.2.3.4".
func (r *addressReader) publicNumber() bool {
	from, to := r.labels[0].from, r.labels[len(r.labels)-1].to
	host := r.t[from:to]
	if len(r.labels) != 4 || strings.Trim(host, "0123456789abcdefx.") != "" {
		return false
	}
	schemed := strings.HasSuffix(r.t[:from], "/") || strings.HasSuffix(r.t[:from], "@")
	if rest := r.rest(to); !schemed && strings.Trim(rest, "/:0123456789") == "" {
		return false
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		// Browsers read "0xf0.0.0.1" too.
		return schemed && strings.Contains(host, "0x")
	}
	return !harmlessNumber(addr)
}

// oddNumber reports an address of the internet written as one number, which
// browsers open: "4026531841", "0xf0000001".
func oddNumber(host string) bool {
	hex, isHex := strings.CutPrefix(host, "0x")
	return isHex && hex != "" && strings.Trim(hex, "0123456789abcdef") == "" ||
		len(host) >= 8 && strings.Trim(host, "0123456789") == ""
}

// harmlessNumber reports an address that leads nowhere on the internet, or to a
// name server everybody knows.
func harmlessNumber(addr netip.Addr) bool {
	return addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsUnspecified() ||
		slices.ContainsFunc(harmlessNumbers, func(p netip.Prefix) bool { return p.Contains(addr) })
}

var harmlessNumbers = []netip.Prefix{
	// For documentation (RFC 5737, RFC 3849), and inside providers (RFC 6598).
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("1.1.1.1/32"), netip.MustParsePrefix("1.0.0.1/32"),
	netip.MustParsePrefix("8.8.8.8/32"), netip.MustParsePrefix("8.8.4.4/32"), netip.MustParsePrefix("9.9.9.9/32"),
}

/* Words ----------------------------------------------------------------------- */

// everyday reports a word that ordinary sentences end with, in the singular or
// the plural, with or without a number, or some with hyphens between them:
// "class", "tests", "class12", "10am", "part-time".
func everyday(name string) bool {
	return !slices.ContainsFunc(strings.Split(name, "-"), func(word string) bool {
		word = strings.Trim(word, "0123456789")
		return word != "" && !smallWords[word] && !everydayWords[word] && !everydayWords[strings.TrimSuffix(word, "s")]
	})
}

// smallWords hold sentences together.
var smallWords = setOf(`
	a i me my mine myself we us our ours ourselves you u ur your yours yourself yourselves he him his himself she her
	hers herself it its itself they them their theirs themselves this that these those who whom whose which what one
	ones someone somebody something anyone anybody anything everyone everybody everything none nobody nothing each both
	either neither other others another such same all any some many much more most few fewer less least little lot lots
	enough several every
	the an and or nor but if so as than then when where why how while because cuz coz bcoz bc cause since until till
	though tho although unless whether of in on at to for from by with without within about above across after against
	along among around before behind below beneath beside besides between beyond down during except inside into like
	near off onto out outside over past per through thru throughout toward towards under up upon via
	be am is are was were been being do does did done doing have has had having can could will would shall should may
	might must cannot
	not no yes yeah yea yep yup nope nah ok okay okk alright sure maybe perhaps probably definitely certainly really
	actually basically literally honestly seriously exactly obviously clearly totally completely absolutely quite very
	too also just only even still yet already again ever never always often sometimes usually rarely almost nearly now
	today tonight tomorrow tmrw tmr yesterday soon later earlier lately recently once twice here there everywhere
	anywhere somewhere nowhere away back forward together alone apart instead rather else otherwise anyway anyways
	anymore somehow indeed finally eventually suddenly quickly slowly easily well badly better best worse worst next
	second third afterwards forever furthermore beforehand underneath
	dont doesnt didnt isnt arent wasnt werent cant couldnt wont wouldnt shouldnt hasnt havent hadnt im ive ill id youre
	youve youll theyre theyve weve lets thats whats whos hes shes aint gonna wanna gotta kinda sorta re ve ll
	th st nd rd pm kg eg ie vs et etc aka mr mrs dr prof sr jr sc nos fig figs eq eqn ch chap ex sec art qn ques ans
	pg pp vol dept govt inc ltd corp self multi non pre semi anti mid co wi`)

// everydayWords are the other words a sentence ends with. A post that misses the
// space after its full stop joins one of them to the word the next sentence
// starts with. The words a site for adults would be named with are left out on
// purpose.
var everydayWords = setOf(`
	go goes going went gone come came coming get got getting gotten give gave given giving take took taken taking make
	made making know knew known knowing think thought thinking say said saying tell told telling ask asked asking see
	saw seen seeing look looked looking watched watching hear heard hearing listen listened listening feel felt feeling
	find found finding want wanted need needed try tries tried trying use used using work worked working study studies
	studied studying learn learned learnt learning teach teaches taught teaching read reading write wrote written
	writing understand understood understanding remember remembered forget forgot forgotten pass passes passed passing
	fail failed failing qualify qualified clear cleared crack cracked attempt attempted solve solved solving check
	checked checking submit submitted submitting apply applied applying register registered join joined joining leave
	leaves left leaving stay stayed staying lived living start started starting stop stopped begin began begun end
	ended finish finished complete completed continue continued wait waited waiting help helped helping helpful thank
	thankyou pls plz please sorry call called calling text texted reply replied send sent sending receive received
	share shared post posted posting upload uploaded download downloaded install installed open opened close closed log
	logged login signin signup sign signed click clicked scroll type typed search searched pay paid paying buy bought
	buying sell sold cost earn earned spend spent save saved win won lose lost losing played playing run ran running
	walk walked walking sit sat sitting stand stood standing sleep slept sleeping wake woke eat ate eaten eating drank
	cook cooked cleaned talk talked talking speak spoke spoken discuss discussed explain explained answer answered
	suggest suggested recommend recommended agree agreed disagree believe believed hope hoped wish hate hated enjoy
	enjoyed care matter worry worried cry cried crying laugh laughed smile smiled fight fought met follow followed
	change changed move moved turn turned bring brought put keep kept hold held let set happen happened exist mean
	meant seem seemed become became grow grew improve improved increase increased decrease decreased reduce reduced
	prepare prepared preparing practice practiced practise revise revised revising revision memorise memorize focus
	focused concentrate manage managed plan planned decide decided choose chose chosen pick picked select selected
	reject rejected accept accepted book booked visited travel drive drove break broke broken fix fixed cut hit hurt
	burn burnt die died copy copied cheat cheated ban banned block blocked report reported delete deleted remove
	removed add added compare compared calculate calculated derive derived prove proved integrate simplify
	differentiate cope struggle struggling suffer suffered quit trust
	good bad great nice fine cool awesome amazing perfect terrible horrible awful easy easier easiest hard harder
	hardest difficult tough simple complex tricky moderate long longer short shorter big bigger small smaller high
	higher low lower old older new newer true false right wrong correct incorrect real fake free busy full empty ready
	possible impossible important necessary useful useless different similar normal weird strange crazy mad insane
	funny boring bored interesting interested excited exciting happy sad angry upset tired sleepy hungry thirsty sick
	healthy lonely scared afraid anxious nervous stressed depressed frustrated confused confusing stuck lazy smart dumb
	stupid clever brilliant genius average rich poor cheap expensive costly strict kind rude friendly polite honest
	safe dangerous dirty cold warm wet dry heavy light bright loud quiet public local foreign main extra whole half
	quarter double single final official online offline available legal illegal eligible valid invalid pending
	compulsory optional mandatory serious special general basic advanced early late first last
	school college uni university campus hostel dorm canteen library lab class classes classroom lecture tutorial
	tuition coaching batch batches section branch department faculty course semester sem term year grade mark score
	percentage percentile rank cutoff gpa cgpa sgpa credit result exam test quiz paper question sheet assignment
	homework hw project thesis essay presentation ppt slide note notebook textbook chapter topic unit lesson syllabus
	subject portion timetable schedule deadline attendance admission admit card counselling seat form fee scholarship
	loan degree diploma certificate masters bachelors phd internship placement job interview resume cv career salary
	stipend experiment practical theory formula equation concept proof method step solution example idea reason problem
	math maths mathematics algebra geometry trigonometry calculus statistics stats probability physics chemistry chem
	biology bio botany zoology science english hindi sanskrit marathi tamil telugu bengali urdu french spanish german
	history geography civics economics eco econ commerce accounts accountancy business law medicine medical engineering
	mechanical electrical electronics civil computer coding programming python java arts music drama psychology
	philosophy sociology politics literature research
	jee neet cat gate upsc ssc cuet clat nda ca cs ece eee cse bba mba bca mca btech mtech bsc msc ba ma bcom mcom
	llb mbbs bds iit nit iiit bits vit aiims jnu ielts toefl gre gmat act ib igcse gcse cbse icse ncert hsc
	friend teacher sir mam maam madam miss professor student topper junior senior classmate roommate principal warden
	hod dean parent mom mum mother dad father papa mummy brother sister bro sis uncle aunty aunt cousin family guy man
	men woman women people person boyfriend girlfriend crush husband wife doctor engineer lawyer nurse police
	time day date week weekend month hour hr hrs minute min morning afternoon evening night midnight noon monday tuesday
	wednesday thursday friday saturday sunday january february march april june july august september october november
	december jan feb mar apr jun jul aug sep sept oct nov dec spring summer autumn winter holiday vacation diwali holi
	eid christmas
	home house hall place city town village state country world india delhi mumbai pune kolkata chennai bangalore
	bengaluru hyderabad ahmedabad jaipur lucknow kanpur kota patna bhopal indore nagpur surat chandigarh noida gurgaon
	bhubaneswar kharagpur visakhapatnam coimbatore trivandrum thiruvananthapuram guwahati roorkee varanasi punjab
	kerala bihar maharashtra rajasthan gujarat karnataka usa uk canada australia germany singapore london toronto
	phone laptop pc mobile screen website site link page movie song game news food lunch dinner breakfast tea coffee
	water milk rice bread pizza biryani restaurant money rupee dollar price bus train car bike metro road street bag
	pen pencil wifi internet net data email mail account password number name address thing stuff way part side point
	line word letter list table chart graph value level case fact story life death health body head hair eye face hand
	leg heart mind brain mental therapy therapist support advice tip info information detail difference rest middle top
	bottom size background basketball football cricket technology government vegetable headphone photograph
	hundred thousand lakh crore million two three four five six seven eight nine ten eleven twelve
	domain extension ending counsellor counselor liner screenshot flashcard worksheet spreadsheet dashboard whiteboard
	hackathon comparison individual javascript typescript transcript paracetamol guarantee disadvantage foreground
	workaround marketplace earthquake hoc versa defined based driven zero axis
	pdf pptx doc docx xls xlsx csv jpg jpeg png gif mp3 mp4 zip exe apk js html css php json xml
	lol lmao lmfao rofl xd haha hahaha hehe idk idc tbh imo imho ngl fr frfr rn btw fyi asap omg wtf wth smh brb gtg thx
	ty tysm np nvm ig ik msg txt op thread board anon bump mod comment yaar yar dude mate bruh fam
	hai hain h tha thi ho hu hun hoon hoga hogi honge hua hui hue gaya gayi gaye gya gyi kar karo karna karke karta
	karti karte kiya krna kro kr karu karunga karun karenge raha rahi rahe rha rhi rhe nahi nai nahin nhi mat haan han
	ha ji aur ya bhi hi toh phir fir ab abhi kal aaj parso kab kaha kahan kidhar yaha yahan waha wahan idhar udhar kya
	kyu kyun kyon kaise kaisa kaisi kitna kitne kitni kaun kon konsa kaunsa koi kuch sab sabhi mai mein mujhe mujhko
	mera meri mere hum hume hamara hamari tu tum tumhe tera teri tere tumhara aap aapka apna apni apne iska iske iski
	uska uske uski inka unka ye yeh vo vah woh wo wahi yahi se ko ka ke ki pe par tak liye wala wale wali baat batao
	bata bataiye bolo bol bola dekho dekh dekha padho padh padhai padhna padha likho likh likha samajh samjha aata aati
	aaya aayi aana aao jao jana jata jaldi dena dedo diya di lena lelo liya lo li chahiye chalo chal accha acha achha
	theek thik sahi galat bahut bohot bhot zyada jyada kam thoda thodi bas bekar mast sirf pura puri poora saal din raat
	subah shaam ghar paisa paise bhai behen beta didi`)

// codeWords are the names programs give things. A page or a post may hold
// "window.location.host" and "np.save" outside its code blocks too.
var codeWords = setOf(`
	node df np pd plt tf torch os sys re math random json android com org net io window document event evt el elem btn
	button object head curr current prev next tail root tree parent child temp tmp arr array dict map str string int num
	val value item row col img image file path request response canvas app api db model player enemy client params props
	state store router input output console module package pos position color normal vec light utils background border
	margin padding font style layout grid flex element target source index key keys count total sum max len length width
	height ax axes axis cur cursor conn session cookie token auth order product cart cell worksheet workbook column
	record query database schema entity repo service controller view template component widget scene camera sprite
	velocity rigidbody transform mesh texture shader buffer stream reader writer scanner process task queue stack heap
	edge vertex vertices shape circle rect matrix vector tensor layer optimizer train loader dataset epoch cls super
	logger error err exception std sklearn keras numpy pandas scipy matplotlib tkinter flask django react vue angular
	express npm axios jquery foo bar baz options metadata makefile configure`)

// codeOwners come before a dot in a program and before nothing else.
var codeOwners = setOf(`self this model args opts cfg config ctx user obj res req payload repo java javax dot`)

// packageRoots start the names of packages: "com.madeup.app", "org.apache.io".
var packageRoots = setOf(`com org net io edu gov android androidx kotlin java javax javafx`)
