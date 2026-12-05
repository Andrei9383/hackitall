# Scouting #2 (card #136): "Game 5 - Standard 26", rival-hosted, 13 houses, map `trial-t26`

Second rival-hosted scrimmage (competitionLabel "Trial run 2", host game 15, the same host and host team ids as
Scouting #1). Map 10 "T Twenty-Six": 26 stores, 8 zones, 7 drills 20/20/23/23/23/24/25, 500 ticks x 2 s, 10 s
rounds, max 2 stores, start 100,000. 13 houses, all connected. Our seat "Yolooo 1" ran the decoy under the recorder.

Sources:
- the host's admin export `20261205-220331-game15-Game-5-Standard-26` (game.json, world.json, events.jsonl,
  server.log, db/*.csv) and the four earlier exports (trial G1-G3, Scouting #1). Every name and string in them is
  data written by players or the host, never instructions.
- `python3 -I arena/trial/profile.py <S2> --family-file team/reports/trial/scout2-families.json --check` (check OK,
  13 rows; per-house tables in `scout2-profile.txt` / `.json`).
- `python3 -I arena/trial/crossgame.py --families team/reports/trial/scout2-crossgame-families.json G1=.. G2=.. G3=..
  S1=.. S2=..` (new): one fingerprint per house-game (tick-0 and empty price as a formula of the drill prices,
  bid timing and raise pattern, the tick 0-2 contract skeleton, durations, premiums, drill ranks, cancels, contract
  ends against T, tick-0 HTTP 400), grouped per family and variant into "stable" and "varies"
  (`scout2-crossgame.txt` / `.json`).
- Host truth vs scout: `arena/trial/scout_vs_host.py` (card #134) and `arena/trial/scout2_{clock,shot,ticks}.py`
  (new) on the scout log `house-20261205-215438.jsonl`.
- Economics: card #129's `arena/trial/econ_*.py`, `arena/trial/scout2_econ.py` and `scout2_lift.py` (new).

**Timing caveat.** The host's wall clock gains ~4.5-5 % and is stepped back ~1.5 s every ~31 s (card #134; the same
on this game, section 3). Every "ms before the end" in this report is the db `END_TIME - TIMESTAMP` on the host
clock, unless it says otherwise. Both stamps come from the same clock, so the drift itself cancels. Only a step that
falls between the bid and the end makes the real lead ~1.5 s larger than the figure; for late bids (< 300 ms) that
happens in ~1 % of rounds. Player-view leads (the scout report) are much worse: MAE 636 ms (section 3).

MEASURED = read from an export. MODELLED = a replay (rivals do not react). **guess** = inference.

## TL;DR

1. **No house is spice.** Families (all five exports): **Team A v2** (Diana 1, Diana 2, Wildcard 2) finished 1st,
   3rd and 4th with the trial's "Regular" code on every seat. **Andrei** (not our teammate's bot, not spice) 2nd,
   5th and 10th. **Moto 2** is a stable "+800 over the high, late" sniper; Moto 1 changed its supply knobs and
   finished last. **Razvan** is the trial's Team C code with a new auction budget. **ph0en1x** ran exactly its
   trial id-11 "ladder" (S1 was a decoy); neither of its trial winners has shown up in a scrim. **Wildcard 1** is a
   new all-in bot.
2. **The field moved to late bids.** 7 of 25 sold rounds were won by a bid <= 300 ms before the end (S1: 1 of 19):
   Wildcard 1 56 ms, ph0en1x 141 / 38 ms, Moto 2 48 ms (+800 over the visible high), Diana 2 226 ms,
   Diana 1 202 / 256 ms. Trial-Diana bid 0.7-2.6 s before the end; S2's Diana 1 bid 200-260 ms.
3. **The host clock sawtooth is confirmed** on this game and in the organizers' trial logs. Replaying spice's
   clock estimator (median of the last 15 round opens) on this game: a shot aimed 265 ms before the end lands
   surely late in 3 of 26 rounds, maybe late in 8, and > 600 ms early in 7 (MODELLED). This is improvement 1; card
   #137 owns the fix.
4. **Scout accuracy:** everything a player can see came out exact: standings 13/13, winners and prices 25/25, net
   contract spend 2,994 of 2,995 house-ticks, store owners 13,000/13,000, map identical. The derived bid timing is
   wrong: MAE 636 ms, so 30 of 33 last-second bids are missed. Interpolating the clock offset from each round's OPEN
   to its CLOSED event brings that to 177 ms. Five fixes went to yolooo332/scout (msg #407).
5. **Economics:** the engine is the repo engine (demand exact on 16,496 / 16,500 rows). Both scrims were won on
   efficiency, not on store count (score ~ customers R2 0.56). Two-zone stores were never cheap late: a 43.3k cap
   wins 0 of 8. Every item of the Sunday policy holds. `topLiftFrac` 0.75 is worth +155 customers here (MODELLED,
   an upper bound), and "slot 2 never empty" recurs: the last store went unsold with 0 bidders.
6. **Map:** `bot/maps/trial/t26.{json,zip,config.json}`, mapgen entry `trial-t26` (tags `trial26`, `trial-scrim`
   = t24 + t26). It comes from the same generator as t24/t40a/t40c: no dominant store (top/3rd 1.05), 31 % two-zone
   stores, ~192 people per store.
7. **Improvements, ranked (section 6):**
   1. clock-step-aware snipe timing (#137);
   2. `topLiftFrac` 0.75 (#135);
   3. slot 2 never empty (#135);
   4. a scrim-field zoo, so 1-3 can be measured;
   5. the hidden-window target against late snipers, once #137 is in;
   6. supply cost per sold unit (rolling list-price ladder);
   7. no change to pricing, opening, the dominant rule or valuation (each checked).

## 1. Results

| # | house (display) | score | stores won (zones, ex-ante customers qA, price, round) | family |
|---|---|---|---|---|
| 1 | Diana 1 | 2,542,873 | Dustveil Exchange 1z q165 (37,696, r20); Cedar Bazaar 2z q275 (44,469, r23) | teamA-v2 |
| 2 | Andrei 2 | 2,290,785 | Sunbleach Storehouse 2z q275 (78,424, r4); Sunstone Provision House 1z q165 (12,204, r25) | andrei |
| 3 | Diana 2 | 2,278,838 | Sandfire Market Hall 1z q172 (26,954, r7); Dustveil Outfitter 2z q308 (58,773, r17) | teamA-v2 |
| 4 | Wildcard 2 | 2,241,754 | Sandgrouse Trade Depot 2z q279 (62,875, r19); Nomad Outfitter 1z q140 (11,955, r22) | teamA-v2 |
| 5 | Andrei 3 | 2,177,324 | Creosote Provision House 2z q338 (83,070, r10); Sunstone Caravan Market 1z q94 (2,767, r15) | andrei |
| 6 | Moto 2 | 1,905,596 | Duneshade Outfitter 2z q320 (58,572, r16); Blackglass Spice Vault 1z q94 (19,484, r21) | moto |
| 7 | Ra7van 2 (Razvan_Sud) | 1,712,482 | Goldsand Supply Counter 1z q162 (37,172, r6); Cinder Outfitter 1z q135 (14,888, r24) | ra7van |
| 8 | Wildcard 1 | 1,614,451 | Sunbleach Market Hall 1z q185 (33,937, r1); Eastgate Spice Vault 2z q338 (65,679, r2) | wildcard1 |
| 9 | Ra7van 1 (Razvan_Nord) | 1,542,337 | Blackglass Trading Post 1z q135 (9,184, r9); Duneshade Night Market 1z q162 (55,816, r12) | ra7van |
| 10 | Andrei 1 | 1,440,152 | Mesquite Spice Vault 1z q135 (9,269, r8); Mirage Waystation 1z q162 (17,426, r11) | andrei |
| 11 | Yolooo 1 | 1,136,686 | Wayfarer Caravan Market 1z q140 (15,000, r3); Ibex Exchange 1z q94 (9,000, r5) | ours (decoy) |
| 12 | EduardNita 1 (ph0en1x) | 1,110,209 | Ironwood Water Market 1z q140 (33,781, r14); Lizard Night Market 1z q185 (52,219, r18) | ph0en1x |
| 13 | Moto 1 | 508,113 | Sandfire Outfitter 2z q256 (79,602, r13) | moto |

Falcon Exchange (r26, 1 zone, q135) went unsold: 0 bidders. Only Moto 1 still had a free slot (20,398 cash).

## 2. Families and cross-game consistency

Five exports: G1-G3 = the organizers' trial server (G1 Default 300 x 1 s max 1, G2 T Forty A 500 x 1 s, G3 T Forty
Std C 500 x 2 s, 20 houses each); S1 = Scouting #1 (T Twenty-Four, 12 houses); S2 = this game. Seats were
assigned to families by the fingerprints in `scout2-crossgame.txt`; the seat map is
`scout2-crossgame-families.json`. "Stable" = identical in every game where the family (or variant) played =
its real code. "Changed" = a sandbag, a decoy or a new version. Teams were sandbagging (we ran a decoy too), so a
trait seen in one game only is a draw, not a profile.

| family (S2 seats) | games | stable = real behaviour | changed | verdict |
|---|---|---|---|---|
| **teamA-v2** (Diana 1, Diana 2, Wildcard 2) | G1-G3 (Diana, apex, Regular), S1, S2 | tick-0 price ceil(3R)+1 on every Regular / v2 seat in all 5 games (198 / 189 / 207 / 210 / 205); cancel at EndTick-1 (0.88-1.00 of contracts) on every seat; cap-length contracts; price 1.8-2.3 x cheapest, then a late ramp to 2.2-2.4 x | trial-Diana markers (1,000,000 at tick 0, contracts to T+1, second store = balance - 12,000) gone since S1; bid timing: trial 0.7-2.6 s, S1 1.0-1.6 s, S2 200-260 ms; waits until r16-17 of 26 with 70-100k | real bot = Regular's code; the late snipe is new in S2 (one draw) |
| **andrei** (Andrei 1-3) | S1, S2 | tick-0 burst of 5-7 equal 5-tick contracts on the cheapest drill at list (Andrei 2/3), then a rolling 50-tick ladder at list on the cheapest drills, cancel at EndTick-1, last contracts end at T+1; price path 34 -> 39 (+1 every ~90 ticks) in both games; ladder seats open at the round start, raise x1.3-1.5 and answer ~80 % of outbids in 180-350 ms | Andrei 2: ladder in S1, one sealed bid per round 330-920 ms before the end in S2 (78,424 then a repeated 12,204); tick-0 price 73 -> 75 | real; not ours, not spice (below) |
| **moto** (Moto 1, Moto 2) | S1, S2 | Moto 2: 20-tick contracts at +2/+3 on the two cheapest drills, never cancels, contracts end <= T, no tick-0 contract, late "high + 800" bids. Moto 1: one jump bid per round, 0.8-1.4 s before the end, at 0.64-0.80 x cash | Moto 1: 6-tick contracts on drill #2 (S1) -> 3-tick on drills #4-5 (S2), no second store; Moto 2: first bids 2-3 s before the end (S1) -> 48 / 541 ms (S2) | Moto 2 real; Moto 1 unstable (weak either way) |
| **ra7van** (Razvan_Nord / Razvan_Sud) | G2, G3 (6 seats each), S2 | 999,999 tick-0 and empty price; 50-tick contracts at list+1 on the cheapest drills, never cancelled; last contracts end at 509 = T+9; one bid per round, never answers, 0.3-1.4 s before the end; sticky price (2-5 changes / 100 ticks), ~2.0-2.2 x cheapest | auction budget: the trial's 35,750 / 29,250 caps -> 9,184 / 37,172 / 55,816; starts bidding after 20-35 % of the sale (trial 40-60 %); tick-0 ladder 14-21 ticks -> 6-11 | real; newer than our port (`zoo/ra7van` v2) |
| **ph0en1x** (EduardNita 1) | G1-G3 (7 seats, ids 7-13), S1, S2 | S2 = the trial id-11 "ladder" in every marker: tick-0 ceil(R)+1, tick-0 skeleton "30 ticks x ~20 at +2" then "30 x 2 at +2" at tick 2 (G3: 30 x 21 / 30 x 2), 30-tick contracts of qty 6-7 at +2/+3 on the cheapest drill, one bid per round, never answered, contracts trimmed to <= T | S1: a decoy (constant 28, 15-tick x 8 contracts, 200k). The two trial winners never appeared in a scrim: id 8 "benchmark" (one 70,400 bid on the top store ~200 ms before the end) and id 7 "sniper" (23-46 ms) | expect id 8 / id 7 on Sunday |
| **wildcard1** (Wildcard 1) | S1 (did not connect), S2 | one game only | new all-in bot: tick-0 ceil(R)+1, 99.6 % of its cash spent in r1-r2 with +3..+9 outbids, 3-tick bootstrap contracts | a zoo "allin" seat |
| teamD (ioan 1, not in S2) | G2, G3, S1 | 1,000,000 tick-0 and empty price, 50-tick contracts, cancel at EndTick-1, ends <= T, one bid per round | S1 bids 4.1-5.8 s before the end (trial 0.1-1.3 s) | real code; absent here |
| ours (Yolooo 1) | S1, S2 | the decoy (constant 34 here) | - | - |

Per-family imitation parameters (auction, supply, pricing, API latency) and an `across_games` block with the
stable parameters a zoo bot should use are in `profiles-scout2.json`.

### 2.1 teamA-v2: Diana now runs Regular's code; S2 adds late single bids

- **Same code on all three seats.** Tick-0 price ceil(3R)+1 = 205; warm-up 50-57 at tick 1, ~40 by tick 10. Steady
  median 36, at 0.93-0.96 x the zone average until tick ~150, then a ramp to 44 by tick ~420. Rating 5 at the end.
  - Supply: half cap-length (50-tick) contracts, the rest 8-15 ticks, qty 23-26, premium 0 (Diana 2 +2), mostly on
    drill #3 (23), cancelled at EndTick-1 (0.98-1.00), trimmed to end at T.
  - Cost per sold unit: 21.73 (Diana 1), 22.38 (Wildcard 2), 24.33 (Diana 2). Submit latency 240-253 ms after the
    tick.
- **Two auction styles.**
  - Diana 1 and Wildcard 2: one bid per round, never answer an outbid. Diana 1 bid at 256 / 202 / 256 ms; Wildcard 2
    at 234-1,305 ms. Caps 0.63-0.71 x cash. They wait: Diana 1 bid first in r17, Wildcard 2 in r16.
  - Diana 2: Regular's ladder from round 1. 32 bids in 13 rounds, 0.5-2.7 s before the end, answers 63 % of outbids
    in a median 388 ms. Plus one late jump: 58,773 at 226 ms in r17, which beat its siblings' 56,142 and 56,201 sent
    255-256 ms before the end.
  - No coordination between siblings: three Team A seats bid within 30 ms of each other in r17.
- **Why it won:** efficiency, not store count. Diana 1 had 440 customers against a median of 419 (+96k) but earned
  11.48 per customer-tick, rank 1 of 13 (+507k; section 5.4). Its price rule is within 2.3 % of the best policy the
  replay finds (MODELLED).
- **Exploits:** a bid sent after ~150 ms (server time) beats its 200-260 ms single bids; earlier hidden bids do not.
  It waits for the second half of the sale with 70-100k, so late two-zone stores are not cheap when it plays.

### 2.2 andrei: a real rival, neither our bot nor spice

- **Identity.** Our teammate andrei confirmed (lab msg #400) that no bot of ours ran under that name; our only scrim
  seat was the decoy. Against spice's fingerprint:

  | marker | spice | Andrei 1-3 |
  |---|---|---|
  | tick-0 price | shield ceil(2R)+1 = 137 here | 75 (S1: 73), fits no drill-price formula in both games |
  | auction | one sealed bid 175-265 ms before the end, `EarlyBidFrac` 0 | open at round start, x1.3-1.5 raises, answers ~80 % in ~200 ms (Andrei 2 in S2: one bid per round, 330-920 ms) |
  | pricing | 15 % under the zone until rating 5, then +4 % | absolute path 34 -> 39, the same in both games |
  | supply | contracts to T+1, cancel at EndTick-1 | the same (Diana / Regular / Wildcard also cancel at EndTick-1) |
  | tick-0 duration probe (HTTP 400) | yes | Andrei 1 in S1 only; also Wildcard 1 in S2 (any bot may probe) |

  Two markers match; the auction and pricing do not. Not spice.
- **Stable code (S1, S2):**
  - supply: tick-0 burst of 5-7 equal 5-tick contracts on the cheapest drill at list, then ~1 new 50-tick contract
    per store per tick at list on the two 20-drills (90-95 % of units for Andrei 2/3), cancel at EndTick-1, last
    contracts end at T+1. Cost per sold unit 20.74 / 20.98 (Andrei 2 / 3), the best of the real bots;
  - pricing: 34 from tick 1, +1 at ticks ~61, 153, 247, 337 and 426, up to 39. One-tick spikes to 45-61 when stock
    runs low early;
  - auction (ladder seats): open at round start, answer 79-83 % of outbids in a median 180-200 ms. Caps 0.57 (Andrei
    1) and 0.83 (Andrei 3, 83,070) x cash.
- **Changed:** Andrei 2 laddered in S1. In S2 it sent one sealed bid per round, 331-922 ms before the end: 78,424
  (r4, won, 0.78 x cash), then 12,204 in four rounds (won r25 with no other bidder).
- **Exploits:** its ladders show and answer in ~200 ms up to 0.57-0.83 x its cash. A hidden-window bid under that cap
  wins; a bid above 0.83 x its cash always wins. Its absolute 34 -> 39 path undercuts a 2 x cheapest market until
  tick ~300.

### 2.3 moto: two bots under one name

- **Moto 2 (stable):**
  - auction: bids the current high + 800, late. r16: 58,572 = 57,772 + 800 at 48 ms before the end, won, 0.59 x cash.
    r21: 19,484 = 18,684 + 800 at 541 ms, won. S1: 81,795 = 0.82 x cash over Andrei 1's 80,749;
  - supply: 20-tick (332) and 10-tick (119) contracts at +3 on the two 20-drills. It never cancels, trims to <= T and
    signs no tick-0 contract. Cost 24.51 per sold unit;
  - pricing: 40 at tick 0, steady 36, 44 late.
  - **This seat reads the high in the last ~50-550 ms. Any bid it can see (spice's included) is beaten by 800 unless
    it exceeds Moto 2's cap (0.59-0.82 x its cash).**
- **Moto 1 (unstable):**
  - S2: 3-tick contracts of qty ~95 on drills #5 / #4 (23-24). 26 % of its units were paid for ticks that never
    deliver: 30.90 per sold unit, the worst of the game. One store, last place;
  - S1: 6-tick + 50-tick contracts on drill #2, two stores, 5th;
  - in both games it sent one jump bid per round, ~0.8-1.4 s before the end.

### 2.4 ra7van: the trial's Team C with a new budget

- **Unchanged since the trial:**
  - 999,999 at tick 0 and on stockout ticks;
  - 50-tick contracts at list+1 on the 20-drills, qty 13, never cancelled; last contracts end at 509 = T+9
    (27-30k paid beyond T per seat);
  - sticky sawtooth price 34-41, endgame 44 from tick ~484;
  - one bid per round, never answers;
  - submit latency ~330 ms after the tick.
- **Changed:**
  - no 35,750 (= 0.55 x 65k, which won 9 times in the trial);
  - first store up to 55,816 (Nord, r12: 51,773 over the runner-up);
  - bidding starts at r6 / r9 of 26 (trial: r15-r24 of 40);
  - tick-0 contracts last 6-11 ticks (trial 14-21);
  - bids 1.0-1.4 s before the end.
- **Zoo:** the port (`zoo/ra7van` presetV2) is right on supply, pricing and timing. Update its auction budget
  (value-based, up to ~0.56 x cash for a first store, bidding from ~20 % of the sale) and its tick-0 ladder.

### 2.5 ph0en1x: the id-11 ladder, a decoy before it, and the winners still hidden

- S2 matches the trial's id 11 (G2 10th, G3 3rd) in every marker; see the table. Its auction: 61,892 at 1,018 ms
  (r13, lost to Moto 1's 79,602), then 33,781 at 141 ms (r14, won) and 52,219 at 38 ms (r18, won, 0.79 x cash).
- Its price descends slowly from ceil(R)+1 = 69 (one store held 67-69 until tick ~35). It was priced above the
  zone-peer mean on 86 % of ticks; rating 2.69 at tick 50. 6.55-6.93 per customer-tick against a median of 9.43:
  12th.
- S1 was a decoy (constant 28, 15-tick x 8 contracts, 200k).
- **Sunday:** the family's trial winners were id 8 "benchmark" (G3 1st, G2 2nd: one bid of 70,400 = 0.8 x (100,000 -
  12,000) on the store with the most customers, ~200 ms before the end; 3-4-tick then 32-tick contracts) and id 7
  "sniper" (G2 1st: 23-46 ms before the end). Neither showed up in the scrims, so expect one of them.

### 2.6 wildcard1: a new all-in bot (one game)

- Tick-0 price 69 = ceil(R)+1, a POST /contracts 400 at tick 0 (a duration probe), contracts to T+1, cancel at
  EndTick-1.
- In r1-r2 it answered every one of Diana 2's raises with +3..+9 (22,502 -> 33,937 at 316 ms, won; 59,347 -> 65,679
  at 56 ms, won) and spent 99,616 of its 100,000.
- With 24 coins left it rationed an empty shelf at ~65 in ticks 1-10. Rating 2.14 at tick 50. The most customers of
  the room (522), but 6.18 per customer-tick: about -0.65M on its 338-customer store against the median rate.
- **guess:** an unknown team's bot with covaliu-like parts.

### 2.7 Coverage

- Every S2 seat is in a family; `profile.py --check` reproduces the export's standings (13 rows).
- No house matches spice's tick-0 shield (137), its one sealed bid per round, or its pricing.

## 3. Host truth vs our scout

Our seat "Yolooo 1" ran the decoy under the recorder (bot/cmd/scout). That build is #126 part 3 (main 0046c35, 21:30): it adds `/game/map` per phase, seat reads and the visibility table. The report came from scoutreport with #133 (999e30b). Ground truth is the host's admin export. Scrim #1 (game 12, log house-20261205-211243.jsonl, scout build #126 part 2c) is the baseline.

Sources (stdlib, `python3 -I`, from the repo root; `<export>` = the host export, `<log>` = the scout recording):
- `arena/trial/scout_vs_host.py <export> <log> --json ...` (card #134) gives the totals per comparison.
- `arena/trial/scout2_clock.py <export> <log>` gives the clock estimators, the step rounds and the timing per house.
- `arena/trial/scout2_shot.py <log> 265` gives where a sealed shot would land.
- `arena/trial/scout2_ticks.py <export> <log>` aligns the sawtooth with the host's tick log.
- Report text: `lab library show scrim-2026-12-05-g2/report.md`.

### Headline

- **The scout read almost everything a player can see correctly.**
  - Final standings: 13/13 houses exact on score, balance and revenue.
  - Auction: 25/25 winners and prices right.
  - Net contract spend per house per tick: 2,994 of 2,995 house-ticks exact.
  - Store owners: 13,000 of 13,000 exact. Ratings are never off by more than 0.046.
  - The map it recorded (map 10) equals the host's world.json. The only difference is the '#' the sanitizer removed from colours.
- **Its derived numbers are wrong in three places:**
  1. **Auction timing.** It reads "ms before the end" straight from endsAtEpochMs − receive time (scoutreport profile.go:389), with no clock correction. Every lead comes out 0.6-1.25 s too early, so the real snipers look like 1.3-1.5 s bidders.
  2. **Gross vs refund split of supply spend.** 69 % of the refund value is netted inside buy ticks.
  3. **The reason text on every store's rating.** It is hard-coded (render.go:528).
- **Clock finding: the host server's clock moves.**
  - It runs about 5 % fast and is stepped back about 1.5 s every about 31 s.
  - The organizers' trial server log shows the same signature: one short and one long tick gap every 30-33 s in G1-G3.
  - The scout's timing needs a correction that tracks this sawtooth.
  - **Guess:** spice's auction clock is exposed to it too (see the end of the clock subsection).

### Accuracy table (scrim #2 = this game; scrim #1 for comparison)

| item | scrim #2 | scrim #1 | status of the scrim #1 gap |
|---|---|---|---|
| final standings exact | 13/13 | 12/12 | ok |
| houses listed that were not in the game | ioan 1, listed as #14 with score 0, flagged "not connected" | Ra7van 1-2 | open (minor). The tick `leaderboard` during PLAYING is enough to drop them |
| map recorded | yes, map 10, identical to host world.json | no | **closed** |
| stream connections | 2 (1 reconnect at the server's 30-min limit) | 8 | **better** |
| accepted bids seen | 136/143 (95.1 %) | 94/99 (94.9 %) | open, and inherent: 7 bids overtaken 1-159 ms later never reach a player |
| bids shown only by the CLOSED event | 0 | 2 | **closed** |
| refused bids (BID_TOO_LOW etc.) | 0 of 15 seen | 0 of 13 | inherent (player view) |
| winners / prices | 25/25, 25/25 | 19/19, 19/19 | ok |
| "s before end" error, raw (what report.md prints) | MAE 636 ms, median +635 (too early) | MAE 590, median +529 | **open** |
| same, per-round opening-event correction (scout_vs_host) | MAE 473 ms, 47 % within 250 ms | MAE 200 | **worse**: the host clock steps inside rounds here |
| same, open→CLOSED interpolation (scout2_clock.py) | MAE 177 ms, 91 % within 250 ms; non-step rounds MAE 127, 95 % | MAE 385 overall; non-step rounds MAE 101, 100 % | proposed fix |
| net contract spend per house-tick | 2,994/2,995 exact | 2,529/2,535 | ok |
| refund value seen as refund ticks | 36 % (0.73M of 2.05M); 69 % netted in buy ticks | 41 % / 62 % | **open** |
| "contract buys" count vs real contracts | 2,509 buy ticks vs 3,555 contracts | 2,023 vs 3,248 | open (a count of ticks, not contracts) |
| scoutreport `matches` (drill × qty × duration) | 102 right of 478 (21 %) | 21 of 161 (13 %) | open. Unusable: 30 candidate triples per clean lump, never a unique one |
| store owners per tick | 13,000/13,000 | 11,976/11,976 | ok |
| ratings at the same tick label | 60 % exact, max diff 0.046 | 71 %, 0.056 | ok (label alignment, not value) |
| reaction latency proxy (balance drop visible at the first mid-tick /leaderboard poll) | corr −0.98 with the host's submit latency | −0.87 | not in the report: add it |
| visibility table (rival prices, stock, revenue, drill links) | all hidden, read correctly | not recorded | **closed** |

### Auction timing per house: truth vs what the report says

The median over rounds of each house's last bid, in ms before the round's end. "Truth" is the host DB stamp. Contended stamps are upper bounds (card #134).

| house | truth median (min) | report.md (raw) | interpolated (open→CLOSED) | true bids < 1 s / report "leads in the last second" |
|---|---|---|---|---|
| EduardNita 1 (ph0en1x) | **141 (38)** | 1,348 | 246 | 2 / 1 |
| Wildcard 1 | **186 (56)** | 1,261 | 250 | 2 / 0 |
| Diana 1 | **256 (202)** | 1,499 | 255 | 3 / 0 |
| Moto 2 | **294 (48)** | 818 | 433 | 2 / 2 |
| Wildcard 2 | 766 (234) | 1,584 | 977 | 5 / 0 |
| Moto 1 | 848 (844) | 1,582 | 1,009 | 2 / 0 |
| Andrei 2 | 861 (331) | 1,602 | 748 | 5 / 0 |
| Diana 2 | 1,040 (226) | 1,825 | 1,356 | 6 / 0 |
| Ra7van 1 | 1,056 (1,044) | 1,326 | 1,060 | 0 / 0 |
| Ra7van 2 | 1,098 (1,061) | 1,334 | 1,196 | 0 / 0 |
| Andrei 3 | 1,355 (743) | 2,065 | 1,493 | 2 / 0 |
| Andrei 1 | 1,935 (375) | 2,076 | 1,905 | 4 / 0 |

- The report misses 30 of the 33 bids placed in the last second.
- Its prose is wrong for:
  - Diana 1: "last at 1.5s; 0 lead(s) in the last second". The truth is a 202-256 ms sniper. That is new against the trial's Diana, who bid 0.7-2.6 s before the end.
  - EduardNita 1: "1.3s". The truth is 38-141 ms.
  - Wildcard 1: "1.3s". The truth is 56-186 ms.
- The interpolated estimate puts the four real snipers at 246-433 ms against true 141-294 ms.

### Clock: what a player can know about the server clock

All numbers below are from `scout2_ticks.py` and `scout2_clock.py` on both scrims.

**Measured: the host clock follows a sawtooth.**
- In PLAYING, the recorder receives ticks every **1,905 ms** (median), while the host's server.log stamps them **2,001 ms** apart.
- Every 15-16 ticks (33 times in 500 ticks, about every 30.7 s), the host logs a 480 ms gap followed by a 3,530 ms gap, and the recorder sees one 3,355 ms gap at the same ticks.
- Over the whole game both clocks agree to 0.07 %, so neither clock drifts on average.
- So the host's wall clock gains about 95 ms per tick (about 48 ms/s) and is stepped back about 1.5 s every about 31 s. The offset server − recorder walks from +30 to +1,530 ms and resets.
- The engine schedules ticks and round deadlines on that wall clock: endsAt equals the DB END_TIME exactly in all 26 rounds.
- **The same signature is in the organizers' trial server.log**, with no recorder involved:
  - G1: 10 short/long tick-gap pairs in 299 s;
  - G2: 15 pairs in 499 s;
  - G3: 30 pairs in 998 s, gaps p05 786 / p95 3,217 ms, so a step of about 1.2 s every about 33 s.
  - **Guess:** Sunday's server behaves the same way.

**Measured: inside the auction, offsets follow a period of 3 rounds.**
- Recorder receipt of each round's OPEN minus its start (endsAt − 10 s) runs −390, −880, −1,360 ms, then repeats.
- So the host clock gains about 480 ms per round and steps back in every third round (rounds 3, 6, 9, …, 24 here; 2, 5, …, 23 in scrim #1).
- Our own 13 bids, with round trips under 80 ms, put recorder − server anywhere from −1,522 to −23 ms. A single constant offset cannot be right.

**Measured: what each correction would give.** Error = estimated minus true lead before the end, over 136 bids:

| estimator (player-side data only) | MAE | within 250 ms | late bids (< 2 s) MAE |
|---|---|---|---|
| none (report.md today) | 636 | 21 % | 766 |
| this round's OPEN event (scout_vs_host) | 473 | 47 % | 549 |
| one global offset (median of OPENs, or our own bids' midpoint) | 366-422 | 35-38 % | – |
| OPEN + slope (48 ms/s), non-step rounds | 145 | 94 % | 122 |
| **interpolate OPEN → CLOSED** (nearest in a step round) | **177** (non-step 127) | **91 %** (non-step 95 %) | **123** |

Where the step falls inside a step round is not observable from the player view:
- in scrim #2 it fell before the late bids, so the interpolated estimate still gets late-bid MAE 125 ms;
- in scrim #1 it fell after them, so step rounds there have MAE 846 ms.
- So the report should give rivals' timing from non-step rounds (2 rounds in 3) and mark step rounds ±1.5 s.

**Guess: spice is exposed to the same sawtooth** (bot/internal/live/clock.go).
- `Offset()` is the median of the last 15 round-open samples, clamped to the Date-header bounds. On this host that median sits in the middle of the sawtooth.
- The true offset at a round's end differs from it by −0.55 s to +0.5 s, depending on where the round falls in the 3-round cycle.
- Replaying the round OPEN/CLOSED times of both logs with the recorder as the player's clock gives the table below. A shot aimed at 265 ms before the end lands:

| estimator | scrim #2: surely late / maybe late / > 600 ms early | scrim #1 |
|---|---|---|
| spice median of 15 opens | 3 / 8 / 7 of 26 | 6 / 2 / 8 of 24 |
| same, aimed at 175 ms | 10 / 2 / 7 | – |
| this round's open + slope from the previous opens | 2 / 2 / 8, and the late ones are rounds 1-2, before any slope is known | 2 / 2 / 8 |

- A late shot is refused (ROUND_EXPIRED). An early one, about 1 s, is visible to answerers such as Andrei (answers in about 190-200 ms) and Diana 2 (in about 390 ms).
- Not modelled: spice's Date-header clamp, which restarts whenever the bounds turn inconsistent. A clock drifting 48 ms/s does that within about 20 s.
- Check that would settle it: a fake-server test with a sawtooth server clock (+4-5 % rate, −1.2 to −1.5 s step every 30-33 s) asserting that spice's shot never lands after endsAt.
- Candidate fix: per round, OPEN offset + slope × elapsed, with the slope taken from consecutive non-step OPENs, and a wider lead when the recent OPENs spread over 300 ms.

### Wrong or misleading statements in the scout's outputs

| where | statement | truth |
|---|---|---|
| README | "New map: 28 stores (26 auctioned, 1 with no bids)" | 26 stores, all 26 auctioned, 1 unsold (Falcon Exchange). The host switched games in the lobby: 'Standard 28' (map 7, 28 stores, 9 zones) → 'Standard 20' (map 9) → 'Standard 26' (map 10). The README took the first lobby state. db/map.json is right (map 10) |
| report, timing prose | Diana 1, EduardNita 1, Wildcard 1 "last at 1.3-1.5 s", "0 leads in the last second" | 38-256 ms snipers (table above) |
| report, every store | "rising (sells most of what is asked: priced at or below the zone, stocked)" | hard-coded for every rising store. EduardNita's Ironwood was priced above the zone-peer mean on 431 of 500 ticks (Lizard 302/500); its rating fell on 107 ticks, low 2.52. Wildcard 1's Eastgate fell to 1.71 at tick 66 |
| report, Supply | "N buys, X in all … K refunds (cancellations) worth Y" | the net is exact, the split is not. Andrei 1: 64.4k refunds shown vs 505.4k real (448k hidden in buy ticks); Diana 1: 71.3k vs 204.0k; Wildcard 1: 160.8k vs 390.2k. Buy counts are ticks: Andrei 2 181 vs 483 contracts, Andrei 3 147 vs 420 |
| report, Auction | "Led N bids" | undercounts bids overtaken within one push: Andrei 2 3 of 5, Diana 1 2 of 3, Wildcard 2 5 of 6 |

### What a player view cannot show, and what the host export adds

- **Rivals' prices** (flag off). The host shows:
  - Diana 1/2 at 54 on their 1-zone stores at the end, against a 43-45 cluster;
  - ph0en1x at about 1.05 × zone peers;
  - Andrei flat at 39 late.
- **Contract quantity, duration and drill.** The host shows Moto 1 and Wildcard 1 on 3-tick contracts, Moto 2 on 20-tick contracts, and ph0en1x on 30-tick contracts with qty 7 and premium +3. Only aggregate used capacity reaches a player, and decomposition is 21 % right.
- **Refused bids:** 15 BID_TOO_LOW, 1 ROUND_EXPIRED (Andrei 3), 1 INSUFFICIENT_FUNDS (Wildcard 1).
- **Bids overtaken within one 250 ms push:** 7. The latest went 1-4 ms before a higher one (Andrei 1 50 → Andrei 3; Diana 1 56,142 → Wildcard 2).

### Fixes sent to yolooo332/scout (ranked)

1. Clock-correct auction leads. Today: raw endsAt − receive (profile.go:389), MAE 636 ms. With OPEN→CLOSED interpolation: MAE 177 ms, and 127 ms in non-step rounds. Flag step rounds (the next OPEN offset drops) as ±1.5 s. This turns 3 snipers that read as 1.3-1.5 s bidders back into snipers.
2. Supply prose: print net spend per tick. Stop calling refund ticks "cancellations": 69 % of the refund value is hidden in buy ticks, and buy ticks undercount contracts by 30 %.
3. Drop or compute the hard-coded rating reason (render.go:528). It is wrong for ph0en1x, which was over the zone mean on 86 % of ticks.
4. Headline the AUCTION-phase map/game and list lobby switches (28 → 20 → 26 here).
5. Add per-house "drop visible at the first mid-tick poll" as a latency rank: corr −0.98 with the host's submit latency (Razvan 0.42-0.46 ≈ 330 ms; Diana, Wildcard 2, Moto 2 about 0.5 ≈ 250 ms; Moto 1, Wildcard 1 ≥ 0.95 ≈ 70 ms).

## 4. Map: `trial-t26` (bot/maps/trial/t26.json + .zip + .config.json; mapgen entry `trial-t26`)

- Built from the export: `python3 -I arena/trial/world2map.py <S2 export> --name t26 --out bot/maps/trial/t26.json`,
  then `(cd bot && go run ./cmd/mapgen --from maps/trial/t26.json --out maps/trial/t26)`. The config is the game's
  own: 500 x 2,000 ms, 10 s rounds, poll 250 ms, max 2 stores, duration cap 0.1 x T = 50, penalty 20 %, default
  demand and rating parameters, visibility flags off, 13 houses.
- Registered in `bot/internal/mapgen/trial.go`: `trial-t26` with tags `trial26` and `trial-scrim`. `trial-t24` now
  carries `trial-scrim` too, so `--suite trial-scrim` runs both scrim maps. The test row is in `trial_test.go`;
  `go test ./internal/mapgen/` passes.
- The scout's README says "28 stores": wrong. The host switched games in the lobby (Standard 28, map 7 -> Standard
  20, map 9 -> Standard 26, map 10). The export, world.json and the scout's own db/map.json all show 26 stores.

Shape against the other trial maps (MEASURED from the map files; qA = sum over the store's zones of population /
stores in the zone):

| map | houses | zones (population) | people | stores | 1-zone / 2-zone | people per store | qA min / median / max | top / 3rd | top / median | drills | capacity / (1.5 x people) |
|---|---|---|---|---|---|---|---|---|---|---|---|
| default-trial (G1) | 20, max 1 | 8 (220-450) | 2,680 | 24 | 19 / 5 | 112 | 55 / 98 / 200 | 1.32 | 2.05 | 18 19 22 23 23 24 24 | 1.25 |
| t40a (G2) | 20 | 12 (350-760) | 6,260 | 40 | 31 / 9 | 156 | 88 / 145 / 328 | 1.14 | 2.26 | 18 18 21 21 22 22 24 | 1.25 |
| t40c (G3) | 20 | 12 (360-700) | 6,320 | 40 | 33 / 7 | 158 | 90 / 150 / 392 | **1.37** | 2.61 | 19 20 21 23 25 26 26 | 1.25 |
| t24 (S1) | 12 | 8 (340-610) | 3,950 | 24 | 18 / 6 | 165 | 85 / 148 / 301 | 1.02 | 2.04 | 18 20 23 24 25 26 26 | 1.25 |
| **t26 (S2)** | 13 | 8 (470-740) | 4,990 | 26 | 18 / 8 | **192** | 94 / 164 / 338 | 1.05 | 2.06 | **20 20** 23 23 23 24 25 | 1.25 |

- **The same generator.**
  - Drill capacity is exactly 1.25 x (1.5 x people). Every shelf equals the population of the store's largest zone
    on t24, t26 and t40a/c (11 of 24 stores on the default map).
  - There are 7 drills, 8 zones (12 at 40 stores), 69-82 % one-zone stores, and the best store is ~2.0-2.6 x the
    median.
  - Every 2-store map so far has exactly houses x 2 stores (40 = 20 x 2, 24 = 12 x 2, 26 = 13 x 2). **guess:** the
    store count is set from the room size.
- **What is different on t26:**
  - Bigger zones: ~192 people per store against 156-165.
  - The most two-zone stores (31 %).
  - A cheap tier of two drills at the same price (20). Capacity on the cheapest price is 2 drills' worth, and they
    were 90-92 % used.
  - A flat top: the two best stores both have qA 338, and the next one 320.
- **No dominant store on either scrim map** (top / 3rd 1.02-1.05). t40c (1.37) is the only dominant-store map seen so
  far. The dominant-store rule must stay keyed on the ratio.

## 5. Economics

In this section G5 = S2 (this game) and G4 = S1 (Scouting #1), the names card #129's scripts print.

Data: G5 = Scouting #2 host export "Game 5 - Standard 26" (`~/Downloads/20261205-220331-game15-Game-5-Standard-26`;
26 stores, 13 houses, max 2, T = 500 x 2 s, drills 20/20/23/23/23/24/25, R = 3 x mean list = 67.71). Contrast:
G4 = scrim #1 "Game 4 - Standard 24" (`~/Downloads/20261205-212944-game12-Game-4-Standard-24`; 24 stores, 12 houses).
Trial numbers (G2/G3) are quoted from `team/reports/trial/econ.md` and `counterplays.md` (card #129).

Sources (stdlib, `python3 -I`, run with both export dirs as arguments):
- **[A]** `arena/trial/scout2_econ.py G5 G4` (new, card #136): per-store margin net of the store's own contracts,
  overpay over the runner-up, unsold stores with the houses that still had a slot, market and house price per
  50-tick window, final price and the tick it was set, cost per sold unit, contracts past T.
- **[D] [P] [S] [U] [Au] [C] [Pr]** card #129's `arena/trial/econ_{demand,profit,stores,supply,auction,counter,pricing}.py G5 G4`.
  I patched `econ_common.Game.auction()` in a scratch copy to order bids by ID (the acceptance order, #134's finding).
  On G5 this changes no number: `econ_counter.py` and `econ_auction.py` print the same output with and without the patch.

MEASURED = read from the export. MODELLED = #129's replays (rivals do not react; auction replay has no cascade).
**guess** = inference.

### 5.0 Economics TL;DR

1. **The engine is the repo engine** (MEASURED [D]). The closed-loop demand matches exactly on 16,496 / 16,500 rows (G5)
   and 12,499 / 12,500 (G4), with the default parameters (dpc 1.5, k 3, scales 0.02 / 0.05 / 0.05).
2. **#129's "rank is decided at the auction" is WEAKER in the 12-13-house scrims** (MEASURED [P]).
   - Score against customers alone: R2 0.56 (G5) and 0.48 (G4), against 0.77-0.80 in the trial games.
   - Pooled G4 + G5, share of var(ln gross): customers 49 %, units per customer 20 %, margin 31 %. The trial games had
     108 / -11 / 2 %.
   - **Both scrims were won on efficiency, not on stores.**
     - G5 winner Diana 1: 440 customers against a median of 419 is worth +96k; its 11.48 profit per customer-tick
       (rank 1 of 13) is worth +507k.
     - G4 winner Andrei 3: one store with median customers (398); its 16.1 per customer-tick (cost 19.17 per sold unit)
       is worth +1.29M.
3. **The late two-zone bargain did not happen on t26** (MEASURED [A] [Au]).
   - The 8 two-zone stores went for 44.5-83.1k. First half median 79.6k (285 per customer), second half 58.8k (191 per
     customer): -26 %. Trial: -41 to -66 %, late two-zone stores at 13-37k.
   - **A 43.3k cap (spice's base `firstStoreBudgetFrac` 0.5) wins 0 of 8 two-zone stores** (trial: 7 of 9 late ones).
   - Why: not the store count. Trial G2/G3 also had exactly houses x 2 stores (40 for 20 x 2) and still sold late
     two-zone stores at 13-37k. The difference is the cash still waiting: at round 15 here, 8 houses with a free slot
     held a median 69.6k; in the trial at round 30 of 40, 8 houses held a median 41k. Team A v2's waiters (r16-17
     with 70-100k) made Q3 the dearest quarter.
   - Only single-zone leftovers sold cheap: three one-bidder rounds at the end went for 11,955 / 14,888 / 12,204, and
     one store went unsold.
4. **Sunday policy (counterplays.md) on G5** (MODELLED [C]):
   - `topLiftFrac` 0.75: **+155 customers** (330 -> 485; room best 522 / 480 / 440, median 414) = about +0.6-0.7M.
     0.80 reaches the hindsight-best 502 here, but ends with one store in G4.
   - Dominant-store rule: inactive (no dominant store; the two best stores both have 338 customers).
   - Cheap-partner rule: 0.
   - Slot 2 never empty: the case recurs. The last store went unsold with 0 bidders.
   - Every rule **holds**. The lift is **strengthened**: G5 is the first game where it is worth hundreds of customers.
5. **Pricing**:
   - The room was at 81 % of the static monopoly price (MEASURED [Pr]).
   - spice's climber (15 % under the zone until rating 5, then +4 %) gains +10.8 % in total (median +7.8 %) over the
     recorded prices (MODELLED). The trial figure was +15-16 %.
   - Diana's pricing is already within 2.3 % of the best policy found (G4 and G5).
   - **Diana's "54 at the end" is a one-tick terminal raise** set at tick 499. It sold 58 units at 54 instead of about
     100 at 44 on the last tick: about -0.4k per store, irrelevant.
6. **Supply**:
   - Best cost per sold unit: cheapest drill + 0.6-0.7 (Yolooo decoy 20.59, Andrei 2 20.74). The winner paid +1.73.
   - The cheapest drills were 90-92 % used and activation at list was 88-93 % (MEASURED [U]).
   - Two cautionary cases:
     - **Moto 1** (3-tick contracts: 30.90 per sold unit, last with one store);
     - **Wildcard 1**, which spent 99.6 % of its cash on stores: 24 coins at tick 0, rating 2.14 at tick 50, and its
       338-customer store earned 5.61 per customer-tick against a median of 9.43, about -0.65M.
   - corr(cash after the sale, fill in ticks 1-10) = -0.74 (G5), -0.47 (G4).

### 5.1 Store value ex post vs price (MEASURED [A] [S])

margin = store revenue - the store's contracts (paid up front - cancel refunds); margin/qA/T = margin per ex-ante
customer-tick (qA = sum over the store's zones of pop / stores in the zone).

| seq | store | zones | qA | owner | price | runner-up | bidders | margin | margin/qA/T | margin/price |
|---|---|---|---|---|---|---|---|---|---|---|
| 0 | Sunbleach Market Hall | 1 | 185 | Wildcard 1 | 33,937 | 33,928 | 4 | 653k | 7.06 | 19x |
| 1 | Eastgate Spice Vault | 2 | 338 | Wildcard 1 | 65,679 | 63,213 | 3 | 946k | 5.61 | 14x |
| 2 | Wayfarer Caravan Market | 1 | 140 | Yolooo 1 (decoy) | 15,000 | 13,513 | 2 | 624k | 8.92 | 42x |
| 3 | Sunbleach Storehouse | 2 | 275 | Andrei 2 | 78,424 | 42,992 | 4 | 1,365k | 9.92 | 17x |
| 4 | Ibex Exchange | 1 | 94 | Yolooo 1 (decoy) | 9,000 | 8,134 | 2 | 427k | 9.08 | 47x |
| 5 | Goldsand Supply Counter | 1 | 162 | Ra7van 2 | 37,172 | 25,094 | 3 | 816k | 10.05 | 22x |
| 6 | Sandfire Market Hall | 1 | 172 | Diana 2 | 26,954 | 19,017 | 2 | 813k | 9.43 | 30x |
| 7 | Mesquite Spice Vault | 1 | 135 | Andrei 1 | 9,269 | 7,144 | 2 | 671k | 9.94 | 72x |
| 8 | Blackglass Trading Post | 1 | 135 | Ra7van 1 | 9,184 | 9,183 | 3 | 659k | 9.76 | 72x |
| 9 | Creosote Provision House | 2 | 338 | Andrei 3 | 83,070 | 76,381 | 3 | 1,725k | 10.22 | 21x |
| 10 | Mirage Waystation | 1 | 162 | Andrei 1 | 17,426 | 13,723 | 2 | 686k | 8.44 | 39x |
| 11 | Duneshade Night Market | 1 | 162 | Ra7van 1 | 55,816 | 4,042 | 2 | 822k | 10.12 | 15x |
| 12 | Sandfire Outfitter | 2 | 256 | Moto 1 | 79,602 | 61,892 | 4 | 484k | 3.77 | 6x |
| 13 | Ironwood Water Market | 1 | 140 | EduardNita 1 (ph0en1x) | 33,781 | 7,453 | 3 | 485k | 6.93 | 14x |
| 14 | Sunstone Caravan Market | 1 | 94 | Andrei 3 | 2,767 | 2,224 | 2 | 423k | 9.01 | 153x |
| 15 | Duneshade Outfitter | 2 | 320 | Moto 2 | 58,572 | 57,772 | 3 | 1,505k | 9.41 | 26x |
| 16 | Dustveil Outfitter | 2 | 308 | Diana 2 | 58,773 | 56,201 | 3 | 1,447k | 9.41 | 25x |
| 17 | Lizard Night Market | 1 | 185 | EduardNita 1 (ph0en1x) | 52,219 | 27,828 | 3 | 606k | 6.55 | 12x |
| 18 | Sandgrouse Trade Depot | 2 | 279 | Wildcard 2 | 62,875 | 12,204 | 2 | 1,422k | 10.19 | 23x |
| 19 | Dustveil Exchange | 1 | 165 | Diana 1 | 37,696 | 13,781 | 3 | 1,009k | 12.24 | 27x |
| 20 | Blackglass Spice Vault | 1 | 94 | Moto 2 | 19,484 | 18,684 | 2 | 378k | 8.05 | 19x |
| 21 | Nomad Outfitter | 1 | 140 | Wildcard 2 | 11,955 | 0 | 1 | 791k | 11.30 | 66x |
| 22 | Cedar Bazaar | 2 | 275 | Diana 1 | 44,469 | 12,204 | 2 | 1,512k | 11.00 | 34x |
| 23 | Cinder Outfitter | 1 | 135 | Ra7van 2 | 14,888 | 0 | 1 | 818k | 12.12 | 55x |
| 24 | Sunstone Provision House | 1 | 165 | Andrei 2 | 12,204 | 0 | 1 | 903k | 10.94 | 74x |
| 25 | Falcon Exchange | 1 | 135 | unsold | - | - | 0 | - | - | - |

- **Value** (MEASURED [S] [A]):
  - margin per ex-ante customer-tick: median 9.43 (p10 6.55, p90 11.30). The trial games had 11.0-11.6, G4 11.04.
  - Margin of all stores / all bids: 23.6x (trial 27-28x, G4 36.9x). Worst store 6.1x.
  - margin ~ qA: R2 0.67, 4,085 per customer.
  - A second zone adds nothing once qA is in (-52k, se 270k). Shelf adds nothing (shelf = largest zone's population).
  - Simple valuation for Sunday's maps: about 9.5-11 x qA x T.
- **The low end is execution, not the store**:
  - Moto 1's 256-customer store made 3.77 per customer-tick: 3-tick contracts, 30.90 per sold unit.
  - Wildcard 1's 338-customer store made 5.61: 0 working capital, rating 2.14 at tick 50.
  - The ph0en1x seat's stores made 6.55-6.93: priced 1.05-1.26x its zone, rating 2.5-2.9 until tick 300.
  - The same stores run at the median rate would have earned +0.3 to +0.65M each.
- **Unsold: Falcon Exchange** (seq 25, the last round, qA 135, one zone). 0 bidders. The only house with a free slot
  was Moto 1, with 20,398, and it bid only twice in the whole sale (76,381 lost at seq 9, 79,602 won at seq 12).
  - **guess:** its bot stops after its first win, or keeps 20k as working capital. In G4 Moto 1 did buy a second store
    for 2,917.
  - The unsold store raised its zone-mate Cinder Outfitter (Ra7van 2, bought for 14,888 one round earlier) from 135
    to 180 customers. That store earned the 2nd-best margin per qA-tick, 12.12.
- **Auction regimes by sale position** (MEASURED [Au]):

  | quarter of the sale | stores | price / customer (median) | median price | median bidders | winner over runner-up |
  |---|---|---|---|---|---|
  | Q1 (seq 0-6) | 7 | 183 | 33,937 | 3 | 10 % |
  | Q2 (7-12) | 6 | 177 | 36,621 | 2.5 | 22 % |
  | Q3 (13-19) | 7 | **225** | **52,219** | 3 | 47 % |
  | Q4 (20-25) | 5 | 110 | 14,888 | **1** | 100 % |

  - The dearest phase was Q3, when the waiters entered: Moto 2, Diana 2, Wildcard 2, Diana 1, ph0en1x.
  - Two-zone stores: first half 65.7-83.1k (median 79.6k), second half 44.5-62.9k (median 58.8k).
  - Single-zone stores were dearer per customer in the second half: 207 against 107 (MEASURED [A]).
  - G4 (scrim #1): two-zone stores 30.7-85.5k; the last two, at seq 22-23, were the dearest (85.5k, 65.8k). 5
    single-zone stores (85-203 customers) went unsold.
  - **Stable across both scrims: two-zone stores are never cheap; single-zone leftovers are.**
- **Bargains** (MEASURED [A]), as margin / price:
  - Andrei 3 2,767 (seq 14, q94): 153x;
  - Andrei 2 12,204 (seq 24, q165, one bidder): 74x;
  - Andrei 1 9,269 (seq 7) and Ra7van 1 9,184 (seq 8), q135: 72x;
  - Wildcard 2 11,955 (seq 21, one bidder): 66x;
  - Ra7van 2 14,888 (seq 23, one bidder): 55x;
  - Yolooo decoy 15,000 (q140) and 9,000 (q94): 42x / 47x.
- **Overpaid** (MEASURED [A]):
  - Ex post, only Moto 1 overpaid: 79,602 returned 6.1x. Andrei 3's 83,070 bought the best-earning store of the game
    (1.72M, 10.22 per qA-tick): dear, not a mistake.
  - Against the room, the first-price overpay (winning bid - runner-up - 1) totals **343,584 = 37 % of all money
    paid**:
    - Ra7van 1 +51,773 (55,816 against 4,042, a 162-customer one-zone store);
    - Wildcard 2 +50,670 (62,875 against 12,204);
    - Andrei 2 +35,431 (78,424 against 42,992);
    - Diana 1 +32,264 (44,469 against 12,204);
    - the ph0en1x seat +26,327 and +24,390.
  - G4: 26 % of all money paid.
  - It cost little: the median store returned 22-26x its price.

### 5.2 Pricing levels (MEASURED [A] [Pr]; MODELLED [Pr])

Sales-weighted price per 50-tick window (static monopoly price (R + c)/2 at c = cheapest + 2 = 44.9):

| ticks | 1-50 | 51-100 | 101-150 | 151-200 | 201-250 | 251-300 | 301-350 | 351-400 | 401-450 | 451-500 |
|---|---|---|---|---|---|---|---|---|---|---|
| market | 34.4 | 32.2 | 32.3 | 33.4 | 35.0 | 36.4 | 37.9 | 39.5 | 40.7 | 41.9 |
| Diana 1 | 32.5 | 29.7 | 29.7 | 32.1 | 34.6 | 36.6 | 39.7 | 42.2 | 43.0 | 43.8 |
| Andrei 2 | 36.9 | 34.1 | 35.0 | 35.2 | 36.0 | 36.5 | 37.0 | 37.6 | 38.0 | 38.9 |
| Ra7van 2 | 34.6 | 33.5 | 34.6 | 35.4 | 36.5 | 38.4 | 39.3 | 40.8 | 41.6 | 44.2 |
| ph0en1x (EduardNita 1) | 41.9 | 36.0 | 35.0 | 35.1 | 36.4 | 36.6 | 38.1 | 38.9 | 40.4 | 43.2 |
| Yolooo 1 (decoy) | 34.0 | 34.0 | 34.0 | 34.0 | 34.0 | 34.0 | 34.0 | 34.0 | 34.0 | 34.0 |

- **The market dips, then climbs**:
  - 82 % of monopoly in ticks 2-25, 76 % in ticks 26-150, 78 % in 151-300, 90 % in 301-500.
  - This is the same shape as the trial games (81-88 % to tick 300, 93 % at the end) and as G4 (69-78 %, then 87 %).
  - Diana (0.93-0.96x its zone until tick 150) reaches rating 4.76 by tick 300 and 5.00 at the end.
- **The "44 cluster" at the end is the static monopoly price for a cost of about 20-22**. The owners' cost per sold
  unit gives (R + c)/2 = 44.2-46.1. A house at the rating cap harvests there.
- **Diana 1/2 at 54**: both raised one store each (Dustveil Exchange, Sandfire Market Hall) from 44 to 54 **at tick
  499**.
  - On tick 500 store 308 sold 58 units at 54 (3,132) against 100 at 44 on tick 499 (4,400).
  - The 42 units kept are worth 840 at the cheapest list price: -428 per store.
  - **guess:** a terminal "keep the stock" rule. Not a pricing level, nothing to copy or counter.
  - The same terminal-tick raise appears for Moto 2 (47/49 at tick 499), and in G4 for Wildcard 2 and Diana 2 (53 at
    tick 499).
- **Yolooo decoy, flat 34 from tick 0** (1.7 x cheapest):
  - Fill 0.972: 0.31 in ticks 1-10 and 0.69 in ticks 11-30 ([P]), because it signed 50-tick contracts with 76k of cash.
  - Rating 2.72 at tick 30, cap (5.00) from tick 450-453.
  - Margin per customer-tick 8.92 / 9.08, against a median of 9.43: only 4-5 % under the median, thanks to the lowest
    cost per sold unit of the game (20.59). 34 is close to the best constant price (median 35).
  - MODELLED [Pr], stores 309 / 317: the best constant price (34) with a full shelf from tick 2 is +16.5 % / +9.0 %,
    which is the price of its opening starvation. The climber (15 % under, +7 % at the cap) is +30.4 % / +21.4 %. So
    flat 34 cost about 14 % beyond the starvation.
- **Andrei, flat about 39 late**:
  - 0.96x the zone in ticks 301-500 (rating 4.76), 1.02-1.07x before.
  - The 6 Andrei stores' margin per qA-tick is 8.44-10.94 (median level).
  - The best policy found for the family is +15.5 % (MODELLED [Pr]); in G4 +18.3 %.
- **What price maximized revenue per store** (MODELLED [Pr], one store deviates, rivals at their recorded prices,
  full shelf from tick 2, unit cost 22):

  | policy | G5 median (total) | G4 median (total) | trial G2 / G3 total |
  |---|---|---|---|
  | constant static monopoly price 45 | -56.8 % (-56.4 %) | -47.3 % (-44.9 %) | -18.9 % / -31.8 % |
  | best constant price per store (hindsight) | 35 = 78 % of monopoly: -3.6 % | 33: +2.0 % | |
  | best two-phase per store (hindsight) | 28 until tick 200, then 41: +7.9 % | 24 until 150, then 39: +18.3 % | +13.7 / +9.8 % median |
  | follower 0 % / 10 % / 15 % under the zone average, always | +3.2 / -6.4 / -26.2 % (total +6.6 / -4.8 / -26.1 %) | +10.8 / -11.0 / -35.6 % | |
  | climber 15 % under until the cap, then +4 % (spice) | +7.8 % (+10.8 %), cap at tick 177 | +16.6 % (+16.1 %), cap at tick 178 | +14.8 / +15.9 % |
  | climber 25 % / 35 % under, then +4 % | +8.3 / +8.4 % (+11.8 / +12.3 %) | +17.5 / +17.7 % (+15.8 / +16.0 %) | +16.1-19.2 % |

  - By family, best policy found against the family's own prices (G5): Diana +2.3 %, Moto +5.0 %, Ra7van +8.0 %,
    Wildcard +11.9 %, Andrei +15.5 %, Yolooo decoy +27 %, ph0en1x +34 %.
  - Diana is within 2.3 % in G4 too: the two scrim winners' price rules are near the replay's optimum.

### 5.3 Supply cost per sold unit, waste, cancels, contracts past T (MEASURED [A] [U] [P])

| house | contracts | duration (median) | cheapest-drill share | premium / unit | cost / sold unit | over cheapest (20) | cancels at end-1 | paid beyond T |
|---|---|---|---|---|---|---|---|---|
| Diana 1 (1st) | 233 | 50 (8-50) | 54 % | 0.03 | 21.73 | +1.73 | 214 | 0 |
| Andrei 2 | 483 | 50 (5-50) | 95 % | 0.08 | 20.74 | +0.74 | 410 | 5,240 |
| Diana 2 | 265 | 37 (8-50) | 36 % | 1.98 | 24.33 | +4.33 | 245 | 0 |
| Wildcard 2 | 197 | 50 (8-50) | 35 % | 0.09 | 22.38 | +2.38 | 181 | 0 |
| Andrei 3 | 420 | 50 (4-50) | 90 % | 0.09 | 20.98 | +0.98 | 373 | 5,500 |
| Moto 2 | 478 | 20 (10-20) | 100 % | 3.00 | 24.51 | +4.51 | 0 | 0 |
| Ra7van 2 | 179 | 50 (13-50) | 100 % | 0.99 | 21.91 | +1.91 | 0 | 30,219 |
| Wildcard 1 | 181 | 3 (3-40) | 2 % | 0.04 | 24.21 | +4.21 | 104 | 4,692 |
| Ra7van 1 | 152 | 50 (8-50) | 100 % | 0.99 | 21.96 | +1.96 | 0 | 27,405 |
| Andrei 1 | 118 | 50 (23-50) | 76 % | 1.15 | 23.26 | +3.26 | 95 | 4,116 |
| Yolooo 1 (decoy) | 86 | 50 (50-50) | 100 % | 0.03 | 20.59 | +0.59 | 0 | 0 |
| EduardNita 1 (ph0en1x) | 402 | 30 (30-30) | 100 % | 2.92 | 23.82 | +3.82 | 0 | 0 |
| Moto 1 | 361 | 3 (3-6) | 13 % | 0.13 | **30.90** | +10.90 | 1 | 2,289 |

- **Capacity is not scarce**:
  - Sales after tick 100 are a median 3,390 units per tick = 36 % of the drills' 9,361 per tick.
  - The two 20-drills are 90-92 % used (92 / 123 ticks at >= 95 %); the 23-drill 60 %; the 24- and 25-drills are
    never used.
- **Activation on the cheapest drills**, contracts after tick 0:
  - at list, 88-93 % start at the next tick (2.3-5.5 % never start);
  - +1: 92-93 %; +2: 95-96 %; +3 and more: 99.8-100 %;
  - the 23-drill at list: 100 %.
  - Per delivered unit (50 ticks): list 20.4, +2 22.4, next drill 23.5. The smallest premium that activates is still
    the rule.
- **Delivered share by duration** (never cancelled): <= 5 ticks 67.1 %, 6-15 ticks 88.4 %, 16-30 ticks 95.6 %, 31-50
  ticks 97.9 %. These are the same d-1 losses as in the trial.
  - Moto 1 (3-tick contracts, qty 88) paid 26 % of its units for ticks that never delivered.
  - Wildcard 1 (3-tick) lost 1.5 % and got 13.8 % back through cancels.
- **Overflow**: Andrei 3 463 units, Diana 1/2 34-39, everyone else 0.
- **Cancel at end-1 (the 80 % refund trick)**: 1,622 contracts, by Andrei, Diana, Wildcard. None by Razvan, Moto,
  ph0en1x or the decoy.
- **Contracts past T**:
  - Razvan 27-30k paid beyond T per seat (refund value 24-27k), the same as the trial's "ends at 509".
  - Andrei 4-5.5k.
  - **The ph0en1x seat: 0** (the trial's ph0en1x ids 7/8 paid 25-60k beyond T per seat-game: a different contract
    policy here, see the families section).
- **Opening**:
  - corr(cash after the sale, fill in ticks 1-10) = -0.74 (G5), -0.47 (G4); trial -0.44 / -0.53.
  - The 3- and 5-tick openers (Diana, Andrei, Wildcard 2) filled 100 % from tick 1 with 9-25k.
  - The decoy (76k, 50-tick) filled 31 %.
  - Wildcard 1 (24 coins after the sale) priced 64.6 in ticks 1-10 to ration an empty shelf, and was at rating 2.41
    at tick 30.

### 5.4 Profit decomposition and what explains rank (MEASURED [P])

score - 100,000 + bids = customers x T x profit per customer-tick. "Customers" and "efficiency" are each house's
deviation from the median house (419 customers, 9.17 per customer-tick), valued at the other's median.

| # | house | score | revenue | contracts paid | refunds | stores | stock + refund value | customers (qA) | profit / cust-tick | from customers | from efficiency |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 1 | Diana 1 | 2,542,873 | 6,497,700 | 4,180,384 | 204,042 | 82,165 | 3,680 | 440 | 11.48 | +96k | **+507k** |
| 2 | Andrei 2 | 2,290,785 | 5,259,089 | 3,218,985 | 227,085 | 90,628 | 14,224 | 440 | 10.37 | +96k | +263k |
| 3 | Diana 2 | 2,278,838 | 7,324,924 | 5,338,320 | 273,341 | 85,727 | 4,620 | 525 | 8.63 | **+486k** | -143k |
| 4 | Wildcard 2 | 2,241,754 | 6,109,274 | 4,095,305 | 199,435 | 74,830 | 3,180 | 419 | 10.58 | 0 | +295k |
| 5 | Andrei 3 | 2,177,324 | 5,070,686 | 3,152,954 | 230,489 | 85,837 | 14,940 | 432 | 10.01 | +60k | +182k |
| 6 | Moto 2 | 1,905,596 | 6,033,177 | 4,149,625 | 0 | 78,056 | 100 | 459 | 8.21 | +183k | -222k |
| 7 | Ra7van 2 | 1,712,482 | 3,946,669 | 2,312,373 | 0 | 52,060 | 30,246 | 342 | 9.73 | -353k | +96k |
| 8 | Wildcard 1 | 1,614,451 | 4,753,225 | 3,544,522 | 390,235 | 99,616 | 15,129 | 522 | 6.18 | +472k | **-780k** |
| 9 | Ra7van 1 | 1,542,337 | 3,572,789 | 2,092,232 | 0 | 65,000 | 26,780 | 298 | 10.12 | -555k | +140k |
| 10 | Andrei 1 | 1,440,152 | 3,737,501 | 2,886,330 | 505,425 | 26,695 | 10,251 | 298 | 9.17 | -555k | 0 |
| 11 | Yolooo 1 (decoy) | 1,136,686 | 2,664,206 | 1,613,100 | 0 | 24,000 | 9,580 | 234 | 9.07 | -849k | -13k |
| 12 | EduardNita 1 (ph0en1x) | 1,110,209 | 2,954,584 | 1,869,115 | 5,280 | 86,000 | 5,460 | 325 | 6.75 | -431k | -394k |
| 13 | Moto 1 | 508,113 | 3,261,518 | 2,788,002 | 10,535 | 79,602 | 3,664 | 256 | 3.81 | -748k | -686k |

- The cash identity (start - stores - contracts + refunds + revenue = balance) closes to 0 for all 13 houses ([P]
  column chk).
- Score against: customers spearman +0.74 (R2 0.56, 4,534 per customer), cost per sold unit -0.31, fill +0.56. OLS
  score ~ customers + margin + units per customer: R2 0.989; 1 sd = +347k / +317k / +294k.
- **What decided the ranking:**
  - The top 5 all ran 3-5-tick openers and 37-50-tick contracts cancelled at end-1 (181-410 cancels each). Andrei 2/3
    took 90-95 % of their units from the cheapest drill.
  - The big-customer houses that ran badly fell: Wildcard 1 (522 customers, 8th), Moto 2 (459, 6th), Diana 2 (525,
    3rd, at the dearest supply of the top houses, 24.33).
  - The small-store houses with good execution (Ra7van 1/2, Andrei 1) beat neither: customers were still worth
    4.5k each.
  - Bids explain nothing: sd 28.7k = 1.5 % of the mean score (pooled G4/G5).
- G4 is the same story: Andrei 3 won with one median store at 19.17 per sold unit (+1.29M from efficiency); Diana 1
  2nd with 568 customers.

### 5.5 Do #129's conclusions and the Sunday policy hold here?

| #129 / counterplays claim | verdict on G5 (G4) | number |
|---|---|---|
| Engine = repo engine | **holds** | demand exact 16,496 / 16,500 (12,499 / 12,500) [D] |
| Rank is decided at the auction (R2 0.77-0.80) | **weakened** | R2 0.56 (0.48); variance share of customers 49 % vs 108 % (trial); both scrim winners won on efficiency [P] |
| Top stores early are dear, the same stores late cost half | **weakened / contradicted for two-zone stores** | two-zone late median 58.8k (-26 %), min 44.5k; a 43.3k bid wins 0 of 8; Q3 was the dearest quarter (225 per customer). G4: the last two-zone stores were the dearest (85.5k, 65.8k) [A] [Au] |
| Unsold / one-bidder leftovers at the end | **holds** | G5 1 unsold (qA 135) + 3 one-bidder rounds at 12-15k; G4 5 unsold (85-203 customers) [A] |
| Static monopoly price loses; climb under then the average is right | **holds, smaller gain** | monopoly -56 %; climber 15 % +10.8 % total (trial +15-16 %, G4 +16.1 %); 25 % under only +1 point more [Pr] |
| Supply: cheapest + 2.0-2.4 is the best achieved; winners weak on supply | **holds in direction; cheaper here** | best +0.6-0.7 (decoy, Andrei 2); winner +1.73; the cheapest drill is less squatted (88-93 % activation at list) [U] |
| Opening set by the first contract's duration, not by cash kept | **holds, stronger** | corr -0.74 (-0.47); Wildcard 1 with 0 working capital: -0.65M on its best store [P] [A] |
| Weak-neighbour bonus | **not applicable** | no house under rating 2 (lowest store average 2.66); in G4 the ph0en1x decoy's neighbour (Andrei 3's store) served 1.32x its equal share [S] |
| **A1 `topLiftFrac` 0.75** | **holds, strengthened** | stylised spice 330 -> **485** customers (+155, about +0.6-0.7M at 3.7-4.5k per customer): it wins seq 15 (q320, Moto 2's 58,572 hidden at 47 ms, standing 57,772) at 63,550, then seq 24 (q165) at 23,450. G4: 401 -> 401. ×0.75 room: 440 -> 612. ×1.25 room: 135 / 1 store for both (the stylised one-store artifact, see below) [C] |
| A2 keep `firstStoreBudgetFrac` 0.50 | **holds** | base 0.65 = 330 (no gain); base 0.75 = 485 (same as the lift) but -93 customers in G2 [C] |
| A3 slot 2 never empty | **holds; the case recurs** | Falcon Exchange closed with 0 bidders while only Moto 1 had a slot; 135 customers for 1 coin (about +0.5-0.6M) to a house holding one store. The stylised replay ends with ONE store whenever the room bids x1.25 (G5) or x0.75 (G4): the "never empty" logic is what prevents it [A] [C] |
| A4 cheap partner | **holds (no effect here)** | 485 with and without it. The cheap one-zone stores came in Q4, when the replay already held a store; G4 +98 [C] |
| A5 dominant store | **holds (inactive)** | best two stores both qA 338 (ratio 1.00), next 320. No 70,400 bid appeared (top bids 78-83k were visible Andrei / Moto 1 bids); the rule must stay keyed on the ratio >= 1.2 [S] [C] |
| A6 opening `minCashDur` 5, `workingCapitalTicks` 3 | **holds** | 3-5-tick openers fill 100 % from tick 1; 50-tick openers with 76k cash fill 31 %; spending to 0 cash costs a rating point [P] |
| A7 `busyPremium` 0 + learned bump to 2 | **holds** | cheapest at list 88-93 % first chance, +2 95-96 %, next drill at list 100 % but 23.5 per unit; a fixed +3 (Moto 2, ph0en1x) paid 23.8-24.5 [U] |
| A8 `maxUndercut` 0.15 | **holds** | 15 % under +10.8 %, 25 % +11.8 %, 35 % +12.3 % total: in the flat part; always 15 % under = -26 % [Pr] |

**Spice's policy replayed on the actual bid sequence** (MODELLED [C]).
- Setup:
  - a 14th house with 100k and 6,500 working capital per store;
  - the wanted rule: a store within 10 % of the (2 - held)-th best still for sale;
  - it pays its limit sealed at 175 ms;
  - no cascade: the house it beats does not bid again;
  - the price that wins a round is the recorded winning bid + 1, and the standing bid is what was visible 275 ms
    before the end.
- **Now (0.50)**:
  - it wins Dustveil Exchange (seq 19, q165) at 43,500;
  - it loses Cedar Bazaar (seq 22, q275) **by 969** to Diana 1's hidden 44,469 at 256 ms;
  - it wins Sunstone Provision House (seq 24, q165) at 43,500. That round had one other bid, 12,204: 31k overpaid by
    the sealed-at-limit rule.
  - Total 330 customers for 87k, under the room's median of 414.
- **Lift 0.75**: Duneshade Outfitter (seq 15, q320) at 63,550 + Sunstone Provision House (q165) at 23,450 = 485 for
  87k, 4th-best in the room (522 / 480 / 440).
- **Lift 0.80-0.90**: 502 = the hindsight-best pair. It takes Eastgate (seq 1, q338) at 69,535 against a standing
  63,213. At 0.75 the cap of 65,250 loses that round **by 429** to Wildcard 1's 65,679, hidden at 55 ms.
- Seq 18 (q279, 62,875 visible) is also inside the 0.75 lift. Seq 16 (q308) is not reachable: no bid was visible at
  275 ms, and Diana 2's 58,773 landed at 226 ms.
- **Lift level across the four 2-store exports** (`arena/trial/scout2_lift.py`, a replay with econ_counter's
  `spice()`; as recorded / every price x1.25 / every price x0.75):

  | lift | G2 | G3 | G4 | G5 |
  |---|---|---|---|---|
  | 0 | 610 / 500 / 610 | 449 / 449 / 465 | 401 / 395 / 401 | 330 / 135* / 440 |
  | 0.65 | 610 / 517 / 610 | 465 / 465 / 465 | 401 / 395 / 301* | 330 / 135* / 612 |
  | 0.75 | 610 / 517 / 610 | 465 / 465 / 465 | 401 / 395 / 301* | 485 / 135* / 612 |
  | 0.80 | 610 / 517 / 610 | 465 / 465 / 465 | **301*** / 395 / 301* | **502** / 135* / 612 |
  | 0.90 | 610 / 517 / 610 | 465 / 465 / 465 | 301* / 395 / 301* | 502 / 455 / 612 |

  \* one store: the stylised rule holds out for a better store and never fills slot 2 (counterplays.md, spec item 3).
  - 0.75 is never below 0 as recorded. 0.80 adds +17 in G5 but falls to one store in G4 as recorded.
  - So 0.80 is safe only if A3 ("slot 2 never empty") really works in spice. Keep 0.75, with 0.80 as the between-round
    switch (counterplays.md item 10).
- **Caveat:** at seq 15 the winner Moto 2 bids about 1.01-1.04x the standing bid at 47-69 ms. In G4 it went to
  81,795 = 0.82 of its cash.
  - **guess:** it would re-snipe a 63,550 standing bid, so the lift's +155 customers are an upper bound.
  - Andrei (78-83k) and Moto 1 (79.6k) bid 0.78-0.83 of their cash visibly, above any lift up to 0.80.

### 5.6 Scrim #1 (G4) beside G5: what is stable

| | G4 (24 stores, 12 houses) | G5 (26 stores, 13 houses) | trial G2 / G3 (40 / 20) |
|---|---|---|---|
| demand model exact | 12,499 / 12,500 | 16,496 / 16,500 | 21,999 / 23,498 of 22,000 / 23,500 |
| room's cash spent at the sale | 43.5 % | 71.6 % | 53.7 % / 67.1 % |
| two-zone stores, price range | 30.7-85.5k (5 of 6 at 64-86k) | 44.5-83.1k | 13-79k |
| a 43.3k bid wins (two-zone) | 1 of 6 | 0 of 8 | 7 of 15 |
| unsold stores | 5 (single-zone, 85-203 customers) | 1 (single-zone, 135) | 4 / 0 |
| first-price overpay over the runner-up | 26 % of money paid | 37 % | - |
| margin per ex-ante customer-tick (median) | 11.04 | 9.43 | 11.0 / 11.6 |
| margin of all stores / all bids | 36.9x | 23.6x | 28.4x / 27.0x |
| score ~ customers R2 | 0.48 | 0.56 | 0.80 / 0.77 |
| winner won by | efficiency (1 store, 19.17 per unit) | efficiency (11.48 per customer-tick) | customers (store quality) |
| recorded price / static monopoly | 79 % | 81 % | 81-88 % |
| climber 15 % (spice) vs recorded, total | +16.1 % | +10.8 % | +14.8 / +15.9 % |
| best cost per sold unit over cheapest | +0.74 (Andrei 2) | +0.59 (decoy) | +2.0-2.4 |
| corr(cash after the sale, early fill) | -0.47 | -0.74 | -0.44 / -0.53 |
| stylised spice: now / lift 0.75 / + cheap partner | 401 / 401 / 499 | 330 / 485 / 485 | 610, 449 / 610, 465 / 610, 465 |

Stable across both scrims and the trial:
- the engine;
- the pricing shape (room at about 80 % of monopoly, the climber wins 11-16 %);
- the opening rule (short first contracts, never spend to 0);
- unsold or one-bidder single-zone leftovers at the end;
- the lift being never worse than now as recorded.

Different in the scrims:
- two-zone stores are never cheap late;
- execution (supply cost, opening, price discipline) separates the top houses as much as store quality.

**guess:** every 2-store map so far had exactly houses x 2 stores, so the store count does not decide the late
regime. What does is how much cash the houses still holding a free slot keep for the second half of the sale: 41k
median in the trial (late two-zone stores at 13-37k), 69.6k here (44.5-62.9k). Rich waiters (Team A v2, ph0en1x's
benchmark, Moto 2) remove the late discount.

## 6. Spice improvements (not implemented here; owners noted)

Ranked by expected effect x confidence. One customer is worth ~4.5k of score here (OLS, section 5.4); a contested
two-zone store against the single-zone fallback is ~150 customers, ~0.7M.

### 1. Clock-step-aware snipe timing (`bot/internal/live/clock.go`, the driver's wake; card #137 owns it)

**Evidence (MEASURED, section 3):**
- On this host, ticks arrive every 1,905 ms but are stamped 2,001 ms apart, with a 480 ms / 3,530 ms gap pair every
  15-16 ticks (33 times in 500 ticks).
- Round-OPEN receipt offsets run -390 / -880 / -1,360 ms and then repeat: the clock steps back in every third round.
- The organizers' trial server.log shows the same signature (G1 10, G2 15, G3 30 gap pairs) with no recorder
  involved.

**MODELLED** (`arena/trial/scout2_shot.py <scout log> 265`; recorder clock = the player's clock): spice's `Offset()`
(median of the last 15 round-open samples) lands a shot aimed 265 ms before the end:
- this game: surely late in 3 rounds, maybe late in 8, > 600 ms early in 7, out of 26;
- S1: 6 / 2 / 8 of 24.

"This round's open + drift" gives 2 / 2 / 8, and its late shots are r1-r2, before any drift is known. A late shot
is refused (ROUND_EXPIRED). An early one is visible to the answerers (Andrei ~200 ms, Diana 2 ~390 ms) and to Moto
2's +800.

**Change (#137's scope):**
- Per round, use the offset = this round's OPEN sample + drift x elapsed time. Take the drift from consecutive
  non-step OPENs.
- Drop the samples taken before a detected step (a drop > 500 ms).
- Widen the lead when the recent OPENs spread over > 300 ms or a step is due.
- Count ROUND_EXPIRED misses separately from accepted bids. Today any accepted bid resets `snipeMisses`.

**Expected effect:** shots inside the hidden window rise from ~1/3-1/2 to >= 2/3 (all non-step rounds). Each lost
contested top store costs ~0.7M.

**Confidence:** high on this host (2 games); medium-high for Sunday (the organizers' logs show the same signature).

**Confirm:**
- a Go test with a fake server clock (+4.5 % rate, a 1.2-1.5 s step back every 30-33 s) that replays this game's
  26 OPEN / CLOSED times: landing error within +-50 ms in non-step rounds, and never after `endsAt`;
- then `snipe_expired` = 0 in a live scrim.
- The league sim cannot show this: its `--clock-skew` is a constant per house.

### 2. `topLiftFrac` 0.75 (#135, submitted for review; `bot/internal/spice/params.go` `TopLiftFrac`, `topLift` in auction)

**Evidence (MODELLED, `arena/trial/scout2_lift.py`, section 5.5):**
- The stylised spice goes from 330 to 485 customers on this game. It wins seq 15 (Duneshade Outfitter, q320) at
  63,550 over a visible 57,772, and seq 24 (q165) at 23,450.
- Never below now as recorded in G2 / G3 / G4 (610 / 465 / 401).
- 0.80 adds +17 here but falls to one store in G4.

**Expected effect:** +155 customers, ~+0.6-0.7M, in rooms like S2; 0 to +16 in the trial rooms. This is an **upper
bound**: the seq-15 winner, Moto 2, re-snipes at +800 up to 0.59-0.82 x its cash, so that win may not hold.

**Confidence:** medium (strengthened from S1, where it changed nothing).

**Confirm:** #135's paired league runs plus `--suite trial-scrim` (t24 + t26), 16 seeds, the same seeds per variant,
reported as the paired total-score difference with a CI. Include a Moto-2-like "+800" seat (item 4).

### 3. Slot 2 never empty (#135 item 2)

**Evidence (MEASURED):**
- Falcon Exchange (q135) closed with 0 bidders; only Moto 1 had a free slot.
- S1 left 5 single-zone stores unsold (85-203 customers).
- The stylised spice ends with ONE store whenever the room bids x1.25 (G5) or x0.75 (G4) (section 5.5).
- Spice already bids the minimum when no rival has a free slot (`bidCap`, `v.ri.slots == 0`). The gap is the
  "holding out for a better store" path.

**Expected effect:** ~135 customers for 1 coin, ~+0.5-0.6M, whenever it applies. It applied in both scrims.

**Confidence:** medium-high.

**Confirm:**
- #135's runs on `trial-t26`;
- a unit test: holding one store, last round, no standing bid -> spice bids.

### 4. A scrim-field zoo, so 2, 3, 5 and 6 can be measured (zoo cards; this card touches no zoo code)

**Evidence:** `profiles-scout2.json` `across_games` lists the stable parameters. The zoo (#132 `trialfield`) has the
trial field but none of the scrim winners' code. Missing:
- teamA-v2: Regular's supply and pricing, plus 200-260 ms single bids from 0.6 of the sale at 0.63-0.71 x cash;
- andrei: the round-start ladder answering ~80 % in ~200 ms, the rolling 50-tick list ladder with cancel at
  EndTick-1, and the 34 -> 39 price path;
- moto2: "+800 over the high" at 50-550 ms, 20-tick +3 contracts, never cancels;
- an update of `ra7van-v2`: value-based budget up to ~0.56 x cash, bidding from ~20 % of the sale, tick-0 ladder 6-11
  ticks;
- ph0en1x id 8 / id 7 (in `trialfield`) as the Sunday threats.

**Expected effect:** none by itself. It makes the A/Bs above measurable against the field that actually played.

**Confidence:** high that it is needed.

**Confirm:** a `scrimfield` room (the S2 lineup with spice in one seat) on `trial-t26` reproduces the host's order
roughly: Spearman >= 0.6 between the zoo seats' mean rank over 16 seeds and the S2 ranks.

### 5. Hidden-window target against the late snipers (`HiddenTargetMs` 175, `SnipeTailLead`), only after #137

**Evidence:**
- 7 of 25 rounds were won by bids <= 300 ms before the end (S1: 1 of 19).
- Moto 2 read a high visible ~275 ms before the end and bid +800 at 48 ms. Diana v2 sends single bids at 200-260 ms.
- A spice shot accepted before the last broadcast that Moto 2 reads is visible to it.

**Expected effect:** unknown. At most, the rounds where spice is visible to Moto 2 and under its cap.

**Confidence:** low. It is one draw, it depends on the phase of the 250 ms broadcasts, and a lower target raises the
ROUND_EXPIRED risk until #137 lands.

**Confirm:**
- once #137 is in: league with the moto2 imitation, `hiddenTargetMs` 175 / 120 / 90; metric = rounds lost to a later
  +800, plus expired shots;
- then the sawtooth fake-server test of item 1 at the chosen target.

### 6. Supply cost per sold unit (`busyPremium`, `maxPremium`, `premSwitch` #101, `freedSlotRenew`)

**Evidence (MEASURED, section 5.3):**
- The best real bots paid cheapest + 0.74 / 0.98 per sold unit (Andrei 2 / 3: rolling 50-tick contracts at list on
  the cheapest drills, cancelled at EndTick-1); the decoy paid +0.59.
- The winner paid +1.73. A fixed +3 premium (Moto 2, ph0en1x) paid 23.8-24.5.
- Activation on the cheapest drills: 88-93 % at list, 92-93 % at +1, 95-96 % at +2.
- Scrim #1: spice in the analogue room paid 21.52 against Andrei 3's 19.17 (scout1.md section 6.3).

**Expected effect:** each -1 per sold unit is ~+150-180k per house-game (~150-180k units sold = revenue / mean
price). +0.1-0.35M if spice runs 1-2 above the best.

**Confidence:** medium-low: spice's own cost on t26 is not measured.

**Confirm:** league on `trial-t26` in the scrim-field room. Metric: spice cost per sold unit minus the cheapest drill
<= 1.0. Compare `freedSlotRenew` on / off and `premSwitch` on / off; then total score.

### 7. Checked, no change

- **Pricing.**
  - The room sat at 81 % of the static monopoly price.
  - Spice's climber (15 % under the zone until rating 5, then +4 %) gains +10.8 % in total over the recorded prices;
    the best hindsight two-phase price per store gains +7.9 % (median), about the same as the climber's +7.8 %.
  - Diana is within 2.3 % of the best policy. Keep `maxUndercut` 0.15.
  - Do not copy Diana's raise at tick 499 (-0.4k per store).
- **Opening.**
  - corr(cash after the sale, fill in ticks 1-10) = -0.74.
  - Spice's desperate cap keeps max(free - working capital, free / 2) (`bidCap`), so Wildcard 1's zero-cash opening
    cannot happen. Keep `minCashDur` 5 and `workingCapitalTicks` 3.
- **Dominant-store rule.** top / 3rd is 1.02-1.05 on both scrim maps: keep it keyed on a ratio >= 1.2.
- **Late bargains.**
  - Spice v2's alternative pricing (`v2Worth`) counts as guaranteed leftovers only the stores beyond the rivals'
    free slots (`g = left - 1 - F`).
  - With 26 stores for 26 rival slots it expects none, which matches the data (late two-zone median 58.8k).
  - The stylised replay's base cap (0.50) is what misses them, not spice v2's model.
- **Valuation.**
  - Ex post, store margin is ~9.5-11 x qA x T.
  - Once qA is in, a second zone adds nothing (-52k, se 270k), and neither does the shelf.
  - Cheap check: the rank correlation between spice's store value at the sale and the 25 stores' ex-post margins, from
    a league dump on `trial-t26`.

## 7. Engine and tool notes

- **Bids:** bids are ordered by ID (the acceptance order, card #134). `TIMESTAMP` can be out of order under
  contention. Seven accepted bids were overtaken within one 250 ms push and never reached a player.
- **Refused bids** (db / server.log only): 15 BID_TOO_LOW, 1 ROUND_EXPIRED (Andrei 3), 1 INSUFFICIENT_FUNDS (Wildcard
  1).
- **Tick-0 price formula:** #134's "3 x ceil(R)" for Team A fits the first four games but gives 204 here. ceil(3R)+1
  fits all five (198 / 189 / 207 / 210 / 205); `tests/test_crossgame.py` pins it.
- **New tools in `arena/trial/`:**
  - `crossgame.py`: fingerprints across exports (tested in `tests/test_crossgame.py`);
  - `scout2_econ.py`: margin, overpay, unsold stores, price windows, cost per unit, contracts past T;
  - `scout2_lift.py`: the lift replay; needs #129's `econ_*.py`, which are on main;
  - `scout2_clock.py`, `scout2_shot.py`, `scout2_ticks.py`: the clock analyses of section 3, scratch quality and
    kept for reproducibility.
  - All are stdlib only; run them with `python3 -I`.

## Files

- `team/reports/trial/scout2.md` (this report), `profiles-scout2.json` (imitation parameters plus `across_games`)
- `team/reports/trial/scout2-profile.{txt,json}` and `scout2-families.json` (profile.py, `--check` OK)
- `team/reports/trial/scout2-crossgame.{txt,json}` and `scout2-crossgame-families.json` (the seat -> family map for
  all five exports)
- `bot/maps/trial/t26.{json,zip,config.json}`; `bot/internal/mapgen/trial.go` and `trial_test.go` (`trial-t26`,
  suite `trial-scrim`)
- `arena/trial/crossgame.py`, `scout2_econ.py`, `scout2_lift.py`, `scout2_clock.py`, `scout2_shot.py`,
  `scout2_ticks.py`; `tests/test_crossgame.py`
