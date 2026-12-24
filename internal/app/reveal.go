package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/hkdf"
)

/*
The mutual reveal is the one way two people on educhan can stop being anonymous
to each other, and only to each other: both hold a badge, both have posted with
it in the thread, both say they are 18 or over, and neither sees anything until
both have agreed.

It goes: somebody opens the door ("badge holders in this thread may ask me for a
reveal, and we would each show a name"), which the thread can see. Somebody else
asks, sending what they would show, which is sealed and held back. The first
person agrees, sending theirs, and that one step releases both.

What it is built not to be is a way to reach somebody who has not invited it:

  - Nobody can be asked who has not opened the door in that thread.
  - A request carries no message. It says which ID asked, the badge that ID
    already shows, and what both would show.
  - One request per ID to an ID, whatever became of it.
  - A no is not told apart from silence.
  - Nothing goes to anybody who is not looking at the thread: no mail, no
    notification, no list of requests anywhere else.

What each of them typed is sealed to the other's browser (sealReveal), checked
where it can be checked, and never logged. A name is whatever its owner says it
is, and the page says so; an address is theirs, because the badge was issued to
it.
*/

// revealTokenHeader carries the random token a browser makes for one thread's
// reveals, and sends only to that thread's reveal routes. It lets the page look
// at its own requests without the credential travelling for that, and it is
// stored only as its hash.
const revealTokenHeader = "X-Educhan-Reveal"

// What a reveal shows: the same thing from both people.
const (
	revealName    = "name"
	revealAddress = "address"
	revealBoth    = "both"
)

// How the person who asked is told their request stands. There is no word here
// for one that was turned down, on purpose.
const (
	revealWaiting   = "waiting"
	revealNoAnswer  = "no_answer"
	revealWithdrawn = "withdrawn"
)

const (
	// revealAskWindow is how long a request waits for an answer, and
	// revealShowWindow how long both people's details can be fetched once they
	// have agreed. Each runs on to the next midnight, UTC (revealUntil).
	revealAskWindow  = 3 * 24 * time.Hour
	revealShowWindow = 7 * 24 * time.Hour

	// maxRevealNameLen is enough for a full name and too little for a message.
	maxRevealNameLen = 40

	// revealMeterWindow is what the two limits below are counted over.
	// revealStepLimit bounds what one credential opens, asks and agrees to, so
	// that nobody can work through a site asking everybody who is open.
	// revealAddressLimit bounds the wrong addresses it can try: a borrowed
	// credential must not be a way to find out whose it is by guessing.
	revealMeterWindow  = time.Hour
	revealStepLimit    = 20
	revealAddressLimit = 5
)

const revealAdultRequired = "a reveal is only for people aged 18 and over"

// revealsEnabled reports whether the mutual reveal is on for the site. It needs
// verification: without a badge there is nothing to be sure of about the person
// on the other side.
func (a *App) revealsEnabled() bool { return a.cfg.RevealsEnabled && a.verifyEnabled() }

// revealsOffered reports whether a board's threads offer it.
func (a *App) revealsOffered(board Board) bool { return a.revealsEnabled() && board.Reveals }

// openReveals is who in the thread may be asked. A locked or archived thread
// takes no new requests, so nobody in it is open.
func (a *App) openReveals(ctx context.Context, thread Thread) ([]OpenReveal, error) {
	if thread.Locked || thread.ArchivedAt != nil {
		return []OpenReveal{}, nil
	}
	return a.store.OpenReveals(ctx, thread.ID)
}

/* Handlers ----------------------------------------------------------------- */

// revealTerms is what every step that shows somebody something says first.
type revealTerms struct {
	// Adult is the box on the form. It arrives unticked and is refused
	// unticked, like the badge's own.
	Adult bool `json:"adult"`
	// Shows is what the sender was told both of them would show. The server
	// checks it against the other person's own choice, so nobody agrees to one
	// thing and shows another.
	Shows string `json:"shows"`
}

