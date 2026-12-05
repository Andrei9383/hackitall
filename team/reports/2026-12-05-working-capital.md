# Working capital after the auction (card #80)

Question: does any spice auction path spend so much that the first prepaid contracts cannot be paid (rival covaliu's
"cash cliff": 3k left after the auction -> 0.18M, 5k left -> 2.11M)?

Short answer: **no reachable failure.** Spice has a cliff of its own, but much lower (about 1-2k with two stores in
long games), and every auction path stops far above it: in every game measured spice ends the auction with
at least 2 x wc (8-39k), wc being the map-derived working-capital reserve. Nothing was changed in the bot.

## 1. The rival's claim, checked at the source

Source: covaliu `RESEARCH.md` lines 267 and 288-315 (their repo, read only; their code was neither built nor run).

| Claim (as relayed on the card) | Verdict | Evidence |
|---|---|---|
| 3k left -> 0.18M, 5k left -> 2.11M | **holds, for their bot only** | RESEARCH.md:296/299: their `cmd/sim`, map `final`, mix `weak`, seed 4242, 48 games, 500 ticks (`cmd/sim/main.go:148`), config `{"AuctionReserve":R,"Alpha":1.0,"ShareBase":1.6}` forcing one top store + R cash |
| it is about working capital for the first contracts | **wrong** | their own diagnosis (RESEARCH.md:305-314): `RatingWeight` 0.3 -> 2.12M at R = 3k, `RatingWeight` 0 -> 1.98M ("cliff gone"), while `MinContractQty`, `FlowMult`, `MinDur` change nothing: "the cliff is the rating term, not the contract plumbing". Their pricing credits 55 x 3.08 = 170 ticks of rating value (`brain.go:94`, objective at `brain.go:438`) and sells its tiny stock to buy rating instead of rebuilding cash |
| it threatens a failsafe win | holds for them | `FailsafeKeep: 3000` (`brain.go:99`) sits on their cliff |
| transfers to spice | **partly**: the mechanism exists in spice, the threshold does not transfer | section 3 |

## 2. Every spice path that can spend near-all cash, and what it keeps

`free` = balance - cash committed to rounds we lead; `wc` = `model.workingCapital` (`model.go:549`): neutral
customers x demand x (1 - p/r) x 1.5 x (cheapest price + 1) x `WorkingCapitalTicks` (3). It comes from the map,
not a constant: 4.2k-10.4k on finals40 maps.

| Path | Code | Keeps (worst case) |
|---|---|---|
| never-DNQ panic (`desperate`, no store yet) | `auction.go:256-258` | max(free - wc, free/2) spent -> keeps **min(wc, free/2)** |
| v2 end window with no store (`holding == 0`, last rounds) | `auction.go:262-267` | base only if base <= free - wc; legacy cap keeps wc x (holding+1) -> **wc** |
| v2 opportunity-cost cap (`v2Worth` avail) | `auction_guard.go:759-769` | free - wc x (holding+1) - next slots' prices - (k-1) x wc -> **2 x wc** for the first store, **2 x wc** for the second |
| Slot1BudgetGuard (#63) | `auction_guard.go:761-766` | 0.5 x (free - (holding+k) x wc): keeps **more** than the above |
| legacy cap / rule 3 | `auction.go:311-315`, `auction_guard.go:302, 401` | free - wc x (holding+1); first of two: 0.5 x (free - 2 wc) |
| richest-rival + 1, free-slot minimum, MaxBid | `auction.go:272-281` | only lower a cap |

Unit test `TestAuctionPathsLeaveWorkingCapital` (`bot/internal/spice/workcap_test.go`) pins these floors over
3 parameter sets (default, v2 off, Slot1BudgetGuard off) x 0/1 store owned x calm / last-store / rich-rival x
cash 8k-100k x 9 stores on sale: no cap leaves less than its floor. Worst leftovers seen: 0.74 x wc (panic, only
when free < 2 x wc, i.e. 8k left with no store) and 1.48 x wc on every other path.

The first contract cycle (`supply.go`): spice signs at tick 0 with all its cash minus `CashReserve` (200);
HighPenGuard (`supply.go:1090`) uses only 55 % of it when the balance is under 30 % of the start and the cancel
penalty is unknown. When cash is short, `contract` (`supply.go:1378`) first shortens (down to 5 ticks) then
shrinks the quantity: it never refuses to sign while one unit for 5 ticks is affordable. So "cannot afford the
first contracts" means smaller contracts, not none.

## 3. Measurements

### 3a. Natural post-auction cash (where spice really ends)

Local smoke, finals40, seeds 80000-80015, rooms control / allin / whale (48 games): spice ends the auction with
**exactly 2 x wc in 37 of 48 games** (e.g. 14,238 = 2 x 7,119) and more in the other 11 (never less); min 8,366 (wc 4,183), median
~14k. The panic never fired (0/48), DNQ 0. The reserve binds: spice spends down to it whenever the stores are worth it.

Lab runs #5226-#5231 (the original games of 3b; 6 rooms control / allin / whale / kamikaze / sniper / mirror,
16 games each, seeds 80000-80015; the auction does not depend on T because the game length is hidden):

