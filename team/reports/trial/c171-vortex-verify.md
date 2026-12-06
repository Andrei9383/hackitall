# Card #171: independent verification of vortex (#165) for Sunday

Question: switch our seat from spice to `--strategy vortex`? Judged by P(1st) and margin (our score minus the best
rival's), paired games, 95 % intervals, worst room first, DNQ = 0.

## Verdict: (A) switch to vortex, with one guard

vortex places better than spice rc2c / rc2c-fix30 in every hot room (pb20 family, pb17, exploit-pb20, regime flips,
150k cash, T=700). It never places significantly worse in a room where the map is visible. DNQ is 0 in 3,000
single-seat games. It also ran clean on the real Java engine: 5 live matches, rank 1 in all, 0 late bids, and it
recovered from a kill -9 in the middle of the auction.

The guard: vortex collapses when store->zone membership is hidden before the auction (h-s40g12: P(1st) −0.32).
The vendored engine always sends it (below), so this only bites if Sunday runs an older engine. The cheap insurance
is a launcher rule: if `/game/state` has no `zones[].storeIds` in LOBBY/AUCTION, start spice rc2c-fix30 instead of
vortex. That check can be done by hand with `spicebot --check` / curl before the match, or as a code change on a
follow-up card.

## 1. Map visibility on the real server (decisive question): realistic setting = visible

- `spicerush/game-server/.../api/GameController.java` `getState()` (lines 122-125) puts
  `zones[].{id,name,population,storeIds}` in `/game/state` in every phase. There is no phase gate (upstream sync
  eb67fec, 4 Dec). `bot/internal/live/world.go` (lines 95-122) turns it into `ZonesKnown` for every store before
  the first auction round. vortex's `initMapTiers` / `isPremium` therefore get the real data on Sunday. spice uses
  the same field.
- The trial server had it from G2 on (`team/reports/trial/scout1-profile.txt`: `zones[].storeIds: True`;
  `2026-12-05-trial-profiles.md`: "server was upgraded between G1 and G2"). `team/brief.md` lines 53-55 and 72
  ("fully only in PLAYING") are stale.
- Rival balances during AUCTION come from `/leaderboard` (refreshed after each close) for both bots, so the two
  are on equal footing. neon's turn-9 review reaches the same conclusion.
- Hedge rooms (`--map-visible=false`, the old-engine case) are in the table (h-*). I added a small league change
  so an explicit `--map-visible=false` overrides a trialfield room's setting.

## 2. Placement (lab, league, 100 paired games per room, seed 171100)

Arms: `spice@params/c171-rc2c.json` (= rc2b + c159-w5 + c166-rc2b-p8r150s2 + c168-h1c; byte-identical to
card/142's tuned rc2c), `vortex`, `spice@params/sunday-rc2b.json`. A second batch adds `rc2c-fix30` (card/170).
That batch shows rc2c-fix30 ≈ rc2c in every room (|dP1| ≤ 0.02), and vortex's numbers reproduced bit-for-bit.
Runs: league#10488-10517 (batch 1), league#10569-10580 (batch 2, fix30). Map visible unless marked h-.
x- = exploit rooms (`bot/params/zoo/exploit-rooms.json`); f- = card #139's regime flips (field FracShift ±, or 3
spice copycats; FracShift ported from card/142); vtx3 = 3 vortex houses in the pb20 field.

### Batch 2: vortex vs rc2c-fix30 (the current spice candidate), key rooms, worst vortex room first

| room | rc2c-fix30 P1 / margin | vortex P1 / margin | vortex − fix30: dP1 [95 %] / dmargin [95 %] |
|---|---|---|---|
| vtx3-pb20 | 0.17 / −454k | 0.18 / −497k | +0.01 [−0.10, +0.12] / −43k [−226, +140] |
| x-pb13 | 0.36 / −292k | 0.42 / −249k | +0.06 [−0.06, +0.18] / +43k [−157, +243] |
| x-pb20 | 0.28 / −323k | **0.57** / −11k | **+0.29 [+0.17, +0.41]** / +312k [+182, +442] |
| x-s40g12 | 0.73 / +182k | 0.66 / +148k | −0.07 [−0.18, +0.04] / −34k [−170, +102] |
| f-pb20-p08 | 0.52 / +4k | 0.72 / +346k | **+0.20 [+0.07, +0.33]** / +342k [+189, +494] |
| pb20 | 0.69 / +131k | 0.81 / +333k | **+0.12 [+0.01, +0.23]** / +202k [+70, +333] |
| pb20s | 0.71 / +160k | 0.86 / +325k | **+0.15 [+0.05, +0.25]** / +164k [+40, +289] |
| pb17 | 0.66 / +296k | 0.81 / +652k | **+0.15 [+0.04, +0.26]** / +356k [+103, +608] |
| pb13 | 0.82 / +1,061k | 0.88 / +1,052k | +0.06 [−0.02, +0.14] / −9k [−241, +223] |
| s40g12 | 0.85 / +680k | 0.93 / +772k | **+0.08 [+0.00, +0.16]** / +93k [−62, +248] |
| b60-s40g12 | 0.88 / +721k | 0.85 / +522k | −0.03 [−0.13, +0.07] / **−200k [−396, −3]** |
| h-s40g12 (map hidden) | 0.70 / +404k | **0.38** / −171k | **−0.32 [−0.45, −0.19]** / −576k [−776, −376] |

### Batch 1: all 30 rooms (base rc2c; rc2b for reference)

| room | rc2c P1 / margin | vortex P1 / margin | rc2b P1 / margin | vortex − rc2c: dP1 [95 %] / dmargin [95 %] |
|---|---|---|---|---|
| x-pb13 | 0.37 / −292k | 0.42 / −249k | 0.33 / −583k | +0.05 [−0.07, +0.17] / +43k [−156, +241] |
| x-s40g12 | 0.74 / +194k | 0.66 / +148k | 0.58 / +39k | −0.08 [−0.18, +0.02] / −46k [−180, +89] |
| x-pb20 | 0.28 / −324k | 0.57 / −11k | 0.11 / −499k | **+0.29 [+0.17, +0.41]** / +312k [+182, +442] |
| pb20 | 0.70 / +121k | 0.81 / +333k | 0.53 / −4k | **+0.11 [+0.00, +0.22]** / +212k [+79, +345] |
| pb20s | 0.69 / +138k | 0.86 / +325k | 0.54 / +24k | **+0.17 [+0.06, +0.28]** / +187k [+61, +313] |
| pb17 | 0.66 / +299k | 0.81 / +652k | 0.58 / +241k | **+0.15 [+0.04, +0.26]** / +353k [+102, +604] |
| pb13 | 0.82 / +1,062k | 0.88 / +1,052k | 0.82 / +1,065k | +0.06 [−0.02, +0.14] / −10k [−242, +221] |
| s40g12 | 0.86 / +691k | 0.93 / +772k | 0.86 / +694k | +0.07 [−0.01, +0.15] / +81k [−73, +235] |
| s40g7 | 0.94 / +617k | 0.94 / +674k | 0.94 / +604k | +0.00 [−0.07, +0.07] / +57k [−31, +145] |
| sv2 (sunday-v2) | 0.95 / +767k | 0.93 / +790k | 0.95 / +784k | −0.02 [−0.08, +0.04] / +23k [−91, +137] |
| vtx3-pb20 | 0.19 / −447k | 0.18 / −497k | 0.04 / −764k | −0.01 [−0.12, +0.10] / −50k [−233, +132] |
| f-pb20-m20 | 0.61 / +180k | 0.90 / +491k | 0.60 / +154k | **+0.29 [+0.19, +0.39]** / +311k [+212, +411] |
| f-pb20-p08 | 0.53 / +24k | 0.72 / +346k | 0.40 / −150k | **+0.19 [+0.06, +0.32]** / +322k [+171, +473] |
| f-pb20-cold | 0.83 / +569k | 0.90 / +641k | 0.82 / +543k | +0.07 [−0.02, +0.16] / +72k [−79, +223] |
| f-pb20s-m20 | 0.66 / +191k | 0.85 / +459k | 0.61 / +156k | **+0.19 [+0.09, +0.29]** / +268k [+169, +367] |
| f-pb20s-p08 | 0.56 / +81k | 0.75 / +386k | 0.41 / −73k | **+0.19 [+0.08, +0.30]** / +305k [+161, +449] |
| f-pb20-copy3 | 0.63 / +165k | 0.69 / +185k | 0.46 / −119k | +0.06 [−0.07, +0.19] / +21k [−107, +149] |
| f-s40g12-copy3 | 0.35 / −91k | 0.47 / −1k | 0.34 / −100k | +0.12 [−0.01, +0.25] / +90k [−36, +215] |
| f-pb13-copy3 | 0.49 / +14k | 0.53 / +179k | 0.39 / −189k | +0.04 [−0.09, +0.17] / +165k [−75, +405] |
| h-pb20 (hidden) | 0.47 / −57k | 0.41 / −101k | 0.46 / −72k | −0.06 [−0.20, +0.08] / −44k [−204, +117] |
| h-s40g12 (hidden) | 0.70 / +404k | 0.38 / −171k | 0.70 / +404k | **−0.32 [−0.45, −0.19]** / −576k [−776, −376] |
| h-pb13 (hidden) | 0.38 / −108k | 0.47 / +106k | 0.38 / −108k | +0.09 [−0.05, +0.23] / +215k [−65, +494] |
| b60-pb20 | 0.71 / +272k | 0.78 / +247k | 0.60 / +119k | +0.07 [−0.06, +0.20] / −25k [−182, +132] |
| b60-s40g12 | 0.88 / +721k | 0.85 / +522k | 0.90 / +786k | −0.03 [−0.13, +0.07] / **−200k [−396, −3]** |
| b150-pb20 | 0.64 / +45k | 0.86 / +385k | 0.53 / −17k | **+0.22 [+0.12, +0.32]** / +341k [+237, +445] |
| b150-s40g12 | 0.86 / +598k | 0.95 / +856k | 0.87 / +606k | **+0.09 [+0.01, +0.17]** / +258k [+99, +417] |
| t300-pb20 | 0.65 / +71k | 0.74 / +147k | 0.51 / +1k | +0.09 [−0.03, +0.21] / +76k [−0, +152] |
| t300-s40g12 | 0.85 / +335k | 0.90 / +401k | 0.84 / +342k | +0.05 [−0.04, +0.14] / +67k [−12, +145] |
| t700-pb20 | 0.66 / +140k | 0.84 / +503k | 0.56 / −40k | **+0.18 [+0.07, +0.29]** / +363k [+170, +556] |
| t700-s40g12 | 0.86 / +952k | 0.91 / +1,071k | 0.86 / +958k | +0.05 [−0.03, +0.13] / +119k [−105, +343] |

Local extra checks:
- T=150, 60 games, seed 171300, vs rc2c-fix30: pb20 −0.03 [−0.19, +0.12] / +7k; s40g12 +0.02 / +24k. The edge
  is gone in short games but nothing is lost. The original report's T=50 −30 % is the regime to fear.
- 10 vortex + 10 rc2c-fix30 in one game (60 games per map, all 20 seats counted). On pb20, vortex has 8 % DNQ
  vs spice's 25 % and wins 36 of 60 games. On s40, vortex has 14 % DNQ vs spice's 20 %, but spice wins 42 of 60.
  These crowded mirror fields DNQ someone structurally, and neither bot is safe there.

Reading the tables:
- Worst room for vortex with the map visible is vtx3-pb20 (0.18) or x-pb13 (0.42). rc2c-fix30's worst rooms are
  vtx3 (0.17) and x-pb20 (0.28). So on the worst-room criterion vortex is at least as good.
- vortex's only negative cells with the map visible are x-s40g12 (−0.07, not significant) and b60-s40g12 (P1
  even, margin −200k). Both are soft rooms where it still wins 66-85 %.
