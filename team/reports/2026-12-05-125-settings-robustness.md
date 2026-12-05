# Card #125: spice with low starting cash and 3 stores per house

Branch `card/125`, built on main 95158a8 (+ #122's `team/reports/gpt-bench/bench.py`). #122 (section 4) found two
settings, both readable by the bot from `/game/state` `auctionSettings`, where spice slips: a starting balance of
22,000 (best mean score but rank 4.2 / 4.6, 1.91 / 1.75 stores; vanilla-gpt ranks 2.0) and 3 stores per house
(rank 2.83 on finals40; one vanilla-gpt costs -8.7 % [-14.6, -2.7]).

**Short answer.** Both are the same bug in the auction's cash budget (`v2Worth`): money set aside for *later* needs,
computed in absolute credits or at inflated prices, leaves almost nothing to bid with.

1. **Low cash.** The auction keeps the map's working capital per store, `wc` (`model.go:564-571`, 3 ticks of a
   neutral store's purchases: 4-10k on finals40 maps, whatever the starting cash), for every slot. At 22k,
   `avail = 0.5 x (22,000 - 2 wc)` (`auction_guard.go:841-849`) is 0.6-3.9k for **each** store, while the room pays
   4-10k. Spice bid on nothing until the end of the sale, then took leftovers at exactly that cap (e.g. 3,881 +
   3,881 in a game with wc 7,119) and got 310 customers vs vanilla-gpt's 475.
2. **3 stores.** `v2Worth` reserves cash for the other k-1 slots at the price of the k-1 cheapest alternatives, each
   priced at the *top* rival's predicted bid (`auction_guard.go:765-795, 831-841`). The flat bidders (creeper, whale,
   sniper: ~27-42k on any store) make every alternative cost ~33k. The costly case is the end of the sale: holding
   one store, the reserve for slot 3 left store 2 a negative budget, and spice ended with **one** store in 16-23 of
   128 games (finals40; 1-2 on likely), at rank 9-15.

**Fix** (both on by default, both inert at the server defaults: 100k start, 2 stores; ALL IDENTICAL vs main):

- `lowCashRef` = 100000, `lowCashWCExp` = 1 (`auction.go` `auctionWC`): below 100k starting cash, the auction's
  working capital is `wc x startingBalance / 100k`. At or above 100k, or with the balance unknown, unchanged.
