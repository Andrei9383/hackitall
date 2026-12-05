# Sunday gauntlet (card #139): one fixed test over every real field, the merge set, the full tune

**Status (2026-12-06 ~01:45):** Phase B is decided (waves 1-2). Waves 3-4 (card #143's rooms, the 35-room
confirmation of the merge set) and the #137 stress test are queued; Phase C (12 searches) was launched at 01:40 on
the main session's GO. Sections 3.3, 4 and 5 are updated when they land.

## Recommendation

Merge set, in this order:
1. **#131** as it is on card/131 @0bc8b4d (the dominant-store rule ON, `c131-dom-gl`: ramp from rho 1.25).
2. **I18**: ladder-sq-v2 as the default. The diff is ready on branch `sunday-i18-defaults` (a9390f9, no card
   yet): `ladderPrice 2, rivalCond 2, ladderFitFloor 0.1, ladderFitScope 1` in `DefaultParams()` and
   `default.json`; `ladder-off.json` / `ladder-sq.json` made explicit; the ladder tests state the parameters they
   need. `go test ./...` passes. Check: on that branch `base` plays exactly as main + the i18 overlay in 28 of 30
   gauntlet episodes; the other 2 are the `div` rooms, whose spice snapshots are partial overlays and so pick up
   the new defaults too (true of every default change, #131's included).
3. **#137** only after its live checks (section 5). In the sim it is bit-identical to main at the league's network
   defaults.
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

PENDING_W34


## 4. The full-compute tune (prepared; launches when the main session confirms)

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

PENDING_TUNE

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

PENDING_137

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

