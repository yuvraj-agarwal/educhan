-- Reports, and taking a published post down.
--
-- Any reader can report a post, for one of a short list of reasons. The
-- moderators (0019) read what was reported and leave each post up or take it
-- out of sight. A post taken down is held (0009) once more, for a reason of its
-- own, so it is in no public view from that moment and changes nothing a reader
-- can see. Any moderator can put it back for fourteen days, and the first sweep
-- after them deletes it.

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
                  'sexual', 'threat', 'self_harm', 'contact', 'about_me',
                  'personal_info', 'harassment', 'spam', 'other')),
    count     INTEGER NOT NULL CONSTRAINT reports_counted CHECK (count >= 0),
    opened_at TIMESTAMPTZ,
    PRIMARY KEY (post_id, category)
);

-- The moderators' list reads the reports that wait and no others.
CREATE INDEX IF NOT EXISTS reports_open_idx ON reports (opened_at) WHERE opened_at IS NOT NULL;

-- 'reported' is the reason a moderator's taking a post down gives it. The
-- content filter gives the others.
ALTER TABLE posts
    DROP CONSTRAINT IF EXISTS posts_held_reason_known,
    ADD CONSTRAINT posts_held_reason_known
        CHECK (held_reason IN ('', 'threat', 'grooming', 'self_harm', 'reported'));

-- Taking an opening post down hides its thread, so threads.held_at, which
-- mirrors the opening post's (0009), can now be set on a thread that has
-- replies, and on one in the archive: neither could happen while every held
-- thread was one nobody had seen yet. The archive's days run on meanwhile, and
-- the sweeper waits for whatever in the thread waits for a moderator.
ALTER TABLE threads DROP CONSTRAINT IF EXISTS threads_held_not_archived;

-- The moderators' record has three more things that can become of a post: a
-- reported one was left up (keep) or taken down, and one taken down was put
-- back.
ALTER TABLE mod_actions
    DROP CONSTRAINT IF EXISTS mod_actions_known,
    ADD CONSTRAINT mod_actions_known
        CHECK (action IN ('approve', 'reject', 'keep', 'take_down', 'put_back'));
