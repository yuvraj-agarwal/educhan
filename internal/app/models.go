package app

import (
	"time"

	"github.com/yuvraj-agarwal/educhan/internal/media"
)

// Attachment is the image belonging to a post, as exposed by the API. Paths are
// rendered as URLs so clients never need to know how blobs are addressed.
type Attachment struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	ThumbURL    string `json:"thumb_url"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	ThumbWidth  int    `json:"thumb_width"`
	ThumbHeight int    `json:"thumb_height"`
	// Spoiler means the poster asked for the image to be covered until it is
	// clicked. ThumbURL is a real thumbnail regardless; covering it is the
	// client's job.
	Spoiler bool `json:"spoiler"`
}

// newAttachment is an image that has been written to the media store and is
// waiting for its database row.
type newAttachment struct {
	OriginalName string
	Image        media.StoredImage
	Spoiler      bool
}

// Site is what this server accepts that a client needs to know before it draws
// a posting form. It is configuration, the same for every caller.
type Site struct {
	// Uploads reports whether posts may carry an image at all. When it is
	// false every image post is refused with 403.
	Uploads bool `json:"uploads"`
	// MaxUploadBytes is the largest image the server takes, the limit behind
	// its 413. It is reported whether or not uploads are on.
	MaxUploadBytes int64 `json:"max_upload_bytes"`
	// Captcha reports whether an unbadged post, and a verification code
	// request, need an answer to the captcha (GET /api/captcha).
	Captcha bool `json:"captcha"`
	// Reveals reports whether the mutual reveal is switched on here at all.
	// Which boards offer it is each board's own setting.
	Reveals bool `json:"reveals"`
}

// Board is a top-level category threads are posted under.
type Board struct {
	ID          int    `json:"-"`
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// BumpLimit is the number of replies after which a thread stops moving back
	// to the top of the board.
	BumpLimit int `json:"bump_limit"`
	// ThreadLimit is how many threads a board keeps before the least recently
	// bumped ones are pruned.
	ThreadLimit int `json:"thread_limit"`
	// ImageLimit is the most posts with an image a thread may hold, the opening
	// post included. Zero means replies can never carry one.
	ImageLimit int `json:"image_limit"`
	// ArchiveDays is how long an archived thread is kept before the sweeper
	// deletes it.
	ArchiveDays int `json:"archive_days"`
	// Rules is the board's own rules text, shown alongside the site-wide ones.
	Rules string `json:"rules"`
	// Reminder is a tip shown above the button of the form that starts a thread
	// here. It is not a rule: nothing comes down for passing it over.
	Reminder string `json:"reminder"`
	// Reveals is whether threads here offer the mutual reveal, on a site that
	// has it switched on (Site.Reveals).
	Reveals bool `json:"reveals"`
	// Community is set on a university's community, for whoever reads it
	// (asReadersSeeIt), and on no other board.
	Community *Community `json:"community,omitempty"`
	// state is whether the board is open: always, but for a community.
	state communityState
}

// Post is a single message. Posts are numbered per board ("No. 42"), which is
// the identifier posters quote and the API exposes in URLs.
type Post struct {
	ID        int64     `json:"-"`
	No        int64     `json:"no"`
	ThreadNo  int64     `json:"thread_no"`
	Name      string    `json:"name"`
	Tripcode  string    `json:"tripcode,omitempty"`
	PosterID  string    `json:"poster_id"`
	Body      string    `json:"body"`
	OP        bool      `json:"op"`
	CreatedAt time.Time `json:"created_at"`
	// Badge is the institution the poster verified an address at, when they
	// chose to post with it. It says nothing about who they are beyond that. It
	// is a label, not a reference: it matches every stored credential of its
	// institution at once, and names one only where no other of them was valid
	// on the day of the post (README.md, "The privacy property, exactly").
	Badge string `json:"badge,omitempty"`
	// Attachment is the post's image, if it has one.
	Attachment *Attachment `json:"attachment,omitempty"`
	// Quotes are the posts this post links to; Backlinks are the posts linking
	// back to it. Both are limited to the current board.
	Quotes    []PostRef `json:"quotes"`
	Backlinks []PostRef `json:"backlinks"`
}

// QueuedPost is a post as a moderator is shown it, whichever of their lists it
// is on: where it is or would appear, everything a reader sees of it or would
// see, and what is worth knowing before deciding it.
type QueuedPost struct {
	Board     string    `json:"board"`
	ThreadNo  int64     `json:"thread_no"`
	No        int64     `json:"no"`
	OP        bool      `json:"is_op"`
	CreatedAt time.Time `json:"created_at"`
	// Subject is the thread's, for an opening post, and empty for a reply.
	Subject    string      `json:"subject"`
	Name       string      `json:"name"`
	Tripcode   string      `json:"tripcode"`
	PosterID   string      `json:"poster_id"`
	Body       string      `json:"body"`
	Badge      string      `json:"badge"`
	Attachment *Attachment `json:"attachment"`
	// Replies is how many published replies an opening post's thread has: they
	// go out of sight with it and come back with it. It is zero for a reply.
	Replies int `json:"replies"`
	// Hidden is set while a report keeps the post out of sight until a moderator
	// has decided (heldReported).
	Hidden bool `json:"hidden,omitempty"`
	// ThreadHidden is set while the post's thread is out of public view with
	// its opening post, held or taken down, and ThreadExpired once the thread's
	// days in the archive are over and it is not coming back.
	ThreadHidden  bool `json:"thread_hidden"`
	ThreadExpired bool `json:"thread_expired"`
	// Reports is what readers reported the post for, the most serious first,
	// and empty for a post nobody reported.
	Reports []ReportCount `json:"reports"`
	// Campus is set for a post in a university's community.
	Campus *CampusSecurity `json:"campus,omitempty"`
}

// ReportCount is one category a post was reported for and how many reports of
// it there were. It is not how many people: one can report a post twice.
type ReportCount struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
}

// HeldPost is a post in the moderator queue: one the content filter kept back,
// or one that was removed.
type HeldPost struct {
	QueuedPost
	// Reason is what the content filter held the post for, which one that was
	// rejected keeps, or heldTakenDown for one that readers had seen.
	Reason string `json:"held_reason"`
	// RemovedAt is when the post was removed, UndoUntil how long any moderator
	// can put it back, and DeletedAfter how long it is kept: the first sweep
	// after that deletes it. All are nil for a post that was not removed.
	RemovedAt    *time.Time `json:"removed_at,omitempty"`
	UndoUntil    *time.Time `json:"undo_until,omitempty"`
	DeletedAfter *time.Time `json:"deleted_after,omitempty"`
	// LegalHoldSince is when the post was put under a legal hold, for a post
	// that is under one.
	LegalHoldSince *time.Time `json:"legal_hold_since,omitempty"`
}

// ModeratorState is a moderator as whoever holds the moderation key sees them:
// how many browsers they are signed in on, and whether a link made for them is
// still to be used.
type ModeratorState struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	AddedAt     time.Time `json:"added_at"`
	Browsers    int       `json:"browsers"`
	LinkWaiting bool      `json:"link_waiting"`
}

// ModAction is one entry of the moderators' record: what became of a held or a
// reported post, when, and by whom, which is empty for the moderation key. Like
// the log it names the post by its place, and says nothing of its words or of
// why it was held or reported.
type ModAction struct {
	At       time.Time `json:"at"`
	By       string    `json:"by"`
	Action   string    `json:"action"`
	Board    string    `json:"board"`
	ThreadNo int64     `json:"thread_no"`
	PostNo   int64     `json:"post_no"`
}

// PostRef points at a post elsewhere on the same board, carrying enough context
// for a client to build a link to it.
type PostRef struct {
	No       int64 `json:"no"`
	ThreadNo int64 `json:"thread_no"`
}

// Thread is the shared shape of a thread in every view. Reply counts and
// timestamps are maintained on write so listings need no aggregation.
type Thread struct {
	ID          int64     `json:"-"`
	No          int64     `json:"no"`
	Subject     string    `json:"subject"`
	Sticky      bool      `json:"sticky"`
	Locked      bool      `json:"locked"`
	Replies     int       `json:"replies"`
	CreatedAt   time.Time `json:"created_at"`
	BumpedAt    time.Time `json:"bumped_at"`
	LastPostAt  time.Time `json:"last_post_at"`
	AtBumpLimit bool      `json:"at_bump_limit"`
	// Images is how many posts in the thread carry an image, the opening post
	// included. Once it reaches the board's image limit, replies can still be
	// posted but cannot bring another image.
	Images       int  `json:"images"`
	AtImageLimit bool `json:"at_image_limit"`
	// ArchivedAt is when the thread was pushed off its board, nil while it is
	// live. An archived thread still loads but takes no replies, and is
	// deleted with its images once its board's archive_days have passed.
	ArchivedAt *time.Time `json:"archived_at"`
}

// ThreadSummary is a thread as shown on a board index page: the opening post
// plus its most recent replies.
type ThreadSummary struct {
	Thread
	OP Post `json:"op"`
	// OmittedReplies is how many replies are not included in LastReplies.
	OmittedReplies int    `json:"omitted_replies"`
	LastReplies    []Post `json:"last_replies"`
}

// CatalogThread is a thread as shown in the catalog: a dense tile with the
// opening post reduced to an excerpt.
type CatalogThread struct {
	Thread
	Excerpt string `json:"excerpt"`
	// Attachment is the opening post's image, shown as the tile's thumbnail.
	Attachment *Attachment `json:"attachment,omitempty"`
}

// ThreadDetail is a thread with all of its posts, used by the thread view.
type ThreadDetail struct {
	Thread
	Board Board  `json:"board"`
	Posts []Post `json:"posts"`
	// Reveal is who in the thread is open to a mutual reveal, and is left out
	// where the reveal is not offered. It is the same for every reader.
	Reveal *ThreadReveal `json:"reveal,omitempty"`
}

// ThreadReveal is the public half of a thread's mutual reveals: who has said
// badge holders may ask them for one, by the ID on their posts there.
type ThreadReveal struct {
	Open []string `json:"open"`
}

// RevealState is what one person's own browser is told about their reveals in
// a thread. Nobody else's browser can ask for it.
type RevealState struct {
	// PosterID is the ID on their badged posts in the thread.
	PosterID string `json:"poster_id"`
	// Open is whether they have said they may be asked.
	Open     bool            `json:"open"`
	Incoming []RevealRequest `json:"incoming"`
	Outgoing []RevealRequest `json:"outgoing"`
	Revealed []Revealed      `json:"revealed"`
}

// RevealRequest is a request between the browser's owner and PosterID.
type RevealRequest struct {
	PosterID string `json:"poster_id"`
	Badge    string `json:"badge"`
	// Status is set on a request the owner made: "waiting", "no_answer" or
	// "withdrawn". A request that was turned down is "waiting" until its day
	// and "no_answer" after it, exactly as one nobody looked at.
	Status string    `json:"status,omitempty"`
	Until  time.Time `json:"until"`
}

// Revealed is a reveal both people agreed to. Sealed is the other person's name,
// which only the owner's browser holds the key to; it is absent once Until has
// passed.
type Revealed struct {
	RevealRequest
	Sealed []byte `json:"sealed,omitempty"`
}

// BoardIndex is one page of a board's threads, newest bump first.
type BoardIndex struct {
	Board   Board           `json:"board"`
	Page    int             `json:"page"`
	Pages   int             `json:"pages"`
	Threads []ThreadSummary `json:"threads"`
}

// Catalog is every live thread on a board, ordered like the index.
type Catalog struct {
	Board   Board           `json:"board"`
	Threads []CatalogThread `json:"threads"`
}

// ArchivedThread is a thread as listed in its board's archive: enough to
// recognise it and follow the link, with the opening post cut to a short
// excerpt.
type ArchivedThread struct {
	No         int64     `json:"no"`
	Subject    string    `json:"subject"`
	Excerpt    string    `json:"excerpt"`
	Replies    int       `json:"replies"`
	CreatedAt  time.Time `json:"created_at"`
	ArchivedAt time.Time `json:"archived_at"`
}

// Archive is a board's archived threads, most recently archived first.
type Archive struct {
	Board   Board            `json:"board"`
	Threads []ArchivedThread `json:"threads"`
}
