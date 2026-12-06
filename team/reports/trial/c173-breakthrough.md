# Card #173: breakthrough search beyond vortex-sunday

Baseline ("ours"): `--strategy auto --params bot/params/vortex-sunday.json` (= vortex with the #172 flags when zones are
known). Every number below is paired (same seeds, 100 games per room, 95 % intervals, Student t), judged by P(1st) and
margin = our score minus the best rival's, worst room first. Script: `team/reports/trial/c173_place.py` (copy of
c172_place.py, tag `C173`).

## Short answer

**No breakthrough found. Keep `--strategy auto --params bot/params/vortex-sunday.json` unchanged for the final.**
Nothing tried beats it with significance in any room, and the three structural ideas (barbell-style cheap shot,
continuation haircut, spice PLAYING) clearly lose. The one significant single-room gain of the screen (valueRealization
0.65 in x-s40g12, +0.08 [+0.03, +0.13]) does **not** replicate on new seeds (-0.01 [-0.05, +0.03]): the same room's
baseline moves from 0.57 (seed 173100) to 0.70 (seed 173200), so 100-game single-room wins in the exploit rooms are
noise-level. `bot/params/c173/vr65.json` (valueRealization 0.65) is the only variant that is never significantly worse
in 10 room runs and adds +21..+39k margin in the pb20 family; it is a low-risk option, not a recommendation.

## 1. Where vortex loses (diagnosis, local bid logs, seed 173100)

