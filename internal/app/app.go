package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yuvraj-agarwal/educhan/internal/mailer"
	"github.com/yuvraj-agarwal/educhan/internal/media"
)

// App wires together configuration, the store, the media store, and the HTTP
// handlers.
type App struct {
	cfg   Config
	log   *slog.Logger
	pool  *pgxpool.Pool
	store *Store
	media media.Store
	// domains and sender back institutional verification: which addresses count
	// as academic, and how a code reaches one.
	domains *domainAllowlist
	sender  mailer.Sender

	threadLimiter *cooldownLimiter
	postLimiter   *cooldownLimiter
	uploadLimiter *cooldownLimiter
	verifyLimiter *cooldownLimiter
	reportLimiter *cooldownLimiter
	// revealSteps counts the steps each credential takes in mutual reveals.
	revealSteps *actionMeter
	// refusals counts the posts the content rules sent back to each client.
	refusals *refusalBudget
	// requestLimiter bounds how much each client asks for, reading included.
	requestLimiter *requestLimiter
	// captcha issues and checks the captcha's puzzles; nil when the captcha is
	// off. captchaMeter counts each address's challenges, to make them harder
	// for an address asking fast.
	captcha      captchaVerifier
	captchaMeter *captchaMeter
	// cooldownSweep drops the expired entries of the limiters, the refusal
	// budget and the meters, which are client addresses and, for revealSteps,
	// hashes of credentials' ids: on a timer, and before a request when the
	// timer has fallen behind. stopCooldownSweep stops the timer; Close calls
	// it.
	cooldownSweep     *cooldownSweep
	stopCooldownSweep func()

	// schemaAhead lists the migrations the database has and this binary does
	// not: a newer release migrated it. The sweeper refuses to run on one.
	schemaAhead []int
}

// New connects to Postgres, verifies connectivity, applies pending migrations,
// and prepares the media store. ctx bounds all of it. A step that waits on
// something ends when ctx does, but for the two answers migrate waits for
// whatever the stop (a migration's COMMIT, and the migrations' lock given back,
// both until migrateAnswerTimeout after ctx ends at most), the read of the
// domain file, which ctx does not cut short though it can wait, on a slow mount
// say, and a Cloud Storage client's credentials, found and asked for the bucket
// check's token on the auth library's terms (media.NewGCSStore). So New looks
// at ctx after migrate and after the domain file, and after the media store
// too, for one that answers just as ctx ends. A stop, or a bound, that ends ctx
// while New runs ends New, with what it opened closed and ctx's error as its
// own.
func New(ctx context.Context, cfg Config, log *slog.Logger) (*App, error) {
	if err := checkMailer(cfg); err != nil {
		return nil, err
	}
	if err := checkCaptchaSecret(cfg); err != nil {
		return nil, err
	}
	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	if cfg.DBMaxConns > 0 {
		poolCfg.MaxConns = cfg.DBMaxConns
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	schemaAhead, err := migrate(ctx, pool, log)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	blobs, err := newMediaStore(ctx, cfg)
	if err == nil && ctx.Err() != nil {
		closeMediaStore(blobs, log)
		err = ctx.Err()
	}
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("prepare media store: %w", err)
	}
	// Parsed whether or not verification is switched on: a domain file that
	// does not load is a configuration mistake worth hearing about at startup
	// rather than the first time somebody tries to verify.
	domains, err := loadDomainAllowlist(cfg.VerifyDomainsFile)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		pool.Close()
		closeMediaStore(blobs, log)
		return nil, fmt.Errorf("load verification domains: %w", err)
	}

	sender := cfg.Sender
	if sender == nil {
		sender = mailer.NewDev(os.Stdout)
	}
	a := &App{
		cfg:            cfg,
		log:            log,
		pool:           pool,
		store:          NewStore(pool),
		media:          blobs,
		domains:        domains,
		sender:         sender,
		threadLimiter:  newCooldownLimiter(cfg.ThreadCooldown),
		postLimiter:    newCooldownLimiter(cfg.PostCooldown),
		uploadLimiter:  newCooldownLimiter(cfg.UploadCooldown),
		verifyLimiter:  newCooldownLimiter(cfg.VerifyCooldown),
		reportLimiter:  newCooldownLimiter(cfg.ReportCooldown),
		revealSteps:    newActionMeter(revealStepLimit, revealMeterWindow),
		refusals:       newRefusalBudget(cfg.RefusalLimit, refusalWindow),
		requestLimiter: newRequestLimiter(cfg.RequestLimit, log),
		captcha:        newCaptcha(cfg),
		captchaMeter:   newCaptchaMeter(),
		schemaAhead:    schemaAhead,
	}
	every := cfg.cooldownSweepEvery
	if every <= 0 {
		every = cooldownSweepInterval
	}
	a.cooldownSweep = newCooldownSweep(every,
		a.threadLimiter, a.postLimiter, a.uploadLimiter, a.verifyLimiter, a.reportLimiter,
		a.revealSteps, a.refusals, a.captchaMeter, a.requestLimiter)
	a.stopCooldownSweep = a.cooldownSweep.start()
	return a, nil
}

