# Card #137: a drifting, stepped server clock (scrimmage host), and what the bot now does about it

## 1. Measurement (scrimmage exports, ~/Downloads, read as untrusted data)

- Our bot's clock-open samples (round OPEN events: `endsAt - 10 s + broadcast lag - receive time`) and the server
  log's tick gaps tell the same story: the host's clock **gains ~4.7-5.0 % on true time** (~47 ms a second, ~470 ms
  per 10 s round) and is **stepped back ~1.42-1.58 s every ~30 s** (every 3rd round), then gains again: a sawtooth.
  The engine's 2,000 ms tick trigger runs on that clock: gaps of 1,911 / 1,905 ms between ticks on true time, plus one
  short and one long gap every 30 s of server time (the step).
- Opening samples: noise sd ~27 ms, with occasional 70-94 ms late OPEN events (one-off, never two in a row in the
  data). REST round trip median 21 ms (LAN).
- **All five exports (games 1, 4, 5 = "organizers' trial", 12, 15 = scrimmages) come from one database** (game ids
  1 -> 15 and map ids 1 -> 10 are continuous): one server instance. All five show the step signature in the tick
  gaps (step ~1.12-1.20 s in games 1/4/5, ~1.47-1.53 s in 12/15); ROUND_EXPIRED rule lines in server.log: 3, 4, 5, 0, 1.
- Sunday: the organizers' own server hosted the trial and both scrimmages (one database, game ids in one
  sequence), and the finals most likely run on the same infrastructure: **assume the drift will be there**. A
  steady clock must still work (if they move to another machine), and nothing here may cost anything on one.

## 2. The old estimator on the recorded openings (replay of both scrimmage logs)

`TestClockDriftReplayScrims` replays the 24 / 26 recorded openings through the clock and lands one bid per round
(wake-up at `LocalAt(endsAt - lead)`, lead 190 ms, 10 ms one way). Truth: the line between consecutive openings;
on a round whose next opening jumped (a step inside the round) the pre-step line continued (the worst case).
Errors are landing time vs the aim, in ms (negative = later than aimed):

| | non-step rounds | step rounds | late (round 3+) |
|---|---|---|---|
| scrim 1, old (median of 15 samples + Date clamp) | half -448..-491, half +16..+47 | -688..-954 | 15 of 22 |
| scrim 1, drift model | -83..+42 (7/7 within +-50 away from steps; -83 right after one) | -5..+5 | **0 of 20** |
| scrim 2, old | half -379..-533, half -11..+102 | -740..-1040 | 16 of 24 |
| scrim 2, drift model | -70..+87 (6/7 within +-50 away from steps; one 1.5 s early: an unconfirmed jump) | -3..+87 | **0 of 22** |

