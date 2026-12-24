package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Why the store turned a reveal's step away. The handlers put these into words
// for the person whose step it was.
var (
	errRevealNoPost     = errors.New("no badged post in this thread")
	errRevealTokenTaken = errors.New("reveal token already used in this thread")
	errRevealNotOpen    = errors.New("not open to a reveal")
	errRevealChanged    = errors.New("what would be shown has changed")
	errRevealAsked      = errors.New("already asked")
	errRevealAskedYou   = errors.New("already asked by them")
	errRevealGone       = errors.New("no such request")
	errRevealAgreed     = errors.New("already agreed")
)

// hasBadgedPost is the SQL for "this person has a post in this thread that
// carries their badge", which every step but closing and declining asks of
// whoever it is about: a reveal is between two people whose posts the other has
// read. A post a moderator deletes takes its author's place in a reveal with
// it, and one held for a moderator gives its author none: an ID open to a reveal
// with no post to show for it would tell the thread that something is held. The
// arguments are the SQL for the thread and for the poster ID.
func hasBadgedPost(threadID, posterID string) string {
	return `EXISTS (SELECT 1 FROM posts p WHERE p.thread_id = ` + threadID +
		` AND p.poster_id = ` + posterID + ` AND p.badge <> '' AND p.held_at IS NULL)`
}

// badgeInThread is the SQL for the badge on a person's posts in a thread. It is
// read from the posts rather than kept beside the reveal.
func badgeInThread(threadID, posterID string) string {
	return `(SELECT p.badge FROM posts p WHERE p.thread_id = ` + threadID +
		` AND p.poster_id = ` + posterID + ` AND p.badge <> '' AND p.held_at IS NULL ORDER BY p.no LIMIT 1)`
}

// revealThread is as much of a thread as a reveal needs.
type revealThread struct {
	ID       int64
	Archived bool
	Locked   bool
}

// takesNew reports whether anything new may start in the thread, by the rule
// replies follow. What was asked before a thread was locked or archived can
// still be answered.
func (t revealThread) takesNew() error {
	switch {
	case t.Archived:
		return errThreadArchived
	case t.Locked:
		return errThreadLocked
	}
	return nil
}

// RevealThread looks up a thread for a reveal, returning errNotFound when the
// board shows none under that number: a held thread and an expired one are as
// absent here as they are from Thread.
func (s *Store) RevealThread(ctx context.Context, board Board, no int64) (revealThread, error) {
	var t revealThread
	err := s.pool.QueryRow(ctx, `
		SELECT id, archived_at IS NOT NULL, locked FROM threads
		WHERE board_id = $1 AND no = $2 AND held_at IS NULL AND expired_at IS NULL`,
		board.ID, no).Scan(&t.ID, &t.Archived, &t.Locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return revealThread{}, errNotFound
	}
	return t, err
}

// CredentialHasAddress reports whether the credential was issued for the
// address with this hash: the check that makes a college address in a reveal
// one its owner was sent a code at. It reads the one row that holds both and
// writes nothing, here or beside the reveal.
func (s *Store) CredentialHasAddress(ctx context.Context, credentialIDHash, emailHash []byte) (bool, error) {
	var match bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM verification_credentials
			WHERE credential_id_hash = $1 AND email_hash = $2 AND expires_at > now())`,
		credentialIDHash, emailHash).Scan(&match)
	return match, err
}

// OpenReveals lists who in a thread may be asked for a reveal, and what each
// would show. It is public: being open is something its owner tells the thread.
func (s *Store) OpenReveals(ctx context.Context, threadID int64) ([]OpenReveal, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT rp.poster_id, rp.offers FROM reveal_parties rp
		WHERE rp.thread_id = $1 AND rp.offers IS NOT NULL
		  AND `+hasBadgedPost("rp.thread_id", "rp.poster_id")+`
		ORDER BY rp.poster_id`, threadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	open := []OpenReveal{}
	for rows.Next() {
		var o OpenReveal
		if err := rows.Scan(&o.PosterID, &o.Shows); err != nil {
			return nil, err
		}
		open = append(open, o)
	}
	return open, rows.Err()
}

// revealParty is one person in one thread's reveals, as their own request
// describes them.
type revealParty struct {
	ThreadID  int64
	PosterID  string
	TokenHash []byte
	PublicKey []byte
}

