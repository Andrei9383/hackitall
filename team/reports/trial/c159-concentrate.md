# Card #159: concentrate on a premium store when the room keeps paying for them

Off by default (`concFrac 0`; bit-identical to main: 24/24 games with every house's score identical, pb13 + mixed
finals40). Turned on by a params file. Code: `bot/internal/spice/auction_conc.go` (+ hooks in `auction_guard.go`
v2WorthGate and `auction.go`), tests `auction_conc_test.go`. A/B harness: `team/reports/trial/c159_ab.py`
(paired, same seeds, total score change with a Student-t 95 % interval, plus rank and P(1st) paired).

## The rule

Premium store = v2Pi >= `concPremMult` (1.6) x the median v2Pi of the map, and >= `concTopFrac` (0.75) x the best
premium store still unsold. While we hold no store, one round is open (sequential auction) and maxStores is 2:

- **heat**: at least `concHeatN` of the last `concWindow` premium closes went to a rival at >= `concHeatFrac` (0.65)
  x the starting cash (unsold or our own closes count as cold);
- **scarce**: rich rivals (a free slot, cash >= `concRichFrac` 0.7 x start) >= `concRichPer` x premium stores left.

When all three hold (prem, heat, scarce):

1. v2Worth's cash for that store rises from the split cap (`0.5 x (free - 2 wc)`, ~42k) to
   `min(free - concReserveWC x wc - min(cheapest alternative, concLeftMax x start), concFrac x free)` (~87k of 100k).
   Worth itself is not overridden: worth = H x pi - opportunity cost, so a short game still bids little.
2. Premium alternatives in the opportunity cost are priced at the room's clearing level (the hot closes' median),
   not at the ladder's 5-10k (that made every premium store look worth waiting for).
3. The decisive bid is at least `min(cap, level + 1)` (sealed, at the usual snipe time).
4. After a store won through the rule: slot 2 keeps `concReserveWC x wc` (not the base's 2 wc, which left ~0 and
   ended 83/200 pb13hot games with one store), premium alternatives cost the hot level, alternatives priced above our
   cash carry no opportunity cost. Rule 2 (wait for a better store) stays on: switching it off took the first
   affordable store (v2: s40-g12 -20 %, pb13 -16 %).

The desperate (DNQ) path is untouched and bypasses the rule (`concApplies` requires !desperate).

## Second opinion: the 2 wc reserve caps a 0.90 fraction at ~76.4k

Verified. v2WorthGate's slot cap is `frac x (free - (holding + k) x wc)`: with 100k, wc ~7.2-7.5k and 2 slots,
0.90 x (100k - 2 x 7.4k) = 76.6k; with the base frac 0.50 it is ~42k. The rule therefore bypasses the slot cap for
the gated store (point 1) instead of raising the fraction.

## Cash floor (opening supply)

Post-auction cash of 8-11k / 11-15k / 15-25k gives fill 1.000, 0 stockout ticks and final rating 4.92-4.96 in every
bucket (our sim, all c159 games). In the real game 20 many houses ran at 0.5-2k at tick 1 with fill 1.00. Neon's claim
(Diana 2 crashed with ~1k after an 84,863 round-1 bid) does not hold: that bid was in round 10, and houses with less
cash were fine. The floor is `concReserveWC` = 1 x wc (~7.2-7.5k) plus a leftover reserve <= 0.05 x start: ~12k left
after a ~88k win, above the ~6.6k lowest seen. GPT's point (0.97 x cash leaves 2.8k) does not apply: the rule never
bids above `free - wc - leftover`.

## Why the first version lost, and the heat window

v1 (fire on the first hot premium close, `concHeatN 1`) and v2 lost in s40 (-5 .. -20 %), pb13 (-5 .. -16 %) and
sunday-v2 (-12 %): in those fields the first premium stores clear at 76-84k, but the rich rivals then run out and the
later premium stores go for 15-45k; base spice already takes two of them (1.7-2.0 two-zone stores per game) and wins
P(1st) 0.83-0.87. In pb20 the late premium stores still clear at 70-84k (onestore and waiting rivals keep cash): base
spice gets a two-zone store in 52 % of games and P(1st) is 0.37.

