# Trial zoo: imitations of the trial-server families, their fidelity, and spice in that field (card #132)

Inputs: the measurements of card #127 (`2026-12-05-trial-profiles.md`, `game{2,3}-profile.json`) checked against the
raw admin exports of G2 (t40a, 500 x 1 s ticks, 5 s rounds) and G3 (t40c, 500 x 2 s ticks, 10 s rounds). Code:
`bot/internal/zoo/trialfield` (11 bots), `ra7van-trial` (preset in `bot/internal/zoo/ra7van`), rooms in
`bot/maps/trialrooms.go`, `league --fingerprint` + `arena/trial/zoofit.py` (sim vs real, per family).

## What each imitation does

None of these teams' code is known. Each family is a set of rules that reproduces what was measured: target stores,
amounts, ms before the deadline, re-bids; contract duration, qty, premium, cadence, cancels, end trimming; tick-0
price, price level per tenth of the game, how often it changes. Every behaviour is a `Params` field whose default is
the measured value, so a perturbed copy is one JSON file (`--lineup trial-diana@x.json`).

| name | real seat(s) | auction | supply | price |
|---|---|---|---|---|
| trial-ph-bench | ph0en1x id 8 (B2: 2nd G2, 1st G3) | one bid of 0.8 x (balance - 12,000) = 70,400 on the top-population store 186-268 ms + RTT/2 before the end; cheap 2nd store in the last 3 rounds | target 32 ticks, cut to what the cash pays for (gives the measured 3-4-tick start and the move to 32 ticks) | ceil(R) at tick 0, walks down, measured curve 1.85 -> 2.33 x cheapest |
| trial-ph-sniper | id 7 (B1: 1st G2, 10th G3) | a pop-rank 4-7 store at 0.55 x balance 23-28 ms before the end | as bench | as bench (own curve) |
| trial-ph-ladder | id 11 (B5) | nothing before 40 % of the auction, then a top-10 store, 225 / person | qty 6, 30 ticks, list + 3, up to 3 a tick | ceil(R) + 1, -1 a tick |
| trial-ph-ladder43 | id 12 (B6, G3 only) | same from round 1, 78,741 on 318 people | qty 6, 43 ticks, list + 1 | as ladder |
| trial-ph-mid | id 9 (B3) | cheap opening bids, 0.6 x balance on a top-8 store, answers 44 % of outbids | 23 ticks, qty 19-28 | ~2.2 x cheapest |
| trial-ph-weak | id 10 (B4) | bids from round 1 and escalates | one 18-tick qty-17 contract per store, renewed on expiry | 0.66 R |
| trial-diana | Team A 1/2 | store 1 at 0.38-0.485 x balance 0.7-2.6 s before the end; store 2 = balance - 12,000 | 3-tick early, then 40/8-tick, 90 % cancelled at EndTick-1, last ones end at T+1 | 1,000,000 at tick 0, then curve |
| trial-regular | Team A 5/6 | small bids in most rounds 1.9-2.8 s before the end, answers half the outbids (x1.03), jumps to a value cap ~1 s before the end | 50-tick (cap) qty <= 17, 95 % cancelled at EndTick-1, trimmed to T | 9 x round(average list price) at tick 0 |
| trial-apex | Team A 3/4 | 5,000 at round open, +500 per outbid | one full-shelf 5-tick contract on the 3rd-cheapest drill every 4-8 ticks (refused when it cannot pay) | cheapest + 2 |
| trial-teamd | Team D 1 | only in the last ~30 % of the auction, one bid per round | nothing at tick 0; 50-tick qty 5-10, cancelled at EndTick-1, trimmed to T; one store until t20 | 1,000,000 while empty |
| trial-teame | Team E 1 | high x 1.06, then its cap; bids 2 on a round nobody bid on | 30-tick qty 15-24 on the 2nd-cheapest drill | 0.525 R, rising late |
| ra7van-trial | Team C 1-6 (Razvan) | ra7van-v2 (caps 0.55 x 65,000 = 35,750, late start) + first bids 283-1,300 ms before the end, the same moment for all six seats | v2's | v2's |

All flow-supplied bots size orders from what each store actually sold last tick (stock before + deliveries - stock
now, compared with the demand model at the price it held), order only when a contract signed now can reach the
first projected shortage, never more than the shelf takes, cancel a contract still queued a tick after signing (80 %
back, drill avoided 3 ticks), and fit one tick's orders to the cash by shortening durations (down to 3), then
quantities. Pricing is the family's measured curve, not its (unknown) logic: it does not react to spice.

