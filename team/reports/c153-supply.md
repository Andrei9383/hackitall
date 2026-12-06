# Supply on tight cheap drills (card #153): stop avoiding the cheap drill, small tranches, a short premium capped at pc - 1

**Answer.** `bot/params/c153-tight.json` (`{"tightSupply": true}`; every new parameter is off by default, so main
plays exactly as before: same scores on 16 games each of pb13 and the s40 stress room with the new code off)
gains in every room we have and loses in none:
**+2.28 % ± 0.36 total score at T=500** over the 35 rooms of card #139's Sunday gauntlet (n=840), +2.63 % ± 0.67 at
T=400, +2.76 % ± 0.84 at T=600, no room significantly negative: ACCEPT under D17. On the Sunday40 rooms of card #152:
**+6.31 % ± 0.43 in the stress room** (cheap drills ~95 % full, as in the real games), +0.97 % ± 0.23 in s40-g12,
+0.86 % ± 0.29 in s40-g7, +2.11 % ± 0.29 in pb13 (lab, 200 paired games each). In the stress room spice's
effective unit cost drops from 19.93 to 19.03 (real Diana 2: 19.34; spice in the uncongested room: 18.61) and its
share of units from the 18-drills rises from 65 % to 84 %. Rivals that also split small at 19 or 20 do not
make it collapse: +4.5 % to +5.2 %.

**The cause was not tranche size, it was avoidance.** After a contract misses its first activation, main avoids
that drill for 3, 6, 12, 24, then 48 ticks (`avoidTicks` doubling) and signs on the 21-drills meanwhile, and those
contracts last 50 ticks. In the stress room that skipped a cheap drill **202 times a game** (placements where the drill
was avoided), against 28 where it had no room and 73 where it had only part of the order. Turning avoidance off alone
gave +1.8 %; 20-unit tranches alone +1.4 %; both +3.4 %; the full rule +6.1 % (local, 32 games).

## The rule (`bot/internal/spice/supply.go`, `tight*`; parameters in `params.go`, defaults in `default.json`)

A drill is **tight** when its list price is below the clearing price `pc` (the drill where the room's demand is
covered, `clearingPrice`) and it is at least `tightUtil` 0.8 used, or one of our contracts missed its first
activation there in the last `tightMissTicks` 10 ticks. On a tight drill:

1. **Sizing:** an order is split into equal tranches of at most `tightTrancheQty` 20 (e.g. 45 -> 3 x 15), up to
   `tightMaxTranches` 8 per store per call on tight drills; other drills keep `maxTranches` 3 and 80-unit tranches.
2. **Offer:** list + the drill's tight premium, never above `pc - 1` (the pc drill at its list price is the better
   buy) and never below the list price or the offer the other rules give before their learned premium. The premium
   starts at `tightBumpStart` 0, rises to the missed offer + `tightBumpStep` 1 at each miss below the cap, and drops
   by one after `tightDecayTicks` 2 ticks without a miss.
3. **No avoidance below the cap:** a miss below `pc - 1` raises the premium and the drill stays in use. A miss at
   `pc - 1` avoids the drill as before; the avoidance spell length resets once the premium has decayed to 0 (main
   keeps doubling it).
4. The learned premium of `noteMiss` (`bump`, `maxPremium`) is not used on a tight drill (no double premium).
   Drills are ranked by their effective offer, so a cheaper tier with room (a 19-drill at 19) is used before an
   escalated 18-drill (at 20 or 21); every drill below pc has the same cap, pc - 1 (`TestTightTwoCheapTiers`).
5. Off on a map PremSwitch flags scarce: its Scarce* premiums stay as they are.

Freed-slot renewal (`freedSlotRenew`, spec item 4) already exists and is off; turning it on cost **-1.8 % ± 1.4** in
the stress room (local, 32 games), so it stays off. Our own renewal does not need it once the cheap drill is no
longer avoided. Contract counts stay low: about 500-550 signed per game (main ~320; the engine allows 5,000), at least
~30 live at once (main ~18; the limit is 256), at most 17 signed in one tick.

Tests: `bot/internal/spice/tight_test.go` covers detection, the pc - 1 cap and the list floor, decay, avoidance
below and at the cap, sizing, and two cheap tiers.

## Results

### Card #139 gauntlet (35 rooms of `sunday-all.json`, paired total score, network jitter/skew 10 ms)

Lab tune#9595-9604, fresh seeds 153601-153606 (T=500) and 153611-153612 (T=400/600). Variants on the same
episodes: base = this build with the defaults (= main), c153-tight.