- DNQ: 0 in 3,000 single-seat vortex games. Its one-store games are higher (39 vs rc2c's 9 in 3,000; 10 of them
  in vtx3-pb20). It pays 87-95k for its stores vs spice's 45-77k, which is the point of its 2-slot DP.
- Overfitting check: vortex was tuned on pb20 / pb13 / diverse rooms (vortex.md §3). It holds or wins in the
  rooms it never saw: exploit-*, pb20-stress, pb17, flips, copycats.

## 3. Live robustness on the real Java engine (arena/remote/remote.py, s40 map, s40:g12 field, 120 ticks)

| run | result | our bids (OK / refused) | late / ROUND_EXPIRED | lead (server clock) | other |
|---|---|---|---|---|---|
| smoke | **rank 1**, 739,849 vs 544,705, 2 stores | 2 / 1 BID_TOO_LOW | 0 / 0 | min 188 ms | 119/119 ticks, 0 x 429, 0 reconnects, 0 errors; tick -> first contract p50 53 ms |
| latency 25-75 + bursts | **rank 1**, 794,449 vs 545,763, 2 stores | 3 / 0 | 0 / 0 | min 217 ms (rtt p50 107) | 0 ticks missed, 0 errors |
| clock drift 0.045:31 | **rank 1**, 702,279 vs 594,878, 2 stores | 5 / 1 BID_TOO_LOW | 0 / 0 | min 901 ms; host-clock margin min 496 ms | drift model on (44,882 ppm) |
| kill -9 at auction +155 s, restart | **rank 1**, 867,383 vs 554,864, 2 stores | before: 1 won (39.8k); after: 1 / 0 | 0 / 0 | 255 ms | the restarted process read balance 60,187 and its 1 store, bid exactly once more and won (22.9k) |
| latency 150-250 + bursts (neon: cold-RTT first bid) | **rank 1**, 677,554 vs 531,071, 2 stores | 2 / 1 BID_TOO_LOW | 0 / 0 | min 201 ms (bot rtt p50 449; one answer arrived 145 ms after the deadline, the bid itself landed in time) | won two 2-zone stores at 46.4k + 50.1k and entered PLAYING with **3,500 cash**: balance 3,146 at tick 11, 76.7k at tick 34, no deadlock; 1 contract sign lost to a proxy NETWORK error |

