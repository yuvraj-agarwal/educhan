#!/usr/bin/env bash
# The volunteer moderators of a deployed educhan, from Cloud Shell: add one, see
# who they are, remove one, and read what was decided. And what only whoever runs
# the site can do about a post.
#
#   bash deploy/moderators.sh PROJECT_ID add NAME
#   bash deploy/moderators.sh PROJECT_ID list
#   bash deploy/moderators.sh PROJECT_ID remove NAME
#   bash deploy/moderators.sh PROJECT_ID log
#
#   bash deploy/moderators.sh PROJECT_ID hide ADDRESS
#   bash deploy/moderators.sh PROJECT_ID put-back ADDRESS
#   bash deploy/moderators.sh PROJECT_ID hidden
#   bash deploy/moderators.sh PROJECT_ID mark ADDRESS
#   bash deploy/moderators.sh PROJECT_ID unmark ADDRESS
#   bash deploy/moderators.sh PROJECT_ID marked
#   bash deploy/moderators.sh PROJECT_ID delete ADDRESS
#
# A volunteer gets a link, never the moderation key. The link opens a page with
# the posts that wait for a moderator, held or reported by a reader. There they
# decide about each one, can put back what was removed in the last 14 days, and
# can do nothing else (deploy/README.md section 2.12).
#
# ADDRESS is a post's own, such as https://educhan.org/exam/thread/398#p412. The
# script can hide that post, put it back for as long as it is kept, mark it so that
# nothing deletes it while the police may need it, and delete one that is hidden
# for good (section 2.11).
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
    'usage: bash deploy/moderators.sh PROJECT_ID add NAME          a link that signs NAME in' \
    '       bash deploy/moderators.sh PROJECT_ID list              who the moderators are' \
    '       bash deploy/moderators.sh PROJECT_ID remove NAME       sign NAME out for good' \
    '       bash deploy/moderators.sh PROJECT_ID log               what was decided, and by whom' \
    '' \
    '       bash deploy/moderators.sh PROJECT_ID hide ADDRESS      take a post out of sight' \
    '       bash deploy/moderators.sh PROJECT_ID put-back ADDRESS  put a hidden post back' \
    '       bash deploy/moderators.sh PROJECT_ID hidden            read the hidden posts' \
    '       bash deploy/moderators.sh PROJECT_ID mark ADDRESS      keep a post for the police' \
    '       bash deploy/moderators.sh PROJECT_ID unmark ADDRESS    take that mark off' \
    '       bash deploy/moderators.sh PROJECT_ID marked            read the marked posts' \
    '       bash deploy/moderators.sh PROJECT_ID delete ADDRESS    delete a hidden post for good' \
    '' \
    "ADDRESS is a post's own, such as https://educhan.org/exam/thread/398#p412"
  exit 2
}

PROJECT_ID="${1:-}"
ACTION="${2:-}"
# All the rest, so that a name of two words needs no quotes. For a post it is the
# post's address.
NAME="${*:3}"
REGION="${REGION:-asia-south1}"
# How to run another script of this folder, for the same region.
RUN=bash
[[ "$REGION" == asia-south1 ]] || RUN="REGION=${REGION} bash"
# What the site's API calls the post, and the host that the address is on.
POST=""
HOST=""

# read_address takes a post's address apart. An institution's board is called
# u-NAME and has its pages at /u/NAME/. Anything that is only like an address is
# refused, because a number cut short is somebody else's post.
read_address() {
  local LC_ALL=C
  local address='^(https?://)?([^/]+)/((u/)?([a-z0-9]+(-[a-z0-9]+)*)/thread/([1-9][0-9]{0,17})#p([1-9][0-9]{0,17}))$'
  if [[ ! "$NAME" =~ $address ]]; then
    printf '%s\n' >&2 \
      "That is no post's address: ${NAME}" \
      "One looks like https://educhan.org/exam/thread/398#p412, with #p and the post's own" \
      'number at the end. To get it, copy the link on "No. 412" on the site, or the one in' \
      "the post's heading on the moderators' page."
    exit 2
  fi
  HOST="${BASH_REMATCH[2],,}"
  NAME="${BASH_REMATCH[3]}"
  POST="/api/boards/${BASH_REMATCH[4]:+u-}${BASH_REMATCH[5]}/threads/${BASH_REMATCH[7]}/posts/${BASH_REMATCH[8]}"
}

