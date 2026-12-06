# Card #166: a cheap partner store before the premium store (and shading on non-premium bids)

Off by default (`partnerCapFrac 0`, `shadeMult 0`; 16/16 pb20 games bit-identical to c159-w5 with every house's score
equal). Code: `bot/internal/spice/auction_partner.go` (+ hooks in `auction.go`, `auction_conc.go` concApplies/concGate,
`auction_guard.go` v2WorthGate), tests `auction_partner_test.go`. Params on top of c159-w5: `bot/params/c166-p8r150.json`
(**the candidate**: partner + Sunday40 guard), `c166-s2.json` (slot-2 sniper-breaker), `c166-p8r150s2.json` (both),
`c166-p8.json` (partner without the guard), `c166-shade.json` / `c166-p8s.json` (shading); on the Sunday base
(sunday-rc2b + c159-w5): `c166-rc2b-w5.json` (reference), `c166-rc2b-p8r150.json`, `c166-rc2b-s2.json`,
`c166-rc2b-p8r150s2.json`. A/B: `team/reports/trial/c166_ab.py` (c159_ab.py keeping the
partner/shade report keys), placement table: `team/reports/trial/c166_place.py` (any two arms paired per game).

## Where the money goes (c159-w5 in pb20, 32 games with `--bid-log`, seed 166000)

- In the rounds spice wins, the visible high bid at its decision time is ~50 (one-zone) / ~1.1k (two-zone): the
  field bids sealed and late. Shading to "visible high + step" would have lost 17 of 37 one-zone wins.
- What the room paid for stores of similar size (price per expected customer, last 4-10 closes within +-50 %) is
  about what spice pays: capping at their max saves ~0.4-1k per store and loses none; at their 75th percentile x 1.2
  it saves ~3k per store and loses 3 of 51. The overpay against the runner-up (~10k one-zone, ~23k two-zone) is a
  selection effect (spice wins the rounds where the competition happened to be thin), not a price model error.
- Neon's suspect (the ladder model's b <= 1.2 clamp): with the ladder off (`ladderPrice 0, rivalCond 0`) the one-zone
  overpay goes 10.3k -> 8.5k only. Not the main source.
- The real leak is timing: in rounds 11-25 the room leaves non-premium stores at 0-2k (1.1-1.5 of every 5 go
  unsold), while spice buys 78 % of its stores in rounds >= 30 at 15-35k against the returning late sealers.

## The rules

