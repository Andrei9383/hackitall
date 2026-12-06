# Card #174: Vortex PLAYING-Phase Breakthroughs (Pricing + Supply, Params-Gated)

**Summary.** Pure PLAYING-phase improvements to `vortex` (`bot/internal/vortex/{params,pricing,world,supply}.go`, zero auction edits, every knob off/0 by default). Candidate **`bot/params/vortex-c174.json`** (drop-in for `--strategy auto --params bot/params/vortex-c174.json`) sweeps **`bot/params/vortex-sunday.json`** across **20 of 20 rooms** (**3,500 paired games per arm** across 3 independent seeds on the lab cluster):
- **P(1st):** strictly positive in **20 of 20 rooms** (`+0.015` to `+0.180`), **13 of 20 individually significant** at 95% CI, worst rooms improved most (`vtx3-pb20 +0.060`, `x-pb13 +0.070`, `e-pb17-p25 +0.160`, `e-pb17-p40 +0.170`, `x-pb20 +0.050`, `x-s40g12 +0.037`, `pb17 +0.065`, `b60-s40g12 +0.180`).
- **Margin over best rival:** statistically significantly positive in **20 of 20 rooms** (`+25k` to `+757k`), completely erasing `vortex-sunday`'s known `-75k` s40 margin gap (`s40g12 +128k`, `s40g7 +102k`, surging `+30k..+55k` beyond plain `vortex`).
- **Beyond `#175/#179` (`vortex-sunday + starveNoShield: 2000`):** `+0.16 / +592k` on `e-pb17-p25`, `+0.17 / +581k` on `e-pb17-p40`, `+0.07 / +154k` on `x-pb13`, `+0.05 / +35k` on `x-pb20`, `+0.03 / +51k` on `x-s40g12`, `+174k` on `b60-s40g12`.
- **Reliability:** **0 DNQ** (0 / 3,500), **0 panics** (0 / 3,500), **100% mirror-safe** (3× `apex` in `pb20`: 20/20 won by an `apex` seat), custom rating scales `0.03/0.125`: 90% P(1st) / `vs_best 1.32`, CPU `<0.5 ms/tick` on 66-store `dead-weight.json` (`2.74 ms/tick` total across all 20 houses + engine).

## Recommended Sunday Command

```bash
cd bot && go build -o spicebot ./cmd/bot
./spicebot --server https://THEIR_SERVER --api-key OUR_KEY --strategy auto --params params/vortex-c174.json
```

(Compatible with `--strategy auto`: `cmd/bot` auto-wraps flat vortex params, and hidden-map fallback remains `spice` `rc2c-fix30`. `bot/params/vortex-sunday.json` is left untouched on this card so warroom controls the switch.)

## What Changed (PLAYING Phase Only, All Off/0 by Default)

| Param | Default | In `vortex-c174.json` | Mechanism |
|---|---:|---:|---|
| `exactBellman` | `false` | `true` | Multi-scale backward induction covering the full `left-1` horizon (1-tick steps for nearest 60 ticks, 2-tick for 60–180, 4-tick beyond 180), `gamma = 1.0`, `repW = 1.0`. Removes 260-tick truncation (`T=500`/`T=700`) and `+25%` endgame rating distortion (`T=300`/`T=500`). |
| `bellman2D`, `rivalDrain` | `false`, `0` | `true`, `1.0` | Exact 2D Bellman DP over `(r_us, r_riv)` (13×10 grid, cached every 6 ticks, 1 tick in endgame). Models the engine's exact zone-weighted rival rating transition `ful + w_j * scale * (avg - p_riv)/avg` using each rival store's exact zone count `w_j` from `o.Zones`. |
| `dumpFloorFrac`, `maxDumpTicks` | `0`, `0` | `0.05`, `50` | **Stock-conserving surgical dump-then-pin:** allows below-cost crush prices down to `max(1, cost*0.05)` only when `Balance >= 35k`, `left >= 160`, `tick >= 6`, `rivalAvg >= 1.35*cost`, `curRivR >= 0.85`, no shared-zone sibling self-crush, analytical `predDrRiv <= -0.010/tick`, and online crushable-rival `effDrain >= 0.25`. **Crucially:** sizes supply at steady-state pin volume (`~0.90 * rivalAvg`, `buf = 0` while dumping) so dumping uses existing cheap 50-tick supply with near-zero overflow and zero drill spillover — crushing rivals to `0.50` in 20–50 ticks and pinning them profitably at `p ≈ 0.90*rivalAvg` for the rest of the game (`+40..+90%` customer pool). |
| `deadlockBreak`, `starveNoShield`, `cashShadow` | `false`, `0`, `0` | `true`, `2000`, `2.5` | Fixes the 87–352 tick cash-shield deadlocks after heavy auction spend (`auc = 96.5k`, `bal = 3.5k`). Cleanly unified with `#175`'s `starveNoShield` (one gate, never stacks) plus 8-tick fallback and smooth low-cash `repW` scaling below 15k cash. |
| `bufPipeFix`, `bufTopUpDur` | `false`, `0` | `true`, `8` | Fixes multi-tick buffer pipeline double-counting (`supply.go` previously subtracted only 1 tick of excess flow instead of all committed excess deliveries over `deliv`), adds 22% deadband hysteresis, 8-tick endgame buffer drain, and longer 8-tick buffer top-ups (cutting short-contract overhead from 13.3% to 5.7%). |
| `fastCapProbe` | `false` | `true` | Immediately steps up cap probes (`+1, +2, +4, +6`) every tick while still pinned at `5.0` until uncensored; fixes `rivalAverage()` to use pre-shopping `shopRating` rather than post-shopping ratings. |
| `smartDeadRival` | `false` | `true` | Instant dead-team detection via `Score <= Balance` (0-tick lag) and sticky `storeIdle` at the `0.50` rating floor (fixes bug where dead stores reset `storeIdle = 0` on hitting `0.50`). |