Why the old one is late: the median of 15 openings sits mid-sawtooth, so in the rounds before a step the estimate is
~0.5-0.9 s behind the server, and a stale Date-header upper bound pulls it lower still; nothing projects the
~470 ms the server gains during the round itself. (The replay's late counts use a 190 ms landing margin; the real
scrimmage bot landed with a larger tail lead, which is why #134 counted fewer real misses: 7 of 23.)
With the drift model, rounds 1-2 can still be late in this replay (no Date headers recorded): round 1 is the first
fresh opening (no pair yet). Live, the lobby's Date headers already show the unsteady clock: see the unsteady
margin below; in the simulation with 42 s or more of lobby Date headers (steps during the lobby, 24 phases) rounds
0-3 land 130-1,400 ms before the deadline, never late (with a short lobby the first round is the known risk, section 6).

## 3. Design (bot/internal/live/clockdrift.go, clock.go; every switch is a flag)

- **Drift model** (`--clock-drift`, default true). Every fresh round opening is a sample (local time, offset). The
  rate is a robust fit over sample pairs 1.5-45 s apart (median of slopes, inliers within 250 ms, refined); segments
  split where a sample jumps off the line by > 250 ms. A jump down (the server stepped back) is confirmed by a second
  sample on the new level, by a Date header, or by matching the known step size; until then the estimate stays on
  the previous (higher) level: the safe side is early. The offset at send time is the newest segment's line
  projected to now: `level(now) + one-way + margin`, and `LocalAt` converts the deadline with the rate, so a bid
  aimed at `endsAt - lead` lands there on the drifting clock.
- **Switches on only when the openings show it**: with an unsteady clock (Date bounds restarted in the last 2 min,
  never happens on a steady one) after 2 agreeing pairs (>= 1 %/s each) or one rising pair >= 2 %/s; otherwise only
  with >= 4 significant pairs (|rate| >= 0.2 %/s and 3 sigma). A step seen only in the openings turns it on only
  on an unsteady clock (two late OPEN events in a row on a steady clock are not a step). Off = the pre-#137
  estimate, bit for bit.
- **Margin** `--clock-drift-margin` (default 50 ms): with the model on, bids land 50 ms earlier than the hidden target.
- **Date steps** `--clock-date-steps` (default true): with the model on, a Date header proving the server is
  already below the line (a step back we have not seen in an opening yet) moves the estimate down to the stepped
  clock, short by `--clock-step-safety` (default 100 ms); a Date bound above the line moves it up. false = Date
  headers only ever make bids earlier.
- **Unsteady margin** `--clock-unsteady-margin` (default 500 ms): before 3 fresh openings, once the Date bounds
  restarted at least once in the last 2 min (the server clock moved against ours), the estimate runs 500 ms ahead
  and never below the newest Date header's own upper bound (the intersection lags a clock that gains: without that
  floor round 0 was late in 1-3 of 24 step phases even after a 60-120 s lobby). Never on a steady clock. One restart,
  not two: waiting for a second one made first rounds late after a short lobby or a restart mid-auction (19 vs 10
  late of 72 rounds 1-3); an NTP step of our own clock costs at most 3 rounds' bids landing early.
- **Failsafe** (spice param `snipeMissWindow`, default 6): `snipeFailsafeN` (2) now counts the ROUND_EXPIRED misses
  among our last 6 snipe-timed bid results; an accepted bid sent before its snipe window (insurance, failsafe,
  flag, early recovery) no longer clears them. Before: any accepted bid reset the consecutive count, so on the
  scrimmage host (late, early-OK, late, ...) the failsafe never fired. `snipeMissWindow: 0` = the old rule.
- Desperate / DNQ fallback bids: they go at once (final store, a rival has bid) or at `endsAt - max(lead, cooldown
  + 600 ms)`, i.e. >= ~1.1 s before the deadline (500 ms cooldown): > 1 s of room with the model (worst replay
  error -83 ms); with the old estimator the replay's worst case (-1.04 s, a step after the bid) came within ~60 ms.
- Log: every opening writes `driver/clock-open` with `model` (1 = drift model on), `driftPpm`, `pairs`, `steps`,
  `step` (ms), `jump`, `pending`, `anch` (1/2 = a Date header moved the line), `restarts`, `offset`, `unc`;
  bot.out gets one WARN `server clock driftModel=true driftPpm=... stepMs=... dateRestarts=...` when it switches.

## 4. Tests

- Synthetic sawtooth (4.5 %/s, -1.4 s step every 31 s, LAN jitter: 6 % of messages 60-90 ms late, else 0-7 ms; 40
  rounds; 6 seeds; lead = 1.5 x 20 + 175). From round 4: **0 late bids in 6 x 36 rounds** with or without Date
  headers; non-step rounds within +-50 ms of the aim: 76/76 with Date headers (worst -14 ms), 75/75 without
  (worst -32). Step rounds land early: by the step safety (+100 ms) and up to ~+180 when a Date header caught the
  step, ~+1.3 s when the step came after the last sample (8 of 216 rounds; the model never assumes a step it has
  not seen). Rounds 0-3 with a minute of lobby Date headers: 0 late (unsteady margin). Old estimator, same
  simulation: 15-19 late of 36 per seed (worst -414..-592 ms).