// OpenReveal lets badge holders in the thread ask party for a reveal, or
// changes what they would be shown.
func (s *Store) OpenReveal(ctx context.Context, party revealParty, offers string) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		id, err := joinReveal(ctx, tx, party)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE reveal_parties SET offers = $2 WHERE id = $1`, id, offers)
		return err
	})
}

// joinReveal writes down party's place in the thread's reveals and returns its
// id, holding the row until the transaction ends.
//
// A browser that has lost its key, storage cleared but for the badge say, comes
// back with another. Requests waiting for this person were sealed to the old
// one and nobody can open them any more, so they end unanswered.
func joinReveal(ctx context.Context, tx pgx.Tx, party revealParty) (int64, error) {
	var posted bool
	if err := tx.QueryRow(ctx, `SELECT `+hasBadgedPost("$1", "$2"),
		party.ThreadID, party.PosterID).Scan(&posted); err != nil {
		return 0, err
	}
	if !posted {
		return 0, errRevealNoPost
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO reveal_parties (thread_id, poster_id, token_hash, public_key)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT ON CONSTRAINT reveal_parties_poster_key DO NOTHING`,
		party.ThreadID, party.PosterID, party.TokenHash, party.PublicKey); err != nil {
		return 0, tokenTaken(err)
	}
	var (
		id               int64
		tokenHash, known []byte
	)
	if err := tx.QueryRow(ctx, `
		SELECT id, token_hash, public_key FROM reveal_parties
		WHERE thread_id = $1 AND poster_id = $2 FOR UPDATE`,
		party.ThreadID, party.PosterID).Scan(&id, &tokenHash, &known); err != nil {
		return 0, err
	}
	if bytes.Equal(tokenHash, party.TokenHash) && bytes.Equal(known, party.PublicKey) {
		return id, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE reveal_parties SET token_hash = $2, public_key = $3 WHERE id = $1`,
		id, party.TokenHash, party.PublicKey); err != nil {
		return 0, tokenTaken(err)
	}
	if !bytes.Equal(known, party.PublicKey) {
		if _, err := tx.Exec(ctx, `
			UPDATE reveal_requests SET state = 'declined', sealed_for_asked = NULL
			WHERE asked_id = $1 AND state = 'asked'`, id); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// tokenTaken turns the one unique constraint a party can break, another party
// in the thread holding the same token, into the refusal it is.
func tokenTaken(err error) error {
	if isUniqueViolation(err) {
		return errRevealTokenTaken
	}
	return err
}

// CloseReveal stops anybody new from asking the party the token belongs to.
// Requests already waiting for them stay until they answer or the day runs out.
func (s *Store) CloseReveal(ctx context.Context, threadID int64, tokenHash []byte) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE reveal_parties SET offers = NULL WHERE thread_id = $1 AND token_hash = $2`,
		threadID, tokenHash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNotFound
	}
	return nil
}

// revealAsk is one person's request to another.
type revealAsk struct {
	Asker revealParty
	// To is the poster ID of the person asked, and Shows what the asker was
	// told both would show.
	To        string
	Shows     string
	ExpiresAt time.Time
	// Seal seals the asker's details to the key it is given: the asked
	// person's.
	Seal func(publicKey []byte) ([]byte, error)
}

