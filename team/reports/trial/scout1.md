# Scouting #1: "Game 4 - Standard 24" on a rival-hosted server (card #134)

Sources:
- the host's admin export `20261205-212944-game12-Game-4-Standard-24`: game 12, competitionLabel "Trial run 2", map 8
  "T Twenty-Four", 12 houses (11 active), 500 ticks × 2 s, 10 s rounds, max 2 stores, start 100,000;
- our player-view recording `arena/house-logs/house-20261205-211243.jsonl` from the seat "Yolooo 1", which ran our
  decoy, not spice.

The host was another team, so every name in the data is a label, not a fact. One game is one draw: houses were probably
sandbagging (we were). Labels used below: MEASURED = counted in the export; MODELLED = replayed with a model;
guess = an inference.

## TL;DR

1. **The host's server clock runs 4.5 % fast and is stepped back ~1.4 s about every 31 s** (MEASURED).
   - The organizers' own trial server logs show the same step signature (10/15/30 steps in G1/G2/G3).
   - Spice estimates the server clock as the median of the last 15 round openings. Replayed on this game's openings,
     spice's sealed late bid (aimed ~210-265 ms before the end):
     - lands after the end (ROUND_EXPIRED) in 7 of 23 rounds;
     - lands ~0.65 s early (visible) or ~0.65 s late in another 8, depending on when the step falls.
   - `snipeFailsafeN` never fires: every accepted bid resets the miss count.
   - This is the biggest risk found. Fix in `bot/internal/live/clock.go` (§6, item 1).
2. **Families**:
   - three new ones: **andrei** (3 seats; Andrei 3 won), **moto** (2 different bots) and **ioan** (= trial Team D);
   - one changed: **Diana now runs trial "Regular"'s code**, and "Wildcard 2" is a Diana 1 clone;
   - **"ph0en1x" (EduardNita 1) is a decoy**: a constant price of 28, 100 % stockouts, nothing like the trial
     ph0en1x bot.
   - Andrei is not spice, and matches no zoo bot we have. Our teammate andrei was idle during the game and has not
     answered (§2.1).
3. **Andrei 3 won with ONE store (3.22M) on supply cost and a soft zone, not store count** (MEASURED):
   - **Store:** median quality (398 customers/tick at equal share), but it served 524 (1.32×): its duopoly
     neighbour priced 17 % over the zone, and two dead decoy stores sat in its other zone.
   - **Supply:** the lowest cost per sold unit of the room, 19.17 against Diana 1's 22.95. At Andrei's unit cost,
     Diana 1 would have scored ~4.0M.
4. **The #129 rule "late top stores cost half" fails here**: the two last 2-zone stores went for 85.5k and 65.8k,
   because two houses saved their cash for them.
   - Spice's 43.3k store-1 cap would have won 1 of the 4 early 2-zone stores and 0 of the 2 late ones.
   - Five late 1-zone stores went unsold, among them a 610-shelf store with qA 203: a second store for 1 coin.
5. **The cheapest drill binds here**, unlike the trial (MEASURED):
   - cheap capacity is 2,146 units/tick (drills 18 + 20) against 2,776 sold per tick;
   - drill 18 was 97 % used, filled by Andrei's rolling 50-tick ladder at list and Moto 2's +3 premium.
   - In a t24 analogue room, spice paid 21.5 per sold unit, against Andrei 3's real 19.2.
6. **What our scout gets right**:
   - exact: standings, owners and ratings every tick, auction winners and prices, contract spend per tick
     (2,529/2,535 ticks).
   - **What it gets wrong:**
     - ladder timings: off by a median +0.53 s, up to ±1.4 s, because of the clock above;
     - the "buys" count (it counts buy ticks, not contracts);
     - refunds: 3× undercounted;
     - drill matches: 87 % wrong;
     - game length: never stated.
   - Five fixes were sent to yolooo332/scout (§3).
7. Map `trial-t24` (bot/maps/trial/t24.*) comes from the same generator as t40a/t40c at 24 stores. Its drill ladder
   is steeper at the bottom (18, 20, then 23), so the cheap tier covers only 36 % of demand.

---

## 1. Results