func (t revealTerms) check(w http.ResponseWriter) bool {
	switch {
	case !t.Adult:
		writeError(w, http.StatusForbidden, revealAdultRequired)
		return false
	case t.Shows != revealName && t.Shows != revealAddress && t.Shows != revealBoth:
		writeError(w, http.StatusBadRequest, `shows must be "name", "address" or "both"`)
		return false
	}
	return true
}

// revealDetails is what one person shows the other, as they typed it.
type revealDetails struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

// revealTyped is the part of a request that carries them.
type revealTyped struct {
	revealDetails
	// SupportSeen is the sender going on with a name after being shown where
	// to get help over it, as a post's support_seen is (checkContent).
	SupportSeen bool `json:"support_seen"`
}

// handleRevealState answers the page's question about its own reveals in a
// thread. It takes the token and never the credential, so nothing that merely
// looks at a thread presents one.
func (a *App) handleRevealState(w http.ResponseWriter, r *http.Request) {
	board, no, tokenHash, ok := a.revealRequest(w, r)
	if !ok {
		return
	}
	thread, ok := a.revealThread(w, r, board, no)
	if !ok {
		return
	}
	a.writeRevealState(w, r, thread, tokenHash)
}

// handleRevealOpen lets badge holders in the thread ask the caller for a
// reveal, or changes what they would be shown.
func (a *App) handleRevealOpen(w http.ResponseWriter, r *http.Request) {
	board, no, tokenHash, ok := a.revealRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		revealTerms
		// Key is the public half of the key pair the browser made for this
		// thread: a P-256 point, uncompressed, in base64.
		Key []byte `json:"key"`
	}
	if !decodeJSON(w, r, &req) || !req.check(w) || !validRevealKey(w, req.Key) {
		return
	}
	cred, ok := a.revealStep(w, r)
	if !ok {
		return
	}
	thread, ok := a.revealThread(w, r, board, no)
	if !ok {
		return
	}
	if err := thread.takesNew(); err != nil {
		a.fail(w, r, err, "could not open a reveal")
		return
	}
	err := a.store.OpenReveal(r.Context(), revealParty{
		ThreadID:  thread.ID,
		PosterID:  a.revealPosterID(cred, thread),
		TokenHash: tokenHash,
		PublicKey: req.Key,
	}, req.Shows)
	if err != nil {
		a.failReveal(w, r, err, "could not open a reveal")
		return
	}
	a.writeRevealState(w, r, thread, tokenHash)
}

// handleRevealClose stops new requests. It takes only the token, so somebody
// whose badge has run out can still close the door.
func (a *App) handleRevealClose(w http.ResponseWriter, r *http.Request) {
	a.revealByToken(w, r, false, "could not close the reveal",
		func(ctx context.Context, thread revealThread, tokenHash []byte, _ string) error {
			return a.store.CloseReveal(ctx, thread.ID, tokenHash)
		})
}

// handleRevealAsk asks somebody who is open to a reveal for one. What the
// caller would show travels with the request, sealed to the other person and
// held back until they agree.
func (a *App) handleRevealAsk(w http.ResponseWriter, r *http.Request) {
	board, no, tokenHash, ok := a.revealRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		revealTerms
		revealTyped
		To  string `json:"to"`
		Key []byte `json:"key"`
	}
	if !decodeJSON(w, r, &req) || !req.check(w) || !validRevealKey(w, req.Key) || !validRevealPeer(w, req.To) {
		return
	}
	cred, ok := a.revealStep(w, r)
	if !ok {
		return
	}
	thread, ok := a.revealThread(w, r, board, no)
	if !ok {
		return
	}
	if err := thread.takesNew(); err != nil {
		a.fail(w, r, err, "could not ask for a reveal")
		return
	}
	me := a.revealPosterID(cred, thread)
	if req.To == me {
		writeError(w, http.StatusBadRequest, "that ID is yours")
		return
	}
	details, ok := a.revealShown(w, r, cred, req.Shows, req.revealTyped)
	if !ok {
		return
	}
	err := a.store.AskReveal(r.Context(), revealAsk{
		Asker:     revealParty{ThreadID: thread.ID, PosterID: me, TokenHash: tokenHash, PublicKey: req.Key},
		To:        req.To,
		Shows:     req.Shows,
		ExpiresAt: revealUntil(time.Now(), revealAskWindow),
		Seal: func(publicKey []byte) ([]byte, error) {
			return sealReveal(details, publicKey, revealContext(board.Slug, no, me, req.To))
		},
	})
	if err != nil {
		a.failReveal(w, r, err, "could not ask for a reveal")
		return
	}
	a.writeRevealState(w, r, thread, tokenHash)
}

