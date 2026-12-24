package app

import (
	"context"
	"crypto/subtle"
	"net/http"
	"slices"
	"strings"

	"github.com/yuvraj-agarwal/educhan/internal/media"
)

// Running the boards is authenticated with a single shared secret rather than
// accounts, which is enough for a script or an admin curl. It opens everything
// here, so it stays with whoever runs the server; the volunteers who only read
// and decide the held posts sign in instead, each as themselves (moderators.go).
//
// The key is presented as either "Authorization: Bearer <key>" or
// "X-Mod-Key: <key>". With no key configured the endpoints stay closed.
const modKeyHeader = "X-Mod-Key"

// authorizeMod reports whether the request carries the moderation key, writing
// the error response itself when it does not.
func (a *App) authorizeMod(w http.ResponseWriter, r *http.Request) bool {
	if a.cfg.ModKey == "" {
		writeError(w, http.StatusForbidden, "moderation is not configured")
		return false
	}
	if !a.isModerator(r) {
		writeError(w, http.StatusForbidden, "invalid moderation key")
		return false
	}
	return true
}

// isModerator reports whether the request carries the moderation key, and
// answers nothing: it is for a route that serves everyone and a moderator
// more, such as a held post's image.
func (a *App) isModerator(r *http.Request) bool {
	return a.cfg.ModKey != "" && subtle.ConstantTimeCompare([]byte(presentedModKey(r)), []byte(a.cfg.ModKey)) == 1
}

func presentedModKey(r *http.Request) string {
	if key := strings.TrimSpace(r.Header.Get(modKeyHeader)); key != "" {
		return key
	}
	scheme, key, found := strings.Cut(r.Header.Get("Authorization"), " ")
	if found && strings.EqualFold(strings.TrimSpace(scheme), "bearer") {
		return strings.TrimSpace(key)
	}
	return ""
}

// modTarget resolves the board and thread number that a request with the
// moderation key names.
func (a *App) modTarget(w http.ResponseWriter, r *http.Request) (Board, int64, bool) {
	if !a.authorizeMod(w, r) {
		return Board{}, 0, false
	}
	return a.threadTarget(w, r)
}

// threadTarget resolves the board and thread number a request names, whoever is
// asking: its caller has settled that.
func (a *App) threadTarget(w http.ResponseWriter, r *http.Request) (Board, int64, bool) {
	board, ok := a.board(w, r)
	if !ok {
		return Board{}, 0, false
	}
	no, ok := threadNo(w, r.PathValue("no"))
	if !ok {
		return Board{}, 0, false
	}
	return board, no, true
}

func (a *App) handleSticky(w http.ResponseWriter, r *http.Request)   { a.setSticky(w, r, true) }
func (a *App) handleUnsticky(w http.ResponseWriter, r *http.Request) { a.setSticky(w, r, false) }
func (a *App) handleLock(w http.ResponseWriter, r *http.Request)     { a.setLocked(w, r, true) }
func (a *App) handleUnlock(w http.ResponseWriter, r *http.Request)   { a.setLocked(w, r, false) }

func (a *App) setSticky(w http.ResponseWriter, r *http.Request, sticky bool) {
	board, no, ok := a.modTarget(w, r)
	if !ok {
		return
	}
	if err := a.store.SetThreadFlag(r.Context(), board, no, flagSticky, sticky); err != nil {
		a.fail(w, r, err, "could not update thread")
		return
	}
	a.log.Info("moderation", "action", "sticky", "board", board.Slug, "thread", no, "value", sticky)
	writeJSON(w, http.StatusOK, map[string]any{
		"board": board.Slug, "thread_no": no, "sticky": sticky,
	})
}

func (a *App) setLocked(w http.ResponseWriter, r *http.Request, locked bool) {
	board, no, ok := a.modTarget(w, r)
	if !ok {
		return
	}
	if err := a.store.SetThreadFlag(r.Context(), board, no, flagLocked, locked); err != nil {
		a.fail(w, r, err, "could not update thread")
		return
	}
	a.log.Info("moderation", "action", "lock", "board", board.Slug, "thread", no, "value", locked)
	writeJSON(w, http.StatusOK, map[string]any{
		"board": board.Slug, "thread_no": no, "locked": locked,
	})
}

func (a *App) handleDeleteThread(w http.ResponseWriter, r *http.Request) {
	board, no, ok := a.modTarget(w, r)
	if !ok {
		return
	}
	deleted, err := a.store.DeleteThread(r.Context(), board, no)
	if err != nil {
		a.fail(w, r, err, "could not delete thread")
		return
	}
	a.removeBlobs(r.Context(), deleted.Images)
	a.log.Info("moderation", "action", "delete thread", "board", board.Slug, "thread", no,
		"posts", deleted.Posts, "attachments", len(deleted.Images))
	writeJSON(w, http.StatusOK, map[string]any{
		"board":                board.Slug,
		"thread_no":            no,
		"deleted_posts":        deleted.Posts,
		"deleted_attachments":  len(deleted.Images),
		"deleted_thread_count": 1,
	})
}

