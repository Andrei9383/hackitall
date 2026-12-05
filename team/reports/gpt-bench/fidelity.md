# vanilla-gpt: real-engine fidelity and "not a copy" (checks 1 and 3 of card #121)

Card #122, 2026-12-05, yolooo332/gptfid. Check 2 (timing of a rooms change) was **not** done and no room was changed.

## Verdicts

| Check | Verdict | Why |
|---|---|---|
| 1. Fidelity (real engine ≈ sim) | **PASS**, with one caveat for the room decision | vanilla-gpt plays legally on the real engine: 0 crashes, 0 strategy panics, 0 bot-log errors, 256/256 vanilla-gpt houses exit cleanly (`msg=bye`) after FINISHED, 0 `ROUND_EXPIRED`, 0 `WRONG_PHASE`, 0 contracts over the duration cap (max duration = cap: 20 at 200 ticks, 50 at 500), integer bids/prices (the driver's types). Its auction runs the same on both engines: one bid per contested round, reaching the server 422 ms (real) vs 417 ms (sim) before the deadline, 83-84 % `BID_TOO_LOW`. DNQ, stores, score and rank match within the sample's noise (table below). **Caveat:** card #121's check 1 also says "no DNQ". vanilla-gpt DNQs in **70 % of its houses on the real engine and 76 % in the sim** (72-88 % in the mixed field). That is its own strategy, reproduced by the sim, not an engine or driver bug (see "Why it DNQs"). Whoever does step 2 should know a vanilla-gpt seat is a store-less house after the auction most of the time. |
| 3. Not a copy | **PASS** | Its auction profile is unlike both LLM bots in the rooms. vanilla-opus-v3 sends ~63 bids per house from 0.7-1.9 s before the deadline. vanilla-gemini-v3 snipes once at ~100 ms. vanilla-gpt sends one bid per round at ~420 ms, so the later bidders outbid it and it cannot bid again: 0.24-0.35 stores vs 1.3 (opus) and 2.0 (gemini). It also pays less per customer (163-192 vs 226-307), cancels ~7x fewer contracts (9-10 per house vs 65-126) and sizes contracts differently (500 ticks: median 33 ticks vs 50 for opus, 37 for gemini). It looks like the others on retail price only: median posted price 0.53-0.58 x the reservation price, like gemini (0.50-0.58) and opus (0.56-0.63). |

## Method

**Real engine** (organizers' Java server, one process per bot, arena settings: 2 s auction rounds, 200 ms ticks, game
length hidden from the bots, Default map, 20 houses, `us-1` = spice). Wrapper
`team/reports/gpt-bench/fidelity/match.py` runs `arena/arena.py` with its arguments. It strips the lab grid
parameters (otherwise `fid=` would become a spice flag) and prints one `FIDROW {json}` line per house from the
live-driver JSONL logs and `results.json`. `real_agg.py` aggregates those lines from `lab logs`.

```
S="python3 team/reports/gpt-bench/fidelity/match.py --seed {seed}"
lab submit 122 --run sim --cmd "$S --ticks 200 --opponents zoo:vanilla-gpt,vanilla-opus-v3,vanilla-gemini-v3" --grid seed=1..16 --grid fid=llm200   # sim#7424-7439
lab submit 122 --run sim --cmd "$S --ticks 500 --opponents zoo:vanilla-gpt,vanilla-opus-v3,vanilla-gemini-v3" --grid seed=1..16 --grid fid=llm500   # sim#7440-7455
lab submit 122 --run sim --cmd "$S --ticks 200 --opponents zoo:vanilla-gpt,vanilla-opus-v3,vanilla-gemini-v3,covaliu,gta67-v3,rusher,ra7van-v2,rayman,barbell,whale" --grid seed=1..16 --grid fid=mix200   # sim#7456-7471
```
(sim#7420 = a one-seed test of the wrapper, left out of the tables.) All 48 runs passed, on laptop-cpu,
rtx5070-cpu, server and server-1. arena.py deals the opponent list in turn over the 19 seats: the LLM lineup is
vanilla-gpt x7, vanilla-opus-v3 x6, vanilla-gemini-v3 x6. The mix lineup is 2 each of the first nine names and 1
whale. The auction took 54 s every time.

**Simulator** (`bot/cmd/league`, same lineups, Default map, `--preset arena` = 2 s rounds, 200 ms ticks, hidden
length, 1-5 ms latency):
```
league --preset arena --ticks 200 --lineup spice:1+vanilla-gpt:7+vanilla-opus-v3:6+vanilla-gemini-v3:6 --games 400 --seed 1000 --bid-log --out simA.jsonl
league --preset arena --ticks 500 --lineup <same> --games 300 --seed 1000 --bid-log --out simB.jsonl
league --preset arena --ticks 200 --lineup spice:1+vanilla-gpt:2+vanilla-opus-v3:2+vanilla-gemini-v3:2+covaliu:2+gta67-v3:2+rusher:2+ra7van-v2:2+rayman:2+barbell:2+whale:1 --games 300 --seed 1000 --bid-log --out simC.jsonl
# prices: the same with --games 60 --trace; finals timing: --preset finals --games 100
python3 team/reports/gpt-bench/fidelity/sim_profile.py simA.jsonl
```

Bid timing: real = estimated ms before the deadline when the bid reached the server (driver `leadMs - rttMs/2`),
median over houses of each house's median. Sim = `left` of the bid log (ms before the deadline when the server
handled it). Customers of a store = sum over its zones of population / stores in the zone. Reservation = 3 x
the average listed supplier price (65.6 on Default, on both engines).

## Check 1: real engine vs sim

Score ± 95 % CI over houses (houses in one match are correlated, so the real CIs are optimistic). Real n = houses
(16 matches per lineup); sim n = houses (400/300/300 games).

| lineup | bot | engine | n | score | rank | DNQ % | stores | bids/house | TOO_LOW % | bid arrival ms (p10..p90) | paid/store | rating | non-bid refusals per house |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| LLM 200 | vanilla-gpt | real | 112 | 159,266 ± 20,282 | 12.96 | 71.4 | 0.31 | 9.8 | 83 | 422 (419..424) | 23,680 | 3.35 | 1.9 (cancel 400/409 1.7, sign INSUFFICIENT_FUNDS 0.2) |
| | | sim | 2800 | 148,974 ± 3,521 | 16.13 | 75.9 | 0.24 | 9.0 | 84 | 417 (408..427) | 17,825 | 3.92 | 0 |
| | spice | real | 16 | 628,211 ± 57,986 | 1.44 | 0 | 2.00 | 2.1 | 0 | 210 (179..210) | 43,964 | 3.41 | 5.6 (cancel 400/409 5.5) |
| | | sim | 400 | 606,681 ± 9,491 | 1.90 | 0 | 2.00 | 2.0 | 0 | 191 (172..212) | 39,882 | 3.81 | 0 |
| LLM 500 | vanilla-gpt | real | 112 | 263,556 ± 54,190 | 13.15 | 69.6 | 0.35 | 9.2 | 84 | 422 (417..424) | 25,862 | 4.02 | 2.1 |
| | | sim | 2100 | 224,326 ± 10,248 | 16.11 | 76.0 | 0.24 | 9.0 | 84 | 417 (408..427) | 17,937 | 4.94 | 0 |
| | spice | real | 16 | 1,635,288 ± 127,607 | 1.06 | 0 | 2.00 | 2.4 | 3 | 210 (178..210) | 43,735 | 4.48 | 8.4 |
| | | sim | 300 | 1,480,629 ± 29,139 | 1.34 | 0 | 2.00 | 2.0 | 0 | 192 (172..212) | 39,843 | 4.95 | 0 |
| mix 200 | vanilla-gpt | real | 32 | 125,653 ± 24,995 | 14.88 | 87.5 | 0.12 | 7.5 | 49 | 423 (422..424) | 44,948 | 3.64 | 0.8 |
| | | sim | 600 | 163,032 ± 9,045 | 15.74 | 72.7 | 0.29 | 6.4 | 47 | 417 (407..426) | 44,489 | 3.72 | 0 |
| | spice | real | 16 | 434,368 ± 53,688 | 3.94 | 0 | 1.94 | 4.8 | 19 | 178 (176..210) | 41,510 | 3.51 | 6.4 |
| | | sim | 300 | 450,925 ± 7,270 | 2.57 | 0 | 1.98 | 4.8 | 37 | 181 (170..205) | 37,818 | 3.64 | 0 |

Stores won by all 7 vanilla-gpt houses together, per match (LLM 200): real mean 2.2 (0-4, n=16); sim 1.7
(0-4, n=400). Mix: real 3 stores in 16 matches, sim 0.6 per game.

What the sample shows:
- **Legality and stability: the same on both engines.** No crash, panic, `ROUND_EXPIRED` or over-cap
  contract in 256 real vanilla-gpt houses. Its duration-cap probe never shows up as a refused strategy action: the live
  driver's probe (`DURATION_LIMIT`, once per house that won a store) gives it the cap first, and its contracts are
  then at most the cap.
- **Auction: reproduced closely.** Its bid timing is set by its own clock (lead derived from the round length),
  and the real-engine arrival time (422 ms) is within 5 ms of the sim's. Bids per house and the refusal share match.
- **Outcome: within noise for the LLM lineups**, at both game lengths. Real DNQ 70-71 % vs sim 76 %. Real score
  +7 % (200 ticks) and +17 % (500 ticks); both differences are within one real CI. The better real rank
  (13 vs 16) comes from the field, not from vanilla-gpt: on the real engine vanilla-gemini-v3 scores 299k vs 456k
  in the sim and vanilla-opus-v3 262k vs 330k (LLM 200), so the houses vanilla-gpt has to beat are weaker. A
  fidelity issue of those two bots, not of this one.
- **Mix lineup: worse on the real engine** (DNQ 87.5 % vs 72.7 %, score 126k vs 163k). That is only 32 houses in
  16 matches: 28 DNQ observed vs 23 expected from the sim. Borderline (z ≈ 1.9 before clustering), not
  established. More seeds are needed to call it.
- **A sim gap that is not vanilla-gpt's.** The real engine refuses some cancels (`HTTP_400` = "already
  CANCELLED/EXPIRED" or "not found", `HTTP_409`) and some signs (`INSUFFICIENT_FUNDS`) for every bot, spice
  included (5-8 per spice house per game). The sim refuses none of them. vanilla-gpt's real rate (1.7 refused
  cancels per house, ~6 per house that holds a store) is in line with the others. These refusals are free (no
  charge), so they do not change the score.