| # | house | display | score | stores (price) | family |
|---|---|---|---|---|---|
| 1 | Andrei 3 | | 3,224,146 | 1: Ginger TP 2z (85,459, r23) | andrei |
| 2 | Diana 1 | | 3,070,902 | 2: Juniper 2z (66,343), 1z (12,136) | teamA-v2 (diana_v2) |
| 3 | Moto 2 | | 2,406,070 | 2: Smuggler 2z (81,795), 1z (3,658) | moto (late raiser) |
| 4 | Wildcard 2 | | 2,363,072 | 2: 1z (10,004), Malachite 2z (65,815, r24) | teamA-v2 (diana_v2 clone) |
| 5 | Moto 1 | | 1,837,689 | 2: Sandfire 2z (64,351), 1z (2,917) | moto (jumper) |
| 6 | Diana 2 | | 1,727,770 | 2: 1z (8,556), 1z (2,824) | teamA-v2 (regular_v2) |
| 7 | Andrei 1 | | 1,710,990 | 1: Nomad Bazaar 2z (30,732) | andrei |
| 8 | ioan 1 | | 1,362,655 | 2: 1z (7,068), 1z (3,930) | teamD |
| 9 | Yolooo 1 | | 1,183,226 | 2: 1z (6,000), 1z (6,000) | our decoy |
| 10 | Andrei 2 | | 847,148 | 1: Highdune 1z (55,888, r1) | andrei |
| 11 | EduardNita 1 | ph0en1x | 200,404 | 2: 1z (4,401), 1z (4,009) | ph0en1x-decoy |
| 12 | Wildcard 1 | | 100,000 (DNS) | 0 | never connected |

- All six 2-zone owners finished in the top 7, and the top 4 bought four of the six 2-zone stores.
- Andrei 1 and Andrei 3 held a single store all game.
- 24 rounds, 19 sold. The 5 unsold were all 1-zone, in rounds 17 and 19-22, including "Pilgrim Spice Vault"
  (shelf 610, qA 203).

## 2. Families (profile.py `--check` OK; per-seat data in `scout1-profile.txt` / `.json`, imitation parameters in `profiles-scout1.json`)

`python3 -I arena/trial/profile.py <export> --check --family-file team/reports/trial/families-scout1.json --json team/reports/trial/scout1-profile.json`

### 2.1 andrei (Andrei 1/2/3, host ids 9-11): NEW. Self-escalating ladders, then a cheap-drill squatter

**Auction**
- All seats fire at round open (+50-650 ms):
  - Andrei 2 and 3 open at 50, add +50 while the high is tiny, then raise ×1.5, decaying to ×1.3-1.4, until a cap;
  - Andrei 1 opens at X = 3.2-4.7k and raises by max(X, a random 10-45 % of the high).
- It answers an outbid in 80-570 ms (Andrei 1's median 185 ms), even 175 ms before the end (r8).
- **No sibling coordination.** The seats outbid each other:
  - r1: Andrei 2 paid 55,888 for a 1-zone store (qA 148) after 11 alternating bids with Andrei 3 in 3.3 s;
  - r23 and r24 were laddered the same way.
- **Targets:** every store with qA ≥ ~250 (all five, all 2-zone), plus r1 for seats 2 and 3.
  - The caps are ~0.80-0.86 of cash on the top stores (Andrei 1: 80,749 in r8; Andrei 3: 85,459 = 0.85 in r23),
    ~0.55 in r1.
  - It ignores everything else, even with no store: Andrei 3 held 0 stores until round 23 of 24 (DNQ risk).

**Supply**
- At tick 0, six equal contracts on the cheapest drill at list, worth ~2/3 of the cash left (durations 5 / 11 / 14).
- Then ~1 new 50-tick contract per tick per store, at list, qty 9-15 (Andrei 3: 568 contracts).
- Each contract is cancelled at EndTick−1 (0.96-1.00), and the last ones end at T+1.
- Net effect: a rolling ladder of ~45-50 overlapping small contracts that holds a slice of the 18-coin drill. 74-90 %
  of its units came from it (drill 18 was 97 % used).
- Cost per sold unit: 18.74 / 19.17 / 19.67 (Andrei 2 / 3 / 1), the three best of the room.

**Pricing**
- 73 at tick 0, which is ⌈1.05 R⌉ (R = 69.43).
- After that, a time schedule shared by all seats: the same path on stores in different zones. It starts at 34
  (1.9 × cheapest) from tick ~25, then adds +1 about every 95 ticks, each time with a one-tick probe back down
  (35 at ~100, 36 at ~200, 37 at ~290, 38 at ~385, 39 at ~475).
- 5.6-7 price changes per 100 ticks, 1.01-1.09 × zone peers.
- The player view cannot see this: the market event shows only our own stores.

**API:** contract submits 102-127 ms after the tick.

**Identity (evidence, no conclusion forced):**
- **Not spice:**
  - no tick-0 2-tick penalty probe (`tick0PenProbe`);
  - no single sealed bid ~175-265 ms before the end: it ladders from round open;
  - spice's store-1 cap is 0.50 of cash, not 0.80-0.86.
  - The shared traits (contracts ending at T+1, cancel at EndTick−1) are generic: trial Diana did both.
- **Not a zoo bot we have:**
  - rusher opens at 0.6 × ceiling and steps +6 %;
  - vanilla-*, gta67, covaliu and ra7van don't match either.
- **Our teammate andrei:**
  - `lab who`: last seen 1h23m before this report;
  - his agents were last active 7 h (strat-scope) and 28 h (maps) earlier, so none was active during the game
    (21:29-21:50);
  - the scouting README lists Yolooo 1 as our only seat;
  - lab msg #393 (yes/no) is unanswered.
  - **guess:** another team. Ask andrei to confirm.

**Most exploitable:**
- Its ladders end 4-8 s before the end, and only a visible outbid gets an answer, so a hidden last bid above its
  cap wins.
- It never bids on qA < 250 stores, which leaves the late leftovers cheap or free.

### 2.2 teamA-v2: Diana 1, Diana 2 and Wildcard 2. CHANGED: Diana now runs trial "Regular"'s code

**Shared by all three seats:**
- tick-0 price 3⌈R⌉ = 210, trial Regular's rule (it explains Regular's 198/189/207 exactly). Trial Diana used
  1,000,000;