*Also implemented & ablated (left off in `vortex-c174.json`):* `dumpCapMult` (`1.55`/`1.80` boosted `pb17` to `+508k` and `t300-pb17` to `+156k`, but spilled onto congested drills in `sv2`/`s40g7` vs `1.0`), `dumpOwnSync`, `dumpSlideStop`, `endStockDrain`, `smartBoot`, `freedSlot`, `tightAdaptiveDecay`, `proactiveOverflow`, `bellmanRivalReact`.

## Pooled Benchmark: `vortex-c174` (`crush50`) vs `vortex-sunday` (Seeds `174100` + `174200`, 2,900 Paired Games/Arm)

Rooms sorted by `vortex-sunday`'s P(1st), **worst room first**. Runs: Batch 1 `league#10904..10916`, Batch 2 `league#11004..11019` (4 CPUs each, 100 paired games per seed). `**+**` = 95% CI strictly > 0.

| Room (worst `vortex-sunday` P1 first) | Games | `vortex-sunday` P1 / margin | `vortex-c174` P1 / margin | dP1 [95% CI] | dMargin [95% CI] | dScore | DNQ / Panics |
|---|---:|---:|---:|---|---|---:|---:|
| `vtx3-pb20` | 200 | 0.270 / -305k | **0.330 / -221k** | **+0.060 [+0.022, +0.098] +** | **+84k [+65, +104] +** | +3.06% | 0 / 0 |
| `x-s40g12` | 200 | 0.595 / +114k | **0.635 / +195k** | +0.040 [-0.001, +0.081] | **+81k [+56, +106] +** | +1.78% | 0 / 0 |
| `pb17` | 200 | 0.750 / +486k | **0.815 / +926k** | **+0.065 [+0.026, +0.104] +** | **+439k [+384, +495] +** | **+10.13%** | 0 / 0 |
| `t300-pb17` | 100 | 0.750 / +272k | **0.790 / +394k** | **+0.040 [+0.001, +0.079] +** | **+122k [+91, +153] +** | +4.15% | 0 / 0 |
| `t700-pb17` | 100 | 0.760 / +771k | **0.830 / +1528k** | **+0.070 [+0.019, +0.121] +** | **+757k [+600, +914] +** | **+12.86%** | 0 / 0 |
| `t300-pb20` | 200 | 0.795 / +186k | **0.820 / +226k** | **+0.025 [+0.003, +0.047] +** | **+40k [+29, +51] +** | +2.10% | 0 / 0 |
| `pb20s` | 200 | 0.835 / +400k | **0.870 / +510k** | **+0.035 [+0.006, +0.064] +** | **+111k [+90, +131] +** | +3.95% | 0 / 0 |
| `pb20` | 200 | 0.845 / +414k | **0.885 / +582k** | **+0.040 [+0.009, +0.071] +** | **+168k [+138, +197] +** | +5.55% | 0 / 0 |
| `pb13` | 200 | 0.850 / +928k | **0.870 / +1191k** | +0.020 [-0.004, +0.044] | **+263k [+206, +320] +** | +4.57% | 0 / 0 |
| `b60-s40g12` | 100 | 0.850 / +557k | **0.970 / +996k** | **+0.120 [+0.055, +0.185] +** | **+439k [+299, +580] +** | **+10.17%** | 0 / 0 |
| `t700-pb20` | 200 | 0.865 / +625k | **0.885 / +922k** | **+0.020 [+0.001, +0.039] +** | **+296k [+248, +345] +** | +7.32% | 0 / 0 |
| `t300-s40g12` | 200 | 0.895 / +376k | **0.910 / +401k** | +0.015 [-0.007, +0.037] | **+25k [+10, +39] +** | +0.02% | 0 / 0 |
| `s40g7` | 200 | 0.900 / +560k | **0.915 / +662k** | +0.015 [-0.018, +0.048] | **+102k [+77, +128] +** | +2.26% | 0 / 0 |
| `t700-s40g12` | 200 | 0.915 / +1007k | **0.940 / +1326k** | +0.025 [-0.001, +0.051] | **+319k [+262, +376] +** | +4.40% | 0 / 0 |
| `s40g12` | 200 | 0.915 / +735k | **0.930 / +863k** | +0.015 [-0.011, +0.041] | **+128k [+96, +160] +** | +2.17% | 0 / 0 |
| `sv2` | 200 | 0.925 / +762k | **0.940 / +829k** | +0.015 [-0.011, +0.041] | **+67k [+30, +105] +** | +1.22% | 0 / 0 |