## Fidelity: real vs sim (exact 20-seat lineups, 32 games per game, default network)

`league --lineup trial-ph-bench --room trialfield-g{2,3}-bench --games 32 --fingerprint fp.json`, then
`python3 -I arena/trial/zoofit.py --sim fp-g2.json --sim-g3 fp-g3.json --md`. Real = the seat(s) in that game; sim =
mean over 32 games (± 95 %). G2's Team B 6 never connected: that seat is `absent` (0 stores, 100,000 kept).

| family | real score G2 / G3 | sim G2 / G3 | real rank G2 / G3 | sim rank G2 / G3 | real paid/store G2 / G3 | sim G2 / G3 | price med real / sim (G3) |
|---|---|---|---|---|---|---|---|
| ph-bench | 2.45M / 2.93M | 2.21M / 2.53M | 2 / 1 | 4.8 / 3.5 | 42,980 / 43,210 | 41,903 / 42,304 | 37 / 37 |
| ph-sniper | 2.55M / 1.91M | 2.18M / 2.11M | 1 / 10 | 5.2 / 6.4 | 46,000 / 39,396 | 43,804 / 42,674 | 38 / 39 |
| ph-mid | 1.77M / 1.95M | 2.14M / 1.91M | 12 / 9 | 5.5 / 9.6 | 40,781 / 34,918 | 39,375 / 38,851 | 43 / 42 |
| ph-ladder | 1.80M / 2.52M | 1.74M / 1.77M | 10 / 3 | 9.8 / 10.8 | 37,849 / 43,000 | 40,444 / 40,844 | 39 / 39 |
| ph-ladder43 | – / 2.19M | – / 2.08M | – / 6 | – / 7.0 | – / 45,944 | – / 44,007 | 39 / 39 |
| ph-weak | 0.55M / 0.47M | 0.55M / 0.54M | 17 / 18 | 17 / 18 | 31,327 / 32,638 | 31,150 / 32,027 | 47 / 46 |
| diana (2) | 1.93M / 1.87M | 1.54M / 1.62M | 8 / 11.5 | 12.1 / 13.4 | 44,000 / 43,389 | 44,000 / 44,000 | 38.5 / 38 |
| regular (2) | 1.43M / 1.91M | 1.68M / 1.80M | 14.5 / 10 | 10.4 / 11.1 | 5,638 / 34,494 | 26,090 / 25,468 | 36 / 36 |
| apex (2) | 18k / 23k | 25k / 26k | 19.5 / 19.5 | 18.5 / 19.5 | 11,007 / 24,680 | 15,183 / 15,970 | 21 / 21 |
| teamd | 2.05M / 2.22M | 2.01M / 2.01M | 4 / 5 | 7.2 / 8.7 | 16,334 / 25,262 | 29,699 / 28,684 | 39 / 39 |
| teame | 1.42M / 1.48M | 1.90M / 2.07M | 15 / 15 | 8.1 / 8.0 | 26,856 / 26,908 | 30,148 / 26,738 | 36 / 37 |
| Razvan (6) | 1.92M / 1.88M | 1.78M / 2.03M | 7.8 / 10.2 | 8.4 / 8.4 | 30,711 / 29,150 | 31,020 / 30,950 | 40.5 / 38.3 |

Spearman rank correlation of the family means: 0.75 (G2), 0.57 (G3). Score levels: 9 of 12 families within ±15 %
of the real seat in G3, all within ±25 % except teame (+33 / +40 %). Prices, store prices paid, contract durations
and quantities (ladder, ladder43, weak, mid, regular, teamd, teame, Razvan) match to the unit; tick-0 prices match
exactly (63/69 ceil R, 64/70, 189/207, 1,000,000, 20/21, 33/36).

Tuning, before -> after (G3 lineup, 16 games): the first version had the cash-starved families stuck on 3-tick
contracts that overflowed the shelf (bench 2,260, sniper 1,825, diana 519, mid 2,642 points). Cancel-stuck +
cash fitting: bench 49,917, diana 1.08M. Sales-learned demand, order only when the contract reaches the shortage,
overflow cap: bench 2.61M, sniper 2.30M, mid 1.99M. Ladder up to 3 signs a tick: 1.47M -> 1.86M (real 2.52M). Qty caps
(regular <= 17, teamd <= 10, teame <= 24, mid <= 28): contract counts from 31 to 172-251 (real 114-168).

