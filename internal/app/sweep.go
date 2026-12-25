package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"strings"
	"time"

	"github.com/yuvraj-agarwal/educhan/internal/media"
)

// The sweeper deletes archived threads once their board's archive_days have
// passed, media included, the posts that were removed once they have been kept
// for removedKeptFor (Store.SweepRemoved), spent captcha answers once their day
// has passed, and the moderators' ended sign-ins and old decisions
// (Store.PruneModeration). An archived thread with a post in it that has to stay
// is the exception. It leaves public view then (ExpireHeld sets expired_at). If
// a held post or a report in it waits for a moderator, all of it is deleted by a
// later sweep once that is decided: the first that finds it past its board's
// archive_days, which may have been raised since. If it is only a removed post
// that has to stay, the others in the thread go at once (Store.TrimExpired).
// The sweeper runs as `educhan -sweep`, a one-shot mode Cloud Scheduler starts
// as a Cloud Run Job: Cloud Run gives a service CPU only while it answers a
// request, so an in-process timer would fire whenever it happened to, and a Job
// leaves no sweep endpoint to protect.
//
// Rows go first, and the storage keys of their files are queued in
// media_deletions in the same transaction; the files go after, each key
// forgotten only once its file is. So a file that cannot be removed now is
// tried again by the next sweep rather than left stored with nothing pointing
// at it (until then, with no row naming it, it is served to nobody but a
// moderator: MediaPublic), and a sweeper that is not looking at the server's
// media store — a Job with a different backend, bucket, prefix or upload
// directory — finds the files missing and fails, rather than deleting nothing
// and reporting success.
//
// After the files it deletes the codes that expired unconfirmed and rewrites
// the verification tables (Store.RewriteCredentials), so that when it ends
// every credential issued before the rewrite carries the sweep's transaction id
// rather than its own, which would date its issuance against the posts written
// around it, the tables' files hold no other version of any row, pg_statistic's
// files hold none of the samples ANALYZE took of the tables before 0015, and
// every last-scan time the statistics show for the tables is the sweep's. A
// code still in flight as it ran keeps its row, with the time it was asked for,
// in the table's file until the next sweep, whether a confirmation or a delete
// has removed it by then or not; rows written after the rewrite — a
// confirmation, a code requested, even while the sweep is still vacuuming —
// keep their own transaction ids until the next sweep too; and a backup taken
// meanwhile holds both (the README's "Transaction ids, and the nightly
// rewrite"). Last it deletes the spent captcha answers past their day, which
// the rewrite leaves alone (sweep says why), and prunes the moderators' tables.
//
// Before all of that it drops the sealed names of every mutual reveal past
// its day (Store.WipeExpiredReveals).

// sweepBatchSize bounds one sweep transaction: how many threads, or posts that
// were removed, it deletes and how long it holds their row locks.
const sweepBatchSize = 100

// spentPruneTimeout bounds the sweep's last step, the DELETE of the spent
// captcha answers past their day and the three that prune the moderators'
// tables after it, which run even on a sweep that was stopped. Every spend
// prunes its table as it goes, so that one holds a day or two of answers, and
// the moderators' hold a few rows for each of them and half a year of
// decisions: the four take a fraction of a second, and one that overran the
// bound would roll back and fail the sweep, leaving its rows to the next.
// The bound is for a stop: SIGTERM, which a Cloud Run Job gets at its task
// timeout, is followed ten seconds later by SIGKILL. A stopped sweep finishes
// the file in hand, or has PostgreSQL cancel the statement of the rewrite or
// the vacuum it is in, and then takes this step, logs its record of counts,
// and returns; the process writes its error and waits on its connections'
// close for two seconds at most (runSweep in cmd/server). On a stopped sweep
// the bound is counted from the stop rather than from the step's start, since
// a cancel can take a while: with the database not answering, the statement
// of the rewrite or the vacuum waits up to cancelGrace, three seconds, for an
// answer to its cancel request, and the sweep up to as long again for pgx's
// own (sweepConnection), and five seconds more for this step would bring the
// exit past the ten. So even with the database not answering, this step is
// over a little more than six seconds after the stop at most, and the process
// writes its error and exits on its own inside the ten, as long as the stop
// finds no file deletion in hand when the media store or the database stops
// answering, since the file in hand is finished whatever the stop and that
// waits on both.
const spentPruneTimeout = 5 * time.Second

// spentPruneBound is how long the sweep's prune may take: spentPruneTimeout,
// unless a test has set a bound of its own.
func (c Config) spentPruneBound() time.Duration {
	if c.spentPruneWithin > 0 {
		return c.spentPruneWithin
	}
	return spentPruneTimeout
}

