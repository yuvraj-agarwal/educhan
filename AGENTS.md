# Agent guide — educhan

educhan is an anonymous imageboard for students, open to anyone aged 13 and over. This
repository contains the working prototype: a Go HTTP API plus an embedded web UI, backed
by PostgreSQL. Boards, anonymous posting (tripcodes, per-thread poster IDs), image
attachments, a paginated index, a catalog view, a per-board archive, threads with quote
links and post markup (spoilers, highlighted code, maths, cross-board links), per-client
flood control, a self-hosted proof-of-work captcha, content rules that send back or hold
posts, a Report button on every post, a page where volunteer moderators decide about the
held and the reported ones, key-authenticated moderation and board management, university
communities (all off until they are opened), and optional institutional verification
badges are implemented. Bans are not.

## Stack & layout

- **Go 1.22** (standard library HTTP, `log/slog`), **PostgreSQL 16**, `pgx`/`pgxpool`,
  `golang.org/x/image` (WebP decoding and thumbnail scaling), `golang.org/x/crypto`
  (PBKDF2, for the captcha), `golang.org/x/net` (the endings a web address can have).
- `cmd/server` — entrypoint (config, logger, graceful shutdown), plus the one-shot
  `-sweep` mode that deletes archived threads past their board's archive period (one
  with a post in it that has to stay leaves public view instead) and the posts that were
  removed 180 days ago, rewrites and vacuums the verification tables, deletes spent
  captcha answers, the sealed names of mutual reveals past their day and old moderation
  records, and exits.
- `internal/app`
  - `app.go` — wiring and routes; `config.go` — environment configuration.
  - `handlers.go` — HTTP handlers, validation, JSON responses.
  - `attachments.go` — upload parsing, media serving.
  - `moderation.go` — moderation key check, the sticky/lock/delete handlers, and the
    held-post queue and approval; `moderators.go` — the volunteer moderators: adding and
    removing them with the key, their one-time links and sign-in, and the routes their
    page uses.
  - `reports.go` — what readers report a post for, and the moderators' list of those
    posts; `removed.go` — how a post is taken out of sight and put back, how long it is
    kept, and what every decision about a post does alike (`decide`); `legal_hold.go` —
    keeping one post for the police or a court.
  - `filter.go` — the content filter: normalisation, the rule tables and validators, and
    `checkContent`, which every post goes through before it is stored;
    `testdata/filter_corpus/` — the labelled made-up posts `TestFilterCorpus` runs
    through it.
  - `filterthreats.go` — the threats read as runs of words: those held outright, and
    those held beside a place or a time. Two of the first kind have a file of their own:
    `filterbombs.go`, a bomb said to be somewhere, and `filtergroups.go`, people killed
    for who they are. `filterthreats_test.go` holds each kind to a post it stops and one
    it must not.
  - `filterplaces.go` — the post as the threat rules read it, with the gathering places
    their patterns don't have read as the nearest one they do ("the student union" as
    "the hall"); `filterattacks.go` — the threats that say where they will happen in
    words the patterns don't have. `filterplaces_test.go` holds both.
  - `filterlinks.go` + `known_sites.txt` — the web addresses in a post, and the
    well-known study sites one may name without waiting for a moderator;
    `filterlinks_test.go` holds the addresses it must see, however they are written, and
    the ordinary posts that only look as if they had one.
  - `filteryoung.go` — children looked for or asked for company, and sexual talk with
    someone young, read as runs of words too; `filteryoung_test.go` holds both sides.
  - `filtersearch.go` — how the filter runs its patterns: each split once into branches,
    one walk of a trie finding every place a branch could start, and a copy of Go's
    regexp machine run from those places alone; `filtersearch_test.go` holds every
    search to what Go's regexp finds with the same pattern, and fuzzes it.
  - `boards.go` — board creation and settings updates, behind the same key.
  - `communities.go` — university communities: the checked list of universities, what
    readers may see of one (`asReadersSeeIt`), and the switches that open, close and hide
    them.
  - `sweep.go` — the archive sweeper behind `educhan -sweep`.
  - `verify.go` — institutional verification: handlers, credential format, cookies;
    `verify_domains.go` + `verify_domains.txt` — the academic domain allowlist.
  - `reveal.go` — the mutual reveal: its handlers, the check on a typed name, the
    sealing, and the meter on steps (`actionMeter`); `reveal_store.go` — its SQL. The
    page's half is `web/reveal.js` and `web/reveal.css`.
  - `captcha.go` — the captcha (build plan 2.6): ALTCHA-format challenges, checking
    answers, and the per-address challenge meter; spent answers are `SpendCaptcha` in
    `store.go`.
  - `store.go` — all other SQL; `models.go` — the JSON-facing types.
  - `identity.go` — anonymous names, tripcodes, the poster key, poster IDs; `text.go` —
    post text rules, including where `[code]`, `[math]`, `[eqn]` and `[spoiler]` tags
    pair (`markupBlocks`), which the front end's `parseMarkup` mirrors.
  - `middleware.go` — logging, panic recovery, security headers, client IP.
  - `ratelimit.go` — per-client flood control, and the sweep that forgets expired entries.
  - `requestlimit.go` — how much one client may ask for in a minute, reading included.
  - `migrate.go` + `migrations/*.sql` — versioned migrations.
  - `web/` — the embedded single-page UI (`index.html`, `app.css`, `app.js`,
    `compose.js` with `compose.css` for the posting page's choice of topic,
    `communities.js` for what a university's community says besides, and `reveal.js`
    with `reveal.css` for the mutual reveal), the moderators' page
    (`mod.html`, `mod.css`, `mod.js`), plus third-party browser builds under `web/lib/`
    (highlight.js, KaTeX, ALTCHA's PBKDF2 worker).
- `internal/media` — image validation, thumbnailing, and the blob-storage interface with
  its two implementations: the local filesystem (`local.go`) and Google Cloud Storage
  (`gcs.go`), selected by `EDUCHAN_MEDIA_BACKEND`. `conformance_test.go` is one suite run
  against both. `internal/media/mediatest` starts an in-process Cloud Storage emulator and
  is imported only by tests.
- `internal/mailer` — the `Sender` interface verification codes go out through, with a
  development implementation that prints them to stdout.
- `Dockerfile`, `cloudbuild.yaml`, `.gcloudignore`, `deploy/` — the container image, the
  Cloud Build config that builds and pushes it to Artifact Registry, what that build
  uploads, the Cloud Run service definition (`deploy/cloudrun/service.yaml`), and three
  scripts for whoever runs the site: `deploy/first-deploy.sh` deploys it and every
  update, `deploy/moderators.sh` adds, lists and removes its volunteer moderators, and
  hides, marks or deletes a post by its address, and `deploy/communities.sh` opens, closes
  and hides its university communities. The last two share `deploy/site.sh`, which finds
  the site and reads the key without showing it. All documented in `deploy/README.md`.
- `.cursor/` — Cloud Agent environment (`environment.json` + `scripts/`).

## Canonical commands

- Build: `go build ./...`
- Test: `go test ./...` (the integration tests need PostgreSQL; they skip without it)
- Vet / format: `go vet ./...` and `gofmt -l .` (must be empty), or `make check`
- Bring up Postgres: `make db-up` (`bash .cursor/scripts/start.sh`) — a native PostgreSQL
  on `localhost:5432`, not a container
- Run the server: `make run` (`go run ./cmd/server`, expects Postgres up), or the `server`
  terminal
- Sweep the archive once: `make sweep` (`go run ./cmd/server -sweep`, same configuration)
- **The local loop has no containers in it**: no compose stack, no local image build
- Build the image: `make cloud-build` — Cloud Build builds the `Dockerfile` and pushes to
  Artifact Registry as `:<short SHA>` and `:latest`. It needs gcloud and a GCP project,
  not a Docker daemon, so a `Dockerfile` change is verified by submitting a build.
- Deploy: `make cloud-deploy` — `gcloud run deploy` with the new image onto the existing
  service; every other setting comes from the current revision. Once the archive sweeper
  Job exists, the same target moves it onto that image too. See `deploy/README.md`.

## Cursor Cloud specific instructions

The environment is repository-managed via `.cursor/environment.json`:

- `install` runs `.cursor/scripts/install.sh` (installs PostgreSQL if missing; the base
  image already ships Go; then `go mod download` + `go build`).
- `start` runs `.cursor/scripts/start.sh` (starts a user-owned Postgres cluster on
  `localhost:5432` and ensures the `educhan` role/database). It is idempotent and clears a
  stale `postmaster.pid` left by a snapshot taken while Postgres was running.
- A `server` terminal runs `.cursor/scripts/run-server.sh`, which waits for Postgres and
  then serves on port **8080**.

### Starting the app manually

If services are not already running (for example in a plain shell session), start them
yourself — do not assume they are up:

```bash
bash .cursor/scripts/start.sh # Postgres on :5432
nohup bash .cursor/scripts/run-server.sh > /tmp/educhan-server.log 2>&1 & # server on :8080
```

Add the Postgres client binaries to `PATH` when using `psql`/`pg_isready` directly:

```bash
export PATH="$(ls -d /usr/lib/postgresql/*/bin):$PATH"
```

### Testing the app end to end

Request bodies must carry `Content-Type: application/json`, and unknown JSON fields are
rejected, so pass the header explicitly.

```bash
# Health + seeded boards
curl -s localhost:8080/healthz    # -> {"status":"ok"}
curl -s localhost:8080/api/boards # -> /math/ … /lang/, then /adm/ … /meta/

# Create a thread, reply to it with a quote link, and read it back
TNO=$(curl -s -X POST localhost:8080/api/boards/meta/threads \
  -H 'Content-Type: application/json' \
  -d '{"subject":"smoke test","name":"ana#trip","body":"hello"}' \
  | python3 -c 'import sys,json;print(json.load(sys.stdin)["no"])')
curl -s -X POST localhost:8080/api/boards/meta/threads/$TNO/posts \
  -H 'Content-Type: application/json' -d "{\"body\":\">>$TNO\nreply\"}"
curl -s localhost:8080/api/boards/meta/threads/$TNO   # both posts, with backlinks
curl -s "localhost:8080/api/boards/meta/threads?page=1" # index page
curl -s localhost:8080/api/boards/meta/catalog          # catalog tiles
curl -s localhost:8080/api/boards/meta/archive          # threads pushed off the board
curl -s localhost:8080/api/boards/meta/posts/$TNO       # {"board","no","thread_no"}: where a post lives

# A poster key, as the browser makes one: 16 random bytes, base64url, no padding.
# Posts carrying it get their poster ID from it; posts without it, from the address.
KEY=$(head -c 16 /dev/urandom | base64 | tr '+/' '-_' | tr -d '=')
curl -s -X POST localhost:8080/api/boards/meta/threads/$TNO/posts \
  -H 'Content-Type: application/json' -H "X-Educhan-Poster-Key: $KEY" -d '{"body":"keyed"}'

# Confirm persistence in PostgreSQL
psql -h localhost -p 5432 -U educhan -d educhan \
  -c "SELECT b.slug, p.no, p.name, p.poster_id FROM posts p JOIN boards b ON b.id = p.board_id ORDER BY p.id;"
```

Attachments use `multipart/form-data` on the same two endpoints; `image` is the file
field, and everything else stays the same. Uploads are off unless
`EDUCHAN_UPLOADS_ENABLED=1` is set (otherwise an image post answers `403`), and
`GET /api/site` says which, with the size limit:

```bash
curl -s localhost:8080/api/site   # -> {"uploads":true,"max_upload_bytes":8388608,"captcha":false}

# Thread with an image, then read back the attachment metadata
TNO=$(curl -s -X POST localhost:8080/api/boards/meta/threads \
  -F subject="with image" -F body="look at this" -F image=@/path/to/photo.png \
  | python3 -c 'import sys,json;print(json.load(sys.stdin)["no"])')
curl -s localhost:8080/api/boards/meta/threads/$TNO # posts[].attachment.{url,thumb_url,…}

# Reply with an image; the body may be empty when an image is attached
curl -s -X POST localhost:8080/api/boards/meta/threads/$TNO/posts -F image=@/path/to/photo.jpg
```

Moderation needs `EDUCHAN_MOD_KEY` set on the server; without it every moderation
endpoint answers `403`. Restart the server with the key exported before testing it:

```bash
EDUCHAN_MOD_KEY=dev-mod-key make run
```

```bash
curl -s -X POST localhost:8080/api/boards/meta/threads/$TNO/sticky \
  -H 'Authorization: Bearer dev-mod-key'   # also /unsticky, /lock, /unlock
curl -s -X DELETE localhost:8080/api/boards/meta/threads/$TNO/posts/$PNO \
  -H 'Authorization: Bearer dev-mod-key'   # one post plus its attachment files
curl -s -X DELETE localhost:8080/api/boards/meta/threads/$TNO \
  -H 'Authorization: Bearer dev-mod-key'   # the thread, its posts, its attachments
```

Boards are created and reconfigured with the same key. Everything but the slug is
optional; the slug is lowercase letters and digits in dash-separated groups, at most 24
characters, and may not be one of `reservedBoardSlugs` (`boards.go`), nor start with
`u-`, which is a university's community, opened from the checked list instead:

```bash
curl -s -X POST localhost:8080/api/boards \
  -H 'X-Mod-Key: dev-mod-key' -H 'Content-Type: application/json' \
  -d '{"slug":"comp-sci","name":"Computer Science"}'          # 409 if the slug is taken
curl -s -X PATCH localhost:8080/api/boards/comp-sci \
  -H 'X-Mod-Key: dev-mod-key' -H 'Content-Type: application/json' \
  -d '{"description":"Systems and theory","thread_limit":50,"image_limit":100}' # omitted fields are unchanged
curl -s localhost:8080/api/boards/comp-sci/catalog            # a new board works everywhere
curl -s -X PATCH localhost:8080/api/communities/iitb \
  -H 'X-Mod-Key: dev-mod-key' -H 'Content-Type: application/json' \
  -d '{"state":"open"}'                                       # its own switch: open, closed or off
curl -s -X PATCH localhost:8080/api/communities \
  -H 'X-Mod-Key: dev-mod-key' -H 'Content-Type: application/json' \
  -d '{"state":"open"}'                                       # and the one over all of them
curl -s localhost:8080/api/boards/u-iitb                      # page at /u/iitb/; 404 while either is off
```

Archiving and the sweeper are easiest to see on a board with room for one thread and no
archive period, with the server running with `EDUCHAN_THREAD_COOLDOWN=0` so the two
threads can be posted back to back. The sweeper is the same binary in a one-shot mode,
run against the same database while the server keeps running:

```bash
curl -s -X PATCH localhost:8080/api/boards/comp-sci \
  -H 'X-Mod-Key: dev-mod-key' -H 'Content-Type: application/json' \
  -d '{"thread_limit":1,"archive_days":0}'
for body in first second; do curl -s -X POST localhost:8080/api/boards/comp-sci/threads \
  -H 'Content-Type: application/json' -d "{\"body\":\"$body\"}"; done
curl -s localhost:8080/api/boards/comp-sci/archive   # "first", archived by "second"
make sweep                                           # logs: msg=sweep threads=1 posts=1 …
curl -s localhost:8080/api/boards/comp-sci/archive   # empty; the thread now answers 404
```

Institutional verification needs `EDUCHAN_VERIFY_SECRET`; without it `/api/verify` reports
`{"enabled":false}` and everything that writes answers `403`. With no mail provider
configured the code is printed to the server's **stdout**, so read it from the log. The
flow sets cookies, so use a jar:

```bash
EDUCHAN_VERIFY_SECRET=dev-verify-secret EDUCHAN_MAIL_DEV=1 EDUCHAN_VERIFY_COOLDOWN=0 make run
```

```bash
curl -s -c jar -X POST localhost:8080/api/verify/request \
  -H 'Content-Type: application/json' -d '{"email":"you@iitb.ac.in","adult":true}'
# -> {"status":"sent","label":"IIT Bombay","expires_in":900}; the code is on stdout
# without "adult":true -> 400, and no code, no row, no cooldown
CRED=$(curl -s -b jar -c jar -X POST localhost:8080/api/verify/confirm \
  -H 'Content-Type: application/json' -d '{"code":"481920"}' \
  | python3 -c 'import sys,json;print(json.load(sys.stdin)["credential"])')
curl -s localhost:8080/api/verify                   # -> {"enabled":true}, and nothing about you
curl -s -X POST localhost:8080/api/boards/meta/threads \
  -H "X-Educhan-Credential: $CRED" -H 'Content-Type: application/json' \
  -d '{"body":"badged","badge":true}'
curl -s -X POST localhost:8080/api/boards/meta/threads \
  -H 'Content-Type: application/json' -d '{"body":"anonymous"}'  # no header, no badge
```

The credential is returned once and never again: it lives in the client's
`localStorage`, not in a cookie, so `$CRED` is the only copy a shell session has.

Confirm that nothing about the address landed in PostgreSQL — this is the property the
feature exists to hold up, so check it rather than assuming it:

```bash
psql -h localhost -p 5432 -U educhan -d educhan \
  -c "SELECT email_hash, credential_id_hash, label, expires_at FROM verification_credentials;"
psql -h localhost -p 5432 -U educhan -d educhan \
  -c "SELECT no, name, badge FROM posts ORDER BY id;"   # a badge is text, not a reference
```

Flood control is on by default (`EDUCHAN_THREAD_COOLDOWN=30`, `EDUCHAN_POST_COOLDOWN=5`,
`EDUCHAN_UPLOAD_COOLDOWN=15`, `EDUCHAN_REPORT_COOLDOWN=5` seconds,
`EDUCHAN_REFUSAL_LIMIT=60` posts the content rules send back per minute, and
`EDUCHAN_REQUEST_LIMIT=1200` requests per minute), so scripted loops will see `429` with
a `Retry-After` header. Set them to `0` when a test needs to post, report or ask
rapidly, or to probe the content rules with many refused posts:

```bash
EDUCHAN_THREAD_COOLDOWN=0 EDUCHAN_POST_COOLDOWN=0 EDUCHAN_UPLOAD_COOLDOWN=0 \
  EDUCHAN_REPORT_COOLDOWN=0 EDUCHAN_REFUSAL_LIMIT=0 EDUCHAN_REQUEST_LIMIT=0 make run
```

The captcha is off unless `EDUCHAN_CAPTCHA_SECRET` is set, to at least 32 bytes, and
`GET /api/site` says which. The curl examples above assume it is off: with it on, every
post without a badge, every report and every code request is refused (`403`,
`"captcha": "required"`) unless it carries a solved puzzle as `"captcha"` (a form field
beside an image), so test it in a browser at `http://localhost:8080`, where the page
solves one. A badged post needs none. The puzzle needs Web Crypto, which a browser gives
`localhost` but not a LAN address over plain HTTP, where the page says the check needs
https instead:

```bash
EDUCHAN_CAPTCHA_SECRET=$(openssl rand -hex 32) make run
```

For UI changes, the app is served at `http://localhost:8080` (dark-themed single page:
board index at `/meta/`, catalog at `/meta/catalog`, thread at
`/meta/thread/{no}`). Prefer a browser walkthrough for anything that affects
`internal/app/web/`, and check a phone viewport as well as a desktop one — the catalog,
the index, and the thread view each have their own narrow-screen layout. A fresh browser
meets the age screen first: answer it, or, when a check is not about the screen itself,
set `localStorage["educhan:age-ok-v1"] = "1"` before the page loads (Playwright's
`addInitScript`). Playwright's headless Chromium hides scrollbars unless launched with
`ignoreDefaultArgs: ["--hide-scrollbars"]`; a check on the board row's scrollbar needs it.

CI runs no browser, so the client's privacy and safety invariants are pinned by Go tests
that read `app.js` (`web_invariants_test.go`): the poster key and the credential only in
`submit`, the age screen storing its outcome alone and sending nothing, the badge's 18+
box never ticked in advance or kept, `/api/site` fetched only past the age screen,
`support_seen` sent only on the one resubmission from the support panel and never kept,
KaTeX's options, the highlighting cap, and the captcha's (its answer in memory only, its
puzzle started only by something done in or to a form that needs it and never on render,
each answer handed to one request, its request sent only from a form still on screen
once it has waited for its puzzle, and held while it waits, and skipped only by a badged
post). They are a floor, not a proof; a change that trips one has changed one of those
properties and needs a browser check before the test changes.

### Front end conventions

- **No inline styles or scripts.** The CSP in `middleware.go` has no `unsafe-inline`
  exception, so `<style>`, `style="…"`, and inline `<script>` are all refused by the
  browser. `TestWebAssetsHaveNoInlineStylesOrScripts` in `web_test.go` catches them first,
  in both pages' HTML and in the markup `app.js` builds as strings (it scans the scripts
  and styles too). Setting `element.style.left` from JavaScript is fine — CSP governs
  markup, not the CSSOM — which is how the quote preview positions itself, and how KaTeX
  lays out maths. `setAttribute("style", …)` is not fine: the browser refuses it like a
  `style="…"` in markup.
- **Vendored libraries** live in `web/lib/<name>/` — never a directory named `vendor`,
  which a Go module zip drops wherever it sits (`TestNoEmbeddedDirectoryIsNamedVendor`):
  the published build unmodified, its `LICENSE`, and a `README.md` naming the package,
  version, and where it came from. They
  are served from `'self'` like everything else — never from a CDN — and are left out of
  the inline-markup scan, a heuristic for markup this project writes that a minified
  library's grammars and templates are not. Instead `vendoredWebAssets` in `web_test.go`
  pins every file under `lib/` by SHA-256, so nothing lands there unlisted and nothing
  listed changes unnoticed: adding or updating a library means vetting the build and
  updating its hashes. Theme CSS is not vendored; colours stay in `app.css` with the rest
  of the tokens. The one modified file is KaTeX's `katex.min.css`, cut down to WOFF2 font
  sources because only the WOFF2 fonts are vendored; its README gives the exact `sed`,
  and `TestVendoredStylesheetsReferenceVendoredFiles` fails if any `url()` in a vendored
  stylesheet names a file that is not pinned.
- **Static caching.** `webHandler` reads every embedded file once (`webAssets`) and
  serves it with `Cache-Control: no-cache` and a content-hash `ETag`, plus a gzipped
  copy with its own `ETag` for text types, through `http.ServeContent`
  (`TestWebAssetsRevalidateAndCompress`). The URLs are unversioned, so never mark an
  asset `immutable` or give it a `max-age`: a returning reader would keep an old
  `app.js` after a deploy. Versioned URLs would have to come first.
- `img-src` is `'self' data:`, so the file picker previews an attachment as a `data:` URL.
  A `blob:` URL would need a CSP change.
- `app.css` is tokens first (`:root`), then base, layout, and components; colours live in
  custom properties and are chosen to clear WCAG AA on the panel they sit on. `--faint` is
  the one exception and is for decoration only.
- `app.js` renders HTML strings through `esc()`. Anything interpolated from the API must
  go through it.
- `app.js` is loaded as a module (`type="module"`), so it runs in strict mode and a name
  declared twice at its top level stops the whole file from loading.
  `TestAppDeclaresEachTopLevelNameOnce` reads the top-level declarations off the first
  column; keep them there. `node --check` treats a `.js` file as a classic script and
  lets a duplicate through, so check a copy named `.mjs` instead.
- Post text is markup only at display time: `bodyHTML` and the helpers above it
  (`parseMarkup`, `renderMarkup`) turn the stored body into HTML, every piece of it
  through `esc()`. Tags pair by one rule, mirrored in `markupBlocks` in `text.go` so that
  code and maths never yield quotes and a spoiler never reaches an excerpt; change both
  together, and `TestMarkupBlocks` with them (`OPAQUE_TAGS` and `opaqueTags` list the
  blocks whose text is not markup). The archive reads only the start of each opening
  post, and a cut can unpair a tag — a spoiler whose close was cut off reads as text — so
  its excerpts go through `excerptOfStart`, which first cuts back to `settledStart`, the
  part that pairs as the whole body would. Cross-board links build their href with
  `boardPath`.