`c159_gate_sim.py` on base-spice runs (16 games per room, seed 159700): "N of the last W premium closes won by a rival
at >= 65k" fires in pb20 / s40-g12 / pb13 / sunday-v2 / t24:

| policy | pb20 | s40-g12 | pb13 | sunday-v2 | t24 |
|---|---|---|---|---|---|
| 1 of 3 (v1) | 16/16 | 16/16 (139/205 later premium < 50k) | 16/16 | 15/16 | 15/16 |
| 3 of 3 | 16/16 | 7/16 | 3/16 | 5/16 | 4/16 |
| **4 of 4** | **16/16** (25/93 cheap later) | **3/16** | **0/16** | **1/16** | **0/16** |
| 5 of 5 | 10/16 | 1/16 | 0/16 | 0/16 | 0/16 |

At the 4-of-4 firing round, rich rivals / premium stores left is 1.6-2.8 in pb20 (one game 1.0, one 1.25) and
1.0-1.22 in s40: `c159-w4r` adds `concRichPer 1.25`.

Cold fields (games 7/12: premium at 15-60k) never see four hot closes in a row, so the rule stays off there; before
any evidence it is off (cautious default), and the bid level is the observed clearing level, not a fixed fraction.

## Results (lab, paired, same seeds; total score change % [95 %], P(1st) base -> var)

Code @ card/159 HEAD (rule 2 kept after a rule win). 100 games per cell (2 seeds x 50) unless noted; T = 500.

| room | c159-on (heat 1/3) | c159-w4 (4/4) | c159-w4r (4/4, rich 1.25) | **c159-w5 (5/5)** |
|---|---|---|---|---|
| **pb20** | +15.0 [+10.3, +19.6], .37->.64 | +9.3 [+5.3, +13.3], .37->.53 | +8.7 [+4.9, +12.5], .37->.53 | **+7.1 [+3.6, +10.6], .37->.51** |
| pb20-stress | +15.0 [+10.3, +19.7] | +9.2 [+5.2, +13.3] | +8.7 [+4.8, +12.5] | +7.2 [+3.6, +10.7], .36->.46 |
| pb20-weak | +20.6 [+15.6, +25.5], .28->.75 | +9.8 [+6.2, +13.5], .28->.52 | +9.5 [+5.9, +13.1], .28->.51 | **+7.2 [+4.1, +10.4], .28->.46** |
| pb13 | -6.1 [-10.0, -2.2] LOSS | 0.0 (never fires) | - | 0.0 (never fires) |
| s40-g12 | -7.7 [-11.5, -3.8] LOSS | -2.3 [-4.2, -0.3] LOSS | -0.45 [-1.19, +0.29] | **+0.1 [-0.1, +0.3]** |
| s40-g7 | -9.3 [-12.8, -5.9] LOSS | -2.2 [-3.9, -0.6] LOSS | -0.38 [-0.86, +0.11] | **-0.1 [-0.8, +0.6]** |
| sunday-v2 | -6.8 [-12.0, -1.6] LOSS | 0.0 (never fires) | - | 0.0 (never fires) |
| scrim-t24 / t26 | - | - | - | 0.0 / 0.0 (never fires) |

pb20 rank (c159-w5): 4.03 -> 3.22 (-0.81 [-1.27, -0.35]); pb20-weak 4.53 -> 3.36. The gate fires in 63-65 % of pb20 games
(+11 % [+6, +16] in those), 1-6 % of s40 games, 0 % of pb13. Two-zone stores won per game in pb20: 0.57 -> 0.83 (at
>= 60k: 0.09 -> 0.43); the rule's wins average ~80k.