func (a *App) handleDeletePost(w http.ResponseWriter, r *http.Request) {
	board, no, ok := a.modTarget(w, r)
	if !ok {
		return
	}
	post, ok := postNo(w, r.PathValue("post"))
	if !ok {
		return
	}

	deleted, err := a.store.DeletePost(r.Context(), board, no, post)
	if err != nil {
		a.fail(w, r, err, "could not delete post")
		return
	}
	a.removeBlobs(r.Context(), deleted.Images)
	a.log.Info("moderation", "action", "delete post", "board", board.Slug, "thread", no, "post", post,
		"thread_deleted", deleted.ThreadDeleted, "attachments", len(deleted.Images))
	writeJSON(w, http.StatusOK, map[string]any{
		"board":               board.Slug,
		"thread_no":           no,
		"post_no":             post,
		"deleted_attachments": len(deleted.Images),
		// Deleting an opening post takes its thread with it, which the client
		// needs to know before it navigates back to the thread.
		"thread_deleted": deleted.ThreadDeleted,
	})
}

// handleListHeld is the moderator queue: the posts the content filter kept
// back, threats first and then oldest first, and how many are held in all and
// for each reason. ?reason= lists the posts held for one reason alone, and
// ?reason=reported those that moderators took down, which the queue otherwise
// only counts. Everything a reader would see is here, so that a moderator can
// decide without opening anything else.
func (a *App) handleListHeld(w http.ResponseWriter, r *http.Request) {
	if !a.authorizeMod(w, r) {
		return
	}
	if queue, ok := a.heldQueue(w, r, heldQueueLimit); ok {
		writeJSON(w, http.StatusOK, queue)
	}
}

// heldQueue is the moderator queue as either way in answers it, limit posts of
// it at most, writing the error response itself when it cannot be read.
func (a *App) heldQueue(w http.ResponseWriter, r *http.Request, limit int) (map[string]any, bool) {
	reason, known := r.URL.Query().Get("reason"), append(slices.Clone(holdReasons), heldReported)
	if reason != "" && !slices.Contains(known, reason) {
		writeError(w, http.StatusBadRequest, "reason must be one of "+strings.Join(known, ", "))
		return nil, false
	}
	held, total, err := a.store.HeldPosts(r.Context(), reason, limit)
	if err != nil {
		a.fail(w, r, err, "could not list held posts")
		return nil, false
	}
	counts, takenDown, err := a.store.HeldCounts(r.Context())
	if err != nil {
		a.fail(w, r, err, "could not count held posts")
		return nil, false
	}
	return map[string]any{"posts": held, "total": total, "by_reason": counts, "taken_down": takenDown}, true
}

// handleApprovePost publishes a held post. Rejecting one is deleting it, with
// the DELETE routes, which work on held posts and threads like any other.
func (a *App) handleApprovePost(w http.ResponseWriter, r *http.Request) {
	if a.authorizeMod(w, r) {
		a.approvePost(w, r, nil)
	}
}

// approvePost publishes the held post a request names, or puts back the one a
// moderator took down, for the moderator by or, when by is nil, for the
// moderation key.
func (a *App) approvePost(w http.ResponseWriter, r *http.Request, by *int64) {
	board, no, ok := a.threadTarget(w, r)
	if !ok {
		return
	}
	post, ok := postNo(w, r.PathValue("post"))
	if !ok {
		return
	}
	action, isOP, err := a.store.ApprovePost(r.Context(), board, no, post, by)
	if err != nil {
		a.fail(w, r, err, "could not approve post")
		return
	}
	// Where, as every moderation record says, and never what: the reason it
	// was held and the post's text stay out of the log. Who is in the
	// moderators' own record (mod_actions), and not here.
	a.log.Info("moderation", "action", action, "board", board.Slug, "thread", no, "post", post, "op", isOP)
	writeJSON(w, http.StatusOK, map[string]any{
		"board":     board.Slug,
		"thread_no": no,
		"post_no":   post,
		"approved":  true,
	})
}

// removeBlobs deletes the stored renditions of posts that are already gone from
// the database, and reports how many could not be removed. A failure here
// leaves an orphaned file rather than a broken post, so it is logged instead of
// failing whatever deleted the rows; with no row naming it, the file is served
// to nobody but a moderator (MediaPublic).
//
// The rows are gone whether or not the caller is still waiting — a moderator
// who closed the tab, a sweep told to stop — and nothing will come back for
// these blobs later, so a cancelled context does not cut the removal short.
func (a *App) removeBlobs(ctx context.Context, images []media.StoredImage) int {
	ctx = context.WithoutCancel(ctx)
	failed := 0
	for _, img := range images {
		if err := media.Remove(ctx, a.media, img); err != nil {
			a.log.Error("could not remove attachment blobs", "error", err, "path", img.Path)
			failed++
		}
	}
	return failed
}
