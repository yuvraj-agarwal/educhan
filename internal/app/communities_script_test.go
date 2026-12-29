package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// deploy/communities.sh is how whoever runs a deployed site opens, closes and
// takes away its university communities (deploy/README.md section 2.14). Like
// the moderators' script, it is run here against the app itself.

func TestTheCommunitiesScriptOpensClosesAndTakesAway(t *testing.T) {
	h := modServer(t)
	o := newOperator(t, h.base)
	o.script = "communities.sh"

	said := o.does("list")
	for _, u := range universities {
		line := lineWith(t, said, "@"+u.Name)
		if !strings.Contains(line, u.FullName) || !strings.Contains(line, u.Security.Phone) || !strings.Contains(line, "  off  ") {
			t.Errorf("@%s on a new site: %q, want its name, its campus security's number and off", u.Name, line)
		}
	}
	if !strings.Contains(said, "All of them: off") || !strings.Contains(said, "Search engines: are asked to leave them out") ||
		strings.Contains(said, "open all") {
		t.Errorf("the list on a new site:\n%s", said)
	}

	// One is opened, and is not to be found until the switch for all of them is.
	said = o.does("open", "@MIT")
	if line := lineWith(t, said, "@mit"); !strings.Contains(line, "off (its own switch: open)") ||
		!strings.Contains(said, "bash deploy/communities.sh the-project open all") || len(h.shown()) != 0 {
		t.Errorf("opening one of them alone said:\n%s\nand readers find %v", said, h.shown())
	}
	said = o.does("open", "all")
	if line := lineWith(t, said, "@mit"); !strings.Contains(line, "  open  ") || strings.Contains(said, "Nobody can find") {
		t.Errorf("opening all of them said:\n%s", said)
	}
	for _, step := range []struct {
		args []string
		want string
	}{
		{[]string{"open", "oxford"}, "u-mit u-oxford"},
		{[]string{"close", "mit"}, "*u-mit u-oxford"},
		{[]string{"close", "all"}, "*u-mit *u-oxford"},
		{[]string{"off", "oxford"}, "*u-mit"},
		{[]string{"off", "all"}, ""},
		{[]string{"open", "all"}, "*u-mit"},
		{[]string{"open", "mit"}, "u-mit"},
	} {
		if o.does(step.args...); strings.Join(h.shown(), " ") != step.want {
			t.Errorf("after %q readers find %v, want %q", step.args, h.shown(), step.want)
		}
	}
	if said := o.does("search", "on"); !strings.Contains(said, "Search engines: may list them") {
		t.Errorf("letting search engines in said:\n%s", said)
	}
	if said := o.does("search", "off"); !strings.Contains(said, "are asked to leave them out") || !strings.Contains(said, "All of them: open") {
		t.Errorf("keeping search engines out said:\n%s", said)
	}
	if ran := o.programs(); strings.Contains(ran, testModKey) {
		t.Errorf("the key was given to a program where others can read it:\n%s", ran)
	}
}

func TestTheCommunitiesScriptRefusesWhatItCannotDo(t *testing.T) {
	h := modServer(t)
	o := newOperator(t, h.base)
	o.script = "communities.sh"
	for _, args := range [][]string{
		{}, {"the-project"}, {"the-project", "opens", "mit"}, {"the-project", "open"}, {"the-project", "list", "mit"},
		{"the-project", "search"}, {"the-project", "search", "maybe"}, {"the-project", "open", "mit", "oxford"},
	} {
		if _, stderr, code := o.run(args...); code != 2 || !strings.HasPrefix(stderr, "usage: ") {
			t.Errorf("communities.sh %q ended with %d:\n%s", args, code, stderr)
		}
	}
	if ran := o.programs(); ran != "" {
		t.Errorf("it asked for something first:\n%s", ran)
	}

	if _, stderr, code := o.run("the-project", "open", "springfield-high"); code != 1 ||
		!strings.Contains(stderr, `no community called "springfield-high"`) || !strings.Contains(stderr, "mit, stanford") {
		t.Errorf("opening one that is not on the checked list ended with %d:\n%s", code, stderr)
	}
	if len(h.shown()) != 0 {
		t.Errorf("readers find %v", h.shown())
	}

	older := httptest.NewServer(http.NotFoundHandler())
	defer older.Close()
	o = newOperator(t, older.URL)
	o.script = "communities.sh"
	if _, stderr, code := o.run("the-project", "list"); code != 1 || !strings.Contains(stderr, "has no university communities: it runs an older release") {
		t.Errorf("a site from before communities: ended with %d:\n%s", code, stderr)
	}
}