// handleRevealAgree is the yes, and the only step that shows anybody anything:
// it seals the caller's details to the person who asked and releases both.
func (a *App) handleRevealAgree(w http.ResponseWriter, r *http.Request) {
	board, no, tokenHash, ok := a.revealRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		revealTerms
		revealTyped
		To string `json:"to"`
	}
	if !decodeJSON(w, r, &req) || !req.check(w) || !validRevealPeer(w, req.To) {
		return
	}
	cred, ok := a.revealStep(w, r)
	if !ok {
		return
	}
	thread, ok := a.revealThread(w, r, board, no)
	if !ok {
		return
	}
	details, ok := a.revealShown(w, r, cred, req.Shows, req.revealTyped)
	if !ok {
		return
	}
	me, now := a.revealPosterID(cred, thread), time.Now()
	err := a.store.AgreeReveal(r.Context(), revealAgreement{
		ThreadID:  thread.ID,
		Asked:     me,
		TokenHash: tokenHash,
		From:      req.To,
		Shows:     req.Shows,
		Now:       now,
		ExpiresAt: revealUntil(now, revealShowWindow),
		Seal: func(publicKey []byte) ([]byte, error) {
			return sealReveal(details, publicKey, revealContext(board.Slug, no, me, req.To))
		},
	})
	if err != nil {
		a.failReveal(w, r, err, "could not agree to the reveal")
		return
	}
	a.writeRevealState(w, r, thread, tokenHash)
}

// handleRevealDecline turns a request down. The person who asked is not told.
func (a *App) handleRevealDecline(w http.ResponseWriter, r *http.Request) {
	a.revealByToken(w, r, true, "could not decline the reveal",
		func(ctx context.Context, thread revealThread, tokenHash []byte, to string) error {
			return a.store.DeclineReveal(ctx, thread.ID, tokenHash, to)
		})
}

// handleRevealWithdraw takes back a request nobody has agreed to.
func (a *App) handleRevealWithdraw(w http.ResponseWriter, r *http.Request) {
	a.revealByToken(w, r, true, "could not withdraw the request",
		func(ctx context.Context, thread revealThread, tokenHash []byte, to string) error {
			return a.store.WithdrawReveal(ctx, thread.ID, tokenHash, to)
		})
}

// revealByToken is the shape of the three steps that only ever take something
// back, which need the token and not the credential: a body naming the other
// person when there is one, the step, and the state it leaves.
func (a *App) revealByToken(w http.ResponseWriter, r *http.Request, names bool, failed string,
	step func(ctx context.Context, thread revealThread, tokenHash []byte, to string) error) {
	board, no, tokenHash, ok := a.revealRequest(w, r)
	if !ok {
		return
	}
	var to string
	if names {
		var req struct {
			To string `json:"to"`
		}
		if !decodeJSON(w, r, &req) || !validRevealPeer(w, req.To) {
			return
		}
		to = req.To
	}
	thread, ok := a.revealThread(w, r, board, no)
	if !ok {
		return
	}
	if err := step(r.Context(), thread, tokenHash, to); err != nil {
		a.failReveal(w, r, err, failed)
		return
	}
	a.writeRevealState(w, r, thread, tokenHash)
}

