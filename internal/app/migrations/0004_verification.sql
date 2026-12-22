-- Institutional verification ("Verified Anonymity").
--
-- The privacy property these two tables exist to hold up is that nothing kept
-- with a post points to an address, or to the row its badge came from beyond
-- the label that row shares with its institution's other rows, within the
-- limits README.md sets out under "The privacy property, exactly". Three
-- deliberate omissions carry it:
--
--   * No email column. The uniqueness key is HMAC(EDUCHAN_VERIFY_SECRET,
--     normalised address); the address itself is never written to the database.
--   * No reference to posts or threads. There is no foreign key, and no column
--     either table could be joined on but the label a post's badge copies,
--     which matches every row of that institution at once: a badge on a post
--     says that somebody at that institution wrote it, and names the row only
--     where no other of them had been issued by the day of the post.
--   * No created_at, and no "last used" of any kind. An issuance timestamp
--     correlates with the posts made just after it, and a use timestamp
--     correlates with a specific post, so neither is recorded. expires_at is
--     the one timestamp kept — pruning needs it — and it is counted from the
--     end of the credential day the issuance falls in, a day that runs from
--     05:00 to 05:00 UTC (credentialDayEnd in verify.go), so it dates an
--     issuance only to that day. The day ends after the nightly sweep, not at
--     midnight, so that the transaction id the sweep gives every credential
--     row does not split it; credentialDayEnd says why, and what is left.
--
-- The pending table is the exception that proves the rule: a row there does
-- carry a fifteen-minute expiry, to the moment. It is deleted when its code is
-- confirmed, and once it has run out, at the next attempt at that code, the
-- next code request from anyone, or the nightly sweep, whichever comes first.
-- It never becomes part of the durable record.

CREATE TABLE IF NOT EXISTS verification_pending (
    -- One address may have one code in flight; a new request replaces it.
    email_hash BYTEA PRIMARY KEY,
    -- Handed to the browser in a short-lived cookie so the address never has to
    -- be sent a second time. Stored hashed, like the code.
    token_hash BYTEA NOT NULL UNIQUE,
    code_hash  BYTEA NOT NULL,
    -- The badge this address has earned, resolved from the domain allowlist at
    -- request time so confirming needs no second lookup.
    label      TEXT NOT NULL,
    -- Wrong guesses, capped in the application so a short code stays safe.
    attempts   INTEGER NOT NULL DEFAULT 0,
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS verification_pending_expires_idx ON verification_pending (expires_at);

CREATE TABLE IF NOT EXISTS verification_credentials (
    -- One active credential per address: re-verifying overwrites this row, and
    -- the previous credential_id_hash goes with it, which is what revokes it.
    email_hash         BYTEA PRIMARY KEY,
    -- SHA-256 of the random identifier inside the issued credential. Hashed so
    -- a database dump alone yields no usable credential.
    credential_id_hash BYTEA NOT NULL UNIQUE,
    label              TEXT NOT NULL,
    expires_at         TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS verification_credentials_expires_idx ON verification_credentials (expires_at);

-- The badge a post was made with, copied from the credential at posting time.
-- It is a label, not a reference: it matches every stored row of its
-- institution at once, and names a row only where no other of them had been
-- issued by the day of the post.
ALTER TABLE posts ADD COLUMN IF NOT EXISTS badge TEXT NOT NULL DEFAULT '';
