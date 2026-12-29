# Deploying educhan

educhan builds to a single static binary with the web UI and the SQL migrations
embedded, so a deployment is one container plus a PostgreSQL database. The image
is built by **Google Cloud Build** from the `Dockerfile` and pushed to
**Artifact Registry**; this directory holds the Cloud Run definition that runs
it.

| File | Purpose |
| --- | --- |
| `Dockerfile` | Multi-stage build; distroless runtime, non-root. Cloud Build consumes it directly |
| `cloudbuild.yaml` | The build itself: one image, tagged with the short commit SHA and `latest`, pushed to Artifact Registry |
| `.gcloudignore` | What `gcloud builds submit` uploads as the build source |
| `deploy/cloudrun/service.yaml` | Declarative Cloud Run service, Cloud SQL attached, media in Cloud Storage |

Nothing below needs a Docker daemon on your machine, and neither does local
development — the container is a deployment artifact, not a development tool.

---

## 1. Locally, with no container at all

Local development runs the server natively against a real PostgreSQL. It needs
Go 1.22+ and no container. `make db-up` starts a user-owned PostgreSQL cluster
on `localhost:5432` and ensures the `educhan` role and database exist, for
which it needs PostgreSQL's own programs (`pg_ctl`, `initdb`, `psql`)
installed. It is `.cursor/scripts/start.sh`, it is idempotent, and it is safe
to re-run. Where PostgreSQL is not installed it stops and says so; on Debian
or Ubuntu, `bash .cursor/scripts/install.sh` installs it (if the packaged
PostgreSQL service then holds port 5432, stop it with
`sudo service postgresql stop` before `make db-up`; that lasts until the next
boot, or until a PostgreSQL server package or `postgresql-common` is
installed, upgraded or reconfigured, any of which may start it again).

```bash
make db-up                                        # PostgreSQL on localhost:5432
EDUCHAN_MOD_KEY=dev-mod-key go run ./cmd/server   # http://localhost:8080
```

`make run` is the second line without the moderation key. Migrations are applied
at startup, and `0006` seeds twenty boards: thirteen subject boards (`/math/` to
`/lang/`), then seven student-life ones (`/adm/` to `/meta/`).
Attachments go to `./data/uploads`, because `EDUCHAN_MEDIA_BACKEND` defaults to
`local`, but image posts answer `403` until the server is started with
`EDUCHAN_UPLOADS_ENABLED=1` as well, as the attachment example below needs.

```bash
curl -s localhost:8080/healthz     # {"status":"ok"}
curl -s localhost:8080/api/boards

# Posting, with an attachment
curl -s -X POST localhost:8080/api/boards/meta/threads \
  -F subject="lab setup" -F body="finally works" -F image=@photo.jpg

# Moderation, using the key the server was started with
curl -s -X POST localhost:8080/api/boards/meta/threads/1/sticky \
  -H 'Authorization: Bearer dev-mod-key'
```

Point it at any other PostgreSQL by exporting `DATABASE_URL`; the default is
`postgres://educhan:educhan@localhost:5432/educhan?sslmode=disable`.

```bash
psql postgres://educhan:educhan@localhost:5432/educhan
```

Two settings are worth setting even locally. `EDUCHAN_POSTER_ID_SALT` is random
per process unless you set it, so poster IDs change on every restart; and
`EDUCHAN_MOD_KEY` is empty unless you set it, which makes every moderation
endpoint answer `403`. Use throwaway values — they are development conveniences,
not secrets, and nothing reachable should run with either of them.

**The image is not part of this loop.** A change to the `Dockerfile` is checked
by submitting a build (section 2.5), not by building locally.

---

## 2. Cloud Run