Known gaps:
- teame plays too well (+33-40 %); real teame was 15th in both games, sim 8th. Not found why (prices, durations,
  quantities, paid/store all match); treat its seat as "a decent bot", not as Team E.
- ph-sniper's first bid lands later than real (round 17-19 vs 3 / 7): at 23-28 ms before the end with the default
  20-120 ms latency it often arrives after the deadline and falls back; the real one hit 3 of 3.
- bench / sniper / diana stay on short contracts longer than real (duration med 6-8 vs 13-32; diana 3 vs 8), and
  bench / sniper overflow ~11k / 8k units a game (real < 1k): their cash-driven durations grow slower than the real
  ones. Scores are still within 13-20 %.
- ph-weak is not starved in the sim (stockout ticks 3 % vs 87 %), same score.
- regular's G2 store prices (5,638 a store) are not reproduced: the sim regular pays ~26k in both maps.
- pricing does not react to rivals: a house that undercuts the zone (spice) meets a fixed curve, not a price war.

## Spice (main's params/default.json) in the trial field

Lab runs league#8393-8406 (card #132 @ 6b3a7e0, 400 games each, default network: one-way latency 20-120 ms per
house, jitter 0-10 ms, clock skew ±10 ms). Rooms: `-g2`/`-g3` = the real lineup with spice in a trial-apex seat;
`-bench` = spice in the ph0en1x benchmark's seat (the field without the house that took the top store);
`sunday-*` = one house per family + 12 vanilla LLM bots (gemini/opus v2/v3), finals settings, on that suite. The
reference row puts the bench imitation in the same seat on the same seeds.

| room | spice score ± 95 % | rank | win % | DNQ | vs best | bench imitation in the seat | paired spice - bench (96 games) |
|---|---|---|---|---|---|---|---|
| trialfield-g2 | 2,836,966 ± 50,437 | 1.75 | 67.3 | 0 | 1.130 | 2,041,788, rank 5.6, win 14.3 % | +789k ± 118k (+38.8 % ± 5.8) |
| trialfield-g2-bench | 3,161,247 ± 60,696 | 1.64 | 72.8 | 0 | 1.180 | 2,228,629, rank 4.6, win 14.5 % | +794k ± 134k (+34.6 % ± 5.8) |
| trialfield-g3 | 2,924,466 ± 52,491 | 1.95 | 62.5 | 0 | 1.097 | 2,262,984, rank 5.3, win 26.8 % | +592k ± 142k (+25.1 % ± 6.0) |
| trialfield-g3-bench | 3,297,892 ± 69,795 | 1.97 | 63.8 | 0 | 1.155 | 2,596,155, rank 3.2, win 31.5 % | +711k ± 155k (+27.0 % ± 5.9) |
| trialfield-sunday-trial | 2,824,981 ± 45,093 | 1.45 | 83.8 | 0 | 1.235 | 1,430,928, rank 11.9, win 3.0 % | – |
| trialfield-sunday-finals40 | 2,969,961 ± 82,427 | 1.37 | 80.0 | 0 | 1.237 | 1,053,512, rank 14.0, win 1.5 % | – |
| trialfield-sunday-triallike | 2,950,542 ± 41,918 | 1.21 | 89.0 | 0 | 1.286 | 1,326,359, rank 12.8, win 2.0 % | – |

Spice wins 62-73 % of the trial-field games and 80-89 % of the Sunday mixes, never DNQ, and beats the bench
imitation in the same seat by 25-39 % (paired, same seeds; 96 local games with `--bid-log --out`). Its stores
(2 a game) cost 39-43k each, median customer rank 6-9 of 40; it sells ~1.5 credits per unit cheaper to produce
than the winners (cost per delivered unit 18.5-19.8 vs 20.1-22.0), with no stockouts and ~no overflow.

### Who beats spice, and why (the 27-37 games of 96 it does not win)

Winners of those games, G3 room / G3-bench room: bench 12 / –, Razvan 12 / 22 (six seats), teame 4 / 1, mid, sniper,
regular, teamd, ladder43 1-4 each. G2: Razvan 11 / 13, bench 8 / –. Means over the games spice loses, spice vs
the winner (trialfield-g3; the other rooms agree within a few %):

| | spice | winner |
|---|---|---|
| customers of its two stores (end of game) | 355 | 465 (+31 %) |
| best store, customer rank of 40 | 10.4 | 3.3 |
| paid for the two stores | 80,300 | 71,366 |
| units sold | 130,616 | 174,132 |
| price per unit sold | 37.8 | 38.6 |
| revenue | 4.93M | 6.69M |
| cost per delivered unit | 19.7 | 22.0 |