- `slotEndRounds` = 5 (`auction_guard.go` `v2Worth`): with more than 2 slots per house, holding a store and at most 5
  other stores left to sell (`chancesLeft`, the count `desperate` uses), no reserve for the further slots and no
  `firstStoreBudgetFrac` cap: the next store may take all spendable cash (every slot's working capital is kept).
  It changes 5-10 of 128 games on likely and 26-31 on finals40, the ones that ended with one store.
- A first 3-slot fix (commit 065809b: reserve capped at 50 % of spendable without a store, none with one) won on
  finals40 but **lost 5-8 % on likely** on the lab (#7519, #7525): it bought 2 expensive stores where main bought 3
  (2.36 vs 2.92). Replaced by `slotEndRounds`; its numbers are kept below.

## 1. The card's leads (a Gemini review), checked against the code

| lead | verdict | where |
|---|---|---|
| `workingCapital` is absolute credits; at 22k, 2 x wc leaves store 2 an avail <= 0 | **true**, and worse: it starves *both* stores. The reserve is per slot, map-derived (`units x (minPrice+1) x 3` ticks), independent of the starting balance. Measured `avail` at 22k: 639 (wc 10,361, finals40-08) and 3,881 (wc 7,119, finals40-01) for the whole sale | `model.go:564-571`, `auction.go:191`, `auction_guard.go:841-849` (main) |
| HighPenGuard / MinCashDur / penProbeSign thresholds are absolute | **mostly false**. HighPenGuard's tick-0 trigger is relative (`balance < 30 % x startingBalance`, `supply.go:1256-1257`); MinCashDur is a tick count (`supply.go:1559`). Only the penalty probe's `balance <= 5000` skip is absolute (`supply.go:286`): with the fix, post-auction cash at 22k is ~2-5k, so the probe is usually skipped and tick 0 runs with the prior penalty. Not a cause of the slip; not changed | `supply.go` |
| with 3 slots `v2Worth` reserves k-1 undepleted top bids for the other slots | **true**. The reserve is the sum of the k-1 cheapest alternatives' prices, each the top rival's predicted bid; flat bidders price every store at ~30k+, so with 3 slots the reserve ate 67k of 73k spendable (holding 0) and more than everything for slot 2 (holding 1) | `auction_guard.go:765-795, 831-841` (main) |

Also seen, not changed: `auctionStoreValueFromCust` scales the legacy store value by `startingBalance / 100k`
(`auction.go:174-177`). In auction v2 it only moves rule 2/3's "wanted" bars and the no-store end-of-sale cap.

## 2. Diagnosis (local, 48 games, finals40, strong field + 1 vanilla-gpt, T=500, seed 125001)

A debug print of `bidCap`/`v2Worth` per round (not committed) on the worst games:

- **22k start**: `cap = 0` on every store until the last ~5 rounds: `worth` 31-75k on the top stores (they are worth
  ten times their 4-9k price) but `avail` 0.6-3.9k. Spice then bought leftovers at its cap. Per game: 310
  customers and 8.4k paid vs vanilla-gpt 475 and 13.3k (vanilla-gpt keeps 2.2 ticks of one store's supply,
  `max(2.2 x cheapest x units, start / 12)`, and bids up to 87 % of its starting cash). 7 of 48 games ended
  with one store; at 10k start 46 of 48.
- **3 stores**: spice bid on 2 of 40 rounds in finals40-03 (`avail` 596-18,158 with 100k in hand); 11 of 48
  games ended with one store (rank 9-15), the rest with 3 stores but mid-quality ones.

Local A/B of variants (48 games, same seeds, paired total-score change, 95 % interval):

| variant | 22k | 50k | 10k | 22k T=50 |
|---|---|---|---|---|
| wc x (start/100k) (shipped) | **+75.0 % [+56, +94]**, rank 1.40 vs 5.48 | **+17.1 % [+8, +26]** | +183 % | +45.9 % |
| wc x (start/100k)^0.5 | +48.7 % | +11.3 % | +134 % | +36.3 % |
| wc x (start/100k)^1.5 | +72.2 % | | | |
| wc x (start/100k)^2 | **-37.8 %** (rank 13.1: under ~1k left, the #80 deadlock) | +12.6 % | | |

3-slot variants, 128 games, seed 125300 (the seeds of lab runs #7518/#7519), strong field, 3 stores per house;
"changed" = games not bit-identical to main:

| 3-slot variant | finals40 control | finals40 gpt | likely control | likely gpt | changed (likely) |
|---|---|---|---|---|---|
| reserve <= 50 % of spendable, none once a store is held, no slot cap then (first version, 065809b) | +5.6 % [-0.9, +12.2] | +11.0 % [+4.1, +17.8] | **-6.9 % [-9.7, -4.1]** | **-4.2 % [-7.2, -1.2]** | 107-114 |
| reserve <= 50 % of spendable while no store is held, only | -17.2 % (1-store games 16 -> 53) | -19.3 % | -1.8 % | -1.9 % | 17-19 |
| reserve <= 50 % of spendable always, slot cap kept | +0.4 % | +2.1 % | -0.5 % | +0.1 % | 21-22 |
| first version, store 2 capped at 0.70 of spendable | +0.5 % | +3.5 % | -3.6 % | -1.2 % | 106-111 |
| **end of sale (<= 5 stores left), holding a store: no reserve, no slot cap (shipped)** | **+4.7 % [+1.4, +7.9]** | **+8.4 % [+4.4, +12.3]** | +0.4 % [-0.1, +0.8] | +0.4 % [-0.4, +1.1] | 5-10 |
| same, <= 10 stores left | +5.2 % | +9.5 % | +1.0 % | +0.6 % | 16-24 |

10 vs 5 stores left, paired: +0.3 to +1.0 %, every interval across zero (noise); 5 changes fewer games. With the
shipped rule no game ends with one store (finals40 16 / 23 -> 0, likely 1 / 2 -> 0 / 1).

Also local (48 games): 200k start identical (48/48); the low-cash fix on top of ladder-sq-v2: +70.8 % at 22k.

## 3. Lab A/B (128 games per room, fresh seeds, T=500, paired TOTAL-score change of spice, fix vs main)

`team/reports/gpt-bench/bench.py --us spice --baseline spice@bot/params/c125-off.json` (`c125-off.json` turns both
fixes off = main), `--set` = the game setting. Strong field = control room + the room with one vanilla-gpt; Sunday
mix = control + the mix room (one house of every rival port + vanilla-gpt + LLM bots). DNQ 0 / 0 in every cell.
Stores: spice with the fix (lab) / main (local replication on the same seeds; strong field only).

| setting | field, suite | spice total change [95 % CI]: control room; rival room (all rooms) | rank fix / main | stores fix / main | run |
|---|---|---|---|---|---|
| 22k start | strong, finals40 | +76.2 % [+66.2, +86.2]; +74.4 % [+65.1, +83.7] (**+75.3 %**) | 1.30 / 5.32; 1.33 / 5.80 | 2.00 / 1.80 | #7514 |
| | strong, likely | +31.3 % [+22.5, +40.2]; +34.5 % [+25.8, +43.3] (**+32.9 %**) | 1.98 / 4.52; 2.14 / 5.15 | 1.98 / 1.79 | #7515 |
| | mix, finals40 | +81.2 % [+70.6, +91.9]; +70.7 % [+61.0, +80.4] (**+76.2 %**) | 1.34 / 5.83; 1.41 / 6.06 | 2.00 | #7520 |
| | mix, likely | +28.5 % [+22.0, +35.1]; +27.6 % [+20.2, +35.0] (**+28.1 %**) | 2.06 / 4.56; 2.24 / 5.12 | 1.98 | #7521 |
| 50k start | strong, finals40 | +9.2 % [+5.5, +12.8]; +12.7 % [+8.1, +17.3] (**+10.9 %**) | 1.16 / 1.54; 1.27 / 1.73 | 2.00 / 2.00 | #7516 |
| | strong, likely | +3.7 % [+0.5, +6.9]; +3.0 % [-0.1, +6.2] (**+3.4 %**) | 1.45 / 1.77; 1.88 / 2.11 | 2.00 / 1.98 | #7517 |
| | mix, finals40 | +12.6 % [+8.3, +16.9]; +7.5 % [+3.4, +11.6] (**+10.3 %**) | 1.18 / 1.43; 1.66 / 2.02 | 2.00 | #7522 |
| | mix, likely | +2.6 % [+0.5, +4.7]; +5.6 % [+3.1, +8.1] (**+4.0 %**) | 1.57 / 1.79; 2.10 / 2.72 | 1.99 | #7523 |
| 3 stores (shipped `slotEndRounds`, 19ce7ef) | strong, finals40 | +7.0 % [+3.7, +10.4]; +7.8 % [+4.3, +11.3] (**+7.4 %**) | 1.89 / 3.09; 2.43 / 3.50 | 2.79 | #7637 |
| | strong, likely | +1.1 % [-0.5, +2.7]; +1.0 % [-0.5, +2.6] (+1.1 %, noise) | 1.78 / 1.98; 2.02 / 2.16 | 2.89 | #7638 |
| | mix, finals40 | +3.2 % [+0.7, +5.6]; +6.0 % [+3.1, +8.9] (**+4.5 %**) | 2.41 / 3.05; 2.45 / 3.63 | 2.84; 2.75 | #7639 |
| | mix, likely | +0.1 % [-0.6, +0.8]; +0.0 % (mix room identical) (+0.1 %) | 1.68 / 1.73; 2.20 / 2.20 | 2.97 | #7640 |
| 3 stores (first version, 065809b, dropped) | strong, finals40 | +5.6 % [-1.0, +12.1]; +11.1 % [+4.3, +18.0] (+8.2 %) | 1.79 / 2.88; 2.12 / 3.55 | 2.16 / 2.71 | #7518 |
| | strong, likely | **-6.8 % [-9.6, -4.0]; -4.2 % [-7.2, -1.2] (-5.5 %)** | 2.12 / 1.64; 2.20 / 2.09 | 2.36 / 2.92 | #7519 |
| | mix, finals40 | +6.5 % [+0.2, +12.9]; +1.6 % [-5.0, +8.3] (+4.3 %) | 1.90 / 2.85; 2.79 / 3.55 | 2.14 | #7524 |
| | mix, likely | **-7.0 % [-10.1, -3.9]; -9.3 % [-12.0, -6.6] (-8.1 %)** | 1.88 / 1.53; 3.16 / 2.23 | 2.48 | #7525 |
| defaults (100k, 2 stores) | strong, finals40 | +0.0 %; +0.0 % (3,350,119 = 3,350,119) | 1.18 / 1.18; 1.40 / 1.40 | 2.00 / 2.00 | #7526 |
| | strong, likely | +0.0 %; +0.0 % | 1.66 / 1.66; 1.73 / 1.73 | 2.00 / 2.00 | #7527 |

The 22k / 50k runs were made at 065809b; `slotEndRounds` only runs with more than 2 slots per house
(`maxStores(o) > 2`), so they are the same games at 19ce7ef. With the low-cash fix, vanilla-gpt itself drops from
the top: in the 22k strong room it ranks 3.00 and spice 1.33 (main: spice 5.80). At 22k spice pays 18.7k for its
stores instead of 8.8k and gets 573 customers instead of 296.

## 4. Identity at the server defaults

`team/reports/125/identity_check.py` builds bot/cmd/league from main and from the branch and compares every game
(every house's score, rank, revenue, balance, telemetry and store results, plus every auction round), for spice's
defaults and for the ladder-sq-v2 preset: the 6 gauntlet rooms (finals40, T=500), the strong field with vanilla-gpt
(likely), T=50, likely T=200, and the `--scenarios` games whose random settings are the defaults' domain (>= 100k,
<= 2 stores); the branch is also played with `--trace`. Settings cells must differ, and a control-vs-warrior
negative control must differ.

- **#7641** (19ce7ef, the shipped code, vs main 343aa60, 32 games, seed 125520): **ALL IDENTICAL**: 32/32 in every
  default cell for both presets, scenarios 18/18 (14 out-of-domain games left out); start22k 0/32 identical (the fix
  acts in every game), stores3 28/32 and 26/32 identical (it acts in the end-of-sale cases only); negative control
  0/32.
- #7528 (065809b, first version, vs main 95158a8, seed 125500): ALL IDENTICAL as well; #7526/#7527 above: +0.0 %.

## 5. Runbook: announced short game, `auctionHorizon` = T (ticks hidden)

With the tick count hidden (as in the finals preset), the auction values a store at `auctionHorizon` = 70 ticks of
profit (`auction_guard.go` `v2Horizon`; with the count known it uses min(300, max(30, T)) by itself). If the
organizers announce a short game but hide the count, start spice with a params file setting `auctionHorizon` = T.
Measured: `--us spice@bot/params/c125-h<T>.json --baseline spice`, strong field, 128 games per room:

| T | finals40: control; vanilla-gpt room (all) | likely: control; vanilla-gpt room (all) | spice rank (f40 control, likely control) | runs |
|---|---|---|---|---|
| 15 | +189.5 % [+166.4, +212.7]; +228.4 % (+208.7 %) | +267.8 % [+247.9, +287.6]; +277.7 % (+272.6 %) | 9.76 vs 19.16; 3.92 vs 17.75 | #7529, #7530 |
| 30 | +4.6 % [+2.5, +6.8]; +3.6 % [+1.3, +5.8] (+4.1 %) | +20.0 % [+16.9, +23.1]; +20.7 % [+17.5, +24.0] (+20.4 %) | 4.03 vs 5.47; 3.52 vs 7.05 | #7531, #7532 |
| 50 | -0.9 % [-2.3, +0.5]; +0.5 % [-0.7, +1.8] (-0.2 %) | +0.4 % [-1.1, +2.0]; -1.0 % [-2.9, +0.9] (-0.1 %) | 1.76 vs 1.78; 2.82 vs 2.66 | #7533, #7534 |

At T=15 nobody earns back a store: main finishes with ~18k of its 100k (rank 19 of 20) and spice with horizon 15
with 52-78k. At T=30 it helps (most on likely); at T=50 it does nothing. Rule: **announced T <= 30 and ticks hidden:
`auctionHorizon` = T; T >= 50: leave it.** The presets are `bot/params/c125-h15.json`, `-h30`, `-h50`.

## 6. Code and tests

- `bot/internal/spice/auction.go`: `auctionView` keeps `s.auctionWC(o, ix)`; `auctionWC` scales the model's working
  capital below `lowCashRef`.
- `bot/internal/spice/auction_guard.go` (`v2Worth`): `slotEnd` (3+ slots, holding a store, `chancesLeft` <=
  `slotEndRounds`) zeroes the further-slot reserve and lifts the `firstStoreBudgetFrac` cap. The avail expression is
  untouched (same float order as main).
- `bot/internal/spice/params.go`, `bot/params/default.json`: `lowCashRef` 100000, `lowCashWCExp` 1,
  `slotEndRounds` 5 (validated >= 0); `bot/params/c125-off.json` = main's behaviour.
- `bot/internal/spice/settings125_test.go`: `auctionWC` unchanged at 0 / 100k / 100,001 / 200k and scaled at 22k;
  22k `avail` rises and still leaves every slot's working capital; with 2 slots `slotEndRounds` changes nothing;
  with 3 slots nothing mid-sale, and at the end of the sale `avail` = free - 3 wc against main's squeezed value.
  `go vet ./...`, `go test ./internal/spice/... ./cmd/tune` pass.
- `team/reports/125/identity_check.py`: the identity check above.

## 7. Open risks

- After the auction at 22k the fix leaves ~3.3k of cash on average (22,000 - 18,688 paid; least seen 1.7k; main
  ~13k). That is above the ~2k zone where #80 saw supply deadlock, but close; exponent 2 (wc x 0.05) fell into it (-37.8 %). Below ~15k start it is not measured on
  the lab (local 10k: +183 %, main had one store in 46 of 48 games).
- The penalty probe skips itself at `balance <= 5000` (`supply.go:286`, absolute): at 22k that is now the usual
  case, so tick 0 runs on the prior penalty. Harmless in the numbers above; not changed.
- 22k with 3 stores at once, 4+ stores, and unknown-to-us engine settings (demand, rating scales) are not on the lab.

