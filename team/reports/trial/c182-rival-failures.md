# Card #182: how the real rivals fail, what we can trigger, and gated vortex counters

Data: the six practice exports (g7, g12, g13, g17, g20 and g67 = Sunday40, 07:33 today, 19 houses), read with
`python3 -I` (`c182_rivals.py` per-team profile: auction spend, cash at tick 1, fill in ticks 1-20 and in the last 50,
price path, contract premium / duration / cancels, zone shares; plus the brief's `-bids.txt` / `-stores.txt`).
Engine checked in `SimulationEngine.java` (customer split 380-405, rating 495-560). Seat under test:
`--strategy auto --params bot/params/vortex-sunday.json`. Judged by P(1st) and margin (our score minus the best
rival's), worst room first, DNQ = 0.

## 1. Three structural facts that kill most "sabotage" ideas (checked in data + engine)

1. **Cash bleeding does not break good rivals.** Winners start PLAYING almost broke and still fill 100 % from tick 1:
   g67 aZ 1,181 cash at tick 1 (1st), g5 972 (2nd), Diana 1 156; g13 Diana 1/2/3 865/827/872 (1st, 2nd, 4th);
   g20 Stefan 1 596; g12 Diana 2 1,042 (1st). They open at price 55-64 (willing demand ~10 % of the pool, so a
   tiny stock fills it), then fall to ~29 by tick 50. Making a rival pay 10-20k more at the auction takes 10-20k off
   its score; the winning margins are 300k+. Card #79 measured budget drain at -0.5..-1.7 % for us.
2. **Price cannot steal customers.** A zone's customers are split by rating only
   (`customers = pop x rating / sum of ratings`, SimulationEngine.java:390-395); our price only changes our own units per
   customer. The rating price term is `0.05 x (avg - p) / avg` per tick with avg = the zone's sales-weighted price, and a
   full-fill store gets `+0.2 x 0.02 = +0.004` per tick. Undercutting a healthy neighbour by 10 % moves the zone average
   ~3 %, i.e. its rating ~-0.0015 + 0.004 > 0: nothing. Worked value (pop 500, 2 rivals at 5.0, margin ~6.9/customer/tick,
   400 ticks left): ~5-45 credits per tick of undercut against ~600 credits of margin given up. Price wars and
   rating squeezes are dead ends; I did not build one.
3. **No supply leak on Sunday40.** 7 drills, 12.6k units/tick; the busiest drill ended at 420 / 1,881 used in g67.
   Premium habits: median offer = list price (+0..+3), long contracts rolled and cancelled (aZ 616 of 640 cancelled).
   Nobody can be starved by drill blocking on this map (card #95/#153 cover the tight maps).

What does break houses in the data: **dead houses** (win stores, never stock), **one-store houses** and **unsold
stores**, the **tail panic** of 0-store houses, and **overpricing** (rating decay). The first three create the
near-monopolies that decide 1st place (card #175: "store selection" is 70 % of vortex's lost 1sts): g67's winner aZ
held store 34 (zones 7+8; zone 7's other two stores unsold: 58 % of zone 7) and store 27 (zone 11: 2 of 3 mates unsold,
53 %), bought for 95,013 and 836.

## 2. Rival families: rule, where it loses, can we trigger it?

| family (games) | auction rule (timing, fraction, cash left) | PLAYING rule | where it loses money or a store | trigger / exploit |
|---|---|---|---|---|
| **aZ / αZ / α** (g17 2nd, g20 2nd, g67 1st) | cheap 1-zone anchor early (836 at r7, bids 1.2 s and 0.6 s before the end), then one all-in late sealed bid on the top 2-zone store (95,013 = 95 % of cash); 1.2k left | opens 56-57, 29 by t50, 31 mid, 40 last ticks; 31-tick contracts rolled | nowhere visible; it relies on unsold zone-mates (luck of the order) | none: it is the bar. Deny its top store only by outbidding 95k ourselves (vortex already bids 88-96k on premiums) |
| **g5 / g4** (g67 2nd / 9th) | g5: open ladder from 9.86 s left in big jumps (4.8k -> 48k -> 85k), re-enters at 0.45 s with a higher sealed bid (91,103); lost 4 premium rounds (r9, r12, r20, r32) before winning r35; 972 left. g4: 50/107-credit claims at round open, won 2 stores for 107 and 4,693 | flat 31-35 | g5 shows its ceiling ~85k by 8.8 s left; whoever snipes above it wins. g4 only gets stores nobody wants | its ceiling is public: vortex's live-high model reads it already. Baiting it higher costs us the lead risk (leader cannot raise) for a 10-20k dent: no |
| **Durlea-1 / -2** (g67 4th / 11th) | D-1: two-step late bids (1.1 s, 0.57 s), modest (6.4k + 26.3k), 21k left. D-2: doubling ladder from the open (1.4k -> 75.5k), wins 1 store, then 1-4k bids in 8 later rounds, never a 2nd store | flat 29-32 from tick 0 (no high open) | D-2 one-store finish (1.49M) | passive: its 2nd slot stays empty -> more unsold stores late (liveOwnProb models this) |
| **Byte M3 Pro x5** (g7, g12, g13, g17, g67) | late snipers (0.05-0.5 s before the end), 20-50 % of cash; 0-store copies escalate at the tail (Byte 2: 32k -> 53k -> 28k -> 92.7k in r27-r38, one 1-zone store for 92.7k, 493k final) | prices 35-37 mid-game vs field 29-32; tick-5 shields at 124-129 in g7/g13 | tail panic overpay; ratings decay to 3.3-4.5 (g67), so their zone-mates get +3..8 % of the zone | passive: next to a Byte store is a good store; their 50 ms snipes top any bid we make visible (defence D1) |
| **Distilled Diana / Stefan / Erikobot** (g12, g13, g17, g20, g67) | Diana one sealed bid 1.47 s before the end, 85-86k on one 2-zone store, then a 4k 1-zone; 156 left. Stefan 0.47 s, Erikobot 0.44-0.97 s; Erikobot 2 one store (63k) | Diana undercuts mid-game (27-28) and holds 5.0, last-tick jumps (45-50 in g13/g17) | Erikobot one-store; g17 Erikobot-1/2 fill in the last 50 ticks 14 % / 43 % (stopped buying) | passive (one-store / late stock-outs) |
| **Echipa 13 / 14, Rival Leader, Sniper, Q Jumper** (g7, g12, g20, g67) | E13/14 climb at 1.45 s then jump at 0.3 s (86k -> 92.5k), then 1.5-3.2k 1-zone; Rival Leader bids at the open (31.6k won a 2-zone 958-pop store uncontested, g67 r10) | end-of-game jump to 52-62 | g12: all five ran cash to 0-4 and ended with 0 % fill in the last 50 ticks (rating 0.5); fixed by g67 | passive: earlier versions die mid-game (dead-rival detection in PLAYING already handles their zone-mates) |
| **ph0en1x** (g67) | main: all-in on rounds 1-2 (72k + 14k). ph0en1x 2/3: lowball claims at the open (57/123), won stores for 3.9k and 26.4k + 15.4k | ph0en1x 2/3: fixed price 25, **zero contracts**: fill 8-11 %, ratings 0.5-1.0 (g13 Bot 6/7 the same) | dead stores: their zone-mates (g67 zones 1, 5, 13) split the zone without them | **exploit: deadHouses** (below) |

## 3. Counters built and measured (all off by default, inert when off)

- **`deadHouses`** (new, `bot/internal/vortex/world.go` `deadOwner` / `listedDead`, test `c182_test.go`): names (or
  `prefix*`) of houses seen dead in an earlier round. During the auction their stores are not rivals in the store
  valuation (same path as #175's `deadBrokeRival`), so a store next to them is valued as the near-monopoly it becomes.
  Between rounds: put the dead houses of round N (fixed price, 0 contracts, rating < 1) in the params of round N+1.
  Empty list or no matching name = bit-identical.
- **`liveOwnProb 0.85`** (#175, existing): a store still to come is owned with prob 0.85 x rivals' free paying slots /
  stores to come (unsold-zone-mate exploitation; g67 had 8 of 40 unsold).
- **`deadBrokeRival 1`** (#175, existing): a rival whose cash after the auction is below one unit's price is dead.
- `nosnc` (vortex-sunday without `starveNoShield`), because of announcement #632 (scout: starveNoShield causes
  collapses in f40/adversarial rooms); informative only.

Rooms (league, map visible, T=500, 100 paired games per room = seeds 182100 + 182200 x 50):
`g67` = game 67 rebuilt with the #176 kit (`bot/rooms/g67`, fit pb20 field resized to 19 rivals, shift 0, tier error
-0.003 / +0.119 / -0.029 x cash); `g67d` = g67 with its 2 `bargain` houses replaced by zoo `idle` (2 dead houses like
ph0en1x 2/3); `pb20d` = trialfield-pb20 with `bargain=idle`; `s40g12d` = trialfield-s40-g12 with `trial-moto1=idle`;
guards pb20, pb17, s40g12, sv2, x-pb20, x-s40g12.

## 4. Results (lab league#11099-11118, 100 paired games per room, vs vortex-sunday)

Worst room first. Base = vortex-sunday P(1st) / margin; each counter as dP1 [95 %] / dmargin [95 %]. DNQ 0 in
every arm and room. "=" = bit-identical games (the knob did not fire).

| room | base P1 / margin | deadHouses `idle*` | liveOwnProb 0.85 | deadBrokeRival 1 | nosnc (no starveNoShield) |
|---|---|---|---|---|---|
| x-pb20 | 0.54 / +40k | = | -0.02 [-0.09,+0.05] / +9k | = | +0.00 / +1k |
| x-s40g12 | 0.72 / +233k | = | -0.07 [-0.15,+0.01] / -43k | = | -0.01 / -3k |
| pb17 | 0.79 / +466k | = | +0.02 / +25k | = | **-0.07 [-0.12,-0.02] / -51k [-86,-16]** |
| pb20 | 0.86 / +429k | = | +0.01 / +33k | = | -0.01 / -21k |
| pb20d (2 dead) | 0.86 / +406k | **-0.15 [-0.25,-0.05] / -163k [-257,-69]** | +0.04 [-0.03,+0.11] / +41k | = | = |
| g67 | 0.90 / +608k | = | +0.03 / **-60k [-112,-9]** | = | +0.00 / -7k |
| s40g12d (1 dead) | 0.90 / +726k | +0.00 / -8k | +0.03 / -2k | = | +0.00 / -0k |
| g67d (2 dead) | 0.91 / +513k | **-0.11 [-0.18,-0.04] / -85k [-160,-10]** | -0.01 / -2k | = | +0.00 / -2k |
| s40g12 | 0.94 / +787k | = | -0.02 / -47k | = | +0.00 / -9k |
| sv2 | 0.97 / +772k | = | +0.00 / -30k | = | -0.01 / -17k |

Reading:
- **deadHouses loses wherever it fires** (-0.11 and -0.15 P1). A dead neighbour is not an absent one: it keeps a share
  of the zone's customers by its 0.5 rating (500 x 0.5 / 5.5 = 9 % of a 2-store zone) and vortex's PLAYING dead-rival
  detection already prices against it. Valuing its zone-mates as monopolies makes vortex pay more (g67d spend 94.1k vs
  89.4k) for stores that are worse than the premium it would have bought. **Do not fill deadHouses on Sunday.** The knob
  stays in the code, off and inert, as the measured negative.
- liveOwnProb 0.85 (unsold zone-mates): no room gains P(1st) significantly; g67 margin -60k significant, x-s40g12 -0.07.
  Not shipping (same verdict as #175).
- deadBrokeRival 1: never fired (no sim rival ends the auction below one unit's price in these rooms; #175 saw it fire
  only in the escalated e-pb17 rooms, mixed).
- **nosnc (announcement #632): removing starveNoShield loses pb17 P1 -0.07 [-0.12,-0.02] / -51k**, everything else
  within +-0.01. On these 10 rooms starveNoShield should stay; weigh this against #139's f40/adversarial collapses.

**Verdict: no counter wins. Keep vortex-sunday.** The levers that exist (dead houses, unsold stores, one-store
houses, tail panic, overpricers) are already harvested by vortex's PLAYING-phase dead-rival detection and its DP; the
levers that would let us *trigger* failures (cash drain, price squeeze, supply blocking, ladder bait) are switched off
by the engine (section 1).


## 5. Defence: ways rivals can do this to vortex, and a test for each

| # | attack | vortex today | test |
|---|---|---|---|
| D1 | late sealed snipe over our snipe (Byte at 50 ms, g5 at 0.45 s, aZ at 0.63 s) | vortex snipes sealed ~175-700 ms out (`firstLeadMs` 700 before RTT is known): a 50 ms sniper with a higher cap wins regardless; a reactive 0.45 s sniper can see a 700 ms bid | `x-pb20`/`x-s40g12` (barbell 76,650 snipes) in this run; live: count rounds lost to a bid landing after ours (round-1 log) |
| D2 | dead/idle neighbour mis-valued (we pay for competition that never shows up) | counted as full rivals in the auction | `g67d`/`pb20d` above, `deadHouses` arm |
| D3 | cash-shield deadlock / starve near zero | `starveNoShield 2000` in vortex-sunday; #632 says it collapses 4/100 f40/adversarial games | `nosnc` arm here; #139's 52-room table |
| D4 | ladder bait to make us lead early (leader cannot raise) | immune: vortex never shows a bid before its sealed snipe (except `anchorFloorFrac` claims) | zoo `baiter` room (`--room-swap bargain=baiter`) |
| D5 | rating bomb: unpriced / price-1 neighbour drags the zone average | Bellman uses public zone price when visible; otherwise rivalAvg EWMA | zoo `unpriced`, `kamikaze`, `dumppin` rooms (#181 follower/dump stress) |
| D6 | supply pebble / drill cornering | `tightSupply` micro-tranches; irrelevant on Sunday40 | zoo `pebble`, `cornerer` on t24/m3 maps (tight drills) |
| D7 | 1-credit anchor trap / tail panic tie | `anchorFloorFrac 0.03`, `despJitter` shipped | `trialfield-pb17` tail, `crowded12` (#165) |

## 6. Reproduce

    python3 arena/vortex_round.py build-export --stores <brief>/game67-073345-stores.txt --map bot/maps/trial/s40.json \
        --config bot/maps/trial/s40.config.json --name g67 --card 182
    lab submit 182 --run league --cmd "python3 team/reports/trial/c182_place.py --games 50 --arms \
      vortex@params/vortex-sunday.json,vortex@params/c182/dead.json,vortex@params/c182/lop85.json,\
      vortex@params/c182/dbr1.json,vortex@params/c182/nosnc.json" \
      --grid scen=g67d,pb20d,s40g12d,g67,pb20,pb17,s40g12,sv2,x-pb20,x-s40g12 --grid seed=182100,182200 --cpus 4 --mem 6G
    python3 team/reports/trial/c182_place.py --pool <lab logs>