/* Reading a request --------------------------------------------------------- */

// revealRequest reads what every reveal route needs before its body: a board
// that offers the reveal, a thread number, and the caller's token, answering
// for itself when one is missing.
func (a *App) revealRequest(w http.ResponseWriter, r *http.Request) (Board, int64, []byte, bool) {
	board, ok := a.board(w, r)
	if !ok {
		return Board{}, 0, nil, false
	}
	if !a.revealsOffered(board) {
		refuseReveal(w, http.StatusForbidden, "off", "the mutual reveal is not offered here")
		return Board{}, 0, nil, false
	}
	no, ok := threadNo(w, r.PathValue("no"))
	if !ok {
		return Board{}, 0, nil, false
	}
	// The token has the poster key's shape: 16 random bytes, base64url.
	tokens := r.Header.Values(revealTokenHeader)
	if len(tokens) != 1 || !validPosterKey(tokens[0]) {
		writeError(w, http.StatusBadRequest, "invalid reveal token")
		return Board{}, 0, nil, false
	}
	return board, no, hashToken(tokens[0]), true
}

func (a *App) revealThread(w http.ResponseWriter, r *http.Request, board Board, no int64) (revealThread, bool) {
	thread, err := a.store.RevealThread(r.Context(), board, no)
	if err != nil {
		a.fail(w, r, err, "could not load thread")
		return revealThread{}, false
	}
	return thread, true
}

// revealStep checks the credential behind a step that opens, asks or agrees,
// and counts the step against it. It is, with postBadge, the only caller of
// a.credential: the badge is what the other person is relying on, so it is
// checked on the request that relies on it. The count is kept in memory by the
// hash of the credential's id, never by address, and dropped with its hour.
func (a *App) revealStep(w http.ResponseWriter, r *http.Request) (credential, bool) {
	cred, err := a.credential(r.Context(), r)
	switch {
	case errors.Is(err, errNoCredential):
		refuseBadge(w, credentialMissing, "verify an institutional address before using the mutual reveal")
		return credential{}, false
	case errors.Is(err, errCredentialExpired):
		refuseBadge(w, credentialExpired, "your verification has expired, verify again to use the mutual reveal")
		return credential{}, false
	case errors.Is(err, errCredentialRevoked):
		refuseBadge(w, credentialRevoked,
			"this verification is no longer valid, verify again to use the mutual reveal")
		return credential{}, false
	case err != nil:
		a.fail(w, r, err, "could not read verification")
		return credential{}, false
	}
	if wait, ok := a.revealSteps.take(string(hashToken(cred.ID))); !ok {
		tooQuickly(w, "using the mutual reveal", wait)
		return credential{}, false
	}
	return cred, true
}

// revealPosterID is the ID the credential's badged posts carry in the thread.
// It is worked out again here rather than looked up, because nothing the
// server stores says which posts a credential made.
func (a *App) revealPosterID(cred credential, thread revealThread) string {
	return posterID(a.cfg.PosterIDSalt, credentialSource(cred.ID), thread.ID)
}

// validRevealPeer accepts the shape of a poster ID.
func validRevealPeer(w http.ResponseWriter, id string) bool {
	if len(id) == posterIDLen && strings.Trim(id, posterIDAlpha) == "" {
		return true
	}
	writeError(w, http.StatusBadRequest, "to must be a poster ID from this thread")
	return false
}

func validRevealKey(w http.ResponseWriter, key []byte) bool {
	if _, err := ecdh.P256().NewPublicKey(key); err != nil {
		writeError(w, http.StatusBadRequest, "invalid reveal key")
		return false
	}
	return true
}