[[ -n "$PROJECT_ID" ]] || usage
case "$ACTION" in
  add | remove | hide | put-back | mark | unmark | delete) [[ -n "$NAME" ]] || usage ;;
  list | log | hidden | marked) [[ -z "$NAME" ]] || usage ;;
  *) usage ;;
esac
case "$ACTION" in
  hide | put-back | mark | unmark | delete) read_address ;;
esac

die() {
  printf '%s\n' "$@" >&2
  exit 1
}

# What turns a name into a request, and an answer into lines to read. The answer
# comes in on stdin. "about" is the moderator's name or the post's address, and
# "again" how to run this script once more.
IFS= read -r -d '' PROGRAM <<'PY' || true
import datetime, json, os, re, sys, textwrap, unicodedata

# As the bytes that were typed, whatever language the shell is set to.
task, site, about, again = (os.fsencode(arg).decode() for arg in sys.argv[1:5])
sys.stdout.reconfigure(encoding="utf-8")
sys.stderr.reconfigure(encoding="utf-8")


def when(text, form):
    # The shell's own time, which is UTC in Cloud Shell.
    text = re.sub(r"\.\d+", "", text).replace("Z", "+00:00")
    return datetime.datetime.fromisoformat(text).astimezone().strftime(form)


def address(board, thread, post):
    return f"{site}/{re.sub('^u-', 'u/', board)}/thread/{thread}#p{post}"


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
    wanted = " ".join(about.split())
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
        rows.append((when(a["at"], "%Y-%m-%d %H:%M %Z"), a["by"] or "the key", a["action"].replace("_", " "),
                     address(a["board"], a["thread_no"], a["post_no"])))
    table(rows)
    if answer["total"] > len(actions):
        print(f"\nThese are the newest {len(actions)} of {answer['total']}.")


def command(action, address=""):
    return f"  {again} {action} {address}".rstrip()


def plain(text):
    # A stranger wrote this, and in a terminal a control character can move about,
    # wipe the screen or give an order. So each one is spelt out.
    return "".join(repr(c)[1:-1] if unicodedata.category(c) == "Cc" else c for c in text.expandtabs(4))


def show(post):
    marked, hidden = post.get("legal_hold_since"), post.get("removed_at")
    own = address(post["board"], post["thread_no"], post["no"])
    who = post["name"], post["tripcode"], post["badge"] and f"Verified: {post['badge']}", f"ID: {post['poster_id']}"
    print(own)
    print(f"  posted on {when(post['created_at'], '%d %b %Y at %H:%M:%S %Z')} by {plain(', '.join(filter(None, who)))}")
    if marked:
        print(f"  marked on {when(marked, '%d %b %Y')}")
    elif hidden:
        print(f"  hidden on {when(hidden, '%d %b %Y')}, and deleted after {when(post['deleted_after'], '%d %b %Y')}")
        if post["thread_expired"]:
            print("  It cannot be put back, because its thread has left the archive.")
    if post["attachment"]:
        print("  with a picture, which is not shown here")
    if post["subject"]:
        print(f"  subject: {plain(post['subject'])}")
    # A mark in front of every line, so that none passes for one of this script's.
    for line in post["body"].split("\n"):
        for part in textwrap.wrap(plain(line), 76, drop_whitespace=False, break_on_hyphens=False) or [""]:
            print(f"  | {part}".rstrip())
    if marked and (post["held_reason"] or post["thread_hidden"] or post["thread_expired"]):
        print("  No reader can see it.")
    elif marked:
        print(f"  Readers can still see it. To hide it:\n{command('hide', own)}")