Game length and supply (c159-w4, pb20, 50 games each): T=100 +6.3 [+2.4, +10.3], T=400 +10.8 [+5.4, +16.2], T=600
+11.8 [+5.9, +17.6]. With #153 tightSupply in both arms (c159-w4-tight vs c159-tight-base): pb20 +8.7 [+3.7, +13.7],
s40-g12 -3.2 [-6.5, +0.2]. c159-w5-tight vs c159-tight-base: pb20 +7.6 [+2.8, +12.3] (50 games), s40-g12 0.0 (never fires).

Regime flips (pb20, 100 games each; the field's sealed fractions on Diana/Erik/alphaZ/pi/Stefan/beta/Sniper shifted;
onestore seats unchanged; `--room-params` files in `c159-params/pb20-{m20,p08}.flag`; `--room-swap` is new in league):

| flip | c159-w4 | c159-w5 |
|---|---|---|
| fractions -0.20 (colder) | +0.2 [-0.2, +0.6] | +0.2 [-0.2, +0.7] (fires in 1 %) |
| fractions +0.08 (hotter) | +10.9 [+6.9, +14.8] | +6.5 [+3.1, +9.9], P(1st) .34->.43 |
| every sealer a Diana-style late waiter | +6.2 [+2.9, +9.6] | +5.3 [+2.1, +8.4], P(1st) .50->.59 |
| 3 copycats (Diana seats play the rule) | +10.3 [+6.5, +14.0], P(1st) .10->.25 | +7.3 [+3.9, +10.7], P(1st) .12->.20 (copies play c159-w5) |
| 8 copycats | 0.0 (no hot closes left: never fires) | - |

DNQ: 0 in every A/B cell above. Crowded suite (dnq_scan, rooms control/allin/gta67/covaliu, 128 games): DNQ 0 for
base, c159-w4 and c159-w4r (desperate bids 112 each, identical); earlier variants (on/h0/w2) 0 of 160.
One-store finishes: equal to base in every c159-w4/w5 cell (pb20 2/2, pb20-weak 4/4).

Earlier versions, for the record (same harness): v1 (no slot-2 fix) and v2 (rule 2 off after a rule win) lost
everywhere outside t24/g3/diverse-likely: v2 pb13 -16.2 [-18.9, -13.4], pb13-weak -11.3, pb13hot -13.1, s40-g12 -20.2
(first affordable store taken after the win). The v1 table is in the card notes.

## Placement (the objective: finish first)

P(1st) and our score minus the best rival's, paired per game (100 games per cell, T = 500, code @ card/159 with the
live-demand cap; `c159_ab.py` now reports both). c159-w5:

| room / variant | n | P(1st) base -> var [diff 95 %] | margin vs best rival base -> var [diff 95 %] | total % | DNQ b/v |
|---|---|---|---|---|---|
| pb20-copy3/c159-w5 | 100 | 0.12 -> 0.20 [+0.01, +0.15] | -512k -> -356k [+73k, +238k] | +7.3 | 0/0 |
| pb20-m20/c159-w5 | 100 | 0.49 -> 0.49 [+0.00, +0.00] | -112k -> -106k [-6k, +18k] | +0.2 | 0/0 |
| pb20-p08/c159-w5 | 100 | 0.34 -> 0.43 [+0.01, +0.17] | -230k -> -117k [+36k, +189k] | +6.5 | 0/0 |
| pb20-waiters/c159-w5 | 100 | 0.50 -> 0.59 [+0.00, +0.18] | -13k -> +66k [+5k, +154k] | +5.3 | 0/0 |
| trialfield-pb13/c159-w5 | 100 | 0.87 -> 0.87 [+0.00, +0.00] | +882k -> +882k [+0k, +0k] | +0.0 | 0/0 |
| trialfield-pb20-stress/c159-w5 | 100 | 0.36 -> 0.46 [+0.02, +0.18] | -112k -> +19k [+60k, +201k] | +7.2 | 0/0 |
| trialfield-pb20-weak/c159-w5 | 100 | 0.28 -> 0.46 [+0.10, +0.26] | -171k -> -21k [+83k, +217k] | +7.2 | 0/0 |
| trialfield-pb20/c159-w5 | 100 | 0.37 -> 0.51 [+0.06, +0.22] | -153k -> -20k [+57k, +208k] | +7.1 | 0/0 |
| trialfield-s40-g12-alive/c159-w5 | 100 | 0.85 -> 0.85 [+0.00, +0.00] | +508k -> +516k [-9k, +26k] | +0.2 | 0/0 |
| trialfield-s40-g12/c159-w5 | 100 | 0.83 -> 0.83 [+0.00, +0.00] | +508k -> +515k [-7k, +21k] | +0.1 | 0/0 |
| trialfield-s40-g7/c159-w5 | 100 | 0.90 -> 0.90 [+0.00, +0.00] | +491k -> +490k [-22k, +19k] | -0.1 | 0/0 |