**The short way.** In [Cloud Shell](https://shell.cloud.google.com), with a
project that has billing linked, one script does every step in this section:
APIs, Artifact Registry, service accounts, Cloud SQL, the media bucket, secrets,
the build, the deploy, the request-log exclusion, and the archive sweeper Job
with its daily schedule. Re-running it from a newer checkout is how an update
ships: it moves the service and the Job onto the new image together, sets the
variables and secrets it names, and keeps any others added by hand since. Every
run still turns image uploads and verification off, and sets the warm instance
count: one, for a demo, unless `MIN_INSTANCES=0` is in the environment. It
prints the service URL and is safe to re-run. To take a setting off on purpose,
use `gcloud run services update educhan --region "$REGION"` with
`--remove-env-vars NAME` or, for a secret, `--remove-secrets NAME`; the sweeper
takes the same flags through `gcloud run jobs update educhan-sweep`.

```bash
git clone https://github.com/yuvraj-agarwal/educhan.git && cd educhan
bash deploy/first-deploy.sh YOUR_PROJECT_ID            # region defaults to asia-south1
```

With `DOMAIN=your.domain` in front, the same command also puts the site on
that domain, behind a load balancer with Cloud Armor, and closes `run.app` to
the public once the domain answers (section 2.10).

With `ALERT_EMAILS=YOUR_ADDRESS` in front, it also has Google Cloud send an
email when the content rules hold a post for a moderator, when a reader reports
something urgent, and when far more traffic than usual reaches the site. Section
2.11 says how to read the held and the reported posts, which somebody has to do
every day with or without those emails, and which posts bring none. Section 2.13
says what to do about a flood.

It runs builds as a service account of its own (`educhan-build`) rather than
the project's default build account, so the build grants below are the same in
every project. The rest of this section is what the script does, step by step.

### 2.1 One-time project setup

```bash
export PROJECT_ID=your-project
export REGION=asia-south1

gcloud config set project "$PROJECT_ID"
# Two of these are less obvious. logging.googleapis.com is for build logs, the
# exclusion in section 2.8, and the `gcloud logging read` checks in this guide.
# containerscanning.googleapis.com has Artifact Analysis scan each image pushed
# to the repository for known vulnerabilities and list what it finds beside the
# image in Artifact Registry, and Google bills for each image scanned.
# first-deploy.sh enables it on every run. To go without the scan, take that
# line out here and out of the script, and where it is already on, turn it off:
#   gcloud services disable containerscanning.googleapis.com
# Google can refuse that for an API that was used in the last 30 days, was
# enabled in the last 3, or has an enabled service depending on it. gcloud
# then says to add --force, which also turns off every enabled service that
# depends on this one.
gcloud services enable \
  cloudbuild.googleapis.com \
  artifactregistry.googleapis.com \
  run.googleapis.com \
  sqladmin.googleapis.com \
  secretmanager.googleapis.com \
  storage.googleapis.com \
  logging.googleapis.com \
  containerscanning.googleapis.com \
  cloudscheduler.googleapis.com

# Somewhere to push the image. The location is part of every image reference, so
# it has to match `_REGION` in cloudbuild.yaml (or `REGION` on the make command
# line) — a repository in the wrong region is not a repository at all.
gcloud artifacts repositories create educhan \
  --repository-format=docker \
  --location="$REGION" \
  --description="educhan container images"

# The identity the service runs as — not the default compute account
gcloud iam service-accounts create educhan-run --display-name="educhan Cloud Run"
export RUN_SA="educhan-run@${PROJECT_ID}.iam.gserviceaccount.com"
gcloud projects add-iam-policy-binding "$PROJECT_ID" \
  --member="serviceAccount:${RUN_SA}" --role=roles/cloudsql.client
```

#### What the build runs as

Cloud Build runs every build as a service account, and *which* account depends on
how old the project is: older projects use the legacy Cloud Build account,
`PROJECT_NUMBER@cloudbuild.gserviceaccount.com`, while newer ones run builds as
the Compute Engine default account,
`PROJECT_NUMBER-compute@developer.gserviceaccount.com`. Look it up rather than
assume — the console's build details name it, as does the first build's
`serviceAccount` field:

```bash
export PROJECT_NUMBER="$(gcloud projects describe "$PROJECT_ID" --format='value(projectNumber)')"
gcloud builds list --limit=1 --format='value(serviceAccount)'

# Whichever of the two it turns out to be:
export BUILD_SA="${PROJECT_NUMBER}-compute@developer.gserviceaccount.com"
```

That account needs two grants for `cloudbuild.yaml` to work:

```bash
# Push to Artifact Registry — bound to this repository, not to the project.
gcloud artifacts repositories add-iam-policy-binding educhan \
  --location="$REGION" \
  --member="serviceAccount:${BUILD_SA}" \
  --role=roles/artifactregistry.writer

# Write build logs. cloudbuild.yaml sets `logging: CLOUD_LOGGING_ONLY`, and a
# build whose logs have nowhere to go is rejected before it starts.
gcloud projects add-iam-policy-binding "$PROJECT_ID" \
  --member="serviceAccount:${BUILD_SA}" \
  --role=roles/logging.logWriter
```

In a project that still has the automatic grants on its default service accounts
these are no-ops, because `roles/editor` already covers both. In a project with
`constraints/iam.automaticIamGrantsForDefaultServiceAccounts` enforced the
account starts with nothing, and without them the build either never starts or
dies at the push with `denied: Permission
"artifactregistry.repositories.uploadArtifacts" denied`. Granting them
explicitly is right in both cases.

`gcloud builds submit` uploads the source to a staging bucket it creates on first
use, `gs://${PROJECT_ID}_cloudbuild`, and the build reads it back from there. If
a build fails fetching its own source, that read is what is missing:

```bash
gcloud storage buckets add-iam-policy-binding "gs://${PROJECT_ID}_cloudbuild" \
  --member="serviceAccount:${BUILD_SA}" --role=roles/storage.objectViewer
```

**Deploying is a separate identity question.** `make cloud-deploy` runs
`gcloud run deploy` as *you*, so the roles that matter are on your own account:
`roles/run.developer`, plus `roles/iam.serviceAccountUser` on `$RUN_SA` — Cloud
Run will not let you deploy a service that runs as an identity you cannot act as.
Project Owner covers both. Move that deploy into Cloud Build later — a second
step in `cloudbuild.yaml`, or a trigger — and the same two roles have to move
onto `$BUILD_SA`:

```bash
# Only needed if Cloud Build itself deploys. `make cloud-deploy` does not.
gcloud projects add-iam-policy-binding "$PROJECT_ID" \
  --member="serviceAccount:${BUILD_SA}" --role=roles/run.developer
gcloud iam service-accounts add-iam-policy-binding "$RUN_SA" \
  --member="serviceAccount:${BUILD_SA}" --role=roles/iam.serviceAccountUser
```

### 2.2 Cloud SQL

```bash
gcloud sql instances create educhan-db \
  --database-version=POSTGRES_16 \
  --edition=ENTERPRISE \
  --tier=db-f1-micro \
  --region="$REGION" \
  --storage-size=10GB \
  --backup --backup-start-time=05:00 \
  --backup-location="$REGION" --retained-backups-count=7

gcloud sql databases create educhan --instance=educhan-db

# Hex keeps the password free of characters that would need escaping in a URL
export DB_PASSWORD="$(openssl rand -hex 24)"
gcloud sql users create educhan --instance=educhan-db --password="$DB_PASSWORD"

# PROJECT:REGION:INSTANCE — the connection name, not the instance name
export CLOUDSQL_INSTANCE="$(gcloud sql instances describe educhan-db \
  --format='value(connectionName)')"
```

`--edition=ENTERPRISE` is needed for `db-f1-micro`: for PostgreSQL 16 and later
Cloud SQL defaults to Enterprise Plus, which has no shared-core tiers, and the
create fails without it. Shared-core tiers carry no SLA and allow about 25
connections; section 3 covers how the pool size and `maxScale` add up.

**Leave `track_commit_timestamp` off.** It is off by default, in PostgreSQL and
in Cloud SQL, and none of the commands here set it. Switched on, it records when
each transaction committed, and `pg_xact_commit_timestamp(xmin)` turns that into
the time any row was last written, to well under a second. A verification
credential issued while it was on could then be dated to that moment, not just
placed between the two posts its own transaction id falls between, until the
next sweep rewrites it and gives it the sweep's id, and in a backup taken before
then for as long as that backup is kept; and so could each committed transaction
id missing from the posts' sequence, for as long as PostgreSQL keeps its commit
time, which turns the gap a code request or confirmation leaves among the posts'
ids from the minutes between two posts into the moment of the write. The root
README's [Transaction ids, and the nightly
rewrite](../README.md#transaction-ids-and-the-nightly-rewrite) has the rest.
Never add it to `--database-flags`; this shows the instance's flags, and should
print nothing about it:

```bash
gcloud sql instances describe educhan-db --format='value(settings.databaseFlags)'
```

**Backups.** The four backup flags spell out the schedule, how many backups are
kept and where, rather than leaning on defaults. The instance keeps a daily
backup, the last seven of them, so a deleted row can sit in a backup for about a
week. Each backup starts somewhere in a four-hour window opening at 05:00 UTC,
after the archive sweeper's run at 03:17 and its one retry (section 2.9), so a
backup holds as little as possible of what the sweep deletes or rewrites. 05:00
UTC is also when the day a verification credential is dated to ends
(`credentialDayStart` in `internal/app/verify.go`), and it ends then so that the
sweep, which rewrites every credential, runs inside it, near its end; the
root README's [Transaction ids, and the nightly
rewrite](../README.md#transaction-ids-and-the-nightly-rewrite) says why. So move
none of the three times without the others: section 2.9 says how far the
schedule may move. On an instance that already has backups on, re-running
`first-deploy.sh` moves the window to 05:00, has the backups made from then on
kept in `$REGION`, and changes nothing else; it leaves alone an instance whose
backups were turned off.

The backups are kept in the database's own region, so that what people post
stays in one place that can be named. Without `--backup-location`, Cloud SQL
would put them in the multi-region closest to the instance: for `asia-south1`,
Mumbai, that is `asia`, any of [Google's data centers in
Asia](https://cloud.google.com/sql/docs/postgres/locations) outside Hong Kong
and Indonesia. The price is that whatever takes the whole region takes the
backups with the database, where a multi-region would have kept a copy to
restore elsewhere. To choose the other way, change `BACKUP_LOCATION` in
`first-deploy.sh`, since a re-run puts back a place changed only on the
instance, and correct whatever the site tells people about where their posts are
kept. A change moves no backup already made: each stays where it is until it is
dropped, about a week later. This shows where each one is:

```bash
gcloud sql backups list --instance=educhan-db --format='table(windowStartTime,location)'
```

Point-in-time recovery is off: `gcloud sql instances create` leaves it off for
the Enterprise edition, where the Console would have turned it on. It would keep
seven days of write-ahead log, and every commit record in that log carries its
commit time, which would date each write exactly within those seven days,
whatever `track_commit_timestamp` (above) says. Turning it on is a trade between
recovery and that record, so it is a decision, not a default. To check what an
instance keeps:

```bash
gcloud sql instances describe educhan-db --format='yaml(settings.backupConfiguration)'
```

### 2.3 The media bucket

Attachments go to Cloud Storage. The container filesystem does not outlive the
container — `/tmp` is the only writable path on Cloud Run, and it is per-instance
and in-memory — so a bucket is what makes an uploaded image survive a scale to
zero, a new revision, or simply being read by a different instance than the one
that stored it.

```bash
# Bucket names are globally unique; the project ID keeps this one distinct
export MEDIA_BUCKET="${PROJECT_ID}-educhan-media"

gcloud storage buckets create "gs://${MEDIA_BUCKET}" \
  --location="$REGION" \
  --uniform-bucket-level-access \
  --public-access-prevention
```

`--uniform-bucket-level-access` turns off per-object ACLs so access is decided
in one place, and `--public-access-prevention` makes the bucket un-publishable
even by accident. **Neither is a workaround: the bucket is meant to be private.**
educhan streams media through the process on `/media/original/…` and
`/media/thumb/…`, so nothing ever reads the bucket directly.

Grant the service account access **on the bucket**, not on the project:

```bash
gcloud storage buckets add-iam-policy-binding "gs://${MEDIA_BUCKET}" \
  --member="serviceAccount:${RUN_SA}" \
  --role=roles/storage.objectAdmin
```

`roles/storage.objectAdmin` is exactly what educhan does with the bucket and no
more: create, read, delete, and list objects. It carries no permission over the
bucket itself — not to reconfigure it, not to change its IAM policy, not to
delete it — and scoping the binding to this one bucket keeps it away from every
other bucket in the project. Do not substitute `roles/storage.admin`, and do not
grant it at the project level.

Two of those verbs are load-bearing and worth naming, because a narrower role
looks tempting and breaks something:

- **delete** is how the sweep, and the moderation key, delete a post's image and
  its thumbnail with it. `roles/storage.objectCreator` alone leaves every deleted
  post's blobs in the bucket for ever.
- **list** is how the server checks at startup that the bucket is usable. The
  API answers `404` for a missing bucket and a missing object alike, so without
  that check a mistyped name or a missing grant would show up as every image
  quietly 404ing rather than as a failure to start.

### 2.4 Secrets

Four values do not belong in a deployment command: the database URL (it carries
the password), the poster-ID salt, the moderation key, and the captcha secret.

```bash
printf 'postgres://educhan:%s@/educhan?host=/cloudsql/%s&sslmode=disable' \
  "$DB_PASSWORD" "$CLOUDSQL_INSTANCE" \
  | gcloud secrets create educhan-database-url --replication-policy=automatic --data-file=-

openssl rand -hex 32 \
  | gcloud secrets create educhan-poster-id-salt --replication-policy=automatic --data-file=-

openssl rand -hex 32 \
  | gcloud secrets create educhan-mod-key --replication-policy=automatic --data-file=-

openssl rand -hex 32 \
  | gcloud secrets create educhan-captcha-secret --replication-policy=automatic --data-file=-

for secret in educhan-database-url educhan-poster-id-salt educhan-mod-key educhan-captcha-secret; do
  gcloud secrets add-iam-policy-binding "$secret" \
    --member="serviceAccount:${RUN_SA}" --role=roles/secretmanager.secretAccessor
done
```

**Set the salt once and leave it alone.** It keys per-thread poster IDs and
secure tripcodes; without it each instance and each revision generates its own,
so the same browser shows a different ID depending on which container answered.
A poster ID is an HMAC of the browser's poster key (or of the badge credential's
id, on a badged post) under this salt; only a post that arrives without a poster
key falls back to the client address.

**The captcha secret switches the posting [captcha](../README.md#captcha) on**,
and signs every challenge. `first-deploy.sh` makes it where it is missing and
mounts it on the service, so a service made before the captcha gets it from the
script's next run; `make cloud-deploy` carries over only what the service
already has. `service.yaml` and the long form in section 2.6 mount it too, and a
revision does not start without a secret it mounts, so make this one before you
use either. The sweeper Job neither has nor needs it.

An instance reads the secret once, when it starts, and refuses a challenge that
was signed with another one. So change it by adding a version and, straight
away, rolling out a new revision:

```bash
openssl rand -hex 32 | gcloud secrets versions add educhan-captcha-secret --data-file=-
gcloud run services update educhan --region "$REGION" \
  --update-secrets EDUCHAN_CAPTCHA_SECRET=educhan-captcha-secret:latest
```

That refuses the challenges issued in the half hour before, and the page solves
a fresh one in their place.

### 2.5 Build and push

`cloudbuild.yaml` in the repository root is the build. It runs one `docker build`
against the repository's `Dockerfile` on Cloud Build's machines and pushes the
result to Artifact Registry under two tags — the short commit SHA and `latest` —
which name the same digest, because the image is built once and tagged twice.

```bash
make cloud-build
```

That is exactly this, with the values filled in from the Makefile:

```bash
gcloud builds submit --config cloudbuild.yaml \
  --substitutions "_REGION=${REGION},_REPOSITORY=educhan,_IMAGE=educhan,_TAG=$(git rev-parse --short HEAD)"
```

The commit is passed in rather than read from `$SHORT_SHA` because that built-in
substitution is populated only for builds started by a Cloud Build trigger; a
build submitted by hand would be tagged with an empty string. `make cloud-build`
refuses to submit when the tag or the project would be empty, so the failure is a
sentence rather than a malformed image reference.

Everything is overridable on the command line, and the defaults are
`asia-south1`, the `educhan` repository, and `gcloud config get-value project`:

```bash
make cloud-build REGION=europe-west1 PROJECT_ID=other-project IMAGE_TAG=v0.3.0
make cloud-image        # print the image reference these produce
```

What gets uploaded as the build source is governed by `.gcloudignore` — history,
`.env`, and `data/` stay behind — and inside the build, `.dockerignore` trims the
context a second time before the daemon sees it.

The pushed tags stay in the registry, which is what makes a rollback a deploy of
an older commit rather than a rebuild. **Never roll back across migration
`0005`**, to an image from before the archive existed: that code lists archived
threads as live, and its pruning deletes them with their images left in the
bucket. **Nor across `0009`**, to an image from before posts could be held
(`0009` to `0011` arrive together): that code knows nothing of `held_at`, so
every post and thread the content rules held back for a moderator (threats,
self-harm encouragement, grooming cues), or that a moderator took down, would
show in its thread, the index and the catalog for anyone to read and reply to,
and nothing of `expired_at`, so every archived thread a held reply kept past its
time would be back in the archive. On any board where the old pruning reaches a
held thread, every new thread would fail too: that code counts held threads
against `thread_limit` and archives whatever falls past it, and the schema
forbids archiving a held thread. A held thread nobody replies to sinks with every
new thread until it gets there.

Across `0020`, to an image from before reports, going back is safer. Readers still
see no post that was taken down or that a report hid. But the moderators' page
then lists those posts among the ones that wait, and rejecting one there deletes
it for good, so tell the moderators to reject nothing until you have gone forward
again.

**Not across `0022` either, once a university community has ever been opened**
(section 2.14), to an image from before there were any: that code knows nothing of
`boards.state`, so it shows each of them as a board like any other, open to posts,
with no notice on it and nothing that switches it off. While none was ever opened
there is nothing to show, and `0022` is no reason against a rollback.

A binary that finds migrations it does not know logs an error saying so and
still serves, so read the log after any rollback. `-sweep` refuses to run at all
in that state.

```bash
export IMAGE_TAG="$(git rev-parse --short HEAD)"
export IMAGE="${REGION}-docker.pkg.dev/${PROJECT_ID}/educhan/educhan:${IMAGE_TAG}"

gcloud artifacts docker images list \
  "${REGION}-docker.pkg.dev/${PROJECT_ID}/educhan/educhan" --include-tags
```

### 2.6 Deploy

Either apply the service definition, which keeps the whole configuration in
version control:

```bash
envsubst < deploy/cloudrun/service.yaml > /tmp/educhan-service.yaml
gcloud run services replace /tmp/educhan-service.yaml --region "$REGION"

# services replace does not set the invoker policy; make it public once
gcloud run services add-iam-policy-binding educhan --region "$REGION" \
  --member=allUsers --role=roles/run.invoker
```

(`envsubst` substitutes `PROJECT_ID`, `REGION`, `CLOUDSQL_INSTANCE`,
`MEDIA_BUCKET`, and `IMAGE_TAG` from the environment. Without gettext installed,
edit the five placeholders by hand.)

Or do it in one command:

```bash
gcloud run deploy educhan \
  --image "$IMAGE" \
  --region "$REGION" \
  --service-account "$RUN_SA" \
  --add-cloudsql-instances "$CLOUDSQL_INSTANCE" \
  --set-secrets "DATABASE_URL=educhan-database-url:latest,EDUCHAN_POSTER_ID_SALT=educhan-poster-id-salt:latest,EDUCHAN_MOD_KEY=educhan-mod-key:latest,EDUCHAN_CAPTCHA_SECRET=educhan-captcha-secret:latest" \
  --set-env-vars "EDUCHAN_TRUST_PROXY=1,EDUCHAN_MEDIA_BACKEND=gcs,EDUCHAN_GCS_BUCKET=${MEDIA_BUCKET},EDUCHAN_GCS_PREFIX=media,EDUCHAN_LOG_FORMAT=json,EDUCHAN_UPLOADS_ENABLED=false" \
  --cpu 1 --memory 512Mi --concurrency 80 --max-instances 4 \
  --allow-unauthenticated
```

Once the service exists, every later release is just the new image:

```bash
make cloud-build && make cloud-deploy
```

`make cloud-deploy` is `gcloud run deploy educhan --image <the tag just built>`,
plus moving the archive sweeper Job onto the same image once it exists (section
2.9), and nothing more. Cloud Run carries the rest of the configuration — the service
account, the Cloud SQL instance, the secrets, the environment — over from the
current revision, so it is not duplicated in the Makefile and cannot drift from
it. Changing any of that is a change to `service.yaml` (or to the long form
above), which is where the service's configuration is meant to live. The target
checks the service exists first and tells you to create it if it does not, rather
than quietly creating a bare one with no database attached.

Both are written for a service on `run.app`. Once the site is behind the load
balancer of section 2.10, the long form needs `EDUCHAN_TRUST_PROXY=2` in place
of `1` and `--ingress internal-and-cloud-load-balancing` added, and
`service.yaml` needs the two changes its comments name. As they stand, the
long form would put the count back to `1` with `run.app` still closed, so that
every visitor shared one flood-control bucket, and `services replace` would
open `run.app` to the internet again.

### 2.7 Verify

```bash
URL="$(gcloud run services describe educhan --region "$REGION" --format='value(status.url)')"
# Behind the load balancer (section 2.10) run.app answers 404 to the internet:
# use URL=https://your.domain there instead.
# Not /healthz: Cloud Run reserves some paths ending in "z" on run.app URLs.
curl -s "$URL/api/boards"  # the seeded boards: the database answers and migrations ran
open "$URL"                # the UI

# Media round-trips through the bucket. Post an image, read its URL back, and
# fetch it — then confirm the object is really in Cloud Storage. With
# EDUCHAN_UPLOADS_ENABLED off, as service.yaml sets it, the post answers 403
# instead; that is the check to run until uploads are switched on. Once they
# are, post the image from the site in a browser: the captcha refuses this post
# from curl (403, "captcha":"required").
curl -s -X POST "$URL/api/boards/meta/threads" \
  -F subject="storage check" -F body="does this survive" -F image=@photo.jpg
curl -s "$URL/api/boards/meta/catalog"     # threads[].attachment.url
curl -sI "$URL/media/original/meta/2026/08/<name>.jpg"   # 200, image/jpeg
gcloud storage ls -r "gs://${MEDIA_BUCKET}/media/originals/**"
```

If the bucket is missing or the grant did not land, the revision fails to start
and the log says so by name — `cloud storage bucket "…" is not usable` — rather
than serving a site whose images all 404.

Migrations are applied at startup inside a Postgres advisory lock, so rolling out
a revision while the old one still serves traffic is safe: whichever container
gets there first applies them and the rest wait.

### 2.8 Keep client addresses out of Cloud Logging

The application never logs a client address, but Cloud Run writes its own
request log (`run.googleapis.com/requests`) for every request, and each entry
carries `httpRequest.remoteIp` and the user agent. A load balancer, once there
is one (section 2.10), writes another (`resource.type="http_load_balancer"`).
Both land in the `_Default` bucket and are kept for 30 days, which is a log of
who posted when. Exclude both from the `_Default` sink before the service takes
public traffic. In Cloud Shell:

```bash
gcloud logging sinks update _Default \
  --add-exclusion='name=no-request-logs,description=Request logs carry client IPs,filter=LOG_ID("run.googleapis.com/requests") OR resource.type="http_load_balancer"'
```

Check that it took. The first command below lists the exclusion. For the other
two, open the site from a phone or a laptop and learn that device's address: on
the device, <https://checkip.amazonaws.com> shows its IPv4 address, the only one
that a site behind the load balancer sees. (A site on `run.app` can be reached
over IPv6 as well, so look there for the device's IPv6 address too, if it has
one; a search for "what is my ip" shows it.) Wait a minute, then run both with
the address in place of `YOUR.IP.ADDRESS`:

```bash
gcloud logging sinks describe _Default --format='yaml(exclusions)'
gcloud logging read '"YOUR.IP.ADDRESS" AND NOT logName:"cloudaudit.googleapis.com"' --freshness=1d --limit=5
gcloud logging read 'httpRequest.remoteIp:*' --freshness=1d --limit=5
```

The last two must print nothing. One looks for the address anywhere but the
audit logs, which record what the project's own people do, with the address they
did it from, and nothing a visitor does. The other looks for any request log
entry at all.

Behind the load balancer (section 2.10), ask for its two redirects before the
wait: it answers those by itself, without the service, and a browser that knows
the site no longer asks for the first. Each of these prints `301`:

```bash
curl -sS -o /dev/null -w '%{http_code}\n' http://educhan.org/
curl -sS -o /dev/null -w '%{http_code}\n' https://www.educhan.org/
```

An exclusion stops entries from being stored; it does not delete the ones
already kept, which expire on the bucket's 30-day retention. The `_Required`
sink only carries audit logs, so it holds no request entries. Application logs
(stdout and stderr) are unaffected and still reach Cloud Logging, which is why
the app keeps addresses out of them itself.

`first-deploy.sh` adds the exclusion before the service exists and puts it
back on every run, enabled and with this filter, so one that was disabled or
edited while debugging does not stay that way. An exclusion belongs to its
sink, though. A sink added later, in this project or above it in an
organisation, sends request logs to a destination of its own unless it
excludes them too.

### 2.9 The archive sweeper

A thread that falls off the end of its board is archived, and the sweeper
deletes it, with its images, once its board's `archive_days` (7 by default) have
passed. It deletes a post that a moderator took down or rejected 180 days after
that (section 2.11).

An archived thread with a post in it that has to stay is the exception: one that
waits for a moderator, held or reported, one that was removed less than 180 days
ago, or one under a legal hold. The sweep that would have deleted the thread
takes it out of public view instead (`expired_at`), and a later one deletes it
once nothing in it has to stay. A held thread is never archived.

Each run also rewrites the verification tables, so that every credential issued
before it carries the run's transaction id rather than its own; the root
README's [Transaction ids, and the nightly
rewrite](../README.md#transaction-ids-and-the-nightly-rewrite) says how closely
that still dates it. And it deletes the spent captcha answers past their day.

The sweeper is the same image run as `educhan -sweep`: one pass, then it exits.
It runs as a Cloud Run **Job**, started once a day by Cloud Scheduler, because a
Cloud Run service only has CPU while it answers a request, so a timer inside it
would fire whenever it happened to.

The Job runs as the service's account and needs only what its work takes: the
database, and `storage.objects.list`, `.get` and `.delete` on the bucket, all
already in the `roles/storage.objectAdmin` grant from section 2.3 (startup lists
the bucket to check it is usable, and the sweep checks that each file is there
before deleting it). It connects with the service's `DATABASE_URL`, so as the
service's database role, which ran the migrations and owns the tables the sweep
rewrites. It gets neither the moderation key nor
`EDUCHAN_VERIFY_SECRET`, which it has no use for (and the server refuses to start
with that secret set and no mail sender). The poster-ID salt is left out too, as
nothing the sweeper does touches a poster ID.

```bash
gcloud run jobs deploy educhan-sweep \
  --image "$IMAGE" \
  --region "$REGION" \
  --service-account "$RUN_SA" \
  --args=-sweep \
  --set-cloudsql-instances "$CLOUDSQL_INSTANCE" \
  --set-secrets "DATABASE_URL=educhan-database-url:latest" \
  --set-env-vars "EDUCHAN_MEDIA_BACKEND=gcs,EDUCHAN_GCS_BUCKET=${MEDIA_BUCKET},EDUCHAN_GCS_PREFIX=media,EDUCHAN_LOG_FORMAT=json,EDUCHAN_DB_MAX_CONNS=3" \
  --tasks 1 --max-retries 1 --task-timeout 15m \
  --cpu 1 --memory 512Mi
```

The media settings (`EDUCHAN_MEDIA_BACKEND`, `EDUCHAN_GCS_BUCKET`,
`EDUCHAN_GCS_PREFIX`) must match the service's exactly. The sweeper queues each
swept file's key in `media_deletions` in the same transaction that deletes its
rows, then removes the files one by one; a queued file the store does not hold
makes the run exit non-zero with an error naming those settings, and the key
stays queued. The Job's image must also be no older than the service's: `-sweep`
refuses to run against a database migrated by a newer release, which is why
`make cloud-deploy` moves the two together.

Run it once by hand and read what it did; the log line carries counts only,
never which boards or threads went:

```bash
gcloud run jobs execute educhan-sweep --region "$REGION" --wait
gcloud logging read 'resource.type="cloud_run_job" AND resource.labels.job_name="educhan-sweep" AND jsonPayload.msg="sweep"' \
  --freshness=1h --limit=1 --format='value(jsonPayload)'
```

That first run also checks the database role. The sweep runs `VACUUM FULL` on
the `pg_statistic` catalog, which only the database's owner, or a member of the
owner's role that inherits its privileges, may vacuum, so a role without that
fails every sweep. A database made with `gcloud sql databases create`, as in
section 2.2, should belong to Cloud SQL's `cloudsqlsuperuser` role, and the
`educhan` user, like every user `gcloud sql users create` makes, is a member of
it, so the run should pass; but no sweep has run on Cloud SQL yet. If `--wait`
says the execution failed, this prints why:

```bash
gcloud logging read 'resource.type="cloud_run_job" AND resource.labels.job_name="educhan-sweep" AND (jsonPayload.msg="fatal" OR textPayload:"ERROR fatal")' \
  --freshness=1h --limit=1 --format='value(timestamp,jsonPayload.error,textPayload)'
```

An error saying `VACUUM FULL left pg_catalog.pg_statistic in its old file` is
the role: it names the query that says whether the role has the owner's
privileges, and the root README's [archive
sweeper](../README.md#the-archive-sweeper) says what the role needs. Any other
is most likely the media settings or the store (below). A stray argument, or a
setting the image refuses as soon as it reads it (a bad `EDUCHAN_LOG_FORMAT` or
`EDUCHAN_MEDIA_BACKEND`, say), is reported before the image starts logging JSON,
so it is printed as plain text at the end of the line; a `DATABASE_URL`, Cloud
SQL instance or bucket that does not work is reported as JSON, like any other
error. If it prints nothing, the execution ended without a word from the image,
killed for want of memory, say, or before it started: `gcloud run jobs
executions describe NAME --region "$REGION"`, with the failed execution's name
from `gcloud run jobs executions list --job educhan-sweep --region "$REGION"`,
says how.

Once verification is on, start the sweep by hand only after that night's
scheduled run has finished and no later than 04:00 UTC, which leaves it and its
one retry the half hour to spare before 05:00 that the schedule has (below); or
else when nobody has verified since the last 05:00 UTC and nobody will until it,
and its retry if it fails, has finished, since its rewrite comes last and takes
in every credential issued before it. Otherwise its last rewrite splits the day
it falls in: until the next night's sweep, and in the backups taken meanwhile,
its transaction id dates the credentials issued between 05:00 and that rewrite
to those hours. The server logs a `verification issued` line, and nothing about
whose, for each credential it hands out, so this prints when the latest one in
the past day was; nothing, or a time before the last 05:00 UTC, means nobody has
verified since:

```bash
gcloud logging read 'resource.type="cloud_run_revision" AND resource.labels.service_name="educhan" AND jsonPayload.msg="verification issued"' \
  --freshness=1d --limit=1 --format='value(timestamp)'
```

Then schedule it. Cloud Scheduler calls the Run API as its own service account,
which may run this one Job and nothing else:

```bash
gcloud iam service-accounts create educhan-scheduler --display-name="educhan sweeper schedule"
export SCHEDULER_SA="educhan-scheduler@${PROJECT_ID}.iam.gserviceaccount.com"
gcloud run jobs add-iam-policy-binding educhan-sweep --region "$REGION" \
  --member="serviceAccount:${SCHEDULER_SA}" --role=roles/run.invoker

gcloud scheduler jobs create http educhan-sweep-daily \
  --location "$REGION" \
  --schedule "17 3 * * *" --time-zone "Etc/UTC" \
  --http-method POST \
  --uri "https://run.googleapis.com/v2/projects/${PROJECT_ID}/locations/${REGION}/jobs/educhan-sweep:run" \
  --oauth-service-account-email "$SCHEDULER_SA"
```

03:17 UTC leaves the sweep and its one retry, up to 15 minutes each, time to
finish before 05:00 UTC, when the database's backup window opens and a
verification credential's day ends (section 2.2). The day the sweep runs in has
to end half an hour or more after the latest the sweep and its retry can still
be running, and two hours at most after the scheduled time, so with this retry
and timeout the schedule can move only between 03:00 and 04:00 UTC.
`TestCredentialDaysEndAfterTheSweep` reads `--schedule`, `--max-retries` and
`--task-timeout` from this guide and from `first-deploy.sh`, and fails outside
that. Beyond it, move `credentialDayStart` in `internal/app/verify.go` and the
backup window with the schedule, and ship the three together by re-running
`first-deploy.sh` with its `--schedule` and its `BACKUP_START` edited to match,
which moves the image, the Scheduler job and the backup window in one run;
`make cloud-deploy` moves only the images. Afterwards `gcloud sql instances
describe educhan-db --format='value(settings.backupConfiguration.startTime)'`
should print the new start; a re-run leaves alone an instance whose backups were
turned off (section 2.2). A new `credentialDayStart` splits the credential day
it is deployed in (the root README's [Transaction ids, and the nightly
rewrite](../README.md#transaction-ids-and-the-nightly-rewrite) says what that
dates), so deploy it soon after the later of the old start and the new, once the
`verification issued` lines in the server's log (the command above prints the
latest) show that nobody has verified since the old start. The credentials
issued from the deploy until the next new start share their expiry with no
others, so a later deploy dates them to the fewer hours left in between, for as
long as they are kept. A credential issued on the old revision while the new one
rolls out still gets the old expiry, and is dated with those issued before the
deploy. A start moved earlier can instead go out at any time between that day's
new start and its old one, whether or not anyone has verified, once that night's
sweep on the old schedule, and its retry if it fails, has finished, and with the
deploy over before the old start: the credentials issued before the deploy and
those after it then each span at least a day less the move. A deploy before that
sweep has finished would have it split the new day, or move the Scheduler job
past it and leave that night without one.

A sweep that could not remove a file exits non-zero, so the execution shows as
failed in the console (`gcloud run jobs executions list --job educhan-sweep
--region "$REGION"`). The file's key stays in `media_deletions` and the next run,
or the Job's own retry, tries it again, so a retry is always safe. In the log,
`blobs_missing` above zero means the media settings are wrong; `blob_failures`
means the store refused or was unreachable.

### 2.10 A domain of your own

The `run.app` address works, but the site belongs on its own domain, behind a
global external Application Load Balancer with Cloud Armor in front. Cloud
Run's own domain mapping is not the way: it is Preview, Google calls it not
production-ready, and it is not offered in `asia-south1` at all. The script
builds the load balancer when it is given the domain:

```bash
DOMAIN=educhan.org bash deploy/first-deploy.sh YOUR_PROJECT_ID
```

`DOMAIN` is the bare name, in lower case, with no `https://`. Early on, the
script reserves an address and prints two DNS records: an `A` record for the
domain and one for `www.` the domain (only the first when the domain is itself
a `www.` name). Add them while the rest of the run goes on, and delete any
other `A`, `AAAA` or `CNAME` record on those two names. In Cloudflare that is
**DNS > Records**, with **Proxy status** set to **DNS only**, the grey cloud,
on both. Proxied, the orange cloud, would break three things:

- **Privacy.** A proxied record sends every visitor to Cloudflare, which ends
  TLS and so sees each visitor's address and every request they make, the one
  thing the site says no one keeps. With **DNS only**, Cloudflare answers DNS
  lookups and no visit passes through it. Those lookups come from resolvers,
  an internet provider's or a public one, and Cloudflare keeps about a month
  of statistics on them, the resolver's address included. That address points
  at a reader only where the resolver does: a campus's own, or one a reader
  runs for themselves.
- **The certificate.** Google issues a managed certificate, and later renews
  it, only while the name resolves to the load balancer; proxied, it resolves
  to Cloudflare.
- **The hop count.** Cloudflare would be one more proxy in front, so the
  visitor's address would no longer be where the app looks for it, and Cloud
  Armor would count Cloudflare's machines rather than visitors.

The script checks this itself. On every run with a domain it looks both names
up, as Cloud Shell sees them, and warns about one that does not lead to the
load balancer's address and to no other, which is how a proxied record looks
from outside. It moves visitors to the domain only once the bare name does. On
a machine with no `getent`, which Cloud Shell has, the script cannot look: it
says so, and does not move a site that is still on `run.app`. It warns as well
about an `AAAA` record on either name: at the end of every run and, while the
site is still on `run.app`, before it starts to wait for the domain. Google
issues and renews no certificate for a name that resolves anywhere but the
load balancer, which has no IPv6 address, and a visitor whose network has
IPv6, as many mobile networks do, goes to an `AAAA` record first. A proxied
record shows up in that warning too: Cloudflare answers for it with IPv6
addresses of its own (`2606:4700:…`), which are no record of yours and go when
the record is **DNS only**. On a machine with no `dig`, which Cloud Shell also
has, the script says that it did not look for `AAAA` records.

**A site that waits for its opening day.** Those two records are what opens the
site on its domain, so it can be built first and opened later. Deploy it once
without `DOMAIN`, and close `run.app` before the run with `DOMAIN`:

```bash
gcloud run services update educhan --region asia-south1 \
  --ingress internal-and-cloud-load-balancing
```

Google then answers every visitor with a `404`, and the script leaves it so. The
run builds the load balancer, says to leave the records out until the site may
open, and ends with "educhan is deployed, but did not answer" and a warning that
DNS does not lead to the load balancer. Both are as they should be while the site
waits. On the day, run the script again to ship the latest release, and add the
records after it. The site opens once its certificates are issued. One that has
waited for weeks can have failed for good by then: **Certificates**, below, says
how to see it and what to do.

Two settings in Cloudflare are worth changing once the site answers on the
domain. Raise the TTL of both records from **Auto**, which is five minutes, to
a day: the address does not change, and resolvers then ask Cloudflare less
often. And disable Universal SSL for the zone (**SSL/TLS > Edge
Certificates**): Cloudflare issues a certificate of its own for the name even
while every record is **DNS only**, so a record switched to proxied by mistake
would go on working, through Cloudflare, with nothing to show that it had.
Without that certificate it fails at once. The warning Cloudflare shows there
is about sites it proxies, and it serves nothing of this one.

The load balancer answers on IPv4 only for now, so there is no `AAAA` record
to add. The app counts an IPv6 client by its `/64`, the block of addresses a
subscriber usually holds and can move between
([Flood control](../README.md#flood-control)). Cloud Armor's limit does not:
it counts every address apart, so over IPv6 it would hold only a client that
stays on one address. IPv6 follows as a change of its own, which has to answer
that and check the count of `X-Forwarded-For` entries over IPv6 as well.
Nobody is shut out meanwhile: a network that gives its subscribers IPv6 only,
as many mobile networks do, carries them to IPv4 sites itself. What IPv4 alone
does cost is sharing. Such a network puts many subscribers behind a few IPv4
addresses, so strangers on one network can meet each other's cooldown, as
readers behind one campus address do.

If the zone has any `CAA` record, the domain's set must allow both of the
authorities Google issues these certificates from: add `0 issue "pki.goog"`
and `0 issue "letsencrypt.org"` on the bare name, which covers `www.` too.
With no `CAA` records at all, any authority may issue, and there is nothing to
add. Cloudflare publishes some `CAA` records of its own once a zone has any,
and does not list them, so check what is really published with
`dig +short CAA educhan.org` rather than in the dashboard. Those records of
Cloudflare's can name the same two authorities, and they go when Universal SSL
is disabled (above). So add the two yourself even where `dig` already shows
them, and look again once Universal SSL is off.

What the run builds, all named so a later run finds it again:

| Resource | Name | What it does |
| --- | --- | --- |
| Global address | `educhan-ip` | The IPv4 address the DNS records point at |
| Serverless network endpoint group | `educhan-neg` (in `REGION`) | How the load balancer reaches the Cloud Run service |
| Backend service | `educhan-backend` | `EXTERNAL_MANAGED`, request logging off, the Armor policy attached (unless there is none yet: "Without Cloud Armor", below), and `Strict-Transport-Security: max-age=31536000` on every answer from the service |
| Cloud Armor policy | `educhan-edge` | One rule at priority 1000: more than 3000 requests a minute from one address get `429`. The script makes the rule where the policy has none and leaves one that is there as it stands, so a rule changed by hand stays changed; a run with `EDGE_RATE=n`, from 1 to 1000000, sets every part of the script's rule again, with `n` requests a minute, and takes it out of preview |
| Certificates | `educhan-cert`, `educhan-cert-www` | Google-managed, one per name, so each goes live with its own DNS record |
| SSL policy | `educhan-tls` | `MODERN`, TLS 1.2 and up |
| URL maps | `educhan`, `educhan-http` | Everything goes to the service, except that `www.` is redirected to the bare name and `http://` to `https://`, both with `301` |
| Target proxies | `educhan-https`, `educhan-http` | Hold the certificates and the URL maps |
| Forwarding rules | `educhan-https`, `educhan-http` | Ports 443 and 80 on the address |

All of these belong to Compute Engine, so with a domain the script enables one
API more, `compute.googleapis.com`, which a site on `run.app` alone does not
need.

**Two limits for each address.** The app has a limit of its own ([Flood
control](../README.md#flood-control)). It goes by what a request costs to answer,
so it counts a small file as a tenth of one. Cloud Armor refuses a request before
it reaches the app, but counts every one alike. So its limit is the higher of the
two: a class of 200 that opens the site together, behind one campus address, makes
2,400 requests, and most of them are for small files.

**Nothing here keeps a visitor's address.** A load balancer's request log has an
entry for every request with the visitor's address and the time (section 2.8),
so on every run, not only the first, the script switches the backend's request
logging off again, puts its policy and its `Strict-Transport-Security` header
back, and puts the exclusion of section 2.8 back, enabled and with its filter,
in case any of them was changed by hand. The request logging and the exclusion
are put right before the deploy, so a run that stops further down has still done
both. Any other response header that someone added to the backend is kept. The
Armor rule is the one thing here that a run does not put back: where the rule is
no longer the limit the script made (every request counted by its address, `429`
past the limit, and enforced rather than in preview), the run says so in a note
at the end, and `EDGE_RATE` sets the script's own again. An update may not write
over everything a hand has put on a rule: where something survives it, or Cloud
Armor refuses the update, the run says so, and how to replace the rule. Cloud
Armor, as this policy is built, writes no log entry of its own: what it decides
goes into that same request log, so with the log off it uses the visitor's
address for the count and the address goes into no log. (Adaptive Protection is
a separate switch on the policy, which the script never turns on, and it logs
separately.) The two redirects, from `http://` and from `www.`, are answered by
the URL maps and never reach the backend service, so its logging switch, the
Armor rule and the `Strict-Transport-Security` header do not apply to them;
whatever Google logs of them is the load balancer's
(`resource.type="http_load_balancer"`), which the exclusion keeps out of the
`_Default` bucket. The exclusion also covers Cloud Run's own request log, which
is still written for requests that come through the load balancer.

**Moving visitors from `run.app` to the domain is two updates, in a fixed
order.** The app finds the visitor's address in `X-Forwarded-For` by counting
entries from the right (`EDUCHAN_TRUST_PROXY`, section 4). On `run.app` the
count is one: Cloud Run's front end adds the caller's address. The load balancer
adds two entries, the visitor's address and then its own, so behind it the count
is two. Two is only safe with `run.app` closed: open, a client could send an
`X-Forwarded-For` of its own straight to `run.app` and pick its own
flood-control bucket. One with `run.app` closed is the lesser fault: every
visitor shares the load balancer's bucket, so one person's post holds up
everyone else's for the cooldown, their captcha challenges are counted as one
visitor's, sixty posts sent back by the content rules within a minute
(`EDUCHAN_REFUSAL_LIMIT`) hold up everyone's for the rest of it, and all of them
together can ask for no more than one address may (`EDUCHAN_REQUEST_LIMIT`,
1,200 requests a minute). So the script closes `run.app` first, with
`--ingress internal-and-cloud-load-balancing`, which answers outside requests to
`run.app` with `404` and lets the load balancer's through. It waits, about five
minutes at most, until Cloud Run reports the setting in force and a request from
Cloud Shell to `run.app` is refused, and only then raises the count to two. For
the few minutes in between, visitors share one bucket; at no point can a client
choose its own. A run that stops between the two leaves `run.app` closed with
the count at one, and the next run finishes the move.

A run that stops part of the way, on an error or on Ctrl-C, ends with a few
lines about it wherever it may have left something that should not wait: every
visitor in one bucket, traffic still pinned to an older revision ("Later runs",
below), or a count that went up and that nobody has checked. They say "may",
because `gcloud` asks Cloud Run for a change first and then waits for it, so a
command that failed can still have done its work. Put right whatever stopped the
run, and run the script again. Where the count may have gone up, make the check
below once that next run has gone through: it can find the count at two already,
and then does not ask for it.

Every later run makes the same two checks before it deploys, and the count is
two only where both pass: Cloud Run reports `run.app` closed, and a request
from Cloud Shell to it is refused. A run that cannot confirm that deploys with
the count at one and says why. It then checks the site through the load
balancer and, where the site answers, finishes the move as the first run made
it, raising the count once the closing is confirmed. If it still cannot
confirm it, the run ends with a warning that says what it saw, and this shows
what Cloud Run reports, the setting (`run.googleapis.com/ingress`) and the one
in force (`run.googleapis.com/ingress-status`):

```bash
gcloud run services describe educhan --region asia-south1 --format='yaml(metadata.annotations)'
```

A last request to `run.app` follows each deploy or update that sets the count
to two. If the site answers that one, the run puts the count back to one and
stops there. And a run that finds `run.app` open while the latest revision
counts two, a state the script never leaves but a hand can make, puts the
count back to one before it builds anything.

The script makes the move only once the bare name resolves to the load
balancer and to nowhere else (above), and a request through the load balancer
has been answered over HTTPS, which shows that Google has issued the
certificate and the load balancer is serving it. Until then the site stays on
`run.app`, unchanged. The script waits about 20 minutes at most, printing
where things stand about once a minute; Ctrl-C ends the wait and nothing else,
and the script finishes its closing lines. Google usually issues a certificate
within an hour of its DNS record resolving, and the load balancer can take
half an hour more to start serving it, so on a first run the wait often ends
first. The script then says what it is waiting for. Run it again as soon as
that has happened: from the moment the domain answers until the move, anyone
who reaches the site through it shares one flood-control bucket with everyone
else who does.

The move is also where a browser starts again. What it kept under the
`run.app` address stays there: the poster key, so the same person's later
posts carry a new poster ID; the remembered name, with its tripcode secret;
the answer to the age screen; a verification badge, where verification is on;
and a volunteer moderator's sign-in (section 2.12). None of it follows anyone
to the domain, so move before the site has readers to lose it.

**Certificates.** Google renews each certificate by itself for as long as its
name's record leads to the load balancer. This lists them, with the state of
each and of its name:

```bash
gcloud compute ssl-certificates list --global \
  --format='table(name,managed.status,managed.domainStatus.list())'
```

`ACTIVE` is issued, and the load balancer can take half an hour more to start
serving a certificate that has only just become `ACTIVE`. `PROVISIONING` is
Google still at work, and `PROVISIONING_FAILED` a try that failed and will be
made again; for both, the name's own state says what is in the way.
`FAILED_NOT_VISIBLE` means Google does not see the name resolving to the load
balancer and nowhere else: check its record, that it is **DNS only**, and that
the name has no `AAAA` record. `FAILED_CAA_FORBIDDEN` means a `CAA` record
leaves Google out (above), and `FAILED_CAA_CHECKING` that Google could not
read the zone's `CAA` records at all, which is a fault in the zone's DNS and
not in a record. `FAILED_RATE_LIMITED` means too many certificates were issued
for the domain lately, and passes with time. Two states do not mend by
themselves: `PROVISIONING_FAILED_PERMANENTLY`, which Google does not try
again, and `RENEWAL_FAILED`, where the old certificate goes on serving until
it expires and no new one follows it.

Once the site is on the domain, the script lists any Google-managed
certificate on the load balancer that is not `ACTIVE` at the end of every run,
so a renewal that failed shows there, but only when the script runs. A
certificate lasts 90 days, and Google starts renewing it about a month before
it expires. So where weeks pass between deploys, run the list above about once
a month.

**Replacing a certificate** in either of those two states starts with putting
its name's record right, since nothing is issued until it is. Then a spare
for that name serves beside the failed certificate while a new one is made,
so that the name is never without one. That matters for `RENEWAL_FAILED`,
where the old certificate is still what visitors get. `ACTIVE` is not yet
served (above), so each wait below ends half an hour after the state turns
`ACTIVE`, and a certificate comes off the proxy only then. The lines below
are for a failed `educhan-cert`:

```bash
# 1. A spare for the failed certificate's name, on the proxy beside the two it
#    already holds.
gcloud compute ssl-certificates create educhan-cert-spare --global \
  --domains educhan.org
gcloud compute target-https-proxies update educhan-https --global \
  --ssl-certificates educhan-cert,educhan-cert-www,educhan-cert-spare

# 2. Wait until this says ACTIVE, and then half an hour more.
gcloud compute ssl-certificates describe educhan-cert-spare --global \
  --format='value(managed.status,managed.domainStatus.list())'

# 3. Take the failed certificate off the proxy, delete it, and run the script,
#    which makes it again and leaves the spare where it is.
gcloud compute target-https-proxies update educhan-https --global \
  --ssl-certificates educhan-cert-www,educhan-cert-spare
gcloud compute ssl-certificates delete educhan-cert --global --quiet
bash deploy/first-deploy.sh YOUR_PROJECT_ID

# 4. Once the list above shows them all ACTIVE, and half an hour more has
#    passed, take the spare off the proxy and delete it.
gcloud compute target-https-proxies update educhan-https --global \
  --ssl-certificates educhan-cert,educhan-cert-www
gcloud compute ssl-certificates delete educhan-cert-spare --global --quiet
```

For a failed `educhan-cert-www`, give the spare `--domains www.educhan.org` in
step 1 and exchange the names `educhan-cert` and `educhan-cert-www` in step 3.
If both have failed, give the spare both names (`--domains
educhan.org,www.educhan.org`), which Google issues only once both records are
right, and do step 3 once for each. A `www.` `DOMAIN` has one name and only
`educhan-cert`: give the spare that name alone, leave `educhan-cert-www` out
of every line, and put `DOMAIN=` and the name in front of the script in step
3, as on the first run, because the script finds its load balancer by its own
certificates and that step leaves it none. It goes by what is left instead,
and stops if that serves another name than `DOMAIN`: the URL map, which
redirects `www.` to the bare name only where `DOMAIN` was a bare name, and
otherwise the `www.` names on the certificates the proxy still holds. It stops
as well where neither gives a name, as with a spare made for the wrong one, and
says how to go on. Until step 4 the script notes, at the end of every run, that
the proxy holds a certificate it did not make.

**Later runs** find the load balancer from `educhan-cert`, or from
`educhan-cert-www` while the bare name's certificate is being replaced, and
keep the service behind it, so `DOMAIN` can be left off. A run with a
different `DOMAIN` stops instead (below). The `run.app` address stays enabled:
with this ingress setting it already refuses the internet, which the script
checks on every run, and disabling it as well (`--no-default-url`) would close
nothing more. Where it has been disabled after the move, the script has no
address to check and says so. Disabled before the move, it stops the script,
which moves a site only from a `run.app` address that answers. The other ways
of deploying each treat the two settings differently:

- `make cloud-deploy` only changes the image, so it keeps both, and so does
  going back to an older image with it.
- The long form in section 2.6 sets the count back to `1` and leaves `run.app`
  closed, the lesser fault above. Behind the load balancer, give it
  `EDUCHAN_TRUST_PROXY=2` and add `--ingress internal-and-cloud-load-balancing`.
- `services replace` with `service.yaml` puts ingress back to `all` and the
  count back to `1`. Set both in the file first (it says where), or run the
  script afterwards, which waits for the domain and makes the move again.
- A rollback made in the console, by sending traffic to an older revision,
  brings back that revision's count while the ingress stays as it is now. So
  never send traffic to a revision from the other side of the move: one that
  counts two lets a client choose its own bucket while `run.app` is open, and
  one that counts one puts everyone in the same bucket while it is closed. The
  script does not read a pinned revision's count. It ends any pin it finds,
  after saying so before the build starts, since a run of the script ships its
  checkout. Where the revision that then serves counts two, the run ends by
  asking for the check below once more.
- `first-deploy.sh` from a checkout older than this section knows nothing of
  the load balancer: it sets the count back to `1` and leaves `run.app`
  closed. The current script puts that right on its next run.
- An ingress of `internal`, which only someone's own command sets, takes the
  site offline for everyone. The script stops before it builds or deploys
  anything, and says how to open it again.

**Check the count once it is live**, before the address is given to anyone.
The run that raises the count to two ends by asking for this check, and so does
one that cannot tell whether it raised it, because it ended a pin or could not
read the count that was there. The app writes no address anywhere, so the check
is what flood control does: a second new thread on one board from one address
within 30 seconds is refused with `429`. It needs a second device, a phone or a
laptop on whatever network it has, and a quiet site, since each instance keeps
its own count (section 5) and a quiet site runs one. On that device, open
`https://educhan.org/meta/`, write a new thread and do not post it yet. Then, in
Cloud Shell:

```bash
SITE=https://educhan.org
# Solves one captcha puzzle, as the page does for a visitor. It takes a few
# seconds, and prints nothing where the captcha is off.
answer() { curl -sS "${SITE}/api/captcha" | python3 -c '
import base64, hashlib, json, sys
challenge = json.load(sys.stdin)
p = challenge.get("parameters")
if p:
    nonce, salt = bytes.fromhex(p["nonce"]), bytes.fromhex(p["salt"])
    for n in range(100000):
        key = hashlib.pbkdf2_hmac("sha256", nonce + n.to_bytes(4, "big"), salt, p["cost"]).hex()
        if key.startswith(p["keyPrefix"]):
            break
    solution = {"counter": n, "derivedKey": key, "time": 0}
    print(base64.b64encode(json.dumps({"challenge": challenge, "solution": solution}).encode()).decode())
'; }
post() { curl -sS -w '  HTTP %{http_code}\n' -X POST "${SITE}/api/boards/meta/threads" \
  -H 'Content-Type: application/json' \
  -d '{"subject":"launch check","body":"testing flood control","captcha":"'"$(answer)"'"}' "$@"; }
post                                          # 201, and the new thread's number
post -H 'X-Forwarded-For: 198.51.100.7'       # 429: a header of the client's own changes nothing
```

and, within 30 seconds of the first of those (sooner is surer), post the
thread on the other device.

| First `post` | Second `post` | Other device | What it means |
| --- | --- | --- | --- |
| `201` | `429` | goes through | The count is right |
| `201` | `201` | either | The count is too high: the app read the entry the client wrote, so a client can pick its own bucket |
| `201` | `429` | refused as too quick | The app is not finding the visitor's address, and every visitor shares one bucket |

Whatever the result, delete the test threads before anything else, with each
one's number:

```bash
MOD_KEY="$(gcloud secrets versions access latest --secret=educhan-mod-key)"
curl -sS -X DELETE "${SITE}/api/boards/meta/threads/NUMBER" -H "X-Mod-Key: ${MOD_KEY}"
```

Any other answer to either `post` is another matter, and says what it is. The
second or third row means the count the script sets behind the load balancer is
wrong for this service. That is a fault in `deploy/first-deploy.sh` to report,
not a setting to change, and the site should not be opened to the public as it
stands. Go back to `run.app` meanwhile, with the first block of commands under
"Going back to `run.app`" below, and then either take the load balancer down
with the second block or leave the script alone until it is mended: a run of it
moves visitors behind the load balancer again.

**Cost.** About $25 a month before any traffic, at the list prices of November
2026, and billed around the clock whether or not anyone visits. The forwarding
rules are $0.025 an hour for the first five together (this uses two), about
$18.25 a month. Cloud Armor is $5 a month for the policy and $1 for its rule,
then $0.75 per million requests. The load balancer also charges for the data
it carries, about a cent per GiB in each direction. The certificates, the SSL
policy and the address, while a forwarding rule uses it, cost nothing extra.
Prices move: Google's pricing pages for [Cloud Load
Balancing](https://cloud.google.com/load-balancing/pricing) and [Cloud
Armor](https://cloud.google.com/armor/pricing) have the current ones.

**A Cloud Armor limit of 0.** A billing account still in its free trial can have
no Cloud Armor allowance at all, and the load balancer needs one policy with two
rules. So while there is no load balancer yet, the script reads the project's
limits first, and stops before it makes or deploys anything when
`SECURITY_POLICIES` or `SECURITY_POLICY_RULES` is 0. Activating the full account
is the thing to try. If a limit is still 0 an hour later, ask Google to raise it
on the console's [Quotas page](https://console.cloud.google.com/iam-admin/quotas),
to at least 1 and 2, which can take some days. That page can refuse an account
that has little history, and then [Google's sales
team](https://cloud.google.com/contact) is the one to ask. To look for yourself:

```bash
gcloud compute project-info describe --project PROJECT_ID \
  --flatten='quotas[]' --format='table(quotas.metric,quotas.limit)' |
  grep SECURITY_POLIC
```

The script looks at the limits for the other parts of the load balancer in the
same way. A new project has 10 or more of each, so none of them should ever stop
a run.

A limit that the script could not read shows only later, when the policy fails
with a quota error that names a limit of 0. That run stops with the site deployed
and still at the address it had. The address it reserved for the load balancer
stays reserved, and one that no forwarding rule uses is billed by the hour. A
later run without `DOMAIN` notes it and says how to give it up safely.

**Without Cloud Armor.** Where Google does not raise those limits yet, this
builds everything else:

```bash
ALLOW_NO_ARMOR=1 DOMAIN=educhan.org bash deploy/first-deploy.sh YOUR_PROJECT_ID
```

It takes nothing away: where there is an allowance, the run is the same as one
without it. The runs after it need no `ALLOW_NO_ARMOR`. Each of them reads the
limits again, and the first that finds them above 0 makes the policy with its
rule and attaches it. Until then every run ships its release and ends with a
warning.

What is missing meanwhile is a limit in front of the app on how many requests one
address can make. The app has its own, above, and refuses what goes past it before
it does any work. So one person with a script can hardly slow the site for
everyone else. But what the app refuses has still reached it, and Google bills it
like any other request: about $0.50 for every million, at the prices of December
2026. A script that makes 1,000 a second costs about $2 an hour, and only closing
the site stops that. Neither limit stops a flood from many addresses at once. What
Google's load balancer does by itself, with or without a policy, is absorb attacks
on the network underneath.

Section 2.13 says how to close the site, how to open it again, and how an email can
tell you of a flood in time.

**Moving to another domain** is not a re-run, because the badge, the poster key
and anything else a browser keeps belong to the address it was kept under, and
none of it follows readers to a new one. If that is still what you want, run
both blocks under "Going back to `run.app`" below, the three updates and then
the deletions, and only then run the script with the new `DOMAIN` and add the
DNS records it prints. The address can stay reserved meanwhile, and the new
records then point at the same one; the old domain's records are yours to
delete.

**Going back to `run.app`** is the move in reverse: the count is lowered
first, and only then is `run.app` opened. Run these one at a time, and go on
only once each has gone through:

```bash
REGION=asia-south1
gcloud run services update educhan --region "$REGION" --update-env-vars EDUCHAN_TRUST_PROXY=1
gcloud run services update-traffic educhan --region "$REGION" --to-latest
gcloud run services update educhan --region "$REGION" --ingress all
```

The second is for a service whose traffic is pinned to an older revision, as a
rollback made in the console leaves it. The first does not reach that revision,
which keeps the count it was made with: two, say, which is not safe once
`run.app` is open. So the second ends the rollback, and where there is none it
changes nothing.

That alone brings the site back on `run.app`, but only until the next run of
the script: while either of its certificates exists, the script takes the load
balancer for wanted, rebuilds whatever is missing, and moves visitors behind
it again as soon as the domain answers. Taking the load balancer down for good
means deleting what the script built as well, in this order, and from then on
no `DOMAIN` in front of the script:

```bash
REGION=asia-south1
gcloud compute forwarding-rules delete educhan-https educhan-http --global --quiet
gcloud compute target-https-proxies delete educhan-https --global --quiet
gcloud compute target-http-proxies delete educhan-http --global --quiet
gcloud compute url-maps delete educhan educhan-http --global --quiet
gcloud compute ssl-certificates delete educhan-cert --global --quiet
gcloud compute ssl-certificates delete educhan-cert-www --global --quiet   # not there for a www. DOMAIN
gcloud compute ssl-policies delete educhan-tls --global --quiet
gcloud compute backend-services delete educhan-backend --global --quiet
gcloud compute security-policies delete educhan-edge --global --quiet
gcloud compute network-endpoint-groups delete educhan-neg --region "$REGION" --quiet
```

Last, delete the two DNS records, wait out their TTL, and only then release
the address:

```bash
gcloud compute addresses delete educhan-ip --global --quiet
```

Released while a record still points at it, the address can go to someone
else's project, and the domain's visitors with it. Left reserved with no
forwarding rule using it, it is billed by the hour, and a run of the script
in between notes it and gives the same order.

**Not built here yet:** IPv6 (above), Cloud CDN for `/media/` (it waits for
image uploads), the moderators' `mod.` hostname behind Identity-Aware Proxy
(volunteers sign in at `/mod` on the main host, section 2.12, and all other
moderation uses `EDUCHAN_MOD_KEY` there), and WAF rules, which would refuse
honest posts about SQL or `<script>` until tuned.

### 2.11 Held posts

Two kinds of post wait for a moderator:

- **Held.** The content rules hold a post that may be a threat, a grooming cue or
  encouragement of self-harm. No reader can see it until a moderator approves it
  ([Held posts](../README.md#held-posts)).
- **Reported.** A reader says that a post breaks the rules. It stays up until a
  moderator has decided, unless the reader says that it is about them, which
  hides it at once ([Reports](../README.md#reports)).

So somebody has to read both: every day, and soon after one comes in, because a
threat may be meant for today.

**Reading them.** Both are on the moderators' page, `/mod` on the site, which
works on a phone too. The ones that can least wait come first, each with what the
rules say to do about it. Everybody who reads there needs a sign-in link first,
you as well, and section 2.12 says how to make one. The held ones can also be read
with the moderation key ([the calls](../README.md#moderation-api)).

Nothing is deleted there. A post that is rejected or taken down is hidden, with
its whole thread if it opened one. Any moderator can put it back for 14 days, and
the moderation key can for as long as the post is kept. The nightly sweep
(section 2.9) deletes it once it has been hidden for 180 days ([Removed
posts](../README.md#removed-posts)).

**Any post, by its address.** The page has only the posts that wait, and the ones
that were hidden in the last 14 days. You can act on every post, in Cloud Shell,
with the script that adds the moderators, in an up-to-date checkout. It takes the
post's own address, which is the link on "No. 412" beside the post on the site, and
the link in the post's heading on the moderators' page:

```bash
bash deploy/moderators.sh YOUR_PROJECT_ID hide https://educhan.org/exam/thread/398#p412
bash deploy/moderators.sh YOUR_PROJECT_ID put-back https://educhan.org/exam/thread/398#p412
bash deploy/moderators.sh YOUR_PROJECT_ID hidden
```

`hide` takes a post out of sight, whether it was held or up, and with it the whole
thread if it opened one. `put-back` puts it back, also after the 14 days. `hidden`
shows what each hidden post says, the one that was hidden last at the top.

**A complaint by email.** The contact page, `/contact`, gives an address to write
to, and says how soon each kind of complaint is dealt with. The shortest time is
two hours, so read that mailbox as often as the moderators' page. Act on the post
with the commands above. If the writer names only a board and a number, such as
/exam/ 412, open `https://educhan.org/exam/post/412`: that leads to the post, and
its own address is then in the address bar. A post that was removed by mistake is
among those that `hidden` shows, and `put-back` puts it back.

**If somebody may be in danger now**, call the emergency number before you do
anything else. It is [112](https://112.gov.in/about) in India. For a place in
another country, call the police there. A post in a university community comes with
the number of that campus's own security, on the page and from the script (section
2.14). All of this goes for a writer who says that they will soon end their life as
well. Leave such a post up, because saying how one feels is allowed, and answer it
with the helplines from the site's rules.

**For the police.** Three kinds of post have to be reported in any case, and
straight away: a threat that may be real, a post by somebody who may really be
after a child, and sexual talk with or about somebody under 18.

1. **Mark it.** From then on nothing deletes the post, neither the sweep nor you,
   and nobody can approve it or put it back ([Legal
   holds](../README.md#legal-holds)). A mark hides nothing. So if readers can still
   see the post, the script says that, and how to hide it:

   ```bash
   bash deploy/moderators.sh YOUR_PROJECT_ID mark https://educhan.org/exam/thread/398#p412
   ```

2. **Tell the police** what the post says, its address, and when it was posted.
   `mark` shows all three. In India you can do that at
   [cybercrime.gov.in](https://cybercrime.gov.in), the Home Ministry's site,
   which passes each report to the police of the state concerned. If it is about
   a child, tell the local police yourself as well. In India anybody who knows of
   a sexual offence against a child, or fears one, has to tell them or their
   Special Juvenile Police Unit ([POCSO
   Act](https://www.indiacode.nic.in/bitstream/123456789/2079/1/AA2012-32.pdf),
   section 19).
3. **Never copy the post or take a picture of it**, and open no link in it. It is
   kept where it is, so ask the police how they want to see it. This matters most
   for a post that describes a child sexually: collecting such material is an
   offence in itself in India ([IT
   Act](https://www.indiacode.nic.in/bitstream/123456789/13116/1/it_act_2000_updated.pdf),
   section 67B).

A marked post is no longer on the page. `marked` shows them all, and `unmark` takes
the mark off once the police no longer need a post:

```bash
bash deploy/moderators.sh YOUR_PROJECT_ID marked
bash deploy/moderators.sh YOUR_PROJECT_ID unmark https://educhan.org/exam/thread/398#p412
```

**Somebody's private details**, such as a phone number or an address, need not be
kept for 180 days. Once such a post is hidden, you can delete it for good, with its
whole thread if it opened one. The script shows it once more, and asks first. Only
the database's daily backups have it after that, for about a week. Never do this to
a post that the police may need, because it destroys the only copy:

```bash
bash deploy/moderators.sh YOUR_PROJECT_ID delete https://educhan.org/exam/thread/398#p412
```

**Emails when something waits.** Without them, nothing tells anyone that a post
is held, or that a reader has reported one. To get them, run the script with the
addresses to write to, up to 16, with a comma and no space between them:

```bash
ALERT_EMAILS=YOUR_ADDRESS,THEIR_ADDRESS bash deploy/first-deploy.sh YOUR_PROJECT_ID
```

Run it in Cloud Shell, which has the part of `gcloud` that this needs (`gcloud
beta`). The script makes alert policies in Cloud Monitoring, and a notification
channel for each address, which all of them write to. Two of the policies watch
the service's log:

- **A post is held.** This one goes by the line that a held post leaves.
- **A report is urgent.** This one goes by the line that the site logs when a
  reader says that a post is child abuse or a threat, that somebody may hurt or
  kill themselves, or that the post is about them. A report for any other reason
  brings no email.

The third writes when the site is flooded (section 2.13). Later runs without
`ALERT_EMAILS` leave them all as they are. A run with it sets them again, and the
list it is given is the whole list: an address that is no longer on it gets no
more emails, and its channel is deleted.

The emails come from `alerting-noreply@google.com`. Look in the spam folder for
the first ones, and have a group address accept mail from that sender. These two
say what is waiting, and link to the moderators' page and to this section. They
have none of the post's words, because the log they go by has none. They cannot
say which rule held the post, or what the reader reported it for, either: the site
does not log that. The link to the page is on the domain that the site had in the
last run with `ALERT_EMAILS`, so once that changes (section 2.10), make another
such run.

They do not take the place of looking every day:

- **One email of each kind in five minutes at most**, the shortest wait Google
  allows, and none later for what came in between. So look again five minutes
  after an email came.
- **20 emails of each kind a day at most.** After that nothing comes until Google
  starts its count again, however many posts are held or reported.
- **No reminder.** A post that nobody reads is not mentioned twice.

Give new alerts a few minutes to start, then try both once. This logs a line like
the one that each of them goes by, in a log of its own, and makes no post and no
report. Two emails should come:

```bash
for line in '{"msg":"request","method":"POST","path":"/alert-test","status":202}' \
    '{"msg":"report waiting","urgent":true}'; do
  gcloud logging write educhan-alert-test "$line" \
    --payload-type=json --monitored-resource-type=cloud_run_revision \
    --monitored-resource-labels=project_id=YOUR_PROJECT_ID,service_name=educhan,configuration_name=educhan,revision_name=alert-test,location=asia-south1
done
```

Put a volunteer's address on the list only if they agree to it. They then get
the email about a flood as well, which asks them to tell you at once if they
can't close the site. The script keeps the addresses in this Google Cloud project
alone. One that is taken off the list is deleted with its channel, but the
project's audit log can still show it for 400 days, and that log cannot be
switched off.

To stop the emails, these and the ones about a flood, delete what the script made.
The policies go first, because Google does not delete a channel that a policy
still uses:

```bash
for policy in $(gcloud monitoring policies list --filter='userLabels.educhan=("held-posts" "urgent-reports" "flood")' --format='value(name)'); do
  gcloud monitoring policies delete "$policy" --quiet
done
for channel in $(gcloud beta monitoring channels list --filter='userLabels.educhan="held-posts"' --format='value(name)'); do
  gcloud beta monitoring channels delete "$channel" --quiet
done
```

The alerts cost nothing for now: Google says that it will not charge for them
before 1 September 2027, and lists about $1.50 a month for these three after that
([prices](https://cloud.google.com/products/observability/pricing)).

### 2.12 Volunteer moderators

Volunteers decide the held and the reported posts on a page of their own, `/mod`,
and never get the moderation key ([The moderators'
page](../README.md#the-moderators-page)). They can approve a held post or reject
it, leave a reported one up or take it down, and put back what was hidden in the
last 14 days. They can delete nothing, and their sign-in opens nothing else.

**Adding one.** Ask only adults you trust, and have two at least, so that one
can be away. In Cloud Shell, in an up-to-date checkout:

```bash
bash deploy/moderators.sh YOUR_PROJECT_ID add Asha
```

The script reads the key from Secret Manager and prints a link. Send it where
only that person can read it, because it signs in whoever uses it first. It
works once, in one browser, within a day. For a second device, or once a link
has ended, run the same command again. The name is for you and for the record of
what was decided, so a first name or a nickname will do. Add yourself as well:
the reported posts are listed on the page alone, and it works from your phone,
without the key.

A link and a sign-in are good for one address only. So put the site on its own
domain first (section 2.10): after a move, every volunteer needs a new link.

**What to tell them.** The page says what the rules mean for each kind of post.
The rest has to come from you:

- **Look every day.** Nothing tells them that a post is waiting, unless they
  agree to have their address on the list for the emails (section 2.11).
- **A serious post** is a threat that could be real, one by somebody who may
  really be after a child, or sexual talk with or about somebody under 18. If
  readers can see it, they take it down. If it is held, they leave it where it is.
  Either way they send you the link in its heading at once, and never copy the
  post itself or take a picture of it.
- **How to reach you**, at any hour. If somebody may be in danger now, they do
  not wait for you: they call the emergency number themselves, which is 112 in
  India.
- **They can stop whenever they need to.** These posts can be hard to read.

Section 2.11 says what to do with a post that they tell you about. Let them know
when you have done it. In India the duty to report an offence against a child is
theirs as much as yours.

**Afterwards.** The same script shows who they are and what they decided, and
removes one:

```bash
bash deploy/moderators.sh YOUR_PROJECT_ID list          # who they are, and whether each is signed in
bash deploy/moderators.sh YOUR_PROJECT_ID log           # what was decided and when, by whom, and on which post
bash deploy/moderators.sh YOUR_PROJECT_ID remove Asha   # signs them out everywhere at once
```

Read the log from time to time, and more often while a volunteer is new. The
address beside a post opens it, if readers can see it. One that a volunteer hid
by mistake is on the page, under Removed. The log goes back 180 days, and says
`the key` where somebody used the moderation key instead. Remove a volunteer who
stops. Remove one who loses a device that they were signed in on as well, and
then add them again.

A site that has no domain, and is in another region than `asia-south1`, needs
`REGION=` in front of every command with this script, as `first-deploy.sh` does.

### 2.13 When the site is flooded

Somebody shares a link and a crowd comes, or somebody with a script asks for
pages as fast as they can.

- **One address can hardly slow the site for everyone else.** The app answers 1,200
  requests a minute from each, and refuses the rest before it does any work for
  them ([Flood control](../README.md#flood-control)).
- **A crowd can, and so can a script that uses many addresses.** Every page is then
  slow until they have gone.
- **Both cost money** for as long as they last. Cloud Run's processor time is
  capped (`--max-instances 4`, at about $9 a day). Requests are not, at about $0.50
  for every million, refused ones too, and neither is what the site sends out, at
  about $0.13 a GiB. These are the prices of December 2026.

**An email when it happens.** The run that sets up the email about held posts
(section 2.11) sets up this one too, for the same addresses:

```bash
ALERT_EMAILS=YOUR_ADDRESS,THEIR_ADDRESS bash deploy/first-deploy.sh YOUR_PROJECT_ID
```

It goes by what Cloud Run counts, not by the log. It comes when more than 7,500
requests have reached the app within five minutes, which is 25 a second, or when
more than 1 GiB has gone out within ten. Allow ten minutes from the start of a
flood. The email comes again every hour for as long as the flood goes on, and
gives the command that closes the site.

Do not count on a billing budget for this. Its email can be hours late, and a
budget stops nothing.

**A crowd or a script?** No log holds a visitor's address (section 2.8), so go by
two other things. The first is how many requests the app refused. Each instance
logs that once a minute, so add up the lines of the same minute. In Cloud Shell:

```bash
gcloud logging read 'resource.type="cloud_run_revision" AND resource.labels.service_name="educhan" AND jsonPayload.msg="requests refused"' \
  --project YOUR_PROJECT_ID --freshness=10m --limit=40 --format='value(timestamp,jsonPayload.count)'
```

- **Thousands every minute**: one address, or a few, ask for far more than the app
  gives them. That is a script, or a whole campus behind one address.
- **None, or hardly any**: a crowd, or a script that uses many addresses.

The second thing, what is asked for, tells which of the two it is. This counts the
paths of the latest 2,000 requests that the app did not refuse:

```bash
gcloud logging read 'resource.type="cloud_run_revision" AND resource.labels.service_name="educhan" AND jsonPayload.msg="request"' \
  --project YOUR_PROJECT_ID --freshness=10m --limit=2000 --format='value(jsonPayload.path)' |
  sort | uniq -c | sort -rn | head -20
```

- **A crowd** opens the site in browsers. Each of them asks for `/app.js` and
  `/app.css` when it opens the site, so those are near the top, among many
  different boards and threads.
- **A script** asks for one path over and over, or for every thread in turn by its
  number, and hardly ever for `/app.js`.

**What to do** depends on which it is:

- **For a crowd**, leave the site open. It is slow until they have gone, and
  nothing is lost.
- **For a script that the app refuses**, the site can stay open for as long as you
  are willing to pay. 60,000 refused requests in a minute cost about $2 an hour.
- **If pages no longer load**, or it costs too much, close the site.

To have no more of these emails meanwhile, open the alert in the console, under
Monitoring and then Alerting, and snooze it.

**Closing the site** stops any flood. Google then answers every request with a
`404`, and none of them reaches the app, so nearly all of the cost ends as well.
It takes about a minute, and no post is lost:

```bash
gcloud run services update educhan --project YOUR_PROJECT_ID --region asia-south1 --ingress internal
```

While the site is closed this way, `first-deploy.sh` stops at once and leaves it
closed.

**Opening it again** is the same command with another ending. Take care which: on
a site with a domain, `all` would let visitors go round the load balancer, past
Cloud Armor and with any address they care to claim (section 2.10).

```bash
# a site on a domain of its own
gcloud run services update educhan --project YOUR_PROJECT_ID --region asia-south1 --ingress internal-and-cloud-load-balancing
# a site on its run.app address
gcloud run services update educhan --project YOUR_PROJECT_ID --region asia-south1 --ingress all
```

Try it after an hour or two. If the flood is still there the email comes again,
and you close the site again.

**Against a script that uses many addresses**, lower what each of them may ask for
before you open the site again:

```bash
gcloud run services update educhan --project YOUR_PROJECT_ID --region asia-south1 --update-env-vars EDUCHAN_REQUEST_LIMIT=300
```

Where the site has Cloud Armor (section 2.10), a run of the script with
`EDGE_RATE=300` in front, once the site is open, stops more of the flood before it
reaches the app. Both stay that way through later runs, and both also turn people
away where a campus or a phone network has all of them behind one address. So put
them back when the flood is over, with `EDUCHAN_REQUEST_LIMIT=1200` and
`EDGE_RATE=3000`. Where Google does not allow Cloud Armor yet, ask again.

**What brings no email.** Requests that Cloud Armor or Cloud Run itself turns away
are not counted, because they never reach the app. A script that stays under both
numbers brings none either. It can still cost up to about $30 a day. And nothing
writes to you when the site does not answer at all, so open it yourself now and
then.

No line in the log can try this alert, as one can for held posts. To see its email
once, on an open site, set the threshold of its first condition to 1 in the
console, open the site a few times, and wait ten minutes. A run with
`ALERT_EMAILS` then puts the number back, as it does with anything else that was
changed there by hand. The numbers are in `first-deploy.sh` (`when_flooded`), for a
site that has grown out of them.

### 2.14 University communities

A board for one university, such as @MIT at `/u/mit/`, that anyone can post in
([University communities](../README.md#university-communities)). A new site has
ten that could be opened and shows none of them. `deploy/communities.sh` opens
them, closes them and takes them away. In Cloud Shell, in an up-to-date checkout:

```bash
bash deploy/communities.sh YOUR_PROJECT_ID list         # which there can be, how each is set, and who to ring there
bash deploy/communities.sh YOUR_PROJECT_ID open mit     # anyone can read it and post in it
bash deploy/communities.sh YOUR_PROJECT_ID close mit    # it can be read, and takes no posts
bash deploy/communities.sh YOUR_PROJECT_ID off mit      # nobody can find it
```

`all` in place of a name is one more switch, over every community at once. It
starts as off, so opening the first one takes two commands: one for the
community, and `open all`. Both switches have to say open, so `open all` opens
only those that you have opened yourself.

**When something goes wrong**, this takes every community away at once. Nothing is
deleted, and moderators can still decide about the posts there:

```bash
bash deploy/communities.sh YOUR_PROJECT_ID off all
```

**Before you open the first one:**

- **Have the part about communities in the site's child safety assessment
  finished, and approve it.** People at a university can be found in person, by
  readers who may be 13, so an assessment of the topic boards does not cover
  this.
- **Wait for the content rules made for communities**: posts about a person,
  threats against a campus, and meeting somebody who may be under 18. They are not
  built yet. Until they are, a community has only the checks every board has.
- **Add communities to the privacy policy and the contact page**, in the release
  that brings those content rules. `/privacy` and `/contact` are plain documents,
  so they can't follow the switch as the Rules and the FAQ do.
- **Have two moderators who look every morning and evening**, and the emails about
  held posts and urgent reports switched on (section 2.11).
- **Ring the number of its campus security**, from the country you are in. `list`
  prints it. You need to reach a person, at any hour. Look it up on the
  university's own site as well: the numbers were taken from there in December
  2026, except IIT Bombay's, which came from a page of its students and needs
  checking the most. They are in `internal/app/communities.go`, and a wrong one
  is put right there, in a new release.
- **Tell your moderators** what the number is for. Every held or reported post
  from a community shows it. Where somebody could be in danger, they ring it
  before they do anything else, and then tell you.
- **Start with a few**, and add more once you know how much there is to read.

**Search engines** are asked to leave the communities out. `search on` lets them
in, and `search off` keeps them out again. Pages that they have listed by then
can stay listed for weeks.

A site that has no domain, and is in another region than `asia-south1`, needs
`REGION=` in front of each of these commands, as `first-deploy.sh` does.

---

## 3. How the Cloud SQL connection works

Cloud Run mounts the instance's Unix socket at `/cloudsql/<connection name>`
whenever `--add-cloudsql-instances` (or the `run.googleapis.com/cloudsql-instances`
annotation) names it. `pgx` connects to a socket when the connection string's
`host` is a path, so no proxy process and no code change is involved:

```
postgres://educhan:PASSWORD@/educhan?host=/cloudsql/PROJECT:REGION:INSTANCE&sslmode=disable
```

`sslmode=disable` is correct here — the socket is local to the sandbox and Cloud
Run encrypts the hop to the instance itself. If the password contains characters
that would need percent-encoding, use the keyword/value form instead, which `pgx`
accepts just as well and needs no escaping:

```
user=educhan password=PASSWORD dbname=educhan host=/cloudsql/PROJECT:REGION:INSTANCE
```

Everywhere else — a VM, a laptop, another cloud — run the [Cloud SQL Auth
Proxy](https://cloud.google.com/sql/docs/postgres/sql-proxy) and point
`DATABASE_URL` at the local port it opens, which is the same TCP connection
string as any other PostgreSQL:

```bash
cloud-sql-proxy "$CLOUDSQL_INSTANCE" --port 5432 &
export DATABASE_URL='postgres://educhan:PASSWORD@localhost:5432/educhan?sslmode=disable'
```

Each container keeps its own `pgxpool`, capped by `EDUCHAN_DB_MAX_CONNS` (default
`3`; it overrides any `pool_max_conns` in the connection string). Total usage is
that cap times the number of running instances, and it has to fit what the tier
allows. The budget for `db-f1-micro`, which allows 25 connections with a few
reserved for Cloud SQL's own superuser:

| Use | Connections |
| --- | --- |
| Service: `maxScale` 4 × `EDUCHAN_DB_MAX_CONNS` 3 | 12 |
| A rollout's new revision starting while the old one drains | up to 12 more briefly, usually far fewer |
| The archive sweeper Job (section 2.9), or any one-off Cloud Run Job, at the same cap | 3 |
| You in Cloud SQL Studio or `psql` | 1–2 |

Raising either `maxScale` or the pool size means doing this sum again, or
moving to a dedicated-core tier, which allows far more connections.

---

## 4. Environment variables

The full table lives in the [README](../README.md#configuration). These are the
ones whose value differs between a development machine and Cloud Run:

| Variable | Local (`make run`) | Cloud Run | Notes |
| --- | --- | --- | --- |
| `PORT` | unset | injected | Cloud Run's contract. Used as the listen port when `EDUCHAN_ADDR` is unset |
| `EDUCHAN_ADDR` | `:8080` (default) | leave unset | Setting it overrides `PORT`, which breaks Cloud Run's health checking |
| `DATABASE_URL` | `postgres://educhan:educhan@localhost:5432/educhan?sslmode=disable` | from Secret Manager | The default matches `make db-up`. Unix-socket form on Cloud Run; see section 3 |
| `EDUCHAN_MEDIA_BACKEND` | `local` | `gcs` | Where attachments live. `local` on Cloud Run means they do not outlive the container |
| `EDUCHAN_UPLOAD_DIR` | `./data/uploads` | unused | Only read by the `local` backend |
| `EDUCHAN_GCS_BUCKET` | unused | the media bucket | Required by the `gcs` backend; the service account needs `roles/storage.objectAdmin` on it (section 2.3) |
| `EDUCHAN_GCS_PREFIX` | unused | `media` | Optional key prefix, so the bucket can hold other things too |
| `EDUCHAN_POSTER_ID_SALT` | random per process | from Secret Manager | Set it locally too, or poster IDs change on every restart. Must be stable across instances and revisions |
| `EDUCHAN_MOD_KEY` | unset; export a throwaway | from Secret Manager | Unset means every moderation endpoint answers `403` |
| `EDUCHAN_CAPTCHA_SECRET` | unset unless testing the captcha | from Secret Manager | Unset switches the captcha off; one under 32 bytes stops the server from starting. The same on every instance (section 2.4) |
| `EDUCHAN_VERIFY_SECRET` | unset unless testing verification | **unset** | Institutional verification. Unset switches it off; rotating it revokes every badge. Left off on Cloud Run until a mail `Sender` exists — see below |
| `EDUCHAN_TRUST_PROXY` | `0` | `1`, or `2` behind the load balancer | How many entries at the end of `X-Forwarded-For` Google wrote. On `run.app`, Cloud Run's front end appends one, the caller's address. The load balancer of section 2.10 appends two, the visitor's address and then its own. Raised only after `run.app` is closed, and lowered before it opens again (section 2.10) |
| `EDUCHAN_LOG_FORMAT` | `text` (default) | `json` | JSON is what Cloud Logging parses into structured fields |
| `EDUCHAN_THREAD_COOLDOWN` / `_POST_` / `_UPLOAD_` / `_REPORT_` | `30` / `5` / `15` / `5` | same | Seconds; `0` disables one |
| `EDUCHAN_REQUEST_LIMIT` | `1200` (default) | same | Requests a minute that one address can make of one instance, reading included ([Flood control](../README.md#flood-control)); `0` switches the limit off. Section 2.13 says when to lower it |
| `EDUCHAN_MAX_UPLOAD_BYTES` | `8388608` | `8388608` | Cloud Run's own request limit is 32 MiB |
| `EDUCHAN_DB_MAX_CONNS` | `3` (default) | `3` | Connection pool cap per instance; times `maxScale` it must fit the Cloud SQL tier (section 3) |
| `EDUCHAN_UPLOADS_ENABLED` | `1` when testing images | **`false`** | Off refuses image posts with `403`. Keep it off until images are stripped of metadata and scanned |
| `EDUCHAN_MAIL_DEV` | `1` when testing verification | **unset** | Allows the development sender. Never on Cloud Run, where stdout is Cloud Logging |

`EDUCHAN_TRUST_PROXY` is the one worth getting right. It counts entries from
the right-hand end of `X-Forwarded-For`, and a value higher than the real chain
lets a client pick its own rate-limit bucket by sending an `X-Forwarded-For` of
its own. Poster IDs mostly no longer depend on it: they come from the browser's
poster key, and only a post sent without one (a script, say) falls back to the
client address. On `run.app` it is one. Behind the load balancer of section
2.10 it is two, since that one proxy writes two entries, and `first-deploy.sh`
raises it only once `run.app` is closed. A CDN or another proxy in front would
add more.

---

## 5. Limitations

**Media is served through the process, not from the bucket.** Every image and
thumbnail is streamed by the container on `/media/original/…` and
`/media/thumb/…`, which is what keeps the bucket private and the URLs, headers,
and range handling identical on both backends. The cost is that attachment
traffic uses container CPU and egress, and that a popular thread's images are
fetched from Cloud Storage on every cache miss rather than by the client
directly. Signed URLs would remove that hop — `/media/…` would answer `302` with
a short-lived URL instead of the bytes — and are the obvious next optimisation,
along with a CDN in front. Neither is built; both are additive, because the
storage layout and the object metadata already suit them: object names are
stable, and each object carries the same immutable `Cache-Control` the handler
sets today. Until then, keep an eye on egress if traffic grows.

**Uploads do not survive an instance on the `local` backend.** That is what
`EDUCHAN_MEDIA_BACKEND=gcs` is for, and the configuration above sets it. Leave the
backend at `local` on Cloud Run and `EDUCHAN_UPLOAD_DIR` can only point at `/tmp`,
which is per-instance and in-memory: it is discarded when the container stops, it
counts against the memory limit, and an image uploaded to one instance answers
`404` from another. Use `local` there only for a throwaway demo, and pin
`--max-instances 1` if you do.

**Flood control is per instance.** `cooldownLimiter` (the cooldowns) and
`refusalBudget` (`EDUCHAN_REFUSAL_LIMIT`) in `internal/app/ratelimit.go`, and
`requestLimiter` (`EDUCHAN_REQUEST_LIMIT`) in `internal/app/requestlimit.go`, hold
their state in process memory, so with N instances a client gets up to N times
each allowance. Moving them to shared storage — Memorystore, or a table — means
replacing those three types, which nothing else depends on. The verification code
cooldown rides on the first, so it is per instance too, and so is the count of
captcha challenges per address (`captchaMeter` in `internal/app/captcha.go`).
Spent captcha answers are not: they are in the database, so an answer works once
whichever instance takes it.

**Institutional verification has no mail sender yet.** `EDUCHAN_VERIFY_SECRET` is
left unset in `service.yaml`, which switches the feature off, and it should stay
that way here until `internal/mailer` grows a real `Sender` for a dedicated
transactional mail provider.
Setting it anyway makes the server refuse to start unless `EDUCHAN_MAIL_DEV=1`
is also set, which it must not be here.
The development sender prints the code *and the address it was sent to* to
stdout, and on Cloud Run stdout is Cloud Logging — which would write into a log
sink exactly the thing the feature promises never to store. Enabling it is one
new `Sender` plus the commented-out secret block in `service.yaml`.

**Everything else is already stateless.** Boards, threads, posts, and attachment
metadata live in PostgreSQL, and the migrations are embedded in the binary and
guarded by an advisory lock, so instances can start in any order and any number.

**The image is larger than it was.** The Cloud Storage client brings a sizeable
dependency tree with it: the stripped static binary goes from about 11 MB to
about 33 MB, and the image grows by the same amount. It is paid once at deploy
time and does not affect request latency, but it does lengthen a cold pull —
`run.googleapis.com/startup-cpu-boost` is already set in `service.yaml`, and
keeping `minScale` above zero avoids the pull on a cold start altogether if the
extra cost is worth it to you.

**Builds are submitted by hand.** `cloudbuild.yaml` is run by `make cloud-build`
from a checkout, not by a Cloud Build trigger watching the repository, so nothing
builds or deploys on a push. GitHub Actions (`.github/workflows/ci.yml`) still
runs the tests on every push and does not build the image. Adding a trigger is a
console or `gcloud builds triggers create` change and needs no edit to this
config, beyond letting `$SHORT_SHA` supply `_TAG` — see section 2.5.

**Not covered here:** Cloud Build triggers and CD, Cloud CDN, Cloud Armor
rules beyond section 2.10's flood limit, and backups beyond Cloud SQL's
automatic ones.

---

## 6. How the storage backend is chosen

Nothing in the handlers or the SQL touches the filesystem. `internal/media.Store`
is the only route to blob storage:

```go
type Store interface {
	Put(ctx context.Context, key, contentType string, r io.Reader) error
	Get(ctx context.Context, key string) (io.ReadSeekCloser, Object, error)
	Delete(ctx context.Context, key string) error
}
```

Two implementations satisfy it — `LocalStore` in `internal/media/local.go` and
`GCSStore` in `internal/media/gcs.go` — and `newMediaStore` in
`internal/app/app.go` is the single place either is constructed, from
`EDUCHAN_MEDIA_BACKEND`. Nothing above the interface knows which one answered:
no handler, no query, no column, and no URL.

Keys are the reason the swap is this cheap. They were already slash-separated,
relative, and validated by `CleanKey`, which is exactly the shape of an object
name, so `originals/meta/2026/08/{random}.jpg` addresses a file on disk and an
object in a bucket without translation. `GCSStore` applies the same validation
even though a flat namespace could not be escaped by a `..`, so that a key stays
portable: a bucket can be synced to a directory and back.

`internal/media/conformance_test.go` is what keeps the two honest. It is one
suite — round trips, content types, missing keys, traversal rejection, both
renditions written and removed, cleanup after a partial write, and serving
through `http.ServeContent` including range requests — run against each backend
in turn. `internal/app/media_backend_test.go` then runs the whole attachment
story end to end, through the real routes, over both. Both use an in-process
Cloud Storage emulator, so they need no credentials, no network, and no
container, and nothing skips for want of them.

Credentials are Application Default Credentials and nothing else: the attached
service account on Cloud Run, `GOOGLE_APPLICATION_CREDENTIALS` locally. There is
no setting that takes a key file, and none belongs in the image or the
repository.

**Not covered by this backend:** signed URLs and direct-to-bucket resumable
uploads, CDN configuration, RAW image and video support, and lifecycle or
cold-storage tiering. Object names are stable and prefixed, so a lifecycle rule
can be added later without touching the application.
