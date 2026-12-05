# Card #79: snipe landing time (C4) and budget drain (C3)

Research card C3/C4 of `research/2026-12-05-web-research.md`, checked against the engine, our code and the zoo before
anything was swept. Seeds 79000-79295 (sim sweep, 96 games per cell), real engine 79501-79504 and 79509-79516.

**Summary.** Keep `hiddenTargetMs` at 175; the budget drain was measured negative and removed from spice.
- The research claims were wrong in the details that matter: the engine never lets the earlier of two snipes win
  on timing (the larger amount wins; order only breaks exact ties), and spice's decisive bid lands ~207 ms before
  the deadline in the sim (~185 ms on the real engine at localhost), not ~60 ms.
- Landing later (250-500 ms) loses 18-22 % (our bid becomes visible and gets answered). Landing earlier (60 ms)
  wins more contested rounds but adds nothing to the score at the default network, misses the deadline 7x as
  often under stress jitter (0.7 vs 0.1 bids per game), and costs 1-3 % under harsh jitter (T=200); on the real
  engine its point estimates are -8 % / -13 % (n=8, intervals reach about +2 % / 0 %).
- Budget drain costs 0.5-1.7 % at its most careful setting and the rivals it targets score more, not less.
- Rival ports: against covaliu (sealed, lands ~27 ms) the landing time changes nothing; gta67 lands before us.

## Step 0: the claims

### (a) "The EARLIER of two close snipes wins" (engine)

What the engine does (`spicerush/game-server/src/main/java/com/hackathon/retail/`):

- A bid is accepted only if `amount > current high` (`service/AuctionService.java:182-186`, else `BID_TOO_LOW`); the
  leader cannot bid (`:187-189`, `ALREADY_LEADING`); the server clock must be before `endTime`, checked on entry and
  again just before the insert (`:173`, `:196-197`, `:209-213`). The accepted bid is stamped with that instant.
- `endTime = open instant + roundSeconds` (`:94-97`), never extended.
- Cooldown: `config/AuctionBidFilter.java:65-73` asks `config/AuctionBidLimiter.java:34-54` before the controller
  runs; the limiter stores the attempt time for every admitted attempt, so a bid later refused `BID_TOO_LOW` uses
  up the 500 ms; a 429 (`BID_RATE_LIMITED`) does not reset it.
- `SimulationEngine.auctionTick` runs every `auctionPollIntervalMs` = 250 ms on a fixed schedule (`:252-257`): it
  closes the round at the first poll with `now >= endTime` (`:190`) and broadcasts the open rounds whose high bid
  changed (`:209-231`). A round opens a few ms (DB work, `d`) after its poll, so polls fall at `endTime - d - 250k`:
  the last broadcast a rival can still answer is the poll at `endTime - d - 250`; the one at `endTime - d` arrives
  too late to answer. A bid accepted after `endTime - d - 250` is never answerable ("hidden window").
- Closing takes bids by amount desc, timestamp asc (`:113`); since every accepted bid exceeds the previous high, two
  bids of one round never tie, so timestamps never decide a close.

Verdict: **wrong as stated**. Two snipes A (earlier, amount X_A) and B (later, X_B) in the hidden window: if
X_B > X_A, B is accepted and wins; if X_B <= X_A, B is refused and cannot retry (cooldown > time left). Swap the order
and the larger amount still wins. The order decides only an exact tie (the earlier is accepted, the later is
`BID_TOO_LOW`, `:184`). "B computed old high + delta and got BID_TOO_LOW" is just "A bid more than old high + delta".
Being earlier helps only (i) on exact ties, (ii) when it leaves time to retry after a refusal (>= cooldown + RTT
before the deadline, i.e. the bid is visible and answerable). Being earlier HURTS when it lands before the last
answerable broadcast (about 250 ms + d before the deadline): every bot that re-raises from the visible high
(vanilla-gemini v1/v2/v3, jammer, the opus family, token bidders) sees it and beats it by its jump. Being later
HELPS our own amount: a snipe that fires after the last broadcast reaches us prices against that high (v2Amount's
base = high + 1 and its leader exclusion).

### (b) When does spice's decisive bid land? (spice + sim timing model)

