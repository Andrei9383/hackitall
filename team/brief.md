# Brief — HackITall 2026: The Spice Rush (SAP challenge)

Each team writes an **autonomous bot** that runs a spice-trading house: it bids for outposts (stores) in an
auction, signs prepaid supply contracts with drills (suppliers), and sets selling prices for the tribes (zones).
**Score = net worth at the end of a round.** About 20 houses play on one shared server.

Sources (all in this repo): the rules `spicerush/docs/GAME_MANUAL.md` · setup and API `spicerush/README.md` ·
the kickoff slides `spicerush/docs/slides-competitors.html` (English text: `docs/slides-en.md`) · the engine
itself `spicerush/game-server/` (Java; the code is the final word when the manual is unclear).
They are also in the lab Library: `lab library search "…"`.

## How it is judged

- **Three scored rounds** on the organizers' production server. Standings **sum the net worth of the three rounds**.
  Classifications (DNS: never started; DNQ: no store won; DSQ) rank below every unclassified team, whatever the score.
  **The combined standings sort by each team's WORST classification over the three rounds first** (unclassified →
  DNQ → DNS → DSQ), then by the total (`GameService.java:1013-1023`, `GAME_MANUAL.md:131`): **one DNQ in any single
  round ranks us below every team that won a store in all three**, however much we made in the other two. Winning
  at least one store every round comes before any score (card #97: spice's DNQ risk on scarce maps).
- Between rounds we may change the bot, test locally and reconnect it. During a round nobody may touch it.
- **Top 7 pitch**: 10 min presentation + 5 min Q&A on the bot's strategy (rubric: strategy and reasoning,
  technical depth, interpretation of results, Q&A). Final = 0.70 × competition points + 0.30 × pitch points,
  both on the ladder 100/90/80/70/60/50/40 for places 1–7. One competition place = 7 points, one pitch place = 3:
  the bot is what counts, the pitch can move one place. Places 8+ keep the competition order.
  → Keep notes (`lab note`, `team/insights.md`): the pitch has to explain *why* the bot does what it does, with results.

## Schedule

- **Fri 2026-12-04**: kickoff. Goal from the slides: one complete local match end to end.
- **Weekend**: improve the bot one measured idea at a time (the lab arena: `lab submit <card> --run sim --grid seed=1..16`).
- **Sunday morning**: the organizers give the production URL and our team API key. The bot runs **on our laptop**
  against their server: keep the laptop powered, the bot running and the stream connected.
  Then three rounds, then the pitches. **No access to their server before Sunday morning**: everything until then is
  tested only locally and in the arena (connectivity, latency and clock offset get checked Sunday, plan S8).

## The game in one page (server defaults; the organizers choose the real values)

| | |
|---|---|
| Phases | LOBBY → AUCTION → PLAYING → FINISHED. Connect (`GET /teams/me` + `GET /stream`) in LOBBY or miss rounds. |
| Start cash | 100,000 (assigned when the auction starts) |
| Auction | each store once, **SEQUENTIAL** (confirmed for final match, 2026-12-04; not ZONE_PARALLEL); 10 s rounds; deadlines never extend; max 2 stores per team; 500 ms between bid attempts (even rejected ones); bid > current high, integer; the leader cannot raise; winner pays its bid; no store = DNQ |
| Game length | `playingTicks` per game (local default 50 ticks × 2 s; README example 1800 × 500 ms). **Competition: PLAYING ticks probably 2 s** (SAP, 2026-12-04); the number of ticks is unknown (Q10) |
| Contracts | `offeredPrice ≥ supplier price`, paid in full up front (`price × qty × duration`); duration ≤ 10% of playingTicks (5 in a 50-tick game); QUEUED until it fits in the supplier's capacity (highest offer first, whole quantity must fit); first delivery the tick after activation; `endTick = submitTick + duration` is fixed, so queue time eats deliveries; overflow beyond shelf capacity is destroyed, no refund; cancel = refund of the remaining part minus 20% |
| Selling | one price per store; **no price = sells for free**; customers per zone split by rating; demand per customer 1.5; willing demand falls linearly to 0 at the reservation price `k × average supplier price` (k = 3); one shelf shared by all the store's zones |
| Rating | 0.5–5.0, starts 3.0; fulfillment of *willing* demand vs 80% target (+0.02 / −0.05 scale); price vs the zone's sales-weighted average (scale 0.05, only with ≥ 2 selling stores) |
| Net worth | cash + shelf stock × cheapest supplier price + refund value of QUEUED/ACTIVE contracts. The store purchase is a sunk cost. |
| Default map | 8 zones, 24 stores (shelf 220–440), 7 suppliers (price 18–24, total 5,027 units/tick). **The 3 final rounds will use 3 different maps, all different from Default** (confirmed, 2026-12-04, Q9). Read the world at runtime, hardcode nothing. |
| Limits | 1,000 req/s per team, 100 writes/s; one SSE stream per key (a new one replaces the old); 12 reconnects/min; 256 live contracts |