- Ratings are lower on the real engine for every bot (gpt 3.35 vs 3.92, spice 3.41 vs 3.81, opus 2.83 vs 3.43):
  also common to all bots.

### Why it DNQs (strategy, not a bug: data, card #13)
vanilla-gpt bids on ~9 of the 24 rounds, once per round, ~420 ms before the deadline (2 s rounds). The bid
cooldown is 500 ms, so after `BID_TOO_LOW` or being outbid it cannot bid again in that round. vanilla-gemini-v3
(~100 ms) and spice (~190 ms) bid after it and take the store. In the sim, LLM lineup, the rounds vanilla-gpt bid
on and lost went to gemini 2163, opus 754 and spice 75 times. In 10 s rounds (`--preset finals`) it bids ~350 ms
before the deadline and still DNQs 53 %. With 19 copies of itself it bids the minimum (auction spend ~1 per
house): the copies collide at the same instant, 40 % of the rounds go unsold, and 63 % of its houses DNQ. That
strategic mistake is the data #13 wants; it was not fixed.

## Check 3: behaviour profile, vanilla-gpt vs the LLM bots in the rooms

Sim = LLM 200 lineup (simA; prices from the 60-game trace run); real = the same lineup on the real engine. Contract
columns come from the real-engine logs only: the sim output records no contract sizes.