// AskReveal records a request, with the asker's details sealed inside it. The
// person asked must be open to one, for exactly what the asker was shown.
func (s *Store) AskReveal(ctx context.Context, in revealAsk) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		// Both people's rows are held first, in one order whoever is asking, so
		// two people asking each other at once wait rather than deadlock. What
		// the person asked offers, and the key the details are sealed to, are
		// then still theirs when this commits.
		if _, err := tx.Exec(ctx, `
			SELECT id FROM reveal_parties
			WHERE thread_id = $1 AND poster_id IN ($2, $3) ORDER BY id FOR UPDATE`,
			in.Asker.ThreadID, in.Asker.PosterID, in.To); err != nil {
			return err
		}
		var (
			askedID   int64
			offers    *string
			publicKey []byte
		)
		err := tx.QueryRow(ctx, `
			SELECT rp.id, rp.offers, rp.public_key FROM reveal_parties rp
			WHERE rp.thread_id = $1 AND rp.poster_id = $2
			  AND `+hasBadgedPost("rp.thread_id", "rp.poster_id"),
			in.Asker.ThreadID, in.To).Scan(&askedID, &offers, &publicKey)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return errRevealNotOpen
		case err != nil:
			return err
		case offers == nil:
			return errRevealNotOpen
		case *offers != in.Shows:
			return errRevealChanged
		}

		askerID, err := joinReveal(ctx, tx, in.Asker)
		if err != nil {
			return err
		}
		// Somebody already asked by this person has an answer to give, or has
		// given one, and a second request the other way would only confuse
		// which of the two is being agreed to. A request they let lapse, turned
		// down or that was withdrawn leaves them free to ask.
		var theirs string
		err = tx.QueryRow(ctx, `
			SELECT state FROM reveal_requests
			WHERE asker_id = $1 AND asked_id = $2
			  AND (state = 'agreed' OR (state = 'asked' AND expires_at > now()))`,
			askedID, askerID).Scan(&theirs)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return err
		case theirs == "agreed":
			return errRevealAgreed
		default:
			return errRevealAskedYou
		}

		sealed, err := in.Seal(publicKey)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO reveal_requests (asker_id, asked_id, shows, sealed_for_asked, expires_at)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (asker_id, asked_id) DO NOTHING`,
			askerID, askedID, in.Shows, sealed, in.ExpiresAt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errRevealAsked
		}
		return nil
	})
}

// revealAgreement is the asked person's yes, which carries their own details.
type revealAgreement struct {
	ThreadID int64
	// Asked is the poster ID of the person agreeing, and TokenHash the token of
	// the browser they are agreeing in: the one the asker's details are sealed
	// to, or they would be giving theirs for something they cannot open.
	Asked     string
	TokenHash []byte
	// From is the asker's poster ID.
	From string
	// Shows is what the person agreeing was told both would show.
	Shows     string
	Now       time.Time
	ExpiresAt time.Time
	// Seal seals the agreeing person's details to the key it is given: the
	// asker's.
	Seal func(publicKey []byte) ([]byte, error)
}

// AgreeReveal releases both halves of a reveal in one statement: the asker's
// details, sealed since they asked, and the other person's, sealed now. Until
// it commits neither side can read anything, and there is no state in which
// one of them can and the other cannot.
func (s *Store) AgreeReveal(ctx context.Context, in revealAgreement) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		var (
			askerID, askedID int64
			state, shows     string
			publicKey        []byte
		)
		// The request is held against a withdrawal arriving at the same moment,
		// and the asker's row against their browser changing its key.
		err := tx.QueryRow(ctx, `
			SELECT r.asker_id, r.asked_id, r.state, r.shows, asker.public_key
			FROM reveal_requests r
			JOIN reveal_parties asker ON asker.id = r.asker_id
			JOIN reveal_parties asked ON asked.id = r.asked_id
			WHERE asker.thread_id = $1 AND asker.poster_id = $2
			  AND asked.thread_id = $1 AND asked.poster_id = $3 AND asked.token_hash = $5
			  AND r.expires_at > $4
			  AND `+hasBadgedPost("asker.thread_id", "asker.poster_id")+`
			  AND `+hasBadgedPost("asked.thread_id", "asked.poster_id")+`
			FOR UPDATE OF r FOR SHARE OF asker`,
			in.ThreadID, in.From, in.Asked, in.Now, in.TokenHash).Scan(&askerID, &askedID, &state, &shows, &publicKey)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return errRevealGone
		case err != nil:
			return err
		case state == "agreed":
			return errRevealAgreed
		case state != "asked":
			return errRevealGone
		case shows != in.Shows:
			return errRevealChanged
		}

		sealed, err := in.Seal(publicKey)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE reveal_requests SET state = 'agreed', sealed_for_asker = $3, expires_at = $4
			WHERE asker_id = $1 AND asked_id = $2`, askerID, askedID, sealed, in.ExpiresAt)
		return err
	})
}

