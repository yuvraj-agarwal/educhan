package app

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// communityList is GET /api/communities, which every switch answers with too.
type communityList struct {
	State       communityState     `json:"state"`
	Indexed     bool               `json:"indexed"`
	Communities []communitySetting `json:"communities"`
	Error       string             `json:"error"`
}

// switched sets the switch for every community at once.
func (h *harness) switched(state communityState) communityList {
	h.t.Helper()
	return h.switches("/api/communities", map[string]any{"state": state})
}

// community sets the switch of one.
func (h *harness) community(name string, state communityState) communityList {
	h.t.Helper()
	return h.switches("/api/communities/"+name, map[string]any{"state": state})
}

func (h *harness) switches(path string, body map[string]any) communityList {
	h.t.Helper()
	var out communityList
	if status := h.withKey(http.MethodPatch, path, body, &out); status != http.StatusOK {
		h.t.Fatalf("PATCH %s %v: status %d (%s)", path, body, status, out.Error)
	}
	return out
}

// communityServer is a site whose communities are on, with the named ones open.
func communityServer(t *testing.T, open ...string) *harness {
	t.Helper()
	h := modServer(t)
	h.switched(communityOpen)
	for _, name := range open {
		h.community(name, communityOpen)
	}
	return h
}

// shown lists the communities a reader is told about, those that are closed
// marked with a star.
func (h *harness) shown() []string {
	h.t.Helper()
	var out struct {
		Boards      []Board `json:"boards"`
		Communities []Board `json:"communities"`
	}
	h.get("/api/boards", &out)
	for _, b := range out.Boards {
		if isCommunity(b.Slug) || b.Community != nil {
			h.t.Errorf("/%s/ is among the boards about a subject", b.Slug)
		}
	}
	if out.Communities == nil {
		h.t.Error("the communities are missing from the list of boards, and are to be an empty list when there are none")
	}
	slugs := []string{}
	for _, b := range out.Communities {
		if b.Community == nil {
			h.t.Fatalf("/%s/ is listed as a community and does not say of which university", b.Slug)
		}
		if b.Community.Closed {
			b.Slug = "*" + b.Slug
		}
		slugs = append(slugs, b.Slug)
	}
	return slugs
}

// The checked list has what a community needs before it can be opened, and no
// two entries that could be taken for each other. The names agree with the
// badges', so that a post never shows one name and its community another.
func TestTheCheckedListOfUniversities(t *testing.T) {
	badges, err := parseDomainAllowlist(defaultVerifyDomains)
	if err != nil {
		t.Fatalf("the badges' own list: %v", err)
	}
	// In full and from abroad: a plus, the country, and the rest in groups.
	phone := regexp.MustCompile(`^\+[1-9][0-9]{0,2}( [0-9]+)+$`)
	names := map[string]string{}
	for _, u := range universities {
		slug := communityPrefix + u.Name
		if !boardSlugPattern.MatchString(slug) || len(slug) > maxBoardSlugLen {
			t.Errorf("%s: %q cannot be a board's slug", u.FullName, slug)
		}
		if label, ok := badges.institutions[u.Domain]; !ok || label != u.Label {
			t.Errorf("%s is %q here, and the badge of %s says %q", u.Name, u.Label, u.Domain, label)
		}
		if u.FullName == "" || u.Country == "" || u.Security.Name == "" {
			t.Errorf("%s needs a full name, a country and the name of its campus security: %+v", u.Name, u)
		}
		digits := strings.Map(func(r rune) rune {
			if r < '0' || r > '9' {
				return -1
			}
			return r
		}, u.Security.Phone)
		if !phone.MatchString(u.Security.Phone) || len(digits) < 8 || len(digits) > 15 {
			t.Errorf("%s: %q is not a number that can be rung from any country", u.Name, u.Security.Phone)
		}
		for _, name := range append([]string{u.Name}, u.Aliases...) {
			if other, taken := names[name]; taken || name != strings.ToLower(name) {
				t.Errorf("%s answers to %q, which has to be in small letters and its own (it is also %s's)", u.Name, name, other)
			}
			names[name] = u.Name
		}
		for _, name := range []string{u.Label, u.FullName} {
			if regexp.MustCompile(`(?i)\b(school|high|sixth|hall|hostel|department|club)\b`).MatchString(name) {
				t.Errorf("%q does not read as a whole university", name)
			}
		}
	}
	if len(universities) == 0 {
		t.Error("the list is empty")
	}
}