| | vanilla-gpt | vanilla-opus-v3 | vanilla-gemini-v3 |
|---|---|---|---|
| bids per house per game (sim / real) | 9.0 / 9.8 | 76 / 63 | 7.4 / 8.3 |
| bid arrival, ms before deadline, p10/p50/p90 (sim) | 408 / 417 / 427 | 362 / 1355 / 1933 | 88 / 98 / 173 |
| BID_TOO_LOW share (sim / real) | 84 % / 83 % | 67 % / 65 % | 51 % / 61 % |
| DNQ % (sim / real) | 76 / 71 | 0 / 0 | 0 / 0 |
| stores per house (sim / real) | 0.24 / 0.31 | 1.38 / 1.29 | 2.00 / 2.00 |
| paid per store (sim / real) | 17.8k / 23.7k | 27.2k / 29.6k | 24.2k / 27.2k |
| paid per customer (sim / real) | 163 / 192 | 271 / 307 | 226 / 261 |
| 2-zone stores (sim / real) | 25 % / 51 % | 11 % / 4 % | 21 % / 13 % |
| customers per store (sim / real) | 115 / 128 | 104 / 100 | 111 / 106 |
| posted price / reservation, median (sim / real 200 / real 500) | 0.58 / 0.58 / 0.53 | 0.63 / 0.61 / 0.56 | 0.59 / 0.58 / 0.50 |
| price-ticks at or above the reservation (sim / real) | 0.6 % / 1.8 % | 1.1 % / 2.6 % | 1.9 % / 13.3 % |
| contracts signed per store-holding house (real 200 / 500) | 53 / 68 | 70 / 114 | 105 / 165 |
| contract duration median / mean (real 200; cap 20) | 20 / 17.7 | 20 / 18.4 | 20 / 13.8 |
| contract duration median / mean (real 500; cap 50) | 33 / 36.6 | 50 / 41.6 | 37 / 28.3 |
| quantity per tick, mean (real 200) | 24.4 | 16.6 | 26.1 |
| offer / listed supplier price (real 200) | 1.116 | 1.147 | 1.080 |
| cancels per store-holding house (real 200 / 500) | 9 / 10 | 67 / 111 | 65 / 126 |
| final rating (sim / real) | 3.92 / 3.35 | 3.43 / 2.83 | 3.90 / 3.65 |
| stockout store-ticks, overflow (sim) | 0 %, 0 % | 0 %, 0.1 % | 0 %, 0 % |
| score (sim / real) | 149k / 159k | 330k / 262k | 456k / 299k |
| rank (sim / real) | 16.1 / 13.0 | 10.5 / 9.3 | 5.4 / 8.6 |

