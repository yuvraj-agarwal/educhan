package app

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// maxRequestBytes caps a request body well above the largest legal post so a
// malformed or hostile client cannot stream indefinitely.
const maxRequestBytes = 64 << 10

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := a.store.Ping(r.Context()); err != nil {
		a.log.Error("health check failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleSite reports the server's posting settings: whether images are
// accepted, how large one may be, whether posting needs the captcha, and
// whether the mutual reveal is on. It answers every caller the same way and
// reads nothing from the request, so it says nothing about who is asking, and
// asking tells the server nothing either.
func (a *App) handleSite(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, Site{
		Uploads:        a.cfg.UploadsEnabled,
		MaxUploadBytes: a.cfg.MaxUploadBytes,
		Captcha:        a.captchaEnabled(),
		Reveals:        a.revealsEnabled(),
	})
}

// handleListBoards lists the boards about a subject and, apart from them, the
// universities' communities there are, in the checked list's order.
func (a *App) handleListBoards(w http.ResponseWriter, r *http.Request) {
	all, err := a.store.Boards(r.Context())
	if err != nil {
		a.fail(w, r, err, "could not list boards")
		return
	}
	boards, communities := []Board{}, []Board{}
	for _, board := range all {
		board, err := asReadersSeeIt(board)
		switch {
		case err != nil:
			// A community that is off.
		case board.Community != nil:
			communities = append(communities, board)
		default:
			boards = append(boards, board)
		}
	}
	place := func(board Board) int {
		return slices.IndexFunc(universities, func(u university) bool { return communityPrefix+u.Name == board.Slug })
	}
	slices.SortFunc(communities, func(a, b Board) int { return place(a) - place(b) })
	writeJSON(w, http.StatusOK, map[string]any{"boards": boards, "communities": communities})
}

func (a *App) handleGetBoard(w http.ResponseWriter, r *http.Request) {
	board, ok := a.board(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, board)
}

func (a *App) handleIndex(w http.ResponseWriter, r *http.Request) {
	board, ok := a.board(w, r)
	if !ok {
		return
	}
	page, err := pageParam(r.URL.Query().Get("page"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	index, err := a.store.Index(r.Context(), board, page)
	if err != nil {
		a.fail(w, r, err, "could not list threads")
		return
	}
	writeJSON(w, http.StatusOK, index)
}

func (a *App) handleCatalog(w http.ResponseWriter, r *http.Request) {
	board, ok := a.board(w, r)
	if !ok {
		return
	}
	catalog, err := a.store.Catalog(r.Context(), board)
	if err != nil {
		a.fail(w, r, err, "could not load catalog")
		return
	}
	writeJSON(w, http.StatusOK, catalog)
}

func (a *App) handleArchive(w http.ResponseWriter, r *http.Request) {
	board, ok := a.board(w, r)
	if !ok {
		return
	}
	archive, err := a.store.Archive(r.Context(), board)
	if err != nil {
		a.fail(w, r, err, "could not load archive")
		return
	}
	writeJSON(w, http.StatusOK, archive)
}

func (a *App) handleGetThread(w http.ResponseWriter, r *http.Request) {
	board, ok := a.board(w, r)
	if !ok {
		return
	}
	no, ok := threadNo(w, r.PathValue("no"))
	if !ok {
		return
	}
	a.writeThread(w, r, board, no)
}

// handleResolvePost answers which thread a post is in. A post link names only
// a board and a number, as >>>/meta/123 in a post's text does, so the UI asks
// here before it can open the thread at that post. A post in an archived
// thread resolves like any other, because the thread still loads.
func (a *App) handleResolvePost(w http.ResponseWriter, r *http.Request) {
	board, ok := a.board(w, r)
	if !ok {
		return
	}
	no, ok := postNo(w, r.PathValue("no"))
	if !ok {
		return
	}
	threadNo, err := a.store.PostThreadNo(r.Context(), board, no)
	if err != nil {
		a.fail(w, r, err, "could not look up post")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"board":     board.Slug,
		"no":        no,
		"thread_no": threadNo,
	})
}

// handleGetThreadByID serves the primary-key thread route, which predates
// per-board thread numbers.
func (a *App) handleGetThreadByID(w http.ResponseWriter, r *http.Request) {
	board, no, ok := a.resolveThreadID(w, r)
	if !ok {
		return
	}
	a.writeThread(w, r, board, no)
}

func (a *App) writeThread(w http.ResponseWriter, r *http.Request, board Board, no int64) {
	detail, err := a.store.Thread(r.Context(), board, no)
	if err != nil {
		a.fail(w, r, err, "could not load thread")
		return
	}
	if a.revealsOffered(board) {
		// Part of the thread rather than a request of its own, which only
		// browsers with a badge would have a reason to make: every reader asks
		// for the same thing, so nothing in the request says who holds one.
		open, err := a.openReveals(r.Context(), detail.Thread)
		if err != nil {
			a.fail(w, r, err, "could not load thread")
			return
		}
		detail.Reveal = &ThreadReveal{Open: open}
	}
	writeJSON(w, http.StatusOK, detail)
}

type createThreadRequest struct {
	Subject string `json:"subject"`
	Name    string `json:"name"`
	Body    string `json:"body"`
	// Badge asks for the poster's verified institution to be shown on the post.
	Badge bool `json:"badge"`
	// Spoiler asks for the attached image to be hidden until it is clicked. A
	// JSON post carries no image, so it is accepted and has nothing to apply to.
	Spoiler bool `json:"spoiler"`
	// SupportSeen is the poster sending a post again after the support screen
	// it was refused with; see checkContent.
	SupportSeen bool `json:"support_seen"`
	// Captcha is the answer to a captcha challenge, when the captcha is on and
	// the post is not badged.
	Captcha string `json:"captcha"`
}

func (r *createThreadRequest) submission() submission {
	return submission{Subject: r.Subject, Name: r.Name, Body: r.Body, Badge: r.Badge, Spoiler: r.Spoiler,
		SupportSeen: r.SupportSeen, Captcha: r.Captcha}
}

func (a *App) handleCreateThread(w http.ResponseWriter, r *http.Request) {
	board, ok := a.board(w, r)
	if !ok || !takesPosts(w, board) {
		return
	}
	// A header, so a malformed one is refused before the body is read.
	key, ok := posterKey(w, r)
	if !ok {
		return
	}

	sub, ok := a.parseSubmission(w, r, &createThreadRequest{})
	if !ok {
		return
	}
	body, ok := postBody(w, sub.Body, sub.Upload != nil)
	if !ok {
		return
	}
	subject, ok := postSubject(w, sub.Subject)
	if !ok {
		return
	}
	// Resolved before flood control, so a post refused for wanting a badge it
	// cannot have does not also cost the poster a cooldown.
	badge, ok := a.postBadge(w, r, sub.Badge)
	if !ok {
		return
	}
	// The last of the request's own checks, so a post without a good answer
	// costs no cooldown. A badged post is exempt: the badge skips the captcha.
	ticket, ok := a.checkCaptcha(w, r, sub.Captcha, badge.Label != "")
	if !ok {
		return
	}
	// Flood control in two halves around the content rules and the spend. A
	// post the first half refuses is told so before it is read, with its answer
	// unspent. So is a post the rules send back, to have something taken out or
	// to be shown the support screen: it keeps its answer, starts no cooldown
	// and leaves no file behind, only a count against the client's refusal
	// budget. The answer is spent before the image is processed, and the
	// cooldowns start only once it is, so a post refused as used, racing
	// another that carried the same answer, starts none: one answer cannot be
	// sent to many boards at once to hold them all. A post the rules hold goes
	// on as one they pass, spending its answer and starting its cooldowns. The
	// second half checks the cooldowns again as it starts them, in one step,
	// so of a burst of posts from one address needing the same cooldown (new
	// threads on this board, or images anywhere) that all passed the first, at
	// most one goes ahead, and a post is refused there only for a cooldown one
	// that went ahead started. It can be none, when another post from the
	// address went ahead first with a cooldown each of them also needs.
	clientKey := clientIP(r, a.cfg.TrustedProxyHops)
	cooldowns := a.postCooldowns(a.threadLimiter, board, clientKey, sub.Upload != nil)
	if !a.notCoolingDown(w, cooldowns) {
		return
	}
	verdict, ok := a.refuseContent(w, r, clientKey,
		contentInput{Subject: subject, Name: displayedName(sub.Name), Body: body}, sub.SupportSeen)
	if !ok {
		return
	}
	if !a.spendCaptcha(w, r, ticket) {
		return
	}
	if !a.allow(w, cooldowns) {
		return
	}

	img, err := a.storeUpload(r.Context(), board.Slug, sub.Upload)
	if err != nil {
		a.rejectUpload(w, r, err)
		return
	}

	post, err := a.store.CreateThread(r.Context(), NewThread{
		Board:      board,
		Subject:    subject,
		Identity:   parseIdentity(sub.Name, a.cfg.PosterIDSalt),
		Body:       body,
		PosterID:   a.posterIDFunc(posterSourceFor(badge, key, clientKey)),
		Badge:      badge.Label,
		Attachment: attachmentInput(sub, img),
		Hold:       verdict.Hold,
	})
	if err != nil {
		a.discardUpload(img)
		a.fail(w, r, err, "could not create thread")
		return
	}
	if verdict.Hold != "" {
		writeJSON(w, http.StatusAccepted, heldResponse(board, 0))
		return
	}
	writeJSON(w, http.StatusCreated, newPostResponse(board, post))
}

type createPostRequest struct {
	Name string `json:"name"`
	Body string `json:"body"`
	// Sage replies without bumping the thread.
	Sage bool `json:"sage"`
	// Badge asks for the poster's verified institution to be shown on the post.
	Badge bool `json:"badge"`
	// Spoiler asks for the attached image to be hidden until it is clicked.
	Spoiler bool `json:"spoiler"`
	// SupportSeen is the poster sending a post again after the support screen
	// it was refused with; see checkContent.
	SupportSeen bool `json:"support_seen"`
	// Captcha is the answer to a captcha challenge, as on a new thread.
	Captcha string `json:"captcha"`
}

func (r *createPostRequest) submission() submission {
	return submission{Name: r.Name, Body: r.Body, Sage: r.Sage, Badge: r.Badge, Spoiler: r.Spoiler,
		SupportSeen: r.SupportSeen, Captcha: r.Captcha}
}

func (a *App) handleCreatePost(w http.ResponseWriter, r *http.Request) {
	board, ok := a.board(w, r)
	if !ok {
		return
	}
	no, ok := threadNo(w, r.PathValue("no"))
	if !ok {
		return
	}
	a.createPost(w, r, board, no)
}

// handleCreatePostByThreadID serves the primary-key reply route, which predates
// per-board thread numbers.
func (a *App) handleCreatePostByThreadID(w http.ResponseWriter, r *http.Request) {
	board, no, ok := a.resolveThreadID(w, r)
	if !ok {
		return
	}
	a.createPost(w, r, board, no)
}

func (a *App) createPost(w http.ResponseWriter, r *http.Request, board Board, no int64) {
	if !takesPosts(w, board) {
		return
	}
	// A header, so a malformed one is refused before the body is read.
	key, ok := posterKey(w, r)
	if !ok {
		return
	}
	sub, ok := a.parseSubmission(w, r, &createPostRequest{})
	if !ok {
		return
	}
	body, ok := postBody(w, sub.Body, sub.Upload != nil)
	if !ok {
		return
	}
	badge, ok := a.postBadge(w, r, sub.Badge)
	if !ok {
		return
	}
	// A reply the thread would refuse anyway — gone, archived, locked, or an
	// image for a thread at its cap — is turned away here, before flood
	// control starts a cooldown for it and before its upload is stored. The
	// poster told to send the text on its own can then do so at once. This
	// read takes no lock: CreateReply checks again under the board's row, and
	// that is the check that holds when replies race for the last slot.
	if err := a.store.ReplyRefusal(r.Context(), board, no, sub.Upload != nil); err != nil {
		a.fail(w, r, err, "could not add post")
		return
	}
	// As for a thread: checked before flood control, and spent between its
	// two halves.
	ticket, ok := a.checkCaptcha(w, r, sub.Captcha, badge.Label != "")
	if !ok {
		return
	}
	clientKey := clientIP(r, a.cfg.TrustedProxyHops)
	cooldowns := a.postCooldowns(a.postLimiter, board, clientKey, sub.Upload != nil)
	if !a.notCoolingDown(w, cooldowns) {
		return
	}
	verdict, ok := a.refuseContent(w, r, clientKey, contentInput{Name: displayedName(sub.Name), Body: body}, sub.SupportSeen)
	if !ok {
		return
	}
	if !a.spendCaptcha(w, r, ticket) {
		return
	}
	if !a.allow(w, cooldowns) {
		return
	}

	img, err := a.storeUpload(r.Context(), board.Slug, sub.Upload)
	if err != nil {
		a.rejectUpload(w, r, err)
		return
	}

	post, err := a.store.CreateReply(r.Context(), NewReply{
		Board:      board,
		ThreadNo:   no,
		Identity:   parseIdentity(sub.Name, a.cfg.PosterIDSalt),
		Body:       body,
		Sage:       sub.Sage,
		PosterID:   a.posterIDFunc(posterSourceFor(badge, key, clientKey)),
		Badge:      badge.Label,
		Attachment: attachmentInput(sub, img),
		Hold:       verdict.Hold,
	})
	if err != nil {
		a.discardUpload(img)
		a.fail(w, r, err, "could not add post")
		return
	}
	if verdict.Hold != "" {
		writeJSON(w, http.StatusAccepted, heldResponse(board, no))
		return
	}
	writeJSON(w, http.StatusCreated, newPostResponse(board, post))
}

// refuseContent applies the content rules to a post (filter.go). A block or a
// support refusal is answered here with 422, and nothing about the post is
// logged: not its text, not what matched. Otherwise it reports the verdict,
// whose Hold is set when the post is to be stored held.
//
// Each refusal counts against the client's refusal budget, and a client that
// has spent it is answered 429 without its post being checked, because a
// refusal costs no cooldown and checking is the expensive part of turning a
// post away. The budget is keyed on the client address for the reason the
// cooldowns are (postCooldowns), and counts across every board.
//
// A post waits for a free reader before any of it is read (postReaders), and a
// client that goes away while it waits gives up its place. The budget is asked
// again when its turn comes, and a refusal is counted before its reader takes
// another post, so posts sent all at once are not all checked: once the budget
// is spent, the ones still waiting are turned away unread.
func (a *App) refuseContent(w http.ResponseWriter, r *http.Request, clientKey string, in contentInput, supportSeen bool) (contentVerdict, bool) {
	if wait := a.refusals.peek(clientKey); wait > 0 {
		tooQuickly(w, "posting", wait)
		return contentVerdict{}, false
	}
	release, ok := a.waitForReader(w, r)
	if !ok {
		return contentVerdict{}, false
	}
	verdict, wait := func() (contentVerdict, time.Duration) {
		defer release()
		if wait := a.refusals.peek(clientKey); wait > 0 {
			return contentVerdict{}, wait
		}
		verdict := checkContent(in, supportSeen)
		if verdict.Outcome == contentBlock || verdict.Outcome == contentSupport {
			a.refusals.record(clientKey)
		}
		return verdict, 0
	}()
	if wait > 0 {
		tooQuickly(w, "posting", wait)
		return contentVerdict{}, false
	}
	switch verdict.Outcome {
	case contentBlock:
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error":      verdict.Message,
			"outcome":    "block",
			"rule":       verdict.Rule,
			"field":      verdict.Field,
			"match":      verdict.Match,
			"occurrence": verdict.Occurrence,
		})
		return verdict, false
	case contentSupport:
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error":   verdict.Message,
			"outcome": "support",
		})
		return verdict, false
	}
	return verdict, true
}

