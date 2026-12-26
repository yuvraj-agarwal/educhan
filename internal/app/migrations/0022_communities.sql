-- University communities: boards such as @MIT, stored as "u-mit" and shown at
-- /u/mit/. Which universities there can be is a checked list in the code
-- (communities.go). What is here is whether each one is there, and whether any
-- of them is, so that one or all can be closed or taken away at once, without a
-- release.
--
--   open     readers can read and post
--   closed   readers can read, and nobody can post
--   off      nobody is told that it exists
--
-- A community gets its row the first time it is opened, never before: a release
-- older than this one knows nothing of any of it, and would show every such row
-- as a board like the others, open and with no notice on it.
--
-- Only a community is ever anything but open. A u- board from before this one
-- had no notice, no campus security number and no check that it was a
-- university's, so it is off until it is opened as a community.
ALTER TABLE boards ADD COLUMN IF NOT EXISTS state TEXT NOT NULL DEFAULT 'open';

UPDATE boards SET state = 'off' WHERE slug LIKE 'u-%';

ALTER TABLE boards
    DROP CONSTRAINT IF EXISTS boards_state_known,
    ADD CONSTRAINT boards_state_known
        CHECK (state IN ('open', 'closed', 'off') AND (state = 'open' OR slug LIKE 'u-%'));

-- The switch for all of them at once. A community is whichever is stricter, this
-- or its own. indexed is whether search engines may list their pages.
CREATE TABLE IF NOT EXISTS community_switch (
    id      BOOLEAN PRIMARY KEY DEFAULT true CONSTRAINT community_switch_one_row CHECK (id),
    state   TEXT NOT NULL DEFAULT 'off'
            CONSTRAINT community_switch_state_known CHECK (state IN ('open', 'closed', 'off')),
    indexed BOOLEAN NOT NULL DEFAULT false
);

INSERT INTO community_switch DEFAULT VALUES ON CONFLICT DO NOTHING;
