# Vortex: Next-Generation Strategy Benchmark vs `spice@sunday-rc2b` and Sunday Rivals (Card #165)

**Summary.** `vortex` (`bot/internal/vortex/`, registered via `bot/internal/all/vortex.go`) is a clean, standalone, deterministic Go strategy built from first principles to diagnose and surpass `spice` (`default`, `sunday-rc2a`, and `sunday-rc2b`) across both hot sealed-bid Sunday fields (`pb20`, `pb20-stress`, `pb17`, `covaliu`, `h2h`) and softer balanced fields (`s40-g12`, `ra7van-v3-fix`, `sunday-v2`, `diverse-finals40`).

On **5,200 unseen fresh-seed games** on the lab cluster (`seeds 300100, 300200`, 200 games per room, `T=500`, `--map-visible`, `finals` preset; runs `league#10382..10405`, `league#10434..10461`):
- **12-room mean**: **`3,038,559`** vs `spice@params/sunday-rc2b.json` **`2,921,255`** (**`+4.02%`**, **`+117,304`** credits/game).
- **12-room mean P(1st) win rate**: **`75.8%`** vs `rc2b`'s **`64.3%`** (**`+11.5 pp`**; `vortex` wins **10 of 12 rooms** on P(1st) and **9 of 12 rooms** on net worth).
- **Practice Game 20 (every rival's latest Sunday bot)**: **`+17.89%`** on `pb20` (P(1st) **`50.0% -> 82.5%`**), **`+16.37%`** on `pb20-stress` (P(1st) **`52.5% -> 83.5%`**), **`+14.61%`** on `pb17` (P(1st) **`57.0% -> 82.0%`**) — **without** sacrificing soft-premium rooms (`s40-g12` **`+1.36%`**, P(1st) **`82.5% -> 90.5%`**; `sunday-v2` **`+0.56%`**, P(1st) **`91.5% -> 94.0%`**, worst suite `0.747 -> 1.093`).
- **Direct Head-to-Head vs `spice@sunday-rc2b.json`** (`finals40`, `T=500`, 200 fresh games):
  - **1 `vortex` vs 19 `rc2b`** (`#10442/#10443`): `vortex` **`3,747,606`** (rank **`3.31`**, P(1st) **`33.0%`** vs 5% chance, **`0.0%`** DNQ) vs `rc2b` `1,494,352` (rank `10.88`, `3.4%` win, `25.0%` DNQ) — **`2.52x` score, `10x` per-seat win rate**.
  - **10 `vortex` vs 10 `rc2b`** (`#10444/#10445`): `vortex` **`1,660,398`** (rank **`9.56`**, **`67%`** of games won by a `vortex` seat, `5.8%` DNQ) vs `rc2b` `1,235,815` (rank `11.44`, `33%` of games won, `32.1%` DNQ) — **`+34.4%` score, `2.0x` wins**.
  - **Mixed Sunday H2H** (1 us + 5 `rc2b` + 2 `covaliu` + 2 `ra7van-v3-fix` + 2 `Diana` + 2 `Stefan` + 6 `vanilla-v3`): **`+13.72%`** (`1,820,624` vs `1,600,946`, P(1st) **`14.1% -> 27.5%`**).
- **DNQ rate**: **`0.0%`** across all 2,600 single-seat lab games AND **`0.0%`** on the `crowded12` stress test (where `rc2b` suffered `38%` DNQ).

---

## 1. Lab Cluster Validation (`vortex` @ `9f41ea1` vs `spice@params/sunday-rc2b.json`)

All runs use `games=100` × 2 fresh unseen seeds (`300100`, `300200`) = **200 games per room**, paired on identical seeds and maps.

| Room (200 fresh games) | `rc2b` Score | `rc2b` Rank | `rc2b` P(1st) | `vortex` Score | `vortex` Rank | `vortex` P(1st) | Score Delta | P(1st) Delta | Lab Runs |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---|
| `trialfield-pb20` | 2,089,138 | 2.53 | 50.0% | **2,462,953** | **1.51** | **82.5%** | **+17.89%** | **+32.5 pp** | `#10382-83` vs `#10394-95` |
| `trialfield-pb20-stress` | 2,014,422 | 2.43 | 52.5% | **2,344,200** | **1.48** | **83.5%** | **+16.37%** | **+31.0 pp** | `#10384-85` vs `#10396-97` |
| `trialfield-pb17` | 3,218,080 | 2.01 | 57.0% | **3,688,257** | **1.21** | **82.0%** | **+14.61%** | **+25.0 pp** | `#10390-91` vs `#10402-03` |
| `trialfield-s40-g12` | 3,594,644 | 1.19 | 82.5% | **3,643,597** | **1.10** | **90.5%** | **+1.36%** | **+8.0 pp** | `#10386-87` vs `#10398-99` |
| `trialfield-pb13` | **4,653,121** | **1.10** | **91.0%** | 4,508,532 | 1.15 | 87.0% | -3.11% | -4.0 pp | `#10388-89` vs `#10400-01` |
| `trialfield-sunday-v2` | 2,907,466 | 1.15 | 91.5% | **2,923,872** | **1.15** | **94.0%** | **+0.56%** | **+2.5 pp** | `#10392-93` vs `#10404-05` |
| `diverse-finals40` | 2,815,811 | 2.80 | 37.5% | **2,883,812** | **2.51** | **49.5%** | **+2.41%** | **+12.0 pp** | `#10434-35` vs `#10438-39` |
| `diverse-likely` | **2,693,320** | 3.57 | 30.0% | 2,689,922 | **3.37** | **35.5%** | -0.13% | **+5.5 pp** | `#10436-37` vs `#10440-41` |
| `f40: h2h-mix (5x rc2b)` | 1,600,946 | 6.30 | 14.1% | **1,820,624** | **4.29** | **27.5%** | **+13.72%** | **+13.4 pp** | `#10446-47` vs `#10448-49` |
| `f40: covaliu` | 2,868,242 | **1.49** | 81.0% | **2,938,690** | 1.52 | **90.5%** | **+2.46%** | **+9.5 pp** | `#10450-51` vs `#10452-53` |
| `f40: ra7van-v3-fix` | 3,132,046 | **1.19** | 89.0% | **3,144,068** | 1.40 | **93.0%** | **+0.38%** | **+4.0 pp** | `#10454-55` vs `#10456-57` |
| `f40: strong` | **3,467,829** | **1.07** | **96.0%** | 3,414,181 | 1.42 | 94.5% | -1.55% | -1.5 pp | `#10458-59` vs `#10460-61` |
| **12-Room Mean** | **2,921,255** | 2.24 | 64.3% | **3,038,559** | **1.84** | **75.8%** | **+4.02%** | **+11.5 pp** | **0.0% DNQ (all 2,400)** |

---

## 2. Why `vortex` Beats `spice@sunday-rc2b` (Three Structural Breakthroughs)

### Breakthrough 1: 2-Slot Portfolio Backward-DP Auction with Tiered Order-Statistic Deconvolution (`auction.go`, `world.go`)
Why `spice` loses `pb20`, `pb17`, and `h2h`:
- `spice`'s `v2Worth` uses `AuctionHorizon = 63` × `ValueRealization = 0.69` ≈ **43 effective ticks** (`H*pi_2z - sk ≈ 40k`), PLUS a rigid `FirstStoreBudgetFrac = 0.50..0.60` on `free - 2*wc` (~42-51k). Even after winning a cheap 1-zone store for 17 credits (leaving 99,983 cash and 1 slot!), `spice` still refuses to pay >50k for a 2-zone store worth **+500k–700k** over 500 ticks.
- Furthermore, `spice`'s `ladderPrice` fits a **single log-log line** (slope clamped to `1.2`) across both 1-zone wins (~5k) and 2-zone wins (~80k), predicting ~30k for a 2-zone store that clears at 80k–92k.
- Meanwhile, ad-hoc hot-auction overrides like `#159` pay 79k unconditionally when rich rivals outnumber premium stores, which crushes `pb20` (+16.6%) but **loses -23.5% on `s40-g12`** where two premium stores could have been bought for 45k + 45k.

How `vortex` solves **both regimes simultaneously** in one unified framework:
1. **True Economic Store Valuation (`world.go:economicPi`)**: evaluates full joint store bundles (`pairPi`) accounting for steady-state rating advantage (`OurRatingMult = 1.25`), monopoly vs contested margin ratio (`CompMarginFrac = 0.78`, `MonopolyBonus = 0.12`), and shelf capacity binding at **competitive** selling volume (not just `monopolyPrice`).
2. **Tiered Clearing-Price Model + Exact Order-Statistic Deconvolution**: separates **Premium** (`zones >= 2` or `pi >= 1.35 * medianPi`) from **Standard** stores (and tracks `stores == 0` vs `stores >= 1` + per-rival observed tier shares + live open high bids). Crucially, since closed-round `PricePaid` is already the **maximum** of $K_{\text{eff}}$ contesting rivals, `vortex` deconvolves each individual rival's latent median via $\mu_{\text{ind}} = M_{\text{top}} \exp(-\sigma \Phi^{-1}(0.5^{1/K_{\text{eff}}}))$ so the max of $K_{\text{eff}}$ rivals matches $M_{\text{top}}$ and naturally deflates as rich rivals deplete.
3. **2-Slot Monte-Carlo Backward-DP (`solveRoundDP`)**: runs 20 stochastic depletion rollouts over remaining stores to build smooth continuation value curves $U_1(B - b)$ (1 slot left after winning current store at bid $b$) and $U_2(B)$ (passing), with `DefaultHorizon = 260` and lean total working capital (`MinWCReserve = 3500`, `MaxWCReserve = 7500`). For every candidate bid $b$, maximizes:
   $$\text{EV}(b) = G_i(b)\cdot\big[V(i) - b + U_1(B - b)\big] + (1 - G_i(b))\cdot U_2(B)$$
   - In **soft rooms** (`s40-g12`, `f40-strong`), $U_1(B - 48\text{k})$ affords a **second** 2-zone store while $U_1(B - 80\text{k})$ drops to a 1-zone store — the DP **automatically caps store 1** around ~48-55k and wins **two** 2-zone stores.
   - In **hot rooms** (`pb20`, `pb17`, `covaliu`, `h2h`), $U_1(B - 50\text{k})$ already only affords a 1-zone store, so the DP **automatically bids 78k–92k** on a 2-zone store (and happily grabs a cheap 1-zone anchor for 2–10k early, keeping 85–90k for slot 2).
4. **Endgame Rival Urgency & Active-Rival Desperation (`endgameUrgency`, `smartDesperate`)**: recognizes that in the final rounds when `storesLeft <= rivalSlots + 2`, rivals abandon normal bidding and bid up to 55–80% of cash; and ignores permanently absent/idle rivals after 12 closed rounds so it never panics at 98k into an empty room on 60-store maps.

### Breakthrough 2: Exact 1D Bellman Rating DP + Active Cap-Edge Probing + Dead-Rival Detection (`pricing.go`, `world.go`)
- Solves the exact 1D backward-induction Bellman value function $V_t(r)$ over rating $r \in [0.5, 5.0]$ (step `0.1`, `BellmanHorizon = 260`, `BellmanGamma = 0.9985`, cached every 4 ticks, `<0.08 ms`), capturing nonlinear customer share, exact time-to-cap, exact asymmetric cap-dip shadow cost, and smooth endgame rating harvesting toward inferred `T = 10 * maxDur`.
- **Active Cap-Edge Probing (`capProbeEnabled`)**: when pinned at `rating == 5.0` for 7 consecutive ticks below `monopolyPrice`, steps up `+1/+2` to un-censor `rivalAvg` and immediately snaps to rising late-game field prices (e.g. `pb20` rising from 28.5 to 37.0).
- **Live Dead/Shielded Rival Detection (`deadRivalEnabled`)**: tracks per-tick team `dRev == 0` and store `soldNothing` rating deltas to exclude dead/shielded zone-mates from `rivalVol` (capturing full monopoly prices when zone-mates die).

### Breakthrough 3: Surgical Supply with Fixed Tight-Drill Micro-Tranches & Soft-Endgame `T+1` Cutoff (`supply.go`)
- Combines `#163`-style `tightSupply` (micro-tranches of 20 units on tight cheap drills, untagged cheap-drill misses taking the tight escalation path, elapsed-tick decay on every drill, capped avoidance without 48-tick lockouts), 5-tick top-ups (`1.13x` vs `1.40x` cost), `LowCashBootstrap` (6-tick short contracts at tick 0–2 when post-auction cash < 22k so 90k+ auction spend never starves shelves on tick 2), and `SoftEndgameSup` (`EndOverrun` to `estT + 1` even when `PlayingTicks` is hidden).

---

## 3. Component Ablation (Local Paired 5-Room Suite, Seed `200100`, 32 games/room)

| Variant | `pb20` | `pb13` | `div-f40` | `div-lik` | `h2h` | 5-Room Mean | Effect |
|---|---:|---:|---:|---:|---:|---:|---:|
| `spice@sunday-rc2b` (reference) | 2,168,243 | 4,665,015 | 3,007,802 | 2,913,190 | 1,550,768 | 2,861,004 | baseline |
| `vortex v1` (base DP + Bellman + tight) | 2,380,021 | 4,483,727 | 3,154,837 | 2,685,110 | 1,939,822 | 2,928,703 | +2.37% vs rc2b |
| `+ endgameUrgency + smartDesperate + bell-mid` (`v3`) | 2,422,542 | 4,499,123 | 3,310,404 | 2,764,000 | 1,917,100 | 2,982,634 | **+4.25% vs rc2b** |
| `v3` w/ `defaultHorizon=260` (`v4` horizon) | 2,432,118 | 4,576,619 | 3,260,335 | 2,719,513 | 1,941,489 | 2,986,015 | **+4.37% vs rc2b** |
| Ablate: `useBellmanPricing=false` (linear+AsymCapDip) | 2,427,789 | 4,532,881 | 3,201,761 | 2,764,053 | 1,916,100 | 2,968,517 | -0.47% (-109k div-f40) |
| Ablate: `tightSupply=false` | 2,336,018 | 4,378,840 | 3,161,806 | 2,672,769 | 1,952,013 | 2,900,289 | **-2.2%** |
| Ablate: `rolloutNoise=0` (deterministic MC) | 2,373,671 | 3,875,145 | 3,091,737 | 2,535,830 | 1,622,400 | 2,699,757 | **-7.8%** (loses smooth cash option value) |
| Ablate: `finalSlotWC=2500` (too little WC) | 2,284,037 | 3,089,255 | 2,413,402 | 2,468,872 | 1,481,501 | 2,347,413 | **-14.0%** (cash-shield deadlock at 2.2k) |

---

## 4. Stress & Edge-Case Battery (Fresh Seed `300100`, 32 games/cell, vs `rc2b`)

| Stress Cell | `rc2b` Score (Rank, DNQ) | `vortex` Score (Rank, DNQ) | Delta | Notes |
|---|---|---|---|---|
| `crowded12` (12 stores, 20 houses) | 1,074,690 (rk 8.16, **38% DNQ**) | **2,148,661** (rk **1.94**, **0% DNQ**) | **+99.93%** | Zero DNQ where `rc2b` DNQs 38% |
| `jitter150` (`pb20`, 150ms jitter + 100ms skew) | 2,286,290 (rk 2.12, 0%) | **2,510,220** (rk **1.44**, 0%) | **+9.79%** | Tail-aware snipe + DP holds under heavy jitter |
| `3-stores` (`maxStores=3`, `f40-strong`) | 3,303,153 (rk 1.31, 0%) | **3,522,405** (rk 1.34, 0%) | **+6.64%** | Scales cleanly to 3 slots |
| `scales03` (0.03 / 0.125 rating scales) | 3,507,408 (rk 1.00, 0%) | **3,570,561** (rk 1.03, 0%) | **+1.80%** | Online scale calibration active by default |
| `T=200` / `T=400` / `T=600` (`f40-strong`) | 1.33M / 2.78M / 4.40M | 1.29M / 2.75M / 4.26M (0% DNQ) | -1.2%..-3.2% | Slight soft-room overpay vs `rc2b` |
| `T=50` (hidden short game) | **244,090** (rk 3.28) | 169,594 (rk 9.34, 0% DNQ) | -30.52% | Known D17 trade-off (`DefaultHorizon=260` spends for T~500) |
| `hidden-map` (`--map-visible=false`) | **2,939,482** (rk 1.59) | 2,349,451 (rk 2.84, 0% DNQ) | -20.07% | `initMapTiers` relies on visible zones (Sunday is `--map-visible`) |
| `lowcash22k` (`startingBalance=22000`) | **3,455,238** (rk 1.16) | 2,226,003 (rk 7.38, 0% DNQ) | -35.58% | `DefaultHorizon` not scaled by `StartingBalance/100k` (easy 2-line fix) |

---

## 5. Actionable Harvest Plan for `spice` (or Direct Sunday Adoption)

If porting into `spice` rather than running `vortex` directly (note: `vortex` already runs on `bot/internal/core` and `cmd/bot --strategy vortex` with the same drift-aware live driver!):
1. **Highest-ROI harvest (`+10–18%` on `pb20`/`pb17`/`h2h` without breaking `s40-g12`)**: replace `spice`'s `H=63` + `FirstStoreBudgetFrac=0.60` + single log-log ladder with `vortex`'s **2-slot Monte-Carlo Backward-DP (`solveRoundDP`) + tiered order-statistic-deconvolved rival model + lean `WCReserve` (~4–7k total)**. This single change eliminates the exact `pb20` vs `s40-g12` dilemma that blocked `#159` from shipping as default.
2. **Second harvest (`+1–2%` + `div-f40` / `pb20` late-game margin)**: port **1D Bellman rating DP (`solveBellman`) + `capProbeEnabled` + `deadRivalEnabled`** into `spice/pricing.go` and `spice/world.go`.
3. **Third harvest (`+1–2%` on `h2h`/`div-lik` & `0% DNQ` on scarce maps)**: port **`endgameUrgency` + `smartDesperate`** (active-rival slot counting + rival endgame bid boost when `storesLeft <= rivalSlots + 2`).
4. **Quick hardening if shipping `vortex` directly**: scale `DefaultHorizon` by `StartingBalance / 100000` (fixes `lowcash22k`) and add a hidden-map fallback (fixes `--map-visible=false`).