## Facts checked in the engine code (not obvious from the manual)

- **Which stores serve which zones**: `/game/state` lists zones and stores but not the membership. A bot sees it
  per store in each auction round (`zoneNames`), fully in the PLAYING `zone-stats` event, and in `/game/map` only
  if the map was uploaded with geometry (the local Default map returns `data: null`).
- **The game length is not in the player API** (`auctionSettings` has no `playingTicks`). A contract over the
  duration cap is refused with a message naming the cap (no charge), and the organizers announce the settings.
  Demand/rating parameters (`demandPerCustomer`, `k`, rating scales) are also not readable by players.
- **The contract queue sorts only by `offeredPrice`**; equal offers have no documented order.
- **Players cannot see rivals' prices** by default (`publicStoreVisibility: false`); spectators can.
- **The reference bot's defaults sign 20-tick contracts**, which the server refuses in any game shorter than
  200 ticks (cap = 10%): out of the box it never gets stock in the 50-tick local game. It bids a share of its cash
  (30% by default) and stops bidding after its first *accepted* bid, even if it is outbid later (`naive.go`).

## What can differ between rounds

Each round is a separate game; the organizers group them with a competition label and choose every setting
per game. What the bot can and cannot find out by itself:

| Setting | Readable by the bot? |
|---|---|
| The map: zones, populations, stores, shelf sizes, suppliers, prices, capacities | yes. Store→zone membership: per auction round (`zoneNames`), fully in PLAYING (`zone-stats`) |
| `tickIntervalMs` (probably 2 s) | measurable from the `tick` events |
| `playingTicks` | no (the contract duration cap in a refusal message gives 10% of it) |
| Starting balance, auction round length, bid cooldown, max stores, min/max bid | yes, `auctionSettings` in `GET /game/state` |
| SEQUENTIAL vs ZONE_PARALLEL | not directly (several rounds open at once = parallel); **SEQUENTIAL confirmed** for final match |
| Cancel penalty, max contract duration fraction | no |
| `demandPerCustomer`, `k`, rating start/limits/scales, fulfillment target | no |
| Visibility flags (rivals' prices/stock, queued demand, supplier links, revenue) | indirectly (403 or missing fields) |

Server-level settings (rate limits, 256 live / 5,000 total contracts, one stream per key) need a server restart
to change, so they likely stay fixed for the event.

A clue about competition maps (inference, not stated anywhere): the Default map ships with the settings of the
generator that made it (`spicerush/game-server/src/main/resources/config/generation.json`): 8 players, 3 stores
and 335 population per player, ~4 stores per zone, 79% of stores in one zone and 21% in two. Default has exactly
24 stores and 2,680 population. A map generated the same way for ~20 houses would have ~60 stores.

## Open questions for the organizers (record answers with `lab plan answer`)

See `lab brief` (answers are recorded there with their source). Answered: 3 different maps across the 3 final rounds (Q9); auction strategy is SEQUENTIAL (Q4 partial). Still open: number of PLAYING ticks per round (Q10), remaining auction settings (Q4), demand/rating parameters and visibility (Q6), whether `GET /game/map` returns geometry (Q13).
