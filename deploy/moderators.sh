#!/usr/bin/env bash
# The volunteer moderators of a deployed educhan, from Cloud Shell: add one, see
# who they are, remove one, and read what was decided.
#
#   bash deploy/moderators.sh PROJECT_ID add NAME
#   bash deploy/moderators.sh PROJECT_ID list
#   bash deploy/moderators.sh PROJECT_ID remove NAME
#   bash deploy/moderators.sh PROJECT_ID log
#
# A volunteer gets a link, never the moderation key. The link opens a page with
# the posts that wait for a moderator, held or reported by a reader. There they
# decide about each one, can put back what was removed in the last 14 days, and
# can do nothing else (deploy/README.md section 2.12).
#
# The script reads the key from Secret Manager and asks the site, at the address
# visitors use: a link and a sign-in are good for the host they were made on and
# no other. That is the domain first-deploy.sh put the site on or, without one,
# the service's run.app address, which it looks for in REGION (asia-south1
# unless that is set).
#
# The key and a link let in whoever has them. So they go from program to program
# through pipes, never as an argument, which any process on the machine can read,
# nor as <<<, which some versions of bash put in a file.
set -euo pipefail

usage() {
  printf '%s\n' >&2 \
    'usage: bash deploy/moderators.sh PROJECT_ID add NAME      a link that signs NAME in' \
    '       bash deploy/moderators.sh PROJECT_ID list          who the moderators are' \
    '       bash deploy/moderators.sh PROJECT_ID remove NAME   sign NAME out for good' \
    '       bash deploy/moderators.sh PROJECT_ID log           what was decided, and by whom'
  exit 2
}

PROJECT_ID="${1:-}"
ACTION="${2:-}"
# All the rest, so that a name of two words needs no quotes.
NAME="${*:3}"
REGION="${REGION:-asia-south1}"
[[ -n "$PROJECT_ID" ]] || usage
case "$ACTION" in
  add | remove) [[ -n "$NAME" ]] || usage ;;
  list | log) [[ -z "$NAME" ]] || usage ;;
  *) usage ;;
esac

die() {
  printf '%s\n' "$@" >&2
  exit 1
}

# What turns a name into a request, and an answer into lines to read. The answer
# comes in on stdin.
IFS= read -r -d '' PROGRAM <<'PY' || true
import datetime, json, os, re, sys

# As the bytes that were typed, whatever language the shell is set to.
task, site, name = (os.fsencode(arg).decode() for arg in sys.argv[1:4])
sys.stdout.reconfigure(encoding="utf-8")
sys.stderr.reconfigure(encoding="utf-8")


def when(text, form):
    # The shell's own time, which is UTC in Cloud Shell.
    text = re.sub(r"\.\d+", "", text).replace("Z", "+00:00")
    return datetime.datetime.fromisoformat(text).astimezone().strftime(form)


def table(rows):
    widths = [max(map(len, column)) for column in zip(*rows)]
    for row in rows:
        print("  ".join(cell.ljust(width) for cell, width in zip(row, widths)).rstrip())


def add(answer):
    who = answer["name"]
    if answer["new"]:
        print(f"{who} is now a moderator.")
        print("Send them this link, where nobody else can read it:")
    else:
        print(f"{who} was a moderator already.")
        print("This is a new link for them. An older one that was never used no longer works:")
    print(f"\n  {answer['link']}\n")
    print(f"It signs in one browser, once, and ends on {when(answer['expires_at'], '%d %b %Y at %H:%M %Z')}.")
    print("Whoever uses it first is signed in as them. It is not shown again: for another")
    print("device, or once it has ended, run the same command again.\n")
    if answer["new"]:
        print("deploy/README.md section 2.12 says what to tell a new moderator.")
    else:
        print(f"If you meant somebody else called {who}, add them under another name.")


def state(mod):
    browsers, link = mod["browsers"], mod["link_waiting"]
    if not browsers:
        return "has a link they have not used" if link else "cannot sign in: add them again for a new link"
    signed_in = f"signed in on {browsers} browser" + ("s" if browsers > 1 else "")
    return signed_in + (", and has a link they have not used" if link else "")


def list_(answer):
    mods = answer["moderators"]
    if not mods:
        print("There are no moderators yet.")
    else:
        table([(mod["name"], "added " + when(mod["added_at"], "%d %b %Y"), state(mod)) for mod in mods])


def find(answer):
    mods = {mod["name"]: mod["id"] for mod in answer["moderators"]}
    wanted = " ".join(name.split())
    for same in (lambda a, b: a == b, lambda a, b: a.lower() == b.lower()):
        found = [who for who in mods if same(who, wanted)]
        if len(found) == 1:
            print(mods[found[0]], found[0])
            return
    known = ", ".join(mods) or "nobody yet"
    sys.exit(f'No moderator is called "{wanted}". The moderators are: {known}.')


