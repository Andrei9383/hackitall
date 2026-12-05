# Supply premiums (card #95): drop the flat premiums, keep a small learned one, outbid the tick-0 crowd by one

Question: spice pays premiums over the drills' listed prices (6.5 % of its contract spend, 355k per game at T=500).
What do they buy, and does paying less win?

Short answer: **they mostly buy nothing.** At T=500, 71 % of the premium spend goes on contracts that would have
activated at the listed price anyway, 13 % on contracts that queued despite it, 16 % buys the activation; and every
premium is prepaid for all of a contract's ticks (up to 50) while it matters at one activation pass. Dropping the
flat premiums (`offerPremium` 1 -> 0, `busyPremium` 2 -> 0) and capping the learned one at 2 (`maxPremium` 6 -> 2)
gains **+5.6 % total score at T=500** [5.1, 6.1] on finals40 (8 rooms x 128 games, fresh seeds), +6.4 % on the
likely maps, +6.6 % over the 21 gauntlet rooms, with fewer tail games, and wins at T=50 (+1.8 %) and T=200 (+3.9 %)
too. Raising the tick-0 premium to 3 (one above the +2 crowd) on top adds a small, consistent gain at short games
(+0.6 % [0.3, 0.9] at T=50 vs the same without it, +0.7 % [0.4, 1.1] under network jitter) and nothing measurable at
T=500 (+0.2 % [-0.2, +0.5]). Proposed default (separate commit): `{"offerPremium":0, "busyPremium":0, "maxPremium":2,
"tick0Premium":3}` = `bot/params/c95-Bs-t0p3.json`: **+5.8 % [5.3, 6.3] at T=500, +2.4 % [1.9, 3.0] at T=50,
+4.2 % [3.8, 4.6] at T=200** on finals40. The structural variant (learned premium only on evidence) is no better at
T=500 and worse at short games; the model's cost premium (`costPremium`, decoupled here) is not where the gain is.

**The risk:** on two synthetic supply-stress maps the flat premiums are what wins the drill race, and dropping them
loses badly: `starved` (drills at 9 % of the usual capacity) -29 % at T=50 / -50 % at T=500, `avg-trap-low` (the only
cheap capacity is 12 % of the total, the rest costs 5x) -51 % at T=50 / -5 % (n.s.) at T=500. Over the whole supply
suite (14 maps) the proposal is -0.9 % [-2.6, +0.9] at T=50 and +1.9 % [0.5, 3.3] at T=500, with more tail games at
T=50 (27 vs 12). Organizer-like maps (Default and the likely maps: capacity / demand 1.25; finals40 0.50-1.83) all
gain, the tight finals40 maps included (+4.8 % at T=500). Section 5 and the open items have the follow-up.

## 1. Why the premiums cost money

How a contract is bought (engine and fast sim agree):

- Signing prepays the whole contract: offered price x quantity x duration (`ContractService.java:90-110`). A premium
  of +1 on a 50-tick contract is paid 50 times, at signing.
- The premium is used once: at the first activation pass, the tick after signing, a drill's queue activates by
  offer, highest first, whole quantities only (`SimulationEngine.java:298-327`; ties by contract id in
  `sim/engine.go`). Activation runs before the expiry of active contracts, so the free capacity a bot sees when it
  signs is exactly what the next pass hands out. After activation the premium buys nothing; it keeps being "paid"
  for every remaining tick because it was prepaid.
- So the cost grows with the contract length and the benefit does not: contracts last up to 10 % of the game
  (5 ticks at T=50, 50 at T=500). This is why removing the flat premiums is worth +1-2 % at T=50 and about +5.5 %
  at T=500 (section 4).

Where spice adds premiums (`bot/internal/spice/supply.go`, `offer()`, all on main since before 00e813d):

| Source (report key) | Rule | Default |
|---|---|---|
| `offer` | every drill priced at or below the clearing drill (`sp.Price <= pc`) | +1 (`offerPremium`) |
| `busy` | such a drill below `pc` with ACTIVE use >= 60 % of capacity (`busyUtil`) | +2 (`busyPremium`, at most pc - price) |
| `t0` | tick 0, drills below `pc` | +2 (`tick0Premium`, at most pc - price) |
| `bump` | learned per drill after a missed first activation (`noteMiss`): half-way to the clearing price, at least +1 over the missed offer, at most `maxPremium` 6; minus 1 per 10 ticks (`premDecayTicks`) | 0 until a miss |
| `queued` | the drill shows demand queued (`queuedVisibility`) | only if the game sets `exposeQueuedDemand` (default false, `GameProperties.java:75`; off in every cell here) |

