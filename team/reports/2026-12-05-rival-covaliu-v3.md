# Rival team "covaliu" v3: their HEAD c4d3c06, delta from card #89 (card #103)

Source: github.com/CovaliuMihai-Sarmis/hackitall, `spicebot/`, read at **c4d3c06** (2026-12-05 15:09 local), 21 commits
after #89's 13e49ff. Read only, never built or run. Their numbers come from their simulator (average rank of 20,
lower is better); ours from our league via `team/reports/rival-v3/bench.py` (gauntlet field or the strong
20-house field of #99, paired with a control room on the same games). Previous reports:
`2026-12-05-rival-covaliu.md` (#75), `2026-12-05-rival-covaliu-v2.md` (#89).

## TL;DR

- **What their live bot runs changed, as #89 predicted:** `DefaultAuctionOpts` now has **NoTokenBid** (f7e44c7,
  14:03, their A/B ">= default 6/6") and **InferWeak** (418e9ed, 14:47: a rival spending like the organizers'
  reference bot counts as weak for Neighbor). Everything else new is OFF.
- **Measured (paired TOTAL score, 128 games per cell, fresh seeds, T=500, DNQ 0 everywhere):**
  - one covaliu house (Sunday's case), strong field: **-3.8 % [-6.5, -1.1] finals40, -3.7 % [-6.8, -0.5] likely**.
    It ranks **4.1 / 4.3 of 20**, the best covaliu version we have measured (13e49ff: 4.6 / 6.6). Spice still
    ranks first or second (1.45 / 2.57).
  - four houses (gauntlet field): **-15.7 % [-19.2, -12.2] finals40, -5.8 % [-9.9, -1.7] likely**. The 13e49ff
    version: -10.3 % / +2.5 % (ns). With jitter 150 ms + clock skew 100 ms: -14.6 % / -11.4 %.
  - Game length does not change the picture: one copy costs -2.2 / -2.7 % (finals40) and -4.6 / -3.7 % (likely) at
    T = 400 / 600.
- **Same mechanism as #75/#89:** with no token bids it keeps its whole budget for the top stores and lands the
  last bid, so spice loses top stores (finals40 4 copies: 495 customers vs 590 in control, paid 74k vs 83k).
- **Their simulator's "elite" archetypes do not transfer.** eSniperMax and eOpenGreedy (their #3-4) are weak
  houses here (rank 9-12, 1.0-1.2 stores). eConserv / eAggr (= our covaliu-cons / covaliu-agg) are about as strong
  as their default. HardScarce changes nothing on finals40 (kappa = 1.0 < 1.2) and almost nothing on likely.

## 1. What changed between 13e49ff and c4d3c06 (21 commits, 13:34-15:09 local)

| Commit | What | Live effect |
|---|---|---|
| f7e44c7 | **Adopt NoTokenBid** in DefaultAuctionOpts (tokenbid A/B: final/strong 8.73 -> 7.45, hard 2.96 -> 2.49, final 2.85 -> 2.61) | **yes** |
| 418e9ed | **Adopt InferWeak** (inferweak-r1: default/weak 5.65 -> 4.66, rest noise, DNQ 0) | **yes** |
| 9ace7a6 | TokenSecondOnly / TokenMinQ knobs (smarter token bids) | none (OFF) |
| 0b07128 | HardScarce knob: with teams x maxStores / stores >= K, a harder scarce profile (share 0.5/0.65, alpha 0.9, failsafe 0.35) | none (OFF); ed235f0: partial A/B on their default map 11.04 -> 4.01 |
| 349f509 | EndKappa, HarvestLast, NoLateSubmit (playing-phase levers) | none (OFF) |
| 349f509, c4d3c06 | live ZONE_PARALLEL support (batched rounds, one bid at a time, re-bid ~2.5 s before deadline) and 4 bug fixes | only if the organizers run parallel rounds |
| 40a84f2 | their sim is now deterministic (map generation iterated a Go map) | none |
| 7575239, e86376b, 7b319aa | league: Lx01 "undercut exploiter", L04 snapshot (= 14:30 default with NoTokenBid); BOTI.md (stats of every sim bot); mix elite5 | none |

Unknown, as before: `config.local.json` (gitignored) can switch any knob on Sunday without a commit.

## 2. The port (`bot/internal/zoo/covaliu`)

- `covaliu` = c4d3c06 live default (DefaultParams gains NoTokenBid, InferWeak). `covaliu-13e4` = #89's `covaliu`.
  #89's knob variants (`covaliu-notoken`, `-open`, `-opentok`, `-zone`, `-maxwant`, `-late`) stay on the 13e49ff base,
  so #89's numbers still describe them.
- New knobs ported (all OFF by default): HardScarce* (auction.go:399-408 @c4d3c06), TokenSecondOnly / TokenMinQ (497),
  EndKappa and NoLateSubmit (brain.go). Not ported: HarvestLast (OFF, in no archetype), the ZONE_PARALLEL live path
  (our sim runs rounds in sequence).
- New seats: `covaliu-open2` (OpenOnly on today's default, their queue-c4 test), `covaliu-hard` (eScAggr: HardScarceK 1.2),
  `covaliu-snipermax`, `covaliu-opengreedy`, `covaliu-twofast` (their elite archetypes, BOTI.md). `covaliu-agg` /
  `covaliu-cons` are their eAggr / eConserv (BOTI #1-2) and now sit on today's base.
- Tests (`covaliu_v3_test.go`): defaults, no token on a skipped store (3,300 -> 0), TokenSecondOnly (0 without a store,
  824 with one), TokenMinQ (0 on q 0.36, 3,300 on q 1.44), HardScarce (39,614 vs 24,764 on a 30-store map, no effect at
  40 stores). `cd bot && go test ./...` passes.
- Tuner: the `covaliu` room in `finalsRooms` = covaliu:2 + covaliu-open2:1 + covaliu-hard:1 (weight 1, unchanged;
  commit eb0d5cd). **Finals tune scores from this merge on are not comparable with older ones.**

## 3. Measurements

`python3 team/reports/rival-v3/bench.py --field F --copies N --suite S --ticks 500 --games 128 --seed X --rooms ...`:
total = (sum room / sum control) - 1 for spice over the same games, 95 % t-interval from per-game differences;
"tail" = games below -25 %. Adversary columns are per house. Lab runs #6815-6822.

### 3.1 One copy, strong field (closest to Sunday), seed 103100

| room | finals40 total | tail | covaliu rank / stores | likely total | tail | covaliu rank / stores |
|---|---|---|---|---|---|---|
| **covaliu (c4d3c06)** | **-3.8 % [-6.5, -1.1]** | 7 | 4.11 / 1.98 | **-3.7 % [-6.8, -0.5]** | 14 | 4.28 / 1.98 |
| covaliu-13e4 | **-4.1 % [-6.7, -1.4]** | 8 | 4.64 / 2.00 | -0.5 % [-3.1, +2.1] | 4 | 6.58 / 1.96 |
| covaliu-hard | **-4.0 % [-6.7, -1.3]** | 8 | 4.19 / 1.98 | **-3.8 % [-7.0, -0.6]** | 14 | 4.05 / 2.00 |
| covaliu-open2 | -1.3 % [-4.2, +1.6] | 8 | 5.88 / 1.64 | **-4.3 % [-7.7, -0.9]** | 13 | 5.94 / 1.84 |
| covaliu-agg | **-3.5 % [-6.2, -0.8]** | 6 | 5.41 / 1.87 | -2.2 % [-5.3, +0.9] | 12 | 5.18 / 2.00 |
| covaliu-cons | **-4.4 % [-7.1, -1.7]** | 7 | 4.34 / 2.00 | -0.3 % [-3.5, +2.9] | 6 | 5.47 / 1.91 |
| covaliu-snipermax | -2.4 % [-5.2, +0.3] | 8 | 9.04 / 1.00 | -0.9 % [-4.0, +2.2] | 12 | 10.66 / 1.23 |
| covaliu-opengreedy | +0.2 % [-2.4, +2.8] | 7 | 11.18 / 1.00 | +1.7 % [-1.5, +4.8] | 9 | 12.47 / 1.22 |
| covaliu-twofast | **-3.9 % [-6.8, -1.1]** | 13 | 9.48 / 2.00 | -1.0 % [-3.3, +1.3] | 6 | 11.17 / 1.96 |

Control: spice 3.14 M (rank 1.34) on finals40, 2.73 M (rank 2.00) on likely. Spice ranks 1.45 / 2.57 with the
covaliu house in the room. T = 400 / 600 (seed 103150, #6821-6822): covaliu -2.2 % [-4.3, -0.1] / -2.7 % [-4.8, -0.5]
finals40, -4.6 % [-7.7, -1.4] / -3.7 % [-6.8, -0.6] likely; covaliu-13e4 -2.3 / -2.7 % and -3.2 / -2.7 %.

### 3.2 Four copies, gauntlet field, seed 103400 (#6815-6816)

| room | finals40 total | tail | spice customers | likely total | tail |
|---|---|---|---|---|---|
| control | - | 0 | 590 | - | 0 |
| **covaliu (c4d3c06)** | **-15.7 % [-19.2, -12.2]** | 35 | 495 | **-5.8 % [-9.9, -1.7]** | 18 |
| covaliu-13e4 | **-10.3 % [-13.3, -7.3]** | 16 | 548 | +2.5 % [-0.6, +5.5] | 6 |
| covaliu-hard | **-15.9 % [-19.4, -12.3]** | 38 | 495 | **-6.8 % [-10.9, -2.7]** | 19 |
| covaliu-open2 | **-13.7 % [-17.0, -10.4]** | 29 | 504 | **-4.2 % [-8.3, -0.1]** | 21 |
| covaliu-cons | **-13.5 % [-16.8, -10.1]** | 28 | 503 | -3.2 % [-6.7, +0.3] | 12 |
| covaliu-snipermax | **-13.3 % [-17.0, -9.6]** | 29 | 480 | **+7.5 % [+2.9, +12.1]** | 9 |
| covaliu-agg | **-9.8 % [-13.2, -6.3]** | 21 | 543 | +0.1 % [-3.5, +3.6] | 13 |
| covaliu-opengreedy | **-7.7 % [-11.6, -3.7]** | 25 | 487 | **+6.1 % [+1.7, +10.6]** | 9 |
| covaliu-twofast | **-2.9 % [-5.8, -0.1]** | 6 | 575 | -0.6 % [-4.0, +2.8] | 20 |

Jitter 150 ms + clock skew 100 ms (seed 103450, #6819-6820): covaliu **-14.6 % [-18.9, -10.4]** / **-11.4 % [-14.9, -7.9]**,
covaliu-13e4 -9.5 % / -1.8 %, covaliu-hard -13.1 % / -12.6 %, covaliu-snipermax -10.2 % / -1.1 %.

Worst game: finals40-09 g120, 4 covaliu: -61 % (1.98 M -> 0.77 M, rank 1 -> 10), spice ends with 219 customers instead
of 653 after paying 25 k instead of 92 k: it was priced out of both top stores and filled its slots with weak ones.

## 4. Reading

1. **Their adoption of NoTokenBid makes their bot the version we measured as the worst for spice in #89**
   (covaliu-notoken there: -14.6 % with 4 copies; here -15.7 %). With one copy it costs a few percent on both suites,
   about what one strong generic rival costs (#89: vanilla-gemini-v3 -1.1 / -3.1 %).
2. **It is now a contender, not a spoiler:** rank ~4 of 20 in the strong field, 2.2-2.4 M per house vs spice's
   2.7-3.1 M. It does not beat spice on average in any cell.
3. **Their sim and ours disagree on the auction archetypes.** Their top archetypes (snipe the best store with the
   whole budget, open-bid greedy) end with one store in our engine copy and rank 9-12. Their own note says their sim
   was not deterministic until 40a84f2 (13:42); BOTI.md is 24 games, seed 11. Our engine copy follows the organizers'
   code; we do not copy their conclusions.
4. Network noise makes the 4-copy likely cell worse for spice (-5.8 % -> -11.4 %): late-landing bidders gain when
   our last bid lands late.

## 5. Exposure and proposals

- The exposure is the one #89 named (counter-proposal 1 there, now cards #100/#78/#72): spice loses top stores to
  late bidders without token bids who keep their whole budget. Any auction change should be measured against
  `--rooms covaliu` (4 copies, finals40 and likely, also with `--jitter 150 --clock-skew 100`); the tune room now
  holds today's covaliu.
- One copy is what Sunday has. Its cost is real but small (~ -4 %, both suites, T 400-600). The 4-copy cells are
  stress tests: they show what happens if several teams converge on "no token bids, last-second bid, whole budget".

## 6. Sunday watch list

- `DefaultAuctionOpts` gaining `OpenOnly` (their FEP verdict so far: OFF, field-dependent) or `HardScarceK`
  (partial A/B wins on their crowded default map; inert on 40-store maps).
- RESEARCH/NOTE_ECHIPA lines with "adoptat" (adopted).
- Live tell: covaliu's first store at ~66,0xx with **no cheap wins** in early rounds = today's default.
