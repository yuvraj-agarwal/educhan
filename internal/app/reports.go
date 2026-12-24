package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
)

// Reports: how a reader tells the moderators about a post that is on the site.
//
// Every reader can report any post they can see, for one of a short list of
// reasons and with nothing to type. The report goes on the moderators' list,
// where one of them leaves the post up or takes it out of sight. No number of
// reports hides anything by itself: whoever could send enough of them could
// empty a board.
//
// Nothing about who sent a report is kept or logged. The server counts it
// against a category of a post and forgets the request.

// reportCategories is everything a post can be reported for, as
// reports.category stores it (the migration's CHECK lists the same values), the
// most serious first, which is the order the moderators' list is in.
var reportCategories = []string{
	"sexual", "threat", "self_harm", "contact", "about_me",
	"personal_info", "harassment", "spam", "other",
}

// urgentReports are the reasons somebody should look at as soon as they can,
// whatever the hour: a child, a threat, a life.
var urgentReports = []string{"sexual", "threat", "self_harm"}

// heldReported is posts.held_reason for a post that a moderator took down after
// a report. It is not one of holdReasons, which are the content filter's own.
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
	board, err := a.store.Board(r.Context(), req.Board)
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
	opened, err := a.store.ReportPost(r.Context(), board, req.Post, req.Category)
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
	writeJSON(w, http.StatusOK, map[string]any{"received": true})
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
	a.settleReported(w, r, a.store.KeepReported, modKeep, "kept")
}

// handleModTakeDown takes a reported post out of public view, with its thread
// if it opened one. Any moderator can put it back (handleModApprove) until a
// sweep deletes it.
func (a *App) handleModTakeDown(w http.ResponseWriter, r *http.Request) {
	a.settleReported(w, r, a.store.TakeDown, modTakeDown, "taken_down")
}

// settleReported does what a signed-in moderator decided about the reported
// post a request names, logs it as action, and answers that it is done.
func (a *App) settleReported(w http.ResponseWriter, r *http.Request,
	settle func(ctx context.Context, board Board, threadNo, postNo, by int64) (isOP bool, err error), action, done string) {
	mod, ok := a.signedInModerator(w, r)
	if !ok {
		return
	}
	board, no, ok := a.threadTarget(w, r)
	if !ok {
		return
	}
	post, ok := postNo(w, r.PathValue("post"))
	if !ok {
		return
	}
	isOP, err := settle(r.Context(), board, no, post, mod.ID)
	if err != nil {
		a.fail(w, r, err, "could not settle the reports")
		return
	}
	a.log.Info("moderation", "action", action, "board", board.Slug, "thread", no, "post", post, "op", isOP)
	writeJSON(w, http.StatusOK, map[string]any{
		"board":     board.Slug,
		"thread_no": no,
		"post_no":   post,
		done:        true,
	})
}
