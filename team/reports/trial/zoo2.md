# Scrim zoo v2: the newest rival versions, the real S1/S2 rooms and a Sunday v2 mix (card #143)

Inputs: card #136 (`scout2.md`, `profiles-scout2.json` with `across_games`, `scout2-crossgame.txt`, map `trial-t26`),
card #134 (`scout1.md`, `scout1-profile.json`, map `trial-t24`), the zoo of cards #132/#138 (`zoo.md`,
`bot/internal/zoo/trialfield`, `ra7van-trial`). Real side of the fidelity check = `scout{1,2}-profile.json` (the host
exports, profiled by #134/#136). Branch `card/143` (it merges `card/136`, which was still in review).

## What was added

New names (every other zoo name behaves as before, except the three fixes below):

| name | real seat(s) | auction | supply / price |
|---|---|---|---|
| `trial-regular-s2` | Team A v2 S2: Diana 1, Wildcard 2 (1st, 4th) | no bid before 60 % of the sale; one bid per round 200-260 ms (+ RTT/2) before the end on a store of value >= 0.35; cap 0.60-0.70 x cash (store 1) / 0.68-0.72 (store 2) x (0.5 + 0.5 x value); never answers | Regular's (50-tick, cancel at EndTick-1, trim to T), tick-0 ceil(3R)+1 |
| `trial-regular-s1` | Team A v2 S1: Diana 1, Wildcard 2 (2nd, 4th) | the same from 30 % of the sale, 1.0-1.6 s before the end, cap 0.62-0.70 | as Regular |
| `trial-andrei-s2` | Andrei 2 S2 (2nd) | one sealed bid per round 330-920 ms before the end: 0.76-0.80 x cash on a 2-zone store, then 0.565 x cash on any store from 50 % of the sale (the repeated 12,204) | Andrei's |
| `trial-moto2-s2` | Moto 2 S2 (6th) | no early bid; one shot at the visible high + 800, 40-90 ms before the end (store 1, cap 0.80-0.84 x cash), 300-600 ms for store 2 from 60 % of the sale (cap 0.45-0.50) | Moto 2's (20-tick +3, never cancels) |
| `trial-wildcard1` | Wildcard 1 S2 (8th) | bids from round 1 on every round while it has a slot, answers every outbid in 60-220 ms with +3..+9; caps 0.5-0.6 x cash (store 1), 99.5 % of what is left (store 2) | ceil(R)+1 at tick 0, 3-tick bootstrap to t15, then cap-length, cancel at EndTick-1, to T+1; Regular's price curve |
| `trial-teamd-s1` | ioan 1 S1 (8th) | Team D from r2, 4.1-5.8 s before the end, ~0.07 x cash | Team D's |
| `ra7van-scrim` | Razvan Nord / Sud S2 (9th, 7th) | `ra7van-v2` + bids 1.0-1.4 s before the end, patience 0.15 (bids from ~r4 of 26; trial ~40 %) | v2's, tick-0 ladder floor 6 ticks (`OpeningDFloor`, trial 17) |
| `<trial name>-r` | – | the same house | its price curve read on R / 3.54 instead of the cheapest drill (`CurveRefR`, below) |

Fixes to existing names:
- `trial-regular` tick-0 price = **ceil(3R)+1** (#136: 198 / 189 / 207 / 210 / 205 in all five exports; #138's 3 x
  ceil(R) gave 204 on t26). One tick, a few credits; the trialfield rooms are otherwise unchanged.
- `trial-moto2` / `trial-moto1` second store: the fraction is of the current balance, so #138's 0.03-0.045 /
  0.025-0.035 (meant of the start cash) bid 500-1,200 and never won: now 0.19-0.21 (3,658 of 18,205) and 0.075-0.09
  (2,917 of 35,649).
- `trial-andrei` / `trial-moto1` / `trial-moto2` price curves are read on R / 3.857 (= t24's R / cheapest): identical
  on t24, where they were measured; on t26 they now price 36 like the real seats (was 40-42).

**Price curves on R, not on the cheapest drill.** The real houses priced ~36 on all five maps (G2 t40a, G3 t40c, S1
t24, S2 t26): realized median 36.0-36.5 for Team A, Andrei and Moto in both scrims. As a multiple of the cheapest
drill that is 2.0 / 1.89 / 1.98 / 1.80; as a share of R (3 x average list) 0.575 / 0.525 / 0.514 / 0.53. t26 has a
dear cheapest drill (R / cheapest 3.39, trial maps 3.48-3.61, t24 3.86), so the #132 curves priced the field 38-42
there and handed customers to every adaptive pricer (spice, Razvan). `CurveRefR` reads the curve on R / ref (ref 3.54
= the trial maps' mean, 3.857 for the t24-measured families); on t26 every family now prices 36-39 (real 36-38). The
`-r` copies are used in the new rooms; the #132 rooms keep the original names (±2 % on the trial maps).

`*-r` names exist for every #132 family with a curve (`trial-ph-bench-r`, `trial-ph-sniper-r`, `trial-ph-ladder-r`,
`trial-regular-r`, `trial-teamd-r`, `trial-teame-r`, ...).

`trial-moto2` was checked against "high + 800, late": that is S2's Moto 2 only. S1's Moto 2 opened 2-3 s before the
end and sniped x1.013 (81,795 over 80,749 = +1,046, not +800). `trial-moto2` stays the S1 version; `trial-moto2-s2`
is the S2 one.

### Rooms (`bot/maps/trialrooms.go`, `league --room <name>`, `tune --rooms trialscrim`)

| room | houses | maps / settings | field (us = 1 more) |
|---|---|---|---|
| `trialfield-scrim-t24` | 12 | t24, its export's settings (500 x 2 s, 10 s rounds, max 2) | trial-andrei:3, trial-regular-s1:2, trial-regular-r, trial-moto2, trial-moto1, trial-teamd-s1, decoy (ph0en1x's S1 decoy), absent (Wildcard 1 DNS) |
| `trialfield-scrim-t26` | 13 | t26, its export's settings | trial-regular-s2:2, trial-regular-r (Diana 2's ladder), trial-andrei-s2, trial-andrei:2, trial-moto2-s2, trial-moto1, ra7van-scrim:2, trial-wildcard1, trial-ph-ladder-r |
| `trialfield-sunday-v2` | 20 | finals preset at T 500; suites trial / triallike / finals40 / trial-scrim in turn | trial-ph-bench-r, ra7van-scrim, trial-regular-s2, trial-andrei-s2, trial-moto2-s2, trial-teamd-r, trial-teame-r, trial-wildcard1 + vanilla-gemini-v3:3, vanilla-opus-v3:3, vanilla-gemini-v2:3, vanilla-opus-v2:2 |
| `trialfield-sunday-v2-sniper` | 20 | as sunday-v2 | the same with trial-ph-sniper-r |
| `trialfield-sunday-v2-scrim` | 20 | as sunday-v2, suite trial-scrim only (t24 + t26) | as sunday-v2 |