// Every community is off on a new site, and off is as if it had never been: a
// reader who asks for one gets what they get for a board that does not exist.
func TestCommunitiesAreOffUntilTheyAreOpened(t *testing.T) {
	h := modServer(t)
	if got := h.shown(); len(got) != 0 {
		t.Fatalf("a new site has the communities %v, want none", got)
	}
	var list communityList
	if status := h.withKey(http.MethodGet, "/api/communities", nil, &list); status != http.StatusOK {
		t.Fatalf("GET /api/communities: status %d (%s)", status, list.Error)
	}
	if list.State != communityOff || list.Indexed || len(list.Communities) != len(universities) {
		t.Errorf("a new site's switches: %+v, want all of the checked list, off and out of search engines", list)
	}
	for _, c := range list.Communities {
		if c.State != communityOff || c.Now != communityOff || c.Security.Phone == "" {
			t.Errorf("%s on a new site: %+v, want it off, with its campus security", c.Name, c)
		}
	}

	// Either switch alone opens nothing.
	list = h.community("mit", communityOpen)
	if got := h.shown(); len(got) != 0 || list.Communities[0].State != communityOpen || list.Communities[0].Now != communityOff {
		t.Errorf("with @MIT open and all of them off, readers find %v, and the switches say %+v", got, list.Communities[0])
	}
	_, missing := h.rawGet("/api/boards/u-nowhere")
	if status, body := h.rawGet("/api/boards/u-mit"); status != http.StatusNotFound || body != missing {
		t.Errorf("a community that is off: status %d (%s), want what a board that never was gets (%s)", status, body, missing)
	}
	h.community("mit", communityOff)
	h.switched(communityOpen)
	if got := h.shown(); len(got) != 0 {
		t.Errorf("with the switch for all of them open and none opened, readers find %v", got)
	}

	// Both do, in the checked list's order whatever order they were opened in.
	h.community("oxford", communityOpen)
	list = h.community("mit", communityOpen)
	if got := h.shown(); !slices.Equal(got, []string{"u-mit", "u-oxford"}) || list.Communities[0].Now != communityOpen {
		t.Errorf("readers find %v, want @MIT and then @Oxford", got)
	}
	var board Board
	h.get("/api/boards/u-mit", &board)
	if board.Name != "MIT" || board.Community == nil || board.Community.FullName != "Massachusetts Institute of Technology" || board.Community.Closed {
		t.Errorf("@MIT: %+v (%+v)", board, board.Community)
	}
	if _, body := h.rawGet("/api/boards"); strings.Contains(body, universities[0].Security.Phone) || strings.Contains(body, "Police") {
		t.Errorf("readers are told the campus security's number:\n%s", body)
	}
	if _, body := h.rawGet("/api/boards/" + seededBoards[0]); strings.Contains(body, "community") {
		t.Errorf("a board about a subject speaks of a community: %s", body)
	}
}

