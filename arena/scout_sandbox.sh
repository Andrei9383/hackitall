#!/usr/bin/env bash
# Run the scout against a scrimmage server in a locked-down container (card #116 part 3).
#
#   SCOUT_KEY=<scrimmage team key> arena/scout_sandbox.sh --url https://their-server [scout flags...]
#   SCOUT_KEY=<spectator key>      arena/scout_sandbox.sh --url https://their-server --spectator
#
# The container gets: the static scout binary and CA certs (bot/cmd/scout/Dockerfile), a read-only root, no
# capabilities, no privilege escalation, user nobody (65534), 64 pids, 256 MB, 1 CPU, and ONE writable mount:
# the log directory (default arena/house-logs, gitignored). No repo, no home directory, no environment except
# SCOUT_KEY. Logs land in $SCOUT_LOG_DIR/house-<time>.jsonl; then: scoutreport --log <file> > report.md
# Image and container are named "house" (card #126); SCOUT_NAME sets the container name (default house-<time>).
#
# NOTE: on macOS (Docker Desktop / OrbStack) a container can still reach whatever the host can reach,
# including our Tailscale network (the lab at 100.87.235.60). The container limits what a compromised scout
# could do to this machine; it does not hide the network. Strongest option: build the static binary
# (bot/cmd/scout/Dockerfile or the go build line in team/reports/2026-12-05-scout-kit.md) and run it on a
# separate machine or a fresh VM with no repo, no lab credentials and no Tailscale.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${SCOUT_KEY:?set SCOUT_KEY to the scrimmage key (never our Sunday key)}"
IMAGE="${SCOUT_IMAGE:-house:local}"
LOG_DIR="${SCOUT_LOG_DIR:-arena/house-logs}"
mkdir -p "$LOG_DIR"
chmod 0777 "$LOG_DIR" # the container writes as nobody
if [[ "${SCOUT_NO_BUILD:-}" == "" ]]; then
  docker build -q -f bot/cmd/scout/Dockerfile -t "$IMAGE" bot >/dev/null
fi
NET=()
if [[ -n "${SCOUT_NETWORK:-}" ]]; then NET=(--network "$SCOUT_NETWORK"); fi
NAME="${SCOUT_NAME:-house-$(date +%Y%m%d-%H%M%S)}"
exec docker run --rm --read-only --name "$NAME" \
  --cap-drop ALL --security-opt no-new-privileges \
  --user 65534:65534 --pids-limit 64 --memory 256m --cpus 1 \
  --env SCOUT_KEY \
  --mount "type=bind,source=$(cd "$LOG_DIR" && pwd),target=/logs" \
  --workdir /logs \
  ${NET[@]+"${NET[@]}"} \
  "$IMAGE" --log "/logs/house-$(date +%Y%m%d-%H%M%S).jsonl" "$@"