def list_posts(answer, none, which):
    posts, total = answer["posts"], answer["total"]
    if not posts:
        print(none)
    for i, post in enumerate(posts):
        print(end="\n" if i else "")
        show(post)
    if total > len(posts):
        print(f"\nThese are the {which} {len(posts)} of {total}.")


def hidden(answer):
    list_posts(answer, "No post is hidden, apart from any that are marked for the police.", "newest")


def marked(answer):
    list_posts(answer, "No post is marked for the police.", "first")


def find_post(answer):
    for post in answer["posts"]:
        if address(post["board"], post["thread_no"], post["no"]) == about:
            return post


ON_HOLD = "post is under a legal hold"


def hide(answer):
    # The site hides a marked post too, and refuses one that is out of sight.
    if answer.get("error") in (ON_HOLD, "post is already removed"):
        print(f"It was out of sight already: {about}")
    elif answer["removed"]:
        whole = re.search(r"/(\d+)#p\1$", about)
        print(f"Hidden: {about}")
        print("No reader can see it now" + (", nor the whole thread that it opened." if whole else "."))


def hidden_until(answer):
    if find_post(answer):
        print("It is marked for the police, so nothing deletes it and nobody can put it back until you")
        print(f"take the mark off:\n\n{command('unmark', about)}")
    else:
        print("Any moderator can put it back for 14 days, on the moderators' page, and you for as")
        print(f"long as it is kept, which is 180 days:\n\n{command('put-back', about)}")


def put_back(answer):
    if answer.get("error") == ON_HOLD:
        sys.exit(f"It is marked for the police, so it stays as it is: {about}\n"
                 f"Once they no longer need it, take the mark off first:\n\n{command('unmark', about)}")
    if answer.get("error") == "post is not removed":
        sys.exit(f"It is not hidden, so there is nothing to put back: {about}\n"
                 f"A post that waits for a decision is on the moderators' page, {site}/mod.")
    if answer["put_back"]:
        print(f"Put back: {about}")
        print("Readers can see it again, unless its whole thread is hidden.")


def mark(answer):
    if answer["legal_hold"]:
        print(f"Marked for the police: {about}")
        print("Until you take the mark off, nothing deletes it, neither the nightly sweep nor you.\n")


def evidence(answer):
    post = find_post(answer)
    if not post:
        sys.exit(f"It is not among the first {len(answer['posts'])} marked posts, which are all that the site lists.")
    show(post)
    print("\nTell the police where it is, when it was posted and what it says, but never copy it")
    print("or take a picture of it. deploy/README.md section 2.11 has the steps.")


def unmark(answer):
    if not answer["legal_hold"]:
        print(f"Not marked for the police any more: {about}")
        print("If it is hidden, the nightly sweep deletes it once it has been so for 180 days, which")
        print("can be tonight.")


def unmarked(answer):
    if find_post(answer):
        sys.exit(f"It is marked for the police, so it stays: {about}\n"
                 f"Nothing was deleted. All the marked posts:\n\n{command('marked')}")


def confirm(answer):
    post = find_post(answer)
    if not post:
        listed = len(answer["posts"])
        why = "It is not hidden, and only a hidden post can be deleted"
        if answer["total"] > listed:
            why = f"It is not among the newest {listed} hidden posts, and only those can be deleted"
        sys.exit(f"{why}: {about}\n"
                 f"Nothing was deleted. Hide it first, which can be undone:\n\n{command('hide', about)}")
    show(post)
    if post["is_op"]:
        replies = post["replies"]
        print(f"\nThe whole thread goes with it, with {replies} {'reply' if replies == 1 else 'replies'}.")
    print("\nThis deletes it for good, and cannot be undone. If the police may need it, mark it")
    print(f"instead:\n\n{command('mark', about)}\n")
    print("Type yes to delete it: ", end="", flush=True)


def delete(answer):
    if answer.get("error") == ON_HOLD:
        sys.exit(f"It, or another post in its thread, is marked for the police, so it stays: {about}\n"
                 f"Nothing was deleted. All the marked posts:\n\n{command('marked')}")
    if answer["post_no"]:
        print(f"Deleted: {about}")
        print("The database's daily backups still have it, for about a week.")


