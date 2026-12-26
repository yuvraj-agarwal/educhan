package app

import (
	"net/http"
	"slices"
	"strings"
)

// Reports: how a reader tells the moderators about a post that is on the site.
//
// Every reader can report any post they can see, for one of a short list of
// reasons and with nothing to type. The report goes on the moderators' list,
// where one of them leaves the post up or takes it out of sight. Until then the
// post stays where it is, however many reports of it come in: whoever could hide
// a post by reporting it could empty a board.
//
// The one exception is a post that a reader says is about them. What it shows or
// says of them spreads while it waits, so the first such report takes it out of
// sight until a moderator has decided, and a few posts at most are out of sight
// for that alone (hiddenByReports).
//
// Nothing about who sent a report is kept or logged. The server counts it
// against a category of a post and forgets the request.

// reportCategories is everything a post can be reported for, as
// reports.category stores it (the migration's CHECK lists the same values), the
// most serious first, which is the order the moderators' list is in. Child
// abuse is a reason of its own, and nothing else shares it: whoever has to
// report that should not have to look for it under another name.
var reportCategories = []string{
	"child_abuse", "threat", "self_harm", "about_me", "sexual",
	"contact", "personal_info", "harassment", "spam", "other",
}

// urgentReports are the reasons somebody should look at as soon as they can,
// whatever the hour: a child, a threat, a life, and what is on the site about
// the very person who reports it.
var urgentReports = []string{"child_abuse", "threat", "self_harm", "about_me"}

// aboutMe is the reason that hides a post at once.
const aboutMe = "about_me"

// hiddenByReports is how many posts at most are out of sight at any moment only
// because somebody reported them as being about themselves, on the boards about a
// subject together and in each university's community. Zero would leave every
// reported post up until a moderator has decided.
const hiddenByReports = 5

// heldReported is posts.held_reason for a post that such a report hides until a
// moderator has decided. It is not one of holdReasons, which are the content
// filter's own.
const heldReported = "reported"

// handleReport takes a reader's report of a post. The post is named in the
// body, so that the record of requests does not say which one it was.
//
// What the report names is checked first, then the captcha, then flood control,
// in the two halves a post goes through, so that a report refused for one of
// them costs its sender as little as a refused post does. Its cooldown is one of
// its own: whoever has just answered a post can report it. A badge lets nobody
// past the captcha, and none is looked for, because a report is nobody's.
func (a *App) handleReport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Board    string `json:"board"`
		Post     int64  `json:"post"`
		Category string `json:"category"`
		Captcha  string `json:"captcha"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if !slices.Contains(reportCategories, req.Category) {
		writeError(w, http.StatusBadRequest, "category must be one of "+strings.Join(reportCategories, ", "))
		return
	}
	board, err := a.publicBoard(r.Context(), req.Board)
	if err != nil {
		a.fail(w, r, err, "could not look up board")
		return
	}
	if _, err := a.store.PostThreadNo(r.Context(), board, req.Post); err != nil {
		a.fail(w, r, err, "could not look up post")
		return
	}
	ticket, ok := a.checkCaptcha(w, r, req.Captcha, false)
	if !ok {
		return
	}
	cooldowns := []cooldown{{limiter: a.reportLimiter, key: clientIP(r, a.cfg.TrustedProxyHops)}}
	if !a.waitedOut(w, "reporting", cooldowns) {
		return
	}
	if !a.spendCaptcha(w, r, ticket) {
		return
	}
	if !a.allowAction(w, "reporting", cooldowns) {
		return
	}
	opened, hidden, err := a.store.ReportPost(r.Context(), board, req.Post, req.Category)
	if err != nil {
		a.fail(w, r, err, "could not store the report")
		return
	}
	// For whoever has to look, who can have this line sent on as it is written.
	// It says that something waits and no more: which post, and for what, is on
	// the moderators' list.
	if opened {
		a.log.Info("report waiting", "urgent", slices.Contains(urgentReports, req.Category))
	}
	writeJSON(w, http.StatusOK, map[string]any{"received": true, "hidden": hidden})
}

// handleModReports is the list of reported posts for a signed-in moderator, a
// page of it at a time.
func (a *App) handleModReports(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.signedInModerator(w, r)
	if !ok {
		return
	}
	posts, total, err := a.store.ReportedPosts(r.Context(), modQueueLimit)
	if err != nil {
		a.fail(w, r, err, "could not list reported posts")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"moderator": mod.Name, "posts": posts, "total": total})
}

// handleModKeep leaves a reported post up.
func (a *App) handleModKeep(w http.ResponseWriter, r *http.Request) {
	a.decideSignedIn(w, r, "kept", a.store.KeepReported)
}

// handleModTakeDown removes a reported post, with its thread if it opened one.
// Any moderator can put it back for a while (undoFor).
func (a *App) handleModTakeDown(w http.ResponseWriter, r *http.Request) {
	a.decideSignedIn(w, r, "taken_down", a.store.TakeDown)
}
