# Counterplays per rival family and the Sunday policy for spice (card #129)

Inputs: the three trial exports (G1 default map; G2, G3 Standard-40, 20 houses), the scrimmage export "Game 4 -
Standard 24" (G4: 24 stores, 12 houses), #127 forensics (`team/reports/trial/2026-12-05-trial-profiles.md` on
card/127), #128 maps report, the zoo rival reports (`team/reports/2026-12-05-rival-*.md`), spice's auction code
(`bot/internal/spice/auction_guard.go`, `auction_rush.go`). Numbers: `python3 -I arena/trial/econ_counter.py <dirs>`
(new) and the `econ_*.py` scripts of `econ.md`.

**MEASURED** = read from the exports. **MODELLED** = replay of a stylised spice against the recorded bids with no
cascade (the house we beat does not bid again; rivals do not react), or a fixed-rival price replay. No number here
comes from the simulator: every spec item names the arena test that must pass before it ships.
Conversion used: 1 ex-ante customer = 3.6-4.7k score at T=500 (regressions, `econ.md` section 2); 100 customers = about
+15 % of a 2.5-3.0M score.

## TL;DR

1. **The sale decides the round, and the room has two price regimes.** MEASURED: a top two-zone store costs 55-79k
   (trial) / 64-86k (scrimmage) while a house with full cash is waiting for it, and 13-37k once those houses have
   filled up (G2 #28 322 customers 36.8k, #33 288 for 30.9k; G3 #35 232 for 21.1k, #39 198 for 13.0k). In all three
   two-store sales a store with >= 194 customers was left for <= 13k at the end (G2 #39 and G4 #20 unsold).
2. **Nobody in the field answers a bid that lands 175 ms before the end, except the ph0en1x sniper (23-28 ms), Moto
   (69 ms) and perhaps Andrei (174 ms) and Team E (127 ms).** 28/36, 28/40 and 18/19 winning bids stood more than
   275 ms before the end. `hiddenTargetMs` 175 is right: do not move it later (DNQ risk), and not earlier than about
   180 ms (Regular answers after 183-398 ms).
3. **Spice pays its limit on every contested wanted store** (`v2Best`: worth is 1-3M against a 43k cap, so the
   optimum is the cap; the sim shows 43.4k + 39.5k). That is correct (a follower that pays 1.1 x the standing bid
   loses 93 customers in G2 to a bid hidden at 134 ms), but it makes `firstStoreBudgetFrac` the PRICE of store 1, not
   only its ceiling: raising it to 0.65-0.75 costs 93 customers in G2 (MODELLED: 517 against 610). Lift the ceiling
   only against a standing bid (`topLiftFrac`), never the base.
4. **MODELLED customers, stylised spice as a 21st / 13th house** (G2 / G3 / G4; the rooms' best houses had 545 / 542 /
   443): now 610 / 449 / 401; `topLiftFrac` 0.75: 610 / 465 / 401; plus a cheap-partner rule: 610 / 465 / 499;
   plus a dominant-store rule (sealed 70,401-72,500 on a store with >= 1.2 x the customers of the next best):
   610 / 589 / 499. The dominant rule loses 35 customers in G3 if the rival bids 79,200 instead of 70,400.
5. **Beating 70,400 is worth it only on a dominant store and only while 13k is left for a second store.** 392 + 198
   customers (590) beats the pair 449-465; 392 alone does not. At 79k+ nothing is left for the 13k leftover.
   Break-even: the sealed top bid must win with probability >= 0.22.
6. **Pricing and supply counters are worth single percents, the auction tens.** Razvan's sticky prices and
   ph0en1x's dear ones (1.01-1.12 x the zone, rating 3.2) are beaten by the rule spice already has (15 % under until
   rating 5, then the zone average); Diana, Regular, Wildcard price within 2-5 % of the best policy found. On a full
   cheapest drill, list + 2 (20.4 per delivered unit) beats Razvan's and Andrei's + 0..1 queue and the next drill
   (21.4).
7. **No counter needs to know who is in the room.** Display names are unsafe (the scrimmage "ph0en1x" was a decoy at
   rating 0.98; the trial server's ph0en1x won both 500-tick games). Every switch below is keyed on behaviour in OUR
   round-1 log. Teams sandbag in scrimmages: weight the organizers' trial server above the scrimmage.

## 1. Does `econ.md` hold on the 24-store / 12-house scrimmage map? (MEASURED unless marked)

| claim of `econ.md` | G4 |
|---|---|
| engine = repo engine | demand exact on 12,499 / 12,500 rows (closed loop) |
| gross per ex-ante customer-tick about 11 | median 11.04 (p10 5.1, p90 14.5) |
| customers decide, margin separates the top | ranks 2-4 hold the three largest customer counts (485-568 ex post); the winner (ONE store, 85.5k, 398 customers) made 16.1 per customer-tick against a median 9.7 (cost per sold unit 19.17 against 21.83 = +495k; its two zone-mates were the collapsed decoy: 1.32 x its equal share of customers) |
| store prices | two-zone 30.7-85.5k (5 of 6 at 64-86k), one-zone 2.8-12.1k (one at 55.9k: Andrei's seats outbid each other); the room spent 43.5 % of its cash; 5 one-zone stores unsold (85-203 customers); one-zone stores returned 64-300 x their price |
| pricing (MODELLED) | recorded median price 79 % of the static monopoly price; constant monopoly price -45 %; climbers (5-20 % under until rating 5, then +4 %) +14.5..+19 % median: same conclusion |
| supply | winner's cost 19.17 with 74 % of its units from the cheapest drill at +0.07; Diana 1 / Wildcard took 3-5 % from it and paid 22.8-23.0: 3.8 per unit x 249k units = 0.9M left on the table by the runner-up |

New on this map: with 12 houses for 24 stores every house kept cash for the six two-zone stores, and a house that
took an unsold 203-customer store for the minimum bid and then paid 85.5k for a two-zone store would have had 499
customers against the room's best 443 (MODELLED).

## 2. The room as a bidder landing at 175 ms sees it (MEASURED)

| family (seats) | store 1 | store 2 | when (ms before end) | answers an outbid? |
|---|---|---|---|---|
| ph0en1x benchmark (id8, B2; won G3, 2nd G2) | ONE bid 70,400 = 0.8 x (100,000 - 12,000) on the store with most customers (G2 #26 328, G3 #30 392); silent before | 15,560 / 16,020 = 0.53-0.54 of its cash on a late store | 190-211, hidden | never |
| ph0en1x sniper (id7, B1; won G2) | 55,159 / 56,068 = standing bid x 1.03-1.11 on a rank-6 two-zone store in rounds 2-6 | 36,841 = cash - 8,000 (1,031 ms); 22,723 (69 ms) | 23-28 | it IS the answer; cap unknown (>= 56k) |
| ph0en1x ladders (id11-12) | 64,417 and 78,741 on 285 / 318 customers (x1.19-1.36 over the standing bid), 39.9k in G2 | 0.60-0.65 of cash, repeated | 125-508, mostly hidden | no |
| ph0en1x id9 / id10 | 60,322 (x1.05 over Regular); id10 12-38k from round 1 | 21,240 | 198-483 / early | id9 yes (visible), id10 re-bids |
| Razvan (ra7van-v2, 6 seats) | absent in rounds 1-14, then 35,750 = 0.55 x 65k up to 47,450 = 0.73 x 65k | min(about 195 per customer, 65,000 - first): 17.5-29.3k | 283-1,300, visible | never |
| Diana (trial) | 45.1-48.5k (0.45-0.48 of cash) | balance - 12,000 (39.5-43.2k) | 730-2,600, visible | re-bids early only |
| Diana (scrimmage) | 62.7-66.3k on 301 customers, 71.0k with one store; 2.8-12.1k on one-zone stores | - | 320-2,500 | no |
| Regular | follows the standing bid x 1.03 up to about 250 per customer (50-57k) | same, to 0.76 of cash | 550-2,700, visible | 36-62 %, after 183-398 ms |
| Team D (gta67-like) | fixed amounts: 30,859 x 3 on 288-328 customers, 44,258 on 392, 37,525 late | 13,000 x 2 | 134-1,285 | no |
| Team E | standing x 1.055-1.065, then its cap (53,710; 25,000; 28,817); bids 2 on empty rounds | - | 127-1,600 | yes, once |
| apex | 5,000 + 500 steps between its own seats to 25-35k | - | 16-1,050 | its own seats only |
| Andrei (scrimmage, 3 seats) | ladders of 3-7 bids between its own seats: 55.9k on a 148-customer store, 61.5k, 80.7k, 85.5k (won, one store, 1st) | 55.6k = 0.80 of cash | 1.4-9 s; once 174 ms, 150 ms after Diana's bid | yes, fast |
| Moto (scrimmage) | one bid: 64,351 (7 bidders, next 18.3k); 81,795 = Andrei's 80,749 x 1.013 | 2.9-3.7k leftovers | 1,370; 69 | snipes |
| Wildcard (scrimmage) | 10,004 on a one-zone store first | 79,317 and 65,815 = 0.88 / 0.73 of cash | 355-1,530 | no |
| ioan (scrimmage) | one early bid of 47-147 per customer (44.4k, 34.1k, 22.0k), wins 3.9-7.1k leftovers | - | 4-6 s | never |
| covaliu (public; ph0en1x's base per #127) | NoTokenBid: whole budget on top stores, last bid, alpha 0.8 x (cash - 12k reserve); HardScarce alpha 0.9 exists but is off | - | late | no |
| gta67 (public; Team D's base per #127) | full bid only on the top 30 % of stores, 0.3 x elsewhere | 0.5 x until 70 % of the rounds have closed | - | no |
| rayman (public) | snipes high + 1 at 600-1,200 ms, never while leading | same | visible | yes, slowly |

What it means for a single sealed bid at 175 ms:
- **Visible, non-answering caps (Razvan 47.5k, Diana trial 48.5k, Team D 44.3k, Regular 57.2k, Team E 53.7k, id9
  60.3k, rayman).** 1.1 x the standing bid wins. Spice's base limit (about 43.5k = 0.5 x (100k - 2 x 6.5k)) is below every
  one of them: `topLiftFrac` 0.65 (56.3k) covers Razvan and Diana, 0.75 (65.0k) also Regular and Team E, 0.80 id9.
- **Hidden sealed bids (ph0en1x benchmark 70,400; ladders 64-79k; Moto 81.8k; Team D's 30,859 at 134 ms).** No
  standing bid announces them: only the sealed amount decides. Spice already pays its limit, so it beats every
  hidden bid below the limit (Team D, the second-store bids) and none above it.
- **The sniper (id7) and fast answerers (Andrei, Moto).** They land after us. We cannot be later (bids are accepted
  to 16 ms and refused up to 224 ms after; one refused bid can be a lost store). Our bid only raises their price:
  id7 paid 3-11 % over the standing bid. Accept the loss of that one round per sniper; they buy one store each.

## 3. Best response per family

Gains are MODELLED (stylised spice, recorded bids, no cascade) unless marked. "Static" = one setting for the whole
mixture; "switch" = a between-round change keyed on our round-1 log (section 5).

### ph0en1x benchmark (id8) and covaliu (same auction rule)
- (a) store 1 = 0.8 x (cash - 12,000), one sealed bid on the store with the most customers, 190-211 ms; store 2 =
  0.53 of cash late; 3-4-tick contracts of 75-156 units to tick 100, then 32 ticks at list; price = the reservation
  price at tick 0, about 2.0 x the cheapest drill, rising with rating; cost per sold unit 22.4-22.7.
- (b) auction: either stay off its store (G2: the next two stores, 322 and 288 customers, cost 36.8k and 30.9k: the
  best pair in the room) or beat it with a sealed 70,401+ when its store is dominant (G3: 392 against 232 next).
  Supply and pricing: nothing to counter; it is dear (1.01-1.12 x the zone, rating 3.2): spice's climb under it is
  free. It leaves 230-480k per game on supply cost.
- (c) G3: 392 + 198 = 589 customers against 449 (now) and 465 (lift): +124..+140 customers = +0.45-0.65M (+18 %).
  G2: no dominant store, no change (610).
- (d) if it moves to alpha 0.9 (79,200; covaliu's HardScarce knob): a 70,401-72,500 bid loses and we end at 430
  (-35 against lift); a 79,201 bid wins but leaves 7.8k: 392 alone (-73). Break-even probability that 72,500 wins:
  35 / (35 + 124) = 0.22. Its 13.6-14.0k of cash after the sale ran two stores at 100 % fill: spice keeping 13k
  (`workingCapitalTicks` 3) is the same level; do not go below.
- (e) static. It cannot be detected before its only bid.

### ph0en1x sniper (id7)
- (a) store 1: a rank-6 two-zone store in rounds 2-6, standing bid x 1.03-1.11 at 23-28 ms; store 2 = cash - 8,000
  late and visible. (b) do not race it; a bid from us makes it pay more (it took 55-56k of its cash, then had 36.8k
  for the 322-customer store). (c) 0 customers; spice loses that round either way. (d) if it snipes on every round:
  it still holds two slots; the rounds after are ours. (e) switch only: none needed.

### ph0en1x ladders (id11-12), id9, id10
- (a) 64-79k on 285-318 customers in the first half, then 0.60-0.65 of the cash left; id9 follows Regular to 60k.
- (b) they empty their cash early: the same stores' twins sell for 21-37k after round 25. Wait (spice's wanted rule
  already bids only on the two best stores still for sale). (c)/(d) covered by the room replay. (e) static.

### Razvan (ra7van-v2)
- (a) auction above; prices sticky (2-5 changes per 100 ticks), opening 0.9 x (reservation + cheapest) / 2, about
  0.97-1.03 x the zone; three contracts of 14-21 ticks at tick 0, then 50 ticks at list + 1 on the cheapest drill
  (delivered 90-96 %, cost per sold unit 19.9-20.4 in G2, 21.1-21.3 in G3); opening fill 54-65 %.
- (b) auction: `topLiftFrac` >= 0.65 beats every Razvan store-1 bid (52.2k needed against 47,450) and it never
  answers: G3 #17 (232 customers, 43,901 standing) is won at 48.3k instead of lost by about 500. Pricing: it does not
  react, so the fixed-rival replay is exact there: 15 % under until rating 5, then +4 %: +14.8 / +15.9 % of store
  gross (G2 / G3 totals), 25 % under +16.1 / +18.4 %. Supply: its queue stands at +1; +2 starts at once 95-99 % of
  the time: 20.4 per delivered unit against 19.6 at +1 (5 % never start, self-selected sample) and 21.4 on the next
  drill at list.
- (c) auction +16 customers in G3 (+2.5 %); pricing: spice already runs this rule; supply 0-1 per unit = 0-6 %.
- (d) six seats took 1,400-1,500 units per tick of the cheapest drill; with one seat on Sunday the cheapest drill
  is free more often: list + 0 is then right (18.8 per unit including the contracts that never start). Spice's
  learned bump (`maxPremium` 2) covers both; a fixed `busyPremium` would overpay in the one-seat room.
- (e) static; the supply premium adapts by itself.

### Diana (trial and scrimmage) and Wildcard (same supply and pricing fingerprint in G4)
- (a) trial: 45-48.5k then balance - 12,000; scrimmage: 62.7-71.0k on the 296-301-customer stores plus 2.8-12.1k
  one-zone partners; price 1,000,000 at tick 0, then 0.94-0.98 x the zone until rating 5; 3-tick contracts at tick 0,
  then 8 and 40-50 ticks, cancelled one tick before the end; little from the cheapest drill (3-14 % of units; cost 21.8-23.0).
- (b) auction: visible and non-answering: lift 0.75 covers the trial version (53.3k); the scrimmage version (66-71k,
  standing early) needs 73-78k = 0.84-0.90: a lift that high wins store #2 in G4 and then cannot fill slot 2 (301
  customers, one store: -100 against now). Do not chase. Pricing: within 2-5 % of the best policy found; in a zone
  shared with them our rating climbs slower: no change, never deeper than 15 % under. Supply: they leave the cheapest
  drill to us.
- (c) 0-16 customers. (d) its top bid moved from 0.48 to 0.66-0.78 of cash between the trial server and the
  scrimmage: assume the higher one. (e) static.

### Regular
- (a) follows x 1.03 to about 250 per customer; price 9 x the average list at tick 0; 50-tick contracts cancelled at
  the end. (b) land inside its reaction time (183-398 ms): 175 ms does. Lift 0.75 beats its 50-57k. (c) part of the
  lift gain. (d) if it answers faster, we lose that round only. (e) static; keep `hiddenTargetMs` <= 180 (section 5).

### Team D (gta67 variant) and gta67
- (a) fixed amounts from a market-rate cap (30,859 three times; 44,258; 13,000 twice), 134-1,285 ms; no action at
  tick 0; opening price 57-67 walked down; 50-tick contracts. (b) its hidden 30,859 at 134 ms took the 288-customer
  store from every follower in G2: the sealed limit (43.5k) beats it. Second half: it buys leftovers at 13,000:
  13,001+ takes them. (c) G2: 288 customers kept (610 against 517 for a follower). (d)/(e) static.

### Team E, apex, ioan, the decoy
- Team E: x 1.06 then its cap, as late as 127 ms: it can top a 175-ms bid once; caps 25-54k are under the lift.
- apex, ioan, the scrimmage "ph0en1x": weak houses (rating 0.5-2.1, starved shelves). Counter: their neighbours are
  worth more: stores next to weak houses served 1.14-1.19 x (median) and up to 1.79 x their equal share in the trial
  games, 1.32 x in G4. Between rounds only: the same team may fix its bot.

### Andrei and Moto (scrimmage)
- (a) Andrei: self-escalating ladders, 80-85k on two-zone stores, answers within 150 ms; one store only; 74-90 % of
  its supply from the cheapest drill at +0.07-0.10 (cost 18.7-19.7). Moto: one sealed bid of 64-82 % of cash, once
  1.3 % over Andrei at 69 ms; 6- and 20-tick contracts at +0.4..+2.5, 12.6k units of overflow, price 37.5-37.8,
  rating 2.9-3.6.
- (b) auction: both pay more than a pair-buyer can (0.82-0.85 of cash). Let them have their store and take the
  partner they ignore: the unsold one-zone stores. Supply: Andrei queues at +0.1: list + 1 jumps it. Pricing: both
  are dear with mid ratings (best policy found +18 % / +26 % above theirs): the standing rule gains on them.
- (c) cheap-partner rule in G4: 203 (unsold, minimum bid) + 296 (the last two-zone store at 87k, visible 85,459
  standing) = 499 customers against 401 now and the room's best 443: +98 customers = +0.35-0.45M.
- (d) scrimmage only, and teams sandbag there (the ph0en1x seat did): weight low. The rule costs nothing in G2 / G3
  (the replay result is unchanged with it: 610 and 465).
- (e) static.

### rayman
- Visible high + 1 at 600-1,200 ms, 10 %-of-T contracts, 0.42-0.50 x the reservation price. Ranks 11.7-13.2 of 20 in
  the zoo. Nothing to add: the sealed limit beats a high + 1.

## 4. The room replay (MODELLED) and the minimax view

Customers won / of two stores. "top@79.2k" = the best store of the map sells for 79,200; x1.25 / x0.75 = every
recorded and standing bid scaled. Rooms' best houses: 545 (G2), 542 (G3), 443 (G4).

| variant | G2 | G3 | G4 | G3 top@79.2k | G2 x1.25 | G3 x1.25 | G4 x1.25 | G2 x0.75 | G3 x0.75 | G4 x0.75 | worst |
|---|---|---|---|---|---|---|---|---|---|---|---|
| now (`firstStoreBudgetFrac` 0.5, no lift) | 610 | 449 | 401 | 449 | 500 | 449 | 395 | 610 | 465 | 401 | 395 |
| `firstStoreBudgetFrac` 0.75 | 517 | 518 | 401 | 518 | 517 | 430 | 395 | 522 | 550 | 301 | 301 |
| `topLiftFrac` 0.75 | 610 | 465 | 401 | 465 | 517 | 465 | 395 | 610 | 465 | 301* | 301* |
| `topLiftFrac` 0.90 | 610 | 465 | 301* | 465 | 517 | 465 | 395 | 610 | 465 | 301* | 301* |
| lift 0.75 + cheap partner | 610 | 465 | 499 | 465 | 517 | 465 | 493 | 610 | 465 | 301* | 301* |
| lift 0.75 + cheap partner + dominant 1.2 @70,401 | 610 | 589 | 499 | 430 | 517 | 430 | 493 | 610 | 624 | 301* | 301* |
| dominant 1.2 @79,201 (instead) | 610 | 392 | 401 | 392 | 517 | 430 | 395 | 610 | 392 | 301* | 301* |
| follower (1.1 x standing, 0.5) | 517 | 449 | 401 | 449 | 407 | 449 | 395 | 517 | 465 | 401 | 395 |

\* one store only: the stylised rule holds out for the best store left with its second slot and never lowers its
sights. Spice's `guardReach` and its last-rounds rules should prevent this; it is a test, not a prediction
(spec item 3).

Reading: (i) lift 0.75 is never below now except the starred cells; (ii) the base fraction is not the lever; (iii)
the cheap-partner rule adds 98 customers in the scrimmage and nothing elsewhere; (iv) the dominant rule is +124
where the map has a dominant store and the room's top bid is the known 70,400, -35 when the room bids more, 0 on the
other maps; (v) hindsight best pairs: 610 (G2: #28 + #33), 589 (G3: #30 + #39), 504 (G4: #2 + #20): the full policy
reaches all three.

Sunday is expected to be one seat per team. Fewer ph0en1x and Razvan seats mean fewer 55-79k bids in the first half
and less squatting on the cheapest drill; about 13 unknown teams, several on the public bots, mean more covaliu-type
whole-budget bids on the top store. Both directions are covered by the x0.75 / x1.25 and top@79.2k columns.

## 5. The Sunday policy (numbered spec)

Every test: same seeds for both variants, `--grid seed=1..16`, paired difference of TOTAL score with a 95 % CI
(not the ratio mean), on the rooms `trialfield` (G2/G3 line-up) and `trialfield` one-seat-per-team (#132), the trial
map suite (#128) and finals40. DNQ (a round with no store) must be 0 in every run; for any change that can lower a
bid also run `team/reports/97/dnq_scan.py`.

### A. Defaults (static, good against the mixture)

1. **`topLiftFrac` 0 -> 0.75** (params: `bot/params/default.json`; code: `topLift`, `bot/internal/spice/auction_rush.go:93`;
   presets exist: `bot/params/c100-lift75.json`, `c100-lift.json` = 0.65). No logic change. Beats every visible
   non-answering store-1 bid measured up to 59k (Razvan, Diana trial, Team D, Team E, Regular). Expected: +16
   customers in G3 (+2.5 %), 0 in G2 / G4, +17 in the hot G2 room. Confidence: medium (one map, no cascade; #105
   measured the BASE fraction 0.75 at -7.5 % in control, which this is not). Pass: total score diff >= 0 at the lower
   CI bound on finals40 and trialfield one-seat, > 0 mean on trialfield; 0.65 as fallback if 0.75 fails on finals40.
   Do NOT ship 0.90 (G4: one store).
2. **Keep `firstStoreBudgetFrac` 0.50, `hiddenTargetMs` 175, `sealedBidSigma` 0.30, `guardMu` 0.1.** The base
   fraction is the price spice pays on every contested store 1 (G2: 0.65-0.75 = -93 customers). Confidence: high for
   G2-like rooms.
3. **Slot 2 must never stay empty while stores go unsold** (code: `guardWanted` / `guardReach`,
   `bot/internal/spice/auction_guard.go:166-266`; `guardHeldStrict`, `guardFailsafeRounds`). Logic to verify, and to add
   if missing: holding one store, when no rival bid stands on the round at our shot and the stores still to come
   that we can afford (cash - 2 wc against the prices rivals have shown, as `guardReach` computes) are not better,
   bid the minimum. Expected: removes the starred 301 cells (-100 customers each). Confidence: high that the case
   exists (G4: 5 unsold stores, G2: 4), unknown whether spice already handles it. Pass: in a trialfield scrimmage
   room (12 houses, 24 stores, #134's line-up) spice ends with 2 stores in 16/16 seeds.
4. **Cheap partner, holding no store** (new, behind a parameter, e.g. `cheapPartnerFrac` 0.15 and `cheapPartnerTol`
   0.65; code: next to `topLift`, hooked in the wanted test and `bidCap`). Rule: with no store and more than
   `dnqSafetyRounds` rounds left, a round on which no rival bid above `cheapPartnerFrac` x (free cash - 2 wc) stands
   at our shot is wanted when the store has >= `cheapPartnerTol` x the customers of the second best store still for
   sale; bid at most that fraction. It keeps the cash for one expensive store and fills a slot for almost nothing.
   Expected: +98 customers in G4 (+0.35-0.45M), 0 in G2 / G3. Confidence: low-medium (scrimmage only, 12 houses).
   Pass: trialfield scrimmage room > 0 at the lower CI bound; trialfield and finals40 not below 0 at the lower bound
   (slot discipline: it must not fill slot 1 with a mid store where late top stores go for 21-37k; in the replay it
   changed nothing in G2 / G3).
5. **Dominant store** (#131, idea #108; new parameters, e.g. `domRatio` 1.2, `domTopFrac` 0.833). Rule, holding no
   store: when the best store still for sale has >= `domRatio` x the customers of the second best, (i) the limit on
   every other store is free cash - 2 wc - T, no lift, where T = `domTopFrac` x (free cash - 2 wc) = 72,500 at 100k;
   (ii) on the dominant store, while a rival with no store and >= 80 % of its starting cash is left, bid sealed
   max(T, 1.1 x standing bid), at most free cash - 2 wc; otherwise the normal amount; (iii) then item 3 fills slot 2
   with the 13k left. T is 2,100 above the covaliu / ph0en1x formula 0.8 x (start - 12 % of start) and leaves 14.5k
   above working capital for a 13,001 leftover. Expected: +124..+140 customers on a G3-like map (+18 %); -35 if the room's top bid is
   79,200+; 0 on maps without a dominant store (G2, G4). Confidence: medium on the mechanism, low on the level of the
   room's top bid. Pass: on the m3 map of the trial suite and on trialfield-G3, > 0 at the lower CI bound against
   item 1 alone, with the imitation benchmark at alpha 0.8; and with it at alpha 0.9 the loss stays under 5 %;
   finals40 unchanged. If the alpha-0.9 test fails, ship it off (`domRatio` 0) and keep it as switch 9.
6. **Opening supply: keep `minCashDur` 5 / `fallbackDur` 5 and `workingCapitalTicks` 3.** MODELLED, one store, 14k
   after the sale, 30 ticks: 3-tick contracts (the benchmark) cost 28.5 per unit and end at 101k net worth; 5 ticks
   23.7 and 143k; 17 ticks (Razvan) 20.2 but 64 % fill, 141k; the longest duration the cash covers 131k. With 35k:
   17 ticks or the longest affordable 185-186k against 162k for 5 ticks. So: 5 ticks while cash is under about two
   ticks of revenue, then the longest duration the cash covers (each tick of duration saves 1 / (d (d - 1)) of the
   unit cost). MEASURED: delivered share 68-71 % for <= 5 ticks, 96-97 % for 16-50. No change; confidence medium.
7. **Drill premium: keep `busyPremium` 0, `maxPremium` 2, the learned bump.** On a squatted cheapest drill +2 is
   right (20.4 against 21.4 on the next drill), on a free one +0 (18.8). A fixed premium overpays in the one-seat
   room. Confidence: medium (activation rates are self-selected).
8. **Pricing: keep `maxUndercut` 0.15 and the horizon parameters.** Against fixed rivals 25 % under is +1.3..+2.5
   points better than 15 %, but game 1 (300 ticks, dumpers at cost) and reactive rivals reverse it.

### B. Between-round switches (S8 runbook; all keyed on our round-1 log through `arena/roundlog.py`)

9. **Top-store play.** Look at: the winning bid and its time on the store with the most customers; whether a store
   with >= 65 % of the second-best store's customers closed unsold or under 15k in the last 8 rounds; our customers
   against the room's top 3. If the top store had >= 1.2 x the next and sold for <= 0.72 of the starting cash and a
   cheap leftover existed: turn the dominant rule on (`domRatio` 1.2). If it sold above 0.76: leave it off. If no
   leftover existed: leave it off (392 alone is worse than a pair).
10. **Lift level.** If we lost >= 2 wanted store-1 rounds to a bid that stood above our limit and under 0.80 of our
    two-store cash, and still filled both slots: `topLiftFrac` 0.75 -> 0.80. If we ended with one store or paid the
    lift and then a leftover: back to 0.65.
11. **Timing.** Never later than 175 ms. If the runbook's margin rule raises `hiddenTargetMs`, note that beyond about
    180 ms Regular-type followers (183-398 ms) can answer: prefer the smallest shift that clears the margin.
12. **Supply.** Look at: our cost per sold unit against the cheapest list price, and the share of our contracts
    that waited more than one tick on the cheapest drill. Above 15 % waiting and cost > cheapest + 2.5: `busyPremium`
    2. Under 5 % waiting: leave at 0.
13. **Pricing.** Only if our stores reached rating 5 after tick 250 AND the zone-mates changed price fewer than 5
    times per 100 ticks (Razvan type): `maxUndercut` 0.15 -> 0.25. Otherwise unchanged.
14. **Weak neighbours.** Houses that ended round 1 under rating 2 or with empty shelves: raise the value of stores
    in their zones for the next round (the weak-house discount in `marginalCustomers`, `bot/internal/spice/auction.go:104`)
    by at most the measured median 1.14 x; never by name alone.
15. **What not to switch on.** Display names, and anything seen only in a scrimmage. In the scrimmage the
    "ph0en1x" seat ran a collapsed bot (rating 0.98, 200k) while its trial-server seats won; Diana's top bid moved
    from 0.48 to 0.66-0.78 of cash. In the finals the three rounds add up, so round 1 is played for real: round-1
    behaviour on the organizers' server outranks every scrimmage observation, and the trial server outranks the
    scrimmage.
16. **Round 3.** As the runbook says: the default unless round 2 with a switch beat round 1 on total score and DNQ
    stayed 0.

## 6. Caveats

- Replays have no cascade: the house spice beats keeps its cash and would bid again, so late prices are somewhat
  higher than replayed (the x1.25 column is the check).
- The stylised spice is not spice: wanted = within 10 % of the k-th best store still for sale by ex-ante customers,
  limit = `firstStoreBudgetFrac` x (cash - 2 x 6,500), pays the limit when contested. `guardReach`, the loss rules
  and the value model are not reproduced.
- The dominant-store gain rests on one map (G3) and one rival number (70,400, seen twice, verified by the
  coordinator). The cheap-partner gain rests on the scrimmage alone.
- Family rules for branches never observed (the sniper's cap, Team E's cap rule, Andrei's answer speed) are unknown;
  the imitation bots of #132 will have to guess them: test with the cap at 60k and at 70.4k.
- `team/reports/trial/scout1.md` (#134) did not exist when this was written. Its family map (`families-scout1.json` on
  card/134) agrees that Wildcard 2 runs Diana's bot ("teamA-v2") and labels ioan 1 as the trial Team D: if so, Team D
  bid early and visibly there (4-6 s) and starved its shelves, which changes nothing in the counters above.