// SweepReport is what a sweep did, in counts and nothing else: which boards or
// threads went is not worth keeping in a log.
type SweepReport struct {
	Threads     int
	Posts       int
	Attachments int
	// Removed is how many of the posts had been removed, and kept for as long
	// as removed.go says.
	Removed int
	// The files the sweep went through: this run's, and any an earlier run
	// left queued. A file it could not remove (BlobFailures) or that the
	// media store does not hold (BlobsMissing) keeps its place in the queue,
	// and either makes the sweep report failure, so the job's exit status
	// says so.
	BlobsRemoved int
	BlobFailures int
	BlobsMissing int
	// The rows of the credentials table the sweep rewrote: all of them
	// (Store.RewriteCredentials), expired ones that no confirmation has
	// pruned yet included, when the rewrite's transaction commits, whatever
	// fails after it; and 0, whatever the table holds, when it does not,
	// because the sweep stopped before it or the rewrite failed — its lock
	// timed out, say (TestSweepFailsWhenTheVerificationTablesAreHeld). Kept
	// night after night it is a history of the table's size, which the
	// database does not keep, but for that: a 0 from a sweep that failed
	// can be a rewrite that did not run, and the sweep's error says which
	// step failed. It says how many credentials there were and nothing
	// about any one of them; the log already counts issuances one by one
	// ("verification issued"). Nothing finer — no label, no expiry —
	// belongs here.
	Credentials int
	// SpentCaptchas is how many spent captcha answers past their day the
	// sweep deleted: the ones no later post, report or code request came
	// along to prune.
	SpentCaptchas int
	// Reveals is how many reveals past their day had their sealed names
	// dropped.
	Reveals int
}

// add counts what one batch deleted.
func (r *SweepReport) add(swept SweptThreads) {
	r.Threads += swept.Threads
	r.Posts += swept.Posts
	r.Attachments += swept.Attachments
	r.Removed += swept.Removed
}

// Sweep deletes the posts that were removed removedKeptFor ago or longer and
// then every archived thread that has outlived its board's archive_days, both
// in batches of sweepBatchSize, then removes the files those had, along with
// any an earlier sweep could not, then rewrites the verification tables, and
// last deletes the spent captcha answers past their day. An archived thread
// with a post in it that has to stay is not deleted but expired, before the
// first batch of threads, which takes it out of every public view; if that step
// fails, no batch of threads runs, as if the first had failed, and none does
// after a batch of posts that failed. What need not stay in those threads goes
// after the last batch (TrimExpired). A batch that fails leaves the files to
// the next sweep, and the rewrite with them; so does a stop. The files' own
// failure, a stop or the database, leaves the rewrite to the next sweep too,
// while files it found missing or could not remove do not hold the rewrite up.
// The spent answers go whatever failed before them, a stop included: a sweep
// whose ctx is cancelled before its rewrite is over stops at the batch or the
// file it is on, in looking up the next file, or in the rewrite, whose
// statement PostgreSQL is asked to cancel and whose wait for the statistics
// ends at once, and prunes them all the same, within spentPruneTimeout of the
// stop. Its error is then the stop, joined to PostgreSQL's word that it
// cancelled a statement of the rewrite or the vacuum when it did, with any file
// it found missing or could not remove before it, and the prune's own failure
// beside them if the prune could not finish, which the stop's wait for the file
// in hand or for the rewrite's cancel can leave it no time to do; never a
// failure of the prune's on the stopped context, which it runs past. A stop
// that comes once the rewrite is over, while the spent answers go, finds
// nothing left to stop: the prune runs past it, and the stop adds no error of
// its own, so the sweep ends as one that was not stopped would, failing only if
// its pass failed. So does a stop that comes once a failure, a batch's or the
// files' own, has left the rest to the next sweep: its error is that failure,
// with the prune's beside it if the prune could not finish.
//
// Straight after the spent answers, on the same terms and within the same
// bound, the prune goes through the moderators' tables (Store.PruneModeration).
func (a *App) Sweep(ctx context.Context) (SweepReport, error) {
	return a.sweep(ctx, time.Now(), sweepBatchSize)
}

