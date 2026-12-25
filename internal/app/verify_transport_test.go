package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// The credential is a header rather than a cookie so that it travels only on
// the posts that ask for a badge. A cookie is attached by the browser to
// everything — anonymous posts, page loads, images — which would make the badge
// a stable identifier across a poster's whole session whether or not they ever
// used it. That property is only worth anything if the server reads the
// credential in exactly one place and nothing else can pull it in by accident,
// so these two tests hold the shape from both sides: what the code is allowed
// to reference, and what the running server actually does with it.

// funcsReferencing walks the package's non-test sources and returns the names
// of the functions whose bodies match want.
func funcsReferencing(t *testing.T, want func(ast.Node) bool) []string {
	t.Helper()

	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("list sources: %v", err)
	}

	fset := token.NewFileSet()
	var found []string
	for _, path := range sources {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if want(n) {
					found = append(found, fn.Name.Name)
					return false
				}
				return true
			})
		}
	}
	sort.Strings(found)
	return found
}

// calls reports whether n is a method call with the given name, which is how
// `a.credential(…)` and `a.postBadge(…)` appear in the tree.
func calls(name string) func(ast.Node) bool {
	return func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		return ok && sel.Sel.Name == name
	}
}

// TestCredentialIsReadOnlyOnTheBadgePath pins the call graph that carries the
// guarantee: the header is read in one function, that function has two callers,
// and they run only when a submission asked for a badge or when somebody opens,
// asks for or agrees to a mutual reveal, which is between badges.
//
// A new handler that reaches for the credential — to log it, to personalise a
// response, to check a status — fails here, because the whole point is that
// there is nothing else for it to be used for.
func TestCredentialIsReadOnlyOnTheBadgePath(t *testing.T) {
	cases := []struct {
		what  string
		match func(ast.Node) bool
		want  []string
		why   string
	}{
		{
			what: "read " + credentialHeader,
			match: func(n ast.Node) bool {
				ident, ok := n.(*ast.Ident)
				return ok && ident.Name == "credentialHeader"
			},
			want: []string{"credential"},
			why:  "the header is parsed in one place so there is one thing to reason about",
		},
		{
			what:  "call a.credential",
			match: calls("credential"),
			want:  []string{"postBadge", "revealStep"},
			why:   "a credential is examined when it is being used, and at no other time",
		},
		{
			what:  "call a.postBadge",
			match: calls("postBadge"),
			want:  []string{"createPost", "handleCreateThread"},
			why:   "only the two handlers that create posts can want a badge",
		},
		{
			what:  "call a.revealStep",
			match: calls("revealStep"),
			want:  []string{"handleRevealAgree", "handleRevealAsk", "handleRevealOpen"},
			why: "the other person relies on the badge when somebody opens, asks or agrees; " +
				"looking at a reveal, or taking one back, goes by the thread's own token",
		},
	}

	for _, tc := range cases {
		t.Run(tc.what, func(t *testing.T) {
			got := funcsReferencing(t, tc.match)
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("functions that %s = %v, want exactly %v\n%s", tc.what, got, tc.want, tc.why)
			}
		})
	}

	// And no cookie fallback crept back in: a credential arriving in a cookie
	// would arrive on every request, which is the thing this design gives up.
	inCookies := funcsReferencing(t, func(n ast.Node) bool {
		ident, ok := n.(*ast.Ident)
		return ok && strings.Contains(strings.ToLower(ident.Name), "credential") &&
			strings.Contains(strings.ToLower(ident.Name), "cookie")
	})
	if len(inCookies) != 0 {
		t.Errorf("something names a credential cookie in %v; the credential is not a cookie", inCookies)
	}
}