def log(answer):
    actions = answer["actions"]
    if not actions:
        print("Nothing has been decided in the last 180 days.")
        return
    rows = []
    for a in actions:
        board = re.sub("^u-", "u/", a["board"])
        rows.append((when(a["at"], "%Y-%m-%d %H:%M %Z"), a["by"] or "the key", a["action"].replace("_", " "),
                     f"{site}/{board}/thread/{a['thread_no']}#p{a['post_no']}"))
    table(rows)
    if answer["total"] > len(actions):
        print(f"\nThese are the newest {len(actions)} of {answer['total']}.")


def error(answer):
    print(answer["error"])


if task == "request":
    print(json.dumps({"name": name}))
else:
    try:
        {"add": add, "list": list_, "find": find, "log": log, "error": error}[task](json.load(sys.stdin))
    except (KeyError, TypeError, ValueError):
        sys.exit(f"{site} gave an answer that is not educhan's.")
PY
program() { python3 -I -c "$PROGRAM" "$1" "$SITE" "$NAME"; }

NO_ADDRESS="Could not find out the site's address (the error is above)."
SITE=""
APIS="$(gcloud services list --enabled --project="$PROJECT_ID" --format='value(config.name)' </dev/null)" ||
  die "$NO_ADDRESS"
if [[ $'\n'"$APIS"$'\n' == *$'\n'compute.googleapis.com$'\n'* ]]; then
  # Each certificate with the name it is for. While the site's own is being
  # replaced (section 2.10), the www. one still says which domain that is.
  # Without the setting, gcloud takes a list that Google refuses for an empty one.
  CERTIFICATES="$(CLOUDSDK_COMPUTE_ALLOW_PARTIAL_ERROR=false \
    gcloud compute ssl-certificates list --global --project="$PROJECT_ID" \
    --format='value(name,managed.domains.list())' </dev/null)" || die "$NO_ADDRESS"
  SITE="$(awk '
    $1 == "educhan-cert" { split($2, names, ","); own = names[1] }
    $1 == "educhan-cert-www" { split($2, names, ","); www = names[1]; sub(/^www[.]/, "", www) }
    END { if (own != "") print "https://" own; else if (www != "") print "https://" www }' <<<"$CERTIFICATES")"
fi
if [[ -z "$SITE" ]]; then
  SITE="$(gcloud run services describe educhan --region="$REGION" --project="$PROJECT_ID" \
    --format='value(status.url)' </dev/null)" || die "$NO_ADDRESS"
fi

KEY="$(gcloud secrets versions access latest --secret=educhan-mod-key --project="$PROJECT_ID" </dev/null)" ||
  die "Could not read the moderation key, the secret educhan-mod-key in project ${PROJECT_ID}" \
    "(the error is above)."

# ask PATH [CURL OPTION...] sends the site one request with the key, and leaves
# the answer in ANSWER and its status in STATUS.
ask() {
  local path="$1"
  shift
  ANSWER="$(printf 'X-Mod-Key: %s\n' "$KEY" |
    curl -sS --max-time 60 -H @- -w '\n%{http_code}' "$@" "${SITE}${path}")" ||
    die "${SITE} did not answer (the error is above)."
  STATUS="${ANSWER##*$'\n'}"
  ANSWER="${ANSWER%$'\n'*}"
}

# answered stops the script unless the last request was granted.
answered() {
  local reason
  case "$STATUS" in
    200 | 201) return ;;
    403) die "The site did not take the moderation key. If it was changed in Secret Manager, run" \
      "deploy/first-deploy.sh again, which gives the site the new one." ;;
    404) die "${SITE} has no page for moderators: it runs an older release than this script." \
      "Ship the newest, and then try again:" "" \
      "  git pull && bash deploy/first-deploy.sh ${PROJECT_ID}" ;;
  esac
  reason="$(printf '%s' "$ANSWER" | program error 2>/dev/null)" || reason="no reason given"
  die "${SITE} answered ${STATUS}: ${reason}"
}

case "$ACTION" in
  add)
    REQUEST="$(program request)"
    ask /api/moderators -H 'Content-Type: application/json' -d "$REQUEST"
    ;;
  list) ask /api/moderators ;;
  log) ask /api/moderators/actions ;;
  remove)
    ask /api/moderators
    answered
    FOUND="$(printf '%s' "$ANSWER" | program find)"
    ask "/api/moderators/${FOUND%% *}" -X DELETE
    # 404 is somebody else having removed them since.
    [[ "$STATUS" == 404 ]] || answered
    echo "${FOUND#* } is no longer a moderator, and is signed out everywhere."
    echo "What they decided stays in the log for 180 days."
    exit
    ;;
esac
answered
printf '%s' "$ANSWER" | program "$ACTION"