**(b) cheap partner** (`partnerCapFrac 0.08`): holding no store (2 slots, sequential rounds), on a non-premium store
(v2Pi < #159's premium threshold) with v2Pi >= `partnerShare` (0.95) x the map's median v2Pi, while premium stores are
still to come, once >= `partnerHeatN` (3) of the last `partnerWindow` (4) premium closes went to a rival at >= 0.65 x
the starting cash: bid x = max(1.12 x visible high + 25, 0.03 x start) at the usual snipe time if x <= 0.08 x start,
else pass. Cold fields (s40, pb13, sunday-v2) never show three hot premium closes in four, so slot 1 stays free for
the two cheap two-zone stores spice takes there.

**Slot 2 after the partner**: #159's gate may act holding the partner (free cash >= 0.82 x start), on the partner's
heat evidence (3 of 4) even before #159's 5-of-5 window fills, with the cash free - 1 wc (at most 0.92 x free) and the
reference alternative of the two-slot case (refRank at omega 0.35). Without these two the partner hurt: the gate came on
too late or worth stopped at 60-76k against premium stores clearing at 80k, and 51 of 96 partner games ended with a
late one-zone store instead (-245k in those games; pb20 total -1.4 %).

**Sunday40 guard** (`partnerRichPer 1.5`): the partner rule also needs rivals with a free slot and >= 0.7 x start >=
1.5 x the premium stores left (neon's 1.50; in s40 the ratio is 1.0-1.45 when the heat shows, in pb20 1.6-2.8). Without
it c166-p8 lost s40-g12 / -alive / g7 (lab, below); with it s40-g12-alive is bit-identical to c159-w5 (64 games
local) and pb20 keeps +5.8 % [+0.7, +10.9], P(1st) 0.45 -> 0.54 (96 games local; 1.25 = unguarded p8 there).

**Slot-2 sniper-breaker** (`slot2HeatN 2`, neon turn 7 rule 2a): the same slot-2 gate holding ANY non-premium store
(not only the partner), with >= 2 hot of the last 4 premium closes, free cash >= 0.82 x start. Hardly fires in the
trialfield pb20 room (32 games local: -0.2 % [-0.5, +0.1], P(1st) equal): measured in the exploit rooms.

**(a) shading** (`shadeMult 1.2`): on a non-premium store with >= free slots + 2 comparable stores (v2Pi >= 0.8 x)
still to sell, outside the endgame, the decisive bid is at most 1.2 x the 75th percentile of the rivals' price per
expected customer on the last 4 similar-size closes (>= 3 seen), times the store's expected customers. Never on a
premium store, the desperate path or the partner.

## Local iterations (pb20, 96 games, seed 166100, paired vs c159-w5)

| variant | P(1st) | margin vs best rival | total |
|---|---|---|---|
| p8, before the slot-2 fixes | 0.45 -> 0.45 | -44k -> -111k | -1.4 % [-7.0, +4.3] |
| p8 + slot-2 heat from the partner | 0.45 -> 0.56 | -44k -> +4k | +4.1 % [-1.4, +9.6] |
| **p8 + slot-2 heat + two-slot reference** | **0.45 -> 0.57 [+0.00, +0.25]** | **-44k -> +50k** | **+7.1 % [+1.7, +12.5]** |
| p8h4 (partner on 4 of 4) | 0.45 -> 0.50 | -44k -> -50k | +0.3 % |
| shade alone (32 games) | 0.56 -> 0.56 | -40k -> -42k | -0.2 % [-0.9, +0.4] (fires 0.3 x a game) |

In the p8 games: partner won in 94 % at 2.9k average; partner + premium store (56 of 96): +262k, rank 2.93 -> 1.25.

## Placement on the lab (paired, same seeds, 2 x 50 games per cell)

### On the Sunday base: sunday-rc2b + c159-w5 (ref = `c166-rc2b-w5.json`), code @ 614c796

| room | variant vs ref | n | P(1st) ref -> var [diff 95 %] | margin vs best rival ref -> var [diff 95 %] | total % [95 %] | DNQ ref/var |
|---|---|---|---|---|---|---|
| pb20-copy3 | c166-rc2b-s2 vs rc2b-w5 | 100 | 0.41 -> 0.48 [-0.00, +0.14] | -136k -> -50k [+24k, +147k] | +3.4 [+1.1, +5.6] | 0/0 |
| pb20-p08 | c166-rc2b-s2 vs rc2b-w5 | 100 | 0.47 -> 0.56 [+0.03, +0.15] | -22k -> +67k [+30k, +147k] | +3.9 [+1.7, +6.1] | 0/0 |
| trialfield-pb13 | c166-rc2b-s2 vs rc2b-w5 | 100 | 0.91 -> 0.91 [+0.00, +0.00] | +1276k -> +1274k [-29k, +24k] | -0.1 [-0.7, +0.5] | 0/0 |
| trialfield-pb20 | c166-rc2b-s2 vs rc2b-w5 | 100 | 0.51 -> 0.57 [+0.00, +0.12] | +60k -> +138k [+30k, +126k] | +3.1 [+1.2, +5.0] | 0/0 |
| trialfield-pb20-stress | c166-rc2b-s2 vs rc2b-w5 | 100 | 0.58 -> 0.65 [+0.02, +0.12] | +98k -> +178k [+32k, +129k] | +3.0 [+1.2, +4.9] | 0/0 |
| trialfield-pb20-weak | c166-rc2b-s2 vs rc2b-w5 | 100 | 0.63 -> 0.72 [+0.03, +0.15] | +119k -> +200k [+30k, +132k] | +4.4 [+2.1, +6.8] | 0/0 |
| trialfield-s40-g12 | c166-rc2b-s2 vs rc2b-w5 | 100 | 0.78 -> 0.78 [+0.00, +0.00] | +539k -> +539k [+0k, +0k] | +0.0 [+0.0, +0.0] | 0/0 |
| trialfield-s40-g12-alive | c166-rc2b-s2 vs rc2b-w5 | 100 | 0.79 -> 0.79 [+0.00, +0.00] | +529k -> +529k [+0k, +0k] | +0.0 [+0.0, +0.0] | 0/0 |
| trialfield-s40-g7 | c166-rc2b-s2 vs rc2b-w5 | 100 | 0.90 -> 0.90 [+0.00, +0.00] | +629k -> +629k [+0k, +0k] | +0.0 [+0.0, +0.0] | 0/0 |
| trialfield-sunday-v2 | c166-rc2b-s2 vs rc2b-w5 | 100 | 0.91 -> 0.91 [+0.00, +0.00] | +684k -> +683k [-2k, +0k] | -0.1 [-0.1, +0.0] | 0/0 |
| pb20-copy3 | c166-rc2b-p8r150 vs rc2b-w5 | 100 | 0.41 -> 0.49 [-0.03, +0.19] | -136k -> -1k [-0k, +270k] | +4.7 [-0.4, +9.9] | 0/0 |
| pb20-p08 | c166-rc2b-p8r150 vs rc2b-w5 | 100 | 0.47 -> 0.46 [-0.12, +0.10] | -22k -> +7k [-86k, +143k] | +2.3 [-1.8, +6.3] | 0/0 |
| trialfield-pb13 | c166-rc2b-p8r150 vs rc2b-w5 | 100 | 0.91 -> 0.91 [+0.00, +0.00] | +1276k -> +1269k [-24k, +9k] | -0.1 [-0.4, +0.2] | 0/0 |
| trialfield-pb20 | c166-rc2b-p8r150 vs rc2b-w5 | 100 | 0.51 -> 0.61 [-0.01, +0.21] | +60k -> +119k [-49k, +167k] | +3.5 [-0.6, +7.6] | 0/0 |
| trialfield-pb20-stress | c166-rc2b-p8r150 vs rc2b-w5 | 100 | 0.58 -> 0.65 [-0.04, +0.18] | +98k -> +161k [-36k, +163k] | +3.4 [-0.7, +7.4] | 0/0 |
| trialfield-pb20-weak | c166-rc2b-p8r150 vs rc2b-w5 | 100 | 0.63 -> 0.63 [-0.11, +0.11] | +119k -> +162k [-78k, +165k] | +3.8 [-0.8, +8.3] | 0/0 |
| trialfield-s40-g12 | c166-rc2b-p8r150 vs rc2b-w5 | 100 | 0.78 -> 0.78 [+0.00, +0.00] | +539k -> +539k [+0k, +0k] | +0.0 [+0.0, +0.0] | 0/0 |
| trialfield-s40-g12-alive | c166-rc2b-p8r150 vs rc2b-w5 | 100 | 0.79 -> 0.79 [+0.00, +0.00] | +529k -> +529k [+0k, +0k] | +0.0 [+0.0, +0.0] | 0/0 |
| trialfield-s40-g7 | c166-rc2b-p8r150 vs rc2b-w5 | 100 | 0.90 -> 0.90 [+0.00, +0.00] | +629k -> +629k [+0k, +0k] | +0.0 [+0.0, +0.0] | 0/0 |
| trialfield-sunday-v2 | c166-rc2b-p8r150 vs rc2b-w5 | 100 | 0.91 -> 0.91 [+0.00, +0.00] | +684k -> +685k [-0k, +1k] | +0.0 [-0.0, +0.0] | 0/0 |
| pb20-copy3 | c166-rc2b-p8r150s2 vs rc2b-w5 | 100 | 0.41 -> 0.51 [-0.01, +0.21] | -136k -> +16k [+15k, +288k] | +5.3 [+0.0, +10.5] | 0/0 |
| pb20-p08 | c166-rc2b-p8r150s2 vs rc2b-w5 | 100 | 0.47 -> 0.47 [-0.11, +0.11] | -22k -> +21k [-75k, +159k] | +2.8 [-1.4, +7.0] | 0/0 |
| trialfield-pb13 | c166-rc2b-p8r150s2 vs rc2b-w5 | 100 | 0.91 -> 0.91 [+0.00, +0.00] | +1276k -> +1266k [-41k, +21k] | -0.2 [-0.9, +0.5] | 0/0 |
| trialfield-pb20 | c166-rc2b-p8r150s2 vs rc2b-w5 | 100 | 0.51 -> 0.61 [-0.01, +0.21] | +60k -> +124k [-45k, +172k] | +3.6 [-0.5, +7.7] | 0/0 |
| trialfield-pb20-stress | c166-rc2b-p8r150s2 vs rc2b-w5 | 100 | 0.58 -> 0.65 [-0.04, +0.18] | +98k -> +167k [-30k, +170k] | +3.5 [-0.5, +7.6] | 0/0 |
| trialfield-pb20-weak | c166-rc2b-p8r150s2 vs rc2b-w5 | 100 | 0.63 -> 0.63 [-0.11, +0.11] | +119k -> +171k [-70k, +175k] | +4.2 [-0.4, +8.8] | 0/0 |
| trialfield-s40-g12 | c166-rc2b-p8r150s2 vs rc2b-w5 | 100 | 0.78 -> 0.78 [+0.00, +0.00] | +539k -> +539k [+0k, +0k] | +0.0 [+0.0, +0.0] | 0/0 |
| trialfield-s40-g12-alive | c166-rc2b-p8r150s2 vs rc2b-w5 | 100 | 0.79 -> 0.79 [+0.00, +0.00] | +529k -> +529k [+0k, +0k] | +0.0 [+0.0, +0.0] | 0/0 |
| trialfield-s40-g7 | c166-rc2b-p8r150s2 vs rc2b-w5 | 100 | 0.90 -> 0.90 [+0.00, +0.00] | +629k -> +629k [+0k, +0k] | +0.0 [+0.0, +0.0] | 0/0 |
| trialfield-sunday-v2 | c166-rc2b-p8r150s2 vs rc2b-w5 | 100 | 0.91 -> 0.91 [+0.00, +0.00] | +684k -> +684k [-2k, +1k] | -0.1 [-0.1, +0.0] | 0/0 |

Worst room by P(1st) change: s2 0.00
(s40 / pb13 / sunday-v2 bit-identical or within 0.1 %), p8r150 -0.01 [-0.12, +0.10] (pb20-p08), p8r150s2 0.00.
**s2 is the only variant whose every pb20 cell is significantly positive** (P(1st) +0.06 .. +0.09, margin +78k .. +89k,
CI > 0); the partner's point gains on this base are similar in P(1st) but noisier (CI crosses 0) and nil in pb20-weak
and p08. p8r150s2 behaves like p8r150 (after a partner the slot-2 gate is the partner's).

### Exploit rooms (`tune --room params/zoo/exploit-rooms.json --eval`, 100 held-out games per room, ref rc2b-w5)

Win % (= P(1st)) ref -> var and the score-ratio change (`*` = CI excludes 0); DNQ 0 everywhere.

| room | rc2b-p8r150 (tune#10318) | rc2b-s2 (tune#10319) | **rc2b-p8r150s2** (tune#10320) |
|---|---|---|---|
| exploit-pb20 | 22 -> 38, +0.077* | 22 -> 27, +0.033* | **22 -> 38, +0.077*** |
| exploit-pb13 | 27 -> 35, +0.030 | 27 -> 33, +0.046* | **27 -> 38, +0.047*** |
| exploit-s40-g12 | 50 -> 50, 0.000 | 50 -> 50, +0.001 | 50 -> 50, +0.001 |
| exploit-mixed (finals40) | 66 -> 66, +0.001 | 66 -> 66, -0.000 | 66 -> 66, +0.001 |
| ALL (rank) | 41.2 -> 47.2, rank -0.36 | 41.2 -> 44.0, rank -0.23 | **41.2 -> 48.0, rank -0.41** |

DNQ (dnq_scan, rooms control/allin/gta67/covaliu, finals40 suite, 256 games, league#10321, rc2b-p8r150s2): 0 DNQ,
0 one-store games, 0 desperate / failsafe bids.

### On c159-w5 (code @ a3bb9a9, before the Sunday40 guard; ref = c159-w5, and c159-w5 vs main)

| room | variant vs ref | n | P(1st) ref -> var [diff 95 %] | margin vs best rival ref -> var [diff 95 %] | total % [95 %] | DNQ ref/var |
|---|---|---|---|---|---|---|
| trialfield-s40-g12 | c159-w5 vs main | 100 | 0.79 -> 0.76 [-0.06, +0.00] | +510k -> +471k [-83k, +5k] | -1.1 [-2.3, -0.0] | 0/0 |
| trialfield-s40-g12-alive | c159-w5 vs main | 100 | 0.79 -> 0.77 [-0.05, +0.01] | +490k -> +454k [-81k, +7k] | -1.1 [-2.2, -0.0] | 0/0 |
| trialfield-s40-g7 | c159-w5 vs main | 100 | 0.82 -> 0.80 [-0.05, +0.01] | +456k -> +433k [-52k, +8k] | -0.4 [-1.3, +0.4] | 0/0 |
| pb20-m20 | c159-w5 vs main | 100 | 0.42 -> 0.42 [+0.00, +0.00] | -99k -> -99k [+0k, +0k] | +0.0 [+0.0, +0.0] | 0/0 |
| trialfield-pb13 | c159-w5 vs main | 100 | 0.78 -> 0.78 [+0.00, +0.00] | +859k -> +859k [+0k, +0k] | +0.0 [+0.0, +0.0] | 0/0 |
| trialfield-sunday-v2 | c159-w5 vs main | 100 | 0.81 -> 0.81 [+0.00, +0.00] | +580k -> +580k [+0k, +0k] | +0.0 [+0.0, +0.0] | 0/0 |
| pb20-copy3 | c159-w5 vs main | 100 | 0.14 -> 0.15 [-0.06, +0.08] | -613k -> -515k [+15k, +181k] | +4.5 [+0.8, +8.1] | 0/0 |
| trialfield-pb20-stress | c159-w5 vs main | 100 | 0.41 -> 0.46 [-0.04, +0.14] | -114k -> -8k [+35k, +178k] | +6.8 [+3.4, +10.1] | 0/0 |
| pb20-waiters | c159-w5 vs main | 100 | 0.43 -> 0.53 [+0.02, +0.18] | -99k -> -35k [+1k, +127k] | +2.4 [-0.3, +5.2] | 0/0 |
| trialfield-pb20 | c159-w5 vs main | 100 | 0.35 -> 0.45 [+0.01, +0.19] | -161k -> -50k [+35k, +186k] | +6.9 [+3.6, +10.3] | 0/0 |
| pb20-p08 | c159-w5 vs main | 100 | 0.29 -> 0.40 [+0.03, +0.19] | -274k -> -130k [+47k, +241k] | +7.2 [+3.1, +11.2] | 0/0 |
| trialfield-pb20-weak | c159-w5 vs main | 100 | 0.38 -> 0.52 [+0.05, +0.23] | -169k -> -66k [+36k, +170k] | +6.6 [+3.6, +9.7] | 0/0 |
| trialfield-s40-g12 | c166-p8 vs c159-w5 | 100 | 0.76 -> 0.69 [-0.12, -0.02] | +471k -> +360k [-196k, -27k] | -2.5 [-4.4, -0.5] | 0/0 |
| trialfield-s40-g12-alive | c166-p8 vs c159-w5 | 100 | 0.77 -> 0.70 [-0.12, -0.02] | +454k -> +347k [-188k, -26k] | -2.5 [-4.4, -0.5] | 0/0 |
| trialfield-s40-g7 | c166-p8 vs c159-w5 | 100 | 0.80 -> 0.75 [-0.09, -0.01] | +433k -> +405k [-64k, +7k] | -1.3 [-2.5, -0.2] | 0/0 |
| trialfield-pb13 | c166-p8 vs c159-w5 | 100 | 0.78 -> 0.77 [-0.03, +0.01] | +859k -> +840k [-64k, +26k] | -0.6 [-1.3, +0.2] | 0/0 |
| trialfield-sunday-v2 | c166-p8 vs c159-w5 | 100 | 0.81 -> 0.80 [-0.03, +0.01] | +580k -> +583k [-5k, +10k] | +0.0 [-0.1, +0.2] | 0/0 |
| pb20-m20 | c166-p8 vs c159-w5 | 100 | 0.42 -> 0.47 [-0.03, +0.13] | -99k -> -16k [-10k, +176k] | +4.1 [+0.9, +7.3] | 0/0 |
| pb20-waiters | c166-p8 vs c159-w5 | 100 | 0.53 -> 0.60 [-0.06, +0.20] | -35k -> +42k [-26k, +180k] | +6.0 [+1.7, +10.3] | 0/0 |
| trialfield-pb20-weak | c166-p8 vs c159-w5 | 100 | 0.52 -> 0.65 [+0.01, +0.25] | -66k -> +129k [+82k, +309k] | +9.6 [+4.7, +14.4] | 0/0 |
| pb20-p08 | c166-p8 vs c159-w5 | 100 | 0.40 -> 0.54 [+0.02, +0.26] | -130k -> +66k [+43k, +348k] | +11.6 [+5.5, +17.7] | 0/0 |
| trialfield-pb20 | c166-p8 vs c159-w5 | 100 | 0.45 -> 0.59 [+0.02, +0.26] | -50k -> +61k [-29k, +249k] | +7.6 [+2.3, +12.9] | 0/0 |
| trialfield-pb20-stress | c166-p8 vs c159-w5 | 100 | 0.46 -> 0.67 [+0.09, +0.33] | -8k -> +100k [-19k, +235k] | +7.2 [+2.1, +12.4] | 0/0 |
| pb20-copy3 | c166-p8 vs c159-w5 | 100 | 0.15 -> 0.43 [+0.17, +0.39] | -515k -> -66k [+302k, +596k] | +21.1 [+14.6, +27.7] | 0/0 |

c166-p8 here is the partner without `partnerRichPer`: it lost s40 (fixed by the guard, see the rules). c166-p8s
(with shading) was identical to c166-p8 in every cell (shading never changed a lab bid).


## Recommendation

**Ship `bot/params/c166-rc2b-p8r150s2.json`** = sunday-rc2b + c159-w5 + `partnerCapFrac 0.08, partnerRichPer 1.5,
slot2HeatN 2` (or the same three keys on whatever base scout picks; on c159-w5 alone: `c166-p8r150s2.json`).
Worst room by P(1st) change 0.00 (s40-g12 / -alive / g7 bit-identical, pb13 / sunday-v2 / exploit-s40 / exploit-mixed
within 0.2 %); gains wherever the premium tier stays hot: trialfield pb20 / stress P(1st) +0.10 / +0.07, copy3 +0.10,
exploit-pb20 22 -> 38 %, exploit-pb13 27 -> 38 %; DNQ 0 in every cell and in the crowded scan. The trialfield
P(1st) gains on this base are not individually significant (100 games, CI crosses 0 in pb20 cells) while the exploit
rooms are. Risk-averse alternative: `c166-rc2b-s2.json` (slot-2 breaker alone): every pb20 cell significantly up
(P(1st) +0.06 .. +0.09, margin +78k .. +89k, CI > 0), nothing else changes, but a smaller gain in the exploit rooms.
Do not ship `c166-p8` (no Sunday40 guard: s40 -0.07 P(1st), significant) or the shading (inert).

Caveats: the partner's floor bid (0.03 x start) is public at the snipe time like any bid; pb20-weak and pb20-p08 show
no P(1st) gain from the partner on the rc2b base (the tuned rc2b already wins 0.47-0.63 there). The slot-2 cash rule
(free - 1 wc, refRank at omega 0.35) leaves ~10k after a ~85k premium win, as #159's slot 1 does.

## Commands

    lab submit 166 --run league --cpus 4 --cmd "python3 team/reports/trial/c166_ab.py --games 50 --base params/c166-rc2b-w5.json \
        --var params/c166-rc2b-p8r150.json+params/c166-rc2b-s2.json+params/c166-rc2b-p8r150s2.json" \
        --grid arm=rc2b --grid room=trialfield-pb20,... --grid seed=166100,166150
    # flips: ... --room trialfield-pb20 --label pb20-p08 --room-params $(cat team/reports/trial/c159-params/pb20-p08.flag)
    #        ... --label pb20-copy3 --extra=--room-swap=trial-regular-pb20=spice@params/c159-w5.json   (+ a distinct --grid flip=X)
    lab submit 166 --run tune --grid room=params/zoo/exploit-rooms.json --grid base=params/c166-rc2b-w5.json \
        --grid eval=params/c166-rc2b-p8r150s2.json --grid heldout=400
    python3 -I team/reports/trial/c166_place.py --ref main <lab logs>     # placement table (base arm = "main")

Note: grid runs with the same parameters replace each other even with a different --cmd: give each flip its own
dummy grid key.
