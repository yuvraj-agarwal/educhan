#!/usr/bin/env bash
# The university communities of a deployed educhan, such as @MIT, from Cloud Shell:
# see which there can be, open one, close one to new posts, or take one away.
#
#   bash deploy/communities.sh PROJECT_ID list
#   bash deploy/communities.sh PROJECT_ID open NAME     or all
#   bash deploy/communities.sh PROJECT_ID close NAME    or all
#   bash deploy/communities.sh PROJECT_ID off NAME      or all
#   bash deploy/communities.sh PROJECT_ID search on     or off
#
# Every change holds at once, with no new release. "all" is one switch over all of
# them: a community is open only while its own switch and that one both say so, and
# "off all" is the quickest way to take every one of them away. A new site has them
# all off. Before one is opened there is more to do than this (deploy/README.md
# section 2.14).
#
# deploy/site.sh finds the site and reads the key.
set -euo pipefail

usage() {
  printf '%s\n' >&2 \
    'usage: bash deploy/communities.sh PROJECT_ID list         which there can be, and how each one is set' \
    '       bash deploy/communities.sh PROJECT_ID open NAME    anyone can read it and post in it' \
    '       bash deploy/communities.sh PROJECT_ID close NAME   it can be read, and takes no posts' \
    '       bash deploy/communities.sh PROJECT_ID off NAME     nobody can find it' \
    '       bash deploy/communities.sh PROJECT_ID search on    search engines may list them, or off' \
    '' \
    'NAME is one from the list, such as mit, or all.'
  exit 2
}

PROJECT_ID="${1:-}"
ACTION="${2:-}"
NAME="${3:-}"
NAME="${NAME#@}"
REGION="${REGION:-asia-south1}"
[[ -n "$PROJECT_ID" && $# -le 3 ]] || usage
case "$ACTION" in
  open | close | off) [[ -n "$NAME" ]] || usage ;;
  search) [[ "$NAME" == on || "$NAME" == off ]] || usage ;;
  list) [[ -z "$NAME" ]] || usage ;;
  *) usage ;;
esac

# What turns an action into a request, and an answer into lines to read. The answer
# comes in on stdin, and "again" is how to run this script once more.
IFS= read -r -d '' PROGRAM <<'PY' || true
import json, os, sys

task, site, name, again = (os.fsencode(arg).decode() for arg in sys.argv[1:5])
sys.stdout.reconfigure(encoding="utf-8")
sys.stderr.reconfigure(encoding="utf-8")

STATES = {"open": "open", "closed": "closed to new posts", "off": "off"}


def table(rows):
    widths = [max(map(len, column)) for column in zip(*rows)]
    for row in rows:
        print("  ".join(cell.ljust(width) for cell, width in zip(row, widths)).rstrip())


def list_(answer):
    everything, communities = answer["state"], answer["communities"]
    print(f"{site}/")
    print(f"  All of them: {STATES[everything]}")
    print(f"  Search engines: {'may list them' if answer['indexed'] else 'are asked to leave them out'}\n")
    rows = []
    for c in communities:
        state = STATES[c["now"]]
        if c["now"] != c["state"]:
            state += f" (its own switch: {STATES[c['state']]})"
        rows.append((f"@{c['name']}", c["full_name"], state, f"{c['security']['name']}, {c['security']['phone']}"))
    table(rows)
    waiting = [c for c in communities if c["state"] == "open"]
    if everything == "off" and waiting:
        print("\nNobody can find any of them while the switch for all of them is off. To turn it on:")
        print(f"  {again} open all")


def find(answer):
    known = [c["name"] for c in answer["communities"]]
    if name.lower() not in known:
        sys.exit(f'There can be no community called "{name}". The checked list has: {", ".join(known)}.')
    print(name.lower())


def error(answer):
    print(answer["error"])


try:
    {"list": list_, "find": find, "error": error}[task](json.load(sys.stdin))
except (KeyError, TypeError, ValueError):
    sys.exit(f"{site} gave an answer that is not educhan's.")
PY
program() { python3 -I -c "$PROGRAM" "$1" "$SITE" "$NAME" "${RUN} deploy/communities.sh ${PROJECT_ID}"; }

WITHOUT_IT="has no university communities"
HERE="${BASH_SOURCE[0]%/*}"
[[ "$HERE" != "${BASH_SOURCE[0]}" ]] || HERE=.
# shellcheck source=deploy/site.sh
source "${HERE}/site.sh"

# change PATH SETTING VALUE sets one switch. The answer lists them all.
change() { ask "$1" -X PATCH -H 'Content-Type: application/json' -d "{\"$2\":$3}"; }

case "$ACTION" in
  open) STATE='"open"' ;;
  close) STATE='"closed"' ;;
  off) STATE='"off"' ;;
esac
case "$ACTION" in
  list) ask /api/communities ;;
  search) if [[ "$NAME" == on ]]; then change /api/communities indexed true; else change /api/communities indexed false; fi ;;
  *)
    if [[ "$NAME" == all ]]; then
      change /api/communities state "$STATE"
    else
      ask /api/communities
      answered
      FOUND="$(printf '%s' "$ANSWER" | program find)"
      change "/api/communities/${FOUND}" state "$STATE"
    fi
    ;;
esac
answered
printf '%s' "$ANSWER" | program list