Us takes our decoy's seat ("Yolooo 1") in the scrim rooms. `tune --rooms trialscrim` = the two scrim rooms (weight 1
each) + sunday-v2 and -sniper split per suite (1/8 each); `tune --rooms trialfield` is unchanged. Sunday-v2 rooms need
`--mem 6G` on the lab (v3 bots).

## Fidelity: real S1 / S2 vs the scrim rooms (decoy in our seat, 64 games each)

`league --lineup decoy --room trialfield-scrim-t2{4,6} --games 64 --fingerprint fp-t2{4,6}.json`, then
`python3 -I arena/trial/zoofit.py --scrim --sim fp-t24.json --sim-g3 fp-t26.json [--md]` (new `--scrim` mode: real
side = `scout{1,2}-profile.json`, seats mapped in `SEATS["s1"/"s2"]`). Real = the seat(s) of that game; sim = mean
over games. Default league network (one-way 20-120 ms, jitter 0-10, skew ±10 ms).

**S2 (t26)**: Spearman of the family ranks 0.69.

| family (real seats) | real score | sim score | sim/real | real rank | sim rank | paid/store real / sim | price med real / sim |
|---|---|---|---|---|---|---|---|
| trial-andrei-s2 (Andrei 2) | 2.29M | 2.41M ± 0.10 | 1.05 | 2 | 3.3 | 45,314 / 45,724 | 36 / 36 |
| trial-regular-s2 (Diana 1, Wildcard 2) | 2.39M | 1.93M ± 0.07 | 0.81 | 2.5 | 6.3 | 39,249 / 38,738 | 36 / 36 |
| trial-regular-r (Diana 2) | 2.28M | 1.90M ± 0.12 | 0.84 | 3 | 6.7 | 42,864 / 23,754 | 36 / 36 |
| trial-moto2-s2 (Moto 2) | 1.91M | 1.80M ± 0.08 | 0.94 | 6 | 7.5 | 39,028 / 46,591 | 36 / 37 |
| trial-andrei (Andrei 1, 3) | 1.81M | 1.66M ± 0.09 | 0.92 | 7.5 | 8.2 | 28,133 / 55,124 | 36.5 / 35.8 |
| ra7van-scrim (Nord, Sud) | 1.63M | 2.32M ± 0.08 | **1.43** | 8 | 3.9 | 29,265 / 31,439 | 36.5 / 38 |
| trial-wildcard1 | 1.61M | 1.52M ± 0.08 | 0.94 | 8 | 9.7 | 49,808 / 33,312 | 37 / 36 |
| decoy (Yolooo 1) | 1.14M | 1.31M ± 0.13 | 1.15 | 11 | 10.0 | 12,000 / 6,200 | 34 / 34 |
| trial-ph-ladder-r (EduardNita 1) | 1.11M | 1.69M ± 0.09 | **1.52** | 12 | 8.0 | 43,000 / 40,571 | 38 / 39 |
| trial-moto1 (Moto 1) | 0.51M | 1.56M ± 0.13 | 3.08 | 13 | 8.9 | 79,602 / 27,793 | 35 / 37 |

