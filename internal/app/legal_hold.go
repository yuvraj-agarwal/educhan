package app

import "net/http"

// Legal holds: how one post is kept for the police or a court.
//
// Whoever holds the moderation key puts a post under a hold and lifts it, and
// nobody else is told that there is one. While it is there nothing deletes the
// post: not a sweep, not the key, and nothing that would take the whole thread.
// Nobody approves, rejects or puts back a held or removed one either, and it is
// off the moderators' lists, because there is nothing for them to decide. One
// that is up can still be reported and taken down. Once the hold is lifted the
// post is what it was, and goes when it would have gone.
//
// The hold is on the post where it is. Nothing copies the post anywhere, and
// what the police need of it they are shown on the site: for some of what can
// be posted, a copy is an offence of its own.

func (a *App) handlePlaceLegalHold(w http.ResponseWriter, r *http.Request) {
	a.setLegalHold(w, r, true)
}

func (a *App) handleLiftLegalHold(w http.ResponseWriter, r *http.Request) {
	a.setLegalHold(w, r, false)
}

func (a *App) setLegalHold(w http.ResponseWriter, r *http.Request, on bool) {
	board, no, ok := a.modTarget(w, r)
	if !ok {
		return
	}
	post, ok := postNo(w, r.PathValue("post"))
	if !ok {
		return
	}
	if err := a.store.SetLegalHold(r.Context(), board, no, post, on); err != nil {
		a.fail(w, r, err, "could not change the legal hold")
		return
	}
	a.log.Info("moderation", "action", "legal hold", "board", board.Slug, "thread", no, "post", post, "value", on)
	writeJSON(w, http.StatusOK, map[string]any{
		"board": board.Slug, "thread_no": no, "post_no": post, "legal_hold": on,
	})
}

// handleListLegalHolds lists the posts under a legal hold for whoever holds the
// key, with everything the site has about each.
func (a *App) handleListLegalHolds(w http.ResponseWriter, r *http.Request) {
	if !a.authorizeMod(w, r) {
		return
	}
	posts, total, err := a.store.LegalHolds(r.Context(), heldQueueLimit)
	if err != nil {
		a.fail(w, r, err, "could not list the legal holds")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"posts": posts, "total": total})
}