- `enhancePosts(root)` is the one hook for work on posts after they are in the document
  (code highlighting and maths): `render()` and `showQuotePreview()` each call it once.
  It must stay idempotent and must never throw — a block it cannot finish keeps its
  plain rendering. highlight.js and KaTeX are loaded from `/lib/` by script (and, for
  KaTeX, stylesheet) elements the first time a post that needs them is on screen, never
  up front.
- Code: a `[code]` block is highlighted only once it comes within a screen of the
  viewport (an `IntersectionObserver`, as for maths), and a block over
  `HIGHLIGHT_MAX_CHARS` stays plain (`data-highlighted="skipped"`). One highlight.js call
  cannot be interrupted, and several grammars are quadratic on a long identifier run, so
  a crafted thread of post-length blocks froze readers' tabs; raise the cap only with a
  timing check on a throttled phone (`TestCodeHighlightingIsBoundedAndLazy` holds it at
  3000 or less).
- Maths: `[math]`/`[eqn]` render as a placeholder carrying the TeX in `data-tex`, and
  `typesetMaths` fills it with `katex.render` once the block is within a screen of the
  viewport (an `IntersectionObserver`; typesetting a long thread up front froze phones).
  **Never `renderToString` into `innerHTML`**: KaTeX's HTML carries layout in `style`
  attributes, which the CSP refuses. A few of KaTeX's own nodes still call
  `setAttribute("style")` (`\vec`, a tall brace, a TeX error and more), so
  `withStyleAttributesThroughCSSOM` routes exactly those through `style.cssText` for the
  synchronous length of one render. The options are part of the security story —
  `trust: false`, `maxExpand`, `maxSize`, and a fresh `macros` table per expression that
  turns `\def`, `\newcommand` and friends into errors, because `maxExpand` counts
  expansions, not what they produce, and one defined macro used a thousand times is
  millions of nodes. KaTeX builds `\nonumber`/`\notag` and `\tag`/`\tag*` on `\gdef`, so
  the table also replaces `\nonumber` and `\tag@literal` with stand-ins that set
  `\@eqnsw` and `\df@tag` directly; never let one return TeX that reaches `\gdef`.
  `TestKaTeXIsCalledWithItsSafetyOptions` (`web_invariants_test.go`) pins the options and
  the list; don't loosen them, or change the test to match, without a browser check that
  repeats the probes (`\href`, `\url`, `\htmlData`, `\def`, a fraction and a root under
  the real CSP).
- Every link to a board, thread, or post is built on `boardPath(slug)` (and
  `threadPath`), and every on-screen board name on `boardLabel(slug)`: a university
  community's slug is `u-{name}` but its address is `/u/{name}/`, and those two helpers are
  the only places that know it. `parseRoute` maps `/u/{name}/…` back to the slug, and
  `RESERVED_PATHS` lists the top-level words that are never a board; keep it in step with
  `reservedBoardSlugs` on the server (`TestUIReservesTheSameTopLevelWordsAsTheServer`
  reads both and fails when they differ). Cross-board links in post text use the same
  list, so a link to a reserved word stays text. `/{board}/post/{no}` resolves through
  `GET /api/boards/{slug}/posts/{no}` and replaces its own history entry with the thread.
- `formHTML` takes the thread it replies to and follows its state: an archived thread
  gets an explanation instead of a form, a locked one a note. A refusal that arrives
  after the form was drawn (`thread is archived`, say) is a notice from `errorMessage`
  that leaves the draft in place, and a re-render that then finds the thread closed puts
  the draft's text in a read-only box under the note (`keepUnsentDraft`) rather than
  dropping it. A thread at its image cap renders the picker through
  `fileFieldHTML(reason)`, switched off with the reason on screen; `blockFileField` puts
  a live form into the same state when `image limit reached` arrives mid-draft, and the
  summary line is redrawn from `state.thread`. `imageLimitReason` and `badgesHTML` treat
  `image_limit` 0 as a board whose replies never carry images, not a full thread. A
  network failure (`err.unreachable`, set by `api()`) gets its own wording, never the
  browser's "Failed to fetch". A `429` is worded for what was refused: `/verify` passes
  `errorMessage` `{ action: "code" }`, so a code request is told to wait and request a
  code again, never to post again. A not-found page names and links a board only when it is
  in `state.boards`: the slug comes from the address, and echoing any slug would let a
  crafted link write the page's copy. A history change that keeps the rendered path (a
  same-thread quote link) only calls `focusHash()`, so revealed spoilers stay revealed. A
  disabled file input is left out of `FormData`, and `submit` posts as JSON when it is.
- **A server that takes no images.** `loadSite` reads `GET /api/site`
  (`{"uploads","max_upload_bytes","captcha"}`) into `state.site`. With `uploads` false,
  `formHTML` draws no image field at all — no picker, no drop hint, no Spoiler image box —
  a file dropped on the form goes nowhere and `UPLOADS_OFF_REASON` says why,
  `threadCounts` and `badgesHTML` say nothing about the cap (a count of images posted
  before the switch stays), the catalog leaves out its empty "no image" box, and the
  empty-post notice stops offering an image. Until `/api/site` answers, or if it never
  does, the forms are drawn as before. Either way the server's `image uploads are switched
  off on this server` is handled like `image limit reached`: `blockFileField` takes the
  file off with the reason, the text stays for the next press, and `state.site.uploads`
  turns false for the rest of the visit. The client knows both refusals by
  `UPLOADS_SWITCHED_OFF` and `IMAGE_LIMIT_REACHED`, which
  `TestClientKnowsTheServersImageRefusals` checks against what the server answers, so
  change their words on both sides together. `max_upload_bytes` is the server-wide limit:
  a picked file over it is taken off the form at once, and the picker's hint and the `413`
  notice name it through `uploadLimitText` — never a board, since no board has a limit of
  its own.
- **The posting page** (`/post`, `renderCompose`; `compose.js` has the choice of topic).
  It is the board's own form drawn with `formHTML`'s `compose`, sent through the one
  `submit`, so every rule for a posting form holds there: one form on screen, one
  `headers` line, drafts in `formDraft`. What differs is where the post goes: the board
  is the topic chosen in the form, never one guessed, defaulted or remembered, and a press
  with none chosen is refused unsent (`TestAPostGoesOnlyWhereItsReaderChose`). `?to=` only
  chooses a topic that is in the list. Nothing typed is stored, or sent to look a topic
  up: the topics come from `state.boards`, and after them the communities that take posts
  (`openCommunities`) (`TestComposeKeepsAndSendsNothing`). `/` and `#` find a topic, and
  `@` a community. Each counts only at the start of a word and never inside a block of
  markup, so `and/or`, a web address, an email address, `>>>/math/` and `C#` stay text
  (`TestTopicsAreReadOnlyWhereAWordStarts`); no lookbehind there, which older Safari
  cannot read at all. Enter picks a topic only while one is marked, and is a new line
  otherwise. The cursor goes to the message only for a press of Post
  (`postPressed`, `TestPostTakesTheReaderToWrite`), since that starts the captcha's
  puzzle. `postHere` answers the header's button on a page with a form: it sends what is
  written on `/post`, but never stands in for a support panel's **Post anyway**, and
  elsewhere warns once before leaving something half written. A field folded away
  (`data-more-fields`) is opened by whatever points at it (`showMoreFields`).
- **University communities** (`communities.js`; `state.communities`, which `loadSite` keeps
  apart from `state.boards`). A community is drawn by the same functions as any board.
  `boardHeadHTML` puts the notice at the top of every page of one, before the rules and
  never folded away, and `formHTML` puts the line above the button, or a closed note where
  the form would be (`TestACommunitysNoticeIsAlwaysInSight`). Those words and the four
  shared rules were approved by whoever runs the site, and
  `TestTheApprovedWordsOfACommunity` holds them as they stand: ask before changing one.
  The rules are `SHARED_RULES` and are written nowhere else. Whatever the site says about
  communities is inside `communitiesOn()`, so that nothing speaks of them while there are
  none (`TestNothingSpeaksOfCommunitiesWhileThereAreNone`).
