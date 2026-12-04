# vanilla-opus-v3

The third version of `vanilla-opus`. It starts from v2 (`../vanilla-opus-v2`, unchanged, as is v1 in
`../vanilla-opus`) and keeps v2's three main parts: the auction values a store by the customers it adds,
pricing is a per-tick search that weighs profit against rating, and supply is an inventory controller. v3
changes how contracts are ended, what the bot learns about hidden settings, how it avoids finishing the
auction without a store (DNQ), and fixes two failure modes found in the simulator.

The strategy imports only `hackitall/bot/internal/core` and the standard library. Every new behaviour can be
switched off with a parameter, which is how each one was measured.

## How v3 plays

**Auction.** As in v2: a store's value is the share of each zone's customers it adds to the stores we hold.
Unseen zone members are estimated, the budget is 45% of starting cash, and the per-store cap is
min(35% of value, slot budget × (0.5 + value/best)). The bot bids high + 5% and jumps to its cap in the last
40% of a round. v3 adds:

- **DNQ guard.** `left` = unsold stores. `hungry` = rivals with no store that led a round recently. While we
  hold nothing, the guard rises with `(hungry + 1) / left`. It starts when that ratio passes 0.8 and reaches
  85% of our cash at 1.25. The cap for the current store is max(normal cap, guard), and the quality filter is
  skipped. When the unsold stores are no more than half of (rivals with a free slot + 1), the cap is also at
  least 1.05 × the second-highest of the last six winning prices (the 75th percentile with fewer than three).
  It is still limited to 85% of our cash. Every rival with a free slot is counted, whether or not it has been
  seen bidding. The number of rivals seen leading depends on how often the bot is called, and the first
  version, which counted only those, behaved differently live than in the simulator (see the benchmarks).
  Passive rivals do no harm, because the floor follows the prices stores actually went for. A DNQ ranks a
  team below every classified team, so a high price for one store is worth it.
- **Jitter.** Each bot adds 0.5–2.5% to its cap, and also randomizes its bid steps, using a hash of its seed
  and the round. Copies of the same bot then do not tie at identical caps.
- **Speed.** The zone and store maps are built once per call. v2 rebuilt them for every store, which is
  O(stores²) and slow on large maps.

**Pricing.** As in v2: for each store, the bot searches for the integer price that maximizes
units sold × (price − unit cost) + V × rating change, where V is the worth of a rating point over the ticks
left (× 0.5). v3 changes three things:

- **Unit cost.** A contract of D ticks pays D deliveries' worth but delivers D − 1 times (it activates the tick
  after signing). With the tail cancel (below), it pays D − 2(1 − penalty) and delivers D − 2 times. The unit
  cost is therefore (cheapest listed price + premium) × the smaller of D/(D − 1) and (D − 2(1 − pen))/(D − 2).
- **Stalled stores.** If a store has stock, but every price loses to the rating penalty of a deep stockout,
  v2 keeps it closed. If little more stock is on the way (the units due after the coming tick, including
  contracts signed this tick, are under half the stock), closing cannot raise fulfillment later. v3 then drops
  the rating term for that store and sells at the best profit price. In v2 this was a deadlock: the cash was
  stuck in stock, no new contracts could be bought, and the store stayed closed until the last ticks of
  the game.
- **Learning a lower reservation price.** The bot assumes R = 3 × the average listed price, because k
  cannot be observed. Sometimes customers come and stock is on the shelf, yet a store sells nothing although
  at least 5 units were predicted. The price was then at or above the true R. After two such ticks, the higher
  of the two prices becomes an upper bound on R, and every later decision (price search, supply flow, premium
  ceiling) uses it. With k = 2, v3 kept pricing at about 47, above R = 44: the stock never sold, and the
  calibration (a multiplier) could not move the optimum. The bound only ever lowers R.

**Supply.** As in v2: need = flow + stock gap / rebuild − deliveries already due. Orders go to the cheapest
supplier with room (now ranked by listed price + our premium for it). The offer is listed + premium.
Durations shrink when cash is short. v3 adds:

