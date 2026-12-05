#!/usr/bin/env bash
# Ablation of spice at T=500 (card #115): spice default vs spice with ONE component switched off, plus all off.
#
#   team/pitch/run-ablation.sh <card>          submit every run on <card> (commit and push bot/params/ablation first)
#   python3 team/pitch/ablation.py <card>      when they are done: tables (team/pitch/ablation.md) and charts (PNG)
#
# Every run is one gauntlet A/B (arena/gauntlet.py): us = spice (main's defaults), baseline = spice with the
# off-file, the same 128 games in each room (control room + a Sunday-like "diverse" room), preset finals, map
# visible, game length hidden, seeds 31000+ (nothing was tuned on them). A component's worth is the paired change
# of TOTAL score (sum spice - sum off) / sum off with its 95 % interval over games (team/reports/2026-12-05-noise-floor.md).
# Rerun on the Sunday release candidate (#94) with a new card number: the off-files are params, the code is main's.
set -euo pipefail
card=${1:?usage: run-ablation.sh <card>}
offs="auction-v2-off snipe-tail-off guard-off slot-discipline-off polish-off reputation-off pricing-v2-off
      supply-v2-off supply-tactics-off premiums-off premswitch-off all-off"
base=$(for f in $offs; do printf 'spice@bot/params/ablation/%s.json,' "$f"; done)
base=${base%,}
gauntlet="python3 arena/gauntlet.py --us spice --ticks 500 --games 128 --rooms diverse --seed 31000"

# 1. every component, finals40 and likely maps (24 runs)
lab submit "$card" --run league --cmd "$gauntlet" --grid baseline="$base" --grid suite=finals40,likely

# 2. the two network components under a bad network (jitter 150 ms, clock skew +-200 ms): at the league's default
#    network (jitter 10 ms) the tail-aware snipe lead never fires
lab submit "$card" --run league --cmd "$gauntlet --suite finals40 --jitter 150 --clock-skew 200" \
  --grid baseline=spice@bot/params/ablation/snipe-tail-off.json,spice@bot/params/ablation/auction-v2-off.json

# 3. spice in one field with the rival ports and the strongest zoo bots (20 houses, 128 games per suite)
field="spice:1+barbell:1+rusher-spice:1+rusher:1+covaliu:2+gta67-v2:2+ra7van:2+vanilla-gemini-v3:2+vanilla-opus-v3:2"
field="$field+vanilla-gemini-v2:2+vanilla-opus-v2:2+sniper:1+whale:1"
lab submit "$card" --run league \
  --cmd "python3 arena/gorun.py league --game-lines 300 --map-visible --preset finals --ticks 500 --games 128 --seed 31500" \
  --grid lineup="$field" --grid suite=finals40,likely
