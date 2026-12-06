# Card #175: why vortex-sunday is not 1st, and three gated fixes

Seat under test: `--strategy auto --params bot/params/vortex-sunday.json` (vortex). Judged by P(1st) and margin (our
score minus the best rival's), paired games, 95 % intervals, worst room first, DNQ must stay 0.

## 1. Forensics (100 games per room, seed 175000, same settings as c172_place / c177_place)

Data: `league --out --bid-log` per room (`team/reports/trial/c175_run_room.py`), analysed by `c175_analyze.py`
(per-game table `c175-games.csv`: the 264 games where vortex-sunday was not 1st), `c175_stores.py <jsonl> <game>`
(every store of one game: round, price, winner, demand pool, operating profit, owned zone-mates), `c175_slots.py`,
`c175_dead.py`, `c175_deadmate.py`.

How a loss is split. Score is roughly start cash + sum over our stores of (revenue - supply - price paid + end
refund + stock value). For us and for the best rival, with U, W = operating profit of the two stores (before the
auction price) and P, Q = their demand pool (units their customers want at price 0, over the game):

- auction price = winner's price paid - ours
- store selection = (P - Q) x W / Q (our stores simply have fewer customers wanting to buy)
- play efficiency = U - P x W / Q (profit per unit of demand pool: pricing, supply, rating)

The three add up to the operating gap. A game's mode is its most negative part, with overrides: one store held;
cash-shield deadlock (>= 100 zero-demand ticks on our stores); rival monopoly (store selection, and the winner holds a
store whose zone-mates all ended unowned).

### Failure modes (games not 1st, vortex-sunday)

| room | P1 | not 1st | store selection | rival monopoly | cash-shield deadlock | play efficiency | one store | auction price |
|---|---|---|---|---|---|---|---|---|
| pb20 | 0.88 | 12 | 9 | 1 | 0 | 2 | 0 | 0 |
| pb20s | 0.88 | 12 | 10 | 1 | 0 | 1 | 0 | 0 |
| pb17 | 0.78 | 22 | 12 | 2 | 3 | 3 | 0 | 2 |
| s40g12 | 0.93 | 7 | 5 | 0 | 0 | 2 | 0 | 0 |
| sv2 | 0.86 | 14 | 8 | 0 | 3 | 0 | 3 | 0 |
| b60-s40g12 | 0.81 | 19 | 3 | 0 | **15** | 1 | 0 | 0 |
| e-pb17-p25 | 0.58 | 42 | 38 | 2 | 0 | 2 | 0 | 0 |
| e-pb17-p40 | 0.58 | 42 | 37 | 4 | 1 | 0 | 0 | 0 |
| x-s40g12 | 0.65 | 35 | 19 | 0 | 2 | 13 | 1 | 0 |
| x-pb13 | 0.41 | 59 | 45 | 1 | 3 | 10 | 0 | 0 |
| **all** | | **264** | **186** | 11 | **27** | 34 | 4 | 2 |

Margin lost (sum of gaps in those games): store selection -125.9M (mean -677k), cash-shield deadlock -28.9M (mean
**-1,072k**, the largest per game), rival monopoly -7.8M (-707k), play efficiency -5.0M (-148k), one store -3.9M
(-983k), auction price -0.1M.

What each mode is (checked game by game, not taken from earlier reports):

1. **Store selection (186 games): our stores have a smaller demand pool than the winner's.** Price paid is not the
   problem (auction part about -25k of a -250k..-900k gap) and our play is *more* efficient per pool unit in the
   pb20/pb17/s40 rooms (+55k..+225k). vortex's usual portfolio is the best two-zone store at 88-96k plus a leftover
   one-zone store for 4-8k bought around round 21-34; in losses that leftover sits in fully contested zones (3 of 3
   zone-mates owned) and makes ~650-700k, while the winner's second store makes 880k+. Sub-causes:
   - **Dead rivals (e-pb17 rooms, the new worst realistic room):** escalated rivals bid all their cash and can never
     buy stock; other stores in their zones become monopolies. The winner shares a zone with such a dead store in
     38 of 42 (p25) and 41 of 42 (p40) losses, we in 20 / 34 of them. vortex's valuation counts every owned rival
     store as a full rival (world.go `economicPi` / `expectedCustomers`). (Coordinator's diagnosis, confirmed.)
   - **Unsold zone-mates (pb20 family, pb17):** 5-10 of 40 stores go unsold (one-store bots, broke houses), mostly the
     last rounds. vortex's `ownProb` = min(1, houses x slots / stores) = 1, so it never prices that in. Partly luck:
     the auction order is a server hash order, not visible in advance.
   - **Barbell snipes (x rooms):** the 3 barbells snipe the top premium stores at a fixed 76,650 and anchor one at
     2,000; vortex bids 38-54k on those rounds, loses them, then pays 96k for a lesser premium.
2. **Cash-shield deadlock (27 games, biggest per game):** vortex spends 96.5k of 100k (60k start: everything above the
   reserve), enters PLAYING with 245-3,500 cash, signs one small contract, and once the 60 units arrived it shields
   them (price 125 = 2 x reservation, zero demand) with nothing incoming and no cash to buy more. Example x-s40g12
   game 17: 60 units on each shelf, price 125, balance 245 from tick 6 to tick 110, rank 2 (-367k). b60-s40g12: 15 of
   19 lost 1sts (gaps -1.1M..-3.3M), pb17 3, x-pb13 3, sv2 3. The earlier fix `lowCashNoShield` (never shield below
   12k) removed the shield also while supply was still arriving, and lost P1 (#172).
3. **Play efficiency (34 games, mostly x-s40g12 and x-pb13):** winner's revenue per unit sold is 1-2 credits above
   ours at equal fill (1.00) and capture (sold / pool 0.43-0.44): x-s40g12 33.6 vs 34.9, sv2 35.0 vs 36.9, pb17 33.0
   vs 34.7, pb20 30.8 vs 31.7. Confounded by the winners' less contested zones, so only a lead. Pricing is card
   #174's: noted there (lab note #607), not coded here.
4. One-store endings (4, sv2 3) and auction price (2): small.

## 2. Fixes (bot/internal/vortex, all off by default; vortex-sunday.json unchanged)

| param | what | where | test |
|---|---|---|---|
| `starveNoShield` (credits) | never shield a store that has stock when cash < this and no active, queued or just-signed contract will bring it more units | pricing.go `finalSearch`, supply.go `incoming` | `TestC175StarveNoShield` |
| `deadBrokeRival` (x cheapest supplier price) | during the auction, a rival whose cash is below this can never buy a unit: its stores are not rivals in `economicPi` / `expectedCustomers` (only when rival balances are known) | world.go `deadOwner` | `TestC175DeadBrokeRival` |
| `liveOwnProb` (fill factor) | during the auction, a store still to come is owned with probability min(1, this x free slots of rivals that can pay / stores to come) instead of 1 | world.go `liveOwnProb` | `TestC175LiveOwnProb*` |

Replays of single games (league --only, seed 175000): `starveNoShield` 2000 turns x-s40g12 game 17 from rank 2
(2.77M) to rank 1 (3.64M); b60-s40g12 games 1 / 3 / 8 from rank 8 / 17 / 13 to rank 1; sv2 games 14 / 71 / 87 from
rank 4 / 2 / 2 to rank 1. It does nothing in the sv2 games with 31-41 zero-demand ticks (not a deadlock).

## 3. Placement (lab, league via c177_place.py, 100 paired games per room per seed)

Forensics and fix development used seed 175000; the fixes were measured on seed 175100 (batch 1: dbr1, dbr25,
lop85, dbr1+lop85; batch 2: snc2k, snc10k, snc2k+dbr1, snc2k+dbr1+lop85) and confirmed on a fresh seed 175300
(batch 3: snc2k, snc2k+dbr1). Runs: league#10789-10802, #10873-10886, #10887-10900.

Pooled over both seeds where an arm ran twice (pairs by seed and game; `c175_pool.py`). Worst rooms first.
snc2k = vortex-sunday + `starveNoShield` 2000; dbr1 = `deadBrokeRival` 1; lop85 = `liveOwnProb` 0.85.

| room | sunday P1 / margin (n) | c175-snc2k - vortex-sunday: dP1 [95 %] / dmargin [95 %] (n) | c175-snc2k-dbr1 - c175-snc2k: dP1 [95 %] / dmargin [95 %] (n) | c175-dbr1 - vortex-sunday: dP1 [95 %] / dmargin [95 %] (n) | c175-lop85 - vortex-sunday: dP1 [95 %] / dmargin [95 %] (n) |
|---|---|---|---|---|---|
| e-pb17-p25 | 0.58 / +261k (200) | +0.01 [-0.00, +0.02] / +2k [-0, +4] (200) | +0.04 [-0.03, +0.11] / +36k [-131, +202] (200) | +0.09 [-0.01, +0.19] / +113k [-102, +328] (100) | +0.05 [-0.03, +0.13] / +66k [-168, +299] (100) |
| e-pb17-p40 | 0.53 / +133k (200) | +0.00 [+0.00, +0.00] / +24k [+1, +46] (200) | -0.04 [-0.11, +0.03] / -194k [-436, +47] (200) | +0.02 [-0.08, +0.12] / -91k [-435, +252] (100) | +0.01 [-0.07, +0.09] / +52k [-149, +253] (100) |
| x-pb13 | 0.40 / -219k (200) | +0.00 [+0.00, +0.00] / +7k [-4, +19] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (100) | +0.01 [-0.07, +0.09] / +38k [-70, +147] (100) |
| vtx3-pb20 | 0.26 / -315k (200) | +0.00 [+0.00, +0.00] / +4k [-3, +10] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (100) | +0.03 [-0.07, +0.13] / +34k [-90, +157] (100) |
| x-pb20 | 0.57 / +44k (200) | +0.01 [-0.00, +0.01] / +3k [-3, +8] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (100) | +0.00 [-0.09, +0.09] / -16k [-71, +39] (100) |
| x-s40g12 | 0.64 / +164k (200) | +0.02 [+0.00, +0.04] **+** / +14k [+1, +27] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (100) | +0.03 [-0.05, +0.11] / +22k [-60, +103] (100) |
| pb17 | 0.77 / +499k (200) | +0.01 [-0.00, +0.01] / +8k [+0, +17] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (100) | -0.03 [-0.10, +0.04] / -75k [-258, +108] (100) |
| b60-s40g12 | 0.80 / +441k (200) | +0.15 [+0.10, +0.20] **+** / +350k [+248, +452] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (100) | +0.02 [-0.03, +0.07] / +70k [-70, +211] (100) |
| pb20 | 0.86 / +390k (200) | +0.01 [-0.00, +0.02] / +8k [-3, +18] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (100) | +0.02 [-0.03, +0.07] / +42k [-29, +112] (100) |
| pb20s | 0.85 / +389k (200) | +0.01 [-0.00, +0.03] / +7k [-4, +18] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (100) | +0.03 [-0.01, +0.07] / +39k [-29, +107] (100) |
| pb13 | 0.88 / +1078k (200) | +0.01 [-0.00, +0.01] / +8k [+1, +16] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (100) | -0.01 [-0.08, +0.06] / -90k [-224, +43] (100) |
| sv2 | 0.96 / +754k (200) | +0.00 [+0.00, +0.00] / +19k [+2, +36] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (100) | -0.02 [-0.05, +0.01] / -41k [-121, +39] (100) |
| s40g12 | 0.95 / +833k (200) | +0.01 [-0.00, +0.01] / +6k [-4, +15] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (100) | +0.02 [-0.01, +0.05] / +22k [-55, +98] (100) |
| s40g7 | 0.94 / +662k (200) | +0.01 [-0.00, +0.01] / +8k [-2, +18] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (200) | +0.00 [+0.00, +0.00] / +0k [+0, +0] (100) | -0.02 [-0.05, +0.01] / -58k [-123, +8] (100) |

Confirmation seed 175300 alone (c172_place --pool):

| scenario | games | vortex@params/vortex-sunday.json P1 / margin | vortex@params/c175-snc2k-dbr1.json P1 / margin | vortex@params/c175-snc2k.json P1 / margin | vortex@params/c175-snc2k-dbr1.json - vortex@params/vortex-sunday.json: dP1 [95 %] / dmargin [95 %] | vortex@params/c175-snc2k.json - vortex@params/vortex-sunday.json: dP1 [95 %] / dmargin [95 %] |
|---|---|---|---|---|---|---|
| x-pb13 | 100 | 0.35 / -252k | 0.35 / -251k | 0.35 / -251k | +0.00 [+0.00, +0.00] / +0k [-1, +1] | +0.00 [+0.00, +0.00] / +0k [-1, +1] |
| x-s40g12 | 100 | 0.69 / +209k | 0.71 / +220k | 0.71 / +220k | +0.02 [-0.01, +0.05] / +11k [-5, +27] | +0.02 [-0.01, +0.05] / +11k [-5, +27] |
| x-pb20 | 100 | 0.58 / +48k | 0.58 / +49k | 0.58 / +49k | +0.00 [+0.00, +0.00] / +0k [-0, +0] | +0.00 [+0.00, +0.00] / +0k [-0, +0] |
| pb20 | 100 | 0.86 / +379k | 0.86 / +379k | 0.86 / +379k | +0.00 [+0.00, +0.00] / +1k [-1, +2] | +0.00 [+0.00, +0.00] / +1k [-1, +2] |
| pb20s | 100 | 0.83 / +391k | 0.84 / +394k | 0.84 / +394k | +0.01 [-0.01, +0.03] / +3k [-1, +6] | +0.01 [-0.01, +0.03] / +3k [-1, +6] |
| pb17 | 100 | 0.72 / +398k | 0.72 / +402k | 0.72 / +402k | +0.00 [+0.00, +0.00] / +4k [-1, +9] | +0.00 [+0.00, +0.00] / +4k [-1, +9] |
| pb13 | 100 | 0.86 / +1119k | 0.87 / +1129k | 0.87 / +1129k | +0.01 [-0.01, +0.03] / +10k [-3, +22] | +0.01 [-0.01, +0.03] / +10k [-3, +22] |
| s40g12 | 100 | 0.94 / +823k | 0.95 / +829k | 0.95 / +829k | +0.01 [-0.01, +0.03] / +6k [-7, +19] | +0.01 [-0.01, +0.03] / +6k [-7, +19] |
| s40g7 | 100 | 0.93 / +714k | 0.94 / +723k | 0.94 / +723k | +0.01 [-0.01, +0.03] / +9k [-6, +25] | +0.01 [-0.01, +0.03] / +9k [-6, +25] |
| sv2 | 100 | 0.97 / +774k | 0.97 / +784k | 0.97 / +784k | +0.00 [+0.00, +0.00] / +11k [-4, +25] | +0.00 [+0.00, +0.00] / +11k [-4, +25] |
| vtx3-pb20 | 100 | 0.25 / -324k | 0.25 / -318k | 0.25 / -318k | +0.00 [+0.00, +0.00] / +7k [-7, +20] | +0.00 [+0.00, +0.00] / +7k [-7, +20] |
| b60-s40g12 | 100 | 0.76 / +390k | 0.95 / +757k | 0.95 / +757k | +0.19 [+0.11, +0.27] **+** / +367k [+233, +500] | +0.19 [+0.11, +0.27] **+** / +367k [+233, +500] |
| e-pb17-p25 | 100 | 0.56 / +228k | 0.57 / +191k | 0.57 / +231k | +0.01 [-0.10, +0.12] / -38k [-298, +222] | +0.01 [-0.01, +0.03] / +3k [-1, +6] |
| e-pb17-p40 | 100 | 0.56 / +270k | 0.46 / +11k | 0.56 / +278k | -0.10 [-0.21, +0.01] / -259k [-627, +109] | +0.00 [+0.00, +0.00] / +8k [-0, +17] |

Reading:
- **starveNoShield 2000 is the fix.** b60-s40g12 P1 +0.11 (seed 175100) and +0.19 (seed 175300), pooled **+0.15
  [+0.10, +0.20], margin +350k [+248, +452]**. In no room does it lose P1 (every cell +0.00..+0.02) or margin (every
  pooled cell >= 0, several significantly positive: x-s40g12 +0.02 / +14k, e-pb17-p40 +24k, sv2 +19k, pb13 +8k).
  DNQ 0, one-store counts unchanged. `starveNoShield` 10000 was identical to 2000 at seed 175100.
- **deadBrokeRival does not hold up.** It changes nothing outside the escalated e-pb17 rooms (bit-identical: there
  the rivals never fall below a supplier price during the auction). In e-pb17 it was +0.09 (p25) / +0.02 (p40) on seed
  175100 but +0.01 / **-0.10 [-0.21, +0.01], -259k** on seed 175300; pooled over snc2k: p25 +0.04 [-0.03, +0.11],
  p40 -0.04 [-0.11, +0.03] / -194k. The diagnosis is right (winners sit next to dead rivals in 38-41 of 42 losses),
  but making vortex value those stores higher makes it pay more (spend 85k -> 91-93k) for an edge the rivals'
  deaths give away at random. Not shipped.
- **liveOwnProb 0.85: noise** (+-0.03 everywhere, pb17 -0.03, s40g7 -0.02 / -58k, pb13 -90k margin). Not shipped.
- The worst realistic rooms stay e-pb17-p40 (0.53) and e-pb17-p25 (0.58), then pb17 (0.77) and b60 (0.80 -> 0.95 with
  the fix). Their dominant mode (store selection next to dead rivals / unsold zone-mates) is not fixed here.

## 4. Recommendation

Ship **`bot/params/c175-snc2k.json`** (= vortex-sunday.json + `"starveNoShield": 2000`) as the Sunday seat:
`--strategy auto --params bot/params/c175-snc2k.json`. It fixes the cash-shield deadlock (vortex's biggest
per-game loss, -1.07M on average), gains b60-s40g12 +0.15 P1 / +350k and costs nothing in any of the 14 rooms on two
seeds. The logic is live-safe: it reads only our balance and our contracts (active / queued / signed this tick).
vortex-sunday.json itself is unchanged; copying the one line into it is the team's call.

Not shipped: `deadBrokeRival` (inconsistent across seeds, -0.10 on e-pb17-p40 at seed 175300), `liveOwnProb`.
Pricing lead for #174 (revenue per unit 1-2 credits below the winners at equal fill) is in lab note #607.

## Reproduce

    cd bot && go build -o league ./cmd/league && cd ..
    python3 team/reports/trial/c175_run_room.py pb17 100 175000 vortex@params/vortex-sunday.json /tmp/pb17.jsonl --bid-log
    python3 team/reports/trial/c175_analyze.py /tmp/*.jsonl        # modes per room, writes c175-all-games.csv
    python3 team/reports/trial/c175_stores.py /tmp/pb17.jsonl 72   # one game, store by store
    lab submit 175 --run league --cmd "python3 team/reports/trial/c177_place.py --games 100 --seed 175300 \
      --arms vortex@params/vortex-sunday.json,vortex@params/c175-snc2k-dbr1.json,vortex@params/c175-snc2k.json" \
      --grid scen=e-pb17-p25,...,pb13 --grid batch=3 --cpus 4 --mem 6G
    python3 team/reports/trial/c175_pool.py <lab logs>