- contracts trimmed to end exactly at T (trial Diana ended at T+1);
- cancel at EndTick−1 (0.99-1.00);
- contract latency ~250 ms (trial Diana 107-175 ms, Regular 251-331 ms).

**Price path:**
- 210 at tick 0 and ~50 at tick 1, then an undercut to 28-29 (1.55 × cheapest) from tick ~20 to ~150;
- then a steady ramp to 44 by ticks 400-420 (53 on the last tick: no effect).
- Rating 5 at ticks 273-416.

**Diana 1 = Wildcard 2 (diana_v2):**
- the same contracts: two 6-tick contracts at tick 0 and two 3-tick ones on dearer drills at tick 1;
- drill rank 3 (23) the most used: 133 / 135 contracts, cost per unit 22.95 / 22.75;
- 241 / 236 cancels.
- Auction: one bid per round, 1.0-1.6 s before the end, at ×1.12-1.15 over the high; never answers an outbid.
- Caps: 66 % (Diana 1) and 88 % (Wildcard 2, which waited for the last two 2-zone stores with 90k).

**Diana 2 (regular_v2):**
- raises ×1.03, 0.3-2.5 s before the end, and answers 1/3 of outbids (median 464 ms);
- at tick 0, long 30- and 25-tick contracts (q75 / q67).

**Trial comparison:**
- the second-store rule "balance − 12,000" and the 1,000,000 shield are gone;
- Diana went from 6th-12th in the trial (0.46-1.97M) to 2nd here.
- **guess:** Wildcard 2 is Team A on a second account. Its 250 ms reaction equals Diana's, and the scout already
  sees this (§3).

**Most exploitable:**
- Visible single bids 1.0-1.6 s before the end, never re-raised: a later +1 wins.
- It buys at the 23 drill, so it never competes for the cheap drills.

### 2.3 moto (Moto 1, Moto 2): NEW. Two different bots under one name

**Moto 2 (late raiser):**
- **Auction:**
  - first bid ~2-3 s before the end with small raises (+800, ×1.05);
  - it answers a late outbid with +1.3 %, up to 0.82 of cash.
  - r8 looks like a −69 ms snipe over Andrei 1's −175 ms bid, but that is a **clock artifact**. We received Andrei
    1's bid 1,447 ms (our clock) before endsAt, and the round closed 1,622 ms later on our clock, 419 ms later on the
    server's. So the server clock stepped back ~1.2-1.4 s between the two bids, and Moto 2 answered ~1.4 s of real
    time after Andrei 1.
- **Supply:** 20-tick contracts only (916/961), +2/+3 premium on the two cheapest drills, never cancels; overflow
  12,612 units (6.2 %); cost per sold unit 24.55, the worst of the room.
- **Pricing:** 1.17 × zone peers. Its 2-zone store stayed at rating ~3 and lost the shared zone to Andrei 3 (166 vs
  251 units/tick).
- **API:** latency 409 ms.

**Moto 1 (jumper):**
- **Auction:** one jump bid per round. In r2, 64,351 = 3.95 × the high (0.64 of cash), 1.37 s before the end.
- **Supply:** 6-tick contracts plus 50-tick ones, drill rank 2.
- **Pricing:** tick-0 price 66 / 70, then 35 changes per 100 ticks at 1.08 × peers; ratings 2.4-3.6.
- **API:** 95 ms. It probed `GET /admin/supplier-links` (403).

**Most exploitable:** Moto 2 overprices in shared zones, so a store priced at the zone average takes the zone.

### 2.4 teamD (ioan 1, host id 5): the trial's Team D, with a different auction timing