Freed-slot renewal (`freedSlotRenew`) is off by default, so renewals are ordinary new contracts and get the same
premiums as above.

The premium buys nothing when:

1. **The contract would have activated anyway (idle).** "Contested" here means only "priced at or below the
   clearing drill", and "busy" means 60 % of the drill is used by active contracts. Neither says whether the
   contracts signed in the same tick exceed the free capacity, which is the only thing the pass decides.
2. **It is too small to beat the crowd (missed).** Rivals that offer more (opus-v2 always +2, gemini-v2/v3 learned
   premiums up to +12/+16, gemini-v3 +3 at tick 0, baiter +7) still go first; the premium is paid and the contract
   queues anyway.
3. **After the first pass**, on every tick of a long contract (above).
4. **The learned bump** applies to every later contract at that drill for 10 ticks per step, including small ones
   that fit beside the crowd that queued us.

Engine telemetry (new, `sim/engine.go` `premiumTelemetry`): at each contract's first activation pass, its premium
is classed as **idle** (it would have activated at the listed price, the rest of the queue as it was), **decisive**
(it would not) or **missed** (it did not activate even with the premium). Spice's report splits the same spend by
source. Base arm (main's defaults), finals40, 8 rooms (control, covaliu, covaliu-notoken, gta67, gta67-v2, baiter,
cornerer, pebble) x 128 games, seeds 95000-95127, per game:

| T | Premium per game | Share of contract spend | Idle | Decisive | Missed | `offer` | `busy` | `bump` | `t0` (decisive) | Lab run |
|---|---|---|---|---|---|---|---|---|---|---|
| 50 | 34,120 | 6.05 % | 60 % | 29 % | 11 % | 15,967 | 8,456 | 8,732 | 969 (487) | #6569 |
| 200 | 127,113 | 6.45 % | 69 % | 20 % | 11 % | 44,781 | 63,247 | 17,979 | 1,109 (511) | #6570 |
| 400 | 282,193 | 6.39 % | 71 % | 16 % | 12 % | 93,157 | 154,555 | 33,371 | 1,113 (501) | #6571 |
| 500 | 354,772 | 6.46 % | 71 % | 16 % | 13 % | 113,832 | 199,990 | 39,839 | 1,113 (510) | #6568 |
| 600 | 426,779 | 6.57 % | 71 % | 16 % | 14 % | 133,551 | 242,884 | 49,234 | 1,113 (505) | #6572 |

(`offer` + `busy` + `bump` + `t0` = the premium per game; the source is the component that set the offer.)

What this says:

- **The flat premiums are 89 % of the spend** (busy 56 %, offer 32 % at T=500). The learned bump, the
  "sticky escalation" the card started from, is 11 %.
- **Only 16 % buys anything at T=500** (29 % at T=50). 71 % is idle: at the listed price the contract would still
  have fitted, behind everything that signed that tick with a higher offer. 13 % is lost outright: the contract queued anyway (the crowd offered more).
- The share of contract spend is the same at every length (6.0-6.6 %), but the score it costs grows with T,
  because a decisive premium saves queue ticks once while it is paid for up to 50 ticks.