func TestTheCommunitySwitchesNeedTheKeyAndAKnownSetting(t *testing.T) {
	h := modServer(t)
	for _, req := range []struct{ method, path string }{
		{http.MethodGet, "/api/communities"},
		{http.MethodPatch, "/api/communities"},
		{http.MethodPatch, "/api/communities/mit"},
	} {
		for _, key := range []string{"", "wrong"} {
			if status := h.modBody(req.method, req.path, key, map[string]any{"state": "open"}, nil); status != http.StatusForbidden {
				t.Errorf("%s %s with the key %q: status %d, want 403", req.method, req.path, key, status)
			}
		}
	}
	for _, bad := range []struct {
		path string
		body map[string]any
		want int
	}{
		{"/api/communities", map[string]any{}, http.StatusBadRequest},
		{"/api/communities", map[string]any{"state": "on"}, http.StatusBadRequest},
		{"/api/communities", map[string]any{"state": ""}, http.StatusBadRequest},
		{"/api/communities/mit", map[string]any{}, http.StatusBadRequest},
		{"/api/communities/mit", map[string]any{"state": "OPEN"}, http.StatusBadRequest},
		{"/api/communities/springfield-high", map[string]any{"state": "open"}, http.StatusNotFound},
		{"/api/communities/u-mit", map[string]any{"state": "open"}, http.StatusNotFound},
	} {
		if status := h.withKey(http.MethodPatch, bad.path, bad.body, nil); status != bad.want {
			t.Errorf("PATCH %s %v: status %d, want %d", bad.path, bad.body, status, bad.want)
		}
	}
	if got := h.shown(); len(got) != 0 {
		t.Errorf("none of that was to open anything, and readers find %v", got)
	}

	// The name is the checked list's to give. What else a board has can be set.
	h.switched(communityOpen)
	h.community("mit", communityOpen)
	if status := h.modBody(http.MethodPatch, "/api/boards/u-mit", testModKey, map[string]any{"name": "MIT, official"}, nil); status != http.StatusBadRequest {
		t.Errorf("renaming @MIT: status %d, want 400", status)
	}
	if status := h.modBody(http.MethodPatch, "/api/boards/u-mit", testModKey, map[string]any{"rules": "One of its own."}, nil); status != http.StatusOK {
		t.Errorf("giving @MIT a rule of its own: status %d, want 200", status)
	}
	h.exec(`INSERT INTO boards (slug, name, state) VALUES ('u-springfield-high', 'Springfield High', 'open')`)
	if status, _ := h.rawGet("/api/boards/u-springfield-high"); status != http.StatusNotFound || !slices.Equal(h.shown(), []string{"u-mit"}) {
		t.Errorf("a community that is not on the checked list: status %d, and readers find %v", status, h.shown())
	}
}

// Closing a community, or all of them, stops new posts at once and leaves what is
// there to read and to report. Taking it away leaves nothing a reader can reach,
// and it comes back as it was.
func TestClosingACommunityAndTakingItAway(t *testing.T) {
	h := communityServer(t, "mit", "oxford")
	h.addBoard("general")
	general := h.createThread("general", "", "", "a thread elsewhere")
	thread := h.createThread("u-mit", "first", "", "anyone can post here")
	reply := h.reply("u-mit", thread.ThreadNo, "", "and reply", false)
	picture := h.pictureOf("u-mit", thread.ThreadNo, h.picture("u-mit", thread.ThreadNo, "with a picture").No)
	byID := fmt.Sprintf("/api/threads/%d", h.threadID("u-mit", thread.ThreadNo))
	before := publicWalk(t, h, "u-mit")

	reads := []string{
		"/api/boards/u-mit", threadsPath("u-mit"), "/api/boards/u-mit/catalog", "/api/boards/u-mit/archive",
		fmt.Sprintf("/api/boards/u-mit/threads/%d", thread.ThreadNo), byID,
		fmt.Sprintf("/api/boards/u-mit/posts/%d", reply.No),
		picture, strings.Replace(picture, "/original/", "/thumb/", 1),
	}
	posts := func(want int) {
		t.Helper()
		stored := len(h.storedPosts("u-mit"))
		for _, path := range []string{threadsPath("u-mit"), repliesPath("u-mit", thread.ThreadNo), byID + "/posts"} {
			if status, out := h.postJSON(path, map[string]any{"body": "too late"}); status != want {
				t.Errorf("POST %s: status %d (%v), want %d", path, status, out, want)
			}
			if status, out := h.uploadMap(path, map[string]string{"body": "too late"}, "a.png", pngBytes(t, 9, 9)); status != want {
				t.Errorf("POST %s with a picture: status %d (%v), want %d", path, status, out, want)
			}
		}
		if now := len(h.storedPosts("u-mit")); now != stored {
			t.Errorf("%d posts were taken", now-stored)
		}
	}

	for _, how := range []struct {
		name     string
		set      func(communityState) communityList
		neighbor string
	}{
		{"its own switch", func(s communityState) communityList { return h.community("mit", s) }, "u-oxford"},
		{"the switch for all of them", h.switched, ""},
	} {
		t.Run(how.name, func(t *testing.T) {
			how.set(communityClosed)
			for _, path := range reads {
				if status, _ := h.rawGet(path); status != http.StatusOK {
					t.Errorf("closed: GET %s: status %d, want 200", path, status)
				}
			}
			posts(http.StatusForbidden)
			if got := h.shown(); got[0] != "*u-mit" || (how.neighbor != "" && got[1] != how.neighbor) || (how.neighbor == "" && got[1] != "*u-oxford") {
				t.Errorf("closed: readers find %v", got)
			}
			h.reported("u-mit", reply.No, "spam")

			how.set(communityOff)
			for _, path := range reads {
				if status, body := h.rawGet(path); status != http.StatusNotFound || strings.Contains(body, "MIT") {
					t.Errorf("off: GET %s: status %d (%s), want 404", path, status, body)
				}
			}
			posts(http.StatusNotFound)
			if status, _ := h.report("u-mit", reply.No, "spam"); status != http.StatusNotFound {
				t.Errorf("off: a report got %d, want 404", status)
			}
			if got := h.shown(); slices.Contains(got, "u-mit") || slices.Contains(got, "*u-mit") {
				t.Errorf("off: readers find %v", got)
			}
			h.reply("general", general.ThreadNo, "", "the other boards go on, by "+how.name, false)

			how.set(communityOpen)
			if after := publicWalk(t, h, "u-mit"); after != before {
				t.Errorf("opened again, it reads\n%s\nand it read\n%s", after, before)
			}
		})
	}
	h.reply("u-mit", thread.ThreadNo, "", "and it takes posts again", false)
}

