# Card #104: tick-0 opening book (2026-12-05)

**TL;DR.** The live driver now signs its tick-0 contracts one REST round trip after the last auction round's CLOSED
event (the duration probe), with what the auction left, and refreshes in the background (`--tick0 fast`, default;
`--tick0 classic` = before).
- **Real engine, 16 paired arena runs (sim#7009-7041):** tick 0 made in **16/16** runs (classic 13/16; 1/4 at 800 ms
  ticks); first Sign answered at a median of 200 ms after the last close (classic 434 ms). Score: not worse.
  - 2 s ticks: +18.3 % [+0.6 %, +36.0 %], n=12.
  - 800 ms ticks: -0.4 % [-17.4 %, +16.5 %], n=4.
  - Engine noise is ~15 % per pair, so these are breakage and hit-rate checks.
- **Sim with a randomized first tick (Uniform[50 ms, 2 s]), 128 paired games x 4 rooms per cell:** total score
  - T=500: +0.47 % [+0.00, +0.93] finals40, +0.55 % [+0.33, +0.77] likely.
  - T=400 and T=600: +0.18..+0.50 %; no cell worse.
  - Our tick-0 hit rate: 87 % fast vs 60 % classic.
- **lowCashT0 off:** 0..+0.5 % at the default penalty, but **-21.0 % / -12.0 %** at pen=100 %. It stays on.
- **The tick-0 window stays off in every sim preset.** The real 2 s window is ~2000 ms, so a uniform window would
  understate rivals' tick-0 contention.
- The engine timing claims mostly held. The window is quantized to the poll grid, not uniform. The probe cannot be sent
  before PLAYING. There is no GET /contracts endpoint (section 1).

## 1. Engine timing: what held, what was wrong

Read in `spicerush/game-server/src/main/java/com/hackathon/retail/service/` (vendored, unchanged).