`bot/internal/spice/auction.go:375-400` (`hiddenSnipeLead`): lead = round(oneWay x SnipeRTTMult) + HiddenTargetMs,
oneWay = RTT/2 measured from our bid results (EWMA, `:590-600`), before the first result a 60 ms prior (25 ms in 2-3 s
rounds); the bid is sent at `EndsAtMs - lead` on our clock (`:503`, the best store last). It reaches the server at
about `HiddenTargetMs + (SnipeRTTMult - 1) x oneWay` = 175 + 0.5 x oneWay ms before the deadline, minus jitter, minus
our clock error. Measured in the sim (league default network: one-way 20-120 ms, jitter 0-10, skew +-10; bid log of
8 games T=50 and lab run 5073): spice lands **median 207 ms (p10 179, p90 236)** before the deadline. The card's
"~60 ms" is wrong for spice; it describes vanilla-gemini-v2 (median 100 ms, p10 52) and v3. HiddenTargetMs 60 lands
at median 94 ms: the lead has a floor of 120 ms (`:395-397`), so below HT ~= 120 - 1.5 x oneWay the setting has no
effect (at localhost HT60 fires at 120 ms and lands ~125 ms before the deadline, measured on the real engine).
On the real engine (arena.py, our bot's own log, `auctionstats.py --live`; sims 5864-5868) the answer to our
decisive bid arrives 184-186 ms before the deadline at localhost (= the landing time), and 120-170 ms before it
through rehearse.py's 50-150 ms RTT proxy (landing = that + the one-way delay back, ~170-220 ms).

### (c) Who raises late with "high + delta", who seal-snipes (zoo)

| bot | lands (ms before deadline) | amount |
|---|---|---|
| vanilla-gemini-v2 / v3 | sends ~170/185 ms before, lands ~55-100 ms (sim median 100) | old visible high + jump (>= 10 %, room-based), v3 floored at past clearing prices: refused when our hidden bid is above it |
| vanilla-gemini | 1200 ms, re-raises until the deadline | high + max(50, high/25) |
| jammer | 600-800 ms (re-jump until 120 ms) | high x (1 + 3-12 %) |
| opus / opus-v2 / opus-v3 | early, re-raise +5 %; cap jump in the last 1.5 s | sealed cap in the last 1.5 s |
| sniper | 315-585 ms | sealed 0.6 x value (outcome by amounts) |
| whale, allin, driver snipe, monopolist/slotcount/pairzone value mode | various | sealed |
| bargain, slotcount/monopolist/pairzone token mode, scavenger | 700-999 ms | high + 1 |
| gta67 (rival port, #76) | sim p50 846 ms, p10 252 ms (bid log, 2 games T=50 seed 79400): before our hidden bid | step raise +23 % over the high, last shot <= 900 ms ~1.31 x high; penny openings |
| gta67-late (stand-in for their next version) | sim p50 708 ms, p10 78 ms: some shots land after our hidden bid | as gta67, last shot later |
| covaliu (rival port, #75) | sim median 27 ms (p10 18, p90 38; bid log, 2 games T=50 seed 79400) | sealed: 0.75 x (cash - 12k) on top stores, token 3.3k elsewhere; looks at the visible high only when it sends |

Only gemini v2/v3 compute "old high + delta" AFTER our hidden bid; everyone else either lands before it (so our
hidden bid only has to beat their visible bid) or bids a sealed amount (amounts decide). covaliu lands after spice
at every HiddenTargetMs we can afford (spice 215 ms, HT60 96 ms, covaliu 27 ms), but it never sees our hidden bid
(no broadcast reaches it in time), so the round is decided by the two amounts: landing earlier or later than
covaliu changes nothing (this confirms #75's finding). gta67 lands before our hidden bid (we answer it, as #76
says); its "late" stand-in lands 20 % of its shots (12 of 61, 2 games) after our hidden bid, where only amounts decide
(gta67 itself: 2 of 66).

## C4 sweep

Setup: gauntlet A/B on the lab (`arena/gauntlet.py --baseline spice` + `arena/auctionstats.py`, league bid log on):
us = spice with only `hiddenTargetMs` changed (`bot/params/c4-ht*.json`), baseline = spice defaults (175 ms), same
games. **C4 set** = 10 rooms (control, sniper, vanilla-gemini-v2, vanilla-gemini-v3, jammer, mirror, covaliu,
covaliu-p1, covaliu-p2, covaliu-notoken; 4 copies of the adversary in the finals-like field), 96 games each = 960
room-games per run. **gta67 set** = control, gta67, gta67-late and a mix room (covaliu:2 + gta67:2 + vanilla-opus-v2:1
in the same field), 96 games each. Networks: default (league: one-way 20-120 ms, jitter 10, skew 10; seeds 79000+),
stress (jitter 150, skew 100; seeds 79100+), harsh (jitter 300, skew 200; seeds 79200+). Preset finals (bots are not
told the game length, so the auction of a cell is the same at T=50/200/500: the auction columns repeat, only the
scores differ), map visible. Contested = rounds where we bid and a rival had a bid accepted in the last 1000 ms;
tails = games where one arm scored below 75 % of the other. Commits 7b9c62f (C4 set) and 633a6a7 (gta67 set).

| run | variant | network | suite | T | rooms | room-games | total (95% CI) | DNQ us/base | tails us/base | rank us/base | contested win us/base (n) | contested price us/base | landing ms us/base | expired/game us/base |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 6003 | c4-ht250 | default | finals40 | 200 | C4 set | 960 | -19.29% [-20.85%, -17.74%] | 1/0 | 340/16 | 3.98/1.90 | 0.113/0.375 (6486/3669) | 44011/41957 | 285/209 | 0.00/0.00 |
| 6176 | c4-ht250 | default | finals40 | 200 | gta67 set | 384 | -18.00% [-20.23%, -15.77%] | 0/0 | 124/1 | 3.11/1.39 | 0.153/0.469 (2213/1240) | 42760/42520 | 285/208 | 0.00/0.00 |
| 6013 | c4-ht250 | default | finals40 | 500 | C4 set | 960 | -19.69% [-21.34%, -18.04%] | 1/0 | 360/19 | 3.99/1.96 | 0.113/0.375 (6486/3669) | 44011/41957 | 285/209 | 0.00/0.00 |
| 6012 | c4-ht250 | default | likely | 200 | C4 set | 960 | -8.82% [-10.00%, -7.63%] | 0/0 | 170/13 | 3.76/2.73 | 0.144/0.299 (6308/4041) | 52593/49196 | 285/208 | 0.00/0.00 |
| 6008 | c4-ht250 | stress | finals40 | 200 | C4 set | 960 | -0.68% [-1.54%, +0.18%] | 0/0 | 34/28 | 2.08/2.02 | 0.351/0.379 (4161/3983) | 41738/41604 | 293/221 | 0.07/0.09 |
| 6014 | c4-ht250 | stress | finals40 | 500 | C4 set | 960 | -0.58% [-1.51%, +0.34%] | 0/0 | 40/37 | 2.12/2.04 | 0.351/0.379 (4161/3983) | 41738/41604 | 293/221 | 0.07/0.09 |
| 6006 | c4-ht250 | harsh | finals40 | 200 | C4 set | 960 | +0.12% [-0.84%, +1.08%] | 0/0 | 39/48 | 2.04/2.02 | 0.362/0.388 (4123/4034) | 41601/41298 | 321/241 | 0.40/0.57 |
| 6015 | c4-ht250 | harsh | finals40 | 500 | C4 set | 960 | -0.06% [-1.14%, +1.01%] | 0/0 | 52/51 | 2.03/2.00 | 0.362/0.388 (4123/4034) | 41601/41298 | 321/241 | 0.40/0.57 |
| 6004 | c4-ht350 | default | finals40 | 200 | C4 set | 960 | -21.81% [-23.44%, -20.19%] | 0/0 | 393/17 | 4.21/1.90 | 0.099/0.375 (6788/3669) | 45383/41957 | 384/209 | 0.12/0.00 |
| 6007 | c4-ht350 | harsh | finals40 | 200 | C4 set | 960 | -2.40% [-3.48%, -1.33%] | 0/0 | 75/36 | 2.27/2.02 | 0.327/0.388 (4264/4034) | 41988/41298 | 413/241 | 0.28/0.57 |
| 6005 | c4-ht500 | default | finals40 | 200 | C4 set | 960 | -18.19% [-19.80%, -16.58%] | 0/0 | 329/16 | 3.69/1.90 | 0.138/0.375 (6637/3669) | 38508/41957 | 532/209 | 0.30/0.00 |
| 6155 | c4-ht60 | default | finals40 | 50 | C4 set | 960 | +0.12% [-0.19%, +0.43%] | 0/0 | 3/2 | 2.12/2.12 | 0.415/0.375 (3601/3669) | 41853/41957 | 95/209 | 0.00/0.00 |
| 6171 | c4-ht60 | default | finals40 | 50 | gta67 set | 384 | +0.06% [-0.19%, +0.32%] | 0/0 | 1/0 | 1.62/1.64 | 0.519/0.469 (1194/1240) | 42480/42520 | 96/208 | 0.00/0.00 |
| 5979 | c4-ht60 | default | finals40 | 200 | C4 set | 960 | -0.09% [-0.47%, +0.29%] | 0/0 | 6/5 | 1.92/1.90 | 0.415/0.375 (3601/3669) | 41853/41957 | 95/209 | 0.00/0.00 |
| 6170 | c4-ht60 | default | finals40 | 200 | gta67 set | 384 | -0.03% [-0.35%, +0.28%] | 0/0 | 1/0 | 1.39/1.39 | 0.519/0.469 (1194/1240) | 42480/42520 | 96/208 | 0.00/0.00 |
| 6157 | c4-ht60 | default | finals40 | 500 | C4 set | 960 | -0.12% [-0.52%, +0.27%] | 0/0 | 10/6 | 2.00/1.96 | 0.415/0.375 (3601/3669) | 41853/41957 | 95/209 | 0.00/0.00 |
| 6172 | c4-ht60 | default | finals40 | 500 | gta67 set | 384 | -0.02% [-0.35%, +0.31%] | 0/0 | 1/0 | 1.40/1.40 | 0.519/0.469 (1194/1240) | 42480/42520 | 96/208 | 0.00/0.00 |
| 6156 | c4-ht60 | default | likely | 50 | C4 set | 960 | +0.26% [-0.14%, +0.66%] | 0/0 | 4/11 | 2.82/2.86 | 0.358/0.299 (3692/4041) | 48378/49196 | 97/208 | 0.00/0.00 |
| 5980 | c4-ht60 | default | likely | 200 | C4 set | 960 | +0.18% [-0.29%, +0.65%] | 0/0 | 8/12 | 2.69/2.73 | 0.358/0.299 (3692/4041) | 48378/49196 | 97/208 | 0.00/0.00 |
| 6158 | c4-ht60 | default | likely | 500 | C4 set | 960 | +0.02% [-0.49%, +0.52%] | 0/0 | 10/18 | 2.58/2.59 | 0.358/0.299 (3692/4041) | 48378/49196 | 97/208 | 0.00/0.00 |
| 5981 | c4-ht60 | stress | finals40 | 200 | C4 set | 960 | +0.35% [-0.51%, +1.20%] | 0/0 | 24/33 | 1.93/2.02 | 0.401/0.379 (3987/3983) | 40970/41604 | 101/221 | 0.69/0.09 |
| 6174 | c4-ht60 | stress | finals40 | 200 | gta67 set | 384 | -0.89% [-2.35%, +0.56%] | 0/0 | 11/7 | 1.49/1.48 | 0.486/0.465 (1320/1321) | 42052/42248 | 98/217 | 0.70/0.08 |
| 5982 | c4-ht60 | stress | likely | 200 | C4 set | 960 | -0.79% [-1.74%, +0.15%] | 0/0 | 35/32 | 2.48/2.44 | 0.347/0.303 (4294/4321) | 44381/47284 | 108/226 | 0.72/0.10 |
| 6159 | c4-ht60 | harsh | finals40 | 50 | C4 set | 960 | -0.44% [-1.27%, +0.40%] | 0/0 | 23/19 | 2.32/2.22 | 0.392/0.388 (4188/4034) | 40721/41298 | 141/241 | 1.06/0.57 |
| 5983 | c4-ht60 | harsh | finals40 | 200 | C4 set | 960 | -1.13% [-2.16%, -0.11%] | 0/0 | 53/42 | 2.11/2.02 | 0.392/0.388 (4188/4034) | 40721/41298 | 141/241 | 1.06/0.57 |
| 6173 | c4-ht60 | harsh | finals40 | 200 | gta67 set | 384 | -3.06% [-4.70%, -1.43%] | 0/0 | 24/10 | 1.54/1.31 | 0.464/0.484 (1333/1263) | 41605/42431 | 124/234 | 1.07/0.50 |
| 6160 | c4-ht60 | harsh | finals40 | 500 | C4 set | 960 | -0.85% [-2.01%, +0.32%] | 0/0 | 69/60 | 2.09/2.00 | 0.392/0.388 (4188/4034) | 40721/41298 | 141/241 | 1.06/0.57 |
| 5984 | c4-ht60 | harsh | likely | 200 | C4 set | 960 | -2.10% [-3.16%, -1.04%] | 0/0 | 60/32 | 2.73/2.41 | 0.313/0.309 (4705/4563) | 42762/43973 | 147/249 | 1.16/0.61 |

What it shows:

1. **Landing later than now is a disaster.** HT 250/350/500 lose 18-22 % on finals40 at the default network (-8.8 %
   on likely): the decisive bid lands 285-532 ms before the deadline, before the last broadcast a rival can answer,
   and every re-raiser answers it. Contested win rate falls from 0.375 to 0.10-0.14, mean rank from 1.9 to 4.0, and
   it loses in every room, the covaliu rooms included (the other 15 houses are re-raisers).
2. **Landing earlier (HT60, lands ~95 ms) wins more contested rounds but no score.** Contested win rate 0.415 vs
   0.375 (finals40), 0.358 vs 0.299 (likely), sniper room 0.59 vs 0.46, at the same price (41.9k). Total: -0.09 %
   [-0.47, +0.29] (T=200 finals40), +0.18 % (likely), +0.12 % / +0.26 % (T=50), -0.03 % in the gta67 set. The
   extra rounds are stores worth about what they cost (spice's cap already prices the alternative store), so they
   add nothing. Why HT60 wins them: it fires 1.5 x oneWay + 60 ms (at least 120) instead of 1.5 x oneWay + 175 ms
   before the deadline, so more often the last broadcast (which shows e.g. a sniper's 315-585 ms bid) has reached
   us before we price the bid.
3. **Under network stress HT60 misses.** ROUND_EXPIRED per game: 0.69-0.72 vs 0.09-0.10 (stress), 1.06-1.16 vs
   0.57-0.61 (harsh), where it costs -1.13 % [-2.16, -0.11] (finals40), -2.10 % [-3.16, -1.04] (likely) and
   -3.06 % [-4.70, -1.43] in the gta67 set.
4. **The default also misses under harsh** (0.57-0.61 expired per game with a +-200 ms clock error; this confirms
   #66's concern). HT250 halves that (0.40) and is neutral there (+0.12 % [-0.84, +1.08]), but it costs -19 % at
   the default network: between "visible" (~255 ms) and "expired" (0 ms) there is no landing time that survives a
   +-200 ms clock error. HT350 under harsh: -2.40 %.
5. **Rival rooms behave as the rival reports said.** covaliu (sealed, lands ~27 ms): HT60 vs 175 changes nothing
   (+0.02 %, notoken -0.20 %, p1 +0.06 %, p2 +0.23 %; T=200 finals40 default). gta67: +0.06 %, gta67-late +0.31 %,
   mix -0.42 % at T=200 (all intervals around 0; same at T=50 and T=500). HT250 loses -18.0 % in the gta67 set too.

SnipeRTTMult was not swept: it moves the landing by 0.5 x oneWay per unit, the same lever as HiddenTargetMs, and the
sweep above shows the optimum is flat around 175 on the score and bounded on both sides.

## Real engine

Setup: one job per seed (79501-79504 and 79509-79516), four matches at once on the same machine and map: our bot
with default params and with a variant, at localhost (`arena/arena.py`) and through `arena/rehearse.py`'s latency
proxy (each message delayed uniform 25-75 ms each way, `--faults '' --no-calm --no-noise --no-room`). 20 houses, map `finals40-0<seed % 8 + 1>`,
10 s rounds, 500 ms ticks, 50 ticks; opponents zoo: vanilla-gemini-v3, vanilla-gemini-v2, vanilla-opus-v3,
vanilla-opus-v2, vanilla-gemini, sniper, jammer, dealt in turn to 19 seats, plus covaliu (3 seats) in 5864-5871. One game per arm and seed, so a
single game moves the total a lot: these intervals are wide.

| runs | arms | n | total (95 % CI) |
|---|---|---|---|
| sim 5864-5871 | HT60 vs default, localhost | 8 | -7.88 % [-18.23 %, +2.48 %] |
| sim 5864-5871 | HT60 vs default, 50-150 ms RTT | 8 | -12.87 % [-25.84 %, +0.10 %] |
| sim 5375-5378 + 5864-5871 | HT60 vs default, 50-150 ms RTT | 12 | -6.33 % [-17.15 %, +4.48 %] |
| sim 5375-5378 | HT350 vs default, localhost | 4 | +4.27 % [-6.69 %, +15.23 %] |

Our bid results (`auctionstats.py --live`, 5864-5871): default: no ROUND_EXPIRED, answers 184-186 ms before the
deadline at localhost, 101-195 ms through the proxy. HT60 at localhost fires at the 120 ms floor (answers ~127 ms
before). HT60 through the proxy: answers as late as 2 ms before the deadline, 2 ROUND_EXPIRED in 8 games and up to
4 BID_TOO_LOW per game. Both point estimates for HT60 are negative and the mechanism (late answers, expiries) is
the one the sim shows under jitter. The HT350 run (4 games, no covaliu, +4.3 % [-6.7, +15.2]) is within the
real engine's noise and does not contradict the sim's -22 %: per #81 (`team/reports/2026-12-05-noise-floor.md`,
item 6) a real-engine match varies ~15 % from timing alone, so 8 matches resolve only ~15 % and 4 even less; the
sim's 960 paired room-games decide. The same caveat applies to the HT60 rows above.

## C3 budget drain

Built behind `drainBids` (default false; `bot/internal/spice/auction_drain.go`, hooks in `auction.go`, params at the
end of `params.go`, tests in `auction_drain_test.go`, variants `bot/params/c3-drain*.json`). After the measurement
the code was removed from spice (commit c2f3673, as #77 did with its experiment); it is reproducible at a05aa3e and
every later card/79 commit up to 9deb852 (the runs below used 7b9c62f and 633a6a7). On a store where spice's rival model (`v2Rivals`: each
rival's own price per customer, clamped to its cash, only rivals with a free slot) predicts a rival bid of at least
`drainEdge` (1.25) x our own cap, while more than `drainMinLeftFrac` (half) of the round is left, spice bids once
`min(drainFrac x predicted bid, drainCapFrac x our cap)`, never above our cap, only if that rival has at least
`drainRichMult` (2) x that much cash. Sealed late snipers are skipped from bid timing alone (no names): a rival
counts as "visible" when it was seen leading with more than 1 s left in more rounds than it won without ever being
seen early. If we end up winning with the drain bid standing, that is reported as stuck (`drain_stuck`, its price).
Variants: `c3-drain` (defaults), `c3-drain-hi` (0.85 x bid, up to our cap), `c3-drain-sa` (same, cap = the store's
standalone worth H x pi instead of spice's opportunity-cost cap: a stress variant that drains much more often).

Why the default almost never fires (local 2-game smoke, T=200, seed 79300, skip reasons per round): spice's cap is
the store's worth minus the surplus of the best alternative store, so on the rounds a rich rival wins our cap is
usually below the current high (`drain_skip_cap` 20-26 per 2 games) or the slot guard vetoes the store (7-19);
only 0-4 drain bids per 2 games remain.

Results (C3 set = control, sniper, vanilla-gemini-v2, vanilla-gemini-v3, jammer, mirror, vanilla-opus-v3, covaliu,
covaliu-notoken; 96 games each = 864 room-games per run; drained rivals = houses that won a round we drained,
their score in the drain arm vs the same house in the same game of the baseline arm):

| run | variant | network | suite | T | rooms | room-games | total (95% CI) | tails us/base | contested win us/base (n) | drain bids/game | stuck (won with the drain bid) | mean stuck price | drained rivals score change (95% CI) |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 5985 | c3-drain | default | finals40 | 50 | C3 set | 864 | -1.25% [-1.73%, -0.76%] | 10/2 | 0.374/0.397 (3174/3113) | 0.62 | 63 | 34787 | +3.28% [+0.73%, +5.82%] |
| 5986 | c3-drain | default | finals40 | 200 | C3 set | 864 | -1.48% [-2.02%, -0.95%] | 15/3 | 0.374/0.397 (3174/3113) | 0.62 | 63 | 34787 | +6.28% [+3.06%, +9.50%] |
| 6175 | c3-drain | default | finals40 | 200 | gta67 set | 384 | -1.70% [-2.45%, -0.96%] | 7/0 | 0.424/0.469 (1275/1240) | 0.78 | 37 | 34864 | +6.69% [+2.62%, +10.77%] |
| 5987 | c3-drain | default | finals40 | 500 | C3 set | 864 | -1.40% [-1.93%, -0.87%] | 18/2 | 0.374/0.397 (3174/3113) | 0.62 | 63 | 34787 | +5.87% [+2.43%, +9.31%] |
| 6009 | c3-drain | default | likely | 200 | C3 set | 864 | -0.46% [-0.76%, -0.15%] | 12/2 | 0.290/0.310 (3797/3586) | 0.63 | 4 | 32287 | +2.63% [+0.73%, +4.53%] |
| 6011 | c3-drain | harsh | finals40 | 200 | C3 set | 864 | -1.26% [-2.00%, -0.52%] | 20/9 | 0.389/0.409 (3432/3405) | 0.65 | 59 | 33333 | +12.86% [+9.49%, +16.23%] |
| 6010 | c3-drain-hi | default | finals40 | 200 | C3 set | 864 | -1.69% [-2.21%, -1.17%] | 14/0 | 0.376/0.397 (3173/3113) | 0.37 | 63 | 42301 | +10.26% [+6.22%, +14.30%] |
| 5988 | c3-drain-sa | default | finals40 | 50 | C3 set | 864 | -14.06% [-15.40%, -12.73%] | 219/3 | 0.305/0.397 (2467/3113) | 2.89 | 699 | 29195 | -8.79% [-10.29%, -7.28%] |
| 5989 | c3-drain-sa | default | finals40 | 200 | C3 set | 864 | -16.68% [-18.30%, -15.05%] | 277/5 | 0.305/0.397 (2467/3113) | 2.89 | 699 | 29195 | -4.93% [-6.45%, -3.40%] |
| 5990 | c3-drain-sa | default | finals40 | 500 | C3 set | 864 | -16.59% [-18.25%, -14.92%] | 272/9 | 0.305/0.397 (2467/3113) | 2.89 | 699 | 29195 | -5.43% [-7.17%, -3.69%] |

- **Defaults (`c3-drain`)**: 0.62 drain bids per game (more than the 2-game smoke suggested), -1.25 % to -1.48 %
  on finals40 at every T, -0.46 % on likely, -1.26 % under harsh, -1.70 % in the gta67 set; every interval below 0. 63 of ~536 drain bids
  (12 %) left us holding a store we did not want, at a mean 34.8k. The rivals that won a drained round scored
  **more**, not less (+2.6 % to +12.9 %, intervals above 0): what they pay extra is smaller than what our changed
  plans leave them (a stuck store takes our slot and cash out of later rounds).
- **`c3-drain-hi`** (0.85 x the predicted bid, up to our cap): fewer drains (0.37 per game) but pricier stuck
  stores (42.3k): -1.69 %.
- **`c3-drain-sa`** (standalone cap, drains much more): 2.89 per game, 25 % of them stuck: -14 % to -17 %. It does
  drain the rivals (-4.9 % to -8.8 %), at three times the cost to us.
- Sealed-sniper detection by timing does not exclude covaliu: covaliu also bids at round open (its failsafe), so it
  is seen leading early and counted as visible (0.59-0.68 drains per game in the covaliu rooms).

Verdict: a negative result. Budget drain costs us 0.5-1.7 % at its most careful setting and helps the rivals it
targets. Removed from spice (see above).

## Method notes

- A lab submission replaces the earlier runs of the card whose stored parameters are identical (documented), and
  my first network cells collided that way: cells that differ only in something outside the stored parameters
  replace each other. Keep every value that varies between cells in `--grid`. The runs above instead carry the seed
  and network in `--cmd` and keep the cells apart with equivalent paths in `us` (`bot/params/x.json`,
  `./bot/params/x.json`, `bot/./params/x.json`); every run's log header states its seed and network.
- The sim/league bid log (`--bid-log` / `$LEAGUE_BID_LOG`, off by default) changes no game:
  `team/reports/79/identity_check.py` (copy of #81's check) plays the same cells with main and with this branch
  (identical field for field) and with the log on (identical once the `log` field is dropped).
- Totals are paired: (sum us - sum base) / sum base over the same games, interval from per-game differences; mean
  of per-game ratios is never used. Run logs hold the per-room rows; `python3 arena/auctionstats.py DIR` reproduces
  them from a gauntlet output.
