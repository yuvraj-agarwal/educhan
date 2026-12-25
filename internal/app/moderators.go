package app

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The volunteer moderators' way in.
//
// A volunteer reads the posts the content rules kept back and decides each one,
// and that is all they can do. Whoever holds the moderation key adds them by
// name and gets a link to send them. The link signs one browser in, once,
// within a day; that browser stays signed in for as long as it is used at least
// every thirty days, or until the volunteer is removed, which ends every
// session of theirs at their next request.
//
// The key and the sign-in are kept apart. The routes under /api/mod/ take the
// sign-in and never the key, everything else takes the key and never the
// sign-in, and a moderator may decide a post only while it is held, which the
// store settles in the transaction that decides it. So the worst a stolen
// session can do is publish or delete posts that are waiting, and the record of
// decisions says which.

const (
	// modCookie holds a signed-in browser's secret. The browser sends it to
	// modCookiePath and nothing else, so a moderator's own posts, and the rest
	// of what they read, go out without it.
	modCookie     = "educhan_mod"
	modCookiePath = "/api/mod"
	// modCookieLife outlasts the session it is for by a day at most. The
	// session's own end is the one that counts.
	modCookieLife = 31 * 24 * time.Hour

	// modHeader goes with every request the moderators' page makes, with any
	// value. See fromModPage.
	modHeader = "X-Educhan-Mod"

	// modSecretBytes is the length of the random secret in a link or a cookie.
	modSecretBytes = 32

	maxModeratorName = 40

	// modQueueLimit is how many held posts a moderator is sent at a time: what
	// a phone can show and a person can read through. The answer says how many
	// there are in all.
	modQueueLimit = 100
	// modRecordLimit is how many decisions the record is read out with.
	modRecordLimit = 500
)

// newModSecret is the secret of a new link or session. It is written in hex
// because a link goes through a chat app: letters and digits are all there is
// of it for the app to format, wrap or cut the address at.
func newModSecret() (string, error) {
	buf := make([]byte, modSecretBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate moderator secret: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

/* With the key: who the moderators are ------------------------------------- */

// handleLinkModerator makes a one-time link for the moderator named, adding
// them if they are new, and answers with it. This is the only time the link can
// be read: the database keeps a hash of it.
func (a *App) handleLinkModerator(w http.ResponseWriter, r *http.Request) {
	if !a.authorizeMod(w, r) {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	name := strings.Join(strings.Fields(normalizeSubject(req.Name)), " ")
	if n := utf8.RuneCountInString(name); n < 1 || n > maxModeratorName {
		writeError(w, http.StatusBadRequest, "name must be 1 to "+strconv.Itoa(maxModeratorName)+" characters")
		return
	}
	secret, err := newModSecret()
	if err != nil {
		a.fail(w, r, err, "could not make a link")
		return
	}
	link, err := a.store.LinkModerator(r.Context(), name, hashToken(secret))
	if err != nil {
		a.fail(w, r, err, "could not add moderator")
		return
	}
	status := http.StatusOK
	if link.New {
		status = http.StatusCreated
		a.log.Info("moderation", "action", "add moderator", "moderator", link.ID)
	}
	scheme := "http"
	if a.requestIsHTTPS(r) {
		scheme = "https"
	}
	writeJSON(w, status, map[string]any{
		"id":   link.ID,
		"name": link.Name,
		"new":  link.New,
		// The secret goes after the "#", the part of an address a browser keeps
		// to itself, so opening the link writes it in nobody's log; and opening
		// it signs nobody in, which takes the page's button, so a chat app that
		// fetches the address for a preview does not use it up.
		"link":       scheme + "://" + r.Host + "/mod#" + secret,
		"expires_at": link.ExpiresAt,
	})
}

func (a *App) handleListModerators(w http.ResponseWriter, r *http.Request) {
	if !a.authorizeMod(w, r) {
		return
	}
	mods, err := a.store.Moderators(r.Context())
	if err != nil {
		a.fail(w, r, err, "could not list moderators")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"moderators": mods})
}

func (a *App) handleRemoveModerator(w http.ResponseWriter, r *http.Request) {
	if !a.authorizeMod(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid moderator id")
		return
	}
	name, err := a.store.RemoveModerator(r.Context(), id)
	if err != nil {
		a.fail(w, r, err, "could not remove moderator")
		return
	}
	a.log.Info("moderation", "action", "remove moderator", "moderator", id)
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "name": name, "removed": true})
}

// handleModActions reads out the record of decisions, newest first.
func (a *App) handleModActions(w http.ResponseWriter, r *http.Request) {
	if !a.authorizeMod(w, r) {
		return
	}
	actions, total, err := a.store.ModActions(r.Context(), modRecordLimit)
	if err != nil {
		a.fail(w, r, err, "could not read the moderators' record")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"actions": actions, "total": total})
}

/* With the sign-in: reading and deciding ----------------------------------- */