- Step sizes varying +-80 / +-150 ms around the known one (`TestClockDriftStepSizeVaries`, 12 seeds): 0 late of
  432; rounds whose step a Date header caught land 343 / 340 ms before the deadline on average (min 187 / 121).
- Steady clock (0 drift, three offsets, jitter 0-50 ms + 3 % spikes of 300-800 ms): the model never switches on;
  landing margins identical to the old estimator (`TestClockDriftSteadyBitIdentical`).
- Slow drift -4.5 %/s, no steps: 0 late, 26/26 rounds within +-50 ms, with or without Date headers.
- Steady clock, two OPEN events 400 ms late in a row: the model stays off, offset identical to the old one
  (`TestClockDriftTwoLateOpensSteady`; it failed before the unsteady gate on step-only activation).
- Short lobby on the drifting host (`TestClockDriftShortLobby`: 0, 3, 6, 12 s of Date headers before the
  auction, or a restart mid-auction): the first round's bid is late in every seed (no fresh opening yet and the
  Date bounds have not shown the drift); rounds 2-10 never.
- Steps during the lobby too, 24 step phases (`TestClockDriftLobbySteps`, 60 and 90 s of lobby): rounds 0-5 never
  late (4 late without the Date upper-bound floor). Sweep: round 0 late in 0/24 phases from 42 s of lobby
  (2/24 at 36 s, 4/24 at 15 s, 8/24 at 6 s, 12/24 after a restart mid-auction).
- The two recorded scrimmage auctions: table above (`TestClockDriftReplayScrims`).
- Failsafe: `TestSnipeMissWindow`, `TestSnipeMarked`; the old rule still passes `TestAuctionRTTAndSnipeFailsafe`
  with `snipeMissWindow: 0`. `go test ./...` green.

## 5. Real engine: the sawtooth rehearsal

`arena/rehearse.py --clock-saw 0.045:30` puts the drifting host's clock in front of our bot (the proxy only): the
SSE events' `endsAtEpochMs` become `H(open) + 10 s`, Date headers read `H(now)`, and a bid arriving once `H` reached
the shown endsAt is answered `409 ROUND_EXPIRED` by the proxy, as the host would. `H(E) = E + base + 0.045 x ((E -
e0) mod 30 s)`: a 1.35 s step back every 30 s, phase and base by seed. Each bid is logged with its true margin on
the host clock (`saw_bids.json`, `saw_*` metrics: p10/p50/p90/min of bids aimed at the deadline, `host_late`).
Limits: (a) only a clock that runs fast can be emulated (the real engine closes at its own deadline; on a round
with a step inside, the host would close later than the real engine: such bids are counted apart as
`host_ok_refused`); (b) rivals are not proxied, so they keep the last ~430 ms the emulated host takes from us:
auction outcomes are biased against us in both variants alike; the timing numbers are what this measures.
(Why not "shown endsAt = real close + offset at closing": a client projecting the drift from the openings would
then see openings that do not move with the clock it measures; the emulation must stamp endsAt at the opening, as
the engine does.)

Runs: 6 seeds x 2 matches (no faults: `--faults none`, plus the calm match), 20 houses, the 40-store finals map,
10 s rounds, proxy 25-75 ms one way; old = main before #137 (e2e3f1a, `--bot-ref`), new = card/137 (7a60554 for
seeds 1-3, 4378a82 with per-bid detail for seeds 5-7; both with the old 100 ms step safety). Lab runs #8996-9001,
#9066-9071; steady control #9075/#9076.

