# Card #148: top1SealedCap (win a standout #1 store against a 70.4k sealed bench bid)

Branch `card/148` (on top of #131, merged). Code: `bot/internal/spice/auction_top1.go`, hooks in `auction.go`
(decisive bid, report) and `auction_guard.go` (`v2Worth` -> `v2WorthGate`), tests `auction_top1_test.go`, presets
`bot/params/c148-*.json`, paired A/B driver `team/reports/trial/top1_ab.py`. **Off by default** (`top1Frac 0`):
with it off the auction is the base's, bit for bit (section 4).

## TL;DR

(filled below)

## 1. The rule

Holding no store with two slots (`maxStores == 2`, nothing owned or led, not desperate, starting cash known), on
the best unsold store by our profit per tick (`v2Pi`, rank 0 among every store not sold, closed or ours), when all of:

1. **standout**: pi_1 / pi_3 >= `top1Standout` (1.25); pi_3 = the third-best unsold store, this one included
   (t40c 1.37 at the start; t40a 1.14, t24 1.02, t26 1.05);
2. **slot-2 affordability**: the cheapest predicted price of an *acceptable* second store (an alternative with
   pi >= `top1AccFrac` x pi_3, 0.5: crumbs at the minimum bid do not count) <= `top1Slot2Frac` x (free - 2 wc).
   The price is v2Worth's own for that alternative: the I18 ladder's `ladderAltPrice` when the ladder is on, else
   the top rival's predicted bid, the minimum bid for a guaranteed leftover;
3. **room heat** (closed and open rounds, v2's log of leaders; names only to count distinct houses): >= K distinct
   rivals won or led a round at >= `top1HeatFrac` (0.48) x the starting cash, K = `top1HeatK` (2), +1 in rooms of
   >= 15 houses; and >= 2 rivals with a free slot still hold >= `top1HeatCash` (0.55) x the starting cash;

Option (`top1CheapN` > 0, default 0; added after the first results, section 3): condition 2 also needs at least
that many closed rounds of an acceptable store (expected customers when last open >= `top1AccFrac` x those of the
third-best unsold store) that went unsold or sold within what a top store won at the floor leaves for slot 2
(free - 2 wc - 0.72 x the starting cash). The count is reported (`top1_on_cheap`) even when it does not gate.
Option (`top1MinG` > 0, default 0; added after the first results): condition 2 also needs at least that many
guaranteed leftovers (v2Worth's g = stores left - 1 - the rivals' free slots: stores that go unsold even if every
rival fills both slots), i.e. a room too small to buy every second store.

then v2Worth's slot-cap share for that store rises from `firstStoreBudgetFrac` 0.50 (or #131's lift, if larger)
to `top1Frac` (0.835), and the decisive bid is at least min(cap, `top1FloorFrac` (0.72) x the starting cash).

Safety, by construction:
- `top1Frac 0` returns before anything is evaluated: no report key, no change (section 4, unit test
  `TestTop1NoOpWhenOff`).
- The slot cap only ever LOWERS v2Worth's `avail` = free - 2 wc - reserve, where reserve = the cheapest
  alternative's predicted price: the cash for slot 2 and both working capitals stay (card #135's `topLiftFrac`
  bypassed that reserve; this rule cannot). The floor is min(cap, 72k), so never above the cap either.
- It acts only on the best unsold store. #131's reserve for a dominant store elsewhere (`domSlot`, the store is not
  the best) is untouched; on the dominant store itself the larger share wins (`max`), so m3's capture cannot drop.
- Never with a store held or a round led (`TestTop1NeverWithStoreHeld`), never with three or more slots, never in
  the desperate path; bidCap's endgame and cash limits (richest rival + 1, MaxBid, free cash) still apply.
- Report keys (on only): `aguard_top1_{top,standout,afford,heat,on,floor}` (stores / rounds where each held),
  `top1_cost2_ratio` (lowest slot-2 cost / budget seen), `top1_won/top1_paid/top1_lost/top1_lost_price/top1_bid`,
  and the sale's state when the rule bids: `top1_on_{left,g,nacc,closed,cheap}`. Simulation only: the live driver
  does not log the strategy's report, so between rounds the switch is judged from the auction log (section 5).

## 2. Gate statistics per room

PLACEHOLDER_GATE

## 3. Results (paired total score)

PLACEHOLDER_RESULTS

## 4. No-op when off