**Same as the trial:**
- a 1,000,000 shield until stocked; nothing at tick 0;
- at tick 1, a 50-tick q96 plus a 6-tick q5 contract on ONE store;
- 50-tick contracts at list, qty ~7, drill rank 2, cancelled at end−1, trimmed to T;
- deterministic bid amounts (1,506 on both 340-shelf stores).

**Different:**
- one bid per round at a fixed ~5.3 s after the round opens (4.1-5.2 s before the end), on 13 rounds, never
  re-raised (0 of 11 outbids answered); max 44 % of cash;
- its second store was starved: stockouts on 51 % of ticks, ratings 1.8-2.5.

**API:** latency 72 ms.

**Most exploitable:** its bid lands mid-round and is never raised.

### 2.5 ph0en1x-decoy (EduardNita 1, display "ph0en1x"): a deliberate sandbag

- Constant price 28, never changed.
- Every 15 ticks, exactly 4 contracts (q8, 15-tick, drills 1-2): 16 units/tick per store against ~60-90 demanded.
- Stockouts on 100 % of ticks, fill 0.43, rating 3.0 → 0.6-0.8.
- Bids ~4-4.5k at round open on small stores, cap 9 % of cash.

**Trial comparison:**
- the trial ph0en1x priced ⌈R⌉ at tick 0, then ~2 × cheapest with 12-47 changes per 100 ticks;
- it filled ≥ 0.98, and bid 70,400 ~200 ms before the end;
- none of it shows here. Treat the trial profile as the real ph0en1x.

**Side effect:** its two dead stores gave their customers away in Mirage Dunes. That is half of Andrei 3's 1.32×.

### 2.6 Others

- **Yolooo 1 (our decoy, not spice):**
  - price 31 all game; two 340-shelf stores for 6,000 each;
  - rating 5 by tick ~420, fill 0.97, ~102 units/tick per store, cost per sold unit 20.32.
- **Wildcard 1:** never connected (DNS).

## 3. Host truth vs our scout (player view)

Tool: `python3 -I arena/trial/scout_vs_host.py <export dir> <scout jsonl> [--json out.json]`, tests in
`tests/test_scout_vs_host.py`. It re-derives each scoutreport claim from the raw log with scoutreport's own rules.

The Library copy (`scrim-2026-12-05-g1/report.md`) was rendered from an incomplete log:
- it shows start cash 0, auction poll 0 ms and "shelf 0", and its span is 2,264 s against 2,502 s;
- the current scoutreport run on the full log fixes all three. The figures below use the full log.

| claim | truth | scout error | verdict |
|---|---|---|---|
| final score / balance / revenue, DNS | results.json | 12/12 exact | exact |
| houses in the room | 12 | +2 phantom rows (Ra7van 1/2: registered, never played) | minor bug |
| owners and ratings per tick | stores_by_tick, results | owners 0 / 11,976 wrong; final ratings identical. The host's own per-tick CSV repeats tick labels: the scout's series is cleaner | exact |
| "rating collapse" flag (EduardNita 1) | min 0.596 / 0.571, final 0.778 | same | correct |
| auction winners and prices | auction_rounds | 19/19 and 19/19; the 5 unsold rounds too | exact |
| bid ladders | 99 accepted bids | 94/99 seen (2 only via CLOSED). The 5 missed were overtaken in 1-185 ms (3 by an Andrei sibling). The 13 refusals are invisible | 95 % |
| "s before end" per lead | bid stamp vs END_TIME | scout − true: median **+529 ms**, p10-p90 −53..+1,143, range ±1.4 s, MAE 590 ms. Moto 1's r2 jump is shown "@0.3 s", really 1.37 s | **wrong** |
| same, corrected per round from the opening event | | MAE 200 ms, median +72 | fix available |
| contract spend per tick (Δrevenue − Δbalance) | contracts | **2,529 / 2,535 ticks exact**, net totals exact (30.11M). The 6 misses are one reconnect (tick 376) | exact |
| number of buys | 3,248 contracts in 2,043 buy ticks | reports 2,023 "buys" | counts ticks |
| gross contract spend | 31.37M | 30.63M (−2.4 %) | biased low |
| refunds | 1,614 cancels, 1.26M | 509 refund ticks, 522k. 645 ticks hide a refund inside a buy. Andrei 3: 107 / 89k vs 536 / 250k | **3× low** |
| drill "matches" | contracts | 161 printed: 21 right, 140 wrong | drop |
| game length / duration cap | cap 50 ⇒ T 500 | the refusal "…limit of 50 ticks" is in the log, but the 32-character sanitizer cuts it first | bug |
| shelf of owned stores | world.json | right on the raw log. `zonesFromRounds` skips Shelf when zones are known (latent "shelf 0") | latent bug |

