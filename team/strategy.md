# Strategy v0 — how we win The Spice Rush

Status: first version (2026-12-04, card #5). Every number here comes from the engine source or from arithmetic
on the default settings; nothing is measured yet. Each claim marked **[measure]** must be confirmed in the
arena before it is trusted. Update this file when a measurement changes the plan (and add the line to
`team/insights.md`).

## 1. The bet

Every team has the same coding agents, so most bots will be one model's first idea of a "good bot": bid a share
of the cash, order shelf-sized contracts at the listed price, sell at cost × margin or at half the reservation
price, constants picked by feel. We do three things they will not:

1. **A bot that computes instead of guessing.** The engine is deterministic and we have its source. Store value,
   unit cost, the profit-maximizing price and the value of a rating point are formulas. The few settings a
   player cannot read (demand per customer, elasticity, rating scales, game length) are **calibrated during the
   game** from our own sales and rating changes.
2. **A league instead of opinions.** One strategy code base runs against the real server and inside a fast
   in-process copy of the engine (thousands of games per second on the lab's 58 cores). Every idea is a measured
   A/B over many maps, settings and opponents; constants are tuned by search, not by an agent's taste.
3. **Three rounds, two re-tunes.** Round 1 shows us the real room (what stores sell for, what prices the zones
   settle at, how contested the drills are). We log everything, fit the simulator's opponents to it, and re-tune
   the parameter file between rounds. Code is frozen Saturday night; only parameters change on Sunday.

## 2. What the game pays for (default settings, a map generated like Default for 20 houses)

Reservation price `R = k × average listed supplier price` = 3 × 22 = 66. A customer wants 1.5 units at price 0 and
`1.5 × (1 − p/R)` at price p. With unit cost c the profit-maximizing price is **p\* = (R + c) / 2** ≈ 43–45, where
about a third of the pool buys and one customer is worth **≈ 10 credits of profit per tick**.

| | per store, per tick | 50 ticks | 300 ticks |
|---|---|---|---|
| every store owned (112 customers per store) | ≈ 1,060 | ≈ 53,000 | ≈ 318,000 |
| a third of the stores unowned (168 customers) | ≈ 1,590 | ≈ 80,000 | ≈ 477,000 |

Starting cash is 100,000. So:

- **Operating profit decides the game, not the cash we keep.** Already at 50 ticks two well-run stores earn more
  than the starting balance; at 300 ticks ten times more. Owning two good stores and running them without
  leaks is worth more than any auction saving. Having no store is DNQ, below every classified team.
- **The game length T changes the regime.** Short game (T ≲ 80): ratings barely move, play each tick for profit,
  and the auction price is a visible share of the score. Long game: reputation compounds (a 5.0 store gets up to
  10× the customers of a 0.5 store), so early ticks are an investment and the auction is about getting the right
  stores at any affordable price. The bot must be told T (`--ticks`, from the organizers) or estimate it
  (the server names the contract duration cap = 10 % of T in a refusal message: probe it at tick 0).
- **A store's value is its customers**: `Σ over its zones of population × rating share`. Two-zone stores
  (21 % of a generated map) reach about twice the customers with one shelf and one rating; zones with few owned
  stores are worth more per store. Shelf size is not a constraint (220–440 against sales of 40–120 per tick).

## 3. Rules that are easy to miss (checked in the engine)

| # | Fact (source) | What we do with it |
|---|---|---|
| R1 | A contract submitted after tick s activates at s+1 at the earliest and delivers on s+2 … s+D: **D paid, D−1 delivered** (`ContractService`, `processSupplierQueue`). | Unit cost is `price × D/(D−1)`: longest duration allowed, never D=1. All pricing math uses the effective cost. |
| R2 | An ACTIVE contract's refund counts `D − (tick − startTick)` ticks: **one more than the deliveries it still owes** (`ContractRefundCalculator`). Cancelling after tick endTick−1 gives back 0.8 × 2 ticks for giving up 1 delivery. | Cancel every contract at endTick−1 and take that delivery from the next contract instead: unit cost `(D−1.6)/(D−2)` instead of `D/(D−1)` — 1.13 vs 1.25 at D=5, 1.05 vs 1.11 at D=10. Needs D ≥ 3. **[measure]** against the value of holding drill capacity. |
| R3 | PLAYING starts at tick 0, before any `tick` event; contracts are accepted from that moment. | Detect PLAYING by polling `/game/state` when the last auction round closes, and sign at **tick 0**: stock arrives on tick 2. A bot that waits for the first `tick` event gets stock on tick 3 and joins the drill queue behind us. |
| R4 | ACTIVE contracts are never displaced; the queue is sorted by offered price only, all-or-nothing per contract. | Being first on the cheapest drill holds it for a whole contract. Renew before expiry with listed price +1/+2 and in tranches that fit the free capacity we can see (`usedCapacity`). A QUEUED contract loses one delivery per tick of waiting and 20 % if cancelled: never queue blind. |
| R5 | Listed drill prices span about ±20 % (18–24 on Default): 6 credits on a 21-credit margin. | Supplier choice is worth up to ~28 % of profit. Pay up to (next cheapest price − 1) for priority on the cheap drill. |
| R6 | A store with **zero willing demand** gets no stockout penalty; a store that sells nothing gets no price penalty. Unpriced stock sells for free. Empty shelf with a normal price: −0.04 rating per tick. | **Shield**: whenever the shelf is empty (always on tick 1, and before the first delivery), price at or above the reservation price. Set a price the moment a store is won (allowed during AUCTION). |
| R7 | The price effect on rating is `0.05 × (zone average − our price) / zone average` per tick, where the average is weighted by units sold and exists only when ≥ 2 stores sell in the zone. It does not depend on how much *we* sell. | Reputation has a price we can compute (section 4.3). Selling a few units far above the zone average costs the full penalty: when stock is short, either clear at a price near the average or shield, nothing in between **[measure]**. |
| R8 | Rivals' **cash is public** in every phase (`GET /leaderboard`, the `tick` leaderboard), so are store owners, every store's rating, and each rival's cumulative revenue. | In the auction we know exactly who can still bid and how much. In PLAYING, revenue per tick plus ratings give rivals' sales and an estimate of their prices. |
| R9 | Auction deadlines never extend; the leader cannot raise; round state is broadcast on a 250 ms poll. | The decisive bid goes in during the last poll interval, timed on the server clock with our measured round trip, at our full value-based cap (it is a sealed bid at that point, not high bid +1). |
| R10 | Final score = cash + stock × cheapest listed price + 0.8 × the prepaid remainder of live contracts. | End of game: last contracts end exactly at T, the buffer stock is run down, price returns to p\* (reputation has no future). |
| R11 | `demandPerCustomer`, `k`, rating scales, fulfillment target, cancel penalty and T are not readable. | Calibrate from our own stores: sales at two different prices give the demand line (pool and reservation price); rating changes minus the fulfillment term give the price term. Defaults until calibrated. |
| R12 | If stores > houses × max stores per house, some stores stay unsold and the last rounds have few or no eligible bidders. | Count remaining stores, rivals' free slots and their cash every round: prices collapse late in the auction, and a zone whose other stores stay unowned is worth more. |

## 4. The bot

One Go binary. `bot/internal/core` is the interface (contract: `team/contracts/bot-core.md`); `live` drives a
strategy against the server, `sim` against the in-process engine. Our strategy is `spice`: a world model plus
three policies, all reading one parameter file (JSON).

### 4.1 World model (shared by the three policies)

- Static: zones, populations, store→zone membership (map data if the server exposes it, else each auction
  round, complete from the first `zone-stats`), suppliers.
- Calibrated: demand per customer, reservation price, fulfillment and price scales, T and the duration cap.
- Per tick: our sales (stock before + deliveries − stock after), willing demand, each zone's average price
  (inverted from our own rating change), rivals' sales and price estimates (from public revenue and ratings),
  free capacity and its history per drill.
- Derived values used everywhere: effective unit cost `c`, profit per customer `m(p)`, customers per store,
  **W = value of one rating point** = `m × ∂customers/∂rating × ticks left` (zero at the rating cap), and
  **V(store) = Σ ticks × customers × m** under the expected ownership of its zones.

### 4.2 Auction

- Value every store with V before bidding. The cap for a store is `min(α × V, cash − working capital)`;
  working capital = the first contracts for the stores we will own (short first contracts when cash is tight).
- Sequential auctions show one store at a time in an order we cannot predict, but the *set* is known. Keep a
  target list (top stores by V per expected price) and a reservation level that falls as fewer chances remain;
  learn the room's price level from the rounds that closed (price paid / our V).
- Use the public numbers: a rival with no free slot or less cash than the current bid is out. If every rival
  that can still bid has less than X, X+1 wins. When stores left > free slots left, wait for the collapse.
- **Never DNQ**: if we own nothing and the remaining chances drop below a safety count, the cap becomes all
  affordable cash. A second store is a profit decision; the first is survival.
- Bid late (R9). One early low bid per wanted store as insurance against a missed snipe **[measure]**.
- ZONE_PARALLEL: bids in other rounds do not reserve cash or slots and batches close from the highest bid down;
  bid only on a set we can pay for in the worst closing order.

### 4.3 Pricing

Each tick, per store, maximize this tick's profit plus the value of the rating change it causes:

`maximize  customers × 1.5 × (1 − p/R) × (p − c)  +  W × Δrating(p)`

With the price term of R7 this gives `p = (R + c)/2 − W × 0.05 × R / (2 × pool × zone average)`: the monopoly
price minus a **reputation discount** that is large early in a long game and zero at the end or at the rating
cap. Shallow undercuts pay back fast (5 % below the zone average pays back in ~40 ticks; 20 % needs ~220),
which the formula captures without a hand-set schedule. On top of it:

- shield when the shelf is empty (R6); when stock is short, the lowest price that clears the shelf;
- at the rating cap, the highest price that keeps the rating there (the +0.004 fulfillment bonus pays for a
  price up to 8 % above the zone average);
- two probe prices in the first selling ticks to calibrate the demand line (R11);
- a multi-zone store has one price: maximize the sum over its zones;
- last ticks: W → 0, so the price returns to p\*.

### 4.4 Supply

- Tick 0: probe the duration cap, then sign for every store (R3). Quantity = expected sales at the planned
  price plus a buffer of about one tick of sales; the shelf absorbs delivery gaps, and stock is not lost at
  the end (valued at the cheapest listed price).
- Rolling contracts per store: cheapest drill with visible free capacity, in tranches; renew with a one-tick
  overlap when capacity allows; cancel at endTick−1 (R2); penny-jump on contested drills (R4, R5).
- Cash-limited start: short contracts first, lengthen as revenue arrives. Never spend the last contract cycle.
- Never overflow the shelf, never queue blind, cancel a queued contract as soon as waiting costs more than
  the 20 % penalty.
- End of game: durations cut to end at T (R10).

### 4.5 Never lose a round to operations

Act on events, not timers. One SSE stream; on any disconnect reconnect with backoff and rebuild the state from
`/teams/me`, `/game/state`, `/suppliers` and the stream snapshot. Integers only in requests. Respect
`Retry-After`. A panic in the strategy must not kill the process (recover, keep the last prices and contracts
rolling with a safe fallback). Every event and action goes to a JSONL log: it is the input for the re-tune.

## 5. How we use the machines

| Tool | What it answers | Cost |
|---|---|---|
| `sim` (in-process engine, Go) | which variant / parameter set is better, over thousands of games, maps, settings and opponent mixes | milliseconds per game |
| arena (real engine, `lab submit --run sim`) | does it hold on the real server; fidelity of the simulator; soak tests | ~1.5 min per 50-tick game, ~29 at once |
| tuner | best parameter file for a given belief about the room (mean score and worst-case rank, paired seeds) | minutes on 24 cores |
| telemetry report | where the credits leaked (auction spend vs store profit, queued ticks, overflow, stockout ticks, cancel penalties, end-game tail, rating lost) | free, every match |

Rules: the simulator must reproduce real matches tick for tick (fidelity test) before its results count.
Maps come from our generator with the organizers' own generator settings, randomized around them (houses,
stores per house, zone overlap, drill scarcity, T from 50 to 1,800, both auction types, max stores 1–3,
changed demand and rating settings). Opponents come from a **zoo**: the reference bot, several "what every
team's agent will write" bots produced from the public docs alone by different models and prompts, hand-made
extremes (overbidder, shelf-filler that hoards drills, price dumper, late sniper, bargain hunter), and our own
earlier versions. A change is promoted only if it wins on paired seeds across the zoo, not against one rival.

## 6. Agents: who does what

- **Zoo builders** get only the public docs and a plain "build a winning bot" prompt, never this file: their
  job is to be the room. Use different models for diversity.
- **Builders** take cards against the core contract.
- **Red team** (the strongest model): gets the telemetry report, our code and the best rival's code, finds
  the largest leak and proposes one structural change as an experiment card. It never tunes constants by hand:
  that is the tuner's job.
- **Humans**: get the answers only the organizers have (questions Q4, Q6, Q9, Q10: game length above all),
  run the Sunday runbook (plan S8), decide what is promoted.

## 7. Order of work

1. Friday: core contract (this card) → in parallel: live driver, fast simulator, map generator + arena
   options, zoo, `spice` v1 (every R-rule above in its simplest correct form).
2. Saturday morning: simulator fidelity, first league table, telemetry, tuner.
3. Saturday afternoon: measured experiments, one per card: auction policy, reputation pricing, supply and
   cancel tactics, long vs short games.
4. Saturday evening: 20-bot rehearsal on the unmodified server at 2 s ticks with network jitter; code freeze.
5. Sunday: connect in LOBBY, log round 1, re-tune parameters between rounds, collect ablation plots for the pitch.

## 8. Risks

- The room is not what we simulated → robust objective across zoo mixes, online calibration, and the re-tune
  after round 1.
- The hidden settings are not the defaults → nothing is hardcoded; R11.
- The simulator is subtly wrong → fidelity test, and every promotion is confirmed in the real arena.
- Overfitting to our own zoo → few parameters with a meaning, structure before tuning, held-out maps and bots.
- A crash or a missed lobby on Sunday → section 4.5, the rehearsal, plan S8.