| Claim (card / #81) | Verdict | Evidence |
|---|---|---|
| The tick scheduler and the auction poller start together; `tick()` does nothing until PLAYING | **held** | `SimulationEngine.startSchedulers` (:244-257): two triggers on one single-thread `TaskScheduler`, each `lastScheduledExecution + interval` (first run at start + interval): a fixed-rate grid anchored at the auction's start, the tick task created first. |
| PLAYING starts when the last round closes | **held, sharper** | The last round's close and `startGame()` run in the same `auctionTick` transaction (:203 logs `all auction rounds closed; phase=PLAYING`); the CLOSED SSE event and the phase change are both published `afterCommit`. **The last CLOSED event is the start of PLAYING**: nothing earlier is safe, nothing later is needed. |
| The first tick comes Uniform[0, TickMs] after PLAYING | **wrong in detail** | It is quantized: the last close happens on the 250 ms poll grid, the first tick on the TickMs grid of the same origin. A round takes 41 polls (10.25 s; #81's `auction_s=410` for 40 stores), so window = TickMs - (250 x stores mod TickMs). 40 stores at 2 s ticks is an exact tie (tick task first, a no-op, then the closing poll): ~2000 ms, or ~0 if one round took 40 polls. 60 stores (org-20): ~1000 ms. #81's 800 ms ticks on 40 stores: ~400 ms. For an unknown Sunday room it is effectively unpredictable, so the sim draws it uniformly (as the card asked). Measured windows: section 3. |
| Contracts in before tick 1 compete by offered price; later ones queue behind ACTIVE contracts | **held** | `submittedTick` 0 contracts are all activated at tick 1 in price order; ACTIVE contracts are never displaced (ContractService / SimulationEngine tick activation). |
| #81's "first contract at tick 0" | **partly wrong** | botlog's `first_sign_tick` is the tick of the strategy call, not the engine's `submittedTick`: a call made at tick 0 whose signs land after tick 1 still counted. `arena/botlog.py` now reads the engine truth: the first `contracts` event after tick 1, contracts with `endTick - durationTicks == 0`. |
| The duration probe can be sent during the auction to save a round trip | **wrong** | `ContractService.submitContract` calls `requirePlaying()` first (:60, :180): every contract call before the commit is WRONG_PHASE. A probe sent the instant the CLOSED event arrives can still beat the commit by microseconds, so the driver retries WRONG_PHASE every 25 ms (40 tries). |
| Reconcile from `/contracts` | **no such endpoint** | There is no GET /contracts. Contracts come only from the SSE `contracts` event (every tick, on a cancel, in the connect snapshot); POST /contracts answers 200 with an empty body; a sign is not idempotent. Reconcile = SSE contracts event + the result of our own POST, never a resend after a timeout. |
| Predicting the phase change from round timing | **not worth it** | The CLOSED event arrives one one-way latency after the commit; a probe fired at the predicted close saves at most that latency and risks WRONG_PHASE/early signs. The CLOSED event is the trigger. |

Connect snapshot (`SnapshotService`): a reconnecting client gets a tick event, the OPEN rounds (only during AUCTION), its stores and contracts. A restart in PLAYING therefore never sees a CLOSED event, and a restart late in the auction does not know the earlier rounds: there the fast path starts from the PLAYING poll instead (one round trip later).

## 2. What was built

**Live driver (`bot/internal/live`, flag `--tick0 fast|classic`, default fast).**
The classic path between the last CLOSED event and the first Sign leaving was ~5 round trips: a synchronous GET /leaderboard on
the CLOSED event, the GET /game/state poll that sees PLAYING, the tick-0 refresh (all reads, up to 4 s), the tick-0 call,
then the worker sends every SetPrice/Cancel before any Sign. The fast path (`fastPlaying`):

1. On the CLOSED event that leaves no round open and every store with a closed round (`World.AuctionOver`), or a poll/watch
   that sees PLAYING at tick 0: phase PLAYING, tick 0, supplier load cleared, balance = min(last read, starting balance -
   the prices of the rounds we won, `World.AuctionBalance`), so the last round's price is never spent twice.
2. The duration probe goes out at once (WRONG_PHASE retried); the tick-0 call follows its answer (or at once if the cap is
   known). Falls back to the classic path when we own no store or know no supplier.
3. The REST refresh (state, me, suppliers, leaderboard, map, stores) runs in the background and is applied without a
   strategy call: tick never lowered; balance applied only if no Sign/Cancel was queued since the reads were sent and none is
   in flight (`writesSent/writesDone`); a server still in AUCTION undoes the fast start (`tick0-fast-undo`).
4. In a fast group the Signs go out together with the SetPrices (Cancels still first). Same worker, same rate limiter, one
   SSE stream: no new connection, no resend of a sign after a timeout (an unanswered sign is reconciled from the contracts
   event, as before).

Unit tests (`driver_fast0_test.go`, 9 tests): signs leave before any read answers; WRONG_PHASE retry; no fast start before
the last round; fallback without a store; tick 1 before the probe; fresh vs stale refresh balance; undo when the server is
still in AUCTION; contract reconcile with the answer/event in either order and a lost answer (exactly one contract);
send order of a fast group.

**Sim (`bot/internal/sim`, league `--tick0-window` / `--tick0-fast us|all`, gauntlet `--tick0-window` / `--us-tick0` /
`--base-tick0` / `--set`).** First PLAYING tick at Uniform[50 ms, TickMs] after the last close; each house's tick-0
observation after its own latency + REST round trips (2 x latency + 10-60 ms server time each): fast = CLOSED event + 1
round trip; classic = CLOSED event + leaderboard + poll (no tick-0 call at all if the server reads that poll after the first
tick) + refresh + the SetPrice phase. Draws come from their own seeded stream, and four trips are drawn per house whatever its
driver, so switching our seat's driver moves nothing else (paired arms). Telemetry `tick0Signs` per house. **Off by default:
every preset is bit-identical** (`TestWindowOffIsUnchanged`: hashes of three games recorded before the change; plus
byte-identical `--out` files and tables, pre vs post build, finals/arena/default presets, jitter, trace, bid log).

**Arena.** `botlog.py` tick-0 timeline per log (ms after the last CLOSED event to the tick-0 call, the first accepted Sign,
tick 1; engine tick-0 contracts); `arena.py` prints a per-house hit table, `tick0_window_ms` from the server log, LAB_METRICs
`tick0_us`, `tick0_close_to_{call,sign,tick1}_ms`, `tick0_field`, and `--field-tick0` (zoo houses run our binary with
`--tick0 classic` unless asked, so the field stays fixed when our default changes).

**lowCashT0 switch.** `Params.LowCashT0` (default true = unchanged; `bot/params/lowcash-off.json` turns it off). The
penalty probe (`Tick0PenProbe`) and the high-penalty guard (`HighPenGuard`) are untouched.

## 3. Real engine (arena on the lab)

20 houses: our binary as "us" (`--tick0 fast` vs `classic`, grid), 19 zoo houses of our binary (vanilla-gemini/-v2/-v3,
vanilla-opus/-v2/-v3, sniper, whale) kept on the classic path (`--field-tick0 classic`), 10 s rounds, SEQUENTIAL, no
latency proxy (localhost; 20 bot processes + the JVM on 2 cores, so REST answers take 50-500 ms at the PLAYING rush). Fresh
seeds. "window" = first PLAYING tick minus the PLAYING commit, from the server log; "call"/"sign" = ms after our last
CLOSED event to our tick-0 strategy call / to the answer of our first accepted Sign; hit = the engine lists a live
contract of ours submitted at tick 0.

| cell | pairs | tick-0 hit fast | classic | call ms fast / classic (median) | first sign ms fast / classic (median) | window ms | total score fast vs classic (95 % CI) | fast ahead |
|---|---|---|---|---|---|---|---|---|
| 2 s ticks, 100 ticks, finals40-05/-07 + org-20 (60 stores) | 12 (sim#7009-7032) | **12/12** | 12/12 | 97 / 337 | 200 / 434 | 356-2112 | **+18.3 % [+0.6 %, +36.0 %]** | 8/12 |
| 800 ms ticks, 200 ticks, finals40-05 (#81's setting) | 4 (sim#7034-7041) | **4/4** | 1/4 | 58 / 431 | 170 / 669 | 426-675 | -0.4 % [-17.4 %, +16.5 %] | 2/4 |
| all | 16 | **16/16 (100 %)** | 13/16 | | | | | |

- The opening book does what it should: our tick-0 strategy call comes 36-224 ms after the last CLOSED event (one REST
  round trip, the duration probe, under the PLAYING rush), the first Sign is answered 124-518 ms after it. The classic path
  needed 159-693 ms to the call and 255-925 ms to the first sign; it missed tick 0 in 3 of 4 runs at 800 ms ticks.
- Windows: finals40 at 2 s gives ~2000 ms in 14 of 16 runs and 356-446 ms in 2 (a round that closed on its 40th poll
  shifts the grid); org-20 gives 921-1582 ms; 800 ms ticks give 426-675 ms. Section 1's formula holds as an order of
  magnitude, not to the poll. At 2 s ticks the classic path made it even in the 356 ms window (its reads were fast there).
- The zoo field (classic path, same binary) made tick 0 in 0-100 % of its houses per run: 93-95 % at 2 s, 45-51 % at
  800 ms. Real rivals' drivers are unknown.
- Score: engine sigma is ~15 % per pair (noise-floor report), so these are breakage checks. The 2 s cell is not worse
  (+18.3 %, CI just above 0) although both arms made tick 0 in every run: the auction itself differs between two real
  matches, and signing ~230 ms earlier may help among equal offered prices; we do not claim a gain from it. The 800 ms
  cell is flat despite classic missing tick 0 three times: missing it cost less than #81's 3 tick-0 runs suggested.

## 4. Sim: opening book vs classic driver, randomized window

`arena/gauntlet.py --us spice --baseline spice --tick0-window 1 --us-tick0 fast` (our seat's driver is the only
difference; the field keeps the classic driver), finals preset (2 s ticks: window Uniform[50, 2000] ms), rooms control +
whale + sniper + mirror (4 copies of our seat, all on the same driver), 128 games per room, fresh seed 104200, map visible,
jitter 150 / skew 100 (preset). "total" = change of our summed score over the 4 rooms per game, interval over games.

| T | suite | run | total (95 % CI) | control room | mirror room | tick-0 hit us fast / classic |
|---|---|---|---|---|---|---|
| **500** | finals40 | league#7090 | **+0.47 % [+0.00 %, +0.93 %]** | +0.8 % [-0.0, +1.7] | +1.2 % [+0.6, +1.8] | 86.7 % / 60.9 % |
| **500** | likely | league#7091 | **+0.55 % [+0.33 %, +0.77 %]** | +0.6 % [+0.2, +1.0] | +0.9 % [+0.4, +1.4] | 87.3 % / 60.4 % |
| 400 | finals40 | league#7092 | +0.50 % [+0.13 %, +0.86 %] | +0.9 % [+0.2, +1.7] | +0.8 % [+0.2, +1.4] | 86.7 % / 60.9 % |
| 400 | likely | league#7093 | +0.27 % [+0.04 %, +0.49 %] | +0.2 % [-0.2, +0.6] | +0.6 % [+0.1, +1.0] | 87.3 % / 60.4 % |
| 600 | finals40 | league#7094 | +0.18 % [-0.23 %, +0.58 %] | +0.2 % [-0.6, +1.1] | +0.3 % [-0.3, +0.9] | 86.7 % / 60.9 % |
| 600 | likely | league#7095 | +0.25 % [+0.09 %, +0.41 %] | +0.4 % [+0.0, +0.7] | +0.2 % [-0.2, +0.6] | 87.3 % / 60.4 % |

Not worse anywhere: +0.2..+0.55 % of total score, 4 of 6 intervals above 0, one touching it (T=500 finals40, lower
bound +0.00 %), one straddling it (T=600 finals40); tail games (below -25 %, summed over rooms) 384 fast vs 393 classic over the 6 cells, DNQ 0 % in both arms. The gain is small because a missed tick 0
only delays a house's contracts by a tick or queues them behind the tick-0 ones, and at T=400-600 that is a few ticks of
a long game. The fast arm makes tick 0 in 87 %, not 100 %, of sim games: the uniform window is sometimes shorter than one
round trip (50-~150 ms), which the engine never produced at 2 s ticks (section 3: minimum 356 ms).

Tick-0 hit rate per house (league, finals preset, finals40, T=500, 256 games, seed 104500; share of houses with a
contract signed at tick 0):

| strategy | n | our seat fast, field classic (league#7106) | every house fast (league#7107) |
|---|---|---|---|
| spice (us) | 256 | **87.5 %** | 87.5 % |
| vanilla-gemini-v2 | 1280 | 55.3 % | 86.6 % |
| vanilla-opus-v2 | 1280 | 56.1 % | 86.0 % |
| vanilla-gemini | 768 | 56.2 % | 84.8 % |
| vanilla-opus | 512 | 53.1 % | 84.2 % |
| creeper / profitmax / scavenger / sniper | 256 each | 56-60 % | 85-88 % |

(our seat on the classic driver: 60-61 % in the gauntlet's baseline arm).

## 5. lowCashT0 off

`spice@bot/params/lowcash-off.json` vs `spice` (only `lowCashT0` differs; `Tick0PenProbe` and `HighPenGuard` stay on),
same rooms and games, fresh seeds.

| setting | T | finals40 total (95 % CI), tails off/on | likely total (95 % CI), tails off/on | runs |
|---|---|---|---|---|
| default penalty, classic driver, no window | 500 | -0.10 % [-0.55 %, +0.35 %] | +0.09 % [-0.15 %, +0.33 %] | league#7096/7097 |
| | 400 | -0.25 % [-0.70 %, +0.20 %] | +0.14 % [-0.14 %, +0.42 %] | league#7098/7099 |
| | 600 | -0.04 % [-0.60 %, +0.51 %], 75/73 | +0.27 % [+0.01 %, +0.53 %], 64/65 | league#7100/7101 |
| default penalty, window, fast driver in both arms | 500 | +0.29 % [-0.15 %, +0.73 %], 65/69 | +0.50 % [+0.25 %, +0.75 %], 57/56 | league#7182/7183 |
| **cancel penalty 100 %** (`--set contractCancelPenaltyPercent=100`) | 500 | **-21.0 % [-26.3 %, -15.7 %], 194/96** | **-12.0 % [-16.3 %, -7.7 %], 125/67** | league#7104/7105 |

**Verdict: keep lowCashT0 on (the default; nothing changes).** Off is worth 0 to +0.5 % at the default penalty (most
with the opening book, where the tick-0 contracts matter more), and costs 12-21 % of total score with twice the tail
games when cancelling refunds nothing: the guard is the insurance it was built for (#63). The pen=100 % scenario does not
regress on this card (the default is unchanged). The guard already acts only at tick 0, before the penalty probe has
answered; recovering the +0.3-0.5 % would need a finer tick-0 rule (e.g. a commit share that depends on the cash left
and the penalty prior), not tried here.

## 6. Decisions

**Sim presets: the tick-0 window stays OFF in every preset (arena, finals, default); nothing changed, tune scores do not
move.** Evidence: on the real engine at the finals' 2 s ticks the window was ~2000 ms in 14 of 16 finals40 runs and the
classic-driver zoo field made tick 0 in 93-95 % of its houses, while the uniform model gives classic houses 53-61 % (and
our fast seat 87 % instead of the engine's 100 %): turning it on in the finals preset would understate everyone's tick-0
contention by ~35 points and change what `tune` rewards, for a factor worth +0.2-0.55 % of score. Use `--tick0-window`
(league/gauntlet) for A/Bs that touch the driver or tick 0. (@andrei/neon-strat told on the card; no preset default changed.)

**Live driver: `--tick0 fast` is the default.** Engine hit 16/16, sim +0.2..+0.55 % with no cell worse, rehearsal
operations checks unchanged (section 7). `--tick0 classic` restores the old path exactly (also the old send order).

**lowCashT0: stays on** (section 5).

## 7. Rehearsal fault checks (`arena/rehearse.py`, 2 s ticks, 40 PLAYING ticks, 20 houses, proxy 50-150 ms RTT)

Faults: kill in the auction + restart, kill in PLAYING, SSE stream cut, a second stream with our key, 30 % HTTP 429 for 8 s.
Same seeds, our bot `--tick0 fast` (sim#7042-7044) vs `--tick0 classic` = main's path (sim#7179-7181).

| check | fast, seeds 1/2/3 | classic, seeds 1/2/3 |
|---|---|---|
| owns_stores, priced_stock, priced_first, clean_exit, room_for_tune | PASS x3 | PASS x3 |
| recovered (5/5 faults, slowest) | PASS: 3.4 / 3.4 / 3.4 s | PASS: 3.4 / 3.3 / 3.5 s |
| no_blind_queue (contracts in faults / calm match) | FAIL: 5/2, 6/2, 2/2 | FAIL: 11/8, 10/6, 7/9 |
| score_gap (faults vs mean of the 2 undisturbed; their drift) | WARN: -4.6 % (0.8 %), -4.4 % (1.1 %), -5.8 % (2.3 %) | PASS: -14.8 % (18.7 %), -6.4 % (14.5 %), +6.8 % (3.9 %) |

- **The fault checks hold with the fast path**: same recovery times, every operations check passes, clean exit.
- `no_blind_queue` fails on both drivers, in the undisturbed matches too. It always fails on the same thing: a top-up
  submitted at tick 3 to a full drill and still QUEUED at tick 5. That is spice's policy (`exactQueueCancel` off: a
  queued contract is kept as an option until it nearly expires or cash runs short; supply.go "keep the option"), not
  the driver. The fast path has fewer violations. This predates the card and is left to the strategy owners.
- `score_gap` is only a WARN, and its threshold is max(3 %, drift between the two undisturbed matches). With the fast path
  the two undisturbed matches agree to 0.8-2.3 %, against 3.9-18.7 % on the classic path, whose tick-0 hit or miss is a
  coin flip that sets how the match goes. The fast arm's -4.4..-5.8 % therefore meets a 3 % bar; classic's faults gaps
  (-14.8, -6.4, +6.8 %) are within its own noise. Restart cost is about the same on both drivers.

## 8. Reproduce

The engine runs and fast rehearsals (sim#7009-7044) ran on 07a9bb8, the sim runs league#7090-7107 on e205928. Both are
before main's #101 was merged into the card and before a phase guard (no fast start from a CLOSED event once PLAYING is
known) and two log fields were added; none of those changes the measured paths. The classic reference rehearsals
(sim#7179-7181) and the windowed lowCashT0 cells (league#7182/7183) ran on 2a056f8, which has all of them. After main's
#97/#100/#105/#106 merged into the card (the fast path now also syncs the product and logs the settings and bid stats like
the classic path), the final commit 4e0aeaf was checked on the engine: sim#7210 finals40-05 and sim#7211 org-20, both
HIT. The first sign was answered 201 / 234 ms after the last close, and the opening-book balance equalled the server's read
in both runs (13,478 and 60,448): `World.AuctionBalance` is exact. Rehearsal seed 4 on 4e0aeaf (sim#7212): every operations check
passed, recovered 5/5 (slowest 3.4 s), clean exit. no_blind_queue failed as before (8 contracts in the faults match, 13
in the calm one: strategy). score_gap was a WARN at -8.3 % against a 0.5 % drift between the undisturbed matches. Over the
4 fast rehearsals the restart cost averaged -5.8 %, against -4.8 % for the 3 classic ones whose own drift was 4-19 %, so
it cannot be told apart from noise. Card #39 (restart cost) is the place to chase it.


```
# engine A/B (2 s ticks, 3 maps x 4 seeds) and the 800 ms cell
lab submit 104 --run sim --cmd "python3 arena/arena.py --opponents zoo:vanilla-gemini-v3,vanilla-opus-v3,vanilla-gemini-v2,vanilla-opus-v2,vanilla-gemini,vanilla-opus,sniper,whale --tick-ms 2000 --round-s 10 --ticks 100" \
  --grid seed=104001..104004 --grid map=bot/maps/suite/finals40-05.zip,bot/maps/suite/finals40-07.zip,bot/maps/suite/org-20.zip --grid tick0=fast,classic --time 30m
# sim A/B of the opening book
lab submit 104 --run league --cmd "python3 arena/gauntlet.py --us spice --baseline spice --games 128 --seed 104200 --rooms whale,sniper,mirror" \
  --grid us_tick0=fast --grid tick0_window=1 --grid ticks=500,400,600 --grid suite=finals40,likely
# lowCashT0 off, and at pen=100 %
lab submit 104 --run league --cmd "python3 arena/gauntlet.py --baseline spice --games 128 --rooms whale,sniper,mirror --set contractCancelPenaltyPercent=100" \
  --grid us=spice@bot/params/lowcash-off.json --grid seed=104400 --grid ticks=500 --grid suite=finals40,likely
# a match's tick-0 timeline from a bot log
python3 arena/botlog.py arena-out/<time>/bots/us-1/*.jsonl
```