| T | n | total-score change | room losses |
|---|---|---|---|
| **500** | 840 | **+2.28 % ± 0.36** (ALL-x +2.54 ± 0.39) | none (lowest: tf/g2-bench -0.26 ± 0.33) |
| 400 | 280 | +2.63 % ± 0.67 | |
| 600 | 280 | +2.76 % ± 0.84 | |

T=500 by group: f40 +3.62 ± 0.93, lik +2.85 ± 0.65, div +3.45 ± 1.87, tf +2.20 ± 1.12 (sunday-finals40 +12.5),
trial +2.15 ± 1.34, tlike +0.97 ± 0.92, s1/t24 +1.13 ± 0.55, s2/t26 +0.97 ± 0.63, v2 +2.09 ± 0.69, m3 0.00 (it
never triggers there). DNQ 0 in every arm. A first wave on the earlier build (decay 5 ticks, no reset of the
avoidance spell; tune#9540-9549) gave +1.79 % ± 0.35 / +1.59 ± 0.56 / +1.79 ± 0.63, also with no room loss.
`tightDecayTicks 1` (`c153-tight-d1.json`) is no better overall (+2.25 ± 0.36) and shows a small loss in
tf/g2-bench (-0.36 ± 0.35), so it is rejected.

### Sunday40 and pb13 rooms (card #152), lab, 200 paired games each (2 x 100, seeds 1535xx/1536xx; stress 1537xx/1538xx)

| room | spice (main) | c153-tight diff ± 95 % | lab runs |
|---|---|---|---|
| **s40-g12 stress** (real price curves, FreeMargin 0: 18-drills ~95 % full) | 3,137,594 | **+197,974 ± 13,366 (+6.31 % ± 0.43)** | league#9605-9608 |
| s40-g12 | 3,422,512 | +33,317 ± 7,873 (+0.97 % ± 0.23) | #9611-9612, #9617-9618 |
| s40-g7 | 3,156,834 | +27,134 ± 9,116 (+0.86 % ± 0.29) | #9613-9614, #9619-9620 |
| pb13 | 4,288,168 | +90,574 ± 12,419 (+2.11 % ± 0.29) | #9615-9616, #9621-9622 |

pb20 (card #160) was not on main in time and is not measured.

### Supply metrics (local, 32 paired games, seeds 153000-153031, `league --out --fingerprint`, `team/reports/c153/ab.py`)

"unit cost" = (contract spend - refunds - end refund value - end stock value) / units sold (s40-fit.py's);
"cheap share" = units activated on the cheapest listed price / all units; stockout ticks (sim telemetry) are 0 in
every arm.

| room | arm | score diff | unit cost | cheap share | queued contract-ticks | contracts | premium / game |
|---|---|---|---|---|---|---|---|
| s40 stress | main | | 19.93 | 65.3 % | 92 | 332 | 100,188 |
| | c153-tight | +6.13 % ± 1.17 | **19.03** | **84.0 %** | 209 | 502 | 40,715 |
| s40-g12 | main | | 18.63 | 94.5 % | 16 | 316 | 29,452 |
| | c153-tight | +0.88 % ± 0.60 | 18.35 | 99.3 % | 37 | 515 | 5,153 |
| s40-g7 | main | | 18.57 | 95.4 % | 12 | 311 | 21,301 |
| | c153-tight | +0.73 % ± 0.60 | 18.32 | 99.3 % | 26 | 490 | 2,685 |
| pb13 | main | | 19.20 | 46.1 % | 28 | 318 | 50,597 |
| | c153-tight | +1.72 % ± 0.65 | 18.67 | 74.6 % | 92 | 547 | 20,255 |

More queued contract-ticks is what the rule trades for staying on the cheap drill: a missed contract usually
starts a tick or two late instead of being replaced on a 21-drill for 50 ticks. Queued cancels cost 6.8k a game in
the stress room (main 2.6k), and nothing expires in the queue. That is not the real Diana 1 leak (~131k on ~99
cancelled queued contracts in game 13).

### Escalation stress: rivals that also split small at 19-20 (local, 32 games)

Rival params `team/reports/c153/esc/`, on top of the stress room's: Andrei and Ioan imitations at +2 (`esc20`) or +1
(`esc19`) with lots of at most 15, Stefan 2 moved to the cheapest drill at +2/+1 with lots of 10-20, Diana at +2,
Stefan 1 still at +3 (= pc).

| room | main unit cost / cheap share | c153-tight unit cost / cheap share | score diff |
|---|---|---|---|
| esc20 | 20.63 / 43.9 % | 19.73 / 73.4 % | **+4.48 % ± 1.42** |
| esc19 | 20.44 / 51.2 % | 19.57 / 77.2 % | **+5.22 % ± 1.42** |

### What else was tried (s40 stress, local, 32 games, vs main)

| variant | diff | unit cost | premium / game | note |
|---|---|---|---|---|
| `avoidTicks 0` only | +1.78 % ± 1.19 | 19.70 | 195k | learned bump stays at +2 |
| `trancheQty 20, maxTranches 8` only | +1.42 % ± 1.03 | 19.65 | 98k | |
| both | +3.38 % ± 1.10 | 19.43 | 185k | |
| `freedSlotRenew` | -1.83 % ± 1.43 | 19.99 | 141k | rejected |
| tight, +1 up front at 80 % used (`tightBumpStart 1`), decay 5 | +2.11 % ± 1.11 | 19.76 | 211k | the premium is mostly idle (#95); **-4.6 % in plain s40-g12** |
| tight, start 0, decay 10 / 5 / 3 / **2** / 1 | +4.69 / +5.54 / +6.14 / **+6.13** / +6.77 | 19.32 ... 18.93 | 112k ... 23k | shorter is better (10 and 5 measured before the spell reset); 1 rejected on the gauntlet |
| tight, no premium at all (`tightBumpStep 0`) | +5.94 % ± 1.46 | 18.98 | 0.5k | the short premium adds a little |
| tight, step 2 | +3.58 % ± 1.12 | 19.46 | 112k | |
| tranches 15 / 30 | +5.60 / +5.05 | 19.08 / 19.25 | | 20 kept |
| tightUtil 0.7 / 0.9; tightMaxTranches 4 | +5.68 / +5.43; +5.46 | | | flat |
| tight + `avoidTicks 0` (no avoidance at the cap either) | +6.27 % ± 0.94 | 19.08 | 76k | gauntlet (decay-5 build) +2.01 vs +1.79, not needed; changes non-tight drills too |

## Recommendation

Ship `c153-tight.json`, as a param file or as the default (`tightSupply: true`). It passes D17 on the #139 gauntlet
at all three game lengths and gains in every Sunday40/pb13 room, most where the cheap drills are as full as in the
real games. The risk is small and bounded: offers never reach pc, premiums fall (100k -> 41k a game under
congestion), contract counts stay far below the engine limits, and the rule is inert where the cheap drills are
below 80 % used and no miss happened there (m3: exactly 0.00).

## Reproduce

```sh
cd bot && go build -o /tmp/league ./cmd/league
P=../team/reports/trial/s40-params
RP="trial-regular-s2=$P/diana-fm0.json+trial-regular-s1=$P/diana-fm0.json+trial-andrei=$P/andrei-fm0.json+trial-andrei-s2=$P/andrei-fm0.json+trial-teamd-r=$P/ioan-fm0.json+trial-moto2-s2=$P/stefan1-fm0.json+trial-moto1=$P/stefan2-fm0.json"
for L in spice spice@params/c153-tight.json; do /tmp/league --lineup $L --room trialfield-s40-g12 --room-params "$RP" --games 32 --seed 153000 --out ${L##*/}.jsonl --fingerprint ${L##*/}.fp.json; done
python3 -I ../team/reports/c153/ab.py spice.jsonl:spice.fp.json c153-tight.json.jsonl:c153-tight.json.fp.json
# lab, paired by seed (a --grid value cannot hold "=": room params go in --cmd; stress seeds must differ from the
# plain-room seeds, or the later submission cancels the earlier runs as repeats)
lab submit 153 --run league --cpus 4 --mem 3G --cmd "python3 arena/gorun.py league --game-lines 300 --room-params $RP" --grid lineup=spice,spice@params/c153-tight.json --grid room=trialfield-s40-g12 --grid games=100 --grid seed=153700,153800
python3 -I team/reports/c153/labpair.py 9605,9606 9607,9608
# gauntlet: needs card/139's tune --variants and bot/tune/gauntlet (not on main; measured with them checked out)
lab submit <card> --run tune --cpus 6 --mem 4G --grid room=tune/gauntlet/sunday-all.json --grid variants=base+params/c153-tight.json --grid heldout-maps=0 --grid jitter=10 --grid clock-skew=10 --grid ticks=500 --grid heldout=140 --grid seed=153601,153602,153603,153604,153605,153606
python3 bot/tune/gauntlet/agg.py --runs 9595-9604 --ref base --exclude m3
```
