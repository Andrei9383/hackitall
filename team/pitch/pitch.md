# Pitch: spice, the house that computes (10 minutes + 5 Q&A)

How to use: one `##` = one slide; the indented lines are what to say (about 50-60 s per slide). Every number has its
source in brackets: a card (`lab show <n>`), `team/insights.md`, a report in `team/reports/`, or this card's ablation
(`team/pitch/ablation.md`, rerun with `team/pitch/run-ablation.sh` + `python3 team/pitch/ablation.py`). Charts:
`team/pitch/ablation.png` (what each component is worth) and `team/pitch/field.png` (spice vs the rival ports).
Rubric: strategy and reasoning, technical depth, interpretation of results, Q&A.

---

## 1. The bet (0:00)

- Every team has the same coding agents, so most bots are one model's first idea of a good bot: bid a share of
  the cash, buy at the listed price, sell at cost x margin, constants picked by feel.
- We bet on three things instead: **compute, don't guess**; **a league, not opinions**; **measure every claim on
  games nothing was tuned on**.
- Result in one line: in one 20-house room with the three rival ports and the strongest bots we could build, spice finishes first on average on both map families (2.54 M vs 2.39 M for the next house on finals40, 0 DNQ), and switching all its components off costs it 41 % (finals40) to 54 % (likely maps) of its score [field runs 7279/7280, ablation].

> We read the engine's source (it is the final word), wrote our own copy of it, and let numbers decide every change.

## 2. What the game actually pays for (1:00)

- Score = net worth. Starting cash is 100k; **two well-run stores earn more than that in 50 ticks** and ~10x in 300
  ticks [team/strategy.md section 2]. So: operating profit decides, not the cash you keep, and **no store = DNQ**,
  which ranks below every classified team, and the standings sort by each team's *worst* round first [team/brief.md].