Three independent checks:
- **Cross-binary, defaults:** `league` built from `origin/main` (a7becd2, #131 merged) and from `card/148`, both
  with `--lineup spice` (default params), 12 games each on trialfield-g3 + bench70 (T = 500) and on trial-m3 with
  the mixed field, seed 148900: the per-game output files are **byte-identical** (every house, score, store and
  report key). With `top1Frac 0` nothing in the new code runs (`top1Applies` returns first) and no report key is
  written.
- **Paired runs:** in every A/B below, each game where the gate never opened in the variant arm has a score
  difference of **exactly 0** against the base (the "sanity" count; 0 exceptions over all runs). The variant only
  departs from the base from the first round where the gate is on.
- **Unit tests:** `TestTop1NoOpWhenOff` (bidCap, v2WorthGate, the floor and the report unchanged with
  `top1Frac 0` even with every other top1 knob at its loosest), `TestTop1NeverWithStoreHeld` (a store held, a round
  led, three slots: no change), plus `TestTop1GateConditions`, `TestTop1Heat`, `TestTop1LiftsCapAndFloor`.
  `cd bot && go test ./...` passes.

## 5. Recommended between-round switch

PLACEHOLDER_SWITCH

## 6. Method and commands

Every comparison is paired: `top1_ab.py` plays the base and each variant on the same games (same `--seed` and
`--games`: same map, seats, latencies, clocks; league defaults `--jitter 10 --clock-skew 10`), with spice in the
room's free seat. The headline is the change of our TOTAL score, (sum var - sum base) / sum base, with a 95 %
interval from the per-game differences (Student t), not a mean of per-game ratios. A game where the gate never
opened plays bit for bit the same in both arms: the script checks that every such game has a difference of
exactly 0 ("sanity" line; 0 exceptions in every run below), so the variance comes only from the games where it
fired.

Base = `bot/params/c148-base.json` = the I18 overlay (`ladderPrice 2, rivalCond 2, ladderFitFloor 0.1,
ladderFitScope 1`, main's default since card #147) on main with #131; the runs span commits from before and after
the #147 merge, each run paired within one commit. Variants (`bot/params/`):

| preset | top1 settings (others = defaults) | meaning |
|---|---|---|
| `c148-base.json` | top1Frac 0 | the rule off (I18 on) |
| `c148-on.json` | top1Frac 0.835 | the reviewed rule, all three conditions at their suggested values |
| `c148-s30.json` | + top1Slot2Frac 0.30 | slot-2 test loosened |
| `c148-s100.json` | + top1Slot2Frac 1 | slot-2 test off in practice (standout + heat only): **the recommended switch** |
| `c148-obs1.json` / `c148-obs2.json` | + top1Slot2Frac 1, top1CheapN 1 / 2 | slot-2 test by what the sale showed (>= 1 / 2 cheap acceptable stores) instead of the ladder's prediction |
| `c148-soft.json` | top1Frac 0.65, top1Slot2Frac 1 | softer share (cap ~55.7k at 100k cash: ~30k left for slot 2; lab note #467) |
| `c148-g1.json` / `c148-g2.json` | + top1Slot2Frac 1, top1MinG 1 / 2 | slot-2 test by the room's size (>= 1 / 2 guaranteed leftovers) |
| `c148-nogate.json` | + top1Slot2Frac 1, top1HeatK 0, top1HeatCash 0 | standout only (no heat gate) |
| `c148-on-noi18.json` | top1Frac 0.835, no I18 overlay | for a base without I18 |

Commands (lab; each run = `--games` paired games x (1 + variants); the per-game `T1G` lines of all runs pooled):

```
# targets, T = 500 (seeds 148100-148350, 50-100 games a run)
lab submit 148 --run league --cmd "python3 team/reports/trial/top1_ab.py --room trialfield-g3 \
  --room-params trial-ph-bench=params/zoo/bench{bench}.json --label g3b{bench} --games 50 \
  --var params/c148-g1.json+params/c148-g2.json+params/c148-soft.json" --grid bench=70,79 --grid seed=148100,148150 --cpus 2 --mem 1G
lab submit 148 --run league --cmd "python3 team/reports/trial/top1_ab.py --games 50 --var params/c148-g1.json+..." \
  --grid room=trialfield-sunday-v2,trialfield-sunday-v2-sniper,trialfield-g3-bench --grid seed=148100,148150,148200,148250 --cpus 2 --mem 2G
# T = 400 / 600
lab submit 148 --run league --cmd "python3 team/reports/trial/top1_ab.py ... --var params/c148-g1.json" --grid bench=70 --grid ticks=400,600 --grid seed=148400
# guardrails
lab submit 148 --run league --cmd "python3 team/reports/trial/top1_ab.py --games 50 --var params/c148-g1.json" \
  --grid room=trialfield-g2,trialfield-scrim-t24,trialfield-scrim-t26 --grid seed=148100,148150 --cpus 2 --mem 1G
lab submit 148 --run league --cmd "python3 team/reports/trial/top1_ab.py --games 50 --suite finals40 --var params/c148-s100.json+params/c148-g1.json+params/c148-g2.json" \
  --grid mix=mixed,ra7van,covaliu --grid seed=148100,148150 --cpus 2 --mem 2G
lab submit 148 --run league --cmd "python3 team/reports/trial/top1_ab.py --games 50 --mix mixed --var ..." --grid suite=likely,trial-m3 --grid seed=148100,148150
# practice-game maps (card #152)
lab submit 148 --run league --cmd "python3 team/reports/trial/top1_ab.py --games 50 --var params/c148-g1.json+params/c148-s100.json+params/c148-soft.json" \
  --grid room=trialfield-pb13,trialfield-s40-g12,trialfield-s40-g7 --grid seed=148600,148650 --cpus 2 --mem 2G
# scarce map
lab submit 148 --run league --cmd "python3 team/reports/97/dnq_scan.py --suite crowded --games 32 --us {us} --seed 148500" \
  --grid us=spice@bot/params/c148-base.json,spice@bot/params/c148-s100.json,spice@bot/params/c148-g1.json --cpus 2 --mem 2G
# pool (lab logs <run> > run.log for each run):
python3 team/reports/trial/top1_ab.py --pool *.log
```

Beware: a later `lab submit` with the same grid values replaces the earlier runs even when `--cmd` differs (give
each room its own grid name, as `bench=` above).