c159-w4r (for comparison; c159-w4 loses P(1st) in s40-g12/-alive/g7: -0.09 / -0.09 / -0.06, all significant):

| room / variant | n | P(1st) | margin | total % | DNQ |
|---|---|---|---|---|---|
| pb20-copy3/c159-w4r | 100 | 0.12 -> 0.32 [+0.10, +0.30] | -512k -> -263k [+146k, +352k] | +11.8 | 0/0 |
| pb20-m20/c159-w4r | 100 | 0.49 -> 0.49 [+0.00, +0.00] | -112k -> -106k [-5k, +17k] | +0.2 | 0/0 |
| pb20-p08/c159-w4r | 100 | 0.34 -> 0.48 [+0.04, +0.24] | -230k -> -78k [+65k, +238k] | +10.2 | 0/0 |
| pb20-waiters/c159-w4r | 100 | 0.50 -> 0.61 [+0.02, +0.20] | -13k -> +78k [+11k, +172k] | +6.2 | 0/0 |
| trialfield-pb13/c159-w4r | 100 | 0.87 -> 0.87 [+0.00, +0.00] | +882k -> +882k [+0k, +0k] | +0.0 | 0/0 |
| trialfield-pb20-stress/c159-w4r | 100 | 0.36 -> 0.49 [+0.04, +0.22] | -112k -> +44k [+78k, +233k] | +8.7 | 0/0 |
| trialfield-pb20-weak/c159-w4r | 100 | 0.28 -> 0.51 [+0.14, +0.32] | -171k -> +10k [+106k, +256k] | +9.5 | 0/0 |
| trialfield-pb20/c159-w4r | 100 | 0.37 -> 0.53 [+0.07, +0.25] | -153k -> +7k [+79k, +241k] | +8.7 | 0/0 |
| trialfield-s40-g12-alive/c159-w4r | 100 | 0.85 -> 0.83 [-0.05, +0.01] | +508k -> +485k [-57k, +12k] | -0.5 | 0/0 |
| trialfield-s40-g12/c159-w4r | 100 | 0.83 -> 0.81 [-0.05, +0.01] | +508k -> +488k [-56k, +15k] | -0.5 | 0/0 |
| trialfield-s40-g7/c159-w4r | 100 | 0.90 -> 0.90 [+0.00, +0.00] | +491k -> +480k [-25k, +3k] | -0.4 | 0/0 |

Worst room by P(1st) change: c159-w5 0.00 (s40, pb13, colder pb20), c159-w4r -0.02 [-0.05, +0.01] (s40-g12), c159-w4
-0.09 [-0.15, -0.03]. Worst margin change: c159-w5 -1k [-22k, +19k] (s40-g7), c159-w4r -23k [-57k, +12k]. **c159-w5 has
the best worst room on both**; c159-w4r gains a little more in pb20 (P(1st) +0.16 vs +0.14).

