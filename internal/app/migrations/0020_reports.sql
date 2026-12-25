-- Reports, and what becomes of a post that a moderator removes.
--
-- Any reader can report a post, for one of a short list of reasons. The
-- moderators (0019) read what was reported and leave each post up or take it
-- out of sight. Nothing they remove is deleted at once: a post they take down
-- is held (0009) once more, for a reason of its own, and one of those the
-- content filter held that they reject stays held, and from then on the post is
-- marked as removed. It is in no public view and waits for nobody, any
-- moderator can put it back for a while, and a sweep deletes it once it has
-- been kept for as long as removed.go says.

-- What a post was reported for, one row for each post and category: how many
-- reports there have been, and since when they have been waiting for a
-- moderator. That is all there is. Nothing here, or anywhere, says who sent one.
--
-- opened_at is set by the first report and cleared by the moderator's decision.
-- After a post was left up, or put back, its categories count again from zero,
-- and one opens again only once several more reports of it have come
-- (reportsToReopen); after a post was taken down its counts stay as they were,
-- to say why it was.
CREATE TABLE IF NOT EXISTS reports (
    post_id   BIGINT NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    category  TEXT NOT NULL CONSTRAINT reports_category_known CHECK (category IN (
                  'child_abuse', 'threat', 'self_harm', 'about_me', 'sexual',
                  'contact', 'personal_info', 'harassment', 'spam', 'other')),
    count     INTEGER NOT NULL CONSTRAINT reports_counted CHECK (count >= 0),
    opened_at TIMESTAMPTZ,
    PRIMARY KEY (post_id, category)
);

-- The moderators' list reads the reports that wait and no others.
CREATE INDEX IF NOT EXISTS reports_open_idx ON reports (opened_at) WHERE opened_at IS NOT NULL;

-- removed_at is when a moderator, or whoever holds the key, took a post out of
-- sight. A removed post is held all along, so everything that keeps held posts
-- from readers keeps it from them. held_reason still says what the filter held
-- it for, or is 'taken_down' when it had been published before.
--
-- 'reported' is a post that its first report as being about the reader hides
-- until a moderator has decided. It waits with the reports, and not with what
-- the filter holds.
ALTER TABLE posts
    ADD COLUMN IF NOT EXISTS removed_at TIMESTAMPTZ,
    DROP CONSTRAINT IF EXISTS posts_held_reason_known,
    ADD CONSTRAINT posts_held_reason_known
        CHECK (held_reason IN ('', 'threat', 'grooming', 'self_harm', 'reported', 'taken_down')),
    ADD CONSTRAINT posts_removed_hidden
        CHECK (removed_at IS NULL OR held_at IS NOT NULL),
    ADD CONSTRAINT posts_taken_down_removed
        CHECK (held_reason <> 'taken_down' OR removed_at IS NOT NULL);

-- The posts under a legal hold: ones that the police or a court may still need.
-- Only the moderation key places a hold and lifts it. While it is there the post
-- stays what it is, whatever else would have become of it, and this has no
-- ON DELETE of its own on purpose: whatever forgets to look here first fails to
-- delete the post.
CREATE TABLE IF NOT EXISTS legal_holds (
    post_id   BIGINT PRIMARY KEY REFERENCES posts (id),
    placed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Taking an opening post down hides its thread, so threads.held_at, which
-- mirrors the opening post's (0009), can now be set on a thread that has
-- replies, and on one in the archive: neither could happen while every held
-- thread was one nobody had seen yet. The archive's days run on meanwhile, and
-- the sweeper leaves whatever in the thread has to be kept.
ALTER TABLE threads DROP CONSTRAINT IF EXISTS threads_held_not_archived;

-- The moderators' record has more things that can become of a post: a reported
-- one was left up (keep) or taken down, a removed one was put back, and one
-- that waited or was removed was deleted at once, which only the key does.
ALTER TABLE mod_actions
    DROP CONSTRAINT IF EXISTS mod_actions_known,
    ADD CONSTRAINT mod_actions_known
        CHECK (action IN ('approve', 'reject', 'delete', 'keep', 'take_down', 'put_back'));
