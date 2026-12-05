#!/usr/bin/env bash
# Launch N seats in someone else's game, one sandboxed container and one log per seat (card #126).
#
#   arena/scout_seats.sh --url https://their-server --seats ~/seats.txt [house flags for every seat...]
#   arena/scout_seats.sh --local --seats arena/seats-local.example [--url http://localhost:8080]
#
# Seats file: one seat per line; lines starting with '#' are comments, blank lines are skipped:
#   <api key> <strategy> <display name, spaces allowed> [params-file.json]
# strategy: decoy, bargain, creeper, dumper-window, cornerer-window, prober (bot/cmd/scout/strategies.go).
# The last word is a params file only if it ends in .json (relative to the seats file's directory). The key
# file holds secrets: keep it outside the repo (arena/seats*.txt and *.seats are gitignored anyway).
#
# Every seat starts at once, so start the script while the room is still in LOBBY: display names can only be set
# there (a late seat plays without its name and logs why). Each seat gets its own seed (1, 2, ...), container
# name house-<stamp>-<n> and log $SCOUT_LOG_DIR/house-<stamp>-<n>.jsonl (default arena/house-logs, gitignored).
# Ctrl-C stops every seat. Afterwards: scoutreport --log <all the seat logs, comma-separated> > report.md
#
# Default: each seat runs through arena/scout_sandbox.sh (read-only container, no capabilities, user nobody,
# one writable mount). --local runs the plain binary instead, for rehearsals against the local server.
set -euo pipefail
cd "$(dirname "$0")/.."
URL="" SEATS="" LOCAL=0
EXTRA=()
while [[ $# -gt 0 ]]; do
  case "$1" in
    --url) URL="$2"; shift 2 ;;
    --seats) SEATS="$2"; shift 2 ;;
    --local) LOCAL=1; shift ;;
    *) EXTRA+=("$1"); shift ;;
  esac
done
[[ -n "$SEATS" && -f "$SEATS" ]] || { echo "need --seats FILE" >&2; exit 2; }
if [[ -z "$URL" ]]; then
  if [[ $LOCAL == 1 ]]; then URL="http://localhost:8080"; else echo "need --url" >&2; exit 2; fi
fi
LOG_DIR="${SCOUT_LOG_DIR:-arena/house-logs}"
mkdir -p "$LOG_DIR"
chmod 0777 "$LOG_DIR" # the containers write as nobody
LOG_DIR="$(cd "$LOG_DIR" && pwd)"
SEATS_DIR="$(cd "$(dirname "$SEATS")" && pwd)"
STAMP="$(date +%Y%m%d-%H%M%S)"

if [[ $LOCAL == 1 ]]; then
  BIN="$(mktemp -d)/house"
  (cd bot && go build -o "$BIN" ./cmd/scout)
else
  docker build -q -f bot/cmd/scout/Dockerfile -t "${SCOUT_IMAGE:-house:local}" bot >/dev/null
fi

PIDS=() LOGS=()
trap 'kill "${PIDS[@]}" 2>/dev/null || true' INT TERM
n=0
while IFS= read -r line || [[ -n "$line" ]]; do
  [[ "$line" =~ ^[[:space:]]*# ]] && continue # comment lines only: a display name may contain '#'
  read -r key strat rest <<<"$line" || true
  [[ -z "${key:-}" ]] && continue
  [[ -n "${strat:-}" && -n "${rest:-}" ]] || { echo "seat line needs: key strategy display-name [params.json]" >&2; exit 2; }
  params=""
  last="${rest##* }"
  if [[ "$last" == *.json && "$last" != "$rest" ]]; then
    pf="$last"; [[ "$pf" = /* ]] || pf="$SEATS_DIR/$pf"
    params="$(cat "$pf")"
    rest="${rest% *}"
  fi
  name="$(echo "$rest" | sed -e 's/^ *//' -e 's/ *$//' -e 's/^"//' -e 's/"$//')"
  n=$((n + 1))
  log="house-$STAMP-$n.jsonl"
  args=(--url "$URL" --strategy "$strat" --display-name "$name" --seed "$n")
  [[ -n "$params" ]] && args+=(--params "$params")
  args+=(${EXTRA[@]+"${EXTRA[@]}"})
  if [[ $LOCAL == 1 ]]; then
    SCOUT_KEY="$key" "$BIN" "${args[@]}" --log "$LOG_DIR/$log" >"$LOG_DIR/house-$STAMP-$n.out" 2>&1 &
  else
    SCOUT_KEY="$key" SCOUT_NAME="house-$STAMP-$n" SCOUT_LOG_DIR="$LOG_DIR" SCOUT_NO_BUILD=1 \
      arena/scout_sandbox.sh "${args[@]}" --log "/logs/$log" >"$LOG_DIR/house-$STAMP-$n.out" 2>&1 &
  fi
  PIDS+=($!)
  LOGS+=("$LOG_DIR/$log")
  echo "seat $n: $strat as \"$name\" -> $LOG_DIR/$log"
done <"$SEATS"
[[ $n -gt 0 ]] || { echo "no seat in $SEATS" >&2; exit 2; }
status=0
for p in "${PIDS[@]}"; do wait "$p" || status=$?; done
echo "logs: $(IFS=,; echo "${LOGS[*]}")"
echo "report: (cd bot && go run ./cmd/scoutreport --log $(IFS=,; echo "${LOGS[*]}")) > report.md"
exit $status