// revealShown checks what the caller would show against what they agreed to
// show: all of it, nothing beyond it, and an address only if it is the one
// their badge was issued to.
func (a *App) revealShown(w http.ResponseWriter, r *http.Request, cred credential, shows string, in revealTyped) (revealDetails, bool) {
	var out revealDetails
	if shows == revealAddress && in.Name != "" || shows == revealName && in.Address != "" {
		// Dropping it quietly would leave the page believing it had sent more
		// than it was asked for, which is worth finding out about.
		writeError(w, http.StatusBadRequest, "this reveal does not show that")
		return revealDetails{}, false
	}
	if shows != revealAddress {
		name, err := revealNameShown(in.Name)
		if err != nil {
			refuseReveal(w, http.StatusBadRequest, "name", err.Error())
			return revealDetails{}, false
		}
		if !a.revealNameAllowed(w, r, name, in.SupportSeen) {
			return revealDetails{}, false
		}
		out.Name = name
	}
	if shows == revealName {
		return out, true
	}

	addr, err := parseEmail(in.Address)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return revealDetails{}, false
	}
	// A wrong address is counted before the answer is known and handed back
	// if it was right, so guesses sent at once are each counted.
	idHash := hashToken(cred.ID)
	if wait, ok := a.revealAddresses.take(string(idHash)); !ok {
		tooQuickly(w, "trying addresses", wait)
		return revealDetails{}, false
	}
	match, err := a.store.CredentialHasAddress(r.Context(), idHash, a.emailHash(addr.Key))
	if err != nil {
		a.revealAddresses.giveBack(string(idHash))
		a.fail(w, r, err, "could not check the address")
		return revealDetails{}, false
	}
	if !match {
		refuseReveal(w, http.StatusForbidden, "address", "that is not the address your badge was issued to")
		return revealDetails{}, false
	}
	a.revealAddresses.giveBack(string(idHash))
	// The mailbox itself, without any tag it was typed with: the part the
	// badge vouches for.
	out.Address = addr.Key
	return out, true
}

// revealNameAllowed reads a name by the rules every post is read by (filter.go),
// so that the one thing somebody types for one other person to see cannot carry
// what they could not have posted: a way to talk somewhere else, a threat.
// Nobody would read a held name, so what a post would be held for is refused
// here, without saying which rule it was. Crisis language is answered with where
// to get help and never blocks, as in a post: K.M.S. is some people's initials.
// What the rules read is not logged, as for a post. The step was counted before this (revealStep), which is what
// bounds how often one credential has it done.
func (a *App) revealNameAllowed(w http.ResponseWriter, r *http.Request, name string, supportSeen bool) bool {
	verdict, ok := a.readContent(w, r, contentInput{Name: name}, supportSeen)
	if !ok {
		return false
	}
	switch verdict.Outcome {
	case contentPublish:
		return true
	case contentBlock:
		refuseReveal(w, http.StatusUnprocessableEntity, "name", verdict.Message)
	case contentSupport:
		// The page puts where to get help beside this, as it does for a post.
		refuseReveal(w, http.StatusUnprocessableEntity, "support", verdict.Message)
	default:
		refuseReveal(w, http.StatusUnprocessableEntity, "name", "Write only the name you want to show.")
	}
	return false
}

// revealNameShown tidies and checks a name. The rules are loose about whose
// name it could be and strict about what else it could carry: letters of any
// script and the marks names are written with, and no digit or symbol, so it
// cannot hold a phone number, a handle or a link to somewhere else.
func revealNameShown(raw string) (string, error) {
	name := strings.Join(strings.Fields(raw), " ")
	if name == "" {
		return "", errors.New("name is required")
	}
	if utf8.RuneCountInString(name) > maxRevealNameLen {
		return "", fmt.Errorf("name must be at most %d characters", maxRevealNameLen)
	}
	letters := false
	runes := []rune(name)
	for i, r := range runes {
		next := func(n int) rune {
			if i+n < len(runes) {
				return runes[i+n]
			}
			return ' '
		}
		switch {
		case unicode.IsLetter(r):
			letters = true
		case unicode.IsMark(r), r == ' ', r == '-', r == '\'', r == '’',
			// The joiners several scripts need between letters.
			r == '\u200c', r == '\u200d':
		case r == '.' && (next(1) == ' ' || next(1) == '-' ||
			next(2) == '.' && (i == 1 || i > 1 && strings.ContainsRune(" .-", runes[i-2]))):
			// An initial, a "Jr.", "J.-P." or "K.M.S.", not the dot in a link.
		default:
			return "", errors.New("name can hold only letters, spaces, hyphens, apostrophes and full stops after initials")
		}
	}
	if !letters {
		return "", errors.New("name needs at least one letter")
	}
	return name, nil
}