| suite | min post-auction cash | room medians | panic fired | DNQ |
|---|---|---|---|---|
| finals40 | 8,366 | 14.2k-16.0k (mirror 27.8k) | 0 / 96 | 0 |
| likely | 9,360 | 16.2k-20.8k | 0 / 96 | 0 |

**Rival rooms (covaliu, covaliu without token bids, gta67; zoo ports #75/#76, 4 copies each in the gauntlet field).**
Plain spice, seeds 80000-80063, finals40 + likely, T = 200 and 500 (gauntlet #6111-#6114, cash summary
`team/reports/2026-12-05-working-capital-cash.py`), and the same games through the harness for wc (#6115/#6116, T = 200;
the auction does not depend on T, the hidden game length gives identical cash at T = 500):

| room (128 games: 64 finals40 + 64 likely) | min cash | median finals40 / likely | cash / (2 x wc): min, median | exactly 2 x wc | < 2k | panic | DNQ | one-store |
|---|---|---|---|---|---|---|---|---|
| control | 8,314 | 14.6k / 16.7k | 1.00, 1.00 | 90 | 0 | 0 | 0 | 0 |
| covaliu | 8,366 | 16.1k / 19.1k | 1.00, 1.00 | 70 | 0 | 0 | 0 | 0 |
| covaliu@covaliu-notoken.json | 8,366 | 22.4k / 15.8k | 1.00, 1.03 | 64 | 0 | 0 | 0 | 5 (likely) |
| gta67 | 8,314 | 14.6k / 18.1k | 1.00, 1.00 | 89 | 0 | 0 | 0 | 0 |

No game ends below 2 x wc, none below 5k; the panic never fires. The 5 one-store games (covaliu without token bids,
likely maps) keep 2 x wc too: the second slot was held and never filled (the known #61 cost), not a cash problem.

### 3b. Forced-cash replay (the covaliu experiment, done on spice)

`TestCashCliff` (`bot/internal/spice/cashcliff_test.go`, runs only with `SPICE_CASHCLIFF=1`) plays a league game,
then replays it with the auction result fixed (`sim.Options.Awards`) and only spice's price changed so it starts
PLAYING with exactly R cash: same stores, rivals, seats and seeds. "own" = the stores it won, "one" = only the one
it paid most for (covaliu's setup). Score-cash = what the game earned on top of R.

Local smoke (8 games per cell, finals40, seeds 80000-80007):

| T | variant | R=1k | 2k | 3k | 5k | 8k | 15k | 25k | 40k |
|---|---|---|---|---|---|---|---|---|---|
| 50 | own, control: score - R | 205k | 229k | 242k | 256k | 269k | 285k | 291k | 285k |
| 50 | one, control | 124k | 138k | 142k | 150k | 156k | 162k | 165k | 161k |
| 500 | own, control | 2.21M | 3.39M | 3.45M | 3.60M | 3.57M | 3.63M | 3.73M | 3.68M |
| 500 | one, control | 1.84M | 2.00M | 2.02M | 2.03M | 2.04M | 2.07M | 2.14M | 2.10M |

- No covaliu-style cliff at 3-5k: spice's score degrades smoothly (T=50: -20 % at 5k vs 40k, about 1.6 credits of
  score per credit kept; T=500: -3 % at 5k).
- A real cliff below ~2k at T=500 with two stores: at R = 1k, 2 games of 8 collapse to ~0.2M (rank 19-20).
  Cause (trace `CC_TRACE=control/500/own/1000/7`): the first 1-unit contracts deliver, cash drops to 231 (below
  any contract after `CashReserve`), and the price search keeps the 23 units on each shelf at the shield price
  (190, above the reservation price) for the rest of the game: no sale, no cash, no contract. The same mechanism as
  covaliu's (the rating value outbids selling scarce stock), in a deadlock form.
- Unreachable in play: no path leaves less than min(wc, free/2) >= ~4k, and the natural minimum is 8.4k.

Lab runs #5226-#5231, 16 games x 6 rooms = 96 games per row. Operating gain (score - cash) relative to R = 40k in
the same game, mean over rooms / games below -25 % of the R = 40k total score (of 96). "nat" = the cash spice really
kept (replayed):

| suite, T, variant | nat | 1k | 2k | 3k | 5k | 8k | 15k | 25k |
|---|---|---|---|---|---|---|---|---|
| finals40 50 own | -2.5 % / 0 | -29.6 % / 96 | -20.1 % / 90 | -15.4 % / 61 | -11.1 % / 10 | -6.7 % / 0 | -2.7 % / 0 | -0.7 % / 0 |
| finals40 50 one | +0.2 % / 0 | -24.5 % / 96 | -16.4 % / 93 | -11.2 % / 84 | -6.6 % / 45 | -3.9 % / 15 | -1.1 % / 1 | -0.2 % / 0 |
| finals40 200 own | -1.7 % / 0 | -18.0 % / 9 | -10.3 % / 2 | -7.1 % / 0 | -6.0 % / 1 | -3.9 % / 0 | -2.1 % / 0 | -0.5 % / 0 |
| finals40 500 own | -0.3 % / 0 | -17.8 % / 17 | -5.0 % / 1 | -4.9 % / 1 | -2.9 % / 0 | -2.1 % / 0 | -1.1 % / 0 | -0.4 % / 0 |
| finals40 500 one | +0.2 % / 0 | -14.1 % / 16 | -6.1 % / 3 | -4.1 % / 0 | -3.5 % / 0 | -1.7 % / 0 | -0.3 % / 0 | +0.2 % / 0 |
| likely 50 own | -0.3 % / 0 | -25.1 % / 96 | -16.9 % / 80 | -12.6 % / 45 | -8.0 % / 7 | -4.6 % / 1 | -0.9 % / 0 | +1.1 % / 0 |
| likely 200 own | -0.7 % / 0 | -11.3 % / 5 | -7.8 % / 0 | -5.9 % / 0 | -4.2 % / 0 | -2.4 % / 0 | -0.9 % / 0 | -0.3 % / 0 |
| likely 500 own | -0.6 % / 0 | -6.9 % / 2 | -3.9 % / 0 | -3.0 % / 0 | -2.4 % / 0 | -1.8 % / 0 | -0.5 % / 0 | +0.6 % / 0 |

At T = 50 the tail column counts the cash itself (R is a large part of a 50-tick score), so read the operating
gain there. At T >= 200 the tail games at R <= 2k are the shield deadlock above (9-17 of 96 at 1k, 0-3 at 2k-3k).
At the cash spice really keeps, the operating gain is within 0.3-2.5 % of what 40k would give: that is the most a
bigger reserve could recover, and it would have to be paid for with cheaper / worse stores (3c).

### 3c. Is the reserve level right? (`WorkingCapitalTicks` 2 / 4 / 5 vs 3)

The only constant in the reserve is `WorkingCapitalTicks` = 3, and it binds in almost every game, so the honest
version of "reserve floor = first contract cycle" is to move it. Same build, params only (`bot/params/wc{2,4,5}.json`),
gauntlet `--baseline spice`, rooms allin, whale, kamikaze, sniper, mirror + control, 64 games, seeds 80000-80063,
T = 50/200/500, finals40 and likely (commit ce54b70, after #85).

Total-score change (us - baseline) / baseline, pooled over the 6 rooms per game, with its 95 % interval; games below
-25 % (us / base, against the baseline's control); DNQ 0 in every cell.

| run | variant | suite | T=50 | T=200 | T=500 |
|---|---|---|---|---|---|
| #5480/82/84 | wc4 | finals40 | +0.2 % [-1.2, +1.5], tails 24/22 | **-1.7 % [-3.3, -0.1]**, 41/37 | **-1.8 % [-3.6, -0.1]**, 47/42 |
| #5481/83/85 | wc4 | likely | +0.9 % [-0.1, +1.8], 35/32 | -0.8 % [-1.8, +0.2], 53/44 | **-1.1 % [-2.2, -0.1]**, 63/53 |
| #5495/97/99 | wc5 | finals40 | -0.3 % [-2.1, +1.4], 37/22 | **-4.2 % [-6.4, -1.9]**, 58/37 | **-4.4 % [-6.7, -2.0]**, 65/42 |
| #5496/98/500 | wc5 | likely | +1.1 % [-0.2, +2.3], 36/32 | **-1.9 % [-3.3, -0.5]**, 57/44 | **-2.5 % [-4.0, -1.0]**, 68/53 |

| #5852/54/56 | wc2 | finals40 | **-2.2 % [-2.9, -1.6]**, 25/22 | -0.5 % [-1.3, +0.4], 35/37 | +0.5 % [-0.4, +1.5], 37/42 |
| #5853/55/57 | wc2 | likely | -1.1 % [-2.2, +0.0], 34/32 | +1.1 % [-0.3, +2.4], 45/44 | **+1.7 % [+0.3, +3.1]**, 50/53 |
| #5858/60/62 | wc2, seeds 80500-80563 | finals40 | **-1.1 % [-2.0, -0.3]**, 22/18 | +0.8 % [-0.2, +1.8], 31/29 | **+1.8 % [+0.7, +2.9]**, 38/44 |
| #5859/61/63 | wc2, seeds 80500-80563 | likely | **-2.4 % [-3.3, -1.5]**, 32/22 | +0.0 % [-1.1, +1.1], 42/38 | +0.5 % [-0.6, +1.6], 45/42 |

wc2 post-auction cash (`team/reports/2026-12-05-working-capital-cash.py` on the gauntlet output, 4,608 games of our
seat): min 5,202 (base 7,802), p5 6.5-7.1k, median 10-12k (base 15-18k), **0 games below 2k** (the deadlock zone),
0 below 5k; one-store games 1-6 per 384 (base 1-5), DNQ 0.

(An earlier 32-game wc4 run on the pre-#85 build, #5323/#5324, agrees at T=50: +1.3 % [-0.7, +3.2] finals40.)

A smaller reserve (wc2) is the mirror image: it loses 1-2.4 % at T=50 in both seed halves (3 of 4 intervals
exclude 0) and gains 0.5-1.8 % at T=500. A bigger reserve buys a little at T=50 (within the interval) and loses 1-4 % at T>=200, with more tail games
everywhere: the cash it keeps is worth less than the store quality it gives up. This matches 3b: at the cash spice
keeps, the operating gain is already within 0.3-2.5 % of its 40k level.

## 4. Conclusions

1. The covaliu cliff is their pricing, not their contract budget (their own diagnosis), and its 3-5k threshold
   does not transfer: spice degrades smoothly through 3-5k.
2. Spice has its own, lower cliff: below ~2k of cash with two stores at T>=200, the price search can hold a few
   units at the shield price forever when no contract is affordable (cash < CashReserve + one 5-tick unit):
   a deadlock (9-17 of 96 games at R = 1k, T >= 200). No auction path reaches it: the panic keeps
   min(wc, free/2) (>= ~4k with 100k start), every other path keeps >= 2 x wc, measured min 8.4k over 192 games.
   Pinned by `TestAuctionPathsLeaveWorkingCapital`.
3. The reserve is already map-derived (wc = flow x price x WorkingCapitalTicks) and it binds in most games. Raising
   it loses (-1.7 % / -4.2 % at T=200 with 4 / 5 ticks); lowering it to 2 ticks trades T=50 (-1.1..-2.4 %, both
   seed halves) for T=500 (+0.5..+1.8 %). The game length is hidden during the auction, so the reserve cannot follow
   it. Keep 3: no change to spice is recommended.
4. Follow-ups, not done here: (a) if the organizers announce a long game (T >= 500) before a round,
   `bot/params/wc2.json` is worth about +1 % there (measured above); (b) a shield-deadlock guard in pricing (sell held
   stock when nothing is due and no contract is affordable) would only matter with a much smaller starting balance
   or an unforeseen cash crunch; (c) at startingBalance 10k (2-game smoke only) spice bought one store for 1 credit
   and kept 9,999 because 2 x wc exceeded its cash: worth a look if the organizers announce a small balance.

## Reproduce

    cd bot && go test ./internal/spice -run TestAuctionPathsLeaveWorkingCapital -v
    SPICE_CASHCLIFF=1 CC_ROOMS=control,allin CC_TICKS=50,500 CC_GAMES=8 CC_SEED=80000 \
      go test ./internal/spice -run TestCashCliff -v -timeout 60m        # a benchmark: run it on the lab
    CC_VERBOSE=1 (per game), CC_TRACE=room/T/variant/R/game (spice's actions, ticks 0-120)
