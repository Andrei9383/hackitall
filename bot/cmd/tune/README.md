# tune — parameter search for spice

`python3 arena/gorun.py tune …` (or `lab submit <card> --run tune --grid …`). Flags: `--help`.

- **Objective** (higher is better): over a fixed list of episodes (generated scenario × room of opponents),
  `0.7 × mean(r) + 0.3 × mean of the worst 10 % of r − DNQ rate`, with `r` = our score / best rival's score.
  Every candidate meets the same episodes (paired), so the search is deterministic for a seed.
- **Rooms**: built from every registered strategy (vanilla-*, zoo archetypes, spice self-play, baseline), or
  `--room room.json` (a Room or a list: `{"name", "mix": {"strategy[@params.json]": weight}, "config": {game
  settings}, "map", "houses", "ticks", "mapVisible"}`). On Sunday: write the room we observed in round 1.
- **Search**: diagonal evolution strategy over `DefaultSpace` (or `--space`), starting from `--base`.
- **Judgement**: held-out episodes (other seeds; `--holdout a,b` also keeps those strategies out of training).
  The log prints base / best / mean on held-out, the overfit gap, and `TUNED_PARAMS {…}` (save it as
  `bot/params/tuned-<label>.json`).

## Promotion rule

A tuned file replaces `bot/params/default.json` only if it
1. beats the current default on held-out episodes (`tune --eval file.json`), **and**
2. beats it on the real arena on the same seeds: `lab submit <card> --run sim --grid seed=1..16` for both
   (our bot reads `--params`; pass it with `--grid params=bot/params/tuned-x.json`), plus one vanilla room
   (`--grid opponents=zoo:vanilla-opus`) and two scenarios,
and the card's note records both numbers.
