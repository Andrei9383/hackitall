# Trial-server forensics: who played, how, and what to exploit on Sunday (card #127)

Data: the organizers' admin exports of the three trial games of 2026-12-05.

| | game id | map | ticks x tick | round | max stores | contract cap | houses |
|---|---|---|---|---|---|---|---|
| G1 "Default map" | 1 | 1 (24 stores) | 300 x 1 s | 5 s | 1 | 30 | 20 (7 DNQ) |
| G2 "Standard 40" | 4 | 4 "T Forty A" (40 stores) | 500 x 1 s | 5 s | 2 | 50 | 20 (1 DNS) |
| G3 "Standard 40 second draw" | 5 | 5 (40 stores) | 500 x 2 s | 10 s | 2 | 50 | 20 |

Tool: `python3 -I arena/trial/profile.py <export dir> [--check] [--json out.json] [--family-file f.json]`.
- It reproduces SUMMARY.md's standings in all three games (`--check` OK, 20 rows each).
- Its money identity (start + revenue − stores − contracts + cancel refunds = balance) closes to the unit for all 60 houses.
- Its stock rebuild (contracts + sales) matches every store's final inventory exactly, with no negative tick.
- Per-house output: team/reports/trial/game{1,2,3}-profile.{txt,json}. Families for G2/G3: team/reports/trial/families-g2g3.json.
- Imitation parameters: team/reports/trial/profiles.json.

Notation:
- R = 3 × the average list price of all drills (the reservation price). R = 65.6 / 62.6 / 68.6 in G1 / G2 / G3.
- "cheapest" = the cheapest list price: 18 / 18 / 19.
- "ms before end" = the round's endsAt minus the server's bid timestamp.
- Anything marked **guess** is an inference. Everything else is measured.

## TL;DR

- **Only 5 bots made up 18 of the 20 seats in G2/G3.** ph0en1x has 6 seats (Team B), Razvan 6 (Team C), and Diana, apex and Regular 2 each (Team A 1-2, 3-4, 5-6). Team D 1 and Team E 1 are single seats.
  - Team ids persist across games, so Team A in G2/G3 is the G1 Diana / apex / Regular bots reseated. The evidence: ids 1-6 are identical, and every signature below repeats.
- **ph0en1x won all three games.**
  - Winners: G1 A6 with 1.10M, G2 B1 with 2.55M, G3 B2 with 2.93M.
  - It wins by volume:
    - its best seat has the highest revenue (6.36M in G2, 7.26M in G3, against 4.98M / 5.59M for the best Razvan seat);
    - it prices at the market level, 36-37 (2.0 × cheapest), with fill 1.00;
    - it owns a top-population store: benchmark seat B2 pays **exactly 70,400** for it, about 200 ms before the end, in both 40-store games.
  - Its seats are variants of one bot, and two variants lose:
    - B4 runs 18-tick contracts and is starved (stockouts on 87-89 % of ticks, rating 0.5, 17th / 18th);
    - B3 prices 15-21 % over its zone.
- **Razvan (6 seats) matches our ra7van-v2 port, or is consistent with it, on 10 of 12 knobs.** Matches: the 999,999 empty price, the 65k store budget (35,750 = 0.55 × 65k won 9 times), end of game assumed at 509, endgame from tick 484, and 50-tick contracts at list+1.
  - It differs in two places:
    - real seats bid 283-1,300 ms before the end (the port bids about 310 ms);
    - real tick-0 contracts last 14-21 ticks (the port uses 50/38/25).
  - When two of its seats bid in the same round, they fire 3-31 ms apart.
  - It is rank 3 at best in G2 and rank 2 in G3.
- **Diana** (Team A 1/2):
  - prices 1,000,000 at tick 0;
  - cancels at EndTick−1 (88-98 % of its cancels; 199-352 cancels per seat in G2/G3);
  - bids its second store at **exactly balance − 12,000**, so 88,000 in total in 3 of 4 seat-games.
  - It finishes mid-table (7th-12th).
