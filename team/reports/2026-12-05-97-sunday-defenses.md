# Card #97: Sunday defenses from the engine audit, and the "checked and safe" claims

Five items from the engine audit (`research/sabotage/2026-12-05-sabotage-baits.md`): the server lock against our
snipe (A), the worst-classification rule (B), the product name (C), two conditional engine settings (D), and four
claims to pin or refute (E). Branch `card/97`. Fresh seeds: real engine 97000-97204, sim 97300-97900.

**Summary.**
- **A, server lock: no problem measured, so keep `hiddenTargetMs` 175.** 16 real-engine matches (20 houses, 10 s
  rounds, finals40-01, 640 rounds), including 8 with a non-player team hammering the lock with 300-1000 GET/s.
  Spice's bids near the deadline came back in 2-10 ms (p95). Its worst landing margin (p5) was 172-177 ms. It got
  0 ROUND_EXPIRED. The field's 3-10 ROUND_EXPIRED per match are bots that send too late, not bids stuck in the lock
  queue: their late round trips stay under 17 ms. The live driver now logs every bid's timing and prints the
  decision rule once per auction, so round 1 on Sunday re-measures this over the real network.
- **B: one DNQ in any round ranks us below every team with a store in all three rounds.** This is now in
  `team/brief.md`. Spice's DNQ risk at T=500 with the rival rooms (control, covaliu, covaliu-notoken, gta67,
  gta67-v2, 128 games each): **0 DNQ in 3,840 games**: 640 each on finals40, likely, seven scarce maps
  (24-38 stores; also under 150 ms jitter + 100 ms skew), and crowded (12 stores for 20 houses; also under
  jitter). Spice never ends with just one store on finals40 or the scarce maps. On likely it held one store in
  8/640 games. On crowded it held one store in 629/640 games (588/640 under jitter): 2 is impossible there for
  most houses.
- **C: fixed.** Prices now name the drills' product, read from `/suppliers` (falling back to PRODUCE/STANDARD).
  A refused price write is logged as an error. Visibility settings are logged at game start.
- **D: two guards behind flags, both off and bit-identical at defaults.** `stuckQueueGuard` (for
  exposeQueuedDemand) changes nothing: +0.0 % total at T=50-600, every CI inside ±0.2 %. It fires on 16-23
  drill-ticks per 500-tick game. `phantomPriceGuard` (for publicStoreVisibility) is also nothing: +0.01 % to +0.29 % at T=50-600, every CI includes 0; the 21-room tails give -0.06 % [-0.43, +0.32]. Neither is worth turning on. Keep both off; they stay as switches.
- **E: claims (1) to (4).** (1) Mostly holds: an outbid bid never enters spice's v2 room price, but it can still
  move two rarely used paths (numbers below). (2) Holds: gta67 never labelled spice "shark" in 64 games
  (0 of ~280k profiler calls). (3) Holds over a real network: the only broadcast that shows our snipe reached
  bots 0-15 ms before the deadline at localhost, too late to answer through any real network. (4) Holds on finals40, likely and the scarce maps: 0 desperate and 0
  failsafe bids in 2,560 games. On crowded (12 stores) the desperate full-cap bid fires in 569/640 games
  (469/640 under jitter) and spice still never goes DNQ. The failsafe minimum bid never fired anywhere.

## A. Server lock against our snipe

### What the engine does
Every write takes one fair `ReentrantLock` (`GameLifecycle.mutate`, `@GameMutation`). So do the auction poll and
`GET /teams/me`, which is a `@GameMutation` too: any team, even one not playing, can load the lock with reads (up
to 1000 req/s per key). `AuctionService.placeBid` checks the deadline before and after the lock wait
(`:173`, `:196`), so a bid that queues past the deadline comes back `ROUND_EXPIRED`. The sim has no lock queue.

### What was added
- `bot/internal/live/bidstats.go`: each bid's send time, its estimated server time (clock offset), round trip,
  the round's deadline, the lead (deadline minus server send time) and the time left when the answer arrived
  (lead minus round trip). All of it goes in the bid's action record (`"timing"`). Once per auction (at
  PLAYING) the driver writes a `bidstats` record and logs one line: round-trip p50/p95/max, late bids (sent at
  most 500 ms before the deadline), their round-trip p95, landing margin p5, `ROUND_EXPIRED` counts, and the
  **decision rule** `shiftMs`. If shiftMs > 0 or a late bid expired, it also logs a `SNIPE MARGIN` warning.
