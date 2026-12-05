# Card #105: Sunday-like "diverse" rooms, and whether past spice decisions hold in them

Branch `card/105`. Question: our test rooms do not look like Sunday (~20 different teams, 40 stores, max 2 stores
each, T~500). Would a past decision flip in a realistic room?

**Short answer.** Two decisions flip in the diverse finals40 room as specified, with 25 % of the seats spice
snapshots:
- **rule 2 (slot discipline):** turning it off (`guard-r13`) gains **+5.4 % [+1.8, +8.9]** on current main
  (control: -5.2 %);
- **the store-1 budget cap 0.50:** 0.75 (`first-budget-075`) gains **+8.4 % [+4.1, +12.7]** (control: -7.5 %).

Both flips are caused by the spice snapshots. With the same rooms minus the snapshots (`--room-shares
rival:40+strong:0+llm:40+weak:20`):
- rule 2 holds: off costs -3.6 % [-5.9, -1.2] on current main and -4.9 % [-7.2, -2.6] on the older commit;
- the cap's control margin disappears: 0.75 is -0.0 % [-2.7, +2.6] and +1.7 % [-0.9, +4.3].

**ladder-sq (I18) holds and gets stronger:** +4.7 % [+0.8, +8.6] full pool and +2.4 % [+0.3, +4.5] without
snapshots, vs control +1.3 % [+0.1, +2.4]. HT175 (`c4-ht60`) and scalecal (`c83-scalecal-reward`) hold: both are
flat everywhere.

Everything is at T=500, 256 paired games per cell on seeds 105200, measured on the merged main (#95, #103).
Section 2 has the older commit's seed sets (105000, 105100), which agree in sign, with sizes that vary between seed
sets.

## 1. What was built

- `bot/internal/zoo/kit/diverse` (new): `Generate(seed)` draws one game's room from the game seed only:
  - **house count** from {16, 18, 20, 20, 20, 22, 24};
  - **houses-1 seats drawn without repeating a pool entry** (strategy, params file), weighted by group:
    - rival ports 30 %: covaliu and 17 variants incl. #103's, gta67 v1/v2 and their files, rusher, rusher-mild;
    - strong unknowns 25 %: spice with one past feature off (guard-off, guard, auction-v2-off, pricing-v2-off,
      supply-v2-off, polish-63-off, snipe-tail-off, c4-ht250);
    - LLM one-shots 30 %: vanilla-gemini/opus v1-v3, creeper, capholder, profitmax, scavenger, driver, slotcount,
      pairzone, monopolist;
    - weak/faulty/absent 15 %: faulty-crash/onestore/noserve/timeout, ref, whale, idle, sniper, filler, and the new
      `absent`, a team that never connects;
  - a **seeded ±10-20 % jitter on each seat's main continuous params** through a per-strategy table (`Knobs` in
    `jitter.go`): budget shares, value fractions, ±40 ms on snipe leads and margins, undercut, raise steps, premium,
    bid shares. Preset bases come from `Bases`. faulty-* jitter their inner bot's knobs under `params`. Strategies
    without knobs (idle, absent, scavenger...) are seated as they are. The test checks every base against the
    strategy's exported defaults.
  - **a network class per house** (us included): 60 % 20-80 ms with jitter 15, 30 % 80-180 ms with jitter 60,
    10 % 150-300 ms with jitter 120, clock skew ±25 ms.
  - To add a strategy, add one line to `Pool`. Entries that are not registered are skipped and listed (`Describe()`):
    `ra7van`, `ra7van-r2` (#102) and `barbell`, `rusher-spice`, `drill-cartel`, `delayed-dump-pin` (#106) are
    already listed under the names their cards give, and turn on when they merge. If they land under other names,
    the header line of every run shows them as missing.
- `sim.House.JitterMs`: per-house message jitter. 0 means `Options.JitterMs`, and runs that don't set it are
  bit-identical (`bot/internal/sim/house_jitter_test.go`). Latency and skew were already per house. Nothing touches
  tick 0, so #104's randomized window combines with this (note on #104).
- `league --room diverse-finals40|diverse-likely`: the lineup is only us, the suite is the room's (finals40 or
  likely), and `--room-shares rival:40+strong:0+llm:40+weak:20` re-weights the groups for sensitivity runs.
  - Our house is `<strategy>-1`. Field houses are `<strategy>-2..` whoever sits in our seat, so the field never
    depends on us.
  - `--out` lines carry `room` (house count, our network class). The per-strategy table lists every pool entry
    (field ranking below).