- **Regular** (Team A 5/6):
  - prices **9 × round(average list price)** at tick 0 (198 / 189 / 207);
  - runs 50-tick contracts cancelled at EndTick−1;
  - places visible bids 2-3 s before the end.
- **apex** (Team A 3/4) loses money in every game (6.6k-33.6k final):
  - it bids 5,000 then +500 against its own other seat;
  - it prices at cheapest + 2;
  - 2-14 % of its demand gets served.
- **Team D 1** is 4th / 5th (2.05M / 2.22M).
  - It shares 4 traits with the gta67 port: the 1,000,000 empty price, no trade at tick 0, cancel-and-roll at EndTick−1, and fixed repeated bid amounts (30,859 ×3, 13,000 ×2).
  - It differs in 3: quantity 5-9 rather than chunks of 50, no duration probe seen, contracts end at T rather than T+1.
  - **Guess:** a gta67 variant. It is **not spice**: no tick-0 probe, contracts end at T, no single sealed bid about 265 ms before the end.
- **Team E 1** is 15th both times.
  - It bids high × 1.06, then jumps to its cap.
  - It bids 2 on an uncontested round, and won a 510-shelf store for 2 in G2.
  - It runs 30-tick contracts and holds its price.
  - No known bot matches it.
- **No house looks like spice.** No house combines spice's tick-0 dearest-drill probe, contracts ending at T+1 and a single sealed bid.
- **Exploitable, one line each:**
  - ph0en1x: never re-bids and uses fixed amounts (B2 70,400 on the top store; B1 about 55-56k sniped 23-28 ms before the end).
  - Razvan: absent from rounds 1-14; never bids over 47,450 for a first store or 29,250 for a second; never answers an outbid; prices are sticky (2-5 changes per 100 ticks).
  - Diana / Regular / Team E: bid visibly 0.7-3 s before the end, so a late +1 wins. Regular answers 36-62 % of outbids, with a median delay of 183-398 ms; a bid sent under about 150 ms before the end is unanswerable.
  - Team D: its repeated amounts are readable after one round.
- **Engine surprises:**
  - the server was upgraded between G1 and G2: zones[].storeIds and map geometry appear;
  - every ~31 s two tick commits land together, the later one first;
  - bids are accepted up to 16 ms before the end;
  - the auction order is arbitrary;
  - a D-tick contract delivers D−1 times;
  - the market price creeps up about 15-20 % over the game.

## Who played: seat map

Team ids are stable across games; display names are set per team.

| team id | G1 seat (display) | G2/G3 seat (display) | family | evidence |
|---|---|---|---|---|
| 1-2 | Diana 1/2 ("dianas bot", "dianas bot 2") | Team A 1/2 (none) | diana | 1,000,000 at tick 0 in all 3 games; second bid = balance − 12,000; cancel at EndTick−1 |
| 3-4 | apex bot / apex bot 2 | Team A 3/4 | apex | 5,000 + 500 staircase; price cheapest + 2 (20/20/21); POST /contracts 400 every 4-8 ticks |
| 5-6 | Regular 1/2 ("Regular", "Regular 2") | Team A 5/6 | regular | tick-0 price 9 × round(avg list) = 198 / 189 / 207 |
| 7-13 | Team A 1-7 ("ph0en1x 1", "benchmark_ph0en1x", "ph0en1x 3".."7") | Team B 1-6 (ids 7-12) | ph0en1x | display names in G1; same per-id knobs in all 3 games (table below) |
| 13-18 | (13 = ph0en1x 7) | Team C 1-6 (Razvan_Nord/Sud/Est/Vest/Centru/Delta) | Razvan | display names; 999,999; 35,750 caps |
| 14-20 | Team B 1-7 (no display name) | - | unknown | held SSE streams (Team B 6 got 1,126 events up to tick 229); never bid or signed a contract. **Guess:** Razvan seats unable to play on a server without zones[].storeIds (only overlapping ids support this) |
| 19 | (Team B 6) | Team D 1 | teamD | see its section |
| 20 | (Team B 7) | Team E 1 | teamE | see its section |