- **Tail cancel.** For an ACTIVE contract, the refund is price × qty × (D − (tick − start)) × (1 − penalty).
  That is the deliveries still owed plus one. Cancelled one tick before its last delivery, a contract returns
  2 × (1 − pen) deliveries' worth (1.6 at the default 20%) and gives up one delivery. So each tick, for every
  contract whose last delivery is the next one, the bot compares the refund with what that delivery is worth:
  units we would sell next tick are worth price + 5 (a lost sale also costs rating), and the rest are worth
  their replacement cost (only the cheapest listed price in the last two ticks). It cancels when the refund is
  worth more. To keep the shelf full, the replacement is signed a tick earlier: when a contract's last delivery
  is at t+2 and its supplier still lists room at no higher price, more than 3 ticks are left, and cash is not
  tight. The last condition was added when the early replacement lost on cash-bound maps (avg-trap-low: +42%
  after the fix, 20 games).
- **Penalty and duration probes.** If the duration cap is unknown, it is probed with a contract far over any
  cap, which the server refuses for free. The refusal states the cap. When the game length is hidden, the
  length is taken as cap / 0.1. On tick 1 or later, once the cap is known, a tiny contract (≤ 10 units,
  2 ticks, less than 1/20 of our cash) is signed and cancelled as soon as its id arrives. The cash change
  after sales and contract payments shows what the cancel returned, and so the penalty. Each tick with
  cancellations adds a reading, and the bot uses their median (default 20% until one exists). The penalty
  drives the tail cancel, the unit cost and the stuck-contract rule. Sim checks: estimates of 0, 50 and 100 at
  those settings; at 100% there are no tail cancels.
- **Stuck contracts.** A contract still QUEUED after its first chance is cancelled only when the refund beats a
  fair chance of activating next tick: (1 − pen) × D ≥ 0.5 × the ticks it could still deliver. Otherwise it is
  kept, but supply plans as if it did not exist. v2 always cancelled, which is wrong at a steep penalty.