- exploit-s40-g12: 15 of 16 losses in 40 games go to a **barbell** (3 copies). The barbell wins with a 2,000 anchor on a
  2-zone store (or 1-zone ~150 customers) plus one 76,650 snipe on a top store, total 78.6k, against our 96.5k.
  Vortex places **no bid at all in the first ~25 of 40 rounds** (its pass value is optimistic, as #172 found), so
  2-zone stores go for 2,000 (barbell) or 3 credits (gta67-v4), and one round in the middle of the auction is not
  bought by anyone.
- exploit-pb13: 19 of 23 losses go to a barbell, same pattern (2,000 anchor + 76,650 snipe). Barbell stores also earn
  more profit per customer than ours, which suggested spice's PLAYING might be better: it is not (section 2).

## 2. Structural ideas tried (all behind params, off by default; code in bot/internal/vortex)

| idea | param | result (local 40-60 paired games, smoke only) | verdict |
|---|---|---|---|
| Cheap shot: when the DP passes a store with economic pi >= Q x map median, snipe Frac x starting cash anyway (the barbell's anchor) | `cheapShotFrac`, `cheapShotQ`, `cheapShotMaxHold` | x-s40g12: Q 1.0 -0.13 / -260k, Q 1.3 -0.07, Q 0.7 -0.35, also for slot 2 -0.45. pb20: Q 1.0 -0.13, Q 1.3 -0.02, Q 0.7 -0.23 | **harmful**: the DP is right to pass the early stores; the stores it can grab cheaply fill a slot it later needs for a premium store |
| Future haircut: continuation values (pass, and slot 2 after a win) x (1 - h) | `futureHaircut` | x-s40g12: h 0.05 +0.05, 0.10 +0.07 (n.s.), 0.20 -0.13 / -300k, 0.30 -0.25 | no gain; larger values clearly harmful |
| Hybrid: vortex auction + spice PLAYING (prices, supply) | auto `"play": "spice"` | x-pb13 -0.05 / -78k [-127, -29]; pb20 -0.10 [-0.20, -0.00] / -49k | **harmful**: vortex's Bellman pricing is the better PLAYING brain |

## 3. Single-parameter screen (lab, seed 173100, league#10699-10705)

19 single changes over vortex-sunday. Rooms x-pb13, vtx3-pb20, pb20 and s40g12 were cancelled by the verification
submit (same scenario name replaces the run); b60-s40g12, x-s40g12 and sv2 finished.

| variant | x-s40g12 | b60-s40g12 | sv2 |
|---|---|---|---|
| **vortex-sunday** P1 / margin | 0.57 / +177k | 0.75 / +442k | 0.91 / +769k |
| buf80 | +0.03 [-0.00,+0.06] / +7k | +0.00 [+0.00,+0.00] / +2k | +0.00 [+0.00,+0.00] / -3k |
| cmf90 | -0.02 [-0.05,+0.01] / -28k | -0.03 [-0.06,+0.00] / -26k | +0.00 [+0.00,+0.00] / +9k |
| emps | +0.02 [-0.04,+0.08] / -43k | +0.03 [-0.04,+0.10] / +105k | +0.00 [+0.00,+0.00] / -45k |
| fcw75 | +0.07 [-0.02,+0.16] / +29k | +0.04 [-0.05,+0.13] / -16k | +0.02 [-0.02,+0.06] / +9k |
| fo100 | +0.05 [-0.01,+0.11] / +24k | -0.04 [-0.10,+0.02] / -22k | -0.01 [-0.05,+0.03] / +15k |
| fo112 | +0.06 [-0.01,+0.13] / -18k | -0.02 [-0.08,+0.04] / -52k | +0.03 [-0.00,+0.06] / +35k |
| mu30 | +0.01 [-0.02,+0.04] / -12k | -0.29 [-0.39,-0.20] **-** / -963k | -0.03 [-0.06,+0.00] / -68k |
| orm140 | +0.03 [-0.03,+0.09] / +3k | -0.03 [-0.08,+0.02] / -14k | +0.01 [-0.01,+0.03] / +33k |
| pps45 | +0.00 [-0.03,+0.03] / +9k | +0.00 [+0.00,+0.00] / -0k | -0.01 [-0.04,+0.02] / -45k |
| qsp80 | +0.00 [+0.00,+0.00] / +0k | +0.00 [+0.00,+0.00] / +0k | +0.00 [+0.00,+0.00] / +0k |
| rep150 | +0.04 [+0.00,+0.08] **+** / +13k | -0.11 [-0.17,-0.05] **-** / -235k | -0.01 [-0.03,+0.01] / -47k |
| rn40 | +0.07 [-0.02,+0.16] / +49k | -0.02 [-0.09,+0.05] / +35k | +0.01 [-0.04,+0.06] / -9k |
| roll60 | +0.06 [-0.00,+0.12] / +18k | -0.06 [-0.12,-0.01] **-** / -51k | +0.02 [-0.01,+0.05] / +73k |
| sig20 | +0.02 [-0.03,+0.07] / +9k | -0.01 [-0.07,+0.05] / -25k | +0.02 [-0.01,+0.05] / +32k |
| sig38 | +0.04 [-0.01,+0.09] / +9k | +0.01 [-0.05,+0.07] / +60k | +0.00 [+0.00,+0.00] / -31k |
| useen32 | +0.06 [-0.02,+0.14] / -10k | -0.03 [-0.10,+0.04] / -83k | +0.01 [-0.02,+0.04] / -37k |
| vr65 | +0.08 [+0.03,+0.13] **+** / +51k | -0.02 [-0.05,+0.01] / -13k | +0.00 [+0.00,+0.00] / +4k |
| vr85 | -0.02 [-0.05,+0.01] / -12k | -0.03 [-0.06,+0.00] / -24k | +0.00 [+0.00,+0.00] / +9k |
| wc06 | +0.00 [+0.00,+0.00] / +0k | +0.00 [+0.00,+0.00] / +0k | +0.00 [+0.00,+0.00] / +0k |

Reading: b60 (60k start) does not move with any auction/pricing knob (the weakness vs spice is elsewhere);
maxUndercut 0.30 (-0.29) and repWeight 1.5 (-0.11) are harmful there. sv2 is flat (dpRollouts 60 +73k margin, sig).
In x-s40g12 almost every perturbation is positive because the baseline drew 0.57 (vs 0.59-0.70 in other batches).


## 4. Verification (lab, new seed 173200, league#10706-10718)

Candidates: vr65 (valueRealization 0.65), roll60 (dpRollouts 60), fcw75 (futureContestedW 0.75), rn40 (rolloutNoise 0.4),
vr65roll60. All are vortex-sunday plus that change. Rooms finished by the deadline:

| variant | x-s40g12 | x-pb20 | vtx3-pb20 | b60-s40g12 | pb20 | pb20s | t300-pb20 |
|---|---|---|---|---|---|---|---|
| **vortex-sunday** P1 / margin | 0.70 / +201k | 0.57 / +17k | 0.28 / -253k | 0.79 / +503k | 0.89 / +466k | 0.91 / +428k | 0.87 / +212k |
| vr65 | -0.01 [-0.05,+0.03] / -5k | -0.01 [-0.04,+0.02] / -1k | +0.04 [-0.01,+0.09] / +15k | -0.01 [-0.03,+0.01] / -42k | +0.01 [-0.01,+0.03] / +39k | +0.01 [-0.01,+0.03] / +38k | +0.02 [-0.01,+0.05] / +21k |
| roll60 | +0.04 [-0.02,+0.10] / +32k | -0.03 [-0.10,+0.04] / -10k | +0.01 [-0.07,+0.09] / -6k | -0.03 [-0.08,+0.02] / -53k | -0.01 [-0.04,+0.02] / -2k | -0.04 [-0.08,-0.00] **-** / +4k | -0.04 [-0.10,+0.02] / +3k |
| fcw75 | +0.00 [-0.08,+0.08] / +11k | +0.01 [-0.07,+0.09] / +39k | +0.03 [-0.08,+0.14] / +135k | -0.02 [-0.10,+0.06] / -65k | +0.00 [-0.06,+0.06] / -17k | -0.04 [-0.09,+0.01] / -6k | -0.05 [-0.12,+0.02] / -7k |
| rn40 | -0.03 [-0.12,+0.06] / -21k | -0.02 [-0.09,+0.05] / -3k | -0.07 [-0.16,+0.02] / -84k | +0.00 [-0.09,+0.09] / -9k | +0.01 [-0.04,+0.06] / -28k | -0.05 [-0.11,+0.01] / -9k | -0.01 [-0.08,+0.06] / -10k |
| vr65roll60 | +0.02 [-0.05,+0.09] / +27k | -0.02 [-0.08,+0.04] / -6k | +0.01 [-0.08,+0.10] / -7k | -0.01 [-0.07,+0.05] / +4k | -0.01 [-0.05,+0.03] / +19k | -0.03 [-0.07,+0.01] / +24k | -0.05 [-0.12,+0.01] / +16k |

Rooms x-pb13, pb17, pb13, s40g12, s40g7, sv2 were still running at the deadline (league#10707, #10713-10717); they
will land on the card. DNQ 0 in every finished arm.

Reading: no candidate gains significantly anywhere; roll60 is significantly worse in pb20s (-0.04), fcw75 / rn40 /
vr65roll60 lean negative in pb20s and t300. vr65 is within +-0.02 everywhere, margin +15..+39k in pb20 / pb20s / t300 /
vtx3, -42k in b60.


## Reproduce

    lab submit 173 --run league --cmd "python3 team/reports/trial/c173_place.py --games 100 --seed 173200 \
      --arms vortex@params/vortex-sunday.json,vortex@params/c173/vr65.json,..." --grid scen=x-s40g12,... --cpus 4
    python3 team/reports/trial/c173_place.py --pool <lab logs>