// WarnServingSettings logs the settings a web server is missing or should not
// have: the salt that keeps poster IDs stable across restarts, the moderation
// key, verification, the development mail sender and the captcha secret. It is
// the serving path's to call, not New's, because the sweeper builds an App too
// and runs without any of them by design; warnings about a server it is not
// running would only teach an operator to give it secrets it does not need.
func (a *App) WarnServingSettings() {
	if a.cfg.PosterIDSaltEphemeral {
		a.log.Warn("EDUCHAN_POSTER_ID_SALT is unset; poster IDs and secure tripcodes will change on restart")
	}
	if a.cfg.ModKey == "" {
		a.log.Warn("EDUCHAN_MOD_KEY is unset; moderation endpoints will refuse every request")
	}
	switch {
	case a.cfg.VerifySecret == "":
		a.log.Warn("EDUCHAN_VERIFY_SECRET is unset; institutional verification is disabled")
	case a.cfg.Sender == nil:
		a.log.Warn("EDUCHAN_MAIL_DEV is set; verification codes are printed to stdout with their address")
	}
	if a.cfg.RevealsEnabled && !a.verifyEnabled() {
		a.log.Warn("EDUCHAN_REVEALS_ENABLED is set without EDUCHAN_VERIFY_SECRET; the mutual reveal stays off")
	}
	if !a.captchaEnabled() {
		a.log.Warn("EDUCHAN_CAPTCHA_SECRET is unset; posts, reports and verification code requests need no captcha")
	}
}

// minCaptchaSecretLen is the shortest EDUCHAN_CAPTCHA_SECRET accepted, in
// bytes: what a secret is worth is in its bytes, whatever characters spell
// them. `openssl rand -hex 32` makes one of 64.
const minCaptchaSecretLen = 32

// checkCaptchaSecret refuses a short captcha secret rather than starting with
// it: every challenge's signature rests on the secret, and one that can be
// guessed lets a script sign challenges of its own and skip the work.
func checkCaptchaSecret(cfg Config) error {
	if cfg.CaptchaSecret != "" && len(cfg.CaptchaSecret) < minCaptchaSecretLen {
		return fmt.Errorf("EDUCHAN_CAPTCHA_SECRET must be at least %d bytes", minCaptchaSecretLen)
	}
	return nil
}

// newCaptcha picks the captcha's verifier: a test's own, ALTCHA's keyed by
// EDUCHAN_CAPTCHA_SECRET, or none, which switches the captcha off.
func newCaptcha(cfg Config) captchaVerifier {
	switch {
	case cfg.captcha != nil:
		return cfg.captcha
	case cfg.CaptchaSecret == "":
		return nil
	}
	work := cfg.CaptchaWork
	if work <= 0 {
		work = defaultCaptchaWork
	}
	return newAltchaVerifier(cfg.CaptchaSecret, work)
}

// checkMailer refuses to start verification with nowhere safe to send codes.
// The development sender prints every address and code to stdout, which on
// Cloud Run is the log, so falling back to it silently would turn a missing
// mail provider into a log of who verified where. It takes EDUCHAN_MAIL_DEV to
// say that is what was meant.
func checkMailer(cfg Config) error {
	if cfg.VerifySecret != "" && cfg.Sender == nil && !cfg.MailDev {
		return errors.New("EDUCHAN_VERIFY_SECRET is set but no mail sender is configured; " +
			"set EDUCHAN_MAIL_DEV=1 to print codes to stdout for local development")
	}
	return nil
}