- The game length T is hidden and changes the regime: in a short game price for profit, in a long one for
  reputation (a 5.0 store gets up to 10x the customers of a 0.5 store). Same price policy, opposite results:
  profit pricing wins 50-tick games and loses 300-tick ones [#8, team/insights.md].
- Twelve engine rules nobody reads in the manual, e.g. a contract of D ticks delivers D-1; cancelling at
  endTick-1 refunds 2 ticks for 1 delivery; the drill queue sorts by offered price only [team/strategy.md R1-R12].

## 3. World model: one engine, calibrated live (2:00)

- One Go code base runs against the real server (live driver) and inside an in-process copy of the engine.
- What a player cannot read (demand per customer, elasticity k, rating scales, T) is **calibrated from our own
  sales and rating changes**: on a real log we recover demandPerCustomer 1.509 and k 2.99 (true 1.5 / 3.0) [#18].
- Every decision is a formula on that model: store value V = customers x margin x horizon; unit cost with the
  D/(D-1) rule; the value of one rating point W.

## 4. Auction: get two good stores, never zero (3:00)

- **Value-based sealed snipe**: the decisive bid lands ~175 ms before the deadline, after the last 250 ms
  broadcast, so nobody can answer it; its size comes from a first-price sealed-bid optimizer over a log-normal
  model of each rival's bid, capped by the store's opportunity cost [#60].
  Worth today: +12.2 % [+8.7, +15.7] of total score on the finals40 maps, +7.8 % [+4.0, +11.5] on the likely maps [ablation].
- **Guard rules**: panic only when the stores left could all go to rivals' free slots; follow the room's price on
  comparable stores; don't fill a slot with a leftover while a better store is reachable [#57 #61 #72].
  Worth: +1.4 % [-0.6, +3.4] on finals40 (not significant), +5.6 % [+2.9, +8.2] on the likely maps. All of it is rule 2, slot discipline: rules 1 and 3 add nothing measurable since auction v2 (within 223 credits over 512 games). The slot-1 budget guard of #63: +5.7 % [+2.7, +8.7] finals40, +2.1 % (n.s.) likely [ablation].
- **Never DNQ**: 0 DNQ in 3,840 rival-room games at T=500 [#97].
- On the real engine the late bid round trip is <= 10 ms and lands 172-177 ms before the deadline (p5), 0
  expired bids, even with 1,000 GET/s of lock spam on the server [#97].

## 5. Pricing: profit now + the value of reputation (4:00)

- Each tick, per store, an exact search: this tick's profit + W x the rating change the price causes, with the
  engine's rounding, our own units in the zone average, shield prices when the shelf is empty.
- Beat the closed form by +10 % / +30 % / +33 % at T = 50 / 200 / 500 when it went in [#20].
  Worth today: +21.7 % [+19.3, +24.0] (finals40) / +12.5 % [+11.4, +13.6] (likely), the most valuable single piece of the bot, for the reputation term, +0.4 % / -0.1 %, about nothing on these maps for pricing v2 (soft horizon, censored
  ratings, joint pricing of our own stores) [ablation].

## 6. Supply: pay for priority only where it buys something (4:45)

- Sign at PLAYING tick 0 (the drills are empty to everyone then); cancel every contract at endTick-1 (2 ticks
  refunded for 1 delivery); size contracts so the shelf never overflows [#21 #56].
- Telemetry said 71 % of our supply premiums bought nothing (the contract would have activated at the listed
  price): we dropped flat premiums and keep them only on maps where supply is scarce [#95 #101].
  Worth today: cancel at endTick-1 +6.0 % [+3.6, +8.4] / +5.1 % [+3.3, +7.0]; no flat premiums +3.7 % [+2.7, +4.8] / +5.2 % [+4.6, +5.8]; supply v2 +1.2 % / +0.7 %. The scarce-map switch is 0 on these maps by design: it fires only on starved maps, where it was +34.7 % [#101] [ablation].

## 7. How we measured (5:30)

- **Fast simulator**: the engine's physics in Go, a 20-house 300-tick game in ~4 ms [#8, #85]; replaying real
  matches gives **0 divergences** on 8 real matches [#15].
- **A zoo of 75 strategies**: bots written from the public docs by other models (vanilla-opus / -gemini v1-v3),
  **ports of three rival teams' public bots** (covaliu, GTA67, Ra7van) [#75 #76 #88 #89 #102 #103], adversaries
  (rushers, snipers, whales, dumpers, cartels) and broken bots (crash, time-out, never serves) [#48 #81 #99 #106].
- **Paired A/B on total score**: the same games with and without a change, 95 % interval over games; the 21 rival
  rooms count as ~2 independent samples, so depth beats breadth [#81, team/reports/2026-12-05-noise-floor.md].
- **The sim has no noise of its own (A/A = 0); the real engine has ~15 % per match** from millisecond races: we
  use the sim for effect sizes and the engine for fidelity and breakage [#81].
- **Fresh seeds for every claim**: the one change tuned on its own seeds (#63) lost half its gain on new seeds;
  the ones judged on held-out seeds kept theirs [#81].

## 8. Results: what each piece is worth (6:30)

- Chart: `team/pitch/ablation.png`. Spice vs spice with one component off, T=500, the same 128 games each,
  finals-like maps and the "likely" maps, a control room and a Sunday-like diverse room.
- Pricing and the auction carry most of it: reputation pricing +21.7 % / +12.5 %, auction v2 +12.2 % / +7.8 %
  (finals40 / likely).
- Then a set of 4-6 % pieces: cancel at endTick-1 (+6.0 / +5.1 %), slot discipline (+1.4 n.s. / +5.6 %), the slot-1
  budget guard (+5.7 / +2.1 n.s.), no flat supply premiums (+3.7 / +5.2 %); supply v2 about +1 %.
- They compound: **everything off, spice scores 41 % less on finals40 and 54 % less on the likely maps** (spice =
  1.69x / 2.18x its stripped self).
- Things that measure ~0 here and why we keep them: pricing v2 (hidden-T and rating-cap corner cases), the
  scarce-map premium switch (fires only on starved maps), the tail-aware snipe lead (only matters under jitter).
- Reading the rooms: the control room is the clean one; the diverse room is noisier and seats 25 % spice snapshots,
  which is why slot discipline reads -1.4 % there on finals40 [#105]. Full table: `team/pitch/ablation.md`.

## 9. Results: against the field (7:30)

- Chart: `team/pitch/field.png`. One 20-house room with the three rival ports, the strongest zoo bots and the
  worst rivals we found, 128 games on each map suite.
- finals40: spice 2.54 M, mean rank 2.45 of 20, first in 44.5 % of games; next barbell 2.39 M (our own top-store
  sniper family, the best non-spice bot we found [#106]); the best rival port, covaliu, 1.93 M (spice +32 %); the
  bots other models wrote from the docs 1.0-1.6 M.
- likely maps: spice 2.56 M, rank 3.12, first in 35 % of games; barbell 2.23 M; covaliu / vanilla-gemini-v3 2.0 M.
- Spice: 0 DNQ in 256 games. (GTA67's port runs with flags we guessed, 0.2 M: not their real strength [#88].)
- Real engine (Java server, 20 bots): rank 1 in 7 of 8 matches (the 8th rank 2 by 12k), 2 stores every time,
  mean 286k vs the best rival's 272k [#74]; auction v2 alone +19.5 % on the engine, 6/6 rank 1 [#62].

## 10. What we tried and threw away (8:15)

- Negative results are half the work, and they are why the bot is simple where it is simple:
  - follower-aware pricing: the effect the research predicted is not in the engine (-1.4..-3.4 %) [#77];
  - budget-drain bids and earlier snipes: the engine never lets an earlier bid win on timing [#79];
  - a per-rival contest model: nothing to switch on [#86]; early "insurance" bids: they block our own late bid [#48];
  - "buy everything first, sell at double": impossible literally (one tick of all drill capacity costs 105-330k)
    and the feasible versions help us [#93].

## 11. Sunday: operations and three rounds (9:00)

- Rehearsed at real speed with kill -9 in the auction and in PLAYING, a cut stream, a second stream, 429s:
  restart to first decision in 1.3-1.8 s [#18 #64]; network hardening for the snipe [#65].
- The worst classification counts first, so a store every round comes before any score [team/brief.md, #97].
- Between rounds: the round log fits the room (prices, rivals' auction behaviour), we re-tune parameters only;
  the code is frozen [#18 #82, plan S8].
- Close: a bot that computes, measured on games it never saw: first in a room of the best rivals we could port or build, and we can say what every piece of it is worth.

---

## Q&A crib: the 10 likeliest questions

1. **Why simulate instead of testing on the real server?** No access before Sunday, and the real engine has ~15 %
   run-to-run noise per match from millisecond races [#81]: 8 engine matches cannot see a 10 % change. The sim
   replays real matches with 0 divergences [#15], so it measures effects; the engine checks breakage and timing.
2. **How do you know the zoo looks like the real field?** We don't fully. That is why it has bots written by
   other models from the public docs, ports of three rival teams' public code, adversaries built to hurt us, and
   faulty bots; and why the diverse room draws a new field every game [#105]. Results are reported per room.
3. **What if T is very short (50 ticks)?** The price is then a visible share of the score; the auction cap is
   T-aware, prices switch to profit, and the guard rules gain +3..+7 % at T=50 too [#61]. Penny bidders win short
   games [#38]; spice does not overpay where it can know nobody else bids [#81].
4. **Your snipe lands 175 ms before the deadline. What if the network is bad?** The lead adapts to the measured
   round trip and its tail [#65]; on the engine the landing margin p5 was 172-177 ms with 0 expiries [#97].
   Under jitter 150 ms / skew 200 ms: the snipe's edge mostly goes: auction v2 is worth +2.7 % [-0.9, +6.4] in that room instead of +12.8 %, and the tail-aware lead does not win it back (+0.3 %, n.s.). So on Sunday we measure round trip and clock offset before round 1 (plan S8) [ablation].
5. **What is the single most valuable component?** Reputation pricing: +21.7 % on finals40, +12.5 % on the likely maps. Then auction v2 (+12.2 / +7.8 %). A bot that prices for profit alone wins short games and loses long ones [#8] [ablation].
6. **Isn't hidden-window sniping just exploiting the server?** It is the rules as written: deadlines never
   extend, round state is broadcast every 250 ms, the highest bid wins [team/strategy.md R9]. Any team could do it;
   the work is in sizing the bid (the sealed-bid optimizer).
7. **How do you avoid ending with no store (DNQ)?** Slot-aware panic, a failsafe minimum bid, and a desperate
   full-cap bid when chances run out: 0 DNQ in 3,840 rival-room games [#97].
8. **How much of this is tuned to your own test seeds?** Every number here is on seeds nothing was tuned on
   (31000+ for this ablation); the one change tuned on its own seeds shrank by half on fresh ones and we say so [#81].
9. **What beats spice?** One tuned early store rusher costs us -3..-5 %; a top-store sniper (barbell) about what a
   spice clone costs [#99 #106]. Losses come from the auction (which stores we end with), never operations [#48].
10. **What would you do with another week?** Measure tick-0 timing on the real server (being first on the drills
    was worth +7..+23 % in 3 engine pairs) [#81 #104]; a liveness term for rivals that never bid [#81]; and
    learning the room's bid profile across the three rounds [#92].