// readContent reads the name typed into a mutual reveal by the same rules
// (revealNameAllowed), waiting its turn among the posts, and reports the
// verdict, answering only for a client that went away.
func (a *App) readContent(w http.ResponseWriter, r *http.Request, in contentInput, supportSeen bool) (contentVerdict, bool) {
	release, ok := a.waitForReader(w, r)
	if !ok {
		return contentVerdict{}, false
	}
	defer release()
	return checkContent(in, supportSeen), true
}

// waitForReader waits for one of postReaders and returns what gives it back,
// answering for a client that goes away while it waits.
func (a *App) waitForReader(w http.ResponseWriter, r *http.Request) (release func(), ok bool) {
	select {
	case postReaders <- struct{}{}:
		return func() { <-postReaders }, true
	case <-r.Context().Done():
		a.fail(w, r, r.Context().Err(), "could not check the post")
		return nil, false
	}
}

// postReaders is how many posts the content rules read at once. Reading is work
// for the processor alone, so reading more posts at a time than there are
// processors finishes none of them sooner, and a post being read takes memory,
// up to about 5 MB. One instance is sent as many as 80 posts at once
// (containerConcurrency in deploy/cloudrun/service.yaml), and while a server is
// still planning the rules every one of them would be kept waiting half read,
// with more memory between them than a small instance has.
var postReaders = make(chan struct{}, runtime.GOMAXPROCS(0))

