-- One more thing the content filter holds a post for: a web address, unless it is
-- of a site on its list of well-known study sites (known_sites.txt). What is at an
-- address can't be told from the words of the post, so a moderator decides.
ALTER TABLE posts
    DROP CONSTRAINT IF EXISTS posts_held_reason_known,
    ADD CONSTRAINT posts_held_reason_known
        CHECK (held_reason IN ('', 'threat', 'grooming', 'self_harm', 'link', 'reported', 'taken_down'));