// revealUntil is the end of a window that starts now, moved on to the next
// midnight, UTC, so that the date kept beside a request says which day it was
// made and no more.
func revealUntil(now time.Time, window time.Duration) time.Time {
	const day = 24 * time.Hour
	end := now.UTC().Add(window)
	if midnight := end.Truncate(day); !midnight.Equal(end) {
		return midnight.Add(day)
	}
	return end
}

/* Answering ----------------------------------------------------------------- */

func (a *App) writeRevealState(w http.ResponseWriter, r *http.Request, thread revealThread, tokenHash []byte) {
	state, err := a.store.RevealState(r.Context(), thread.ID, tokenHash, time.Now())
	if err != nil {
		a.failReveal(w, r, err, "could not load reveals")
		return
	}
	writeJSON(w, http.StatusOK, state)
}

// refuseReveal answers a step that cannot go ahead, with the reason in a form
// the page can act on beside the message, as refuseBadge does for a badge.
func refuseReveal(w http.ResponseWriter, status int, reason, msg string) {
	writeJSON(w, status, map[string]any{"error": msg, "reveal": reason})
}

// failReveal puts the store's refusals into words, and hands anything else to
// fail.
func (a *App) failReveal(w http.ResponseWriter, r *http.Request, err error, msg string) {
	switch {
	case errors.Is(err, errNotFound):
		refuseReveal(w, http.StatusNotFound, "unknown", "no reveal here belongs to this browser")
	case errors.Is(err, errRevealNoPost):
		refuseReveal(w, http.StatusForbidden, "no_post", "post in this thread with your badge first")
	case errors.Is(err, errRevealTokenTaken):
		refuseReveal(w, http.StatusConflict, "token", "that reveal token is in use, make another")
	case errors.Is(err, errRevealNotOpen):
		refuseReveal(w, http.StatusConflict, "not_open", "that person is not open to a reveal")
	case errors.Is(err, errRevealChanged):
		refuseReveal(w, http.StatusConflict, "changed", "what you would both show has changed, look again before you go on")
	case errors.Is(err, errRevealAsked):
		refuseReveal(w, http.StatusConflict, "asked", "you have already asked this person")
	case errors.Is(err, errRevealAskedYou):
		refuseReveal(w, http.StatusConflict, "asked_you", "this person has already asked you, answer their request instead")
	case errors.Is(err, errRevealAgreed):
		refuseReveal(w, http.StatusConflict, "agreed", "you have both already agreed")
	case errors.Is(err, errRevealGone):
		refuseReveal(w, http.StatusConflict, "gone", "that request is no longer waiting")
	default:
		a.fail(w, r, err, msg)
	}
}

/* Sealing ------------------------------------------------------------------- */

// revealSealInfo names what the derived key is for, and its version: a change
// to the format below changes it, here and in web/reveal.js.
const revealSealInfo = "educhan reveal v1"

// revealPlainLen is the length every sealed message is padded to before it is
// sealed, so that the length of what is stored says nothing about the name or
// the address in it. It is above the longest the two can come to.
const revealPlainLen = 512

// revealContext is bound into the seal as additional data: whose details these
// are, for whom, and where. A sealed message moved to another row does not
// open.
func revealContext(slug string, no int64, from, to string) []byte {
	return []byte(strings.Join([]string{revealSealInfo, slug, strconv.FormatInt(no, 10), from, to}, "\n"))
}

