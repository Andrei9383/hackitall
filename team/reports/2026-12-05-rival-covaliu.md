# Rival team "covaliu": what their bot does, a zoo port, and how spice fares against it (card #75)

Source: github.com/CovaliuMihai-Sarmis/hackitall, `spicebot/`. Analysed at **d9ff9a4** (2026-12-05 09:18Z), then
re-checked at their HEAD **8a00ea1** (10:22Z, fetched 12:24 local): the port's default `covaliu` is what their live
bot runs at 8a00ea1, `covaliu-d9ff` the d9ff9a4 behaviour (section 1.1). Read only, never built or run. Line numbers
below are theirs (`spicebot/...`, at d9ff9a4 unless marked) unless the path starts with `bot/`. Their results are from
**their own simulator**; ours are from our league (`bot/cmd/league`) and, for timing, the real engine (arena).

## TL;DR

- **Covaliu costs spice 5-10 % at T >= 200 in a room with 4 covaliu houses** (finals40, 64 paired games per cell,
  every interval below zero: HEAD -6.6 % [-10.9, -2.3] at T=200, -6.0 % [-11.2, -0.7] at T=500; -1.3 % [-4.6, +2.0]
  at T=50), never a DNQ. The mechanism is store quality: its top-store bid (66k + j) lands ~50 ms before the
  deadline, after spice's sealed T-175 ms bid, so spice ends with 551 instead of 587 customers. It holds for
  Alpha +-15 % and timing +-100 ms. Their queued `NoTokenBid` variant doubles it (-13.5 % / -11.3 % at T=200/500,
  -7.7 % at T=50). With fewer stores per house (suite likely) covaliu costs nothing (+8.7 % [+0.9, +16.4] at T=50,
  +4 % ns at 200/500), but `NoTokenBid` costs 8.5-11 % there and leaves spice with one store in some games.
  Rooms hold 4 covaliu houses; Sunday has one, so expect roughly a quarter of these effects from covaliu itself.
- **As a competitor it is beatable**: in the strong mixed league spice ranks 2.6 / 1.7 / 1.75 and covaliu 13.0 /
  7.9 / 5.4 at T=50/200/500 (spice 1.72x / 1.52x / 1.41x its score). It is weak in short games and the best bot
  after spice at T=500. In the real engine it runs cleanly (no late bids) but with 20 houses on 24 stores it
  falls back on its 72.8k failsafe and runs out of cash (rank 18 in our seat).

- **What they run on Sunday** (ZIUA_CONCURSULUI.md:44): `spicebot --loop` = `strat.DefaultConfig()` +
  `DefaultAuctionOpts()` + the live runner's timing. Their between-round preset switch is wired but inert:
  `playbook/enabled.json` is `[]`, so every non-balanced pick falls back to `balanced` = DefaultConfig
  (intel/intel.go:506-510). Presets cannot touch the auction refinements (`AuctionOpts` are hardcoded,
  strat/auction.go:159-161).
- **Auction = one sealed snipe per round**, landing ~25-50 ms before the deadline, amount from a value share of
  `balance - 12,000`. On a plentiful map (40 stores / 20 houses) that is 3,300 on the bottom 84 % of the stores
  left, **66,000 + (1..37)** on the top 16 %, about 16.5k / 824 after the first win, and **72,750 + (1..37)** when
  store-less with <= 11 rounds left. Never more than the richest rival with a free slot + 1.
- **Pricing**: exhaustive integer price search with a strong rating term (horizon 55 x weight 3.08); hold price
  ceil(3 x avg wholesale) + 1 while the shelf is empty. **Supply**: cheapest drill with room at list price (+1 on
  contested drills and at ticks 0-2 since aa1e104), contracts to T+1, stuck queue cancelled after 3 ticks.
- **Moving target**: 10 commits between d9ff9a4 and 8a00ea1; the supply premium and a gated Neighbor are now ON,
  and an A/B on dropping the token bids is running (section 1.1).
- The repo looks like their real working bot, not a bait (section "Bait assessment").

## 1. What their live binary runs

`cmd/bot/main.go` builds `strat.DefaultConfig()` <- intel overrides <- `config.local.json` "strategy" <- `--cfg`
(main.go:66-84), then `live.NewRunner(...)` with `SafetyMs` = `--safety-ms` (default 50, main.go:41) and
`PlayingTicks` = `--ticks` (default 0 = probe). Their Sunday command passes neither (ZIUA_CONCURSULUI.md:44).
The brain (`strat.Brain`) is shared with their simulator; the live runner (`live/runner.go`, `live/auction.go`)
adds the timing, the rival balances (GET /leaderboard) and the sure-win shortcut.

DefaultConfig (strat/brain.go:93-100): RatingHorizon 55, RatingWeight 3.08, PriorAvgFrac 0.39, EMA 0.36, FlowMult
1.03, BufferTicks 0.39, MinContractQty 6, MinQtyFrac 0.12, CashReserve 500, StuckTicks 3, MinDur 5, SupplierSafety
0.05, EndAtTPlus1 true, AuctionReserve 12,000, ShareBase 1.15, ShareLo 0.21, ShareHi 1.0, Alpha 0.75, SkipQuantile
0.84, FailsafeFrac 0.26, ScarceRatio 1.03, ScarceSkip 0, ScarceShareBase 0.375, ScarceShareHi 0.49, FailsafeMargin 2,
FailsafeKeep 3,000; since aa1e104 also PremiumK 1, ContestUtil 0.7, ContestTicks 3. Everything else (CashShadow,
CapBound, ContestShortDur, Chunks, SplitOrders, CancelDoomed, RenewK, PredTicks, FixedPrice) is OFF.
DefaultAuctionOpts (strat/auction.go:43): ExactCap, ExactFailsafe, GuarFrac 1, Jitter 37 ON (since 12c906d also
Neighbor with NeighborMin 2, inert in round 1); JitterSkip, SoldOnly and the knobs of section 1.1 OFF.