Live-demand cap (GPT's replay of the real tapes): once the gate is on, the bid is at most the richest rival-with-a-
free-slot's cash + 1, so the floor falls on late lots with few rich rivals left. In the sim it never binds: pb20,
pb20-weak, s40-g12, s40-g7 identical to the uncapped numbers (`TestConcAmountLiveDemand`).

Premium capture and spend (c159-w5, pb20): two-zone stores won per game 0.57 -> 0.83 (at >= 60k: 0.09 -> 0.43); store
spend 53.9k -> 68.5k; the rule's wins average ~80k, so the partner store costs ~5-15k as before (per-store prices
are not in the harness rows).

## Neon turn 6, exploit rooms (final code)

What was real, each with a test in `auction_conc_test.go`:
- **A1 real (partly)**: the "rule won a store" flag lived only in memory; after a restart mid-auction slot 2 fell back to
  the base's 2 wc reserve (the one-store risk). Fixed: inferred from what the bot sees (it first saw the auction under
  way and holds a store it paid >= 0.65 x start for; works with o.Closed lost) (`TestConcRestart`). "Fires again" is not
  real: the rule needs holding 0.
- **A2 real**: the floor was exactly level + 1. Fixed: + a random increment up to `concJitterFrac` 0.015 x start (<= 1.5k),
  one draw per round from the seeded source (`TestConcJitter`); on in c159-w5 / w4r / top4.
- **A5 real**: the rule's bid can be spice's first of the auction (pb20 trace: rounds 1-12 all vetoed), so no RTT yet.
  Fixed: it then fires `domFirstLeadMs` (700 ms) early, as #131 does (`TestConcLeadColdRTT`).
- **A6 not real**: premium alternatives are priced at the level, so worth = H x (pi - pi_alt) + level >= level
  (`TestConcWorthAboveLevel`). A cheap one-zone alternative can still clamp it: that is the value model's call.
- Exploit (i) 5 whales + 14 cold: plausible, not fixed (needs per-rival observed-bid tracking; the live-demand cap only
  counts cash). (ii) rivals at 58-64.9k: below the heat threshold, the rule stays off = main's behaviour.

