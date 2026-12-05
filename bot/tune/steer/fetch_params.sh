#!/bin/sh
# Save a finished tune run's TUNED_PARAMS line as bot/tune/steer/params/<name>.json (card #123).
#   tune/steer/fetch_params.sh 7492 rusher-decoy-s1
set -e
dir=$(dirname "$0")
mkdir -p "$dir/params"
line=$(lab logs "$1" | grep '^TUNED_PARAMS ' | tail -1)
[ -n "$line" ] || { echo "run $1: no TUNED_PARAMS line (still running or failed?)" >&2; exit 1; }
echo "${line#TUNED_PARAMS }" | python3 -m json.tool --sort-keys > "$dir/params/$2.json"
echo "wrote $dir/params/$2.json"