| sawtooth 4.5 %/s, 1.35 s step / 30 s | old | new |
|---|---|---|
| bids aimed at the deadline | 55 | 49 |
| refused as late by the emulated host | **17 (31 %)** | **1 (2 %)** (seed 2, -196 ms; run without per-bid detail) |
| clock error at send (estimate - host clock) | -467..+759 (p10 -320, p50 -128, p90 +353) | +6..+185 (p10 +30, p50 +54, p90 +148) |
| ROUND_EXPIRED/closed seen by the bot | 23 | 9 |
| of which emulation artifacts (on time for the host) | 5-6 | 8 |
| stores at the end (cap 2) / rank 1 | 2 in 12/12 / 10 of 12 | 2 in 12/12 / 10 of 12 |
| net worth, paired new - old per match | | +6.8k (95 % CI -11k..+25k, n = 12): no measurable outcome change |

No DNQ in any match (our cap of 2 stores was always filled; rivals are not proxied, see limits). The new clock's
error at send: +25..+68 ms on rounds without a step (the 50 ms drift margin), +131..+185 on rounds whose step a
Date header caught (margin + the 100 ms step safety, the default). Steady control (constant +-300 ms offset, `--clock-saw
0:30`): new bot drift model off in every round, 0 Date restarts, clock error -31..+6 ms, bids land 136-230 ms
before the deadline, 0 expired; old bot -19..-3 ms, 0 expired. (rehearsal_pass=0 in all runs comes from the
`no_blind_queue` strategy check, unrelated to the clock and failing for both bots.)

**Landing margin, per component** (margin = spice's lead - one-way trip + clock error):

| | spice lead | one way | clock error | landing |
|---|---|---|---|---|
| steady control #9075 | ~258 (1.5 x 55 + 175; broadcast jitter ~50 ms: no tail widening) | ~50 | -31..+6 | 136-230 |
| sawtooth #9066/9068/9070, no step | ~490 (snipe tail: broadcast jitter at its 400 ms cap) | ~50 | +25..+68 | 457-516 |
| same, step caught by a Date header | ~490 | ~50 | +131..+185 | 567-664 |

The extra ~230 ms of lead in the sawtooth runs is an emulation artifact, not a clock margin: the real engine polls
on true time while the bot's clock (rightly) runs at the host's rate, so the auction broadcasts' phases drift ~11 ms
per 250 ms poll in the bot's time and spice's broadcast-jitter estimate saturates (snipeTail). Unit check, same
broadcasts: bot clock at the poll grid's rate: jitter 50 ms, lead 258 ms; at 1.045x: jitter 400 ms, lead 490 ms.
On the real host the engine's scheduler runs on the host clock (tick gaps of 1,905-1,911 ms = 2,000 / 1.047), so
the new bot sees steady phases. Expected landing there (LAN, one way ~10 ms): ~225-230 ms before the deadline on
rounds without a step (after the last broadcast poll at -250 ms: hidden), ~330 ms in rounds whose step a Date
header caught (step safety 100 ms), ~1.5 s in the ~3 % of rounds where a step falls between the warm-up GET and the
bid. (The old bot on the real host had the opposite: its clock ran at true rate against the host's poll grid, its
tail lead saturated at ~490 ms, which hid part of its clock error: one reason the scrimmages saw 7 late of 23
rather than the replay's count at a 190 ms lead.)

**The clock's margins, cost vs benefit** (simulation, 12 seeds x 36 rounds, step sizes 1,450 +-80 / +-150 ms):

| margin | applied | landing | late |
|---|---|---|---|
| drift margin 50 ms (`--clock-drift-margin`) | every round with the model on | ~225 ms (inside the hidden window) | covers model errors up to -83 ms (replay) |
| **step safety 100 ms (default)** | rounds whose step a Date header caught (~1 in 3) | mean 343, min 187 / 121 | 0 |
| step safety 50 ms | same | mean 294, min 136 / 71 | 0 |
| step safety 0 | same | mean 244, min 86 / 20 | 0 (20 ms from late at +-150) |
| unsteady margin 500 ms + Date upper-bound floor | first 3 rounds, only once Date bounds restarted | 130-1,400 ms | 0 from 42 s of lobby |

Step safety stays at 100 ms, the value measured on the real engine (+131..+185 ms clock error in caught step
rounds, 0 late): at 50 and at 100 ms the step rounds' bids land before the last broadcast poll at -250 ms (visible
either way), so 50 buys no hiding and is unmeasured on the real engine; 100 keeps 120+ ms of room at twice the
step spread seen on the host. The flag stays (`--clock-step-safety`).

## 6. Residual risk

- A clock that runs slow and is stepped forward: the model follows the slow drift (tested), but a forward step
  inside a round is invisible until the next opening or Date header: that round can land late by up to the step.
  Nothing in the data shows forward steps.
- **The first round of an auction on the drifting host** rests on Date headers from the lobby (the first OPEN is
  never a clock sample): with under ~40 s of lobby, or after a restart mid-auction, its bid can be late (as
  before #137). Mitigation: start the bot at least 60 s before the auction (0 late in 24 step phases from 42 s).
  Rounds 1-3 then rest on the unsteady margin and the Date upper bound, and are safe in every simulation.
- Two late OPEN events in a row on the drifting host tilt the line for one round (seen once in simulation: -72 ms,
  still inside the round thanks to the 50 ms margin); two >= 250 ms late in a row would read as a step there.
- Steps inside a round caught by neither a Date header nor an opening make that round's bid ~1.3 s early (safe,
  but visible to rivals at the last broadcast poll). Without Date headers that would be 1 round in 3; with them (the
  warm-up GET 600 ms before each bid) those rounds land ~+100-180 ms early, and only a step between the warm-up and
  the bid (~3 % of rounds in simulation) still costs ~1.3 s.

## 6b. Card #149: fail early (review of #137 by another model, every claim tested)

Rule for Sunday: a residual clock error may make a bid early (up to ~1 s in about 1 round in 3), never late. One flag
undoes it: `--clock-fail-early=false` = the clock as #137 left it (three fixes stay, as they only act where #137 was
wrong: openings < 500 ms apart merged, rate clamped to +-25 %/s, every unconfirmed jump walked back).