// fromModPage reports whether a request carries the header the moderators' page
// puts on its own, writing the refusal itself when it does not. Another site
// can have a moderator's browser send a request here, with a form or an image.
// SameSite=Strict keeps the cookie off it, and this refuses it whatever it
// carries: a page may add a header to a request for another site only when that
// site says so (CORS), and nothing here does.
func fromModPage(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get(modHeader) == "" {
		writeError(w, http.StatusForbidden, "missing "+modHeader+" header")
		return false
	}
	return true
}

// modSession returns the hash of the secret in the request's cookie, or nil
// when there is no cookie, or one that no sign-in ever set.
func modSession(r *http.Request) []byte {
	cookie, err := r.Cookie(modCookie)
	if err != nil || !isHexOfLength(cookie.Value, modSecretBytes) {
		return nil
	}
	return hashToken(cookie.Value)
}

func (a *App) setModCookie(w http.ResponseWriter, r *http.Request, secret string) {
	http.SetCookie(w, &http.Cookie{
		Name:     modCookie,
		Value:    secret,
		Path:     modCookiePath,
		MaxAge:   int(modCookieLife.Seconds()),
		HttpOnly: true,
		Secure:   a.requestIsHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})
}

// signedInModerator returns who the request's browser is signed in as, writing
// the refusal itself when it is nobody: 401, which the page takes for signed
// out, whatever it had on screen.
func (a *App) signedInModerator(w http.ResponseWriter, r *http.Request) (Moderator, bool) {
	if !fromModPage(w, r) {
		return Moderator{}, false
	}
	err := errNotFound
	var (
		mod     Moderator
		renewed bool
	)
	if session := modSession(r); session != nil {
		mod, renewed, err = a.store.ModeratorBySession(r.Context(), session)
	}
	switch {
	case errors.Is(err, errNotFound):
		clearCookie(w, modCookie, modCookiePath)
		writeError(w, http.StatusUnauthorized, "not signed in")
		return Moderator{}, false
	case err != nil:
		a.fail(w, r, err, "could not check the sign-in")
		return Moderator{}, false
	}
	if renewed {
		if cookie, err := r.Cookie(modCookie); err == nil {
			a.setModCookie(w, r, cookie.Value)
		}
	}
	return mod, true
}

// handleModSignIn uses a one-time link up and signs the browser in. Every link
// that does not work gets one answer, whether it was used, has run out or never
// was one.
func (a *App) handleModSignIn(w http.ResponseWriter, r *http.Request) {
	if !fromModPage(w, r) {
		return
	}
	var req struct {
		Link string `json:"link"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	secret, err := newModSecret()
	if err != nil {
		a.fail(w, r, err, "could not sign in")
		return
	}
	err = errNotFound
	var mod Moderator
	if isHexOfLength(req.Link, modSecretBytes) {
		mod, err = a.store.SignInModerator(r.Context(), hashToken(req.Link), hashToken(secret), modSession(r))
	}
	switch {
	case errors.Is(err, errNotFound):
		writeError(w, http.StatusForbidden, "this link has been used or has run out")
		return
	case err != nil:
		a.fail(w, r, err, "could not sign in")
		return
	}
	a.setModCookie(w, r, secret)
	writeJSON(w, http.StatusOK, map[string]any{"moderator": mod.Name})
}

// handleModSignOut ends the browser's session, and is no error without one.
func (a *App) handleModSignOut(w http.ResponseWriter, r *http.Request) {
	if !fromModPage(w, r) {
		return
	}
	if session := modSession(r); session != nil {
		if err := a.store.SignOutModerator(r.Context(), session); err != nil {
			a.fail(w, r, err, "could not sign out")
			return
		}
	}
	clearCookie(w, modCookie, modCookiePath)
	writeJSON(w, http.StatusOK, map[string]any{"signed_out": true})
}

// handleModQueue is the queue of held posts for a signed-in moderator: what
// GET /api/held answers the key, a page of it at a time, with the moderator's
// name.
func (a *App) handleModQueue(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.signedInModerator(w, r)
	if !ok {
		return
	}
	queue, ok := a.heldQueue(w, r, modQueueLimit)
	if !ok {
		return
	}
	queue["moderator"] = mod.Name
	writeJSON(w, http.StatusOK, queue)
}

func (a *App) handleModApprove(w http.ResponseWriter, r *http.Request) {
	if mod, ok := a.signedInModerator(w, r); ok {
		a.approvePost(w, r, &mod.ID)
	}
}

// handleModReject deletes a held post, with its thread if it opened one, and
// its picture's files.
func (a *App) handleModReject(w http.ResponseWriter, r *http.Request) {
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
	rejected, err := a.store.RejectHeld(r.Context(), board, no, post, mod.ID)
	if err != nil {
		a.fail(w, r, err, "could not reject post")
		return
	}
	a.removeBlobs(r.Context(), rejected.Images)
	a.log.Info("moderation", "action", "reject", "board", board.Slug, "thread", no, "post", post,
		"op", rejected.ThreadDeleted)
	writeJSON(w, http.StatusOK, map[string]any{
		"board":     board.Slug,
		"thread_no": no,
		"post_no":   post,
		"rejected":  true,
	})
}