- **Decision rule.** One late bid's landing margin is `lead - (round trip - one-way)`, where one-way is half
  the 10th-percentile round trip. It is the time between the bid passing the lock and deadline check and the
  deadline. `shiftMs = ceil5(25 - p5 margin)` when positive. Raise `hiddenTargetMs` by at most that much, and
  keep the whole landing time at or below 230 ms: a bid landing before the last answerable broadcast (~250 ms)
  costs 18-22 % in the sim (#79). Otherwise keep 175. This is the card's "p95 RTT - current lead", made precise:
  queueing shows as round trip above the bare trip.
- `arena/auctionstats.py --live DIR [--us NAME] [--all]` reads the same fields from a live log and prints the
  same rule. It also prints the last broadcast's arrival before each deadline (for E3).
- `arena/arena.py`: a `LockProbe` reads the server's own `game.lock.wait` and `game.request.duration`
  (`/auction/bid`) metrics during the auction (admin `/metrics`). `--lock-spam N` adds a team that does not
  play and sends N GET `/teams/me` per second during the auction.

### Measured (real engine, lab sims, finals40-01, 20 houses: spice + vanilla-gemini-v3/v2, covaliu, gta67, vanilla-opus-v3/v2, sniper, jammer; 10 s rounds, 500 ms ticks, 20 ticks; 40 rounds per match)

| runs | lock spam | matches | spice late bids | late RTT p95 | margin p5 | spice expired | field late bids | field late RTT max | field expired | server lock p99 (median sample) | lock wait max |
|---|---|---|---|---|---|---|---|---|---|---|---|
| sim#6505-6512 | 0 | 8 | 3-6 / match | 3-10 ms | 172-177 ms | 0 | 171-224 | 6-17 ms | 3-10 | 0.4-0.8 s* | 0.42-0.83 s |
| sim#6513-6516 | 300/s | 4 | 5-7 | 2-6 ms | 173-175 ms | 0 | 170-191 | 4-17 ms | 0-4 | 0.12-0.44 s* | 0.36-0.86 s |
| sim#6517-6520 | 1000/s | 4 | 3-4 | 3-6 ms | 173-177 ms | 0 | 146-192 | 7-12 ms | 0-7 | 3-12 ms* | 0.35-0.87 s |

Seeds 97001-97008, 97101-97104, 97201-97204. Spice ranked 7-13 in these short 20-tick matches. Short
matches test the auction only, so the ranks say nothing about play. shiftMs = 0 in all 16 matches.

\* The lock-wait percentiles come from Micrometer's sliding window, sampled every 10 s during the auction. Rare
long waits of up to 0.87 s do exist (`srv_lock_max_ms`), and the slowest `/auction/bid` took 32-159 ms
server-side. But no late bid of any house waited more than 17 ms. The long waits are not near the deadlines; they
are most likely the round open and close work and game setup. With spam, p99 falls because thousands of fast
waits are added, not because the long ones go away.

**Reading.** At localhost with 20 bots and 1000 extra lock requests/s, the deadline queue is a few ms. The field's
ROUND_EXPIRED answers come from bots that send within one round trip of the deadline (their answers came back
16 ms after it at worst), not from queueing. On Sunday the network adds 20-100+ ms of round trip, but the
lock queue only depends on the server's load. Spice measures its own one-way time (oneWay x 1.5 in the lead), and
round 1's `bidstats` line answers it. Smoke run sim#6490 (2 s rounds, 300/s spam) gave the same picture.

## B. Worst classification first, and spice's DNQ risk

`GameService.java:1013-1023` sorts combined standings by the worst classification over the rounds
(unclassified < DNQ < DNS < DSQ), then by total score. `GAME_MANUAL.md:131` says the same. This is now in
`team/brief.md` ("How it is judged").

Measured with `team/reports/97/dnq_scan.py`: spice in seat 1, the gauntlet lineup of each room (20 houses),
--preset finals, map visible, T=500, 128 games per room, seed 97800. "desp" = games with a desperate full-cap
bid, "fsafe" = games with a failsafe minimum bid (new report keys `bid_desperate`, `bid_failsafe`).

| suite (stores) | network | games | spice DNQ | one-store games | desperate bid games | failsafe games | field houses without a store / game | file |
|---|---|---|---|---|---|---|---|---|
| finals40 (40) | default | 640 | 0 | 0 | 0 | 0 | 0.20 | `97/dnq/finals40.txt` |
| likely (24-90) | default | 640 | 0 | 8 (covaliu-notoken room; org-16 2, org-20-tight 3, org-24 2, org-30 1) | 0 | 0 | 0.81 | `97/dnq/likely.txt` |
| scarce: org-8 (24), bridge-pump (32), org-12, odd-names, real-05, real-12 (36), real-11 (38) | default | 640 | 0 | 0 | 0 | 0 | 1.78 | `97/dnq/scarce.txt` |
| same scarce maps | jitter 150, skew 100 | 640 | 0 | 0 | 0 | 0 | 1.71 | `97/dnq/scarce-jit.txt` |
| crowded (12) | default | 640 | 0 | 629 | 569 | 0 | 9.73 | `97/dnq/crowded.txt` |
| crowded (12) | jitter 150, skew 100 | 640 | 0 | 588 | 469 | 0 | 10.26 | `97/dnq/crowded-jit.txt` |

Per room, the counts are flat: on crowded, control 109 desperate games, covaliu 105, covaliu-notoken 104,
gta67 127, gta67-v2 124. On the scarce maps every room has 0 DNQ and 0 one-store games, and 1.5-1.9 field houses
go without a store per game.

**Reading.** Even with 24 stores for 20 houses, spice takes 2 stores every time. Its value-based caps outbid the
field's per-store budgets. The DNQ risk only becomes real when stores < teams (crowded), and there the survival
path (`desperate`: no store and at most DNQSafetyRounds chances left → bid the full cap) carries it: 0 DNQ in
1,280 crowded games, including under jitter. Caveat: these are sim rivals in the five rival rooms only. The
adversarial rooms (allin, whale, ...) of the 21-room gauntlet were run here only on finals40 (D's tail cells,
`ab_dnq` 0 in league#6687/6688), not on the scarce maps.

## C. Product name

`client/client.go` hard-coded PRODUCE/STANDARD in every price write. `PricingService` refuses a product
missing from the catalog (400). A refused price leaves the store unpriced, and an unpriced store sells for free.
- `client.ProductOf(suppliers)` picks the product (category, tier) with the most drill capacity on `/suppliers`.
  It falls back to PRODUCE/STANDARD when the field is absent. `SetPrice` uses it. The driver calls it after
  every supplier refresh and logs `product` (a warning if the product is not the default or there is more than
  one).
- A failed price write goes to the event log (`price-fail`) and to the error log (the first 5, then every 20th).
- At game start (and on change) the driver logs the visibility settings it can infer: publicStoreVisibility
  (rivals' prices present), exposeQueuedDemand (`queuedQuantity` present), storeRevenueVisible and the others.
  It warns if a flag is on.
- Tests: `client/product_test.go` (a fake pricing server that refuses non-catalog products),
  `live/product_test.go` (a SPICE/PURE catalog server: the driver prices with the drills' product, alarms on
  refusals, logs settings).

## D. Conditional engine settings (both default off)

Both guards change nothing unless the flag is set **and** the game turns the setting on. The default (flags off)
is bit-identical to main: `team/reports/97/identity_check.py` (the #83 script) compared base 5178cd9 with the
branch, 32 games each of control, warrior, covaliu and gta67 (finals40, T=500) plus `--scenarios` (random maps
and settings). Result: identical 32/32 in every cell, with the trace as well. The negative control (control vs
warrior lineups) differs 32/32. Re-proved after merging main with #78 (base cf9f16a vs branch bc6da82) and again with #95 (base 7c2877b vs branch 9b3fdfc) and #101 (base 6f85938 vs branch d58d5b9): identical 32/32 in every cell, negative control 0/32. Output: `team/reports/97/identity_check.txt` (the first run, base 5178cd9 vs 76dfd65, gave the same).

- **phantomPriceGuard** (publicStoreVisibility). The engine's price term averages over actual sales, but spice's
  `zoneRivalPrice` weights a rival's posted price by its willing demand whether or not it has stock. With the
  flag, each rival house's weight is multiplied by min(1, its revenue change last tick / the revenue its posted
  prices would have made). A house posting prices on empty shelves drops out of the average, as in the engine.
  Tests: `TestPhantomPriceGuard`.
- **stuckQueueGuard** (exposeQueuedDemand). A contract activates only if it fits whole, and the queue skips one
  that does not fit. So a drill whose queued total did not change over a tick, with no activation, while capacity
  was free (free > 0 then, not more now), holds only contracts bigger than that free capacity: they cannot take it
  from us. With the flag they stop counting as queued ahead (no busy premium, no "contested", free capacity not
  reduced). Capacity we free ourselves still counts the whole queue. Tests: `TestStuckQueueGuard*`. **After #95** (busyPremium default 0) the queued branch of `offer()`
  adds nothing, so by default the guard no longer changes the offer. It still changes the drill's "contested" order,
  its free capacity (`usableOf`) and, with premEvidence, `bumpNeeded`. The busy-premium removal still applies when
  busyPremium > 0 (tested). The A/B above was measured before #95, with busyPremium 2. With #101's premSwitch (on by default), maps it marks as scarce (starved, avg-trap-low) use scarceBusyPremium 2, so there the guard's offer effect is back.

Paired A/B with the setting ON in both arms (gauntlet `--set`, new), rooms control, covaliu, covaliu-notoken,
gta67, gta67-v2, 128 games per room, finals40:

| guard | setting | T | run | total diff | 95 % CI | tail games us/base |
|---|---|---|---|---|---|---|
| stuckQueueGuard | exposeQueuedDemand | 50 | league#6561 | -0.02 % | [-0.06, +0.03] | 17/17 |
| stuckQueueGuard | exposeQueuedDemand | 200 | league#6562 | +0.00 % | [-0.08, +0.09] | 42/42 |
| stuckQueueGuard | exposeQueuedDemand | 400 | league#6563 | +0.05 % | [-0.06, +0.16] | 52/52 |
| stuckQueueGuard | exposeQueuedDemand | 500 | league#6564 | -0.00 % | [-0.12, +0.11] | 57/57 |
| stuckQueueGuard | exposeQueuedDemand | 600 | league#6565 | +0.04 % | [-0.09, +0.17] | 64/66 |
| phantomPriceGuard | publicStoreVisibility | 50 | league#6682 | +0.01 % | [-0.11, +0.13] | 25/25 |
| phantomPriceGuard | publicStoreVisibility | 200 | league#6683 | +0.12 % | [-0.11, +0.35] | 49/51 |
| phantomPriceGuard | publicStoreVisibility | 400 | league#6684 | +0.06 % | [-0.25, +0.37] | 54/55 |
| phantomPriceGuard | publicStoreVisibility | 500 | league#6685 | +0.15 % | [-0.25, +0.55] | 61/60 |
| phantomPriceGuard | publicStoreVisibility | 600 | league#6686 | +0.29 % | [-0.13, +0.71] | 55/57 |
| phantomPriceGuard, 21 rooms x 32 | publicStoreVisibility | 500 | league#6687 | -0.06 % | [-0.43, +0.32] | 28/29 |
| stuckQueueGuard, 21 rooms x 32 | exposeQueuedDemand | 500 | league#6688 | +0.07 % | [-0.04, +0.19] | 26/26 |

No cell is distinguishable from zero, and both arms have the same tail. This matches the audit's estimate
that phantom posted prices move spice by at most ~1 %. How often the weight actually dropped was not counted. **Verdict: keep both off.** They are documented switches (`bot/params/c97-phantom.json`,
`c97-stuck.json`, `c97-guards.json`) for a round where the operator sees the flag on and wants the engine-exact
reading. The measurements give no reason to flip them.

Seeds 97500 (phantom), 97600 (stuck), 97700 (21-room tails). stuckQueueGuard fires on 16 (control) to 23
(covaliu) drill-ticks per 500-tick game (16 local games each), about 0.5 % of drill-ticks. Real queues on
finals40 are mostly contracts that do fit and wait for capacity.

## E. The four "checked and safe" claims

### E1: outbid or never-paid bids cannot inflate spice's room price. Mostly holds; pinned.
Tests in `bot/internal/spice/claims97_test.go`.
- **The room price holds.** `v2Observe` (`auction_guard.go:559`, `:593`) adds to `w.room` and to the rival's
  history only the price the winner paid. Scenario: r1 leads early at 30k, r2 outbids and wins at 40k. `w.room`
  is exactly [40000/q] and r1 has no entry (`TestClaim97OutbidBidNotInRoomPrice`). With and without r1's outbid
  bid (20k or 39,999), the next stores' bidCap, v2Cap and the bid sent are identical: 89197 / 89197 / 52391 for a
  comparable store, 12256 / 12256.9 / 10705 for a smaller one (`TestClaim97OutbidBidDoesNotMoveNextCap`).
- **Two paths where an outbid bid does change something:**
  1. Whale filter (`:585`). A winner who bid early, paid over 25 % of starting cash, has no free slot left and had
     nobody near its price is kept out of the room. An outbid bid of at least 60 % of that price counts as
     "someone near it", so the whale's paid price enters the room: outbid 23,999 → excluded, 24,000 → 40k
     enters. The unpaid bid itself never enters (`TestClaim97OutbidBidGatesWhaleFilter`).
  2. End of the sale with no store (`auction.go:264`; only when holding 0 stores with 5 or fewer chances left).
     The cap is max(v2Cap, rule-3 cap). Rule 3 predicts rivals from `g.shown` (`:333`, `:353`), which records
     outbid highs. It matters only when the round's winner is now full and the outbid rival can still bid.
     Scenario: r2 wins at 90k, r1 was outbid at x. Our cap starts at 44599: x ≤ 40k → no change; 50k → 55000
     (+23 %); 60k → 66000 (+48 %); 70k or more → 67441 (+51 %, spice's value and budget ceiling)
     (`TestClaim97OutbidBidEndOfSaleGuardCap`). This is rule 3 defending against a DNQ, as intended. The exposure:
     in that one state a rival can push our cap up by bidding high on a round it then loses. It costs the rival
     nothing only if it is sure to be outbid.
- **FALLBACK** (the store goes to a lower bidder): the closed round names the unpaid top bidder as leader with no
  price paid. The room and the histories stay empty, and `g.shown` keeps the high (`TestClaim97FallbackHighNotInRoom`).
  In SEQUENTIAL, FALLBACK cannot happen in normal play. Close (`AuctionService.java:113-131`) skips the top bidder
  only at the store limit, as a non-participant, or when it cannot pay. `placeBid` checks the limit (`:179`) and
  the balance (`:191`), and neither can change while only one round is open. Only an admin action (DSQ, a balance
  edit) could cause it.

### E2: gta67's profiler cannot classify spice. Holds; pinned.
`bot/internal/zoo/gta67/profile97_test.go`: real sim games, spice x1 + gta67 x2 + gta67-v2 x1 + the gauntlet
fillers (20 houses, latency 20-120 ms, skew ±10, jitter 10). After every auction call, each gta67 house's
`prof.label(team, maxStores)` was recorded (the call at `zoo/gta67/auction.go:396`, the only label gta67 acts on).

| suite | games | sniper | full | passive | unknown | shark | label at the last call |
|---|---|---|---|---|---|---|---|
| finals40 (seeds 97300+) | 32 | 25,821 | 61,499 | 38,160 | 7,337 | **0** | full 96/96 |
| likely (seeds 97400+) | 32 | 73,888 | 42,914 | 22,616 | 8,085 | **0** | full 93, sniper 3 |

gta67 saw at least one shark in 64/64 games: vanilla-opus-v2, vanilla-opus and creeper (246-261, 135-147 and 96
house x game pairs), and up to 2-6 at one call. Spice bids late, in the last ~25 % of the round, so the profiler
counts it as a sniper, never an early shark. `TestProfile97SpiceNotSharkSmall` (2 games, always on);
`TestProfile97SpiceNotSharkFull` with `SPICE_E2=1`.

### E3: snipe timing is not exploitable. Holds over a real network.
Polls run on a fixed 250 ms grid at `endTime - d - 250k` (#79). Spice lands at 172-177 ms (p5 margin; real
engine above), after the last answerable poll (`E - d - 250`) and before the final one (`E - d`). The final poll's
broadcast shows our bid. A rival can answer it only if it reaches the server before E, which needs
`d > its round trip + reaction`, with its 500 ms cooldown free. Measured: the last OPEN broadcast of each round
reached our bot **0-15 ms before the deadline** at localhost (median over rounds per match 1-15 ms;
`bid_lastcast_*` in sim#6505-6520; the 249-511 ms medians are matches where the final poll had nothing new to
broadcast). That is d plus the localhost trip. Over a network with a round trip of ~20 ms or more, nobody can
answer it. At localhost a bot reacting in under ~10 ms could in principle; no zoo bot is built
to (not checked bid by bid in these logs). The other route is a later, larger blind
snipe. That is not a timing exploit (the larger amount wins whatever the order, #79), and it pays the
ROUND_EXPIRED risk the field's 3-10 expirations per match show.

### E4: the desperate full-cap bid and the failsafe minimum bid
New report keys `bid_desperate` / `bid_failsafe` (report only; the identity check strips them).
**Holds where claimed.** Never reached on finals40, likely or the scarce maps (0/2,560 games, rival rooms, T=500;
table in B). On crowded (12 stores, 20 houses) the desperate full-cap bid fires in 569/640 games (89 %), or
469/640 (73 %) under jitter 150 / skew 100, and it is what keeps spice at 0 DNQ there. The failsafe minimum bid
(`guardFailsafe`: no store, a round nobody bid on, at most GuardFailsafeRounds left) never fired in 3,840 games.
On crowded someone always bids before it could.

## Proposed S8 runbook lines (for the user to append)

- Round 1 (and every round), after the auction: `grep -h '"bidstats"' team/rounds/rN/*.jsonl` or read the
  `auction bids` line in bot.out (`python3 arena/auctionstats.py --live team/rounds/rN --us <our team name>`
  prints the same plus the decision line). If it shows `SNIPE MARGIN` (shiftMs > 0 or a late ROUND_EXPIRED),
  raise `hiddenTargetMs` by shiftMs for the next round (`--set hiddenTargetMs=175+shift` via a params copy),
  never past a 230 ms total landing time. If shiftMs = 0, change nothing.
- At game start check bot.out for `product` and `settings` lines. A WARN `PRODUCT:` line means the map's drills
  sell something other than PRODUCE/STANDARD; prices follow it automatically. A WARN `GAME SETTINGS:` line means
  publicStoreVisibility or exposeQueuedDemand is on: no action needed (guards measured neutral), but note it in
  team/rounds/settings.md.
- During PLAYING: any `PRICE WRITE REFUSED` error in bot.out means a store may sell at 0. Read the message (the
  server's refusal); if it repeats every tick, restart the bot (same command), which re-reads /suppliers.
- Combined standings sort by the worst classification first: a round with no store ranks us below every team
  with a store in all three. Never ship a between-rounds change that lowers bids in the auction without the
  scarce-map check (`python3 team/reports/97/dnq_scan.py --suite crowded --us spice@<new params>`, ~1 min a room).

## Commits on card/97
- ed1e422 live: per-bid timing, bid summary + snipe-margin rule; product from /suppliers; price-write alarm; settings log
- b1ef12e arena: lock probe (percentiles while the auction runs), last-broadcast timing; brief: worst classification
- 76dfd65 spice: phantomPriceGuard, stuckQueueGuard (off), bid_desperate/bid_failsafe report keys; gauntlet --set
- 0c33929 tests pinning E1/E2
- 9254749 this report, identity check (run at 76dfd65; later commits touch only tests, a live log string and docs), DNQ scan

Lab runs: real engine sim#6490 (smoke), sim#6505-6520; sim A/B league#6561-6565 (stuck), league#6682-6686 (phantom),
league#6687/6688 (21-room tails). Cancelled/failed by my submission mistakes, no results: sim#6489, league#6556-6560
(replaced by a same-parameter submission), league#6566/6567 (an ambiguous grid flag).
