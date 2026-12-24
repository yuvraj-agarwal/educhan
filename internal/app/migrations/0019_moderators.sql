-- The moderators' way in.
--
-- The moderation key opens every moderation route there is: it deletes any
-- thread and changes any board, so it stays with whoever runs the server. These
-- tables let volunteers do the one thing the content rules need people for,
-- reading the held posts (0009) and deciding them, each under a name of their
-- own, and nothing else.
--
-- This is numbered 0019 although 0017 and 0018 are not here: other branches
-- hold those, and no two migrations may share a version.

-- One row for each moderator: the name whoever holds the key gave them, and
-- when they were added and removed. No address, and nothing else about them. A
-- removed moderator's row stays while the record below still has a decision of
-- theirs.
CREATE TABLE IF NOT EXISTS mods (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       TEXT NOT NULL,
    added_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    removed_at TIMESTAMPTZ
);

-- One name is one moderator, whatever its case, so that asking for a second
-- link for somebody finds them. A removed moderator's name is free again.
CREATE UNIQUE INDEX IF NOT EXISTS mods_name_idx ON mods (lower(name)) WHERE removed_at IS NULL;

-- What lets a browser in: a link that signs one browser in, once (is_link), or
-- a browser that has signed in. Either is a secret of 32 random bytes, and a
-- row holds only its SHA-256, so nobody can sign in with what is in here.
--
-- A link ends a day after it was made. A signed-in browser's expires_at is a
-- midnight, about a month after the browser was last used and moved at most
-- once a day, so the row says on which day that was and no more.
CREATE TABLE IF NOT EXISTS mod_sessions (
    secret_hash BYTEA PRIMARY KEY,
    mod_id      BIGINT NOT NULL REFERENCES mods (id) ON DELETE CASCADE,
    is_link     BOOLEAN NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS mod_sessions_mod_idx ON mod_sessions (mod_id);

-- The record of what became of each held post: one row for each, whoever
-- decided it. A null mod_id is the moderation key. It names the post by its
-- place, as the log does, and has nothing of what the post said or of the rule
-- it met; the daily sweep deletes a row after ninety days.
CREATE TABLE IF NOT EXISTS mod_actions (
    id        BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    mod_id    BIGINT REFERENCES mods (id),
    action    TEXT NOT NULL CONSTRAINT mod_actions_known CHECK (action IN ('approve', 'reject')),
    board     TEXT NOT NULL,
    thread_no BIGINT NOT NULL,
    post_no   BIGINT NOT NULL,
    acted_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS mod_actions_acted_idx ON mod_actions (acted_at);
