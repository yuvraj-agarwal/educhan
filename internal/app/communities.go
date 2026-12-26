package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
)

// University communities: a board for one university, such as @MIT, stored as
// "u-mit" and shown at /u/mit/. Anyone can post in one, as on any other board,
// and the university has nothing to do with it, which every page of it says.
//
// The people a community is about can be found in person, so more has to be in
// place than for a board about a subject. The universities there can be are the
// list below and no others, each with the number of its campus security for the
// moderators. And each community, and all of them together, can be closed to new
// posts or taken away at once (0022_communities.sql): the switches are read from
// the database at every request, so a change of one holds from the next request
// on, on every instance and with no release. A new site has them all off.

// university is one entry of the checked list.
//
// Only universities belong here: never a school, a sixth form, a hall, a
// department or a club, whose members are few enough to be found or are
// children. An entry needs the number of the university's own security or police,
// one that can be rung from another country and is answered at any hour, taken
// from the university's own pages. The comment by it says which page and when.
// Ring it before the community is opened, and look at the page again once a year.
type university struct {
	// Name is the community's address: mit is /u/mit/, and what follows the "@".
	Name string
	// Label is the badge of the university's own addresses in verify_domains.txt,
	// so that a post can never show one name and its community another.
	Label string
	// FullName is what the notice on the community calls the university.
	FullName string
	Domain   string
	Country  string
	// Security is who to ring there about a danger, for moderators alone.
	Security securityDesk
	// Aliases are other names a reader may type after the "@".
	Aliases []string
}

type securityDesk struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
}

// universities is the checked list, in the order the site shows it.
var universities = []university{
	{
		// https://police.mit.edu/contact, 25 December 2026.
		Name: "mit", Label: "MIT", FullName: "Massachusetts Institute of Technology",
		Domain: "mit.edu", Country: "United States",
		Security: securityDesk{"MIT Police", "+1 617 253 1212"},
	},
	{
		// The 24-hour dispatch line, https://police.stanford.edu, 25 December 2026.
		Name: "stanford", Label: "Stanford University", FullName: "Stanford University",
		Domain: "stanford.edu", Country: "United States",
		Security: securityDesk{"Stanford Department of Public Safety", "+1 650 329 2413"},
	},
	{
		// https://ucpd.berkeley.edu/contact-information, 25 December 2026.
		Name: "berkeley", Label: "UC Berkeley", FullName: "University of California, Berkeley",
		Domain: "berkeley.edu", Country: "United States",
		Security: securityDesk{"UC Police Department, Berkeley", "+1 510 642 3333"},
		Aliases:  []string{"cal", "ucb"},
	},
	{
		// https://www.ox.ac.uk/staff/emergency-contacts, 25 December 2026.
		Name: "oxford", Label: "University of Oxford", FullName: "University of Oxford",
		Domain: "ox.ac.uk", Country: "United Kingdom",
		Security: securityDesk{"Oxford University Security Services", "+44 1865 289999"},
	},
	{
		// The 24-hour control centre, https://www.security.admin.cam.ac.uk,
		// 25 December 2026.
		Name: "cambridge", Label: "University of Cambridge", FullName: "University of Cambridge",
		Domain: "cam.ac.uk", Country: "United Kingdom",
		Security: securityDesk{"University of Cambridge Security", "+44 1223 331818"},
	},
	{
		// https://www.campussafety.utoronto.ca/contact-us, 25 December 2026.
		Name: "toronto", Label: "University of Toronto", FullName: "University of Toronto",
		Domain: "utoronto.ca", Country: "Canada",
		Security: securityDesk{"U of T Campus Safety", "+1 416 978 2222"},
		Aliases:  []string{"uoft"},
	},
	{
		// The 24-hour hotline, https://uci.nus.edu.sg/campus-emergency-security/,
		// 25 December 2026.
		Name: "nus", Label: "National University of Singapore", FullName: "National University of Singapore",
		Domain: "nus.edu.sg", Country: "Singapore",
		Security: securityDesk{"NUS Campus Security", "+65 6874 1616"},
	},
	{
		// From the students' own companion programme, on a page IIT Bombay hosts,
		// https://gymkhana.iitb.ac.in/~scp/scp/productive_hacks.html, 25 December
		// 2026: the institute's own safety page could not be read.
		Name: "iitb", Label: "IIT Bombay", FullName: "Indian Institute of Technology Bombay",
		Domain: "iitb.ac.in", Country: "India",
		Security: securityDesk{"IIT Bombay Security Section", "+91 22 2576 1100"},
	},
	{
		// The security control room, https://www.iitk.ac.in/emergency-services,
		// 25 December 2026.
		Name: "iitk", Label: "IIT Kanpur", FullName: "Indian Institute of Technology Kanpur",
		Domain: "iitk.ac.in", Country: "India",
		Security: securityDesk{"IIT Kanpur Security Control Room", "+91 512 259 7999"},
	},
	{
		// The security section's page on https://www.iitm.ac.in, 25 December 2026.
		Name: "iitm", Label: "IIT Madras", FullName: "Indian Institute of Technology Madras",
		Domain: "iitm.ac.in", Country: "India",
		Security: securityDesk{"IIT Madras Security Control Room", "+91 44 2257 9999"},
	},
}