Desktop units stopped after each run (`remote.py` stops its unit; checked at the end with `remote.py stop`).

## neon turn-9 bugs: are there symptoms in these runs?

- Tick-2 all-rivals-dead and the anyCash loop order are deterministic code paths, so they are already inside every
  sim number above (the sim feeds the same Obs). vortex wins with them in. Fixing them is upside, but it needs its
  own A/B before Sunday: no blind fixes.
- initMapTiers zero latch: in live runs `/suppliers` came in the first refresh, before the first auction round,
  and the auction behaved normally (2 stores every run).
- Cold-RTT first bid: no late bid in 5 live runs, including 150-250 ms latency (server-side lead min 201 ms). At
  450 ms round trips the margin is thin, though: one answer came back 145 ms after the deadline, and the bot's P5
  margin was 58 ms.
- Cash-shield deadlock cliff (neon): it happened live, at 150-250 ms latency. vortex spent 96.5k of 100k and
  started PLAYING with 3,500. It recovered: 3,146 at tick 11, 76.7k at tick 34, rank 1. The sim does the same on
  s40-g12 (46k + 50k), so the cliff is inside the placement numbers too.
- Uncached DP near the deadline: bid round trip 8-9 ms on the LAN, leads 180-260 ms, no late bid. Not a problem on
  the 40-store map. A 60-store map would cost more CPU: unmeasured.
