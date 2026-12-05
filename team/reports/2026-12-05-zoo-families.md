# Zoo: four rival families nobody played, and what they cost spice (card #106)

Four families from the brainstorm red-team ("what would a strong unknown team build?", plan ideas I20/I21), built
as zoo bots on top of spice (`bot/internal/spice` imported, never edited), each given a small self-tune on its own
score, then measured against spice. Code: `bot/internal/zoo/{barbell,rusherspice,cartel,dumppin}`, registered as
`barbell`, `rusher-spice`, `drill-cartel`, `delayed-dump-pin`; param files in `bot/params/zoo/`.

**Headline.** The family effects are small. What costs spice is a second house playing spice's PLAYING phase:
a plain spice clone in one seat costs spice **-8.6 % [-11.4, -5.9]** on finals40 and **-6.5 % [-9.9, -3.2]** on
likely (T = 500, 128 games, vs the vanilla-opus-v2 seat it replaces). Every family here runs spice's PLAYING, so
every "cost vs control" below contains that clone effect. Measured against the clone, the delayed dump-pin adds
-1.3 / -2.0 % (finals40 / likely; tight intervals). The others are weaker than a clone: barbell +1.2 / +2.9 %
(intervals over 0), rusher-spice +6.7 / +4.3 %, drill-cartel +11.0 / +6.5 %. With **four copies** the dump-pin is
the worst room we have measured: **-24.0 % [-28.0, -19.9]** / **-24.4 % [-28.6, -20.2]**, worse than four spice
clones (-20.4 / -17.9 %). Yet each dump-pin finishes at rank 12-13. It is a saboteur that hurts itself first: the
toy-sim claim that it "crushes" fixed-price rivals for profit does not hold under the engine's rules.

## What the card claimed, checked in the engine

| claim | verdict | where |
|---|---|---|
| A supplier's queue is walked by offered price, highest first; a contract that does not fit is skipped and smaller offers behind it still activate | **holds** | `SimulationEngine.processSupplierQueue` 299-329 (`sorted(...reversed()).forEach`, `if remaining >= qty`) |
| Cancelling an ACTIVE contract frees its capacity at once | **holds** | `ContractService.cancelContract` 148-170 (`usedCapacity -= qty` when `startTick != null`; refund = remaining ticks minus 20 %) |
| So cancel at endTick-1 + re-sign in the same call keeps the cartel's capacity | **only if its offer is the highest queued at that drill.** Tick order is deliveries -> queue pass -> expiries (`tick()` 139-141): an expiring contract frees its units only after that tick's queue pass, so the re-signed tranche meets every queued rival offer at the next pass and loses to a higher one. Each renewal also costs a delivery: the cancelled tranche misses its endTick delivery and the new one first delivers the tick after it activates | `SimulationEngine.tick` 125-145 |
| 256 live contracts, 5,000 per game, 100 writes/s | **hold** (application.yml 73, 85, 87; ContractService 102-112). The sim models 256 live and 5,000 total (`sim/engine.go` 479-480, 544-553) but **not the write rate** (100/s + burst 200, `AuthenticatedRequestLimitFilter`); the cartel caps itself at 150 contract writes per call, 240 live | |
| Price term 0.05 x (avg - p) / avg, avg sales-weighted, unbounded below when avg is small | **holds** (`updateRatings` 519-545, `computeZoneAveragePrices` 547-560): weighted by the store's units sold in the zone, counted only when two or more stores sold there; at most +0.05 per tick for the cheap store, no lower bound for the dear one | |
| A cartel with <= 45 k can lock "the cheapest drills" | **no.** At listed + 3..7 and 50-tick tranches, 55 k of cash locks ~45 units/tick, against 700-1,000 units/tick per drill (5,000+ in all). It can only lock what it can pay for, i.e. its own supply; it grows with its revenue, never to a corner | |
| A dump at price 1 for 25-35 ticks from tick ~60 | **unaffordable as stated.** Selling a shelf (~400 units) at 1 for 30 ticks costs ~250 k of supply; at tick 60 houses hold 30-100 k. Ours starts once its cash covers half the dump's units (`dumpCash` 0.5), which moves the start to tick 65-150 | |

## The bots