// communityPrefix is what a community's name has before it as a board's slug.
const communityPrefix = "u-"

func isCommunity(slug string) bool { return strings.HasPrefix(slug, communityPrefix) }

// universityOf is the checked list's entry for a board, by the board's slug.
func universityOf(slug string) (university, bool) {
	name, ok := strings.CutPrefix(slug, communityPrefix)
	if !ok {
		return university{}, false
	}
	i := slices.IndexFunc(universities, func(u university) bool { return u.Name == name })
	if i < 0 {
		return university{}, false
	}
	return universities[i], true
}

// communityState is one setting of a switch, the strictest first.
type communityState string

const (
	communityOff    communityState = "off"
	communityClosed communityState = "closed"
	communityOpen   communityState = "open"
)

var communityStates = []communityState{communityOff, communityClosed, communityOpen}

// stricter is what a community is, given its own switch and the one for all.
func stricter(own, all communityState) communityState {
	return communityStates[min(slices.Index(communityStates, own), slices.Index(communityStates, all))]
}

// Community is what readers are told about a university's community beyond what
// any board has.
type Community struct {
	FullName string   `json:"full_name"`
	Aliases  []string `json:"aliases,omitempty"`
	// Closed means that it can be read and takes no posts.
	Closed bool `json:"closed"`
}

// CampusSecurity is what a moderator is told about a post in a community: which
// university it is about, and who to ring there when somebody may be in danger.
type CampusSecurity struct {
	University string       `json:"university"`
	Country    string       `json:"country"`
	Security   securityDesk `json:"security"`
}

func campusSecurity(slug string) *CampusSecurity {
	u, ok := universityOf(slug)
	if !ok {
		return nil
	}
	return &CampusSecurity{University: u.FullName, Country: u.Country, Security: u.Security}
}

// asReadersSeeIt is a board as the public may have it: any board about a subject
// as it is, and a community with its university's name and whether it is closed.
// For one that is off, or that the checked list does not have, it is errNotFound,
// and nothing public says that there is more to it.
func asReadersSeeIt(board Board) (Board, error) {
	if !isCommunity(board.Slug) {
		return board, nil
	}
	u, listed := universityOf(board.Slug)
	if !listed || board.state == communityOff {
		return Board{}, errNotFound
	}
	board.Name = u.Label
	board.Community = &Community{FullName: u.FullName, Aliases: u.Aliases, Closed: board.state == communityClosed}
	return board, nil
}

// publicBoard looks a board up for a reader. Everything that answers the public
// about one board comes through here, so that a community that is off is off
// everywhere. The moderators' routes do not, because what waits for them there
// still has to be decided.
func (a *App) publicBoard(ctx context.Context, slug string) (Board, error) {
	board, err := a.store.Board(ctx, slug)
	if err != nil {
		return Board{}, err
	}
	return asReadersSeeIt(board)
}

// takesPosts reports whether a board takes posts at all, answering for one that
// does not.
func takesPosts(w http.ResponseWriter, board Board) bool {
	if board.Community != nil && board.Community.Closed {
		writeError(w, http.StatusForbidden, "community is closed")
		return false
	}
	return true
}

// noIndex asks search engines to leave an answer out of their results.
func noIndex(w http.ResponseWriter) { w.Header().Set("X-Robots-Tag", "noindex") }

