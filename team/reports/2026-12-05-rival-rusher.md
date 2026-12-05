# Rival "rusher": the store rush, built properly, and what it does to spice (cards #93, #98, #99)

## Where it comes from

A face-to-face rumour: another team "buys everything at first, then sells at double". Read literally it cannot work:
one tick of all drill capacity costs 105-330 k on our maps, more than a house's 100 k start (#93). Five readings were
measured as first-guess caricatures (cornerer switches, #93/#98): supply corners and price doubling all **help** spice
(+2..+27 %), because the house doing it ruins itself. Only the early **store** rush showed a signal (#98: n.s. mean, but
12-14 tail games of 128 on the likely suite). So that one was built as a real competitor here.

## The bot (`bot/internal/zoo/rusher`, zoo name `rusher`)

It runs the whole auction itself; the PLAYING phase is vanilla-gemini-v2's (the strongest zoo house).
- While fewer than `window` x stores are sold, it bids only on stores with >= `qMin` x typical customers (two-zone
  stores always); after that `qLate`; with few rounds left for its free slots (`desperate`), any store.
- Ceiling = `share` x starting cash, scaled by quality (full at `qFull` x typical), within cash minus a reserve per store.
- Opens at `open` x ceiling when the round opens, raises `step` x high when outbid, ceiling in the last `lastMs`.

First version: 10 % DNQ (it gave the auction back to its brain after the window, and the brain bid on nothing). Fixed
by keeping the auction and the desperate mode; DNQ 0 since. Unit tests pin the bid amounts by hand.

## Its own tuning (it has to be a credible competitor first)

`team/reports/rusher/tune_point.py`: one rusher in the strong 20-house field with spice, finals40 + likely, T = 500,
192 games per point, same seeds for every point. Stage 1: 72 points (share, qMin, window, open; #6377-6448);
stage 2: 32 points (share, window, qFull, step, lastMs; #6449-6480).

| version | own score | rank of 20 | vs its brain (vanilla-gemini-v2) | wins its stores at | paid / store |
|---|---|---|---|---|---|
| first defaults | 2.08 M | 5.5 | 1.13 x | 0.40 of the auction | 28.5 k |
| **tuned (default)**: share 0.5, window 0.6, qMin 1.0, qFull 2.0, open 0.6, step 0.06, lastMs 600 | **2.13 M** | **5.3** | **1.20 x** | **0.24** | 34.8 k |
| rusher-mild (best of the other family): share 0.42, window 0.35, qFull 1.2, step 0.25, lastMs 2500 | 2.10 M | 5.5 | 1.16 x | 0.33 | 32.4 k |

The strongest setting is also the most rush-like: small raises, a long window and a late ceiling. qMin 0.7 (take
weak stores early) was clearly worse. It is the best house after spice in this field.

## What it does to spice (paired, 95 % intervals)

**One rusher** in the strong field, replacing one vanilla-opus-v2 (closest to Sunday), 192 games (#6485-6488):

| suite | T = 500 | T = 400 | spice rank | games < -25 % |
|---|---|---|---|---|
| finals40 | **-3.2 % [-5.1, -1.3]** | **-3.5 % [-5.5, -1.6]** | 1.45 -> 1.60 | 10 / 10 |
| likely | **-4.5 % [-6.6, -2.5]** | **-4.7 % [-6.7, -2.7]** | 1.95 -> 2.42 | 16 / 15 |

**Four rushers** (gauntlet room), 128 games (#6501-6504):

| suite | rusher T = 500 / 400 | rusher-mild T = 500 / 400 | spice rank (rusher) | games < -25 % |
|---|---|---|---|---|
| finals40 | **-14.5 % / -14.3 %** | -9.0 % / -8.8 % | 1.33 -> 2.27 | 31 / 30 |
| likely | **-7.0 % / -7.2 %** | -4.9 % / -5.1 % | 1.77 -> 2.12 | 25 / 22 |

All intervals exclude 0; DNQ 0 everywhere. For scale: 4 covaliu houses cost -6 %, one gta67 -2 %. This is the
largest rival effect we have measured.

## Mechanism (replay of the worst game: likely g120, org-8, one rusher, -73 %)

1. The rusher bids the good two-zone stores up early (ceiling 50 k, raised in 6 % steps): Saffron Bazaar sells for
   58.4 k instead of 40.6 k, Sunwake Waystation 60.1 k instead of 57.0 k.
2. Spice's room model reads those prices. Its sealed amounts on mid stores no longer win (Lantern Outfitter: 29.6 k,
   lost to 32.6 k; in control it bid 33.4 k and won), and it then pays **70.8 k for Juniper Bazaar, 82 customers**.
3. That leaves too little cash for the second slot: spice ends with **one store, 82 customers vs 242** in control.

Other worst games are the same "stores" cause: fewer customers for the same or more money (g168 finals40-09: 411 vs
617 customers). Same weaknesses as the gta67 report's proposals 1-3 (sealed amount too close to the high; overpaying
after rivals' prices enter the forecast; the second slot left unfilled), but a stronger trigger.

## Done / next

- `rusher` is in the finals tune rooms (`rusher:2` in the strong field, weight 1): finals tune scores from this commit
  on are not comparable with older ones (8 mixes, 48 rooms).
- For the auction cards (#78 ladder, #72 rule 2, #49): measure against `--rooms rusher` (gauntlet) and the single-copy
  pair command below; the -73 % game is `--suite likely --seed 99700 --only 120`.
- Reproduce: `python3 team/reports/2026-12-05-rival-gta67-stats.py pair --room spice:1+rusher:1+vanilla-opus-v2:2+F
  --control spice:1+vanilla-opus-v2:3+F --suite likely --ticks 500 --games 192 --seed 99700` with
  F = `vanilla-gemini-v3:3+vanilla-opus-v3:3+vanilla-gemini-v2:3+vanilla-gemini:2+vanilla-opus:2+sniper:1+whale:1+creeper:1`.
- Caveat: a rumour, not code we have read. The bot is our best version of one reading of it; a real team may do
  something else. Its value is as a stress test: it found a real weakness in spice's auction.