- **Adaptive premium.** Each supplier has its own premium, starting at 2. A contract stuck in a supplier's
  queue means rivals offer at least as much there, so the premium rises by 1. Its ceiling is 30% of our margin
  at the profit price. After eight contracts in a row activate at their first chance, it falls by 1, but never
  below 2. The supplier is avoided (v2's 6/12/18-tick block) only once its premium is at the ceiling.
- **Replan within the tick.** When a DURATION_LIMIT refusal teaches the cap, the refused orders are signed
  again in the same tick, once all results of the tick's actions have arrived.
- **Game length.** If the game goes on past the length we believed (a hidden or wrongly guessed length), the
  believed end moves forward by min(max(cap, 3), 10) ticks each time. Supply and pricing keep running.

## Changes from v2, with the evidence

All numbers are from `bot/cmd/league` (the in-repo simulator) on paired seeds, with v3 played against itself
with one feature switched off by parameter, unless noted. "Suite" means the map suite without its two slowest
maps, `--suite likely,supply,topology,shelf,robust,realistic,finals40,crowded,tiny` (83 maps; 332 games = 4 per
map). The numbers were measured when each change went in, so later rows include the earlier changes.
F1 is the field `vanilla-opus-v2:4, vanilla-opus:3, baseline:4, ref ×8` (four ref parameter sets), plus the
bot under test.

| change | measurement | result |
|---|---|---|
| tail cancel (+ early replacement) | suite, 50 ticks, 332 games, on vs off | +8.8% mean of per-game ratios, 148 wins / 15 losses |
| | suite, 200 ticks | +2.6% |
| | avg-trap-low + big-numbers, 40 games, after the cash-tight rule | +23% (34 W / 6 L) |
| DNQ guard + jitter | 10 v3 vs 10 v2, default map, 50 ticks | v3 114,781 (DNQ 0%) vs v2 113,977 (DNQ 23.8%) |
| | same, 200 ticks | v3 327,065 vs v2 312,074 |
| | 20 × v3 self-play, default map, 50 ticks, guard on vs off | DNQ 0% (mean 107,615, 200 games) vs 4.4% (112,528, 100 games) |
| floor: count every rival with a free slot, fire at ½ the rounds (was: rivals seen leading, 1×) | live 10-v-10 at 50 ticks: the first version paid up to 37k for early stores and lost to v2 by 1.7% and 6% | the simulator undercounted "seen leading" rivals; counting all of them reproduces the live overpaying there (20-copy self-play 97.9k); at ½ the rounds: 107.6k, DNQ 0% (0.35×: 0.3% DNQ); F1 and v2 head-to-head unchanged |
| hidden length (`--hide-ticks`), duration probe, length overrun | 10 v3 vs 10 v2, 200 ticks | v3 367k vs v2 112k (v2 assumes 50 ticks) |
| adaptive premium (floor 2) | F1, 200 games, on vs off | +3.8% (145 W / 19 L) |
| | field F2 (`vanilla-opus:6, baseline:6, ref ×5`), 200 games | ±0 (identical scores) |
| stalled-store opening (+ cash-tight rule) | suite, 50 ticks, 332 games, on vs previous v3 | big-numbers ×80 (from 0.4–1.4M to 35–80M); other maps within ±2% |
| reservation-price bound | F1, 200 games, `--set demandElasticityK=2`, on vs off | +44.9% (200 W / 0 L) |
| | F1 at k = 2.5, 3 and 4; 150 `--scenarios` games; suite | no change (±0.01%) |
| effective unit cost | F1 and suite | neutral; kept because it follows the tail cancel's cost |
| penalty-aware stuck handling | `--set contractCancelPenaltyPercent=90` checks | no unstick cancels at a steep penalty, stuck contracts still excluded from planning |

Tried and dropped:

- A fixed premium of 3: +6.4% in F1 but −3.7% in F2.
- Adaptive premium with floor 1, and the version that never blocked the supplier: in F2 it retried a full
  supplier (3 stuck contracts per game instead of 0) and lost 2.6%.
- Blocking the supplier on every stuck contract while adaptive: +1.9% in F1, against +3.8% when blocking only
  at the ceiling.
- Filling the cheapest room first when no supplier takes the whole order: identical results.
- DNQ-guard floor counting only storeless rivals (also with 1.5× and 2× as many rounds): 20-copy self-play
  mean 108–109k, but DNQ 1.4–2.5%.
- Auction budget 0.35, 0.60 and 0.75 (0.45 is best in F1).
- Rating horizon 0.25, 1 and 2. At 200 ticks, 1.0 gave +0.9% (66 W / 34 L, 100 games) and 0.25 gave −2.3%;
  at 50 ticks 0.5 was best, so it stays.

## Benchmarks

### Simulator: v3, v2, v1 and ref in one mixed field

Each game has 20 houses: `vanilla-opus-v3:2, vanilla-opus-v2:2, vanilla-opus:2, ref:2, baseline:4` and the
reference bot with four parameter sets (`ref@refA..refD.json`, 2 each). So
every game compares all four bots on the same map and seed. The script is:

    M="vanilla-opus-v3:2,vanilla-opus-v2:2,vanilla-opus:2,ref:2,baseline:4,ref@p/refA.json:2,ref@p/refB.json:2,ref@p/refC.json:2,ref@p/refD.json:2"
    go build -o league ./cmd/league
    ./league --workers 6 --lineup $M --games 200                      # default map, 50 ticks
    ./league --workers 6 --lineup $M --games 166 --suite likely,supply,topology,shelf,robust,realistic,finals40,crowded,tiny
    ./league --workers 6 --lineup $M --games 100 --ticks 200 [--hide-ticks]
    ./league --workers 6 --lineup $M --games 150 --scenarios
    ./league --workers 6 --lineup $M --games 100 --set contractCancelPenaltyPercent=50   # likewise demandElasticityK=2|4,
                                                                      # auctionStrategy=ZONE_PARALLEL, auctionMaxStoresPerTeam=3
    ./league --workers 6 --lineup vanilla-opus-v3:1,vanilla-opus-v2:1,vanilla-opus:1,ref:1,baseline:1,ref@p/refA.json:1 --games 200

The reference-bot parameter files (`p/ref*.json`):

    refA {"bidMultiplier":0.1,"priceMargin":1.5,"contractQty":40,"contractDur":5,"maxContracts":3,"signAtTick0":true}
    refB {"bidMultiplier":0.2,"priceMargin":2.0,"contractQty":80,"contractDur":5,"maxContracts":2}
    refC {"bidMultiplier":0.4,"priceMargin":1.3,"contractQty":20,"contractDur":4,"maxContracts":4}
    refD {"bidMultiplier":0.05,"priceMargin":2.4,"contractQty":150,"contractDur":5,"maxContracts":1,"signAtTick0":true}

Each cell: mean net worth per house / mean rank (1–20) / mean of score ÷ the game's best score. DNQ is shown
when it is not 0.

| condition | games | v3 | v2 | v1 | ref |
|---|---|---|---|---|---|
| default map, 50 ticks | 200 | 170,127 / 2.13 / 0.89 | 151,403 / 2.88 / 0.79 | 85,814 / 12.76 / 0.45 | 97,900 / 10.07 / 0.51 DNQ 95% |
| suite, 50 ticks (83 maps × 2) | 166 | 1,627,089 / 2.27 / 0.83 | 338,969 / 3.44 / 0.68 DNQ 1% | 441,972 / 9.00 / 0.33 DNQ 1% | 97,590 / 11.32 / 0.28 DNQ 94% |
| suite without big-numbers | 164 | 392,672 / 2.28 / 0.83 | 315,913 / 3.42 / 0.69 DNQ 1% | 135,811 / 9.06 / 0.33 DNQ 1% | 97,561 / 11.31 / 0.29 DNQ 94% |
| default map, 200 ticks | 100 | 594,194 / 3.56 / 0.81 | 574,482 / 3.87 / 0.78 | 437,410 / 6.79 / 0.60 | 97,578 / 15.34 / 0.13 DNQ 93% |
| default map, 200 ticks, `--hide-ticks` | 100 | 673,685 / 2.23 / 0.85 | 154,817 / 7.44 / 0.20 | 74,621 / 17.39 / 0.10 | 97,578 / 13.61 / 0.13 DNQ 93% |
| `--scenarios` (random map + settings) | 150 | 2,915,047 / 3.43 / 0.72 | 2,672,113 / 4.04 / 0.65 | 1,800,782 / 7.77 / 0.39 | 111,979 / 13.05 / 0.14 DNQ 94% |
| 6 houses (one each + baseline + refA) | 200 | 296,181 / 1.28 / 0.93 | 254,317 / 1.74 / 0.81 | 113,370 / 3.83 / 0.37 | 74,200 / 5.54 / 0.24 DNQ 14% |
| cancel penalty 50% | 100 | 162,749 / 2.25 / 0.87 | 149,073 / 2.75 / 0.80 | 62,398 / 14.29 / 0.33 | 97,200 / 9.62 / 0.52 DNQ 93% |
| elasticity k = 2 | 100 | 88,502 / 8.81 / 0.85 | 62,340 / 14.67 / 0.60 | 42,166 / 18.14 / 0.40 | 97,200 / 6.14 / 0.93 DNQ 93% |
| elasticity k = 4 | 100 | 183,869 / 2.11 / 0.88 | 158,031 / 3.08 / 0.76 | 85,482 / 12.24 / 0.41 | 97,200 / 10.47 / 0.47 DNQ 93% |
| ZONE_PARALLEL auction | 100 | 195,324 / 1.97 / 0.77 | 152,311 / 3.06 / 0.61 | 78,648 / 13.43 / 0.31 | 97,200 / 9.79 / 0.39 DNQ 93% |
| 3 stores per team | 100 | 169,472 / 2.11 / 0.91 | 155,316 / 2.93 / 0.84 | 104,252 / 8.77 / 0.56 | 97,200 / 10.68 / 0.53 DNQ 93% |

- Suite: the mean is dominated by `big-numbers` (populations ×400). There v2 sat closed on its stock (see
  stalled stores) and v3 made tens of millions. The row without it is the fairer view.
- k = 2: no store earns its price back. The default ref bot rarely buys a store (DNQ 93%) and keeps its cash,
  so it "wins" on net worth, but a DNQ ranks below every classified team. v3 is the best of the classified
  bots.
- `--hide-ticks`: v2 assumes 50 ticks and winds down from tick 46 in a 200-tick game. v3 probes the duration
  cap at tick 0 and infers the length from it.

### Simulator: head-to-head (20 houses, default map), final version

| lineup | games | first bot: mean / rank / DNQ | second bot: mean / rank / DNQ |
|---|---|---|---|
| 10 × v3 vs 10 × v2, 50 ticks | 200 | 112,730 / 9.86 / 0% | 108,101 / 11.14 / 17.7% |
| 10 × v3 vs 10 × v2, 200 ticks | 100 | 323,295 / 9.74 / 0% | 304,526 / 11.26 / 0% |
| 10 × v3 vs 10 × v1, 50 ticks | 200 | 119,717 / 5.50 / 0% | 33,298 / 15.50 / 0% |

In the 50-tick mix, about one v2 copy in six ends without a store; v3 had none in any game above. With the
guard switched off, the head-to-head is unchanged (the jitter alone keeps v3 copies from tying). The guard
matters in 20-copy self-play: DNQ 0% with it, 4.4% without.

### Real engine (`arena/arena.py`, 20 houses, 2 s auction rounds, 200 ms ticks)

    LAB_CPUS=6 python3 arena/arena.py --seed N --us 1 --bot-flag strategy=vanilla-opus-v3 [--ticks 200]
    LAB_CPUS=6 python3 arena/arena.py --seed 3 --us 1 --opponents zoo:vanilla-opus-v2,vanilla-opus --bot-flag strategy=…
    LAB_CPUS=6 python3 arena/arena.py --seed 4 --us 10 --opponents zoo:vanilla-opus-v2 --bot-flag strategy=vanilla-opus-v3

(The script's closing summary fails with `ModuleNotFoundError: botlog`, because that module is not in the repo.
The result table is printed before that, so it is unaffected.)

Before the floor change (first version of the guard):

| match | v3 | v2 (same seed, separate run) |
|---|---|---|
| 19 ref bots, seed 1, 50 ticks | 239,703 (rank 1) | 308,055 (rank 1) |
| 19 ref bots, seed 2, 200 ticks | 1,374,348 (rank 1) | 1,474,112 (rank 1) |
| 1 vs 10 v2 + 9 v1, seed 3, 50 ticks | 119,143 (rank 6, 1 store) | 115,250 (rank 9, 1 store) |
| 10 v3 vs 10 v2, seed 4, 50 ticks | mean 108,387, no DNQ | mean 110,274, no DNQ |
| 10 v3 vs 10 v2, seed 5, 200 ticks | mean 354,151, no DNQ | mean 253,871, 2 DNQ |
| 10 v3 vs 10 v2, seed 6, 50 ticks | mean 103,433, no DNQ | mean 109,856, no DNQ |

The auction order is random in every live run, so the separate runs measure the stores each bot drew. In the
seed-1 run, v3 lost three rounds by one unit to ref bots and then bought both stores of one zone (290
customers), while v2 drew stores with 510. In the seed-2 run v3's stores had 596 customers at tick 0, against
v2's 656. The 50-tick head-to-heads exposed a real problem: the v3 copies won rounds 1–10 at up to 38k, because
the DNQ floor was active from round 5 (the live driver sees nearly every bidder lead). The v2 copies then
bought the later stores, including the two-zone ones, at about 25k. This led to the floor change described
above.

With the final version:

| match | v3 | other |
|---|---|---|
| 10 v3 vs 10 v2, seed 6, 50 ticks | mean 104,031, no DNQ | v2 mean 103,250, 1 DNQ |
| 10 v3 vs 10 v2, seed 4, 50 ticks | mean 110,991, no DNQ | v2 mean 108,999, 2 DNQ |
| 20 × v3, seed 7, 50 ticks | mean 96,614, no DNQ (2-store copies, which overpaid, are last) | — |
| `--scenario 6` (shifted settings, 9 houses, 200 ticks), 1 v3 vs 3 v2, 3 v1, 2 baseline | 633,357 (rank 1) | best v2 504,162 |

Live checks: the duration probe works (cap 5 learned at tick 0). There were no rejected contracts or prices.
Tail cancels behave as expected; the refund formula was checked against `ContractRefundCalculator`. The live
driver returns no contract id for a sign, so the penalty probe is never cancelled at once. The penalty is
then learned from the ledger readings of tail cancels instead. Use an absolute `--out` with `--scenario`
(a relative one breaks the map generator step).

## Known weaknesses

- **k above 3 is not learned.** The reservation-price bound only moves down. With k = 4, v3 prices for
  R = 3 × average and leaves margin unused. The demand calibration absorbs the volume error but not the
  price error. It still finished first in that setting.
- **Game length in a live match.** When the length is hidden, it is inferred as duration cap / 0.1. If the
  real fraction is 0.05 or 0.2, the inferred length is 2× or 0.5× the truth. A length that is too short is
  repaired as the game runs on, but in the meantime the endgame logic (shorter contracts, selling stock at
  the floor value) fires early, possibly several times. A length that is too long makes the auction
  overvalue stores and leaves stock unsold at the end.
- **The DNQ guard can overpay.** In a crowded auction, the first store may cost up to 85% of cash. This is
  right when stores earn their price back (default economics), but expensive when margins are thin (k = 2,
  where every house that buys a store ends below its starting cash).
- **The refund formula for active contracts is assumed.** The tail cancel relies on the engine refunding the
  deliveries still owed plus one. The penalty probe measures only a queued cancel. If the live engine refunds
  differently, the ledger readings from tail cancels disagree with the probe. The median keeps the estimate
  stable, but the tail-cancel decision would be wrong.
- **The supplier premium learns only from our own contracts.** It rises after we get stuck and falls after
  quick activations. Rivals' offers are never seen, so the first stuck contract at each supplier is the price
  of learning.
- **Long games gain less.** At 200 ticks the lead over v2 is a few percent. Most of v3's gains act early
  (tail cancel, auction) or in rare failure modes (stalled stores, k = 2, DNQ).
- **The DNQ guard is insurance with a price.** In 20-copy self-play it costs about 4% of the mean against no
  guard (107.6k vs 112.5k), in exchange for no DNQ (4.4% without it). Its ratio part (`guardStart`/`guardSpan`)
  almost never fires in the simulator (2 of 2,000 houses), so it was not tuned.
- **The penalty probe needs a contract id.** The live driver's sign results carry none, so the probe contract
  runs (or is tail-cancelled) instead of being cancelled at once. The penalty is still learned from tail
  cancels.
- **Opening bids lose races in live play.** Against fast bidders, the minimum opening bid is refused
  (BID_TOO_LOW) because our view of the high bid is stale, and each refusal costs a 500 ms cooldown. That
  matters in 2 s rounds. v2 behaves the same.
- **Evidence is mostly simulator evidence.** The real-engine matches above are few (one per setting), and the
  random auction order dominates single runs.

## Parameters

`Params` in `strategy.go` (JSON; an unknown field is an error). From v2: `auctionBudgetFrac`, `valueFrac`,
`bidStepFrac`, `snipeMs`, `minQualityFrac`, `elasticityK`, `demandPerCustomer`, `fulfillTarget`,
`fulfillReward`, `stockoutPenalty`, `ratingDeltaScale`, `maxRating`, `ratingHorizon`, `supplyPremium`,
`bufferTicks`, `rebuildTicks`, `minDur`, `firstDur`, `blockTicks`, `defaultTicks`, `cashReserveFrac`. New in
v3: `tailCancel` (true), `saleBonus` (5), `penaltyProbe` (true), `dnqGuard` (0.85, 0 = off), `guardRounds`
(0.5), `busyAll` (true), `guardStart` (0.8), `guardSpan` (0.45), `effectiveCost` (true), `adaptivePremium` (true), `minPremium` (2), `premiumStep` (1), `premiumDecay` (8),
`maxPremiumFrac` (0.3), `stallOpen` (true), `learnK` (true).