- `arena/gauntlet.py`: rooms `diverse-finals40` and `diverse-likely`. `--rooms diverse` means the diverse room of
  `--suite`, so control and diverse play the same maps. `--room-shares` is passed through.
  `team/reports/105/breakdown.py` splits a diverse A/B by house count, our network class, the number of spice
  snapshots, a rusher in the room, and the number of covaliu houses.
- `tune --rooms diverse`: the two rooms at finals settings, T=500. A room JSON takes `"diverse"` and, optionally,
  `"shares": "rival:40+strong:0+llm:40+weak:20"`. Episodes draw the field, house count and
  latencies (tune's eval does not use per-house jitter or skew). finalsRooms is unchanged.
- **A/A = 0**:
  - two league runs with the same seed give byte-identical `--out` (12 games, diverse-likely, T=200);
  - `TestDiverseGameAA` (cmd/league): the same seed plays the same game, us is spice-1, and the field is unchanged
    when another strategy sits in our seat;
  - `TestDeterministic` and `TestRoomShape` (shares within ±0.06 over 2000 games), `TestEverySeatBuilds`
    (300 games, every jittered seat passes its strategy's validation), `TestKnobBases`, and tune's
    `TestDiverseRoomsEpisodes`.
- `go test ./bot/...` and pytest `tests/test_gauntlet.py` pass. `tests/test_suite.py` fails locally on main too
  (environment).

### Claims of the card, checked in code

| claim | verdict |
|---|---|
| strong room = 4 identical copies of each LLM bot | Seating true (`vanilla-gemini-v3:4+...`). "Identical" is half true: copies get different seeds and latencies; gemini-v3 adds 15-370 credits of seeded noise to its bids (auction.go 613/658/700), while opus-v2/v3 bids carry no random term. |
| every room has exactly 20 houses (rooms.go ~254) | True for finalsRooms (lineups of 19, `houses := 20`) and the gauntlet. |
| no team ever fails to connect | True: idle buys two stores at the minimum, and faulty-crash dies only in 30 % of games, mid-auction. Added `absent`. |
| uniform latency | True: league 20-120 ms uniform, global jitter 10, skew ±10; tune 20-120 ms, no jitter. |
| fewer/more houses than 20 | The sim takes any count. A round with no bid stays unsold (`NO_BIDS`), houses short of slots end DNQ and rank below. Seen: 16 houses on org-30 leave 58 of 90 stores unsold; with 22-24 houses on 40 stores, DNQ comes mostly from absent/ref/faulty-crash. |

## 2. Do past decisions hold? Main vs a decision's alternative, T=500, paired TOTAL score

Baseline is the main `spice` default. "Change" is (alternative - default) / default, per game, summed: the 95 %
interval is over games. Control is the gauntlet's control room on the same suite and seeds. Every run is a
`gauntlet.py --baseline spice --rooms diverse` lab run. Seeds 105000 and 105100 were never used for any choice.
DNQ is 0 everywhere.

A positive change means the **alternative** beats the decision we shipped, so the decision would flip.

### finals40, full pool (code 8e06b12/bf6be92, before #95/#103 merged)

| decision (alternative tested) | control 105000 (128) | diverse-finals40 105000 (128) | control 105100 (256) | diverse-finals40 105100 (256) | diverse, both seed sets (≈) | runs |
|---|---|---|---|---|---|---|
| rule 2 on (`guard-r13` = off) | -3.9 % [-5.8, -2.0] | **+7.0 %** [+2.0, +12.0] | -4.4 % [-6.1, -2.8] | +1.2 % [-1.9, +4.3] | +3.1 % [+0.5, +5.8] | 6838, 6848 |
| store-1 budget 0.50 (`first-budget-075`) | -10.2 % [-13.0, -7.5] | +3.3 % [-2.0, +8.5] | -10.5 % [-12.6, -8.3] | +3.4 % [-0.3, +7.1] | +3.4 % [+0.4, +6.4] | 6844, 6850 |
| HT 175 (`c4-ht60`) | -0.6 % [-1.0, -0.2] | **+4.8 %** [+1.6, +8.0] | +0.0 % [-0.4, +0.4] | -1.2 % [-3.2, +0.9] | +0.8 % [-1.0, +2.6] | 6846, 6849 |
| ladder off (`ladder-sq` on, I18) | +1.3 % [-0.1, +2.7] | +0.2 % [-5.4, +5.9] | +0.2 % [-0.8, +1.3] | -0.3 % [-4.9, +4.2] | -0.1 % [-3.7, +3.4] | 6840, 6851 |
| scalecal off (`c83-scalecal-reward`, I16) | -0.0 % [-0.0, +0.0] | -0.2 % [-0.4, +0.1] | | | | 6842 |

The last column pools the two independent seed sets (n-weighted mean, approximate interval from the two
standard errors). Same seeds at T=400 / T=600 (128 games, runs 6857-6860; the auction ignores T under the finals
preset, so these replay the same auctions):
- guard-r13: control -3.6 / -3.9 %, diverse **+8.1 %** [+2.9, +13.3] / **+7.1 %** [+2.1, +12.2];
- c4-ht60: control -0.0 / -0.2 %, diverse +4.0 % [+0.9, +7.2] / +4.2 % [+0.7, +7.7].

So seed set 105000's diverse-room "flips" (rule 2, HT) are consistent across T but do not replicate on 105100.

### likely suite, full pool, seeds 105000, 128 games (runs 6839-6847)

| alternative | control (likely) | diverse-likely |
|---|---|---|
| guard-r13 | -2.0 % [-4.8, +0.7] | -4.0 % [-8.9, +0.9] |
| first-budget-075 | -1.8 % [-3.0, -0.6] | -0.5 % [-2.6, +1.7] |
| c4-ht60 | -0.4 % [-1.2, +0.4] | -0.8 % [-3.3, +1.6] |
| ladder-sq | **+3.9 %** [+1.3, +6.5] | +1.7 % [-3.2, +6.5] |
| c83-scalecal-reward | -0.0 % | -0.0 % [-0.1, +0.0] |

No flips on likely: every sign matches control, but the diverse intervals are 2-4x wider.

### Why: the spice snapshots (sensitivity, seeds 105100, 256 games, `--room-shares rival:40+strong:0+llm:40+weak:20`, runs 6854-6856)

| alternative | diverse-finals40, full pool | diverse-finals40, no spice snapshots | control |
|---|---|---|---|
| guard-r13 | +1.2 % [-1.9, +4.3] | **-4.9 %** [-7.2, -2.6] | -4.4 % [-6.1, -2.8] |
| first-budget-075 | +3.4 % [-0.3, +7.1] | +1.7 % [-0.9, +4.3] | -10.5 % [-12.6, -8.3] |
| c4-ht60 | -1.2 % [-3.2, +0.9] | +0.2 % [-0.7, +1.1] | +0.0 % [-0.4, +0.4] |

Split of the full-pool runs by the number of spice-snapshot seats in the game (breakdown.py, seeds 105100):
- guard-r13: 0-3 snapshots -4.0 % [-9.0, +1.0], 4-5 snapshots +1.3 %, 6+ snapshots **+7.1 %** [+1.0, +13.1];
- first-budget-075: 0-3 snapshots -2.4 %, 6+ snapshots +8.1 % [+0.1, +16.1].

Rule 2 is inert with 22-24 houses (+0.0 % exactly, no leftovers to refuse). Budget 0.75 loses with 16 houses
(-5.4 % [-10.0, -0.8]) and 24 houses (-12.2 % [-23.4, -0.9], one-store endings 26 vs 11) and gains with 20-22
(+10 %).

Reading: rule 2 and the 0.50 cap pay against fields that leave good stores to a patient bidder. Five spice-like
houses with the same valuation do not: they take the stores rule 2 waits for. With no spice snapshots, rule 2 holds
(-4.9 %, as in control). The store-1 cap's 10 % control margin does not survive any diverse room (+1.7 % to +3.4 %
for 0.75): the control room's fixed 19-house field is where 0.75 overpays.

### Field ranking in the diverse rooms (256 games, T=500, seeds 105000; runs 7006, 7007)

Spice ranks 4.8 (finals40) and 4.6 (likely), winning 14-15 % of games. The 8 spice snapshots take ranks 4.6-6.5.
Then covaliu-agg / notoken, vanilla-gemini-v2/v3 and rusher at 6.8-8. The covaliu family sits at 7-11, and gta67
v1 at 11.7-13. The gta67-v2 family (guessed clod flags, #88) is at 17-18, near ref/absent. In control spice ranks
1.3-1.4. The diverse room is much harder, almost entirely because of the snapshots: with no snapshots spice ranks
2.3 (run 6855) and scores 3.31M vs 2.35M.

## 3. What this means

- Rule 2 and the 0.50 cap are both **patience bets**: wait for a better store, keep cash for slot 2. They pay against
  the fields we have tested so far, and against a diverse field of rival ports, LLM bots and weak teams (rule 2:
  -3.6 / -4.9 % without it). They stop paying when ~5 of 19 houses value stores the way spice does: those houses
  take the stores spice waits for. The more snapshots in the room, the bigger the flip (rule 2 off: 0-3 snapshots
  -0.1 %, 6+ snapshots +9.6 % [+2.5, +16.6]). Whether Sunday looks like that depends on whether strong rivals
  converge on spice-like valuation. #103's covaliu c4d3c06 ranks 7-11 here, not spice-like.
- The 0.50 cap's control margin (-7.5 to -10.5 % for 0.75) is a property of the control room. In diverse rooms 0.75
  is between -0.0 % and +8.4 %. It loses only with 24 houses on the older commit (-12.2 % [-23.4, -0.9], one-store
  endings 26 vs 11). Not a reason to switch blind, but the control room overstates the cap's value a lot. A
  cap that follows the room (more houses -> lower cap; spice-like rivals -> higher) is a candidate card.
- ladder-sq (I18): the evidence for switching it on gets stronger. Diverse rooms agree with control and #78, at
  +2.4 % to +4.7 % on current main.
- Diverse rooms are noisy: the per-game sigma is ~2x control, so resolving 3 % takes ~400-500 paired games per cell.
  The seed sets 105000 / 105100 / 105200 differ by more than their intervals for rule 2 (+7.0 / +1.2 / +5.4 %):
  quote two seed sets.
- The 25 % spice-snapshot share drives most of the effects. It stands in for "strong unknown teams" until #106's
  families land (they join the same group and dilute the snapshots). Until then, read the full pool and `strong:0`
  side by side, as done here.

## 4. Not done / caveats

- finalsRooms weights are unchanged. The proposal is in a lab note to @andrei/neon-strat.
- Tune ignores per-house jitter and skew (its eval.go is not on this card's paths).
- diverse-likely plays the likely suite (24-90 stores), not only 40-store maps.
- The full-pool tables were measured before #95 (spice supply defaults) and #103 (covaliu c4d3c06) merged. The
  re-run on the merged commit is in section 5.

## 5. Re-run on main with #95 and #103 (code 81bb5f6, seeds 105200, 256 games, T=500, runs 7046-7051)

| alternative | control | diverse-finals40, full pool | diverse-finals40, no snapshots |
|---|---|---|---|
| guard-r13 (rule 2 off) | -5.2 % [-6.8, -3.6] | **+5.4 %** [+1.8, +8.9] | **-3.6 %** [-5.9, -1.2] |
| first-budget-075 | -7.5 % [-9.6, -5.4] | **+8.4 %** [+4.1, +12.7] | -0.0 % [-2.7, +2.6] |
| ladder-sq | +1.3 % [+0.1, +2.4] | +4.7 % [+0.8, +8.6] | +2.4 % [+0.3, +4.5] |

Full pool, by snapshot count:
- guard-r13: 0-3 snapshots -0.1 %, 4-5 snapshots +6.3 %, 6+ snapshots +9.6 %;
- first-budget-075: 0-3 snapshots +0.9 %, 4-5 snapshots +10.2 %, 6+ snapshots +13.7 %;
- ladder-sq: 0-3 snapshots +1.4 %, 4-5 snapshots +3.9 %, 6+ snapshots +8.5 %.

One-store endings us/base: 10/13 (guard-r13), 36/13 (first-budget-075), 20/13 (ladder-sq). DNQ 0 everywhere.