func (a *App) sweep(ctx context.Context, asOf time.Time, batch int) (SweepReport, error) {
	var report SweepReport
	// A sweeper older than the schema decides what to delete without the
	// newer rules — a hold on a thread, say — and deletion cannot be undone.
	if len(a.schemaAhead) > 0 {
		return report, fmt.Errorf("sweep: the database has migrations this release does not know (%v); "+
			"run the sweeper from the same release as the server", a.schemaAhead)
	}
	// When the sweep was stopped, for the prune's bound to count from then.
	stopped := make(chan time.Time, 1)
	defer context.AfterFunc(ctx, func() { stopped <- time.Now() })()
	// The mutual reveal's sealed names go first, and whether or not the
	// feature is still on: what two people showed each other for a week should
	// not outlast it because a setting changed, and the statement is one short
	// UPDATE by an index. It holds nothing else up. A sweep already stopped
	// leaves it to the next, like everything but the spent answers; the names
	// are not served past their day whether they have been dropped or not
	// (Store.RevealState).
	var revealErr error
	if ctx.Err() == nil {
		report.Reveals, revealErr = a.store.WipeExpiredReveals(ctx, asOf)
		if ctx.Err() != nil {
			// The stop has its own error, from the step after this one.
			revealErr = nil
		}
	}
	var archiveErr error
	// What was removed goes first, once it has been kept for its time, so that
	// an archived thread it was the last thing to keep goes in this sweep too.
	// Every batch that finds something deletes a removed post, so one that did
	// not is the last.
	for archiveErr == nil {
		swept, err := a.store.SweepRemoved(ctx, asOf, batch)
		if err != nil {
			archiveErr = fmt.Errorf("sweep removed posts: %w", err)
			break
		}
		if swept.Removed == 0 {
			break
		}
		report.add(swept)
	}
	// Threads the batches below will skip because of a post in them that has to
	// stay leave public view first, at the moment the rest are deleted. If they
	// cannot, nothing is deleted: the thread left standing alone would be the
	// one with a held, a reported or a removed post in it.
	if archiveErr == nil {
		if _, err := a.store.ExpireHeld(ctx, asOf); err != nil {
			archiveErr = fmt.Errorf("sweep archived threads: %w", err)
		}
	}
	for archiveErr == nil {
		swept, err := a.store.SweepArchived(ctx, asOf, batch)
		if err != nil {
			archiveErr = fmt.Errorf("sweep archived threads: %w", err)
			break
		}
		report.add(swept)
		// A short batch means nothing expired is left, or what is left is
		// locked by somebody else and will keep until the next sweep.
		if swept.Threads < batch {
			break
		}
	}
	// Then what need not stay in the threads that were left. Every batch that
	// finds a thread deletes a post, so one that deleted none is the last.
	for archiveErr == nil {
		swept, err := a.store.TrimExpired(ctx, batch)
		if err != nil {
			archiveErr = fmt.Errorf("sweep expired threads: %w", err)
			break
		}
		if swept.Posts == 0 {
			break
		}
		report.add(swept)
	}

	// A batch that fails stops the files there too: every key queued so far,
	// by the batches before it or by an earlier sweep, stays in media_deletions
	// for the next sweep to remove.
	var mediaErr, rewriteErr error
	if archiveErr == nil {
		firstFailure, err := a.removeQueuedMedia(ctx, &report)
		// Every step that failed says so: a verification step that fails
		// every night, for a role that may not vacuum pg_statistic, must not
		// hide a media store that is not the server's, and a stop among the
		// files does not hide the ones it found missing or could not remove.
		var unremoved error
		switch {
		case report.BlobsMissing > 0:
			unremoved = fmt.Errorf("sweep: %d of the files queued for removal are not in the media store; "+
				"check that the sweeper has the server's media settings (EDUCHAN_MEDIA_BACKEND, "+
				"EDUCHAN_GCS_BUCKET, EDUCHAN_GCS_PREFIX, EDUCHAN_UPLOAD_DIR); they stay queued in media_deletions",
				report.BlobsMissing)
		case report.BlobFailures > 0:
			unremoved = fmt.Errorf("sweep: %d files could not be removed from the media store "+
				"(the first: %s); they stay queued in media_deletions for the next sweep",
				report.BlobFailures, firstFailure)
		}
		mediaErr = errors.Join(err, unremoved)
		if err == nil {
			// Whatever became of the files: the rewrite has nothing to do
			// with them, and a storage outage should not keep credentials
			// dated.
			report.Credentials, err = a.store.RewriteCredentials(ctx)
			if err != nil {
				rewriteErr = fmt.Errorf("sweep verification tables: %w", err)
			}
		}
	}

	// Spent captcha answers go last, whatever happened to the threads, the
	// files and the verification tables: they have nothing to do with any of
	// them, so no failure there holds them up, and a failure here never keeps
	// deleted threads' images up or credentials dated. A stop is no
	// exception. The DELETE runs past ctx, as the file in hand does, within
	// spentPruneTimeout: on the stopped context it would fail at once, prune
	// nothing, and add a failure of its own to the stop's. On a sweep stopped
	// before this step, that time counts from the stop, so whatever the stop
	// waited for first, the file in hand or the rewrite's cancel, leaves it
	// less, or none (spentPruneTimeout says why). The rewrite leaves
	// captcha_spent alone, and the sweep runs no vacuum on it, so a row this
	// DELETE takes out stays in the table's file, transaction id and all,
	// until its space there is written over. Paired by that id with the post,
	// report or code request beside it, a row there, live or not, shows only
	// that that request carried an answer, as every post without a badge,
	// every report and every code request does while the captcha is on (the
	// README's "Captcha").
	bound := a.cfg.spentPruneBound()
	deadline := time.Now().Add(bound)
	if ctx.Err() != nil {
		if fromStop := (<-stopped).Add(bound); fromStop.Before(deadline) {
			deadline = fromStop
		}
	}
	pruneCtx, cancelPrune := context.WithDeadline(context.WithoutCancel(ctx), deadline)
	defer cancelPrune()
	spent, err := a.store.PruneSpentCaptchas(pruneCtx, asOf)
	var pruneErr error
	if err != nil {
		pruneErr = fmt.Errorf("sweep spent captchas: %w", err)
	}
	report.SpentCaptchas = spent
	// The moderators' tables have nothing to do with any of the rest either.
	// What went from them is in no report: how many sign-ins ended is a count
	// of what two or three known people did.
	if err := a.store.PruneModeration(pruneCtx); err != nil {
		pruneErr = errors.Join(pruneErr, fmt.Errorf("sweep moderators' tables: %w", err))
	}
	a.logSweep(report)
	return report, errors.Join(revealErr, archiveErr, mediaErr, rewriteErr, pruneErr)
}