def error(answer):
    print(answer["error"])


if task == "request":
    print(json.dumps({"name": about}))
else:
    try:
        {"add": add, "list": list_, "find": find, "log": log, "error": error,
         "hide": hide, "hidden-until": hidden_until, "put-back": put_back, "hidden": hidden, "mark": mark,
         "evidence": evidence, "unmark": unmark, "marked": marked, "unmarked": unmarked, "confirm": confirm,
         "delete": delete}[task](json.load(sys.stdin))
    except (AttributeError, KeyError, TypeError, ValueError):
        sys.exit(f"{site} gave an answer that is not educhan's.")
PY
program() { python3 -I -c "$PROGRAM" "$1" "$SITE" "$NAME" "${RUN} deploy/moderators.sh ${PROJECT_ID}"; }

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
if [[ -n "$POST" ]]; then
  # The key goes to this project's site alone, and so does what is asked of it.
  if [[ "$HOST" != "${SITE#*://}" && "$HOST" != "www.${SITE#*://}" ]]; then
    die "That post is on ${HOST}, and the site of this project is ${SITE}."
  fi
  NAME="${SITE}/${NAME}"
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

# answered stops the script unless the last request was granted, or refused with
# the status EXPECTED, of which "program" then says why.
EXPECTED=""
answered() {
  local reason
  case "$STATUS" in
    200 | 201 | "$EXPECTED") return ;;
    403) die "The site did not take the moderation key. If it was changed in Secret Manager, run" \
      "deploy/first-deploy.sh again, which gives the site the new one." ;;
  esac
  reason="$(printf '%s' "$ANSWER" | program error 2>/dev/null)" || reason=""
  case "${STATUS} ${reason}" in
    # A route, or a list, that came later than the release that the site runs.
    "404 unknown endpoint" | "400 reason must be one of "*)
      die "${SITE} runs an older release than this script. Ship the newest, and then try again:" "" \
        "  git pull && ${RUN} deploy/first-deploy.sh ${PROJECT_ID}" ;;
    "404 not found")
      [[ "$ACTION" != put-back ]] ||
        die "There is no such post, or its thread has left the archive, and then nothing in it can be" \
          "put back: ${NAME}"
      die "There is no such post: ${NAME}" ;;
    "404 ") die "${SITE} answered 404, which is not educhan's: the site is closed, or not there" \
      "(deploy/README.md section 2.13 says how to open it again)." ;;
  esac
  die "${SITE} answered ${STATUS}: ${reason:-no reason given}"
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
  hide)
    ask "${POST}/remove" -X POST
    EXPECTED=409
    answered
    printf '%s' "$ANSWER" | program hide
    EXPECTED=""
    ask /api/legal-holds
    ACTION=hidden-until
    ;;
  put-back)
    ask "${POST}/put-back" -X POST
    EXPECTED=409
    ;;
  hidden) ask '/api/held?reason=removed' ;;
  mark)
    ask "${POST}/legal-hold" -X POST
    answered
    printf '%s' "$ANSWER" | program mark
    ask /api/legal-holds
    ACTION=evidence
    ;;
  unmark) ask "${POST}/legal-hold" -X DELETE ;;
  marked) ask /api/legal-holds ;;
  delete)
    # Only a hidden post is deleted, and its words are read once more before that.
    # One that is marked is on the other list alone.
    ask /api/legal-holds
    answered
    printf '%s' "$ANSWER" | program unmarked
    ask '/api/held?reason=removed'
    answered
    printf '%s' "$ANSWER" | program confirm
    if ! IFS= read -r TYPED || [[ "$TYPED" != yes ]]; then
      die "" "Nothing was deleted."
    fi
    echo
    ask "$POST" -X DELETE
    EXPECTED=409
    ;;
esac
answered
printf '%s' "$ANSWER" | program "$ACTION"