// What waits for a moderator says which university it is about and who to ring
// there, on every list they have, and can be decided whatever the switch says.
func TestModeratorsAreToldWhoToRingAboutACommunity(t *testing.T) {
	h := communityServer(t, "mit")
	h.addBoard("general")
	asha := h.volunteer("Asha")
	elsewhere := h.createThread("general", "", "", "a thread elsewhere")
	h.reported("general", elsewhere.No, "threat")
	h.hold("general", elsewhere.ThreadNo, "kys, elsewhere")
	thread := h.createThread("u-mit", "", "", "a thread on campus")
	reported := h.reply("u-mit", thread.ThreadNo, "", "a post that worries somebody", false)
	h.reported("u-mit", reported.No, "threat")
	kept, dropped := h.hold("u-mit", thread.ThreadNo, "kys, first"), h.hold("u-mit", thread.ThreadNo, "kys, second")
	h.switched(communityOff)

	mit := universities[0]
	want := CampusSecurity{University: "Massachusetts Institute of Technology", Country: "United States", Security: mit.Security}
	check := func(list string, board string, no int64, campus *CampusSecurity) {
		t.Helper()
		switch {
		case board == "general" && campus != nil:
			t.Errorf("%s: No. %d on /general/ has a campus, %+v", list, no, *campus)
		case board == "u-mit" && (campus == nil || *campus != want):
			t.Errorf("%s: No. %d in @MIT has the campus %+v, want %+v", list, no, campus, want)
		}
	}
	held := h.heldQueue()
	if len(held) != 3 {
		t.Fatalf("%d posts are held, want 3 with the communities off", len(held))
	}
	for _, p := range held {
		check("held", p.Board, p.No, p.Campus)
	}
	status, reports := asha.reports()
	if status != http.StatusOK || len(reports.Posts) != 2 {
		t.Fatalf("the reports: status %d, %d posts, want 2 with the communities off", status, len(reports.Posts))
	}
	for _, p := range reports.Posts {
		check("reported", p.Board, p.No, p.Campus)
	}

	if status, out := asha.decide("approve", "u-mit", kept.ThreadNo, kept.No); status != http.StatusOK {
		t.Errorf("approving with the communities off: status %d (%v)", status, out)
	}
	if status, out := asha.decide("reject", "u-mit", dropped.ThreadNo, dropped.No); status != http.StatusOK {
		t.Errorf("rejecting with the communities off: status %d (%v)", status, out)
	}
	if status, out := asha.judge("take-down", "u-mit", reported.ThreadNo, reported.No); status != http.StatusOK {
		t.Errorf("taking a reported post down with the communities off: status %d (%v)", status, out)
	}
	if got := h.storedPosts("u-mit"); len(got) != 4 {
		t.Errorf("@MIT has the posts %v, want all four kept", got)
	}
}