### 1.1 What changed between d9ff9a4 and 8a00ea1 (10 commits in an hour)

- **aa1e104** `DefaultConfig` gains `PremiumK 1, ContestUtil 0.7, ContestTicks 3`: +1 over the list price on a drill
  whose queue is likely full (used + pending + qty >= 70 % of capacity, or stuck there recently) and at ticks 0-2
  (their A/B: default/hard 3.52 -> 1.98, wasted units 172 -> 19). Ported (the knobs were already in the port).
- **12c906d** `DefaultAuctionOpts` gains `Neighbor: true, NeighborMin: 2`: store values reweighted by how weak the
  zone-mates are, only once teams marked weak own >= 2 stores. Weak teams come only from between-round intel, so
  it is **inert in round 1**; NOTE_ECHIPA.md (7ab8181) asks their teammate to detect weak teams live (a team that
  leads with a bid > 2 s before the deadline and never snipes), not implemented at 8a00ea1. Ported with the gate;
  our view never fills weak teams, so in our league it is inert, as in their round 1.
- **OFF knobs added** (A/B queued, could flip before Sunday): `NoTokenBid` (their round-3 finding: against
  selective bots the 3.3k token wins and fills both slots with poor stores), `Monopoly`, `AdaptivePatience`,
  `BidAtOpen` ("in mix elite2 the round-open bidders beat the snipers"), `MaxWant`, `LateOnly`, `MultiZone`. Our
  `covaliu@bot/params/zoo/covaliu-notoken.json` (TokenFrac 0) reproduces `NoTokenBid`.
- No change to `internal/live`, the playbook (`enabled.json` still `[]`) or the Sunday runbook.
- RESEARCH.md round 3: their bot loses 8-bot local matches "on the stores it wins, not the pricing"; they now
  choose tactics "by the worst case across several fields" (strong, elite, hard, final).

## 2. The card's summary, checked against that code