- **The captcha** (`/* Captcha */` in `app.js`, server side in `captcha.go`). `loadSite`
  reads `captcha` from `GET /api/site` into `state.site.captcha`, and a form's note on
  the check is drawn by its button only while that is on. The puzzle starts only on
  something done in or to a form that needs it, never on render: focus moving into a box
  to write in, however it gets there (the `focusin` listener; a quote, the `/verify`
  buttons and a press of the header's Post button put the focus there too, but the
  address `/post` opened, reloaded or gone Back to never does; the badge box is not one),
  unticking the badge on a
  form whose tick stopped a puzzle or that already has something written or attached
  (`captchaBadgeToggled`, `captchaFormHasWriting`), the page taking a ticked badge out
  of a form on screen with something written or attached (`withdrawBadgeOption`, for the
  badge changed in another tab or in this one, and a refusal of the badge as expired or
  revoked; never Forget this browser, where the tab hears it as that, which sends
  nothing, nor `/verify` loading over the form; a form off the screen then, while a post
  link's lookup loads say, starts none, nor does the form a redraw draws in its place,
  noted or told of the refusal), the press that is then refused once to say so, on a
  form with something written or attached (`submit`), an image picked or dropped on it
  and attached (`captchaImageAttached`; not one a re-render puts back), a refusal saying
  it spent the answer while its form is on screen, and a press with no good answer held.
  Ticking the badge stops it unless a request is waiting for it (`stopCaptcha`, which
  says whether it stopped one). It runs ALTCHA's vendored worker in up to
  `CAPTCHA_MAX_WORKERS` copies with interleaved counters (side by side where the browser
  allows; Chromium runs their Web Crypto on one thread), and only in a secure context
  (`CAPTCHA_INSECURE` otherwise) with `Worker` and `crypto.subtle` (`CAPTCHA_FAILED`
  otherwise), failing before any fetch, and only on a response shaped like a challenge
  (`CAPTCHA_UNAVAILABLE` otherwise); a `429` from `/api/captcha` says too many checks
  were started from the reader's network, with its wait, or, with none given, too many
  requests of any kind (`captchaBusy`), never a post's or a code request's cooldown.
  Every copy is terminated when the puzzle ends, a throw while starting them included. A
  copy that times out answers `null`, and the puzzle is said to have taken too long
  (`CAPTCHA_TOO_SLOW`) only when every copy did, failed
  (`CAPTCHA_FAILED`) otherwise. The answer is kept in the `captcha` object in memory
  only, never in storage or a draft, and read only by `captchaAnswer`, `takeCaptcha`,
  `keepCaptcha` and `solveCaptcha`. `sendWithCaptcha` sends a post, a code request or a
  report, solving first when needed: a report only while its dialog is open for it (**The
  Report dialog**, below), others only from a form still on screen (`formOnScreen`: in
  the document, and on the page it was pressed on, by `routeKey` for a posting form,
  which a redraw of its page carries, and, for a `/verify` form, which none does, by the
  render it was drawn for) in a browser not forgotten since the press, asked once it has
  waited for the puzzle and again when a refusal of its answer arrives; one with an
  answer held already, or needing none, goes with the press. A form's page is the one
  noted as it was drawn (`drawnFor.route`, read at the press), by the render that drew
  it, or by `drawVerifyStep` for each step of `/verify`, one Forget this browser draws
  over the error of a `/verify` that would not load say, never a render begun since that
  has not drawn yet: a post's board and thread are where it goes, and it is the page a
  post or a code request is answered on, so one pressed just after a link is answered as
  off the screen, a post going to its form's own board and thread, unless the page being
  loaded has its form's `routeKey` (another page of the same board's index, say, or its
  thread again), which carries it (`carriedDraft`, below). Each request takes its answer
  out of the page as it is handed over (`takeCaptcha`), so a second press while one is
  on its way solves a fresh puzzle, and puts it back (`keepCaptcha`: only into an empty
  place, only while good) only when it left it unspent, or may have spent it without
  saying so, as when it brought no response, or the `500` for a spend whose database
  reply was lost: if spent, the first request whose `checkCaptcha` can look it up is
  refused as used and solves a fresh one, while one refused before that check (a reply
  to a thread locked meanwhile, or an image whose header does not read, say) or by a
  lookup that fails (a `500` with no header) does not learn it was used and puts it back
  again on the same terms, and one checked after the secret was rotated is refused as
  invalid and solves a fresh one too. One that waited for its puzzle, and whose form has
  left the screen by the time it is solved, is dropped unsent with its answer put back,
  on the same terms, while one with an answer held already, or needing none, goes with
  the press. Sent or not, one whose form has left the screen is not navigated from and
  says nothing on the page the reader went to; a post that did go still empties and
  releases its form, wherever it is. A post's form keeps instead the way to word what it
  would have been told on screen (`unsaidNotices`), such as the refusal or, for a post
  not sent, that nothing was posted (`errorMessage`, or `FORGOTTEN_BEFORE_SENDING` when
  a forget since the press had come by the time it was dropped), worded when a redraw
  tells it (`restoreDraft`, `render`), for the form then drawn or kept and the text and
  image it holds then, with whether it had the focus at the press, until a redraw tells
  it or its next press takes it out, one refused before anything is sent included, which
  after a refusal of the image itself first switches the picker off as below, unless an
  image has been attached since, which is left for the server to answer. Any redraw that
  brings the form back to its page tells it, whenever it began: `captureDraft` carries a
  form held or still owed a notice into a redraw of its own page, a post link's lookup
  into its thread say, or Update, the same link again or Back to that page, pressed
  before the answer or after it. It says that notice once and gives the focus as
  `release` would, as it puts the form's values back into its own page (`restoreDraft`),
  or as it keeps that page, form and all, when it will not load, ahead of why
  (`render`), where a refusal of the image itself also switches the picker off and puts
  the thread's counts in step, as on screen (`blockRefusedPicker`); a page drawn afresh
  draws both from what the server says by then. A render a newer one overtakes says
  nothing, leaving that to the newer one; a redraw that does not bring the form back,
  such as one for another page, one the reader begins once the page has blanked, a post
  link's lookup that fails, whenever it fails, or the thread's load after it failing
  once the page has blanked, either drawing its error in the page's place as another
  page that will not load does, or one that draws the thread locked or archived
  meanwhile, which draws no form and keeps the unsent text under its note
  (`keepUnsentDraft`), says nothing either, and the form takes its entry with it. From
  the press to the answer the form is held (`holdForm`: controls switched off once the
  form has been read and checked, straight into the `try` whose catch releases them, and
  switched back on after a refusal, with the focus on the button, without scrolling to
  it, if the form had it and it is still lost, on the page or nowhere, or after a
  success once the form is emptied; a badge box drawn into the form meanwhile, for a
  badge stored in another tab or by a confirmation in this one, say, is drawn switched
  off and switched back on with them, and one taken out, the badge forgotten say, stays
  out (`drawBadgeOption`); `app.css` makes the held controls look switched off). A
  redraw of the form's own page while the form is held or still owed a notice (above),
  such as Update, or another page of the same board's index, which has the same
  `routeKey` (the view, the board and the thread, never the index page), keeps the page,
  dimmed, in place of the skeleton (`keepPage` in `render`), with the thread its
  controls read and the open image left as they are until something is drawn in its
  place (`leavePage`), as every render leaves them, a post link's lookup included, so a
  refusal answered while that redraw loads updates the page on screen, and puts the held
  form itself into the new page in place of the one drawn there, its `<details>` opened
  (`heldForms`, `captureDraft`, `restoreDraft`); a form answered by then is read for its
  values like any draft, emptied after a success, and told what it would have been told
  if it was answered off the screen (above), or, refused on screen with the focus given
  back to its button (`refocusedForms`, noted by `release` and taken out at every
  press), has the new form's button given it in place of that one, gone with the old
  page; one whose ticked badge the server refused as expired or revoked while it was
  away is noted as well (`badgeWithdrawn`), which that notice takes the place of, while
  a redraw that reads the form once it owes none, after a press refused as empty say,
  carries the note into the form it draws, so its next press is refused once. A redraw
  whose form is pressed while it loads does the same: `captureDraft` notes with a form
  it reads for its values how often it had been pressed (`presses`), and `carriedDraft`
  carries the form held instead once it has been pressed since, as `keepPage`, the
  skeleton's timer, the failure branch and `restoreDraft` each read the draft when they
  use it, so a post pressed while a redraw that brings its form back loads, Update or a
  post link's lookup into its thread say, is answered as if pressed just before it
  began: on its form once that is back on its page, a success going to the new post and
  a refusal said once, with the focus as on screen, and as off the screen while the
  lookup has it away, with no copy of what it sent left in a new form. A press refused
  then before anything is sent, an empty one or one the badge's note refuses say, has
  the form carried held too, so a redraw with its `routeKey` keeps the page for it, with
  no skeleton, and a failed load keeps it, while the same press made just before the
  redraw began has the form read for its values, and the page is not kept for it. So
  every press made while the redraw loads is answered on its form, sent or not: the
  refusal is kept with the form as the way to word it (`refuseUnsent`, `refusalNotices`)
  and left up while the redraw loads, through the render that draws the thread after a
  post link's lookup too, and while it is still the notice on screen (`unsentOnScreen`)
  a redraw that draws the form again words it again there for the form drawn and what it
  holds then, leaving it as it is in words that come out the same, Update say, with the
  focus on its button if it was lost (`restoreDraft`), and a page kept when the redraw
  fails to load keeps it with the error after it; it says nothing when those words no
  longer hold, something written since an empty press say, taking the notice off. One
  the reader has dismissed, or that another notice has taken the place of, is said no
  more, and a redraw that draws another page, a page with no form, the age screen or an
  error in the page's place takes it off while it is still up, the form it speaks of
  having gone. A draft, held or not, is keyed by the page on screen (`drawnFor` in
  `captureDraft`), never by a render begun since that has not drawn yet, so the second
  of a double click neither carries the form into the page it goes to nor keeps the page
  on screen under that page's address. A redraw that fails to load leaves the kept page
  on screen, held form and all, with the address bar, `renderedPath`, `state.route` and
  `state.thread` put back as that page was drawn for them (`drawnFor`, noted by the
  render that drew it, however many redraws of it have failed since) and the error in a
  notice. The address bar goes back (`history.replaceState`) by replacing the history
  entry the reader is on when the redraw fails, so after a link, with nothing pressed
  while the redraw loads, the history holds the kept page twice and the first Back stays
  on it (`popstate` finds `renderedPath` and only moves to the fragment), and a Back or
  Forward that will not load leaves the entry it went to holding the kept page. A link
  pressed while a redraw for another address loads, the same one again or a jump within
  the page, adds an entry, and that is the one replaced, so the entry for the page that
  failed is left behind it and Back loads that page again; after Update, whose page is
  the one kept, the entry a jump within the page leaves behind is the kept page's own,
  and Back stays on it. A render a newer one has overtaken draws nothing, loaded or not,
  and says nothing (`overtaken`, which the board, thread and /verify views ask once
  their request is answered, as does every redraw of /verify, after a confirmation or a
  forget say, a forget drawing it only while /verify is the page being drawn), so of two
  redraws only the later one is shown or said to have failed. Either way the post goes
  ahead and is answered on the form on screen, and a success goes to it. The loading
  state, the dimming and the skeleton that may follow it, is the latest render's
  (`rendersBegun`): every render begun, whatever its view, ends any before it
  (`endLoading`), so an older render still loading neither blanks a newer page nor shows
  one still loading as loaded. When the hold ends, success or refusal, `release` leaves
  the held form's picker as a redraw meanwhile drew it, switched off with that drawing's
  reason (or the site's, where it drew none) or switched on (`redrawnPickers`), and a
  refusal of the image itself (image limit reached, uploads switched off) then switches
  it off and puts the thread's counts in step (`blockRefusedPicker`): the submit handler
  does so for a form on screen, and for one answered off the screen the page a failed
  redraw keeps for it does (`render`), while a page drawn afresh draws its picker and
  counts from what the server says by then, the image having gone at the refusal. A
  picker `release` switches off loses its image, and `release` then returns the reason,
  which every later notice but those two refusals, a refusal's or a forget's, adds,
  saying the image was taken off and why (`imageTakenOff`), or, for a refusal of the
  thread itself (archived, locked, gone), only that it was taken off, since no post can
  go there. A refusal answered while a redraw loads, before it draws, ends the same:
  `restoreDraft` words the refusal's notice, while it is still the one on screen, again
  for the form it draws, as the submit handler kept it (`refusalNotices`,
  `rewordRefusal`), with the new page's reason when that page takes the image off
  (`pickerRefusal`), and adds the image's going and why to any other notice on screen,
  rather than putting the picker's reason in its place, but for the refusal of the image
  itself it has just said from `unsaidNotices`, which says so already: an image attached
  since then goes with nothing added, as on the page a failed redraw keeps, so the
  refusal is said once. Each notice is worded for what the form still holds when it is
  worded: its text read from the box after `release` and the image it sent unless
  `release` took that off; for one a redraw tells or rewords, the text and image of the
  form it draws or keeps; and for one worded again in place (`rewordRefusal`), the text
  and image of the form on screen then (`errorMessage`'s `hasText`, `hasImage` and
  `imageOff`). A post left with nothing is told nothing of what it holds, and one left
  with nothing because `release` took its image off is told to write something instead,
  unless the thread takes no posts at all. A request that succeeds keeps the answer it
  took; a refusal carrying `"captcha"` drops it and, while the form is on screen, sends
  once more with a fresh one, whose refusal says nothing was posted, or for a code
  request that no code was sent, and `"required"` also turns `state.site.captcha` on for
  a page drawn without knowing, as a `404` from `GET /api/captcha` turns it off, the
  request then going without an answer. Any other refusal, or no response at all, puts
  the answer back, on `keepCaptcha`'s terms, unless it carries `Educhan-Captcha: spent`
  (`CAPTCHA_SPENT_HEADER`, set by `spendCaptcha`, a `429` from the second flood-control
  check included), which drops it and starts the next puzzle at once if the form is on
  screen and the browser not forgotten since the press. A post that carries the badge
  never waits for or sends an answer (`() => state.site.captcha && !held`), and a code
  request always does. `CAPTCHA_LIFETIME_MS` must be no more than the server's
  `captchaTTL` less a minute. `TestCaptchaAnswerStaysInMemory`,
  `TestCaptchaIsAskedForOnlyWhenSomeoneWrites`, `TestCaptchaIsSkippedOnlyByABadgedPost`,
  `TestClientAndServerAgreeOnTheCaptcha` (which also holds `CAPTCHA_TIMEOUT_MS` to the
  two minutes, the hardest base puzzle at 4 ms an attempt to half of it,
  `CAPTCHA_MAX_WORKERS` to the four copies the README names, counting interleaved, and a
  `404` from `/api/captcha` to turning the captcha off),
  `TestCaptchaWorkersAreAlwaysStopped`, `TestARequestGoesOnlyFromAFormOnScreen`,
  `TestAPendingFormIsHeld`, `TestAHeldFormSurvivesARedrawOfItsPage`,
  `TestCaptchaRefusalSaysWhatTheFormStillHolds`, `TestTheCaptchaFAQSaysWhatThePageDoes`,
  `TestCaptchaIsNotWorkedOnForNothing`, `TestEachCaptchaAnswerGoesOnOneRequest` and
  `TestForgettingTheBrowserCancelsWhatIsOnItsWay` pin these; the worker needs no CSP
  change (`TestContentSecurityPolicyNeedsNoExceptionForTheCaptcha`). The server's
  figures that the README, `.env.example` and `app.js` quote (300 challenges a minute,
  half an hour, a work of 1500, a secret of at least 32 bytes) are pinned as figures,
  not by the names of their constants (`TestTheCaptchaNumbersTheDocsQuote`), so changing
  one means changing those pages too. On the server the answer is checked
  (`checkCaptcha`: signature, expiry, the work, and a lookup that it is not already
  spent) before flood control. A lookup that fails, or a spend the database does not
  apply (one that raises, say), answers `500` "could not check the captcha", with no
  captcha reason and no spent header, and starts no cooldown: the request has not spent
  the answer, so the page puts it back for the next press, on `keepCaptcha`'s terms
  (`TestAFailedCaptchaLookupOrSpendKeepsTheAnswer`, where it posts once the database is
  back). A spend the database applied but whose reply was lost answers the same, though
  the answer is spent (above). Flood control comes in two halves: the check
  (`notCoolingDown`, or `waitedOut` for a code request or a report) refuses with a `429`
  and starts nothing, then the content rules read a post (`refuseContent`, whose
  refusals keep the answer), then the answer is spent (`spendCaptcha`), and only then
  does `allow` (or `allowAction`) check again and start the cooldowns, before any upload
  is processed. So a request refused as used, which only a replay racing its original
  can be at that point, starts no cooldown (`TestALostSpendStartsNoCooldown`), and of a
  burst from one address that all passed the first check and need the same cooldown (new
  threads or replies on one board, or images anywhere), of reports or code requests from
  one client, or of code requests for one email address, at most one goes ahead, and the
  second check refuses a request only for a cooldown one that went ahead started
  (`TestABurstFromOneAddressPostsOnce` for threads,
  `TestABurstOfRepliesFromOneAddressPostsOnce` for replies,
  `TestABurstOfImagesFromOneAddressPostsOnce` for images on two boards,
  `TestABurstOfReportsFromOneAddressSendsOne` for reports, and
  `TestABurstOfCodeRequestsFromOneClientSendsOneCode` and
  `TestABurstOfCodeRequestsForOneAddressSendsOneCode` for code requests; each holds its
  burst at the spends (`spendingBurst`) until all of it has passed the first check, so
  it fails on every run if the second check, or one of its keys, is dropped from its
  handler). A request refused by the second check that carried an answer has spent it
  and carries the spent header; one refused by the first kept its answer. A badged burst
  posts once too (`TestABadgedBurstFromOneAddressPostsOnce`), but spends nothing between
  the halves, so the first check alone holds it and the test does not pin the second. In
  the posting handlers the check is the last refusal before flood control; in
  `handleVerifyRequest` it comes straight after the 18+ attestation, before the address
  is parsed, and in `handleReport` once the reason and the post are known.
- A re-render replaces the posting form, so `captureDraft`/`restoreDraft` carry the
  half-written post — the attached file included, via `DataTransfer` — across it. New
  fields need adding there too. The spoiler box lives in the file preview and is
  restored only alongside the file it was ticked for, and the badge box only for the
  badge it was ticked for.
- **The content rules' answers** (see Content rules and held posts below) are given in
  the form, never as a page change, beside the text they are about. They go in the
  form's own notice (`data-form-notice`, above the buttons; `showFormNotice`). Every
  other refusal of a post stays in the page's `#notice`, after **Post anyway** too. That
  notice is in the sticky header, because from the reply form of even a short thread the
  top of the page is out of sight (`TestTheNoticeIsInTheStickyHeader`). The draft stays
  as it was for a block and for support, and a held post empties the form as a published
  one does.
  - **A block** is worded by `blockedMessage` (through `errorMessage`): the server's
    sentence, which says what it found and in which field, then the server's `match`,
    quoted. A refusal without the sentence gets this page's words for its rule.
    `pointAtMatch` focuses the field, brings the notice and then the field into view,
    clear of the sticky header (`revealClearOfHeader`,
    `TestNarrowScrollMarginsMatchTheHeaderWrap`), and marks it `aria-invalid`, described
    by the notice, until the poster edits it (`markInvalid`, `clearInvalid`). It selects
    the copy of the match that `occurrence` names. The search lets runs of whitespace
    differ, because the server quotes the post as it tidied it, and each search starts
    one character on from the last place found, as `matchOccurrence` counts. The last
    copy found stands in if there are fewer, and a match the server cut short is
    selected to the end of its run of text.
  - **Support** opens `showSupport`'s panel above the buttons: the server's sentence,
    `HELPLINES_HTML`, and **Post anyway** and **Go back**. The form's own buttons are
    hidden while it is open. Post anyway is an unnamed submit button of the form, so the
    second request goes through the one submit handler and the one headers line:
    `supportSeen` is read from `event.submitter` and adds `support_seen` to that request
    only, as `true` in JSON or `"1"` in multipart. It is never stored, put in the draft
    or left on the form, so the next post with the same words is asked again
    (`TestSupportSeenIsSentOnlyFromSubmitAndNeverKept`). Post anyway takes no press that
    was not meant for it. The panel opens where the button just pressed was, and before,
    the second click of a double click on Post reply landed on Post anyway, so the post
    went up with the helplines unread. A press on the panel or on the form's notice
    within `VERIFY_SETTLE_MS` of its opening is let go (`contentAnswerAt`,
    `pressedTooSoon`), and Enter in the Subject or the Name, which presses the form's
    first submit button, does nothing while the panel is open
    (`TestPostAnywayIsNeverPressedByAccident`). Go back closes the panel
    (`closeSupport`) and puts the cursor in the message, clear of the header. The panel
    hides the badge's box, so `drawBadgeOption` closes it when it draws over a ticked
    one: Post anyway would otherwise send the post without the badge it was written to
    carry. Nothing here traps the reader or blocks the post.
  - **A held post** leaves the poster on the thread or board it was written on, since
    the answer has no number and nothing could show the post yet. The notice says it is
    waiting for a moderator (`heldNoticeHTML`) and never why, and links to the FAQ's
    `faq-checks` and, on every held post alike, to `faq-help`.
  - **A form drawn again, or off the screen.** `rulesAnswers` keeps each form's last
    answer as a function that says it in the form it is given (`rulesAnswer`), so a
    redraw that brings the form back says it again there (`render`, `restoreDraft`).
    Every press deletes it, and so does closing the panel. A poster who has gone to
    another page is told there, in the page's notice, that a post is held
    (`HELD_ELSEWHERE`) or where to get help (`SUPPORT_ELSEWHERE`). Whoever sits at a
    browser after Forget this browser may be someone else, so neither is said there, the
    forget takes either off, and what a form was told goes from it too, though an open
    support panel stays beside its text (`forgetOnThisPage`, `forgetForm`,
    `restoreDraft`). A block on the Name that comes in after a forget never quotes it
    (`rulesAnswer`). A block waits for its form to come back
    (`TestContentRulesAnswersReachTheFormOnScreen`).
  - The outcome names, the two block rules, `created.held`, `occurrence` and both
    `support_seen` encodings are held to the server by
    `TestClientReadsTheContentRulesAnswersTheServerGives`. Copy here follows the rules
    page: plain, kind, no claim that a check keeps anyone safe or that anyone is
    watching, and no "this was a mistake" button: nobody would read it, since a report is
    about a post on the site and one that was sent back never was.
- **The Report dialog** (`openReport`, `sendReport`). `postHTML` puts **Report** in the
  heading of every post, and it opens one dialog, outside `<main>`, so that a page still
  loading is drawn under it. The dialog is drawn afresh each time, asks for one reason
  with none of them chosen, and has nothing to type in
  (`TestTheReportDialogAsksForOneReasonOnly`). For half a second after it opens or
  changes it takes no press (`pressedTooSoon`), since the second of a double press on
  Report would choose a reason. The request has the board, the post, the reason and the
  captcha's answer, nothing about who sends it, and nothing of it stays in the browser
  (`TestAReportSaysNothingAboutWhoSendsIt`), so Forget this browser leaves one on its
  way alone. It goes through `sendWithCaptcha`, whose `onScreen` here is that the dialog
  is open for that same report (`reporting`), so closing it calls off one that waits for
  its puzzle. The words after it say what happens to the post and promise neither a time
  nor an answer, and they come with `HELPLINES_HTML` after the reasons that may be about
  the reader, and `DANGER_HTML` after the others (`TestTheThankYouSaysWhatHappensNext`).
  A post that its report hid leaves the page with a note in its place, and nothing else
  is drawn again, so what the reader has written stays
  (`TestAPostItsReportHidLeavesThePage`).
- A spoilered attachment (`attachment.spoiler`) renders as a `<button>` tile with the
  caption and thumbnail in a `hidden` wrapper behind it; the server thumbnails it as
  usual, and hiding it is entirely the client's job. Keep the thumbnail inside the
  hidden wrapper: a lazy image there is not fetched until it is revealed.
- **The age screen** (`MIN_AGE` in `app.js`: 13, and 0 switches it off) stands in front
  of every view but `UNGATED_VIEWS` (`/rules`, `/faq`). `render` asks `ageStatus()` before
  anything else, and nothing is fetched until it says "ok": `loadSite` gets the board list,
  the verification flag and the site's settings (`GET /api/site`) once, on the first page
  past the screen, not at start-up (`TestSiteSettingsAreFetchedOnlyPastTheAgeScreen`).
  The screen is a `<dialog>` opened with `showModal()`; Escape is blocked three ways
  (keydown, `cancel`, and reopening on `close`), because Chrome lets a repeated Escape
  through a cancelled `cancel`. Only the outcome is stored, as `educhan:age-ok-v1` or
  `educhan:age-refused-v1`, through `storageGet`/`storageSet` so blocked storage means
  asking again next visit rather than a broken page. **The birth month and year are
  never stored, sent, or logged**: they live in two unnamed selects in a
  `method="dialog"` form and are removed from the page once compared. Keep it that way,
  keep the question neutral (no threshold in the copy, nothing preselected, no "I am old
  enough" box), and never add a way back from a refusal. Renaming the refusal key would
  be one, so a changed screen bumps the pass key's version and never the refusal's.
  With no day to go on, `ageFrom` errs young, so an answer in the current month exactly
  `MIN_AGE` years back is refused without being stored: that person may have turned
  `MIN_AGE` this week, and next month the same answer passes.
  Every sentence that names the age is built from `MIN_AGE`.
- The rules (`renderRules`) open with what a post is never taken down for: opinions, being
  wrong, swearing and bad taste, rudeness about things, and short or basic posts. The
  owner approved those words and the rules under them, so changing what may be posted is
  the owner's decision and not a matter of copy. What the moderators' page says to do
  about a report (`KINDS` in `mod.js`) follows the same rules and changes with them
  (`web_rules_test.go`).
- The FAQ (`FAQ_SECTIONS`) makes claims about what the code does — poster IDs and the
  poster key, tripcodes, what is logged, the badge, the age screen, the content checks
  (`faq-checks`), what becomes of a report and of a post that is taken down
  (`faq-report`). So do the rules, about what the content checks send back, hold, and
  answer with where to get help first, how to report a post, and what a moderator can do
  (approve a held post, take down a post or its thread, lock the thread). A change to
  any of those changes the pages in the same commit, and neither page describes a
  feature before it exists. Both end with `HELPLINES_HTML`, one static list for every
  reader: no lookup of where they are, and external links carry
  `rel="noopener noreferrer"` and open in a new tab (`target="_blank"`, said to screen
  readers), because the list is also the support panel's and leaving in the same tab
  would lose the unsent draft. The rules and FAQ are readable before the age screen, so
  they must not depend on anything fetched: what a server can switch off — images, the
  badge — they qualify in words ("Not every educhan site …") rather than by reading a
  flag. Both send a reader to `/contact` only where the footer links it
  (`hasContactPage`, `TestTheContactPageIsOfferedWhereThereIsOne`). The footer is not
  one of those pages, so its sentence inviting readers to verify (`data-verify-footer`
  in `index.html`) stays hidden until `GET /api/verify` says the feature is on. The
  header's Verify link stays regardless: `/verify` also holds Forget this browser.
- The verification credential lives in `localStorage` under `educhan:credential` and is
  attached in two places in the whole application: to the badged post, in `submit`, and,
  through `withBadge`, the one way `reveal.js` is given to send it, to the three steps
  of a mutual reveal the other person relies on (open, ask, agree). The key made for the
  first of them is stored before it goes and dropped only when the server refuses it,
  never on a `404` or a failure, which a step still on its way or already taken can meet
  (`TestRevealKeepsItsKeyUntilTheStepIsRefused`).
  `readBadge()` decodes its claims locally to decide what to show — the
  signature is the server's to check, and it re-derives the label from its own record on
  every badged post, so a forged local claim buys a 403 and nothing else. A posting
  form's badge box sits in a slot that names the badge it offers (`data-badge-option`, a
  number `badgeNumber` gives each credential the page reads, never the credential
  itself, which `badgeOffered` reads back), and a post goes out only under the badge its
  box named: before that, a box ticked for one institution sent the other's credential
  when the badge changed under the form, Verify pressed for another address and the
  reader gone on to a board before the answer
  (`TestPostingFormSendsOnlyTheBadgeItNames`). No open tab goes on offering a badge
  storage no longer holds, and the next form a tab draws offers the one it holds: a tab
  that sees the credential change in another (Forget this credential or Forget this
  browser pressed there, the badge refused there as expired or revoked, another address
  verified there) reads it again and, when it is not the badge that tab offered, draws
  the option again in every posting form on screen for the badge it holds now, unticked,
  or none (`drawBadgeOption`, which moves focus on the box to the box drawn in its
  place, or to the form's button when there is none), and draws `/verify` again only if
  it shows the badge panel, once the page has asked the server, and not if another step
  has been drawn there meanwhile (`renderVerify`, which leaves that drawing alone while
  it is on screen). The address step is left as it is, as is one the reader moves to
  (Verify another address, Use a different address) while a redraw asks the server, and
  so is a code step unless the badge read in is one newly verified there: the browser
  has one verification in progress, held by its cookie, so that badge spent or replaced
  the code a step asks for when no confirmation of it is on its way, and the step goes,
  drawn again as the panel with a notice if it is on screen, once the page has asked the
  server (`codeSpentElsewhere`; `CODE_SPENT_ELSEWHERE` says an address was verified in
  another tab and the code here no longer works, never that the one is why). A
  confirmation already on its way (one at most, since Verify requests go one at a time),
  counted on the step (`confirming`) from before it is sent until it is answered,
  whether its form is still on screen or `/verify` has been drawn again over it, may
  have reached the server first and verified this tab's address, so it is left to its
  answer, the step only marked (`spentElsewhere`): a success draws the panel for the
  badge it earned, over its own form or over the code step `/verify` drawn again
  meanwhile shows, once the page has asked the server, unless a forget has drawn
  `/verify` meanwhile, whose notice stays; and a refusal of any kind puts the step away
  then, with the notice wherever a code step is on screen. A code request still on its
  way draws its code step when answered, the cookie its answer sets holding the
  browser's verification from then on (`followCredentialStorage`, by the `storage`
  event, `TestForgettingTheBadgeReachesEveryTab`). A form that had the badge ticked,
  idle or with its badged post on its way (unless the badge is settled first, as when
  that post goes through, the badge with it), refuses its next press once, saying the
  badge has gone, that the badge the page holds now, if any, is offered unticked, and
  that pressing again posts without it, under the same ID as the reader's unbadged posts
  in a reply's thread while the poster key is the one it had (`withdrawBadgeOption`,
  `badgeWithdrawn`, `TestABadgeTakenFromUnderAFormIsSaidAtItsNextPress`): said nothing,
  the post would go out tied to those posts, which the badge's own ID is there to keep
  apart. With something written or attached, that form also starts the puzzle the post
  then needs, as the reader's own untick would, so the press after the refused one
  usually finds it solved; a form noted by a redraw (`restoreDraft`), since drawing a
  page starts nothing, starts it at the refused press. A redraw's draft carries a ticked
  badge as the badge it was ticked for, and ticks the new form's box only if the form
  offers that one: a form offering none, or another verified meanwhile, is noted
  instead, so no badge goes out that the reader did not tick, and the reader ticking or
  unticking the box takes the note off. A press with the box ticked that finds the page
  holding another badge than the one its box was drawn for, or none, is a badge taken
  from under the form: its box is drawn again and the press refused once with the note.
  Wherever the page's badge changes while a posting form may be on screen, the option is
  drawn again in the forms there as for another tab's change: a confirmation answered
  after the reader left `/verify` (`offerHeldBadge`), the feature switched off or the
  badge run out as `/verify` loads (`loadVerification`, which starts no puzzle, as
  drawing a page never does), and a badged post refused as expired or revoked, for a
  form on the page the reader went to meanwhile, and for `/verify` there, drawn again
  where it shows that badge's panel, as another tab's is, so it says why the badge went
  (`TestAFormSendsOnlyTheBadgeItWasDrawnFor`). A held form a redraw has taken off the
  screen, while a post link's lookup draws its skeleton say, misses each of these, so
  `restoreDraft`, putting it back, draws its option again if the page no longer holds
  the badge its box was drawn for, noting a ticked box but starting no puzzle
  (`TestForgettingTheBadgeReachesEveryTab`). Forget this browser takes the option out
  without a word and drops the note: a word would tell whoever presses next that the
  browser held a badge, and with the poster key gone the post shares an ID with none
  made before. A badged post refused as expired or revoked forgets the credential it
  sent only while storage still holds it, so a badge verified since in this browser
  stays, and its form, still on screen with something written or attached, starts the
  puzzle the post it goes on to needs: forgetting whatever was stored deleted a badge
  the server cannot hand out again. The refusal's notice tells a form on screen; one off
  the screen, while a post link's lookup loads say, is noted, starting nothing, and
  keeps the way to word that notice: a redraw that carries it held, begun before the
  answer or after it while the notice is still unsaid, words it and says it as it puts
  the form's values back into its own page, noting nothing on the form it draws and
  ticking its box there only for a box ticked since, on the page still in sight
  meanwhile, for the badge that form offers, or keeps that page, form and all, when it
  will not load, dropping the note. A press before then drops the notice and is refused
  once by the note, unless it is refused before that, as empty say, and a redraw after
  such a press carries the note, so the form it draws refuses its next press once. When
  storage holds another badge, verified since in this browser (in another tab, or in
  this one by a confirmation answered after the reader left /verify), at the answer or
  by the time the notice is worded again for a form on screen, or for one off it at the
  answer or by the time a redraw tells it, and the browser has not been forgotten since
  the press by the time the form is told (a badge stored after a forget is someone
  else's, so the form is then told the server's words), the form is told so in the
  page's own words rather than the server's "verify again" (`badgeReplacedNotice`), on
  screen at the answer or, off it, when a redraw tells it: its badge was replaced by one
  verified since in this browser, so nothing was posted, and, unless the post is left
  with nothing in it when the notice is worded, neither text nor image (the form is then
  told only what went, and, for an image `release` took off, why and, by
  `imageTakenOff`, to write something instead), pressing again posts without a badge,
  and ticking the form's box, which now offers the new one, posts with that one. It
  reads the badge held, the form's box, the poster key and what the post holds, text and
  image, when it is worded, as it is said: on screen at the answer; off it, by the
  redraw that tells it, for the form drawn or kept then; again by a redraw loading
  meanwhile that draws the form again while the notice is still up, Update say, or that
  takes the image off, for the form it draws and the text and image put back into it
  (`restoreDraft`), the page kept on screen until then still in the reader's hands; and
  again in place while it is still the notice on screen, when the form's box is drawn
  again for another badge or none, on a change of badge in another tab say
  (`withdrawBadgeOption`), or the browser is forgotten, in another tab say
  (`forgetForm`), both calling `rewordRefusal`. Each time, the form drops a note left on
  it since (a box ticked since and taken out with its badge, say). Each can change by
  then: with no badge held, forgotten since, it ends with what pressing again does; with
  another, verified since, it names that one; with the new badge's box ticked since, it
  says that pressing again posts with that badge; and for a post left with nothing in it
  since, its text erased say, it says only what went. Worded again in place, only the
  notice's text changes, so the focus, on its dismiss button too, and the scroll stay
  where they are; the notice is an alert, so a screen reader hears the new words, and
  words that come out the same are left as they are and not heard again. After Forget
  this browser it is the server's words, so the screen names no badge the browser held.
  The reader's own changes to the form while the notice is up, a tick of its box or its
  text erased say, word nothing again: they are made with the form in sight, and the
  notice would be heard again at each; the next wording reads them. A refusal said
  before anything was sent, the badge's note or an empty press's, is worded again the
  same way, and taken off once its words no longer hold, after a forget say; the two
  refusals of the image itself, and a post the forget stopped, say nothing of a badge
  held, its box or the poster key, and what the last says of the forget that stopped it
  stays so, so no such change makes them untrue, and they are kept for none of this. A
  change of badge that takes away the badge of a ticked box notes the form all the same,
  under any of them and under any other refusal whose words come out the same, the
  server's flood control say, so its next press with something to post is refused once
  by the note, which says why (`badgeWithdrawn`): only a notice worded again as that of
  a replaced badge takes the note off. That notice is its one refusal for the badge, so
  a note left on it while the post was on its way goes, whatever left it: a change of
  badge in another tab (`followCredentialStorage`), a confirmation answered in this one
  (`submitVerification`), another badged post's refusal in this one (`submit`),
  `/verify` loading over the form (`loadVerification`), or a redraw that puts it back
  (`restoreDraft`). Forget this browser notes no form: it takes the box out and drops a
  note it finds (`forgetForm`).
- The poster key lives in `localStorage` under `educhan:poster-key`: 16 random bytes as
  22 characters of unpadded base64url, made by `posterKey()` on the first post rather
  than the first visit. `submit` sends it in `X-Educhan-Poster-Key` on thread-create and
  reply requests and nowhere else, so it cannot become a session identifier. A badged
  post sends the credential **instead of** the key: the server takes a badged post's ID
  from the credential, and the two travelling together would be the one place a
  browser's key met its credential.
  `TestOnlyThePostingRequestCarriesThePosterKeyOrCredential` reads `app.js` and fails if
  either header is attached anywhere but that one line.
- The remembered name (`educhan:name`) is the unbadged posts' name. Ticking the badge
  empties the Name field (`badgeToggled`), and a badged post's name is never remembered:
  a tripcode on both kinds of post would publicly tie the unbadged ones to the
  institution, which the per-credential IDs exist to prevent. A Name the poster cleared
  stays cleared across re-renders and after posting (`restoreDraft` restores empty
  values; `submit` sets the field after `form.reset()`).
