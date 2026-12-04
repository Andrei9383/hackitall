#!/bin/sh
# Refresh spicerush/ from the organizers' repo (they may push fixes during the event). Review the diff, then commit.
#   arena/sync_upstream.sh            latest main
#   arena/sync_upstream.sh <commit>
set -eu
cd "$(dirname "$0")/.."
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
git clone -q https://github.com/lmarsanu/SpiceRush "$tmp/src"
[ $# -gt 0 ] && git -C "$tmp/src" checkout -q "$1"
rsync -a --delete --exclude .git --exclude UPSTREAM "$tmp/src/" spicerush/
echo "https://github.com/lmarsanu/SpiceRush @ $(git -C "$tmp/src" rev-parse HEAD)" > spicerush/UPSTREAM
git status --short spicerush | head -20
echo "If game-server changed, the arena rebuilds the server on its next run (cached by source hash)."
echo "If docs/slides changed, regenerate docs/slides-en.md and update the lab Library (see README.md)."
