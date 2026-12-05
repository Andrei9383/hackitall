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
- How likely on Sunday: it is one misconfigured host (a VM or laptop with an NTP client stepping a fast clock),
  not two independent observations. If the organizers run the finals on the same machine, expect the same; on a
  proper server, a steady clock. Both must work, and nothing here may cost anything on a steady clock.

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
margin below; in the simulation with lobby Date headers rounds 0-3 land 110-1600 ms before the deadline, never late.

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
  clock (+100 ms safety); a Date bound above the line moves it up. false = Date headers only ever make bids earlier.
- **Unsteady margin** `--clock-unsteady-margin` (default 500 ms): before 3 fresh openings, once the Date bounds
  restarted (in the last 2 min: the server clock moved against ours), bids land 500 ms earlier. Never on a steady clock.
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
  headers; non-step rounds within +-50 ms of the aim: 72/73 with Date headers (worst -72 ms: two late OPENs in a
  row), 75/75 without (worst -32). Step rounds land early: ~+90-130 ms when a Date header caught the step, ~+1.3 s
  when the step came after the last sample (the model never assumes a step it has not seen). Rounds 0-3 with
  lobby Date headers: 0 late (unsteady margin). Old estimator, same simulation: 15-19 late of 36 per seed (worst
  -414..-592 ms).
- Steady clock (0 drift, three offsets, jitter 0-50 ms + 3 % spikes of 300-800 ms): the model never switches on;
  landing margins identical to the old estimator (`TestClockDriftSteadyBitIdentical`).
- Slow drift -4.5 %/s, no steps: 0 late, 26/26 rounds within +-50 ms, with or without Date headers.
- Steady clock, two OPEN events 400 ms late in a row: the model stays off, offset identical to the old one
  (`TestClockDriftTwoLateOpensSteady`; it failed before the unsteady gate on step-only activation).
- Short lobby on the drifting host (`TestClockDriftShortLobby`: 0, 3, 6, 12 s of Date headers before the
  auction, or a restart mid-auction): the first round's bid is late in every seed (no fresh opening yet and the
  Date bounds have not shown the drift); rounds 2-10 never. With 30-60 s of lobby the first round is safe (0/12);
  21 s happened to fail 12/12 (a step inside the lobby hides the drift from the Date bounds).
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

RESULTS_PLACEHOLDER

## 6. Residual risk

- A clock that runs slow and is stepped forward: the model follows the slow drift (tested), but a forward step
  inside a round is invisible until the next opening or Date header: that round can land late by up to the step.
  Nothing in the data shows forward steps.
- **The first round of an auction on the drifting host** rests on Date headers from the lobby (the first OPEN is
  never a clock sample): with under ~30 s of lobby, or after a restart mid-auction, its bid is likely late (as
  before #137). Mitigation: start the bot at least a minute before the auction. Rounds 2-3 rest on the unsteady
  margin and are safe in every simulation.
- Two late OPEN events in a row tilt the line for one round (simulation: one round of 73 off by 72 ms, still
  inside the round thanks to the 50 ms margin).
- Steps inside a round caught by neither a Date header nor an opening make that round's bid ~1.3 s early (safe,
  but a rival bidding later wins it). On the scrimmage host that was 1 round in 3 without Date headers; with Date
  headers (the bot polls REST during the auction), ~+100 ms.

## 7. Runbook paragraph for S8

CLOCK DRIFT (card #137): start the bot at least a minute before the auction (the lobby's Date headers are what
protects the first round on a drifting host). First 3-4 auction rounds: bot.out shows `WARN server clock driftModel=true driftPpm=...
stepMs=...` when the server's clock drifts (the scrimmage host: driftPpm ~45000-50000, stepMs ~1400-1600). The log's
`driver/clock-open` lines have `model` (1 = following the drift), `steps`, `jump`, `restarts`. Nothing to do when
it is on and `python3 arena/auctionstats.py --live ...` shows no late ROUND_EXPIRED. If late misses appear anyway
with model=1: restart with `--clock-drift-margin 150` (lands 100 ms earlier). If bids look early by ~1 s on many
rounds (stepMs in the log far from the real step): `--clock-date-steps=false`. If the model switches on while the
server's clock is known to be steady (no WARN expected, restarts=0 every line), or anything looks wrong:
`--clock-drift=false` = the clock exactly as before #137. The failsafe can be put back to the old rule with
`--set snipeMissWindow=0`.

## Recommended defaults

`--clock-drift=true --clock-drift-margin=50 --clock-date-steps=true --clock-unsteady-margin=500`, spice
`snipeMissWindow: 6` (all already the defaults).
