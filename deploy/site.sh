# What the scripts that ask a deployed educhan for something share: sourced by
# deploy/moderators.sh and deploy/communities.sh, and nothing to run by itself.
#
# It finds the site at the address visitors use: the domain first-deploy.sh put it
# on or, without one, the service's run.app address, which it looks for in REGION
# (asia-south1 unless that is set). And it reads the moderation key from Secret
# Manager. The key lets in whoever has it. So it goes from program to program
# through pipes, never as an argument, which any process on the machine can read,
# nor as <<<, which some versions of bash put in a file.
#
# The script that sources it has set PROJECT_ID, REGION, and WITHOUT_IT, which is
# what to say of a site too old to know the requests, and has a function program,
# whose "error" prints the reason in an answer on its stdin. It can set NOT_THERE,
# which is what to say when the site has no such thing as the request names.
# shellcheck shell=bash

die() {
  printf '%s\n' "$@" >&2
  exit 1
}

# How to run another script of this folder, for the same region.
RUN=bash
[[ "$REGION" == asia-south1 ]] || RUN="REGION=${REGION} bash"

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

# answered stops the script unless the last request was granted, or refused with
# the status EXPECTED, of which the script then says why.
EXPECTED=""
NOT_THERE=""
answered() {
  local reason
  case "$STATUS" in
    200 | 201 | "$EXPECTED") return ;;
    403) die "The site did not take the moderation key. If it was changed in Secret Manager, run" \
      "deploy/first-deploy.sh again, which gives the site the new one." ;;
  esac
  reason="$(printf '%s' "$ANSWER" | program error 2>/dev/null)" || reason=""
  case "${STATUS} ${reason}" in
    # A request, or a list, that came later than the release that the site runs.
    "404 unknown endpoint" | "400 reason must be one of "*)
      die "${SITE} ${WITHOUT_IT}: it runs an older release than this script." \
        "Ship the newest, and then try again:" "" \
        "  git pull && ${RUN} deploy/first-deploy.sh ${PROJECT_ID}" ;;
    "404 not found") [[ -z "$NOT_THERE" ]] || die "$NOT_THERE" ;;
    "404 ") die "${SITE} answered 404, which is not educhan's: the site is closed, or not there" \
      "(deploy/README.md section 2.13 says how to open it again)." ;;
  esac
  die "${SITE} answered ${STATUS}: ${reason:-no reason given}"
}
