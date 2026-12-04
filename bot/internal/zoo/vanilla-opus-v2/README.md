# vanilla-opus-v2

The second version of `vanilla-opus`. Like v1, it was written from the public material only: GAME_MANUAL.md, the
README, the competitor slides, the reference playbot and the `core.Strategy` interface. Its only evidence is
from its own arena runs. v1 (`../vanilla-opus`) stays unchanged as an opponent.

## Strategy

**Economics.** Reservation price `R = k × average listed supplier price` (k = 3 by default). With ample stock and
fixed customers, profit per customer `(p − c)(1 − p/R)` peaks at `p* = (R + c)/2`. Here `c` is the cheapest
listed price plus the queue premium.

**Auction.** A store's value is what it adds: per zone, our share of the population with the store minus our
share without it. Ratings are assumed equal. The count of stores in the zone includes the stores owned by
anyone plus the expected owners of the unsold ones. A second store in a zone we already serve alone adds
nothing. Store-to-zone links are only learned round by round, so the unseen members of a zone are estimated
from the average number of zones per store seen so far. Rivals still buying are houses seen leading a round
with no win since then. A house that has not won yet counts for one store. If more stores are left than we and
they still want, stores worth less than an average store are skipped, and that "average" uses the expected
number of owned stores. Budget, caps and the quality filter are v1's: 40% of starting cash, cap = min(35% of
value, slot budget × (0.5 + value/best)). The value is multiplied by the game length (hint, else
10 × duration cap). Bids go to the high bid + 5%. Only in the last 40% of a round (at most 1.5 s, at least one
cooldown + 100 ms) does the bot jump straight to its cap.

**Pricing.** Once per tick, for each store, the bot searches the integer price that maximizes:

    units sold × (price − unit cost)  +  V × (rating change caused this tick)

- Units sold = min(stock available at the coming tick, willing demand). Willing demand uses the engine's
  formula with the real ratings and owners of every zone, times a per-store calibration. The calibration is an
  EWMA of sold/predicted, taken on ticks where the store did not run out, which is when sold = willing.
- The rating change has two parts. Fulfillment uses the manual's target, reward and penalty. The price
  signal applies in zones with two or more owned stores. There the zone average is modelled as our share at
  our price plus the rivals' share at their price (the visible average if prices are public, else `p*`).
- `V` is the profit one more rating point would earn per tick, multiplied by `ratingHorizon` × the ticks
  left. That profit comes only from rivals' customers (∂ share/∂ rating = others/sum²), so monopoly zones give
  V = 0. Gains shrink to 0 near the rating ceiling.
- Effects: a monopoly store is priced at p*. A store with rivals goes a few units below p* early, then moves
  back to p* as the game runs out. Scarce stock raises the price, so the units we have earn more and the
  fulfillment ratio stays high. Unit cost is the replacement cost, except on the final tick, where it is the
  score value of a shelf unit (the cheapest listed price).
- If nothing can be sold at the coming tick, the price is "closed" (1,000,000). With no willing demand there
  is no stockout penalty, and with no sales there is no price signal. Stores won during the auction are
  closed until their first delivery.

**Supply.** This is an inventory controller run once per tick for each store:

    need = D + (bufferTicks × D − stock left after next tick) / rebuildTicks − deliveries already due at t+2

`D` is the willing demand at the ample-stock price. `need` is capped by the shelf. In the last 4 ticks the
safety stock fades to 0. The bot signs at the cheapest supplier whose free capacity (capacity − used, minus
queued if exposed) takes the order whole, else at the one with the most room. The offer is listed + 2. Duration
is the cap clipped to the ticks left. A store's first contract is at most 6 ticks. If the whole batch does not
fit in cash, durations shrink (not below 3) and then quantities scale down.

**Contention.** A contract still QUEUED after its first activation chance is cancelled at once. That returns
80% now, where expiry would return nothing, and every tick in the queue costs one prepaid delivery anyway. Its
supplier is then avoided for 6, 12 or 18 ticks, depending on how often it has happened.

## Changes from v1

Results are from arena runs on the real engine (`arena.py`, 200 ticks unless noted). Each line gives net worth.
The full table is in the commit message and the card report.

1. **Stuck queued contracts are cancelled and their supplier avoided.** In v1 self-play (seed 3, 10 houses)
   every copy signs at the cheapest supplier at listed + 1. Queued contracts counted as "coming", so v1 never
   re-routed. zoo-vanilla-opus-4 had both tick-0 contracts (≈52k) expire unactivated, sat at 5–7k cash with
   empty shelves for 50 ticks, and its ratings fell to 0.5–1.0. It finished on 113k, while the best copy made
   867k. v2 cancels such contracts (61 cancel/unstick actions across 5 copies in one mix game) and none of its
   contracts expires in a queue.
2. **Cash-aware durations and a short first contract.** v1's first order was one 20-tick contract
   (171 × 19 × 20 = 65k of 70k cash). Its second store got nothing until tick 15 and fell to rating 2.68 (seed 1
   vs ref). v2 sizes the whole batch to the cash it has.
3. **Closed price while the shelf is empty.** v1 lost 0.04 rating per store on each tick before the first
   delivery (2.96 → 2.92 → 2.88). v2 stays at 3.00.
4. **Price search with rating value and stock limits** (replaces the fixed p* plus "undercut visible rivals by
   1" rule, and the 15% endgame cut). In self-play, v2 stores with rivals start a few units below 42 and climb
   back to 42–43 by the end. Their ratings rise to 3.7–4.0, while v1 neighbours sink to 0.5–2.2.
5. **Inventory controller** (replaces "renew 2 ticks ahead, +15% buffer"). Stock stays at about 0.5–1 tick of
   demand instead of v1's 150+ units, and unsold stock at the end is under 2,700 in value.
6. **Auction: marginal store value, estimated unseen zone members, pickiness when stores are plentiful, and a
   snipe window scaled to the round length.** Auction order is random in each run. The first v2 build
   (pricing and supply only) took two stores in the same zone on ref seeds 2 and 3 (Hoopoe twice, Sandgrouse
   twice), finishing on 579k and 643k. It also paid its 30k cap in rounds whose only rival bid was a few units,
   because a 1.5 s snipe in 2 s rounds means "at once". v1 valued every unseen store at 0, so the current store
   always looked best. With these fixes, ref seeds 1–3 finished on 1.43M, 2.00M and 1.61M, against v1's 1.40M,
   1.14M and 1.17M.

## Parameters

`Params` in `strategy.go` (JSON; an unknown field is an error): `auctionBudgetFrac`, `valueFrac`,
`bidStepFrac`, `snipeMs`, `minQualityFrac`, `elasticityK`, `demandPerCustomer`, `fulfillTarget`,
`fulfillReward`, `stockoutPenalty`, `ratingDeltaScale`, `maxRating`, `ratingHorizon`, `supplyPremium`,
`bufferTicks`, `rebuildTicks`, `minDur`, `firstDur`, `blockTicks`, `defaultTicks`, `cashReserveFrac`.
