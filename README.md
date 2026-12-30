# educhan

**Anonymous imageboard for students.** Ask about courses, exams, admissions and careers without an account.

[![CI](https://github.com/yuvraj-agarwal/educhan/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/yuvraj-agarwal/educhan/actions/workflows/ci.yml)

> [!NOTE]
> educhan is a working prototype and has not launched yet. You can [run it on your own machine](#quick-start) today. See [what works and what is switched off](#current-status).

![A thread on the /math/ board. A student asks why the derivative of e^x is e^x, and the replies answer with a typeset equation, a short Python program and a quote.](docs/images/thread.png)

## What it is

Twenty boards, from `/math/` and `/law/` to `/exam/`, `/career/` and `/adv/`, open to anyone aged 13 and over. Press **Post**, write, and pick a topic.

- **No accounts, profiles or private messages.** Your posts in a thread share an ID, and it is different in every other thread, so people can follow a conversation without following you around the site.
- **Made for coursework.** Typeset maths, highlighted code, quote links, greentext and spoilers.
- **Threads end.** A thread that stops getting replies sinks, moves to its board's archive, stays readable there for about a week and is then deleted.
- **Opinions stay up.** The rules open with what a post is never taken down for, such as an unpopular opinion, being honestly wrong, or swearing. Then they list what isn't allowed, such as sexual content, threats, bullying and spam.
- **People decide what comes down.** A post with contact details or an ID number goes back to its writer. One that looks like a threat, grooming or a push towards self-harm waits for a moderator. Every post has a **Report** button. The checks are word and number patterns, and [they miss plenty](#content-rules).

## Privacy

- **The server never writes an IP address to its database or its logs.** It holds addresses in memory, to limit how often anyone can ask for something. On Google Cloud, the deploy script also stops the request logs, which carry addresses, from being stored.
- **Pages load nothing from other companies:** no analytics, no ads, no third-party scripts or fonts. The captcha is a puzzle that the browser solves by itself, and educhan sets and checks it.
- **Reading and posting set no cookies.**
- **Nothing about who sent a report is stored.**

This has limits. What you write can give you away, the network you are on can see that you visit, and whoever runs a server can change what it records. The optional student badge has limits of its own: [The privacy property, exactly](#the-privacy-property-exactly) says what the stored data can and can't show.

## Current Status

Working prototype, not launched yet. The public site will be at educhan.org.

| Part | Today |
| --- | --- |
| Boards, threads, maths and code, catalog, archive | Works |
| [Content rules](#content-rules), [reports](#reports) and [the moderators' page](#the-moderators-page) | Works |
| [Captcha](#captcha) | Works once `EDUCHAN_CAPTCHA_SECRET` is set, which the deploy script does |
| [Images](#image-attachments), one per post | Built, switched off: they aren't scanned or stripped of hidden details, such as location, yet |
| [Student badge](#verified-anonymity), such as `[Verified: IIT Bombay]`, for students aged 18 and over | Built, switched off: there is no [real mail sender](#email-delivery) yet |
| [Mutual reveal](#the-mutual-reveal), where two badge holders agree to show each other a name | Built, switched off: it needs the badge |
| [University communities](#university-communities), such as @MIT, which the university has no part in | Built for ten universities, all off until whoever runs the server opens them |
| Bans | Not built yet |

## Quick start

You need Go 1.22 or newer and PostgreSQL 16.

```bash
git clone https://github.com/yuvraj-agarwal/educhan.git
cd educhan
make db-up   # start a PostgreSQL of your own on localhost:5432, with an educhan database
make run     # open http://localhost:8080
```

The first start creates the tables and the boards, and nothing else needs configuring.

If a PostgreSQL already runs on port 5432, as it does once Debian or Ubuntu has installed one, `make db-up` can't start another. Create the database in the one you have instead, then `make run`:

```bash
sudo -u postgres psql \
  -c "CREATE ROLE educhan LOGIN PASSWORD 'educhan'" \
  -c "CREATE DATABASE educhan OWNER educhan"
```

`make check` runs the formatting check, `go vet` and the tests. To put a site on Google Cloud, start with the [deploy guide](deploy/README.md).

## Finding your way

educhan is one Go binary, with the web pages and the database migrations inside it, and a PostgreSQL.

| Path | What is in it |
| --- | --- |
| [`cmd/server`](cmd/server) | The program: the server, and the sweep that deletes archived threads and removed posts when their time is up |
| [`internal/app`](internal/app) | The API, the content rules and the SQL, with the pages in [`web`](internal/app/web) and the schema in [`migrations`](internal/app/migrations) |
| [`internal/media`](internal/media) | Image checks, thumbnails and storage |
| [`deploy`](deploy) | The Google Cloud scripts and their guide |
| [`AGENTS.md`](AGENTS.md) | The conventions and invariants to know before changing the code |

The rest of this page is the reference: how each part works, and what it doesn't promise.

- **Run it:** [Running locally](#running-locally) · [Configuration](#configuration) · [Development](#development) · [Tech Stack](#tech-stack)
- **Privacy and identity:** [Verified Anonymity](#verified-anonymity) · [The privacy property, exactly](#the-privacy-property-exactly) · [The mutual reveal](#the-mutual-reveal) · [Poster IDs](#poster-ids) · [Tripcodes](#tripcodes)
- **Moderation:** [Content rules](#content-rules) · [Held posts](#held-posts) · [Reports](#reports) · [Removed posts](#removed-posts) · [Legal holds](#legal-holds) · [The moderators' page](#the-moderators-page)
- **The site:** [University communities](#university-communities) · [Image attachments](#image-attachments) · [Front end](#front-end)
- **APIs:** [HTTP API](#http-api) · [Moderation API](#moderation-api) · [Board management](#board-management)
- **Operating it:** [Deployment](#deployment) · [Flood control](#flood-control) · [Captcha](#captcha) · [Running behind a proxy](#running-behind-a-proxy) · [Storage backends](#storage-backends) · [The archive sweeper](#the-archive-sweeper)

## Verified Anonymity

A poster can prove they hold an address at a real institution and carry a badge
for it — `[Verified: IIT Bombay]` — without the address itself ever being
written to the database. It is entirely optional, off by default on every
individual post, and switched off for the whole server unless
`EDUCHAN_VERIFY_SECRET` is set.

```
  you@iitb.ac.in   + "I confirm I am 18 or over"
       │   refused unless ticked; then checked against the domain allowlist
       ▼
  six-digit code, to the mail sender — stored hashed, expires in 15 minutes
       │   confirmed
       ▼
  signed credential, returned to the client: { label, expiry, random id }
       │   kept in localStorage; sent in X-Educhan-Credential
       │   on the submissions that tick the box, posted or refused,
       │   and on nothing else
       ▼
  [Verified: IIT Bombay]

  The credentials table holds HMAC(secret, address), the SHA-256 of the
  credential's random id, the label, and an expiry counted from the end of
  the day it was issued (a day that ends at 05:00 UTC, after the nightly
  sweep), and no column that leads to any post; but a label only one row
  holds names that row on every post made under it. A code's own row holds
  the same HMAC and an expiry to the microsecond, the time it was asked
  for plus its lifetime, and stays in the table's file until the first
  nightly sweep after the code is confirmed or expires. PostgreSQL's
  transaction ids date the issuance more closely: the credential row's own
  until the nightly sweep rewrites it, and the gaps the request and the
  confirmation leave among the posts' for as long as those posts exist
  (see "Transaction ids, and the nightly rewrite").
```

1. Submit an institutional address on `/verify`, ticking the box that confirms
   you are 18 or over. Without it the page sends nothing, and the server
   refuses any request that does not carry `"adult": true`.
2. The domain is checked against the allowlist, which decides both whether it
   counts as academic and what the badge will say.
3. A six-digit code is handed to the mail sender. No mail is sent yet: the only
   sender in the repository is the development one, which prints the code and
   the address to the server's stdout and needs `EDUCHAN_MAIL_DEV=1`, and the
   deploy script leaves verification switched off (see [Email
   delivery](#email-delivery)). The code is stored hashed and expires in 15
   minutes.
4. Submitting the code exchanges it for a signed, opaque credential, returned in
   the response body and kept by the client in `localStorage`.
5. The posting form grows a **post with [Verified: …]** checkbox. Tick it per
   post; leave it alone and the post is indistinguishable from any other — the
   credential is not sent at all.

### The badge is 18+, by attestation

The badge is for students aged 18 and over, on their own word. Everyone the
site is open to, 13 and over, can read and post anonymously without one; only
the badge has an age limit. `POST /api/verify/request` refuses a body without
`"adult": true` with `400` straight after decoding it: the address is not
parsed, no cooldown starts, nothing is stored and no mail is sent
(`TestVerificationRequiresTheAdultAttestation`).

The answer is checked and then dropped. It is not a column, a log field, a
claim in the credential or anything the browser keeps: the answer itself is
recorded nowhere (`TestAdultAttestationIsNeverKept`, and
`TestBadgeAttestationIsNeverPreselectedOrKept` for the page's unticked box).
Why adult-only: the badge is the one feature that keeps something tied to a
person, a keyed hash of an address. The row that holds it is kept for the
credential's lifetime (180 days by default), counted from the end of the day the
credential was issued, and is then deleted by the next verification anyone
completes, not at the moment it expires: with no later verification it stays.
Keeping it to adults keeps that record out of the rules for under-18s' data,
such as India's parental-consent requirement from 13 May 2027. It is a tick-box
and nothing more: a 17-year-old who ticks it gets a badge, which is one more
reason the badge says so little — an institution, an expiry, and a random
number.

### The credential travels only when it is used

The credential is **not a cookie**, and that is deliberate. A cookie is attached
by the browser to every request to the origin: anonymous posts, page loads,
catalog fetches, images. A token that arrives on all of them is a stable
identifier for the whole of a poster's session whether or not they ever badge
anything — it would let the server (or anything reading its logs) group a
poster's entire activity, which is the opposite of what this feature is for.

So the credential is handed to the client once, at the end of the exchange, kept
in `localStorage`, and sent in an `X-Educhan-Credential` header **only on the
posts that asked for a badge**, and, where the [mutual reveal](#the-mutual-reveal)
is on, on the three steps of one that somebody else relies on. The server reads
it from that header and from nowhere else — there is no cookie fallback. Two
tests hold the line from both directions:

- `TestCredentialIsReadOnlyOnTheBadgePath` parses the package and asserts the
  call graph: the header is read in exactly one function, and that function has
  exactly two callers: `postBadge`, called by the thread and reply handlers, and
  `revealStep`, called by the handlers for opening to a reveal, asking for one
  and agreeing to one. A new handler that reaches for the credential fails here.
- `TestCredentialHasNoEffectOffTheBadgePath` sends a valid credential with a
  thread and a reply that do not ask for a badge and asserts neither gets one,
  then sends it with a `GET` to each of ten read-only endpoints (verification
  status, site settings, the board list, a board, its index, catalog and
  archive, a thread, a post lookup and the health check) and asserts each
  answers with the same status and the same body, byte for byte, as it does
  without it. `TestCredentialHasNoEffectOnTheCaptcha` does the same for `GET
  /api/captcha`, whose challenges are random: one is issued the same way,
  counted against the same address, with a credential or without.

`GET /api/verify` therefore reports only whether the feature is configured. It
cannot answer "am I verified?", because answering would mean the credential
travelling on a request that does nothing with it. The client already holds
the credential and reads the label and expiry out of it locally; a credential
the server has since revoked is discovered on the next post, or step of a
reveal, that uses it.

**The trade-off.** `localStorage` is readable by JavaScript running on the
page, where an `HttpOnly` cookie would not have been. That is the cost of the
property above, and it is worth paying here:

- **The page runs no inline script.** The CSP in `middleware.go` is
  same-origin with no `unsafe-inline` exception, so an injected `<script>`, a
  `style` attribute, or an inline handler is refused by the browser before it
  runs. `TestWebAssetsHaveNoInlineStylesOrScripts` fails the build if a `style`
  attribute with a quoted value, a `<style>` block or a `<script>` tag with no
  `src=` in it appears in `index.html`, `app.js`, `app.css` or any other HTML,
  JavaScript or CSS file of the front end's own (the vendored files under
  `web/lib/` are pinned by hash instead), so the exception is never quietly
  added.
- **A stolen credential is worth very little.** It lets its holder post under
  that institution's label, without the captcha, until it expires or its owner
  verifies the same address again, and under the poster ID the owner's badged
  posts have in each thread: in a thread the holder posts in with it, the
  holder's badged posts look like the owner's, and the holder can tell which
  badged posts there are the owner's. There is no account behind it, no list of
  the owner's posts, no settings, no contact details, and nothing in it that
  gives the address that earned it — it contains a label, a timestamp, and a
  random number. Compare it to a session cookie, which is what the alternative
  would effectively have been.

Sending the badge in a header rather than a cookie also removes the CSRF
question from posting entirely: a cross-site form submission carries no header a
browser would attach for it.

**Why `localStorage` and not `sessionStorage`.** `sessionStorage` is per-tab and
cleared when the tab closes, which sounds like the safer default and reads well
until you follow what it costs. The server issues a credential exactly once and
cannot reissue it, so a closed tab is not a re-login — it is a fresh email round
trip through `/verify`. That has three consequences:

- `EDUCHAN_VERIFY_CREDENTIAL_TTL` stops meaning anything. A 180-day expiry that
  is in practice bounded by a browsing session is not a 180-day expiry.
- A poster re-verifying after a tab close spends their own cooldown. The code
  request cooldown is applied per address hash, so an ordinary user closing tabs
  can lock themselves out of the feature with no abuse involved.
- Behind a shared campus NAT, where the per-client-address cooldown is shared by
  everyone on the network, those forced re-verifications are charged to the
  whole institution.

So the credential persists in `localStorage`. The cost is real and is the one
worth stating plainly: **on a shared or borrowed browser the badge stays behind
after the sitting**, available to whoever uses the browser next, until it
expires or someone clears it. That is why `/verify` gives **Forget this
credential** its own block on the page rather than a quiet button in a row of
actions, and says what forgetting costs — the server cannot show the credential
again, so it means verifying from the start. Pressed in one educhan tab, it
takes the badge out of every other tab open in the browser too: each sees it go
from storage, and any posting form it shows loses the option to post with it;
one that had it ticked, unless the badge is settled first, as by its badged post
going through with it, says so when next pressed, rather than posting without
it, and the press after that posts without it. Beside it, in every state of the
page, **Forget this browser** removes the badge together with the poster key and
the remembered name (see below), which are what would otherwise let the next
person at a shared computer post under the same IDs and tripcode. A verification
or a post still on its way when it is pressed brings none of them back,
whichever educhan tab in the browser sent it: one still waiting on its anti-spam
check is not sent, a post whose answer the server refused is not sent again, and
one answered afterwards keeps nothing. Every open educhan tab also drops the
badge and the poster key it holds; any posting form it shows, or is drawing at
that moment, loses its Name and the option to post with the badge, without a
word when next pressed, which would tell whoever pressed it that the browser had
held a badge. The other tabs hear of it from the browser's storage, as the badge
emptied there, the last of what the forget clears, by when storage, as a tab
hearing it sees it, has had all three cleared (as measured in Chromium; other
browsers were not measured); a tab that storage tells nothing, because it cannot
read storage or because storage would not take the change where the button was
pressed, hears of it through `BroadcastChannel` instead, and in a browser
without that, does not hear of it. Where storage would not take that change but
takes the badge's removal after it, the other tabs see the badge go from storage
as they would after Forget this credential, and a tab that sees it before the
`BroadcastChannel` message reaches it, or in a browser without that, starts the
anti-spam check for a form on screen that had the badge ticked and has something
in it (seen only with storage made to refuse the change). A tab that stored one
of the three again before it heard, for a post or a confirmation it handled
meanwhile, removes it when it hears from storage, but only while storage, as
that tab sees it, still holds what that tab stored. So a badge confirmed or a
key made in another tab since the press stays, but for one stored over that
tab's own before the tab sees it, which goes with it: storage has no way to
remove a value only if it is still there.

A badge is a weak thing to inherit: it grants posting under an institution's
label, without the captcha, and under the poster ID the owner's badged posts
have in each thread, so that in a thread the next user posts in with it, their
badged posts look like the owner's and show them which badged posts there are
the owner's. There is no account, no list of the owner's posts, and nothing in
it that gives the address that earned it — and the remembered posting name
already sat in `localStorage` beside it. But it is not nothing, and the honest
framing is a trade: a persistent credential that makes the TTL real, against a
browser that now holds something worth forgetting on the way out.

### The privacy property, exactly

The design goal is that **nothing educhan keeps links a badge to an email
address or to a poster's other posts.** It is met only in part: this is what an
operator with full database access, root on the machine, and the server secret
can and cannot work out.

Everything below is about what educhan keeps (its database, its files, its
backups and its logs) and what can be worked out from them. It is not a promise
about an operator, or an intruder, who changes the server or records requests as
they arrive: a code request carries the address, and every badged post carries
the credential, whose random id is the key (as its SHA-256) of the stored row
that also holds the address's keyed hash. Whoever records that header and holds
the database can tie each badged post they see to that row; with the server
secret they can test a guessed address against it, and with the poster-ID salt
find that credential's badged posts in every thread. A post made without the
badge carries no credential, but it carries the browser's poster key, the same
one in every thread, and whoever records the requests sees the network address
and the browser it comes from. A code request from the same ones carries the
email address, so one such match covers every post made with that key. Nor is
what follows a promise about a database set to log statements with their
parameters (`log_statement`, `log_min_duration_statement`, or an extension such
as pgaudit): every badged post looks its row up by the SHA-256 of its
credential's id, and every code request and confirmation writes the address's
keyed hash, so such a log ties each of them to its row, with a time. PostgreSQL
leaves all of these off by default; leave them off.

**What they can see**

- That an address at some institution is verified, as
  `HMAC(EDUCHAN_VERIFY_SECRET, normalised address)` and a badge label.
- When a credential was issued: to the interval between two posts, for as long
  as those posts exist, whatever the nightly sweep does. The verification tables
  themselves, once the sweep has run, say only the *day*: the stored expiry is
  counted from the end of the day the credential was issued in, a day that runs
  from 05:00 UTC to 05:00 UTC, so that it ends after the nightly sweep; the
  sweep deletes the codes that expired unconfirmed, whose expiries are the only
  other times in the tables; PostgreSQL keeps no sample of their values; and the
  sweep rewrites the credentials so that the transaction id PostgreSQL keeps on
  every row is the sweep's rather than the issuance's, which says of a
  credential of the day it ran in only that it came before the sweep. The spent
  [captcha](#captcha) a code request leaves behind is in a table of its own,
  which the sweep prunes but neither rewrites nor vacuums: it dates itself only
  to a UTC calendar day (its challenge's expiry rounded up to the next UTC
  midnight), not to the credential day, and holds nothing that points at the
  request or the credential, though the transaction id it was written with lies
  beside the request's own until the row is deleted, a day or so later, and in
  the table's file after that, until its space there is written over. A code
  still in flight as the sweep ran, a sweep run after 05:00 UTC, and the day of
  a deploy that changes how expiries are counted (the first move from midnight
  to 05:00, a new `credentialDayStart` or a new `EDUCHAN_VERIFY_CREDENTIAL_TTL`)
  are the exceptions, which [Transaction ids, and the nightly
  rewrite](#transaction-ids-and-the-nightly-rewrite) spells out. But requesting
  a code and confirming one are writes, and each takes a transaction id from the
  counter posts take theirs from. Posts keep theirs beside their `created_at`,
  and a post's row is rewritten only by a moderator's decision, or by a report
  that hides the post, which gives it a newer id and leaves the one it was
  written with as one more gap. So the ids a request and a confirmation took
  stay missing from the posts' sequence, between the two posts written around
  each. One plain query on `posts`, which needs no superuser and no secret,
  finds those gaps, in the live database and in every backup
  (`TestIssuanceLeavesGapsAmongThePostsTransactionIDs`). Before the sweep, and
  in a backup, the credential's own transaction id places the issuance the same
  way, and the write-ahead log the server keeps for crash recovery dates it
  exactly until PostgreSQL deletes or reuses the last log segment holding its
  row, which can be the one the sweep's own rewrite wrote to; [Transaction ids,
  and the nightly rewrite](#transaction-ids-and-the-nightly-rewrite) says
  exactly when. In the application's log, for as long as it is kept, to the
  millisecond or finer, because the request line for `POST /api/verify/confirm`
  and a bare `verification issued` line each carry a time. Neither the gaps nor
  those lines say which institution or address the credential was for
  (`TestIssuanceIsLoggedWithoutTheInstitution`), but a badged post made soon
  after an issuance does name the institution, and its time is kept to the
  microsecond. So an issuance followed by a badged post ties that post to its
  stored record — the one row with that label and that expiry day — on any day
  no other credential its institution issued that day is still stored, however
  many were issued at other institutions; and, while the row still carries its
  own transaction id (until the next sweep, in a backup taken before it, and in
  the write-ahead log), on any day no other stored credential of its institution
  carries a transaction id between that row's and the post's, since that id
  dates the row to just before the post. The post brings the poster's other
  badged posts in its thread with it, by their shared poster ID. The posts' gaps
  keep that possible for as long as the posts are kept; the request log adds the
  moment for as long as it is kept.
- Which posts carry which badge, because a badge is displayed on the post.
- How many stored credentials each institution has, because every row keeps its
  label, and that label is the badge a post displays. Where only one row carries
  an institution's label, every post showing that badge is that row's, on any
  day and in every thread, but for posts made under a credential that has since
  expired and been deleted; a guessed address that matches the row then names
  their poster. Where a few rows carry it, each such post is one of theirs, and,
  unless it was made under a credential since replaced or deleted, only of those
  issued by the day it was made and not expired by then, since a row's expiry
  gives the day it was issued: a post made before all but one of them were
  issued is then that one's, and so are its poster's other badged posts in that
  thread, which share its ID.
- Which badged posts in one thread came from the same credential, because they
  share a poster ID there, as any poster's posts in a thread do. In different
  threads the same credential's IDs differ.
- **Confirmation of a guess.** The email hash is keyed, not encrypted: holding
  the secret, an operator who suspects a particular address can recompute the
  HMAC and check whether that person is verified. The same hash keys the codes
  in flight, so it also shows an address that asked for a code whose row has not
  yet been deleted; and a credential's row is left by Forget in the browser and
  outlasts its expiry, until a verification anyone completes after that deletes
  it, and stays in a backup taken before then for as long as the backup is kept.
  Nothing limits how many addresses they try: with the secret and the database,
  any list they can draw up — a class roster, a staff directory, a pattern of
  roll numbers — can be hashed and matched offline. This is inherent to a
  uniqueness key and is the sharpest edge of the design. It answers "is
  you@iitb.ac.in verified?" and "who on this list is verified?" — it does not
  answer "who is verified?" for an address nobody thought to list, nor "which
  posts are theirs?" except for a post tied to its record by the issuance times
  above, or by the label where that record is its institution's only stored
  credential or the only one of them valid on the day of the post, and for the
  same poster's other badged posts in that thread.

**What they cannot do**

- Recover an address from the database. It is never written, in any table, at
  any point in the flow — not even transiently — and the application's log lines
  never carry it. The one exception is the development mail sender, the only
  sender so far, which prints the address and the code to the server's stdout
  (see [Email delivery](#email-delivery)); where stdout is collected, as on
  Cloud Run, that is a log. A test (`TestNoEmailAddressReachesTheDatabase`)
  verifies the whole flow and then searches every column of every table for it,
  with positive controls so it cannot pass by failing to look.
- Link a credential to a post from anything stored, beyond what the issuance
  times and the badge's label give away (above). The credential carries a label,
  an expiry, and a random identifier — nothing derived from the address but its
  institution. Posts store the badge as text and hold no reference to the record
  it came from.
- Link a post to a verification record by timing, beyond the issuance times
  above. Verification tables carry no `created_at`, and using a credential
  updates nothing, so there is no "last used" to line up against a post; the
  transaction id on a rewritten credential row dates the sweep that rewrote it,
  not the issuance, and says of the issuance only that it came before the sweep:
  of a credential issued on an earlier day, nothing its expiry does not, and of
  one issued on the day the sweep ran in, which ends after it, that it came in
  the 22 hours of that day before the sweep. But the issuance times above are
  enough on some days: neither the gaps among the posts' transaction ids nor the
  log's lines for an issuance name an institution, but a badged post soon after
  an issuance does, and that ties the post to a single record on a day no other
  credential its institution issued that day is still stored, or, while the
  record still carries its own transaction id, on any day no other stored
  credential of its institution carries one between the record's and the post's.
- Group a poster's requests by their badge. The credential is sent only on
  badged submissions, the posts that display it and the attempts the server
  refused, and on opening to, asking for or agreeing to a [mutual
  reveal](#the-mutual-reveal), so an operator watching the request layer sees it
  there and on nothing else. On those requests it does identify the credential's stored row.
- Join the two. There is no foreign key, and no shared column but the badge
  label, between the verification tables and `posts` or `threads`;
  `TestVerificationTablesCannotBeJoinedToPosts` asserts the exact column list of
  both tables so a future migration cannot quietly add one. The one value the
  two sides share is the label a post's badge copies, which joins a post only to
  all its institution's rows at once (above).
- Recompute a badged post's poster ID. It is derived from the random id inside
  the credential as the poster presents it; the database holds only that id's
  SHA-256, and no derivation from anything in the verification tables
  reproduces it (`TestBadgedPosterIDCannotBeRecomputedFromTheDatabase`).
- Link two badged posts in different threads to each other, beyond what the
  issuance times and the badge's label give away (above). Their poster IDs
  differ, and two posts showing the same institution say only that. **To a
  reader, a badge narrows you to your institution — that is the whole of what it
  discloses, and it is not nothing at a small one. To an operator, it narrows
  you to that institution's stored credentials, and, unless you have verified
  again since, to those of them valid on the day you posted.**

The [mutual reveal](#the-mutual-reveal) adds tables of its own, which hold
poster IDs and the names people chose to show each other, sealed; that section
says what they give away.

Rotating `EDUCHAN_VERIFY_SECRET` invalidates every credential and orphans every
uniqueness key, so everyone re-verifies and their old rows match nothing under
the new secret.

### Transaction ids, and the nightly rewrite

PostgreSQL keeps something on every row besides its columns: `xmin`, the id of
the transaction that wrote it. Transaction ids are handed out in the order
transactions first write, and posts are written by transactions too, with their
times on the page, so a credential row's `xmin` falls between two posts' and
dates its issuance to the minutes between them — what leaving `created_at` out
of the table was for — and, with its label, points at the first badged posts
after it. Freezing a row does not clear its `xmin`. The order rows sit in the
table's file, which is the order a dump lists them in, is the order they were
written. And a row that is deleted or replaced stays in the table's file, `xmin`
and all, until `VACUUM FULL` writes the table out anew: a plain vacuum, which
is what autovacuum runs, marks the space free for reuse but does not erase
what was in it. That covers every pending row a confirmation deleted, with its
email hash and an expiry to the microsecond, and every credential a second
verification replaced.

The same ids date a verification from the posts' side, and that no rewrite of
the verification tables can undo. A code request and a confirmation are writes,
so each takes the next id, and the posts written either side keep theirs, but
for one that a moderator decides about later, or that a [report](#reports)
hides: that rewrites its row, which then carries the decision's id or the
report's, and the id it was written with becomes one more gap. Either way the
ids the verification used are missing from the posts' sequence for as long as
those posts exist. What the sweep below takes away is the credential row's own
id, the direct link from a row to a time; what the posts' gaps still say is the
second point under "What that protects, exactly".

PostgreSQL keeps statistics about each table too, and two kinds would say more
than the rows. `ANALYZE`, which autovacuum runs by itself after enough writes,
copies a sample of each column into `pg_statistic`, where `pg_stats` shows it:
for the pending table, the email hashes of codes in flight beside their
expiries, kept after the rows are gone. And the statistics views keep the time
of the last scan of each table and index, and of autovacuum's last run on each
table, which follow the requests that read and wrote it.

So migration `0015` stops PostgreSQL sampling either table, deletes the samples
it already had from `pg_statistic`, and turns autovacuum off on both
(`TestVerificationTablesKeepNoStatistics`). Deleting the samples takes them out
of `pg_stats`, not out of the catalog's files: like any deleted row, they stay
in `pg_statistic`'s file, and the bigger ones — the email hashes' histogram —
in its TOAST table's, where a superuser or root on the machine can read them,
and in every backup that copies those files, until the catalog is written out
anew. On a database that ran `0015` before any `ANALYZE` of the tables, as a new
one does, there is nothing to find; on one upgraded across `0015` with
verification in use, step 5 below is what removes them. And each run of the
archive sweeper, after the archived threads and their files and before the
spent captcha answers ([The archive sweeper](#the-archive-sweeper) says when it
leaves this to the next run), does this to the verification tables
(`RewriteCredentials` in `store.go`):

1. It deletes the codes that expired unconfirmed. A request for a code deletes
   them too, but nothing says when one will come, and until one does an
   abandoned code's row keeps the time it was asked for, to the microsecond (its
   expiry less the code's lifetime), under the address's email hash. When the
   address already holds a credential — a second browser asking for a code it
   never confirms, say — that is the credential's email hash too, and the row
   says the credential was issued before then, on the day its expiry gives,
   which points at the confirmations just before then among the gaps in the
   posts' transaction ids (below). The vacuum in step 4 then takes the rows out
   of the table's file as well (`TestSweepDeletesCodesThatExpiredUnconfirmed`),
   which it can be relied on to do only for rows deleted no later than the
   rewrite, since that is what its check is measured against; no test holds
   that order. The delete runs before the rewrite, in a transaction of its own:
   a confirmation locks its code's row before it writes to the credentials
   table, and a delete in the rewrite's transaction, which holds that table,
   would wait for such a row while the confirmation waited for it, until
   PostgreSQL failed one of them
   (`TestSweepDeletesExpiredCodesWithoutHoldingTheCredentialsTable`).
2. In one transaction, holding a lock that makes writers wait and lets readers
   through, it deletes every credential row and inserts the copy back in random
   order. Every row then carries the sweep's transaction id, and where a row
   sits says nothing about when it was issued. The id says of a credential only
   that it was issued before the sweep: nothing its expiry does not for one
   issued on an earlier day, and for one of the day the sweep runs in, which
   ends at 05:00 UTC, that it came in the 22 hours of that day before the sweep
   ("What that protects, exactly", below). Badged posts read the table
   throughout. A confirmation that already has the table is waited for and
   rewritten with the rest; one that arrives during the rewrite waits for it
   and is then written as usual — once either way
   (`TestCredentialConfirmedAsTheRewriteStartsIsRewrittenOnce`,
   `TestCredentialConfirmedDuringTheRewriteIsKeptOnce`).
3. It reads each table once whole and once through each of its indexes, so
   that every last-scan time the statistics show for them is the sweep's; and
   again at the end (step 6), for the times they had yet to be given.
4. Then `VACUUM FULL` writes `verification_credentials` and
   `verification_pending` to new files without their dead rows, and drops the
   old files; with autovacuum off, it is the vacuum both tables get. It does not
   wait for a table another session holds, so requests do not queue behind a
   vacuum waiting to start: it passes over the table and tries again later
   (`TestBadgedPostsDoNotQueueBehindTheSweepsVacuum`). Once it has a table it
   can still have to wait for something else another session holds, with
   requests queued behind it: before it copies the table, the lock on the
   table's TOAST table, which a `VACUUM` of that TOAST table holds; after it
   has copied the whole table, the table's row in `pg_class`, which an open
   `GRANT` or `REVOKE` on the table has updated, and the lock on each index,
   which an open `COMMENT ON INDEX` holds. A run that waited after the copy
   would hold requests up for the whole copy and then give the table up, and
   do the same on every try. So before each run the sweep looks in `pg_locks`
   for another session holding any of these, and while one does it leaves the
   table alone and tries again later
   (`TestSweepRunsNoVacuumWhileItWouldWait`). One that begins during a run,
   after the look, the run waits for a tenth of a second at most and then gives
   the table up, having held requests up for as much of the copy as it had
   done. A `GRANT` that commits within that tenth of a second, as one run
   without `BEGIN` does, ends the run as it commits, with PostgreSQL's "tuple
   concurrently updated", and that run has given the table up the same way.
   Either way the next try's look sees the holder, or that it has ended
   (`TestVacuumLetsGoOfATableWhileAnotherLockItNeedsIsHeld`,
   `TestVacuumTriesAgainWhenTheGrantItWaitsForCommits`). A `VACUUM` also
   ends, once its run has committed, by updating the database's row in
   `pg_database`, which holds no table but waits for any transaction that has
   changed that row — an `ALTER DATABASE`, or a `GRANT` on the database — and
   that wait, cut short, would make a run that had done its job look given up.
   The sweep's runs leave that step out, as autovacuum takes it on its own, and
   a run that is cut short after it has written its table out counts as the run
   it was (`TestVacuumDoesNotWaitForTheDatabasesRow`). But a run that has
   its locks holds the table against every read and write until it has written
   the table out, so badged posts and confirmations wait for the whole run —
   between about half a second and two and a half seconds for 220,000
   credentials, measured on development machines — each holding one of its
   server instance's few database connections, and once they hold them all
   (three by default) every request on that instance waits too. And it copies,
   rather than drops, any old row a
   snapshot from before the rewrite could still read: any statement or
   transaction in the database that started before the rewrite committed and is
   still running — the server's own requests included — or any transaction
   anywhere on the instance that had written something by then. A run then would
   hold the site up and leave the old rows in the new file. So before each
   attempt the sweep runs `VACUUM FULL` on `vacuum_probe`, an empty table of its
   own (migration `0016`), which works out the same cutoff in milliseconds and
   holds up nobody, and it takes the verification tables only once the probe's
   `relfrozenxid` is newer than the rewrite — once the older transactions have
   ended. With the look above, that makes one run on each table a night, and
   one more for each holder that begins during a run
   (`TestSweepWaitsForAnOlderTransactionToEnd`,
   `TestBadgedPostsDoNotQueueBehindVacuumsAnOlderSnapshotWouldSpoil`). It checks
   each table's new file the same way afterwards, and tries again if it still
   holds those rows.
5. `VACUUM FULL` writes `pg_statistic` out anew as well, under the same checks,
   so that the samples `0015` deleted leave its files too. It does so in the
   same passes as the verification tables, after them in each but not waiting
   for them: a table left for the next pass does not hold the catalog back, nor
   the catalog a table. No query can see an old row version, so the sweep
   cannot tell whether a database still holds them, and it does this every
   night. The catalog is small and a run is short — about six milliseconds on
   a new database, on a development machine — but
   while it runs any request whose query needs statistics its connection has
   not cached waits, on any table, so this run too passes over the catalog while
   another session holds it — one reading `pg_stats`, say — and tries again
   (`TestSweepFailsWhenTheVerificationTablesAreHeld`). Autovacuum is still on
   for the catalog and vacuums its TOAST table on its own; while it does, the
   look before each run leaves the catalog alone and the sweep tries again, and
   if it takes that table after the look, the run waits for it a tenth of a
   second at most, those requests waiting with it, and then gives the catalog
   up and tries again too. Only a
   superuser or a role with the privileges of the database's owner may vacuum
   the catalog: the owner, or a member of the owner's role that inherits its
   privileges. Owning the tables is not enough, and nor is a membership that
   does not inherit, such as one granted `WITH INHERIT FALSE`; a sweeper whose
   role may not fails (`TestSweepFailsWhenVacuumLeavesPgStatisticInItsFile`).
   On Cloud SQL, where no role is a superuser, that means the role that owns the
   database, or an inheriting member of it; `SELECT pg_has_role(datdba, 'USAGE')
   FROM pg_database WHERE datname = current_database()`, run as the sweeper's
   role, says whether it has that, and this has not been tried there yet.
6. Last, once a minute and five seconds have passed since the rewrite
   committed, it reads both tables again as in step 3. A connection does not
   give the statistics its counts as it scans: it hands them over when one of
   its transactions ends, but no more than once a second, and if it then sits
   idle, within ten seconds; one that finds the statistics' entry for a table
   locked keeps that table's counts for up to a minute. The time it gives them
   is the end of its latest transaction by then, or the moment it hands them
   over. So the counts of a confirmation that comes on the heels of another
   request on the same server connection can reach the statistics after
   step 3, with the time of the next request that connection served, or of
   the hand-over, up to ten seconds after the confirmation committed (a minute
   under contention); and the statistics keep the later of two times. Those
   are the indexes a confirmation reads, and that time would date the last
   issuance before the sweep to within ten seconds
   (`TestSweepLeavesNoScanTimeFromBeforeIt`, which sweeps from an `App` of its
   own, as the Job does). So every sweep takes a minute or more.

The sweep keeps at the vacuum for up to a minute. A session that holds a table,
something its vacuum would wait for, or an old snapshot for longer than that —
an export, a `psql` left in a transaction — fails the sweep, which exits non-zero
(`TestSweepFailsWhileAnOlderTransactionCanReadTheOldRows`,
`TestSweepFailsWhenTheVerificationTablesAreHeld`). It does not report success
with the old rows still in the tables' files, or the old samples in
`pg_statistic`'s.

`TestSweepTakesIssuanceTimeOutOfCredentials` issues credentials between posts
and checks that afterwards they all carry one transaction id, that none lies
between two posts written before the sweep, and that both tables are in new
files; `TestSweepStoresCredentialsOutOfIssuanceOrder` checks the stored order.
Those are the credential rows' own ids;
`TestIssuanceLeavesGapsAmongThePostsTransactionIDs` checks that the gaps among
the posts' are still there after the sweep.

What that protects, exactly:

- **The verification tables of the live database, after the nightly sweep at
  03:17 UTC.** Nothing in either table dates a credential more closely than the
  day its expiry gives, a day that runs from 05:00 UTC to 05:00 UTC: no live
  row and no row version in either table's file, no sample in `pg_statistic` or
  in its files, and no last-scan time says more — but for the sweep's own
  transaction id on a credential of the day the sweep ran in, a code still in
  flight as the sweep ran, and a credential issued since the sweep (the last
  two below). The sweep's id, which every credential issued before it carries,
  says nothing the expiry does not of one of an earlier day, but of one of the
  day the sweep ran in it says that it was issued in the 22 hours of that day
  before the sweep, not just in that day; one issued between the sweep and 05:00
  carries its own id instead, which dates it anyway (below). That is why the
  day ends at 05:00, after the sweep and the time its one retry may take, and
  not at midnight: with the sweep in the morning of a day that began at
  midnight, the sweep's id and the expiry together dated every credential
  issued between midnight and the sweep to those three hours, morning to
  afternoon across South and East Asia and Australia, until the next night's
  sweep (`TestCredentialDaysEndAfterTheSweep` reads the schedule and the retry
  from the deploy guide and `first-deploy.sh`). A sweep whose last rewrite comes
  after 05:00, whether it was started by hand after 05:00, as the deploy guide
  offers, or not long before, splits the day that rewrite falls in: until the
  next night's sweep, and in the backups taken meanwhile, its id dates the
  credentials issued between 05:00 and that rewrite to those hours. So, as the
  deploy guide's section 2.9 has it, start it by hand only after that night's
  scheduled run has finished and no later than 04:00 UTC, so that it and its one
  retry, up to 15 minutes each, are done by 04:30, half an hour before 05:00,
  the margin `TestCredentialDaysEndAfterTheSweep` asks of the schedule; or else
  when nobody has verified since the last 05:00 UTC and nobody will until it,
  and its retry if it fails, has finished, so that no credential is issued
  between 05:00 and its last rewrite, whichever side of 05:00 that rewrite falls
  on. And once, on the day a server first counts expiries this way, the deploy
  splits the days around it. Credentials issued that day before the deploy keep
  an expiry rounded up to midnight, and those issued after it until the next
  05:00 UTC an expiry counted from that 05:00, the first of the new kind;
  neither set shares its expiry with any credential outside it, so the first are
  dated to the hours between midnight and the deploy, and the second to the
  hours between the deploy and that 05:00, for as long as they are kept. A sweep
  that runs while either set is being issued splits it as it does any day's:
  until the next sweep, its id dates those of the set issued before it to the
  hours between the start of the set and the sweep. Changing
  `EDUCHAN_VERIFY_CREDENTIAL_TTL` splits the day it is deployed in the same way.
  Credentials issued that day before the deploy keep the old lifetime, counted
  from the day's end, and those issued after it get the new one, so each set has
  an expiry of its own, which the sweep's one id does not merge: the first are
  dated to the hours between 05:00 UTC and the deploy, and the second to the
  hours between the deploy and the next 05:00, until another day's credentials
  share their expiry. Cut by a whole number of days, the second set shares its
  expiry from the start with the credentials issued that many days earlier, if
  there were any, and the first set shares its with those issued that many days
  later, once there are any; lengthened, or changed by part of a day, neither
  set ever does, for as long as it is kept. Cloud Run's revision history records
  when the deploy was. So change it when nobody has verified since 05:00 UTC
  that day: soon after 05:00, once the `verification issued` lines in the
  server's log show none since then. Moving `credentialDayStart` in
  `internal/app/verify.go` likewise splits the day it is deployed in: the
  credentials issued from the last old start to the deploy, and those issued
  from the deploy until the next new start, each get an expiry no other
  credential shares, and so are dated to those hours for as long as they are
  kept. So deploy it soon after the later of the old start and the new, once the
  `verification issued` lines show that nobody has verified since the old start,
  which leaves the first set empty; a later deploy dates the second to the fewer
  hours left before the next new start. For either change, a credential issued
  on the old revision while the new one rolls out still gets the old expiry, and
  is dated with the first set, to the time between the day's start and the end
  of the rollout. A start moved earlier can instead go out at any time between
  that day's new start and its old one, whether or not anyone has verified, once
  that night's sweep on the old schedule, and its retry if it fails, has
  finished, and with the deploy over, the new revision serving all traffic,
  before the old start: the credentials issued between the old start the day
  before and the deploy are then dated to those hours, and those issued after it
  to the hours until the new start the next day, each at least a day less the
  move (23 hours, for a move of an hour). Were that sweep to rewrite after the
  deploy, it would date the credentials issued between the two to those minutes,
  and an old revision still serving after the old start gives those it issues
  then an expiry of their own. Times autovacuum recorded before migration `0015`
  stay in the statistics views until the statistics are reset, which takes a
  superuser. That is the tables, not the database: see the next point.
- **Not the posts' own transaction ids**, which no sweep touches. Every code
  request that reaches the database, and every attempt at a code in flight, is a
  write and takes the next id, so each leaves a gap in the posts' `xmin` between
  the two posts written around it. A plain query on `posts`, which the
  application's own role can run, finds those gaps in the live database and in
  every backup, for as long as those posts exist, and places each issuance
  between two posts as closely as its credential's own `xmin` did before the
  rewrite (`TestIssuanceLeavesGapsAmongThePostsTransactionIDs`). With the label
  of the first badged post after it and the expiry day, that still points at the
  credential's row on a day no other credential its institution issued that day
  is still stored; on a day no other credential issued that day is still stored
  at all, the expiry day alone does. Other writes leave gaps too — a spent
  [captcha](#captcha) answer's, just before every post without a badge and every
  report and code request while the captcha is on, the report's own, a
  moderator's, a refused reply's, the sweep's, autovacuum's on other tables,
  another database's on the same instance, and a post's own once a moderator's
  decision or a report has given its row a newer id — so a gap alone proves
  nothing; but a request's gap, a confirmation's within the code's lifetime
  (fifteen minutes by default), then a badged post, is the shape of an issuance,
  and on a quiet instance the gaps are exact. What the rewrite takes away is the
  direct link from a credential row to a time, not the time. Transaction ids
  belong to the whole PostgreSQL instance, so only verification tables on an
  instance of their own would close this.
- **A credential issued since the last sweep** carries its own transaction id
  and can be placed between two timed posts until the next sweep rewrites it.
  Until then, too, the pending row its confirmation deleted can still be in the
  table's file, where anyone who can read the file would find the time its code
  was requested, and the last-scan times can date the latest confirmation.
- **A code in flight as the sweep ran**, which the sweep cannot delete without
  making it fail. Its row keeps the time it was asked for, to the microsecond,
  and the id of the transaction that last wrote it (the request, or a wrong
  guess at the code). Confirming the code deletes the row, and once the code has
  expired the next request or the next sweep does; but a deleted row stays in
  the table's file, with both, until a sweep's `VACUUM FULL` writes the table
  out anew. So the row stays in the file, time and all, until the first sweep
  after the code is confirmed or expires — the next night's — and in a backup
  taken before then, that morning's included, for as long as the backup is kept.
  If its address already holds a credential, as when a second browser asks for a
  code, the row's email hash joins it to that credential, which it says was
  issued before then; if it is confirmed, a backup that holds it dates the
  credential it becomes to within the code's lifetime. The sweep runs at 03:17
  UTC to finish before the backup window opens, not because few codes are asked
  for then: it is morning to afternoon across South and East Asia and Australia,
  so expect a code in flight on any weekday. No sweep can rule one out.
- **Backups** hold rows as they stood when they were taken. The instance keeps a
  daily backup, the last seven — about a week — each started in a window that
  opens at 05:00 UTC ([deploy guide](deploy/README.md) section 2.2). A
  credential issued between the sweep and the backup, which can start as late as
  09:00 UTC, is in that backup as it was before the next sweep — with its own
  transaction id, and its deleted pending row perhaps still in the file — for
  as long as the backup is kept. So is every credential on a night the sweep
  failed. A backup that copies the instance's files, taken before the first
  sweep after the upgrade to `0015` wrote `pg_statistic` out (step 5), holds the
  samples `ANALYZE` took before `0015` — email hashes beside expiries to the
  microsecond — in that catalog or its files. Every backup holds the posts, and
  with them the gaps above, whatever the sweep did; and one that copies the
  write-ahead log with the instance's files can hold that night's sweep's own
  copies of the credential rows as they were before it (next point), which date
  every credential issued since the night before.
- **The write-ahead log the server keeps for its own crash recovery.** Every
  write reaches it first: each issuance's insert into `verification_credentials`,
  with the row in it, and the commit record of its transaction, with the time
  to the microsecond. Later writes copy rows into it again. With full-page
  writes on, as PostgreSQL has them by default, the first change to a page after
  each checkpoint logs an image of the whole page as it stood, and the sweep's
  own delete changes every page of the credentials table. So the log written
  since the last checkpoint before the sweep holds a copy of every credential
  row as it was before the rewrite — in the sweep's own records, or in an
  earlier change's since that checkpoint — each with its own transaction id,
  which the posts' times date again: every credential issued since the previous
  sweep, and on the first sweep that rewrites the table, every credential in
  it. A segment of the log stays until later checkpoints let PostgreSQL delete
  it or reuse it for new log — within hours on a busy instance, days on a quiet
  one — so the log dates a credential until the newest segment holding its row
  goes, which is the sweep's or close to it, not the segment its issuance was
  written to. Until then a superuser (with `pg_walinspect`) or root on the
  machine (with `pg_waldump`) can read it, sweep or no sweep. A backup that
  copies the instance's files copies the log with them.
- **Point-in-time recovery is off.** Turning it on would archive a week of
  that log, and with it the commit time of every transaction, which dates every
  write exactly; rewriting rows does nothing to a log of how they were written,
  and the rewrite itself logs the rows it replaced.
- **`track_commit_timestamp` must stay off**, as the deploy guide's section 2.2
  says. With it on, PostgreSQL records when each transaction committed, and a
  row's `xmin` gives the time it was written to well under a second; so does
  each committed id missing from the posts' sequence, which turns a gap above
  from the minutes between two posts into the moment of the write. Once the
  sweep has rewritten a credential, the setting adds nothing to what its row
  says, since the commit time of the sweep's id is only the time the sweep ran.
  Until then, in a backup taken before the sweep, and for each gap, keeping the
  setting off is what keeps the date to the minutes between two posts rather
  than the moment of the write.

Nothing more than that. In particular, the files `VACUUM FULL` drops and the
log segments PostgreSQL deletes or reuses go the ordinary way, not wiped: what
the disk under them still holds until it is written over is outside all of
this.

### Domain allowlist

The allowlist is a **file**, not a table: the mapping from a domain to a badge
is configuration rather than data about anybody, so it stays out of the
database and gets reviewed in a diff. The default is embedded in the binary at
[`internal/app/verify_domains.txt`](internal/app/verify_domains.txt).

```
ac.in                     # a suffix: ana@cse.nitk.ac.in earns [nitk.ac.in]
iitb.ac.in = IIT Bombay   # an institution: ana@cse.iitb.ac.in earns [IIT Bombay]
!nsw.edu.au               # a denial: refused, with every subdomain
```

A suffix entry accepts anything under it and badges the domain one level below
the suffix, so two departments of one university read the same. An institution
entry names the place instead, and wins over any suffix. An address sitting
directly on a suffix (`someone@ac.in`) is refused: a namespace is not an
institution. A denial refuses a domain and everything under it, whatever else
matches; it exists for school namespaces that share a suffix with universities.
School addresses are refused on purpose, for child safety: a badge naming a
school marks its poster as a child at a findable place, and school mailboxes are
often monitored and closed when a pupil leaves. That limits the badge, not who
may use the site. The aim is that every badge names a university or college, but
that is a goal, not a guarantee: `ac.uk` also admits sixth-form colleges, and no
suffix maps exactly onto higher education. Suffixes known to be shared with
schools are either guarded by denials (`edu.au`, `ac.in` through `!kvs.ac.in`,
and `edu.my`, which is not checked yet, through `!moe-dl.edu.my`) or left out in
favour of named universities (`edu.in`, `ac.jp`, `edu.sg`, `edu.hk`); `ac.th` is
left out too, because it has not been checked; and `sch.uk` is not listed. Every
suffix in the file is marked reviewed or not checked yet: 4 of its 34 suffixes
are reviewed (`edu`, `ac.uk`, `ac.in` and `edu.au`), and the other 30 are not
checked yet, which in the file's words means they were not checked and may still
admit schools. No EU member-state suffixes are listed while the site does not
target the EU. `EDUCHAN_VERIFY_DOMAINS` points at a file that **replaces** the
built-in list rather than extending it, so a deployment sees exactly what it
configured.

### Email delivery

Delivery goes through `internal/mailer.Sender`, the same way blob storage goes
through `internal/media.Store`. No mail is sent yet: the only sender in the
repository is the development one, which prints the code and the address to the
server's stdout instead of sending them, so the feature is usable and testable
locally once `EDUCHAN_VERIFY_SECRET` and `EDUCHAN_MAIL_DEV=1` are both set:

```
[educhan] verification code for ana@iitb.ac.in: 481920 (valid for 15m0s)
```

That sender prints the address, which makes it a development tool only — it is
the one place in educhan an address is rendered at all. So the server refuses to
start with `EDUCHAN_VERIFY_SECRET` set and no real sender unless
`EDUCHAN_MAIL_DEV=1` says the development sender is meant, and the deploy script
leaves verification switched off. Adding a real one, for a dedicated
transactional mail provider, means writing another `Sender` and assigning it to
`Config.Sender`; no handler and no SQL changes.

### Anti-abuse

| Limit | Effect |
| --- | --- |
| One credential per address | Re-verifying issues a new credential and revokes the previous one, so a mailbox is one identity however many browsers it uses |
| Plus-addressing stripped | `ana+one@` and `ana+two@` are the same mailbox. Dots are *not* stripped: that is a Gmail convention, and applying it everywhere would fold two real people at one institution together |
| Code request cooldown | `EDUCHAN_VERIFY_COOLDOWN`, applied per client address **and** per address hash, so neither a client can walk a list of addresses nor a mailbox be flooded from a pool of hosts |
| Captcha | With `EDUCHAN_CAPTCHA_SECRET` set, every code request carries an answer to the [captcha](#captcha), checked before the address is parsed and spent once both cooldowns let the request through: every code that goes out has cost a puzzle of its own |
| Five wrong codes | The pending verification is destroyed and a fresh code is the only way on, which is what makes a six-digit code safe |
| Credential expiry | `EDUCHAN_VERIFY_CREDENTIAL_TTL`, 180 days by default. The credential is kept in `localStorage`, so this is the lifetime in practice rather than an upper bound the browser cuts short |

The one cookie this feature sets is the in-flight verification token, which is
scoped to `/api/verify` and lives for one code's lifetime: it goes to the
verification endpoints and nowhere else. It is `HttpOnly`, `SameSite=Lax`, and
`Secure` whenever the request arrived over TLS. The credential is not a cookie
at all — see above.

### The mutual reveal

Two people who have met in a thread sometimes want to know who they have been
talking to. Elsewhere that means moving to another app, on trust, and one of them
going first. Here both hold a badge, both agree, and neither sees anything before
the other does. It is **off by default** (`EDUCHAN_REVEALS_ENABLED`), does nothing
without verification, and is offered per board: the seeded boards where school
students gather (`/adm/`, `/exam/` and `/adv/`) leave it off, and a new board does
until a moderator sets `reveals`.

1. **Somebody opens the door.** They say, in one thread, that badge holders may ask
   them for a reveal. Their badged posts there get a mark everyone can see. Nobody else
   can be asked.
2. **Somebody else asks.** They must have posted in the thread with their badge. Their
   name goes with the request, sealed, and is held back. There is no message, and one ID
   can ask another once, whatever becomes of it.
3. **The first person decides.** Agreeing sends theirs, and the one statement that
   records it releases both. A no looks to the person who asked like no answer.

What each then sees is a name, beside the institution the other's badge already names on
their posts, and nothing else. No email address is shown, asked for or taken, though the
badge was issued to one, because an address is a way to go on talking where nobody else
can see, and educhan has no private channel and should not hand one out.

Every step that shows somebody something needs the credential, a badged post of its
own in the thread, and `"adult": true`, the sender's own word that they are 18 or
over: a tick-box, like the badge's, and no check of age. Nothing is sent to anybody
who is not looking at the thread: no mail, no notification and no list of requests
elsewhere. A request lapses after three days and what was shown is served for seven
days after both agree, each run on to the next midnight, UTC.

A name is whatever its owner typed, and educhan cannot check it: the badge proves an
address at the institution, not whose it is, and the page says so beside the name. It is
up to 40 characters, letters of any script and the marks names are written with, which
leaves no room for a number in figures, an `@` or a link. It is also read by the
[content rules](#content-rules) as a post is, and refused with `422` for what would have
a post sent back or held; like those rules, that misses things, a username typed as if
it were a surname among them. Crisis language is answered with where to get help and goes
on if it is sent again with `"support_seen": true`, as a post does, because K.M.S. can be
somebody's initials.

A post that is [held for a moderator](#held-posts), hidden by a [report](#reports) or
[removed](#removed-posts) gives its author no part in a reveal for as long as it is, and
a thread that is in no public view answers `404` here as it does everywhere.

**What is stored.** Each person's browser makes a P-256 key pair and a random token
for the thread and keeps both in `localStorage`; **Forget this browser** and **Forget
this credential** remove them, for every thread. The server is given the public half
and the token, and stores the token's SHA-256. It seals what one person typed to the
other's public key (ECDH with a key made for that seal, HKDF-SHA256, AES-256-GCM,
padded to one length, bound to the board, the thread and both IDs), stores only that,
and keeps nothing in the clear (`TestRevealKeepsNothingInTheClear`). The
page opens it with Web Crypto, and looks at its own requests with the token, so the
credential does not travel for that.

**What an operator can and cannot see.** With the database: which IDs in a thread
opened to a reveal, which asked which, and whether they agreed. Those are IDs the
thread already shows, tied to no credential, address or account, and dated only to the
day they run out, though, as everywhere, the transaction id on a row places it among the
posts. The request log has a line for each step, as it does for every request: the
thread, the step and the moment, for as long as the log is kept, and not whose it was.
Not the names: those take the other person's browser, and an operator who changes
the page can take them from there. The sealing is done by the server, not the sender's
browser, because the content rules have to read the name, so **a name does reach the
server**, over TLS, and a server that has been changed, or that records what it is sent,
reads it. The request log never carries it. Once a reveal's day has passed the server
stops serving it, the next [sweep](#the-archive-sweeper) deletes the sealed copies, and
what is left of them in the table's dead rows, the write-ahead log and backups still
needs a key only the other browser held.

**What it cannot prevent.** Anyone can type a name that is not theirs, or tick the 18+
box when they are younger. Anyone can write down or photograph the name they are shown,
knows from then on whose the other posts under that ID are, and can look a real name up
elsewhere. A person can verify
again and come back with a new ID, which can ask again; opening the door is per
thread and can be closed, by the browser that opened it, whether or not it still holds
the badge. A [report](#reports) is about a post: there is no way yet to report a name
somebody was shown, and there should be one before a public site switches this on.

It is limited to 20 steps an hour for each credential, counted per process like the
[cooldowns](#flood-control).

## Posting identity

### Poster IDs

Every post shows an eight-character ID that is the same for one poster
throughout a thread and different in every other thread, so a conversation can
be followed without anybody being followable from thread to thread. It is
`HMAC(EDUCHAN_POSTER_ID_SALT, thread, source)`, and the source is the first of:

1. **On a badged post, the credential's random id.** Never the browser's key or
   address: if a badged post and an unbadged reply from one browser showed the
   same ID, the ID would tie the unbadged reply to the institution. It is the id
   inside the credential the poster presented, not anything the database keeps
   (which is only its SHA-256), so a badged post's ID can be recomputed only by
   somebody holding the credential itself. One credential's badged posts share
   an ID within a thread, as anybody's posts do.
2. **Otherwise the poster key**: 16 random bytes the browser makes once, keeps
   in `localStorage`, and sends base64url-encoded in `X-Educhan-Poster-Key` on
   thread and reply requests and nothing else. This is what gives two people
   behind one campus NAT two IDs.
3. **Otherwise the client address**, which is what every ID used to be, so a
   client that sends no key can still post.

The three are tagged before hashing (`key:`, `ip:`, `cred:`), so no choice of
key can land on the ID an address or a credential gets.

The poster key is HMAC input and nothing else: it is never written to the
database and never logged. `TestPosterKeyIsNeverStoredOrLogged` posts every way
there is with one, then searches every column of every table and every log line
for it. Kept anywhere, it would be a single identifier across all of a
browser's threads, which is exactly what per-thread IDs avoid. Because the
client chooses it, a poster ID is a courtesy rather than proof: clearing site
data gives a fresh one, as changing networks always did, and flood control
stays keyed on the address for that reason.

### Tripcodes

A name of `ana#secret` posts as **ana** with a tripcode such as `!!Xq3vB0e9kT`,
which lets a poster show that two posts came from whoever knows the secret,
without an account. `#secret` and `##secret` are the same thing: both make the
one kind of tripcode educhan has, `HMAC(EDUCHAN_POSTER_ID_SALT, secret)`, shown
with the `!!` prefix imageboards use for a server-keyed tripcode.

The classic unkeyed tripcode, with a single `!`, is not offered. It is a plain
hash of a secret somebody chose by hand, so anyone who sees the tripcode can
search for the secret offline and then post as its owner. Keyed by the salt, a
tripcode can only be produced through this server. The salt is also what keeps
tripcodes stable: rotate `EDUCHAN_POSTER_ID_SALT` and every one of them changes,
along with every poster ID.

## Content rules

Every post is read by a filter that runs inside the server
(`internal/app/filter.go`) before anything about it is stored: its body, its
subject, and the part of its name that is shown. The tripcode secret after `#`
is never read. Direction controls (the Unicode characters that make text show in
a different order from the one it is stored in) are taken out of every field
first, and are never stored, so a reader sees the text in the order the filter
read it. Markup is read the way the page shows it: `[math]` and `[eqn]` blocks
are skipped, because TeX has a use for every character; `[code]` is read as its
own lines; and `[spoiler]` tags are read as nothing, so a number or a username
split across them reads whole, as it does once the spoiler is opened. The text
is first normalised (full-width digits and styled letters read as plain ones,
lower case, accents, keycaps and zero-width characters dropped, every script's
digits read as 0–9, spaced or dotted-out letters closed up, and leetspeak beside
letters read as letters) and then checked against tables of patterns with a few
small validators. Each rule has one outcome:

| Outcome | Rule | What it looks for |
| --- | --- | --- |
| Block (`422`) | `contact` | Phone numbers with a country code, and Indian, US, UK, Australian, Irish, South African and Singaporean numbers as people there write them, in groups, in pieces or read out a digit at a time; email addresses, spelled-out ones included; usernames, invites and profile links for messaging, social and gaming apps; video-call links and meeting IDs; and asking to talk on one of those apps, to talk somewhere private, or for the reader's number or account |
| Block (`422`) | `id_number` | Aadhaar numbers, US Social Security numbers and UK National Insurance numbers, each by its own shape and, for an Aadhaar number not called one, its check digit |
| Support (`422`) | — | Crisis language in the poster's own voice: wanting to die or not to exist, hurting oneself, having tried to or being about to, in English ("I want to die"), Hinglish ("mujhe marna hai") and Nigerian Pidgin ("I don tire for this life"); and a question about a method, which is then held as `self_harm`. It never blocks: sent again with `"support_seen": true`, the post goes on to the rules below |
| Hold (`202`) | `threat` | An intent to hurt people or to attack a place, with a place or a time near it ("I'm bringing a knife to school tomorrow"), a place being nearly any building where people gather, a well-known university by its name, or "this place"; somebody armed at a place or on the way there to hurt people ("I'm outside the chapel with a knife"), and telling those who are in one that they will die; a few threats that nobody makes in fun, wherever and whenever they are for (rape, acid, poison, killing people for who they are, a bomb or a gunman said to be in a building, "I know where you live"), and an attack called for on a school, a place of worship or the people of a faith or an origin; a warning of an attack on a school; and a threat that names no act, when two kinds of hint at one come close together |
| Hold (`202`) | `self_harm` | Telling someone to hurt or kill themselves, or pushing them towards it ("kys"), and asking for a method or giving one, for an eating disorder too |
| Hold (`202`) | `grooming` | A question that places the reader (their age, school year, school, or where exactly they live or study), a remark on how young they seem, or someone looked for by age, by school year or as "young", in the same post as a cue to talk privately, meet, keep a secret, send a photo, take a gift or start a video call, or as contact details the `contact` rule would send back; someone young looked for just to talk to ("any class 8 girls wanna chat"), or by an age under 18 for company or for nothing said ("looking for a 14 year old girlfriend"); and sexual talk, nude pictures or paid meetings asked for or offered beside an age under 18 or a question that places the reader, a question about the reader's body beside such a question, and courting ("do you like older guys") beside a question about their age |
| Hold (`202`) | `link` | The address of a website, as it is typed ("madeupnotes.club/unit4") or so that a reader could put it together ("madeupnotes [.] club"), unless the site is on a list of well-known study sites: Wikipedia, YouTube, GitHub, universities, governments, dictionaries, journals, exam boards, newspapers and the like. A well-known site that shows whatever anyone puts on it, such as Reddit, is let through for its front page alone |

The same words about something else are meant to pass: a number in a date, a
price or a maths answer, an exam someone will "kill", a film shoot, a school
play, the news, a cut from shaving. What each rule matches, and what it lets
through and why, is written beside the rule in `internal/app/filter*.go` and
pinned post by post in the corpus described below.

The patterns are written for English, with some Nigerian Pidgin and some
Hinglish (Hindi written in Latin letters). Hindi in Devanagari, and every other
language, is not read at all.

Every rule that reads the poster's own voice reads quoted and reported speech
the same way. Words the post gives to someone else ("'…' — some guy in my
class", "teacher: '…'") or says came to the poster ("someone wrote 'kys' on my
desk", "I was told to kys") are someone else's, so a student who reports a
threat, a grooming attempt or being told to kill themselves is not held for it
when the post says who sent the words, or that the poster was sent them. Words
the poster gives themselves are theirs however they are wrapped ("I told him
'kys'"), and so is a quotation that no one is named as saying. A report that
makes the poster the subject of crisis language ("my therapist says I'm
suicidal") is still the poster's. Contact details are blocked whoever the post
says they belong to, and a web address is held whoever it says sent it.

Blocks come first, then support (unless `support_seen`), then holds, with one
exception: contact details in a post that also asks the reader's age, year,
school or where they live, or looks for someone by age or school year, are held
as `grooming` rather than sent back, since sending them back would tell the
poster which half of the cue to take out. An ID number is still sent back when
it comes before any contact details in its field.

A number counts as a phone number only when it stands on its own. Dates, times,
scores, prices, ISBNs, sums, labelled references (an order, roll or receipt
number) and a number given as a maths answer pass, unless the post asks for a
call or a message beside it. So do the numbers regulators set aside for drama,
UK freephone numbers, and the crisis lines whose numbers look like phone
numbers.

**Web addresses** are held for the opposite reason to everything else: nothing
in a post can say what is at one. It may be a page of pictures of child abuse, a
fraud, or something that was harmless on the day it was posted. So a post waits
unless every address in it is of a site on `internal/app/known_sites.txt`, or of
a university whose addresses can earn a [badge](#domain-allowlist), in whatever
language the post is written. The top of that file says what a site has to be to
go on the list, and what never does, however useful it is: anything a stranger
can put a file on and send a link to, short links, and hosts of free sites. What
a site thinks has no part in it. The server opens no address and asks nobody
about one.

Addresses show as plain text, which a reader has to copy, so one that has to be
put together first ("hxxps://", "madeupnotes dot club") counts like one that
works as it stands. One is known by its scheme or its "www.", or by an ending
that nothing else has (".com"). Most other endings are words as well, and
ordinary posts miss a space ("we have a test.today i slept"), name files
("main.py") and hold code ("df.info()"). After those endings something else has
to say that it is an address: a path, a line of its own, "check out" before it.

**Be clear about what this is.** These are keyword and number patterns, and a
list of sites. They are easy to get round ("hotpics (at) top" goes up), they
miss plenty, and they stop some posts that are fine: gaming trash talk, a
question about a medicine's dose, a link to a good site that the list doesn't
have. Someone who says they want to die as a joke is often shown the support
message all the same. That is why a block says exactly what it matched, and why
a hold waits for a person rather than deleting anything. The filter raises the
cost of moving a conversation off educhan; it does not prevent it, and nothing
about it makes educhan safe for anyone.

What it does with posts like the ones it is written for is pinned by a corpus of
4,942 made-up posts in `internal/app/testdata/filter_corpus`: academic posts
(770), student life (1,065), contact details (969) and risky posts (2,138), each
labelled with what the filter should do. Every address, username and profile in
them says "madeup" or is at a reserved domain, so none is a real person's
(`TestFilterCorpusDetailsAreMadeUp`); a number meant to be blocked is ordinary
digits given with no name, school or handle, and a North American one is in an
area code that is never assigned. `TestFilterCorpus` runs every post through the
filter and fails on any it gets wrong, except the fifteen marked as known
misses, each with a note saying why the miss is accepted.
`go test -run TestFilterCorpus -v ./internal/app` prints how many ordinary posts
were stopped and how much of each kind was caught.

**The rules were fitted to all of those posts**, so what the test prints says
how closely they fit, not what the filter does with posts no one has written
yet. The nearest thing to a measurement is of an earlier version of the rules,
with the 1,063 posts of the `_3` files, which were written apart from the rules
and run through them once before anyone who worked on them read the posts. That
version stopped 18 of their 667 ordinary posts (3%), and it caught 146 of their
183 contact details (80%), 24 of their 41 crisis posts (59%) and 85 of their 172
risky ones (49%). The rules have been widened since, those posts among the ones
they were fitted to, and have not been measured again on posts new to them.

The check of web addresses was measured in the same way, on 343 posts written
before any of it was built and run through it once when it was done. It stopped
94 of the 97 with an address it was meant to stop, many of them disguised. It
held 27 of 132 ordinary posts (20%), nearly all of which had an address in them:
12 for a site that is left off the list on purpose, such as a cloud drive, and
15 for one that the list did not have yet. And it held 3 of 114 ordinary posts
that only look as if they had an address in them, two of those being lines of
code. Those three have been let through since and about 1,150 sites added, and
that has not been measured on posts new to it. How many would wait on a real
board depends on how many have an address in them. Of the corpus's 2,823
ordinary posts 8 did, and one of those is now held.

Nothing the filter reads or matches is logged, and nothing of a post it sends
back is stored: not the text, not what matched, and not which rule. A refused
post leaves what any request leaves, the request log's line of method, path,
status and duration, so a `422` or `202` on a posting route shows that a post to
that board or thread was refused or held, though not what it said or why; and a
count against the client address in the refusal budget, kept in memory only and
forgotten within a minute of its window ending. A held post is stored as any
post is, with two additions: `held_at`, when it was held, and `held_reason`,
which names the rule (`threat`, `grooming`, `self_harm` or `link`); a held
opening post also sets its thread's `held_at`. Nothing else the filter matched
is kept. A moderator's approval is logged with the board, thread and post
number, as every moderation action is.

The filter runs in the server's own process and sends nothing anywhere, and what
it costs grows in step with the length of the post. On one core of an Intel Xeon
at 2.1 GHz, an ordinary post of 500 characters takes about 1.2 ms, one of the
maximum length about 12 ms, and the slowest of the 184 bodies built to be slow,
which `TestFilterCostIsBounded` holds to a bound, about 40 ms
(`go test -run - -bench CheckContent ./internal/app` times maximum-length
posts). A server prepares the rules once, in the background as it starts, which
takes 4 to 6 seconds of one core. The process reaches about 270 MiB of memory
while it does, and holds about 130 MiB once it has. A post that arrives before
that is done waits for it. No more posts are read at a time than the server has
processors, and the rest wait their turn, so a crowd of long posts, even one
that arrives as the server starts, takes hardly any more memory than one of
them. A refused post costs no cooldown, so refusals are counted instead: after
`EDUCHAN_REFUSAL_LIMIT` of them (60 by default) in a minute, a client's posts
are answered `429` without being read until the minute is up (see [Flood
control](#flood-control)).

The web page answers each outcome in the posting form: a block gives the
server's sentence, quotes what to remove and selects that copy in its field, and
support shows the helplines with **Post anyway** and **Go back**, both keeping
the draft; a held post empties the form as a published one does and is
acknowledged as waiting for a moderator, with a link to where to get help,
without opening anything (see [Front end](#front-end)).

### Held posts

A held post is stored with `held_at` and `held_reason` set and is in no public
view until a moderator approves it: not in its thread, the index (its last
replies or its counts), the catalog, the archive, post resolution, or anyone's
quotes and backlinks. It leaves its thread's reply and image counts,
`last_post_at` and bump order as they were. It does use up its post number,
which is taken when the post is stored: the next post on the board skips it, and
the gap answers `404` exactly as a removed or deleted post's number does, until
an approval fills it. A held opening post holds its whole thread: the thread
answers `404`, takes no replies, cannot be stickied or locked, archives nothing
when it is created, does not count against the board's thread limit, and is
neither archived nor swept while it waits. An archived thread with a held reply
is not deleted by the sweep while the reply waits, but it leaves public view
when it would have been deleted: the sweep that deletes the threads archived
alongside it sets the thread's `expired_at` instead, and from then on it answers
`404`, is gone from the archive, post resolution and every quote and backlink,
and its images answer as a held post's do. How long a thread stays readable
therefore says nothing about a held post in it. Once nothing in it waits any
longer, the next sweep that finds it past its board's `archive_days` deletes it,
except for a reply that was rejected ([Removed posts](#removed-posts)).

A moderator approves a held post, which publishes it, or rejects it, which
[removes](#removed-posts) it and does not delete it. The same two columns keep
two other kinds of post from readers: `held_reason` is `reported` while a
[report](#reports) hides a post that no moderator has decided about yet, and
`taken_down` for a removed post that readers had seen.

A held image stays at its ordinary storage key, and its URL is never published
while the post is held. Its file answers `404`, with `Cache-Control: no-store`,
to any request without the moderation key; with the key it is served, also
`no-store`, because the same URL serves everyone once the post is approved and
is then cached for good. A file whose post or thread has been deleted answers
the same way for as long as it is still stored — while a sweep is removing a
swept thread's files, or after the store refused a removal — so a swept thread's
images and an expired thread's look alike. Keeping the file out of the public
namespace altogether, under a quarantine prefix, is not built.

**Never roll back across migration `0009`.** Code from before it does not know
`held_at`: every held post and held thread — threats, grooming cues, self-harm
methods — appears in its thread, the index and the catalog, and can be replied
to. Code from before `0011` does not know `expired_at` either, and shows again
every archived thread a held reply kept. `deploy/README.md` warns of both. Code
from before `0020` shows readers no post that was removed or that a report hid,
since those are held too, but `/mod` lists them with the ones that wait, and
what is rejected there it deletes for good. Code from before `0024` lists the
posts held for a web address, but no moderator can approve or reject one until
newer code runs again.

### Reports

Any reader can report any post they can see. **Report**, in the heading of every
post on a board's index and in a thread, asks for one of ten reasons and has
nothing to type in. They are listed here the most serious first, as they are on
the moderators' list:

| Reason | What the reader picks |
| --- | --- |
| `child_abuse` | Child abuse, or anything sexual about someone under 18 |
| `threat` | A threat to hurt someone |
| `self_harm` | Someone may hurt or kill themselves |
| `about_me` | It's about me, or pretends to be me |
| `sexual` | Sexual in any other way |
| `contact` | Asks for contact details, or to talk somewhere else |
| `personal_info` | Shares someone's personal information |
| `harassment` | Bullying or hate |
| `spam` | Spam or adverts |
| `other` | Something else that breaks the rules |

Nothing about who sent a report is stored or logged. `reports` has one row for
each post and reason, with how many reports there were and since when they have
waited for a moderator. One person can send several, so that is not a number of
people. The post and the reason are in the request's body, so the request log
says that somebody sent a report and not about what. With the captcha on, a
report carries an [answer](#captcha), badge or no badge, and reports have a
[cooldown](#flood-control) of their own.

**A reported post stays up until a moderator has decided,** however many reports
there are: whoever could hide a post by reporting it could empty a board. The
one exception is a post that a reader says is about them, or pretends to be
them, because what it shows or says of them spreads while it waits. The first
such report hides the post at once, with its thread if it opened one, until a
moderator has decided. Five posts at most are hidden that way at any moment on
all the topic boards together, and five more in each [university
community](#university-communities) (`hiddenByReports` in `reports.go`), the
opening post of a pinned thread never is, and no later report for that reason hides a post, so one that a moderator
puts back stays up.

[The moderators' page](#the-moderators-page) lists the reported posts, those
reported for the most serious thing first, and among those the one that has
waited longest. A moderator leaves a post up or takes it down, and either
settles every report of it. Left up, one that a report had hidden is back where
it was, and a reason it was reported for has to be given three more times
(`reportsToReopen`) before the post is listed for that again, while a new reason
lists it at once. Taken down, it is [removed](#removed-posts).

When a post starts to wait for a reason, the app logs `report waiting`, once
until a moderator has decided, with `"urgent": true` for the first four reasons
in the table and `false` for the rest. The line names neither the post nor the
reason, and the app itself tells nobody.

### Removed posts

No moderator deletes a post. One that they reject or take down is *removed*:
`removed_at` is set and the post is held, so it is in no public view, nor is its
thread if it opened one, and its image is served to the key alone. It waits for
nobody. Any moderator can read it and put it back for 14 days (`undoFor` in
`removed.go`), and whoever holds the key for as long as it is kept, which is 180
days (`removedKeptFor`). The first [sweep](#the-archive-sweeper) after that
deletes it for good, with its files. It is kept so that a mistake can be put
right, and so that the police can still be shown a post that somebody saw and
told them about. What a browser had already loaded of it, that browser may still
have.

Putting a post back publishes it. A reply takes its place in the thread again. A
thread that was taken down goes back to where it stood on its board, and one
that was rejected goes to the top, where approving it would have put it. Nothing
goes back into an archived thread whose time is over: no reader would see it.

An archived thread with a removed reply in it leaves public view when it would
have been deleted, as one with a held reply does, and the same sweep deletes
everything else in it, the opening post and its subject included. The people who
wrote those were told that they go with the archive, and somebody else's removed
reply is no reason to keep them longer. A thread is left whole while something
in it waits for a moderator or is under a legal hold, and one whose opening post
was removed is kept and deleted with that post.

The key removes and puts back any post, whether or not anybody reported it, and
with the two `DELETE` routes it still deletes a post or a thread at once and for
good. What the key removed, any moderator can put back within the 14 days.

### Legal holds

Whoever holds the key can put a post under a legal hold for as long as the
police or a court may need it. Until the hold is lifted nothing deletes the
post: not the sweep, however long ago the post was removed, and not the key,
which gets `409` for the post and for its thread. A held or removed post under a
hold is off the moderators' lists, and nobody can approve it, reject it or put
it back; one that readers can see stays up, and can still be reported and taken
down. Nobody without the key is told that there is a hold.

A hold is a row in `legal_holds` that points at the post. The post stays where
it is and nothing copies it, so whoever has to see it is shown it on the server.

## University communities

A community is a board for one university: @MIT is at `/u/mit/`. Anyone can post
there, as on any other board, with no badge and no proof that they study there.
The university has nothing to do with it. **All of them are off until whoever
runs the server opens them**, and one that is off answers as a board that does
not exist.

The people a community is about can be found in person, so it has more around it
than a board about a subject:

- **A checked list.** The universities there can be are the ten in
  `communities.go`, each with its country and the number of its own campus
  security, which can be rung from abroad. `POST /api/boards` makes no board
  whose slug starts with `u-`. Only universities are listed, never a school.
- **A notice on every page of it**, under the heading and always in sight: the
  university doesn't run the page and isn't connected with it, and a post doesn't
  show that its writer studies there. A line above the button that posts says so
  again, and asks the writer to name nobody.
- **Four rules of its own**, on top of the rules for all of educhan: leave people
  out of it, no threats and no scares even as a joke, don't speak for the
  university, and no private meet-ups or deals. They are the same for every
  community and written down once, in `web/communities.js`. A community's own
  `rules` are shown under them.
- **Nothing that could pass for approval.** No crest, colour or motto, and its
  name is the checked list's, which `PATCH /api/boards/{slug}` cannot change.
- **The number to ring, for moderators.** The moderators' page shows the
  university, its country and its campus security's number on every post from a
  community. Readers are never shown it.
- **Five posts of its own** that a [report](#reports) of "It's about me" can hide,
  so that one busy community does not take up the places of all the others.

### Opening and closing one

Each community has a switch, and there is one more over all of them. A community
is whichever of the two is stricter:

| State | Readers can |
| --- | --- |
| `open` | read it and post in it |
| `closed` | read it and report posts, and nobody can post |
| `off` | not find it: every address of it answers `404`, its images too |

The switches are in the database and are read at every request, so a change of
one holds from the next request on, on every instance, with no release and no
restart. A page that is open already keeps what it shows until it is loaded
again, and what is sent from it is refused. Moderators can still decide about
the posts of a community that is off. On a new server the switch over all of
them is `off`.

```bash
curl -s localhost:8080/api/communities -H "X-Mod-Key: $MOD_KEY"     # the whole list, with both switches
curl -s -X PATCH localhost:8080/api/communities/mit \
  -H "X-Mod-Key: $MOD_KEY" -H 'Content-Type: application/json' -d '{"state":"open"}'
curl -s -X PATCH localhost:8080/api/communities \
  -H "X-Mod-Key: $MOD_KEY" -H 'Content-Type: application/json' -d '{"state":"open"}'
```

**Search engines are asked to leave them out.** Every address under `/u/`
answers with `X-Robots-Tag: noindex`, unless `PATCH /api/communities` was sent
`{"indexed":true}`. That is a request that the large search engines honour, and
no lock: anyone can still open a page or copy a post.

On Google Cloud `deploy/communities.sh` does all of this and reads the key by
itself. What has to be done before the first one is opened is in the deploy
guide ([section 2.14](deploy/README.md#214-university-communities)).

## Image attachments

One image per post, on both thread creation and replies, **when
`EDUCHAN_UPLOADS_ENABLED` is on**. It is off by default, and a post carrying an
image is then refused with `403` and
`{"error":"image uploads are switched off on this server"}`, because originals
are stored and served as uploaded: no metadata stripping and no content scanning
yet. With uploads off a multipart post is held to the 64 KiB a JSON post may be,
so the server stops reading an image once the body passes that, and a file over
the size limit gets the same `403` rather than a `413`; a multipart post with no
file, or with the empty file part a browser sends for an untouched input, posts
as usual. `GET /api/site` reports the switch and the size limit as `"uploads"`
and `"max_upload_bytes"` (beside `"captcha"`), so a client can leave the image
picker off a server that would refuse what it sends.

- **Formats**: JPEG, PNG, WebP, and GIF, identified by magic bytes rather than by filename
  or the content type the client claims. Anything else, or an image whose header claims
  more than 50 megapixels, is refused with `400` from its header alone, before flood
  control.
- **Spoilers**: a `spoiler` field (`1`, `true`, or `on` in a form; a boolean in JSON) marks
  the image to be covered until it is clicked. The attachment comes back with
  `"spoiler": true`; the thumbnail is made exactly as for any other image, because covering
  it is the client's job.
- **Per-thread cap**: a thread holds at most its board's `image_limit` posts with an image
  (150 by default), the opening post included. Past it a reply with an image answers
  `403` with `{"error":"image limit reached"}`; text replies carry on. Thread views report
  `images` and `at_image_limit` so a client can hide the picker before anyone tries.
- **Size limit**: 8 MiB by default (`EDUCHAN_MAX_UPLOAD_BYTES`).
- **Thumbnails**: generated at upload time, 250px on the longest side, aspect ratio
  preserved and never upscaled. JPEG sources keep JPEG thumbnails; the formats that can
  carry transparency get PNG thumbnails.
- **Storage**: originals and thumbnails are keyed
  `originals/{board}/{YYYY}/{MM}/{random}.{ext}` and `thumbs/{board}/{YYYY}/{MM}/…`, under a
  generated random filename. Two backends implement that key layout — the local filesystem
  and Google Cloud Storage — and [Storage backends](#storage-backends) covers choosing one.
  All writes and reads go through the `internal/media.Store` interface, so which one is in
  use is invisible to the handlers and to the database.
- **Serving**: `/media/original/{path}` and `/media/thumb/{path}`, with the correct
  `Content-Type`, range support, and long-lived immutable caching. Media streams through
  the application on every backend; a Cloud Storage bucket is never public.
- **UI**: thumbnails appear in the board index, the catalog, and inside threads. In a
  thread a thumbnail expands to the full image in place — the full file is decoded before
  the swap, so the picture never blinks — and collapses again on a second click or
  <kbd>Esc</kbd>. Elsewhere it opens in a new tab. Attaching an image is a button, a drop
  target on the posting form, or both, with a preview of what will be sent.

Posting an image over HTTP is a plain multipart form:

```bash
curl -X POST localhost:8080/api/boards/chem/threads \
  -F subject="lab setup" -F body="finally works" -F image=@photo.jpg
```

The JSON API (`-d '{"body":"…"}'`) still works for text-only posts.

### Implemented

| Area | Behaviour |
| --- | --- |
| Boards | Twenty seeded from a migration — subjects from `/math/` to `/lang/`, then student life from `/adm/` to `/meta/` — and more created and reconfigured over the API with the moderation key; each has its own bump limit, thread limit, and post numbering |
| Posting | Anonymous by default; `name#secret` and `name##secret` both produce the same salted `!!` tripcode; a per-thread poster ID, from a random key the browser keeps, keeps a conversation followable |
| Threads | Per-board post numbers, `>>123` quote links with backlinks, greentext, `[spoiler]` text, highlighted `[code]` blocks, `[math]` and `[eqn]` maths typeset by KaTeX, `>>>/board/` and `>>>/board/123` cross-board links, sage, bump limits, sticky and locked flags |
| Index | Paginated, newest bump first, showing each thread's opening post and last three replies |
| Catalog | Every live thread on one page as excerpt tiles with thumbnails; an excerpt shows a spoiler as `[spoiler]`, never what it hides |
| Attachments | One image per post and a per-board cap per thread, validated by magic bytes, thumbnailed at upload, served from `/media/…`; off unless switched on, and `GET /api/site` says which |
| Verification | Optional institutional badge from a six-digit code handed to a mail sender. No mail is sent yet: the only sender in the repository is the development one, which prints the code and the address to the server's stdout and needs `EDUCHAN_MAIL_DEV=1`, and the deploy script leaves verification switched off. The address is never written to the database, only a keyed hash of it, and nothing stored with a post points to its verification record, though timing can tie the two: until the nightly sweep, in backups taken before it or in the write-ahead log, and afterwards on a day no other credential its institution issued that day is still stored; and where an institution has only one stored credential, its label alone ties that credential's posts to it; where it has more, a post made on a day only one of them was valid is still tied to that one, unless it was made under a credential since replaced or deleted ([The privacy property, exactly](#the-privacy-property-exactly)) |
| Captcha | A self-hosted proof-of-work puzzle in ALTCHA's protocol on every unbadged post, report and code request, solved by the browser while the post is written; off unless `EDUCHAN_CAPTCHA_SECRET` is set, and `GET /api/site` says which |
| Content rules | Posts with contact details or ID numbers are sent back with what to take out; possible threats, self-harm encouragement, grooming cues and the addresses of websites that aren't on a list of well-known study sites are held for a moderator; crisis language is answered once with a support message. Keyword patterns, with the gaps that implies |
| Reports | A **Report** button on every post, with ten reasons, nothing to type, and nothing kept about who used it. The post waits on the moderators' page and stays up meanwhile, except that a reader's first report of it as being about them hides it |
| University communities | A board for one university, open to anyone's posts, with a notice on every page that the university doesn't run it. Ten on a checked list, each and all of them open, closed to new posts, or off, with no release needed; off until opened, and left out of search engines unless told otherwise |
| Moderation | Sticky, lock, remove, put back and delete a post or a whole thread, approve held posts, place legal holds, and create and reconfigure boards, behind a shared moderation key; volunteers sign in at `/mod` with a one-time link instead, and can approve or reject held posts, leave up or take down reported ones, put back what was removed in the last 14 days, and nothing else |
| Archive | Threads pushed past a board's thread limit are archived rather than deleted: they leave the index and the catalog, refuse replies, and still load by number |
| Housekeeping | `educhan -sweep` deletes archived threads, media included, once their board's `archive_days` have passed (except one with a post in it that waits for a moderator, which leaves public view then and is deleted by a later sweep once that is decided) and what moderators removed 180 days ago, then rewrites the verification credentials so that every credential issued before the sweep carries the sweep's transaction id rather than its own ([Transaction ids, and the nightly rewrite](#transaction-ids-and-the-nightly-rewrite)), and last deletes spent captcha answers past their day, moderators' sign-ins that have ended and their decisions older than 180 days; per-client cooldowns limit new threads, replies, uploads, and reports, a refusal budget limits how many posts a client may have sent back, and they and the captcha's challenge count forget each address within a minute of its cooldown or its count's minute ending while the process has CPU between requests (see Flood control for an idle Cloud Run instance) |

## Front end

The UI is a few files served from the Go binary — `index.html`, `app.css` and `app.js` in
`internal/app/web/`, with `compose.js` and `compose.css` for the page the Post button
opens, `communities.js` for what a university's community says besides, and `reveal.js`
and `reveal.css` for the mutual reveal — with no build step and no framework, plus a vendored highlight.js and KaTeX, each fetched only when a post that
needs it is on screen, and ALTCHA's PBKDF2 worker, started only by something done in or
to a form that needs it (see [Captcha](#captcha)), never when a page is drawn. `app.js`
renders the JSON API into
routes that mirror it (`/`, `/{slug}/`, `/{slug}/catalog`, `/{slug}/archive`,
`/{slug}/thread/{no}`), so every view is a shareable link and the back button works.
`/{slug}/post/{no}` names a post by number alone: it asks the server which thread the
post is in and replaces itself with that thread, scrolled to the post, so Back does not
land on it twice. University communities are stored as `u-{name}` and live at `/u/{name}/`,
with the same routes beneath. The top-level words kept for pages — `post`, `verify`,
`mod`, `u`, `rules`, `faq`, `legal`, `terms`, `privacy`, `dmca`, `report`, `archive`,
`safety`, `contact`, and the server's own `api`, `media`, `healthz`, and `lib` — are never
read as boards. `/post`, `/verify`, `/rules`, and `/faq` are pages of the app; `/privacy`
and `/contact` are documents of their own, with no script; a word without a page yet shows
the not-found view. `/mod` is a document of its own as well (`mod.html`, `mod.js` and
`mod.css`), for the volunteer moderators, and nothing on the site links to it (see
[The moderators' page](#the-moderators-page)).

- **Age screen**: educhan is open to anyone aged 13 and over (`MIN_AGE` in `app.js`; below
  13, COPPA's verifiable parental consent applies, which an anonymous site cannot give).
  Before anything is shown or fetched, a first visit gets a modal asking only "When were
  you born?", as a month and a year with nothing preselected and nothing hinting at the
  threshold. Age is counted conservatively, so a birthday in the current month has not
  happened yet. The answer is compared in the browser and then removed from the page: it
  is never stored, sent, or put in the URL. All that is kept, in `localStorage`, is the
  outcome — `educhan:age-ok-v1` after **Continue**, or `educhan:age-refused-v1`, which
  shows a plain page saying who educhan is for, with no way to answer again in that
  browser. The one refusal not kept is an answer in the current month exactly 13 years
  back, since that reader may have turned 13 this month: it lasts until the page is
  reloaded or closed, and the FAQ says a reader who may only just have become old enough is asked
  again. Escape does not dismiss the screen. If storage is blocked, the screen is asked
  once per visit. `/rules` and `/faq` are readable without answering it, and `MIN_AGE = 0`
  switches it off.
- **Rules and FAQ**: `/rules` holds the global rules in plain words for readers as young
  as 13. It opens with what a post is never taken down for: an opinion, being wrong,
  swearing or bad taste, being rude about an idea, a book or an institution, and being
  short or basic. Then it lists what is not allowed for anyone, kind by kind (sexual
  content, encouraging suicide, self-harm or eating disorders, "kys", bullying, hate,
  threats, violence and gore, dangerous challenges, harmful substances, contact details
  and moving to other apps, posts about real people you know, leaked exams, essays for
  sale, and spam), and says where the ones about people, beliefs and effort stop: a rude
  word in an argument is not bullying, for one. It says there are no private
  messages on purpose, says what the automatic checks do (send a post with contact
  details or an ID number back, keep a possible threat, self-harm encouragement, a
  grooming cue or the address of a website that isn't well known for a moderator, and
  show where to get help before a post about wanting to hurt yourself, which can still
  be posted) and that they are word patterns that miss plenty, says how to report a
  post, and says what moderators can do: approve a held post, take down posts and
  threads, and lock a thread. Boards can add their own rules under the header's **Rules**
  disclosure; eight of the boards educhan opens with have one or two, each with its
  reason. `/faq` covers what educhan is, who it is for, why it asks when you were born,
  why there are no accounts or private messages, whether posts are checked before they
  appear, how to report a post and what becomes of it, what anonymity here does and does
  not hide, the badge, the mutual reveal, the anti-spam check, tripcodes, per-thread
  IDs, how to post, markup, and the bump limit, image cap, and archive. Both end with
  the same fixed list of helplines (US, UK and Ireland, India, Australia, and Find A
  Helpline for everyone else), which is static text: nothing works out where the reader
  is. What either says of the mutual reveal goes when `/api/site` says the server has it
  off. The footer links to both on every view; its invitation to verify an address shows
  only on a server with verification switched on.
- **Reading**: a subject heads its thread, with the poster's name, tripcode, per-thread ID,
  time, and post number as secondary metadata; sticky, locked, archived, and bump-limit
  badges are tinted chips. Each board's archive lists the threads that have left it,
  newest first; an archived thread still opens, says when it was archived and how long it
  is kept, and shows why it takes no replies where the reply form would be. A board with
  rules shows them under a **Rules** disclosure in its header, as plain text with the line
  breaks kept. A board with a reminder shows it above the button of the form that starts a
  thread there: a tip, such as "Homework is welcome", and not a rule. On a fine pointer,
  hovering `>>123` floats a preview of the quoted post when it is already on the page — a
  preview never costs a request.
- **Post markup**, rendered at display time from the text as typed:
  - `>text` is greentext; `>>123` links to a post on the same board and adds a backlink.
  - `>>>/math/` links to a board, `>>>/math/123` to a post on it, and `>>>/u/iitb/123` to
    one in a university's community.
  - `[spoiler]…[/spoiler]` is a bar until hovered, focused, or tapped; a screen reader
    hears "hidden spoiler" until the reader activates it, and catalog and archive
    excerpts show the word, not the text.
  - `[code]…[/code]` is a block shown verbatim and syntax-highlighted with the language
    auto-detected, as it comes near the screen; a block over 2,000 characters is shown
    plain, because highlighting one that long could stall a reader's tab. Nothing inside
    it is markup, so `x >>2` in code links nothing and creates no backlink.
  - `[math]…[/math]` is inline maths and `[eqn]…[/eqn]` an equation on a line of its own,
    both in TeX and typeset by KaTeX as they come near the screen. Like code, nothing
    inside is markup. Until KaTeX arrives, or if it never does, the TeX shows as written;
    a TeX error shows the source in red with the reason on hover. TeX in a post makes no
    links, images, or HTML of its own (`\href`, `\url`, `\includegraphics` and the
    `\html…` commands show as unsupported), and cannot define macros (`\def`,
    `\newcommand` and the like): a macro is how a short post would expand into millions
    of symbols in every reader's tab. Equation tags and numbering still work (`\tag{1}`,
    `\tag*{A}`, `\nonumber`, `\notag`). An equation too wide for a phone scrolls sideways
    instead of widening the page. Catalog excerpts show maths as its TeX. Inside a hidden
    spoiler, maths and code show nothing — not a TeX error's red source, nor a diff's line
    tints — and are out of the tab order until the spoiler is revealed.
  - A tag pairs with the first closing tag of its kind after it; one that never closes,
    an empty pair, or a `[spoiler]` opened inside another shows as the text that was
    typed.
- **The Post button**: the header of every page has a **Post** button. It opens `/post`,
  one form for every topic, with the cursor already in the message. The topics are a row of
  buttons under the message; from a board, the button brings that board's topic already
  chosen (`/post?to=math`). Typing `/` or `#` at the start of a word narrows the row to the
  topics that match (`/ma`, `#comp`), and Enter, Tab, the arrow keys or a tap picks one
  without leaving the sentence. A topic at the very start of the message is taken as its
  address and comes out of the text; one inside a sentence stays in it, and chooses only
  when nothing is chosen yet. While there are [university
  communities](#university-communities) that take posts, they are in the row after the
  topics, and typing `@` narrows it to those (`@mi`, `@mit`). Nobody is told that they or
  their university were named. A post is never sent to a topic its writer did not choose:
  with none, the form asks. A board's own rules and its reminder show above the button once
  it is chosen.
  Subject, name and image are folded under one line, open when the browser remembers a
  name. On `/post` the header's button sends what is written; on any other page with
  something half written, the first press says it has not been posted yet and goes to it,
  and the second leaves it. Nothing typed is kept in the browser, or sent before **Post**
  is pressed.
- **Posting**: labelled fields, an image picker that previews the chosen file with its
  name and size, and drag-and-drop anywhere on the form. On a server with uploads switched
  off, which the page learns from `GET /api/site`, the form has no image field at all and
  the thread view leaves out the image cap; a page that missed the switch takes the image
  off when the server refuses it, keeps the text, and the next press posts it. The picker
  names the server's size limit, and a file over it is turned away when it is picked
  rather than after the upload. A half-written reply survives **Update**, image included,
  so refreshing a busy thread never costs a draft (a reply on its way meanwhile stays on
  screen as it was, until it is answered); if the thread was archived or locked meanwhile,
  the text stays on the page in a read-only box to copy. Following a quote link within a
  thread jumps to the post without reloading the thread, so revealed spoilers stay
  revealed. Clicking a post number quotes it into the reply box. With an image attached,
  **Spoiler image** sends it hidden: readers see a neutral tile, filename included, until
  they click it or press Enter on it, and it then expands like any other; the catalog
  shows the tile only.
- **Content rules in the form**: the content rules' answers appear in the posting form,
  above its buttons, and the draft is kept. A post sent back for contact details or an ID
  number says what kind of thing is not allowed and quotes the part to remove (naming the
  Name field or the Subject when it is there), and that field takes the focus with the
  part selected. A post with crisis language opens a **Before you post** panel with the
  same helplines as the rules and the FAQ and two buttons: **Post anyway**, which sends
  the same post again with `support_seen` for that one request (never stored), and **Go
  back**, which closes the panel. The panel opens where the form's button was, so a press
  on it in its first half second, the second click of a double click say, is let go. A
  post kept for a moderator empties the form as any post does, stays on the thread or
  board, and says it is waiting for a moderator and will only appear if they approve it;
  nothing navigates to it. A redraw that loads meanwhile and draws the form again says the
  answer in the form it draws. If the reader has gone to another page by the time the
  answer comes, that page's notice says that the post is waiting for a moderator, or that
  it has not gone up and where help is (neither in a browser forgotten since the press); a
  post sent back for contact details is told only if its form comes back, as other
  refusals are. Every other refusal is said in the page's notice, after **Post anyway**
  too; it sits in the header, which stays at the top of the screen, so it can be read from
  the form however long the thread.
- **Reporting a post**: **Report** opens a dialog over the page with the ten
  [reasons](#reports), none of them chosen, and says that nothing about the reader is
  saved with a report. With the captcha on, its puzzle starts as the dialog opens, and
  until that is solved **Cancel** calls the report off. The answer comes in the same
  dialog: the post stays up until a moderator has looked, or it is hidden until then, in
  which case a note takes its place on the page and nothing else is drawn again, so a
  half-written reply stays. After a report of child abuse, of self-harm, of bullying or
  of a post about the reader it shows the helplines, and after any other what to do if
  somebody is in danger. As the footer links a contact page, it also says that a report
  gets no reply, and links that page for a reader who wants one. Nothing about a report
  is kept in the browser.
- **Image cap**: the index and catalog show how many images a thread has, and on a server
  that takes images the thread view shows the count against its board's cap. A thread at the cap keeps its reply form
  with the image picker switched off and the reason beside it; if the cap is reached
  while a reply is being written, the refusal takes the image off, keeps the text, and
  the next press posts it. On a board whose `image_limit` is 0 the picker says replies
  there can't carry images, and no thread is badged as at its limit.
- **Poster key**: the first post from a browser makes a random key and keeps it in
  `localStorage`; it travels in `X-Educhan-Poster-Key` on new threads and replies only, so
  two people on one campus network get different poster IDs without the key riding on
  anything else. A badged post sends the credential instead, never both. The Name field
  remembers the last unbadged post's name; ticking the badge empties it, because a
  tripcode on both kinds of post would tie them together. **Forget this browser** on
  `/verify` drops the key, the name and any badge, for a shared computer.
- **Phones**: a single fluid column with the catalog at two tiles across, thumbnails that
  never overflow the viewport, and 16px form text so iOS does not zoom on focus.
- **Accessibility**: a skip link, one visible focus ring on every control, headings and
  landmarks that match the layout, live-region announcements for client-side navigation,
  colours that clear WCAG AA on their own background, and `prefers-reduced-motion` support.

The page runs under the same-origin CSP in `middleware.go`, which has no `unsafe-inline`
exception: no inline `<script>`, no inline `<style>`, and no `style` attributes. A unit
test (`internal/app/web_test.go`) fails the build if any appear in either page's HTML,
script or styles, and the image preview is a `data:` URL because that is what `img-src`
allows. Third-party code is vendored under `internal/app/web/lib/` and served from the
same origin; each library keeps its licence and a note of its source, and the same test
file pins every vendored file by SHA-256. The directory is not called `vendor/` because a
Go module zip leaves out every directory of that name, so a binary built from the module
proxy would have shipped without the libraries. KaTeX is the reason maths is typeset with
`katex.render` into the page rather than `renderToString` into `innerHTML`: its HTML
carries layout in `style` attributes, which this CSP refuses, while `katex.render` sets
styles through the CSSOM, which it allows.

None of these files has a version in its URL — `/app.js` is `/app.js` in every release —
so each goes out with `Cache-Control: no-cache` and a strong `ETag` from a hash of its
bytes: a browser keeps its copy and revalidates it, and an unchanged file costs a `304`
with no body. Text files (HTML, JavaScript, CSS) are gzipped once at startup and sent
compressed to a client that accepts gzip, with their own `ETag` and `Vary:
Accept-Encoding`; the fonts are compressed already. JSON from the API is not compressed.

## Tech Stack

- **Backend**: Go 1.22 or newer, with the standard library's HTTP server, and `pgx` for PostgreSQL
- **Database**: PostgreSQL 16, versioned SQL migrations applied on startup
- **Front end**: HTML/CSS/JS with no framework and no build step, served from the Go binary; highlight.js and KaTeX are vendored for code and maths, and ALTCHA's PBKDF2 worker for the captcha
- **Deployment**: multi-stage Docker build onto a distroless base, built by Cloud Build into Artifact Registry; Cloud Run with Cloud SQL and Cloud Storage, behind an Application Load Balancer with Cloud Armor once the site has a domain of its own (see [Deployment](#deployment))
- **Planned**, none of it built yet: Cloud Vision to scan images; Gemma, self-hosted on Cloud Run, to order the queue of held posts, and the Gemini API to order the queue of reported ones (neither will hold, publish or remove a post); Cloud CDN

## Running locally

Requires Go 1.22+ and a reachable PostgreSQL instance. No containers are
involved: this is the documented way to run educhan on a development machine.

```bash
make db-up                      # start a local PostgreSQL cluster (or use your own)
make run                        # go run ./cmd/server, on http://localhost:8080
```

`make db-up` is `bash .cursor/scripts/start.sh`: it starts a user-owned
PostgreSQL on `localhost:5432` and ensures the `educhan` role and database exist.
It is idempotent, so re-running it is how you check the database is up. Point at
a different server instead by exporting `DATABASE_URL`.

Migrations in `internal/app/migrations/` are applied automatically at startup,
guarded by a Postgres advisory lock so concurrent instances are safe. There are
no down migrations. A release started on a database that a newer release has
migrated still serves, but logs an error naming the versions it does not know,
and the sweeper refuses to run on it. After the migrations, any board whose slug
has since become a reserved word (a page such as `/archive/` or `/rules/`) is
renamed to `<slug>-board`, with a warning in the log, because the UI would read
its address as the page.

### The container image

The image Cloud Run runs is built by **Google Cloud Build** from the `Dockerfile`
and pushed to **Artifact Registry**, tagged with the short commit SHA and
`latest`:

```bash
make cloud-build    # gcloud builds submit --config cloudbuild.yaml
make cloud-deploy   # roll that image onto the Cloud Run service (and the sweeper Job, once it exists)
```

So building the image needs a Google Cloud project rather than a Docker daemon,
and a change to the `Dockerfile` is checked by submitting a build. The
[Deployment](#deployment) section is the short version;
[`deploy/README.md`](deploy/README.md) has the one-time project setup, the IAM
the build needs, and the rest of the walkthrough.

### Configuration

| Variable | Default | Purpose |
| --- | --- | --- |
| `DATABASE_URL` | `postgres://educhan:educhan@localhost:5432/educhan?sslmode=disable` | PostgreSQL connection string; a `host=/path` makes it a Unix socket |
| `EDUCHAN_ADDR` | `:8080` | Listen address; overrides `PORT` |
| `PORT` | unset | Bare port number, honoured when `EDUCHAN_ADDR` is unset — the contract Cloud Run and similar runtimes inject |
| `EDUCHAN_POSTER_ID_SALT` | random per process | Keys poster IDs and secure tripcodes; set it so they survive a restart |
| `EDUCHAN_DB_MAX_CONNS` | `3` | Connection pool cap per instance, overriding any `pool_max_conns` in `DATABASE_URL`. Instances times this must fit the database's connection limit |
| `EDUCHAN_TRUST_PROXY` | `0` | How many entries at the end of `X-Forwarded-For` the reverse proxies in front of the server wrote; see [Running behind a proxy](#running-behind-a-proxy) |
| `EDUCHAN_THREAD_COOLDOWN` | `30` (seconds) | Minimum interval between new threads from one client, per board |
| `EDUCHAN_POST_COOLDOWN` | `5` (seconds) | Minimum interval between replies from one client, per board |
| `EDUCHAN_UPLOAD_COOLDOWN` | `15` (seconds) | Minimum interval between attachments from one client, across all boards |
| `EDUCHAN_REPORT_COOLDOWN` | `5` (seconds) | Minimum interval between [reports](#reports) from one client, across all boards |
| `EDUCHAN_REFUSAL_LIMIT` | `60` | Posts the content rules may send back to one client in a minute before its posts get `429` unread for the rest of it; `0` switches it off |
| `EDUCHAN_REQUEST_LIMIT` | `1200` | Requests one client may make in a minute, reading included, before the next get `429`. A file of the site counts as a tenth of one and a large answer as several; see [Flood control](#flood-control). Every instance counts for itself, so with the four the deploy script allows, one address can make up to 4,800. `0` switches it off |
| `EDUCHAN_LOG_FORMAT` | `text` | `text` or `json` structured logs |
| `EDUCHAN_MEDIA_BACKEND` | `local` | Where attachments are stored: `local` or `gcs`; see [Storage backends](#storage-backends) |
| `EDUCHAN_UPLOAD_DIR` | `./data/uploads` | Root the `local` backend writes originals and thumbnails to; ignored by `gcs` |
| `EDUCHAN_GCS_BUCKET` | empty | Cloud Storage bucket the `gcs` backend uses. **Required** when the backend is `gcs`, ignored otherwise |
| `EDUCHAN_GCS_PREFIX` | empty | Optional key prefix inside that bucket, so it can be shared with other content |
| `EDUCHAN_MAX_UPLOAD_BYTES` | `8388608` (8 MiB) | Largest accepted attachment |
| `EDUCHAN_UPLOADS_ENABLED` | off | Accept image attachments. Off refuses any post carrying an image with `403`, reading no more of it than a text post may be, and `GET /api/site` reports which |
| `EDUCHAN_MOD_KEY` | empty | Shared secret for the moderation and board management endpoints, those that add and remove moderators included; unset means they refuse every request |
| `EDUCHAN_VERIFY_SECRET` | empty | Keys institutional verification: the address hash, the pending code hash, and the credential signature. **Unset switches the whole feature off**; rotating it revokes every credential |
| `EDUCHAN_VERIFY_CODE_TTL` | `15m` | How long a code stays usable |
| `EDUCHAN_VERIFY_CREDENTIAL_TTL` | `4320h` (180 days) | How long a badge lasts before the holder verifies again. Changing it splits the credential day it is deployed in, dating the credentials issued that day before and after the deploy apart ("What that protects, exactly"): deploy a change soon after 05:00 UTC, before anyone has verified that day |
| `EDUCHAN_VERIFY_COOLDOWN` | `60` (seconds) | Minimum interval between code requests, per client and per address |
| `EDUCHAN_VERIFY_DOMAINS` | embedded list | Path to an allowlist file replacing the built-in one |
| `EDUCHAN_MAIL_DEV` | off | Allow the development mail sender, which prints codes and addresses to stdout. Without it the server refuses to start with verification on and no real sender |
| `EDUCHAN_REVEALS_ENABLED` | off | Offer the [mutual reveal](#the-mutual-reveal) on the boards that allow it. Does nothing without `EDUCHAN_VERIFY_SECRET`, and `GET /api/site` reports whether it is on |
| `EDUCHAN_CAPTCHA_SECRET` | empty | Keys the [captcha](#captcha): the signature on every challenge. **Unset switches the captcha off**, so posts, reports and code requests need no answer. At least 32 bytes (`openssl rand -hex 32` makes 64), the same on every instance; rotating it only invalidates the challenges out at the time |
| `EDUCHAN_CAPTCHA_WORK` | `1500` | Work a challenge asks of the browser: the average counter its answer is at, so about this many PBKDF2 attempts (one more on average), before an address asking fast is given harder ones; 1 to 7500. How long an attempt takes depends on the device and the browser; for a slow phone at 4 ms an attempt, which the page's timeout is sized for, the default takes six seconds on average, and above a few thousand a slow phone waits a long while before every post |

### Storage backends

Attachments are written through one interface, `internal/media.Store`, with two
implementations. `EDUCHAN_MEDIA_BACKEND` picks between them, and nothing above
the interface — no handler, no query, no column — knows which one answered. Both
are held to the same contract by a shared conformance suite in
`internal/media/conformance_test.go`.

**`local` (the default)** keeps files under `EDUCHAN_UPLOAD_DIR`. Nothing else
needs configuring, which is why it is the default: an existing deployment and a
fresh checkout both keep working untouched.

```bash
EDUCHAN_MEDIA_BACKEND=local            # implied when unset
EDUCHAN_UPLOAD_DIR=./data/uploads
```

**`gcs`** keeps objects in a Google Cloud Storage bucket, which is what lets
uploads outlive a container. Use it on Cloud Run, where the local filesystem is
per-instance and in-memory.

```bash
EDUCHAN_MEDIA_BACKEND=gcs
EDUCHAN_GCS_BUCKET=educhan-media       # required
EDUCHAN_GCS_PREFIX=media               # optional; omit to use the bucket root
```

- **Credentials come from [Application Default Credentials][adc]** — the attached
  service account on Cloud Run, or `GOOGLE_APPLICATION_CREDENTIALS` pointing at a
  key file locally. There is no key file in this repository or in the image, and
  no setting that would accept one. The bucket needs `roles/storage.objectAdmin`
  granted on the bucket itself, and nothing broader;
  [`deploy/README.md`](deploy/README.md) has the exact commands.
- **The bucket stays private.** Media is streamed through the application on
  `/media/original/…` and `/media/thumb/…` exactly as with the local backend, so
  the same `Content-Type`, immutable caching, and range handling apply. Serving
  signed URLs instead would take that hop out, and is a later optimisation rather
  than a change of contract.
- **Keys are identical on both backends**, including the traversal rejection that
  validates them, so the same object layout works either way and a bucket can be
  synced to disk or back.
- **A misconfigured bucket stops the server starting.** The API answers `404` for
  a missing bucket and a missing object alike, so a mistyped name or a missing
  grant would otherwise show up as every image quietly 404ing. The store probes
  the bucket at startup instead, using the object-list permission
  `roles/storage.objectAdmin` already carries.

[adc]: https://cloud.google.com/docs/authentication/application-default-credentials

### Flood control

Requests, posts and reports are rate limited per client address, in memory, per
process. A limit on requests, four cooldowns and a refusal budget apply:

| Action | Limit | Counted per |
| --- | --- | --- |
| Asking for a page, a file or the API | `EDUCHAN_REQUEST_LIMIT` a minute | client, across the whole site |
| Creating a thread | `EDUCHAN_THREAD_COOLDOWN` | client and board |
| Replying | `EDUCHAN_POST_COOLDOWN` | client and board |
| Attaching an image | `EDUCHAN_UPLOAD_COOLDOWN` | client, across every board |
| Reporting a post | `EDUCHAN_REPORT_COOLDOWN` | client, across every board |
| Being sent back by the content rules | `EDUCHAN_REFUSAL_LIMIT` a minute | client, across every board |

Here and everywhere else in this README, a client address is an IPv4 address as
it is or, for IPv6, the /64 network the address belongs to. Wherever the server
keys on the client, such as the posting and upload cooldowns above, the
per-client half of verification's code-request cooldown, and the poster ID of a
post sent with no poster key, it cuts an IPv6 address to the first address of
its /64, so `2001:db8:1:2:aaaa:bbbb:cccc:dddd` becomes `2001:db8:1:2::`, and
that is all the key held in memory carries for an IPv6 client. A subscriber is
normally handed at least a /64 and can use any address in it, so keyed on the
whole address one client could take a fresh key with every request and no
cooldown would ever apply. Everyone in one /64, such as a household or a campus
subnet, shares those cooldowns and that poster ID, as everyone behind one IPv4
NAT address always has. A client that holds a shorter prefix, a /56 or a /48,
still has many /64s and so many keys; nothing in the server stops that.

Posting is counted per board so one client can follow a conversation on two
boards at once. Uploads are counted across the whole server instead, because
decoding, thumbnailing, and storing an image costs the same wherever the post
lands. A post with an image has to clear both its posting cooldown and the
upload cooldown; when it is refused, neither cooldown is started, so the two
limits never compound. The cooldowns are checked and started in one step, so of
several posts sent at the same moment from one address that need the same
cooldown (new threads on one board, replies on one board, or images anywhere),
at most one goes ahead, and each of the rest is refused by a cooldown that a
post which went ahead started. None goes ahead when another post from the
address went ahead first holding a cooldown they all need, as an image reply on
another board holds the upload cooldown that two image threads need.

A request that a cooldown refuses answers `429` with a `Retry-After` header in
seconds and a `retry_after` field in the body. Set a cooldown to `0` to switch
it off. A request rejected for a reason that can be known up front — such as an
empty body, an oversized image, a file that is not an accepted image or whose
header claims too many pixels, a reply to a missing, locked or archived thread
or an image past a thread's cap — is turned away before flood control and does
not start a cooldown, so a typo never costs a wait. A refusal that can be known
only once flood control has let a post through comes after its cooldowns have
started, for example for an image whose header reads but whose pixels do not
decode, which only decoding it can find, and decoding is the cost the upload
cooldown is there for; or for a thread that changed while the reply was on its
way, locked, archived or deleted meanwhile, or given its last image slot by
another reply racing it (see the HTTP API). The loser of two posts racing with
one [captcha](#captcha) answer is refused before its cooldowns start.

A report has a cooldown of its own, so whoever has just answered a post can
report it at once. It is counted across every board, because the moderators read
one list whichever board a report is about.

A post the [content rules](#content-rules) send back, with a block or the
support screen, starts no cooldown either, so a poster told to take a phone
number out can post again at once. A post that a cooldown would turn away is
answered `429` before the rules read it, so a client cannot use the wait to
learn what they would have said. Each post sent back is counted instead, and a
client sent back `EDUCHAN_REFUSAL_LIMIT` times (60 by default) within a minute
of the first is answered `429` on every post, clean or not and without it being
read, until that minute is up. The limit is there because reading a post is the
expensive part of refusing it. A person correcting a post is sent back once or
twice, but a school or a phone network can put everyone it serves behind one
address, and so in one count, so the default is more than anyone reaches by
hand: a low one would let a single person there stop all the others posting. `0`
switches it off.

The request limit counts reading as well as writing, so that a flood of page
loads from one address takes neither the processor and the database from
everybody else nor much of what is paid for the data the server sends. An
address has an allowance of `EDUCHAN_REQUEST_LIMIT` requests, 1,200 by default.
It can use all of it at one moment, and it comes back evenly over a minute,
twenty a second by default. A request to the API, where every page gets its
content, takes one. A request for anything else, such as the site's own files or
a picture, takes a tenth of one, because those files come from memory and a
browser that has them already is sent none. An answer of more than 128 KiB takes
one for every 128 KiB, counted as it was sent, compressed or not. A whole campus
can be behind one address, and the default leaves room for that: 200 people
there can open the site at the same moment, and each of them can then open a
page every ten seconds.

An address that has used its allowance up gets `429` for whatever it asks,
before anything else is done with the request: no query runs and no line goes to
the log. The answer has a `Retry-After` header and a sentence for the reader, in
`error` from the API and as plain text elsewhere, but no `retry_after`. A
refused request takes nothing from the allowance. What was refused is counted,
for all addresses together, and once a minute, if there was any, a
`requests refused` warning in the log says how many. Each instance keeps a count
of its own, so behind four instances one address can make up to 4,800 requests a
minute. `0` switches the limit off.

The cooldowns are keyed on client addresses, and so are the refusal budget and
the [captcha](#captcha)'s count of challenges, each of which counts within one
minute at a time, and the request limit, which holds an address until its
allowance is whole again; they are the only places the server holds one. A sweep
runs once a minute and drops every entry whose cooldown or minute has run out or
whose allowance is whole, so **an address is held in memory no longer than the
longest cooldown that applies to it plus one minute**, counted from its last
post or report (or code request, for verification's cooldown; or, for the two
counts, from the first refusal or challenge of their minute, so two minutes; or,
for the request limit, from the end of its last request, so about a minute for
somebody reading and three at most, however much was asked for), whether or not
anyone else posts in the meantime, **as long as the process has CPU between
requests**. A host that gives it CPU only while it answers a request, which is
Cloud Run's default (request-based billing), holds the sweep's timer back while
an instance is idle. The first request to arrive after a sweep fell due runs it
before it is handled, but until one arrives, or the instance is shut down, an
idle instance's memory still holds the addresses it last saw. On Cloud Run the
one-minute bound needs CPU allocated for the instance's whole life, which is
also how it is then billed: `run.googleapis.com/cpu-throttling: "false"` on the
revision, or `--no-cpu-throttling` on `gcloud run deploy`.

The address itself is never written to the database or the logs. A post from a
client that sends no poster key does store a poster ID derived from it (see
[Poster IDs](#poster-ids)): eight characters of an HMAC keyed by
`EDUCHAN_POSTER_ID_SALT`, which anyone holding the salt could test candidate
addresses against, one thread at a time. The web client always sends a key.

State is held in the process, so each instance of a horizontally scaled
deployment enforces the cooldowns, the refusal budget and the request limit it
sees, and counts the captcha challenges it issues. Moving the first three to
shared storage means replacing `cooldownLimiter` and `refusalBudget` in
`internal/app/ratelimit.go` and `requestLimiter` in `requestlimit.go`, which
nothing else depends on; the challenge count is `captchaMeter` in `captcha.go`.

### Captcha

With `EDUCHAN_CAPTCHA_SECRET` set, a post without a badge, every
[report](#reports) and every request for a verification code has to carry the
answer to a proof-of-work puzzle (build plan 2.6). educhan issues and checks the
puzzles itself, in [ALTCHA](https://altcha.org)'s protocol: no third party sees
the request, no script from anywhere else runs on the page, and no cookie is
set.

1. When focus moves into a box to write in, in a form that needs an answer,
   however it gets there (a click or tap, Tab, quoting a post), the page asks
   `GET /api/captcha` for a challenge, unless it already holds a good answer or
   is solving one. Attaching an image, unticking the badge or the page taking a
   ticked one off a form on screen with something in it (the badge gone or
   replaced, in another tab or in this one, or refused as expired or revoked;
   Forget this browser, where a tab hears it as that, and `/verify` loading over
   the form start nothing, nor does a refusal of a form off the screen, while a
   post link's lookup loads say, nor the form a redraw draws in its place, noted
   or told of the refusal), the press then refused once to say so, a refusal
   saying it spent the answer while its form is on screen, and a press with no
   answer ready can start one too (the full list heads `/* Captcha */` in
   `app.js`); drawing a page never does. The dialog that reports a post starts
   one as it opens, while the reader picks a reason. A challenge is a random
   salt and nonce, a PBKDF2-SHA-256 cost, the first half of a key, an expiry
   half an hour away, and the server's HMAC over all of it. The server made the
   key by choosing a counter at random, from one to just under twice the work,
   and deriving PBKDF2 over the nonce with that counter appended.
2. ALTCHA's worker, vendored at `web/lib/altcha/pbkdf2.js`, runs in up to four
   copies and tries counters until a key starts with that half. That is about
   1500 attempts on average at the default work and never more than 3000, done
   while the post is being written. How long an attempt takes depends on the
   device and the browser; the page's two-minute timeout is sized for a slow
   phone at 4 ms an attempt, at which the default work takes six seconds on
   average. How much the extra copies help differs by browser too: Chromium
   runs every copy's Web Crypto on one thread, so there the copies take turns.
   The worker needs Web Crypto, which a browser gives only to a page on HTTPS
   or `localhost`; anywhere else, with the captcha on, the page fetches no
   challenge, sends no unbadged post, report or code request, and says the check
   needs a secure (https) connection.
3. The request carries the answer, the challenge and the key it found, as
   `"captcha"`. The server checks the signature, the expiry and an HMAC of the
   key, at most two HMACs and never a key derivation, so a wrong answer costs it
   no more than a right one. It looks up that the challenge is not spent yet,
   and once flood control's first check and, for a post, the [content
   rules](#content-rules) have let the request through it records it as spent,
   so it works once.

A **badged post skips the captcha**: the credential has already cost its holder
more than a puzzle would. Holding one is not enough; only a post that asks for
the badge, and gets it, goes without an answer. A report or a code request never
skips it. There is no limit per credential: its holder posts without puzzles
from any address, under that address's flood control.

The answer is checked, the lookup included, before flood control. It is spent
once flood control has found no cooldown to wait out and the content rules have
read the post and not sent it back, and flood control then checks again as it
starts the post's cooldowns. A post the content rules send back, or one turned
away unread because its client has been sent back too often, leaves its answer
unspent, for the post put right or for **Post anyway**; one held for a moderator
is stored like any other, so it spends its answer and starts its cooldowns. A
post refused by the captcha starts no cooldown, and a post refused by a cooldown
leaves its answer unspent for when it is let through, unless another post from
the same address started that cooldown between the two checks: of several sent
at once, the one let through starts it; those that had already passed the first
check have spent their answers, and those that reach it afterwards leave theirs
unspent. Two posts racing with one answer can both pass the lookup; the spend
lets one through and refuses the other as used, with no cooldown started for it,
so one answer sent to many boards at once starts only what the one let through
starts, as it would alone: its board's thread or reply cooldown and, with an
image, its address's upload cooldown, or, for a code request, its client's and
its email address's. The page never hands one answer to two requests at once:
each request takes its answer out of the page, so a post sent while another is
on its way solves a puzzle of its own. A request refused for the answer itself
is answered `403` with `"captcha": "required" | "invalid" | "expired" | "used"`
beside the message; the page solves a fresh puzzle and sends the post once more,
so the reader presses the button once (unless they have left the form meanwhile,
or this browser was forgotten since the press: a request that waits for a puzzle
goes only from a form still on screen, in a browser not forgotten since, and a
post the forget stopped says "This browser was forgotten before the post went
through, so nothing was posted."). A `used` answer was spent by an earlier
request, which, like others from the same address, may have started cooldowns,
so the resend can meet one of them; the page then says how long to wait and
keeps the fresh answer for the next press, on the terms below. Every response
written after a request's answer is spent carries `Educhan-Captcha: spent`,
whatever its status, a refusal included, such as one for a cooldown another
request started meanwhile (one from the same address or, for a code request, one
for the same email address from anywhere), an image whose pixels fail to decode,
a thread that filled up or was archived, locked or deleted meanwhile, or, for a
code request, a code that could not be sent. The one exception is a spend the
database applied but whose reply was lost: the answer is spent, though the
response, a `500` saying the server could not check the captcha, carries no
header. The page keeps its answer through any other refusal without that header
(the captcha's own refusals carry none, and drop it), though only while it is
good and until another answer takes its place, one a puzzle started meanwhile
solves, before the refusal or after it, say, so the next press goes straight
out; and it starts the next puzzle as soon as a refusal with the header arrives,
while its form is on screen in a browser not forgotten since the press. A
request that brought no response at all puts its answer back on the same terms,
though it may have been spent: then, as after that `500`, the first request
whose captcha check can look it up is refused as used and solves a fresh one,
while one refused before that check, such as a reply to a thread locked
meanwhile or an image whose header does not read, or by a lookup that fails (a
`500` with no header), does not learn it was used and keeps it again, and one
checked after the captcha secret was rotated is refused as invalid and solves a
fresh one too.

A report goes through the same steps as a post, but for the content rules, which
have nothing of it to read, and starts a cooldown of its own. Its dialog is held
in the same way while it waits, except for **Cancel**, which closes it and calls
the report off until it has gone out.

While a post or a code request waits for its puzzle and its answer, its form is
held: its boxes and buttons are switched off, and look it, so what is sent is
what the form shows, but for what a forget or a change of badge does to it
meanwhile, such as the Name emptied or the badge box taken out, or drawn for
another badge, switched off and unticked, while a post that still goes carries
what was read at the press. A reader who goes to another page before the answer
is ready sends nothing, and what they wrote is dropped with the page they left,
never put into a form on the page they went to, even after a double click; the
answer is put back for the next press, on the same terms, and a request that had
already gone is not reported on that page either. A post pressed just after a
link to another page or board, before that page is drawn, goes all the same if
its answer is ready or it needs none, to the form's own board and thread, never
the one being loaded, and is answered like one whose form has left the screen,
not on the page the reader went to, unless that page carries the form (below). A
code request pressed just after a link is answered the same way, drawing no code
step over the page being left. A post link that leads back into the form's own
thread (`>>>/board/N` naming a post there, which the page looks up) takes the
form off the screen while the post is looked up and, if the page blanks
meanwhile, until the thread is drawn again. The lookup then puts the form back
into the thread that it draws, emptied if its post went (a thread locked or
archived meanwhile draws no form, and keeps the text that was not sent under its
note instead), or, if the thread will not load and the page has not blanked yet,
leaves the page as it was, form and all, with a notice saying why. A lookup that
fails itself (a `500`, say, or the server unreachable) draws the error in the
page's place, as another page that will not load does, and the form goes with
it: a post already sent is answered like one whose form has left the screen, one
still waiting for its puzzle is not sent, and neither is said anywhere, nor is a
notice the form was owed. A post refused, or not sent, while the form was off
the screen is told what it would have been told on screen, such as the refusal
or, for a post that was not sent, that nothing was posted, by whatever redraw
brings the form back to its page, begun before the answer or after it: that
lookup, say, or Update, the same link again or Back to the thread, pressed
during it. It is told once, worded when it is told, for the form as it stands
then, the text left in it say, ahead of any reason the thread did not load, with
its button given the focus as after a refusal. A post pressed while a redraw
that brings its form back loads, such as that lookup or the same post link
pressed again, Update, or another page of the same board's index, before the
page blanks, is carried as if pressed just before it began: the lookups, that
one, the same link again or Update pressed during it, which looks the post up
again, put the form back as above, the page blanking meanwhile if they are slow,
while Update pressed on the thread's own address, and another page of the index,
keep the page on screen for it. Answered on its page, a success goes to the new
post and a refusal is said once, with the focus as on screen; answered while the
lookup has the form off the screen, it is told as above. Either way nothing it
sent is left in a new form to be posted twice. A press refused before anything
is sent, an empty one say, or one refused to say the page took a ticked badge
off, is answered on its form too, so every press made while such a redraw loads
is, sent or not: its refusal, said at the press, stays up while the redraw loads
and, while it is still the notice on screen, is worded again on the form the
redraw draws, for that form as it stands, with its button given the focus if the
focus was lost, or kept with the error after it on a page kept when the redraw
will not load. Words that come out the same are left as they are, and words that
no longer hold, something written since an empty press say, are taken off. A
refusal the reader has dismissed, or that another notice has taken the place of,
is said no more, and one whose form is not drawn again, another page, a page
with no form, the age screen or an error drawn in its place, is taken off. After
a refusal of the image itself (the image limit reached, or uploads switched off)
the image is taken off, as on screen, and a page left as it was switches the
picker off and updates the thread's counts, as on screen, as does a press of the
form made first, unless an image has been attached since, which is left for the
server to answer, while a thread drawn again draws both as the server now says,
taking off with nothing more said an image attached since that its picker does
not take, so the refusal is said once. A redraw for another page, or one the
reader begins once the page has blanked, does not bring the form back, and what
it was owed goes with it; a press of the form drops what it was owed too, so the
form is told only of that press. Update draws again whatever address is in the
address bar. Pressed meanwhile on the thread's own address, it redraws the
thread around the same form, still held, and the post goes ahead and is answered
there: the form is cleared and the thread shows the post when it went, and the
form is switched back on with the reason when it was refused. If the thread will
not load, the page stays as it was, form and all, with a notice saying why, and
the post is answered on it just the same. Pressed during a post link's lookup,
whose address is the post's, it looks the post up again, as above. A post
answered after a redraw, or while one loads, success or refusal, has its image
picker left as the redraw draws it: switched off if the thread takes no more
images, taking off the image a refused post still held, and back on if it takes
them again; a refusal of the image itself then switches it off. Where the image
was taken off, any other notice about the post says so and, unless the thread
takes no posts at all (archived, locked or gone), says why and tells a post left
with nothing to send to write something instead. Every page of a board's index
carries the same new-thread form, so going to another page of the index keeps a
new thread going as Update does: the page is drawn around the held form, and the
thread is posted from there or, if that page will not load, from the page still
on screen, whose address goes back into the address bar, in the history entry
the reader is on. With nothing pressed while the new page loads, that is the
entry the link, Back or Forward led to: after a link the history then holds the
page kept twice, so one Back press stays on it, and after Back or Forward the
entry gone to now holds the page kept. A link pressed during the load, the same
one again or a jump within the page, adds an entry of its own, which then holds
the page kept, and Back from it loads the page that failed again.

An address that asks for challenges faster than people post gets harder ones: up
to 60 a minute at the base work, then twice the work for each further 60, to at
most eight times the base, and past 300 in a minute `GET /api/captcha` answers
`429`, which the page reports as too many checks started from the reader's
network, with the wait, rather than as a post's cooldown. The count is kept per
client address, which for an IPv6 address is its `/64`, as everywhere else in
this README, in one-minute windows, in each instance's memory like flood
control, and swept with the cooldowns (see [Flood control](#flood-control));
behind several instances an address can ask each of them for that many. A
challenge is not tied to the address that fetched it, which would fail a phone
moving between networks, so the harder puzzles slow a script that asks from one
address, not one that fetches from many. Spent challenges are kept in
`captcha_spent`, shared by every instance so they agree on what was used, as a
hash of the challenge's signature and its expiry rounded up to the next UTC
midnight, so the only date a row stores is the day. Each spend deletes a batch
of the rows past their day, and the daily [sweep](#the-archive-sweeper) the
rest, so a row is gone a day or so after its puzzle was solved. Nothing stored
in the table names the post, report or code request an answer let through, or
who solved it. Where a row sits is another matter: its place in the table and
the transaction that wrote it, which Postgres keeps with every row, lie beside
the post's, the report's or the code request's until it is deleted, and stay in
the table's file after that until its space there is written over, which the
sweep does not hurry, so whoever reads the database files can pair the two and
date the row by the post. That shows only that the post carried an answer, which
every post without a badge does while the captcha is on, as does every report.

Proof of work slows a script down; it does not tell a person from one. It
makes each post cost the poster's processor a moment and a bulk poster's a
moment every time, alongside flood control, and keeps every request on
educhan's own server.

### Running behind a proxy

Flood control is keyed on the client address, and so is the poster ID of a
client that sends no poster key, so the server has to know how to find it. Each
reverse proxy in front of it adds what it saw to the end of `X-Forwarded-For`,
and `EDUCHAN_TRUST_PROXY` is how many entries at the end were added that way.
The count is of entries, not of machines: Google's load balancer is one proxy
and appends two.

- **`0` (default)** — `X-Forwarded-For` is ignored and the peer address is used.
  Correct whenever the server is reachable directly.
- **`1`** — one reverse proxy that appends the address it saw: the common case,
  and Cloud Run's own `run.app` address.
- **`2`** — Google's external Application Load Balancer, which appends the
  client's address and then its own.
- **`N`** — a longer chain, for example a CDN in front of a load balancer: the
  entries each of them appends, added up.

So the client is the Nth entry counted from the right of the combined header;
everything to its left was supplied by the client and is ignored. Reading the
leftmost entry — the usual mistake — would let anyone pick their own rate-limit
bucket by sending a header of their own.

Anything that does not match the declared shape falls back to the peer address:
fewer entries than the count, or an entry that is not an IP address. **Set this
to the number your proxies really append.** A higher value makes the server read
an entry the client controls, which forfeits flood control entirely and lets a
client start a fresh captcha challenge count whenever it likes; a lower one
buckets every client behind the proxy together, so that one person's post makes
everybody wait and the whole site shares one request limit.

Both proxy styles work: one that appends (`proxy_add_x_forwarded_for`) and one
that overwrites the header with just the peer address each count as one entry.

### HTTP API

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/healthz` | Liveness plus a database ping |
| `GET` | `/api/site` | Site settings — `{"uploads","max_upload_bytes","captcha","reveals"}`: whether posts may carry an image, the largest one taken, whether posts and reports need a captcha answer, and whether the mutual reveal is on. The same answer for every caller; it reads nothing from the request |
| `GET` | `/api/captcha` | A captcha challenge — `{"parameters","signature"}`, ALTCHA's format; `404` when the captcha is off, `429` past 300 a minute from one address. See [Captcha](#captcha) |
| `GET` | `/api/boards` | All boards — `{"boards","communities"}`: those about a subject, and apart from them the [university communities](#university-communities) that are not off, each with `"community": {"full_name","aliases","closed"}` |
| `GET` | `/api/boards/{slug}` | One board and its limits |
| `GET` | `/api/boards/{slug}/threads?page=N` | Index page: opening post and last replies per thread |
| `POST` | `/api/boards/{slug}/threads` | Create a thread — `{"subject","name","body","badge","spoiler","support_seen","captcha"}` |
| `GET` | `/api/boards/{slug}/catalog` | Every live thread as excerpt tiles |
| `GET` | `/api/boards/{slug}/archive` | Archived threads, most recently archived first: `{"board","threads":[{"no","subject","excerpt","replies","created_at","archived_at"}]}`, at most 3000 |
| `GET` | `/api/boards/{slug}/threads/{no}` | One thread with its published posts, live or archived; `404` for a held or removed thread, and for an archived one kept past its board's archive period by a post in it that has to stay |
| `GET` | `/api/boards/{slug}/posts/{no}` | Which thread a published post is in — `{"board","no","thread_no"}`, live or archived; `404` when the board has no such published post (a held or removed post's number answers as a deleted post's does) |
| `POST` | `/api/boards/{slug}/threads/{no}/posts` | Reply — `{"name","body","sage","badge","spoiler","support_seen","captcha"}` |
| `GET` | `/api/threads/{id}` | Thread by primary key |
| `POST` | `/api/threads/{id}/posts` | Reply by thread primary key |
| `POST` | `/api/reports` | Report a post to the moderators — `{"board","post","category","captcha"}`; `category` is one of the ten in [Reports](#reports) |
| `GET` | `/api/verify` | Whether verification is configured — `{"enabled"}`. It does not read your credential |
| `POST` | `/api/verify/request` | Ask for a code — `{"email","adult","captcha"}`; `"adult"` must be `true` |
| `POST` | `/api/verify/confirm` | Exchange a code for a credential — `{"code"}`; returns `{"enabled","verified","credential","label","expires_at"}` |
| `GET` | `/api/boards/{slug}/threads/{no}/reveal` | How the caller's own [reveals](#the-mutual-reveal) in a thread stand — `{"poster_id","open","incoming","outgoing","revealed"}` |
| `POST` | `/api/boards/{slug}/threads/{no}/reveal/open` | Let badge holders in the thread ask — `{"adult","key"}` |
| `POST` | `/api/boards/{slug}/threads/{no}/reveal/close` | Take no more requests; no body |
| `POST` | `/api/boards/{slug}/threads/{no}/reveal/ask` | Ask somebody who is open — `{"adult","to","key","name","support_seen"}` |
| `POST` | `/api/boards/{slug}/threads/{no}/reveal/withdraw` | Take a request back — `{"to"}` |
| `POST` | `/api/boards/{slug}/threads/{no}/reveal/agree` | Agree to a request, which shows each the other's name — `{"adult","to","name","support_seen"}` |
| `POST` | `/api/boards/{slug}/threads/{no}/reveal/decline` | Turn one down — `{"to"}` |
| `GET` | `/media/original/{path}` | Full-size attachment |
| `GET` | `/media/thumb/{path}` | Thumbnail |

`"badge": true` posts with the institution named by the credential in the
request's `X-Educhan-Credential` header, which is the only header the server
reads it from. Asking for a badge without a usable credential is refused with
`403` rather than quietly posted bare, and refusing it costs no posting
cooldown; the body carries `"credential": "missing" | "expired" | "revoked"`
so a client can discard one the server will not honour again. There is no
endpoint to forget a badge, because the client holds it — dropping it is a
local act.

The two posting endpoints read the poster key from `X-Educhan-Poster-Key` (22
base64url characters, no padding) and no other endpoint reads it. Without the
header the poster ID comes from the client address; with a malformed one the
post is refused with `400` and `{"error":"invalid poster key"}` before its body
is read, so the refusal costs no cooldown.

Every reveal route takes the thread's token in `X-Educhan-Reveal` (22 base64url
characters, no padding), and answers with the caller's state as the `GET` does.
`open`, `ask` and `agree` also need the credential in `X-Educhan-Credential`, and
answer `403` without a usable one as a badged post does. A field that is not listed is
refused with `400`, as everywhere, so an address cannot be sent by mistake. `"key"` is the browser's public key for the thread, an uncompressed P-256 point in
base64. Where the reveal is off, for the site or the board, all of them answer `403`.
A refusal the page has to act on carries a word for it in `"reveal"`, beside
`"error"`. A thread on a board that offers the reveal carries
`"reveal": {"open": [...]}`, the poster IDs that are open to one; no other response has
the field, and what anybody asked or agreed to is in no response but their own.

`/api/verify/request` without `"adult": true` answers `400` with
`{"error":"the badge is for students aged 18 and over; you can still read and post anonymously"}`
and does nothing else: no code, no row, no cooldown. `"adult"` is the
requester's own word that they are 18 or over, and it is never stored.

`/api/verify/confirm` sets no credential cookie, but the two-step exchange does
use a short-lived one scoped to `/api/verify`, so an HTTP client still needs a
cookie jar (`curl -c/-b`) to get through it.

Every thread view carries `archived_at`: `null` while the thread is live, and
the time it was pushed off the board once it is archived. It also carries
`images`, the posts in the thread with an image, and `at_image_limit`. A reply
to an archived thread answers `403` with `{"error":"thread is archived"}`, to a
locked one `{"error":"thread is locked"}`, and one bringing an image to a thread
at its board's image limit `{"error":"image limit reached"}`. These refusals,
and a reply to a thread that does not exist, come before flood control and
before the image is stored, so they start no cooldown, and a reply refused at
the image limit posts at once when sent again without the image. A thread that
changes after these checks have let a reply through refuses it after its
cooldowns have started, inside the transaction: one archived, locked or deleted
meanwhile, or one whose last image slot another reply racing it took.

`POST /api/reports` takes the post's number with its board's slug, and answers
`200` with `{"received":true,"hidden":…}`: `hidden` is `true` when this report
took the post out of public view. A `category` it does not know answers `400`,
and a post that no reader can see `404`; both come before the captcha's check
and flood control, so they cost nothing. It reads neither the credential nor the
poster key.

`"captcha"` is the answer to a challenge from `GET /api/captcha`, base64 JSON of
`{"challenge":{"parameters","signature"},"solution":{"counter","derivedKey"}}`.
It is needed when the captcha is on, except on a post that asks for a badge and
gets it. [Captcha](#captcha) has its refusals, and the `Educhan-Captcha: spent`
header on every response to a request that used one up, but for the one `500` it
describes, after a spend whose reply from the database was lost.

Both posting endpoints apply the [content rules](#content-rules) after the
request's own checks (the body, subject and badge, and for a reply the checks
above), the captcha's check and flood control's first check, and before the
captcha's answer is spent, the cooldowns start and any image is stored. A post
from a client still in a cooldown is therefore answered `429` without being
read, and one the rules send back starts no cooldown, keeps its captcha answer
and leaves no file. They apply to badged and unbadged posts alike.

- A block answers `422` with
  `{"error","outcome":"block","rule","field","match","occurrence"}`: `error` is
  one plain sentence naming what to take out and from where, `rule` is
  `"contact"` or `"id_number"`, `field` is `"body"`, `"subject"` or `"name"`,
  and `match` is the text that tripped it as the poster wrote it, trimmed and at
  most 80 characters; a longer one is cut short and ends in `…`. The same text
  can be in the field more than once with only one copy refused (a number in
  `[math]`, then the same number after "call"), so `occurrence` says which: how
  many times `match` (without a closing `…`) is found earlier in the field, its
  words in order with any run of whitespace between them, each search starting
  one character on from the last place found. It is `0` for the first.
- Support answers `422` with `{"error","outcome":"support"}`. Sending the same
  post again with `"support_seen": true` takes it past this step and no other.
- A hold stores the post and answers `202` with `{"held":true,"board"}`, plus
  `"thread_no"` for a reply. It says nothing of why, and gives no post number. A
  held post takes the posting cooldown like any other.

JSON request bodies must be `application/json`; unknown fields are rejected. The
two posting endpoints also accept `multipart/form-data` with the same fields
plus an `image` file; the flags (`sage`, `badge`, `spoiler`, `support_seen`)
accept `1`, `true`, `on` or `yes`. Errors are `{"error": "..."}`. A `429` from
flood control, the refusal budget or the captcha's challenge count adds
`retry_after` plus a `Retry-After` header; the one from the request limit has
the header alone, and the one for too many wrong verification codes neither.

```bash
# With EDUCHAN_CAPTCHA_SECRET unset, as it is locally, posts need no captcha
# answer.
curl -s localhost:8080/api/boards
curl -s -X POST localhost:8080/api/boards/career/threads \
  -H 'Content-Type: application/json' \
  -d '{"subject":"placement season","name":"ana#trip","body":"how did yours go?"}'

# Verification, end to end. No mail is sent: the only sender in the
# repository is the development one, which prints the code and the address to
# the server's stdout, and the deploy script leaves verification switched off.
# So start the server with both settings, and with the thread cooldown off so
# that the badged thread at the end is not refused for following the thread
# above within 30 seconds, as in
#   EDUCHAN_VERIFY_SECRET=dev-verify-secret EDUCHAN_MAIL_DEV=1 \
#     EDUCHAN_THREAD_COOLDOWN=0 make run
# and use the code it prints in place of 481920. Without the secret these
# requests answer 403, and with it but without EDUCHAN_MAIL_DEV the server
# refuses to start. "adult": true says you are 18 or over; without it the
# request is refused. Confirming returns the credential; hold on to it,
# because the server will not show it again.
curl -s -c jar -X POST localhost:8080/api/verify/request \
  -H 'Content-Type: application/json' -d '{"email":"you@iitb.ac.in","adult":true}'
CRED=$(curl -s -b jar -c jar -X POST localhost:8080/api/verify/confirm \
  -H 'Content-Type: application/json' -d '{"code":"481920"}' \
  | python3 -c 'import sys,json;print(json.load(sys.stdin)["credential"])')

# The badge is the header plus the flag. Leave both off and the post is
# anonymous — the credential is not sent at all.
curl -s -X POST localhost:8080/api/boards/career/threads \
  -H "X-Educhan-Credential: $CRED" -H 'Content-Type: application/json' \
  -d '{"subject":"from the inside","body":"we saw the same numbers","badge":true}'
```

### Moderation API

Moderation is authenticated with one shared secret, `EDUCHAN_MOD_KEY`, presented
as `Authorization: Bearer <key>` or `X-Mod-Key: <key>`. Every endpoint answers
`403` when the key is missing, wrong, or not configured on the server. The key
stays with whoever runs the server; volunteers sign in to [a page of their
own](#the-moderators-page). Bans are still to come.

| Method | Path | Description |
| --- | --- | --- |
| `POST` | `/api/boards` | Create a board — `{"slug","name","description","rules","reminder","bump_limit","thread_limit","image_limit","archive_days"}` |
| `PATCH` | `/api/boards/{slug}` | Update a board's settings; every field is optional |
| `GET` | `/api/communities` | Every university on the checked list, with its number to ring, its own switch and what readers find — `{"state","indexed","communities"}` |
| `PATCH` | `/api/communities` | The switch over [all of them](#opening-and-closing-one) — `{"state","indexed"}`, either or both |
| `PATCH` | `/api/communities/{name}` | One community's own switch — `{"state"}`: `open`, `closed` or `off` |
| `POST` | `/api/boards/{slug}/threads/{no}/sticky` | Pin a thread to the top of its board |
| `POST` | `/api/boards/{slug}/threads/{no}/unsticky` | Unpin it |
| `POST` | `/api/boards/{slug}/threads/{no}/lock` | Refuse further replies |
| `POST` | `/api/boards/{slug}/threads/{no}/unlock` | Allow replies again |
| `DELETE` | `/api/boards/{slug}/threads/{no}` | Delete a thread with every post and attachment, at once and for good |
| `DELETE` | `/api/boards/{slug}/threads/{no}/posts/{post}` | Delete one post and its attachment, at once and for good |
| `POST` | `/api/boards/{slug}/threads/{no}/posts/{post}/remove` | [Remove](#removed-posts) a post, published or held, with its thread if it opened one; `409` once it is removed |
| `POST` | `/api/boards/{slug}/threads/{no}/posts/{post}/put-back` | Put a removed post back; `409` if it is not removed |
| `GET` | `/api/held` | The held-post queue, threats first, web addresses last, and otherwise the oldest first, at most 500, with how many are held; `?reason=` lists one kind, and `?reason=removed` the removed posts |
| `POST` | `/api/boards/{slug}/threads/{no}/posts/{post}/approve` | Publish a held post |
| `POST` | `/api/boards/{slug}/threads/{no}/posts/{post}/legal-hold` | Put a post under a [legal hold](#legal-holds) |
| `DELETE` | `/api/boards/{slug}/threads/{no}/posts/{post}/legal-hold` | Lift it |
| `GET` | `/api/legal-holds` | The posts under a legal hold, the longest held first, at most 500 |
| `POST` | `/api/moderators` | Make a one-time link for a moderator, adding them if the name is new — `{"name"}` |
| `GET` | `/api/moderators` | The moderators: how many browsers each is signed in on, and whether a link is still to be used |
| `DELETE` | `/api/moderators/{id}` | Remove a moderator, which signs them out everywhere |
| `GET` | `/api/moderators/actions` | The record of what became of held, reported and removed posts, and by whom, newest first, at most 500 |

Deleting a post removes its stored image and thumbnail from the media store as
well as its rows. Deleting a thread's opening post deletes the thread, which the
response reports as `"thread_deleted": true`. After a deleted reply the thread's
reply and image counts are recounted from its published posts, so bump-limit
state stays accurate. While a post that would go is under a legal hold, both
routes answer `409` with `{"error":"post is under a legal hold"}` and delete
nothing.

`GET /api/held` answers `{"posts":[…],"total":N,"by_reason":{…},"removed":N}`,
each post with `board`, `thread_no`, `no`, `is_op`, `held_reason` (`threat`,
`grooming`, `self_harm` or `link`), `created_at`, `subject` (the thread's, for
an opening post; empty for a reply), `name`, `tripcode`, `poster_id`, `body`,
`badge` and `attachment` — everything a reader would see, so a moderator can
decide from the queue alone and tell which of a thread's posters sent it. Beside
them are `replies`, how many published replies go with an opening post;
`thread_hidden` and `thread_expired`, whether its thread is out of public view;
and `reports`, what readers reported it for and how often. Threats come first,
those held for a web address last, and the rest between them, the oldest first
in each: a threat may be meant for today, while every other held post is already
harmless where it is, and anybody can write any number of posts with an address.
So a backlog of other holds can never push a threat off the first 500, nor one
of addresses anything else. `total` counts every held post, so a moderator can
see how far behind the queue is, `by_reason` how many are held for each reason,
and `removed` the removed posts still kept. None of those are in the queue, and
nor is a post that a report hides, which is on the moderators' page, or one
under a legal hold, which `GET /api/legal-holds` lists. `?reason=grooming` (or
`threat`, `self_harm` or `link`) lists and totals those alone, so that a backlog
of threats keeps nothing else out of reach. `?reason=removed` lists the removed
posts, the last one removed first, each with `removed_at`, `undo_until`, when a
moderator can no longer put it back, and `deleted_after`, when it stops being
kept. Any other reason answers `400`. A held post's image is served to a request
with the moderation key, as in [Held posts](#held-posts). Approving answers
`{"board","thread_no","post_no","approved":true}`, `409` with
`{"error":"post is not held"}` for a published post, and `404` for one that is
not in that thread. An approved reply takes its place in the thread by number
and the thread's counts are recounted to include it, without a bump: approval
can come hours later, and a late reply should not move a thread nobody else has
touched. An approved opening post puts its thread on the board as new, and the
board is pruned back to its thread limit exactly as a new thread prunes it.
Approval can take a thread past its image limit, which counts published posts
only. With the key a held post is rejected by removing it, with `remove`; the
two `DELETE` routes delete it for good, as they delete any post.

```bash
export MOD_KEY=…
curl -s -X POST localhost:8080/api/boards/meta/threads/1/sticky \
  -H "Authorization: Bearer $MOD_KEY"
curl -s -X DELETE localhost:8080/api/boards/meta/threads/1/posts/4 \
  -H "X-Mod-Key: $MOD_KEY"
curl -s localhost:8080/api/held -H "X-Mod-Key: $MOD_KEY"
curl -s -X POST localhost:8080/api/boards/meta/threads/1/posts/7/approve \
  -H "X-Mod-Key: $MOD_KEY"
curl -s -X POST localhost:8080/api/boards/meta/threads/1/posts/8/remove \
  -H "X-Mod-Key: $MOD_KEY"
```

`remove` and `put-back` answer as approving does, with `"removed":true` and
`"put_back":true`. A removed post goes back only while its thread is still on
the site: once an archived thread's time is over, `put-back` answers `404`. The
key has no route of its own for a report. The reported posts are listed on [the
moderators' page](#the-moderators-page), so whoever holds the key signs in there
too, with a link they make for themselves; `remove` and then `put-back` settles
a post's reports as well. `GET /api/legal-holds` answers
`{"posts":[…],"total":N}`, each post as in `/api/held`, whatever became of it,
with `legal_hold_since`.

The app tells no moderator when a post is held or reported, threats included;
both lists have to be read. On Google Cloud, `ALERT_EMAILS` has an email sent
when one is held and another when a report is urgent, one of each in five minutes
at most ([`deploy/README.md` section 2.11](deploy/README.md#211-held-posts)).

#### The moderators' page

The volunteers who decide held and reported posts never get the key. Each signs
in at `/mod` as themselves, and can approve or reject a held post, leave a
reported one up or take it down, and read what was [removed](#removed-posts) in
the last 14 days and put it back. That is all a sign-in opens. Whether a post is
still held, reported or removed is settled in the transaction that decides it,
so a decision made from an old screen changes nothing that somebody else decided
a moment before.

Whoever holds the key adds a moderator by name, and sends them the link that
comes back:

```bash
curl -s -X POST https://educhan.example/api/moderators \
  -H "X-Mod-Key: $MOD_KEY" -H 'Content-Type: application/json' \
  -d '{"name":"Asha"}'
# {"expires_at":"…","id":1,"link":"https://educhan.example/mod#5f1c…","name":"Asha","new":true}
```

On Google Cloud, `bash deploy/moderators.sh PROJECT_ID add Asha` does the same and
never shows the key. It lists and removes moderators too, and prints what they
decided ([`deploy/README.md` section
2.12](deploy/README.md#212-volunteer-moderators)). Given a post's address, it hides
the post, puts it back, marks it for the police or deletes it ([section
2.11](deploy/README.md#211-held-posts)).

The link signs in one browser, once, within 24 hours. It is on the host the
request was sent to, which has to be the one the moderator will use. Its secret
comes after the `#`, the part of an address that a browser sends to nobody, and
it is used up by the button on the page and not by opening it, so a chat app
that fetches a preview does no harm. The same name again, in any case, makes a
further link for the same moderator, for a second device or after their sign-in
has ended, and an earlier link of theirs that was never used stops working.

The browser then holds a cookie, `educhan_mod`, that no script can read. It is
`SameSite=Strict`, `Secure` over HTTPS, and sent to `/api/mod` alone, so what a
moderator posts and reads on the site goes out without it. It lasts until 30
days pass without the page being opened, or until they sign out. Removing a
moderator ends every session of theirs, at their next request.

These routes take the cookie and never the key, and every one of them wants an
`X-Educhan-Mod` header, with any value, which another site cannot have a
moderator's browser send. The lists and the decisions answer `401` to a browser
that is not signed in.

| Method | Path | Description |
| --- | --- | --- |
| `POST` | `/api/mod/session` | Sign in with a link — `{"link"}`, the part after the `#`; `403` if it was used, has run out or never was one |
| `DELETE` | `/api/mod/session` | Sign out |
| `GET` | `/api/mod/held` | What `/api/held` answers, `?reason=` included, but the first 100 posts, of the removed ones those of the last 14 days, and with the `moderator`'s name |
| `POST` | `/api/mod/held/{slug}/{no}/{post}/approve` | Publish a held post |
| `POST` | `/api/mod/held/{slug}/{no}/{post}/reject` | Remove a held post, with its thread if it opened one; `409` once it is published or removed |
| `POST` | `/api/mod/held/{slug}/{no}/{post}/put-back` | Put a removed post back; `409` if it is not removed, `404` after 14 days |
| `GET` | `/api/mod/reports` | The reported posts, the most serious reason first and then the longest waiting, at most 100: `{"moderator","posts","total"}`, each post as in `/api/held` but for `held_reason`, and with `"hidden":true` while a report hides it |
| `POST` | `/api/mod/reports/{slug}/{no}/{post}/keep` | Leave a reported post up, or put back one that a report hid; `409` when no report of it waits |
| `POST` | `/api/mod/reports/{slug}/{no}/{post}/take-down` | Remove a reported post, with its thread if it opened one; `409` when no report of it waits |

The page shows held and reported posts in one list, those that can least wait
first, each as plain text with why it is there and what the rules say to do
about that. A post from a [university's community](#university-communities) also
has the number of that university's campus security (`"campus"` in the lists).
It asks once more before anything is decided. Where a threat could be real, or
somebody may really be after a child, a held post is left where it is, since no
reader can see it there, and one that readers can see is taken down first;
either way the moderator straight away tells whoever sent them their own link,
and gives them the one at the top of the post. An address in a post is plain
text there as well, and the page says not to open it. The page says never to
copy a post or take a picture of it. It shows no pictures yet: one on a post
that readers can see is in its thread, and any other post with one can be put up
only with the key. While it is on screen it asks every minute what is waiting,
and what is on the screen stays where it is until it is decided.

Three tables hold all of this. `mods` has the name whoever holds the key chose,
and when the moderator was added and removed. `mod_sessions` has the SHA-256 of
each link's and each cookie's secret, whose it is, and when it ends.
`mod_actions` has what became of each held, reported or removed post, by board,
thread and post number, who decided it, and when. The key's own decisions are
among them, and its deletions of such posts. There is not a word of the post,
nor what it was held or reported for. The log says what was done and not by
whom. The nightly [sweep](#the-archive-sweeper) deletes ended links and
sessions, decisions older than 180 days, unless the post is under a legal hold,
and moderators removed that long ago.

#### Board management

The seeded boards are a starting point, not the whole list: a board can be
opened and reconfigured with the same key, without a migration or a release.
Listing boards stays public.

A slug is the board's address in every URL, so it is lowercase letters and
digits in dash-separated groups (`math`, `comp-sci`), at most 24 characters,
and not a first path segment that already means something else: the server's
own routes (`api`, `media`, `healthz`, and `lib` for the UI's libraries), the
UI's pages (`verify`, `mod`, `rules`, `faq`, `legal`, `terms`, `privacy`,
`dmca`, `report`, `archive`, `safety`), or `u`. It is normalised before use, so `/CompSci/` and `/compsci/`
cannot both exist. A slug that starts with `u-` is refused too: that is a
[university's community](#university-communities), stored as `u-iitb` and shown
at `/u/iitb/`, and only the checked list has those. `PATCH` changes a
community's settings like any board's, but not its name. Everything but the slug
is optional: the name falls back to the
slug, the limits to the schema defaults (a bump limit of 300, a thread limit of
100, an image limit of 150, and 7 days in the archive), and the rules and the reminder to
none. A duplicate slug answers `409`.

| Setting | Range | Meaning |
| --- | --- | --- |
| `bump_limit` | 1–10000 | Replies after which a reply no longer bumps the thread |
| `thread_limit` | 1–1000 | Live threads the board keeps |
| `image_limit` | 0–1000 | Posts with an image one thread may hold, the opening post included; `0` means replies can never carry one |
| `archive_days` | 0–365 | Days an archived thread is kept before it is deleted; `0` means at the next sweep |
| `rules` | up to 4000 characters | The board's own rules, multi-line, normalised like a post body |
| `reminder` | up to 256 characters | A tip shown above the button of the form that starts a thread on the board, one line |
| `reveals` | `true` or `false` | Whether the board's threads offer the [mutual reveal](#the-mutual-reveal), on a site that has it on; `false` for a new board |

None of the numbers has an "unlimited" value: zero is refused for the two
limits where it would break the board, and read literally for the two where it
is a real choice.

```bash
curl -s -X POST localhost:8080/api/boards \
  -H "X-Mod-Key: $MOD_KEY" -H 'Content-Type: application/json' \
  -d '{"slug":"comp-sci","name":"Computer Science","description":"Algorithms and all that"}'
```

`PATCH` changes any of those settings, and `name` and `description`; an
omitted field keeps its stored value, and at least one must be given. The slug
is not updatable — it is what every bookmark and stored quote link points at.

```bash
curl -s -X PATCH localhost:8080/api/boards/comp-sci \
  -H "X-Mod-Key: $MOD_KEY" -H 'Content-Type: application/json' \
  -d '{"description":"Systems, theory, and coursework","thread_limit":50}'
```

A new board is a board like any other: it appears in the board navigation, the
index, and the catalog, and its post numbering starts at No. 1. A lowered
`thread_limit` is applied by the next thread posted to that board, which
archives whatever no longer fits.

## Deployment

The full walkthrough is in [`deploy/README.md`](deploy/README.md); this is the
shape of it.

educhan builds to one static binary with the web UI and the migrations embedded,
so a deployment is that container plus a PostgreSQL. The `Dockerfile` is a
multi-stage build onto a distroless base — no shell, no package manager, running
as a non-root user — `cloudbuild.yaml` is how that image is built and pushed, and
`deploy/cloudrun/service.yaml` is the Cloud Run service that runs it.

```bash
# Build on Cloud Build, push to Artifact Registry as :<short SHA> and :latest
make cloud-build

# Roll it onto the existing service (and the sweeper Job, once it exists),
# keeping every other setting
make cloud-deploy
```

Both are thin wrappers, so the underlying commands are no secret. The third
command below moves the archive sweeper Job onto the same image, so that the
two never disagree about the schema; `make cloud-deploy` runs it only when
that Job exists:

```bash
gcloud builds submit --config cloudbuild.yaml \
  --substitutions "_REGION=$REGION,_REPOSITORY=educhan,_IMAGE=educhan,_TAG=$(git rev-parse --short HEAD)"

gcloud run deploy educhan --image "$IMAGE" --region "$REGION"
gcloud run jobs update educhan-sweep --image "$IMAGE" --region "$REGION"   # only once the sweeper Job exists
```

The first deploy is longer, because it is what establishes the configuration that
later deploys inherit — the runtime service account, the Cloud SQL instance, the
secrets, and the settings the service runs with. `bash deploy/first-deploy.sh
PROJECT_ID`, run in Cloud Shell, does all of it, the archive sweeper Job
included. The same `gcloud run deploy` by hand is in
[`deploy/README.md` section 2.6](deploy/README.md#26-deploy).

One-time project setup — enabling the APIs, creating the repository and the
account the service runs as, and granting the first roles — is in
[`deploy/README.md`](deploy/README.md#21-one-time-project-setup).

Cloud Run mounts the Cloud SQL instance's Unix socket at
`/cloudsql/{connection name}`, and `pgx` connects to a socket whenever the
connection string's `host` is a path, so no proxy process and no code change is
needed:

```
postgres://educhan:PASSWORD@/educhan?host=/cloudsql/PROJECT:REGION:INSTANCE&sslmode=disable
```

Anywhere without that mount — a VM, a laptop — the [Cloud SQL Auth
Proxy](https://cloud.google.com/sql/docs/postgres/sql-proxy) opens a local port
and `DATABASE_URL` becomes an ordinary TCP connection string.

Four things need setting for a real deployment, and the deploy guide covers
each: `EDUCHAN_POSTER_ID_SALT` has to be a stable secret or poster IDs differ
between instances; `EDUCHAN_TRUST_PROXY` is `1` behind Cloud Run's front end
and `2` behind the load balancer that puts the site on its own domain, where
the deploy script sets it only while `run.app` is closed to the public (deploy
guide section 2.10); media belongs in Cloud Storage —
`EDUCHAN_MEDIA_BACKEND=gcs` with an `EDUCHAN_GCS_BUCKET` and
`EDUCHAN_GCS_PREFIX`, which the sweeper Job must match exactly, because the
container filesystem does not outlive the container; and Cloud Run's request
logs, and the load balancer's once there is one, which carry every visitor's
IP, must be excluded from Cloud Logging before the service takes traffic
(deploy guide section 2.8), or the promise that IPs are not logged does not
hold. The posting [captcha](#captcha) is on where `EDUCHAN_CAPTCHA_SECRET` is
set, which the deploy script does; `make cloud-deploy` carries over only what
the service already has (deploy guide section 2.4).

### The archive sweeper

Archived threads are deleted by a one-shot mode of the same binary rather than
by anything running inside the server:

```bash
educhan -sweep          # or, from a checkout: make sweep
```

It loads the usual configuration, connects, applies any pending migrations,
checks that the bucket answers when the media store is Cloud Storage, deletes
the posts that were [removed](#removed-posts) 180 days ago or longer, deletes
every archived thread whose board's `archive_days` have passed — posts,
attachment rows, and then the images and thumbnails in the media store — sees to
the verification, captcha and moderators' tables (below), and exits. The
exception is a thread with a post in it that has to stay: one that waits for a
moderator, because it is held or was reported, one that was removed less than
180 days ago, or one under a [legal hold](#legal-holds). That thread leaves
public view instead (`expired_at`; see [Held posts](#held-posts)) and is deleted
by a later sweep, the first that finds it past the board's `archive_days` with
nothing in it that has to stay. If a removed reply is all that keeps it, the
rest of it goes at once ([Removed posts](#removed-posts)). It works in batches
of 100 threads or removed posts, one transaction each. Each batch records the
storage keys of its files in the `media_deletions` table in the same transaction
as it deletes the rows; once the batches are done the sweep removes each queued
file and forgets its key. A batch that fails is rolled back, and no file is
removed after it: every queued key waits for the next sweep. A file the store
refuses to delete keeps its key, so the next sweep tries it again rather than
leaving an image stored with nothing left to say it exists. From the moment its
rows are deleted until it is removed, the file answers `404` to everyone but a
moderator, as an expired thread's images do.

A file the media store does not hold also keeps its key and fails the sweep.
Every queued key is a file the server stored, so a store without it is almost
always the wrong store: **the sweeper must run with the server's media
settings** — `EDUCHAN_MEDIA_BACKEND`, `EDUCHAN_GCS_BUCKET`, `EDUCHAN_GCS_PREFIX`,
`EDUCHAN_UPLOAD_DIR` — or it reports every file missing. Once the settings are
fixed, the next sweep removes them. A file that really is gone for good (lost
with a container's disk, or removed by hand) fails every sweep until its row is
deleted from `media_deletions` by hand.

Before the threads, it deletes the sealed names of every [mutual
reveal](#the-mutual-reveal) whose day has passed, whether or not the site still has
the reveal on. If that fails the rest goes ahead, and the sweep reports it at the end.

Then, whatever became of the files, it deletes the verification codes that
expired unconfirmed, rewrites the verification credentials, and runs
`VACUUM FULL` on both verification tables and, in the same passes, on the
`pg_statistic` catalog, so that every credential issued before the sweep
carries the sweep's transaction id rather than its own, no abandoned code keeps
the time it was asked for, and no sample `ANALYZE` took of the tables before
migration `0015` stays in the catalog's files ([Transaction ids, and the nightly
rewrite](#transaction-ids-and-the-nightly-rewrite) says why, and exactly what
that protects). A file the store refused to delete or did not hold does not
keep it from that, but a batch that failed does, and so does the database
failing while the files are removed: the sweep leaves the verification tables
to the next run then, as it does when it is stopped (below). It needs no
verification secret for that, but its database role needs two things. It must
own the verification tables and `vacuum_probe`, or the database, which the role
that ran the migrations does. And it must own the database, be a member of the
owner's role that inherits its privileges, or be a superuser, because only
those may vacuum `pg_statistic`: owning every table is not enough, and nor is a
membership that does not inherit. `VACUUM FULL` skips a table or catalog its
role may not vacuum with only a warning, so the sweep checks that each one
moved to a new file and fails at once if not, with an error that says which
(`TestSweepFailsWhenVacuumLeavesATableInItsFile`,
`TestSweepFailsWhenVacuumLeavesPgStatisticInItsFile`) — so a role that has the
first and not the second fails every sweep. Run it as the server's role, which
ran the migrations, and before scheduling it check that role with the
`pg_has_role(datdba, 'USAGE')` query at the end of step 5 above; on a database a
superuser created, `ALTER DATABASE … OWNER TO` the role gives it what it lacks.
The Job in the [deploy guide](deploy/README.md)'s section 2.9 connects with the
service's `DATABASE_URL`, so it runs as the service's role.

The rewrite waits at most five seconds for its lock. That lock lets plain reads
through and waits for everything else on the credentials table: a transaction
that has written to it or locked rows in it, a `VACUUM`, `ANALYZE` or index
build on it, a change to its schema, or another sweep's rewrite or vacuum. While
it waits, confirmations queue behind it, each holding one of its server
instance's few database connections, and once they hold them all every request
on that instance waits too. Five seconds bounds the wait, not the queue: once
the lock is granted, confirmations wait out the rewrite as well, which grows
with the table — about three seconds for 220,000 credentials, measured on a
development machine — so a confirmation can wait five seconds plus the rewrite.
The vacuum does not wait for a table another session holds. It passes over the
table, which VACUUM reports only as a warning; the sweep's connection asks for
warnings itself, so a `client_min_messages` in `DATABASE_URL` or a role's
default cannot make a moment's reader look like a role that may not vacuum the
table (`TestSweepHearsVacuumsWarningsWhateverTheConnectionAsksFor`). Once it has
a table it can still wait for something else, holding the table while the
requests that need it wait behind it: its TOAST table, which a `VACUUM` of that
TOAST table by name holds, as autovacuum does `pg_statistic`'s (the
verification tables' TOAST tables take their tables' `autovacuum_enabled =
false`, so autovacuum comes to them only near transaction id wraparound, which
the nightly `VACUUM FULL` keeps away); its row in `pg_class`, which an open
`GRANT` or `REVOKE` on the table has updated; or one of its indexes, which an
open `COMMENT ON INDEX` holds. It would wait for the last two only after
copying the whole table, so a run then would hold those requests up for the
whole copy and then give the table up, try after try. So before each run the
sweep looks in `pg_locks` for another session holding any of these, and while
one does it leaves the table alone and tries again later
(`TestSweepRunsNoVacuumWhileItWouldWait`). One that begins during a run, after
the look, the run waits for a tenth of a second at most before it gives the
table up, or less, when a `GRANT` it waits for commits meanwhile, which ends
the run with PostgreSQL's "tuple concurrently updated" error; either way the
next try's look sees the holder, or that it has ended
(`TestVacuumLetsGoOfATableWhileAnotherLockItNeedsIsHeld`,
`TestVacuumTriesAgainWhenTheGrantItWaitsForCommits`). A transaction left
open on the database's own row — an `ALTER DATABASE`, or a `GRANT` on the
database — does not hold it up: the step at the end of a `VACUUM` that waits
for one comes after the table is written out, and the sweep's runs leave it to
autovacuum (`TestVacuumDoesNotWaitForTheDatabasesRow`). And a run that
has its locks holds the table against reads as well as writes until it has
written the table out, so badged posts and confirmations wait for the whole run:
between about half a second and two and a half seconds for 220,000 credentials,
measured on development machines, and once they hold all of a server instance's
database connections (three by default) every request on that instance waits
too. So the sweep takes a table only when the run can leave none of the old rows
in its new file, which is not until the oldest transaction that began before the
rewrite has ended; until then it waits, trying the cutoff on an empty table of
its own (`vacuum_probe`) that holds nobody up. It keeps at that for a minute and
then fails, so a session holding a table, something a run would wait for, or an
old snapshot for longer — an export, a `GRANT` left open, say — costs a failed
run, which the Job's retry or the next night's run repeats, but no run of
`VACUUM FULL` on the table it holds up (for an old snapshot, on either
verification table), rather than a site stalled again and again or a run that
reports success with the old rows still in the tables' files. The run that
succeeds still holds badged posts up for as long as it takes, once a night, and
each holder that begins during a run costs a run more.

Last, whatever happened to the threads, the files and the verification tables,
it deletes the spent [captcha](#captcha) answers past their day, the ones no
later post, report or code request pruned. It neither rewrites nor vacuums
`captcha_spent`, whose rows hold nothing about anyone ([The privacy property,
exactly](#the-privacy-property-exactly) says what they do hold). A sweep that is
stopped once it is under way, say by the SIGTERM a Cloud Run Job gets at its
task timeout, deletes them too: the batch it is on commits or rolls back whole,
the file it is removing is finished while a lookup of the next one is cut short,
a statement of the rewrite or the vacuum is cancelled by PostgreSQL and rolls
back whole (a vacuum that had finished stays done, and the next sweep does the
rest), the minute's wait for the statistics ends at once, and then the spent
answers go, given what is left of five seconds from the stop. It then writes its
error (the stop, with PostgreSQL's report of the statement it cancelled if it
cancelled one, any files it had found missing or could not remove, and the
prune's own failure if the prune could not finish in the time left it) and exits
non-zero, waiting at most two seconds for its connections to close. A stop that
finds the rewrite or the vacuum in hand with the database not answering waits up
to three seconds for PostgreSQL to answer its cancel request and up to three
more for pgx to send its own, which can leave the spent answers no time, and the
error is written up to a little over six seconds after the stop. So even with
the database not answering, the error is written and the process exits inside
the ten seconds Cloud Run waits before it kills it, as long as the stop finds no
file being removed when the media store or the database stops answering: the
file in hand is finished whatever the stop, and that waits on both. A stop that
comes once the verification tables are done, while the spent answers go, finds
nothing left to stop: the sweep finishes, and exits as one that was not stopped.
So does one that comes once a failure has left the rest to the next run, a
batch's or the database's while the files are removed: the sweep exits with that
failure, as it would have unstopped. A stop while the sweep is still starting up
(connecting, waiting for, running or finishing migrations, checking the bucket,
or reading the `EDUCHAN_VERIFY_DOMAINS` file) ends it before it is under way: it
writes the stop as its error and exits non-zero with nothing deleted, the spent
answers included. A migration the stop lands in is rolled back, unless the stop
came as it committed: a commit once sent is waited on for up to two seconds
after the stop, so that migration is applied first and the next is not begun.
The migrations' lock is given back however the sweep ends, waited on for two
seconds at most as well, and never past two seconds after the stop, so a stop as
a migration commits waits two seconds at most for the two together. The domain
file is read to the end whatever the stop, and the stop is looked at once it has
been. So the error is written at once, or once that commit, the lock's release
or the file's read is done, or, where the media store is Cloud Storage, once its
client's credentials have been found and have fetched the token the bucket check
goes out with, which is the auth library's to bound and not the stop's, unless
the database stops answering while the sweep is connected to it: then the error
waits until the connection is given up, fifteen seconds later, or seventeen if
what went unanswered was a commit or the lock's release, which is longer than
Cloud Run waits. A commit left unanswered is reported as failed, though the
database may have applied it: the next start finds it recorded, or applies it.

What is said here of the spent answers goes for the [moderators'
tables](#the-moderators-page) too. Right after those answers, the sweep deletes
ended links and sign-ins, decisions older than 180 days, unless the post is
under a [legal hold](#legal-holds), and moderators removed that long ago.

It logs one line of counts (threads, posts and how many of those had been
removed, attachments, files removed, failed, and missing, credentials rewritten,
spent captchas deleted, and reveals whose names it wiped) and nothing about
which boards or threads went or what any credential says, and exits non-zero if
the database fails, any file could not be removed or was missing, the rewrite or
a vacuum — of either verification table or of `pg_statistic` — did not finish,
or either of those prunes did not; the error it exits with says why, giving
every reason when more than one step failed, and names no file
(`TestSweepErrorNamesEveryStepThatFailed`). It also refuses to run on a database
a newer release has migrated (see below). It needs none of the web server's
secrets — the poster-ID salt, the moderation key, the verification secret, the
captcha secret — and, run without them, it does not warn about them: those
warnings come from the server alone.

On Google Cloud it is meant to run as a Cloud Run Job from the service's image,
started by Cloud Scheduler: Cloud Run gives a service CPU only while it answers
a request, so a timer inside the server would fire whenever it happened to, and
a Job leaves no sweep endpoint to protect. [`deploy/README.md`](deploy/README.md)
section 2.9 sets up that Job and its daily schedule.

### What is not stateless yet

Everything the API serves lives in PostgreSQL, so instances start in any order
and any number. Uploads used to be the exception and are not any more: set
`EDUCHAN_MEDIA_BACKEND=gcs` with a bucket and they live in Cloud Storage,
outliving any one container. Leave the backend at `local` on Cloud Run and the
old caveat still applies — `/tmp` is per-instance and in-memory, so an image
uploaded to one instance answers `404` from another and is lost when the
container stops.

Three things remain per instance:

- **Flood control.** `cooldownLimiter` (the cooldowns), `refusalBudget`
  (`EDUCHAN_REFUSAL_LIMIT`) and `requestLimiter` (`EDUCHAN_REQUEST_LIMIT`) keep
  their state in process memory, so behind N instances a client gets up to N
  times each allowance. Moving them to shared storage means replacing those
  three types, which nothing else depends on.
- **The captcha's challenge count.** `captchaMeter` counts each address's
  challenges in process memory too, so behind N instances an address gets N
  times the challenges before they grow harder or are refused. Spent answers are
  not per instance: they are in `captcha_spent`.
- **The mutual reveal's count** of each credential's steps (`actionMeter`), so N
  instances allow N times as many.

## Development

```bash
make db-up   # local PostgreSQL for development and the integration tests
make run     # go run ./cmd/server
make sweep   # go run ./cmd/server -sweep, once: delete posts removed 180 days ago
             # and archived threads past their archive period, rewrite and vacuum
             # the verification tables, which takes the database owner's privileges
             # ("The archive sweeper" says more), and delete spent captcha answers
             # and old moderation records
make build   # go build ./...
make test    # go test ./... (integration tests need PostgreSQL; they skip without it)
make check   # gofmt check, go vet, go test

make cloud-build   # build the image on Cloud Build, push to Artifact Registry
make cloud-deploy  # deploy that image to Cloud Run
make cloud-image   # print the image reference the two above use
```

The `cloud-*` targets take `PROJECT_ID`, `REGION`, `AR_REPO`, `IMAGE_NAME`,
`IMAGE_TAG`, and `SERVICE` as overrides — `make cloud-build REGION=europe-west1`
— and default the project to `gcloud config get-value project` and the tag to the
short commit SHA.

## Contributing

The prototype is built and still changing quickly. Contribution guidelines have not been written yet; `AGENTS.md` describes the conventions the code follows, and `make check` runs the formatting check, `go vet` and the tests.

## License

[MIT](LICENSE)
