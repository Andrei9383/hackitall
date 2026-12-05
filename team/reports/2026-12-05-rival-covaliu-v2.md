# Rival team "covaliu" v2: their HEAD 13e49ff, delta from card #75 (card #89)

Source: github.com/CovaliuMihai-Sarmis/hackitall, `spicebot/`, analysed at **13e49ff** (2026-12-05 11:13Z), 13 commits
after #75's 8a00ea1. Re-checked at 13:40 local: main had moved to **e54d9bd** (11:34Z, commit e71d537): Slurm scripts
for a cluster (`fep/`), a seed fix in their sim's `random` mix and more A/B result files. The live bot is the same, so
everything below holds at e54d9bd. Read only, never built or run. Line numbers are theirs at 13e49ff unless the path
starts with `bot/`. Their numbers come from **their simulator** (average rank among 20 houses, lower is better); ours
from our league (`bot/cmd/league` through `arena/gauntlet.py`). Library snapshot of the changed files:
`lab library list rivals/covaliu-v2` (index: `rivals/covaliu-v2/INDEX.md`).

## TL;DR

- **What their live bot runs changed in two places, and neither is what the card guessed.** (1) `DefaultConfig` now has
  `ContestAfterStuck`, `SplitOrders` and `CashShadow: 1` (strat/brain.go:104-111, commit d893444): supply, not auction.
  (2) The live runner fills `WeakTeams` during the auction (live/auction.go:36-40, 432-470, d893444): a team that took a
  lead more than 2 s before a deadline and never in the last second counts as weak, so their `Neighbor` refinement
  (ON since 12c906d, needs weak teams owning >= 2 stores) can act from round 1. `DefaultAuctionOpts` did **not** change
  (strat/auction.go:101). Every new auction knob (OpenOnly, ZonePlan, ExpectSold, InferWeak) is OFF.
- **The "--cfg" fix (0387257) changes nothing at the defaults** but means they can now switch any auction knob on Sunday
  from `config.local.json`, which is gitignored: **their Sunday auction settings may never appear on GitHub.**
- **Their next default is probably `NoTokenBid`**: their A/B wins 3 of 3 cells on the final map (strong 8.73 -> 7.45,
  final 2.85 -> 2.61, hard 2.96 -> 2.49) and is identical on the crowded map (e54d9bd), which passes their adoption
  rule (">= default on every field"). `OpenOnly + NoTokenBid` is named "the likely Sunday combo" (RESEARCH.md:676).
- **Measured (paired total score, 96 games per cell, fresh seeds 89000/89100/89200, DNQ 0 in every cell):**
  4 copies of the 13e49ff default cost spice **-8.1 % [-10.8, -5.4] / -8.1 % [-11.3, -4.9]** at T=200/500 on finals40
  (-1.7 % ns at T=50), the same as 8a00ea1 (-8.6 / -8.2 %): the new supply and weak-team code does not change what they
  cost us. **NoTokenBid doubles it: -15.0 % [-18.2, -11.9] / -14.6 % [-18.3, -11.0]** (-7.7 % at T=50), -17.7 % / -19.0 %
  under jitter 150 ms + clock skew 100 ms. OpenOnly alone hurts less than the default (-6.2 / -6.5 %); with NoTokenBid
  -13.4 / -13.8 %. **One copy (Sunday has one covaliu house) costs nothing measurable on finals40** (-1.5 % / -0.7 %
  ns, any variant) and on likely costs what any strong rival costs (-4.0 / -4.7 % vs vanilla-gemini-v3 -3.6 / -3.1 %).
- **Exposure, plainly:** spice loses the top stores to a rival that bids late and keeps its whole budget for them. One
  covaliu house is not a threat; several bots built that way (sealed late bid, no cheap token bids) would be. The fix
  belongs in spice's auction against the pattern, not against covaliu's constants (card drafts in section 9).

## 1. What changed between 8a00ea1 and 13e49ff (13 commits, 11:22-13:13 local)