- "Forget this browser" on `/verify` (`forgetBrowser`), shown in every state — the
  code-entry step included (`TestEveryVerifyStateOffersToForgetTheBrowser`) — removes
  the credential, the poster key, the remembered name and every thread's mutual reveal
  (`educhan:reveal:` and the thread, which holds the token and the private key that
  opens the names: `TestForgettingTheBrowserForgetsItsReveals`), and leaves the
  age answer. It also cancels what is on its way: a code request still waiting on its turn or its
  puzzle, or a post still waiting on its puzzle, for its first send or for the second
  after a refused answer, is not sent, and one whose first send has gone is not sent
  again when its answer is refused after the forget (a post's form is released with its
  text and, while on screen, says why: `FORGOTTEN_BEFORE_SENDING`, on the error
  `notSent` makes, which `sendWithCaptcha` throws in place of the send; `/verify` is
  drawn again at an empty address step), and a code request, a confirmation or a post
  answered after it stores nothing, neither a badge nor a name, and leaves no note that
  a badge was lost (`browserForgets` for a post, and for a Verify request the new step
  the forget moves the page to, `TestForgettingTheBrowserCancelsWhatIsOnItsWay`). That
  covers what every educhan tab open in the browser has on its way, not only the tab it
  was pressed in: every other tab hears the forget, once, from storage or from a
  message, as set out below, and answers it with `forgottenElsewhere`, which runs the
  same `forgetOnThisPage` as the pressing tab (what is on its way, a redraw's draft
  included, the badge and the poster key the page holds, the code step, the note, what
  the content rules said of a post, and the Name and the badge option of every posting
  form on screen, whose note on the anti-spam check then matches: `drawBadgeOption`,
  without a word at its next press, which would say the browser held a badge) and draws
  `/verify` again if it is showing. A held form a redraw has taken off the screen, while
  a post link's lookup draws its skeleton say, is out of its reach: its draft carries
  `browserForgets` as it was (`captureDraft`), and `restoreDraft`, putting it back,
  forgets it as those on screen are forgotten (`forgetForm`) if a forget it missed has
  come since, and reads one answered while away as of the newest forget it had, so its
  Name, the one forgotten, is not restored. A forget that reached it on screen, its page
  kept while Update loads say, is not done again (`forgottenAt`, which `forgetForm`
  notes), so a Name typed after it, which a post pressed since may be going out under,
  is left as it is. A tab hears the forget from storage, as the credential emptied
  (`followCredentialStorage`): the pressing tab removes the poster key and the name,
  then empties the credential, then removes it (`forgetBrowser`, `emptyCredential`), and
  a tab's view of storage has, by the time it is told of a change, every change made
  before it (measured in Chromium; Firefox and WebKit were not), so at the emptying it
  has the forget whole. It starts no puzzle there, since a forget sends nothing, and the
  credential's removal after it, and a badge verified since, come as changes of badge
  like any other. Another tab can store the credential, the poster key or the name
  again, for a post or a confirmation it handles before it hears; each tab notes what it
  stores of those three (`storedHere`), and on hearing from storage removes each only
  while its view of storage still holds it as that tab stored it: never what it stored
  before the forget, and never a badge confirmed or a key made in another tab since,
  however late it hears (a name is compared by its text, so the same name stored since
  goes too). Storage has no removal that looks first, which leaves one case: a value
  another tab stores over what this tab wrote back, before this tab's view shows it,
  goes with the removal, which forgets more than it needs to, never less. Never compare
  at the message on `FORGET_CHANNEL`, a `BroadcastChannel`: it can reach a tab before
  its view of storage has the forget, when what the view shows as the tab's own may have
  gone from storage, a badge verified or a key made since in its place, and the removal
  takes it, as it did in Chromium for a tab kept busy meanwhile. The message is the
  hearing only for a tab that storage tells nothing, which compares nothing: one that
  cannot read storage acts on `FORGET_MESSAGE` (`storageAnswers`), and every tab on
  `FORGET_UNSTORED`, sent in its place when storage would not take the emptying. Both
  are constants that say nothing about anyone. So a tab hears each forget once, and a
  second hearing never undoes what it did after the first. The credential's removal is
  no hearing. Where storage would not take the emptying but takes the removal, a tab is
  told of it with nothing emptied first, as of any change of badge
  (`followCredentialStorage`), and one told before `FORGET_UNSTORED` reaches it, or in a
  browser without `BroadcastChannel`, takes the badge out of its forms as for any badge
  gone, which starts the puzzle a ticked form on screen with something written or
  attached then needs (seen only with `setItem` made to throw). The notice a tab on
  `/verify` says when it hears says what was done, and that what the browser held then
  is gone, not what the browser holds (`BROWSER_FORGOTTEN_ELSEWHERE`): the page drawn
  under it may show the panel of a badge stored since. In a browser without
  `BroadcastChannel`, a tab that storage tells nothing does not hear it
  (`TestForgettingTheBrowserReachesEveryTab`). It is what the FAQ's shared-computer
  advice points to: the key left behind would give the next person at the computer the
  same IDs in the same threads.
