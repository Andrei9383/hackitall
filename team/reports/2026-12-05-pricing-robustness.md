# Pricing robustness (card #83): engine rating-scale defaults (B5) and demand learning (B4)

Card #83 came from the 2026-12-05 web research (`lab library show research/2026-12-05-web-research.md`, B4 and B5).
This report checks each claim against the engine code and simulator data before building anything on it.
Seeds 83000-83999 only (developed on 83000-83499). Scripts: `team/reports/c83/` (`diag_league.py`,
`gauntlet_set.py`, `paired_league.py`). All measurements ran on the lab.

## B5: which rating scales a new game uses

**Claim:** the DB changelog (0.03 / 0.125) and GameProperties.java (0.02 / 0.05) disagree, so it is unclear which
values a new game uses. **Verdict: the mismatch is real but has no effect. Every creation path uses 0.02 / 0.05.**

Evidence (paths under `spicerush/game-server/src/main/`):

- There is exactly one way to create a game: `POST /admin/game/init` (`java/.../api/AdminController.java:118-122`)
  → `GameService.initGame` (`java/.../service/GameService.java:380-408`, the only `new Game()` in the code base).
  `PUT /admin/game/{id}` (`updateDraftGame`, `GameService.java:633-656`) edits a DRAFT. Both call `applyGameParams`
  (`GameService.java:858-880`). A null field there falls back to `defaultProps` (GameProperties). Lines 871-872 do
  this for `fulfillmentRewardScale` and `stockoutPenaltyScale`.
- GameProperties sets `fulfillmentRewardScale = 0.02` and `stockoutPenaltyScale = 0.05` (`java/.../config/GameProperties.java:62,65`).
  `application.yml` and `application-local.yml` have no `game:` section, so nothing overrides these defaults. Only an
  environment variable on the organizers' host could (Spring relaxed binding, e.g. `GAME_STOCKOUT_PENALTY_SCALE`).
  Nothing in the repo or the slides suggests one.
- The admin dashboard (Game Management) fills its form from `resources/static/admin/game-configuration.js:31-32`
  (0.02 / 0.05). The inputs in `game-management.html:311,318` also show 0.02 / 0.05. The form sends these values
  explicitly, unless the organizer types other numbers. The Player Console's "Start default game" uses the
  server defaults (`spicerush/README.md:100-107` lists 0.02 / 0.05).
- The Liquibase defaults (`resources/db/changelog/changes/016-game-params.xml:22-23`, 0.03 / 0.125) are SQL column
  defaults. They only fill rows that already existed when changeset 016 ran. Hibernate inserts every mapped
  column of `Game` (primitive `double` fields, `domain/Game.java:71-75`, no `@DynamicInsert`), so a new row never
  gets the column default. The same pattern explains two other mismatches that also have no effect:
  `max_contract_duration_fraction` (DB 1.0 vs properties 0.1) and `player_supplier_associations_visibility`
  (DB true vs properties false).
- The tick uses the game's own stored values (`SimulationEngine.java:513-514`).

So on Sunday the scales are 0.02 / 0.05, unless the organizers deliberately type other values. They can type any
values, so robustness still matters. That is measured below.

**What spice does with the scales (check b).** spice uses constants for every hidden setting:
`core.DefFulfillReward` / `DefStockoutPenalty` / `DefRatingDeltaScale` / `DefFulfillmentTarget` (`bot/internal/core/rules.go:10-22`),
read through `model.fulfillReward()`, `stockoutPen()` and `ratingDeltaScale()` (`bot/internal/spice/world.go:38-56`). Scale
calibration from public ratings exists (`calibrateScales`, `world.go`), but only under `PublicCalibrate`, which
is off since #59. #59 turned it off because the flag also enables the rival-price inference that cost 10-22k.
The fulfillment target 0.8 and the price-term scale 0.05 are never calibrated. The demand line (dpc, R) *is*
calibrated from our own sales (`model.addSample`). The defaults k = 3 and dpc = 1.5 serve only as the prior and
as the "default line" of the no-sale rescue.

**Simulator (check a).** `bot/internal/sim` takes every setting from `core.GameConfig` (default = GameProperties
values). `league --set name=value` overrides any of them. `--scenarios` (mapgen `ScenarioFamily`) changes the
hidden settings only in the "shifted" family, a quarter of the games: dpc 0.8-2.2, k 2-4, reward 0.01-0.04,
penalty 0.02-0.10 (0.125 lies outside this range), rating-delta scale 0.02-0.10, start rating 2.5-3.5.

RESULTS_B5

## B4: demand learning

**Claims:** (1) spice treats stock-capped ticks as full observations, which biases R and dpc down; (2) it probes
with a fixed ±ProbeSpread; (3) this causes the 50-400 tick store freezes of insight #20.

