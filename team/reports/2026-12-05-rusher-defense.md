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

RESULTS_PLACEHOLDER