**Step sizes, re-measured** (server.log tick gaps, untrusted data, `python3 -I`): game 1 1.01-1.20 s (median 1.13),
game 4 1.13-1.21 (1.16; one 1.70 outlier), game 5 1.20-1.30 (1.23), game 12 1.43-1.54 (1.47), game 15 1.49-1.61
(1.55); period 30-32 s. The step is the drift accumulated over a period (the host is pulled back to true time;
3.6-5.0 %/s by game). Within a game consecutive steps differ by sd 26-39 ms (game 1: 99, 1 s ticks are noisier).

**Scenario suite** (`TestClockScenarios`: 30 rounds, 12 seeds, a minute of lobby with steps in it; late = the
clock's own part of the landing <= 0; sealed bids aim 175 ms + 1.5 x one-way, DNQ-safety bids 1,100 ms):

| scenario | #137 late (of 360) | #149 late | DNQ bids late #137 / #149 |
|---|---|---|---|
| scrim 4.5 %/s 1.45 s / 31 s; trial 3.7 %/s 1.15 s; steps +-150 ms | 0 / 0 / 0 | 0 / 0 / 0 | 0 / 0 |
| steps 1.45 then 1.10 s; alternating 1.45 / 1.05; 1.45 then 1.80 | 10 / 10 / 16 | 0 / 0 / 0 | 0 / 0 |
| drift stops at 150 s (frozen / set back) | 17 / 17 | 0 / 0 | 0 / 0 |
| step every round (0.45 s / 10 s); every 2 rounds (0.9 s / 20 s, from round 2) | 6 / 109 | 0 / 3 | 0 / 0 |
| 1.5 %/s (from round 3); 7 %/s (from round 1) | 5 / 0 | 0 / 0 | 0 / 0 |
| scrim + 5 % of events 250-300 ms late | 9 | 1 | 0 / 0 |
| steady (+-250-300 ms jitter) | 0 | 0 | 0 / 0 |
| slow clock -4.5 %/s stepped forward (residual) | 114 | 116 | 6 / 6 |

**Claims, verdicts, fixes** (failing test first; each fix has a switch in `live.Clock`, all off with the flag):
1. *Date-caught step back = old line - known step*: late when the step is smaller than the known one or the drift
   stopped (the line was high, not stepped). Confirmed (rows 2-3). Now the line goes to that header's upper bound
   (the truth is at most there) and every later upper bound below tightens it (`StepKnown` = before). Cost: rounds
   whose step a Date header caught land mean 441-479 ms before the deadline (min 255-318) instead of 340; visible
   to rivals either way (the last broadcast poll is at -250 ms).
2. *Forward jump anchored at the lower bound*: confirmed; now the upper bound (`DateRaiseLo` = before). A forward
   step after the last Date header stays invisible (last row): no export shows a forward step.
3. *Step every round / every 2 rounds*: confirmed. Rate search over every pair: of the lines carrying >= 40 % of
   the pairs, the steepest (a falling rate also needs two adjacent agreeing pairs); a Date floor (never below the
   newest header's upper bound) for as long as the clock is unsteady and the model off; watchdog every 3,137 ms
   instead of 3 s (sweeps the Date phase; at 3 s every header sampled one phase and missed a drift inside a second).
   The 3 left: one seed whose 20 s step period aliases with the Date samples (rounds 3-7).
4. *Two late OPENs (300, then 600 ms)*: confirmed (only one unconfirmed jump was walked back): all are now
   (`TestClockTwoWorseningLateOpens`). A single opening after a step is floored at the line before the step less
   the known step (the 250-300 ms jitter row; the 1 left: the game's first step measured from a 251 ms late OPEN).
5. *Steady-clock gate*: our NTP slew in a long lobby did make the bounds restart; restarts now count only beyond
   10 ms + 0.5 ms per second of the bounds' age (smaller ones when 4 fall in 2 min): `TestClockSteadySlewBitIdentical`
   (+-200 / 500 ppm, 5 min lobby: model off, 0 counted restarts, bids never later than before #137). Correlated
   jitter can still switch the model on with 4 significant pairs: only with a rising line (earlier bids), not
   changed. ZONE_PARALLEL exists in the engine: openings < 500 ms apart are one sample (`TestClockParallelOpenings`).
   Rate clamped to +-25 %/s (`LocalAt` divides by 1 + rate).
6. *Found while testing*: an opening above the Date intersection (impossible on a steady clock beyond the one-way
   error) shows the intersection is stale: started over (counted as unsteady when > 250 ms). A model on for a
   confirmed step at rate 0 (rate not yet significant) put a flat line under a gaining clock: such a provisional
   model is now never later than the model-off estimate.
7. *Failsafe*: a snipe refused with BID_TOO_LOW arrived on time (the engine checks the deadline first): now counted
   as on time. A late non-snipe bid still counts as a miss (kept: it only widens the lead). Window 6 kept: the host's
   1-in-3 late rounds keep 2 misses in every window of 6; a window of 4 would switch the failsafe on and off.

**Cost**: mean landing lead (sealed bids, 12 seeds x 30 rounds) on the scrim clock 447 ms vs 319 with #137, trial
clock 464 vs 363, scrim + jitter 473 vs 332; steady clock 184 = 184 (unchanged). The difference is the step rounds
that now land at a Date upper bound, plus the Date floor in the first rounds.

**DNQ path**: at a 1,100 ms lead no bid is late in any scenario except forward steps (6 of 360, as #137); an
unobservable forward step of more than the lead after the last Date header is the only way left.

**Real engine** (`rehearse.py --clock-saw 0.045:30 --faults none`, 6 seeds x 2 matches; new = card/149 60f5115
(bot code = the final commit's), main = b4f4467; sim#9415-9426):

| | #149 | main |
|---|---|---|
| sealed bids late on the host clock | 0 / 36 | 0 / 41 |
| ROUND_EXPIRED seen (all on time for the host: the real engine closed first, emulation artifacts) | 4 | 7 |
| stores won / DNQ | 24 / 24, 0 DNQ | 24 / 24, 0 DNQ |
| landing lead (ms before endsAt, host clock), median: rounds without a step | 454 (n 18) | 470 (n 18) |
| ... a step before the round's opening (caught by the opening) | 431 (n 11) | 462 (n 15) |
| ... a step inside the round, caught by a Date header before the bid | 760 (n 6) | 577 (n 7) |
| ... a step inside the round, not caught before the bid | 1121 (n 1) | 518 (n 1) |
| bids landing inside 250 ms (after the last broadcast poll) | 4 / 36 | 4 / 41 |
| paired net worth, 2 matches per seed (t interval) | +15.1k [-1.1k, +31.2k] | |

The landing in this rehearsal is ~470 ms, not ~230, in both arms: the proxy adds ~100 ms of round trip (the hidden
snipe lead grows with it). Rounds without a step land as with main; the earlier landings are the step rounds: a step
inside the round that a Date header caught lands at that header's upper bound (median 760 vs 577 ms: #137 took the
line less the known step plus 100 ms, which is late when the step is smaller than the known one). The clock's state
logged with each bid (sim#9521-9527, `src`) shows it: 15 of 15 bids anchored by a Date-caught step are in rounds whose
deadline moved by a step, 17 of 17 bids in rounds without one rode the line (src 1, clock error ~50 ms). The same
diagnosis found a second, smaller cause, fixed in 1ba2efe: a Date header slightly above the line lifted it to the
header's upper bound (up to ~1 s above the truth); now to its lower bound, as #137, and only a forward jump of more
than 250 ms goes to the upper bound (`TestClockOpenBiasNoEarlyShift`: OPEN events 80 ms late, rounds without a step
150 vs 147 ms with #137, all inside 250 ms; before the fix 182 ms, 94 %).
Final commit on the real engine (1ba2efe, seeds 2/7/8 x 2, sim#9629-9631): 0/20 late, stores 12/12, landing median
477 ms without a step, 458 after a step at the opening, 625 with a Date-caught step inside the round. Narrower option
`--clock-revert step-known` (sim#9633-9637, same seeds): 0/21 late, Date-caught step rounds 570 ms (clock error 135
vs 245 ms), others unchanged: it buys ~55 ms in ~1 round in 5, at the price of the late bids of rows 2-3 when the
step size changes. Recommendation: ship the default; keep step-known as the runbook switch.
Steady control
(`--clock-saw 0:30`, 3 seeds x 2 matches, sim#9427-9437): model off, 0 restarts, 0 late (0/15 vs 0/13), no
ROUND_EXPIRED, 12/12 stores both, clock error -8 vs -6 ms, landing median 207 vs 205, inside 250 ms 13/15 vs 11/13;
net worth -16.6k [-46.8k, +13.5k]. Neither net worth difference is a signal: the two matches of one bot in one run
differ by 10.8k (median, max 27k), and on a steady clock the clock path is the old one (the 3137 ms watchdog
changes the request timing, so the matches diverge). 1.15 s steps (0.0383:30, seed 1, sim#9351 vs 9353): 0 late in both.

In simulation (`TestClockScenarios`, 12 seeds x 30 rounds, scrim clock) the shift is only where it should be:
rounds without a step 237 vs 232 ms (97 % vs 100 % inside 250 ms), after a step caught at the opening 233 vs 226,
step inside the round 782 vs 402 (the Date upper bound instead of line - known step: `--clock-revert step-known`
gives back 402, and the late bids of rows 2-3), rounds 0-2 772 vs 624 (the Date floor while unsteady:
`--clock-revert unsteady-floor`).

**Tests that could flake** (scout: internal/live failed once under load in #139's run, not reproduced): every
internal/live test with a wall-clock limit now has >= 200 ms of slack (the simulated delays are larger, so the
blocking each test guards against still fails it): TestSuppliersAsync (60 -> 200 ms, delay 150 -> 400),
TestTwoPhaseDispatch (250 -> 400, writes 60 -> 100 ms), TestTick0Parallel / TestRefreshParallelStartup (4 round trips
of 100 ms), TestBidOnTimeDuringSlowReads (-50..120 -> -250..350 ms; a held loop is >= 500 ms late),
TestPollForPlayingAsync and the watchdog test (100 -> 300 ms, reads 600 ms), TestFastTick0SignsBeforeReads (100 ->
250, 250 -> 350 ms). Not reproduced before or after: 30 runs under 12 busy loops on 8 cores, 3 runs at GOMAXPROCS=1,
2 runs with -race, 4000 runs of the Date-phase tests: all pass. (The 10-minute timeout of one local -count=5 -cpu
1,2,8 run was the run's length next to a busy-loop job: 3 runs at GOMAXPROCS=1 take 148 s; no test hangs.)

**no_blind_queue** (the rehearsal's only failing gate, every run): not clock-related and not #149's. It fails the
same with no clock proxy (sim#9066/9067, #137's bots), on a steady clock (9075), on main 4eebb64 (9352/9353) and
b4f4467 (9416-9426), and on 43bcb49, which predates #104's tick-0 book (card #117: 6/6). The offending contracts are
signed at tick 3-4, not at tick 0: e.g. sim#9415 "contract 96 (Juniper Supply Cooperative, submitted tick 3) still
QUEUED at tick 5 after 1 strategy calls that saw it queued, no cancel tried"; the gate expects every contract the bot
saw queued at a tick call to be cancelled or filled by then (rehearse.py line 24). Card #117 has it (spice keeps
queued contracts on purpose).

## 7. Runbook paragraph for S8

CLOCK DRIFT (#137/#149): the organizers' server (trial + both scrims) gains 3.6-5 %/s and steps back 1.1-1.6 s every
~31 s: assume it on Sunday. Start the bot >= 60 s before the auction opens (the lobby's Date headers protect round 1).
By round 4 bot.out shows `WARN server clock driftModel=true driftPpm=36000-50000 stepMs=1100-1600 dateRestarts>0`,
clock-open lines model=1: nothing to do (~1 round in 3 bids ~0.5 s early: by design). No WARN and restarts=0: steady
clock, model off, nothing to do. WARN with dateRestarts=0 (model on a steady clock): `--clock-drift=false`. Bids
>1 s early in most rounds with model=1: `--clock-fail-early=false` (#137's clock: later in step rounds, can be late).
Late ROUND_EXPIRED with model=1: `--clock-drift-margin 150`. Each bid line in events.jsonl carries the clock's
state (`clock.src`: 1 = the drift line, 3 = a step caught by a Date header, 4/5 = a floor): step rounds (src 3) land
~0.5-1 s early by design; if that costs more than a rare late bid would: `--clock-revert step-known` (#137's step
rounds, late when the step size changes). Old failsafe: `--set snipeMissWindow=0`.

## Recommended defaults

`--clock-drift=true --clock-fail-early=true --clock-drift-margin=50 --clock-date-steps=true
--clock-unsteady-margin=500` (`--clock-step-safety` only matters with `--clock-fail-early=false`), spice `snipeMissWindow: 6` (all already the defaults). The spice change is 6 lines in
auction.go, 2 in spice.go, 4 in params.go plus snipemiss.go, in its own commit (e84eb49), so it can be dropped
alone if it collides with #131/#135.