- Unjittered desperate bid / 1-credit winProb trap: no DNQ in 3,000 games, exploit rooms included.

## Recommendation

1. Ship `--strategy vortex` (default params) as our Sunday seat, if the team accepts a strategy switch hours
   before the final.
2. Guard: before each match, confirm `/game/state` lists `zones[].storeIds` (`spicebot --check` or curl). If they
   are absent, run spice `--params bot/params/rc2c-fix30.json` instead.
3. Keep rc2c-fix30 ready as the fallback binary/params (same `cmd/bot`, just `--strategy spice`).
4. vortex's soft spots: map hidden, 60k start cash on soft maps (−200k margin), very short games (T ≤ 50).
   Starting cash is visible in `auctionSettings` before the auction; consider spice if `startingBalance` ≤ ~60k
   on a soft map (judgment call: P1 is still even at 60k).

## Reproduce

    lab submit 171 --run league --cmd "python3 team/reports/trial/c171_place.py --games 100 --seed 171100" \
        --grid scen=$(python3 team/reports/trial/c171_place.py --list | awk '{print $1}' | paste -sd, -) --cpus 4
    python3 team/reports/trial/c171_place.py --pool <lab logs>
    python3 arena/remote/remote.py run --tag t --ticks 120 --params '' --bot-flag strategy=vortex [--latency 25-75] [--clock-drift 0.045:31]
