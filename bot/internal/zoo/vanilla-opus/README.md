# vanilla-opus

A Spice Rush house written by Claude Opus from the public material only (GAME_MANUAL.md, README.md, the
competitor slides, the reference playbot) and the `core.Strategy` interface. It is an opponent in our league:
"the bot another team's agent would write". Its mistakes are deliberate data, so do not fix its strategy.

## Strategy in its own words

**Economics.** Reservation price `R = k × average listed supplier price` (k = 3 by default). With ample stock,
profit per customer `(p − c)(1 − p/R)` peaks at `p = (R + c)/2`, where `c` is the cheapest listed price plus
the queue premium. On the default numbers (R = 60, c = 19) that is 40.

**Auction.** Value of a store = expected units sold per tick × margin × game length, where expected
customers = Σ over its zones of `population / number of stores in the zone` (every store assumed owned, equal
ratings), units are capped by shelf capacity, and the game length is the hint, else 10 × the duration cap,
else 50. Spend at most 40% of the starting cash on stores in total, split across the store slots. Cap per
store = min(35% of its value, slot budget × quality), with quality = 0.5 + value/best value. Skip stores worth
less than 25% of the best one still for sale. Bid the high bid + 5% when not leading (respecting the
cooldown), and 1.5 s before the deadline jump straight to the cap. Stop once owned + leading = max stores.

**Pricing.** Set the price as soon as a store is ours (also during the auction, so stock never sells for 0).
Use `(R + c)/2`. If rivals' prices are public, undercut their zone average by 1 (not below 1.3 × c) to win the
price signal of the rating. In the last two ticks, if stock is more than 1.5 ticks of sales, cut 15% (not below
the cheapest supplier price, which is what unsold stock is worth in the score).

**Supply.** Each tick, per store: expected sales = customers (real ratings and owners) × 1.5 × (1 − p/R),
blended half-way with the observed sales when we never stocked out, plus a 15% buffer, capped by the shelf.
Contracts that still deliver beyond the next 2 ticks (or are queued) count as covered; the rest is signed now,
from the cheapest supplier with free capacity (then the next), at listed price + 1 for queue priority, for the
longest allowed duration clipped to the ticks left. Skip a store whose stock already covers two ticks. Keep 5%
of the starting cash in reserve. No new contracts in the last tick. The duration cap is learned from the
server's refusal (`DURATION_LIMIT`); before that, 10% of the game length is assumed.

## Parameters

`Params` in `strategy.go` (JSON, unknown fields are an error): `auctionBudgetFrac`, `valueFrac`, `bidStepFrac`,
`snipeMs`, `minQualityFrac`, `elasticityK`, `demandPerCustomer`, `supplyPremium`, `stockBufferFrac`,
`renewAhead`, `defaultTicks`, `cashReserveFrac`.