In the mixed field (simC) the auction profile holds: 6.4 bids per house, 417 ms, DNQ 73 %. In that field
vanilla-gpt stays the only house bidding ~420 ms before the deadline. Of the others, covaliu bids at ~30 ms,
barbell at ~140 ms, spice at ~180 ms and ra7van-v2 at ~250 ms; gta67-v3, rusher and whale bid around 1-1.9 s.

Verdict: vanilla-gpt is a different seat. Its auction timing (a single fixed-lead bid per round) and its low
number of cancels are its own. In the auction it plays as a cheap, mostly losing bidder. Its pricing is close to
the other LLM bots and to spice (~0.55-0.6 x reservation): it adds no new pricing pattern to the rooms.

## Limits
- 16 real matches per lineup, on one map (Default) and at arena speed only (2 s rounds, 200 ms ticks). The 10 s
  rounds and 2 s ticks of Sunday were checked in the sim only (`--preset finals`: DNQ 53 %, bid lead ~350 ms).
- Real-engine auctions are ms races (insights #36, #81): single matches swing a lot (per-match vanilla-gpt
  stores: 0-4). Only the means over 16 matches are worth quoting.
- The sim records no contract actions per house, so contract sizes and durations come from the real engine only.

Files: `team/reports/gpt-bench/fidelity/match.py` (real-engine match + per-house reader),
`real_agg.py` (aggregation of `lab logs`), `sim_profile.py` (league JSONL profile).
