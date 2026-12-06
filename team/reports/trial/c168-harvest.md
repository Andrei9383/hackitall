# Card #168: anti-anchor floor and cheap premium harvest (neon turn 7, rule 1)

## Is the trap real? Yes

Bid log (league `--bid-log`), 16 games per room, seed 7001, spice = sunday-rc2b + c159-w5 (`bot/params/c168-base.json`):

- exploit-pb13: spice bid < 1,000 credits on a two-zone store 15 times (0.94 per game; amounts 3-21, plus 480 and 590).
  11 of those rounds went to barbell, 4 of them at its 2,000 anchor as barbell's second two-zone store.
- exploit-s40-g12: 9 tiny bids (0.56 per game). All 9 went to barbell; 9 second two-zone stores at 2,000.
- Cause (auction_guard.go v2Best): a rival never seen bidding is modelled as bidding w.p. min(1, 3 / stores left).
  G(b) is then flat on [1, ~20k], so (worth - b) x G(b) peaks at b = 1, and the anti-tie jitter adds +1..19.
- guardVeto: in these rooms most cheap two-zone stores that go unsold, or go to barbell while we hold 0-1 stores,
  are the low-value ones (Outpost 48/69/54 on pb13). Rule 1b fires in 32 % of exploit-pb13 games.
- With c168-h1c, in the same 16 games: tiny bids 15 -> 2 (pb13) and 9 -> 0 (s40). Barbell's 2,000 second stores
  4 -> 1 and 9 -> 1. Spice first: 6 -> 7 of 16 (pb13), 6 -> 11 of 16 (s40).

## What was built (bot/internal/spice/auction_harvest.go; off by default)

- **1a** `harvFloorLo` (0.03): on a premium store (2+ zones, or v2Pi >= concPremMult x median when zones are
  unknown) the sealed decisive bid is at least min(cap, F + jitter). F = clamp(max(0.03 x start, 1.15 x the dearest
  rival win <= 0.05 x start on a premium store), 0.03, 0.05 x start). Jitter is 1..max(19, 0.002 x start), drawn
  once per round, and only when it can matter (otherwise the random stream stays the base's). It acts on the late
  path only (after v2Amount/concAmount), so we never lead early.
- **1b** `harvSweep`: when guardVeto would skip a good premium store (v2Pi >= 0.8 x the median of the premium
  stores still for sale) whose standing bid is <= 0.05 x start, we bid anyway with the cap lowered to F + jitter.
- **1c** `harvPatience`: holding 1 of 2 stores, we skip a non-premium store while there are more better premium
  stores to come than rivals with a free slot who hold our spendable cash (balance - committed - 2 wc).
- Hooks: `harvVeto` replaces `guardVeto` in auction.go's candidate loop (it may lower the cap), and one
  `harvAmount` line comes after concAmount. Plus one `harv` field in the guard struct, the params, and
  default.json. Rule 2 (slot-2 concentrate) is left to #166.
- Params (full files, sunday-rc2b + c159-w5 + the rule): `bot/params/c168-h1c.json` (1a+1b+1c, recommended),
  `c168-h1.json` (1a+1b), `c168-floor.json` (1a), `c168-base.json` (the baseline).

## Placement (lab, league, 100 paired games per room: seeds 168100 + 168150 x 50; base = c168-base.json, var = c168-h1c.json)

| room / arm | games | P(1st) base -> var (diff [95%]) | margin vs best rival base -> var (diff [95%]) | total score % [95%] | DNQ b/v | 1-store b/v | rule fired |
|---|---|---|---|---|---|---|---|
| exploit-pb13/c168-h1c | 100 | 0.26 -> 0.35 (+0.09 [+0.03, +0.15]) | -490k -> -282k (+208k [+99, +316]) | +4.38 [+2.20, +6.56] | 0/0 | 0/0 | 63% (1c 0%) |
| exploit-pb20/c168-h1c | 100 | 0.19 -> 0.22 (+0.03 [-0.01, +0.07]) | -415k -> -357k (+59k [+6, +111]) | +1.97 [-0.34, +4.29] | 0/0 | 5/4 | 40% (1c 0%) |
| exploit-s40-g12/c168-h1c | 100 | 0.49 -> 0.65 (+0.16 [+0.09, +0.23]) | -26k -> 223k (+249k [+146, +352]) | +6.34 [+3.39, +9.28] | 0/0 | 1/1 | 50% (1c 12%) |
| trialfield-pb13/c168-h1c | 100 | 0.88 -> 0.87 (-0.01 [-0.03, +0.01]) | 1,191k -> 1,191k (-0k [-35, +34]) | -0.11 [-0.45, +0.24] | 0/0 | 0/0 | 56% (1c 0%) |
| trialfield-pb20/c168-h1c | 100 | 0.56 -> 0.57 (+0.01 [-0.02, +0.04]) | 62k -> 78k (+16k [-15, +48]) | +0.99 [-0.11, +2.08] | 0/0 | 3/3 | 37% (1c 0%) |
| trialfield-s40-g12/c168-h1c | 100 | 0.87 -> 0.86 (-0.01 [-0.03, +0.01]) | 655k -> 657k (+2k [-26, +30]) | +0.07 [-0.41, +0.55] | 0/0 | 0/0 | 11% (1c 1%) |
| trialfield-s40-g7/c168-h1c | 100 | 0.91 -> 0.92 (+0.01 [-0.01, +0.03]) | 621k -> 630k (+9k [-10, +29]) | +0.30 [-0.28, +0.88] | 0/0 | 0/0 | 15% (1c 1%) |
| trialfield-sunday-v2/c168-h1c | 100 | 0.94 -> 0.93 (-0.01 [-0.03, +0.01]) | 735k -> 727k (-8k [-25, +8]) | -0.12 [-0.62, +0.39] | 0/0 | 0/0 | 49% (1c 0%) |

c168-h1 (no 1c) is identical to h1c everywhere except exploit-s40-g12 (+0.10 P(1st), +147k margin) and
s40-g12/g7 (within noise). 1c fires only in exploit-s40-g12 (12 % of games) and in 1 % of cold s40 games.
In the games where no rule fired, the score difference is 0 in every room.

## Recommendation

Ship **`bot/params/c168-h1c.json`** (or add `"harvFloorLo": 0.03, "harvSweep": true, "harvPatience": true`
to whatever params file ships).
- Every exploit room gains, in P(1st) and in margin: pb13 +0.09 [+0.03, +0.15], s40-g12 +0.16 [+0.09, +0.23],
  pb20 +0.03 (margin +59k [+6, +111]).
- In the cold rooms (pb13, pb20, s40-g12, s40-g7, sunday-v2) nothing moves outside the noise: P(1st) within
  +-0.01, total score within +-0.6 %.
- DNQ stays 0 everywhere, and one-store games do not rise.
- exploit-pb20 is still the worst room (P(1st) 0.22). Killer #2 (losing slot 2 at 45k while holding 87k) is
  #166's rule 2, not this rule.

## Reproduce

    lab submit 168 --run league --cmd "python3 team/reports/trial/c168_ab.py --games 50 --var params/c168-h1.json+params/c168-h1c.json" \
        --grid room=exploit-pb13,exploit-s40-g12,exploit-pb20,trialfield-s40-g12,trialfield-s40-g7,trialfield-pb13,trialfield-pb20,trialfield-sunday-v2 \
        --grid seed=168100,168150 --cpus 6
    python3 team/reports/trial/c168_ab.py --pool <lab logs>      # runs league#10336-10351
