# vanilla-gemini

An autonomous Spice Rush strategy built purely from the public competition documentation (`GAME_MANUAL.md`, `README.md`, competitor slides, and `playbot`) implementing `core.Strategy`.

## Strategy Overview

### 1. Auction (Outpost Acquisition)
- **Store valuation**: Estimates each store's per-tick customer share across its known zones (falling back to map-average population per store when zones are hidden), computes willing demand at the profit-maximizing price $p^* = (R + c_{\min}) / 2$ (where $R = 3 \times \bar{c}$ is the reservation price), caps units at shelf capacity, accounts for contract activation overhead ($\text{dur}/(\text{dur}-1)$), and bids up to 45% of estimated game-long profit.
- **Working capital reserve**: Keeps 25% of starting cash in reserve so the house can prepay supply contracts as soon as `PLAYING` begins. When bidding for the first of multiple store slots, caps a single store at 60% of the remaining auction budget.
- **Anti-DNQ desperation**: If the house owns 0 stores and is not leading any round with $\le 2$ stores left unauctioned, it lowers its cash reserve to 10% and raises its valuation by 1.5x to avoid DNQ.
- **Late sniping**: Because auction deadlines never extend, the bot uses `wakeAtMs` to wait until the last ~1.2 seconds (clamped to half the round length) before bidding, respecting the bid cooldown and stepping slightly above the current high bid (`max(50, highBid/25)`). In `ZONE_PARALLEL`, it ranks open rounds by surplus (`maxWilling - need`).
- **Immediate pricing**: Sets an initial price on any won store while still in `AUCTION` so goods can never sell for free.

### 2. Pricing (Dynamic Margin + Stockout Protection)
- **Base price**: Targets the single-tick profit-maximizing price $p^* = (R + c_{\min}) / 2$ in monopoly zones. In contested zones during the first 70% of the game, blends up to 25% toward the revenue-maximizing price $R / 2$ to build rating via the relative-price signal, then shifts toward pure margin late in the game.
- **Zero-stockout rule**: Before each tick, calculates available stock (`Stock + activeNextTickDelivery`). If available stock is 0 (e.g. tick 0/1 before the first delivery arrives), prices at $\lceil R \rceil$ so willing demand is 0 and no stockout rating penalty is incurred. If willing demand at the base price exceeds available stock, raises the price to the market-clearing level where willing demand $\le$ available stock — earning higher revenue per unit while maintaining 100% fulfillment.
- **Overflow clearance**: When shelves are $\ge 75\%$ full, discounts toward $(p_{\text{base}} + R/2)/2$ to clear inventory before new deliveries are discarded.

### 3. Supply Contracts (Cost-Minimizing & Queue-Aware)
- **Maximum legal duration**: Because a contract of duration $d$ pays for $d$ ticks but delivers on at most $d - 1$ ticks (1 tick to activate), longer contracts have a much lower effective unit cost. The bot signs for `min(maxContractDur, remainingTicks)` (never $< 2$, and stops signing when $\le 1$ tick remains). If the server returns `DURATION_LIMIT`, it learns the cap and retries once with the allowed duration.
- **Seamless renewal**: Counts supply already scheduled for tick $t + 2$ (both `ACTIVE` and `QUEUED` contracts with `EndTick >= t + 2`), so expiring contracts are automatically replaced at `EndTick - 1` with zero gap and zero overlap, capped to shelf space.
- **Supplier selection & queue priority**: Sorts suppliers by listed price ascending (free capacity descending), splits demand across the cheapest available suppliers, and offers `listedPrice + 1` (or `+2` when utilization $\ge 75\%$) to beat exact-cost bids while checking profitability against the effective unit cost. If all suppliers are saturated, queues a smaller tranche (25% of supplier capacity) at `+2` on the cheapest supplier.
- **Doomed-contract cancellation**: Cancels any `QUEUED` contract with `EndTick - Tick <= 1` so it recovers the 80% cancellation refund instead of expiring for 0.