**The clock behind the timing error**
- Our receipt time minus the server's tick-log time: median −742 ms, range −1,499..+133.
- 32 sawtooth resets in 500 ticks.
- Tick spacing: 2,000 ms on the server's clock, 1,911 ms on ours.

**What the player view cannot see:**
- rivals' prices, stock and per-store sales; a 2-store house's split between its stores;
- per contract: qty, duration, drill, premium (37 % of contracts here carried +1..+6);
- cancels (only the net refund in a tick shows);
- refused bids, and bids overtaken within one poll;
- exact bid times;
- the server clock (except `endsAtEpochMs`) and the playing ticks (except via the duration-cap refusal).

**What it could infer better (measured here):**
1. Bid timing with the per-round skew taken from the opening event: MAE 590 → 200 ms.
2. Game length, by parsing the duration-cap refusal before sanitizing.
3. Per-house reaction latency from a burst of `/leaderboard` polls at +50..700 ms after each tick.
   - Even today's single poll per tick ranks houses like the server log (corr −0.87).
   - Wildcard 2's 250 ms matches Diana's: a family fingerprint.
4. Margins: revenue − net spend is exact per tick. Lead with it.
5. Contract shape: the arithmetic is ambiguous (median 21 drill/qty/duration candidates per clean lump).
   - A labelled "q/tick × cap at the cheapest dividing drill" hypothesis is right 86 % of the time where it applies.
6. A rival's sale price: revenue ÷ (net spend ÷ cheapest list) runs 4-27 % low. It is only a lower bound, good for
   houses that buy at list on one store.

**Sent to yolooo332/scout** (lab msg, prioritized):
1. per-round skew correction plus "at close" labels;
2. parse the duration cap before sanitizing;
3. relabel the supply section ("buy ticks", "net refunds (lower bound)") and drop the drill matches;
4. a `/leaderboard` burst after each tick in the recorder;
5. hygiene: phantom houses, the `zonesFromRounds` shelf, the reconnect replay tick, a footer listing the blind spots.

## 4. Map: `trial-t24` (bot/maps/trial/t24.json + .zip + .config.json; mapgen entry `trial-t24`, tag `trial24`)

| | t24 (this game) | t40a (trial G2) | t40c (trial G3) |
|---|---|---|---|
| zones / population | 8 / 3,950 (340-610) | 12 / 6,260 (350-760) | 12 / 6,320 (360-700) |
| stores (per zone) | 24 (3.75) | 40 (4.08) | 40 (3.92) |
| 1-zone / 2-zone / 3-zone | 18 / 6 / 0 (25 % 2-zone) | 31 / 9 / 0 (23 %) | 33 / 7 / 0 (18 %) |
| people per store | 165 | 156 | 158 |
| drills | 18, 20, 23, 24, 25, 26, 26 | 18, 18, 21, 21, 22, 22, 24 | 19, 20, 21, 23, 25, 26, 26 |
| capacity / (1.5 × population) | 1.25 | 1.25 | 1.25 |
| cheap tier (≤ cheapest + 2) / demand | **0.36** | 0.34 | 0.51 |
| qA top 5 | 301, 296, 296, 290, 252 | 328, 322, 288, 255, 237 | 392, 318, 285, 232, 232 |
| qA top / median | **2.04** | 2.43 | 2.61 |
| stores with qA ≥ 1.6 × median | 5 | 6 | 3 |

**The same generator:**
- capacity is exactly 1.25 × demand on all three maps;
- 3.75-4.1 stores per zone, ~160 people per store, no 3-zone stores.

**What differs at 12 houses:**
- the cheap tier is thin, and the next drill is +5 (23), so the cheap drills are contested;
- the top is flatter: five near-equal 2-zone stores for 12 houses, against one dominant store on t40c.

