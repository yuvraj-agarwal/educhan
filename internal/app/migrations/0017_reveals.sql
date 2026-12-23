-- The mutual reveal: two badge holders in one thread may each agree to show
-- the other a name, their institutional address, or both. Nothing here is
-- written unless EDUCHAN_REVEALS_ENABLED is on, and nothing about a reveal is
-- public but that an ID is open to one, which its owner chose.
--
-- What the tables deliberately leave out:
--
--   * No name and no address in the clear. Each person's details are sealed to
--     a key pair the other person's browser made for that thread and keeps to
--     itself, so neither the database nor a backup of it can open them, nor
--     can the server once the request that carried them is over.
--   * No reference to a credential, an address or an account. A person is the
--     poster ID their badged posts already show in the thread, which only
--     somebody holding the credential itself can work out
--     (posterSourceFor in identity.go).
--   * No created_at, answered_at or "last seen". The one date kept is the day
--     a request or what it released runs out, and it is a UTC midnight. As
--     with every table, a row's transaction id places it among the posts until
--     the row is written again.
--
-- Both tables go with their thread.

-- Whether a board's threads offer the reveal at all, on a site that has it
-- switched on. Off for any board a moderator opens until they say otherwise,
-- and for the boards where school students gather: Admissions, Exams and
-- Advice. The boards named here are the seeded set less those three.
ALTER TABLE boards ADD COLUMN IF NOT EXISTS reveals BOOLEAN NOT NULL DEFAULT false;

UPDATE boards SET reveals = true
WHERE slug IN ('math', 'phys', 'chem', 'bio', 'cs', 'eng', 'med', 'law', 'econ', 'lit',
               'his', 'phil', 'lang', 'grad', 'career', 'abroad', 'meta');

-- Somebody who has opened the door to a reveal in a thread, or asked for one.
CREATE TABLE IF NOT EXISTS reveal_parties (
    id         BIGSERIAL PRIMARY KEY,
    thread_id  BIGINT NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
    -- The ID on their badged posts in this thread, public there already.
    poster_id  TEXT NOT NULL,
    -- SHA-256 of a random token their browser made for this thread. The browser
    -- reads its requests with the token, so the credential does not travel for
    -- that.
    token_hash BYTEA NOT NULL,
    -- The public half of the key pair their browser made for this thread.
    public_key BYTEA NOT NULL,
    -- What they would show to somebody who asks; NULL while nobody may ask.
    offers     TEXT CONSTRAINT reveal_parties_offers_check CHECK (offers IN ('name', 'address', 'both')),
    CONSTRAINT reveal_parties_poster_key UNIQUE (thread_id, poster_id),
    CONSTRAINT reveal_parties_token_key UNIQUE (thread_id, token_hash)
);

-- One person asking another, once per pair and direction. The row outlives its
-- answer, so nobody can be asked twice by the same ID.
CREATE TABLE IF NOT EXISTS reveal_requests (
    asker_id         BIGINT NOT NULL REFERENCES reveal_parties(id) ON DELETE CASCADE,
    asked_id         BIGINT NOT NULL REFERENCES reveal_parties(id) ON DELETE CASCADE,
    -- What both would show each other, as the asked person offered it when the
    -- request was made.
    shows            TEXT NOT NULL CONSTRAINT reveal_requests_shows_check CHECK (shows IN ('name', 'address', 'both')),
    state            TEXT NOT NULL DEFAULT 'asked'
        CONSTRAINT reveal_requests_state_check CHECK (state IN ('asked', 'agreed', 'declined', 'withdrawn')),
    -- The asker's details, sealed to the asked person's key. Held back until
    -- they agree, and dropped if they decline or the asker withdraws.
    sealed_for_asked BYTEA,
    -- The asked person's details, sealed to the asker's key. Written by the
    -- same statement that records that they agreed, so there is never one half
    -- of a reveal without the other.
    sealed_for_asker BYTEA,
    -- A UTC midnight: when an unanswered request lapses, and once agreed, when
    -- the sealed details stop being served. The next sweep then drops them.
    expires_at       TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (asker_id, asked_id),
    CONSTRAINT reveal_requests_not_self_check CHECK (asker_id <> asked_id),
    CONSTRAINT reveal_requests_both_or_neither_check CHECK (sealed_for_asker IS NULL OR state = 'agreed')
);

CREATE INDEX IF NOT EXISTS reveal_requests_asked_idx ON reveal_requests (asked_id);

-- What the nightly sweep looks for: sealed details past their day.
CREATE INDEX IF NOT EXISTS reveal_requests_sealed_idx ON reveal_requests (expires_at)
    WHERE sealed_for_asked IS NOT NULL OR sealed_for_asker IS NOT NULL;