// newMediaStore builds the blob store the configured backend calls for. It is
// the single place a media.Store is constructed: everything above the interface
// — handlers, SQL, the media package's own Save and Remove — is the same code
// whichever backend answers.
func newMediaStore(ctx context.Context, cfg Config) (media.Store, error) {
	switch cfg.MediaBackend {
	case MediaBackendGCS:
		// ctx bounds the check that the bucket answers, as it bounds the rest
		// of startup (New), so a sweep's stop or cmd/server's startup bound
		// ends New there too. The client, which outlives startup, is built on a
		// context that is not cancelled with it (NewGCSStore): one whose
		// credentials could get no new token once startup's context was done
		// would fail every request to the bucket made after the token startup
		// fetched ran out.
		return media.NewGCSStore(ctx, cfg.GCSBucket, cfg.GCSPrefix)
	case MediaBackendLocal, "":
		// Empty means local as well, so a Config built in code — the tests do —
		// needs no backend field to behave as it always has.
		return media.NewLocalStore(cfg.UploadDir)
	default:
		return nil, fmt.Errorf("unknown media backend %q", cfg.MediaBackend)
	}
}

// Close stops the flood-control sweep and releases database resources and, for
// a backend that holds a connection of its own, the media store's.
func (a *App) Close() {
	if a.stopCooldownSweep != nil {
		a.stopCooldownSweep()
	}
	if a.pool != nil {
		a.pool.Close()
	}
	closeMediaStore(a.media, a.log)
}

// closeMediaStore closes a media store that holds a connection of its own.
func closeMediaStore(blobs media.Store, log *slog.Logger) {
	if closer, ok := blobs.(io.Closer); ok {
		if err := closer.Close(); err != nil {
			log.Warn("closing media store", "error", err)
		}
	}
}