// heldResponse is the acknowledgement for a held post: that it was received
// and is waiting, and where. It says nothing of why, and gives no post number,
// because the post is not anywhere a number could lead to until it is
// approved. threadNo is the thread a reply was for, and 0 for a new thread.
func heldResponse(board Board, threadNo int64) map[string]any {
	resp := map[string]any{"held": true, "board": board.Slug}
	if threadNo != 0 {
		resp["thread_no"] = threadNo
	}
	return resp
}

// newPostResponse is the acknowledgement for a created post. It carries the
// board and thread the client should navigate to.
func newPostResponse(board Board, post Post) map[string]any {
	return map[string]any{
		"board":      board.Slug,
		"no":         post.No,
		"thread_no":  post.ThreadNo,
		"created_at": post.CreatedAt,
	}
}

// posterIDFunc defers the poster ID until the store knows the thread's ID,
// which a new thread does not have until its row is inserted.
func (a *App) posterIDFunc(source posterSource) func(int64) string {
	return func(threadID int64) string {
		return posterID(a.cfg.PosterIDSalt, source, threadID)
	}
}

// board resolves the {slug} path value for a reader, writing the error response
// itself when there is no such board for them.
func (a *App) board(w http.ResponseWriter, r *http.Request) (Board, bool) {
	board, err := a.publicBoard(r.Context(), r.PathValue("slug"))
	if err != nil {
		a.fail(w, r, err, "could not look up board")
		return Board{}, false
	}
	return board, true
}