The biggest ways spice loses in this field:
1. **The top store goes to the benchmark's 70,400.** With the bench in the room spice ends without the top
   store in 97-99 % of games (it bid and lost a top-3 store to the bench in 31 % of G3 games, 19 % of G2); the
   bench then wins 12 of the 34 G3 games spice loses. Spice's bid on any store is capped near 42,860-43,418.
2. **Worse stores in the games it loses:** 24-31 % fewer customers than the winner's pair (355 vs 465 in G3, 374
   vs 493 in G2), best store rank ~10 vs ~3. That is the whole revenue gap (-26 %); operations are better than the
   winner's. Even without the bench (`-bench` rooms) spice misses the top store in 67-75 % of games, to the
   ladder/sniper bids of 48-55k.
3. **It pays its cap for middling stores:** median price paid 42,860-43,418 for stores of median rank 6-9, while
   Razvan pays 31-32k for rank-8/9 stores; in lost games spice paid 80-83k vs the winner's 66-71k (+12-16k).
4. **It prices ~1 credit (2.5-3.5 %) under the winner** (37.8 vs 38.6 G3, 35.9 vs 37.1 G2, 38.1 vs 39.1
   G3-bench): ~130k units x 1 credit = ~130k points a game, a third of the score gap.
5. **Razvan's six seats:** ra7van-trial is 0.28-0.55 houses above spice per game and wins 11-22 of the lost
   games, by drawing six times (each seat wins 2-4 % of games) with cheap stores (31k) and 50-tick ladders.

Network: the league already models per-house latency, jitter, skew and the poll-closed rounds (#36). A stress
cell (jitter 60 ms, skew ±60 ms, trialfield-g3-bench, 96 paired games) changes spice by +9k ± 86k (+0.3 % ± 2.6 %,
noise): spice's result here does not hinge on network timing. The sniper imitation does (see gaps).

## Scrimmage "Scouting #1" families (card #134's profiles-scout1.json)

Added from #134's measurements (not fidelity-checked: map t24 is not on main yet, so there is no scrim room):
`trial-andrei` (open ladder from round open on 2-zone stores only, answers 80 % of outbids x1.4 in 80-570 ms up
to 0.80-0.86 x cash; tick 0 at 1.05 R; 50-tick qty 9-15 ladder at list, cancel at EndTick-1, ends at T+1),
`trial-moto2` (first bid 2-3.1 s before the end, x1.05 answers, a x1.013 snipe 60-80 ms before the end, cap
0.82 x cash; 20-tick qty 6-10 at list + 3, never cancels), `trial-moto1` (one jump of 0.64 x cash 0.8-1.4 s before
the end on a 2-zone store, a ~3k leftover later; 6- and 50-tick contracts on the 2nd-cheapest drill). Diana of
that game runs Regular's code (tick-0 3 x ceil(R) = 210, trimmed to T, no 1,000,000 opening): no new preset, seat it
as `trial-regular` (whose tick-0 rule is now 3 x ceil(R), equal to 9 x avg list on both trial maps). ioan = trial-teamd
(it bid ~5 s before the end there, not 0.1-1.3 s). A 12-house smoke (spice + andrei:3 + moto2 + moto1 +
regular:3 + teamd + weak + idle, finals40, 8 games) runs: spice rank 1.5, the new bots 2.0-2.4M.

## Commands

```
cd bot
# fidelity (exact real lineups), then the comparison tables
go run ./cmd/league --lineup trial-ph-bench --room trialfield-g3-bench --games 64 --fingerprint /tmp/fp-g3.json
go run ./cmd/league --lineup trial-ph-bench --room trialfield-g2-bench --games 64 --fingerprint /tmp/fp-g2.json
python3 -I ../arena/trial/zoofit.py --sim /tmp/fp-g2.json --sim-g3 /tmp/fp-g3.json --md
# spice in the trial field (rooms: trialfield-g2[-bench], trialfield-g3[-bench], trialfield-sunday[-trial|-finals40|-triallike])
go run ./cmd/league --lineup spice@params/default.json --room trialfield-g3 --games 400
lab submit <card> --run league --grid room=trialfield-g3,trialfield-sunday --grid lineup=spice@params/x.json --grid games=400
# tuning against the trial field
go run ./cmd/tune --rooms trialfield ...
# one house traced tick by tick (any trialfield name)
TF_DEBUG=trial-ph-bench TF_FROM=0 TF_TO=20 go test ./internal/zoo/trialfield -run TestDebugGame -v
```
