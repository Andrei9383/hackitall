# Sunday gauntlet (card #139): one fixed test over every real field, the merge set, the full tune

**Status (2026-12-06 ~06:45):** balanced-room P(1st) at T=500 (27 balanced + 13 final-field rooms, 1428 paired
games; 4.6-4.13): main .675, rc2a .749, **rc2b .775** (pin candidate, main ffa0e34 + `params/sunday-rc2b.json`),
rc2c (rc2b + c159-w5 + #166 + #168) .797, rc2c-fixed (#170) .803, vortex (#165, another strategy, unrehearsed)
.865; DNQ 0 everywhere. Every rc2b-based file has a 1-in-2268 collapse from #163's tight supply (4.13, reported on
#163). Rejected: hz (4.7), #169 anti-snipe (4.8). Pin options and S8 lines: 4.9. The user decides; the main
session tags.

## Recommendation

Merge set, in this order:
1. **#131**, merged at 2ae37a3 (the dominant-store rule ON, `c131-dom-gl`: ramp from rho 1.25), with review
   #425's gate: the 700 ms early first bid only at rho >= 3 (`domLeadRatio 3`). Re-check of the gated version
   (section 3.5): +17.10 % [+13.29, +20.91] on the 18 rooms where rho 1.25-2 matters, ALL-x +0.58*, m3 +259 %, no
   room loss; gated = ungated (+0.03 +- 0.04).
2. **I18 = card #147**: ladder-sq-v2 as the default (`ladderPrice 2, rivalCond 2, ladderFitFloor 0.1,
   ladderFitScope 1` in `DefaultParams()` and `default.json`; `ladder-off.json` / `ladder-sq.json` made explicit;
   the ladder tests and claims97's guard-cap test state the parameters they need), **with the scarcity gate
   `ladderMinSph 1.75`** (the ladder off on maps with fewer than 1.75 stores per house: section 3.4). Gated I18
   on #131: +1.73 % [+0.85, +2.61] over 35 rooms, no room loss. Merges after #131 (check#9236 passed on main with
   #131 and #137). Default changes also move the `div` rooms' spice snapshots (partial overlays on the defaults).
3. **#137**, merged (4eebb64). In the sim it is bit-identical to main at the league's network defaults; under a
   700 ms skew its failsafe beats the old rule by 4.65 % (section 5).
4. **#143** (zoo only) any time. It changes the trialfield families (Regular's tick-0 price, R-based price
   curves), so tf/s1/s2 rooms move with it.

Not merged: **#135's rules.** lift75 alone gains nothing (+0.16 % [-0.52, +0.84]); the full rule set loses four
rooms and costs #131 the m3 super-store. Its code conflicts with #131's in `bidCap`/`guardVeto`/`v2Worth` (resolved
on the scratch, card/142); merge it code-only with the rules off only if its owner wants the presets.

| candidate (T=500, paired total-score change, 95 % CI) | overall | without m3 (ALL-x) | T=400 | T=600 | room losses at T=500 | verdict |
|---|---|---|---|---|---|---|
| #131 dom-gl (final default), wave 2, n=1200 | **+8.84 [+6.72, +10.96]** | +0.25 [-0.02, +0.52] | +7.60 [+3.28, +11.92] | (cancelled; dom-lead +9.05*) | none | **ACCEPT** |
| #131 dom-lead (first default), wave 1, n=2204 | +7.76 [+6.28, +9.25] | +0.01 [-0.02, +0.03] | +9.03 [+4.38, +13.67] | +9.05 [+4.42, +13.68] | none | ACCEPT |
| I18 ladder-sq-v2, waves 1+2 pooled, n=3404 | **+2.41 [+1.55, +3.27]** | +2.24 [+1.72, +2.76] | +2.18 [+0.35, +4.01] | +2.31 [-1.00, +5.63] | none | **ACCEPT** |
| #135 lift75 alone, wave 2, n=1200 | +0.16 [-0.52, +0.84] | +0.16 [-0.55, +0.87] | +1.51 [+0.03, +2.99] | (cancelled) | f40/mixed -4.3 | reject |
| #135 full (lift + cheap partner + slot2Fill), wave 1, n=2204 | +1.46 [+0.65, +2.27] | +1.24 [+0.55, +1.92] | +1.91 [+0.01, +3.81] | +0.70 [-1.44, +2.84] | lik/mixed, lik/ra7van, lik/rusher, trial/mixed (-2.9..-4.6) | reject |
| #131 dom-gl + I18 + lift75, wave 2, n=1200 | +10.53 [+8.27, +12.79] | +2.42 [+1.39, +3.45] | +10.03 [+5.29, +14.77] | (cancelled) | div/likely, f40/rusher | reject (lift) |
| #131 dom-lead + #135 + I18, wave 1, n=2204 | +10.69 [+9.09, +12.30] | +3.66 [+2.84, +4.48] | +11.97 [+7.06, +16.89] | +10.11 [+4.97, +15.25] | none | (#135 part rejected) |

Key facts behind the verdicts:
- #131 changes almost nothing off m3: ALL-x +0.01 (dom-lead) and +0.25 [-0.02, +0.52] (dom-gl). On m3 it is
  +169 % (dom-lead) / +222 % (dom-gl): the super-store is captured. dom-gl's wider ramp shows no loss in any room
  (f40 +0.12, lik +0.51, div +1.28, trial +0.68, tf -0.08, all inside the noise).
- I18's gain is broad: lik +4.09 [+2.43, +5.75], tf +4.88 [+3.98, +5.78], trial +3.05 [+1.17, +4.93], f40 +0.31
  (n.s.), s1/s2 ~0. Wave 2 alone showed a div/likely loss (n=40) where wave 1 had a significant gain on the
  same room (+7.0, n=72): pooled over 3,404 episodes, no room is significantly negative.
- #135: the cheap-partner rule spends a slot and cash before the super-store. On top of #131, m3/mixed drops
  -12.2 % [-19.8, -4.6] (wave 1, n=72). Without it (lift75 alone) the m3 effect is 0, but so is the gain:
  the +4.4 % that full #135 made in the trialfield rooms came from the cheap partner and slot 2, and those cost the
  lik/trial rooms.
- **Multiple testing:** A2 checks 30 rooms per candidate at 95 %, so a candidate with no real loss still shows ~0.75
  "significant" room losses by chance. Where a room loss appears in one wave only and the other waves show the
  opposite, the pooled estimate decides (I18's div/likely). lift75's f40/mixed loss (-4.27 [-8.54, -0.01], n=40) is
  not why it is rejected: it fails A1.
- DNQ: 0 games of any variant in any wave.

## 1. The gauntlet

`bot/tune/gauntlet/sunday.json`: 30 rooms, weight 1 each, T = 500 (`tune --ticks 400|600` for the checks), spice
in one seat, the league's network defaults (`--jitter 10 --clock-skew 10`: every house's clock off by up to ±10 ms
and 10 ms of message jitter; tune had no network before this card). Played by `tune --variants` (new, card #139):
every variant plays the same episodes (same map, seats, seeds, latencies, clocks), so each episode gives one paired
difference per variant.

| group | rooms | field | map |
|---|---|---|---|
| f40 | mixed, strong, shark, covaliu, adversarial, gta67, rusher, ra7van | tune's finals rooms (baseline.py MIXES) | `finals40` suite (16 org-style maps) |
| lik | mixed, strong, covaliu, rusher, ra7van | the same fields | `likely` suite |
| div | finals40, likely | `diverse` rooms: 19 distinct jittered seats from the zoo plus spice snapshots (#105) | finals40 / likely |
| tf | g2, g2-bench, g3, g3-bench, sunday-trial, sunday-finals40, sunday-triallike | card #132's trial zoo (`"trialfield": ...`, expanded from `maps.TrialRoomByName`: lineups, hidden ticks, visible map, the trial config) | t40a / t40c / trial / finals40 / triallike |
| trial | mixed, strong | finals fields | `trial` (t40a + t40c) |
| tlike | mixed, strong | finals fields | `triallike` (generator; a new instance per variant number) |
| m3 | mixed, strong | finals fields | `trial-m3` (the never-played super-store map) |
| s1 | t24 | Scouting #1 (#134/#135 SCRIM_S1, families from #138): trial-andrei x3 (Andrei 1-3, a rival team), trial-moto2, trial-moto1, trial-regular x3 (Diana v2 = Regular's code), trial-teamd (ioan), trial-ph-weak (EduardNita decoy, approximated), idle (Wildcard 1 did not connect) | `trial-t24`, the finals preset (500 x 2 s, 10 s rounds, max 2, 100k) |
| s2 | t26 | Scouting #2 (#136, `scout2-families.json`): trial-regular x3 (Team A v2: Diana 1, Diana 2, Wildcard 2), trial-andrei x3, trial-moto2, trial-moto1, ra7van-trial x2 (Razvan; the new value-based budget is #143, not merged), allin (Wildcard 1, the new all-in bot), trial-ph-ladder (ph0en1x ran its trial "ladder") | `trial-t26` (#136), finals preset |

Missing families: Wildcard 1 is approximated by the zoo's `allin`; Razvan's new auction budget (#136 section 4,
#143) and EduardNita's S1 decoy have no exact zoo bot. Everything else is the family #136/#138 assigned.

Seeds are fresh (139xxx, never used by another card); each shard has its own seed, so shards never repeat an
episode. Run ids are in section 6.

### Identity checks (the scratch build is main when every new rule is off)

`card/142` = main + `origin/card/131` (484a0b6) + `origin/card/135` (cf8a30b, no code change since; later commits
are runner scripts), with #131's defaults reset to main's (`domLiftMax 0`, `domKeepRatio 0`, `domFullBid false`,
`domFirstLeadMs 0`; #135's rules are already off by default). Then each candidate is a partial overlay
(`bot/tune/gauntlet/variants/*.json`) on one build, and the diverse rooms' spice snapshots stay main's.

- `--variants base+i18` on the scratch vs on card/139 (main's spice + the harness): **bit-identical**, 30 episodes
  x 2 variants, seed 139903, jitter/skew 10 (and the same at 4971aa0 before #104/#136 merged, 58 episodes).
- All 6 variants, 29 episodes: the scratch before #104 merged (4971aa0, old defaults) vs after (646b13f):
  **bit-identical**. #104's tick-0 window is `sim.Options.Tick0Window`, off in tune, and `lowCashT0: true`
  keeps the old behaviour, so the shards played before and after main moved pool into one sample.

## 2. Candidates and waves

| label | overlay (`bot/tune/gauntlet/variants/`) | card |
|---|---|---|
| base | main (e2e3f1a) | |
| c135 | `topLiftFrac 0.75, slot2Fill true, cheapPartnerFrac 0.15` (all three #135 rules) | #135 |
| lift75 | `topLiftFrac 0.75` (= `params/c100-lift75.json`, #135's owner's recommendation, msg #420) | #135 |
| c131 | `domLiftMax 0.95, domRatioLo 2, domRatioHi 4, domKeepRatio 3, domFullBid true, domFirstLeadMs 700` (#131's first default, now its fallback `c131-dom-lead`) | #131 |
| c131gl | the same with `domRatioLo 1.25` (#131's final default at 0bc8b4d, `c131-dom-gl`) | #131 |
| i18 | `ladderPrice 2, rivalCond 2, ladderFitFloor 0.1, ladderFitScope 1` (= `params/ladder-sq-v2.json`) | I18 / #113 |
| c131-135, all | c131 + c135; + i18 | |
| gl-lift, gl-i18, gl-lift-i18 | c131gl + lift75; c131gl + i18; all three | |
| smw0 | `snipeMissWindow 0` = #137's old failsafe rule (on a build with #137) | #137 |

Waves (all on the scratch `card/142`, every variant on the same episodes; each wave has its own label set):

- **wave 1** (`sunday.json`, 29-30 rooms): base, c135, c131, c131-135, i18, all.
- **wave 2** (`sunday.json`, 30 rooms): base, lift75, c131gl, gl-lift, i18, gl-lift-i18.
- **wave 3** (`sunday-v2.json`: card #143's rooms trialfield-scrim-t24/-t26 and trialfield-sunday-v2[-sniper|-scrim],
  #143 merged into the scratch): base, lift75, c131gl, gl-lift, i18, gl-lift-i18, c135, c131.
- **wave 4** (`sunday-all.json` = sunday + sunday-v2, 35 rooms, with #143 and #137 merged): base, gl-i18,
  gl-lift-i18, c131gl, i18: the merge set itself.
- **#137 stress**: base (#137) vs smw0 with `--clock-skew 700 --jitter 30`.

Not measured: **#104** is merged (in base since e2e3f1a; sim-identical in tune, section 1). **#141** (store-1
aggression on hidden maps) is an idea, not a branch. No other spice card is submitted or in review (#71, #108,
#109 are ideas).

## 3. Results

All numbers: paired total-score change of the variant against the reference on the same episodes, in %,
with the 95 % interval (Student t over the per-episode differences). **win** / **LOSS** = the interval excludes 0.
Acceptance (brief): A1 T=500 overall interval above 0; A2 no T=500 room with its interval below 0; A3 T=400 and
T=600 not significantly worse.

### 3.1 Increments (does a rule add anything on top of #131?)

#### wave 1, increments over c131: summary vs c131 (paired total-score change %, 95 % CI)

| candidate | T=400 ALL (n=264) | T=500 ALL (n=2204) | T=600 ALL (n=264) | T=500 ALL-x | T=500 room losses | verdict |
|---|---|---|---|---|---|---|
| c131-135 | +1.10 [-1.02, +3.22] | +0.42 [-0.35, +1.20] | +0.18 [-2.14, +2.49] | +1.30 [+0.62, +1.99] **win** | lik/mixed, lik/ra7van, lik/rusher, m3/mixed, trial/mixed | reject |
| all | +2.70 [+0.25, +5.15] **win** | +2.72 [+1.88, +3.56] **win** | +0.97 [-1.69, +3.64] | +3.65 [+2.83, +4.48] **win** | m3/mixed | reject |

#### wave 1, increments over c131: T=500 per group and room

| group | n | c131-135 | all |
|---|---|---|---|
| ALL | 2204 | +0.42 [-0.35, +1.20] | +2.72 [+1.88, +3.56] **win** |
| ALL-x | 2060 | +1.30 [+0.62, +1.99] **win** | +3.65 [+2.83, +4.48] **win** |
| div | 144 | +6.35 [+1.64, +11.05] **win** | +12.91 [+7.35, +18.47] **win** |
| f40 | 576 | +0.34 [-0.65, +1.32] | +0.06 [-1.27, +1.40] |
| lik | 360 | -2.64 [-4.11, -1.17] **LOSS** | +1.07 [-1.01, +3.16] |
| m3 | 144 | -6.38 [-10.46, -2.30] **LOSS** | -4.49 [-8.03, -0.94] **LOSS** |
| s1 | 72 | +3.78 [-2.84, +10.40] | +3.39 [-2.77, +9.56] |
| s2 | 116 | +5.23 [+2.70, +7.75] **win** | +3.62 [+0.84, +6.39] **win** |
| tf | 504 | +4.43 [+2.87, +6.00] **win** | +9.33 [+7.73, +10.92] **win** |
| tlike | 144 | -0.85 [-2.37, +0.66] | +0.12 [-1.79, +2.03] |
| trial | 144 | -1.74 [-3.34, -0.14] **LOSS** | +3.30 [+0.52, +6.08] **win** |

#### wave 2, increments over c131gl: summary vs c131gl (paired total-score change %, 95 % CI)

| candidate | T=400 ALL (n=240) | T=500 ALL (n=1200) | T=500 ALL-x | T=500 room losses | verdict |
|---|---|---|---|---|---|
| gl-lift | +1.64 [+0.33, +2.95] **win** | -0.13 [-0.87, +0.60] | +0.04 [-0.68, +0.75] | f40/mixed | reject |
| gl-lift-i18 | +2.26 [+0.50, +4.02] **win** | +1.56 [+0.57, +2.55] **win** | +2.17 [+1.17, +3.16] **win** | div/likely | reject |

#### wave 2, increments over c131gl: T=500 per group and room

| group | n | gl-lift | gl-lift-i18 |
|---|---|---|---|
| ALL | 1200 | -0.13 [-0.87, +0.60] | +1.56 [+0.57, +2.55] **win** |
| ALL-x | 1120 | +0.04 [-0.68, +0.75] | +2.17 [+1.17, +3.16] **win** |
| div | 80 | +0.72 [-1.30, +2.75] | -4.05 [-9.09, +1.00] |
| f40 | 320 | -1.47 [-2.92, -0.03] **LOSS** | -1.14 [-2.77, +0.49] |
| lik | 200 | +0.03 [-0.03, +0.08] | +6.92 [+3.73, +10.10] **win** |
| m3 | 80 | -1.44 [-4.73, +1.86] | -3.15 [-7.04, +0.74] |
| s1 | 40 | +1.56 [-3.97, +7.08] | +1.85 [-3.68, +7.38] |
| s2 | 40 | -0.38 [-1.36, +0.61] | +1.13 [-0.59, +2.85] |
| tf | 280 | +1.91 [+0.19, +3.64] **win** | +6.46 [+4.46, +8.47] **win** |
| tlike | 80 | -1.50 [-4.15, +1.15] | -1.39 [-4.07, +1.29] |
| trial | 80 | +0.63 [-1.75, +3.00] | +2.15 [-0.34, +4.64] |

### 3.2 Full tables, waves 1-2 and the pooled I18 sample

#### wave 1: summary vs base (paired total-score change %, 95 % CI)

| candidate | T=400 ALL (n=264) | T=500 ALL (n=2204) | T=600 ALL (n=264) | T=500 ALL-x | T=500 room losses | verdict |
|---|---|---|---|---|---|---|
| c135 | +1.91 [+0.01, +3.81] **win** | +1.46 [+0.65, +2.27] **win** | +0.70 [-1.44, +2.84] | +1.24 [+0.55, +1.92] **win** | lik/mixed, lik/ra7van, lik/rusher, trial/mixed | reject |
| c131 | +9.03 [+4.38, +13.67] **win** | +7.76 [+6.28, +9.25] **win** | +9.05 [+4.42, +13.68] **win** | +0.01 [-0.02, +0.03] | - | ACCEPT |
| c131-135 | +10.23 [+5.50, +14.96] **win** | +8.22 [+6.67, +9.77] **win** | +9.24 [+4.38, +14.10] **win** | +1.31 [+0.63, +1.99] **win** | lik/mixed, lik/ra7van, lik/rusher, trial/mixed | reject |
| i18 | +3.09 [+0.68, +5.50] **win** | +2.89 [+1.76, +4.02] **win** | +2.31 [-1.00, +5.63] | +2.31 [+1.65, +2.96] **win** | - | ACCEPT |
| all | +11.97 [+7.06, +16.89] **win** | +10.69 [+9.09, +12.30] **win** | +10.11 [+4.97, +15.25] **win** | +3.66 [+2.84, +4.48] **win** | - | ACCEPT |

#### wave 1: T=500 per group and room

| group | n | c135 | c131 | c131-135 | i18 | all |
|---|---|---|---|---|---|---|
| ALL | 2204 | +1.46 [+0.65, +2.27] **win** | +7.76 [+6.28, +9.25] **win** | +8.22 [+6.67, +9.77] **win** | +2.89 [+1.76, +4.02] **win** | +10.69 [+9.09, +12.30] **win** |
| ALL-x | 2060 | +1.24 [+0.55, +1.92] **win** | +0.01 [-0.02, +0.03] | +1.31 [+0.63, +1.99] **win** | +2.31 [+1.65, +2.96] **win** | +3.66 [+2.84, +4.48] **win** |
| div | 144 | +5.54 [+0.79, +10.28] **win** | +0.00 [+0.00, +0.00] | +6.35 [+1.64, +11.05] **win** | +6.66 [+2.04, +11.27] **win** | +12.91 [+7.35, +18.47] **win** |
| f40 | 576 | +0.27 [-0.72, +1.26] | +0.00 [-0.00, +0.01] | +0.34 [-0.64, +1.32] | +0.53 [-0.64, +1.71] | +0.06 [-1.27, +1.40] |
| lik | 360 | -2.64 [-4.10, -1.17] **LOSS** | +0.00 [-0.00, +0.01] | -2.64 [-4.10, -1.17] **LOSS** | +2.47 [+0.61, +4.33] **win** | +1.08 [-1.01, +3.16] |
| m3 | 144 | +6.17 [-4.34, +16.68] | +169.47 [+151.09, +187.85] **win** | +152.27 [+132.83, +171.71] **win** | +15.03 [-5.51, +35.58] | +157.38 [+138.28, +176.48] **win** |
| s1 | 72 | +3.78 [-2.84, +10.40] | +0.00 [+0.00, +0.00] | +3.78 [-2.84, +10.40] | -1.74 [-5.05, +1.58] | +3.39 [-2.77, +9.56] |
| s2 | 116 | +5.23 [+2.70, +7.75] **win** | +0.00 [+0.00, +0.00] | +5.23 [+2.70, +7.75] **win** | -0.67 [-2.05, +0.70] | +3.62 [+0.84, +6.39] **win** |
| tf | 504 | +4.42 [+2.86, +5.97] **win** | +0.02 [-0.08, +0.12] | +4.46 [+2.89, +6.02] **win** | +5.03 [+3.91, +6.15] **win** | +9.35 [+7.76, +10.95] **win** |
| tlike | 144 | -0.85 [-2.37, +0.66] | +0.00 [+0.00, +0.00] | -0.85 [-2.37, +0.66] | +0.51 [-1.14, +2.15] | +0.12 [-1.79, +2.03] |
| trial | 144 | -1.74 [-3.34, -0.14] **LOSS** | +0.00 [+0.00, +0.00] | -1.74 [-3.34, -0.14] **LOSS** | +3.88 [+1.25, +6.51] **win** | +3.30 [+0.52, +6.08] **win** |
| div/finals40 | 72 | +7.10 [+0.17, +14.03] **win** | +0.00 [+0.00, +0.00] | +7.69 [+0.87, +14.52] **win** | +6.29 [-0.55, +13.13] | +9.12 [+1.18, +17.06] **win** |
| div/likely | 72 | +4.07 [-2.59, +10.74] | +0.00 [+0.00, +0.00] | +5.09 [-1.57, +11.75] | +7.00 [+0.60, +13.40] **win** | +16.47 [+8.59, +24.34] **win** |
| f40/adversarial | 72 | +0.00 [+0.00, +0.00] | +0.00 [+0.00, +0.00] | +0.00 [+0.00, +0.00] | +0.06 [-3.04, +3.15] | +0.14 [-2.95, +3.23] |
| f40/covaliu | 72 | +0.48 [-0.83, +1.79] | +0.00 [+0.00, +0.00] | +0.48 [-0.83, +1.79] | +0.55 [-2.44, +3.54] | -0.87 [-4.80, +3.06] |
| f40/gta67 | 72 | +0.41 [-0.28, +1.09] | +0.00 [+0.00, +0.00] | +0.41 [-0.28, +1.09] | -0.51 [-3.04, +2.02] | -0.30 [-2.84, +2.23] |
| f40/mixed | 72 | +0.18 [-3.76, +4.13] | +0.00 [+0.00, +0.00] | +0.18 [-3.76, +4.13] | -1.99 [-4.93, +0.95] | -1.51 [-5.63, +2.62] |
| f40/ra7van | 72 | +0.09 [-0.05, +0.22] | +0.00 [+0.00, +0.00] | +0.09 [-0.05, +0.22] | -2.30 [-5.20, +0.60] | -2.31 [-5.22, +0.59] |
| f40/rusher | 72 | -2.18 [-5.29, +0.93] | +0.00 [+0.00, +0.00] | -1.58 [-4.49, +1.33] | +0.46 [-2.63, +3.54] | -1.16 [-4.82, +2.50] |
| f40/shark | 72 | +2.29 [-2.07, +6.64] | +0.01 [-0.01, +0.03] | +2.30 [-2.06, +6.65] | +5.25 [+1.01, +9.48] **win** | +3.92 [-0.95, +8.79] |
| f40/strong | 72 | +0.00 [-0.55, +0.56] | +0.00 [+0.00, +0.00] | +0.00 [-0.55, +0.56] | +1.34 [-1.72, +4.40] | +0.99 [-2.03, +4.00] |
| lik/covaliu | 72 | +0.61 [-4.12, +5.34] | +0.00 [+0.00, +0.00] | +0.61 [-4.12, +5.34] | +0.08 [-4.33, +4.50] | +2.86 [-2.38, +8.11] |
| lik/mixed | 72 | -3.58 [-6.71, -0.45] **LOSS** | +0.00 [+0.00, +0.00] | -3.58 [-6.71, -0.45] **LOSS** | +4.72 [+0.89, +8.55] **win** | +2.37 [-2.38, +7.12] |
| lik/ra7van | 72 | -4.55 [-8.02, -1.09] **LOSS** | -0.00 [-0.01, +0.00] | -4.55 [-8.02, -1.09] **LOSS** | +1.45 [-2.31, +5.21] | +0.27 [-3.75, +4.28] |
| lik/rusher | 72 | -3.70 [-6.79, -0.62] **LOSS** | +0.00 [+0.00, +0.00] | -3.70 [-6.79, -0.62] **LOSS** | +1.34 [-3.53, +6.21] | +0.25 [-4.48, +4.98] |
| lik/strong | 72 | -1.45 [-3.81, +0.92] | +0.01 [-0.01, +0.03] | -1.45 [-3.81, +0.92] | +4.03 [+0.14, +7.92] **win** | -0.06 [-4.82, +4.70] |
| m3/mixed | 72 | +9.02 [-1.77, +19.81] | +152.91 [+127.03, +178.78] **win** | +122.03 [+95.07, +149.00] **win** | +22.58 [+4.28, +40.89] **win** | +128.75 [+102.11, +155.39] **win** |
| m3/strong | 72 | +2.97 [-16.09, +22.02] | +188.05 [+161.36, +214.74] **win** | +186.20 [+158.52, +213.88] **win** | +6.56 [-32.44, +45.57] | +189.51 [+162.34, +216.68] **win** |
| s1/t24 | 72 | +3.78 [-2.84, +10.40] | +0.00 [+0.00, +0.00] | +3.78 [-2.84, +10.40] | -1.74 [-5.05, +1.58] | +3.39 [-2.77, +9.56] |
| s2/t26 | 116 | +5.23 [+2.70, +7.75] **win** | +0.00 [+0.00, +0.00] | +5.23 [+2.70, +7.75] **win** | -0.67 [-2.05, +0.70] | +3.62 [+0.84, +6.39] **win** |
| tf/g2 | 72 | +6.63 [+2.11, +11.15] **win** | +0.35 [-0.35, +1.05] | +6.98 [+2.44, +11.53] **win** | +6.92 [+3.87, +9.96] **win** | +14.02 [+10.06, +17.99] **win** |
| tf/g2-bench | 72 | +6.79 [+2.79, +10.78] **win** | +0.00 [-0.00, +0.01] | +6.79 [+2.79, +10.78] **win** | +5.13 [+2.21, +8.06] **win** | +11.38 [+7.79, +14.96] **win** |
| tf/g3 | 72 | +2.77 [-0.74, +6.27] | -0.03 [-0.09, +0.02] | +2.68 [-0.82, +6.18] | +8.65 [+5.45, +11.86] **win** | +11.80 [+7.44, +16.17] **win** |
| tf/g3-bench | 72 | +11.41 [+5.87, +16.96] **win** | -0.08 [-0.24, +0.08] | +11.37 [+5.82, +16.92] **win** | +10.16 [+6.26, +14.06] **win** | +19.50 [+14.42, +24.57] **win** |
| tf/sunday-finals40 | 72 | +1.38 [-3.00, +5.76] | -0.05 [-0.15, +0.05] | +1.44 [-3.01, +5.89] | +1.51 [-1.14, +4.17] | +3.31 [-1.29, +7.91] |
| tf/sunday-trial | 72 | +2.21 [+0.24, +4.18] **win** | -0.01 [-0.02, +0.01] | +2.21 [+0.24, +4.18] **win** | +1.25 [-0.69, +3.19] | +3.47 [+0.78, +6.16] **win** |
| tf/sunday-triallike | 72 | -1.07 [-4.17, +2.04] | +0.00 [+0.00, +0.00] | -1.07 [-4.17, +2.04] | +1.15 [-0.58, +2.87] | +0.95 [-1.76, +3.66] |
| tlike/mixed | 72 | -1.64 [-4.40, +1.12] | +0.00 [+0.00, +0.00] | -1.64 [-4.40, +1.12] | +1.21 [-1.09, +3.50] | +0.69 [-2.17, +3.54] |
| tlike/strong | 72 | +0.11 [-0.22, +0.43] | +0.00 [+0.00, +0.00] | +0.11 [-0.22, +0.43] | -0.34 [-2.74, +2.06] | -0.57 [-3.07, +1.93] |
| trial/mixed | 72 | -2.94 [-5.85, -0.03] **LOSS** | +0.00 [+0.00, +0.00] | -2.94 [-5.85, -0.03] **LOSS** | +5.82 [+1.32, +10.32] **win** | +4.96 [+0.17, +9.76] **win** |
| trial/strong | 72 | -0.31 [-0.94, +0.31] | +0.00 [+0.00, +0.00] | -0.31 [-0.94, +0.31] | +1.58 [-0.62, +3.79] | +1.34 [-0.93, +3.61] |

#### wave 2: summary vs base (paired total-score change %, 95 % CI)

| candidate | T=400 ALL (n=240) | T=500 ALL (n=1200) | T=500 ALL-x | T=500 room losses | verdict |
|---|---|---|---|---|---|
| lift75 | +1.51 [+0.02, +2.99] **win** | +0.16 [-0.52, +0.84] | +0.16 [-0.54, +0.87] | f40/mixed | reject |
| c131gl | +7.60 [+3.28, +11.91] **win** | +8.84 [+6.71, +10.96] **win** | +0.25 [-0.02, +0.52] | - | ACCEPT |
| gl-lift | +9.36 [+4.78, +13.95] **win** | +8.69 [+6.50, +10.89] **win** | +0.29 [-0.44, +1.01] | f40/mixed | reject |
| i18 | +1.21 [-1.57, +3.99] | +1.52 [+0.26, +2.78] **win** | +2.13 [+1.27, +2.99] **win** | div/likely | reject |
| gl-lift-i18 | +10.03 [+5.29, +14.76] **win** | +10.53 [+8.28, +12.79] **win** | +2.42 [+1.39, +3.45] **win** | div/likely, f40/rusher | reject |

#### wave 2: T=500 per group and room

| group | n | lift75 | c131gl | gl-lift | i18 | gl-lift-i18 |
|---|---|---|---|---|---|---|
| ALL | 1200 | +0.16 [-0.52, +0.84] | +8.84 [+6.71, +10.96] **win** | +8.69 [+6.50, +10.89] **win** | +1.52 [+0.26, +2.78] **win** | +10.53 [+8.28, +12.79] **win** |
| ALL-x | 1120 | +0.16 [-0.54, +0.87] | +0.25 [-0.02, +0.52] | +0.29 [-0.44, +1.01] | +2.13 [+1.27, +2.99] **win** | +2.42 [+1.39, +3.45] **win** |
| div | 80 | +0.63 [-1.35, +2.62] | +1.28 [-0.24, +2.79] | +2.01 [-0.46, +4.48] | -4.92 [-10.05, +0.22] | -2.82 [-8.09, +2.45] |
| f40 | 320 | -1.26 [-2.67, +0.16] | +0.12 [-0.48, +0.73] | -1.35 [-2.79, +0.08] | -0.09 [-1.30, +1.12] | -1.02 [-2.73, +0.69] |
| lik | 200 | +0.03 [-0.03, +0.08] | +0.51 [-0.03, +1.06] | +0.54 [-0.01, +1.09] | +7.23 [+3.99, +10.47] **win** | +7.46 [+4.16, +10.77] **win** |
| m3 | 80 | +0.00 [+0.00, +0.00] | +222.44 [+194.36, +250.52] **win** | +217.81 [+189.28, +246.34] **win** | -13.58 [-38.25, +11.09] | +212.28 [+183.38, +241.18] **win** |
| s1 | 40 | +1.54 [-3.99, +7.06] | -0.02 [-0.06, +0.02] | +1.54 [-3.99, +7.06] | +1.34 [-1.21, +3.89] | +1.83 [-3.70, +7.36] |
| s2 | 40 | -0.38 [-1.36, +0.61] | -0.01 [-0.04, +0.01] | -0.39 [-1.37, +0.60] | +1.32 [-0.36, +3.00] | +1.12 [-0.60, +2.83] |
| tf | 280 | +1.89 [+0.19, +3.58] **win** | -0.08 [-0.62, +0.45] | +1.83 [+0.10, +3.55] **win** | +4.62 [+3.12, +6.12] **win** | +6.37 [+4.30, +8.45] **win** |
| tlike | 80 | -1.26 [-3.89, +1.37] | +0.26 [-0.20, +0.72] | -1.24 [-3.87, +1.39] | +0.43 [-2.28, +3.14] | -1.13 [-3.79, +1.53] |
| trial | 80 | +1.32 [-1.24, +3.88] | +0.68 [-0.29, +1.66] | +1.31 [-1.24, +3.87] | +1.59 [-0.75, +3.94] | +2.85 [+0.11, +5.58] **win** |
| div/finals40 | 40 | +1.46 [-3.25, +6.18] | +2.90 [-0.59, +6.39] | +4.59 [-1.16, +10.34] | +2.90 [-4.35, +10.15] | +5.25 [-2.44, +12.94] |
| div/likely | 40 | +0.00 [+0.00, +0.00] | +0.05 [-0.43, +0.52] | +0.05 [-0.43, +0.52] | -10.86 [-17.70, -4.02] **LOSS** | -8.95 [-15.86, -2.04] **LOSS** |
| f40/adversarial | 40 | +0.00 [+0.00, +0.00] | +0.00 [+0.00, +0.00] | +0.00 [+0.00, +0.00] | -0.08 [-3.57, +3.41] | -0.23 [-3.57, +3.10] |
| f40/covaliu | 40 | +0.43 [-0.72, +1.59] | +0.00 [+0.00, +0.00] | +0.43 [-0.72, +1.59] | -0.34 [-3.87, +3.19] | +0.74 [-3.17, +4.65] |
| f40/gta67 | 40 | +0.35 [-0.67, +1.37] | -0.01 [-0.11, +0.09] | +0.34 [-0.68, +1.37] | +0.59 [-2.51, +3.68] | -0.25 [-2.97, +2.47] |
| f40/mixed | 40 | -4.27 [-8.54, -0.01] **LOSS** | +0.00 [-0.00, +0.01] | -4.27 [-8.54, -0.00] **LOSS** | +0.65 [-2.76, +4.05] | -1.25 [-6.68, +4.19] |
| f40/ra7van | 40 | +0.00 [+0.00, +0.00] | -0.06 [-0.19, +0.07] | -0.06 [-0.19, +0.07] | +0.50 [-1.85, +2.85] | +0.51 [-1.84, +2.86] |
| f40/rusher | 40 | -0.97 [-4.46, +2.53] | -2.18 [-6.20, +1.85] | -2.36 [-6.27, +1.54] | -3.44 [-9.73, +2.84] | -6.96 [-13.77, -0.15] **LOSS** |
| f40/shark | 40 | -3.97 [-11.99, +4.04] | +2.26 [-0.62, +5.15] | -3.64 [-11.74, +4.47] | +1.47 [-1.65, +4.58] | -0.26 [-7.77, +7.26] |
| f40/strong | 40 | +0.00 [+0.00, +0.00] | +0.00 [+0.00, +0.00] | +0.00 [+0.00, +0.00] | -1.13 [-3.86, +1.61] | -1.13 [-3.86, +1.61] |
| lik/covaliu | 40 | +0.00 [+0.00, +0.00] | +0.06 [-0.04, +0.17] | +0.06 [-0.04, +0.17] | -1.42 [-5.81, +2.98] | -1.09 [-5.68, +3.51] |
| lik/mixed | 40 | +0.15 [-0.15, +0.44] | +0.05 [-0.05, +0.16] | +0.20 [-0.11, +0.51] | +9.07 [+1.01, +17.12] **win** | +9.22 [+1.19, +17.26] **win** |
| lik/ra7van | 40 | +0.00 [+0.00, +0.00] | +1.48 [-0.93, +3.89] | +1.48 [-0.93, +3.89] | +6.89 [-0.64, +14.42] | +6.84 [-0.67, +14.36] |
| lik/rusher | 40 | +0.00 [+0.00, +0.00] | +0.18 [-0.30, +0.66] | +0.18 [-0.30, +0.66] | +12.82 [+4.35, +21.29] **win** | +12.81 [+4.34, +21.29] **win** |
| lik/strong | 40 | +0.00 [+0.00, +0.00] | +0.84 [-0.71, +2.39] | +0.84 [-0.71, +2.39] | +5.99 [-0.04, +12.03] | +6.62 [+0.05, +13.19] **win** |
| m3/mixed | 40 | +0.00 [+0.00, +0.00] | +183.66 [+144.92, +222.41] **win** | +175.48 [+135.99, +214.97] **win** | +0.58 [-18.18, +19.34] | +169.09 [+128.64, +209.54] **win** |
| m3/strong | 40 | +0.00 [+0.00, +0.00] | +272.90 [+230.47, +315.32] **win** | +272.88 [+230.46, +315.31] **win** | -32.01 [-84.42, +20.40] | +268.50 [+226.43, +310.56] **win** |
| s1/t24 | 40 | +1.54 [-3.99, +7.06] | -0.02 [-0.06, +0.02] | +1.54 [-3.99, +7.06] | +1.34 [-1.21, +3.89] | +1.83 [-3.70, +7.36] |
| s2/t26 | 40 | -0.38 [-1.36, +0.61] | -0.01 [-0.04, +0.01] | -0.39 [-1.37, +0.60] | +1.32 [-0.36, +3.00] | +1.12 [-0.60, +2.83] |
| tf/g2 | 40 | +10.68 [+5.31, +16.05] **win** | -0.71 [-2.02, +0.61] | +10.68 [+5.31, +16.05] **win** | +4.94 [+0.43, +9.46] **win** | +14.38 [+7.98, +20.79] **win** |
| tf/g2-bench | 40 | +0.42 [-5.11, +5.95] | -0.24 [-0.81, +0.33] | +0.42 [-5.11, +5.95] | +5.65 [+1.04, +10.26] **win** | +5.63 [+0.20, +11.06] **win** |
| tf/g3 | 40 | +1.33 [-3.36, +6.03] | -0.65 [-2.60, +1.31] | +1.35 [-3.74, +6.45] | +7.01 [+3.66, +10.35] **win** | +8.98 [+4.29, +13.67] **win** |
| tf/g3-bench | 40 | +5.78 [+0.94, +10.63] **win** | +0.94 [-1.72, +3.60] | +5.81 [+0.98, +10.65] **win** | +10.75 [+5.95, +15.55] **win** | +15.62 [+9.15, +22.09] **win** |
| tf/sunday-finals40 | 40 | -3.91 [-8.04, +0.22] | +0.00 [+0.00, +0.00] | -3.91 [-8.04, +0.22] | +2.23 [-1.85, +6.31] | -0.85 [-6.64, +4.94] |
| tf/sunday-trial | 40 | +0.79 [-1.90, +3.47] | -0.52 [-1.59, +0.55] | +0.30 [-2.61, +3.20] | +1.42 [-0.93, +3.77] | +2.69 [-0.99, +6.36] |
| tf/sunday-triallike | 40 | -0.97 [-3.76, +1.81] | +0.45 [-0.46, +1.37] | -0.97 [-3.76, +1.81] | -0.22 [-3.20, +2.77] | -1.49 [-5.27, +2.29] |
| tlike/mixed | 40 | -2.35 [-7.35, +2.65] | +0.49 [-0.39, +1.37] | -2.32 [-7.32, +2.69] | +1.88 [-2.67, +6.44] | -1.02 [-5.53, +3.49] |
| tlike/strong | 40 | +0.00 [+0.00, +0.00] | +0.00 [+0.00, +0.00] | +0.00 [+0.00, +0.00] | -1.26 [-4.01, +1.49] | -1.26 [-4.01, +1.49] |
| trial/mixed | 40 | +2.46 [-2.41, +7.32] | +1.28 [-0.57, +3.12] | +2.45 [-2.41, +7.32] | +1.74 [-2.09, +5.56] | +4.07 [-0.55, +8.69] |
| trial/strong | 40 | +0.00 [+0.00, +0.00] | +0.00 [+0.00, +0.00] | +0.00 [+0.00, +0.00] | +1.43 [-1.30, +4.16] | +1.43 [-1.30, +4.16] |

#### waves 1+2 pooled, base vs i18: summary vs base (paired total-score change %, 95 % CI)

| candidate | T=400 ALL (n=504) | T=500 ALL (n=3404) | T=600 ALL (n=264) | T=500 ALL-x | T=500 room losses | verdict |
|---|---|---|---|---|---|---|
| i18 | +2.18 [+0.35, +4.01] **win** | +2.41 [+1.55, +3.26] **win** | +2.31 [-1.00, +5.63] | +2.24 [+1.72, +2.76] **win** | - | ACCEPT |

#### waves 1+2 pooled, base vs i18: T=500 per group and room

| group | n | i18 |
|---|---|---|
| ALL | 3404 | +2.41 [+1.55, +3.26] **win** |
| ALL-x | 3180 | +2.24 [+1.72, +2.76] **win** |
| div | 224 | +2.11 [-1.40, +5.62] |
| f40 | 896 | +0.31 [-0.56, +1.18] |
| lik | 560 | +4.09 [+2.43, +5.75] **win** |
| m3 | 224 | +6.01 [-10.10, +22.11] |
| s1 | 112 | -0.63 [-2.94, +1.69] |
| s2 | 156 | -0.14 [-1.23, +0.96] |
| tf | 784 | +4.88 [+3.98, +5.78] **win** |
| tlike | 224 | +0.48 [-0.94, +1.90] |
| trial | 224 | +3.05 [+1.17, +4.93] **win** |
| div/finals40 | 112 | +5.05 [+0.00, +10.09] **win** |
| div/likely | 112 | -0.43 [-5.38, +4.52] |
| f40/adversarial | 112 | +0.01 [-2.32, +2.34] |
| f40/covaliu | 112 | +0.23 [-2.05, +2.51] |
| f40/gta67 | 112 | -0.10 [-2.04, +1.84] |
| f40/mixed | 112 | -1.05 [-3.30, +1.19] |
| f40/ra7van | 112 | -1.28 [-3.31, +0.75] |
| f40/rusher | 112 | -0.89 [-3.83, +2.05] |
| f40/shark | 112 | +3.94 [+0.97, +6.92] **win** |
| f40/strong | 112 | +0.42 [-1.75, +2.58] |
| lik/covaliu | 112 | -0.41 [-3.68, +2.87] |
| lik/mixed | 112 | +6.09 [+2.48, +9.69] **win** |
| lik/ra7van | 112 | +3.14 [-0.33, +6.61] |
| lik/rusher | 112 | +5.51 [+1.08, +9.94] **win** |
| lik/strong | 112 | +4.77 [+1.49, +8.05] **win** |
| m3/mixed | 112 | +15.32 [+1.53, +29.11] **win** |
| m3/strong | 112 | -4.94 [-36.34, +26.46] |
| s1/t24 | 112 | -0.63 [-2.94, +1.69] |
| s2/t26 | 156 | -0.14 [-1.23, +0.96] |
| tf/g2 | 112 | +6.23 [+3.72, +8.73] **win** |
| tf/g2-bench | 112 | +5.32 [+2.85, +7.79] **win** |
| tf/g3 | 112 | +8.04 [+5.69, +10.39] **win** |
| tf/g3-bench | 112 | +10.38 [+7.37, +13.38] **win** |
| tf/sunday-finals40 | 112 | +1.78 [-0.44, +4.01] |
| tf/sunday-trial | 112 | +1.31 [-0.17, +2.80] |
| tf/sunday-triallike | 112 | +0.65 [-0.87, +2.18] |
| tlike/mixed | 112 | +1.45 [-0.71, +3.60] |
| tlike/strong | 112 | -0.68 [-2.49, +1.13] |
| trial/mixed | 112 | +4.35 [+1.16, +7.54] **win** |
| trial/strong | 112 | +1.53 [-0.17, +3.23] |

### 3.3 Waves 3-4 (card #143's rooms; the merge set on 35 rooms)

- **Wave 3** (card #143's 5 rooms, 240 episodes at T=500, 8 variants, tune#9021-9026): no Phase B verdict
  changes. c131gl +0.44 [-0.21, +1.09], no room loss (these maps have no super-store); dom-lead c131 -0.00.
  lift75 -0.20 and full c135 +1.00 (both n.s. overall; scrim-t26 +3.8* / +5.6*, scrim-t24 -3.2 / +0.7 n.s.).
  i18 -0.30 [-1.99, +1.39] overall with one room loss: **v2/sunday-scrim -5.66 [-10.12, -1.20]** (n=48), the
  watch item of section 3.4.
- **Wave 4** (the merge set on all 35 rooms, 840 episodes at T=500 and 280 each at T=400 / T=600,
  tune#9056-9065): **gl-i18 (= #131 dom-gl + I18) ACCEPT at every length**: T=500 **+10.01 [+7.42, +12.60]**,
  ALL-x +2.40 [+1.34, +3.46], T=400 +10.59 [+5.79, +15.39], T=600 +10.12 [+5.67, +14.57], no room loss at any
  length, DNQ 0. i18 alone +2.57 [+1.14, +4.00] (ALL-x +2.05*), c131gl alone +8.09 [+5.63, +10.55] (ALL-x +0.40,
  n.s.). gl-lift-i18 also passes here (+9.61, ALL-x +3.23*), but it failed wave 2 (div/likely, f40/rusher) and
  lift75 alone measured +0.16 and -0.20: not added.
- Pooled over waves 3 and 4 (n=64 per room), I18 on #143's rooms: v2 +0.12 [-1.27, +1.51]; sunday-sniper
  +3.27 [+0.22, +6.32]; sunday +1.19, scrim-t26 +1.70, scrim-t24 -0.19 (n.s.); **sunday-scrim -5.22
  [-9.07, -1.37]** (t24 maps -8.7 %, t26 -2.2 %).

### 3.4 I18 on scarce maps (stores per house), and the gate on #147

Sunday has ~20 houses and the organizers' maps had 24-40 stores (1.2-2.0 stores per house), so the one room loss
of I18 (v2/sunday-scrim: the 20-house Sunday v2 field on the 24/26-store scrim maps) was measured again, with the
stores each arm held at the end (`VARIANT_EP` now carries `stores`) and the DNQ count (a DNQ sinks the ranking).

**1. The scrim maps, I18 vs no I18, both on #131 dom-gl** (tune#9118-9125, T=500, 256 paired games per map):

| map | n | I18 total change | DNQ (no I18 / I18) | games ending with 1 store / 2 stores (no I18 -> I18) | mean rank |
|---|---|---|---|---|---|
| t24 (24 stores, 1.2 per house) | 256 | **-2.42 [-4.67, -0.17]** | 0 / 0 | 18 / 238 -> 28 / 228 | 1.59 -> 1.77 |
| t26 (26 stores, 1.3 per house) | 256 | **-2.91 [-5.02, -0.80]** | 0 / 0 | 6 / 250 -> 20 / 236 | 1.17 -> 1.55 |
| both | 512 | **-2.69 [-4.23, -1.15]** | 0 / 0 | 24 / 488 -> 48 / 464 | 1.38 -> 1.66 |

The loss is real, smaller than the first estimate (-5.2 % at n=64), and comes without a single DNQ: I18 gives up
the second store twice as often when stores are scarce. #131's domLead gate is irrelevant here: with
`domFirstLeadMs 0` both arms are bit-identical to the runs above (no dominant store on these maps).

**2. Where the sign flips** (tune#9126-9133, `sph-sweep.json`: the same 20-house field on the finals40 maps
trimmed to x stores per house by the new room field `storesPerHouse`; 3.0 = 13 houses on the 40 stores; n=384 per
level, T=500):

| stores per house | I18 total change | DNQ | games ending with 1 store (no I18 -> I18) |
|---|---|---|---|
| 1.00 | +2.88 [-0.62, +6.38] | 0 / 0 | 153 -> 146 |
| 1.25 | -1.46 [-3.54, +0.62] | 0 / 0 | 18 -> 29 |
| 1.50 | -1.70 [-3.74, +0.34] | 0 / 0 | 3 -> 13 |
| 2.00 | +0.40 [-0.88, +1.68] | 0 / 0 | 0 -> 0 |
| 3.00 | **+2.82 [+1.13, +4.51]** | 0 / 0 | 11 -> 4 |

Between 1.2 and 1.5 stores per house I18 costs 1.5-2.9 % and loses second stores; from 2.0 up it is neutral to
positive (and +2-5 % in the lik/tf/trial rooms of the gauntlet, all at 2 or more). At 1.0, half the games end with
one store in both arms: there is no second-store contest to lose.

**3. The gate (card #147, commit 5351152):** `ladderMinSph` (default 1.75): at the first auction call, when the
map has fewer than 1.75 stores per house (`len(o.Stores) < 1.75 x len(o.Teams)`, read from the map at runtime), the
whole ladder is off for the game and spice plays auction v2 (= ladderPrice 0, rivalCond 0). With 20 houses: the 24
and 26-store maps play without the ladder, the 40-store maps with it. Checked: `TestLadderMinSphGate`; and locally,
the gated arm is bit-identical to ladder-off on every scarce episode (scrim maps, 1.0-1.5) and to ladder-sq-v2 on
every other one (2.0, 3.0).

**4. Gauntlet re-check of the gate** (tune#9135-9142, `sunday-all.json` = 35 rooms, fresh seeds 139731-139736 at
T=500 and 139741 at T=400/600, every arm on top of #131 dom-gl, reference = no I18):

| arm | T=500 (n=840) | ALL-x | T=400 (n=140) | T=600 (n=140) | room losses | verdict |
|---|---|---|---|---|---|---|
| I18 ungated (`ladderMinSph 0`) | +1.52 [+0.61, +2.43] | +1.65 [+0.65, +2.65] | +3.03 [+0.70, +5.36] | +2.61 [+0.27, +4.95] | none (sunday-scrim -5.9, n=24) | ACCEPT |
| **I18 gated (`ladderMinSph 1.75`, #147)** | **+1.73 [+0.85, +2.61]** | +1.88 [+0.91, +2.85] | +3.28 [+1.17, +5.39] | +2.78 [+0.65, +4.91] | none | **ACCEPT** |

Gated vs ungated: +0.20 [-0.01, +0.41]. The gate fires on v2/sunday-scrim (+6.3 vs ungated) and on the episodes
with 23+ houses or maps under 35 stores in div/finals40, lik/covaliu, lik/mixed, lik/ra7van (all within ±1 %, n.s.);
everywhere else the two arms are bit-identical. DNQ 0 in every arm. #147 (I18 defaults + the gate) is resubmitted
on main with #137 (check#9146); it merges after #131.

#### wave 3 (card #143's rooms): summary vs base (paired total-score change %, 95 % CI)

| candidate | T=500 ALL (n=240) | T=500 room losses | verdict |
|---|---|---|---|
| lift75 | -0.20 [-1.57, +1.17] | - | reject |
| c131gl | +0.44 [-0.21, +1.09] | - | reject |
| gl-lift | +0.18 [-1.36, +1.71] | - | reject |
| i18 | -0.30 [-1.98, +1.39] | v2/sunday-scrim | reject |
| gl-lift-i18 | -0.02 [-2.08, +2.04] | - | reject |
| c135 | +1.00 [-1.17, +3.18] | - | reject |
| c131 | -0.00 [-0.04, +0.04] | - | reject |

#### wave 3 (card #143's rooms): T=500 per group and room

| group | n | lift75 | c131gl | gl-lift | i18 | gl-lift-i18 | c135 | c131 |
|---|---|---|---|---|---|---|---|---|
| ALL | 240 | -0.20 [-1.57, +1.17] | +0.44 [-0.21, +1.09] | +0.18 [-1.36, +1.71] | -0.30 [-1.98, +1.39] | -0.02 [-2.08, +2.04] | +1.00 [-1.17, +3.18] | -0.00 [-0.04, +0.04] |
| v2 | 240 | -0.20 [-1.57, +1.17] | +0.44 [-0.21, +1.09] | +0.18 [-1.36, +1.71] | -0.30 [-1.98, +1.39] | -0.02 [-2.08, +2.04] | +1.00 [-1.17, +3.18] | -0.00 [-0.04, +0.04] |
| v2/scrim-t24 | 48 | -3.22 [-7.57, +1.12] | +0.18 [-0.24, +0.60] | -3.24 [-7.70, +1.22] | +0.23 [-3.04, +3.50] | -2.02 [-6.74, +2.69] | +0.67 [-7.10, +8.44] | -0.06 [-0.18, +0.06] |
| v2/scrim-t26 | 48 | +3.81 [+0.44, +7.18] **win** | +0.00 [+0.00, +0.00] | +3.81 [+0.44, +7.18] **win** | +1.72 [-1.15, +4.58] | +3.66 [-0.02, +7.34] | +5.62 [+1.97, +9.26] **win** | +0.00 [+0.00, +0.00] |
| v2/sunday | 48 | -0.34 [-1.49, +0.81] | +0.05 [-0.01, +0.12] | -0.29 [-1.44, +0.87] | +0.31 [-4.66, +5.29] | -0.31 [-5.51, +4.88] | -0.90 [-3.36, +1.56] | +0.00 [+0.00, +0.00] |
| v2/sunday-scrim | 48 | +0.52 [-0.51, +1.55] | +0.38 [-0.38, +1.15] | +0.85 [-0.43, +2.14] | -5.66 [-10.13, -1.20] **LOSS** | -4.14 [-8.66, +0.38] | +0.42 [-1.03, +1.88] | +0.07 [-0.07, +0.21] |
| v2/sunday-sniper | 48 | -1.19 [-2.83, +0.44] | +1.73 [-1.86, +5.33] | +0.54 [-3.45, +4.53] | +1.60 [-2.04, +5.24] | +3.11 [-1.94, +8.17] | -1.48 [-3.86, +0.91] | +0.00 [+0.00, +0.00] |

#### wave 4 (merge set, 35 rooms): summary vs base (paired total-score change %, 95 % CI)

| candidate | T=400 ALL (n=280) | T=500 ALL (n=840) | T=600 ALL (n=280) | T=500 ALL-x | T=500 room losses | verdict |
|---|---|---|---|---|---|---|
| gl-i18 | +10.59 [+5.79, +15.39] **win** | +10.01 [+7.42, +12.60] **win** | +10.12 [+5.67, +14.57] **win** | +2.40 [+1.34, +3.45] **win** | - | ACCEPT |
| gl-lift-i18 | +11.83 [+7.04, +16.63] **win** | +9.61 [+7.16, +12.05] **win** | +9.53 [+5.46, +13.61] **win** | +3.23 [+2.09, +4.36] **win** | - | ACCEPT |
| c131gl | +8.60 [+4.07, +13.13] **win** | +8.09 [+5.64, +10.55] **win** | +8.43 [+4.19, +12.68] **win** | +0.40 [-0.09, +0.89] | - | ACCEPT |
| i18 | +3.56 [+1.08, +6.05] **win** | +2.57 [+1.14, +4.01] **win** | +1.21 [-1.49, +3.90] | +2.05 [+1.09, +3.02] **win** | - | ACCEPT |

#### wave 4 (merge set, 35 rooms): T=500 per group and room

| group | n | gl-i18 | gl-lift-i18 | c131gl | i18 |
|---|---|---|---|---|---|
| ALL | 840 | +10.01 [+7.42, +12.60] **win** | +9.61 [+7.16, +12.05] **win** | +8.09 [+5.64, +10.55] **win** | +2.57 [+1.14, +4.01] **win** |
| ALL-x | 792 | +2.40 [+1.34, +3.45] **win** | +3.23 [+2.09, +4.36] **win** | +0.40 [-0.09, +0.89] | +2.05 [+1.09, +3.02] **win** |
| div | 48 | +2.70 [-4.66, +10.05] | +3.12 [-4.16, +10.40] | +0.38 [-2.34, +3.10] | +2.72 [-4.80, +10.24] |
| f40 | 192 | +1.49 [-0.73, +3.70] | +1.64 [-0.53, +3.82] | +1.02 [-0.50, +2.53] | +0.71 [-0.95, +2.36] |
| lik | 120 | +5.15 [+1.67, +8.63] **win** | +4.99 [+1.50, +8.48] **win** | -0.14 [-0.62, +0.33] | +5.12 [+1.64, +8.60] **win** |
| m3 | 48 | +242.38 [+204.61, +280.14] **win** | +204.36 [+160.99, +247.74] **win** | +243.07 [+205.43, +280.70] **win** | +18.37 [-16.69, +53.43] |
| s1 | 24 | -0.19 [-2.78, +2.39] | +2.96 [-2.41, +8.32] | +0.00 [+0.00, +0.00] | -0.19 [-2.78, +2.39] |
| s2 | 24 | -1.87 [-5.13, +1.40] | +0.60 [-4.69, +5.89] | +0.00 [+0.00, +0.00] | -1.87 [-5.13, +1.40] |
| tf | 168 | +4.19 [+2.16, +6.22] **win** | +6.66 [+4.13, +9.18] **win** | -0.03 [-0.78, +0.73] | +4.03 [+2.07, +6.00] **win** |
| tlike | 48 | -0.04 [-3.04, +2.95] | -0.35 [-3.78, +3.09] | -0.14 [-0.41, +0.14] | +0.24 [-2.76, +3.24] |
| trial | 48 | +2.90 [-2.17, +7.97] | +2.63 [-1.85, +7.11] | +2.10 [-0.67, +4.88] | +1.09 [-3.27, +5.45] |
| v2 | 120 | +1.29 [-0.44, +3.03] | +2.22 [-0.19, +4.63] | +0.02 [-0.06, +0.10] | +1.29 [-0.45, +3.02] |
| div/finals40 | 24 | -0.02 [-12.29, +12.26] | +0.99 [-11.06, +13.03] | -1.76 [-5.37, +1.86] | +1.44 [-10.41, +13.30] |
| div/likely | 24 | +4.70 [-4.95, +14.35] | +4.70 [-4.95, +14.35] | +1.95 [-2.06, +5.96] | +3.66 [-6.73, +14.05] |
| f40/adversarial | 24 | +2.24 [-0.49, +4.98] | +2.24 [-0.49, +4.98] | +0.00 [+0.00, +0.00] | +2.24 [-0.49, +4.98] |
| f40/covaliu | 24 | -0.50 [-5.41, +4.41] | -1.05 [-5.81, +3.71] | -0.53 [-3.33, +2.26] | +1.26 [-2.67, +5.18] |
| f40/gta67 | 24 | -2.99 [-7.52, +1.55] | -2.99 [-7.52, +1.55] | +0.00 [+0.00, +0.00] | -2.99 [-7.52, +1.55] |
| f40/mixed | 24 | +3.90 [-4.47, +12.27] | +2.45 [-2.93, +7.84] | +0.00 [+0.00, +0.00] | +3.90 [-4.47, +12.27] |
| f40/ra7van | 24 | +0.14 [-1.75, +2.03] | +0.16 [-1.73, +2.05] | -0.11 [-0.35, +0.12] | +0.32 [-1.53, +2.18] |
| f40/rusher | 24 | -2.80 [-8.64, +3.03] | -2.55 [-8.30, +3.20] | -0.64 [-2.54, +1.27] | -2.48 [-8.54, +3.58] |
| f40/shark | 24 | +9.36 [-1.68, +20.39] | +12.03 [-0.04, +24.10] | +8.08 [-2.51, +18.67] | +2.31 [-1.55, +6.17] |
| f40/strong | 24 | +0.47 [-2.65, +3.60] | +0.47 [-2.65, +3.60] | +0.00 [+0.00, +0.00] | +0.47 [-2.65, +3.60] |
| lik/covaliu | 24 | -1.02 [-8.22, +6.17] | -1.84 [-9.07, +5.38] | -0.80 [-4.20, +2.59] | -1.69 [-8.72, +5.33] |
| lik/mixed | 24 | +8.90 [+2.50, +15.31] **win** | +8.70 [+2.23, +15.18] **win** | -0.12 [-0.46, +0.22] | +8.84 [+2.44, +15.25] **win** |
| lik/ra7van | 24 | +7.39 [+0.06, +14.73] **win** | +7.39 [+0.06, +14.73] **win** | +0.00 [+0.00, +0.00] | +7.39 [+0.06, +14.73] **win** |
| lik/rusher | 24 | +3.65 [-4.05, +11.36] | +3.65 [-4.05, +11.36] | +0.00 [+0.00, +0.00] | +3.60 [-4.07, +11.26] |
| lik/strong | 24 | +6.19 [-3.20, +15.58] | +6.19 [-3.20, +15.58] | -0.01 [-0.04, +0.01] | +6.59 [-2.83, +16.01] |
| m3/mixed | 24 | +173.93 [+124.44, +223.42] **win** | +112.96 [+58.77, +167.16] **win** | +172.16 [+122.81, +221.51] **win** | +42.91 [+3.17, +82.65] **win** |
| m3/strong | 24 | +357.46 [+295.80, +419.13] **win** | +358.04 [+296.79, +419.30] **win** | +362.29 [+301.78, +422.81] **win** | -22.88 [-88.33, +42.56] |
| s1/t24 | 24 | -0.19 [-2.78, +2.39] | +2.96 [-2.41, +8.32] | +0.00 [+0.00, +0.00] | -0.19 [-2.78, +2.39] |
| s2/t26 | 24 | -1.87 [-5.13, +1.40] | +0.60 [-4.69, +5.89] | +0.00 [+0.00, +0.00] | -1.87 [-5.13, +1.40] |
| tf/g2 | 24 | +6.17 [-0.18, +12.51] | +8.21 [+1.50, +14.93] **win** | -0.18 [-4.13, +3.77] | +5.82 [-0.39, +12.02] |
| tf/g2-bench | 24 | +8.59 [+3.37, +13.81] **win** | +13.89 [+6.01, +21.77] **win** | -0.00 [-0.01, +0.00] | +8.36 [+3.10, +13.63] **win** |
| tf/g3 | 24 | +5.87 [+1.22, +10.51] **win** | +9.90 [+2.09, +17.70] **win** | +0.04 [-2.44, +2.52] | +4.75 [+0.48, +9.02] **win** |
| tf/g3-bench | 24 | +9.36 [+2.77, +15.95] **win** | +12.37 [+3.16, +21.59] **win** | +0.97 [-1.78, +3.71] | +8.27 [+1.81, +14.73] **win** |
| tf/sunday-finals40 | 24 | -0.89 [-7.67, +5.89] | -0.92 [-6.12, +4.28] | -0.01 [-0.04, +0.01] | -0.91 [-7.69, +5.88] |
| tf/sunday-trial | 24 | -0.79 [-4.78, +3.20] | +0.31 [-4.58, +5.20] | -1.10 [-3.24, +1.05] | +0.82 [-2.64, +4.29] |
| tf/sunday-triallike | 24 | +1.64 [-0.89, +4.16] | +3.91 [-0.22, +8.04] | +0.00 [-0.00, +0.01] | +1.70 [-0.82, +4.22] |
| tlike/mixed | 24 | +0.84 [-2.41, +4.09] | +0.28 [-4.30, +4.87] | -0.25 [-0.77, +0.27] | +1.36 [-1.88, +4.61] |
| tlike/strong | 24 | -1.11 [-6.73, +4.50] | -1.11 [-6.73, +4.50] | +0.00 [+0.00, +0.00] | -1.11 [-6.73, +4.50] |
| trial/mixed | 24 | +5.93 [-1.46, +13.32] | +5.44 [-0.45, +11.34] | +4.17 [-0.92, +9.25] | +2.61 [-3.16, +8.38] |
| trial/strong | 24 | -0.75 [-7.85, +6.35] | -0.75 [-7.85, +6.35] | -0.38 [-0.96, +0.20] | -0.74 [-7.84, +6.36] |
| v2/scrim-t24 | 24 | -0.02 [-2.47, +2.43] | +1.18 [-5.19, +7.55] | -0.05 [-0.15, +0.05] | -0.05 [-2.50, +2.40] |
| v2/scrim-t26 | 24 | +1.84 [+0.01, +3.67] **win** | +4.74 [+0.51, +8.97] **win** | +0.00 [+0.00, +0.00] | +1.84 [+0.01, +3.67] **win** |
| v2/sunday | 24 | +2.77 [-1.89, +7.42] | +3.37 [-1.82, +8.56] | +0.26 [-0.12, +0.64] | +2.74 [-1.90, +7.39] |
| v2/sunday-scrim | 24 | -2.55 [-8.35, +3.26] | -3.62 [-9.72, +2.47] | -0.08 [-0.24, +0.08] | -2.53 [-8.34, +3.28] |
| v2/sunday-sniper | 24 | +5.32 [+0.08, +10.55] **win** | +5.89 [+1.32, +10.47] **win** | +0.00 [+0.00, +0.00] | +5.32 [+0.08, +10.55] **win** |


### 3.5 #131 after review #425 (the domLead gate) and #148

**Gated #131** (card/131 @2ae37a3: `domLeadRatio 3`, the early first bid only on strong dominance) merged into the
scratch with main's defaults kept; identity: base still = main, the ungated variant (`domLeadRatio 1`) = the old
c131gl, 36 episodes. Re-check vs main on `recheck131.json` (the 18 rooms where rho 1.25-2 matters: div x2, tf x7,
m3 x2, s1, s2, v2 x5), T=500, n=768 (tune#9148-9153):

| | overall | ALL-x | m3 | tf | div | s1 / s2 / v2 | room losses | DNQ |
|---|---|---|---|---|---|---|---|---|
| gated #131 vs main | **+17.10 [+13.29, +20.91]** | +0.58 [+0.15, +1.01] | +258.6 % (rank 3.93 -> 1.00) | +1.08* (g3-bench +4.96*) | +0.04 | +1.4 / 0 / -0.01 | none | 0 |
| gated vs ungated | +0.03 +- 0.04 | +0.03 +- 0.05 | 0 | | | | | |

**#148** (top1SealedCap, off by default): card/148 @17a8a95 at its defaults is bit-identical to its merge base
(main with #137 + #131 @0bc8b4d) in 70 of 70 episodes over the 35 rooms (score, rank, stores), and with #131's
parameters set to main's it is bit-identical to main before #131 (70 of 70). **After its sync** (card/148
@a048909 = main 64a832d + card/131 + #148), merged onto the scratch (main 785036b's `bot/` + the harness): go test
spice/tune ok, bit-identical to main at defaults in 70 of 70 episodes, every house's score (jitter/skew 10).

## 4. The full-compute tune (Phase C)

**Base:** `bot/tune/gauntlet/base-sunday.json` on card/142 (40c7eed) = main + #131 dom-gl + I18 (and #137, sim
neutral, and #143's zoo), the merge set as one full parameter file (the search needs every dimension's start
value). If the merge set changes, regenerate it (step 1) and keep the space in step: a dimension on a rule that is
off in the base turns the rule on.

**What it tunes:** 21 live dimensions (`bot/tune/gauntlet/space-sunday.json`): the v2 auction
(`firstStoreBudgetFrac`, `auctionHorizon`, `sealedBidSigma`, `winProbPrior`, `valueRealization`,
`workingCapitalTicks`, `guardWantTol`, `slotEndRounds`), the merged rules (`ladderFitFloor`, `domLiftMax`,
`domRatioLo`, `domKeepRatio`, and `topLiftFrac` from 0 = off, so the search may turn the lift on), pricing
(`repWeight`, `repHorizonCap`, `repHorizonGame`, `maxUndercut`, `minMargin`) and supply (`bufferTicks`,
`supplyMargin`, `tick0Premium`). Boxes are centred on the current values. Left out: the v1 auction knobs (`alpha`,
`greed`, `bargainFactor`, `collapseFactor`: inert under `auctionOptV2`), network timing (`hiddenTargetMs`,
`snipeLeadMs`: the sim cannot judge the host's clock, #137) and #135's cheap partner (off, section 3).

**Objective (robust):** `tune --group-weight 0.3` (new, card #139) = 0.7 x tune's objective (0.7 mean ratio + 0.3
CVaR10 - DNQ) + 0.3 x the mean ratio of the worst quarter of the room groups (the first `/` part of the room names:
f40, lik, div, tf, trial, tlike, m3, s1, s2, v2: the worst 3 of 10). A candidate cannot buy a gain in most fields
with a loss in one.

**Episodes:** the 35 rooms of `sunday-all.json` at T=500, with the network on (`--jitter 10 --clock-skew 10`). Each
search trains on 140 episodes (4 per room) with `--heldout-maps 4`: the finals40, likely and triallike rooms keep 4
maps each out of training, because the Sunday map is unknown. At the end each search judges base, best and mean on
280 held-out episodes (seeds `seed x 1,000,003 + 500,000 + k`, never trained on). Validation (step 4) uses fresh
gauntlet seeds 1397xx that no search has seen.

**Sharding (80 cores: server-1 24, rtx5070-cpu 18, server 16, laptop-cpu 12, desktop-cpu 6, yolo-cpu 4):** 12
independent searches with different seeds, so each has its own episode list and search noise: 7 on 8 cores, 2 on 6
cores, 3 on 4 cores (pop 12). The lab measured 1.8-2.2 core-s per T=500 game; the 20-house v2 rooms cost more. That
gives about 9 min per generation on 8 cores (pop 16 x 140 episodes), about 12 on 6, and about 13 on 4 (pop 12), so
the 2h30m limit allows 11-16 generations, then 5-8 min of held-out judgement. Workers size their pools from
`$LAB_CPUS` (tune's default). Memory is 6G because of the v2 rooms.

**Commands** (from `/Users/yolooo/Developer/hackitall-card-139-card-142`, branch card/142; in zsh, write the flags
out, don't use variables):

```
# 1. (done at 40c7eed for #131 dom-gl + I18) the merge set as a full parameter file
cd bot && python3 -c "import json; b = json.load(open('params/default.json')); b.update(json.load(open('tune/gauntlet/variants/gl-i18.json'))); json.dump(b, open('tune/gauntlet/base-sunday.json', 'w'), indent=1)" && cd ..
git add bot/tune/gauntlet/base-sunday.json && git commit -m "card #142: tune base = merge set" && git push

# 2. twelve searches
lab submit 142 --run tune --grid room=tune/gauntlet/sunday-all.json --grid space=tune/gauntlet/space-sunday.json --grid base=tune/gauntlet/base-sunday.json --grid jitter=10 --grid clock-skew=10 --grid group-weight=0.3 --grid heldout-maps=4 --grid episodes=140 --grid heldout=280 --grid generations=40 --grid time-limit=2h30m --grid pop=16 --grid seed=13901,13902,13903,13904,13905,13906,13907 --cpus 8 --mem 6G
lab submit 142 --run tune --grid room=tune/gauntlet/sunday-all.json --grid space=tune/gauntlet/space-sunday.json --grid base=tune/gauntlet/base-sunday.json --grid jitter=10 --grid clock-skew=10 --grid group-weight=0.3 --grid heldout-maps=4 --grid episodes=140 --grid heldout=280 --grid generations=40 --grid time-limit=2h30m --grid pop=16 --grid seed=13911,13912 --cpus 6 --mem 6G
lab submit 142 --run tune --grid room=tune/gauntlet/sunday-all.json --grid space=tune/gauntlet/space-sunday.json --grid base=tune/gauntlet/base-sunday.json --grid jitter=10 --grid clock-skew=10 --grid group-weight=0.3 --grid heldout-maps=4 --grid episodes=140 --grid heldout=280 --grid generations=40 --grid time-limit=2h30m --grid pop=12 --grid seed=13921,13922,13923 --cpus 4 --mem 6G

# 3. collect each search's result (one TUNED_PARAMS line in its log); keep those whose "held-out best/mean" beats base
mkdir -p bot/tune/gauntlet/tuned
for r in RUN_IDS; do lab logs $r | sed -n 's/^.*TUNED_PARAMS //p' > bot/tune/gauntlet/tuned/t$r.json; done
git add bot/tune/gauntlet/tuned && git commit -m "card #142: tuned candidates" && git push

# 4. validation on fresh seeds, same gauntlet, same acceptance rule as the merge set (tA, tB, tC = the kept files)
lab submit 142 --run tune --grid room=tune/gauntlet/sunday-all.json --grid base=tune/gauntlet/base-sunday.json --grid variants=base+tune/gauntlet/tuned/tA.json+tune/gauntlet/tuned/tB.json+tune/gauntlet/tuned/tC.json --grid heldout-maps=0 --grid jitter=10 --grid clock-skew=10 --grid ticks=500 --grid heldout=140 --grid seed=139701,139702,139703,139704,139705,139706 --cpus 6 --mem 6G
lab submit 142 --run tune --grid room=tune/gauntlet/sunday-all.json --grid base=tune/gauntlet/base-sunday.json --grid variants=base+tune/gauntlet/tuned/tA.json+tune/gauntlet/tuned/tB.json+tune/gauntlet/tuned/tC.json --grid heldout-maps=0 --grid jitter=10 --grid clock-skew=10 --grid ticks=400 --grid heldout=140 --grid seed=139711,139712 --cpus 4 --mem 6G
lab submit 142 --run tune --grid room=tune/gauntlet/sunday-all.json --grid base=tune/gauntlet/base-sunday.json --grid variants=base+tune/gauntlet/tuned/tA.json+tune/gauntlet/tuned/tB.json+tune/gauntlet/tuned/tC.json --grid heldout-maps=0 --grid jitter=10 --grid clock-skew=10 --grid ticks=600 --grid heldout=140 --grid seed=139721,139722 --cpus 4 --mem 6G
python3 -I bot/tune/gauntlet/agg.py --runs VALIDATION_IDS --exclude m3 --md --ranks
```

A tuned file ships only if it passes A1/A2/A3 against `base-sunday.json` on the validation seeds, with ALL-x
positive too (m3 alone must not carry it). It then goes in as a parameter file on a review card (update
`DefaultParams()` together with `params/default.json`, because a test keeps them equal), followed by an RC
rehearsal. With tonight's queue, plan about 3h15m from submit to the validation result.

**Launched** (main session's GO, 00:40):
- tune#9079-9083: seeds 13901-13905, 8 cores, base `base-sunday.json` at 40c7eed (#131 ungated + I18 ungated).
- tune#9084-9090 (seeds 13906, 13907, 13911, 13912, 13921-13923) were cancelled while still queued, so the I18
  scarcity check (section 3.4) and the gated-#131 re-check (3.5) could run first.
- tune#9154-9156: seeds 13906, 13907 (8 cores) and 13911 (6 cores), `--time-limit 2h20m`, base
  `base-sunday-g.json` at 00735f3+ = the merge set as one file (#131 gated: `domLeadRatio 3`; I18 gated:
  `ladderMinSph 1.75`).
  Paused at gen 4-7 by the user's decision (02:22, to free cores for the war-room Sunday40 runs); their best-so-far
  params are in the Library (`tune-paused/tune915{4,5,6}-best.json`), not judged on held-out episodes.
- The search space has `domRatioLo` (1.1-2.0) and `ladderFitFloor`; not `domFirstLeadMs`, `domLeadRatio` or
  `ladderMinSph`.

### 4.1 Results (tune#9079-9083; validated 03:25-03:45)

All five searches stopped at their 2h30m limit after 17-23 generations; each beat its base on its own 280
held-out episodes (objective +0.036 / +0.107 / +0.070 / +0.054 / +0.064 for 9079-9083). `tuned/t<run>.json` holds
only the 21 searched dimensions (an overlay on the defaults, so main's gates `domLeadRatio 3` and `ladderMinSph
1.75` stay); `tmed.json` is their per-dimension median.

| tuned dimension (box) | main | t9079 | t9080 | t9081 | t9082 | t9083 | tmed |
|---|---|---|---|---|---|---|---|
| `firstStoreBudgetFrac` (0.42-0.62) | 0.5 | 0.56 | 0.601 | 0.59 | 0.559 | 0.54 | 0.56 |
| `auctionHorizon` (45-110) | 70 | 77 | 63 | 91 | 72 | 82 | 77 |
| `sealedBidSigma` (0.18-0.45) | 0.3 | 0.217 | 0.442 | 0.252 | 0.292 | 0.302 | 0.292 |
| `winProbPrior` (0.35-0.65) | 0.5 | 0.429 | 0.457 | 0.489 | 0.594 | 0.559 | 0.489 |
| `valueRealization` (0.6-1) | 0.8 | 0.741 | 0.689 | 0.893 | 0.65 | 0.762 | 0.741 |
| `workingCapitalTicks` (2-4) | 3 | 2 | 2 | 2 | 2 | 2 | 2 |
| `guardWantTol` (0-0.2) | 0.1 | 0.179 | 0.195 | 0.152 | 0.0553 | 0.108 | 0.152 |
| `slotEndRounds` (3-8) | 5 | 6 | 6 | 4 | 4 | 6 | 6 |
| `ladderFitFloor` (0-0.25) | 0.1 | 0 | 0.101 | 0.0856 | 0.213 | 0.127 | 0.101 |
| `topLiftFrac` (0-0.85) | 0 | 0.0692 | 0.131 | 0.0028 | 0.0896 | 0.0359 | 0.0692 |
| `domLiftMax` (0.75-0.98) | 0.95 | 0.96 | 0.966 | 0.956 | 0.956 | 0.933 | 0.956 |
| `domRatioLo` (1.1-2) | 1.25 | 1.15 | 1.22 | 1.14 | 1.24 | 1.16 | 1.16 |
| `domKeepRatio` (2-5) | 3 | 3.77 | 3.78 | 2 | 2.28 | 3 | 3 |
| `repWeight` (0.5-2) | 1 | 1.17 | 1.45 | 1.07 | 1.67 | 1.27 | 1.27 |
| `repHorizonCap` (100-350) | 200 | 287 | 221 | 289 | 331 | 340 | 289 |
| `repHorizonGame` (0.25-0.75) | 0.5 | 0.75 | 0.467 | 0.549 | 0.335 | 0.591 | 0.549 |
| `maxUndercut` (0.05-0.3) | 0.15 | 0.148 | 0.228 | 0.24 | 0.102 | 0.15 | 0.15 |
| `minMargin` (0-0.15) | 0.05 | 0.0245 | 0.0078 | 0.0484 | 0.0058 | 0.0826 | 0.0245 |
| `bufferTicks` (0.5-2) | 1 | 0.504 | 0.505 | 1.14 | 0.661 | 0.964 | 0.661 |
| `supplyMargin` (0-0.15) | 0.05 | 0.0111 | 0.0419 | 0.0198 | 0.13 | 0.0362 | 0.0362 |
| `tick0Premium` (0-5) | 3 | 0 | 4 | 4 | 5 | 5 | 4 |

Every search moved `firstStoreBudgetFrac` up (0.54-0.60), `workingCapitalTicks` to 2 (the box edge),
`domRatioLo` down (1.14-1.24) and `repHorizonCap` up (221-340); `topLiftFrac` (0 = off in main) came back small
and positive everywhere.

**Validation** (tune#9583-9592): scratch @152ec14 = main 785036b's `bot/` + the harness, base = main's defaults
(`params/default.json`), fresh seeds 1397xx, all 35 rooms, T=500 x 6 seeds, T=400 and T=600 x 2:


| candidate | T=400 ALL (n=280) | T=500 ALL (n=840) | T=600 ALL (n=280) | T=500 ALL-x | T=500 room losses | verdict |
|---|---|---|---|---|---|---|
| t9079 | +2.35 [+0.32, +4.39] **win** | +2.61 [+1.46, +3.77] **win** | +2.79 [+0.94, +4.65] **win** | +2.97 [+1.70, +4.25] **win** | f40/rusher | reject |
| t9080 | +1.74 [-0.36, +3.83] | +4.20 [+2.95, +5.44] **win** | +2.40 [+0.53, +4.26] **win** | +4.70 [+3.32, +6.07] **win** | - | ACCEPT |
| t9081 | +1.93 [-0.16, +4.02] | +3.06 [+1.89, +4.24] **win** | +4.09 [+2.16, +6.02] **win** | +3.36 [+2.07, +4.66] **win** | v2/sunday-sniper | reject |
| t9082 | +0.00 [-1.78, +1.78] | +1.60 [+0.50, +2.71] **win** | +1.48 [-0.41, +3.36] | +1.91 [+0.70, +3.13] **win** | tf/sunday-triallike | reject |
| t9083 | +1.89 [+0.41, +3.38] **win** | +2.60 [+1.70, +3.49] **win** | +1.69 [-0.05, +3.42] | +2.85 [+1.86, +3.84] **win** | f40/adversarial, v2/sunday-sniper | reject |
| tmed | +2.92 [+1.11, +4.72] **win** | +3.23 [+2.15, +4.32] **win** | +3.20 [+1.28, +5.12] **win** | +3.61 [+2.41, +4.81] **win** | v2/sunday-sniper | reject |

**t9080 is the only candidate that passes**: +4.20 % [+2.95, +5.44] at T=500, ALL-x +4.70*, no room loss at any T,
DNQ 0, mean rank 1.51 -> 1.31, games ending with one store 9 -> 10 of 840. The others gain +1.6 to +3.2 % but each
loses one or two rooms (mostly `v2/sunday-sniper`). Picking the best of six on the same seeds favours luck, so t9080
was **repeated on fresh seeds** (tune#9639-9644, 139741-6): +4.08 % [+2.75, +5.41], ALL-x +4.83*; T=200
(regression check, tune#9645-9646): +2.85 %*, no room loss; network stress (skew 700 ms, jitter 30,
tune#9647-9648): +5.96 %*, no room loss. Pooled (12 seeds, n=1680):

| group (T=500, validation + repeat, 12 seeds) | n | t9080 | tmed |
|---|---|---|---|
| ALL | 1680 | +4.14 [+3.23, +5.05] **win** | +3.70 [+2.89, +4.51] **win** |
| ALL-x | 1584 | +4.77 [+3.78, +5.75] **win** | +4.17 [+3.28, +5.06] **win** |
| f40 | 384 | +0.72 [-1.02, +2.46] | +0.28 [-1.25, +1.81] |
| mixed | 240 | +1.73 [-0.52, +3.98] | +2.58 [+0.64, +4.53] **win** |
| strong | 240 | +2.85 [+1.39, +4.30] **win** | +2.38 [+0.98, +3.78] **win** |
| shark | 48 | +6.12 [-0.76, +12.99] | +1.33 [-4.43, +7.08] |
| covaliu | 96 | +2.89 [-0.34, +6.12] | -1.30 [-4.03, +1.43] |
| adversarial | 48 | -4.31 [-7.53, -1.09] **LOSS** | -2.80 [-5.41, -0.19] **LOSS** |
| gta67 | 48 | -2.95 [-6.97, +1.06] | -3.60 [-7.53, +0.33] |
| rusher | 96 | -0.35 [-2.85, +2.14] | +0.13 [-2.69, +2.96] |
| ra7van | 96 | +2.18 [-0.93, +5.28] | +2.98 [+0.36, +5.61] **win** |
| lik | 240 | +1.47 [-0.06, +3.00] | +0.59 [-0.92, +2.10] |
| div | 96 | +9.62 [+2.57, +16.67] **win** | +9.78 [+3.87, +15.69] **win** |
| finals40 | 48 | +7.95 [-0.94, +16.83] | +9.80 [+0.55, +19.05] **win** |
| likely | 48 | +10.91 [+0.30, +21.52] **win** | +9.77 [+1.89, +17.64] **win** |
| tf | 336 | +5.78 [+4.07, +7.50] **win** | +6.76 [+5.29, +8.24] **win** |
| g2 | 48 | +13.35 [+7.92, +18.79] **win** | +12.02 [+6.79, +17.25] **win** |
| g2-bench | 48 | +10.02 [+5.74, +14.29] **win** | +9.96 [+5.66, +14.27] **win** |
| g3 | 48 | +4.56 [+0.83, +8.29] **win** | +5.09 [+2.62, +7.56] **win** |
| g3-bench | 48 | +10.70 [+6.45, +14.95] **win** | +11.50 [+8.09, +14.91] **win** |
| sunday-trial | 48 | +3.49 [-1.04, +8.01] | +6.52 [+2.84, +10.20] **win** |
| sunday-finals40 | 48 | -3.80 [-8.68, +1.09] | +0.41 [-3.15, +3.97] |
| sunday-triallike | 48 | +1.81 [-1.45, +5.07] | +1.40 [-2.08, +4.88] |
| trial | 96 | +10.08 [+5.98, +14.18] **win** | +8.92 [+4.23, +13.61] **win** |
| tlike | 96 | +2.71 [-0.52, +5.94] | +2.63 [-0.06, +5.32] |
| m3 | 96 | -1.58 [-3.63, +0.47] | -0.56 [-1.30, +0.19] |
| s1 | 48 | +11.34 [+4.60, +18.08] **win** | +6.13 [+0.17, +12.09] **win** |
| t24 | 48 | +11.34 [+4.60, +18.08] **win** | +6.13 [+0.17, +12.09] **win** |
| s2 | 48 | +5.77 [+0.79, +10.76] **win** | +4.15 [-0.19, +8.50] |
| t26 | 48 | +5.77 [+0.79, +10.76] **win** | +4.15 [-0.19, +8.50] |
| v2 | 240 | +8.83 [+5.43, +12.23] **win** | +6.89 [+3.72, +10.05] **win** |
| scrim-t24 | 48 | +17.03 [+7.35, +26.70] **win** | +16.92 [+7.26, +26.58] **win** |
| scrim-t26 | 48 | +6.79 [-0.41, +13.98] | +2.04 [-2.72, +6.80] |
| sunday | 48 | +6.60 [+1.05, +12.16] **win** | +5.46 [+0.04, +10.89] **win** |
| sunday-sniper | 48 | +3.26 [-0.32, +6.84] | +1.05 [-3.65, +5.76] |
| sunday-scrim | 48 | +7.97 [-0.33, +16.27] | +6.38 [-0.39, +13.16] |

**The adversarial room.** The repeat flagged `f40/adversarial` (kamikaze, blitz, pebble, cornerer, unpriced):
pooled -4.31 % [-7.53, -1.09] over 48 games, though we still rank first there (1.10 -> 1.06). An ablation on that
room alone (tune#9650-9653, n=280) put it on the five pricing dimensions (`repWeight`, `repHorizonCap`,
`repHorizonGame`, `maxUndercut`, `minMargin`): t9080 -2.82 %*, pricing reset to main -0.65 +- 1.63, auction
reset -1.87 %*, rules reset -2.70 %*, supply reset -3.43 %*. A third sample did not repeat it (tune#9660-9663,
n=280: t9080 -0.40 +- 1.91; tune#9654-9659 on the 35 rooms: adversarial +0.52), so it is real but smaller and
map-dependent: about -1.5 % pooled. `t9080-mm` (t9080 with main's `minMargin` and `maxUndercut`) and
`t9080-noprice` lose part of the gain (+2.97 % and +2.69 % vs t9080's +3.39 % on the same seeds, tune#9654-9659)
and lose `lik/mixed` (-6.8 / -7.4 %*), so t9080 stays the candidate; the note stays.

**Fields never in training** (#152's Sunday40 / pb13 trialfield rooms, tune#9593-9594, n=280): t9080 +2.57 %
[+0.90, +4.24], no room loss; the merge set itself (main vs `premerge.json` = main before #131 and #147) is only
+1.5 % there, not significant.

### 4.2 The final field (#160 pb20/pb17, #152 s40/pb13), #153, #159, and the RC2 combination

Announcement #486 (final practice game 20, everyone's best bots): every premium 2-zone store (customer share >=
224) cleared at 70-92k, rivals keep 0.5-8k cash at tick 1, and spice's store-1 cap (about 0.50 x (cash - 2 working
capital), ~42k) wins none. The harness now prints each held store's customer share and price (`shares`, `paid`,
`medShare` in VARIANT_EP), and `final.json` (scratch) = #160's pb20 x4 + pb17 x2 and #152's s40 x5 + pb13 x2.

**t9080 on the final field** (tune#9701-9704, 40 games per room): pb20 +8.9 +- 3.1 %, rank 3.95 -> 2.59, premium
stores per game 0.39 -> 0.47, but at a lower mean price (42.6k -> 32.4k) and fewer buys at 70k or more (13 -> 6 of
160 games): **it does not change the store-1 cap regime** (`firstStoreBudgetFrac` 0.60 and 2 working-capital ticks
put the cap near 53k, still far below 70-92k); it takes the premium stores the sim's rivals leave cheap. The sim's
pb20 field underbids the real game: main wins a premium store in ~40 % of sim games at ~42k, which game 20 never
allowed, so pb20 numbers are optimistic about premium stores.

**#153 and #159** (main aff5c65 has #153 and #149 merged, #153 off by default; #159 @bd042e2 merged into the
scratch, off by default and bit-identical to main in 70 of 70 episodes; #149's final commit and #153-off also
bit-identical, 70/70). One batch, fresh seeds, 7 arms: `c153` = `tightSupply`, `c159` = `concFrac 0.92`, `c159t` =
both, and each with t9080 (tune#9839-9852):


| candidate | T=400 ALL (n=280) | T=500 ALL (n=840) | T=600 ALL (n=280) | T=500 ALL-x | T=500 room losses | verdict |
|---|---|---|---|---|---|---|
| c153 | +2.29 [+1.60, +2.97] **win** | +2.55 [+2.11, +2.98] **win** | +2.61 [+1.89, +3.32] **win** | +2.83 [+2.35, +3.31] **win** | - | ACCEPT |
| c159 | -1.57 [-3.11, -0.04] **LOSS** | -1.13 [-2.04, -0.22] **LOSS** | -1.20 [-2.84, +0.45] | -1.25 [-2.26, -0.25] **LOSS** | tf/sunday-triallike, v2/scrim-t26, v2/sunday, v2/sunday-scrim, v2/sunday-sniper | reject |
| c159t | +0.81 [-0.88, +2.50] | +1.12 [+0.13, +2.12] **win** | +1.48 [-0.24, +3.21] | +1.24 [+0.14, +2.35] **win** | v2/scrim-t26, v2/sunday, v2/sunday-scrim | reject |
| t9080 | +4.82 [+2.80, +6.83] **win** | +3.18 [+1.97, +4.39] **win** | +4.41 [+2.20, +6.63] **win** | +3.53 [+2.18, +4.87] **win** | - | ACCEPT |
| t9080-c153 | +7.38 [+5.35, +9.41] **win** | +6.35 [+5.11, +7.59] **win** | +7.94 [+5.72, +10.15] **win** | +7.05 [+5.68, +8.41] **win** | - | ACCEPT |
| t9080-c159t | +5.84 [+3.61, +8.07] **win** | +5.46 [+4.09, +6.82] **win** | +6.25 [+3.89, +8.61] **win** | +6.05 [+4.54, +7.56] **win** | v2/sunday-scrim | reject |

On top of t9080 + #153, #159 costs -0.84 %* at T=500 (-1.43* at T=400, -1.57* at T=600) and loses v2/sunday-scrim
-13.7, sunday-sniper -12.9, scrim-t26 -8.8, sunday -6.9, tf/g2 -2.0. Final-field rooms (n=520; premium = share >=
224):

| rooms (n) | arm: total change vs main · mean rank · win % · games ending with one store · premium stores per game · games with >= 1 premium · mean price of a premium store |
|---|---|
| ALL (520) | base: r2.14 w64% one5 p1.18 g71% $37.4k<br>c153: +0.99±0.16 r2.08 w66% one5 p1.18 g71% $37.4k<br>c159: +0.41±1.88 r1.96 w64% one48 p1.25 g89% $58.5k<br>c159t: +0.96±1.87 r1.93 w67% one48 p1.25 g89% $58.5k<br>t9080: +4.05±1.52 r1.80 w71% one2 p1.15 g74% $35.6k<br>t9080-c153: +5.60±1.54 r1.73 w73% one2 p1.15 g74% $35.6k<br>t9080-c159t: +4.30±1.87 r1.61 w72% one14 p1.14 g80% $48.0k |
| pb20 (160) | base: r3.42 w44% one4 p0.43 g41% $41.3k<br>c153: +1.21±0.36 r3.26 w45% one4 p0.43 g41% $41.3k<br>c159: +10.59±3.83 r2.61 w57% one35 p0.97 g85% $71.9k<br>c159t: +11.09±3.79 r2.57 w58% one35 p0.97 g85% $71.9k<br>t9080: +5.41±3.00 r2.63 w56% one2 p0.52 g51% $29.4k<br>t9080-c153: +7.01±3.00 r2.45 w61% one2 p0.52 g51% $29.4k<br>t9080-c159t: +12.54±3.64 r1.93 w69% one8 p0.68 g64% $48.1k |
| pb17 (80) | base: r2.71 w41% p0.34 g30% $55.7k<br>c153: -0.37±0.18 r2.76 w41% p0.34 g30% $55.7k<br>c159: +9.99±4.27 r2.08 w61% one3 p0.66 g61% $71.9k<br>c159t: +9.18±4.26 r2.12 w62% one3 p0.66 g61% $71.9k<br>t9080: +3.42±3.90 r2.36 w44% p0.31 g29% $43.3k<br>t9080-c153: +3.12±3.86 r2.35 w44% p0.31 g29% $43.3k<br>t9080-c159t: +7.33±4.19 r2.06 w51% p0.45 g41% $57.2k |
| s40 (200) | base: r1.25 w84% one1 p1.94 g100% $38.7k<br>c153: +0.84±0.21 r1.22 w85% one1 p1.94 g100% $38.7k<br>c159: -6.40±2.47 r1.56 w68% one1 p1.55 g100% $53.8k<br>c159t: -5.83±2.49 r1.53 w70% one1 p1.55 g100% $53.8k<br>t9080: +2.41±1.66 r1.18 w86% p1.75 g100% $39.6k<br>t9080-c153: +3.95±1.63 r1.15 w88% p1.75 g100% $39.6k<br>t9080-c159t: -0.61±2.48 r1.28 w80% p1.57 g99% $49.5k |
| pb13 (80) | base: r1.25 w80% p1.64 g100% $27.7k<br>c153: +1.91±0.36 r1.20 w82% p1.64 g100% $27.7k<br>c159: -1.78±4.58 r1.55 w74% one9 p1.64 g100% $48.1k<br>c159t: -0.36±4.63 r1.46 w79% one9 p1.64 g100% $48.1k<br>t9080: +6.32±4.58 r1.15 w90% p1.77 g100% $28.0k<br>t9080-c153: +8.99±4.61 r1.12 w91% p1.77 g100% $28.0k<br>t9080-c159t: +4.38±5.15 r1.34 w80% one6 p1.69 g100% $41.9k |

#159 is the only arm that buys premium stores at 70-92k (pb20: 0.97 per game at 72k), and it wins pb20 (+10.6 %
alone; +5.2 %* on top of t9080 + #153) and pb17 (+4.1 %*), but it loses s40 (-4.4 %*) and pb13 (-4.2 %*), and alone
it ends 35 of 160 pb20 games with ONE store (4 for main). DNQ 0 in every arm; no overpay loss on the old-field rooms
(div/finals40, div/likely, f40). **Verdict on these inputs: t9080 + #153 passes (+6.35 % [+5.11, +7.59], no room loss, T400
+7.38*, T600 +7.94*, the gains add); #159 @bd042e2 fails as a default.** Both inputs went stale right after:
#159 @bd042e2 lacked the slot-2 fix (after a rule win spice never bid again: the one-store endings and the v2 losses
above; fixed in @52bbdb5, re-run in 4.4), and neon reported two bugs in `tightSupply` (avoidance can jump to 48
ticks in one tick; it never resets when pc == listed + 1, the game 17/20 drills), fixed on #163: **c153 is
provisional** until #163's file is re-run.

### 4.3 RC2 proposal (not tagged; the main session confirms with the user)

Superseded by 4.5-4.6: **rc2b (card #167, `params/sunday-rc2b.json`) on main ffa0e34**; rc2a (card #164, t9080
alone) is the same binary's fallback params file. Tag and runbook lines: 4.9.

### 4.4 #159 @52bbdb5 (slot-2 fix) and the pb20 bar

Running (tune#9946-9961): base, c159-on, t9080, t9080 + c159-on, t9080 + c159-on + c153 (provisional), on the 35
rooms (T500 x 6, T400 / T600 x 2) and the final-field rooms (6 seeds, 60 games per room), with a hard no-loss bar on
every final-field room, pb20 and pb20-stress included (main is first in only 36 % of real pb20 games).

**Regime-flip rooms** (user bar via #516: judge on the worst room, not the mean; `bot/tune/gauntlet/flip.json` on
card/142 @7a615f0). Two room knobs: `trialShift` adds x to every trial-* seat's first-store bid fractions
(FirstFracLo/Hi, CapHi, Alpha; clamped [0.01, 1]); `copycats` swaps the last n seats for spice at main's defaults.
Rooms: pb20 at -0.2 / +0.08 / -0.4 ("cold": premium stores barely contested), pb20-stress at -0.2 / +0.08, and 3
spice copycats on pb20 / s40-g12 / pb13. 60 games per room.

**Result (tune#9946-9969; 56 rooms = 35 + 13 final-field + 8 flip, T=500, 2100 paired games per arm; vs main):**

| arm | worst room [95 % CI] | significant room losses | mean [95 % CI] |
|---|---|---|---|
| **t9080 (= #164 rc2a)** | **f40/adversarial -5.4 [-10.2, -0.6]**; next tf/finals40 -1.9 [-10.1, +6.2] | 1 | **+5.36 [+4.53, +6.18]** |
| c159-on @52bbdb5 | s40/g12-alive -23.5 [-28.0, -19.1] | 16 | -2.86 [-3.80, -1.91] |
| t9080 + c159-on | s40/g12 -21.1 [-26.6, -15.6] | 9 | -0.01 [-1.07, +1.05] |
| t9080 + c159-on + c153 (provisional) | s40/g12 -20.0 [-25.5, -14.5] | 6 | +2.04 [+0.97, +3.12] |

- t9080 is positive in every flip room: pb20 -0.2 +12.0, +0.08 +17.1, cold +3.5, pb20-stress -0.2 +6.9, +0.08 +10.1,
  copycats pb20 +19.7 / s40-g12 +12.3 / pb13 +20.0. Gauntlet rooms: pb20 +8.3, pb20-stress +9.1. T400 mean +5.0
  (no room loss), T600 mean +2.8 (one room loss, lik/covaliu -6.9 [-12.4, -1.4], n=8). DNQ 0.
- c159-on wins exactly where the field contests premium stores (pb20 +16.6 %, 1st in 66 % vs 34 %, premium in 90 %
  of games at a mean 79k) and loses wherever they are cheap: s40 -21 %, pb13 -14 %, flip cold -8.4 %, s40 copycats
  -10.2 %, sunday-scrim -22.6 %. **Not a default; a between-round switch for a game-20-like field only.**
- #159 @52bbdb5 off = main: 70 / 70 identical.

**Verdict: pin t9080 alone (card #164, on main).** #159 @80cab8b (`c159-w4`: fires only after 4 of the last 4
premium closes were hot) is running next (tune#10033-10054).

### 4.5 #159 @80cab8b (c159-w4) and #163's fixed tight (c163)

Scratch card/142 @c0b6a2f = main + #159 @80cab8b + #163 bf192f4; everything off = main (70 / 70). c159-w4 =
concFrac 0.92 firing only after 4 of the last 4 premium closes were hot; c163 = `{"tightSupply": true, "tightFix":
true}` (#163: avoidance doubles once per tick, resets after a clean window). Same 56 rooms and seeds as 4.4 (base
and t9080 reproduce 4.4 on all 650 shared games), T=500, 2100 paired games per arm (tune#10082-10179; runs fed at
most 6 at a time).

| arm (vs main) | worst room [95 % CI] | significant room losses | mean [95 % CI] |
|---|---|---|---|
| t9080 (#164) | f40/adversarial -5.4 [-10.2, -0.6] | 1 | +5.36 [+4.53, +6.18] |
| **t9080 + c163** | **m3/mixed -0.6 [-2.0, +0.9]** | **0** | **+7.73 [+6.89, +8.58]** |
| t9080 + w4 | f40/adversarial -5.4 [-10.2, -0.6] | 1 | +5.44 [+4.59, +6.29] |
| t9080 + w4 + c163 | s40/g12-alive -0.8 [-4.3, +2.7] | 0 | +7.81 [+6.95, +8.68] |

- t9080 + c163 vs t9080: +2.25 % [+2.02, +2.48] (worst tf/g2 -0.4 [-0.8, -0.1]); f40/adversarial -5.4 -> +0.3,
  pb13 +2.8, s40 +1.3, every flip room positive.
- w4 on top of t9080 + c163: +0.08 [-0.15, +0.30]; pb20 +3.3, pb20-stress +0.08 +3.0, pb20 copycats +8.7, but s40
  g12-alive -2.8 [-4.9, -0.8] and g12 -1.8 [-3.3, -0.4]. Far safer than c159-on (s40 -20 %), still a switch.

**Candidate RC2 (to discuss with the team before the user decides): main + #163 merged + params = t9080 +
`{"tightSupply": true, "tightFix": true}`.** Until #163 is on main, #164 (t9080 alone) stays the pin. 
T400 / T600 for t9080 + c163 (tune#10190-10193, 35 rooms, n = 280 each): +7.9 % / +6.75 % vs main, no room loss;
balanced P(1st) +.083 [+.027, +.140] / +.046 [+.002, +.090]; t9080 alone's T600 loss on lik/covaliu disappears.
**t9080 + c163 = card #167, `params/sunday-rc2b.json` (merged after review by partner166).**

### 4.6 Placement (user's objective, #533 / #537): P(1st) and margin per room

Selection now goes by placement: per room P(1st) (paired change vs main), margin = our score - the best qualified
rival's (tune VARIANT_EP now carries `best`), DNQ; balanced rooms first (finals40, likely, s40, pb13, pb17, pb20,
sunday-v2, trialfield), exploit (#91's barbell-gap rooms) and flip rooms as worst cases, total score only as a
tie-break. Scratch card/142 @9ff6946 = main 5528217 + #159 @79fe855 (all off = main, 70 / 70); tune#10220-10246:
27 balanced rooms of sunday-all (`sunday-bal.json`) + the 13 final-field rooms + `params/zoo/exploit-rooms.json`
+ `flip.json`, T=500, 6 seeds, arms base / t9080 (rc2a) / t9080-c163 (rc2b) / rc2b + c159-w5.

- **rc2b: balanced P(1st) .675 -> .775 (+.100 [+.077, +.123]), margin +364k -> +584k, DNQ 0; lowest room change
  -.04 (lik/mixed, v2/sunday-scrim); worst room div/finals40 .08 -> .21 (margin -759k -> -441k).**
- w5 on top of rc2b: balanced +.006 [+.000, +.012]; pb20 .50 -> .60 (+.10 [+.01, +.19]); fires in 1-5 % of s40
  games and cost 1st in 2 of 120 s40/g7 games: a switch by the placement rule.
- Exploit rooms: rc2b .19 / .23 / .46 / .61 (pb20 / pb13 / s40-g12 / mixed) vs clean-room .50 / .78 / .87. Cause
  (30 local games each with a per-round bid log): the barbell's 76,650 sealed bid ~100 ms before the deadline takes a
  top-4-customer store in 22/30 (pb20) and 26/30 (pb13) games, across rounds 1-12+; on pb13 spice bid 33-54k at
  150-250 ms on 18 of those rounds and lost all; on pb20 spice skips 115 of 120 top-4 rounds (the field clears them at
  77-94k). Fix to test after the pin: #91 weakness 1 (decisive bid at the cap and later than 100 ms on premium
  multi-zone stores, store-1 share up to ~0.78 when the worth supports it).

## BALANCED  (P1 = P(1st); dP = paired change vs base [95 % CI]; margin = mean score - best rival; DNQ)
| room | n | base | t9080 | t9080-c163 | t9080-c163-w5 |
|---|---|---|---|---|---|
| div/finals40 | 24 | 0.08 m-759k | 0.12 (+0.04 [-0.14,+0.23]) m-632k | 0.21 (+0.12 [-0.09,+0.34]) m-441k | 0.21 (+0.12 [-0.09,+0.34]) m-441k |
| div/likely | 24 | 0.29 m-736k | 0.17 (-0.12 [-0.37,+0.12]) m-489k | 0.33 (+0.04 [-0.21,+0.29]) m-358k | 0.33 (+0.04 [-0.21,+0.29]) m-344k |
| f40/adversarial | 24 | 0.83 m+833k | 0.83 (+0.00 [-0.17,+0.17]) m+612k | 0.92 (+0.08 [-0.08,+0.25]) m+794k | 0.92 (+0.08 [-0.08,+0.25]) m+794k |
| f40/covaliu | 24 | 0.62 m+223k | 0.67 (+0.04 [-0.10,+0.19]) m+430k | 0.79 (+0.17 [-0.03,+0.36]) m+588k | 0.79 (+0.17 [-0.03,+0.36]) m+588k |
| f40/gta67 | 24 | 0.75 m+668k | 0.88 (+0.12 [-0.12,+0.37]) m+915k | 0.88 (+0.12 [-0.12,+0.37]) m+1149k | 0.88 (+0.12 [-0.12,+0.37]) m+1149k |
| f40/mixed | 24 | 0.92 m+1113k | 1.00 (+0.08 [-0.03,+0.20]) m+1160k | 1.00 (+0.08 [-0.03,+0.20]) m+1275k | 1.00 (+0.08 [-0.03,+0.20]) m+1275k |
| f40/ra7van | 24 | 0.92 m+763k | 0.92 (+0.00 [-0.12,+0.12]) m+809k | 0.96 (+0.04 [-0.10,+0.19]) m+962k | 0.96 (+0.04 [-0.10,+0.19]) m+962k |
| f40/rusher | 24 | 0.92 m+559k | 0.96 (+0.04 [-0.10,+0.19]) m+859k | 1.00 (+0.08 [-0.03,+0.20]) m+969k | 1.00 (+0.08 [-0.03,+0.20]) m+969k |
| f40/shark | 24 | 0.83 m+1261k | 0.88 (+0.04 [-0.14,+0.23]) m+1355k | 0.88 (+0.04 [-0.14,+0.23]) m+1384k | 0.88 (+0.04 [-0.14,+0.23]) m+1384k |
| f40/strong | 24 | 0.83 m+635k | 0.88 (+0.04 [-0.14,+0.23]) m+680k | 0.96 (+0.12 [-0.05,+0.30]) m+986k | 0.96 (+0.12 [-0.05,+0.30]) m+986k |
| lik/covaliu | 24 | 0.79 m+325k | 0.88 (+0.08 [-0.12,+0.28]) m+316k | 0.92 (+0.12 [-0.05,+0.30]) m+422k | 0.92 (+0.12 [-0.05,+0.30]) m+422k |
| lik/mixed | 24 | 0.79 m+386k | 0.67 (-0.12 [-0.30,+0.05]) m+253k | 0.75 (-0.04 [-0.26,+0.18]) m+388k | 0.75 (-0.04 [-0.26,+0.18]) m+388k |
| lik/ra7van | 24 | 0.88 m+297k | 0.92 (+0.04 [-0.10,+0.19]) m+463k | 0.96 (+0.08 [-0.03,+0.20]) m+547k | 0.96 (+0.08 [-0.03,+0.20]) m+547k |
| lik/rusher | 24 | 0.71 m+469k | 0.79 (+0.08 [-0.08,+0.25]) m+524k | 0.79 (+0.08 [-0.08,+0.25]) m+638k | 0.79 (+0.08 [-0.08,+0.25]) m+638k |
| lik/strong | 24 | 0.67 m+156k | 0.62 (-0.04 [-0.23,+0.14]) m+203k | 0.67 (+0.00 [-0.17,+0.17]) m+263k | 0.67 (+0.00 [-0.17,+0.17]) m+263k |
| pb13/pb13 | 60 | 0.78 m+815k | 0.77 (-0.02 [-0.13,+0.09]) m+920k | 0.78 (+0.00 [-0.11,+0.11]) m+1054k | 0.78 (+0.00 [-0.11,+0.11]) m+1054k |
| pb13/pb13-weak | 60 | 0.70 m+704k | 0.80 (+0.10 [-0.02,+0.22]) m+1028k | 0.80 (+0.10 [-0.02,+0.22]) m+1151k | 0.80 (+0.10 [-0.02,+0.22]) m+1151k |
| pb17/pb17 | 60 | 0.50 m-35k | 0.53 (+0.03 [-0.08,+0.15]) m+110k | 0.53 (+0.03 [-0.08,+0.15]) m+109k | 0.53 (+0.03 [-0.08,+0.15]) m+109k |
| pb17/pb17-weak | 60 | 0.45 m+49k | 0.50 (+0.05 [-0.06,+0.16]) m+57k | 0.50 (+0.05 [-0.06,+0.16]) m+64k | 0.50 (+0.05 [-0.06,+0.16]) m+64k |
| pb20/pb20 | 60 | 0.33 m-190k | 0.52 (+0.18 [+0.06,+0.31]) m+9k | 0.50 (+0.17 [+0.04,+0.29]) m+22k | 0.60 (+0.27 [+0.14,+0.39]) m+112k |
| pb20/pb20-stress | 60 | 0.32 m-213k | 0.48 (+0.17 [+0.06,+0.27]) m-32k | 0.52 (+0.20 [+0.09,+0.31]) m+7k | 0.55 (+0.23 [+0.12,+0.35]) m+41k |
| pb20/pb20-stress-weak | 60 | 0.32 m-127k | 0.52 (+0.20 [+0.05,+0.35]) m+25k | 0.55 (+0.23 [+0.08,+0.38]) m+50k | 0.55 (+0.23 [+0.08,+0.38]) m+85k |
| pb20/pb20-weak | 60 | 0.38 m-41k | 0.53 (+0.15 [+0.03,+0.27]) m+104k | 0.55 (+0.17 [+0.04,+0.29]) m+114k | 0.60 (+0.22 [+0.08,+0.35]) m+151k |
| s40/g12 | 60 | 0.83 m+586k | 0.78 (-0.05 [-0.16,+0.06]) m+646k | 0.87 (+0.03 [-0.06,+0.13]) m+693k | 0.87 (+0.03 [-0.06,+0.13]) m+686k |
| s40/g12-alive | 60 | 0.83 m+590k | 0.85 (+0.02 [-0.08,+0.12]) m+587k | 0.92 (+0.08 [-0.01,+0.18]) m+660k | 0.92 (+0.08 [-0.01,+0.18]) m+659k |
| s40/g12-weak | 60 | 0.87 m+490k | 0.85 (-0.02 [-0.10,+0.07]) m+569k | 0.88 (+0.02 [-0.06,+0.09]) m+629k | 0.88 (+0.02 [-0.06,+0.09]) m+632k |
| s40/g7 | 60 | 0.77 m+376k | 0.88 (+0.12 [+0.01,+0.22]) m+447k | 0.87 (+0.10 [-0.01,+0.21]) m+470k | 0.85 (+0.08 [-0.03,+0.20]) m+438k |
| s40/g7-weak | 60 | 0.82 m+516k | 0.90 (+0.08 [-0.00,+0.17]) m+550k | 0.90 (+0.08 [-0.00,+0.17]) m+599k | 0.88 (+0.07 [-0.02,+0.16]) m+574k |
| tf/g2 | 24 | 0.71 m+334k | 0.96 (+0.25 [+0.07,+0.43]) m+991k | 0.92 (+0.21 [+0.00,+0.41]) m+986k | 0.92 (+0.21 [+0.00,+0.41]) m+986k |
| tf/g2-bench | 24 | 0.88 m+561k | 0.92 (+0.04 [-0.14,+0.23]) m+919k | 0.92 (+0.04 [-0.14,+0.23]) m+904k | 0.92 (+0.04 [-0.14,+0.23]) m+904k |
| tf/g3 | 24 | 0.67 m+334k | 0.83 (+0.17 [+0.01,+0.32]) m+659k | 0.83 (+0.17 [+0.01,+0.32]) m+675k | 0.83 (+0.17 [+0.01,+0.32]) m+675k |
| tf/g3-bench | 24 | 0.75 m+521k | 0.96 (+0.21 [+0.04,+0.37]) m+1135k | 0.96 (+0.21 [+0.04,+0.37]) m+1135k | 0.96 (+0.21 [+0.04,+0.37]) m+1135k |
| tf/sunday-finals40 | 24 | 0.83 m+677k | 0.92 (+0.08 [-0.08,+0.25]) m+671k | 0.96 (+0.12 [-0.05,+0.30]) m+1203k | 0.96 (+0.12 [-0.05,+0.30]) m+1203k |
| tf/sunday-trial | 24 | 0.88 m+492k | 1.00 (+0.12 [-0.01,+0.26]) m+703k | 1.00 (+0.12 [-0.01,+0.26]) m+768k | 1.00 (+0.12 [-0.01,+0.26]) m+768k |
| tf/sunday-triallike | 24 | 0.88 m+687k | 1.00 (+0.12 [-0.01,+0.26]) m+943k | 1.00 (+0.12 [-0.01,+0.26]) m+964k | 1.00 (+0.12 [-0.01,+0.26]) m+964k |
| v2/scrim-t24 | 24 | 0.62 m+623k | 0.92 (+0.29 [+0.11,+0.48]) m+1193k | 0.92 (+0.29 [+0.11,+0.48]) m+1259k | 0.92 (+0.29 [+0.11,+0.48]) m+1259k |
| v2/scrim-t26 | 24 | 0.58 m+322k | 0.96 (+0.38 [+0.14,+0.61]) m+770k | 0.88 (+0.29 [+0.07,+0.51]) m+777k | 0.88 (+0.29 [+0.07,+0.51]) m+777k |
| v2/sunday | 24 | 0.96 m+614k | 1.00 (+0.04 [-0.04,+0.12]) m+743k | 1.00 (+0.04 [-0.04,+0.12]) m+839k | 1.00 (+0.04 [-0.04,+0.12]) m+839k |
| v2/sunday-scrim | 24 | 0.96 m+736k | 0.88 (-0.08 [-0.25,+0.08]) m+625k | 0.92 (-0.04 [-0.19,+0.10]) m+758k | 0.92 (-0.04 [-0.19,+0.10]) m+758k |
| v2/sunday-sniper | 24 | 0.88 m+736k | 0.79 (-0.08 [-0.20,+0.03]) m+587k | 0.92 (+0.04 [-0.10,+0.19]) m+844k | 0.92 (+0.04 [-0.10,+0.19]) m+844k |
| **ALL BALANCED** | 1428 | 0.675 m+364k DNQ0 | 0.749 (+0.074 [+0.051,+0.097]) m+503k DNQ0 | 0.775 (+0.100 [+0.077,+0.123]) m+584k DNQ0 | 0.782 (+0.106 [+0.083,+0.129]) m+590k DNQ0 |
| worst-room P1 | | 0.08 div/finals40 | 0.12 div/finals40 | 0.21 div/finals40 | 0.21 div/finals40 |
| worst-room margin | | -759k div/finals40 | -632k div/finals40 | -441k div/finals40 | -441k div/finals40 |
  t9080: lowest dP rooms div/likely -0.12; lik/mixed -0.12; v2/sunday-scrim -0.08
  t9080-c163: lowest dP rooms lik/mixed -0.04; v2/sunday-scrim -0.04; lik/strong +0.00
  t9080-c163-w5: lowest dP rooms lik/mixed -0.04; v2/sunday-scrim -0.04; lik/strong +0.00

## EXPLOIT  (P1 = P(1st); dP = paired change vs base [95 % CI]; margin = mean score - best rival; DNQ)
| room | n | base | t9080 | t9080-c163 | t9080-c163-w5 |
|---|---|---|---|---|---|
| exploit-mixed | 90 | 0.49 m-98k | 0.53 (+0.04 [-0.06,+0.15]) m-53k | 0.61 (+0.12 [+0.02,+0.22]) m+179k | 0.61 (+0.12 [+0.02,+0.22]) m+179k |
| exploit-pb13 | 90 | 0.11 m-1064k | 0.21 (+0.10 [+0.01,+0.19]) m-714k | 0.23 (+0.12 [+0.03,+0.21]) m-618k | 0.24 (+0.13 [+0.04,+0.23]) m-595k |
| exploit-pb20 | 90 | 0.08 m-589k | 0.16 (+0.08 [-0.01,+0.16]) m-447k | 0.19 (+0.11 [+0.02,+0.20]) m-424k | 0.22 (+0.14 [+0.05,+0.24]) m-385k |
| exploit-s40-g12 | 90 | 0.31 m-376k | 0.44 (+0.13 [+0.03,+0.24]) m-150k | 0.46 (+0.14 [+0.04,+0.25]) m-112k | 0.43 (+0.12 [+0.02,+0.23]) m-116k |
| **ALL EXPLOIT** | 360 | 0.247 m-532k DNQ0 | 0.336 (+0.089 [+0.041,+0.137]) m-341k DNQ0 | 0.372 (+0.125 [+0.076,+0.174]) m-244k DNQ0 | 0.378 (+0.131 [+0.082,+0.180]) m-229k DNQ0 |
| worst-room P1 | | 0.08 exploit-pb20 | 0.16 exploit-pb20 | 0.19 exploit-pb20 | 0.22 exploit-pb20 |
| worst-room margin | | -1064k exploit-pb13 | -714k exploit-pb13 | -618k exploit-pb13 | -595k exploit-pb13 |
  t9080: lowest dP rooms exploit-mixed +0.04; exploit-pb20 +0.08; exploit-pb13 +0.10
  t9080-c163: lowest dP rooms exploit-pb20 +0.11; exploit-mixed +0.12; exploit-pb13 +0.12
  t9080-c163-w5: lowest dP rooms exploit-mixed +0.12; exploit-s40-g12 +0.12; exploit-pb13 +0.13

## FLIP  (P1 = P(1st); dP = paired change vs base [95 % CI]; margin = mean score - best rival; DNQ)
| room | n | base | t9080 | t9080-c163 | t9080-c163-w5 |
|---|---|---|---|---|---|
| flip/pb13-copy3 | 60 | 0.17 m-979k | 0.38 (+0.22 [+0.07,+0.36]) m-190k | 0.48 (+0.32 [+0.17,+0.46]) m-78k | 0.48 (+0.32 [+0.17,+0.46]) m-78k |
| flip/pb20-cold | 60 | 0.82 m+389k | 0.92 (+0.10 [+0.02,+0.18]) m+496k | 0.90 (+0.08 [-0.00,+0.17]) m+500k | 0.90 (+0.08 [-0.00,+0.17]) m+500k |
| flip/pb20-copy3 | 60 | 0.17 m-510k | 0.47 (+0.30 [+0.16,+0.44]) m-89k | 0.50 (+0.33 [+0.19,+0.48]) m-72k | 0.47 (+0.30 [+0.14,+0.46]) m-9k |
| flip/pb20-m20 | 60 | 0.42 m-112k | 0.62 (+0.20 [+0.05,+0.35]) m+182k | 0.62 (+0.20 [+0.05,+0.35]) m+188k | 0.62 (+0.20 [+0.05,+0.35]) m+188k |
| flip/pb20-p08 | 60 | 0.27 m-372k | 0.50 (+0.23 [+0.13,+0.34]) m-16k | 0.50 (+0.23 [+0.13,+0.34]) m-9k | 0.50 (+0.23 [+0.13,+0.34]) m-38k |
| flip/pb20s-m20 | 60 | 0.40 m+9k | 0.65 (+0.25 [+0.11,+0.39]) m+159k | 0.65 (+0.25 [+0.11,+0.39]) m+206k | 0.65 (+0.25 [+0.11,+0.39]) m+206k |
| flip/pb20s-p08 | 60 | 0.28 m-264k | 0.52 (+0.23 [+0.11,+0.36]) m-12k | 0.52 (+0.23 [+0.11,+0.36]) m+36k | 0.57 (+0.28 [+0.15,+0.42]) m+54k |
| flip/s40-g12-copy3 | 60 | 0.25 m-502k | 0.50 (+0.25 [+0.08,+0.42]) m-36k | 0.52 (+0.27 [+0.10,+0.43]) m-8k | 0.53 (+0.28 [+0.11,+0.45]) m+38k |
| **ALL FLIP** | 480 | 0.346 m-293k DNQ0 | 0.569 (+0.223 [+0.175,+0.270]) m+62k DNQ0 | 0.585 (+0.240 [+0.192,+0.288]) m+95k DNQ0 | 0.590 (+0.244 [+0.195,+0.293]) m+108k DNQ0 |
| worst-room P1 | | 0.17 flip/pb13-copy3 | 0.38 flip/pb13-copy3 | 0.48 flip/pb13-copy3 | 0.47 flip/pb20-copy3 |
| worst-room margin | | -979k flip/pb13-copy3 | -190k flip/pb13-copy3 | -78k flip/pb13-copy3 | -78k flip/pb13-copy3 |
  t9080: lowest dP rooms flip/pb20-cold +0.10; flip/pb20-m20 +0.20; flip/pb13-copy3 +0.22
  t9080-c163: lowest dP rooms flip/pb20-cold +0.08; flip/pb20-m20 +0.20; flip/pb20-p08 +0.23
  t9080-c163-w5: lowest dP rooms flip/pb20-cold +0.08; flip/pb20-m20 +0.20; flip/pb20-p08 +0.23


## 5. #137 (live clock drift/steps): what the sim can and cannot say

No branch is pushed yet (card taken by yolooo332/trial, `commit: -`), so nothing could be measured. The card's
paths are `bot/internal/live/**`, `spice/auction*.go`, `spice/params.go`, `arena/rehearse.py`, `arena/clockproxy*`.
The sim never runs `internal/live`, and tune/league play spice's auction with a fixed per-house clock skew (no
drift, no steps), so the gauntlet cannot rank it. Checks it needs before it ships:

1. **Sim identity:** `tune --variants base+tune/gauntlet/variants/i18.json --room tune/gauntlet/sunday.json
   --heldout 30 --heldout-maps 0 --seed 139903 --jitter 10 --clock-skew 10` on card/137 vs main: bit-identical
   VARIANT_EP lines (as in section 1). Any change to `spice/auction*.go` or `params.go` must be a no-op in the sim
   (or gated by a param that is off), otherwise the gauntlet has to rerun it like any other candidate.
2. **Its own unit test:** the synthetic sawtooth (+4.5 %/s, -1.4 s every 31 s) and the 24 recorded openings
   (`arena/house-logs/house-20261205-211243.jsonl`): landing error within ±50 ms on rounds without a step; the
   existing steady-clock tests unchanged.
3. **Real engine, clock proxy:** `arena/rehearse.py` (the RC rehearsal) behind a proxy that rewrites the server's
   time stamps with the sawtooth: ROUND_EXPIRED count (must fall to ~0 from ~3/26 rounds), sealed-snipe landing
   lead vs `hiddenTargetMs` (median and spread), bids still accepted (no BID_TOO_LOW/cooldown storms), DNQ 0,
   `--check` passes.
4. **Real engine, steady clock** (no proxy): the same rehearsal with no change in win rate, ROUND_EXPIRED 0, and
   the auction's spend per store unchanged (a regression check on the common case).
5. **Telemetry for Sunday:** per round, the estimated offset, the predicted step, the planned and the landed lead,
   and any ROUND_EXPIRED, in the house log, so the first live rounds can be checked in minutes.

### 5.1 Measured (card/137 @7a60554 merged into the scratch)

- **Sim identity:** card/137 + the harness vs main, 30 gauntlet episodes x 2 variants at jitter 10 / skew 10:
  VARIANT_EP bit-identical. At the league's network the sim cannot tell #137 from main.
- **Stress (tune#9053-9055, 360 episodes, `--clock-skew 700 --jitter 30`):** #137's failsafe against its old rule
  (`smw0` = `snipeMissWindow 0`, the pre-#137 behaviour): the old rule loses **-4.65 % [-6.43, -2.87]** of total
  score (ALL-x -4.83 [-6.68, -2.98]; f40 -4.1*, f40/strong -3.7*, tf -7.6*). When snipes land late, #137's
  failsafe is worth keeping. DNQ 0 in both.
- What the sim still cannot rank: the drift/step model itself (no drift or steps in the sim). Checks 2-5 above are
  for the live path.

#### #137 stress (700 ms skew, jitter 30): summary vs base (paired total-score change %, 95 % CI)

| candidate | T=500 ALL (n=360) | T=500 ALL-x | T=500 room losses | verdict |
|---|---|---|---|---|
| smw0 | -4.65 [-6.43, -2.88] **LOSS** | -4.83 [-6.68, -2.97] **LOSS** | f40/strong | reject |

#### #137 stress (700 ms skew, jitter 30): T=500 per group and room

| group | n | smw0 |
|---|---|---|
| ALL | 360 | -4.65 [-6.43, -2.88] **LOSS** |
| ALL-x | 336 | -4.83 [-6.68, -2.97] **LOSS** |
| div | 24 | +0.00 [+0.00, +0.00] |
| f40 | 96 | -4.12 [-7.50, -0.75] **LOSS** |
| lik | 60 | -2.82 [-6.90, +1.26] |
| m3 | 24 | -0.86 [-2.02, +0.30] |
| s1 | 12 | -14.75 [-33.56, +4.06] |
| s2 | 12 | -1.39 [-8.61, +5.83] |
| tf | 84 | -7.64 [-11.75, -3.53] **LOSS** |
| tlike | 24 | -2.20 [-8.72, +4.32] |
| trial | 24 | -5.55 [-12.15, +1.04] |
| div/finals40 | 12 | +0.00 [+0.00, +0.00] |
| div/likely | 12 | +0.00 [+0.00, +0.00] |
| f40/adversarial | 12 | -1.46 [-7.96, +5.04] |
| f40/covaliu | 12 | -4.31 [-13.69, +5.08] |
| f40/gta67 | 12 | +2.72 [-3.21, +8.66] |
| f40/mixed | 12 | -13.73 [-29.57, +2.10] |
| f40/ra7van | 12 | -6.72 [-19.75, +6.31] |
| f40/rusher | 12 | -1.18 [-4.14, +1.78] |
| f40/shark | 12 | -0.72 [-13.18, +11.74] |
| f40/strong | 12 | -6.39 [-12.37, -0.41] **LOSS** |
| lik/covaliu | 12 | -6.26 [-15.63, +3.10] |
| lik/mixed | 12 | +0.46 [-7.05, +7.97] |
| lik/ra7van | 12 | -7.37 [-15.31, +0.58] |
| lik/rusher | 12 | +3.74 [-5.76, +13.23] |
| lik/strong | 12 | -6.80 [-18.82, +5.23] |
| m3/mixed | 12 | +0.02 [-0.27, +0.31] |
| m3/strong | 12 | -1.41 [-3.33, +0.51] |
| s1/t24 | 12 | -14.75 [-33.56, +4.06] |
| s2/t26 | 12 | -1.39 [-8.61, +5.83] |
| tf/g2 | 12 | -10.00 [-21.67, +1.67] |
| tf/g2-bench | 12 | -10.01 [-22.21, +2.20] |
| tf/g3 | 12 | -12.36 [-28.42, +3.70] |
| tf/g3-bench | 12 | -15.05 [-31.18, +1.07] |
| tf/sunday-finals40 | 12 | +0.00 [+0.00, +0.00] |
| tf/sunday-trial | 12 | -0.70 [-5.51, +4.11] |
| tf/sunday-triallike | 12 | -3.95 [-13.59, +5.69] |
| tlike/mixed | 12 | -3.92 [-14.55, +6.71] |
| tlike/strong | 12 | +0.03 [-8.14, +8.20] |
| trial/mixed | 12 | -7.65 [-20.14, +4.85] |
| trial/strong | 12 | -3.04 [-6.75, +0.67] |

### 5.2 #149 (clock hardening after #137's review)

card/149 @7dad3a7 merged onto main b4f4467 (the validation scratch): **bit-identical to main in the sim** at the
league network (jitter/skew 10: 70/70 episodes over the 35 rooms) and under stress (700 ms skew, jitter 30: 35/35);
its only spice change (a snipe refused BID_TOO_LOW counts as on time for the snipe-miss window) never changes a
decision there. Its own tests: `TestClockScenarios` (12 seeds x 16 synthetic host clocks, sealed target 175 ms and
DNQ-safety 1,100 ms): no late sealed bid where #137 had 5-109 (smaller / larger / alternating steps, drift that
stops, a step every round or two, 250-300 ms late events); DNQ-safety bids never late; forward steps on a slow
clock stay a logged residual (116 late, as #137). The price: sealed bids land earlier (mean ~450-480 ms before the
deadline on stepped hosts, 184 ms on a steady one). Steady-slew bit-identity, parallel openings and two worsening
late opens pass. `internal/live` passed 4 of 5 local runs (the failure came while the machine was building in
parallel and did not reproduce: a timing-sensitive test under load).

## 6. Run ids (all on card #142, the scratch; `python3 -I bot/tune/gauntlet/agg.py --runs <ids> --exclude m3`)

| what | runs | commit |
|---|---|---|
| wave 1, T=500 | tune#8891-8898, 8948-8952; 8943 (s2/t26 only) | 4971aa0 / c526cac / 646b13f (bit-identical, section 1) |
| wave 1, T=400 / T=600 | 8909, 8910, 8944 / 8914, 8915, 8945 | |
| wave 2, T=500 / T=400 | 8978-8987 / 8988, 8989 | 0d8dab5 |
| wave 3 (#143 rooms), T=500 | 9021-9026 | a5b1787 |
| #137 stress (skew 700) | 9053-9055 | ca39abf |
| wave 4 (35 rooms, merge set), T=500 / 400 / 600 | 9056-9061 / 9062, 9063 / 9064, 9065 | e34689a |
| Phase C searches (8 / 6 / 4 cores) | 9079-9085 / 9086, 9087 / 9088-9090 | 40c7eed |
| cancelled (repeats of finished work or redundant T=400/600 shards) | 8899-8904, 8906-8908, 8911-8913, 8953-8965, 8990-8995, 9027-9030 | |
| failed first submit (zsh passed `$COMMON` as one argument: train.py ran) | train#8887-8890 | |

Wave-1 pooling: `--runs 8891-8898,8909,8910,8914,8915,8943-8945,8948-8952`; I18 pooled over waves 1-2:
`--runs <wave 1>,8978-8989 --labels base,i18`.

## 7. Caveats

- **The zoo is an imitation.** The s1/s2 and #143 rooms are the families #136/#138/#143 fitted from five exports;
  Wildcard 1 is `allin`/`trial-wildcard1`, and Razvan's new budget is only in #143's `ra7van-scrim`. Organizers'
  finals fields are unknown: the f40/lik/div rooms are our generic zoo.
- **Total score weights big rooms.** m3 (one never-played super-store map) moves the overall number by up to +8
  points for #131; ALL-x (every room without m3) is reported next to it for that reason.
- **Snapshots follow defaults.** The `div` rooms' spice snapshots are partial overlays on `DefaultParams()`, so
  after any default change they play the new defaults too (verified: 2 of 30 episodes differ on the I18 branch).
  The waves kept the scratch's defaults = main, so every variant met main's snapshots.
- **Network.** jitter 10 ms and ±10 ms clock skew per house, as the league; no drift, no steps (#137 is the
  answer to the host's sawtooth, and only a real-engine rehearsal measures it).
- **Multiple testing** (section "Key facts"): with 30 rooms, a 95 % per-room test shows ~0.75 false room losses
  per candidate; pooled waves decide when one wave contradicts another.

## 8. Files

- `bot/cmd/tune/variants.go` (new): `tune --variants`, every variant on the same episodes, paired total-score
  change with 95 % CI per group, `VARIANT_EP` lines; `--ticks`, `--jitter`, `--clock-skew`, `--map-variant`,
  `--group-weight` (robust objective) in `main.go`/`eval.go`; `"trialfield": <room>` in a rooms file (`rooms.go`).
- `bot/tune/gauntlet/`: `sunday.json` (30 rooms), `sunday-v2.json` (#143's 5 rooms, needs #143), `sunday-all.json`
  (35), `sunday-s2.json`, `variants/i18.json`, `space-sunday.json` (Phase C), `agg.py` (pool runs, acceptance,
  `--exclude`, `--labels`, `--ranks`, `--md`, `--json`).
- Scratch card/142: the candidate overlays (`variants/*.json`), `base-sunday.json`.
- Branch `sunday-i18-defaults` (a9390f9): the I18 defaults diff, no card.

### 4.7 hz (repHorizonCap 500, repHorizonGame 1.0; #555) on rc2b

Same rooms and seeds as 4.6 (base and rc2b reproduce 4.6 exactly), scratch = main ffa0e34 (+ #135 off; = main,
70 / 70), tune#10316-10355. Balanced P(1st) / margin: rc2b .775 / +584k, rc2b + hz .793 / +617k, rc2b + w5 + hz
.799 / +623k. hz vs rc2b, paired: P(1st) +.018 [+.009, +.027], margin +33k ± 9k, score +0.81 %; but one game in 24
lost in five balanced rooms (div/likely, f40/covaliu, f40/rusher, tf/sunday-trial, v2/sunday-scrim) and significant
margin losses exactly where the Sunday maps sit: tf/sunday-finals40 -155k [-259, -51], f40/ra7van -78k [-150, -7],
v2/sunday-scrim -42k [-72, -12] (score: 6 finals40 / likely / sunday rooms significantly down, worst -4.3 %). Its
gain is on pb20 / pb13 / s40-type rooms (exploit +.022, flip +.017). **Not a re-pin candidate.**

### 4.8 #169 anti-snipe (ConcSnipeHeat, off by default)

Card #169 (card/169 @4d2b199, on main ffa0e34): `concSnipeHeat` arms #159's premium rule only on late sealed
snipes (a premium close at >= 0.65 x the starting cash whose highest bid seen with >= 400 ms to go was < half the
price; the server's last poll already shows the snipe, so a first version without the 400 ms never armed). Off =
main (70 / 70). Measured on rc2b (tune#10353-10375; exploit + final-field + balanced rooms, T=500, 6 seeds): as1 =
concFrac 0.78, armed by one snipe; as3 = 0.80 with half the working-capital reserve (the 0.78 cap left ~72k after
the reserve, under the 76.65k snipe).

| vs rc2b | balanced P(1st) | balanced margin | exploit P(1st) | exploit-mixed | exploit-s40-g12 | exploit-pb13 | exploit-pb20 |
|---|---|---|---|---|---|---|---|
| as1 | +.000 [-.007, +.007] | -8k | **-.036 [-.064, -.008]** | **-.17 [-.25, -.08]** | -.04 [-.09, -.00] | +.04 [+.00, +.09] | +.02 |
| as3 | +.000 [-.007, +.007] | -8k | **-.039 [-.069, -.008]** | **-.17 [-.26, -.07]** | -.06 [-.10, -.01] | +.06 [+.01, +.10] | +.01 |

Balanced rooms: pb20 +.05 and pb13 +.02, but tf/g3-bench, tf/sunday-trial and v2/sunday-scrim -.08 each and the
sunday rooms lose 160-250k of margin: the trigger also arms on the snipers of ordinary fields and then overpays.
Against the barbell it buys one top store at ~78k while the other two barbell seats snipe the next ones, and the
cash is gone. **Verdict: no gain on the exploit rooms it was built for, losses on the sunday rooms: do not use;
#169 should not be merged** (it stays off and documented on its branch). The exploit collapse is not fixable by
outbidding one sniper; three snipers at 0.77 x cash take three stores whatever spice does, and they pay for it
(the barbell's own score stays below spice's in most games: #91).

### 4.10 rc2c = rc2b + c159-w5 + #166 (p8r150s2) + #168 (h1c)

Scratch = main 7e5e911 (#166 and #168 merged; my resolution of the two cards is main's, code for code) + #135 /
#169 off: identical to main with every switch off (70 / 70). With rc2c on, both cards' rules fire in the exploit
rooms (12 games: partner won 5, harvest floor / sweep / patience 13, slot-2 concentration 14). T=500, same rooms
and seeds as 4.6-4.8 (tune#10464-10539); base is joined from 4.7's batch, and rc2b / rc2b + w5 reproduce the
earlier batches exactly.

| balanced rooms (1428 games) | P(1st) | margin | worst room P(1st) | worst room margin |
|---|---|---|---|---|
| base | .675 | +364k | .08 div/finals40 | -759k div/finals40 |
| rc2b | .775 | +584k | .21 div/finals40 | -441k div/finals40 |
| rc2b + w5 | .782 | +590k | .21 div/finals40 | -441k div/finals40 |
| rc2b + w5 + p166 (`c166-rc2b-p8r150s2.json`) | .791 | +600k | .25 div/finals40 | -344k div/likely |
| rc2b + w5 + h168 (`c168-h1c.json`) | .789 | +605k | .21 div/finals40 | -406k div/likely |
| **rc2c** | **.797** | **+615k** | .25 div/finals40 | -394k div/likely |

Paired vs rc2b:

| vs rc2b | balanced P(1st) | balanced margin | score | exploit P(1st) | flip P(1st) | balanced rooms that lose 1st (games) |
|---|---|---|---|---|---|---|
| + w5 + p166 | +.016 [+.002, +.030] | +16k [+1, +32] | +1.61 % | +.039 [+.001, +.077] | +.040 [+.004, +.075] | s40/g7, s40/g7-weak (1 of 60 each) |
| + w5 + h168 | +.014 [+.003, +.025] | +21k [+8, +35] | +1.33 % | +.086 [+.051, +.121] | +.027 [-.000, +.054] | lik/covaliu, div/likely (2 of 24), lik/mixed, lik/ra7van (1 of 24), s40/g7-weak (1 of 60) |
| **rc2c** | **+.022 [+.005, +.038]** | **+31k [+12, +51]** | **+2.31 %** | **+.097 [+.050, +.144]** | **+.058 [+.017, +.100]** | the h168 rooms + f40/covaliu (1 of 24) |

No balanced room loses margin significantly under any of the three (the only significant score loss: tf/g3
-0.1 % under h168 / rc2c); no room's P(1st) loss is significant (lik/covaliu .92 -> .83 and div/likely .33 -> .25
are [-.20, +.03]; div/likely's mean rank improves 2.88 -> 2.58). Exploit: rc2c lifts exploit-pb20 and
exploit-s40-g12 by +.17 each, no exploit room down. **Reading:** rc2c is the best arm on every pooled measure with
no significant loss; by the strict bar (no balanced room may lose a game) no arm passes, rc2b vs base included
(lik/mixed, v2/sunday-scrim -1 of 24). The cleanest arm by that bar is rc2b + w5 + p166 (main's
`params/c166-rc2b-p8r150s2.json`). rc2c has no file on main yet.

### 4.11 rc2c-fixed (#170: fix170 31) vs rc2c

#170 merged into the scratch (fix170 0 = main, 70 / 70); same rooms and seeds, tune#10567-10590. rc2c-fixed vs
rc2c: balanced P(1st) +.006 [-.000, +.011], margin -1k, score +0.04 %; exploit -.011 [-.024, +.002]; flip +.002;
DNQ 0; no significant loss in any room (largest: v2/scrim-t26 -1 of 24, exploit-pb20 -3 of 90). **Neutral: the
interaction fixes are safe to carry and do not move placement.** Balanced P(1st) .803 (rc2b .775, rc2c .797).

rc2c-fix30 (main's `params/rc2c-fix30.json`: bits 2-16, without the two-zone partner fix; #579 calls it the Sunday
file), tune#10610-10633: vs rc2c balanced +.001 [-.003, +.004], exploit -.003, flip +.000, no significant loss;
vs rc2c-fixed balanced -.005 [-.009, -.000], exploit +.008 [-.004, +.020]. Bit 1 is not harmful on these rooms
(slightly better on the balanced rooms, slightly worse on the exploit rooms, both at the noise floor): rc2c,
rc2c-fixed and rc2c-fix30 place the same. fix30 vs rc2b: balanced +.022 [+.006, +.039], margin +30k, exploit
+.094, flip +.058, DNQ 0.

### 4.12 vortex (#165) in our seat

A separate strategy (`--strategy vortex`, 5.7k lines). The harness got one switch: a variant file
`{"_strategy": "vortex"}` plays that strategy in our seat (card/142). vortex vs rc2b, same rooms and seeds, 2268
games (tune#10541-10566):

| | balanced P(1st) | balanced margin | total score | exploit P(1st) | flip P(1st) | worst balanced room | DNQ |
|---|---|---|---|---|---|---|---|
| rc2b | .775 | +584k | | .372 | .585 | .21 div/finals40, -441k | 0 |
| rc2c-fixed | .803 | +614k | +2.2 % | .458 | .646 | .25 div/finals40 | 0 |
| vortex | **.865** (+.090 [+.066, +.113]) | +706k | +3.1 % | .569 | .758 | .29 div/likely, -433k | 0 |

Gains sit in the hot rooms (pb17 / pb20 +.25 to +.38 each, all exploit and flip rooms). Losses, vs rc2b:
v2/scrim-t26 .88 -> .67 (-.21 [-.41, -.00]), lik/covaliu .92 -> .75 (score -9.5 %), f40/adversarial .92 -> .79
(-8.1 %), v2/sunday 1.00 -> .88 (margin -224k [-413, -35], score -6.1 %), f40/mixed and tf/g2 -.08. It pays 87-96k
per store where rc2b pays 71-89k (overpays in soft fields). Collapses (score < 20 % of the best rival): 3 of 2268
(295 and 298 holding two stores in pb20-stress / pb17; 377k in f40/adversarial) against rc2b's 1 (4.13). Not
rehearsed live (restart, clock drift, stream faults). **Reading:** the strongest engine on these rooms by pooled
placement, weaker exactly in the sunday / likely / finals40 rooms, and unrehearsed: a harvest source for spice
(its two-slot DP auction), not a same-day swap.

### 4.13 The rc2b collapse (#163's tight supply)

One game in 2268 of every rc2b-based arm (rc2c, rc2c-fixed included): f40/strong, map finals40-07, seed
139854919568 (sunday-bal run seed 139854, T=500, jitter / skew 10): **rc2b 222, rank 20; rc2a (the same t9080
params without tight supply) 3.19M, rank 1**, identical store purchases. Replay: card/142 @ee655d1, `cd bot &&
DIAG_COLLAPSE=1 go test ./cmd/tune -run TestZZDiagCollapse -v`. Counters rc2a / rc2b: units sold 238,892 / 664,
contracts 287 / 38, premium_bump 61k / 0 (premium_tight 0 / 626), cheap_skip_full 76 / 787, shield_ticks 27 / 957:
tight mode switches off the premium bump that rc2a uses to get supply on crowded drills, the tight path fails
(tight_signs 25, tight_miss 14), and spice sits without stock all game. Reported on #163 (note #583). rc2b vs rc2a
is worth +.026 [+.016, +.036] balanced P(1st), margin +80k, score +2.66 %.

### 4.14 starveNoShield (#179) and the collapse scan (#637), 2026-12-06 09:30-10:20

**#179's starveNoShield 2000 caused the vortex-sunday collapses.** quick4 rooms, 100 games each, main 5fa9acc:
- vortex-sunday with starveNoShield collapsed in 4 of 400 games, all in f40/adversarial (scores 271, 802, 306, 370; rank 18).
- Replaying 3 of those games: removing starveNoShield alone gives rank 1 / 1 / 7, and adding it alone to plain vortex reproduces the collapse.
- #183 reverted it. The reverted file (arm vortex-sunday-nosns) had 0 collapses in the same 400 games.
- It ties rc2c-fix30 on P(1st) in v2/scrim-t26, lik/covaliu, f40/adversarial and v2/sunday: pooled -.020 [-.062, +.022], margin -86k [-166, -7].

**Collapse scan.** Run on card/142 @b61af1b (main + #183 + #174), runs tune#11162-11197.

Collapse scan (#637), card/142 @b61af1b (main + #183 + #174 merged), T500, jitter/skew 10, 18 runs (tune#11162-11197), DNQ 0 everywhere. Collapse = score < 20% of the best rival.
Games: f40/adversarial 800; 100 each in lik/covaliu, mixed, ra7van, rusher, strong; pb17; pb20; pb20-stress; s40/g12; s40/g7; crowd/t24-20; crowd/t26-20 (20 houses).
COLLAPSES per arm (95% upper bound):
- rc2c-fix30: 0/2000 (ub 0.15%).
- vortex-sunday, pre-#179 (main before #174): 17/2000 = 0.85% (ub 1.27%), all in f40/adversarial (17/800 = 2.1%).
- vortex-c174: 1/2000 = 0.05% (ub 0.24%): f40/adversarial finals40-08, seed 183107049373, score 469, rank 18. Also old seed pb17/pb17 139863919636 replays to 214, rank 16.
- vortex-sunday + minWCReserve 7500: 2/1780 (ub 0.35%).
P(1st) vs rc2c-fix30 (paired 95% CI):
- c174 pooled over balanced rooms: +.022 [+.000, +.043], margin +41k [-1, +84].
- c174 significantly worse in 2 cells: lik/strong .72 vs .86 (-.14 [-.24, -.04], margin -300k), and the f40/adversarial margin (-68k [-129, -7]; P1 .90 vs .91, not significant). lik/rusher is borderline: .70 vs .80 (-.10 [-.22, +.00]).
- c174 gains: pb17 .88 vs .60, pb20 .87 vs .69, pb20-stress .93 vs .63, crowd/t26 .99 vs .85.
- vortex-sunday significantly worse in f40/adversarial (.86 vs .91) and lik/strong (.75 vs .86).
CAUSE (traced tick by tick in one collapse; the others show the same counters):
- The bot puts all its cash into contracts every tick (balance ~230 after supply from tick 0), and revenue never gets ahead of that.
- From about tick 20 to the end it has 233 cash, 0 stock and 2 stores wanting stock, but no contract is affordable: 14 contracts in the whole game, the shield price on 987 of 1000 store-ticks.
- DeadlockBreak only un-shields when there is stock on the shelf, so it cannot break this state.
- It is chaotic: the same game flips rank 1 <-> rank 18 with a small change in auction prices (minWCReserve 3500 vs 7500). cashReserve 1500/3000 does not help in replays.
Replay: bot/cmd/tune/zz_diag_collapse_test.go (DIAG_VORTEX). The remaining 52-room batch runs were stopped at the freeze announcement (#655).

All arms, all 18 runs (`place3.py rc2c-fix30 vortex-sunday-nosns,vortex-c174`):

```
| room | n | rc2c-fix30 P1 / margin / DNQ | vortex-sunday-nosns P1 (dP [CI]) / margin (d [CI]) / DNQ | vortex-c174 P1 (dP [CI]) / margin (d [CI]) / DNQ |
|---|---|---|---|---|
| f40/adversarial | 800 | 0.91 / +1057k / 0 | 0.86 (-0.05 [-0.08,-0.02]) / +832k (-225k [-303,-146]) / 0 **WORSE P1+margin** | 0.90 (-0.01 [-0.04,+0.01]) / +988k (-68k [-129,-7]) / 0 **WORSE margin** |
| lik/covaliu | 100 | 0.67 / +288k / 0 | 0.71 (+0.04 [-0.06,+0.14]) / +196k (-92k [-261,+77]) / 0 | 0.65 (-0.02 [-0.12,+0.08]) / +164k (-124k [-300,+52]) / 0 |
| lik/mixed | 100 | 0.80 / +582k / 0 | 0.76 (-0.04 [-0.15,+0.07]) / +485k (-97k [-307,+112]) / 0 | 0.78 (-0.02 [-0.13,+0.09]) / +523k (-60k [-277,+158]) / 0 |
| lik/ra7van | 100 | 0.82 / +505k / 0 | 0.79 (-0.03 [-0.12,+0.06]) / +500k (-5k [-158,+147]) / 0 | 0.77 (-0.05 [-0.14,+0.04]) / +453k (-52k [-207,+104]) / 0 |
| lik/rusher | 100 | 0.80 / +404k / 0 | 0.74 (-0.06 [-0.16,+0.04]) / +311k (-94k [-275,+87]) / 0 | 0.70 (-0.10 [-0.21,+0.01]) / +271k (-133k [-319,+52]) / 0 |
| lik/strong | 100 | 0.86 / +650k / 0 | 0.75 (-0.11 [-0.21,-0.01]) / +405k (-245k [-441,-49]) / 0 **WORSE P1+margin** | 0.72 (-0.14 [-0.24,-0.04]) / +350k (-300k [-499,-101]) / 0 **WORSE P1+margin** |
| pb17/pb17 | 100 | 0.60 / +271k / 0 | 0.81 (+0.21 [+0.09,+0.33]) / +664k (+393k [+180,+606]) / 0 | 0.88 (+0.28 [+0.17,+0.39]) / +1122k (+850k [+619,+1081]) / 0 |
| pb20/pb20 | 100 | 0.69 / +206k / 0 | 0.86 (+0.17 [+0.07,+0.27]) / +407k (+201k [+87,+316]) / 0 | 0.87 (+0.18 [+0.08,+0.28]) / +548k (+342k [+218,+466]) / 0 |
| pb20/pb20-stress | 100 | 0.63 / +139k / 0 | 0.91 (+0.28 [+0.17,+0.39]) / +444k (+305k [+183,+427]) / 0 | 0.93 (+0.30 [+0.19,+0.41]) / +535k (+396k [+270,+522]) / 0 |
| s40/g12 | 100 | 0.89 / +635k / 0 | 0.91 (+0.02 [-0.06,+0.10]) / +755k (+120k [-17,+256]) / 0 | 0.94 (+0.05 [-0.02,+0.12]) / +897k (+262k [+122,+402]) / 0 |
| s40/g7 | 100 | 0.90 / +587k / 0 | 0.91 (+0.01 [-0.06,+0.08]) / +598k (+11k [-116,+137]) / 0 | 0.91 (+0.01 [-0.06,+0.08]) / +698k (+111k [-22,+243]) / 0 |
| crowd/t24-20 | 100 | 0.99 / +1071k / 0 | 1.00 (+0.01 [-0.01,+0.03]) / +1185k (+115k [+5,+225]) / 0 | 0.99 (+0.00 [-0.03,+0.03]) / +1376k (+305k [+184,+426]) / 0 |
| crowd/t26-20 | 100 | 0.85 / +595k / 0 | 0.99 (+0.14 [+0.07,+0.21]) / +793k (+198k [+72,+325]) / 0 | 0.99 (+0.14 [+0.07,+0.21]) / +873k (+278k [+153,+403]) / 0 |

POOLED vortex-sunday-nosns vs rc2c-fix30 BALANCED n=1800: dP1 +0.004 [-0.018,+0.026] dmargin -72k [-119,-26]
POOLED vortex-sunday-nosns vs rc2c-fix30 OTHER n=200: dP1 +0.075 [+0.036,+0.114] dmargin +157k [+73,+240]
POOLED vortex-c174 vs rc2c-fix30 BALANCED n=1800: dP1 +0.022 [+0.000,+0.043] dmargin +41k [-1,+84]
POOLED vortex-c174 vs rc2c-fix30 OTHER n=200: dP1 +0.070 [+0.032,+0.108] dmargin +292k [+205,+378]

SIGNIFICANTLY WORSE than rc2c-fix30: vortex-sunday-nosns: f40/adversarial (n800) P1 0.91->0.86 dP -0.05 [-0.08,-0.02] dmargin -225k [-303,-146] [P1+margin]; lik/strong (n100) P1 0.86->0.75 dP -0.11 [-0.21,-0.01] dmargin -245k [-441,-49] [P1+margin]
SIGNIFICANTLY WORSE than rc2c-fix30: vortex-c174: f40/adversarial (n800) P1 0.91->0.90 dP -0.01 [-0.04,+0.01] dmargin -68k [-129,-7] [margin]; lik/strong (n100) P1 0.86->0.72 dP -0.14 [-0.24,-0.04] dmargin -300k [-499,-101] [P1+margin]

COLLAPSES rc2c-fix30: 0 of 2000 = 0.00%, 95% upper bound 0.15%; BALANCED 0/1800 (ub 0.17%), OTHER 0/200 (ub 1.49%)
COLLAPSES vortex-sunday-nosns: 17 of 2000 = 0.85%, 95% upper bound 1.27%; BALANCED 17/1800 (ub 1.41%), OTHER 0/200 (ub 1.49%)
   f40/adversarial finals40-07 seed 183102049389 score 213198 rank 13 (best rival 3535958)
   f40/adversarial finals40-05 seed 183103049310 score 223500 rank 13 (best rival 3123017)
   f40/adversarial finals40-15 seed 183104049371 score 497946 rank 14 (best rival 3590608)
   f40/adversarial finals40-11 seed 183104049399 score 608594 rank 11 (best rival 3842862)
   f40/adversarial finals40-11 seed 183105049402 score 323945 rank 12 (best rival 3334528)
   f40/adversarial finals40-13 seed 183106049343 score 376 rank 18 (best rival 3271275)
   f40/adversarial finals40-13 seed 183106049359 score 231 rank 18 (best rival 2378275)
   f40/adversarial finals40-11 seed 183106049389 score 502057 rank 13 (best rival 3489101)
   f40/adversarial finals40-16 seed 183106049394 score 442863 rank 14 (best rival 2706354)
   f40/adversarial finals40-08 seed 183106049402 score 451781 rank 14 (best rival 4014400)
   f40/adversarial finals40-08 seed 183107049373 score 305366 rank 14 (best rival 5783620)
   f40/adversarial finals40-10 seed 183107049375 score 159009 rank 13 (best rival 4807992)
   f40/adversarial finals40-12 seed 183107049377 score 216882 rank 14 (best rival 3136949)
   f40/adversarial finals40-10 seed 183108049362 score 754235 rank 10 (best rival 4363981)
   f40/adversarial finals40-01 seed 183108049385 score 436445 rank 14 (best rival 2826980)
   f40/adversarial finals40-05 seed 183109049376 score 217141 rank 11 (best rival 2383419)
   f40/adversarial finals40-14 seed 183109049385 score 317670 rank 13 (best rival 2175006)
COLLAPSES vortex-c174: 1 of 2000 = 0.05%, 95% upper bound 0.24%; BALANCED 1/1800 (ub 0.26%), OTHER 0/200 (ub 1.49%)
   f40/adversarial finals40-08 seed 183107049373 score 469 rank 18 (best rival 6031333)
```

With the fourth arm (16 runs that carry it):

```
| room | n | rc2c-fix30 P1 / margin / DNQ | vortex-sunday-nosns P1 (dP [CI]) / margin (d [CI]) / DNQ | vortex-c174 P1 (dP [CI]) / margin (d [CI]) / DNQ | vortex-sunday-wc7500 P1 (dP [CI]) / margin (d [CI]) / DNQ |
|---|---|---|---|---|---|
| f40/adversarial | 700 | 0.91 / +1043k / 0 | 0.86 (-0.05 [-0.08,-0.01]) / +836k (-207k [-291,-124]) / 0 **WORSE P1+margin** | 0.90 (-0.00 [-0.03,+0.03]) / +998k (-46k [-112,+21]) / 0 | 0.91 (+0.01 [-0.02,+0.03]) / +1019k (-24k [-91,+42]) / 0 |
| lik/covaliu | 90 | 0.64 / +252k / 0 | 0.71 (+0.07 [-0.04,+0.17]) / +186k (-66k [-247,+116]) / 0 | 0.64 (+0.00 [-0.11,+0.11]) / +158k (-94k [-282,+95]) / 0 | 0.68 (+0.03 [-0.07,+0.13]) / +216k (-36k [-213,+141]) / 0 |
| lik/mixed | 90 | 0.80 / +592k / 0 | 0.79 (-0.01 [-0.13,+0.11]) / +527k (-65k [-282,+152]) / 0 | 0.81 (+0.01 [-0.11,+0.13]) / +583k (-9k [-235,+218]) / 0 | 0.78 (-0.02 [-0.15,+0.10]) / +521k (-71k [-300,+159]) / 0 |
| lik/ra7van | 90 | 0.81 / +494k / 0 | 0.82 (+0.01 [-0.08,+0.10]) / +557k (+63k [-90,+215]) / 0 | 0.80 (-0.01 [-0.10,+0.08]) / +502k (+8k [-150,+165]) / 0 | 0.82 (+0.01 [-0.08,+0.11]) / +563k (+69k [-86,+224]) / 0 |
| lik/rusher | 90 | 0.81 / +414k / 0 | 0.77 (-0.04 [-0.15,+0.06]) / +363k (-51k [-243,+142]) / 0 | 0.72 (-0.09 [-0.20,+0.03]) / +314k (-100k [-298,+98]) / 0 | 0.77 (-0.04 [-0.15,+0.06]) / +345k (-69k [-251,+113]) / 0 |
| lik/strong | 90 | 0.84 / +623k / 0 | 0.72 (-0.12 [-0.23,-0.01]) / +359k (-264k [-479,-49]) / 0 **WORSE P1+margin** | 0.70 (-0.14 [-0.26,-0.03]) / +313k (-311k [-529,-92]) / 0 **WORSE P1+margin** | 0.70 (-0.14 [-0.26,-0.03]) / +353k (-271k [-488,-54]) / 0 **WORSE P1+margin** |
| pb17/pb17 | 90 | 0.58 / +246k / 0 | 0.82 (+0.24 [+0.13,+0.36]) / +633k (+387k [+174,+599]) / 0 | 0.89 (+0.31 [+0.20,+0.42]) / +1112k (+866k [+635,+1097]) / 0 | 0.82 (+0.24 [+0.13,+0.36]) / +680k (+434k [+213,+655]) / 0 |
| pb20/pb20 | 90 | 0.67 / +198k / 0 | 0.86 (+0.19 [+0.09,+0.29]) / +428k (+230k [+109,+351]) / 0 | 0.87 (+0.20 [+0.10,+0.30]) / +579k (+381k [+250,+512]) / 0 | 0.88 (+0.21 [+0.11,+0.32]) / +471k (+273k [+147,+400]) / 0 |
| pb20/pb20-stress | 90 | 0.61 / +118k / 0 | 0.92 (+0.31 [+0.20,+0.43]) / +448k (+330k [+200,+460]) / 0 | 0.93 (+0.32 [+0.21,+0.43]) / +539k (+420k [+287,+554]) / 0 | 0.89 (+0.28 [+0.17,+0.39]) / +429k (+310k [+184,+436]) / 0 |
| s40/g12 | 90 | 0.89 / +637k / 0 | 0.93 (+0.04 [-0.04,+0.13]) / +784k (+147k [+11,+283]) / 0 | 0.96 (+0.07 [-0.01,+0.14]) / +925k (+288k [+145,+431]) / 0 | 0.91 (+0.02 [-0.05,+0.10]) / +770k (+133k [-2,+269]) / 0 |
| s40/g7 | 90 | 0.89 / +587k / 0 | 0.90 (+0.01 [-0.07,+0.09]) / +584k (-4k [-142,+134]) / 0 | 0.90 (+0.01 [-0.07,+0.09]) / +694k (+106k [-37,+250]) / 0 | 0.92 (+0.03 [-0.04,+0.11]) / +675k (+88k [-46,+222]) / 0 |
| crowd/t24-20 | 90 | 0.99 / +1065k / 0 | 1.00 (+0.01 [-0.01,+0.03]) / +1188k (+123k [+5,+241]) / 0 | 0.99 (+0.00 [-0.03,+0.03]) / +1384k (+319k [+187,+451]) / 0 | 0.99 (+0.00 [-0.03,+0.03]) / +1074k (+9k [-115,+132]) / 0 |
| crowd/t26-20 | 90 | 0.87 / +597k / 0 | 0.99 (+0.12 [+0.05,+0.20]) / +799k (+202k [+70,+334]) / 0 | 0.99 (+0.12 [+0.05,+0.19]) / +881k (+284k [+152,+416]) / 0 | 0.97 (+0.10 [+0.02,+0.18]) / +705k (+109k [-22,+240]) / 0 |

POOLED vortex-sunday-nosns vs rc2c-fix30 BALANCED n=1600: dP1 +0.019 [-0.004,+0.043] dmargin -51k [-100,-2]
POOLED vortex-sunday-nosns vs rc2c-fix30 OTHER n=180: dP1 +0.067 [+0.027,+0.106] dmargin +162k [+74,+251]
POOLED vortex-c174 vs rc2c-fix30 BALANCED n=1600: dP1 +0.037 [+0.015,+0.060] dmargin +68k [+23,+113]
POOLED vortex-c174 vs rc2c-fix30 OTHER n=180: dP1 +0.061 [+0.023,+0.099] dmargin +301k [+208,+394]
POOLED vortex-sunday-wc7500 vs rc2c-fix30 BALANCED n=1600: dP1 +0.037 [+0.015,+0.060] dmargin +38k [-5,+81]
POOLED vortex-sunday-wc7500 vs rc2c-fix30 OTHER n=180: dP1 +0.050 [+0.006,+0.094] dmargin +59k [-31,+149]

SIGNIFICANTLY WORSE than rc2c-fix30: vortex-sunday-nosns: f40/adversarial (n700) P1 0.91->0.86 dP -0.05 [-0.08,-0.01] dmargin -207k [-291,-124] [P1+margin]; lik/strong (n90) P1 0.84->0.72 dP -0.12 [-0.23,-0.01] dmargin -264k [-479,-49] [P1+margin]
SIGNIFICANTLY WORSE than rc2c-fix30: vortex-c174: lik/strong (n90) P1 0.84->0.70 dP -0.14 [-0.26,-0.03] dmargin -311k [-529,-92] [P1+margin]
SIGNIFICANTLY WORSE than rc2c-fix30: vortex-sunday-wc7500: lik/strong (n90) P1 0.84->0.70 dP -0.14 [-0.26,-0.03] dmargin -271k [-488,-54] [P1+margin]

COLLAPSES rc2c-fix30: 0 of 1780 = 0.00%, 95% upper bound 0.17%; BALANCED 0/1600 (ub 0.19%), OTHER 0/180 (ub 1.65%)
COLLAPSES vortex-sunday-nosns: 16 of 1780 = 0.90%, 95% upper bound 1.36%; BALANCED 16/1600 (ub 1.51%), OTHER 0/180 (ub 1.65%)
   f40/adversarial finals40-05 seed 183103049310 score 223500 rank 13 (best rival 3123017)
   f40/adversarial finals40-15 seed 183104049371 score 497946 rank 14 (best rival 3590608)
   f40/adversarial finals40-11 seed 183104049399 score 608594 rank 11 (best rival 3842862)
   f40/adversarial finals40-11 seed 183105049402 score 323945 rank 12 (best rival 3334528)
   f40/adversarial finals40-13 seed 183106049343 score 376 rank 18 (best rival 3271275)
   f40/adversarial finals40-13 seed 183106049359 score 231 rank 18 (best rival 2378275)
   f40/adversarial finals40-11 seed 183106049389 score 502057 rank 13 (best rival 3489101)
   f40/adversarial finals40-16 seed 183106049394 score 442863 rank 14 (best rival 2706354)
   f40/adversarial finals40-08 seed 183106049402 score 451781 rank 14 (best rival 4014400)
   f40/adversarial finals40-08 seed 183107049373 score 305366 rank 14 (best rival 5783620)
   f40/adversarial finals40-10 seed 183107049375 score 159009 rank 13 (best rival 4807992)
   f40/adversarial finals40-12 seed 183107049377 score 216882 rank 14 (best rival 3136949)
   f40/adversarial finals40-10 seed 183108049362 score 754235 rank 10 (best rival 4363981)
   f40/adversarial finals40-01 seed 183108049385 score 436445 rank 14 (best rival 2826980)
   f40/adversarial finals40-05 seed 183109049376 score 217141 rank 11 (best rival 2383419)
   f40/adversarial finals40-14 seed 183109049385 score 317670 rank 13 (best rival 2175006)
COLLAPSES vortex-c174: 1 of 1780 = 0.06%, 95% upper bound 0.27%; BALANCED 1/1600 (ub 0.30%), OTHER 0/180 (ub 1.65%)
   f40/adversarial finals40-08 seed 183107049373 score 469 rank 18 (best rival 6031333)
COLLAPSES vortex-sunday-wc7500: 2 of 1780 = 0.11%, 95% upper bound 0.35%; BALANCED 2/1600 (ub 0.39%), OTHER 0/180 (ub 1.65%)
   f40/adversarial finals40-13 seed 183103049382 score 10551 rank 15 (best rival 3294031)
   f40/adversarial finals40-10 seed 183109049333 score 233 rank 18 (best rival 2977936)
```

### 4.9 Pin and runbook lines (for S8, after the user decides)

- PIN OPTIONS (user decides; placement on the balanced rooms, 4.6-4.13): rc2a .749 (no collapse seen) < rc2b
  .775 < rc2c .797 ~ rc2c-fixed .803 (vortex .865 is unrehearsed, 4.12). Every rc2b-based file carries the 1-in-2268
  tight-supply collapse (4.13) until #163's owner guards it.
- RC2 PIN (card #139 / #167): `git tag sunday-rc2 ffa0e34` (main: #163 merged, #159 merged off, #167's
  `bot/params/sunday-rc2b.json`). Build on the laptop that runs it: `git worktree add --detach ../rc2 sunday-rc2 &&
  cd ../rc2/bot && go test ./... && go build -o spicebot ./cmd/bot`; `go version -m spicebot | grep vcs` must show
  revision ffa0e34 and modified=false. Start each round with `--params params/sunday-rc2b.json` (the bot logs the
  params at start: auctionHorizon 63, tightSupply true, tightFix true).
- FALLBACKS (same binary, params only): `params/sunday-rc2a.json` (t9080 without the tight supply); then
  `params/default.json`; then the tag sunday-fallback-rc0 (43bcb49) with its default.
- BETWEEN-ROUND SWITCH #159 (concentration, c159-w5): only if the last round looked like practice game 20 (the
  two-zone premium stores closed at >= 0.7 x the starting cash, one after another, and we won none). It lifts pb20
  P(1st) .50 -> .60 but fires in 1-5 % of s40-like games and lost 1st in 2 of 120 there. Needs a combined file
  (rc2b + c159-w5 = card/142 `bot/tune/gauntlet/tuned/t9080-c163-w5.json`): not on main; a one-file card if the team
  wants the switch. `params/c159-w5-tight.json` on main is NOT that file (no t9080 dims, no tightFix).
- DO NOT use hz (repHorizonCap 500 / repHorizonGame 1.0): it loses margin on the finals40 / sunday rooms (4.7).
- Selection rule used for all of this: placement first (balanced-room P(1st) and margin, worst room), exotic rooms
  only as DNQ / collapse checks; total score as a tie-break.

