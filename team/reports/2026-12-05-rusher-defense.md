# Card #100: spice's auction against an early store rush (zoo `rusher`)

Branch `card/100`, built on main 60ef5ca (#78 ladder, #72, #86). Four switches, all **off by default**. With them off
spice plays exactly like main (identity check below). Code: `bot/internal/spice/auction_rush.go` (new) plus one-line
hooks in `auction.go` (`bidCap`: `topLift` and `endgameFloorOK`; the decisive bid: `sealFloor`),
`auction_guard.go` (`v2room.roomBy`, `v2RoomMedian` in `v2Rivals` and `v2Worth`) and `auction_ladder.go`. Params at
the end of `params.go`: `roomLiveOnly`, `endgameKeep`, `sealFloorMu`, `topLiftFrac`. Unit tests on hand-built sales:
`auction_rush_test.go`. Tools: `team/reports/100/pair_ab.py` (acceptance 1: room/control x variant/main on the same
games, with loss vs control, the A/B in each lineup and the diff-in-diff) and `team/reports/100/identity_check.py`.
No switch reads anything specific to the rusher (its share, steps or window). They read only what the room shows:
standing bids, closed prices, slots and cash.

## 1. The card's claims, checked on the g120 replay (likely, seed 99700, `--only 120`, main)

| claim | verdict | what the trace shows |
|---|---|---|
| Saffron Bazaar 58.4 k (40.6 k in control), Sunwake Waystation 60.1 k | **held** | The rusher's 50 k ceiling sets the floor, but a vanilla-gemini wins both, at 58.4 k / 60.1 k. Our cap on every two-zone store was 45,286, the first-store budget (0.5 x (100 k - 2 x wc)). |
| Lantern Outfitter: spice bid 29.6 k, lost to 32.6 k; in control 33.4 k won | **held** (29,637 vs 32,607; control 33,378) | |
| "Spice's room model reads those (inflated) prices" | **wrong for g120** | The room median was *lower* in the room (274.4) than in control (276.5) at r14. The rusher won no store before r23, so its bids never enter `w.room` (only winners' prices do). |
| It then pays 70.8 k for Juniper Bazaar (82 customers); one store, 82 vs 242 customers | **held** | r18: 70,840 for 82 customers. Lantern Trading Post (130 c), Thorn Market (232 c) and Lantern Market (174 c) were still to come. After that, cap 19,732 on everything. |

What actually decides g120 (the trace `SPICE_TRACE` was temporary; numbers are from it):
1. **r14, the composition of the sealed-bid contest.** `v2Amount` keeps the top 6 predicted rivals. In the room, the
   only rival with a price history and a free slot (vanilla-gemini-v2-2, 272/customer, predicted 30.5 k) ranks 7th,
   behind six unseen rivals predicted at the room median (30.9 k). Unseen rivals count only with part = 0.30. So the
   optimum shades to 29,637 (G = 0.34). In control the seen rival (vanilla-gemini-v2-3, 281/customer, 31.6 k) is in
   the top 6, which lifts the bid to 33,378. The rusher's role is indirect: other houses fill their slots in a
   different order.
2. **r17, shading on a store among the best left.** Cap 44,289, standing high 38,248. `v2Amount` bids 38,254 (base + 5)
   and loses to 42,669, arriving 77 ms before the deadline.
3. **r18, the no-store endgame clause.** Five chances left (≤ DNQSafetyRounds + 2), so `bidCap` lifts the cap to the
   standing high (70,839) although the store's worth was 27,193 and better stores were still to come.

On fresh seeds the single-rusher loss is **smaller than on the card** and it is not g120's "one store" pattern
(main, 192 games, local runs at seeds 100000 / 100200):

| suite | room vs control (main) | two-store games room/ctl | customers room/ctl | mean price of the 1st store |
|---|---|---|---|---|
| likely | -0.5 % [-2.7, +1.7] / -2.1 % [-4.1, -0.1] | 191/191, 188/191 | 370/373, 367/377 | 53.7 k / 52.7 k |
| finals40 | -2.2 % [-4.2, -0.2] / -3.3 % [-5.0, -1.5] | 192/192, 192/192 | 539/543, 544/553 | 40.1 k / 40.3 k |

We keep both slots and pay the same for them. The single-rusher loss is 1-2 % fewer customers: the rusher takes some
of the good stores. That cost is real but small. **Four** rushers are different (finals40, 128 games, seed 100000):
-15.9 % [-19.1, -12.7], 502 vs 590 customers. There spice pays *less* for its first store (37.4 k vs 41.6 k): its
first-store budget (~45 k) is below the ~50-55 k the rushers' 50 k ceilings make the two-zone stores cost, so it
loses every early good store and fills both slots late. Raising `firstStoreBudgetFrac` to 0.65 everywhere recovers
+4.5 % [+0.5, +8.5] in that room but costs -4.6 % [-7.3, -1.9] in control. That is why the lift below is
conditional. ladder-sq gives +2.6 % [+0.2, +5.0] in the same room.

## 2. The switches (each lead checked in the trace before it was built)

- `roomLiveOnly` (**lead 1b**): the room's price per customer is the median over the wins of houses that can still
  bid (a free slot and the minimum bid in cash). It falls back to every win while fewer than 3 are live. In g120 it
  changes r14 the other way round from the card's story: dropping the full houses' high prices (creeper 489, whale
  311) *lowers* the room median, the seen rival re-enters the top 6, and spice wins Lantern Outfitter at 33,468.
- `endgameKeep` (**lead 2**): in the no-store endgame, the "at least the standing high" floor no longer applies to a
  store that is worse than one still to come, when that high is above the first-store budget.
- `sealFloorMu` (**lead 3**): with no store and two contested rounds lost in a row, the decisive bid on a wanted store
  is at least (1 + mu) x the standing high, within the cap.
- `topLiftFrac` (**from the 4-rusher replays**): with no store, if a rival already stands at or above our cap on a
  wanted store, the first-store budget, not the store's worth, is what stops us. The cap may then rise to
  (1 + GuardMu) x the standing bid, within topLiftFrac x (free - 2 wc) and the store's worth.

### g120 before/after (likely, seed 99700, `--only 120`, one rusher)

| spice | score (rank of 20) | stores won: round, price, customers | customers | paid |
|---|---|---|---|---|
| main, control lineup | 1,523,037 (1) | Lantern Outfitter r14 33,378 / 112 c; Lantern Trading Post r20 52,060 / 130 c | 242 | 85,438 |
| **main, room** | **412,380 (15)** | Juniper Bazaar r18 70,840 / 82 c | **82** | 70,840 |
| roomLiveOnly | 1,440,796 (1) | Lantern Outfitter r14 33,468 / 112 c; Lantern Trading Post r20 54,829 / 130 c | 242 | 88,297 |
| endgameKeep | 1,048,335 (7) | Kestrel Market r19 43,915 / 67 c; Lantern Trading Post r20 46,657 / 130 c | 197 | 90,572 |
| sealFloorMu 0.15 | 1,428,650 (2) | Viper Market r17 43,986 / 112 c; Lantern Trading Post r20 46,586 / 130 c | 242 | 90,572 |
| topLiftFrac 0.65 | 412,380 (15) | unchanged (never fires: no early store had a standing bid above our cap) | 82 | 70,840 |

Three switches repair g120. Over 192-game samples, though, g120 is one game in a few hundred (section 3).

## 3. Development measurements (seed 100000, T = 500; the baseline is main = spice defaults, same games)

Total = sum us / sum base - 1, 95 % interval over games of the paired difference. Tails = games below 0.75 x the
baseline's control score, us/base. DNQ 0 in every cell.

### Acceptance 1: one rusher in the strong field (`team/reports/100/pair_ab.py`, 192 games)

The baseline's own loss (room vs control, main) is -0.52 % [-2.74, +1.70] on likely and -2.21 % [-4.24, -0.18] on
finals40.

| variant | suite | loss vs control: variant | A/B in the room | A/B in control | diff-in-diff | tails room us/base | run |
|---|---|---|---|---|---|---|---|
| roomLiveOnly | likely | -0.24 % | -0.08 % [-0.60, +0.45] | -0.37 % [-0.81, +0.07] | +0.29 % [-0.23, +0.81] | 6/6 | 6790 |
| roomLiveOnly | finals40 | -2.82 % | -0.58 % [-1.47, +0.31] | +0.04 % [-0.65, +0.73] | -0.61 % [-1.70, +0.48] | 10/8 | 6791 |
| endgameKeep | both | = main | 0 (never fires) | 0 | 0 | = | 6792, 6793 |
| sealFloorMu 0.15 | likely | -0.53 % | -0.00 % [-0.01, +0.00] | +0.01 % | -0.01 % | 6/6 | 6794 |
| sealFloorMu 0.15 | finals40 | = main | 0 (never fires) | 0 | 0 | = | 6795 |
| topLiftFrac 0.65 | likely | -0.67 % | -0.03 % [-0.36, +0.31] | +0.13 % [-0.09, +0.35] | -0.15 % [-0.62, +0.31] | 8/6 | 6796 |
| topLiftFrac 0.65 | finals40 | -2.04 % | +0.84 % [-0.74, +2.42] | +0.66 % [-0.69, +2.01] | +0.16 % [-1.52, +1.85] | 9/8 | 6797 |

**Acceptance 1 fails for every switch.** No A/B interval in the room excludes 0. On likely there is hardly a loss
to recover on fresh seeds.

### Acceptance 2: gauntlet `--baseline spice`, 128 games per room (four copies of the rival per room)

| variant | suite | control | covaliu | gta67 | rusher | rusher-mild | all rooms | tails | run |
|---|---|---|---|---|---|---|---|---|---|
| roomLiveOnly | finals40 | +0.1 % [-0.4, +0.6] | -0.0 % [-0.5, +0.4] | +0.1 % [-0.9, +1.1] | +0.6 % [-0.6, +1.8] | -0.2 % [-0.6, +0.2] | +0.1 % [-0.2, +0.4] | 81/83 | 6781 |
| roomLiveOnly | likely | +0.5 % [-0.3, +1.2] | **-1.6 % [-3.1, +0.0]** | +0.7 % [-1.4, +2.9] | -0.6 % [-1.6, +0.4] | -0.1 % [-1.0, +0.7] | -0.2 % [-0.9, +0.5] | 44/39 | 6782 |
| endgameKeep | both | 0 | 0 | 0 | 0 | 0 | 0 (never fires in 1,280 games) | = | 6783, 6784 |
| sealFloorMu 0.15 | finals40 | +0.0 % | +0.1 % | +0.5 % [-0.2, +1.3] | +0.2 % [-0.3, +0.7] | 0 | +0.2 % [-0.0, +0.4] | 80/83 | 6785 |
| sealFloorMu 0.15 | likely | 0 | +0.1 % | +0.3 % [-0.1, +0.6] | 0 | 0 | +0.1 % [-0.0, +0.2] | 37/39 | 6786 |
| **topLiftFrac 0.65** | finals40 | -0.1 % [-0.4, +0.1] | -0.2 % [-0.4, +0.0] | -0.2 % [-0.7, +0.3] | **+4.4 % [+0.8, +8.0]** | -1.2 % [-3.8, +1.4] | +0.4 % [-0.5, +1.4] | 75/83 | 6787 |
| topLiftFrac 0.65 | likely | +0.0 % [-0.0, +0.1] | -0.0 % | -0.1 % [-0.4, +0.1] | +0.0 % [-1.0, +1.0] | -0.1 % [-0.3, +0.1] | -0.0 % [-0.3, +0.2] | 40/39 | 6788 |

Rusher room tails with topLift on finals40: 31/41.

Reading: `endgameKeep` and `sealFloorMu` are g120 fixes. Their conditions (no store at the end of the sale; two
contested losses in a row, still no store) almost never occur on fresh seeds. `roomLiveOnly` moves nothing
reliably, and its only borderline cell is negative (covaliu likely). `topLiftFrac` is the one switch with an effect:
it recovers part of the four-rusher loss on finals40 and is flat elsewhere. Mechanism, from a local replay (finals40,
seed 100000, game 3, finals40-04, four rushers): the rushers stand at their 50,000 ceiling 7 s before the deadline on
every two-zone store. Main's cap is 42,809 (first-store budget), so it never bids. It wins Mirage Bazaar and Ember
Waystation late, at its cap, 42,809 each, against next bids of 37,009 and 25,004. With the lift, spice bids 50,017
at the snipe and wins Juniper Outfitter (two-zone) in round 3. Ember Waystation then costs 35,601: with one store
held, the cash left caps the bid. Result: 2.28 M -> 2.78 M, 452 -> 518 customers. The cost shows in other games:
an early buy at ~50 k can be a worse store than one main gets later for ~42 k (24 local games: +4.1 % [-2.6, +10.8];
rusher-mild, 48 games: +0.8 % [-3.7, +5.3]).

topLiftFrac shape (finals40 gauntlet, same seeds; likely is flat for all three):

| topLiftFrac | lift limit (100 k start) | rusher room | rusher-mild room | control | run |
|---|---|---|---|---|---|
| 0.55 | ~50 k: never beats a 50 k standing bid | +0.1 % [-0.1, +0.4] | -0.8 % [-3.0, +1.3] | 0.0 % | 6811 (likely 6812) |
| **0.65** | ~59 k | **+4.4 % [+0.8, +8.0]** | -1.2 % [-3.8, +1.4] | -0.1 % [-0.4, +0.1] | 6787 (likely 6788) |
| 0.75 | ~68 k | +3.8 % [+0.1, +7.5] | -1.5 % [-3.9, +1.0] | -0.1 % [-0.4, +0.1] | 6813 (likely 6814) |

The gain needs a lift limit above what the room's early buyers stand at. That is a question of how much of our cash
one store may take, not a constant of the rusher: any early buyer below ~59 k is beaten. The rusher-mild room is
slightly negative at every setting (never significant). There an early buy at 43-47 k sometimes takes a worse store
than the ~42 k ones main finds later.

## 4. Confirm of topLiftFrac 0.65 on fresh seeds (100800; nothing was chosen on them)

Acceptance 1, one rusher (`pair_ab.py`, 192 games, T = 500):

| suite | loss vs control: main / lift | A/B in the room | A/B in control | diff-in-diff | tails room us/base | run |
|---|---|---|---|---|---|---|
| finals40 | -1.89 % / -1.96 % | -0.11 % [-1.66, +1.44] | -0.04 % [-1.59, +1.50] | -0.06 % [-1.71, +1.58] | 11/10 | 6831 |
| likely | -0.67 % / -0.45 % | +0.23 % [-0.17, +0.62] | -0.00 % [-0.11, +0.11] | +0.23 % [-0.17, +0.62] | 6/7 | 6832 |

Acceptance 2, gauntlet `--baseline spice`, 128 games per room (DNQ 0 everywhere):

| suite | T | control | covaliu | gta67 | rusher | rusher-mild | all rooms | tails | run |
|---|---|---|---|---|---|---|---|---|---|
| finals40 | **500** | -0.1 % [-0.3, +0.1] | -0.0 % [-0.1, +0.0] | -0.3 % [-0.6, +0.1] | **+4.6 % [+1.4, +7.9]** | +0.3 % [-2.2, +2.7] | +0.8 % [+0.0, +1.6] | 25/32 (rusher) | 6827 |
| finals40 | 400 | -0.2 % [-0.4, +0.1] | +0.0 % | -0.3 % [-0.7, +0.1] | **+3.6 % [+0.4, +6.8]** | +0.5 % [-2.0, +3.1] | +0.7 % [-0.1, +1.5] | 31/26 | 6827 |
| finals40 | 200 | -0.2 % [-0.4, +0.1] | -0.0 % | -0.1 % | **+4.8 % [+1.9, +7.8]** | +0.1 % [-2.0, +2.3] | +0.8 % [+0.1, +1.6] | 17/23 | 6827 |
| finals40 | 50 | -0.2 % [-0.4, +0.0] | +0.0 % | -0.2 % | +2.3 % [-0.4, +5.0] | -0.6 % [-2.4, +1.3] | +0.2 % [-0.4, +0.9] | 15/16 | 6827 |
| likely | **500** | -0.0 % [-0.1, +0.0] | -0.2 % [-0.5, +0.1] | +0.1 % [-0.1, +0.3] | +1.1 % [-0.2, +2.4] | -0.3 % [-0.7, +0.0] | +0.1 % [-0.1, +0.4] | 21/28 (rusher) | 6828 |
| likely | 400 | +0.0 % | -0.2 % [-0.4, +0.1] | +0.1 % | +0.9 % [-0.2, +2.1] | -0.4 % [-0.8, +0.1] | +0.1 % [-0.1, +0.3] | 23/27 | 6828 |
| likely | 200 / 50 | -0.0 % / +0.0 % | -0.2 % / -0.1 % | +0.1 % / +0.0 % | +0.7 % / -0.0 % | -0.3 % / -0.1 % | +0.1 % / -0.0 % | | 6828 |
| finals40, jitter 150, skew 100 | 500 | +0.1 % [-0.1, +0.2] | +0.3 % [-0.0, +0.7] | -0.1 % [-0.5, +0.3] | +2.3 % [-1.5, +6.1] | -0.3 % [-3.0, +2.4] | +0.4 % [-0.4, +1.2] | 70/70 (all) | 6829 |
| likely, jitter 150, skew 100 | 500 | +0.2 % [-0.2, +0.5] | -0.1 % [-0.4, +0.1] | -0.3 % [-0.7, +0.1] | +0.8 % [-0.4, +2.0] | +0.0 % [-0.2, +0.3] | +0.1 % [-0.1, +0.4] | 65/67 (all) | 6830 |

The four-rusher gain on finals40 replicates on fresh seeds: +4.4 % (dev) and +4.6 % (confirm) at T = 500, rusher room
tails 41 -> 31 and 32 -> 25. It does not change the single-rusher room. The control interval is never below 0 in any
cell, so acceptance 2 holds. rusher-mild holds (finals40 +0.3 %; likely -0.3 % [-0.7, +0.0], the closest call).

**Identity** (`team/reports/100/identity_check.py --base 60ef5caa3f`, lab #6836): main vs card/100 with every switch
off, 32 games from seed 100500, for spice and spice@ladder-sq. Cells: control, warrior, covaliu-notoken, allin,
faulty-crash, gta67, rusher, rusher-mild (finals40 T = 500), the strong field with one rusher (likely T = 500),
likely T = 200 and `--scenarios`. Every house and every auction round is identical 32/32 in every cell, `--trace`
too, and the negative control differs: **ALL IDENTICAL**. The bot/ diff of main vs cf9f16a (where this branch
started) is empty, so every A/B above is against the bot that was on main. After the final `lab sync` (main 586a9c4, with #95's supply premiums) the check was rerun against that main: ALL IDENTICAL again (lab #6869). The A/Bs were not rerun on top of #95.

**Real engine** (breakage only, `c100-all.json` = every switch on, 10 s rounds, lab sim #6823/#6824): both matches
finished, rank 1 of 20, 2 stores, no errors.

## 5. Verdict and recommendation

- Leads: **1b** (room forecast only from houses that can still bid): the premise is wrong for g120 (the rusher's bids
  never reach the room's history) and the switch does nothing reliable. **2** (keep the cash for the 2nd slot): real in
  g120 (r18, 70.8 k), but on fresh seeds the condition never occurs (1,280 gauntlet + 768 pair games, zero changes). **3** (sealed
  floor above the high): real in g120 (r17), almost never triggered elsewhere (+0.1-0.2 %, n.s.).
- The single-rusher loss on fresh seeds is -0.5..-2.2 %, with two stores kept and the same prices paid (fewer
  customers, not overpaying). No switch closes it: **acceptance 1 fails** (no room A/B interval excludes 0).
- **topLiftFrac 0.65** passes acceptance 2 and recovers about a third of the four-rusher loss on finals40
  (+4.4 / +4.6 % on two seed sets), at no measurable cost elsewhere. It also passes the network cells, n.s.
- **Default: everything stays off** (acceptance 1 is not met, per the card's rule). `bot/params/c100-lift.json` is a
  low-risk opt-in for a field where several houses buy good stores early above our first-store budget. This overlaps
  with #108 / I22 (asymmetric store-1 cap): topLift is the reactive half ("higher only when a rival already stands
  above our cap on a wanted store"). It needs no forecast of which stores are top. Not measured here: lift on top of
  ladder-sq.
- Not fixed: the g120 contest-composition flaw (`v2Amount` ranks rivals by predicted bid, so six unseen rivals at
  part 0.30 crowd out a seen rival at full weight). It is game-specific luck in g120 and was not built (#86 showed
  contest-model changes do not pay).