// Routes returns the HTTP handler for the whole application.
func (a *App) Routes() http.Handler {
	// The content filter plans its searches once, which takes a moment of
	// one core; a server starts on it now, so that the first post does not
	// wait for all of it.
	go prepareSearches()
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", a.handleHealth)
	mux.HandleFunc("GET /api/site", a.handleSite)
	mux.HandleFunc("GET /api/captcha", a.handleCaptcha)

	mux.HandleFunc("GET /api/boards", a.handleListBoards)
	mux.HandleFunc("GET /api/boards/{slug}", a.handleGetBoard)
	mux.HandleFunc("GET /api/boards/{slug}/threads", a.handleIndex)
	mux.HandleFunc("POST /api/boards/{slug}/threads", a.handleCreateThread)
	mux.HandleFunc("GET /api/boards/{slug}/catalog", a.handleCatalog)
	mux.HandleFunc("GET /api/boards/{slug}/archive", a.handleArchive)
	mux.HandleFunc("GET /api/boards/{slug}/threads/{no}", a.handleGetThread)
	mux.HandleFunc("POST /api/boards/{slug}/threads/{no}/posts", a.handleCreatePost)
	mux.HandleFunc("GET /api/boards/{slug}/posts/{no}", a.handleResolvePost)
	mux.HandleFunc("POST /api/reports", a.handleReport)

	// Institutional verification. Nothing here is addressed by anything a post
	// carries, which is the point.
	// Forgetting a badge needs no endpoint: the client holds the credential, so
	// dropping it is a client-side act the server has nothing to say about.
	mux.HandleFunc("GET /api/verify", a.handleVerifyStatus)
	mux.HandleFunc("POST /api/verify/request", a.handleVerifyRequest)
	mux.HandleFunc("POST /api/verify/confirm", a.handleVerifyConfirm)

	// The mutual reveal: two badge holders in a thread, each agreeing to show
	// the other their name.
	mux.HandleFunc("GET /api/boards/{slug}/threads/{no}/reveal", a.handleRevealState)
	mux.HandleFunc("POST /api/boards/{slug}/threads/{no}/reveal/open", a.handleRevealOpen)
	mux.HandleFunc("POST /api/boards/{slug}/threads/{no}/reveal/close", a.handleRevealClose)
	mux.HandleFunc("POST /api/boards/{slug}/threads/{no}/reveal/ask", a.handleRevealAsk)
	mux.HandleFunc("POST /api/boards/{slug}/threads/{no}/reveal/withdraw", a.handleRevealWithdraw)
	mux.HandleFunc("POST /api/boards/{slug}/threads/{no}/reveal/agree", a.handleRevealAgree)
	mux.HandleFunc("POST /api/boards/{slug}/threads/{no}/reveal/decline", a.handleRevealDecline)

	// Thread routes keyed by primary key, kept for callers that hold an ID from
	// an earlier revision of the API.
	mux.HandleFunc("GET /api/threads/{id}", a.handleGetThreadByID)
	mux.HandleFunc("POST /api/threads/{id}/posts", a.handleCreatePostByThreadID)

	// Moderation, guarded by the shared moderation key.
	mux.HandleFunc("POST /api/boards", a.handleCreateBoard)
	mux.HandleFunc("PATCH /api/boards/{slug}", a.handleUpdateBoard)
	mux.HandleFunc("GET /api/communities", a.handleListCommunities)
	mux.HandleFunc("PATCH /api/communities", a.handleSwitchCommunities)
	mux.HandleFunc("PATCH /api/communities/{name}", a.handleSwitchCommunity)
	mux.HandleFunc("POST /api/boards/{slug}/threads/{no}/sticky", a.handleSticky)
	mux.HandleFunc("POST /api/boards/{slug}/threads/{no}/unsticky", a.handleUnsticky)
	mux.HandleFunc("POST /api/boards/{slug}/threads/{no}/lock", a.handleLock)
	mux.HandleFunc("POST /api/boards/{slug}/threads/{no}/unlock", a.handleUnlock)
	mux.HandleFunc("DELETE /api/boards/{slug}/threads/{no}", a.handleDeleteThread)
	mux.HandleFunc("DELETE /api/boards/{slug}/threads/{no}/posts/{post}", a.handleDeletePost)
	mux.HandleFunc("GET /api/held", a.handleListHeld)
	mux.HandleFunc("POST /api/boards/{slug}/threads/{no}/posts/{post}/approve", a.handleApprovePost)
	mux.HandleFunc("POST /api/boards/{slug}/threads/{no}/posts/{post}/remove", a.handleRemovePost)
	mux.HandleFunc("POST /api/boards/{slug}/threads/{no}/posts/{post}/put-back", a.handlePutBack)
	mux.HandleFunc("GET /api/legal-holds", a.handleListLegalHolds)
	mux.HandleFunc("POST /api/boards/{slug}/threads/{no}/posts/{post}/legal-hold", a.handlePlaceLegalHold)
	mux.HandleFunc("DELETE /api/boards/{slug}/threads/{no}/posts/{post}/legal-hold", a.handleLiftLegalHold)

	// Who the volunteer moderators are, guarded by the same key.
	mux.HandleFunc("GET /api/moderators", a.handleListModerators)
	mux.HandleFunc("POST /api/moderators", a.handleLinkModerator)
	mux.HandleFunc("DELETE /api/moderators/{id}", a.handleRemoveModerator)
	mux.HandleFunc("GET /api/moderators/actions", a.handleModActions)

	// What a volunteer moderator may do, guarded by their sign-in and never by
	// the key: read the held and the reported posts and decide them. Their
	// cookie is sent to these paths alone.
	mux.HandleFunc("POST /api/mod/session", a.handleModSignIn)
	mux.HandleFunc("DELETE /api/mod/session", a.handleModSignOut)
	mux.HandleFunc("GET /api/mod/held", a.handleModQueue)
	mux.HandleFunc("POST /api/mod/held/{slug}/{no}/{post}/approve", a.handleModApprove)
	mux.HandleFunc("POST /api/mod/held/{slug}/{no}/{post}/reject", a.handleModReject)
	mux.HandleFunc("POST /api/mod/held/{slug}/{no}/{post}/put-back", a.handleModPutBack)
	mux.HandleFunc("GET /api/mod/reports", a.handleModReports)
	mux.HandleFunc("POST /api/mod/reports/{slug}/{no}/{post}/keep", a.handleModKeep)
	mux.HandleFunc("POST /api/mod/reports/{slug}/{no}/{post}/take-down", a.handleModTakeDown)

	mux.HandleFunc("GET /media/original/{path...}", a.handleMediaOriginal)
	mux.HandleFunc("GET /media/thumb/{path...}", a.handleMediaThumb)

	// Unknown API paths must answer in JSON rather than falling through to the
	// single-page app.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "unknown endpoint")
	})

	mux.Handle("/", a.webHandler())

	// The limit comes before the log, so a request it refuses leaves no line
	// there, and after the sweep, which a flood that has every request refused
	// must not hold back.
	return chain(mux,
		recoverPanics(a.log),
		a.cooldownSweep.beforeEachRequest,
		securityHeaders,
		limitRequests(a.requestLimiter, a.cfg.TrustedProxyHops),
		requestLogger(a.log),
	)
}