// hideFromSearch does that for the page of a community, which is the app's own
// page at the community's address, unless search engines may list communities. A
// switch that cannot be read counts as one that says no, and soon: the page
// itself needs nothing from the database.
func (a *App) hideFromSearch(w http.ResponseWriter, r *http.Request, page string) {
	page = strings.ToLower(page)
	if !strings.HasPrefix(page, "u/") && !isCommunity(page) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	if all, err := a.store.CommunitySwitch(ctx); err != nil || !all.Indexed {
		noIndex(w)
	}
}

/* The switches ------------------------------------------------------------- */

// CommunitySwitch is the switch for every community at once.
type CommunitySwitch struct {
	State communityState `json:"state"`
	// Indexed is whether search engines may list the communities' pages.
	Indexed bool `json:"indexed"`
}

// communitySetting is a community as whoever holds the moderation key sees it.
type communitySetting struct {
	Name     string         `json:"name"`
	Label    string         `json:"label"`
	FullName string         `json:"full_name"`
	Country  string         `json:"country"`
	Security securityDesk   `json:"security"`
	State    communityState `json:"state"`
	// Now is what readers find, which the switch for all of them has a say in.
	Now communityState `json:"now"`
}

// handleListCommunities lists every university on the checked list, open or not,
// with both switches.
func (a *App) handleListCommunities(w http.ResponseWriter, r *http.Request) {
	if a.authorizeMod(w, r) {
		a.writeCommunities(w, r)
	}
}

func (a *App) writeCommunities(w http.ResponseWriter, r *http.Request) {
	all, err := a.store.CommunitySwitch(r.Context())
	if err != nil {
		a.fail(w, r, err, "could not read the communities' switch")
		return
	}
	states, err := a.store.CommunityStates(r.Context())
	if err != nil {
		a.fail(w, r, err, "could not list communities")
		return
	}
	settings := make([]communitySetting, len(universities))
	for i, u := range universities {
		own, ok := states[communityPrefix+u.Name]
		if !ok {
			own = communityOff
		}
		settings[i] = communitySetting{Name: u.Name, Label: u.Label, FullName: u.FullName, Country: u.Country,
			Security: u.Security, State: own, Now: stricter(own, all.State)}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"state": all.State, "indexed": all.Indexed, "communities": settings,
	})
}

// handleSwitchCommunities sets the switch for every community at once: what they
// may be, and whether search engines may list them. An omitted one stays.
func (a *App) handleSwitchCommunities(w http.ResponseWriter, r *http.Request) {
	if !a.authorizeMod(w, r) {
		return
	}
	var req struct {
		State   *communityState `json:"state"`
		Indexed *bool           `json:"indexed"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.State == nil && req.Indexed == nil {
		writeError(w, http.StatusBadRequest, "no setting given")
		return
	}
	if req.State != nil && !knownCommunityState(w, *req.State) {
		return
	}
	all, err := a.store.SwitchCommunities(r.Context(), req.State, req.Indexed)
	if err != nil {
		a.fail(w, r, err, "could not switch the communities")
		return
	}
	a.log.Info("moderation", "action", "switch all communities", "state", all.State, "indexed", all.Indexed)
	a.writeCommunities(w, r)
}

// handleSwitchCommunity opens one community, closes it to new posts or takes it
// away.
func (a *App) handleSwitchCommunity(w http.ResponseWriter, r *http.Request) {
	if !a.authorizeMod(w, r) {
		return
	}
	u, listed := universityOf(communityPrefix + r.PathValue("name"))
	if !listed {
		writeError(w, http.StatusNotFound, "no such university on the checked list")
		return
	}
	var req struct {
		State communityState `json:"state"`
	}
	if !decodeJSON(w, r, &req) || !knownCommunityState(w, req.State) {
		return
	}
	if err := a.store.SwitchCommunity(r.Context(), communityPrefix+u.Name, u.Label, req.State); err != nil {
		a.fail(w, r, err, "could not switch the community")
		return
	}
	a.log.Info("moderation", "action", "switch community", "board", communityPrefix+u.Name, "state", req.State)
	a.writeCommunities(w, r)
}

func knownCommunityState(w http.ResponseWriter, state communityState) bool {
	if !slices.Contains(communityStates, state) {
		writeError(w, http.StatusBadRequest, "state must be open, closed or off")
		return false
	}
	return true
}
