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

### Measurements under the DB scales (in case the organizers type 0.03 / 0.125)

Every row is a paired gauntlet A/B (`team/reports/c83/gauntlet_set.py --set fulfillmentRewardScale=0.03 --set
stockoutPenaltyScale=0.125`): control + whale, sniper, warrior, follower, creeper, dumper, 32 games per room, preset
finals, map visible. Baseline = spice (main). "total" = change of the total score over the 7 rooms, with its 95%
interval over games (#84). Tails = games below -25% (us / base). DNQ 0 in every row.

spice's standing under the DB scales (control room, same seeds 83000; default-scales rank from plain league runs
#5792-5795): finals40 T=50 rank 1.47 (default 1.47), T=500 1.12 (1.09); likely T=500 1.72 (1.69). Net worth
in the same range. **spice does not degrade under the DB scales relative to the field.**

| run | seeds | suite | T | us | total | 95% | tails |
|---|---|---|---|---|---|---|---|
| #5110 | 83000 | finals40 | 50 | oracle (rewardScalePrior 0.03 + penScalePrior 0.125) | +0.17% | [-0.49, +0.84] | 2/3 |
| #5114 | 83000 | finals40 | 500 | oracle | -0.02% | [-0.66, +0.61] | 6/4 |
| #5115 | 83000 | likely | 500 | oracle | **+2.71%** | [+0.64, +4.78] | 7/10 |
| #5527 | 83500 | likely | 500 | oracle | **+2.27%** | [+0.07, +4.47] | 6/10 |
| #5874 | 83500 | likely | 200 | oracle | **+2.88%** | [+0.17, +5.58] | 8/9 |
| #5526 | 83000 | likely | 500 | reward-only oracle (rewardScalePrior 0.03) | **+2.68%** | [+0.60, +4.76] | 7/10 |
| #5873 | 83500 | likely | 500 | reward-only oracle | **+2.27%** | [+0.07, +4.46] | 6/10 |
| #5872 | 83500 | likely | 200 | reward-only oracle | **+2.87%** | [+0.17, +5.57] | 8/9 |
| #5800 | 83000 | finals40 | 50 | ScaleCalibrate | -0.07% | [-0.18, +0.04] | 3/3 |
| #5801 | 83000 | finals40 | 200 | ScaleCalibrate | -0.08% | [-0.23, +0.06] | 7/7 |
| #5802 | 83000 | finals40 | 500 | ScaleCalibrate | +0.13% | [-0.03, +0.29] | 4/4 |
| #5803 | 83000 | likely | 50 | ScaleCalibrate | **+6.56%** | [+2.32, +10.80] | 2/2 |
| #5524 | 83000 | likely | 200 | ScaleCalibrate | **+3.25%** | [+1.22, +5.28] | 6/8 |
| #5525 | 83000 | likely | 500 | ScaleCalibrate | **+2.64%** | [+0.57, +4.72] | 8/10 |
| #5875 | 83500 | likely | 200 | ScaleCalibrate | +1.66% | [-0.26, +3.58] | 8/9 |
| #5528 | 83500 | likely | 500 | ScaleCalibrate | +0.38% | [-0.44, +1.20] | 11/10 |
| #6036 | 83000 | likely | 50 | ScaleCalibrate + RewardCalibrate (`c83-scalecal-reward.json`) | **+6.65%** | [+2.42, +10.88] | 2/2 |
| #6037 | 83000 | likely | 200 | ScaleCalibrate + RewardCalibrate | **+3.62%** | [+1.51, +5.74] | 7/8 |
| #6038 | 83000 | likely | 500 | ScaleCalibrate + RewardCalibrate | **+2.65%** | [+0.66, +4.65] | 8/10 |
| #6039 | 83500 | likely | 50 | ScaleCalibrate + RewardCalibrate | **+6.77%** | [+1.10, +12.44] | 3/4 |
| #6040 | 83500 | likely | 200 | ScaleCalibrate + RewardCalibrate | **+2.85%** | [+0.26, +5.44] | 7/9 |
| #6041 | 83500 | likely | 500 | ScaleCalibrate + RewardCalibrate | **+2.14%** | [+0.01, +4.26] | 6/10 |
| #6042 | 83000 | finals40 | 50 | ScaleCalibrate + RewardCalibrate | +0.26% | [-0.31, +0.83] | 2/3 |
| #6043 | 83000 | finals40 | 500 | ScaleCalibrate + RewardCalibrate | +0.13% | [-0.30, +0.56] | 3/4 |

Rival rooms (covaliu:4, gta67:4, from main 00e813d, plus control; seeds 83500 held out; 32 games/room; candidate
`c83-scalecal-reward.json` vs spice), after `lab sync` (0444b06):

| run | scales | suite | T | control | covaliu | gta67 | all rooms total | tails us/base |
|---|---|---|---|---|---|---|---|---|
| #6089 | DB | likely | 50 | | +3.5% [+0.4, +6.6] | +3.4% [+0.7, +6.2] | **+4.5%** [+0.7, +8.3] | 5/5 |
| #6090 | DB | likely | 500 | +0.8% [-1.3, +3.0] | +1.5% [-0.8, +3.8] | +0.5% [-0.1, +1.1] | +1.0% [-0.5, +2.4] | 6/6 |
| #6091 | DB | finals40 | 50 | | -0.0% [-0.8, +0.7] | +0.4% [-0.3, +1.0] | +0.5% [-0.1, +1.2] | 0/0 |
| #6092 | DB | finals40 | 500 | | -0.3% [-1.3, +0.7] | -0.1% [-0.7, +0.6] | -0.3% [-0.9, +0.4] | 3/2 |
| #6093-6096 | default | likely/finals40 | 50/500 | | 0.0 | 0.0 | 0.00% .. +0.07% | equal |
| #6097/6098 | default (descent2) | likely/finals40 | 200 | | 0.0 | 0.0 | 0.00% exactly | equal |

In gta67's shared zones (the demand-learning test #76 suggested), the gain is +3.4% at T=50 and +0.5% (n.s.) at
T=500. At T=500 with these rivals the gain is about half the 7-room figure (+1.0% against +2.1%), and the interval
includes 0.

Under the default scales (no `--set`) ScaleCalibrate + RewardCalibrate change nothing measurable: likely T=200
-0.01% [-0.04, +0.01] (#6044), finals40 T=200 +0.01% [-0.01, +0.02] (#6045). Scenarios: +0.69% [-0.36, +1.74]
(#6046, seeds 83000+, 230 games) and +0.89% [-1.50, +3.28] (#6047, seeds 83500+). Organizers/scarce are identical;
shifted is +2.8% / +3.4% with wide intervals, and 2 / 1 games below -25%.

Under the default scales ScaleCalibrate alone also changes nothing: it measures exactly 0.05, the constant it
replaces. finals40 T=200/500: 0.00% exactly (#5798/#5799). likely T=200/500: -0.03% [-0.10, +0.03] and
-0.03% [-0.08, +0.02] (#5796/#5797).
Scenarios (`paired_league.py --scenarios`, 240 games; the shifted family varies every scale): #5804 seeds 83000+
+0.68% [-0.22, +1.58]; #5805 seeds 83500+ -1.03% [-5.33, +3.28]. In both, organizers/scarce are identical or
within ±0.3%, and shifted is wide (2 games below -25% in each).

What this says:
- On finals40 the scales do not matter: even the oracle gains nothing at T=50 or T=500.
- On the likely maps (fewer stores per house, every zone shared), knowing the **reward** scale is worth
  +2.3..2.9% total, confirmed on held-out seeds. The reward-only oracle gives the same numbers as the full
  oracle, so the penalty scale adds nothing on top of the reward. ScaleCalibrate (which measures only the penalty
  exactly, at tick 1) is +2.6..6.6% on the development seeds but only +0.4..1.7% (CI includes 0) on held-out
  seeds. I read that as partly winner's curse, plus an indirect effect.
- calibrateScales never calibrates the reward on these maps: it needs a sole seller (no other owned store in
  any zone), and there is none (checked by instrumenting one likely game: 0 sole sellers at every tick).
  RewardCalibrate (below) widens the sample to "the only store that *sold* in its zones this tick". The other
  stores' public rating changes show that they sold nothing: exactly 0, or exactly -0.8 x penalty.

Mechanism (from the code, not measured separately). spice turns each rating change into a price-term estimate,
`x = (dr - ful) / 0.05` with `ful = 0.2 x reward` (`model.observe`). With the true reward 0.03 and the assumed
0.02, every non-stockout tick over-states x by 0.04: spice believes the zone average is ~4% higher relative to
its price than it is. The search (`pricing.go` ratingDelta, `sr.ful`) also under-values the drift from serving
everyone.

Also measured (operator caution): telling spice the *demand* settings through the priors is not a free win. With
k = 2.2 and dpc = 0.9 set in the game, `elasticityKPrior 2.2 + demandPerCustPrior 0.9` gains +6.4% [+1.2, +11.7] at
T=50 but **loses 5.9% [-9.5, -2.2] at T=500, with 24 tail games against 5** (#5938/#5939). The priors also
lower the auction's store values, and the auction is tuned around the default line. k alone: +2.3% [+0.1, +4.6]
at T=50, +0.0% [-2.2, +2.3] at T=500 (#5940/#5941). Do not set demand priors on Sunday without a measurement.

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

**The fix, NoSaleDescent (flag, default off; `learn.go`).** A confirmed no-sale tick (stock left, our price
confirmed in force) becomes a censored observation. It stays out of the fit, and the price descends geometrically
toward the cheapest supplier price + 1 (keeping 80% of the gap per tick) until something sells. Two variants:

| variant | run | games (seeds) | total change | 95% | notes |
|---|---|---|---|---|---|
| v0: descent from the 1st no-sale tick + persistent cap below the lowest no-sale price (`c83-descent.json`) | #5346 | 256 (83000+) | -0.36% | [-1.11, +0.39] | shifted -1.38%; one game -39% (seed 83090, k=2.28, T=1800: 7.66M -> 4.70M: the cap kept prices low and sales halved) |
| v0 | #5504 | 256 (83256+) | -0.17% | [-0.57, +0.24] | rejected |
| v2: descent from the 2nd consecutive no-sale tick, no cap (`c83-descent2.json`) | #5763 | 250 (83000+, dev) | +0.02% | [-0.13, +0.17] | no-sale ticks/game 1.40 -> 0.93, rescues 0.26 -> 0.06 |
| v2 | #5764 | 250 (83250+, dev) | -0.23% | [-0.62, +0.16] | |
| v2 | #5765 | 250 (83500+, held out) | +0.03% | [-0.09, +0.15] | |
| v2 | #5766 | 250 (83750+, held out) | -0.07% | [-0.24, +0.09] | |
| v2, finals40 gauntlet (3 rooms + control), k=2.2 | #5785 / #5786 | 4 x 32, T=50 / 500 | +0.10% / +0.36% | [-0.73, +0.92] / [-0.32, +1.04] | |
| v2, same, k=2.2 and dpc=0.9 | #5787 / #5788 | 4 x 32, T=50 / 500 | +0.34% / -0.22% | [-0.46, +1.14] / [-0.66, +0.23] | |

v2 fixes the frozen game (seed 83154: 10.6k -> 26.8k; v2's step "after 2" was chosen on that game and on
seed 83090) and costs nothing measurable anywhere. It also gains nothing measurable: the failure it fixes
happens about once in 500 games, and only with k well below 3. With default demand settings it is bit-identical
to main, because no no-sale tick ever occurs there (organizers/scarce rows of every scenario run: +0.00%).
den Boer & Zwart's shrinking taboo interval was not built: with deterministic demand and two automatic probes,
there is no incomplete-learning problem for it to solve (dpc and R end within ~0.5% of the truth, median).

## What was built

All flags are off by default. `bot/params/default.json` == `DefaultParams()`, and main's behaviour is unchanged
(the default-params runs above are bit-identical wherever no flag is involved).

- `bot/internal/spice/learn.go` (new): demand-learning diagnostics (report keys `learn_*`, `nosale_ticks`,
  `nosale_rescues`, `nosale_max_streak`, plus `avg_listed_price` in spice.go), priors, NoSaleDescent, RewardCalibrate.
  Tests: `learn_test.go` (TestNoSaleDescent, TestSoldNothing).
- Params (appended in params.go under "pricing robustness (card #83)"):
  - `scaleCalibrate`: calibrateScales without PublicCalibrate's rival-price inference (world.go: observePublic).
  - `rewardCalibrate`: reward-scale samples from lone sellers of the tick (needs scaleCalibrate for the penalty).
  - `rewardScalePrior`, `penScalePrior`, `deltaScalePrior`, `elasticityKPrior`, `demandPerCustPrior`: priors of the
    hidden settings (0 = engine default), for an operator who is told the round's settings.
  - `noSaleDescent`, `noSaleDescentAfter`, `noSaleBoundCap`: zero-sale ticks as censored observations, then a
    price descent.
- Params files: `c83-scalecal.json`, `c83-scalecal-reward.json` (the candidate), `c83-descent.json` (v0, rejected),
  `c83-descent2.json` (v2), `c83-oracle-db.json`, `c83-oracle-reward.json`, `c83-oracle-k22*.json` (measurement only).
- Hooks outside learn.go: model.go (diag counters, zero-sample exclusion, `prior` defaults), world.go (3 lines),
  pricing.go (2 lines in finishPrice: `noSaleCap`), spice.go (report).
- Scripts: `team/reports/c83/diag_league.py`, `gauntlet_set.py` (gauntlet with `--set` game settings; on the lab
  `--grid set=name:value+name:value`), `paired_league.py` (paired A/B of two "us" entries on any league games, e.g.
  `--scenarios`).

## Recommendation

- **B5**: the server uses 0.02 / 0.05 unless the organizers type something else, so on expected settings the
  question is moot. As insurance against custom scales, **merge with `scaleCalibrate` + `rewardCalibrate` ON**
  (`c83-scalecal-reward.json`). Under the DB scales: likely +2.1..6.8% total, confirmed on held-out seeds 83500 at
  T=50/200/500 (every CI above 0). finals40 +0.1..0.3% (n.s.). With the default scales: ±0.01% (it measures what
  the constants already assume). Scenarios: +0.7% / +0.9% (n.s.). Rival rooms
  (covaliu:4 and gta67:4, below) are smaller but point the same way.
  Risk: in the shifted scenario family 1-2 games per 230 fall below -25% (the base has as many or more), and the
  rank there is worse in one of the two runs (2.98 vs 2.77). The calibration trusts exact rating arithmetic
  (fulfillment target 0.8 assumed; a server with another target would mis-calibrate). On the live server the
  feed's doubles must survive JSON (they do in the sim replay, #15).
- **B4**: keep `noSaleDescent` off (v2 is neutral, ±0.2%, everywhere measured). It is a safe opt-in if a round
  turns out to have a low reservation price (the store sells nothing for several ticks: watch `nosale_max_streak`).
- **Operator**: if the organizers announce the rating scales, set `rewardScalePrior` / `penScalePrior`. Do **not**
  set the demand priors without a measurement (k + dpc: -5.9% at T=500).
- Follow-up: the reward scale is the setting that matters (the reward-only oracle equals the full oracle). Another
  source of reward samples (our own store's price variation) would make RewardCalibrate work on maps where no
  store is ever alone.
