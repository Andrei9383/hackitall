# Card #176: between-round kit for the vortex seat

Goal: use what round N showed to pick the seat for round N+1, decided in about 10 minutes of wall clock with the
lab. S8's old between-round step (roundlog.py, then `cmd/tune`) tunes spice parameters only and no longer applies
to the Sunday seat (`--strategy auto --params params/vortex-sunday.json`).

## How it works (`arena/vortex_round.py`, stdlib only)

1. **build** (local, 10-35 s): reads the round's live JSONL log through `arena/roundlog.py`: the map (`map.json`, a
   core.MapDef), house count (leaderboard or our last board), game length, settings (start cash, max stores, round
   length, tick, auction strategy, minimum bid, cooldown, calibrated demandPerCustomer/k), whether zones were
   visible before the auction, and the price paid for every store. Houses that never led a round and sold nothing
   are seated as `absent`. Stores are ranked by customers per store (each zone split evenly over its stores) into
   tiers: top 20 %, next 30 %, bottom 50 %.
   Rival field: one of the six trialfield fields (practice-game imitations from bot/internal/zoo: pb20, pb17, pb13,
   s40-g12, s40-g7, sunday-v2; `league --room-lineup` prints them), resized to the round's house count, with
   `FracShift` on every `trial-*` house (the same knob as c172_place.py's shift(): it moves the first-store caps).
   The fit plays auction-only games (`--ticks 10`: the auction is identical whatever the length, as no house is told
   it; checked bit-for-bit) on the round's map, settings and with our seat as vortex-sunday: 6 fields at shift 0,
   then the shift grid -0.30..+0.15 for the 2 best fields, 10 games each, common seeds. Loss = squared error of the
   tier means (weights 2/1/0.5) + the squared RMSE of the sorted price profile (all prices / start cash). The winner
   is replayed on 24 fresh games: that is the fit quality printed and stored.
   Output in `bot/rooms/<name>/`: map.json, obs.json, shift.json, scenario.json (league flags + field + fit),
   fit.txt; and the two next commands.
2. **play** (a lab job per arm and shard): `league --map ... --lineup <arm>:1+<field> --hide-ticks --set ...` at
   the round's length, 50 games per shard, seeds 176000 + 50 x shard, the same seeds for every arm (paired). Guard
   rooms pb20, s40g12, sv2 are the trialfield rooms. Prints `C176 {...}` per game.
3. **pool** (`--wait` polls `lab show` every 30 s, then `lab logs` each passed run, cached in .lab-out/c176):
   P(1st), margin, DNQ and one-store games per arm and room, paired differences against vortex-sunday with 95 %
   Student intervals, and the recommendation with the strict rule:
   keep vortex-sunday unless an alternative (1) gains P(1st) on the round scenario with the interval above 0,
   (2) loses P(1st) significantly in no guard room and no earlier round given in `--scen rN,rN-1`, (3) has 0 DNQ in
   every game. The largest scenario gain among the passing arms wins. It prints the exact seat line.
   The guard rooms do not change between rounds (fixed menu, fixed seeds), so their games are cached in
   `bot/params/vortex-menu/guard.json` (200 games per arm and room, seeds 176000-176199, built with `pool --save-cache`);
   only the round scenario runs at round time. `--no-cache` ignores the cache.

Seat menu (`bot/params/vortex-menu/`, `menu.json` maps a key to the league lineup and the live seat flags):

| key | seat | what |
|---|---|---|
| sunday (base) | `--strategy auto --params params/vortex-menu/vortex-sunday.json` | vortex-sunday (#172), a copy of params/vortex-sunday.json (a test keeps them equal) |
| vortex | `--strategy auto` | plain vortex (#165 defaults + crash guards) |
| fix30 | `--strategy spice --params params/rc2c-fix30.json` | spice rc2c-fix30 |
| hot | `... --params params/vortex-menu/hot.json` | valueRealization 1.05 (store values x1.4): pays more for the top store |
| cold | `... cold.json` | valueRealization 0.50 (x0.67): pays less for the top store, more for the second |
| premhot | `... premhot.json` | priorPremShare 0.85, futureOverpay 1.3: takes a premium store earlier |
| premcold | `... premcold.json` | priorPremShare 0.40, futureOverpay 0.95: waits for bargains |

Vortex adapts to the room, so its knobs move less than expected: at 0.75 (default) vs 0.60/0.90 the top store's
price moved only ~2-3k; the menu uses wider values. Spread on the guard rooms (200 paired games per arm and room,
league#10732-10773 and the shard 2-3 batch; this is the cache):

| room | sunday P1 / margin | vortex | fix30 | hot | cold | premhot | premcold |
|---|---|---|---|---|---|---|---|
| pb20 | 0.87 / +426k | +0.03 / +12k | **-0.21** / -262k | +0.00 / -12k | +0.01 / +37k | -0.04 / -58k | -0.01 / -2k |
| s40g12 | 0.91 / +751k | -0.03 / -24k | **-0.06** / -170k | -0.02 / -30k | +0.01 / -15k | -0.04 / -88k | +0.01 / +17k |
| sv2 | 0.94 / +748k | +0.01 / +26k | -0.04 / -26k | -0.03 / -14k | -0.01 / -3k | -0.01 / -123k | -0.03 / -5k |

(dP1 / dmargin vs sunday; bold = 95 % interval below 0.) No arm beats vortex-sunday on the standard rooms (as
expected: it was selected on them); premhot is the clearly different one (margin -58k..-123k), hot/cold/premcold
move margin by 10-40k. The variants are insurance for a round whose field differs from the standard rooms, and the
rule only lets one in when the round scenario shows a significant gain. DNQ 0 everywhere.

## Fit quality (observed vs simulated mean price per tier, x start cash)

| scenario | source | fitted field, shift | observed top / mid / low | simulated (24 games) | error top / mid / low | profile RMSE |
|---|---|---|---|---|---|---|
| x172 | our live log, remote rehearsal #172 (real Java engine, s40 map, field = s40:g12, 120 ticks) | **s40-g12** +0.10 (truth: s40-g12, 0; +0.00 had loss 0.0088 vs 0.0074) | 0.529 / 0.397 / 0.227 | 0.582 / 0.330 / 0.232 | +0.053 / -0.067 / +0.005 | 0.037 |
| (restart) | our live log, remote rehearsal #171 with a kill + restart (two log folders merged), s40:g12, plain vortex | **s40-g12** -0.05 | 0.479 / 0.375 / 0.253 | (24 games) | +0.022 / -0.065 / -0.025 | 0.049 |
| g20 | organizers' practice game 20 (admin export, pb20, 19 houses) | pb20 -0.05 | 0.755 / 0.283 / 0.103 | 0.751 / 0.227 / 0.137 | -0.005 / -0.056 / +0.034 | 0.052 |
| g17 | practice game 17 (pb17) | pb20 0.00 | 0.670 / 0.170 / 0.069 | 0.691 / 0.233 / 0.152 | +0.021 / +0.063 / +0.083 | 0.089 |
| g13 | practice game 13 (pb13) | pb20 0.00 | 0.765 / 0.406 / 0.069 | 0.760 / 0.252 / 0.109 | -0.005 / -0.154 / +0.039 | 0.056 |

- On both logs with a known field (x172, restart) the fit picks the right field out of six; the fitted shifts
  (+0.10, -0.05 around the true 0) show the noise of one observed game (per-game tier SD in the sim is ~0.05-0.08 x
  cash): the shift is good to about +-0.1.
- Tolerance: the top tier (the stores that decide placement) is reproduced within +-0.06 x start cash in 4 of 4;
  mid within +-0.07 in 3 of 4 (g13: real houses paid 0.6-0.8 x cash for second-tier 2-zone stores, no template
  does that); low within +-0.09. Total spend within 0.3 x cash in 3 of 4 (g17 +2.6: three real houses never won a
  store, the sim seats them as active bidders since the export path has no "absent" detection; the live path has).
- The pb20 field (the newest imitations) wins on games 13 and 17 too: the teams were the same, their bots newer.
  A round whose rivals behave like none of the six fields will fit worse: read the BEST line's errors.

## Timing

| step | measured |
|---|---|
| build (fit + confirm), prebuilt league | 10 s (pb20 map, 18 rivals), 22-35 s (s40 with vanilla bots in a candidate field) |
| build, cold Go build included | + ~10 s |
| git commit + lab submit | ~5 s |
| lab, 7 arms x 2 shards x 50 games, idle cluster (g20) | 91 s from submit to the last result (jobs 19-33 s each) |
| lab, 7 arms x 4 shards x 50 games queued behind 42 guard jobs + card #175's runs (x172) | 6 min 34 s from submit to the decision (jobs 13-34 s each once started) |
| pool (fetch 14-28 logs + decision) | 2-5 s |

Whole loop on an idle cluster: about 2.5-3 minutes; behind a busy queue 6.5 minutes (x172, 200 games per arm).
x172 result (120-tick rehearsal, s40:g12 field; the real game was won by vortex-sunday): sunday P1 0.99; every
alternative is lower (hot -0.03, premhot -0.05 significant) -> KEEP sunday. The lab has no priority: if other cards have queued jobs, ours
wait behind them (x172 below). During the breaks nobody may submit experiments, and queued ones should be
cancelled (`lab status`, QUEUE section; `lab cancel <run>`).

## Worked example (g20: practice game 20 as if it were round N)

    python3 arena/vortex_round.py build-export --stores g20-stores.txt --map bot/maps/trial/pb20.json \
        --config bot/maps/trial/pb20.config.json --name g20 --card 176          # live: build team/rounds/rN --name rN
    git add bot/rooms/g20 && git commit -qm "round g20 scenario"
    lab submit 176 --run league --cmd "python3 arena/vortex_round.py play" --grid scen=g20 \
        --grid arm=sunday,vortex,fix30,hot,cold,premhot,premcold --grid shard=0,1 --cpus 4 --mem 6G
    python3 arena/vortex_round.py pool --card 176 --scen g20 --wait

Result (league#10775-10788, 100 paired games per arm):

| arm | P1 | margin | dP1 vs sunday [95 %] | dmargin [95 %] |
|---|---|---|---|---|
| sunday | 0.83 | +410k | | |
| vortex | 0.83 | +408k | +0.00 [-0.06, +0.06] | -1k [-55, +53] |
| fix30 | 0.66 | +217k | -0.17 [-0.28, -0.06] | -193k [-319, -67] |
| hot | 0.84 | +379k | +0.01 [-0.02, +0.04] | -31k [-70, +8] |
| cold | 0.84 | +479k | +0.01 [-0.02, +0.04] | +69k [+30, +108] |
| premhot | 0.82 | +347k | -0.01 [-0.08, +0.06] | -62k [-140, +16] |
| premcold | 0.87 | +476k | +0.04 [-0.02, +0.10] | +67k [+4, +130] |

RECOMMENDATION: KEEP sunday (no arm has a significant P(1st) gain). cold and premcold gain margin significantly
on this field (+67-69k) but not P(1st); the rule is on P(1st) only, on purpose.

## What the operator must watch

- The BEST line: tier errors above ~0.1 x cash mean the six fields do not describe this round; the kit still
  runs, but trust the KEEP default more than a SWITCH.
- `zones visible before the auction: False`: auto plays spice whatever the vortex params; the vortex arms are
  played as auto in the sim (they all equal fix30), so the answer is KEEP.
- Rebuilding a scenario: use a new name (r1b): pool mixes every run with the same scen value on the card.
- WARNING lines in pool: missing guard rooms (cache absent/stale), DNQ games of the base seat.
- The guard cache was made at commit 45e22be/87c97a1 (vortex as #172 left it). If vortex's code changes before
  the final (e.g. #174/#175 merge), rebuild it: submit the menu with `--grid scen=pb20,s40g12,sv2 --grid
  shard=0,1,2,3`, then `pool --card <C> --scen pb20,s40g12,sv2 --no-cache --save-cache`.
- A round card that never merges is the place for the runs (`lab propose "rounds" --merge never`, take it from a
  main that has #176); the scenario must be committed there before `lab submit` (the job reads it from the commit).
- A SWITCH to fix30 changes the strategy flag (`--strategy spice`), not only the params file: the S8 loop command
  has to be edited, not just params/next.json.

## Files

arena/vortex_round.py, bot/params/vortex-menu/ (menu.json, 5 param files, guard.json), bot/cmd/league/main.go
(`--room-lineup`), bot/rooms/{x172,g20,g17,g13}/ (worked scenarios), tests/test_vortex_round.py.
