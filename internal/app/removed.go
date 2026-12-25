package app

import (
	"context"
	"net/http"
	"time"
)

// What moderators remove.
//
// No moderator deletes a post. One of those the content filter holds that they
// reject, and one that readers reported that they take down, is removed: hidden
// from every reader, off the lists of what waits, and kept (posts.removed_at).
// Any moderator can put it back for undoFor, and whoever holds the moderation
// key for as long as it is there, which is until the first sweep after
// removedKeptFor (Store.SweepRemoved). The key removes posts the same way, any
// post there is, and with the DELETE routes it deletes one at once and for good.
//
// They are kept so that a mistake can be put right and so that the police can
// still be shown a post that somebody has seen and reported to them.

const (
	// removedKeptFor is how long a removed post is kept, hidden, before a sweep
	// deletes it with its picture's files.
	removedKeptFor = 180 * 24 * time.Hour

	// undoFor is how long after a post was removed any moderator can read it and
	// put it back. From then on only whoever holds the key can.
	undoFor = 14 * 24 * time.Hour

	// decisionsKeptFor is how long the moderators' record keeps each decision
	// (Store.PruneModeration): for as long as the post it was about.
	decisionsKeptFor = removedKeptFor
)

// heldTakenDown is posts.held_reason for a removed post that readers had seen.
// It is not one of holdReasons, which are the content filter's own: a post that
// is rejected keeps the one it had.
const heldTakenDown = "taken_down"

// handleRemovePost takes a post out of sight for whoever holds the key, with its
// thread if it opened one, whether or not anybody reported it.
func (a *App) handleRemovePost(w http.ResponseWriter, r *http.Request) {
	a.decideWithKey(w, r, "removed", a.store.Remove)
}

// handlePutBack puts back a post that was removed, for whoever holds the key.
func (a *App) handlePutBack(w http.ResponseWriter, r *http.Request) {
	a.decideWithKey(w, r, "put_back", a.store.PutBack)
}

// handleModPutBack puts back a post that was removed, for a moderator.
func (a *App) handleModPutBack(w http.ResponseWriter, r *http.Request) {
	a.decideSignedIn(w, r, "put_back", a.store.PutBack)
}

// decision is something the store does about one post for the moderator by, or
// for the moderation key when by is nil.
type decision func(ctx context.Context, board Board, threadNo, postNo int64, by *int64) (Decision, error)

// decideWithKey does what whoever holds the moderation key decided about the
// post a request names, and answers that it is done.
func (a *App) decideWithKey(w http.ResponseWriter, r *http.Request, done string, do decision) {
	if a.authorizeMod(w, r) {
		a.decide(w, r, nil, done, do)
	}
}

// decideSignedIn is decideWithKey for a signed-in moderator.
func (a *App) decideSignedIn(w http.ResponseWriter, r *http.Request, done string, do decision) {
	if mod, ok := a.signedInModerator(w, r); ok {
		a.decide(w, r, &mod.ID, done, do)
	}
}

func (a *App) decide(w http.ResponseWriter, r *http.Request, by *int64, done string, do decision) {
	board, no, ok := a.threadTarget(w, r)
	if !ok {
		return
	}
	post, ok := postNo(w, r.PathValue("post"))
	if !ok {
		return
	}
	decided, err := do(r.Context(), board, no, post, by)
	if err != nil {
		a.fail(w, r, err, "could not decide about the post")
		return
	}
	// Where, as every moderation line says, and never what: the reason it was
	// held or reported for and the post's text stay out of the log. Who is in
	// the moderators' own record (mod_actions), and not here.
	a.log.Info("moderation", "action", decided.Action, "board", board.Slug, "thread", no, "post", post, "op", decided.OP)
	writeJSON(w, http.StatusOK, map[string]any{
		"board":     board.Slug,
		"thread_no": no,
		"post_no":   post,
		done:        true,
	})
}
