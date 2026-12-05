# Sunday tools and round-3 risk presets (card #82, 2026-12-05)

TL;DR: `arena/standings.py` prints the per-round and cumulative standings from our own bot's logs (the official final
board is already in them); `arena/rival_check.py` diffs the two public rival repos' parameters between rounds.
Round-3 risk presets do not work for spice: none of four candidates (guard-r13, auctionHorizon 50/150,
firstStoreBudgetFrac 0.65) raises P(1st)/P(top-3) of a 3-round tournament in any standing; the "low-variance" one
loses 4-6 points of P(1st) on the likely suite. **Round 3: keep params/default.json, whatever the standings.**

## 1. Claims of the card, checked

| Claim (card #82 / research D3, A) | Verdict | Evidence |
|---|---|---|
| Rivals' cash is public, so standings after rounds 1-2 are computable | **held** | Every `tick` SSE event carries the full leaderboard (`TickEvent.LeaderboardEntry`: teamName, score = net worth, balance, totalRevenue, classificationStatus; `SimulationEngine.broadcastEvents`). The last tick event has phase FINISHED (`finishGame` runs before `broadcastEvents` on the last tick). Our driver logs every SSE event before acting (`live/driver.go handleEvent`). Real engine, lab sim#4878 (2 matches, seeds 82001/82002): the FINISHED board in our log equals the official `/admin/game/{id}/results` standings for all 20 houses in both matches. |
| Log every rival's end-of-round net worth (a driver change is needed) | **not needed** | Already logged (above). No change to `bot/internal/live`. |
| GET /leaderboard as a fallback | **held, with a catch** | `GameController.getLeaderboard` computes the board live (`ScoringService.computeLeaderboard`), final once FINISHED, but publishing the next game zeroes balances (README "reset"): save it in the break before the next lobby. One request, team key; limit 1,000 req/s. |
| covaliu's round-3 rule z = (our total - best rival) / (1.0M x sqrt(rounds left)), ±0.5 | **their guess; scale wrong for us** | It is in their RESEARCH.md section 4, with sigma_round ~1.0M = the sd of *their own score* at their sim's length (not the sd of the gap to the best rival). Our measured per-round sd of (our score - best rival's) is 0.16-0.24 x the round's winning net worth (46k at T=50, 0.23M at T=200, 0.75M at T=500): a fixed 1.0M makes z ~ 0 in any short game. Their own measurement in the same section: "the presets with more variance also have a lower mean, so none of them is a useful variance lever: they lose P(1st) too" (default P(1st over 3) 0.44 vs aggressive 0.25 vs conservative 0.21). |
| covaliu has presets it switches between rounds | **held, but not via commits** | `spicebot/playbook/{balanced,aggressive_auction,conservative_auction,price_war}.json` + `enabled.json`; their `cmd/intel` picks one from the previous round's opponent profile and the bot applies it with `--intel` (automatic in `--loop`). The switch happens on their laptop: a repo diff will not show it. |
| covaliu: watch `spicebot/internal/strat/types.go` DefaultConfig | **wrong file** | `DefaultConfig()` is in `spicebot/internal/strat/brain.go` (GitHub code search; types.go holds the Config struct). rival_check watches both. |
| covaliu last known d9ff9a4 | **outdated** | 2 commits since (aa1e104, 2026-12-05 09:43Z): DefaultConfig adds `PremiumK: 1, ContestUtil: 0.7, ContestTicks: 3` (+1 over list price on contested drills and in the tick-0 rush). |
| gta67 spicebot-local last known a34e81f | **held** | compare a34e81f...spicebot-local: identical (2026-12-05). |
| covaliu's cash cliff (3k left after the auction -> 0.18M, 5k -> 2.11M) | **held as their measurement, not ours** | RESEARCH.md table; they trace it to their own `RatingWeight` pricing term (cliff gone at RatingWeight 0.3). Says nothing about spice. |
| Leader plays low variance, laggard plays variance (Cabral; Chevalier & Ellison) | **see section 3** | **wrong for spice**: the knobs do not add spread without costing mean, so no preset improves P(1st) when behind or protects a lead (section 3). |

## 2. Tools

- `python3 arena/standings.py team/rounds/r1 team/rounds/r2 --rounds 3` — one argument per finished round (a
  `--log-dir` folder: every `*.jsonl` of the round, restarts included, plus `leaderboard.json` if saved). Prints each
  round's board (DNS/DNQ/DSQ below the classified houses) and the cumulative sum with each house's gap to 1st, our place,
  our gap to the best and the 3rd-best rival, and z for the round-3 call. Source per round: the FINISHED tick board of
  our log; else `leaderboard.json`; else the last PLAYING board, flagged PARTIAL. Log vs saved board disagreement is
  warned. Stdlib only, Python 3.9+.
- `python3 arena/standings.py --fetch $URL --key-file ~/spice.key --save team/rounds/rN/leaderboard.json` — the one
  read-only GET /leaderboard (the fallback when our bot missed the end of a round). S8 step 1 already saves it with curl.
- `python3 arena/rival_check.py [--state ~/rivals.json]` — `gh api` compare + contents of
  CovaliuMihai-Sarmis/hackitall (main) and FilipClaudiuAndrei/GTA67 (spicebot-local) since the last known sha; lists
  new commits and diffs only the watched files (covaliu: DefaultConfig in brain.go, types.go, playbook/*; gta67:
  params/*.json, internal/params/*.go). Nothing is cloned or run. ~2 s.
- `python3 arena/risk3.py run|analyze` — the measurement below (league games -> compact `RG` lines -> bootstrapped
  3-round tournaments with an outer bootstrap over games for the intervals).
- Tests: `tests/test_standings.py` (synthetic logs in the driver's record shape: restarts, truncated last line,
  fallbacks, disagreement warning, arena results.json; plus the real FINISHED line of sim#4878 as a fixture;
  rival_check's DefaultConfig extraction and diff).

## 3. Do risk presets change the 3-round outcome?

**Setup.** Sim league (`bot/cmd/league`), field `spice:1 + vanilla-gemini-v3:3 + vanilla-opus-v3:3 +
vanilla-gemini-v2:3 + vanilla-opus-v2:3 + vanilla-gemini:2 + vanilla-opus:2 + ref:1 + sniper:1 + whale:1`,
`--preset finals --map-visible`, suites finals40 (16 maps) and likely (8 maps), T = 50/200/500, 240 games per arm
on seeds 82000-82239: every arm plays the same games (paired). Lab runs: default #4909-4914, guard-r13 #4915-4920,
auctionHorizon 50 #4921-4922, auctionHorizon 150 #4927-4930, firstStoreBudgetFrac 0.65 #4935-4938 (h50: finals40 T=50/200 only; h150: no likely
T=200/500; fsb65: finals40 T=500 + likely; arms cut when the lab queue ran one job at a time).
Presets (main's spice, params files): **guard-r13** (`bot/params/guard-r13.json`, slot discipline off: the only knob
with a known effect on tail games, #61) as the low-variance candidate; **risk-h50** / **risk-h150**
(`auctionHorizon` 50 / 150: bid less / more for stores; 150 had "more tail games" in #62) and **risk-fsb65**
(`firstStoreBudgetFrac` 0.65: more of the budget on the first store) as variance movers.
Tournament: 3 games on 3 different maps, every house sums its 3 net worths (house = strategy copy, the same name in
every game); rounds 1-2 played with default, round 3 with the preset on the same game as default (paired);
20,000 draws for the estimates, 100 resamples of the 240-game pool x 1,000 draws for the 95 % intervals. Standing
after round 2: z = (our 2-round total - best rival's) / scale, scale = sd over games of (our score - best rival's).
Command: `python3 arena/risk3.py analyze <lab logs>`.

**What variance matters.** Our score's sd is large (0.27-0.36 of the mean) but mostly map: every house scores more
on a rich map. What decides the place is sd(our score - best rival's): 0.16-0.24 x the round's winning net worth
(finals40 46k / 0.23M / 0.75M at T=50/200/500; likely 58k / 0.28M / 0.76M). No preset moves it by more than ~±9 %.

| suite T | preset | total score vs default (paired, ±95%) | sd(us - best rival) | P(1st) default -> preset, all standings [dP1 95%] | dP1 when behind (z < -1) | dP1 when ahead (z >= 1) |
|---|---|---|---|---|---|---|
| finals40 50 | guard-r13 | -968 ± 3,595 (-0.4 %) | 46,506 vs 45,979 | 0.725 -> 0.711 [-0.046,+0.011] | -0.006 [-0.080,+0.054] | +0.002 [-0.012,+0.019] |
| finals40 50 | risk-h150 | -597 ± 1,912 (-0.2 %) | 46,423 vs 45,979 | 0.725 -> 0.720 [-0.021,+0.011] | +0.002 [-0.033,+0.039] | -0.003 [-0.021,+0.012] |
| finals40 50 | risk-h50 | -367 ± 1,937 (-0.1 %) | 47,957 vs 45,979 | 0.725 -> 0.722 [-0.022,+0.008] | +0.006 [-0.032,+0.035] | +0.002 [-0.014,+0.013] |
| finals40 200 | guard-r13 | -8,005 ± 19,842 (-0.7 %) | 211,515 vs 225,496 | 0.956 -> 0.955 [-0.011,+0.011] | -0.046 [-0.190,+0.100] | +0.002 [-0.001,+0.007] |
| finals40 200 | risk-h150 | +4,053 ± 10,620 (+0.3 %) | 221,926 vs 225,496 | 0.956 -> 0.959 [-0.002,+0.012] | -0.004 [-0.074,+0.100] | +0.001 [-0.002,+0.006] |
| finals40 200 | risk-h50 | -4,855 ± 10,959 (-0.4 %) | 224,717 vs 225,496 | 0.956 -> 0.954 [-0.008,+0.007] | -0.007 [-0.105,+0.059] | -0.000 [-0.003,+0.004] |
| finals40 500 | guard-r13 | -32,922 ± 57,632 (-1.0 %) | 719,326 vs 750,449 | 0.963 -> 0.962 [-0.010,+0.010] | -0.028 [-0.227,+0.100] | +0.000 [-0.001,+0.003] |
| finals40 500 | risk-fsb65 | -96,468 ± 72,518 (-3.0 %) | 759,657 vs 750,449 | 0.963 -> 0.960 [-0.016,+0.015] | -0.069 [-0.286,+0.111] | +0.000 [-0.006,+0.009] |
| finals40 500 | risk-h150 | +4,657 ± 34,399 (+0.1 %) | 759,324 vs 750,449 | 0.963 -> 0.964 [-0.006,+0.011] | +0.002 [-0.083,+0.097] | +0.001 [-0.001,+0.005] |
| likely 50 | guard-r13 | -4,458 ± 4,524 (-1.8 %) | 62,871 vs 57,695 | 0.459 -> 0.415 [-0.080,-0.001] | -0.013 [-0.045,+0.004] | -0.034 [-0.073,+0.014] |
| likely 50 | risk-fsb65 | -985 ± 1,950 (-0.4 %) | 57,607 vs 57,695 | 0.459 -> 0.456 [-0.022,+0.008] | -0.001 [-0.018,+0.009] | -0.001 [-0.020,+0.007] |
| likely 50 | risk-h150 | -5,329 ± 3,890 (-2.1 %) | 56,959 vs 57,695 | 0.459 -> 0.438 [-0.049,-0.001] | -0.009 [-0.033,+0.009] | -0.020 [-0.064,+0.014] |
| likely 200 | guard-r13 | -41,811 ± 22,823 (-3.7 %) | 287,837 vs 278,350 | 0.684 -> 0.624 [-0.086,-0.019] | -0.034 [-0.075,+0.008] | -0.023 [-0.047,+0.007] |
| likely 200 | risk-fsb65 | -5,817 ± 11,021 (-0.5 %) | 276,404 vs 278,350 | 0.684 -> 0.677 [-0.022,+0.007] | -0.006 [-0.029,+0.025] | +0.001 [-0.004,+0.004] |
| likely 500 | guard-r13 | -107,796 ± 64,800 (-3.7 %) | 780,511 vs 756,343 | 0.748 -> 0.705 [-0.067,-0.013] | -0.037 [-0.090,+0.015] | -0.014 [-0.041,+0.006] |
| likely 500 | risk-fsb65 | -11,301 ± 30,458 (-0.4 %) | 759,005 vs 756,343 | 0.748 -> 0.743 [-0.018,+0.008] | -0.004 [-0.028,+0.032] | +0.001 [-0.003,+0.006] |

(z >= 1 shown for "ahead"; the 0.5 <= z < 1 bucket says the same. Full tables per bucket: `risk3.py analyze`.)

**How much rounds 1-2 decide (default, P(1st) after round 3 by standing after round 2).**

| standing after 2 rounds | finals40 T=50 | finals40 T=500 | likely T=50 | likely T=200 | likely T=500 |
|---|---|---|---|---|---|
| z < -1 | 0.21 | 0.52 | 0.08 | 0.11 | 0.16 |
| -1 <= z < -0.5 | 0.44 | 0.74 | 0.27 | 0.42 | 0.47 |
| -0.5 <= z < 0 | 0.65 | 0.88 | 0.45 | 0.65 | 0.68 |
| 0 <= z < 0.5 | 0.78 | 0.93 | 0.66 | 0.80 | 0.82 |
| z >= 1 | 0.98 | 1.00 | 0.94 | 0.96 | 0.97 |

Against this sim field spice wins a 3-round tournament 46-96 % of the time and is in the top 3 in 83-100 %; top 7 is
~100 % everywhere. These absolute numbers depend on the sim field (the real rivals are unknown); the paired
differences between presets are what the decision rests on.

**Verdict.** No preset raises P(1st), P(top-3) or expected ladder points in any standing, at any T, on either suite:
every interval contains 0 or is negative. The "low-variance" guard-r13 does not lower sd(us - best) and costs mean
(likely: -1.8/-3.7/-3.7 % at T=50/200/500) so it loses P(1st) by 4-6 points overall and is worse when ahead too.
auctionHorizon 50/150 barely change the mean (within ±0.4 % on finals40; h150 -2.1 % on likely T=50) or the spread,
so they cannot change the rank distribution. firstStoreBudgetFrac 0.65 costs -3.0 % ± 2.2 % at finals40 T=500
(-0.4..-0.5 % on likely) with the same spread, so it loses mean for nothing (the #63 peak at 0.50 holds).
This agrees with covaliu's own finding on their bot (their RESEARCH.md section 4). The theory (laggard takes
variance) needs a lever that adds spread without costing mean; spice's parameters do not have one: the spread
comes from the map and the auction outcome, which the knobs barely move.

**Decision rule for round 3: keep `params/default.json`, whatever the standings.** `standings.py --rounds 3` still
prints z (scale = 0.2 x the mean winning net worth of rounds 1-2) so the team knows how open round 3 is, but no
action follows from it. No preset file earns a place in `bot/params/` (the risk-*.json candidates are removed).


**Limits.** (1) The field is our zoo (vanilla v1-v3 families + ref/sniper/whale), not the real rivals; a field
with a stronger top rival would shift every P(1st) down but there is no sign the paired preset differences would
change sign. (2) Rounds 1-2 and 3 share one T and one suite per tournament; Sunday's three maps differ.
(3) Four presets is not every possible lever: a lever that adds spread *without* costing mean would be worth testing
with `risk3.py` (same seeds, same field) before Sunday, but none is known.