// TestCredentialIDOnlyFeedsThePosterID pins what happens to the credential's
// random id once postBadge has verified it. It leaves postBadge in a badgeGrant
// for exactly one reason, to derive the badged post's poster ID, and goes
// nowhere else: not into a log line, a column, or a response. A credential id
// written down anywhere would be the credential's identity sitting next to the
// posts it made, which is the link Verified Anonymity promises does not exist.
func TestCredentialIDOnlyFeedsThePosterID(t *testing.T) {
	// A function is listed once per reference, and posterSourceFor has two.
	got := slices.Compact(funcsReferencing(t, func(n ast.Node) bool {
		ident, ok := n.(*ast.Ident)
		return ok && ident.Name == "CredentialID"
	}))
	want := []string{"postBadge", "posterSourceFor"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("functions that touch badgeGrant.CredentialID = %v, want exactly %v\n"+
			"postBadge sets it and posterSourceFor consumes it; nothing else has a use for it", got, want)
	}

	// The mutual reveal reads the id from the credential itself, and works out
	// the same poster ID from it.
	got = slices.Compact(funcsReferencing(t, func(n ast.Node) bool {
		ident, ok := n.(*ast.Ident)
		return ok && ident.Name == "credentialSource"
	}))
	want = []string{"posterSourceFor", "revealPosterID"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("functions that derive a poster ID from a credential = %v, want exactly %v", got, want)
	}
}

// TestCredentialHasNoEffectOffTheBadgePath is the same claim from the outside:
// send a real, valid credential with posts that ask for no badge, and to the
// read-only endpoints, and nothing changes. Whatever the source says, this is
// what a client can observe.
func TestCredentialHasNoEffectOffTheBadgePath(t *testing.T) {
	h := verifyServer(t, nil)
	h.addBoard("general")
	credential := h.verify("madeup.ana@iitb.ac.in").Credential

	// A post that does not ask for a badge does not get one, even carrying a
	// credential the server would honour if it had been asked to.
	var created createdPost
	if status := h.postWithCredential(credential, "/api/boards/general/threads",
		map[string]any{"subject": "quiet", "body": "no badge requested"}, &created); status != http.StatusCreated {
		t.Fatalf("unbadged thread: status %d (%s)", status, created.Error)
	}
	detail := fetchThread(t, h.harness, "general", created.ThreadNo)
	if got := detail.Posts[0].Badge; got != "" {
		t.Errorf("post badge = %q, want none: the credential was present but never requested", got)
	}

	// Explicitly declining a badge is the same, credential or not.
	if status := h.postWithCredential(credential,
		fmt.Sprintf("/api/boards/general/threads/%d/posts", created.ThreadNo),
		map[string]any{"body": "still anonymous", "badge": false}, &createdPost{}); status != http.StatusCreated {
		t.Fatalf("declined badge: status %d", status)
	}
	if got := fetchThread(t, h.harness, "general", created.ThreadNo).Posts[1].Badge; got != "" {
		t.Errorf("post badge = %q, want none", got)
	}

	// Every read-only endpoint answers a request carrying the credential
	// exactly as it answers one without it.
	for _, path := range []string{
		"/api/verify",
		"/api/site",
		"/api/boards",
		"/api/boards/general",
		"/api/boards/general/threads",
		"/api/boards/general/catalog",
		"/api/boards/general/archive",
		fmt.Sprintf("/api/boards/general/threads/%d", created.ThreadNo),
		fmt.Sprintf("/api/boards/general/posts/%d", created.No),
		"/healthz",
	} {
		t.Run(path, func(t *testing.T) {
			var bare, presented json.RawMessage
			if code := h.do(http.MethodGet, path, nil, &bare); code != http.StatusOK {
				t.Fatalf("GET %s: status %d", path, code)
			}
			if code := h.getWithCredential(credential, path, &presented); code != http.StatusOK {
				t.Fatalf("GET %s with a credential: status %d", path, code)
			}
			if !bytes.Equal(bare, presented) {
				t.Errorf("GET %s answered differently with a credential:\n without: %s\n with:    %s",
					path, bare, presented)
			}
		})
	}
}