Exploit rooms (#91's barbell-gap x 3 in the field's last seats, via `--room-swap`; same seats as #91's lineups) and the
key rooms, 100 games each, with the fixes (`c159-top4` = 3 of the last 3 closes of the map's top-4 stores hot):

| room / variant | n | P(1st) base -> var [diff 95 %] | margin vs best rival base -> var [diff 95 %] | total % | DNQ b/v |
|---|---|---|---|---|---|
| exploit-pb13/c159-top4 | 100 | 0.11 -> 0.20 [+0.03, +0.15] | -1,070k -> -894k [+56k, +295k] | +5.7 | 0/0 |
| exploit-pb13/c159-w4r | 100 | 0.11 -> 0.11 [-0.04, +0.04] | -1,070k -> -1,024k [-50k, +140k] | +1.7 | 0/0 |
| exploit-pb13/c159-w5 | 100 | 0.11 -> 0.10 [-0.03, +0.01] | -1,070k -> -1,076k [-71k, +58k] | -0.3 | 0/0 |
| exploit-pb20/c159-top4 | 100 | 0.13 -> 0.22 [+0.02, +0.16] | -572k -> -457k [+51k, +179k] | +5.2 | 0/0 |
| exploit-pb20/c159-w4r | 100 | 0.13 -> 0.27 [+0.06, +0.22] | -572k -> -317k [+174k, +337k] | +11.6 | 0/0 |
| exploit-pb20/c159-w5 | 100 | 0.13 -> 0.25 [+0.04, +0.20] | -572k -> -383k [+112k, +266k] | +8.9 | 0/0 |
| exploit-s40-g12/c159-top4 | 100 | 0.39 -> 0.35 [-0.10, +0.02] | -191k -> -276k [-151k, -21k] | -3.1 | 0/0 |
| exploit-s40-g12/c159-w4r | 100 | 0.39 -> 0.37 [-0.05, +0.01] | -191k -> -194k [-35k, +28k] | -0.2 | 0/0 |
| exploit-s40-g12/c159-w5 | 100 | 0.39 -> 0.37 [-0.07, +0.03] | -191k -> -201k [-62k, +41k] | -0.6 | 0/0 |
| trialfield-pb13/c159-top4 | 100 | 0.87 -> 0.84 [-0.06, +0.00] | +882k -> +842k [-78k, -1k] | -0.7 | 0/0 |
| trialfield-pb13/c159-w4r | 100 | 0.87 -> 0.87 [+0.00, +0.00] | +882k -> +882k [+0k, +0k] | +0.0 | 0/0 |
| trialfield-pb13/c159-w5 | 100 | 0.87 -> 0.87 [+0.00, +0.00] | +882k -> +882k [+0k, +0k] | +0.0 | 0/0 |
| trialfield-pb20-stress/c159-top4 | 100 | 0.36 -> 0.47 [+0.03, +0.19] | -112k -> +23k [+67k, +203k] | +7.3 | 0/0 |
| trialfield-pb20-stress/c159-w4r | 100 | 0.36 -> 0.50 [+0.06, +0.22] | -112k -> +40k [+75k, +228k] | +7.9 | 0/0 |
| trialfield-pb20-stress/c159-w5 | 100 | 0.36 -> 0.49 [+0.05, +0.21] | -112k -> +44k [+81k, +231k] | +8.0 | 0/0 |
| trialfield-pb20/c159-top4 | 100 | 0.37 -> 0.47 [+0.02, +0.18] | -153k -> -20k [+60k, +206k] | +7.2 | 0/0 |
| trialfield-pb20/c159-w4r | 100 | 0.37 -> 0.53 [+0.07, +0.25] | -153k -> -0k [+72k, +233k] | +8.0 | 0/0 |
| trialfield-pb20/c159-w5 | 100 | 0.37 -> 0.51 [+0.06, +0.22] | -153k -> +10k [+83k, +243k] | +8.1 | 0/0 |
| trialfield-s40-g12/c159-top4 | 100 | 0.83 -> 0.83 [-0.03, +0.03] | +508k -> +500k [-40k, +23k] | -0.3 | 0/0 |
| trialfield-s40-g12/c159-w4r | 100 | 0.83 -> 0.81 [-0.05, +0.01] | +508k -> +485k [-60k, +13k] | -0.5 | 0/0 |
| trialfield-s40-g12/c159-w5 | 100 | 0.83 -> 0.83 [+0.00, +0.00] | +508k -> +515k [-7k, +21k] | +0.1 | 0/0 |
| trialfield-s40-g7/c159-top4 | 100 | 0.90 -> 0.89 [-0.03, +0.01] | +491k -> +479k [-32k, +9k] | -0.2 | 0/0 |
| trialfield-s40-g7/c159-w4r | 100 | 0.90 -> 0.89 [-0.03, +0.01] | +491k -> +470k [-53k, +11k] | -0.6 | 0/0 |
| trialfield-s40-g7/c159-w5 | 100 | 0.90 -> 0.90 [+0.00, +0.00] | +491k -> +490k [-22k, +19k] | -0.1 | 0/0 |

c159-w5 keeps the best worst room: P(1st) -0.02 [-0.07, +0.03] and margin -10k [-62k, +41k] in exploit-s40-g12, nothing
significant anywhere; +0.12 P(1st) in exploit-pb20. None of the variants answers barbell in pb13 (P(1st) 0.11):
c159-top4 helps there (+0.09) but loses margin in exploit-s40-g12 (-85k [-151k, -21k]) and pb13 (-40k). That weakness is
spice's decisive premium bid staying under its cap (#91), not this gate.

## Guards checked (neon / GPT reviews)

- Never overrides v2Worth: only the cash bound rises; worth = H x pi - opportunity cost (T=100 still +6.3 %).
- Hidden map: per neon's reading (neutralCustomers) no store is premium, so the rule never fires; not simulated here.
- Scarce maps / desperate: the rule requires !desperate; DNQ 0 (above).
- Flat one-zone maps: premium is by v2Pi; with no store >= 1.6 x median it never fires (not simulated). Wherever the
  gate stays off the game is bit-identical to base (every 0.0 cell above has 0 games with a score difference).
- Parallel rounds (ZONE_PARALLEL) and maxStores != 2: off (`concApplies`, test `TestConcGuards`).
- Neon's `lastStore` claim (auction.go ~677: false on a final parallel batch): not a bug for DNQ. With several rounds
  open the desperate bid waits for the retry-safe window (`EndsAt - max(lead, cool + 600 ms)`) unless a rival bid,
  then fires at full cap; one lost round still leaves the others. Main's behaviour is unchanged in this card.
- Reserves are in auctionWC and fractions of the starting cash (no absolute numbers).
- GPT: no k-th-richest ceiling (a floor variant was tried and dropped); the bid is the observed clearing level + 1,
  never a fixed fraction; reserve ~12k (not 0.97 x cash).

## Timing question

The rule takes the first premium store (>= 0.75 x the best still unsold) once the heat window is full, i.e. it waits
for evidence (base-run pb20: the 4/4 window fills in rounds 7-36, median ~16) and does not chase lower-tier premium stores. Diana's cheap-store-first
ordering is not built: slot 2 after a rule win is the base's (cheap leftover), which in pb20 ends with two stores as
often as base. A cheap-first variant is a follow-up.

## Recommendation

**Ship `bot/params/c159-w5.json` as the #159 option** (best worst room on P(1st) and margin, see Placement) (concFrac 0.92, 5 of the last 5 premium closes hot); with
#153 on, `c159-w5-tight.json`. Worst case over the 15 cells measured with it: s40-g7 -0.1 [-0.8, +0.6]; no cell is
significantly negative; every pb20 cell gains +5.3 .. +7.6 % (P(1st) +0.08 .. +0.18), including the hotter / waiter /
copycat flips; colder pb20 (-0.20) and every cold field (pb13, s40, sunday-v2, t24, t26) are unchanged or within
+-0.4 %. `c159-w4r` gains ~1.5 points more in pb20 (+8.7) at a worst cell of -0.45 [-1.19, +0.29]; `c159-w4` and
`c159-on` lose significantly in s40 / pb13 / sunday-v2 and should not ship.

Caveats: (1) scout's final-field gauntlet (tune#10082-10086) shows c159-w4 alone at +0.4 .. +2.9 % per shard, but on
top of the tuned t9080 params it adds ~0 (t9080 +4.8/+2.1/+2.4/+3.5/+3.2 vs t9080-w4 +4.8/+1.4/+2.7/+3.7/+3.2): the
rule pays only where the field keeps paying 70-90k for premium stores to the end. (2) The 5/5 window is chosen on
five sim fields (s40, pb13, sunday-v2, t24, pb20); a real field that pays hot early and goes cold late looks like s40
at 5/5 only if four early closes are hot, and then the cost measured there is -0.1 %. Use it if round-1 evidence
looks like game 20; it is harmless otherwise.

## Commands

    # A/B (on the lab; grid names are read as flags of the script)
    lab submit 159 --run league --cmd "python3 team/reports/trial/c159_ab.py --games 50 --var params/c159-w5.json" \
        --grid v=5 --grid room=trialfield-pb20,trialfield-s40-g12 --grid seed=159100,159150 --cpus 4
    # regime flips
    ... --room trialfield-pb20 --room-params $(cat team/reports/trial/c159-params/pb20-m20.flag)
    ... --extra=--room-swap=trial-regular-pb20=spice@params/c159-w5.json        # 3 copycats
    # pool
    python3 team/reports/trial/c159_ab.py --pool <lab logs>
    # gate window analysis on base runs
    python3 team/reports/trial/c159_gate_sim.py <league --out jsonl>...