## ph0en1x (G1 Team A 1-7, G2/G3 Team B 1-6): winner of all three games

### Results and score decomposition

| id | G1 | G2 | G3 |
|---|---|---|---|
| 7 | A1: 7th, 474k | **B1: 1st, 2.55M** | B1: 10th, 1.91M |
| 8 (benchmark) | A2: 3rd, 642k | B2: 2nd, 2.45M | **B2: 1st, 2.93M** |
| 9 | A3: 4th, 598k | B3: 12th, 1.77M | B3: 9th, 1.95M |
| 10 | A4: 10th, 392k | B4: 17th, 547k | B4: 18th, 469k |
| 11 | A5: 2nd, 714k | B5: 10th, 1.80M | B5: 3rd, 2.52M |
| 12 | **A6: 1st, 1.10M** | B6: DNS (100k) | B6: 6th, 2.19M |
| 13 | A7: 11th, 349k | (Razvan's id) | - |

Winning seats, as revenue − net contracts − stores (+ inventory and refund value) = score:
- G2 B1: 6.36M − 3.86M − 92k (+37k) = 2.55M.
- G3 B2: 7.26M − 4.40M − 86k (+56k) = 2.93M.

### Shared behaviour

| aspect | measured |
|---|---|
| tick-0 / empty price | ids 7/8/9: ⌈R⌉ (66 / 63 / 69). Ladder ids 11/12: ⌈R⌉+1 (67 / 64 / 70). Id 10 and G1 ids 11/13: about 2.2 × cheapest (40-44) |
| steady price | median 36-39 = 2.0-2.1 × cheapest for ids 7/8/11/12, level with zone peers (median price / zone-peer price 0.97-1.02). Ids 9/10: 39-47, 1.09-1.21 × peers |
| price vs own rating | ids 7/8 raise price with rating (corr 0.42-0.71); id 10 0.59-0.70; others about 0 |
| changes / 100 ticks / store | id 7: 12-24; id 8: 26-46; id 9: 27-36; id 10: 25-47; ladder: 6-10 |
| premium | 0 (ids 7/8/9), +1 (id 10), +2..+3 (id 11), +1 (id 12 in G3) |
| contracts past T | never trimmed: last ones end at T+11..T+20; 25-60k paid beyond T per seat-game for ids 7/8 (80 % comes back as refund value) |
| fill | ≥ 0.98 on every seat except id 10 (0.86-0.88) and G1 A4/A5/A7 (0.88-0.91) |
| auction | one bid per round in most rounds; never answered an outbid (B5 outbid 3 times, B6 twice in G3; B1/B2 were never outbid) |

### Variants: the knob each seat changes

| id | auction | supply | pricing | result |
|---|---|---|---|---|
| 8 benchmark | 1 bid/round. Top-pop store: **70,400** (pop rank 1, r27 in G2 and r31 in G3; 83,574 on pop rank 2 in G1), 190-268 ms before end. Second store late (r38): 15,560 / 16,020 | phase 1 (to tick ~100): 3-4-tick contracts, qty 75-156; phase 2: 32-tick, qty mostly 40-90, list price, re-up 3-7 ticks before coverage ends | ⌈R⌉ at tick 0, 2.0 × cheapest, 26-46 changes/100 | 3rd / 2nd / **1st** |
| 7 sniper | first store sniped **28 ms (G2) / 23 ms (G3)** before end: 55,159 (r3), 56,068 (r7); second 36,841 / 22,723 | same two phases as id 8 (32-tick, qty 36-111) | as id 8, 12-24 changes/100 | 7th / **1st** / 10th |
| 11 ladder | G1 86,000 in r1 at 212 ms (A6); G2 39,913 + 35,785; G3 64,417 + 21,583 (149-508 ms before end) | about one new contract per tick house-wide (266 / 565 / 670 per game): qty 6, **duration 30**, premium +2..+3 | ⌈R⌉+1 then ⌈R⌉, slow descent, 6-10 changes/100 | **1st (G1)** / 10th / 3rd |
| 12 ladder | G3: 78,741 (r3, 192 ms) + 13,146 (r39, 125 ms) | qty 6, **duration 43**, premium +1, 561 contracts | as id 11 | DNS / 6th |
| 9 | many cheap opening bids (2.9-10.6k, 1.8-2.4 s before end), then a late snipe: 60,322 + 21,240 (G2), 59,208 + 10,628 (G3) | **22-24-tick** contracts, qty median 19-28, premium 0 | 39-43, 1.15-1.21 × peers | 4th / 12th / 9th |
| 10 | bids from round 1: 12k, then about 24k at 170-450 ms before end; won r1+r2 (G2), r2+r6 (G3) | **18-tick** contracts, qty 15-20, premium +1, one per store, renewed on expiry | 43-47 at rating 0.5 | 10th / 17th / 18th: **stockouts on 87-89 % of ticks**. **Guess:** a deliberate control or a bug |

**Guess (lineage):** several ph0en1x knobs equal the covaliu port's (bot/internal/zoo/covaliu, team/reports/2026-12-05-rival-covaliu.md).
- B2's 70,400 = 0.8 × (100,000 − 12,000), which is covaliu's top-store formula `Alpha × (balance − AuctionReserve 12,000)` with Alpha 0.8 and no jitter.
- The ladder seats use covaliu's empty price ⌈R⌉+1 and its MinContractQty 6.
- B1 snipes in covaliu's 25-50 ms window.
- Against this:
  - contracts run to T+11..T+20 (covaliu ends at T+1);
  - B2's second-store bids (15,560 / 16,020) exceed the formula's 14,080 cap.

ph0en1x may be the covaliu team or a fork. The covaliu port with Alpha 0.8 and the knobs above is the closest imitation.

## Razvan (G2/G3 Team C 1-6): the real ra7van seats

### Results

| seat | G2 | G3 |
|---|---|---|
| C1 Nord | 14th, 1.44M | 16th, 1.41M |
| C2 Sud | 5th, 2.02M | 8th, 2.02M |
| C3 Est | 6th, 2.00M | 4th, 2.25M |
| C4 Vest | 8th, 1.90M | 14th, 1.68M |
| C5 Centru | 11th, 1.79M | **2nd, 2.70M** |
| C6 Delta | **3rd, 2.39M** | 17th, 1.19M |

- No seat-level knob differs. Duration 50, premium +1, 2.2-5.2 price changes per 100 ticks and the bid timing are the same on all 6 seats.
- The score spread (1.19M-2.70M) follows the store each seat won.

### Port (bot/internal/zoo/ra7van, presetV2) against the real seats

| knob | port v2 | real seats | verdict |
|---|---|---|---|
| empty / tick-0 price | FreezePrice 999,999 | 999,999 at tick 0 and on stockouts | match |
| opening price | 0.9 × (R + cheapest)/2 ± spread | sawtooth 34-38 (G2: 0.9 × 40.3 = 36), 37-41 (G3: 0.9 × 43.8 = 39) | match |
| store budget | reserve ≤ 35 % → 65k; first store 0.55 + 0.20 × bonus | 35,750 = 0.55 × 65k (won 9 times); up to 47,450 = 0.73 × 65k; second ≤ 65k − first (29,250 twice); C3/C4 paid exactly 65,000 in G2 | match |
| when it starts | must-win after 40 % of the auction | first bid r15-r24 of 40 (C5 in G2 at r6) | consistent |
| bid timing | deadline − RTT p95 − 260 ms ≈ 310 ms | **283-1,300 ms** (seat medians 574-1,182), same in 5 s and 10 s rounds; seats in the same round 3-31 ms apart (9 rounds) | **mismatch** (real fires earlier) |
| outbid | re-bid only on BID_TOO_LOW when time allows | never answered; 1-6 BID_TOO_LOW per seat-game, mostly sibling collisions | consistent |
| tick-0 ladder | 3 tranches X, 3X/4, X/2 = 50/38/25 | 3 contracts per store of 14-21 ticks (mode 17), qty about 20, list+1 | **mismatch** |
| early ladder | LadderMinDuration 6 | 6-tick contracts at ticks 1-10 (some qty-1 at tick 1) | match |
| steady supply | cap-length, premium +1 | 50-tick, qty 3-21 (median 7-17), list+1, cheapest drill 75-100 %, a new one every 2-3 ticks, queued > 1 tick on 6-28 % | match |
| game end | assumes T = 10 × cap + 9 | contracts end at **509**: 18-41k paid beyond T per seat-game | match |
| endgame | 5 % of 509 = 25 ticks | price jump from tick ~484 | match |
| compute | MPC budget 0.4 × tick | submit latency 331-354 ms (1 s ticks), 467-620 ms (2 s ticks) | consistent |

Fix for the port:
- move the shot to about 300-1,300 ms before the end, or randomize it in that range;
- use a 14-21-tick opening ladder.

Both affect who sees whose bid first. Spice's shot goes about 265 ms before the end, so in the real games it arrives *after* Razvan's bid. The port's 310 ms understates that ordering advantage.

## Diana (G1 Diana 1/2, G2/G3 Team A 1/2)

| | G1 | G2 | G3 |
|---|---|---|---|
| ranks / scores | 6th 577k, 8th 459k | 9th 1.88M, 7th 1.97M | 12th 1.84M, 11th 1.90M |
| stores | 85,505 / 79,394 (1 max) | 48,468 + 39,532 / 45,106 + 42,894 | 48,424 + 37,133 / 44,755 + 43,245 |
| second store = balance − 12,000 | - | 39,532 ✓ / 42,894 ✓ | 39,576 bid (won at 37,133) / 43,245 ✓ |
| bid timing (ms before end) | 1,391-2,549 | 734-2,596 | 1,080-2,599 |
| contracts, cancels | 75 / 57 contracts | 362 / 405, 314 / 352 cancelled | 253 / 234, 207 / 199 cancelled |
| cancel at EndTick−1 | 0.94 / 0.98 | 0.90 / 0.93 | 0.88 / 0.92 |
| price median | 38.5 / 39 | 36 / 36 | 38 / 39 |
| changes / 100 / store | 21 / 18 | 34 / 26 | 28 / 26 |
| latency after tick | 163-179 ms | 108-112 ms | 174-175 ms |

- **Tick 0:**
  - price 1,000,000 on each store;
  - four 3-tick contracts on 2 drills at list+1/+2;
  - at tick 1, qty-1 3-tick contracts at list on a third drill.
- **Steady supply:** 8-tick and 40-tick contracts (qty median 27-33), premium 0-1; the last ones end at T+1.
- **Pricing:** about 2.0 × cheapest, with 1-tick spikes to 44-55 during warm-up.
- **Attribution:** it shares covaliu's 12,000 reserve, gta67's 1,000,000 shield and cancel at EndTick−1, and spice's T+1 end.
  - It does not match any of them on timing: multiple bids per round, 0.7-2.6 s before the end.
  - **Guess:** its own bot, built from the same public ideas.

## Regular (G1 Regular 1/2, G2/G3 Team A 5/6)

| | G1 | G2 | G3 |
|---|---|---|---|
| ranks / scores | 5th 589k, 9th 443k | 13th 1.55M, 16th 1.31M | 7th 2.08M, 13th 1.74M |
| tick-0 price | 198 = 9 × 22 | 189 = 9 × 21 | 207 = 9 × 23 |
| stores paid | 64,603 / 69,860 | 14,535 / 8,019 | 51,715 / 86,262 |
| bids (rounds) | 6 (3) / 8 (4); last bid median 1.5 / 1.0 s before end | 15 (7) / 25 (14), many 1-15k from r1; 0.9 / 1.6 s | 38 (25) / 9 (5); 1.9 / 1.4 s |
| outbid answered (median delay) | 0.60 (274 ms) / 0.57 (398 ms) | 0.62 (183 ms) / 0.48 (250 ms) | 0.36 (313 ms) / 0.57 (280 ms) |
| supply | 30-tick, qty 12-15 | 50-tick, qty 10, premium 0 / +2 | 50-tick, qty 16-18, premium +2 |
| cancel at EndTick−1 | 0.98 / 1.00 | 0.99 / 0.98 | 0.99 / 0.99 |

- **Pricing:** the price falls from 9 × average to about 2 × cheapest within 5-7 ticks (G2: 189, 43, 36, 35, 34). Steady 1.9-2.3 × cheapest.
- **End of game:** contracts trimmed to end exactly at T.
- **Exploits:**
  - the tick-0 price throws away its zone's demand on the first ticks;
  - its bids are visible early, and it answers only 36-62 % of the outbids, 183-398 ms later (median).

## apex (G1 apex bot / apex bot 2, G2/G3 Team A 3/4)

- **Results:** 19th-20th in every game, ending with 6.6k-33.6k of its 100k start.
- **Auction:**
  - opens at 5,000 right after a round opens, then +500 per bid; its two seats raise each other (ratio 1.03-1.08 per step);
  - it paid 5,000-51,695;
  - latest accepted bid of the trial: Team A 4 at 16 ms before the end (G3).
- **Pricing:** fixed at cheapest + 2 (20 / 20 / 21), rating 0.5.
- **Supply:**
  - 5-tick contracts of qty = the full shelf (310-500), a handful per game;
  - POST /contracts refused about every 4-8 ticks all game (37 / 69 / 124 refusals per game, both seats);
  - fill 2-14 %.
- **G2 errors:** 95 × OUTSIDE_GAME_MAP (409) on PUT /stores/{id}/pricing. It keeps pricing store ids from another map.
- **Effect on the field:** a store that sells at 20 when it has stock, for a few ticks after each delivery.

## Team D 1 (id 19, G2/G3)

| | G2 | G3 |
|---|---|---|
| rank, score | 4th, 2.05M | 5th, 2.22M |
| bids (round:amount@ms before end) | r14:1,808@441 (won), r27:30,859@486, r29:30,859@1,285, r34:30,859@134 (won) | r31:44,258, r32:10,960, r35:37,525 (won), r36:13,000, r38:2,462, r39:1,537, r40:13,000@429 (won) |
| stores paid | 32,667 | 50,525 |
| contracts | 114, cancelled 102 | 140, cancelled 129 |
| cancel at EndTick−1 | 0.96 | 0.98 |
| premium | 0 → +1 → +2 over the game | 0 |
| drill | cheapest | price rank 2-3 (the cheapest is crowded) |
| overflow paid, not delivered | 3,865 units (77k) | 1,219 units (25k) |
| price | first price at tick 1: 1,000,000; stocked store 32-38 from tick 2; second store 1,000,000 until stocked, then 57-61 walked down about 1/tick (50 by tick 18) | 1,000,000 at tick 1; stocked store 59 → 41 by tick 17 (alternating ±8); second store 1,000,000 to tick 22, then 67 → 39 by tick 33 |
| latency after tick | 111 ms | 136 ms |

- **Supply:** no action at all at tick 0 (no price, no contract). At tick 1, both contracts go to one store: a 50-tick contract (qty 72 in G2, 49 in G3) and a 5- / 9-tick one of qty 5. Then 50-tick contracts of qty 5-37, about one per tick, ending at T.
- **Comparison with gta67** (team/reports/2026-12-05-rival-gta67.md):
  - matches: 1,000,000 shield; no trade on the tick-0 call; cancel-and-roll at EndTick−1; fixed per-slot ceilings repeated exactly;
  - differences: qty 5-9 rather than chunks of 50; no 400 from a duration probe in the logs (rate-limited, so a lower bound); contracts end at T rather than T+1.
  - **Guess:** a gta67 version or fork.
- **Comparison with spice:** no tick-0 dearest-drill probe, no single shot about 265 ms before the end, contracts end at T. **Not spice.**

## Team E 1 (id 20, G2/G3)

- **Results:** 15th / 15th, 1.42M / 1.48M.
- **Auction:**
  - bids from round 1;
  - the first bid in a round is the current high × 1.055-1.065; later it jumps to its cap (53,710 in G2; 25,000 and 28,817 in G3);
  - on a round nobody else bid on it bid **2** and won (G2 r16, a 510-shelf store);
  - 128-1,633 ms before the end; 2 ROUND_EXPIRED in G2 (late bids).
- **Supply:**
  - tick 0: one 24-tick (qty 104, G2) or 30-tick (qty 80, G3) contract on one store and a 3-tick contract (qty 20 / 4) on the other;
  - 3-tick contracts until about tick 10;
  - then 30-tick contracts (not the 50 cap), qty 15-26, list price, mostly the 2nd-cheapest drill;
  - trimmed to end at T.
- **Pricing:**
  - 33 / 36 at tick 0 (about 0.525 R);
  - held for long stretches (1.7-2.8 changes per 100 ticks), rising with its rating (corr 0.83-0.86), 44 at the end.
- **Attribution:** the auction looks like the vanilla-opus pattern (×1.05 when outbid, then jump to the cap). The price rule and empty price (33/36, not 1,000,000) don't match. **Unknown.**

## Cross-game per-house numbers

Full per-house tables (auction, supply, pricing, rating, API, score decomposition) are in game{1,2,3}-profile.txt. A compact view:

| family | seat (game) | rank | score | stores | dur | qty | prem | price | × cheapest | chg/100 | last bid ms | latency ms |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| ph0en1x | B2 (G2) | 2 | 2,453,305 | 85,960 | 13 | 89 | 0 | 36 | 2.00 | 28 | 627 | 189 |
| ph0en1x | B2 (G3) | 1 | 2,928,934 | 86,420 | 32 | 60 | 0 | 37 | 1.95 | 26 | 199 | 234 |
| ph0en1x | B1 (G2) | 1 | 2,549,885 | 92,000 | 32 | 83 | 0 | 37 | 2.06 | 24 | 530 | 179 |
| ph0en1x | B5 (G3) | 3 | 2,522,765 | 86,000 | 30 | 6 | 3 | 39 | 2.05 | 10 | 486 | 249 |
| ph0en1x | B4 (G3) | 18 | 469,205 | 65,275 | 18 | 15 | 1 | 47 | 2.47 | 43 | 387 | 229 |
| Razvan | C6 (G2) | 3 | 2,394,013 | 64,156 | 50 | 14 | 1 | 38 | 2.11 | 3.0 | 752 | 351 |
| Razvan | C5 (G3) | 2 | 2,696,109 | 65,000 | 50 | 17 | 1 | 41 | 2.16 | 3.1 | 786 | 620 |
| Diana | A2 (G2) | 7 | 1,971,898 | 88,000 | 8 | 27 | 1 | 36 | 2.00 | 26 | 1,324 | 112 |
| Regular | A5 (G3) | 7 | 2,083,149 | 51,715 | 50 | 18 | 2 | 36 | 1.90 | 12.5 | 1,940 | 310 |
| Team D | D1 (G3) | 5 | 2,216,313 | 50,525 | 50 | 10 | 0 | 39 | 2.05 | 42 | 825 | 136 |
| Team E | E1 (G3) | 15 | 1,482,035 | 53,817 | 30 | 24 | 0 | 36 | 1.90 | 1.7 | 934 | 136 |
| apex | A3 (G2) | 19 | 29,026 | 8,834 | 5 | 400 | 0 | 20 | 1.11 | 0.2 | 932 | 163 |

Column notes:
- dur / qty / prem: median contract duration, quantity per tick and premium over list.
- price: median price; × cheapest: that price over the cheapest list price.
- last bid: median ms before the end of the house's last bid in each round.
- latency: median contract submit after the tick's log line.

## Facts for Sunday (engine and settings)

1. **The server changed between G1 (18:47) and G2 (19:17).**
   - Before: /game/state zones carried no storeIds, the zone keys were in id/name/population order, and there was no map geometry.
   - After: zones[].storeIds and geometry were present.
   - Keep the fallback for missing storeIds. **Guess:** G1's 7 silent Team B seats were a bot that needed storeIds.
2. **Ticks of 1 s and 2 s were both used** (G3 at 2 s, 10 s rounds).
   - About every 31 s, two tick commits land together, and the later tick is logged first, 130-700 ms before the earlier one, followed by a 2.1-2.7 s gap. G2 even shows tick 2 committed before tick 1.
   - At 2 s ticks the gaps are about 770 ms then 3.2 s.
   - Counts: 10 bursts in G1, 15 in G2, 30 in G3.
   - bot/internal/live/driver.go:720 ignores a tick at or below the last one handled: we act once for the pair and drop the stale snapshot. That is safe, but it costs one decision.
3. **Auction timing:**
   - rounds last exactly the round length, with a 249 ms gap (max 277) between rounds;
   - total auction time 125 / 208 / 409 s;
   - the order of stores is arbitrary. Correlation of round order with store id: 0.06 / −0.19 / 0.17; with shelf: 0.34 / 0.12 / 0.05. Expect a HashSet order, not a sorted one.
4. **Bid deadlines:**
   - bids were accepted up to **16 ms** before the end;
   - ROUND_EXPIRED arrived up to 224 ms after the end;
   - GET /game/map took 828 / 893 ms (G2 / G3).
5. **Rule errors seen** (the warnings are rate-limited, so these counts are lower bounds):

   | code | G1 | G2 | G3 |
   |---|---|---|---|
   | BID_TOO_LOW | 9 | 25 | 24 |
   | ROUND_EXPIRED | 3 | 4 | 5 |
   | OUTSIDE_GAME_MAP | 0 | 95 (apex, stale store ids) | 0 |
   | NO_OPEN_ROUND | 0 | 0 | 1 |
   | 429 cooldown | 1 | 0 | 0 |

   - STORE_LIMIT_REACHED never occurred, and no house bid after reaching max stores.
   - apex's POST /contracts 400s carry no code.
6. **Contracts and score (exact on all 60 houses):**
   - START = submit tick + 1, deliveries on START+1 .. min(END, cancel tick), so **a D-tick contract delivers D−1 times**;
   - deliveries beyond free shelf are paid for and lost (overflow up to 77k for Team D in G2);
   - cancel refund = remaining ticks × qty × price × 0.8;
   - score = balance + inventory value + refund value of live contracts. Contracts running past T (ph0en1x, Razvan) come back at 80 %.
7. **Demand and price level:**
   - ITEMS_DEMANDED is willing demand at the posted price;
   - fill from tick 51 is 0.997-0.999 across the market, so demand, not supply, is the constraint;
   - the sales-weighted market price creeps up: G2 34.8 (ticks 51-100) → 40.1 (451-500); G3 36.4 → 43.5.
8. **Stores sell out on 40-store maps:**
   - unsold: 11 of 24 in G1 (max 1 store, 7 silent seats), 4 of 40 in G2 (1 DNS), 0 of 40 in G3;
   - first-store prices for strong stores were 55-79k;
   - cheap late stores went for 1.5-16k, and once for 2 (Team E in G2).

## Open questions

- Who were G1's Team B 1-7 (ids 14-20)? They held SSE streams but made no bid and no contract. Not determinable from the export.
- Is Team D a gta67 fork? Four traits match and three don't. Their repo history would settle it.
- Is ph0en1x the covaliu team? B2's 70,400 = 0.8 × 88,000 exactly, and the ladder seats use covaliu's ⌈R⌉+1 and qty 6. Contract ends and second-store amounts disagree.
- Was ph0en1x B4's starvation (18-tick contracts, about 20 qty for 2 stores) deliberate? It looks like a control seat.
- Why was ph0en1x B6 DNS in G2? Its only log line is an SSE send_timeout at tick 7; it placed no bids and no contracts.
- Does Sunday's server keep the doubled-tick pattern? It is visible only through the server log.
- Team E's tick-0 price rule (33 / 36) can't be pinned down from two games. 0.525 R, 1.55 × average list and others all fit.