// DeclineReveal turns down the request from the poster ID from, and drops the
// asker's sealed details. Nothing the asker can read says that it happened:
// RevealState shows them a declined request as one still waiting.
func (s *Store) DeclineReveal(ctx context.Context, threadID int64, tokenHash []byte, from string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE reveal_requests r SET state = 'declined', sealed_for_asked = NULL
		FROM reveal_parties asker, reveal_parties asked
		WHERE asker.id = r.asker_id AND asked.id = r.asked_id
		  AND asked.thread_id = $1 AND asked.token_hash = $2
		  AND asker.thread_id = $1 AND asker.poster_id = $3
		  AND r.state = 'asked'`, threadID, tokenHash, from)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errRevealGone
	}
	return nil
}

// WithdrawReveal takes back a request to the poster ID to, and drops the
// asker's sealed details. A request that was turned down is withdrawn like one
// still waiting, because answering the two differently would tell the asker
// which it was.
func (s *Store) WithdrawReveal(ctx context.Context, threadID int64, tokenHash []byte, to string) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		var (
			askerID, askedID int64
			state            string
		)
		err := tx.QueryRow(ctx, `
			SELECT r.asker_id, r.asked_id, r.state
			FROM reveal_requests r
			JOIN reveal_parties asker ON asker.id = r.asker_id
			JOIN reveal_parties asked ON asked.id = r.asked_id
			WHERE asker.thread_id = $1 AND asker.token_hash = $2
			  AND asked.thread_id = $1 AND asked.poster_id = $3
			FOR UPDATE OF r`, threadID, tokenHash, to).Scan(&askerID, &askedID, &state)
		switch {
		case errors.Is(err, pgx.ErrNoRows), state == "withdrawn":
			return errRevealGone
		case err != nil:
			return err
		case state == "agreed":
			return errRevealAgreed
		}
		_, err = tx.Exec(ctx, `
			UPDATE reveal_requests SET state = 'withdrawn', sealed_for_asked = NULL
			WHERE asker_id = $1 AND asked_id = $2`, askerID, askedID)
		return err
	})
}

// RevealState is what one person's browser may know about their reveals in a
// thread, found by the token it holds: whether they are open, who is waiting
// for their answer, what they asked for, and what has been revealed to them.
func (s *Store) RevealState(ctx context.Context, threadID int64, tokenHash []byte, now time.Time) (RevealState, error) {
	state := RevealState{Incoming: []RevealRequest{}, Outgoing: []RevealRequest{}, Revealed: []Revealed{}}
	var (
		id     int64
		offers *string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT id, poster_id, offers FROM reveal_parties WHERE thread_id = $1 AND token_hash = $2`,
		threadID, tokenHash).Scan(&id, &state.PosterID, &offers)
	if errors.Is(err, pgx.ErrNoRows) {
		return RevealState{}, errNotFound
	}
	if err != nil {
		return RevealState{}, err
	}
	deref(&state.Shows, offers)

	rows, err := s.pool.Query(ctx, `
		SELECT r.asker_id = $1, other.poster_id,
		       COALESCE(`+badgeInThread("other.thread_id", "other.poster_id")+`, ''),
		       r.shows, r.state, r.expires_at,
		       CASE WHEN r.state = 'agreed' AND r.expires_at > $2 THEN
		           CASE WHEN r.asker_id = $1 THEN r.sealed_for_asker ELSE r.sealed_for_asked END
		       END
		FROM reveal_requests r
		JOIN reveal_parties other
		  ON other.id = CASE WHEN r.asker_id = $1 THEN r.asked_id ELSE r.asker_id END
		WHERE r.asker_id = $1 OR r.asked_id = $1
		ORDER BY r.expires_at, other.poster_id`, id, now)
	if err != nil {
		return RevealState{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			mine   bool
			req    RevealRequest
			stored string
			sealed []byte
		)
		if err := rows.Scan(&mine, &req.PosterID, &req.Badge, &req.Shows, &stored, &req.Until, &sealed); err != nil {
			return RevealState{}, err
		}
		req.Until = req.Until.UTC()
		live := req.Until.After(now)
		switch {
		case stored == "agreed":
			state.Revealed = append(state.Revealed, Revealed{RevealRequest: req, Sealed: sealed})
		case mine:
			// Asked and declined are told apart nowhere in what the asker is
			// sent, and neither is a request whose asked person has lost their
			// posts or their key.
			switch {
			case stored == "withdrawn":
				req.Status = revealWithdrawn
			case live:
				req.Status = revealWaiting
			default:
				req.Status = revealNoAnswer
			}
			state.Outgoing = append(state.Outgoing, req)
		case stored == "asked" && live && req.Badge != "":
			state.Incoming = append(state.Incoming, req)
		}
	}
	return state, rows.Err()
}

// WipeExpiredReveals drops the sealed details of every reveal past its day,
// agreed or not, reporting how many it dropped. The rows stay until their
// thread goes, so an ID that has asked once still cannot ask again.
func (s *Store) WipeExpiredReveals(ctx context.Context, now time.Time) (int, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE reveal_requests SET sealed_for_asked = NULL, sealed_for_asker = NULL
		WHERE expires_at <= $1 AND (sealed_for_asked IS NOT NULL OR sealed_for_asker IS NOT NULL)`, now)
	if err != nil {
		return 0, fmt.Errorf("wipe expired reveals: %w", err)
	}
	return int(tag.RowsAffected()), nil
}