func (a *App) resolveThreadID(w http.ResponseWriter, r *http.Request) (Board, int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid thread id")
		return Board{}, 0, false
	}
	board, no, err := a.store.ThreadByID(r.Context(), id)
	if err == nil {
		board, err = asReadersSeeIt(board)
	}
	if err != nil {
		a.fail(w, r, err, "could not look up thread")
		return Board{}, 0, false
	}
	return board, no, true
}

// postCooldowns is the flood control a submission has to clear: the cooldown
// for the kind of post being made, plus the upload cooldown when it carries an
// image.
//
// Posting is limited per board, so one client can keep a conversation going on
// two boards at once, which is how an imageboard is meant to be read. Uploads
// are limited across the whole server instead, because decoding, thumbnailing,
// and storing an image costs the same wherever the post lands.
//
// Both are keyed on the client address even when the poster ID comes from a
// poster key. The key is chosen by the client, so a limit keyed on it would be
// one any client could step around by sending a new key with every post.
func (a *App) postCooldowns(limiter *cooldownLimiter, board Board, clientKey string, hasUpload bool) []cooldown {
	cooldowns := []cooldown{{limiter: limiter, key: board.Slug + "|" + clientKey}}
	if hasUpload {
		cooldowns = append(cooldowns, cooldown{limiter: a.uploadLimiter, key: clientKey})
	}
	return cooldowns
}