// Five posts at most are hidden by reports in each community, whatever goes on
// in the others and on the boards about a subject, which have five between them.
func TestEachCommunityHasItsOwnFiveHiddenPlaces(t *testing.T) {
	h := communityServer(t, "mit", "oxford")
	h.addBoard("one", "two")
	fill := func(boards ...string) {
		t.Helper()
		for i := range hiddenByReports + 1 {
			board := boards[i%len(boards)]
			post := h.createThread(board, "", "", fmt.Sprintf("about somebody, %d", i))
			if hidden := h.aboutMe(board, post.No); hidden != (i < hiddenByReports) {
				t.Errorf("/%s/: report %d hid its post: %v", board, i+1, hidden)
			}
		}
	}
	fill("u-mit")
	fill("one", "two")
	fill("u-oxford")
}

// The pages and the pictures of a community tell search engines to leave them
// out until they may be listed, whether or not there is such a community. No
// other page does.
func TestSearchEnginesAndCommunities(t *testing.T) {
	h := communityServer(t, "mit")
	h.addBoard("general")
	left := func(path string) string {
		t.Helper()
		res, body := h.fetch(path, http.Header{"Accept": {"text/html"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(string(body), `id="main"`) {
			t.Errorf("GET %s: status %d, want the app's page", path, res.StatusCode)
		}
		return res.Header.Get("X-Robots-Tag")
	}
	pages := []string{"/u/mit/", "/u/mit/catalog", "/u/mit/thread/1", "/u/mit/post/5", "/u/MIT", "/U/mit/", "/u-mit/", "/u/nowhere/"}
	for _, path := range pages {
		if got := left(path); got != "noindex" {
			t.Errorf("GET %s: X-Robots-Tag %q, want noindex", path, got)
		}
	}
	for _, path := range []string{"/", "/general/", "/general/thread/1", "/post?to=u-mit", "/rules"} {
		if got := left(path); got != "" {
			t.Errorf("GET %s: X-Robots-Tag %q, want none", path, got)
		}
	}

	thread := h.createThread("u-mit", "", "", "a thread on campus")
	other := h.createThread("general", "", "", "a thread elsewhere")
	for path, want := range map[string]string{
		h.pictureOf("u-mit", thread.ThreadNo, h.picture("u-mit", thread.ThreadNo, "one").No):   "noindex",
		h.pictureOf("general", other.ThreadNo, h.picture("general", other.ThreadNo, "two").No): "",
	} {
		if res, _ := h.fetch(path, nil); res.StatusCode != http.StatusOK || res.Header.Get("X-Robots-Tag") != want {
			t.Errorf("GET %s: status %d, X-Robots-Tag %q, want %q", path, res.StatusCode, res.Header.Get("X-Robots-Tag"), want)
		}
	}

	// Letting them in changes no switch, and closing them changes no listing.
	if list := h.switches("/api/communities", map[string]any{"indexed": true}); !list.Indexed || list.State != communityOpen {
		t.Errorf("once they may be listed: %+v", list)
	}
	if list := h.switched(communityClosed); !list.Indexed {
		t.Errorf("closing them all took them out of search engines: %+v", list)
	}
	for _, path := range pages {
		if got := left(path); got != "" {
			t.Errorf("GET %s once they may be listed: X-Robots-Tag %q", path, got)
		}
	}
}

// A board that was made as an institution's before there were communities had
// none of what a community has, so it is off until it is opened as one, and one
// that is not on the checked list stays off. The other boards go on.
func TestBoardsFromBeforeCommunitiesAreOff(t *testing.T) {
	pool, url := databaseAt(t, 20)
	if _, err := pool.Exec(context.Background(), `INSERT INTO boards (slug, name) VALUES ('u-mit', 'Mine'), ('u-old', 'Old'), ('older', 'Older')`); err != nil {
		t.Fatalf("make the old boards: %v", err)
	}
	h := testServer(t, func(cfg *Config) { cfg.DatabaseURL, cfg.ModKey = url, testModKey })
	h.switched(communityOpen)
	if got := h.shown(); len(got) != 0 {
		t.Errorf("readers find %v, want none until one is opened", got)
	}
	h.createThread("older", "", "", "a board as before")
	h.community("mit", communityOpen)
	var board Board
	h.get("/api/boards/u-mit", &board)
	if board.Name != "MIT" || !slices.Equal(h.shown(), []string{"u-mit"}) {
		t.Errorf("@MIT is called %q, and readers find %v", board.Name, h.shown())
	}
}