| Commit | What | Live effect |
|---|---|---|
| fda3bd5 | `InferWeak` knob: a rival whose auction spending matches the organizers' reference bot (0.3 x balance, or 1 because of a lobby-balance bug) is weak (auction.go:548-572) | none (OFF) |
| d893444 | **DefaultConfig: ContestAfterStuck + SplitOrders + CashShadow 1** (brain.go:104-111); **live weak-team detection** (live/auction.go:36-40, 432-470, runner.go:85-88, test live/weak_test.go) | **yes** |
| 58c7e95, 52f2b6c | tests for selectiveField, inferWeak, MaxWant, LateOnly; `ExpectSold` knob + `sellProb` (auction.go:577-616); sim mixes `elite3`, `league` (frozen snapshots), `-tune-mix clones` (exploiter search), `-dump` | none |
| 0387257 | `OpenOnly` (sim + live path in `sureWinNow`, live/auction.go:359-399), `ZonePlan` (auction_plan.go), mixes `elite4`, `random`; **fix: `BidAmount` now uses `Brain.Auction`, filled by cmd/bot from the same JSON layers as the Config (cmd/bot/main.go:88-99, 112, 136, 188)** | knobs reachable from config |
| 7245428, b921e5d, 94048f6 | RESEARCH/PREDARE notes, A/B results (tokenbid, monopoly partial; BidAtOpen loses; patience neutral) | none |
| e71d537 (after 13e49ff) | `fep/` cluster scripts, sim `random` mix seed = seed + game, "finding: sim not deterministic" | none |

`MaxWant`, `LateOnly`, `MultiZone`, `AdaptivePatience`, `BidAtOpen` were already in 8a00ea1 (OFF); only tests were added.

### 1.1 What their live bot runs on Sunday