- (1) **Wrong.** `model.observe` (`bot/internal/spice/model.go`) sets `limited := stock == 0`. Only ticks with stock
  left over go into the demand-line fit (`if !limited && custTotal > 0 { m.addSample(...) }`). A stock-capped
  tick is used as a lower bound and can only *raise* dpc (`floor := sold / cust / (1 - p/R); if floor > m.dpc`).
  This is the censored-observation treatment the card asks for, and it is already in place. The engine's demand
  is deterministic: `willing = round(round(customers x dpc) x max(0, 1 - p / (k x wholesale)))`, with no random
  term anywhere in `SimulationEngine.java:390-436`. So two clean ticks at different prices identify (dpc, R) up
  to rounding. den Boer & Zwart's argument (incomplete learning under *noisy* demand with greedy pricing) does
  not apply.
- (2) **Partly true, and harmless.** `finishPrice` (`pricing.go`) probes at most `ProbeTicks = 2` times, at
  x(1 - 0.08) then x(1 + 0.08), only while the line is uncalibrated and only when the probe price would not run
  out of stock. After calibration it never probes again. Rating changes and rival moves keep varying the price,
  so the fit keeps getting fresh points.
- (3) **The freezes were real on the engine before #20. #20's NoSaleRescue fixed them, and they do not recur.**
  Insight #20 itself names the causes: a demand line fitted too steep (zero-sale samples cannot correct a fit
  whose slope test rejects flat data), and the rivals' average estimated below cost (every selling price then
  looks worse than the shield, and the shield never measures it again). The counts below come from new
  report counters.

Diagnostics. Lab runs #5010-5013, #5023/5024 and #5097, at main + counters (`cdfcb64`, behaviour unchanged).
spice + the gauntlet control field, `--preset finals --map-visible`. Columns: share of selling ticks that were
censored (shelf ran dry); no-sale ticks and NoSaleRescue fires per game; games with a rescue; the longest no-sale
streak; final error of dpc and R against the game's true settings (median and |max|).

| run | cell | games | censored | no-sale /game | rescues /game | games w/ rescue | max streak | dpc err med (max) | R err med (max) |
|---|---|---|---|---|---|---|---|---|---|
| #5010 | finals40 T=50 | 64 | 7.0% | 0 | 0 | 0 | 0 | +0.4% (10.0%) | -0.1% (4.3%) |
| #5011 | finals40 T=500 | 64 | 1.1% | 0 | 0 | 0 | 0 | +0.1% (3.7%) | +0.0% (2.3%) |
| #5012 | likely T=50 | 64 | 4.8% | 0 | 0 | 0 | 0 | +0.6% (9.4%) | -0.2% (4.1%) |
| #5013 | likely T=500 | 64 | 0.7% | 0 | 0 | 0 | 0 | -0.1% (10.1%) | +0.2% (6.2%) |
| #5097 | finals40 T=200, k=2.2 | 64 | 2.5% | 2.61 | 0.06 | 3 | 3 | +0.2% (3.8%) | -0.0% (1.5%) |
| #5023 | scenarios 83000+256, all | 256 | 0.7% | 1.37 | 0.25 | 6 | **48** | +0.1% (33.4%) | +0.0% (33.8%) |
| #5023 | of which k=3 (organizers, scarce) | 192 | 0.6% | 0 | 0 | 0 | 0 | +0.1% (11.2%) | +0.0% (5.7%) |
| #5023 | of which shifted, k<3 | 31 | 1.7% | 11.3 | 2.06 | 6 | 48 | +0.0% (33.4%) | -0.0% (33.8%) |
| #5024 | scenarios 83256+256, all | 256 | 0.7% | 0.46 | 0.04 | 6 | 3 | +0.1% (65.7%*) | +0.0% (18.9%*) |

\* one or two games where spice never calibrated (calibrated share 0.97-0.98): the prior stays in place.

What the data shows:
- With the default demand settings (k = 3, dpc = 1.5; every finals40 and likely cell, and 192 of 256 scenario
  games) there is **not one no-sale tick and not one rescue**. The demand line ends within about 0.5% of the
  truth (median) and is calibrated in every game. Censored ticks are 1-7% of selling ticks, and they are already
  kept out of the fit. B4's premise does not hold for the conditions we expect on Sunday.
- No-sale ticks appear only when the real reservation price is far below the prior: k < 3, or the shifted family
  with dpc < 1.5. Most episodes are short (3 ticks, then the rescue). One game in 512 froze completely:
  scenario seed 83154 (game 154 of #5023: k = 2.24, dpc = 1.12, T = 50). spice sold **0 units in 48 ticks** from
  3 stores, the rescue fired 48 times, and it scored 10.6k (rank 12). Replaying it shows the mechanism:
  1. Every zero-sale tick enters the linear fit as a point (p, 0). The true line is negative there (censored at 0),
     so the zeros keep a flat or rejected fit (R = 66.7, the prior; truth 49.8).
  2. The rescue then caps the price at the *default line's* monopoly price (R_default + c) / 2. With k = 2.24 that
     price is only just below the real R, so per-zone willing demand rounds to 0. The rescue cannot escape.
  This is the censoring problem B4 describes, but in the opposite direction: the zero-sale ticks are censored,
  not the stock-capped ones.

## What was built

BUILT

## Recommendation

RECO