| Claim (card #75 / research note section A) | Verdict | Evidence |
|---|---|---|
| Budget = balance - 12k | **held** | `spend = Balance - AuctionReserve` (auction.go:174), AuctionReserve 12,000 (brain.go:97) |
| Plentiful map: token ~3.3k on the bottom 84 % | **held, with conditions** | skip when the store's value rank among the stores *still to be auctioned* is below 0.84 **and** rounds left > 6 x free slots (auction.go:298-301): token = Alpha x 0.05 x spend = 0.75 x 0.05 x 88k = 3,300 with full cash, 824 after a 66k win; no jitter on tokens; no token at all if the high bid already exceeds 0.05 x spend (auction.go:306-308). In the last 12 rounds nothing is skipped. |
| Snipe 0.75 x 88k ~ 66.0k + 1..37 on the top 16 % | **held** | share = clamp(1.15 q, 0.21, 1.0) with q = value / mean value of the stores left (auction.go:291-297): any non-skipped store with q >= 0.87 bids 0.75 x 88,000 = 66,000, + jitter 1 + FNV32a(team name) mod 37 (auction.go:149-156, 310-312). The jitter depends on their team name, unknown to us: 66,001..66,037. |
| After the first win ~16k | **held** | need = 1: share = clamp(2.3 q, 0.42, 1) (auction.go:294-296); after paying ~66k, spend = 34k - 12k = 22k -> 0.75 x 22k = 16.5k + jitter on good stores, 824 tokens on the rest |
| Scarce map: 25-32k | **partly**: range is 13.9k-32.3k | scarce when (rivals' free slots) / (rounds left) > 1.03, re-evaluated every round (auction.go:246-256); share = clamp(0.375 q, 0.21, 0.49) -> 0.75 x 88k x share = 13,860 .. 32,340 (+ jitter), 24,750 at an average store. A finals40 room starts plentiful (38/40 = 0.95) and turns scarce as stores go unsold or to covaliu. The Default 24-store map with 20 houses is scarce from round 1. |
| Cap = richest rival with a free slot + 1 | **held** | ExactCap: amount <= G = max(balance of every participant below the store limit, high bid) + 1 (auction.go:117-147, 316-318). With 100k each at the start, G = 100,001: the cap only bites late, or on rich-house-poor maps. |
| Failsafe bids at round open | **wrong (two things merged)** | The **failsafe** (no store and rounds left <= max(3, ceil(0.26 x stores)) or <= store-less rivals + 2) bids 0.75 x (balance - 3,000) = 72,750 + jitter **at the deadline**, or exactly G when G <= balance (auction.go:267-272, 286-287). Separately, **any** bid that is a sure win (>= G and affordable) is sent at round open (live/auction.go:116-123, 340-415). Sure wins need every rival with a free slot to be poorer than covaliu, so they only happen late. |
| Snipe at deadline - (RTT + safety + 40..120 ms) | **partly** | lead = RTT (EWMA 4/5, 60 ms before any sample, api/client.go:41-58) + safety (50, adapts) **+40 only while the clock offset is coarse** (first round) **+120 only when critical** (no store, <= 4 stores left) (live/auction.go:131-138). But their clock offset is measured from SSE arrival times, so it includes the one-way delay (live/auction.go:39-61): the bid **lands about `safety` before the deadline** (25-50 ms), not RTT + safety. Safety: -8 ms per refused equal-bid probe (they probe every round they skip) down to 25, +60 per late bid up to 600 (live/auction.go:185-219). |
| Pricing: exact search, horizon 55 x 3.08 | **held** | every integer price from the cheapest drill to ceil(R)+1, objective = revenue + kept units x replacement cost + rating change x min(55, ticks left) x 3.08 x dProfit/dRating (brain.go:337-445); rival average inverted from their own rating change, prior 0.39 R, EMA 0.36 (brain.go:238-325) |
| Presets aggressive/conservative switched between rounds | **wrong in practice** | the switch is coded (intel.go:519-541) but `playbook/enabled.json` = `[]` forces `balanced` (intel.go:506-510; ZIUA_CONCURSULUI.md:47); their own validation found no preset better than balanced (playbook/validation.txt:109-111) |
| Their results: cash cliff 3k -> 0.18M, 5k -> 2.11M | **held (their sim, contrived)** | RESEARCH.md:290-299: one top store bought with `Alpha 1, ShareBase 1.6`, R cash left, mix "weak"; cause = rating term (RatingWeight 0.3 removes it, :308). Fix `CashShadow` exists but is OFF and its A/B never ran |
| Price oracle worth ~nothing | **held (their sim)** | rank 5.30 -> 5.23 with true rival prices (IDEI.md:7); their sim rivals are frozen copies of their own brain |
| Predatory dumping loses | **held (their sim)** | IDEI.md:16 (rank 3.83 -> 3.94; 11.68 for 50 ticks at 0.33 R); PredTicks stays 0 |
| Cornering a drill loses | **unverified estimate** | IDEI.md:28-33 is a back-of-envelope calculation, not a simulation |
| Round-3 z rule | **notes only** | RESEARCH.md:470-474; nothing in code reads standings (intel.go:519-541) |

## 3. Their auction, step by step (strat/auction.go:165-320, live/auction.go)

Per round, at the first sight of an open round, they read every team's balance (GET /leaderboard) and compute
`G = max(balance of rivals that can still win a store, high bid) + 1`, the price nobody can beat. If their bid for
this round is already >= G and affordable, they send it at once (sure win). Otherwise one snipe at the fire time:

1. `spend = balance - 12,000`; `need` = free slots; store value = sum over its zones of population / stores in the
   zone, capped by shelf / 1.125 (auction.go:69-112); q = value / mean value of the stores still to be auctioned;
   quant = share of those stores worth strictly less.
2. Profile: scarce if rivals' free slots / rounds left > 1.03 -> (skip 0, base 0.375, hi 0.49), else (0.84, 1.15, 1.0).
3. Failsafe (no store, late): W = balance - 3,000 (or bid G if sure).
4. Guaranteed mode (G x need <= spend): bid G on the `need` best stores left, 0 on the others.
5. Else W = spend x share (need 2: clamp(base x q, 0.21, hi); need 1: clamp(2 base q, 0.42, 1)); token W = 0.05 x
   spend on skipped stores while rounds left > 6 x need; last 2 rounds with one slot free: W = spend.
6. amount = max(high + 1, 0.75 x W); nothing if that exceeds W; + jitter (not on tokens); capped at G.
7. If the amount is 0 and someone else leads, an equal bid (refused BID_TOO_LOW) probes the deadline.

Numbers with 100,000 cash, 20 houses, no store yet (verified in `bot/internal/zoo/covaliu/covaliu_test.go`):

| Situation | Bid |
|---|---|
| plentiful, top 16 % of the stores left (q >= 0.87) | 66,000 + j |
| plentiful, bottom 84 %, > 12 rounds left | 3,300 |
| after a 66k win: good store / other | 16,489 + j / 824 |
| scarce, average store / best store | 24,750 + j / 32,340 + j |
| store-less, <= 11 rounds left of 40 | 72,750 + j (or exactly G when every free rival is poorer) |
| aggressive preset, top store (Alpha 0.9, skip 0.7) | 79,200 + j |
| conservative preset, top store (Alpha 0.6, skip 0.9) | 52,800 + j |

j = 1 + FNV-32a(team name) mod 37.

## 4. Pricing and supply (strat/brain.go)

- **Price** (brain.go:337-445, 448-545): every tick, per store, the price maximizing this tick's revenue + kept stock
  at replacement cost + (rating change) x min(55, ticks left) x 3.08 x d(profit)/d(rating), with their exact copy of
  the engine's demand, allocation and rating formulas. Empty shelf: ceil(R)+1 (no willing demand, no stockout
  penalty). Rivals' zone average: inverted from their own rating change each tick (prior 0.39 R, EMA 0.36). Their
  own research found this rating term is what makes a cash-poor house collapse (the "cash cliff").
- **Supply** (brain.go:546-584, 625-659, 787-801): target flow = willing demand at the unconstrained best price x
  1.03, plus half the gap to 0.39 ticks of buffer, minus what arrives at t+2; one order at the **cheapest drill**
  with free >= qty x 1.05 at **list price**, +1 since aa1e104 when the drill is contested or t < 3; duration min(cap, T - t + 1) (ends at T+1); QUEUED for 3 ticks ->
  cancel and avoid that drill for 25 ticks; when cash is short, shorten durations to >= 5, then scale quantities;
  500 cash kept. At tick 0 on our test map it orders 298 units x 5 ticks at the cheapest drill in one go (at 19 =
  list 18 + 1 since aa1e104).
- **Game length**: probes the duration cap at the first PLAYING decision (T = round(cap / 0.1)); a tick t >= T still
  PLAYING raises T to t+1 (never-freeze guard, runner.go:650-686, 722-725).

## 5. Their own measurements (their simulator)

Their simulator (sim/run.go:176-257) models the auction as one sealed first-price bid per agent per round, ties to
whoever was drawn first: no timing, no English bidding. Opponents are frozen copies and variants of their own
brain, fixed-price bots and reference-bot variants (cmd/sim/main.go:26-140). A/B protocol: 240 games, seed 4242,
maps final + default x mixes final + hard, mean rank of their bot; they treat ~0.3 rank as noise (scripts/ab.sh).

| A/B (tuning/ab) | final/final | final/hard | default/final | default/hard | adopted |
|---|---|---|---|---|---|
| t1fix (hold price with empty shelf) | 3.25 -> 3.23 | 7.91 -> 8.00 | 5.20 -> 5.25 | 9.04 -> 9.05 | yes |
| auction (ExactCap, ExactFailsafe, GuarFrac 1, Jitter 37) | 3.25 -> 2.93 | 7.96 -> **4.22** | 5.25 -> 5.31 | 9.05 -> **3.52** | yes (00eba50) |
| premium (PremiumK 1, ContestUtil 0.7, ContestTicks 3) | 2.90 -> 2.83 | 4.27 -> **2.96** | 5.31 -> **4.43** | 3.52 -> **1.98** (8a00ea1) | not at d9ff9a4; **yes at aa1e104** |
| neighbor (ungated) | 3.30 -> 3.33 | 8.00 -> 7.60 | 5.25 -> 5.24 | - | no; gated NeighborMin 2 adopted at 12c906d (default/weak 5.66 -> 4.41) |

DefaultConfig = their tuner's best after 65 generations (brain.go:88-91). Presets (validation.txt, 240 games, old
brain): balanced 3.44 / 5.20 (final / default map), aggressive 5.24 / 5.94, conservative 4.63 / 5.08. Local
engine matches (PREDARE.md): default variant averaged 2.33rd of 8.