Timing: regular-s2 bids 226 ms before the end (real Diana 1 202-256; the median over both seats is 511 because
Wildcard 2 bid at 234-1,305), andrei-s2 637 (real 861), moto2-s2 396 (real 48 / 541), wildcard1 caps 0.61 x cash
(real spent 99.6 %: in the sim nobody pushes it in rounds 1-2, so it wins them cheaper and keeps cash).

**S1 (t24)**: Spearman 0.02, the rank order is not reproduced.

| family (real seats) | real score | sim score | sim/real | real rank | sim rank | paid/store real / sim |
|---|---|---|---|---|---|---|
| trial-regular-s1 (Diana 1, Wildcard 2) | 2.72M | 1.97M ± 0.09 | 0.73 | 3 | 5.3 | 38,574 / 39,287 |
| trial-moto2 (Moto 2) | 2.41M | 1.64M ± 0.10 | 0.68 | 3 | 7.3 | 42,726 / 57,105 |
| trial-andrei (Andrei 1-3) | 1.93M | 1.90M ± 0.08 | 0.98 | 6 | 6.1 | 57,360 / 36,927 |
| trial-regular-r (Diana 2) | 1.73M | 1.74M ± 0.13 | 1.01 | 6 | 6.7 | 5,690 / 11,681 |
| trial-moto1 (Moto 1) | 1.84M | 1.97M ± 0.12 | 1.07 | 5 | 5.0 | 33,634 / 27,377 |
| trial-teamd-s1 (ioan 1) | 1.36M | 1.76M ± 0.12 | 1.29 | 8 | 6.5 | 5,499 / 4,501 |
| decoy (Yolooo 1 + ph0en1x's decoy) | 0.69M | 1.82M ± 0.07 | 2.64 | 10 | 5.8 | 5,102 / 8,926 |

Tuning, before -> after (S2 Spearman / S1): first cut (curves on the cheapest drill, regular-s2 caps 0.56-0.64) 0.64 /
-0.37; R-based curves (every family on t26 from 38-42 to 36-39, real 36-38) and regular-s1 / teamd-s1 / the moto
second-store fix 0.69 / 0.02. ra7van-scrim with patience 0.15 / 0.3 / 0.5 (v2's): rank 3.9 / 3.6 / 3.3, so its
excess is not its start (real r6 / r9; 0.15 gives the earliest start, r4).

Known gaps:
- **ra7van-scrim is 43 % too strong** (2.32M vs 1.63M). Same paid/store (31.4k vs 29.3k), same price (38 vs 36.5), 1.4x
  the units: its value model picks better stores than the real Nord / Sud did (real: four 1-zone stores of 135-162
  people, one of them at 55,816 = all of Nord's free cash). Treat its seat as "Razvan, well played".
- **Team A is 16-27 % too weak** (S2 regular-s2 0.81, Diana 2 0.84; S1 0.73). Its stores cost what the real ones did
  (38.7k vs 39.2k) and its price matches (36); it sells fewer units (130k vs 174-183k a seat): the real Diana 1 earned
  the most per customer-tick of the room (11.48), the Regular supply/price imitation does not. Spice's margin over
  Team A here is therefore optimistic.
- ph0en1x's ladder (S2) +52 %: real rating 2.69 at tick 50 (priced over its zone 86 % of the time); sim 3.5.
- Moto 1 S2 (0.51M) ran broken 3-tick contracts (26 % of its units paid for undelivered ticks); not imitated.
- S1: the two "decoy" seats score 1.8M each (real ph0en1x decoy 0.20M, ours 1.18M); Moto 2 and Team A do not get
  the S1 2-zone stores at 66-85k they got for real (Andrei's ladders take them in the sim). Use S1 as a mixed field,
  not as a replay.
- Prices are curves, not each team's logic: a house that undercuts its zone meets fixed curves, not a price war.

## Spice baseline (main's `params/default.json`) in the new rooms

Local runs at `card/143` @ 7e80231 (default network), spice in the free seat; lab runs (league#9051/9052 @ 7e80231,
#9006-9008 @ ba25709 = the same Sunday v2 field; 400 games, default network) in the last column.
"top-1 / top-3" = share of the most-populated store(s) of each game that spice won. Field winners = who won the games
spice did not.

| room | games | spice score ± 95 % | rank | win % | DNQ | vs best | paid / store | top-1 / top-3 | winners of the games spice loses | lab, 400 games |
|---|---|---|---|---|---|---|---|---|---|---|
| trialfield-scrim-t24 | 96 | 3,303,796 ± 175,340 | 1.72 | 67.7 | 0 | 1.20 | 35,106 | 10 % / 12 % | andrei 17, regular-s1 6, moto1 3, decoy 2, 4 others 1 | #9051: 3,391,437 ± 88,404, rank 1.72, win 67.0 %, DNQ 0, vs best 1.23 |
| trialfield-scrim-t26 | 96 | 3,159,602 ± 122,045 | 1.67 | 71.9 | 0 | 1.17 | 36,763 | 1 % / 4 % | ra7van-scrim 10, andrei 5, regular-s2 5, andrei-s2 5, 2 others 1 | #9052: 3,164,519 ± 60,665, rank 1.64, win 73.3 %, DNQ 0, vs best 1.19 |
| trialfield-sunday-v2 | 64 | 2,703,223 ± 135,215 | 1.42 | 82.8 | 0 | 1.30 | 38,388 | 3 % / 10 % | gemini-v3 5, gemini-v2 3, ra7van-scrim 2, andrei-s2 1 | #9006: 2,700,549 ± 60,154, rank 1.46, win 83.3 %, DNQ 0, vs best 1.27 |
| trialfield-sunday-v2-sniper | 64 | 2,799,042 ± 144,942 | 1.53 | 82.8 | 0 | 1.30 | 39,240 | 12 % / 18 % | gemini-v2 4, ph-sniper-r 3, gemini-v3 3, ra7van-scrim 1 | #9007: 2,780,026 ± 64,163, rank 1.62, win 83.3 %, DNQ 0, vs best 1.29 |
| trialfield-sunday-v2-scrim | 64 | 2,833,599 ± 112,122 | 1.06 | 93.8 | 0 | 1.56 | 37,836 | 5 % / 7 % | gemini-v2 4 | #9008: 2,769,487 ± 47,626, rank 1.17, win 94.5 %, DNQ 0, vs best 1.51 |

What it says:
1. **Spice wins 67-73 % of the real scrim lineups and 83-95 % of the Sunday v2 mixes (lab, 400 games), never DNQ.**
   Rank 1.2-1.7, vs best 1.19-1.51.
2. **It almost never has the top store.** In S2's room it wins the most-populated store in 1 % of games (top-3: 4 %);
   Andrei (ladder to ~0.8 x cash, answers in ~200 ms), Andrei 2's sealed 0.78 x cash and Moto 2's high + 800 take
   them at 75-85k, against spice's 35-39k a store. In the Sunday v2 mix: 3-12 % / 10-18 %. Its edge is operations
   and price, as in the trial field (zoo.md).
3. **Who beats it:** in S2's room Razvan (10 of 27 losses; its seat is 43 % too strong, see gaps), then Andrei / Team A
   v2 / Andrei 2 (5 each); in S1's room Andrei's ladder (17 of 31). In the Sunday mix the vanilla gemini bots and the
   ph0en1x sniper win most of the 11-17 % spice loses; the newest Team A (regular-s2) never does.
4. **Late snipers do not hurt it in these rooms**: Team A's 200-260 ms single bids and Moto 2's 40-90 ms + 800 win
   their stores but not the games. Caveat: Team A's operations are imitated 16-27 % too weak.
5. The trial-scrim quarter of sunday-v2 is a scarcity stress (20 houses, 24-26 stores): trial-wildcard1, teamd-r and
   opus-v2 DNQ 58-73 % there, spice 0 %.

## Commands

```
cd bot
# spice in the new rooms
go run ./cmd/league --lineup spice@params/default.json --room trialfield-scrim-t26 --games 400
lab submit <card> --run league --grid room=trialfield-scrim-t24,trialfield-scrim-t26 --grid lineup=spice@params/x.json --grid games=400 --cpus 4
lab submit <card> --run league --grid room=trialfield-sunday-v2,trialfield-sunday-v2-sniper,trialfield-sunday-v2-scrim --grid lineup=spice@params/x.json --grid games=400 --cpus 6 --mem 6G
# fidelity (decoy in our seat = the real lineups)
go run ./cmd/league --lineup decoy --room trialfield-scrim-t24 --games 64 --fingerprint /tmp/fp-t24.json
go run ./cmd/league --lineup decoy --room trialfield-scrim-t26 --games 64 --fingerprint /tmp/fp-t26.json
python3 -I ../arena/trial/zoofit.py --scrim --sim /tmp/fp-t24.json --sim-g3 /tmp/fp-t26.json --md
# tuning against them
go run ./cmd/tune --rooms trialscrim ...
```
