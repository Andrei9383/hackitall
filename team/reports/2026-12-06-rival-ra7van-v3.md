# Rival team "Ra7van" v3: main 4fa67f4 and branch fix-meci15 62ad816, ported to the zoo (card #144)

Zoo names:
- `ra7van-v3`: their main 4fa67f4 (2026-12-05 20:45Z) with its default config (configs/safe_new.json = {}).
- `ra7van-v3-fix`: plus branch fix-meci15 62ad816 (22:10Z) with configs/fix_all.json. These are their fixes after
  scrimmage game 15 (strategie/06_ANALIZA_MECI15.md). Its section 6 is a to-do list for Sunday, so this is the likely
  Sunday bot.

`ra7van`, `ra7van-v2*`, `ra7van-trial` and `ra7van-scrim` (#143) are unchanged: league output on main vs card/144 is
byte-identical (12 games, seed 4401), and the ra7van-v2 rows below repeat #118's numbers. Code:
bot/internal/zoo/ra7van/v3.go plus hooks in auction.go, pricing.go and supply.go. All of it is Params fields, off by
default.

## TL;DR

- **ra7van-v3-fix is the most expensive Ra7van for spice.** It costs more than v2 in 8 of 10 cells, a mean of
  **−3.6 %** against −2.7 % for v2 (v3: −2.9 %). Highlights:
  - one copy, finals40: −4.0 % [−6.5, −1.4];
  - four copies, finals40: −6.5 % [−9.3, −3.7];
  - four copies, likely: −9.0 % [−12.0, −6.0].
- As a house it is the strongest Ra7van so far: rank 4.4-5.6 with one copy and the map visible.
- With the map hidden it no longer ends up with one store: 1.95-1.98 stores against 1.52-1.76 for v2, rank 8.5-10.4
  against 12.3-12.4. That is the big-store budget (one 2-zone or top store, then a cheap one).
- ra7van-v3 (main, without the fix branch) sits between them. Its main change in practice is timing:
  - a learned send lead: snipes land about 90 ms before the deadline, against 310 ms before for v2;
  - bargain bids on stores its patience rule used to skip.
- **Tune rooms: the `ra7van` mix now uses `ra7van-v3-fix:2`** instead of `ra7van-v2:2` (bot/cmd/tune/rooms.go).
  Finals tune scores shift again.
- Audit: clean. The bot talks only to `--server`. New tools (launcher, recorder, watch.py, rivals.py, campaign.py)
  reach only the game server or their own scripts. None of them is ported.

## 1. Lab cells (spice's paired total-score change vs control; the Ra7van house's own numbers)

`team/reports/rival-v3/bench.py` via `team/reports/rival-ra7van-v3/cell.sh`, 128 games per room, the #102 seeds,
finals preset, map visible unless stated. Lab runs #9009-9016.

| cell | ra7van-v2 | ra7van-v3 | ra7van-v3-fix | house rank v2 / v3 / fix | paid v2 / v3 / fix |
|---|---|---|---|---|---|
| finals40, 1 copy, T500 | −1.7 % [−3.7, +0.4] | −2.7 % [−5.0, −0.3] | **−4.0 % [−6.5, −1.4]** | 5.51 / 6.01 / 4.41 | 64.2 / 62.0 / 68.6 k |
| likely, 1 copy, T500 | −2.5 % [−5.2, +0.2] | −1.6 % [−4.3, +1.2] | −0.8 % [−3.3, +1.8] | 6.14 / 6.89 / 5.34 | 68.4 / 67.5 / 67.3 k |
| finals40, 4 copies, T500 | −4.2 % [−7.0, −1.5] | −3.9 % [−6.5, −1.3] | **−6.5 % [−9.3, −3.7]** | 7.11 / 7.24 / 6.83 | 64.7 / 63.8 / 66.6 k |
| likely, 4 copies, T500 | −8.4 % [−11.6, −5.2] | −9.6 % [−13.1, −6.1] | −9.0 % [−12.0, −6.0] | 6.95 / 7.23 / 7.05 | 68.7 / 67.3 / 54.8 k |
| finals40, 1 copy, T400 | −3.5 % [−5.5, −1.4] | −2.8 % [−5.4, −0.1] | −3.6 % [−5.9, −1.2] | 5.42 / 6.77 / 5.18 | |
| finals40, 1 copy, T600 | −3.8 % [−6.2, −1.4] | −2.6 % [−5.5, +0.2] | −2.8 % [−5.4, −0.2] | 4.87 / 5.91 / 4.77 | |
| likely, 1 copy, T400 | −2.7 % [−5.2, −0.2] | −1.6 % [−4.9, +1.7] | −3.9 % [−6.9, −1.0] | 6.11 / 7.21 / 5.62 | |
| likely, 1 copy, T600 | −2.6 % [−5.2, +0.0] | −1.3 % [−4.9, +2.2] | −3.6 % [−6.8, −0.3] | 5.41 / 6.62 / 5.11 | |
| finals40, 1 copy, T500, map hidden | +0.1 % [−2.0, +2.2] | −1.5 % [−4.4, +1.4] | −2.4 % [−5.3, +0.6] | 12.42 / 11.96 / 8.51 | 66.1 / 65.9 / 79.1 k |
| likely, 1 copy, T500, map hidden | +2.0 % [−0.2, +4.3] | −1.4 % [−3.4, +0.5] | +0.6 % [−2.2, +3.4] | 12.29 / 11.45 / 10.35 | 70.1 / 69.6 / 84.0 k |
| **mean of the 10 cells** | **−2.7 %** | **−2.9 %** | **−3.6 %** | | |

## 2. What changed

**main, 4847a8f → 4fa67f4 (9 commits).** Default config = safe_new.json = {}. Effective changes, all ported:
- clock_sync_v2: server offset = lower envelope of a short linear fit of (receive, server) samples, reset on a jump.
- adaptive_margin: send lead = srtt + rttvar + reserve, RFC 6298 style. The reserve doubles after a late bid. The lead
  is clamped to [60 ms, 4 polls], and before the first bid sample it is at least RTT + 260 ms. Port: the measured bid
  round trip (result time − send time) feeds the estimator, as their perf_counter timing does. A constant RTT gave
  ra7van-v3 a 15 % DNQ rate on 20-120 ms links.
- bargain_bids: holding no store, a store the patience rule skips (ratio ≥ 0.4) gets minBid. At the deadline it bids
  high + 1, up to 0.35 × the normal cap × ratio.
- opening_cash_floor_duration 6: a cash-limited opening shortens contracts down to 6 ticks.
- price_hold_ticks 0.5: the price is held only if the MPC gain is under half a tick's profit. The old relative rule
  froze prices for most of the game.

Off by default and not ported: adaptive_budget (their 6 Dec test: spent 84-88 k for a lower score), two_shot,
rating_floor (priced 29-34 instead of ~43), multizone_priority (game 15 ran with 1.0 from the command line; fix_all
does not set it).

**fix-meci15, 4 commits on top (fix_all.json), all ported:**
- clock_drift_v3: only an upward jump (server clock stepped back) restarts the fit, so the drift is learned. The send
  time comes earlier by the drift uncertainty: 10 %/ms of elapsed time while the drift is unknown, 0.5 % once
  learned. A missed snipe doubles the reserve.
- amount_v2: the bid is the visible high × (1 + m), never below high + 1 and never above the cap:
  - m is the 90th percentile of the late raises it observed, with a prior of 0.25 before 8 rounds;
  - must-win and top-decile stores get 2 × m and a floor of 0.3 × cap on empty rounds.
  This replaces "expected rival + 1", which their logs show bid the whole cap every time.
- reserve_v2: the working capital is 6 ticks of realistic demand per store, at most 20 % of starting cash (was 35 %).
- big_store_budget: until it owns a top store (2+ zones or crowd percentile ≥ 0.8), a top store may take 85 % of
  free cash. Cheap stores leave room for the expected top-store price (median of the observed ones, prior 55 % of
  starting cash). Arbitrage never discounts a top store.
- rating_contest: in crowded zones (≥ 2 rivals) it prices 3 % under the zone average in the first 40 % of the game,
  and never above the average while a rival is rated higher.
- Not ported: sse_refresh (transport) and friendly_teams (their own practice games).
- Cross-game memory starts empty, as in one simulated game: late_jumps, big_prices, clock_slope.

## 3. Intel from their analyses (strategie/05, 06)

- They read the full host dumps of scrimmage games 12 and 15. In their game-12 table **our decoy "Yolooo 1"** is
  "fixed steps": 6,000, then +6,000 up to ~21,000, 4-9 s before the end, a fixed price of 31 all game, rating 5 by
  tick 420. tools/rivals.py imitates the bidding styles they saw (escalator, climber, fixed, sniper, valuer) and
  tests against them.
- They saw the same server-clock sawtooth we did (~5 % fast, stepped back ~1.5 s every ~30 s; cf. announcement
  #405). In game 15 they lost 2 of 3 snipes to it, and the fix branch addresses that. Expect Ra7van to snipe on time
  on Sunday, about 60-130 ms before the deadline. That is later than spice's T−175 ms bid, so spice gets no reply
  after their bid.
- Their lesson from game 15: "one big store (2 zones) bought even dear (44-83 k) + rating invested early in
  contested zones". Every top-6 house had a 2-zone store. Expect them to compete hard for 2-zone stores.

## 4. Safety audit

Diffs read through `gh api` only (4847a8f...main, main...fix-meci15):
- Bot code: requests to the given server only. It now uses a dedicated keep-alive session for bids. Env reads:
  SPICEBOT_FAKE_LATENCY and SPICE_CLOCK_SKEW, both test hooks.
- Tools:
  - launch_multi.py starts their recorder.py with SPICE_API_KEY;
  - watch.py polls /game/state and /leaderboard on `--server` with a key from their keys file;
  - campaign.py runs their own match.py/verify.py as subprocesses;
  - ping.py and replay_clock.py are local.
- Nothing phones home. Recordings (zip) were not opened. Nothing outside the strategy logic was ported. The original
  was not run (no fidelity match for v3; #124's method applies if needed).
