# Vanilla GPT

`vanilla-gpt` is a deterministic `core.Strategy` for The Spice Rush. It buys outposts for their expected trading profit, models each shelf and delivery schedule, and changes prices as inventory, demand, and rival sales change. The objective is final net worth, so auction spend and prepaid losses matter alongside sales.

## Auction

For each outpost, the bot estimates the customers it would get from each zone after accounting for ratings, current owners, and likely future awards. It discounts demand that a new outpost would take from one already owned. It turns that demand into expected margin per tick, constrained by shelf space and the amount of supply it can reasonably expect to buy. When the map reveals memberships gradually, it estimates how much unseen competition each zone may gain.

The bot prefers high-value rounds early and relaxes its selectivity as opportunities run out. It bids near the deadline, allowing time for the configured poll interval and bid cooldown. In parallel rounds it prioritizes stronger outposts and treats unresolved leading bids as commitments to avoid spending the same cash twice. Its ceiling accounts for expected trading profit, the portfolio budget, and the cash needed to start buying spice. If the known contract cap is one tick, the bot aims to qualify cheaply with a single outpost because queued supply would expire before activation.

## Pricing and reputation

The bot forecasts how much inventory will be available at the next shopping tick. For each candidate retail price, it computes rounded demand zone by zone, then values sales, leftover inventory, and the expected rating change. Scarce stock generally raises the price. With no stock, the bot posts a price above the estimated reservation price to reduce stockout penalties. In the final shopping tick, leftover stock is valued at the cheapest listed supplier price used by the scoreboard.

The demand model starts with the published defaults and recalibrates from observed shelf changes and known deliveries. When the shelf sells out, observed sales are a lower bound on demand. When rival prices are hidden, changes in each house's public revenue help estimate which rivals actually sold. The bot uses its own observed rating changes to adjust its estimate of rival transaction prices. Reputation gets more weight in longer games, where it has more time to earn customers. Cash pressure and thin shelves limit how much immediate margin the bot gives up to improve its rating.

## Supply

An order placed after tick `t` can first deliver at tick `t+2`. The bot projects active deliveries, plausible queued deliveries, sales, and shelf overflow before placing any replacement. It compares available drills, quantities, and durations on the extra value the package would generate after its prepaid cost. Shorter or smaller packages help a cash-constrained outpost start selling. Longer packages reduce the number of activation gaps and keep profitable supply booked. The bot tracks cash and free drill capacity across all orders in the batch.

If a contract misses its first activation chance, the bot requests the refund while the contract is still cancellable and raises its estimate of the offer needed at that drill. Near a known finish, it compares the score contribution of remaining deliveries and any live contract refund. If neither the duration cap nor the match length is exposed, it sends one cap probe and uses the validation result to size contracts in the same tick.

## Driver integration

Import the registry package from a driver within the `bot` module, then construct the strategy with `core.New("vanilla-gpt", nil, seed)`. The driver supplies observations, sends the returned actions in order, and honors the returned auction timer. The strategy uses only the core contract and the Go standard library.

```go
import (
    _ "hackitall/bot/internal/all"
    "hackitall/bot/internal/core"
)
```

| JSON parameter | Default | Effect |
| --- | --- | --- |
| `bidLeadMs` | `0` | Derive the lead time from auction timing. A positive value overrides the estimate, subject to the round length. |
| `bidBudget` | `0.87` | Maximum share of starting cash allocated to the auction before the working-capital reserve and per-store value caps. |
| `contractSpan` | `60` | Preferred ceiling on the supply planning span. The server cap and remaining ticks can shorten it, and exceptionally long games can increase it to control contract count. |

Pass the announced tick count and any known contract cap to the driver when available. With a hidden tick count, endgame timing is only as accurate as the driver's estimate. Demand and rating calibration assume the published rule shapes and use the default fulfillment, rating, and cancellation settings where the core observation has no setting.

## Verification

Run the regression tests from the `bot` directory with `go test ./...`. They cover late bidding, stale auction observations, cash-bounded bootstrap, duration-limit recovery, failed activation, and the final shopping tick.

| Practice simulation | First places | Other results |
| --- | --- | --- |
| Default map, baseline lineups, 50 to 600 playing ticks | 60/60 | 8 or 20 houses, sequential and parallel auctions, and one 22,000-cash scenario |
| Default-map variants, 20-house mixed baseline lineups, 125 to 1,600 ticks | 42/50 | Top three in all 50. Varied supplier capacity, population, demand, elasticity, auction format, and information visibility. |
| Default map, 15 playing ticks and a one-tick contract cap | 0/10 | Second in all 10. A single auction purchase determined the score because contracts could not deliver. |

These are results from the companion simulator using fixed seeds and simulated latency. This checkout contains the strategy contract and reference client, and the implementation has yet to be verified against a live arena.