The config records 500 ticks, 2 s ticks, 10 s rounds, max 2 stores and default demand and rating parameters (they
match the engine's demand replay).

## 5. Economics (the #129 scripts, unchanged: `arena/trial/econ_*.py` from card/129)

**The engine is the repo engine:** the closed-loop demand replay is exact on 12,499 / 12,500 rows.

### 5.1 Store value ex post vs price

**Gross over price:**
- 2-zone stores: 17.9-53× (Moto 1's 64k Sandfire is the worst at 17.9×);
- 1-zone stores: 64-302×, except Andrei 2's 55.9k 1-zone store (14.3×);
- EduardNita's dead stores: 12×.

**Prices:**
- winning bids: mean 27.5k, median 8.6k, max 85.5k;
- the room spent 43.5 % of its cash at the auction; all stores together returned 36.9× all bids.

**Price per ex-ante customer (bid ÷ qA), by quarter of the sale:**

| quarter | median | median price | note |
|---|---|---|---|
| Q1 | 153 | 34.0k | |
| Q2 | 63 | 9.3k | |
| Q3 | 28 | 3.9k | 5 unsold |
| Q4 | 258 | 75.6k | the last two 2-zone stores |

**What a fixed cap wins:**
- **2-zone stores:** caps of 43.3k / 52k / 60k / 65k / 71k win 1 / 1 / 1 / 2 / 3 of the 4 early ones and
  0 / 0 / 0 / 0 / 1 of the 2 late ones;
- **1-zone stores:** 43.3k wins 12 of 13.

**MODELLED, hindsight best pair:**
- a 2-zone store plus the unsold Pilgrim vault for ~1 coin: 499-504 customers;
- the winner had 398.

### 5.2 Profit drivers

- **Score vs quality:** score ~ quality has R² 0.48 (trial 0.77-0.80). Correlation of score with bids: +0.86.
- **Variance of ln gross:**
  - quality 64 %;
  - units per customer 35 % (rating, stockouts, zone share);
  - margin 1 %.
- **1 sd effects** (OLS on all three, R² 0.999):
  - quality: +572k;
  - margin: +407k;
  - units per customer: +602k.
- **Profit per customer-tick**, best first:

  | house | profit per customer-tick |
  |---|---|
  | Andrei 3 | 16.1 |
  | Andrei 1 | 11.4 |
  | Diana 2 | 11.4 |
  | Diana 1 | 10.7 |
  | Yolooo 1 | 9.7 |
  | Wildcard 2 | 9.6 |
  | Moto 2 | 8.8 |
  | Moto 1 | 8.1 |
  | ioan 1 | 6.7 |

- **Opening:** corr(cash after the sale, fill in ticks 1-10) = −0.47.
  - Andrei 3 started with 14.5k and filled 0.91;
  - ioan started with 89k and filled 0.40; our decoy with 88k filled 0.33.

### 5.3 Why one store at 3.22M beat every 2-store house

gross = customers × T × units per customer × margin:

| | Andrei 3 | Diana 1 |
|---|---|---|
| quality (customers at equal share) | 398 | 568 |
| units per customer | 0.937 | 0.878 |
| sale price / cost per sold unit | 36.33 / 19.17 | 35.17 / 22.95 |
| margin per unit | 17.16 | 12.22 |
| gross (≈ quality × 500 × units/customer × margin) | 3.20M | 3.05M |
| paid for stores | 85.5k | 78.5k |

1. **Supply cost.** Andrei 3 paid 18.62 per bought unit (74 % from drill 18, at list) and lost only 0.6 % to
   overflow. Diana 1 bought at drill 23 (3 % from the cheapest).
   - At Andrei's unit cost, Diana 1 gains ~+0.94M (≈ 4.0M).
   - At the room's median unit cost (21.83), Andrei 3 loses −0.50M and finishes 2nd.
2. **Zone share.** Store 258 (Storm Terrace 610 + Mirage Dunes 370) served 524 customers against 398 at equal share
   (1.32×):
   - in Storm Terrace, the Pilgrim vault went unsold, and Moto 2 priced 17 % over the zone and stayed at rating ~3;
   - in Mirage Dunes, EduardNita's two stores were at rating ~0.8.
3. **Timing.** It kept its cash (0 stores until r23) and paid 0.85 of it for the second-to-last 2-zone store. The
   risk was real: had r23 and r24 gone to others, it would not have qualified.

### 5.4 Pricing

- **Market price** (sales-weighted): 34.6 (ticks 1-50) → 32.2 (51-150) → 40.7 (451-500).
- **Our decoy at 31 (1.72 × cheapest):** rating 5, fill 0.97, ~102 units/tick per 340-shelf store. Cheap and
  well stocked sells everything, and it came 9th only because of its two small stores.
- **Wildcard 2 and Diana 2 at 53:** last tick only, no effect. Their real path was 28-29 until tick ~150, then a
  ramp to 44.
- **Moto 2 at 1.17 × its zone:** rating ~3 and 166 vs 251 units/tick against Andrei 3. Overpricing in a shared zone
  costs share.
- The #129 pricing replay was not re-run. The evidence agrees with it: undercut to rating 5, then raise.

### 5.5 Supply efficiency

**Capacity:**
- 7,410 per tick; units sold median 2,776 per tick (37 %);
- drill 18: 97 % used, ≥ 95 % on 384 ticks; drill 20: 92 %; drill 23: 65 %; 25-26: unused.

**Activation on drill 18:**

| offer | started at the first chance |
|---|---|
| list | 83.9 % |
| +1 | 77.5 % |
| ≥ +3 (Moto 2) | 98.6 % |

Drill 20 at list started at the first chance 95.2 % of the time.

**Delivered share of paid units, by duration:**

| duration | delivered |
|---|---|
| 1-5 ticks | 77 % |
| 6-15 ticks | 87 % |
| 16-30 ticks | 95 % |
| 31-50 ticks | 97.3 % |

This matches the d−1 of d rule.

**Cost per sold unit:**

| house | cost per sold unit |
|---|---|
| Andrei 2 | 18.74 |
| Andrei 3 | 19.17 |
| Andrei 1 | 19.67 |
| Yolooo 1 | 20.32 |
| ioan 1 | 20.49 |
| EduardNita 1 | 21.02 |
| Diana 2 | 21.83 |
| Moto 1 | 21.89 |
| Wildcard 2 | 22.75 |
| Diana 1 | 22.95 |
| Moto 2 | 24.55 |

1 coin per unit is ~190-250k per house, 6-8 % of the winning score.

### 5.6 Do #129's conclusions hold here?

| #129 conclusion | here | verdict |
|---|---|---|
| 1 the engine is the repo engine | 12,499 / 12,500 rows | holds |
| 2 rank is decided at the auction | score ~ quality R² 0.48 (0.77-0.80 in the trial). Quality still explains 64 % of the variance, but the winner had median quality and the best margin | partly: supply and zone share decided 1st |
| 3 top stores sold late cost half | late 2-zone 85.5k and 65.8k (first-half median 65.3k). Late 1-zone stores are cheap (Q3 3.9k, 5 unsold) | **fails for 2-zone stores**; holds for 1-zone |
| 4 our sim room under-bids and leaves the cheap drill free | real 2-zone 30.7-85.5k; in our t24 analogue room spice paid at most 47k per store; drill 18 at 97 % | holds, stronger |
| 5 undercut-then-raise pricing is right | the Diana family and Andrei both did it; Moto 2's overpricing lost share | consistent (not re-modelled) |
| 6 spice's supply policy is the cheap one; capacity never binds | the cheap tier binds (2,146 < 2,776 per tick), and the cheapest buyer won | **"never binds" fails on t24** |
| 7 the opening is set by the first contract's duration, not cash | corr −0.47 (trial −0.44 / −0.53) | holds |
| 8 a store next to a dead house serves more | Andrei 3's store: 1.32× next to the two EduardNita stores | holds (one case) |

## 6. Spice implications (not implemented here; owners noted)

Ranked by expected effect × confidence:

### 1. Server clock drift and steps (`bot/internal/live/clock.go`, `driver.go` wake): NEW

**Evidence (MEASURED):**
- Opening offsets (server − ours) per round were 70 → 520 → 990 → 70 ms, repeating every 3 rounds: the server wall
  clock gains ~45 ms per second and is stepped back ~1.4 s about every 31 s.
- The organizers' trial server logs show the same step signature: ticks logged out of order or 770 ms / 3.2 s gaps,
  10/15/30 times in G1/G2/G3. Their logs also show 3/4/5 logged ROUND_EXPIRED refusals; this host's shows 0.

**MODELLED replay of spice's estimator** (median of the last 15 opening samples ≈ 526 ms; lead = 1.5 × one-way + 175
≈ 210-265 ms) on the 23 rounds after the first:
- **8 rounds that open right after a step:** on time.
- **7 rounds that open mid-sawtooth:** the bid lands after the end, by ≥ 8-330 ms (lower bound, before the poll lag
  of 0-250 ms) → ROUND_EXPIRED.
- **8 rounds with a step inside:**
  - if the step comes before our shot, the bid lands ~0.65 s early, visible to Andrei (answers in 80-570 ms) and
    Diana 2;
  - if it comes after, the bid lands ~0.65 s late. In r8 the step came after Andrei 1's bid stamped −175 ms.
- `snipeFailsafeN` 2 never fires: any accepted bid resets `snipeMisses`.

**Change:**
- Estimate the drift from consecutive openings (endsAt spacing vs local arrival spacing).
- Predict the offset at the send time as this round's opening sample + drift × elapsed, instead of the median of 15.
- Drop the samples taken before a detected step (a drop > 500 ms).
- In a round where the predicted offset at the end exceeds the largest offset seen (a step is due), either fire a
  second, pre-step-timed shot or widen the lead to cover the step.
- Count ROUND_EXPIRED misses without resetting on unrelated accepted bids.

**Expected effect:** on a host with this clock, the share of spice's sealed shots that land inside the hidden window
rises from ~1/3 to at least ~2/3 (all non-step rounds). Each lost top store is worth ~1-2M.

**Confidence:** high on this host; medium-high on the organizers' server (same signature).

**Confirm:**
1. a Go test that replays a 4.5 % / −1.4 s / 31 s sawtooth (and these 24 openings) through `Clock` and the snipe lead
   → landing error within ±50 ms on non-step rounds;
2. then `rep["snipe_expired"]` = 0 in the next live scrim.

The league sim cannot show this: its `--clock-skew` is a constant per house.

### 2. Store-1 cap on dominant 2-zone stores (#131, #135 `topLiftFrac` 0.75; `bot/internal/spice/auction*.go`)

**Evidence:** 2-zone stores sold for 30.7-85.5k (median 66k). A 43.3k cap wins 1 of 6. The winner paid 0.85 of its
cash for its one store, and the top 4 all held a 2-zone store.

**Expected effect:** +1 two-zone store in rooms like this, worth ~+0.5-1M. It hurts when the store is overpaid
(Moto 1: 17.9×).

**Confidence:** medium.

**Confirm:** `league` on `--suite trial24` (map now in the suite) with the #132 trial-field rivals plus andrei and
moto imitations at these bid levels. Compare `topLiftFrac` 0 / 0.65 / 0.75 over 16 seeds on total score.

### 3. Cheap-drill contention (`supply`: `busyPremium` 0, `maxPremium` 2, `premSwitch`, `freedSlotRenew` false)

**Evidence:**
- Andrei's rolling ladder (~1 new 50-tick contract per tick at list, each cancelled at EndTick−1) and Moto 2's +3
  premium filled drill 18 (97 %).
- Spice's cost per sold unit in our analogue room was 21.52, against Andrei 3's real 19.17: −2.35 per unit ≈ −440k
  per store-game, more than the gap between 1st and 2nd here.

**Change to test:**
- when the cheap tier is below demand, hold queue position with many small cap-length contracts, renewed every tick
  (`freedSlotRenew` true, plus a ladder option);
- check whether +1/+2 still activates against a +3 squatter (here +1 got 77.5 %, +3 98.6 %).

**Expected effect:** −1 to −2 per sold unit (+190-500k).

**Confidence:** medium-low: the room has no squatter today.

**Confirm:** `league` on t24 with an andrei-supply squatter added to the zoo (#132). Metric: spice cost per sold unit
≤ cheapest + 1.2, then total score.

### 4. Never leave slot 2 empty while stores go unsold (#135 item 2, cheap-partner rule)

**Evidence:** 5 stores unsold in rounds 17-22, including Pilgrim (shelf 610, qA 203). The hindsight best pair was a
2-zone store plus Pilgrim for 1 coin.

**Expected effect:** +100-200 customers when it applies (+0.4-0.8M).

**Confidence:** medium.

**Confirm:** #135's paired runs on t24 (it already lists "scrim t24 (#134)").

### 5. Shared-zone pricing

**Evidence:** Moto 2 at 1.17 × zone stayed at rating ~3 and lost the zone. Spice's `maxUndercut` 0.15 / raise
already does the right thing.

**Change:** none.

**Confirm:** spice reaches rating 5 by tick ≤ 300 on t24 (here Diana 2 at 273, Wildcard 2 at 329).

### 6. Dead-neighbour discount (#129 #8)

**Evidence:** one more case (1.32×).

**Change:** optional and manual, between Sunday rounds.

**Confidence:** low-medium.

### Engine and tool notes

- **Bid order:** `db/auction_bids` TIMESTAMP is not the acceptance order. Under contention a bid is stamped up to
  ~1 s before a lower-ID bid (59/120 ms here, 834/957 ms in trial G1/G3), while amounts always rise in ID order.
  `trialdata.py` and `profile.py` now order by ID (test added). This fixed a negative `inc_mode` (Diana 2: −2,036).
  - The trial game1-3 profile outputs were not regenerated; their apex and ladder rows shift slightly.
- **Wall-clock stamps:** "ms before end" figures from any export are wall-clock. In step rounds (1 in 3) the real
  time left can be ~1.4 s longer: r8's "−69 ms snipe" and r23's "−1,381 ms" are in such rounds.
- **Local test:** `test_server_accepts_every_suite_map` needs the JDK (`~/.cache/spicerush/jdk-25`), so it was not
  run locally. The lab check runs it.

## Files

- `team/reports/trial/scout1.md` (this report), `profiles-scout1.json` (imitation parameters, the profiles.json
  schema), `families-scout1.json`, `scout1-profile.txt` / `.json`
- `bot/maps/trial/t24.json`, `t24.zip`, `t24.config.json`; `bot/internal/mapgen/trial.go` (+ test): suite entry
  `trial-t24`
- `arena/trial/trialdata.py`, `profile.py` (bid order by ID), `tests/test_trial_profile.py`
- `arena/trial/scout_vs_host.py`, `tests/test_scout_vs_host.py`
