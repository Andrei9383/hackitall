#!/bin/bash
# Sunday seat (frozen build: tag sunday-final = main 733dc62).
#   ./sunday.sh check            -> latency + clock + which strategy auto would pick (safe, no bids)
#   ./sunday.sh run              -> the real loop: one fresh process per game, restarts on crash
# Needs:  SERVER=https://...  and the team key in ~/spice.key (one line, nothing else).
# Params for the next round: edit NEXT below or copy another file over bot/params/next.json between rounds.
set -u
cd "$(dirname "$0")/bot"
SERVER="${SERVER:?set SERVER=https://their-server}"
KEY_FILE="${KEY_FILE:-$HOME/spice.key}"
[ -s "$KEY_FILE" ] || { echo "missing key file $KEY_FILE"; exit 1; }
[ -f params/next.json ] || cp params/vortex-c174.json params/next.json
AWAKE=""; command -v caffeinate >/dev/null && AWAKE="caffeinate -is"; command -v systemd-inhibit >/dev/null && AWAKE="systemd-inhibit --what=sleep:idle"
[ -x ./spicebot ] || go build -o spicebot ./cmd/bot || exit 1
case "${1:-}" in
  check)
    ./spicebot --server "$SERVER" --api-key "$(cat "$KEY_FILE")" --strategy auto --params params/next.json --check ;;
  run)
    n=${ROUND:-1}
    while true; do
      mkdir -p ../rounds/r$n
      echo "$(date +%T) round $n: params $(cksum < params/next.json | cut -d" " -f1) -> rounds/r$n" | tee -a ../rounds/r$n/bot.out
      $AWAKE ./spicebot --server "$SERVER" --api-key "$(cat "$KEY_FILE")" --strategy auto \
        --params params/next.json --log-dir ../rounds/r$n 2>&1 | tee -a ../rounds/r$n/bot.out
      rc=${PIPESTATUS[0]}
      if [ "$rc" -eq 0 ]; then echo "$(date +%T) round $n finished"; n=$((n+1)); else echo "$(date +%T) bot exited $rc: restarting into the same round folder"; fi
      sleep 2
    done ;;
  *) echo "usage: SERVER=https://... ./sunday.sh check|run" ;;
esac