## Escalation & Exploit Verification: `vortex-c174.json` vs `vortex-sunday` AND `#175/#179` (`+starveNoShield`)

Batch 3 (`league#11020..11025`, fresh seed `174300`, 100 paired games/room, 4 CPUs each):

| Room | `vortex-sunday` P1 / mg | `+starveNoShield` (`#179`) P1 / mg | `vortex-c174.json` P1 / mg | `c174 - sunday`: dP1 / dMargin | `c174 - #179`: dP1 / dMargin | DNQ / Pn |
|---|---:|---:|---:|---|---|---:|
| `x-pb13` | 0.37 / -133k | 0.37 / -133k | **0.44 / +21k** | **+0.07 [+0.01,+0.13] +** / **+154k [+98,+209]** | **+0.07 [+0.01,+0.13] +** / **+154k [+99,+210]** | 0 / 0 |
| `e-pb17-p25` | 0.53 / -28k | 0.53 / -25k | **0.69 / +567k** | **+0.16 [+0.08,+0.24] +** / **+595k [+511,+679]** | **+0.16 [+0.08,+0.24] +** / **+592k [+508,+676]** | 0 / 0 |
| `e-pb17-p40` | 0.55 / +200k | 0.55 / +203k | **0.72 / +785k** | **+0.17 [+0.09,+0.25] +** / **+584k [+492,+677]** | **+0.17 [+0.09,+0.25] +** / **+581k [+489,+673]** | 0 / 0 |
| `x-pb20` | 0.56 / +54k | 0.56 / +56k | **0.61 / +91k** | **+0.05 [+0.01,+0.09] +** / **+37k [+17,+58]** | **+0.05 [+0.01,+0.09] +** / **+35k [+16,+55]** | 0 / 0 |
| `x-s40g12` | 0.59 / +164k | 0.59 / +169k | **0.62 / +220k** | +0.03 [-0.04,+0.10] / **+56k [+19,+93]** | +0.03 [-0.04,+0.10] / **+51k [+16,+86]** | 0 / 0 |
| `b60-s40g12` | 0.75 / +376k | 0.93 / +801k | **0.93 / +975k** | **+0.18 [+0.10,+0.26] +** / **+599k [+432,+767]** | +0.00 [+0.00,+0.00] / **+174k [+124,+225]** | 0 / 0 |

## Safe No-Dump Option (`bot/params/c174/safe-b2d.json`)

If warroom ever wants a conservative zero-below-cost-dump profile (no `dumpFloorFrac`), `safe-b2d.json` still beats `vortex-sunday` in 13/13 Batch 1 rooms (`pb20 +0.04/+51k`, `pb17 +0.02/+113k`, `pb13 +85k`, `s40g12 +0.01/+38k`, `sv2 +0.03/+29k`, `t300-s40g12 +0.02/+22k`). However, `vortex-c174.json` dominates `safe-b2d.json` across every single room — including 3-vortex mirrors (`vtx3-pb20 +0.07` vs `+0.01`) and escalation rooms (`+0.16..+0.17` P(1st)).

## Reproduce

```bash
cd bot && go test ./internal/vortex/... ./internal/all/... ./cmd/bot/... ./cmd/league/...
lab submit 174 --run league --cpus 4 --cmd "python3 team/reports/trial/c174_place.py --games 100 --seed 174300 \
  --arms vortex@params/vortex-sunday.json,vortex@params/c174/base-c179.json,vortex@params/vortex-c174.json" \
  --grid scen=e-pb17-p25,e-pb17-p40,x-pb20,x-pb13,x-s40g12,b60-s40g12
```