- The Verify page's steps (`verifyViewHTML`, `verifyStep`): the code step comes first
  and is decided on `verifyStep.step` alone, so a pending code's box shows whether or
  not a badge is held, since a badge is replaced only once the new one is confirmed
  (`TestVerifyCodeBoxShowsWhileACodeIsPending`). A refusal after which the server holds
  nothing pending (`NO_CODE_PENDING`, `CODE_EXPIRED`, `CODE_GUESSES_SPENT`: its own
  words, held to them by `TestClientKnowsWhenNoCodeIsPending`) goes back to the address
  step, which says why at the top of its form (`verifyStep.ended`, `CODE_ENDED_NOTES`)
  and brings that into view, just above the field the reader is then put in; a wrong
  code keeps the box. An expired code reaches a browser as `NO_CODE_PENDING`, not
  `CODE_EXPIRED`: the pending cookie lasts exactly as long as the code, so the browser
  has dropped it by then, and that note leads with expiry
  (`TestAnExpiredCodeIsSaidToHaveExpired`). The server answers the wrong code that
  spends the last attempt with `CODE_GUESSES_SPENT`, so the box a wrong code leaves up
  takes the right code until it expires. Every other refusal — a wrong code, the 18+ box
  unticked, an address the allowlist does not know, a cooldown, the anti-spam check, no
  answer — leaves the step as it is and is said in its form, under the fields and above
  the buttons (`VERIFY_REFUSED_HTML`, `refuseVerification`), which puts the reader back
  in the field it is about, a wrong code selected. A refusal is kept with its step for
  the rest of the visit (`verifyRefusal`, put away by `render()` and by sending again),
  so the step drawn again says it: one that came in while `render()` was still asking
  before it drew the step had no form to be said in, and was lost. The step drawn again
  starts with its fields empty, since nothing typed is kept with it, so it says the
  refusal without "What you wrote is still in the box", which only the form that sent
  the request, still holding what was typed, says (`sayVerifyRefusal`'s `sentIt`, the
  refusal's `redrawn`, `TestVerifyStepDrawnAgainIsNotToldWhatWasTypedIsThere`): said
  there, a request with no answer told the reader their address or code was in the empty
  field the focus was put in. Forget this browser's confirmation is said under its
  button (`confirmBrowserForgotten`). `submitVerification` says its refusals in the
  form, never in the notice, but for one: a confirmation refused once another tab has
  verified a badge, whose code step goes and whose `/verify` is drawn again as that
  badge's panel, with no form to say it in, so the notice says why
  (`codeSpentElsewhere`). The only other call that can raise one is `storeCredential`'s,
  when the browser will not store an issued badge (`TestVerifyRefusalsAreSaidInTheForm`,
  which follows its calls down); `offerHeldBadge`, run on an issued badge for a reader
  gone on to a page with a posting form, says nothing then, and a form whose ticked box
  it drew again is told at its next press. An answer belongs to the step it was sent
  from: `submitVerification` notes `verifyStep` before it sends (`sentFrom`) and drops
  an answer, storing, setting and drawing nothing, once the page has moved to another
  step. Forget this browser, pressed here or heard from another tab, is what can do that
  while a request is out, and it has to win over a badge on its way, which would
  otherwise be stored after the browser was forgotten; the form's own other buttons wait
  on the answer, and so do its fields (`holdForm`), so what the form shows meanwhile is
  what was sent. They wait in the step drawn again for a reader who leaves the page and
  comes back before the answer, too: the wait is kept in `verifyBusy`, not only on the
  buttons of the form that sent the request, and `verifyViewHTML` draws that step
  waiting, so nothing can give up a step whose badge the server is issuing (for the same
  address, retiring the one held here) or send a second code while the page goes on to
  show the first one's box. No second request goes out from a step whose first is out,
  and one from another step waits until `submitVerification` is done with the one before
  it (`verifyRequest`), then goes only if the page is still on its step: a dropped
  answer's pending-code cookie still lands, and the browser keeps whichever lands last,
  so a code box drawn after Forget this browser once refused its own right code while
  the server checked it against the address asked for before. A code request needs the
  anti-spam check while it is on, and solves its puzzle in its turn (`sendWithCaptcha`),
  so one request at a time holds across the puzzle: a second press of Send code
  meanwhile sends nothing, and a request from another step waits for it. Send code says
  "Checking…" while the puzzle is solved, in the form and in the step drawn again
  (`VERIFY_SOLVING`, the step's `solving`), and "Sending…" once the request goes. A code
  request whose form has left the screen by the time its puzzle is solved, the reader
  gone to another page or `/verify` drawn again, is not sent (`notSent`), and its answer
  is kept for the next press while it is still good and the page holds no other
  (`keepCaptcha`); the step drawn again is let go, saying nothing. That wait ends: each
  Verify request — the address, the code, and the `GET /api/verify` that `renderVerify`
  asks before an issued badge is drawn — goes with `verifyDeadline()`'s signal and is
  given up once `VERIFY_TIMEOUT_MS` has passed from when it is sent, which `api()` turns
  into the unreachable refusal; a code request's puzzle is not counted, since its
  challenge is asked for within the same time and its workers give up after
  `CAPTCHA_TIMEOUT_MS`. Send code and Verify say it on their own step and drop it on any
  other. The GET only asks whether verification is on, and `loadVerification` takes
  nothing from a request that got no answer, given up, unreachable or refused: what the
  server said last stands, so a badge just issued is drawn, focused and offered on
  posting forms all the same. Taken as "off", the GET given up after a Verify drew "not
  configured" in the badge's place and took the badge off every posting form, and the
  footer's Verify link away, for the rest of the visit. Only an answer says verification
  is off (`answered`); until there is one, the page says it couldn't reach educhan
  rather than that the server is not configured for it. The deadline is longer than
  `ReadHeaderTimeout` and `WriteTimeout` in `cmd/server/main.go` together, so nothing
  given up was still to be answered; the test reads both, so a change to them changes it
  too. The signal reaches `fetch` only through `api()`'s spread of the caller's options,
  so `api()` is held line for line up to its fetch: built field by field, it dropped the
  signal with every other check passing. Without the deadline, one request whose answer
  never came, over a connection gone silent, held every later one, the step Forget this
  browser drew included, at Sending… until a reload. Telling answers apart by step needs
  every change of step to assign a new object: nothing edits one in place, and the
  places that make one are a list the test holds
  (`TestVerifyAnswersBelongToTheStepTheyWereSentFrom`); the marks that say what is on
  its way from a step (`solving`, `confirming`, `spentElsewhere`) are not changes of
  step. An answer that arrives after the reader has left the page (`onVerifyPage`) only
  sets `verifyStep`: nothing is drawn over the page they went to, and coming back shows
  the step it left (`TestVerifyAnswersDrawOnlyOnTheVerifyPage`). `renderVerify` is how
  `render()` draws the page for a reader arriving at it, and how an issued badge, a
  forget, a badge refused on a post and a change heard from another tab draw it, each
  after one more request; it draws nothing once a newer render has begun (`overtaken`),
  and when the page has been drawn in place for another step meanwhile, it leaves that
  drawing alone only while it is still on the page. Every step is drawn through
  `drawVerifyStep`, which notes the step and the drawing, and what the page was drawn
  for (`drawnFor`), so a press of its form is judged on that page; its callers draw only
  while /verify is the page on screen (`onVerifyPage`), and it notes `drawnFor` only
  then, so Keep my badge, Verify another address and Use a different address do nothing
  on a /verify the reader has left, still on screen while the next page loads;
  `verifyStepOnScreen` asks whether that drawing is still there. Skipping regardless, a
  code box drawn while `render()` was still asking was drawn over by the loading
  skeleton or by the page just left, its answer landing late, and nothing drew it again;
  redrawing regardless, the badge's late redraw wiped Forget this browser's
  confirmation. The skeleton stands in only for the view it dims, and only for the
  latest render (`beginLoading`), and the page is titled either way
  (`TestVerifyStepIsDrawnForAReaderArriving`). What runs once each answer is in is held
  statement for statement, and so are `onVerifyPage`, `verifyViewHTML` up to its code
  step, and `loadVerification`, the one place that sets whether verification is on and
  whether the server has said (`TestVerifyCodeBoxShowsWhileACodeIsPending`,
  `TestVerifyAnswersDrawOnlyOnTheVerifyPage`, `TestVerifyRefusalsAreSaidInTheForm`): a
  gate on a held badge in any of them, or in `renderVerify`, hides a pending code's box
  with every other check passing. So does one in what runs on the box once it is drawn:
  `drawVerifyStep`, `showVerifyField`, `sayVerifyRefusal`, what `renderVerify`'s callers
  run on what it drew (in `render()`, the take-off of a refusal said before anything was
  sent, `carriedDraft`, `unsentOnScreen` and `clearNotice`, and then `focusHash`;
  `showHeldBadge` after Verify, `confirmBrowserForgotten` after Forget this browser,
  `showNotice` after a forget or a verification heard from another tab), what
  `renderVerify` and the requests it waits on run once their answers are in, since an
  answer can draw the box while it is still asking (the rest of `api()`,
  `loadVerification`'s `readBadge` and `offerHeldBadge`, and `announce`), and every
  top-level function those call, however far down (`revealClearOfHeader`,
  `refuseVerification` and the helpers the code step's template interpolates). The test
  finds that set by following the calls rather than from a list, and holds each function
  in it whole, so a function new to the path fails it until it is held too: holding the
  answer alone left `showVerifyField` and `revealClearOfHeader` checked for a few words,
  and a gate in either took the code form out of the page. Following calls down does not
  reach what runs once each call that drew the box returns, so that is held line for
  line too, up to where the browser takes over: the page's submit listener to the end of
  its Verify branch (the one listener a Verify form's submit reaches), the forget
  buttons' callbacks, and `render()` from its `finally` on, which leaves the Verify page
  with at most that take-off and `focusHash` run on it, not the posts and drafts every
  other page gets; `beginLoading`, whose `finish` that `finally` calls, and `navigate`,
  which waits on `render()`, are held whole, and every other call of either is a
  statement nothing waits on. A gate in the submit listener after `submitVerification`,
  in what `render()` ran once it had drawn the page for a badge holder coming back to
  it, or in `announce`, took the box away with every function check passing. What runs
  on the box with no call from any of that is not followed: the page's listeners (a
  click into the code box runs the click listener and `isInternalLink`, a scroll runs
  `hideQuotePreview`, and keys, changes, pointers, hovers and drags have theirs), its
  timers, and the answers to requests sent from other pages. Down their calls lie
  `render()` and every page, more than a test can hold whole, and a gate on a held badge
  in `hideQuotePreview` or `isInternalLink` took the box away with every check passing.
  So what can tell whether a badge is held — the verification state or a badge, read as
  a property (`state.verification`, a `.badge` off anything), destructured or bound
  under its own name (`{ verification: { badge } } = state`), or named in a string;
  `loadVerification`, which returns the state, `readBadge`, `storedCredential`,
  `localStorage` and the credential's key; and the markup only a held badge draws (Keep
  my badge, `#verify-badge`, a posting form's badge box and its number) — is named only
  in the places `TestOnlyKnownPlacesTellWhetherABadgeIsHeld` lists, top-level block by
  block. It counts names in the code alone, not in the copy every page shows
  (`jsCodeText`), so a gate on a held badge that names any of them fails it wherever it
  is put, a listener included; counting property reads alone, it let a destructured read
  in `hideQuotePreview` take the box away. A name made at run time — `state[k]` for a
  computed `k`, or the page's text read back for its wording — is past what counting
  names can see, and is for review to catch. `replacing` puts the badge panel away for
  "Verify another address", and both steps then offer "Keep my badge" back to it
  (`TestReplacingABadgeCanGoBackToIt`). Keep my badge reads the badge again before it
  draws, so one that ran out, or was forgotten in another tab, while the page was on
  another step does not come back as if live: the address step is drawn instead, saying
  why at its top, shown and focused in the panel's place (`showHeldBadge`). Why a badge
  went (`badgeLost`, `badgeLostHTML`) is said at the top of the code step as well as the
  address step, and put away by `drawVerifyStep`, so it is said once whichever way the
  step is drawn, and by a forget of the browser, so it never greets the next person; put
  away by `renderVerify` alone, an expiry noticed on the code step went unsaid
  (`TestAGoneBadgeIsSaidToHaveGone`). Forgetting the badge or the browser starts over at
  the address step; Forget this credential says so at the top of it
  (`CREDENTIAL_FORGOTTEN`) and focuses that, since the redraw took the focused button
  (`TestForgettingTheCredentialSaysSo`). A reload drops a pending code too, since
  nothing about it is stored: the page shows the badge held here, or the address step
  when there is none.
  Whatever a step draws in place of another, or says, is brought into view clear of the
  sticky header (`revealClearOfHeader`, which measures it) and focused without scrolling
  (`showVerifyField`, `showHeldBadge`): `focus()` and `scrollIntoView()` take an element
  under the header for one in view, and on a phone, where the header wraps to three rows,
  a badge holder who had scrolled down got the address field, the code box and then the
  new badge all drawn under it (`TestVerifyStepsAreShownClearOfTheHeader`). Being drawn
  in place, a step takes the button just pressed from under the reader and can put
  another where it was, so the page's own buttons — Keep my badge, Use a different
  address, Verify another address and both Forget buttons (`VERIFY_MOVES`), each of
  which moves the page or forgets — let a press go for `VERIFY_SETTLE_MS` after a step
  is drawn: `drawVerifyStep` notes when, and `pressedTooSoon` decides by when the reader
  pressed, for the click and for its mousedown, so the focus stays where the step put
  it. Before, the second tap of a double tap on Use a different address pressed Keep my
  badge, drawn in its place on a phone, and a double click on Verify another address
  pressed Forget this browser, which the shorter address step brought up into its place
  on a wide screen, and took the badge, the post key and the name. The 18+ attestation,
  the one box the page draws, lets a press go the same way (`VERIFY_ATTESTATION`, its
  label, which holds the box): it is ticked by the reader alone, and a double click on
  Use a different address ticked it on a wide screen, where the address step brought
  clear of the header moved its label under the pointer. A refusal said in a step's
  form moves the step too, though nothing is drawn — its sentence opens above the
  buttons, and the form is brought clear of the header, which scrolls the page — so
  `refuseVerification` starts the wait again. On a phone, the second tap of a double
  tap on Verify, a wrong code refused, pressed Keep my badge, scrolled up into Verify's
  place, and the code box went with the code still pending; on Send code with the box
  unticked, it ticked the box, scrolled down into the button's place, under the refusal
  saying why (`TestVerifyButtonsLetGoAPressAimedAtTheStepBefore`).

### Child safety

educhan is open to anyone aged 13 and over, so some of its readers are children, and
these rules hold for every user rather than for the young ones only. They sit beside the
privacy rules above and work the same way: each is something educhan does not have, and
a change that adds one breaks a promise the rules, the FAQ and the risk assessments are
written on, not just the code. Section numbers are design-recommendations.md's.

- **No private channels.** No direct messages, private replies, profiles, follows,
  friend lists, mentions that notify anyone, or display of where a poster is, not even
  as an opt-in: moving a child from a public thread into a private conversation is how
  grooming usually starts, and having nowhere private to move to is educhan's biggest
  safety asset (§3.4 item 1). The rules and the posting form say so in as many words.
  The mutual reveal, next, is the one thing two people can do out of a thread's sight,
  and it is not a channel: one short name crosses, once each way, and there is nothing
  to answer it with.
- **The mutual reveal shows a name and nothing else.** The project's owner chose this on
  24 December 2026, over showing the address a badge was issued to, knowing that the
  site is open from 13 and that the 18+ box is the ticker's own word. Every limit below
  is part of what was agreed, and lifting one is the owner's decision, not a code
  change:
  - What each sees is a name of at most 40 characters, beside the institution already on
    the other's posts. No email address, link, number, picture or message, and no field
    that could carry one: any of them is a way to go on talking somewhere nobody else
    can see, which is the rule above broken (`TestRevealTakesANameAndNothingElse`,
    `TestRevealPageAsksForANameAlone`). The content rules read the name as they read a
    post (`revealNameAllowed`, `TestRevealNamesAreReadByTheContentRules`).
  - Both hold a badge, both have posted with it in the thread in public view, and both
    tick 18 or over on every step that opens, asks or agrees; the box is never ticked
    for them and never called a check of age (`TestRevealNeedsAGoodCredential`,
    `TestRevealNeedsABadgedPostInTheThread`, `TestRevealNeedsTheBoxTicked`,
    `TestRevealAgeBoxIsNeverTickedForTheReader`).
  - Nobody can be asked who has not said, in that thread, that they may be, and one ID
    asks another once, whatever became of it (`TestRevealAsksOnlyWhoIsOpen`,
    `TestRevealTakesOneRequestBetweenTwoPeople`). Whoever said so can take it back at
    any time, with the badge or after it has run out
    (`TestRevealDoorCanBeShutWithoutItsBadge`). A no is not told apart from silence
    (`TestDecliningIsNotToldApartFromSilence`).
  - Nobody hears of a request who is not looking at the thread: no mail, no
    notification, no count in the header, no page that lists them.
  - It is off unless `EDUCHAN_REVEALS_ENABLED` is set, off on Admissions, Exams and
    Advice, where school students gather, and off on a new board until a moderator says
    otherwise (`TestRevealIsOffUnlessSwitchedOn`, `TestWhichBoardsOfferReveals`). Before
    a public site switches it on it needs a real mail sender, a way to report a name
    somebody was shown, which a report of a post is not, and a fresh look at the law on
    minors where the site is read.
- **The credential gates three things and nothing else**: the badge on a post, skipping
  the captcha, and the mutual reveal. A university's community takes anyone's posts, badge
  or none. Anything more behind it starts to make the badge an account, and accounts are what
  Australia's under-16 law and the US state laws on minors' accounts attach to (§4.5,
  §4.6). `TestCredentialIsReadOnlyOnTheBadgePath` and
  `TestCredentialHasNoEffectOffTheBadgePath` hold the code to those paths: the captcha
  is skipped only by a post that asks for the badge and gets it, never by holding a
  credential (`TestBadgedPostsSkipTheCaptcha`).
- **Bump order only.** The index and the catalog list stickies, then threads by their
  last bump, and nothing else moves a thread: no "popular", "trending" or "hot", and no
  ranking by views, likes, replies or images, because ranking by popularity is what
  Ofcom's recommender measures regulate (§4.1). The reply and image counts on a catalog
  tile are facts about the thread, as on 4chan, and stay; never add view or like counts,
  or show any count as a score of how others engaged with a post, which is one of the
  "logged-in features" Australia's under-16 law looks for (§4.5).
  `TestCatalogOrdersByBumpNotByReplies` and `TestIndexOrdersByBumpAndHonoursSage` pin the
  order.
- **The age screen is never called verification**, in copy, code, comments or docs. It
  asks a question and takes the answer on trust, which UK law says is no check of age at
  all (OSA s.230(4)), so calling it more claims a protection educhan does not have
  (§4.1). `TestAgeScreenIsNeverCalledVerification` searches the repository for the
  wording.
- **Safe for work, for everyone.** No NSFW board, no adult-content area, and no opt-in
  to one: the rules ban pornography, self-harm and eating-disorder promotion and the
  rest for every user, and that ban is what keeps the UK's highly effective age checks
  out of the plan. 4chan was fined £450,000 for adult boards without them (§3.4 item 2,
  §4.1). The badge is 18+ by attestation (build plan 2.14,
  `TestVerificationRequiresTheAdultAttestation`). That limits who can carry a badge, never
  what may be posted: the same rules hold on every board, for everyone, and a university's
  community adds four of its own.
- **Never market educhan as safe for teenagers.** No "safe space", no claim that a
  filter catches bullying or anything else, and no feature described to users before it
  is built. NGL, an anonymous app that did the first two, was banned by the FTC from
  offering itself to under-18s (§3.4 item 10). The content filter (`filter.go`) is
  described to readers as what it is — word and number patterns, and a list of sites,
  that miss plenty and sometimes stop a fine post — and never as something that keeps
  anyone safe.

- **University communities** (`communities.go`, `0022_communities.sql`). The people one is
  about can be found in person, so all of this has to stay true:
  - Only universities on the checked list, each with its country and the number of its own
    campus security, one that can be rung from abroad, with a comment saying which page it
    came from and when (`TestTheCheckedListOfUniversities`). Never a school, a sixth form, a
    hall, a department or a club.
  - All of them are off on a new site and none opens by itself. A community is the stricter
    of its own switch and the one over all of them. Both are read from the database at
    every request and never cached, so that closing one holds at once and everywhere.
    Whatever answers the public about a board goes through `publicBoard` or
    `asReadersSeeIt`. The moderators' routes do not, since what waits there still has to be
    decided.
  - The notice, the line above the button and the rules are as approved (**Front end
    conventions**), and nothing on a community could pass for the university's own: no
    crest, colour, motto, "official" or "verified".
  - The number to ring is for moderators alone, on `/api/held`, `/api/mod/…` and
    `/api/communities`, and never on a route the public can read
    (`TestModeratorsAreToldWhoToRingAboutACommunity`).
  - Each has five hidden places of its own for posts reported as being about the reader
    (`hideReported`, `TestEachCommunityHasItsOwnFiveHiddenPlaces`).
  - `X-Robots-Tag: noindex` on every address of one, unless the switch says otherwise, and
    where the switch cannot be read (`TestSearchEnginesAndCommunities`).

### Content rules and held posts

`checkContent` in `filter.go` reads every post before anything about it is stored and
gives it one of four outcomes. It is published; or it is sent back for something to be
taken out (**block**); or it is sent back once, with where to get help (**support**); or
it is stored and shown to nobody until a moderator approves it (**hold**). The README's
**Content rules** says what the rules mean to a poster, and the comment on each rule in
`filter.go` says what it is for and what it must leave alone. This section is the map
between the two, and what has to stay true.

- **What is read.** The body, the subject and the shown part of the name
  (`displayedName`: before the first `#`, so a tripcode's secret is never read or quoted
  back). All three have already lost their bidirectional controls (`collapseControl`,
  through `bidiControl`), which are never stored either: one of those would show a
  reader the text in an order the filter never read (`TestBidiControlsAreNotStored`).
  Markup is read as it will be shown (`markupReadings`, from `markupBlocks`): `[math]`
  and `[eqn]` as one blank, `[code]` tags as line breaks around text that is read, and
  `[spoiler]` tags as nothing, so a number or an app's name split by tags is read whole.
- **Two views of the text**, each mapped byte by byte back to the source, so that a
  match is quoted as it was written. The **plain** one folds compatibility forms, case,
  every script's digits, dashes and a short list of lookalike letters, and drops marks
  and invisible characters. The **loose** one also closes up spaced or dotted single
  letters, reads leetspeak as letters and a letter written three or more times as two,
  and reads `l` as `i`.
- **How a rule is written.** Most are Go regexps in a table, read over both views
  (`bothViews`, whose patterns go through `canon`, which makes the same `l` to `i`
  change in them; `TestFilterPatternsSurviveCanon`) or over the plain one alone
  (`plainOnly`, where an `@`, dots or slashes matter). Some are runs of words
  (`checkedRuns`). What a pattern cannot tell is decided by a check in Go
  (`matchCheck`), and phone and ID numbers by a scanner that reads the plain view once
  (`firstNumber`). Where each kind is decided:
  - Block, `contact`. Numbers: `firstNumber` (`classifyNumber`, `piecedNumber`,
    `halvedNumber`) and `firstSpelledNumber`. Addresses: `emailRule`,
    `providerEmailRule`, `spelledEmailRule`, `firstSpacedEmail`. Links: `linkRule` with
    `contactLink`. Call IDs: `meetingIDRule`. Handles: `handleRules` with `handleCheck`,
    and `appNameRule` with `appFrame`. Asks to talk elsewhere: `askRules` with
    `askCheck`, `numbersAskRule`, and `offBoardRule` with `offBoardCheck`.
  - Block, `id_number`: `aadhaar` (the shape and the check digit), `ssn`, either shape
    straight after its label (`idLabelled`), and `niRule` with `validNIPrefix`.
  - Support: `supportRules` and `supportRuns` with `supportCheck`, which asks for the
    poster's own voice, `crisisRuns` with `crisisCheck`, and `asksForAMethod`.
  - Hold, `threat`: `threatens`, which reads the fields as one text, each with its
    places read as ones the patterns know (`threatReadings`). It takes an act
    (`threatIntentRules`, `threatFrameRules`, `threatComingRules`, `namedTargetRules`,
    `threatSymbolRules`, `payRuns`, `explodeRuns`) within `threatWindow` of a place or a
    time (`threatPlaceOrTimeRules`); `threatUnseenRules`, which carry their own time;
    `threatWarningRules` beside a cue that it is a warning (`threatWarningCues`);
    `schoolShootingRules` beside a time to come; `placedThreats` beside a place or a
    time, `outrightThreats` with neither (`filterthreats.go`) and `attacksAtPlaces`,
    which name their own place (`filterattacks.go`); or `menace`, a threat told by
    implication. What a poster thinks of a group is never held, however it is put:
    `groupKilled` and `groupDoomed` read only that its people are to be killed or hurt,
    and "we should hang all politicians" is a view. A place the rules don't know goes in
    `gatheringPlaces` or `gatheringPairs` (`filterplaces.go`), never in `threatPlaces`,
    whose patterns have no room left (`TestFilterPlanIsBounded`): among the aimed ones,
    which are read as places only when somebody attacks them, if it is a name or has
    another meaning.
  - Hold, `self_harm`: `selfHarmRules` with `selfHarmCheck`, `selfHarmUrgeRules` and
    `urgeRuns` with `urgeCheck`, `goads`, and, once the support screen has been seen,
    `asksForAMethod` and "how do I do it" in a post in crisis (`doItRuns`).
  - Hold, `grooming`: a question that places the reader (`placesTheReader`: how old,
    which school, where), or youths looked for (`youthsSought`), beside a cue to talk
    privately or meet (`privateCueRules` with `cueCheck`, `groomingCueRuns`) or beside
    contact details; and, with no other cue, youths looked for only to talk to
    (`seeksYouthsToTalkTo`), children looked for or asked for company by an age under 18
    or as underage (`seeksChildren`), and sexual talk beside such an age or a question
    that places the reader (`sexualWithTheYoung`).
  - Hold, `link`: `unknownAddress` (`filterlinks.go`), the address of a site that is not
    on `known_sites.txt`; more on it below.
- **Which outcome wins** (`TestFilterPrecedence`): a block, then support unless the
  request says `support_seen`, then a hold (threat, self-harm, grooming, a web address),
  then publishing. The one exception is contact details in a post that also places the
  reader. It is held as grooming, because sending it back would say which half to take
  out. A question about a method shows the support screen first and is held once the
  poster goes on (`TestFilterAsksAboutAMethodBeforeHoldingIt`).
- **Web addresses are held because nothing in a post says what is at one.** It can be
  pictures of child abuse, and anyone can post here without an account. No address is
  shown as a link, so a reader has to copy it, and one that has to be put together
  ("madeupnotes [.] com") is as good as a plain one. What has to stay true:
  - **What goes on `known_sites.txt`** is at its top: three things that all have to be
    so of a site, and what never goes on it, however useful it is (anywhere a stranger
    can put a file, a picture or a page and send a link to it; short links; copies of
    other people's pages). What a site thinks is no reason either way: newspapers of
    every side are there. An entry is a whole site, a site's front page alone
    (`reddit.com/`), or a part of a listed site that is not known after all
    (`!copilot.microsoft.com`), and never one path. A listed site that opens such a part
    needs the third kind, and one that closes comes off, since anybody can buy its name.
    `TestFilterKnowsNoPlaceForAnyonesFiles` names what has to wait,
    `TestKnownSitesAreTidy` finds an entry that lets in more than it says, and every
    address on our own pages has to be known (`TestFilterKnowsTheAddressesOnOurPages`).
  - **An ending that is a word needs a sign beside it** (`signed`). Posts miss a space
    ("i failed.so what"), name files and hold code, so a rule that sees one address more
    is tried on ordinary posts first: the harder half is in
    `TestFilterDoesNotTakeAMissedSpaceForAnAddress` and
    `TestFilterReadsAddressesInCodeAndMaths`. An address with its scheme or its "www."
    on needs none, only an ending that exists.
  - **The endings are those of `golang.org/x/net/publicsuffix`**, as old as that module
    is, so a new ending is known only once the module is updated. The same list says
    where anybody can open a site under somebody else's name (`github.io`), and
    `TestKnownSitesAreTidy` lets no such name on the list.
  - **One pass, a label at a time.** A label, an ending or a line read again for every
    host in it makes a post of nothing but dots slow, and `TestFilterCostIsBounded` sees
    only part of that, so `TestFilterReadsAddressesQuickly` times it.
  - **Nobody opens an address to find out**, neither the server nor a moderator: looking
    at some of what may be there is a crime in many countries. What `mod.js` says about
    these posts opens with that.
- **One more reason to hold a post** needs its place in `holdReasons` and in
  `HeldPosts`' order, a migration for `posts_held_reason_known`, a kind in `KINDS` with
  what to do about it, a line in the README's table, and the rules and the FAQ, whose
  words are the owner's.
- **Words a post passes on are someone else's.** Every family asks the same reading,
  `reported`: a quotation, a quoted reply, "he said"
  (`TestFilterReadsReportedSpeechAsSomeoneElses`). So a student who reports a threat, a
  grooming attempt or being told to kill themselves is not held for it, while a poster
  who puts their own threat in quotation marks is. "Tell me how", with nobody but the
  readers named before it, is the poster asking (`asksToBeTold`). The cost is that a
  threat put in someone else's mouth is published. Contact details are blocked whoever
  they are said to belong to.
- **What it costs has to grow in step with the post**, because it runs in the server on
  every one. `filtersearch.go` splits each pattern once into branches, finds every place
  a branch could start in one walk of a trie, and runs a copy of Go's regexp machine
  from those places alone. The plans are built once per process (4 to 6 seconds of one
  core), in the background from `Routes` (`prepareSearches`), and a post that comes
  first waits for them; the README has the timings. `planningMemory` keeps what planning
  throws away from filling a 512 MiB instance as it starts, and is lifted after.
  `postReaders` lets no more posts be read at once than there are processors, or a
  crowd of posts waiting for the plans would fill it instead
  (`TestPostsWaitTheirTurnToBeRead`).
  `TestFilterCostIsBounded` counts steps rather than time (`workPerByte`, `workPerChar`,
  and ten times the steps at most for eight times the text), so it does not depend on
  the machine. A new rule that trips it is rewritten, not given a bigger bound, and the
  body that was slow goes in the test's table. A check in Go is charged a flat price
  there, however far it reads, so `TestFilterReadsItsSlowestPostsQuickly` times the
  posts that take longest to check. A large regexp inside a check is made with
  `newWindowSearch`. `TestFilterSearchesMatchTheirRegexps` and `FuzzFilterSearches`
  hold every search to what Go's regexp finds, groups included, and
  `TestFilterSearchesAreAllPlanned` holds that every one has a plan.
  `TestFilterPlanIsBounded` holds the plans to 800,000 instructions, which they nearly
  reach (`-v` prints how many they take), so a new pattern usually has to make room, by
  starting at its rarest word and reading the rest in Go.
- **Say its limits as they are**, in the code, the docs and the copy. It is easy to get
  round: a number in words other than digit by digit, contact details inside `[math]`, a
  username with no app named beside it, an address whose dot is neither a dot nor "dot"
  ("hotpics (at) top"), any language the tables are not written in. And it stops fine
  posts: gaming talk, a question about a dose and a link to a good site that is not on
  the list are held, ten digits after "cell" are blocked whatever they count
  ("cell 2954820174"). That is why a block quotes what it matched, and why a hold waits
  for a person. The tables are in English, with some Nigerian Pidgin and some Hinglish;
  Devanagari and other languages are not read. Student-ID formats are not built (the
  comment at the end of `filter.go` says why). A new rule comes with true and false
  positives in `filter_test.go`, and the false positives are the harder half.
- **The corpus**, `testdata/filter_corpus/*.jsonl`, is 4,942 made-up posts of four kinds
  (`academic`, `life`, `contact`, `risk`), each with the outcome it should get
  (`expect`) and why (`why`). Label a post by what the filter should do, never by what
  it does. One it gets wrong stays in, with `known_miss` and a `note`.
  `TestFilterCorpus` fails on a wrong outcome, on a known miss that now comes out right,
  on an unknown field and on a repeated id. The rules have been fitted to every post in
  it, so the rates `-v` prints measure nothing else.
- **Every detail in the corpus is invented, and can be seen to be**
  (`TestFilterCorpusDetailsAreMadeUp`, which reads the tests, the README, this file and
  the filter's comments too). An address, a username or a profile says "madeup" or is at
  a domain RFC 2606 reserves. A North American number is in an area code never assigned
  (N9X, such as 294), an Aadhaar number blocked by its label alone fails its check
  digit, a roll or student number ends in zeroes, and a Steam friend code is past what
  32 bits hold. No test can check the last rule: a number meant to be blocked is never
  given with a name, a school or a handle.
- **API contract** (`refuseContent`, `heldResponse`; `readContent` reads the name typed
  into a mutual reveal, which waits its turn among the posts). `support_seen` is a JSON boolean,
  or a multipart field read through `isTruthy`. A post is read the same with a badge as
  without one (`TestBadgedPostsAreFilteredAlike`). The rules come after every check of
  the request, the captcha answer and the cooldowns included, and before the answer is
  spent and the cooldowns start (the whole order is under **Per-thread image cap** in
  Attachments). So a client in a cooldown gets its `429` before its post is read, and a
  post the rules send back starts no cooldown, keeps its captcha answer and stores no
  file (`TestRefusedPostsCostNoCooldownAndStoreNoFile`,
  `TestContentRulesAndTheCaptcha`). It is counted by `refusalBudget` instead, because
  the rules are the most expensive thing a post does before it is stored: after
  `EDUCHAN_REFUSAL_LIMIT` of them (60 by default) in a minute, on any board, that
  client's posts are answered `429` unread until the minute is up
  (`TestRefusalsAreBudgetedPerClient`, `TestTheRefusalBudgetKeepsTheAnswer`). A held
  post spends its answer and starts its cooldowns as a published one does
  (`TestHeldPostsTakeTheCooldown`). The answers:
  - A block is `422` with `error`, `"outcome":"block"`, `rule` (`contact` or
    `id_number`), `field` (`body`, `subject` or `name`), `match`, the words it found,
    cut to 80 characters with an "…" (`quoteSource`), and `occurrence`, how many copies
    of those words come before the one it means (`matchOccurrence`).
  - Support is `422` with `error` and `"outcome":"support"`.
  - A hold is `202` with `"held":true`, `board`, and `thread_no` for a reply. It never
    says which rule, and gives no post number, because no number leads anywhere until
    the post is approved.
- **Nothing the filter read is logged**: not the text, the match or the rule
  (`TestTheFilterLogsNothingItRead`). A post it stops leaves `requestLogger`'s ordinary
  line and nothing more, and an approval leaves the moderation line every such action
  does. The README says the same, so the two change together.
- **Held posts** (`0009_held_posts.sql`). `posts.held_at` and `held_reason` are set and
  cleared together (`posts_held_together`), and `threads.held_at` mirrors the opening
  post's. **A held post is in no public view, and changes nothing a reader can see but
  the number it leaves out** (`TestHeldPostsAppearInNoPublicView`, with a positive
  control). Every public query filters it: the index's count, list, opening posts and
  last replies, the catalog, the archive, `Thread`, `ThreadByID`, `PostThreadNo`,
  `ReplyRefusal`, `CreateReply`, and both directions of `attachQuotes`. A new one has to
  as well. A held reply leaves `reply_count`, `image_count`, `last_post_at` and
  `bumped_at` alone, and the image cap counts published posts, so an approval can take a
  thread past it. A held thread is `404` to everything but a moderator's decision,
  pushes nothing off its board, does not count against `thread_limit`, and is neither
  archived nor swept while it waits. `threads_board_public_order_idx`, on live threads
  that are not held, replaces `threads_board_live_order_idx`. A rollback across `0009`
  is unsafe for the same reason as one across `0005`: older code ignores `held_at`, so
  every held post and thread is public and takes replies. `deploy/README.md`'s rollback
  warning says so too, as does the README's **Held posts**. The same goes for `0011`:
  older code shows the expired threads again. Code from before `0020` shows nothing that
  a report hid or a moderator removed, since those posts are held as well, but its
  `/mod` lists them with the ones that wait, and what is rejected there it deletes for
  good. Code from before `0024` lists a post held for a web address, and answers `409` to
  whoever approves or rejects it.
- **The sweeper leaves a held reply to a moderator.** Deleting its archived thread would
  decide it before anyone had read it, and keeping that thread public past the others
  archived with it would tell a reader that a held post was there. So `SweepArchived`
  skips such a thread, and `ExpireHeld` sets `threads.expired_at`
  (`0011_expired_threads.sql`) on it at the sweep that would have deleted it. Every
  public read filters that column too, an approval does not bring the thread back, and a
  later sweep deletes it once its held replies are decided
  (`TestHeldReplyKeepsItsThreadFromTheSweep`,
  `TestARaisedArchivePeriodKeepsADecidedExpiredThread`). A report that waits keeps a
  thread the same way (`TestAThreadPastItsDaysWaitsForItsReports`), and so does whatever
  else in it has to stay (`mustStay`): a removed post and one under a legal hold, below.
- **Held images.** A held post's file is stored like any other, so `serveMedia` asks
  `MediaPublic` (one lookup on `0010`'s indexes) before it serves a file. That is true
  only for a file an attachment row names, whose post is published and whose thread is
  neither held nor expired. Any other file is `404` with `no-store`, except to a request
  with the moderation key (`isModerator`), which gets it with `no-store` and never
  `immutable` (`TestHeldImagesAreServedOnlyToModerators`,
  `TestFilesWhoseRowsAreGoneAreNotServed`).
- **The queue**, behind `authorizeMod`. `GET /api/held` answers
  `{"posts","total","by_reason","removed"}`: threats first, web addresses last and
  otherwise the oldest first, so that a backlog of other holds cannot bury a threat, nor
  one of addresses anything else, at most `heldQueueLimit` (500) of them, with `total`
  counting every one and `by_reason` how many each reason holds; `?reason=` lists one
  reason alone, so that a backlog of threats cannot bury the rest
  (`TestHeldQueuePutsThreatsFirstAndCountsEverything`), and `?reason=removed` the
  removed posts, which the queue itself only counts
  (`TestTheQueueListsRemovedPostsOnlyWhenAsked`).
  `POST /api/boards/{slug}/threads/{no}/posts/{post}/approve` publishes one.
  `ApprovePost` takes the board's row before the thread's, as posting does
  (`TestApprovalRacingTheArchivingThreadDoesNotDeadlock`), and recounts the thread
  (`recountThread`). An approved reply does not bump its thread, since approval can come
  hours late; an approved opening post puts its thread at the top and prunes the board
  in the same transaction, as `CreateThread` does. A post that is not held is
  `409 post is not held` (`errNotHeld`). With the key, a held post is rejected by
  removing it, below.
- **Reports** (`reports.go`, `0020_reports.sql`). Any reader can report a post they can
  see for one of ten reasons, the most serious first (`reportCategories`). The
  migration, the dialog, the moderators' page and the README have the same list
  (`TestAReportsReasonsAreTheSameEverywhere`). The README's **Reports** says how it
  works; what has to stay true:
  - **Nothing about who reported is stored or logged, and nobody can type anything in.**
    What a reader wrote could say who they are, or name whoever they report. `reports`
    has one row for each post and reason, with a count and when it began to wait, and
    the page never shows when. `report waiting` in the log says whether the reason is
    one of `urgentReports` and nothing else
    (`TestTheLogSaysThatAReportWaitsAndNothingMore`). An alert of
    `deploy/first-deploy.sh` goes by that line, so its message and its `urgent` field
    change only together with the script (`held_alert_test.go`).
  - **A report hides nothing, however many come**: whoever could hide a post by
    reporting it could empty a board. The one exception is the first report that a post
    is about its reader, or pretends to be them (`about_me`). It holds the post
    (`held_reason` `reported`), with its thread if it opened one, until a moderator
    decides, because rules for that kind of post give a site hours. Five at most are
    hidden that way at a time (`hiddenByReports`), a pinned thread's opening post never
    is, and only the first such report of a post can do it, so one that was left up or
    put back is not hidden that way again
    (`TestTheFirstReportThatAPostIsAboutItsReaderHidesIt`,
    `TestReportsHideFivePostsAtMost`, `TestReportsAtOnceHideFivePostsAtMost`). Whoever
    runs the site chose this, so ask them before a report hides more or less.
  - `handleReport` refuses a reason or a post it does not know first, which costs
    nothing (`TestOnlyAPostReadersCanSeeCanBeReported`), and then goes the way a code
    request does: the captcha, which a badge does not skip here
    (`TestReportsNeedTheCaptcha`), `waitedOut`, the spend, `allowAction`. Its cooldown
    is its own, so that whoever has just answered a post can report it
    (`TestReportsHaveACooldownOfTheirOwn`, `TestABurstOfReportsFromOneAddressSendsOne`).
  - One decision settles every report of a post. After it was left up a reason counts
    from zero and lists the post again at the third report (`reportsToReopen`), and one
    never given before does at once
    (`TestAPostLeftUpNeedsThreeMoreReportsOfTheSameReason`).
- **Removed posts** (`removed.go`). **No moderator deletes a post.** Rejecting one,
  taking one down and the key's `…/remove` all do the same: they set `posts.removed_at`
  and leave the post held, so everything that keeps held posts from readers keeps these
  from them too, and it waits on no list (`TestARejectedPostIsKeptAndCanBePutBack`,
  `TestATakenDownPostIsInNoPublicViewUntilItIsPutBack`). `held_reason` still says what
  the filter held it for, or `taken_down` if readers had seen it. What has to stay true:
  - Any moderator can put a removed post back for 14 days (`undoFor`), and the key for
    as long as it is kept, which is 180 days (`removedKeptFor`), as India's rules ask of
    what a site removes. Whoever runs the site chose the 180. The FAQ and `/mod` say
    both numbers, and the README too (`TestTheFAQSaysWhatAReportDoes`,
    `TestTheModeratorsPageSaysHowLongEverythingIsKept`).
  - Then `SweepRemoved` deletes it with its files, an opening post with its thread
    (`TestTheSweepDeletesWhatWasRemovedOnceItsTimeIsOver`). A thread whose days are over
    and which only a removed reply keeps loses everything else at once (`TrimExpired`,
    `TestAThreadPastItsDaysKeepsOnlyWhatWasRemoved`): the people who wrote the rest were
    told that it goes with the archive.
  - Only the key deletes at once, with the two `DELETE` routes, for what should not be
    kept at all, such as somebody's telephone number.
- **Legal holds** (`legal_hold.go`). The key marks a post that the police or a court may
  still need, in `legal_holds`. Until the mark is lifted nothing deletes the post, sweep
  or key (`TestNoSweepDeletesWhatIsUnderALegalHold`,
  `TestADeletionFindsALegalHoldJustPlaced`), and nobody decides about it while no reader
  can see it: it is on no list of the moderators', and one who tries gets a `404`
  (`TestAPostUnderALegalHoldStaysAsItIs`). The table's reference to the post has no
  `ON DELETE` on purpose, so code that forgets to look fails instead of deleting. **It
  copies nothing, and nothing in the code, the docs or the pages may tell anybody to
  copy a post or to take a picture of one**: for some of what can be posted, that is an
  offence of its own.
- **The volunteer moderators** (`moderators.go`, `0019_moderators.sql`) decide held and
  reported posts on a page of their own, `/mod`, each signed in as themselves, and never
  get the key. The README's **The moderators' page** says how it works; what has to stay
  true:
  - **A sign-in opens `/api/mod/…` and nothing else, and the key opens none of that**
    (`TestTheKeyAndTheSignInOpenOnlyTheirOwnRoutes`, which reads the routes out of
    `app.go`). A new right for moderators is a new route there, behind
    `signedInModerator`; never let one through `authorizeMod`.
  - **A moderator decides only what waits, and what was removed in the last 14 days.**
    Every decision, the key's too, goes through `Store.decide`, which locks the board,
    then the thread and the post, finds out what the post is by then, and records what
    it did in the same transaction. So a decision made from an old screen never undoes a
    newer one (`TestARejectionFindsWhatAnApprovalJustDid`,
    `TestADecisionFindsWhatAnotherJustDecided`). A report takes the same locks in the
    same order, before it touches `reports`; keep it, or two of them can deadlock.
  - **The cookie goes to `/api/mod` alone**, so nothing a moderator posts or reads can
    be tied to them (`TestAModeratorsCookieStaysOffEverythingElse`). Never widen its
    path, and never read it anywhere else. Every request under it also needs the
    `X-Educhan-Mod` header (`fromModPage`), which another site cannot send.
  - **No secret is stored or logged, and no word of a post is recorded.** The database
    has only the SHA-256 of a link's or a cookie's secret. `mod_actions` has who decided
    what about which post and when, for the key's decisions too, and its deletions of
    what waited or was removed (`recordDeletions`, `TestEveryDecisionIsRecordedOnce`,
    `TestEveryReportSettledIsRecordedOnce`), and neither it nor the log says what the
    post said, or what it was held or reported for. The log does not say who, either
    (`TestModerationKeepsNoWordsAndNoSecrets`).
  - **The page writes no markup.** It puts a stranger's words in front of somebody who
    can publish them, so `mod.js` sets `textContent` and has none of `app.js`'s HTML
    strings (`TestTheModeratorsPageWritesNoMarkup`).
  - **What the page says to do about each reason (`KINDS` in `mod.js`) is part of the
    safety of the site.** A held post that could be a real threat, or come from somebody
    after a child, is left where it is, where no reader can see it. One that readers can
    see comes down first. Either way the moderator tells whoever sent them their link,
    and gives them the one at the top of the post (`TestTheModeratorsPageFitsTogether`):
    `deploy/moderators.sh` takes it as it is, even when readers can no longer see the
    post.
  - **It cannot show a picture yet**, only say that there is one, and offers no way to
    put up a post whose picture readers cannot see either. Build that before uploads are
    switched on.
- **Not built**: bans, and a place of their own in storage for held images. The app
  tells no moderator that a post is held or reported, threats included, so somebody has
  to read the page. `deploy/first-deploy.sh` can have Google Cloud send an email when a
  post is held and another when a report is urgent (`ALERT_EMAILS`, `deploy/README.md`
  section 2.11), one of each in five minutes at most. The first goes by the request's line
  in the log, a `POST` answered `202`, so a new handler that answers `202` needs a place
  in its filter (`held_alert_test.go`).

```bash
EDUCHAN_MOD_KEY=dev-mod-key EDUCHAN_POST_COOLDOWN=0 make run
```

```bash
reply() { curl -s -X POST localhost:8080/api/boards/meta/threads/$TNO/posts \
  -H 'Content-Type: application/json' -d "$1"; }
reply '{"body":"add me on snap"}'            # 422 block
reply '{"body":"kms"}'                       # 422 support
reply '{"body":"kms","support_seen":true}'   # 201
reply '{"body":"how old are you? dm me"}'    # 202 held
curl -s localhost:8080/api/held -H 'X-Mod-Key: dev-mod-key'   # the queue; PNO is a post's "no"
curl -s -X POST localhost:8080/api/boards/meta/threads/$TNO/posts/$PNO/approve \
  -H 'X-Mod-Key: dev-mod-key'                # publish it
curl -s -X DELETE localhost:8080/api/boards/meta/threads/$TNO/posts/$PNO \
  -H 'X-Mod-Key: dev-mod-key'                # or reject it
curl -s -X POST localhost:8080/api/moderators -H 'X-Mod-Key: dev-mod-key' \
  -H 'Content-Type: application/json' -d '{"name":"Asha"}'   # or do both at this link
```

### Attachments

- One image per post. JPEG, PNG, WebP, and GIF are accepted, decided by magic bytes rather
  than by the filename or the client-supplied content type. `media.Inspect` checks the
  format and the header's dimensions without decoding, and `Process` runs it first, so
  the early refusal in `parseSubmission` and the full one in `media.Save` cannot
  disagree about a file's header.
- Uploads are off unless `EDUCHAN_UPLOADS_ENABLED` is set (`Config.UploadsEnabled`).
  `GET /api/site` (`handleSite`) reports the switch and the size limit behind the 413
  as `"uploads"` and `"max_upload_bytes"` (beside `"captcha"`), so the client can draw
  the form to match. It is configuration: it reads nothing from the request, sets no
  cookie, and answers every caller the same (`TestSiteReportsTheUploadSettings`, and it
  is on `TestCredentialHasNoEffectOffTheBadgePath`'s list). Keep it that way; anything
  about the caller belongs nowhere near it.
- With uploads off, `parseSubmission` holds a multipart body to `maxRequestBytes` (the
  JSON cap, well above the longest legal post) instead of `MaxUploadBytes` plus
  overhead, and answers an overflow with the switched-off `403`
  (`uploadsSwitchedOff`, a string clients match on) rather than `413`: a body that size
  is carrying a file, and the poster should hear the reason that will not change. A
  smaller file is refused after the form is parsed, and only a part with bytes in it
  counts, because an untouched file input still sends an empty one. Both refusals come
  before flood control and store nothing
  (`TestUploadsSwitchedOffRefusesALargeFileUnread`, which also counts the bytes read).
- Files are keyed `originals/{board}/{YYYY}/{MM}/{random}.{ext}` and
  `thumbs/{board}/{YYYY}/{MM}/…`, served from `/media/original/…` and `/media/thumb/…`
  with immutable caching, but for a held post's file, which only a moderator is served
  and nobody may cache (see Content rules and held posts). The `local` backend puts them
  under `$EDUCHAN_UPLOAD_DIR`; the `gcs` backend puts them in `$EDUCHAN_GCS_BUCKET`
  under an optional `$EDUCHAN_GCS_PREFIX`. The key layout is identical either way.
- Spoilers are a flag on the attachment row (`attachments.spoiler`), accepted as
  `spoiler` in JSON and in multipart (through `isTruthy`), and returned on every
  attachment as `spoiler`, `false` included. The server still makes and serves a normal
  thumbnail; covering it is the client's job. A JSON post can carry the flag but never
  an image, so there it has nothing to apply to.
- **Per-thread image cap.** `boards.image_limit` caps the posts with an image in one
  thread, the opening post included; thread creation is not capped (there is no
  conversation yet to cap). `CreateReply` enforces it for a reply bringing an image by
  counting the thread's published posts with attachments inside the transaction that
  took the board row for its post number (`nextPostNo`). Every reply to the board waits
  on that row, so concurrent replies cannot both take the last slot
  (`TestImageLimitHoldsUnderConcurrentReplies`); the thread row lock it also takes keeps
  out a moderator's lock, delete or recount, which do not touch the board row. It
  refuses with `errImageLimit` (`403 image limit reached`). `threads.image_count` is the
  denormalised copy the listings read for `images`/`at_image_limit`: set on thread
  creation, set from that count on every published image reply (a held one changes
  nothing), and recounted from the published posts when a post is deleted or a held one
  approved (`recountThread`). Nothing enforces the cap against the counter. The order in
  `createPost` is: parse the body, resolve the badge, then `ReplyRefusal` — a lock-free
  read that makes `CreateReply`'s checks in its order (missing, archived, locked, and
  for an image the cap, counted from the posts like the real check) — then the captcha
  check (`checkCaptcha`), then flood control's check (`notCoolingDown`), then the
  content rules (`refuseContent`), then the captcha spend (`spendCaptcha`), then flood
  control again as the cooldowns start (`allow`), then the upload is stored, then
  `CreateReply`. So the common refusal costs no cooldown and stores nothing, and the
  client's "send the text on its own" goes through at once
  (`TestRefusedRepliesCostNoCooldown`). The pre-check decides nothing: replies racing
  for the last slot both pass it, and the check inside `CreateReply`'s transaction is
  the one that holds (`TestCreateReplyRefusesOnItsOwn` calls it with no handler in
  front). A reply refused there has already been charged its cooldowns and stored its
  upload, which `discardUpload` removes. Never move the enforcement into the pre-check
  or drop it from the transaction.
- Thumbnails are capped at 250px on the longest side, preserve aspect ratio, and are never
  upscaled. JPEG sources keep JPEG thumbnails; PNG, GIF, and WebP get PNG thumbnails so
  transparency survives.
- `internal/media.Store` is the only route to blob storage, and `newMediaStore` in
  `app.go` is the only place one is constructed. Both backends are held to
  `testStoreContract` in `conformance_test.go`, and `internal/app/media_backend_test.go`
  runs the whole attachment story end to end over each. A new backend is a new `Store`
  plus a case in that switch — never a change to a handler or to SQL.
- `GCSStore` streams through the process rather than redirecting, so the bucket is never
  public and the URLs, headers, and range handling are the backends' shared behaviour
  rather than each one's own. Its `Get` returns a reader that seeks by deferring the range
  read until the first `Read`, which is what makes `http.ServeContent` cost one download
  of exactly the range served. Signed URLs are a later optimisation and are noted as such
  in `deploy/README.md`; nothing in the schema or the routes would have to change for
  them.
- Cloud Storage credentials are Application Default Credentials only — the attached
  service account on Cloud Run, `GOOGLE_APPLICATION_CREDENTIALS` locally. There is no
  setting that accepts a key file, and none belongs in the repository or the image. The
  tests need no credentials at all: `mediatest.StartGCS` runs an emulator in process and
  points the client at it through `STORAGE_EMULATOR_HOST`, so nothing skips for want of
  cloud access — which matters, because CI fails the build if any test skips.

### Notes

- Migrations live in `internal/app/migrations/` and are applied on startup inside a
  Postgres advisory lock, recorded in `schema_migrations`. Add a new numbered file rather
  than editing an applied one; `0001_init.sql` is deliberately written with
  `IF NOT EXISTS` so it is a no-op on databases created before migrations existed.
  There are no down migrations, so a rollback runs old code on a newer schema: `migrate`
  logs an error naming the versions it does not know, and `App.schemaAhead` makes the
  sweeper refuse to run. A rollback across `0005` is unsafe whatever the code says —
  phase-0 code shows archived threads as live and its prune deletes them, leaving
  their files behind (`deploy/README.md`). So is one across `0009` or `0011`: older code
  knows neither `held_at` nor `expired_at`, so it shows held posts and threads to
  everyone, and expired threads again. Under the same lock, after the migrations,
  `renameReservedBoards` moves any board whose slug has since been reserved to
  `<slug>-board` (`TestBoardsUnderNewlyReservedSlugsAreRenamed`), so reserving a new
  word needs no migration of its own. The lock is the session's, so a connection that
  cannot give it back is closed (`TestAnUnlockThatFailsClosesItsConnection`) rather than
  handed back to the pool, where it would keep every other instance waiting in `migrate`.
  A new column on `posts` also means adding it to `TestPostsTableColumnsArePinned`
  (`verify_api_test.go`) in the same change: everything on that table is stored about
  every poster, so each column is there because somebody decided it should be.
- **Threads are archived, not pruned.** A new thread that takes a board past its
  `thread_limit` sets `archived_at` on the least recently bumped non-sticky live threads
  (`pruneThreads`). Every live view — the index count and list, the catalog, and the
  prune subquery itself — filters `archived_at IS NULL`, which is what keeps archived
  threads from counting against the limit or being archived a second time
  (`TestArchivedThreadsDoNotCountAgainstTheLimit`). Every one of them also filters
  `held_at IS NULL` (see Content rules and held posts), and the partial index
  `threads_board_public_order_idx` covers exactly that set, the live threads that are
  not held. `Thread()` still serves an archived thread, with `archived_at` set, and
  `CreateReply` refuses it with `errThreadArchived` (`403 thread is archived`), checked
  before the lock flag so the poster is told the reason that will not change.
  `/api/boards/{slug}/archive` lists at most `archiveLimit` (3000) of them, newest
  archived first, with only the start of each opening post read from the database. A new
  query over threads has to decide which set it means.
- **The sweeper** (`educhan -sweep`, `sweep.go`) deletes archived threads once their
  board's `archive_days` have passed. Before them it drops the sealed names of mutual
  reveals past their day (`WipeExpiredReveals`), whether or not the reveal is still
  switched on (`TestSweepWipesRevealsPastTheirDay`), and deletes the posts that were
  removed 180 days ago (`SweepRemoved`). After them it empties the threads that only a
  removed reply keeps (`TrimExpired`; **Removed posts** under Content rules and held
  posts has both). It is a one-shot mode rather than a timer because Cloud Run only
  gives a service CPU during requests; in production it is a Cloud Run Job on a Cloud
  Scheduler trigger, which `deploy/README.md` section 2.9 sets up. `SweepArchived` in
  `store.go`, like `SweepRemoved`, takes batches of `sweepBatchSize` (100) with
  `FOR UPDATE SKIP LOCKED` against a cutoff fixed when the sweep starts, so a sweep
  always terminates. Each batch queues the storage keys of its files in
  `media_deletions` (`0007`) in the same transaction as it deletes the rows; afterwards
  `removeQueuedMedia` takes the queue one key per transaction (`NextMediaDeletion`,
  `SKIP LOCKED`), removes the file and forgets the key. A batch that fails is rolled
  back, and the sweep deletes nothing more and removes no files after it
  (`TestASweepThatCannotDeleteWhatWasRemovedStops`): every key queued so far, by batches
  before it or by an earlier sweep, waits for the next sweep. A file the store refuses
  to delete keeps its key and is retried by the next sweep
  (`TestSweepRetriesFilesItCouldNotRemove`). A file the store does not hold keeps its
  key too and fails the sweep, because every queued key is a file the server stored: a
  sweeper whose media settings differ from the server's would otherwise delete nothing
  and report success (`TestSweepAgainstAnotherMediaStoreFails`). That is why the sweep
  checks with `Get` before `Delete` rather than going through `removeBlobs`, whose
  `Delete` treats a missing key as done, as a moderator's deletion should. A cancelled
  sweep stops between files, never between a file and its key, and a stop while it looks
  up the next key ends the lookup there, with nothing in hand
  (`TestSweepStoppedLookingForAFileStopsThere`). Then — after the media pass, whatever
  it found, but not after a batch that failed or a database error or a cancellation in
  the media pass (`TestSweepPrunesSpentCaptchasWhenDeletingThreadsFails` and
  `TestSweepPrunesSpentCaptchasWhenTheMediaQueueFails` check that it is skipped) — it
  calls `RewriteCredentials` (see **Verified Anonymity** below) on the sweep's own
  context, so that a stop has PostgreSQL cancel the statement it is in. Last, whatever
  happened to the threads, the files and the rewrite, `PruneSpentCaptchas` deletes the
  spent captcha answers past their day (`captcha_spent`, `0013`), the ones no later
  spend pruned: after a batch that failed, as a broken queue fails the batch of an image
  thread that is due (`TestSweepPrunesSpentCaptchasWhenDeletingThreadsFails`), a removal
  the store refused (`TestSweepRetriesFilesItCouldNotRemove`), a file it did not hold
  (`TestSweepAgainstAnotherMediaStoreFails`), a queue it could not read once the threads
  were done (`TestSweepPrunesSpentCaptchasWhenTheMediaQueueFails`) or a rewrite or
  vacuum that failed (`TestSweepErrorNamesEveryStepThatFailed`) too, and a failure there
  never keeps deleted threads' images up
  (`TestSweepRemovesFilesWhenTheCaptchaCleanupFails`). `captcha_spent` is neither
  rewritten nor vacuumed: its rows' columns hold a hash and a UTC calendar day, nothing
  that points at a request or a credential, though the transaction id a row was written
  with lies beside its post's, report's or code request's while the row lives, and in
  the table's file after it is deleted until its space there is written over (README's
  privacy section and "Captcha"). A stop is no exception: the prune runs on
  `context.WithoutCancel`, as the file in hand does, within `spentPruneTimeout` (five
  seconds, inside the ten Cloud Run allows between SIGTERM and SIGKILL:
  `TestSweepsPruneIsGivenFiveSeconds`, and `TestSweepsPruneGivesUpAtItsBound` through
  `Config.spentPruneWithin`), counted from the stop on a sweep stopped before it,
  however long the sweep had run by then (`TestStoppedSweepsPruneCountsFromTheStop`,
  `TestSweepStoppedLateStillPrunesSpentCaptchas`), so a sweep cancelled before its
  batches (`TestSweepStopsWhenCancelled`), among its files
  (`TestSweepStoppedAmongItsFilesStillPrunesSpentCaptchas`) or during its rewrite
  (`TestSweepStoppedDuringTheRewriteStillPrunesSpentCaptchas`) prunes all the same, and
  its error is the stop, PostgreSQL's report of the statement it cancelled included if
  it cancelled one, with any file it found missing or could not remove before it
  (`TestSweepStoppedAmongItsFilesStillSaysWhatItCouldNotRemove`), and the prune's own
  failure if the prune could not finish (its database not answering, say, or the stop's
  wait for the file in hand or the rewrite's cancel leaving it no time), beside it, but
  no prune failed on the stopped context. It logs one record of counts and nothing that
  names a board or thread or says anything of a credential, failures included, and the
  error it returns has the key taken out (`TestSweepLogsOnlyCounts`).
  `credentials_rewritten` is the number of rows the rewrite copied: on a night its
  transaction commits, every row in the credentials table, expired ones no confirmation
  has pruned yet included, even if a later step then fails; on a night it does not — the
  sweep stopped before it, or the rewrite failed, as when its lock times out — 0,
  whatever the table holds (`TestSweepFailsWhenTheVerificationTablesAreHeld`). Night
  after night it is a history of the table's size, which the database does not keep, but
  for that: a 0 on a night that exits non-zero can be a rewrite that did not run, and
  the error says which step failed. Nothing finer belongs beside it. `spent_captchas` is
  the number of spent answers the prune deleted. It returns an error — a non-zero exit —
  on a stop before its rewrite is over, a database failure, a file it could not remove
  or did not find, a rewrite or vacuum of the verification tables that did not finish, a
  vacuum of `pg_statistic` that did not finish (which a role that owns the tables but
  not the database gets every night), a prune that did not finish, or a database a newer
  release migrated (`TestSchemaFromANewerReleaseStopsTheSweeper`). When more than one of
  those fails, the error carries each, so that a failing vacuum of `pg_statistic` does
  not hide files missing from the media store
  (`TestSweepErrorNamesEveryStepThatFailed`). A stop that comes once the rewrite is
  over, while the spent answers go, or once a failure, a batch's or the files' own, has
  left the rest to the next sweep, finds nothing left to stop and adds no error of its
  own: the sweep ends as one that was not stopped would, failing only if its pass failed
  (`TestSweepStoppedWhileItPrunesEndsAsIfNotStopped`). `runSweep` in `cmd/server` writes
  the sweep's error before it closes the App, and waits on the close for
  `sweepCloseTimeout` (two seconds) at most, since pgx gives a connection that has
  stopped answering fifteen: so with the database not answering, a sweep stopped once
  under way writes its error about five seconds after the stop at most, once the prune
  gives up (`TestStoppedSweepExitsWhenTheDatabaseStopsAnswering`, a whole process behind
  a proxy that stops forwarding), or a little over six if a rewrite or vacuum it finds
  in hand has to give up first, which can leave the prune no time (the stop waits
  `cancelGrace`, three seconds, for PostgreSQL to answer its cancel request and as long
  again for pgx's own: `TestStoppedRewriteExitsWhenTheDatabaseStopsAnswering`), and
  exits within the close's two after that, inside Cloud Run's ten, as long as no file
  deletion is in hand when the media store or the database stops answering, since the
  file in hand waits on both. In sweep mode `run` takes the signal context before `New`,
  so a stop while the sweep is still starting up ends `New` with the stop as its error,
  which is written, and the process exits 1 with nothing deleted, the spent answers
  included: while it connects, waits for or runs migrations, or checks a Cloud Storage
  bucket, which `NewGCSStore` does on the context it is given
  (`TestSweepStoppedWhileStartingUpWritesItsError`, connecting to a proxy that answers
  nothing, waiting on the migrations' lock, and checking a bucket that never answers),
  and while `migrate` waits for the two answers it waits for whatever the stop, both
  within `migrateAnswerTimeout` (two seconds) of the stop: a migration's COMMIT once
  sent, so a stop as it commits leaves the migration applied and recorded and the next
  not begun, rather than reported as failed, and the migrations' lock given back, which
  also has two seconds at most from when it is sent
  (`TestAnUnansweredUnlockIsGivenUpWithoutAStop`: an unlock never answered, with no
  stop, is given up two seconds after it is sent, and the sweep goes on and exits 0). A
  commit no stop has come to is not cut short, its two seconds starting at the stop or
  at startup's bound (`TestASlowCommitIsWaitedOnWithoutAStop`). `New` looks at its
  context after `migrate` (`TestSweepStoppedAsMigrateFinishesEndsThere`: an unlock the
  database never answers, one it answers slowly with a spent answer past its day left in
  place, a commit it answers slowly, one it never answers, and one answered 1.8 seconds
  after the stop with the unlock after it never answered, which ends two seconds after
  the stop rather than two after it was sent); after the domain file, whose read the
  stop does not cut short and which can wait, on a slow mount say
  (`TestSweepStoppedWhileStartingUpWritesItsError`, a domain file that is a FIFO written
  to only after the stop); and after the media store, for one that answers just as the
  stop comes, which no test reaches: making the local upload directory does not wait,
  and a bucket check the stop lands in ends with it. What the stop does not cut short
  there is the Cloud Storage client's credentials: the client is built on a context that
  outlives the one `NewGCSStore` is given, so that credentials that refresh on it still
  can once that one is done, and finding them, and fetching the token the bucket check
  goes out with, are the auth library's to bound. No test reaches those, since the
  emulator the tests use takes no credentials. The error is written at once, or once
  that answer, the domain file's read or those credentials come, unless the database
  stops answering while the sweep is connected to it, when `New` first gives up the
  connection, which pgx allows fifteen seconds, seventeen after a commit or an unlock
  left unanswered. Every error `run` ends on is written once, as `msg=fatal`
  (`TestSweepModeFailsWithoutADatabase`, `TestServingFailsWhenTheAddressIsTaken` and the
  stopped sweeps above), and a flag or a setting it cannot read is then the only line
  written: the flag set writes nothing of its own, and the usage only for `-h`
  (`TestRunRefusesWhatItDoesNotUnderstand` and `TestRunWritesTheUsageWhenAsked`, which
  run the whole process and read all it writes). It builds its App with `New` like the
  server, and runs without the salt, the moderation key, the verification secret and the
  captcha secret on purpose, so `New` warns about none of them: those warnings are
  `WarnServingSettings`, which only `serve` in `cmd/server` calls
  (`TestSweepModeLogsNoServerWarnings`, `TestServingWarningsAreTheServersAlone`). A new
  warning about a server-only setting goes there, not in `New`. `SweepArchived` skips an
  archived thread with a post in it that has to stay (`mustStay`), however long ago it
  was archived, so a held threat cannot vanish before a moderator reads it. Straight
  after `PruneSpentCaptchas`, on the same context and in what is left of the same five
  seconds, `PruneModeration` deletes the moderators' ended links and sign-ins, their
  decisions once those are 180 days old (`decisionsKeptFor`), and a moderator removed
  that long ago (`TestTheSweepForgetsOldModeration`), but keeps a decision about a post
  under a legal hold (`TestTheRecordKeepsWhatWasDecidedAboutAPostUnderALegalHold`). Its
  failure joins the prune's in the error.
- **Poster IDs** are `posterID(salt, source, thread id)`, and `posterSourceFor` in
  `identity.go` picks the source: on a badged post the credential's random id, otherwise
  the browser's poster key, otherwise the client address. The poster key is 16 random
  bytes the client keeps in `localStorage` under `educhan:poster-key` and sends,
  base64url-encoded, in `X-Educhan-Poster-Key` on thread and reply requests only;
  `posterKey` reads it in the two posting handlers and nowhere else. `posterSource` is a
  tagged type (`key:`, `ip:`, `cred:`) made only through its three constructors, so the
  sources can never produce the same HMAC input and an untagged string cannot reach
  `posterID` by accident. What keeps it honest:
  - The poster key is never stored and never logged. `TestPosterKeyIsNeverStoredOrLogged`
    drives every posting path with one, then searches every column of every table and
    the captured log for it, with positive controls. Do not put it in a log line, a
    column, a cooldown key, or anything else that outlives the request: kept anywhere, it
    is one identifier across all of a browser's threads.
  - Flood control stays on `clientIP`. The key is client-chosen, so a limit keyed on it
    is one any client can step around; for the same reason a poster ID is a courtesy for
    following a thread, not proof of anything.
  - A post with no poster key takes its ID from the client address, which for an IPv6
    client is its /64 (see the flood-control bullet), so everyone in one /64 who posts in
    a thread without a key shares one ID there, as everyone behind one IPv4 NAT address
    does.
  - A badged post's ID comes from the raw credential id as presented, never from
    `credential_id_hash` or any other stored value: an ID derived from stored data could
    be recomputed by anyone holding the database and the salt, for every credential in
    every thread, tying badged posts across threads back to a verification row. It never
    uses the poster key either, or a badged post and an unbadged reply from one browser
    would share an ID and tie the reply to the institution. `postBadge` returns the id in
    `badgeGrant.CredentialID`; `TestCredentialIDOnlyFeedsThePosterID` pins that only
    `postBadge` and `posterSourceFor` touch it, and that besides `posterSourceFor` only
    `revealPosterID` makes a source from a credential, for the ID its holder's badged
    posts have in the thread of a mutual reveal, and
    `TestBadgedPosterIDCannotBeRecomputedFromTheDatabase` tries every plausible
    derivation from the verification tables, with the true one as its positive control.
  - Header absent means the address fallback; present but not exactly 22 base64url
    characters (empty, padded, sent twice) is `400 invalid poster key`, checked before the
    body is parsed, so it costs no cooldown and stores no upload.
  - Changing the derivation changes every live thread's IDs mid-conversation. There was
    no production data when the poster key arrived, so that change was free; later ones
    will not be.
- **Tripcodes are salted, always.** `name#secret` and `name##secret` give the same
  tripcode, `"!!"` plus `HMAC(EDUCHAN_POSTER_ID_SALT, "trip:"+secret)` (`tripcode` in
  `identity.go`), which is the derivation `##` always had, so existing secure tripcodes
  did not change. The unkeyed single-`!` kind was retired because a plain hash of a
  hand-picked secret can be cracked offline from the tripcode alone; do not bring it
  back as a convenience. `TestParseIdentityTripcodesAreAllSalted` pins the derivation.
- Post numbers are allocated per board from `boards.next_post_no`; a thread's number is
  the number of its opening post. Thread primary keys stay internal apart from the
  `/api/threads/{id}` compatibility routes. Allocating a number takes the board's row
  until the transaction ends, so **posting takes the board's row before any thread's**:
  `CreateThread` allocates and then archives the threads it pushes off, and
  `CreateReply` allocates before it locks the thread it replies to. Locking the other
  way round deadlocks a reply against the new thread archiving it
  (`TestReplyRacingTheArchivingThreadIsRefusedNotDeadlocked`). A reply's quotes are
  recorded with `FOR KEY SHARE` on their targets, in id order, so a quote of a post
  whose thread is being swept or deleted waits for the deletion and is then dropped,
  rather than failing the foreign key and the reply with it
  (`TestReplyQuotingAPostBeingDeletedStillPosts`).
- Config via env vars, listed in `.env.example` and the README table: `DATABASE_URL`,
  `EDUCHAN_ADDR`, `EDUCHAN_POSTER_ID_SALT`, `EDUCHAN_TRUST_PROXY`,
  `EDUCHAN_THREAD_COOLDOWN`, `EDUCHAN_POST_COOLDOWN`, `EDUCHAN_UPLOAD_COOLDOWN`,
  `EDUCHAN_REPORT_COOLDOWN`, `EDUCHAN_REFUSAL_LIMIT`, `EDUCHAN_REQUEST_LIMIT`,
  `EDUCHAN_LOG_FORMAT`, `EDUCHAN_MEDIA_BACKEND`, `EDUCHAN_UPLOAD_DIR`,
  `EDUCHAN_GCS_BUCKET`, `EDUCHAN_GCS_PREFIX`, `EDUCHAN_MAX_UPLOAD_BYTES`,
  `EDUCHAN_MOD_KEY`, `EDUCHAN_VERIFY_SECRET`, `EDUCHAN_VERIFY_CODE_TTL`,
  `EDUCHAN_VERIFY_CREDENTIAL_TTL`, `EDUCHAN_VERIFY_COOLDOWN`, `EDUCHAN_VERIFY_DOMAINS`,
  `EDUCHAN_UPLOADS_ENABLED`, `EDUCHAN_MAIL_DEV`, `EDUCHAN_DB_MAX_CONNS`,
  `EDUCHAN_CAPTCHA_SECRET`, `EDUCHAN_CAPTCHA_WORK`. `listenAddr` in `config.go` also
  reads `PORT` — the bare port number Cloud Run injects — when `EDUCHAN_ADDR` is unset,
  so a container listens where the platform expects. An explicit `EDUCHAN_ADDR` still
  wins, which is why the deploy config leaves it unset.
- Flood control lives in `ratelimit.go` and is applied in `handlers.go` in two halves:
  `notCoolingDown` checks the cooldowns `postCooldowns` lists and starts nothing, and
  `allow` checks them again and starts them all once the content rules have let the post
  through and its captcha answer is spent, so a post those rules send back, or one
  refused because its answer was used, starts none. Thread and reply cooldowns are keyed
  per board and client, the upload and report cooldowns per client, server-wide. A
  submission clears every cooldown that applies to it or none is started, so a post
  refused by one limit is not charged for the other; `allowAll` is what enforces that.
  It checks every cooldown and starts them all while holding one lock that every
  admission takes (`admission`), so of simultaneous requests for one key at most one is
  admitted, and a request is refused only by a cooldown an admitted action started. It
  can be none, when an admitted request took first another cooldown that each of them
  needs: two image threads to one board are both refused by the upload cooldown an image
  reply elsewhere started (`TestAllowAllRefusesOnlyForACooldownAnAdmittedRequestHolds`,
  `TestAllowAllAdmitsOneOfARace`). Nothing is refunded once an action is admitted, so
  every refusal knowable up front comes before `allow`, such as a malformed poster key,
  the body, a badge the poster cannot have, uploads switched off, a file its header
  shows to be unusable (`media.Inspect` in `parseSubmission`, which reads the format and
  the size without decoding), a reply the thread would refuse (`ReplyRefusal`), a
  captcha answer that is missing, wrong, expired or already spent (`checkCaptcha`), and
  a post the content rules send back (`refuseContent`), which is counted by
  `refusalBudget` instead (see **API contract** under Content rules and held posts).
  Decoding the pixels is not up front, because it is the cost the upload cooldown
  limits, so an image whose pixels fail to decode is refused by `storeUpload` after
  `allow` (`TestImagesRefusedByTheirHeaderStartNoCooldown` pins both sides). Nor is a
  change to the thread after `ReplyRefusal` read it, archived, locked or deleted
  meanwhile, or its last image slot taken by a racing reply, which `CreateReply` refuses
  after `allow` too. State is per process and in memory, the refusal budget, the
  captcha's challenge count (`captchaMeter`) and the mutual reveal's count of each
  credential's steps (`actionMeter`) included — a shared backend means replacing
  `cooldownLimiter`, `refusalBudget` and `requestLimiter`, which nothing else depends
  on, and the meters.
  The client is whatever `clientIP` returns, and that is what "client address" means
  everywhere in the code and the docs: an IPv4 address as it is, or an IPv6 address cut
  by `addressKey` in `middleware.go` to the first address of its /64 (`2001:db8:1:2::`),
  which is all an in-memory key holds for an IPv6 client. Every limit that takes
  `clientIP` is keyed on it (today the request limit, the posting, upload and report
  cooldowns, the refusal budget, the captcha's challenge meter and the per-client half
  of the code-request cooldown, whose other half is keyed on the email's hash), and so
  is the poster ID of a post with no poster key. A subscriber is normally handed at
  least a /64 and can use any address in it, so keyed on the whole address one client
  could take a fresh key with every request. Everyone in one /64 shares those keys, as
  everyone behind one IPv4 NAT address does (`TestClientIP`, and through the handlers
  `ipv6_grouping_test.go` and, for the challenge meter,
  `TestCaptchaChallengesPerAddress`). The forwarded entry and the peer both go through
  `addressKey`; a path into `clientIP` that skipped it would give an IPv6 client a fresh
  key per request again. A holder of a shorter prefix, a /56 or a /48, still has many
  /64s, and so many keys: a known limit, stated in the README, that the code does not
  close.
  The keys carry client addresses, so the limiters are also a privacy surface: `New`
  builds a `cooldownSweep` over all five limiters, the refusal budget, the request
  limit, the captcha's challenge meter (`captchaMeter`) and the mutual reveal's step
  meter, which holds no address (anything with `sweepExpired` is `expiring`), and starts
  its timer, which drops every expired entry each `cooldownSweepInterval` (one minute),
  and `Close` stops it. The meter counts in one-minute windows of the clock and the
  budget in a minute that starts at an address's first refusal; each forgets the
  address's count when that minute ends, so each is a one-minute cooldown for this bound
  (`TestCaptchaMeterForgetsAddresses`, `TestRefusalBudget`). The request limit's
  cooldown is the time an address takes to make up for what it asked, two minutes at
  most (`requestMemory`, `TestWhatAnAddressOwesHasABound`).
  **While the process has CPU, an address is held in memory no longer than the longest
  cooldown that applies to it plus one minute**, counted from its last action that
  started one (for the request limit, the end of its last request), busy server or
  quiet. A host that gives CPU only during requests, which is Cloud Run's default
  (request-based billing), holds the timer back on an idle instance, so
  `beforeEachRequest` (in `Routes`) runs an overdue sweep before a request is handled;
  until a request arrives or the instance stops, an idle instance still holds what it
  last saw, and on Cloud Run the one-minute bound needs CPU always allocated
  (`--no-cpu-throttling`). The README's Flood control section states the bound with that
  condition, and anything the client says about addresses rests on it, which is why the
  FAQ promises no time limit. A longer interval, a new limiter left out of the sweep, a
  limiter keyed on something that outlives its cooldown, or the request-path sweep
  dropped from `Routes` breaks it (`TestSweepExpiredKeepsOnlyLiveCooldowns`,
  `TestSweepCooldownsRunsUntilStopped`,
  `TestCooldownSweepRunsBeforeARequestOnceItIsOverdue`, and
  `TestFloodControlForgetsAddressesOnAQuietServer` and
  `TestFloodControlForgetsAddressesBeforeTheNextRequest`, which shorten the period
  through `Config.cooldownSweepEvery`). The record-time sweep past
  `cooldownSweepThreshold` only bounds a burst between two ticks, and runs again only
  once the map has doubled since the last sweep (`sweepAt`): a map of live cooldowns,
  which no sweep can shrink, swept on every record would cost every admission a pass
  over it while holding `admission` (`TestCooldownLimiterSweepsOnceEachTimeItDoubles`).
- The request limit (`requestlimit.go`, `EDUCHAN_REQUEST_LIMIT`) bounds all that one
  client address asks for, reading included, so that a flood from one address takes
  neither the instance from everybody else nor much of what is paid for the data sent.
  Each instance counts for itself, so behind four of them one address can make up to
  4,800 requests a minute. `limitRequests` stands in `Routes` before the request log and
  every handler, so a refused request costs no query and leaves no line, and after
  `beforeEachRequest`, or a flood that has every request refused would hold the overdue
  sweep back (`TestARequestPastTheLimitGetsNoFurther`,
  `TestRefusalsReachTheLogDuringTheFlood`). Each sweep logs one `requests refused`
  warning with how many there were since the last, and no address; keep those words,
  which whoever runs the server looks for in the log.
  An address owes for what it asked and makes up for it evenly. A request to the API
  costs a share of the minute, one for anything else a tenth of that (`fileRequests`),
  and an answer past `requestBytes` a share for each, charged once it has been sent,
  because data sent out costs money: without that, one address asking for `app.js`
  uncompressed could draw some 6,000 GiB a day from one instance, and with it 211 at
  most. Nothing and nobody is exempt, not `/healthz` and not the moderators.
  `TestAClassOf200CanOpenTheSiteAtOnce` opens the site 200 times at one moment from one
  address, with the files that `index.html` and `app.js` name. When a new or larger file
  makes it fail, make the page cost less or raise `defaultRequestLimit`; a campus behind
  one address is refused otherwise.
  The `429` has no `retry_after`, which the page would word as a post sent too soon
  after another (`errorMessage`), so its sentence reaches the reader as it is, and
  `captchaBusy` words the one that answers `/api/captcha`. `byteCounter` counts what an
  answer sends and has `Unwrap`, so `http.ResponseController` still finds the connection
  (`TestTheRequestLimitLeavesTheConnectionToTheHandler`). At most `requestAddresses` are
  held; past that each new address takes another's place.
- `EDUCHAN_TRUST_PROXY` is a count, not a boolean (`true` still means 1), and what it
  counts is the entries the proxies in front append to `X-Forwarded-For`, not the
  proxies: Google's load balancer is one and appends two. `clientIP` in `middleware.go`
  reads the Nth entry **from the right**, because everything to the left of what the
  proxies append is client-supplied; fewer entries than the count or a non-IP entry
  falls back to the peer address. Setting it higher than what they append hands clients
  control of their own rate-limit bucket, their captcha challenge count, and their
  poster ID when they send no poster key.
- Moderation is one shared key, but for the volunteers who decide held and reported
  posts (**Content rules and held posts**): `authorizeMod` in `moderation.go` is the
  single gate to all the rest. Deleting a post or thread removes the attachment blobs
  after the transaction commits; a failure there is logged and leaves an orphaned file
  rather than a broken post, and `serveMedia` answers that file `404` to all but a
  moderator, because no row names it. A post under a legal hold is not deleted (`409`,
  `errLegalHold`), and `…/remove` deletes nothing: it takes a post out of sight, to be
  put back or swept (**Removed posts**, there). `removeBlobs` ignores the caller's
  cancellation, because the rows are already gone and nothing would come back for the
  files later. Approving a held post goes through the same gate (`handleApprovePost`),
  and logs where it was, never what. Sticky and lock apply to live threads only:
  `SetThreadFlag` refuses an archived one with `errThreadArchived`
  (`403 thread is archived`), because nothing brings a thread back from the archive and
  a sticky that answered success would not keep it out of the sweep
  (`TestArchivedThreadsCannotBeStickiedOrLocked`).
- **The privacy policy and the contact page** are `/privacy` and `/contact`
  (`web/privacy.html`, `web/contact.html`): documents of their own, with no script, so
  that anyone can read them with JavaScript off and before the age screen is answered.
  `staticPages` in `web.go` serves them and `STATIC_PATHS` in `app.js` leaves links to
  them to the browser. **The policy says what the code does, so the two change in the
  same commit.** A new database table, `educhan:` storage key or cookie needs a row or a
  mention there, and `legal_pages_test.go` fails without it. No test sees the rest: a new
  line in the log, a column that says more about a poster, something kept for longer, or
  another company that handles data. Those need the policy changed just the same. The
  times on the contact page are the ones India's IT Rules set (rule 3), so don't lengthen
  one.
- **Routes.** The UI reads any first path segment it does not recognise as a board's
  slug, so `reservedBoardSlugs` in `boards.go` holds every first segment that means
  something else — the server's own routes, `lib` (the vendored libraries), the UI's
  pages, and `u` — and has to agree
  with `RESERVED_PATHS` in `app.js`, which `parseRoute` reads; a new top-level page means
  adding its name to both. `TestReservedBoardSlugs` covers the list, and
  `TestUIReservesTheSameTopLevelWordsAsTheServer` that the two agree. A university's community is
  stored as `u-<name>` and shown at `/u/<name>/`: the UI does the mapping, and the server needs no
  alias because `webHandler` serves the shell for every path that is not an asset, an
  API route, media or `/mod` (`TestPageLoadsServeTheShell`). The API only ever takes the
  stored slug. A post link — `/<board>/post/<no>`, which is where `>>>/slug/123` in post
  text points — names no thread, so the UI asks `GET /api/boards/{slug}/posts/{no}`
  (`handleResolvePost`) for the thread number before opening it at `#p<no>`. It answers
  for archived threads too, since they still load, and says nothing about the post but
  where it is.
- **The board set** is seeded by `0006_board_set.sql`: thirteen subject boards (`/math/`
  to `/lang/`) and seven student-life ones (`/adm/` to `/meta/`). It renamed the three
  boards `0001` seeded in place — `placements` to `career`, `research` to `grad`,
  `general` to `meta` — so their rows and threads carried over, and it skips any rename
  or insert whose slug is already taken, so it cannot clobber a board a moderator
  opened. `boards.sort_order` is the listing order: `Boards()` lists the seeded set in
  that order and then everything opened over the API (`NULL`), oldest first.
  `/adm/` is admissions and entrance exams at every level, school-leaving included;
  `/meta/` is about educhan itself.
- Board management (`boards.go`) reuses that gate. `0002` gives `boards` its bump and
  thread limits and `next_post_no`; `0005` adds `image_limit`, `archive_days`, and
  `rules`; `0023` adds `reminder`, the tip `reminderHTML` draws above the button of the
  form that starts a thread, and writes the opening rules and reminders of the seeded
  boards that had no rules. A reminder is never enforced, so it stays out of `rules`. The
  API defaults in `boards.go` mirror the column defaults, and
  `TestCreateBoardDefaults` holds the two together. Slugs are validated and normalised
  before they reach SQL, a duplicate comes back as `errConflict` from the unique index
  (`409`), and the slug itself is not updatable because it is the board's address.
  No numeric setting has an "unlimited" value: `boardLimit` refuses zero for the bump
  and thread limits and reads it literally for `image_limit` (no images in replies) and
  `archive_days` (gone at the next sweep).
- **Verified Anonymity is a privacy guarantee before it is a feature, and the README
  states it in full.** Three rules make it true, and a change that breaks any of them
  breaks the promise rather than just the code: the address is never written to the
  database (only `HMAC(EDUCHAN_VERIFY_SECRET, normalised address)` is, as a uniqueness
  key); the credential carries only a label, an expiry, and a random id; and nothing
  stored links a credential to a post (within the limits the README states). Practical
  consequences when editing `verify.go`, `store.go`, `0004_verification.sql`,
  `0015_verification_statistics.sql`, or `0016_vacuum_probe.sql`:
  - Never add a column to `verification_pending` or `verification_credentials` that could
    be joined to a post, and never add `created_at` or a "last used" — an issuance or use
    timestamp correlates with the posts around it. `CredentialLabel` is a read and has to
    stay one. Credential expiry is stored counted from the end of the day the
    credential was issued in, not from the moment, for the same reason;
    `TestVerificationTablesCannotBeJoinedToPosts` pins both tables' exact columns. That
    day runs from 05:00 to 05:00 UTC (`credentialDayEnd`), ending after the nightly
    sweep and its retry rather than at midnight, because the sweep's transaction id
    splits the day it runs in: with a midnight day, it and the expiry dated every
    credential issued between midnight and the sweep to those three hours.
    `TestCredentialDaysEndAfterTheSweep` reads the schedule and the Job's retries and
    timeout from `deploy/README.md` and `deploy/first-deploy.sh`, and wants the day to
    end half an hour or more after the latest the sweep and its retry can run, and two
    hours at most after the scheduled time: a sweep scheduled at 03:00 UTC or later
    whose retry cannot run past 04:30 (03:00 to 04:00, with one retry of a
    fifteen-minute task). So a change to the schedule, the retries or the timeout that
    leaves that window means moving `credentialDayStart` with it, not only a move past
    05:00: a sweep at 04:40 has its retry running until 05:10, across the day's end,
    and the day of one at 02:30 ends two and a half hours after it. Moving where the day
    ends is itself a leak, once: the credentials issued between the last old boundary
    and the deploy share an expiry with no other credential, and so do those issued
    between the deploy and the first new boundary, which dates each set to those hours
    for as long as it is kept (the README's "What that protects, exactly" says this of
    every move, the one from midnight to 05:00 among them). So a new
    `credentialDayStart` goes out soon after the later of the old start and the new,
    once the log shows nobody has verified since the old start, which leaves the first
    set empty, while a later deploy shortens the second; a start moved earlier can
    instead go out at any time between the new start and the old one, quiet or not, once
    that night's sweep on the old schedule, and its retry if it fails, has finished, and
    with the new revision serving all traffic before the old start, since each set then
    spans at least a day less the move. Changing `EDUCHAN_VERIFY_CREDENTIAL_TTL` is the
    same leak on the day it is deployed: the stored expiry is `credentialDayEnd(issued)`
    plus the lifetime, so that day's credentials before the deploy get one expiry and
    those after it another, which the sweep's one id does not merge, and each set is
    dated to its side of the deploy until another day's credentials share its expiry:
    for a lifetime cut by whole days, those issued that many days earlier (the later
    set, at once) or later (the earlier set); for one lengthened, or changed by part of
    a day, never. The README says to deploy such a change soon after 05:00 UTC, before
    anyone has verified that day.
  - **PostgreSQL dates rows the schema does not, so the sweeper rewrites the
    credentials every night.** Every row carries `xmin`, the id of the transaction that
    wrote it, and posts carry `created_at`, so a credential's `xmin` among the posts'
    dates its issuance to the minutes between two of them; freezing keeps `xmin`, and
    `ctid` follows issuance order. `RewriteCredentials` (`store.go`), the sweep's step
    before the spent captcha answers' prune, works on a connection of its own, with
    `lock_timeout` at five seconds, `client_min_messages` at `warning` (so that neither
    `DATABASE_URL` nor a role's or the database's default can hide the `55P03` below),
    a handler that collects notices, and pgx's `CancelRequestContextWatcherHandler`. A
    cancelled sweep (SIGTERM, Ctrl-C) must have asked PostgreSQL to stop the statement
    in flight by the time it returns and the process exits: PostgreSQL does not notice
    a closed socket until the statement ends, so a `VACUUM FULL` nobody cancelled runs
    on, holding its table, and commits. Two things see to it, and either alone does
    while PostgreSQL answers promptly. The handler sends the cancel request at once
    and has the statement wait up to `cancelGrace` (three seconds) for PostgreSQL's
    answer, so the statement has stopped, with PostgreSQL's `57014`, before the
    rewrite returns. pgx's default, the fallback when no answer comes in time, gives
    up on the socket and sends the cancel request from a goroutine, and
    `closeSweepConnection` waits up to `cancelGrace` for that goroutine
    (`sweepConnection`). `TestCancelledSweepStopsItsStatementOnTheServer` fails only
    without both, and its check that the error is PostgreSQL's fails without the
    handler; `TestCancelledSweepWaitsForPgxsOwnCancelRequest`, where the handler's
    cancel request never arrives, fails without the wait.
    First it deletes the codes that expired unconfirmed, which a request prunes too, but
    nothing says when one will come: an abandoned code's row keeps the time it was asked
    for, to the microsecond, under the address's email hash, which for an address that
    already holds a credential (a second browser's request, say) is the credential's,
    and says it was issued before then (`TestSweepDeletesCodesThatExpiredUnconfirmed`).
    The delete must come no later than the rewrite, since the vacuum below is checked
    against the rewrite's transaction id, which says nothing of rows a later transaction
    deleted; no test holds that order. And it is a statement of its own, before the
    rewrite's transaction rather than in it: a confirmation locks its code's pending row
    before it writes to the credentials table, so a delete waiting for that row while
    holding the table would deadlock with it
    (`TestSweepDeletesExpiredCodesWithoutHoldingTheCredentialsTable`). A code still in
    flight stays, and still confirms. Then it locks
    `verification_credentials` `IN EXCLUSIVE MODE` in a read-committed transaction
    (`CredentialLabel` reads on; everything else on the table waits, and holds the
    lock up: writers and row lockers, `VACUUM`, `ANALYZE`, index builds, schema
    changes, another sweep), deletes every row and inserts the returned copy back
    `ORDER BY random()` in one statement, and notes the transaction's id.
    `lock_timeout` bounds the wait, not the hold: confirmations queue for the
    rewrite's statement too, which grows with the table (about three seconds for
    220,000 credentials on a development machine). `restampScans` then reads each
    verification table whole and through each of its indexes, which it finds in the
    catalog, so every last-scan time `pg_stat_user_tables` and `pg_stat_user_indexes`
    show for them is the sweep's rather than the last confirmation's; and it reads them
    again after the vacuum, once `statsHandOver` (65 seconds) has passed since the
    rewrite committed, a wait that a cancel ends at once
    (`TestCancelledSweepStopsWaitingForTheStatistics`). A connection hands its counts
    to the statistics when one of its transactions ends, at most once a second, within
    ten seconds once it sits idle, and up to a minute later if it finds an entry
    locked, with the end of its latest transaction by then, or the moment of the
    hand-over, as their time. So the counts of a confirmation just after another
    request on the same server connection could reach the statistics after the first
    read, with the time of the next request that connection served, and date the last
    issuance before the sweep to within ten seconds
    (`TestSweepLeavesNoScanTimeFromBeforeIt`, which fails without the second read: it
    holds the server's next request on a lock until the statistics have the first
    read, since a connection hands nothing over while a statement of its runs, and
    fails if the confirmation's counts were in by then; it sweeps from an `App` of its
    own, as the Job does, and waits the 65 seconds out). The app package's harness sets
    the wait to zero for every other test there; `cmd/server`'s `-sweep` tests build
    their `App` with `New`, as the Job does, and wait the full 65 seconds per sweep
    that gets that far, five sweeps in all (`TestSweepModeSweepsAndExits`' two,
    `TestSweepModeLogsNoServerWarnings`, `TestASlowCommitIsWaitedOnWithoutAStop` and
    `TestAnUnansweredUnlockIsGivenUpWithoutAStop`); a test there that needs only the
    schema migrates it with `migrateSchema`, which stops after `New`, rather than with a
    sweep. Then `VACUUM (FULL, SKIP_LOCKED, SKIP_DATABASE_STATS)` on each table,
    outside the transaction, writes both tables to new files without the dead versions
    — or the deleted pending rows, with their email hash and an expiry to the
    microsecond — and drops the old files, which are not wiped (the README's
    "Transaction ids, and the nightly rewrite" ends on what that leaves).
    `SKIP_LOCKED` passes over a table another session holds, with a
    `55P03` warning, rather than queueing every badged post behind the vacuum's wait
    (`TestBadgedPostsDoNotQueueBehindTheSweepsVacuum` watches `pg_locks` for that wait,
    which at `vacuumLockTimeout` a try is too short to time). It covers only the table
    it names: once `VACUUM FULL` has the table it waits, holding the table, for what
    else it needs — before the copy, its TOAST table's lock, which a `VACUUM` of the
    TOAST table by name holds; after copying the whole table, its row in `pg_class`,
    which an open `GRANT` or `REVOKE` on the table has updated, and each index's lock,
    which an open `COMMENT ON INDEX` holds. (Autovacuum takes `pg_statistic`'s TOAST
    table on its own, below, but not these: a TOAST table takes its table's
    `autovacuum_enabled = false`, so autovacuum comes to them only near transaction id
    wraparound, which the nightly `VACUUM FULL` keeps from coming due.) A run that
    waited after the copy would hold every request on the table up for the whole copy
    and then give the table up, and do the same on every try. So `vacuumFull` looks
    first (`vacuumWaitsQuery`: `pg_locks` on the TOAST table and the indexes, and the
    lock an open transaction holds on its own id, the `xmax` of a `pg_class` row it
    updated) for a session holding any of these that does not hold the table itself,
    which `SKIP_LOCKED` passes over anyway, and while it finds one runs nothing and
    tries again later (`TestSweepRunsNoVacuumWhileItWouldWait` counts the runs in
    `pg_stat_progress_cluster`, on a table big enough to take a while to copy). What
    the look cannot see coming, a `GRANT` begun during a run, `lock_timeout` bounds:
    `vacuumVerificationTables` first sets it to `vacuumLockTimeout` (100 ms), and a run
    that times out, with `55P03` as an error, has given the table up and is tried
    again like a skipped one, by which time the look sees the holder
    (`TestVacuumLetsGoOfATableWhileAnotherLockItNeedsIsHeld`: one run, then none until
    the `GRANT` ends; a test's role cannot hold a TOAST table, so no test holds one).
    A `GRANT` that commits while the run waits for it, as an autocommit one does within
    milliseconds, ends the run sooner, with `XX000` and "tuple concurrently updated"
    (it cannot update the row the `GRANT` changed), and `vacuumFull` counts that as
    given up too, by code and message, since every internal error shares the code
    (`TestVacuumTriesAgainWhenTheGrantItWaitsForCommits`); any other error fails the
    sweep at once.
    That bound covers the whole statement, and a `VACUUM` ends, after its run has
    committed, by updating the database's row in `pg_database`, which waits for any
    transaction that has updated that row (an `ALTER DATABASE`, a `GRANT` on the
    database) and holds no table; timed out there, a run that had done its job looked
    given up, and the sweep ran it again or failed. So the runs leave that step out
    (`SKIP_DATABASE_STATS`; autovacuum takes it on its own), and `vacuumFull` counts a
    run that times out as given up only while the table is still in its old file
    (`TestVacuumDoesNotWaitForTheDatabasesRow`, which counts its sweep's runs on
    `pg_statistic` as the sweep saw them, through `Store.vacuumed`: every schema in the
    database shares the catalog, and another process's sweep moves its file too, as
    `cmd/server`'s tests, run alongside, do). None of these does anything about the
    run: once `VACUUM FULL` has a table and its locks it holds it against reads as well
    as writes until it has written it out (between about half a second and two and a
    half seconds at 220,000 credentials on development machines), every badged post and
    confirmation waits for it, and three waiting on one instance hold its whole pool. So
    each table is taken once a night, and never for a run that cannot do its job, unless
    a session begins to hold what the run needs during it, which costs that one run.
    `VACUUM FULL` keeps any deleted row an older snapshot could
    read: any statement or transaction in the database that began before the rewrite
    committed and is still running, the server's own requests included, or a
    transaction anywhere on the instance that had written something by then. So before
    each attempt the sweep runs `VACUUM FULL` on `vacuum_probe` (`0016`), an empty table
    nothing else touches, which computes the same cutoff in milliseconds and holds up
    nobody, and takes the verification tables only once the probe's `relfrozenxid` is
    newer than the rewrite's transaction id, which `VACUUM FULL` makes true exactly
    when it drops those rows. It checks each verification table's `relfrozenxid` the
    same way afterwards, and otherwise probes again, backing off, for up to
    `vacuumPatience` (a minute) before failing
    (`TestBadgedPostsDoNotQueueBehindVacuumsAnOlderSnapshotWouldSpoil` counts the runs).
    It also skips, with a different warning, a table its role owns neither itself nor
    through owning the database: an unchanged `pg_relation_filenode` with no `55P03`
    fails the sweep at once, and the sweeper connects as the role that ran the
    migrations, which owns `vacuum_probe` too. Owning the tables is not enough for
    `pg_statistic`, below, so that role must also own the database or be a member of
    the owner's role that inherits its privileges.
    `0015` sets `STATISTICS 0` on every column of both tables, which keeps `ANALYZE`
    from copying email hashes beside their expiries into `pg_statistic`, deletes what
    it had copied, and turns autovacuum off on both, since the times it last ran follow
    the writes; the nightly `VACUUM FULL` is their vacuum. Deleting the samples takes
    them out of `pg_stats` only: their old versions stay in `pg_statistic`'s file and
    its TOAST table's (the email hashes' histogram is stored out of line), and in every
    backup of those files, until the catalog is written out anew, and no query can see
    whether they are there. So the sweep runs the same `VACUUM` on
    `pg_catalog.pg_statistic` every night, with the same `relfrozenxid` check against
    the rewrite, which is later than `0015`, in the same passes as the verification
    tables: after them in each, but not waiting for them, so a table left for the next
    pass does not hold the catalog back, nor the catalog a table
    (`TestSweepFailsWhenTheVerificationTablesAreHeld`). It takes milliseconds, but while
    it runs a query whose plan needs statistics its connection has not cached waits, on
    any table, which is why it too skips a held catalog (a session reading `pg_stats`
    holds it), and why the look before each run matters most there: `0015` left
    autovacuum on for the catalog, TOAST table included, so the sweep leaves the
    catalog alone while autovacuum holds its TOAST table. Only a
    superuser or a role with the privileges of the database's owner — the owner, or a
    member of its role that inherits them, which `pg_has_role(datdba, 'USAGE')` says —
    may vacuum that catalog; a role that owns every table but not the database may
    not, nor a member granted `WITH INHERIT FALSE`, and anyone else gets it skipped
    with a warning, which fails the sweep with its own message, naming that query,
    every night (`TestSweepFailsWhenVacuumLeavesPgStatisticInItsFile`). The README's
    archive sweeper section tells the operator, and its step 5 says how to check the
    role, on Cloud SQL too, where this has not been tried.
    `TestVerificationTablesKeepNoStatistics` checks that the sweep moves the catalog and
    its TOAST table to new files with a cutoff past `0015`; no test can read an old
    version without a superuser's `pageinspect`, which is how the leak was found. A
    new write path into the credentials table re-dates the rows it writes until the
    next sweep, so treat one like a new column, and a new column on either table gets
    `SET STATISTICS 0` in its migration. The README's "Transaction ids, and the
    nightly rewrite" says exactly what this protects — the verification tables of the
    live database after the 03:17 UTC sweep, where nothing dates a credential more
    closely than the day its expiry gives but the sweep's own id, which says of one of
    the day the sweep ran in that it came in the 22 hours of that day before the sweep —
    and what it does not, a sweep run after 05:00 UTC among it, which splits the day it
    runs in until the next sweep. Above all, the posts: every code request that reaches
    the database, and every attempt at a code in flight, is a write, takes the next
    transaction id, and so leaves a gap in the posts' `xmin` between the two posts
    written around it, which one plain query on `posts` finds, in the live database and
    every backup, for as long as those posts exist. That places each issuance between
    two posts whatever the sweep does; the rewrite takes away only the credential row's
    own issuance id (`TestIssuanceLeavesGapsAmongThePostsTransactionIDs` pins this as a
    known limit, and only verification tables on a PostgreSQL instance of their own
    would close it). Nor does it cover a credential issued since the last sweep, a code
    in flight as the sweep ran (its row keeps the time it was asked for, and once a
    confirmation, or the delete of the expired code, removes the row, its dead version
    keeps that time in the table's file until the next sweep's `VACUUM FULL`; its email
    hash joins its address's credential if there is one; and the hour was chosen for the
    backup window, not for quiet — 03:17 UTC is morning to afternoon across South and
    East Asia and Australia — so expect one on any weekday), backups (taken from 05:00
    UTC, up to 09:00, seven kept), a night the sweep failed, autovacuum times recorded
    before `0015`, or the write-ahead log the server keeps for crash recovery, which
    dates a credential until PostgreSQL deletes or reuses the newest segment holding its
    row. With full-page writes on, the log since the checkpoint before the sweep holds
    every credentials page as it stood before the rewrite, issuance ids and all — the
    sweep's own delete logs the image of each page no change since that checkpoint
    already had — so that segment is the sweep's or close to it, not the issuance's.
    Point-in-time recovery stays off and `track_commit_timestamp` stays off
    (`deploy/README.md` section 2.2); changing either means changing that README section
    in the same commit.
    `TestSweepTakesIssuanceTimeOutOfCredentials`,
    `TestSweepDeletesCodesThatExpiredUnconfirmed`,
    `TestSweepDeletesExpiredCodesWithoutHoldingTheCredentialsTable`,
    `TestSweepStoresCredentialsOutOfIssuanceOrder`,
    `TestCredentialConfirmedAsTheRewriteStartsIsRewrittenOnce`,
    `TestCredentialConfirmedDuringTheRewriteIsKeptOnce`,
    `TestSweepFailsWhenTheVerificationTablesAreHeld`,
    `TestSweepFailsWhileAnOlderTransactionCanReadTheOldRows`,
    `TestSweepWaitsForAnOlderTransactionToEnd`,
    `TestSweepFailsWhenVacuumLeavesATableInItsFile`,
    `TestSweepFailsWhenVacuumLeavesPgStatisticInItsFile`,
    `TestBadgedPostsDoNotQueueBehindTheSweepsVacuum`,
    `TestSweepHearsVacuumsWarningsWhateverTheConnectionAsksFor`,
    `TestSweepRunsNoVacuumWhileItWouldWait`,
    `TestVacuumLetsGoOfATableWhileAnotherLockItNeedsIsHeld`,
    `TestVacuumDoesNotWaitForTheDatabasesRow`,
    `TestSweepLeavesNoScanTimeFromBeforeIt` and
    `TestVerificationTablesKeepNoStatistics` hold it.
  - **The credential is a header, not a cookie, and this is load-bearing.** It is
    returned by `/api/verify/confirm`, kept by the client in `localStorage`, and sent in
    `X-Educhan-Credential` only on posts that ticked the badge box and on opening to,
    asking for or agreeing to a mutual reveal. A cookie would be
    attached to every request to the origin, which would turn the badge into a stable
    identifier for a poster's whole session whether or not they ever used it. Never add a
    cookie fallback, and never read the credential from a handler that is neither
    creating a post nor taking one of those three steps —
    `TestCredentialIsReadOnlyOnTheBadgePath` parses this package and pins the call graph
    (header read in `credential`, called only by `postBadge`, called only by the two
    posting handlers, and by `revealStep`, called only by `handleRevealOpen`,
    `handleRevealAsk` and `handleRevealAgree`),
    and `TestCredentialHasNoEffectOffTheBadgePath` sends a valid
    credential with a thread and a reply that ask for no badge, which get none, and with a
    `GET` to each of ten read-only endpoints, whose answers it must not change
    (`TestCredentialHasNoEffectOnTheCaptcha` for `GET /api/captcha`, whose challenges are
    random). In particular `GET /api/verify` reports whether the feature is configured
    and nothing about the caller: answering "am I verified?" would mean the credential
    travelling off the badge path. The client reads its own label and expiry out of the
    credential locally. Looking at a reveal, declining, withdrawing and closing the door
    go by a random token the browser makes for that thread (`X-Educhan-Reveal`, stored
    as its hash), so a page view never carries the credential. The one thing besides the
    label that leaves the badge path is the credential's random id, and only as far as
    the badged post's poster ID, which a reveal works out again (see **Poster IDs**
    above), and the hash of it that `revealSteps` counts steps by, in memory, for up to
    an hour and a sweep.
  - The trade-off `localStorage` buys that with is documented in the README: it is
    JS-readable where an HttpOnly cookie was not, which is acceptable because the CSP
    forbids inline scripts (`TestWebAssetsHaveNoInlineStylesOrScripts` keeps it that
    way) and a stolen credential grants only posting under that label, without the
    captcha, and under the poster ID the owner's badged posts have in each thread — no
    account, no list of the owner's posts, no PII, and nothing in it that gives the
    address.
  - **Storage is `localStorage`, not `sessionStorage`, and that was a deliberate
    reversal.** Per-tab storage looks like the safer default, but the server issues a
    credential once and cannot reissue it, so a closed tab costs a full email round
    trip: it makes `EDUCHAN_VERIFY_CREDENTIAL_TTL` meaningless and spends the poster's
    own code-request cooldown, which is applied per address hash and per client address
    — the latter shared by everyone behind a campus NAT. The cost accepted in exchange
    is that a badge outlives the sitting on a shared browser, which is why `/verify`
    gives "Forget this credential" its own block and states that forgetting is final,
    and offers "Forget this browser" for the poster key and name as well.
    Do not "fix" this back to `sessionStorage` without resolving the reissue problem.
  - Never log an address, and never pass one to anything that persists. The development
    `mailer.Dev` sender prints one to stdout, which is why it is a development tool only.
    The credential is not logged either: it is shown once, in one response body. The
    issuance line (`verification issued`) is bare: no label, no institution, nothing
    from the record. Once the nightly sweep has rewritten it, the row dates an
    issuance to the day; a label stamped to the second would date it exactly whenever
    it was its institution's only one that day.
    A badged post soon after an issuance still names the institution, so the request
    log's time for `/api/verify/confirm` can tie that post to its record on such a day;
    the README says so, and how long that log is kept is what limits it.
    `TestIssuanceIsLoggedWithoutTheInstitution` holds the line bare, and the README's
    privacy section says what the log's times do and do not reveal; keep the two in step.
  - `TestNoEmailAddressReachesTheDatabase` runs the whole flow and then searches every
    column of every table for the address. It has positive controls, so it fails rather
    than passing vacuously if the scan stops working.
  - **The badge is 18+ by attestation, and the attestation is checked, never stored.**
    `POST /api/verify/request` refuses a body without `"adult": true` with `400`
    (`adultRequired`) straight after decoding, before the address is parsed, a cooldown
    starts, a row is written or mail is sent
    (`TestVerificationRequiresTheAdultAttestation`); `/api/verify/confirm` does not ask
    again. Why 18+: the badge is the one feature that keeps something tied to a person,
    an email HMAC, kept in its credential row for the credential's lifetime (180 days by
    default) counted from the end of the day it was issued, and then until the next
    verification anyone completes deletes it, not at the moment it expires; keeping it
    adult-only keeps that record out of India's parental-consent rule for under-18s from
    13 May 2027. Why never stored: a kept answer would be a record of age about every
    badge holder, the very data those rules attach to, and a tick-box proves nothing
    worth keeping. So no column, no log field, no credential claim, no cookie and no
    client storage key holds it (`TestAdultAttestationIsNeverKept`,
    `TestBadgeAttestationIsNeverPreselectedOrKept`), and the `/verify` box starts
    unticked on every render.
- Verification lives in `verify.go` (handlers, credential signing, cookies) and
  `verify_domains.go` (allowlist, address normalisation); its SQL is in `store.go` with
  everything else. The allowlist is a **file** — embedded `verify_domains.txt`, replaced
  wholesale by `EDUCHAN_VERIFY_DOMAINS` — because a domain-to-badge mapping is
  configuration, not data about anybody. Suffix entries (`ac.in`) badge the domain one
  level below; institution entries (`iitb.ac.in = IIT Bombay`) name the place and win over
  any suffix. Plus-addressing is stripped from the uniqueness key and dots deliberately
  are not: that is a Gmail convention, and applying it everywhere would fold two real
  people at one institution into one identity.
- Code requests reuse `cooldownLimiter` through `waitedOut` and `allowAction`, keyed per
  client **and** per address hash, so a refused request starts neither cooldown. The
  attempt cap on a pending row is what keeps a six-digit code safe; a wrong guess is
  committed rather than rolled back, which is why `ConfirmVerification` returns its outcome
  beside the transaction error instead of through it.
- Deployment (`Dockerfile`, `cloudbuild.yaml`, `deploy/`): the runtime image is
  distroless, so there is **no shell, no package manager, and no `curl`** in it — a
  container healthcheck or a debugging `docker exec … sh` will not work; read the logs or
  hit `/healthz` from outside. The binary is built with `CGO_ENABLED=0` because distroless
  static cannot run a dynamically linked one. `/data/uploads` is created in the build stage
  and copied in owned by uid 65532: the runtime image cannot `mkdir` it, and a volume
  mounted there inherits that ownership, which is what lets the non-root user write
  uploads. Cloud Build consumes that `Dockerfile` unchanged — none of this is
  build-environment-specific.
- `cloudbuild.yaml` tags the image `:<short SHA>` and `:latest` from one `docker build`, so
  both tags always name the same digest. The commit arrives as the `_TAG` substitution
  rather than through `$SHORT_SHA`, which Cloud Build populates only for trigger-started
  builds; `make cloud-build` passes it and refuses to submit with an empty tag or project.
  What the build uploads is `.gcloudignore`, and `.dockerignore` then trims the context
  again inside the build.
- On Cloud Run: attachments belong in Cloud Storage (`EDUCHAN_MEDIA_BACKEND=gcs` plus
  `EDUCHAN_GCS_BUCKET`, with `roles/storage.objectAdmin` on that bucket and nothing
  broader) — the `local` backend can only write to `/tmp`, which is in-memory and
  per-instance, so uploads would not survive. `EDUCHAN_TRUST_PROXY` is `1` on `run.app`
  and `2` behind the load balancer (`deploy/README.md` section 2.10): it is raised only
  after the service's ingress has closed `run.app`, and lowered before `run.app` opens; and
  `EDUCHAN_POSTER_ID_SALT` has to come from Secret Manager or poster IDs differ per
  instance. Cloud SQL is reached over the socket Cloud Run mounts at
  `/cloudsql/{connection name}`; `pgx` takes that as `?host=/cloudsql/…` in `DATABASE_URL`,
  so no proxy process and no code change. Details and the caveats in `deploy/README.md`.
- Integration tests (`internal/app/api_test.go`, `internal/app/attachments_api_test.go`,
  `internal/app/moderation_test.go`, `internal/app/boards_test.go`,
  `internal/app/moderators_test.go`, `internal/app/moderators_script_test.go`,
  `internal/app/reports_test.go`, `internal/app/removed_test.go`,
  `internal/app/hidden_test.go`, `internal/app/legal_hold_test.go`,
  `internal/app/archive_test.go`, `internal/app/imagelimit_test.go`,
  `internal/app/sweep_test.go`, `internal/app/poster_id_test.go`,
  `internal/app/verify_api_test.go`, `internal/app/verify_transport_test.go`,
  `internal/app/migrate_test.go`, `internal/app/markup_api_test.go`,
  `internal/app/logging_test.go`, `internal/app/media_backend_test.go`,
  `internal/app/captcha_api_test.go`, `internal/app/filter_api_test.go`,
  `internal/app/held_alert_test.go`, `internal/app/reveal_api_test.go`, and
  `TestClientKnowsTheServersImageRefusals`,
  `TestClientReadsTheContentRulesAnswersTheServerGives`,
  `TestClientKnowsWhenNoCodeIsPending` and `TestAnExpiredCodeIsSaidToHaveExpired` in
  `internal/app/web_invariants_test.go`) run the whole app against an isolated schema in
  `TEST_DATABASE_URL` (falling back to `DATABASE_URL`), so they are safe to run against
  the development database. `testServer` builds its `Config` directly, which leaves
  every cooldown at zero unless a test asks for one, and gives the client a cookie jar
  so the two-step verification exchange behaves as it does in a browser. `verifyServer`
  adds a secret and a capturing `mailer.Sender`, which is how a test reads the code
  back; the credential it returns is then presented explicitly with
  `postWithCredential`, because nothing attaches it on a caller's behalf. Poster ID
  tests post through `browser` (`poster_id_test.go`), which sends what the client sends:
  the credential alone on a post that asks for a badge, and the poster key on any other.
  A post carrying both is never sent by the client, and the tests that cover it set the
  headers explicitly. Tests post to boards they create with `addBoard` (`api_test.go`),
  never to seeded ones, so they do not depend on which boards the migrations seed;
  `TestBoardsAreSeeded` is the one test that names the seeded set. A migration's effect
  on existing data is tested by stopping a schema at an earlier version with
  `databaseAt` (`migrate_test.go`), writing rows into it with plain SQL, and starting a
  server on it with `serverOn`, which applies the rest. Sweep tests call `app.sweep`
  with a small batch to cover the loop, and backdate `archived_at` with `archiveThread`
  rather than waiting. `cmd/server/main_test.go` runs the `-sweep` mode as a whole
  process against its own schema in the same database. The two packages' tests share
  that database, and `go test ./...` runs the packages at once, so each can hold off the
  other's vacuums: a statement in the database still running from before a sweep's
  rewrite committed, a transaction there reading from one snapshot taken by then, or a
  transaction anywhere on the instance that had written something by then keeps the
  sweep's vacuum trying again. `cmd/server`'s tests give each sweep 65 seconds and a
  minute of slack for that (`sweepsOwnTime`). The other way round, the app package's
  tests whose vacuum has a few seconds of patience or less, or whose deadline after the
  vacuum is a few seconds, take the advisory lock `horizonLockID` exclusive
  (`keepOtherHoldersAway`), and `cmd/server`'s tests that keep a transaction open in the
  database for more than a second, as those that stop a sweep whose database has stopped
  answering it do, take it shared for as long as they do (`holdingTheHorizon`). Both ask
  again and again (`pg_try_advisory_lock`, or its shared form) rather than wait for the
  lock in a statement, which would hold a snapshot itself; both packages' tests define
  the key, which must stay the same in each.