// sealReveal encrypts details so that only the browser holding the private half
// of publicKey can read them. It is the usual construction: an ephemeral P-256
// key agreed with the recipient's, HKDF-SHA-256 over the result, AES-256-GCM.
// The answer is the ephemeral public key (65 bytes), the nonce (12) and the
// ciphertext.
//
// What it protects is the details at rest: the database, its backups and
// whoever reads either. The server sees them as they arrive, since it has to
// check the address, and drops them once they are sealed; and the page that
// made the key came from the server too. The README says both.
func sealReveal(details revealDetails, publicKey, context []byte) ([]byte, error) {
	plain := new(strings.Builder)
	enc := json.NewEncoder(plain)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(details); err != nil {
		return nil, fmt.Errorf("seal reveal: %w", err)
	}
	if plain.Len() > revealPlainLen {
		return nil, fmt.Errorf("seal reveal: %d bytes do not fit in %d", plain.Len(), revealPlainLen)
	}
	// JSON ignores the spaces the padding adds.
	padded := []byte(plain.String() + strings.Repeat(" ", revealPlainLen-plain.Len()))

	recipient, err := ecdh.P256().NewPublicKey(publicKey)
	if err != nil {
		return nil, fmt.Errorf("seal reveal: %w", err)
	}
	ephemeral, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("seal reveal: %w", err)
	}
	shared, err := ephemeral.ECDH(recipient)
	if err != nil {
		return nil, fmt.Errorf("seal reveal: %w", err)
	}
	sealed := ephemeral.PublicKey().Bytes()
	aead, err := revealAEAD(shared, sealed, publicKey)
	if err != nil {
		return nil, fmt.Errorf("seal reveal: %w", err)
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("seal reveal: %w", err)
	}
	sealed = append(sealed, nonce...)
	return aead.Seal(sealed, nonce, padded, context), nil
}

// revealAEAD derives the cipher from an agreed secret. Both public keys go in
// as the salt, so the key belongs to this pair and no other.
func revealAEAD(shared, ephemeral, recipient []byte) (cipher.AEAD, error) {
	salt := append(append([]byte{}, ephemeral...), recipient...)
	key := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, shared, salt, []byte(revealSealInfo)), key); err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

/* Limits -------------------------------------------------------------------- */

// actionMeter allows each key so many actions in a window, in memory and per
// process like the cooldowns, and forgets a window's keys once it is over.
type actionMeter struct {
	limit  int
	window time.Duration
	now    func() time.Time

	mu     sync.Mutex
	counts map[string]actionCount
}

type actionCount struct {
	window int64
	n      int
}

func newActionMeter(limit int, window time.Duration) *actionMeter {
	return &actionMeter{limit: limit, window: window, now: time.Now, counts: map[string]actionCount{}}
}

// take counts one action for key, or answers how long until it may act again.
func (m *actionMeter) take(key string) (retryAfter time.Duration, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	window := now.UnixNano() / int64(m.window)
	c := m.counts[key]
	if c.window != window {
		c = actionCount{window: window}
	}
	if c.n >= m.limit {
		return time.Duration((window+1)*int64(m.window) - now.UnixNano()), false
	}
	c.n++
	m.counts[key] = c
	return 0, true
}

// giveBack takes one action off key's count, for one that turned out not to be
// the kind the meter limits.
func (m *actionMeter) giveBack(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c, ok := m.counts[key]; ok && c.n > 0 {
		c.n--
		m.counts[key] = c
	}
}

// sweepExpired drops the counts of windows that have ended, for the cooldown
// sweep.
func (m *actionMeter) sweepExpired() {
	m.mu.Lock()
	defer m.mu.Unlock()
	window := m.now().UnixNano() / int64(m.window)
	for key, c := range m.counts {
		if c.window != window {
			delete(m.counts, key)
		}
	}
}