// notCoolingDown answers 429 for a post that flood control would refuse,
// starting nothing: the first half of flood control. It runs before the
// content rules read the post, so a client in a cooldown learns that and
// nothing else: its post is not checked, and cannot be sent back or held,
// until the cooldown has passed. It runs before the post's answer is spent,
// too. allow is the second half, once it is.
func (a *App) notCoolingDown(w http.ResponseWriter, cooldowns []cooldown) bool {
	return a.waitedOut(w, "posting", cooldowns)
}

// waitedOut is notCoolingDown for anything else that is rate limited; action
// names what was refused, so a 429 from verification does not talk about
// posting.
func (a *App) waitedOut(w http.ResponseWriter, action string, cooldowns []cooldown) bool {
	if wait := longestWait(cooldowns...); wait > 0 {
		tooQuickly(w, action, wait)
		return false
	}
	return true
}

// allow applies posting flood control and starts its cooldowns, answering 429
// with a Retry-After when the caller must wait: the second half, which checks
// again because another post from the same address may have gone ahead since
// the first. Only a client racing itself meets a refusal here. A post refused
// here that carried an answer has spent it, and the refusal says so
// (Educhan-Captcha: spent), so the page solves the next one while the post's
// form is on screen and the browser not forgotten since the press; a badged
// post, or any post with the captcha off, had none to spend, and its refusal
// says nothing about one.
func (a *App) allow(w http.ResponseWriter, cooldowns []cooldown) bool {
	return a.allowAction(w, "posting", cooldowns)
}

// allowAction is allow for anything else that is rate limited; action names
// what was refused, so a 429 from verification does not talk about posting.
// A code request's second check can also meet a cooldown that a request for
// the same email address started meanwhile, from any client.
func (a *App) allowAction(w http.ResponseWriter, action string, cooldowns []cooldown) bool {
	wait, ok := allowAll(cooldowns...)
	if !ok {
		tooQuickly(w, action, wait)
	}
	return ok
}

