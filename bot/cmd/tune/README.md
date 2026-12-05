# tune — parameter search for spice

`python3 arena/gorun.py tune …` (or `lab submit <card> --run tune --grid …`; every `--grid name=value` becomes
`--name value`). Paths are relative to `bot/` (where the lab runs it); `bot/…` from the repo root works too.
Flags: `--help`.

- **Objective** (higher is better): over a fixed list of episodes (map × room of opponents × settings),
  `0.7 × mean(r) + 0.3 × mean of the worst 10 % of r − DNQ rate`, with `r` = our score / best rival's score.
  Every candidate meets the same episodes (paired), so the search is deterministic for a seed.
- **Rooms**
  - `--rooms default` (the default): generated scenarios × rooms built from every registered strategy.
  - `--rooms finals`: the finals as we believe them (team/brief.md): the **finals40** suite (40 stores, 20 houses)
    × opponent mixes × presets × game lengths, **game length never told**. 30 rooms, `--list-rooms` prints them:

    | axis | values (episode weight) |
    |---|---|
    | opponents (19) | `mixed15` = card #33's benchmark field (`bench.py MIXED15`, one spice seat is us) (3) · `shark` = whale 5, sniper 5, filler 5, vanilla-gemini 4 (1.5) · `h2h-gemini2` = 9 spice + 10 vanilla-gemini-v2 (1.5) · `h2h-opus2` = 9 spice + 10 vanilla-opus-v2 (1.5) · `selfplay` = 19 spice (1) |
    | preset | `finals` = SEQUENTIAL, 10 s rounds, 2 s ticks, max 2 stores, 100,000 start (2) · `arena` = 2 s rounds, 200 ms ticks, as arena/arena.py (1) |
    | T (ticks) | 50 (1) · 200 (1) · 500 (2) |

  - `--room room.json`: a Room or a list: `{"name", "mix": {"strategy[@params.json]": weight}` or
    `"lineup": "strategy[@params.json]:count+…"`, `"preset": "finals|arena"`, `"suite": "finals40"` (or `"map"`),
    `"config": {game settings}`, `"houses"`, `"ticks": [..]`, `"hideTicks"`, `"mapVisible"`, `"weight"}`.
    On Sunday: write the room we observed in round 1.
- **Search space**: `--space tune/space-spice.json` (the default): `{"dims": [{"name", "min", "max", "kind":
  float|int|bool, "why"}]}`, names = JSON fields of `spice.Params`. **New Params fields (#19/#21: winProbBase,
  priceMarkup, lossDecay, lead params…) are tuned by adding a dim to the file**, no code. Before the search starts
  every dim is tried at min, inside and max through spice's own parser: an unknown field, a typo in a dim, a
  box spice refuses, or `float` on an integer field stops the run at once with the culprit's name.
- **Search**: diagonal evolution strategy over the space, starting from `--base` (default `params/default.json`).
  All candidates of a generation share one job pool, slowest episodes first. After each generation:
  `BEST_SO_FAR {…}` in the log and `<out>.best-so-far.json` (training score, not held-out).
  `--time-limit 3h40m` (set in lab.toml) stops before the next generation would leave no time for the judgement.
- **Judgement**: held-out episodes = other seeds; suite rooms play the 4 suite maps never used in training
  (`--heldout-maps 4`: finals40-04/08/12/16) for half of them and new variants of the training maps for the
  other half; `--holdout a,b` also keeps those strategies out of training. The log prints base / best / mean,
  a paired table base→chosen per room and per axis (mix, preset, T, held-out vs training maps), and
  `TUNED_PARAMS {…}` (save it as `bot/params/tuned-<label>.json`).

## Other strategies and room comparisons (card #123)

- `--strategy rusher --space tune/steer/space-rusher.json --base tune/steer/base-rusher.json --room r.json`: tune
  any registered strategy as "us". `--objective score` (the default for non-spice strategies) = its own mean
  total score: the best response of a rival family to a room.
- `--compare a.json+b.json+… --watch rusher [--heldout 768 --seed 7]`: play `--base` (spice by default) in each
  room file on the same held-out episodes. The files differ only in opponents, which is checked. Prints our paired
  total-score differences with 95 % CIs, the watched rival's score, DNQ and rank, and `COMPARE_EPISODES` lines
  for re-analysis (`bot/tune/steer/analyze.py`). `+` separates files because lab grid values can't hold commas.
  Globs work locally.
- Rooms and params of the steering test: `bot/tune/steer/` (report `team/reports/2026-12-05-steering.md`).

## Budget (finals rooms)

Measured on card #37 (tune#3074, #3075): **10–11 games/s** on the lab's 16-core tune machines (server-1 9.9,
rtx5070-cpu 11.1; 1.5 core-s per game on average). A generation of `pop 16 × episodes 240` = 3,840 games takes
~6 min. Cost in games = `episodes × (1 + pop × generations) + 3 × heldout`. Defaults of `--rooms finals` when the
flags are not given: `--generations 24 --pop 16 --episodes 240 --heldout 480` ≈ 94k games ≈ 2.5 h (3.3 h on a
machine doing 8 games/s); `--time-limit 3h40m` (lab.toml) cuts generations, never the judgement, on a slower one.
The h2h-opus2 rooms under the finals preset are the slowest episodes (vanilla-opus-v2 is expensive with 10 s
rounds); the job pool starts them first.

## Sunday commands (after #19/#21 merge)

1. If #19/#21 added Params fields, add their dims to `bot/tune/space-spice.json` (min/max/kind) on a card branch;
   check it locally in a second: `cd bot && go run ./cmd/tune --rooms finals --list-rooms` (fails on a bad space).
2. Tune, two seeds in parallel (each ~2.5 h on a 16-core tune machine):

       lab submit <card> --run tune --grid rooms=finals --grid seed=1,2

   Follow with `lab logs <run> -f`; save the `TUNED_PARAMS {…}` line as `bot/params/tuned-finals-s<seed>.json`
   (or the last `BEST_SO_FAR` if a run died).
3. A/B a tuned file against the current default on more held-out episodes (paired, per room, with 95 % CIs):

       lab submit <card> --run tune --grid rooms=finals --grid base=params/default.json --grid eval=params/tuned-finals-s1.json --grid heldout=960

   (the file must be committed on the card branch). Locally, smaller: 
   `cd bot && go run ./cmd/tune --rooms finals --eval params/x.json --heldout 240`.
   Read the `ALL` row's Δratio (a `*` = its CI excludes 0) and look for rooms that got worse.
4. Promote only by the rule below.

## Promotion rule

A tuned file replaces `bot/params/default.json` only if it
1. beats the current default on held-out episodes (`tune --eval file.json`, step 3), **and**
2. beats it on the real arena on the same seeds: `lab submit <card> --run sim --grid seed=1..16` for both
   (our bot reads `--params`; pass it with `--grid params=bot/params/tuned-x.json`), plus one vanilla room
   (`--grid opponents=zoo:vanilla-opus`) and two scenarios,
and the card's note records both numbers.
