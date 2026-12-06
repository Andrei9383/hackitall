# Card #177: escalation and Sunday-unknown stress for vortex-sunday

100 paired games per scenario, seed 177100, T=500 unless named, map visible; league#10719-10731. Base = vortex@params/vortex-sunday.json. e-<room>-pNN = every trialfield rival's first-store caps shifted by +0.NN (FracShift, clamped at 1.0 x cash).

| scenario | games | vortex@params/vortex-sunday.json P1 / margin | vortex P1 / margin | spice@params/rc2c-fix30.json P1 / margin | vortex - vortex@params/vortex-sunday.json: dP1 [95 %] / dmargin [95 %] | spice@params/rc2c-fix30.json - vortex@params/vortex-sunday.json: dP1 [95 %] / dmargin [95 %] |
|---|---|---|---|---|---|---|
| e-pb20-p15 | 100 | 0.79 / +371k | 0.76 / +319k | 0.40 / -175k | -0.03 [-0.12, +0.06] / -51k [-142, +39] | -0.39 [-0.52, -0.26] **-** / -546k [-709, -383] |
| e-pb17-p15 | 100 | 0.79 / +539k | 0.71 / +404k | 0.55 / +137k | -0.08 [-0.14, -0.02] **-** / -135k [-263, -6] | -0.24 [-0.36, -0.12] **-** / -402k [-653, -151] |
| e-pb20-p25 | 100 | 0.75 / +733k | 0.71 / +547k | 0.47 / +96k | -0.04 [-0.13, +0.05] / -186k [-365, -8] | -0.28 [-0.40, -0.16] **-** / -637k [-872, -402] |
| e-pb20s-p25 | 100 | 0.77 / +696k | 0.71 / +515k | 0.44 / +68k | -0.06 [-0.15, +0.03] / -180k [-357, -4] | -0.33 [-0.45, -0.21] **-** / -628k [-858, -398] |
| e-pb17-p25 | 100 | 0.47 / +33k | 0.49 / +67k | 0.44 / -47k | +0.02 [-0.05, +0.09] / +34k [-104, +173] | -0.03 [-0.14, +0.08] / -80k [-331, +171] |
| e-pb20-p40 | 100 | 0.76 / +850k | 0.67 / +564k | 0.52 / +217k | -0.09 [-0.20, +0.02] / -285k [-511, -59] | -0.24 [-0.35, -0.13] **-** / -632k [-912, -353] |
| e-pb17-p40 | 100 | 0.55 / +255k | 0.51 / +264k | 0.51 / +77k | -0.04 [-0.10, +0.02] / +9k [-133, +150] | -0.04 [-0.16, +0.08] / -178k [-476, +120] |
| e-s40g12-p15 | 100 | 0.91 / +900k | 0.95 / +948k | 0.87 / +778k | +0.04 [-0.01, +0.09] / +48k [-21, +116] | -0.04 [-0.12, +0.04] / -122k [-292, +48] |
| e-s40g12-p25 | 100 | 0.85 / +865k | 0.88 / +885k | 0.83 / +710k | +0.03 [-0.02, +0.08] / +20k [-80, +120] | -0.02 [-0.11, +0.07] / -155k [-345, +35] |
| b80-pb20 | 100 | 0.86 / +528k | 0.84 / +505k | 0.70 / +201k | -0.02 [-0.09, +0.05] / -24k [-107, +59] | -0.16 [-0.27, -0.05] **-** / -327k [-448, -207] |
| b80-s40g12 | 100 | 0.90 / +654k | 0.93 / +695k | 0.92 / +721k | +0.03 [-0.01, +0.07] / +40k [-22, +102] | +0.02 [-0.06, +0.10] / +67k [-69, +202] |
| t200-pb20 | 100 | 0.80 / +124k | 0.77 / +120k | 0.60 / +28k | -0.03 [-0.10, +0.04] / -4k [-33, +25] | -0.20 [-0.32, -0.08] **-** / -95k [-140, -51] |
| t200-s40g12 | 100 | 0.92 / +211k | 0.89 / +194k | 0.91 / +206k | -0.03 [-0.08, +0.02] / -17k [-41, +8] | -0.01 [-0.09, +0.07] / -5k [-43, +32] |

## Reading

- vortex-sunday keeps its edge over spice rc2c-fix30 under escalation on pb20 (0.75-0.79 vs 0.40-0.52) and on s40g12, at 80k cash and at T=200.
- pb17 escalated is the new worst room (+25 %: 0.47, +40 %: 0.55); spice is no better. In 40 local games of e-pb17-p25 the escalated rivals bid 100 % of cash and end the auction at balance 0 (trial-andrei-s2 in every game), so they never sell. Stores sharing zones with them become monopolies, and 'bargain' (two 1-zone stores for ~3 credits) or ra7van-trial win. Part of this is the FracShift clamp at 1.0 x cash (a sim artifact); a real bot that bids its whole cash dies the same way.
- Fix candidate (exact): a rival whose auction balance is below the cheapest drill unit price can never sign a contract; count its stores as non-rivals in economicPi. Handed to #175.