// tooQuickly answers an action flood control refused: 429, with how long to
// wait in a Retry-After and in the body.
func tooQuickly(w http.ResponseWriter, action string, wait time.Duration) {
	seconds := int(math.Ceil(wait.Seconds()))
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	writeJSON(w, http.StatusTooManyRequests, map[string]any{
		"error":       action + " too quickly, wait " + strconv.Itoa(seconds) + "s",
		"retry_after": seconds,
	})
}

// fail maps a store error onto an HTTP response, logging only the unexpected
// ones.
func (a *App) fail(w http.ResponseWriter, r *http.Request, err error, msg string) {
	switch {
	case errors.Is(err, errNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, errThreadLocked):
		writeError(w, http.StatusForbidden, "thread is locked")
	case errors.Is(err, errThreadArchived):
		writeError(w, http.StatusForbidden, "thread is archived")
	case errors.Is(err, errImageLimit):
		writeError(w, http.StatusForbidden, "image limit reached")
	case errors.Is(err, errNotHeld):
		writeError(w, http.StatusConflict, "post is not held")
	case errors.Is(err, errNotReported):
		writeError(w, http.StatusConflict, "post has no report waiting")
	case errors.Is(err, errRemoved):
		writeError(w, http.StatusConflict, "post is already removed")
	case errors.Is(err, errNotRemoved):
		writeError(w, http.StatusConflict, "post is not removed")
	case errors.Is(err, errLegalHold):
		writeError(w, http.StatusConflict, "post is under a legal hold")
	case errors.Is(err, context.Canceled), errors.Is(r.Context().Err(), context.Canceled):
		// The client went away; there is nobody left to answer.
	default:
		a.log.Error(msg, "error", err, "method", r.Method, "path", r.URL.Path)
		writeError(w, http.StatusInternalServerError, msg)
	}
}

// postBody applies the shared body rules. A post may omit text only when it
// carries an image.
func postBody(w http.ResponseWriter, raw string, hasAttachment bool) (string, bool) {
	body := normalizeBody(raw)
	switch {
	case body == "" && !hasAttachment:
		writeError(w, http.StatusBadRequest, "body is required")
		return "", false
	case utf8.RuneCountInString(body) > maxBodyLen:
		writeError(w, http.StatusBadRequest, "body must be at most "+strconv.Itoa(maxBodyLen)+" characters")
		return "", false
	case countLines(body) > maxBodyLines:
		writeError(w, http.StatusBadRequest, "body must be at most "+strconv.Itoa(maxBodyLines)+" lines")
		return "", false
	}
	return body, true
}

func postSubject(w http.ResponseWriter, raw string) (string, bool) {
	subject := normalizeSubject(raw)
	if utf8.RuneCountInString(subject) > maxSubjectLen {
		writeError(w, http.StatusBadRequest, "subject must be at most "+strconv.Itoa(maxSubjectLen)+" characters")
		return "", false
	}
	return subject, true
}

func pageParam(raw string) (int, error) {
	if raw == "" {
		return 1, nil
	}
	page, err := strconv.Atoi(raw)
	if err != nil || page < 1 {
		return 0, errors.New("page must be a positive integer")
	}
	return page, nil
}

func threadNo(w http.ResponseWriter, raw string) (int64, bool) {
	no, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || no <= 0 {
		writeError(w, http.StatusBadRequest, "invalid thread number")
		return 0, false
	}
	return no, true
}

func postNo(w http.ResponseWriter, raw string) (int64, bool) {
	no, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || no <= 0 {
		writeError(w, http.StatusBadRequest, "invalid post number")
		return 0, false
	}
	return no, true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if ct := r.Header.Get("Content-Type"); ct != "" {
		if mediaType, _, _ := strings.Cut(ct, ";"); strings.TrimSpace(mediaType) != "application/json" {
			writeError(w, http.StatusUnsupportedMediaType, "expected application/json")
			return false
		}
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		// The unknown-field error names the offending field, which is worth
		// passing on; other decoder errors can leak input internals.
		if msg := err.Error(); strings.HasPrefix(msg, "json: unknown field ") {
			writeError(w, http.StatusBadRequest, "unknown field "+strings.TrimPrefix(msg, "json: unknown field "))
			return false
		}
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
