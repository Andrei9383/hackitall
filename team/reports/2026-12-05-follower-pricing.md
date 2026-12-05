# Follower-aware pricing (card #77): a negative result

Research section B1/B2 (`lab library show research/2026-12-05-web-research.md`) said: against a rival that prices a
fixed share under the zone average, a price cut buys no rating, spice's price search over-values cuts because it
holds the rivals' price fixed, so it should stop chasing such rivals and lead prices up. Checked against the engine,
spice's code and the fast simulator. Spice does give up margin to warriors, but nothing follower-aware recovers it,
not even with the followers known by name. The flag code was dropped. It is reproducible at commit bcaa0a2
(followMode 1 = every contested zone, 3 = followers known by zoo house name) and 9950aaf (+ test).

## Claims checked

| Claim | Verdict | Evidence |
|---|---|---|
| Our premium over the zone's units-weighted average is u·w/(1-w) whatever our level | Holds only in a duopoly while the follower is above its cost floor | Engine rating update (SimulationEngine.java:519-561) solved at the follower's fixed point. Duopoly: exact, but w depends on our price (44 -> 30 lowers the premium 0.189 -> 0.145). With two other sellers at 38 the premium runs -21 % .. +17 % for our price 24 .. 44. On finals40 spice's zones have 3-5 sellers (30 of 30 zone observations, 8 games), never a duopoly. |
| Drift < 0 once w > ful/(ful + scale·u), about 40 % with manual defaults | Formula right, premise rarely met | ful = 0.2 x 0.02 = 0.004, scale 0.05, u = 0.12 gives 0.40 (u = 0.08: 0.50). API-created games use GameProperties defaults 0.02 / 0.05 (GameService.java:871-872); the DB changelog's 0.03 / 0.125 does not apply. Warrior unit share in spice's zones: median about 0.32. |
| `ratingDelta` holds the rival price rp fixed | Confirmed | pricing.go `ratingDelta`: rp = `sr.rivalAvg` or `z.rivalPrice`; `rivalVol` fixed once in `newSearch`. Only our own units move the average. |
| So it over-values cuts | Wrong in practice | Warriors chase the average down to their floor (1.02 x unit cost) and sit there from about tick 120 (zone average 25-27, warriors 22-24), so rp really is fixed. The oracle variants that devalue cuts lose (below). |
| Toy sim: holding a price earns 553k vs 114k for chasing | Not reproduced | In the real simulator, not crediting cuts loses 1.4-3.4 % at T=500. |
| Spice chases a follower | Partly true | Warrior room vs control, the same 38 stores in 32 games (warrior's auction brain is vanilla-opus-v2, so the stores match), T=500: price 36.07 vs 37.89 (-4.8 %), premium over the zone average +3.3 % vs -1.8 %, final rating 4.06 vs 4.94, units +3.7 %, store profit -165k (-10 %); stores not sharing a zone with warriors unchanged. T=200: price -0.7, store profit -33k. Creeper, capholder and follower rooms cause no cut. Lab #5072, #5071 (team/reports/77/follow_trace.py). |

Which zoo bots follow the average (code): warrior explicitly (0.88 x its inferred average, floor 1.02 x cost);
creeper and capholder through a rating-climb controller (about 8 % / 16 % under, floors 0.75 / 0.6 of (R+c)/2;
capholder raises 2 %/tick at the cap); follower is a rating-gradient pricer (settles about 8 % above the average);
profitmax holds (R+c)/2. Detection from data is unreliable: with exact prices from the trace, the level slope of
log price on the lagged zone average is +0.76 for warrior but +1.14 for vanilla-gemini-v2, +1.0 for
vanilla-opus-v2 and +0.8..1.1 for spice itself (shared trends look like following); per-tick differences are
dominated by each store's own feedback on the average.

## Results

Same build, flags on vs off (bcaa0a2), finals40, `--preset finals --map-visible`, 32 games, seeds 77000-77031,
rooms warrior, creeper, capholder, follower + control. Paired change of total score with its 95 % interval.
DNQ 0 in every cell; tail games and mean rank equal within one game.

| Variant | Lab run | T | All rooms, total [95 % CI] | Warrior room |
|---|---|---|---|---|
| beta 0.5, every contested zone | #5044 | 50 | -0.1 % [-0.4, +0.2] | +0.2 % |
| beta 0.5, every contested zone | #5045 | 200 | 0.0 % [-0.6, +0.5] | +0.2 % |
| beta 0.5, every contested zone | #5046 | 500 | -0.9 % [-1.8, 0.0] | -1.6 % [-4.0, +0.8] |
| no credit for undercutting, every zone | #5051 | 200 | -0.4 % [-1.0, +0.2] | -0.8 % |
| no credit for undercutting, every zone | #5052 | 500 | -3.4 % [-4.8, -2.0] | -2.5 % [-4.8, -0.2] |
| oracle: beta 1 x follower share | #5054 | 200 | +0.1 % [-0.3, +0.5] | +0.6 % [-0.4, +1.6] |
| oracle: beta 1 x follower share | #5055 | 500 | -0.4 % [-1.2, +0.3] | -0.5 % [-2.3, +1.2] |
| oracle: no credit for undercutting | #5060 | 200 | -0.1 % [-0.5, +0.3] | -0.2 % |
| oracle: no credit for undercutting | #5061 | 500 | -1.4 % [-2.1, -0.6] | -2.1 % [-3.8, -0.4] |

"beta" lets the rivals' average respond to ours in the price search, rp0 x (A/A0)^beta with their units on the
demand line (beta 1 = the card's steady state; it also produces the "lead up" of B2). "No credit for undercutting"
is the card's cheap variant. The oracle knows the followers by zoo house name: the upper bound of any detection.
The broad regression sweep was skipped because nothing won even in the rooms most favourable to it.

Conclusion: the warrior's cost (about -4 % total over 8 games, -10 % store profit in shared stores) is what a rival
selling at its cost floor with rating 5.0 costs, not a valuation error; undercutting the other sellers still buys
real rating.