All four keep spice's whole PLAYING phase except where noted (spice is the brain: `core.New("spice")`, its bids,
contracts or prices dropped where the family plays its own).

- **barbell** (`barbell`): an anchor store early (customers >= 0.8 x typical, while < 60 % of the auction is
  sold), one bid of `anchorShare` x start 1.5 s before the deadline, never raised; and one snipe on a top store
  (two or more zones or >= 1.5 x typical customers, among the `topK` best still for sale; any top store once 75 %
  of the auction is gone), one bid of `snipeShare` x start timed to land 50 ms before the deadline (its measured
  one-way latency added). Desperate mode late; with no store, from the kit's panic point (first version had 2 %
  DNQ with the kit's early rescue; 0 since).
- **rusher-spice** (`rusher-spice`): `rusher` (card #99) with `base: spice`; re-tuned.
- **drill-cartel** (`drill-cartel`): <= 45 % of the start in the auction (30 % per store); at PLAYING spice's
  prices, its contracts replaced: tranches of 10-25 units on the cheapest drills (within 10 % of the cheapest
  first) at listed x (1 + `premLo`..`premHi`), duration `durFrac` x the cap, as many as its cash pays for up to
  the expected sales at spice's price; renewal by cancel at endTick-1 + same-call re-sign; stuck tranches
  (queued 2 ticks) cancelled and moved.
- **delayed-dump-pin** (`delayed-dump-pin`): spice except the prices of its stores in its main zone (the zone
  with most of its customers). Dump from tick `startFrac` x T once the cash pays for half the dump, for
  `dumpFrac` x T ticks: price = 1, raised just enough that the willing demand fits the units it will have
  (`ceil(R x (1 - units / pool))`). Then the pin: rival price / 1.08, the rival price inferred from rivals'
  public revenue (spice's own method: the root of p x willing(p) = revenue growth), never below unit cost, never
  above spice's price or the rivals'. Short contracts top up the dump stores (spice still buys for the price it
  believes in; first version starved itself into shield prices). `dumpFrac 0` = pin only, `pinDiv 0` = dump only,
  both 0 = a spice clone through the same wrapper (`bot/params/zoo/dumppin-off.json`, the clone below).

Unit tests pin the decisions by hand: snipe 77 k / 55 k and its send time (deadline - 50 - 100 ms, then the
measured RTT / 2), anchor 15 k / 20 k within the money kept for the snipe; tranche sizes, offers and duration,
renewal = cancel + same tranche, no renewal in the last 5 ticks, the write cap, the 45 k budget; dump price
(pool 450, 300 units, R 63 -> 21), pin price (40 / 1.08 -> 37, cost floor), the dump's timing and cash gate,
and a rival price inferred from revenue (+4,644 -> 36).

## Self-tune (own score)

`team/reports/zoo106/tune_point.py`: one copy in the strong 20-house field with spice (the rusher's field),
finals40 + likely, T = 500, 96 games per suite, seed 106100 (every point plays the same games).

| family | points | best (default) | own score | rank /20 | vs vanilla-gemini-v2 | card's version |
|---|---|---|---|---|---|---|
| barbell | 24 + 24 (#6871-6894, #7054-7077) | snipe 0.55, anchor 0.20, topK 1 | **2.74 M** | **2.7** | 1.61 x | snipe 0.77 / anchor 0.15 / topK 3: 2.49 M, rank 3.5 (#7165) |
| rusher-spice | 12 + 12 (#6927-6938, #7078-7089) | share 0.58, window 0.6, step 0.25, lastMs 600, qFull 2 | **2.56 M** | **3.3** | 1.41 x | (rusher with vanilla-gemini-v2: 2.13 M, rank 5.3) |
| drill-cartel | 24 (#6939-6962) + 2 | premium 5-25 %, durFrac 0.5, no shelf floor | **1.25 M** (#7163) | **13.3** | 0.66 x | premium 15-35 %, full cap: 1.07 M, rank 14.8 (#7164) |
| delayed-dump-pin | 32 (#6970-7001) | **none: plain spice wins** (dump 0, pin 0: 2.98 M, rank 2.0) | card version 1.23 M | 12.3 | 0.71 x | the default (dump 0.06, pin 1.08, start 0.12) |

- barbell: smaller snipes are better for itself (0.85 -> 0.55 of the start: 2.32 -> 2.74 M); topK 1 beats 3.
  The anchor share barely matters (0.15-0.25 within 1 %); a 50 ms or 250 ms landing makes no difference.
- rusher-spice: the most rush-like setting again (ceiling 58 %, window 60 %), as #99 found with its old brain.
- drill-cartel: the 24-point grid ran before the desperate-bid fix (2.6 % DNQ at every point, so the ranking
  holds); the default and the card version were re-run on the final code (DNQ 0). Every step towards the card (higher premium, longer tranches, a shelf floor) costs it; it is a
  bottom-third house whatever the setting. Long tranches lock it into a supply that spice's pricing then sells
  near cost.
- delayed-dump-pin: monotone. Any dump costs it (0.03 -> 2.90 M, 0.06 -> 2.79 M, 0.10 -> 2.29 M), any pin far
  more (pin at the rival price: 1.75 M; / 1.08: 1.54 M; / 1.15: 1.24 M). The pin sells near cost for 400 ticks to
  hold rivals' rating down, and their rating comes back through the fulfillment bonus anyway. The family's self-tune
  ends at "don't". The bot keeps the card's version as its default (what the card asked to measure).

## What each costs spice

Paired TOTAL score change of spice, 95 % interval over games, 128 games, fresh seeds (106700), strong field
(spice + rival + vanilla-opus-v2:2 + F, control: spice + vanilla-opus-v2:3 + F), finals preset, map visible.
DNQ of spice: 0 in every cell. "Rival rank" = the rival's own mean rank of 20 in the room.

**One copy, vs control:**

| rival | finals40 T=500 | finals40 T=400 | likely T=500 | likely T=400 | spice rank f40 / likely | games < -25 % (f40/likely, T=500) | rival rank f40 / likely | runs |
|---|---|---|---|---|---|---|---|---|
| spice clone (`dumppin-off`) | **-8.6 % [-11.4, -5.9]** | **-8.7 % [-11.4, -6.0]** | **-6.5 % [-9.9, -3.2]** | **-6.6 % [-9.9, -3.2]** | 1.09 -> 1.92 / 1.66 -> 2.52 | 20 / 20 | 1.8 / 2.1 | #7111, 7112, 7117, 7118 |
| delayed-dump-pin (card) | **-9.9 % [-12.8, -6.9]** | **-10.0 % [-12.7, -7.2]** | **-8.4 % [-11.8, -5.0]** | **-7.6 % [-11.0, -4.3]** | 1.09 -> 1.45 / 1.66 -> 2.11 | 24 / 23 | 11.8 / 12.4 | #7002-7005 |
| dump-pin, pin only | **-9.2 % [-12.0, -6.3]** | | **-7.7 % [-11.1, -4.3]** | | 1.09 -> 1.53 / 1.66 -> 2.10 | 23 / 21 | 9.8 / 9.6 | #7113, 7114 |
| dump-pin, dump only | **-9.5 % [-12.2, -6.7]** | | **-6.9 % [-10.3, -3.6]** | | 1.09 -> 1.80 / 1.66 -> 2.45 | 23 / 19 | 2.2 / 2.5 | #7115, 7116 |
| barbell (tuned) | **-7.6 % [-10.2, -4.9]** | **-7.6 % [-10.1, -5.0]** | **-3.8 % [-6.5, -1.2]** | **-4.7 % [-7.4, -2.0]** | 1.09 -> 1.55 / 1.66 -> 1.99 | 11 / 7 | 2.4 / 3.1 | #7120-7123 |
| barbell (card: 77 k / 15 k) | **-6.7 % [-9.2, -4.1]** | | **-5.0 % [-8.0, -1.9]** | | 1.09 -> 1.48 / 1.66 -> 2.02 | 12 / 13 | 2.7 / 3.3 | #7132, 7133 |
| rusher-spice | **-2.6 % [-4.8, -0.4]** | **-3.4 % [-5.7, -1.2]** | -2.5 % [-5.3, +0.3] | -2.7 % [-5.6, +0.2] | 1.09 -> 1.18 / 1.66 -> 1.91 | 4 / 12 | 3.5 / 3.3 | #7124-7127 |
| drill-cartel (tuned) | +1.4 % [-0.6, +3.4] | +0.2 % [-1.6, +2.0] | -0.5 % [-2.6, +1.6] | -0.9 % [-2.9, +1.0] | 1.09 -> 1.17 / 1.66 -> 1.75 | 1 / 3 | 13.8 / 12.1 | #7128-7131 |
| drill-cartel (card) | +1.1 % [-0.8, +3.0] | | -0.7 % [-2.7, +1.3] | | 1.09 -> 1.16 / 1.66 -> 1.70 | 1 / 2 | 15.1 / 13.9 | #7134, 7135 |

**One copy, vs a spice clone in the same seat** (what the family adds beyond spice's PLAYING; same games):

| rival | finals40 T=500 | likely T=500 | spice rank f40 / likely | games < -25 % | runs |
|---|---|---|---|---|---|
| delayed-dump-pin (card) | **-1.3 % [-2.4, -0.3]** | **-2.0 % [-2.6, -1.3]** | 1.92 -> 1.45 / 2.52 -> 2.11 | 2 / 0 | #7144, 7145 |
| barbell (tuned) | +1.2 % [-2.5, +4.9] | +2.9 % [-0.6, +6.3] | 1.92 -> 1.55 / 2.52 -> 1.99 | 9 / 5 | #7138, 7139 |
| rusher-spice | **+6.7 % [+3.1, +10.2]** | **+4.3 % [+0.6, +8.0]** | 1.92 -> 1.18 / 2.52 -> 1.91 | 2 / 8 | #7140, 7141 |
| drill-cartel (tuned) | **+11.0 % [+7.5, +14.5]** | **+6.5 % [+3.0, +9.9]** | 1.92 -> 1.17 / 2.52 -> 1.75 | 2 / 4 | #7142, 7143 |

(The clone scores 3.09 M / 2.89 M itself, rank 1.8 / 2.1: it is as strong as spice and takes the rank-1 spot in
a third of the games. The control spice ranks 1.92 here, against 1.09 with no clone.)

The dump-pin is the only family that hurts spice beyond the clone, and its interval is tight: it changes few games,
but always the same way. Its worst games are the I21 mechanism working: one spice store in the dumper's main zone
ends at rating **1.02** (g21 finals40-06, profit 651 k vs 1,208 k) or **1.14** (g25 org-12) against 5.00 with the
clone. The likely reading (not traced tick by tick): the pin holds the zone's sales-weighted average below spice's
price, so spice's price term is negative every tick and its rating drifts to the floor. Spice does not answer by
cutting its price: its pricing sees fewer sales, not a rival price it must follow.

**Four copies** (gauntlet room: X:4 + vanilla-opus-v2:1 in arena/gauntlet.py's field, 128 games, seed 106900;
`mirror` = 4 spice clones):

| room (4 copies) | finals40 T=500 | finals40 T=400 | likely T=500 | likely T=400 | spice rank f40 / likely (T=500) | games < -25 % f40 / likely | rival rank f40 / likely |
|---|---|---|---|---|---|---|---|
| mirror (4 spice clones) | **-20.4 % [-24.1, -16.7]** | **-19.3 % [-22.9, -15.8]** | **-17.9 % [-22.0, -13.8]** | **-18.4 % [-22.3, -14.5]** | 1.18 -> 3.57 / 1.62 -> 3.99 | 53 / 46 | (clones) |
| delayed-dump-pin | **-24.0 % [-28.0, -19.9]** | **-23.6 % [-27.5, -19.6]** | **-24.4 % [-28.6, -20.2]** | **-24.1 % [-28.4, -19.9]** | 1.18 -> 2.27 / 1.62 -> 2.64 | 60 / 60 | 12.9 / 12.0 |
| rusher-spice | **-10.7 % [-13.6, -7.8]** | **-9.0 % [-11.8, -6.2]** | **-8.2 % [-11.9, -4.5]** | **-8.6 % [-12.0, -5.2]** | 1.18 -> 1.58 / 1.62 -> 2.42 | 21 / 19 | 5.5 / 6.0 |
| barbell | **-9.3 % [-12.7, -5.9]** | **-8.1 % [-11.3, -4.9]** | **-7.5 % [-10.8, -4.1]** | **-7.7 % [-10.9, -4.5]** | 1.18 -> 1.94 / 1.62 -> 2.35 | 21 / 17 | 6.5 / 7.1 |
| drill-cartel | +2.2 % [-0.5, +4.9] | **+4.2 % [+1.5, +6.8]** | +0.6 % [-1.6, +2.7] | +0.6 % [-1.5, +2.7] | 1.18 -> 1.16 / 1.62 -> 1.62 | 1 / 3 | 12.9 / 12.3 |

Runs #7166 (finals40), #7167 (likely); control spice 3.56 M / 3.16 M at T=500, DNQ 0 everywhere. All rooms play the
same games, so dump-pin vs mirror is the difference of two paired estimates (not itself paired): **-3.6 pp** on
finals40 and **-6.5 pp** on likely at T=500. Four dump-pins are the worst room we have measured for spice, worse
than four copies of spice itself, while each dump-pin ends at rank 12-13 with 0.9-1.1 M. In the worst game (g9
finals40-10, -88 %, rank 1 -> 16) spice also lost its second store in the auction (four spice auctions in the
room); the typical bad game is spice keeping both stores and losing half its customers (e.g. g84: 312 vs 649).

## Mechanism

- **The clone effect dominates one copy.** Every family plays spice's PLAYING (and two of them spice's auction),
  so the main thing a copy does is be a second spice-grade house in the room. A clone costs -6.5..-8.7 %; the
  families are measured against that.
- **The dump-pin works on spice, not for itself.** One copy: -1.3 / -2.0 % beyond the clone, tight intervals, a few
  games where one spice store's rating ends near 1. Four copies: about -4..-6 pp beyond four clones. It pays for this
  with its own score: 1.2 M against the clone's 3.1 M, and its own self-tune says never to dump or pin (any dump costs
  it 3-23 %, any pin 41-58 %). So it is a pure saboteur. A team that plays it hurts itself first. The engine also
  limits it: the price term only bites when two or more stores sold in the zone that tick, and the rating comes
  back through the fulfillment term once the pin ends. Defence (#107): judge it on the vs-clone pair, and watch
  for a store whose rating falls while its stock and fulfillment are fine.
- **Barbell is spice's auction made blunter.** One 55 k sealed snipe plus a 20 k anchor ranks 2.7 / 20 (2.74 M), the
  best non-spice house we have. One copy costs spice no more than a clone (+1.2 / +2.9 % vs the clone, intervals over
  0); four copies cost -7.5..-9.3 %, about half of what four clones cost. Its losses come from stores: spice's
  bad games against it are lost auctions (customers 259 vs 549), not pricing.
- **Rusher-spice** is a weaker auction than spice's own: +4..+7 % for spice vs a clone, -8..-11 % with four copies.
  The cheaper the rush, the better it does for itself (ceiling 58 %).
- **Drill-cartel cannot corner anything.** With <= 45 k it locks its own supply, not the market (drills supply
  700-1,000 units per tick each; it locks ~45). The premium and long tranches only cost it money. Spice does better
  with a cartel in the room than with the opus-v2 it replaces (+0.6..+4.2 % with four copies). The queue,
  cancel and limit claims behind it hold in the engine, but the renewal trick only works for the highest offer
  at the drill, and each renewal costs one delivery tick.

## Done / next

- The four bots are registered (`bot/internal/all/{barbell,rusher_spice,cartel,dumppin}.go`) for #105's diverse
  rooms and #91's exploiter search. Param files: `barbell-card.json`, `cartel-card.json`, `dumppin-card.json`
  (= the default), `dumppin-pinonly.json`, `dumppin-dumponly.json`, `dumppin-off.json` (a spice clone).
- For #107 (spice vs dumps): the dump-pin's own effect on spice is small next to the clone's, and it ruins the
  dumper. A shield against dumps should be judged on the vs-clone pair (`cost.py --vs-clone --bot
  delayed-dump-pin`), not on the vs-control number, or it will be credited for the clone effect it cannot fix.
- Reproduce: `python3 team/reports/zoo106/cost.py --bot <name> [--params bot/params/zoo/x.json] [--vs-clone]
  --suite finals40|likely --ticks 500` (128 games, seed 106700); self-tune: `python3
  team/reports/zoo106/tune_point.py --bot <name> --kv key=value ...`.