## 6. Their Sunday plan (ZIUA_CONCURSULUI.md, translated, what matters)

- Launch `./bin/spicebot.exe --loop` before LOBBY (:44); it finds map, ticks and auction length by itself; between
  rounds it writes an opponent report and **stays on `balanced`** unless they enable a preset (:47).
- Code frozen at a "safe build" hash; between rounds only knobs, never during an auction (:15-16, :91-92).
- System clock synced ("the snipe depends on the clock", :19-20); phone hotspot as backup network.
- Expect the bot to bid in the last ~300 ms and win 1-2 stores; 0 stores with < 5 rounds left -> restart, then bid
  ~30-40 % of the balance **by hand** in the player console (:54, :64-66).
- Between rounds (5 min, :87-90): doing well -> change nothing; lost wanted stores -> raise Alpha/ShareBase only if a
  sim A/B supports it; far behind after round 2 -> accept more variance.
- They expect ~40 rounds x 10 s and ~500 ticks x 2 s (:105-106).

## 7. The zoo port (bot/internal/zoo/covaliu)

Ported from d9ff9a4 (commit 247ce2c), brought to their HEAD 8a00ea1 (commit e27892d). Registered as `covaliu`
(their live default at 8a00ea1), `covaliu-d9ff` (their live default at d9ff9a4: no premium, no Neighbor),
`covaliu-agg`, `covaliu-cons` (their playbook presets, verbatim, on top of the 8a00ea1 default; the finals40 runs
#5171-5173 used them on top of d9ff9a4).
Params JSON uses their Config / AuctionOpts field names (their playbook files load as they are) plus the timing
knobs and two perturbation knobs that are not theirs: `TokenFrac` (their literal 0.05) and `LeadShiftMs` (added to
the snipe lead). Perturbed copies for robustness: `bot/params/zoo/covaliu-p1.json` (Alpha 0.6375 = -15 %, fires
100 ms earlier, tokens x2), `covaliu-p2.json` (Alpha 0.8625 = +15 %, fires 100 ms later, tokens x2; their safety
adaptation pulls it back after a late bid), `covaliu-notoken.json` (TokenFrac 0 = their OFF `NoTokenBid`).

Ported verbatim: econ formulas, BidAmountOpts, GuaranteedBid, SureWin, jitter, storeValue, estimate, bestPrice,
OnTick, submitAll, supplier picking (strat/*, game/econ.go). Approximations, each because core.Obs/the driver
differs:

1. **Snipe clock**: core gives the server clock (Obs.NowMs) but no RTT. Their fire time in server time is
   deadline + (one-way delay in their offset) - (RTT + safety + extras); with the one-way delay ~ RTT/2 we fire at
   `EndsAtMs - (RTT/2 + safety + extras)`, so the bid lands ~`safety` before the deadline as theirs does. RTT = EWMA
   (4/5) of our own actions' round trips (NowMs at send -> NowMs at the Result), 60 ms before any sample, as their
   client. Their RTT also averages GETs; ours only our actions, so the first round uses the 60 ms default.
2. **Coarse clock** (no round closed yet): they fire (poll - p) + 40 ms earlier for an unknown poll phase p; we use
   the expectation 250/2 + 40.
3. **Rival balances**: GET /leaderboard at round open -> Obs.Teams[].Balance (our live driver refreshes it at every
   round close; the sim gives current values). **Participants**: their TeamDisplayNames -> Obs.Teams names.
4. **Synchronous Act vs async results**: actions are assumed accepted when emitted; a refused SetPrice un-records
   the price (theirs records only accepted ones), a refused cancel keeps its optimistic refund for that tick only.
5. **Game length**: their own cap probe -> the driver's `Set.MaxContractDur` (T = round(cap / 0.1)), else
   `Set.PlayingTicks`, else 500; never-freeze guard kept.
6. **Tick-0 opening race** (40 ms state poll, parallel sends) and bid cooldown sleeps are driver-level: the sim
   models one detection delay and bid pacing for every house.
7. Their between-round intel/telemetry is not ported (inert: enabled.json = []).

Tests (`go test ./bot/internal/zoo/covaliu/`): every number in the table of section 3, the snipe timing (coarse,
precise, critical), the sure-win bid at round open, the probe and the safety adaptation, the tick-0 hold price
(64) and contract (298 units x 5 ticks at the 18-credit drill), all derived by hand from their code with line
references in the test; plus a simulated game with spice, 6 covaliu houses and other zoo bots (every covaliu
house wins stores, bids are accepted, none late, it sells).

## 8. Measurements

### 8.1 Real engine (arena.py, Java server, Default map 24 stores, 100 ticks x 500 ms, 10 s rounds)

Opponents cycle covaliu, vanilla-gemini-v2, covaliu-agg, vanilla-opus-v2, covaliu-cons, sniper. Covaliu houses run the
port through our live driver (`bot --strategy covaliu`). One game per run: a sanity check, not a measurement.

| Run | Houses | Us | Our rank, score | covaliu (balanced) houses: score, stores | agg | cons |
|---|---|---|---|---|---|---|
| sim#5189 | 20 | spice | 2, 225,509 | 104.9k/1, 104.8k/1, 96.3k/1, 59.1k/1 (mean 91.3k) | 164k | 107k |
| sim#5190 | 20 | spice | 3, 229,799 | 113.6k/1, 109.2k/1, 90.1k/1, 65.9k/1 (mean 94.7k) | 125k | 105k |
| sim#5191 | 12 | spice | **1**, 273,579 | 179.3k/2, 164.7k/2 (mean 172k) | 201k | 179k |
| sim#5192 | 12 | spice | 2, 259,353 | 184.5k/2, 168.7k/2 (mean 177k) | 178k | 143k |
| sim#5232 | 20 | **covaliu** | 18, 86,489 | the two others: 74.8k/1, 72.6k/1 | 142k | - |
| sim#5233 | 12 | **covaliu** | 6, 257,974 (2 stores) | the two others: 267.2k/2, 209.0k/2 | 223k, 183k | - |

What the real engine shows:
- The port runs end to end on the real server: no crash, every covaliu house won a store, it prices and restocks
  (revenue 190-640k per house). Its bids land 0-250 ms before the deadline; **no ROUND_EXPIRED in any run**.
- With 20 houses on 24 stores (scarce) the balanced bot wins one store and ends near or below its starting cash.
  With covaliu in our seat (sim#5232, botlog): 24 bids, **23 refused BID_TOO_LOW** (22 of them in the last 250 ms:
  its amount was computed from a high bid that others raised in the last moments, plus its deliberate equal-bid
  probes), 1 accepted: the failsafe, 72,762 = 0.75 x 97,000 + jitter 12. It started PLAYING with 27k, was down to
  1.5k at tick 10 (the cash cliff their own research warns about) and finished 86k, rank 18.
- With 12 houses (plentiful) every covaliu house wins two stores and lands mid-table (143-267k); spice is 1st/2nd
  (and 1st again, 359.5k, as a zoo house in sim#5233). With covaliu in our seat there (sim#5233): 18 bids, 2
  accepted, **both 3,300 token bids**, 10 BID_TOO_LOW, 6 STORE_LIMIT_REACHED (probes after its slots were full):
  exactly their own round-3 finding, the token wins when nobody else wants the store.
- Covaliu sells as much as spice or more but keeps far less of it. sim#5192, from the standings (cash = 100k -
  auction - supply + revenue): covaliu-7 spent 528k on auction + supply for 606k of sales (keeps 13 %), spice spent
  391k for 543k (28 %); spice's own log puts its signed supply at 374k (20.6/unit). Covaliu's ~66k auction bill
  explains part of the gap, its supply the rest (list-price orders at the cheapest drill with room, contracts that run
  to T+1).

### 8.2 Gauntlet, finals40, the d9ff9a4 behaviour (lab #5171-#5173, commit ec179e5)

`python3 arena/gauntlet.py --us spice --suite finals40 --rooms covaliu,covaliu-agg,covaliu-cons --games 64 --seed
75000` (+ `team/reports/2026-12-05-rival-covaliu-rooms.py` for the columns the gauntlet does not print). Each room =
the control lineup with 4 houses replaced by the adversary (here `covaliu` was d9ff9a4's default; agg/cons on top of
it); same 64 games, paired. "total" = sum(room) / sum(control) - 1 for spice, with a 95 % t-interval from the
per-game differences. Control: 275,681 / 1,232,104 / 3,287,007 at T=50/200/500, rank 1.41 / 1.22 / 1.20, 2 stores,
paid 82,183, 587 customers.

| T | room | spice total change [95 % CI] | DNQ | games < -25 % | spice rank | spice paid / customers | adversary: score, rank, paid (per house) |
|---|---|---|---|---|---|---|---|
| 50 | covaliu (d9ff) | -0.5 % [-3.7, +2.7] | 0 | 1 | 1.80 | 76,144 / 551 | 145k, 9.96, 49,405 |
| 50 | covaliu-agg | +2.3 % [-0.6, +5.3] | 0 | 0 | 1.70 | 79,010 / 580 | 127k, 11.13, 75,763 |
| 50 | covaliu-cons | **-3.8 % [-7.2, -0.5]** | 0 | 2 | 2.16 | 78,339 / 538 | 151k, 9.64, 33,217 |
| 200 | covaliu (d9ff) | **-7.1 % [-11.3, -2.9]** | 0 | 8 | 1.55 | 76,144 / 551 | 665k, 8.68, 49,405 |
| 200 | covaliu-agg | **-4.7 % [-8.5, -1.0]** | 0 | 6 | 1.56 | 79,010 / 580 | 639k, 8.95, 75,763 |
| 200 | covaliu-cons | **-10.0 % [-13.9, -6.1]** | 0 | 9 | 1.80 | 78,339 / 538 | 650k, 9.21, 33,217 |
| 500 | covaliu (d9ff) | **-7.0 % [-11.6, -2.3]** | 0 | 10 | 1.77 | 76,144 / 551 | 1.97M, 6.74, 49,405 |
| 500 | covaliu-agg | **-5.1 % [-9.6, -0.5]** | 0 | 9 | 1.67 | 79,010 / 580 | 1.95M, 6.62, 75,763 |
| 500 | covaliu-cons | **-9.2 % [-14.0, -4.5]** | 0 | 10 | 1.81 | 78,339 / 538 | 1.89M, 7.50, 33,217 |

Every covaliu house won 2 stores (adversary DNQ 0 %), ~3 accepted bids, ~31 equal-bid probes, 0 late bids, 0
sure wins per game. Spice never DNQs and keeps 2 stores; what it loses is **store quality**: 551 customers instead
of 587 (538 against cons) while paying 6k less. Worst games and their cause:
- g9 (finals40-10), covaliu and cons rooms, T=50/200/500 (-28..-30 % / -42..-43 % / -49 %): spice ends with stores worth 350 customers
  instead of 640, paying 37.7k instead of 84k: the top stores it took in control went to a covaliu snipe landing
  after its own bid, and the slots were filled with leftovers.
- g6 (finals40-07), cons, T=500 (-58 %): same stores, but one store's profit falls from 1.58M to 0.53M (shield
  ticks 7 -> 2): a covaliu house in the same zone holds its price with the rating term and splits the zone.
- g60 (finals40-13), covaliu, T=200 (-40 %): 349 customers instead of 619 (same mechanism as g9).

Likely reason cons hurts more than the default (not isolated by a run): it bids 52,800 + j on its top 10 % (spend 88k x 0.6) and 2,640 tokens, so it
keeps more cash for operations (paid 33k per house) yet still beats spice's sealed bid on the stores spice values
most; the default and agg pay 49k / 76k per house for the same effect.

### 8.3 Gauntlet, finals40, their HEAD 8a00ea1 and perturbed copies (lab #5405-#5407, commit e27892d)

Same games and control as 8.2. `covaliu` = 8a00ea1 (the auction is identical to d9ff9a4 while Neighbor is inert:
same adversary spend, 49,405 per house; only the supply premium differs). p1 = Alpha -15 %, fires 100 ms early,
tokens x2; p2 = Alpha +15 %, fires 100 ms late, tokens x2; notoken = TokenFrac 0 (their OFF `NoTokenBid`).

| T | room | spice total change [95 % CI] | DNQ | games < -25 % | spice rank | spice paid / customers | adversary: score, rank, paid, late bids (per house) |
|---|---|---|---|---|---|---|---|
| 50 | covaliu (HEAD) | -1.3 % [-4.6, +2.0] | 0 | 3 | 1.81 | 76,144 / 551 | 145k, 9.69, 49,405, 0 |
| 50 | p1 | -3.1 % [-7.4, +1.1] | 0 | 3 | 2.03 | 76,379 / 533 | 150k, 9.41, 46,388, 0 |
| 50 | p2 | -1.3 % [-4.7, +2.1] | 0 | 0 | 1.97 | 75,898 / 549 | 139k, 10.14, 56,459, 4.9 |
| 50 | notoken | **-7.7 % [-12.1, -3.4]** | 0 | 7 | 2.56 | 74,041 / 483 | 134k, 10.18, 77,302, 0 |
| 200 | covaliu (HEAD) | **-6.6 % [-10.9, -2.3]** | 0 | 9 | 1.58 | 76,144 / 551 | 630k, 9.00, 49,405, 0 |
| 200 | p1 | **-9.7 % [-14.5, -4.8]** | 0 | 8 | 1.66 | 76,379 / 533 | 642k, 8.86, 46,388, 0 |
| 200 | p2 | **-6.3 % [-10.2, -2.4]** | 0 | 7 | 1.58 | 75,898 / 549 | 612k, 9.40, 56,459, 4.9 |
| 200 | notoken | **-13.5 % [-18.6, -8.5]** | 0 | 19 | 2.30 | 74,041 / 483 | 659k, 8.47, 77,302, 0 |
| 500 | covaliu (HEAD) | **-6.0 % [-11.2, -0.7]** | 0 | 12 | 1.73 | 76,144 / 551 | 1.86M, 7.32, 49,405, 0 |
| 500 | p1 | **-8.1 % [-14.3, -2.0]** | 0 | 13 | 1.75 | 76,379 / 533 | 1.91M, 6.95, 46,388, 0 |
| 500 | p2 | **-6.5 % [-11.1, -1.9]** | 0 | 10 | 1.59 | 75,898 / 549 | 1.82M, 7.47, 56,459, 4.9 |
| 500 | notoken | **-11.3 % [-17.3, -5.3]** | 0 | 19 | 2.56 | 74,041 / 483 | 2.04M, 6.45, 77,302, 0 |
HEAD vs d9ff9a4 (same games): -1.3 / -6.6 / -6.0 % against -0.5 / -7.1 / -7.0 %, inside each other's intervals:
the supply premium does not change what covaliu costs us. Perturbing Alpha by -15 %/+15 % with the timing moved by
100 ms keeps the same sign and size (p1 -3.1 / -9.7 / -8.1 %, p2 -1.3 / -6.3 / -6.5 %): the loss is not tied to
the exact 66,0xx. Worst games: g9 (finals40-10) again, -49 % at T=500 (350 vs 640 customers, 37.7k vs 84k paid);
p1 g6 (finals40-07) -47 % at T=500 (449 vs 659 customers at the same 87k paid).

Without token bids (notoken) a covaliu house keeps its whole budget for the stores it rates highly and pays 77k per
house: spice's customers fall to 483 and its worst games are store losses (g23: 278 customers instead of 560).
That variant is in their A/B queue: **the most damaging plausible change for us**.

### 8.4 Covaliu's own strength: league, strong mixed field (lab #5427-#5429, commit 16a36c1, HEAD port)

`league --lineup spice:1+covaliu:2+vanilla-gemini-v3:3+vanilla-opus-v3:3+vanilla-gemini-v2:3+vanilla-opus-v2:3+
vanilla-gemini:2+vanilla-opus:2+sniper:1 --preset finals --map-visible --suite finals40 --games 200 --seed 75200`
(20 houses, hidden game length, latency 20-120 ms + jitter 10).

| T | spice: score +-95 %, rank, win % | covaliu: score +-95 %, rank, win % | best other: score, rank | covaliu price / unit cost / customers / rating | spice same |
|---|---|---|---|---|---|
| 50 | 245k +-9k, **2.62**, 45 % | 143k +-5k, 12.99, 0 % | gemini-v3 219k, 4.08 | 39.85 / 30.67 / 388 / 3.27 | 44.21 / 27.07 / 527 / 3.14 |
| 200 | 1.08M +-41k, **1.72**, 73 % | 715k +-30k, 7.92, 0.5 % | gemini-v3 755k, 6.71 | 35.40 / 24.48 / 388 / 4.42 | 39.41 / 23.16 / 527 / 3.72 |
| 500 | 2.82M +-115k, **1.75**, 68.5 % | 1.99M +-91k, **5.36**, 4.5 % | covaliu is the best other; gemini-v2 1.71M, 8.12 | 35.98 / 23.39 / 388 / 4.97 | 36.71 / 22.44 / 527 / 4.92 |

Covaliu pays 63k per house (2 stores, 0 DNQ) for 388 customers where spice pays 80k for 527. It is weak in short
games (rank 13 of 20 at T=50: its prices are 4 credits lower, its supply 3.6 credits dearer per unit, and its
rating term pays off only later) and the strongest bot after spice at T=500 (rating 4.97). Spice beats it at every
length here: 1.72x / 1.52x / 1.41x covaliu's score.

### 8.5 Gauntlet, suite likely (fewer stores per house), HEAD port (lab #5430-#5432, #5435-#5437, commit 16a36c1)

32 paired games per cell, seed 75100. Control: 255,148 / 1,091,504 / 2,842,532 at T=50/200/500, rank 2.34 / 2.56 /
2.41, 2 stores, paid 77,992, 389 customers. Adversary houses end with 1.88-1.98 stores (some one-store games), DNQ 0.

| room | T=50 | T=200 | T=500 | spice paid / customers | tails (< -25 %) 50/200/500 |
|---|---|---|---|---|---|
| covaliu (HEAD) | **+8.7 % [+0.9, +16.4]** | +4.2 % [-4.3, +12.7] | +4.5 % [-3.9, +12.8] | 69,738 / 384 | 0 / 2 / 1 |
| covaliu-d9ff | **+8.6 % [+0.8, +16.3]** | +4.3 % [-4.0, +12.6] | +4.5 % [-4.0, +12.9] | 69,738 / 383 | 0 / 2 / 1 |
| covaliu-agg | +5.2 % [-3.7, +14.2] | +0.8 % [-9.0, +10.6] | +0.4 % [-9.4, +10.2] | 71,459 / 376 | 1 / 2 / 6 |
| covaliu-cons | +4.1 % [-3.1, +11.3] | +0.2 % [-8.0, +8.4] | +1.2 % [-7.2, +9.6] | 72,546 / 388 | 2 / 2 / 3 |
| p1 | -0.4 % [-6.8, +6.0] | -2.4 % [-9.9, +5.1] | -2.4 % [-9.8, +5.0] | 75,430 / 374 | 2 / 2 / 3 |
| p2 | **+8.0 % [+1.3, +14.8]** | +3.9 % [-4.5, +12.3] | +4.6 % [-4.2, +13.3] | 72,143 / 385 | 0 / 1 / 0 |
| notoken | **-8.5 % [-15.0, -2.1]** | **-10.1 % [-17.2, -3.0]** | **-11.0 % [-18.1, -3.9]** | 81,714 / 340, **1.94 stores** | 3 / 7 / 7 |

On these maps covaliu's token bids cost it slots, and spice pays less for the same customers: no loss, a gain at
T=50. The worst game is the same in every room (g0, org-8: 156 instead of 366 customers, -51..-54 % at T>=200).
Without token bids it is the other way round: spice pays more, ends some games with **one store** (g19 org-20: 213
customers instead of 430, 1 vs 2 stores; g30 org-20-renamed likewise) and loses 8.5-11 %.

## 9. Where they beat spice, where spice beats them, what we can exploit

From the code (both bots) and the measurements in section 8.

**The auction is open ascending, so landing time decides.** Spice sends its decisive bid to land ~175 ms before the
deadline (`hiddenTargetMs`); covaliu lands ~25-50 ms before it. When both want a store, covaliu always speaks last
and spice cannot answer (500 ms bid cooldown, no time left). Covaliu's amount is `max(high + 1, 0.75 W)` as long as it
is <= W, so it outbids whatever spice showed, up to W:

- **Top stores** (their top 16 % by population share): W = 88,000 with full cash. Covaliu pays 66,000 + j, or spice's
  bid + 1 when spice showed more, up to 88,000. Spice keeps such a store only by bidding more than 88k, which it
  should not do: let them have it.
- **Leftover stores** (their bottom 84 %, more than 12 rounds left): W = 4,400 with full cash. Any store where the
  high bid at the deadline is in 3,300..4,399 goes to covaliu at high + 1; below 3,300 it goes for 3,300. After its
  first big win W drops to ~1,100. **A cheap leftover that spice leads with less than ~4.4k is not safe while a
  covaliu house still has two free slots and full cash.**

**Where spice should beat them:**
- Covaliu's bids ignore the game length: 66k for a top store is the same at T=50 (where a whole house ends near
  245k, section 8.4) as at T=500 (2.8M). It ranks 13th of 20 at T=50 and 5th at T=500.
- After the 66k win covaliu has ~34k and bids at most 16.5k for its second store: good second stores go to whoever
  bids more than that. Spice usually has the cash.
- Supply: covaliu offered list price until aa1e104 and offers +1 on contested drills and at ticks 0-2 since; spice
  offers +1/+2 (`offerPremium`, `busyPremium`, `tick0Premium` 2), so it is still served first at tick 0 on a
  shared drill, but by a smaller margin.
- Covaliu with one store and no second slot filled cheaply lands near its starting balance in our real-engine runs
  (section 8).

**Where covaliu could beat spice:**
- Long games on a map where the top stores are worth more than 66-88k: it buys them outright, spice does not.
- Its price search has a strong rating term (horizon 55 x 3.08) and exact engine formulas; it keeps prices high
  with an empty shelf (ceil(R)+1), so it does not chase spice's price down.

**Robustly exploitable (does not depend on their constants):**
1. A rival that speaks last owns every store where it is willing to pay more than our last bid. Against such rivals
   our last bid is a sealed bid: spice's sealed-bid optimizer (auctionOptV2) is the right model; do not try to
   out-time them (a later landing risks ROUND_EXPIRED and buys nothing against a bidder that never bids early).
2. Make leftovers safe by leading them with a real bid, not a minimum increment, when a rival with free slots and
   cash could still snipe (any token-bidder does that, not only covaliu).
3. Let the 66k-88k buyers have the top stores in short games; their cash is gone and the second-store market gets
   cheaper for everyone.
4. Do not price-push them to W - 1 (it needs their exact W, and we win the store at 87k if they do not bid): that is
   exactly the kind of rule that a param change on Sunday breaks.

## 10. Bait assessment

Evidence it is their real bot:
- 63 commits from 2026-12-04 19:05 to 2026-12-05 11:18 by two team members, half-hourly "autosync" commits carrying
  tuning logs (8f82ae4, b78401d, f67878f), a remote session applied with `git am` (3c39db5), 41 commits with
  `Co-Authored-By: Claude Opus 5.5`. It is a clone of the organizers' public repo with upstream merges: public by
  default, not by design. Nothing in it addresses an outside reader.
- Notes match code everywhere we checked: knobs described as validated are ON (ExactCap & co. after the
  "auction" A/B, 00eba50), unvalidated ones OFF (CashShadow, CapBound, PremiumK, Neighbor); tuning logs match
  DefaultConfig to rounding (tuning/worker1-20261204-205418.jsonl line 1); 8 tests in 4 files.
- The live path is fully wired: flags, presets (inert by their own choice), sure-win, never-freeze guard.

Against: none found. The real risk is **staleness**, and it is already happening: the d9ff9a4 analysis predicted
PremiumK as their next change, and it landed an hour later (aa1e104) along with a gated Neighbor (12c906d). Next
candidates from their own queue: NoTokenBid / AdaptivePatience (drop or condition the 3.3k token bids), BidAtOpen,
Monopoly, and an Alpha change after round 1. The port takes params and we measured perturbed copies (Alpha +-15 %,
timing +-100 ms, tokens x2 or none); nothing in spice should key on 66,0xx. On Sunday, arena/rival_check.py (#82)
diffs their params between rounds.

## 11. Proposals for separate cards

Not done here (card #75 does not touch `bot/internal/spice/**`); each is a proposal with its acceptance test.

1. **Top stores against last-moment bidders (the measured loss).** In a room with 4 covaliu houses spice loses
   5-10 % at T >= 200 because its top targets go to bids that land after its own (551 vs 587 customers). Covaliu's
   winning prices are public once a round closes (`Closed[].PricePaid`), so a rule can learn from them without
   knowing covaliu: when rivals with free slots have been winning comparable stores at prices above our cap, raise
   the cap on our top-2 targets toward their value over the expected game length (rule 3 does this for bids it sees
   before the deadline; check whether it reads closed-round prices of bids it never saw). Acceptance: covaliu and
   covaliu-cons rooms at T=200/500 recover half the loss, and T=50 does not lose (the old #49 trap: a long-game bet).
2. **Leftovers vs token snipers.** Covaliu takes any store whose high bid at the deadline is below ~4.4k (with full
   cash) at high + 1. Count, per game, the stores spice led at its last bid and lost; if any, lead leftovers with a
   real bid rather than a minimum increment when a rival with free slots and cash remains. Acceptance: the count
   (new telemetry) drops to ~0 in the covaliu rooms with no loss in control.
3. **Real-engine confirmation of the size of the loss.** The sim broadcasts auction state on the server's 250 ms
   poll grid (bot/internal/sim/run.go:171), so a covaliu house does not see spice's T-175 ms bid there either, as
   on the real server (sim#5232: 22 BID_TOO_LOW in the last 250 ms); its flat 66k still beats spice whenever spice
   bid less, which is the usual case (spice pays ~41k per store). Arena runs with 4 covaliu houses + spice, 4-8
   seeds, before tuning proposal 1 on the sim.
4. **Sunday watch** (with arena/rival_check.py, #82): `PremiumK` (2 would put their tick-0 orders level with
   spice's `tick0Premium` 2), `NoTokenBid` / `AdaptivePatience` (no more cheap-store snipes; they wait for late
   sure wins at G instead), `BidAtOpen`, `Alpha`, `AuctionReserve`.