ZIUA_CONCURSULUI.md:44 is unchanged: `./bin/spicebot.exe --loop`, no flags. So: `strat.DefaultConfig()` (brain.go:87-113:
the #75 values + ContestAfterStuck, SplitOrders, CashShadow 1) <- intel overrides <- `config.local.json` "strategy" <-
`--cfg` (main.go:66-84), and the same layers over `DefaultAuctionOpts()` = ExactCap, ExactFailsafe, GuarFrac 1, Jitter 37,
Neighbor, NeighborMin 2 (auction.go:101; main.go:88-99). `playbook/enabled.json` is still `[]`, `balanced.json` is `{}`,
so intel never changes anything; the presets carry no AuctionOpts field names. `WeakTeams` = intel's weak teams from
round 2 on, else the in-auction detection (live/auction.go:451-470). Their league snapshot `L03-default-1400.json`
(their 14:00 default) matches this config field by field.

Unknown to us: `config.local.json`. Since 0387257 it can set OpenOnly, NoTokenBid or any other knob, and their runbook
says knob changes between rounds go there (ZIUA_CONCURSULUI.md section 5.4, translated: "any change = a knob in
config.local.json -> "strategy": {...}; restart the bot only while the game is in LOBBY/FINISHED").

### 1.2 The weak-team detection, precisely

On every auction frame whose leader differs from the previous frame's (live/auction.go:36-40), `noteLeadLocked`
(434-451) computes the time left on the server clock; `CLOSED` or < 1 s left marks the team a sniper, > 2 s an early
leader; 1-2 s marks nothing; never themselves. `weakTeamsLocked` (454-470): intel's list when present, else early
leaders that never sniped. Their own note admits a false positive: one of their OpenOnly bots was flagged weak in a
local match (PROMPT_COLEG_IDEI.md:30). In our finals40 field it flags creeper, profitmax and scavenger (2-3 per game),
**never spice** (spice's decisive bid lands in the last second), and in OpenOnly rooms the other OpenOnly copies.

## 2. The card's claims, checked

| Claim (card #89) | Verdict | Evidence |
|---|---|---|
| strat/auction.go +141 lines, new strat/auction_plan.go | **held** | `git diff --numstat 8a00ea1 13e49ff`: auction.go +141 -4, auction_plan.go +54 (test +43), auction_test.go +127 |
| knobs OpenOnly, ZonePlan, ExpectSold (sellProb), inferWeak, MaxWant, LateOnly, all OFF | **held, with a correction** | all OFF: `DefaultAuctionOpts` (auction.go:101) sets none. MaxWant/LateOnly date from 8a00ea1 itself; only their tests are new (58c7e95). InferWeak is fda3bd5 |
| check what the live bot runs (main.go +18, live/auction.go +60, the --cfg fix) | **partly: the card looked at the wrong change** | main.go +18 -2, live/auction.go +60 -5 held. What changes the live bot is d893444: DefaultConfig supply knobs (brain.go:104-111) and live weak-team detection (live/auction.go:432-470). The --cfg fix is inert at the defaults (DefaultAuctionOpts unchanged) |
| cmd/sim/league: frozen snapshots + exploiters, -tune-mix exploiter search | **partly** | league.go + L01-L03: three frozen snapshots (yesterday, this morning's exact-cash version, the 14:00 default); **no exploiter in the league yet**. `-tune-mix clones` (tune.go, main.go) exists: it tunes a config against 19 copies of their default |
| RESEARCH.md +111 lines | **held** | +111 -1 |
| BidAtOpen loses badly (8.71 -> 17.84) | **held (their sim)** | RESEARCH.md:670-675, tuning/ab/bidatopen/summary.txt: final map, 240 games, avg rank elite 8.68 -> 10.60, elite2 9.50 -> 10.18, final 2.74 -> 3.63, hard 2.80 -> 7.06, strong 8.71 -> 17.84; stays OFF |
| patience neutral | **held (their sim)** | RESEARCH.md:619: all 10 cells, max abs(B-A) 0.10 rank; AdaptivePatience stays OFF |
| partial tokenbid/monopoly results | **held, and now further** | RESEARCH.md:680-682: NoTokenBid better in 3/3 final-map cells; e54d9bd adds the default map: identical (4.43 = 4.43, 10.64 = 10.64: the crowded map's scarce profile never makes token bids). Monopoly 0.5: within +-0.13 rank everywhere, neutral |

## 3. Their research since #75, translated where Romanian (what matters for us)

- **Supply (RESEARCH.md:574-576, PREDARE.md cycle 1):** "supplyall" (ContestAfterStuck + SplitOrders) >= premium alone in
  4/4 cells, adopted; `RenewK` left out (inert with SplitOrders); `CashShadow 1` neutral in 7 cells, adopted "as
  insurance for a low-cash restart after an expensive auction".
- **BidAtOpen loses** (NOTE_ECHIPA.md 13:25, translated): "An early bid shows the amount and the snipers beat it by +1
  at the end. Expect openonly / opentok to lose the same way on fields with snipers (strong, hard)." Their smoke had
  OpenOnly winning on crowded fields of early bidders (elite2 12.12 -> 6.62, 8 games, RESEARCH.md:651-653): round-open
  bidders win ties at the common price because ties go to the earlier bid.
- **Their adoption rule** (PROMPT_COLEG_LOOP.md, translated): "240 games, seed 4242, final + default maps; adopt into
  DefaultAuctionOpts only what is >= default on ALL fields tested (< 0.3 rank = noise) and does not raise DNQ.
  Otherwise the knob stays OFF." The field list grew to 9 mixes (elite, elite2-4, random, league, strong, final, hard).
- **League method** (RESEARCH.md:618-627; league.go:1-8): "AlphaStar / PSRO style: frozen snapshots of every version we
  ever adopted plus exploiters (configs tuned to beat our current default). A change is kept only if it also holds
  against the whole league, so opponents get stronger as we do and old weaknesses cannot come back unnoticed."
  Smoke: today's default 5.67, 14:00 snapshot 8.17, this morning 12.57, yesterday 14.57 ("we improved the bot, not
  just weakened the field"). Exploiter search: `-tune-mix clones` = best response to 19 copies of their default.
- **Reference-bot detection** (RESEARCH.md:596-599): the organizers' `playbot` bids exactly 0.3 x balance, or 1 when it
  read the balance in the lobby (a bug), so its spending identifies it from round 1. Smoke in a weak field: no list
  5.67, inferred 4.71, oracle 4.50.
- **Web research** (RESEARCH.md:601-616, 629-646): TAC winners forecast closing prices from observed behaviour and
  best-respond; sniping dominates when bids cannot be withdrawn; worst-of-3 standings = maximin, keep a robust default;
  in Hotelling-style markets a rival-free zone is worth more than its population share.
- **Teammate prompt, ideas queued** (PROMPT_COLEG_IDEI.md, translated): adaptive open/snipe switch from how many rivals
  bid early; a closing-price model per store value from closed rounds ("bid = store value minus the value of the best
  later alternative at its estimated price"); zone "seed + denial" bids; combine live detection with InferWeak.
- "Sim not deterministic" (e71d537): their A/B noise floor is larger than their 0.3-rank rule assumes.

## 4. The port (bot/internal/zoo/covaliu, commit 735f012)

- `covaliu` = 13e49ff live: `DefaultParams` gains ContestAfterStuck, SplitOrders, CashShadow 1; `LiveWeak` (our name)
  ports noteLeadLocked/weakTeamsLocked on the core driver's auction calls (a round opened, changed or closed; time left
  = EndsAtMs - NowMs on the server clock; a winner first seen in `Closed` counts as a snipe). No intel: every game here is
  their round 1. The supply code paths were already ported verbatim in #75 (diffed again against brain.go:472-850 @13e49ff:
  identical up to logging and their price-oracle experiment).
- `bidAmount` = BidAmountOpts @13e49ff (auction.go:223-491) with every knob: MaxWant, InferWeak, ExpectSold/sellProb,
  Monopoly, MultiZone, LateOnly, AdaptivePatience/selectiveField, ZonePlan (auction_plan.go), NoTokenBid. Not ported:
  BidAtOpen (loses in their own A/B), IgnoreWeakList (their test switch). OpenOnly: one bid of BidAmount at first sight of
  a round, no SureWin test, never a snipe or probe; a round first seen <= 400 ms before its deadline falls back to the
  snipe path, as theirs does (live/auction.go:360-369). Theirs waits up to 400 ms for the leaderboard first; ours has the
  balances already.
- Names: `covaliu` (13e49ff), `covaliu-8a00` (#75's covaliu), `covaliu-d9ff`, `covaliu-agg`, `covaliu-cons`, and knob
  variants set exactly as their own A/B queue or archetypes set them: `covaliu-notoken` {NoTokenBid},
  `covaliu-open` {OpenOnly}, `covaliu-opentok` {OpenOnly, NoTokenBid} (queue-c3.sh:9-10), `covaliu-zone` {ZonePlan 0.3}
  (queue-c3.sh:12), `covaliu-maxwant` = eOneStore {MaxWant 1, SkipQuantile 0.9, NoTokenBid, Alpha 1} and `covaliu-late`
  = eLateOnly {LateOnly 0.3, NoTokenBid} (cmd/sim/main.go:86-87). Any of their configs loads verbatim as params.
- Tests (`bot/internal/zoo/covaliu/covaliu_v2_test.go`): exact bids derived by hand for NoTokenBid (0 vs 3,300),
  MaxWant (88,014 / 0), LateOnly (0 with 13 rounds left, 66,014 with 12), ZonePlan (their planView: 30,414 at 0.8,
  11,414 at 0.3, 0 elsewhere, 28,514 knob off), sellProb (3/7 and 1), Neighbor switched on by a detected weak team
  (3,300 -> 66,014; covaliu-8a00 stays at 3,300), OpenOnly at open (66,014 sent at once; opentok sends nothing and never
  snipes); their own inferWeak, selectiveField and weak_test cases ported. `cd bot && go test ./...` passes.
- Tuner (commit 9d7553f): the `covaliu` room in bot/cmd/tune/rooms.go now holds covaliu:2 + covaliu-notoken:1 +
  covaliu-opentok:1 (their default plus their two likeliest next defaults).

## 5. Measurements

`team/reports/2026-12-05-rival-covaliu-v2-gauntlet.py --copies N` = `arena/gauntlet.py` with N adversary houses
replacing N of the 5 vanilla-opus-v2 (4 = the gauntlet itself), then `team/reports/2026-12-05-rival-covaliu-rooms.py`
(#75) for the paired **total**-score change of spice (sum room / sum control - 1, 95 % t-interval over per-game
differences). 96 games per cell, preset finals, map visible. Resolution ~+-3 % here; differences under 2 % are noise.
"tail" = games below -25 %. DNQ was 0 for spice in every cell. Adversary columns are per house.

### 5.1 Four copies, finals40, seed 89000 (lab #6211, #6188, #6189)

Control: 276,887 / 1,251,572 / 3,326,844 at T=50/200/500, rank 1.53 / 1.23 / 1.29, 2 stores, paid 81,981, 594 customers.

| room | T=50 | T=200 | T=500 | tails 50/200/500 | spice paid / customers | adversary paid, stores, rank at T=500 |
|---|---|---|---|---|---|---|
| covaliu (13e49ff) | -1.7 % [-4.2, +0.9] | **-8.1 % [-10.8, -5.4]** | **-8.1 % [-11.3, -4.9]** | 3 / 8 / 8 | 76,846 / 552 | 52,119, 2.00, 7.18 |
| covaliu-8a00 | -2.0 % [-4.4, +0.3] | **-8.6 % [-11.2, -6.0]** | **-8.2 % [-11.4, -5.0]** | 3 / 7 / 9 | 76,362 / 552 | 50,748, 2.00, 7.14 |
| covaliu-notoken | **-7.7 % [-10.5, -5.0]** | **-15.0 % [-18.2, -11.9]** | **-14.6 % [-18.3, -11.0]** | 12 / 24 / 28 | 73,777 / 489 | 76,960, 1.99, 6.62 |
| covaliu-opentok | **-7.0 % [-10.4, -3.6]** | **-13.4 % [-17.1, -9.8]** | **-13.8 % [-17.9, -9.6]** | 8 / 22 / 23 | 74,336 / 501 | 73,965, 1.68, 8.45 |
| covaliu-open | -0.1 % [-3.0, +2.7] | **-6.2 % [-9.2, -3.2]** | **-6.5 % [-9.8, -3.1]** | 1 / 7 / 10 | 76,741 / 563 | 54,718, 2.00, 7.44 |
| covaliu-zone | -1.6 % [-4.3, +1.0] | **-8.4 % [-11.1, -5.6]** | **-8.7 % [-11.8, -5.7]** | 3 / 10 / 10 | 77,240 / 551 | 57,355, 2.00, 7.33 |
| covaliu-maxwant | **-5.3 % [-8.8, -1.8]** | **-12.5 % [-16.5, -8.5]** | **-12.1 % [-17.0, -7.3]** | 7 / 22 / 27 | 69,342 / 477 | 84,288, 1.00, 11.77 |
| covaliu-late | +2.4 % [-0.7, +5.5] | -1.2 % [-4.6, +2.1] | -0.5 % [-4.1, +3.1] | 4 / 6 / 7 | 80,199 / 565 | 76,436, 1.71, 10.46 |

- 13e49ff vs 8a00ea1: the same cost to spice within 0.5 points and the same spice stores (552 customers both); the
  adversary itself is not stronger in our sim (T=500: 1.86M vs 1.87M per house). The new supply defaults and Neighbor
  from round 1 change neither. **NoTokenBid replicates #75 on fresh seeds** (#75: -7.7 / -13.5 / -11.3 %): every variant
  that drops the token bids (notoken, opentok, maxwant) takes the top stores from spice (customers 477-501 vs 594). The
  worst games are store losses: g85 finals40-06, opentok, T=200: 251 customers instead of 704, -65 %; g7 finals40-08,
  maxwant: 214 vs 647, -64 %.
- OpenOnly alone is milder than the default (-6.2 % vs -8.1 % at T=200, inside each other's intervals): its bids are
  visible from round open, so spice answers them. LateOnly makes covaliu harmless (and a worse bot: rank 10.5, 1.71
  stores per house). ZonePlan 0.3 changes nothing measurable. MaxWant (one store, whole budget) hurts spice but ranks
  covaliu 11.8: a spoiler, not a contender.

### 5.2 Auction-timing stress: jitter 150 ms, clock skew 100 ms, 4 copies, finals40 (lab #6198, #6214)

Control 1,238,250 / 3,319,618, rank 1.32 / 1.35. Covaliu houses now send ~3.1 late bids per game.

| room | T=200 | T=500 | tails 200/500 |
|---|---|---|---|
| covaliu | **-9.1 % [-12.5, -5.7]** | **-9.0 % [-12.7, -5.4]** | 14 / 19 |
| covaliu-notoken | **-17.7 % [-21.5, -13.9]** | **-19.0 % [-23.2, -14.7]** | 34 / 38 |
| covaliu-opentok | **-14.8 % [-18.5, -11.1]** | **-15.1 % [-19.4, -10.9]** | 23 / 22 |
| covaliu-open | **-7.6 % [-11.0, -4.2]** | **-8.6 % [-12.4, -4.8]** | 12 / 16 |

Network noise does not rescue spice: the losses are the same or 1-4 points worse (spice ends with 541 customers in the
covaliu room vs 552 without jitter).

### 5.3 One copy (Sunday's situation), with strong neutral bots as a reference

| suite (seed) | room | T=200 | T=500 | tails | adversary rank 200/500 |
|---|---|---|---|---|---|
| finals40 (89200), #6212-6213, #6217-6218 | covaliu | -1.5 % [-3.6, +0.5] | -0.7 % [-3.2, +1.9] | 0 / 0 | 6.84 / 4.91 |
| | covaliu-notoken | -1.6 % [-3.3, +0.1] | -1.2 % [-3.5, +1.0] | 0 / 0 | 6.15 / 4.21 |
| | covaliu-opentok | -0.8 % [-2.7, +1.1] | -0.4 % [-2.8, +2.1] | 0 / 1 | 6.93 / 5.04 |
| | covaliu-open | -1.1 % [-2.8, +0.6] | -1.1 % [-3.5, +1.4] | 0 / 1 | 6.40 / 4.43 |
| | vanilla-gemini-v3 (ref) | -1.7 % [-3.6, +0.1] | -1.1 % [-3.3, +1.2] | 2 / 2 | 4.40 / 7.43 |
| | vanilla-opus-v3 (ref) | -0.6 % [-2.0, +0.9] | -1.0 % [-2.7, +0.6] | 2 / 2 | 9.27 / 8.61 |
| likely (89100), #6196-6197, #6215-6216 | covaliu | **-4.0 % [-7.0, -1.1]** | **-4.7 % [-7.8, -1.6]** | 3 / 6 | 6.78 / 5.74 |
| | covaliu-8a00 | **-4.3 % [-7.2, -1.4]** | **-4.6 % [-7.8, -1.4]** | 4 / 6 | 6.44 / 5.57 |
| | covaliu-notoken | **-4.0 % [-7.0, -1.1]** | **-4.1 % [-7.3, -0.9]** | 4 / 6 | 5.11 / 4.01 |
| | covaliu-opentok | -3.1 % [-6.8, +0.7] | -3.0 % [-6.8, +0.7] | 6 / 5 | 6.59 / 5.53 |
| | covaliu-open | -1.8 % [-5.0, +1.5] | -1.7 % [-5.1, +1.6] | 2 / 2 | 7.83 / 6.66 |
| | vanilla-gemini-v3 (ref) | **-3.6 % [-6.6, -0.5]** | -3.1 % [-6.3, +0.1] | 7 / 6 | 3.67 / 3.88 |
| | vanilla-opus-v3 (ref) | -0.2 % [-1.5, +1.1] | -0.9 % [-2.4, +0.6] | 1 / 1 | 11.03 / 11.15 |

One covaliu house costs spice what one strong generic bot costs: nothing measurable on finals40, ~4 % on likely (fewer
stores per house, so any competent rival takes a store spice wanted). The notoken variant is the strongest covaliu here
(rank 4.0 at T=500 on likely, 4.2 on finals40), still behind spice (rank 1.3-2.1).

## 6. Where spice is exposed now

1. **Last-landing bidders that keep their budget for the top stores.** That is the whole measured loss: 4 such houses
   take 15 % of spice's score; 1 takes nothing. Sunday risk = how many teams converge on "sealed late snipe, no cheap
   token bids, full budget on the best stores". covaliu is one; their research reads the same literature everyone
   reads ("sniping dominates").
2. **Invisible config.** Since 0387257 covaliu can switch NoTokenBid / OpenOnly in `config.local.json` without a commit.
   arena/rival_check.py (#82) diffs GitHub; it will not see that. Treat `covaliu-notoken` as their Sunday default.
3. Their weak-team detection never flags spice, so their Neighbor weighting does not target us.
4. No new exposure from their supply changes: spice's stores, customers and paid prices are unchanged against 13e49ff
   vs 8a00ea1.

## 7. Bait assessment (update)

Still their real working bot: the same two authors (CovaliuStefan 10, CovaliuMihai-Sarmis 5 commits since 8a00ea1), autosync commits every ~30 min with A/B logs that match the notes, a
Claude Code loop prompt for the teammate, the live path wired end to end. The only thing hidden is by design and
harmless to them: `config.local.json`. Nothing in spice should key on their constants; the cells above already vary
the knobs they are testing.

## 8. Lessons from their method

- **The league with frozen snapshots and exploiters** is the most transferable idea: a change must hold against every
  earlier version and against configs tuned to beat the current one. Our tuner plays zoo fields only; it never
  tests a candidate against earlier spice versions, nor searches the best response to spice.
- **"Worst field wins"**: they adopt only what is >= default on all 9 fields. We judge on pooled totals; a per-room
  floor (no room below control by more than the noise) is a cheap guard against a gain in one field paid for in another.
- **Detect the reference bot by its spending** (0.3 x balance, or 1): cheap, exact, works from round 1.
- **Visible early bids lose to snipers** (their BidAtOpen: rank 8.71 -> 17.84): consistent with spice's sealed late bid.

## 9. Counter-proposals (card drafts; not filed, not coded here)

1. **Spice auction: keep the top-2 targets against late bidders without token bids.**
   Goal: recover at least half of the 4-copy covaliu-notoken loss (-15 % at T=200/500) without paying for it elsewhere.
   Idea, rival-agnostic: closed rounds show who won which store at what price (`Closed[].PricePaid`); when rivals with
   free slots and budget have been taking stores spice targeted at prices above spice's last bid, raise the cap on the
   remaining top-2 targets toward their value over the expected game length (#75 proposal 1, now with a concrete
   adversary). Acceptance: `arena/gauntlet.py --baseline spice --us spice@<variant> --rooms
   covaliu,covaliu-notoken,covaliu-opentok,covaliu-maxwant,<the 20 default rooms>` at T=50/200/500, 96 games, fresh seeds:
   ab_total >= 0 overall, covaliu-notoken room improves by >= 7 points at T=200/500, no room below -2 %, T=50 not
   negative, DNQ 0; repeat at `--jitter 150 --clock-skew 100`. Files: bot/internal/spice/auction*.go (+ tests).
   Do not touch: the zoo.
2. **Tuner: a league of frozen spice snapshots plus exploiters.**
   Goal: tuning that cannot regress against earlier spice versions and is tested against best responses to spice.
   Work: (a) `bot/params/league/*.json` = every merged spice param set (snapshot on merge); a `league` room in
   bot/cmd/tune/rooms.go with them; (b) an exploiter mode in bot/cmd/tune that tunes a zoo bot's params (covaliu first:
   Alpha, ShareBase, SkipQuantile, NoTokenBid, LeadShiftMs) to **minimise spice's total score**; the winners join the
   league. Acceptance: one exploiter that costs spice >= 5 points more than covaliu-notoken in the 4-copy finals40 cell;
   `bot/cmd/tune/README.md` documents the rule "adopt only if >= control in every room within noise". Files:
   bot/cmd/tune/**, bot/params/league/**. Do not touch: bot/internal/spice/**.
3. **Rival watch for hidden config.** Goal: on Sunday, know whether covaliu flipped auction knobs that never reach
   GitHub. Work: arena/rival_check.py flags any change of `DefaultAuctionOpts` and any RESEARCH line with
   "adopt"/"Sunday"; a between-rounds script reads the real auction log (closed-round prices per team) and reports
   per rival: token wins (stores won for < 5 % of their balance), wins landing in the last second, average price of
   their first store. Acceptance: run on our league JSONL of the covaliu vs covaliu-notoken rooms, it tells them apart
   in >= 90 % of games. Files: arena/rival_check.py, arena/auction_profile.py (new).
4. **Reference-bot detection for spice (low priority).** Goal: weigh a store's zone-mates by how weak their owners are,
   with weak = spending 0.3 x balance or exactly 1 (organizers' playbot), or early-lead-never-snipe. Acceptance: gauntlet
   A/B with a room of reference bots (`ref` x 4) and the default rooms: ab_total >= 0, ref room >= +2 %. Files:
   bot/internal/spice/auction*.go. Their own smoke gain was 5.67 -> 4.71 rank in a weak field; ours is unmeasured.

## 10. Sunday watch list

- `DefaultAuctionOpts` (strat/auction.go:101) gaining `NoTokenBid` (expected: it passes their rule) or `OpenOnly`
  (their `openonly`/`opentok` A/Bs were due ~15:30 / ~17:20 local, RESEARCH.md:678).
- RESEARCH/NOTE_ECHIPA lines with "adoptat" (adopted) or "duminică" (Sunday).
- Live: covaliu's first store price. ~66,0xx (+ jitter) on a top store = default; no cheap (~3.3k) wins in early
  rounds = NoTokenBid is on, whatever GitHub says.