// removeQueuedMedia works through media_deletions once, removing each file and
// forgetting its key, and counting into report what it could not do. It
// returns the first removal error, with the key taken out of it, for the
// sweep's own error to carry.
//
// A cancelled sweep stops between files, or in looking up the next, which has
// no file in hand yet. The file in hand is finished, and its key forgotten,
// whatever the context says: stopping half way would leave a key whose file is
// gone, which every later sweep would report as missing. Either way the error
// is the stop, as for a sweep stopped before it began.
func (a *App) removeQueuedMedia(ctx context.Context, report *SweepReport) (string, error) {
	work := context.WithoutCancel(ctx)
	var firstFailure string
	var after int64
	for ctx.Err() == nil {
		id, found, err := a.store.NextMediaDeletion(ctx, after, func(key string) bool {
			switch err := removeExisting(work, a.media, key); {
			case err == nil:
				report.BlobsRemoved++
				return true
			case errors.Is(err, media.ErrNotFound):
				report.BlobsMissing++
			default:
				report.BlobFailures++
				if firstFailure == "" {
					firstFailure = withoutKey(err, key)
				}
			}
			return false
		})
		switch {
		case err != nil && !found && ctx.Err() != nil:
			// The stop ended the lookup, with no file in hand.
			return firstFailure, fmt.Errorf("sweep media: %w", ctx.Err())
		case err != nil:
			return firstFailure, fmt.Errorf("sweep media: %w", err)
		case !found:
			return firstFailure, nil
		}
		after = id
	}
	return firstFailure, fmt.Errorf("sweep media: %w", ctx.Err())
}

// removeExisting deletes key, and reports media.ErrNotFound when the store did
// not hold it. Store.Delete counts a missing key as deleted, which is right
// for a moderator removing a post twice and wrong here: every key in the queue
// was a file the server stored, so a store without it is not the server's.
func removeExisting(ctx context.Context, store media.Store, key string) error {
	r, _, err := store.Get(ctx, key)
	if err != nil {
		return err
	}
	r.Close()
	return store.Delete(ctx, key)
}

// withoutKey is err's text with the storage key taken out, in each form a
// backend's error might carry it — a file path ends with it, and a Cloud
// Storage URL escapes it — because a key names its board, and the sweep logs
// counts and nothing about which boards or threads went.
func withoutKey(err error, key string) string {
	text := err.Error()
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		text = strings.ReplaceAll(text, pathErr.Path, "<file>")
	}
	for _, form := range []string{url.PathEscape(key), url.QueryEscape(key), key} {
		text = strings.ReplaceAll(text, form, "<file>")
	}
	return text
}

func (a *App) logSweep(report SweepReport) {
	a.log.Info("sweep",
		"threads", report.Threads,
		"posts", report.Posts,
		"attachments", report.Attachments,
		"removed", report.Removed,
		"blobs_removed", report.BlobsRemoved,
		"blob_failures", report.BlobFailures,
		"blobs_missing", report.BlobsMissing,
		"credentials_rewritten", report.Credentials,
		"spent_captchas", report.SpentCaptchas,
		"reveals_wiped", report.Reveals)
}