- **The baiter** (zoo port, one listed+7 bait per tick on the cheapest drill with room) raises spice's premium
  spend by 17 % at T=500 (407k vs 347k in control, as in the discovery's +16 %). The rise is in the flat premiums
  (offer +36k, busy +36k), not in the learned bump, which falls (31.6k vs 43.3k, 25 vs 32 escalations per game):
  a 2-tick bait for 15 % of the free room rarely makes spice miss. 81 % of the baiter-room premium is idle.
- The rest of the field pays premiums too: 210k per rival house per game at T=500 (opus-v2 +2 always).

## 2. What changed in the code (default-off or output-only, except the default commit 14c4002)

| Commit | What |
|---|---|
| 7640d57 | spice: report keys `premium_spend`, `premium_<source>` (t0, bump, busy, offer, unc, queued, freed, blind, other) on accepted Signs and `premium_miss` / `premium_miss_t0` on contracts that missed their first pass; `tick0Premium` no longer capped by `maxPremium` (the caps were shared: `maxPremium` 2 silently cut `tick0Premium` 3 to 2; same offers whenever tick0Premium <= maxPremium, i.e. at the defaults 2 <= 6); `costPremium` (default 1) = the premium the world model adds to the unit cost (store values, auction, prices, working capital), which used to be `offerPremium` itself, so an offer change moved the auction too; `premEvidence` (default false), the structural variant (below); variant files `bot/params/c95-*.json`; tests `bot/internal/spice/premium_test.go` |
| 5ac3074 | zoo `baiter` (`bot/internal/zoo/baiter`, port of the sabotage audit's scratch bot): one listed+7 contract per tick on the cheapest drill with >= 10 free, 15 % of its free capacity (3-80 units), 2 ticks; flat 30 % bid. Registered, so `--rooms baiter` works |
| 8c6eaf5 | sim telemetry: `premiumSpend`, `premiumIdle`, `premiumDecisive`, `premiumMissed`, `premiumT0`, `premiumT0Decisive` per house (output only) |
| a143a3d, 730f652, 90f830e | `team/reports/95/`: `run.py` (gauntlet + one `PG95` line per game in the log), `analyze.py` (pairs arms game by game from `lab logs`), `identity_check.py` |
| 14c4002 | **the proposed default** (separate commit): `offerPremium` 0, `busyPremium` 0, `maxPremium` 2, `tick0Premium` 3 in `DefaultParams` and `bot/params/default.json`; the old premiums in `bot/params/c95-pre.json`; tests that exercise the escalation pin the old premiums, `TestDefaultPremiums` pins the new ones |

**Structural variant (`premEvidence`)**, no new constants: the learned bump is kept only while there is evidence
the drill is crowded, and only for a contract the crowd would stop:

- window: the bump is dropped (not decayed by 1 per 10 ticks) once `premDecayTicks` (10) ticks pass without a
  miss at that drill;
- size: at a miss, what got ahead of us is at least `free at signing - our quantity + 1` (free = the drill's
  visible free capacity minus what we placed there before it in the same tick). A later contract that fits beside
  that (`q <= free now - placed - block`) goes at the premium-free offer; a bigger one pays the bump;
- the tick-0 premium is untouched. The `c95-S` file also drops the flat `offerPremium` and `busyPremium` (as B);
  `maxPremium` stays 6.

**Bit-identity at default params, before 14c4002** (`team/reports/95/identity_check.py`, local, 32 games per cell, seeds
95900-95931, T=500 and T=50, rooms control, warrior, covaliu, gta67, pebble, plus 32 scenario games): main's
merge-base build vs this branch, and this branch with and without `bot/params/default.json`: identical in 11 of
11 cells x 2 comparisons (every score, store, telemetry and report value except the new `premium*` keys and the
strategy label). Negative control: default vs `c95-Bs` differs in 32/32 games of control T=500, control T=50 and the scenarios.

## 3. Variants and method

| Arm | Params file | What it tests |
|---|---|---|
| base | (main's defaults) | offer +1, busy +2, tick 0 +2, learned up to +6 |
| Bs | `c95-Bs.json` `{"offerPremium":0,"busyPremium":0,"maxPremium":2}` | the discovery's B, supply side only (`costPremium` stays 1) |
| B | `c95-B.json` = Bs + `"costPremium":0` | the discovery's B exactly: the old code also lowered the model's unit cost (prices, store values, auction) |
| t0p3 | `c95-t0p3.json` `{"tick0Premium":3}` | tick-0 tie-break alone |
| Bs-t0p3 | `c95-Bs-t0p3.json` = Bs + `"tick0Premium":3` | both (possible only with the independent tick-0 cap) |
| S | `c95-S.json` `{"offerPremium":0,"busyPremium":0,"premEvidence":true}` | structural: learned premium on evidence only, up to +6 |

Every arm is its own lab run of `team/reports/95/run.py` (= `arena/gauntlet.py`, preset finals, maps visible) with
the same seeds; the sim is deterministic, so `analyze.py` pairs the arms game by game. Every effect below is the
**paired change of total score**, sum(variant) / sum(base) - 1, with a 95 % t-interval over games; rooms of one cell
are summed per game first (they share seeds). Tails: games of a non-control room more than 25 % below the BASE
arm's control score in the same game (gauntlet's A/B rule), variant count vs base count. "Means" = control +
covaliu + covaliu-notoken + gta67 + gta67-v2.

| Cell | Seeds | Rooms | T | Purpose |
|---|---|---|---|---|
| main | finals40 95000-95127 | control, covaliu, covaliu-notoken, gta67, gta67-v2, baiter, cornerer, pebble (x 128) | 50, 200, 400, 500, 600 | means (D17: T=500 primary) |
| tails | finals40 97000-97031 | the 20 gauntlet rooms + control (x 32) | 50, 500 | tails, room spread |
| likely | likely 96000-96127 | control, covaliu, gta67, baiter (x 128) | 50, 500 | organizer-like maps |
| supply | supply suite 98000-98127 | control, baiter, pebble (x 128) | 50, 500 | tight / odd drill structures |
| jitter | finals40 99000-99127, `--jitter 150 --clock-skew 100` | control, baiter (x 128) | 50, 500 | tick-0 timing under network noise |

Lab runs (all passed, card #95):

| Cell | base | Bs | B | t0p3 | Bs-t0p3 | S |
|---|---|---|---|---|---|---|
| main T=50 | #6569 | #6639 | #6579 | #6641 | #6643 | #6645 |
| main T=200 | #6570 | #6575 | #6580 | #6585 | #6590 | #6595 |
| main T=400 | #6571 | #6576 | #6581 | #6586 | #6591 | #6596 |
| main T=500 | #6568 | #6638 | #6578 | #6640 | #6642 | #6644 |
| main T=600 | #6572 | #6577 | #6582 | #6587 | #6592 | #6597 |
| tails T=50 / 500 | #6647 / #6646 | #6649 / #6648 | - | #6651 / #6650 | #6653 / #6652 | #6655 / #6654 |
| likely T=50 / 500 | #6657 / #6656 | #6659 / #6658 | - | #6661 / #6660 | #6663 / #6662 | #6665 / #6664 |
| supply T=50 / 500 | #6667 / #6666 | #6669 / #6668 | - | #6671 / #6670 | #6673 / #6672 | #6675 / #6674 |
| jitter T=50 / 500 | #6629 / #6628 | #6631 / #6630 | - | #6633 / #6632 | #6635 / #6634 | #6637 / #6636 |

Reproduce: save `lab logs <run>` of the runs into a folder, then `python3 team/reports/95/analyze.py logs/*.txt`
(`--base c95-Bs` for the variant-vs-Bs table, `--by-map`, `--by-room`).

## 4. Results

### finals40, 8 rooms x 128 games (main cell), total score vs base [95 % CI]

| Arm | T=50 | T=200 | T=400 | **T=500** | T=600 |
|---|---|---|---|---|---|
| B | +1.1 [+0.5, +1.6] | +3.7 [+3.2, +4.2] | +5.7 [+5.1, +6.2] | **+5.7 [+5.2, +6.3]** | +5.9 [+5.3, +6.4] |
| Bs | +1.8 [+1.3, +2.3] | +3.9 [+3.5, +4.4] | +5.4 [+4.9, +5.9] | **+5.6 [+5.1, +6.1]** | +5.7 [+5.2, +6.1] |
| Bs-t0p3 | +2.4 [+1.9, +3.0] | +4.2 [+3.8, +4.6] | +5.5 [+5.0, +6.0] | **+5.8 [+5.3, +6.3]** | +5.8 [+5.4, +6.3] |
| S | +0.9 [+0.3, +1.5] | +3.5 [+3.0, +3.9] | +5.6 [+5.1, +6.1] | **+5.7 [+5.2, +6.3]** | +5.9 [+5.5, +6.4] |
| t0p3 | +0.7 [+0.5, +1.0] | +0.3 [-0.0, +0.5] | +0.1 [-0.1, +0.4] | **+0.0 [-0.2, +0.3]** | +0.0 [-0.3, +0.3] |
| "means" rooms, T=50 / T=500 | B 0.0 [-0.6, +0.7] / +5.5 [+4.9, +6.2]; Bs +0.8 [+0.2, +1.4] / +5.5 [+4.9, +6.1]; Bs-t0p3 +1.3 [+0.7, +1.9] / +5.5 [+4.9, +6.2]; S -0.3 [-0.9, +0.4] / +5.6 [+4.9, +6.2]; t0p3 +0.5 [+0.2, +0.8] / +0.1 [-0.2, +0.4] |||||
| tail games (base) T=50 / 200 / 500 | base 18 / 44 / 66; B 22 / 39 / 50; Bs 20 / 44 / 50; Bs-t0p3 19 / 36 / 49; S 24 / 49 / 47; t0p3 16 / 42 / 63 |||||

Base control score per game: 273k (T=50), 1.24M (T=200), 3.36M (T=500). With B, Bs, Bs-t0p3 or S every room gains at T>=400 (+3.0..+7.7 %, all CIs
above 0); at T=200 the covaliu rooms gain only -0.3..+1.3 % (mostly n.s.), the other rooms +3.5..+5.4 %. At T=50 the covaliu rooms are the weak spot: covaliu-notoken
B -2.1 % [-3.0, -1.1], Bs -0.9 % [-1.9, -0.0], Bs-t0p3 -1.0 % [-1.9, +0.0], S -2.4 % [-3.4, -1.3]; covaliu
Bs-t0p3 +0.1 % [-0.8, +1.1].

Bs-t0p3 by room, T=500 / T=50: control +5.7 [4.6, 6.9] / +2.7 [1.8, 3.7]; baiter +6.7 [5.6, 7.8] / +4.3 [3.6, 4.9];
cornerer +4.9 [3.7, 6.1] / +5.2 [4.4, 6.0]; pebble +6.9 [5.8, 8.0] / +3.2 [2.3, 4.1]; covaliu +4.1 [3.1, 5.2] /
+0.1 [-0.8, 1.1]; covaliu-notoken +3.5 [2.3, 4.7] / -1.0 [-1.9, 0.0]; gta67 +6.4 [5.3, 7.5] / +1.4 [0.6, 2.2];
gta67-v2 +7.4 [6.4, 8.3] / +3.1 [2.4, 3.8].

### The variants against Bs (same games): what each extra piece adds

| vs Bs | main T=50 | main T=200 | main T=500 | main T=600 | tails T=50 / 500 | likely T=50 / 500 | jitter T=50 / 500 | supply T=50 / 500 |
|---|---|---|---|---|---|---|---|---|
| + tick0Premium 3 (Bs-t0p3) | **+0.6 [+0.3, +0.9]** | +0.3 [-0.0, +0.5] | +0.2 [-0.2, +0.5] | +0.2 [-0.1, +0.5] | +0.6 [-0.0, +1.1] / +0.3 [-0.1, +0.8] | +0.2 [-0.1, +0.5] / +0.1 [-0.0, +0.3] | **+0.7 [+0.4, +1.1]** / +0.3 [-0.1, +0.8] | **+1.7 [+1.1, +2.4]** / +0.9 [-0.1, +1.9] |
| + premEvidence, cap 6 (S) | **-0.9 [-1.1, -0.7]** | **-0.5 [-0.7, -0.2]** | +0.1 [-0.3, +0.5] | +0.2 [-0.1, +0.5] | -0.8 [-1.2, -0.5] / +0.5 [+0.2, +0.9] | -0.6 [-0.8, -0.4] / +0.1 [-0.1, +0.4] | -0.7 [-0.9, -0.4] / +0.3 [-0.3, +0.8] | -0.4 [-1.3, +0.4] / +2.4 [+0.5, +4.4] |
| + costPremium 0 (B) | **-0.7 [-0.9, -0.5]** | -0.3 [-0.5, +0.0] | +0.1 [-0.2, +0.4] | +0.2 [-0.1, +0.5] | - | - | - | - |

- **tick0Premium 3** never loses and adds a little at short games, consistently on independent seeds (main,
  tails, jitter). It works as the card guessed: with Bs the tick-0 premium is decisive in 93 % of its spend
  (877 of 946 credits per game at T=500) vs 46 % at +2. Caveat: on the real engine only 3 of 16 runs got a contract
  out at tick 0 (noise report); at tick 1 the setting does nothing.
- **The structural variant** saves another 23k of premium per game at T=500 (20k vs 43k) and pays it back in
  queueing: 620 vs 470 queued contract-ticks, cancel penalties 135k vs 121k. Net zero at T>=400, a loss at T<=200.
  The learned bump is too small a part of the bill (11 %) for a smarter rule to matter.
- **costPremium 0** (the part of the discovery's B that moved prices and the auction) changes nothing at T=500 and
  costs 0.7 % at T=50. The discovery's B gain is the supply side.

### Other maps, tails, network noise

| Cell | Bs | Bs-t0p3 | S | t0p3 | Tail games (base) |
|---|---|---|---|---|---|
| tails, 21 rooms x 32, T=500 | +6.6 [+5.8, +7.5] | +7.0 [+6.1, +7.9] | +7.2 [+6.1, +8.2] | +0.3 [-0.1, +0.8] | Bs 17, Bs-t0p3 13, S 14, t0p3 23 (25) |
| tails, 21 rooms x 32, T=50 | +2.1 [+1.3, +3.0] | +2.7 [+1.7, +3.7] | +1.3 [+0.2, +2.3] | +1.0 [+0.3, +1.7] | 9, 9, 10, 9 (10) |
| likely, 4 rooms x 128, T=500 | +6.4 [+5.8, +6.9] | +6.5 [+6.0, +7.1] | +6.5 [+5.9, +7.0] | -0.1 [-0.3, +0.2] | 21, 20, 19, 25 (24) |
| likely, 4 rooms x 128, T=50 | +1.9 [+1.4, +2.5] | +2.1 [+1.5, +2.6] | +1.4 [+0.8, +1.9] | +0.3 [+0.0, +0.7] | 11, 14, 14, 17 (16) |
| jitter 150 / skew 100, 2 rooms x 128, T=500 | +6.7 [+6.1, +7.4] | +7.1 [+6.5, +7.7] | +7.0 [+6.2, +7.8] | +0.5 [-0.1, +1.0] | 0, 0, 0, 1 (0) |
| jitter 150 / skew 100, 2 rooms x 128, T=50 | +2.5 [+2.0, +3.0] | +3.3 [+2.7, +3.8] | +1.9 [+1.3, +2.4] | +0.8 [+0.4, +1.2] | 1, 1, 1, 1 (1) |
| supply suite, 3 rooms x 128, T=500 | +1.0 [-0.5, +2.5] | +1.9 [+0.5, +3.3] | +3.4 [+1.8, +5.1] | -1.2 [-2.9, +0.4] | 18, 16, 14, 13 (14) |
| supply suite, 3 rooms x 128, T=50 | -2.5 [-4.3, -0.8] | -0.9 [-2.6, +0.9] | -3.0 [-4.8, -1.1] | +1.4 [+0.7, +2.2] | 31, 27, 33, 6 (12) |

In the 21-room cell Bs-t0p3 gains in every room at T=500 (lowest: mirror +5.4 %, follower and sniper +5.6 %); at
T=50 every room's point estimate is positive (lowest capholder +1.0 % [-0.3, +2.3]).

**Tight maps.** finals40's four maps below capacity / demand 1 (finals40-04, -05, -07, -15: 0.61, 0.50, 0.75, 0.86;
32 of the 128 games) gain less than the rest but still gain at T>=200: Bs-t0p3 +4.8 % [3.3, 6.3] at T=500
(the other maps +6.1 %), +3.1 % [1.9, 4.3] at T=200, +0.9 % [-0.5, +2.3] at T=50 (Bs -0.3 %, B -1.5 % [-2.7, -0.3],
S -1.6 % [-2.8, -0.4] there). The supply suite (synthetic stress maps, 9-10 games per map x 3 rooms) is where the
flat premiums earn their keep:

| Supply map | cap / demand | base rank | Bs-t0p3 T=50 | Bs-t0p3 T=500 (rank) |
|---|---|---|---|---|
| starved | 0.11 | 8.6 (T=50), 6.5 (T=500) | -28.9 % [-51.7, -6.1] | -49.8 % [-93.3, -6.3] (6.5 -> 10.6) |
| avg-trap-low (6 tiny drills at ~8, 2 big at 40) | 1.25 | 2.9, 4.5 | -50.6 % [-59.0, -42.3] (2.9 -> 6.3) | -4.9 % [-18.6, +8.9] |
| scarce | 0.33 | 1.9, 2.5 | +2.5 % [-2.4, +7.4] | +0.9 % [-2.6, +4.5] |
| one-drill-scarce | 0.55 | 3.9, 2.2 | +3.5 % [+1.4, +5.6] | +6.0 % [+5.4, +6.6] |
| two-tier | 1.25 | 4.7, 3.7 | -5.4 % [-9.4, -1.5] | +9.4 % [+5.1, +13.7] |
| rich (drills ~400) | 1.25 | 9.0, 11.0 | -3.8 % [-7.5, -0.1] | -1.2 % [-4.2, +1.8] |
| penny (drills 1-3) | 1.25 | 6.3, 2.9 | +13.8 % [+10.6, +17.0] | +55.7 % [+42.5, +68.9] |
| cheap-pebble, many-small-drills, wide-spread, flat-prices, glut, one-drill, avg-trap-high | 1.25-4.98 | | +1.1..+12.4 % | -0.2..+11.2 % |

Where the race for a drill decides everything (starved: every drill oversubscribed all game; avg-trap-low at T=50:
5-tick contracts re-race the only profitable capacity every 5 ticks) a +1/+2 premium wins it from a field that
offers +0..+2, and nothing else in spice replaces it: the learned bump reacts only after a miss and the drill is
then avoided for 3+ ticks. S (bump up to +6 on evidence) recovers part of it at T=500 (starved -36 %, avg-trap-low
+18 %), not at T=50.

### Where the T=500 gain comes from (main cell, per game, all 8 rooms)

| Arm | Score | Premium | Contract spend - refunds | Cancel penalties | Queued contract-ticks | Units sold |
|---|---|---|---|---|---|---|
| base | 3,495,845 | 354,772 | 5,128,978 | 90,353 | 147 | 226,733 |
| Bs | 3,692,489 | 42,880 | 5,036,755 | 120,637 | 470 | 233,296 |
| Bs-t0p3 | 3,698,070 | 44,297 | 5,035,394 | 119,950 | 472 | 233,311 |
| S | 3,696,565 | 19,787 | 5,036,329 | 135,059 | 620 | 233,925 |

Bs-t0p3 pays 310k less premium per game; more contracts queue (x3.2) and cancel penalties rise by 30k; net of
refunds it spends 94k less on contracts while delivering and selling 2.9 % more units (overflow 217 -> 789 units:
late activations of queued contracts land on top of their replacements). The score gain (+202k per game) is the
sum of the cheaper supply and the extra sales; how much of the extra volume is deliberate is not attributed here.
B (`costPremium` 0) sells 5.7 % more (lower modelled cost -> lower prices) for the same score.

## 5. Conclusion and proposal

- **Worth doing: the default change in 14c4002** (`c95-Bs-t0p3`). It meets the card's bar on the organizer-like
  maps: T=500 +5.8 % [5.3, 6.3] (finals40), +6.5 % [6.0, 7.1] (likely), +7.0 % [6.1, 7.9] (21 rooms); T=400/600
  +5.5 / +5.8 %; no loss at T=50 (+2.4 %) or T=200 (+4.2 %) beyond one room's noise (covaliu-notoken -1.0 %
  [-1.9, +0.0] at T=50); tail games down in the 21-room cell (13 vs 25 at T=500, 9 vs 10 at T=50) and in the main
  cell (49 vs 66). Under network jitter it gains more, not less.
- **Not worth it:** the structural `premEvidence` (no gain at T=500, -0.5..-0.9 % at T<=200 vs Bs); `costPremium` 0;
  tick0Premium 3 alone (+0.0 % at T=500; it is a T=50 tool and live it only matters when we sign at tick 0).
- **The cost to weigh before approving:** on maps where supply is the binding constraint for the whole room
  (starved, 9 % capacity) or the only profitable capacity is a sliver (avg-trap-low), the proposal falls up to 4 ranks (starved
  T=500: 6.5 -> 10.6; avg-trap-low T=50: 2.9 -> 6.3).
  None of the organizer-style maps measured is like that (the Default map and the likely maps have capacity / demand
  1.25; finals40's tightest is 0.50 and gains), but the final maps are unknown. A premium that pays only where the
  priority is worth it (big gap to the next drill, or the whole room short of capacity) should keep both; it is
  proposed as a follow-up card, not built here.

## 6. Notes

- Local arm64 (Mac) and lab builds differ in a few games (3 of 8 control games at T=500 here: the same code and
  params, scores off by 0.1-2.3 %; probably floating-point contraction on arm64). Local-vs-local and lab-vs-lab
  pairs are exact (the new default reproduces the `c95-Bs-t0p3` arm 8/8 locally, both builds on the Mac). Never pair
  a local run with a lab run.
- The discovery's numbers hold up on fresh seeds: B +5.3 % [4.2, 6.4] at T=500 (scratch) vs +5.7 % [5.2, 6.3] here;
  B at T=50 +0.1 % (scratch) vs +1.1 % [0.5, 1.6] (all rooms) / 0.0 % (means); tick0Premium 3 alone at T=500 +0.8 %
  [0.2, 1.5] (scratch, seed 9600) vs +0.0 % [-0.2, +0.3] here: that one did not replicate at T=500.
