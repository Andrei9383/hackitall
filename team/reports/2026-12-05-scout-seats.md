# Scrimmage seats: names, strategies, prober, probe windows, N-seat launcher (card #126)

What it is for: we may get 4-5 seats in other teams' test games (about 20 houses, server hosted by a rival or by
the organizers). Every seat must look like a serious main bot, never like a scout or a sandbag, and together
the seats should probe the rivals on purpose. This builds on the scout kit (card #116,
`team/reports/2026-12-05-scout-kit.md`): same binary (`bot/cmd/scout`), same sandbox, same OPSEC rules.

## What changed

| piece | where | what |
|---|---|---|
| display names | `bot/cmd/scout/names.go` | `--display-name NAME`, in LOBBY only: `PUT /teams/me {"displayName": NAME}`. Checked locally first (below). On `409 DISPLAY_NAME_TAKEN` it tries `NAME SUFFIX` for each of `--display-fallbacks` (default `II,v2,X`). If the seat joined after LOBBY it does not ask and logs why. The outcome is a `meta display-name` record. It never fails the run. |
| wire whitelist | `bot/cmd/scout/client.go` | method and path together: POST `/auction/bid` and `/contracts`, DELETE `/contracts/<n>`, PUT `/stores/<n>/pricing` and `/teams/me`, GET for the rest of the #116 list. Anything else is refused before it is sent. |
| neutral names at launch | Dockerfile, `arena/scout_sandbox.sh` | binary `/house`, image `house:local`, container `house-<time>` (or `SCOUT_NAME`), logs `house-logs/house-<time>.jsonl` (gitignored, as are `house-*.jsonl`), stderr prefix `house:`. Go package names are unchanged (internal, private repo). |
| strategy whitelist | `bot/cmd/scout/strategies.go` | `--strategy` takes one of `decoy` (default), `bargain`, `creeper`, `dumper-window`, `cornerer-window`, `prober`. `--params JSON` gives each one its own knobs (unknown keys are refused at launch); `--decoy` still works as an alias. `--seed N` seeds the prober's caps and the kit bots' jitter. Only these packages are imported. |
| marks | driver + prober/window | strategies that implement `Marks()` hand the driver their own events: caps, bids, overtakes, closes, window edges, corner contracts. The driver writes them as `meta mark` records with the seat's team name. They stay in the local log and are never sent. |
| prober | `bot/internal/zoo/prober` | registered for the sim too (`internal/all/prober.go`). Described below. |
| probe windows | `bot/internal/zoo/window` | `dumper-window`, `cornerer-window`, registered for the sim too. Described below. |
| N seats | `arena/scout_seats.sh` | one sandboxed container and one log per seat, all started at once (start it in LOBBY). `--local` runs the plain binary against a local server. |
| merged report | `bot/cmd/scoutreport` | `--log a,b,c` (or `--log` repeated) merges the seat logs of one game: records in time order, a stream event several seats received is kept once (same name and payload within 5 s), every team named by a `/teams/me` counts as ours. A new section, "Reaction to probes", has three parts. |
| rehearsal | `arena/scout_seats_match.py` | local server, N of our seats through `scout_seats.sh` (sandboxed by default), zoo and reference rivals, then the merged report. |

### Local display-name check

The engine's rules are in `config/DisplayNameValidator.java`: no control or bidi characters, at most 40 code points
after trimming, at least one visible character, unique without regard to case or spacing (`409
DISPLAY_NAME_TAKEN`). Outside LOBBY the engine answers 409 with no code.

Our check is a stricter subset:
- printable ASCII letters, digits, space and `._-'+&!#()` only, so NFC normalization never changes the name;
- trimmed length 1-40, at least one letter or digit, no double space;
- none of scout, decoy, probe, sandbag, test, hackitall, in any case.

A bad `--display-name` stops the seat before anything is sent. A fallback that would push the name past 40
characters shortens NAME, never the suffix.

### The prober

For each auction round it draws a private cap, uniform over `capLo..capHi` (default 10-60 %) of the starting
cash, from a hash of seed, salt and store name. It opens at 2 % and raises by 1.5 % of the starting cash
whenever it is outbid, `reactMs` (400) after seeing that, until it leads or reaches its cap. It never bids in
the last `lastMs` (600) of a round and keeps a supply reserve of 8 % per free slot. It stops once it holds the
store limit.

Marks: `cap`, `bid` (amount, the high bid it raised, `left` ms), `overtaken` (by whom, their high, our bid;
`unseen` when it never showed as leader, i.e. it was outbid within one poll), `capped`, `closed` (winner, price,
won), `full`.

How it differs from the decoy: it bids on every store from round 1 (the decoy targets small shelves later), in
small steps (the decoy uses a 3 % grid from 6 %), and late in the round (the decoy never bids in the last 40 %).

After the auction it plays through an embedded decoy with its own knobs: markup 1.8, refills of 20 % of the shelf
until it knows its sales, the decoy's supply discipline. The markup was 1.55 in rehearsal 1. That limited its
fallback drills to 1.24x the cheapest, so in the crowded room its shelves starved (80k, rating collapse); 1.8
fixed that (122k in rehearsal 2).

### The windows

Both play exactly like the decoy outside their window (`TestPlaysLikeTheDecoy`). The window is a fraction of the
estimated game length: `playingTicks` when known, else the duration cap / 0.1, as in the decoy. It opens only
once the cap is known, once per game.
- **dumper-window** (`from`/`to`, default 0.20-0.30): the seat's stores in one zone are priced at
  `ceil(cheapMarkup x cheapest drill)` (1.08), then go back to the decoy's price. The zone is the one, among
  those its stores serve, with the most rival-owned stores (then the most people); `zone` picks one by name.
- **cornerer-window** (default 0.45-0.55): it buys the cheapest drill's spare capacity in short contracts:
  `drillDurFrac` (0.3) of the cap, at least 3 ticks, at most `drillCash` (30 %) of the cash per signing, offered
  at the listed price + 2. It signs again when they end. The decoy does not see these contracts. One still
  queued a tick after signing is cancelled for the 80 % refund; otherwise it would expire with nothing back.
  Rehearsal 1 showed the decoy cancelling expired ones (409s).

Marks: `window` with `edge` start/end, zone and stores (price) or drill (drill window), plus a `corner` mark
per signing.

### Reaction to probes (scoutreport)

- **Auction.** One row per round the prober bid on: our cap, our last bid, every overtake (their high over our
  bid), the outcome. Then per rival and store group (shelf tertiles of the auction x 1 zone / 2+ zones): the
  median and max of its highest lead per store (a lower bound on its willingness; every round of the auction,
  not only the probed ones), stores won, and how often it overtook our bids. Our own seats are excluded from
  the bounds.
- **Price window.** The window is compared with a "before" and an "after" period of the same length. For every
  house with a store in the zone it shows, before / during / after:
  - the rating change per tick of its zone stores;
  - the same for its stores elsewhere (the control);
  - its visible prices in the zone (only with price visibility or a spectator log);
  - its zone stores' revenue per tick (only with store revenue visibility);
  - its revenue per tick.
- **Drill window.** Per rival, the inferred prepayments before / during / after (count, cash, refunds) and its
  first buy after the window opened. Then every drill's mean used capacity, before / during / after.

Sanitization is unchanged: every string, those inside our marks included, goes through `Clean` before the
report reads it (`TestProbeSectionsSanitized`).

## Tests

All in `bot/`, with `go test ./...` and `go vet ./...` clean.
- `cmd/scout`:
  - `TestNoGiveawayOnTheWire`: a whole run against a fake game server (`fakegame_test.go`: LOBBY, three
    sequential rounds with a rival who outbids, 14 ticks, FINISHED). Every request (method, path, query, every
    header, body) is scanned case-insensitively for scout/decoy/probe/sandbag/test/hackitall. The run must
    exercise the display name, bids, prices, contracts and the stream. A taken name falls back to `NAME II`.
  - `TestEveryStrategyOnTheWire` (6 subtests): the same for each whitelisted strategy. Also checked:
    - the prober logs cap/bid/overtaken/closed marks;
    - each window seat logs one start and one end;
    - the cornerer signs a corner contract;
    - the dumper sends 22 during its window and 34 after it;
    - the start record names the strategy, and its mode is not "decoy".
  - `TestDisplayNameTooLate`, `TestDisplayNames`, `TestClassifyName`, `TestLeaks`, `TestWriteMethods`,
    `TestStrategyWhitelist`, `TestSeatParamsExamples` (the example params files in `arena/seat-params` build).
  - `TestNoSpiceInTheBinary`, widened: it also fails on `zoo/kit/diverse`, `zoo/rusherspice` and any path
    containing "spice".
  - `TestBinaryStrings`: builds with `-trimpath -ldflags "-s -w -buildid="` and fails on spice, ladder,
    rivalCond, scaleCalibrate, guard-off or params/ in the binary's strings.
  - `TestDockerfileCopiesOnlyLinkedPackages`: the Dockerfile copies `dir/*.go` for exactly the packages
    `go list -deps ./cmd/scout` names. That includes zoo/kit's own files, never the `kit/diverse` directory.
- `internal/zoo/prober`: `TestCaps` (deterministic, spread, seed-dependent), `TestBidsAndMarks` (step, wait after
  an overtake, cap, store limit, reserve, not in the last 600 ms), `TestClosedMark`, `TestPlays`.
- `internal/zoo/window`: `TestPriceWindow` (bounds, cheap price, the decoy's price kept out, back to normal, one
  window, named zone), `TestDrillWindow` (spare capacity, duration, re-sign only at the end, cash bound),
  `TestCornerContractsHidden`, `TestPlaysLikeTheDecoy`.
- `cmd/scoutreport`: `TestMerge`, `TestProbeSections`, `TestProbeSectionsSanitized`,
  `TestNoProbeSectionWithoutMarks`.

## How to launch N seats

1. **Build and check once, at home:** `cd bot && go test ./cmd/scout ./cmd/scoutreport`. Docker must be running;
   `arena/scout_seats.sh` builds the image itself.
2. **Write the seats file outside the repo** (it holds keys; `arena/seats*.txt` and `*.seats` are gitignored
   anyway). One seat per line; lines starting with `#` are comments:

   ```
   # <api key> <strategy> <display name, spaces allowed> [params-file.json]
   <key 1> prober <TEAM> v3 /path/to/arena/seat-params/prober.json
   <key 2> dumper-window <TEAM> prime /path/to/arena/seat-params/dumper-window.json
   <key 3> cornerer-window <TEAM> mk2 /path/to/arena/seat-params/cornerer-window.json
   <key 4> decoy <TEAM> nova /path/to/arena/seat-params/decoy.json
   ```

   The last word is a params file only if it ends in `.json` (relative paths start at the seats file's
   directory). `arena/seat-params/*.json` vary the first contract's duration, the markup and the bid grid, so
   the seats do not look alike (below). `arena/seats-local.example` is a local version with the demo keys.
3. **Start it while the room is in LOBBY:**
   `arena/scout_seats.sh --url https://<their server> --seats ~/seats.txt`.
   - Extra flags go to every seat (for example `--poll-ms 1000`).
   - Each seat gets seed 1, 2, … in file order, container `house-<stamp>-<n>`, and log
     `arena/house-logs/house-<stamp>-<n>.jsonl` (`SCOUT_LOG_DIR` moves it).
   - A seat that starts late plays without its name; the log says why.
   - Ctrl-C stops all seats.
4. **Report:** the script prints the command, i.e.
   `cd bot && go run ./cmd/scoutreport --log <seat logs, comma-separated> > report.md`. Commit only the report,
   never the logs.
5. **Rehearsal against a local server:** `arena/scout_seats.sh --local --seats arena/seats-local.example` (needs
   the local server with the demo teams). For the whole match, `python3 arena/scout_seats_match.py
   [--no-sandbox] [--seats decoy,prober,...] [--field zoo:rusher,ref,...] [--params-dir '']`.

**Suggested display names** (placeholders; the user picks the real ones): `<TEAM> v3`, `<TEAM> prime`,
`<TEAM> mk2`, `<TEAM> nova`, `<TEAM> II`, or one house name with versions (`Kestrel v3`, `Kestrel Prime`,
`Kestrel Mk2`). Make them look like iterations of a real main bot. Don't make them look like five copies of the
same thing, and stay away from the forbidden words (the launcher refuses them anyway).

**Launch order:** (1) the room opens in LOBBY; (2) start `scout_seats.sh`, which starts every seat within a
second; (3) check the `seat n: ...` lines and, in each `.out` file, that nothing failed; (4) the host starts the
auction. Our real bot never runs there, and neither does our Sunday key (#116 OPSEC).

**Which seats** (final scores in the four rehearsals below, starting cash 100k; single matches each):

| seat | r1 | r2 | r3 | r4 | note |
|---|---|---|---|---|---|
| decoy | 122.7k | 106.4k | 121.5k | 114.3k | steady; the safest seat |
| prober | 80.2k | 122.0k | 96.5k | 100.6k | r1 had the 1.55 markup (shelves starved), fixed since |
| dumper-window | 107.0k | 119.3k | 117.7k | 78.8k | the window costs margin in its zone |
| cornerer-window | 161.1k | 77.3k | 73.6k | 62.0k | pays for its window by design |
| bargain | 82.5k | 16.8k | 43.1k | 16.1k | zoo caricature: overbuys supply; seat it only if a weak house is acceptable |

creeper was not rehearsed. For the user's own single seat, decoy is the one (card #126 part 3: it now records
every optional player read too, see "Player seat reads" below).

## Rehearsal (single local matches; not measurements)

Local engine, `python3 arena/scout_seats_match.py` (sandboxed seats in Docker, OrbStack): 5 seats (decoy, prober,
dumper-window, cornerer-window, bargain; display names "Kestrel Prime/v3/Mk2/Nova/Atlas") plus zoo rusher,
covaliu, gta67, vanilla-opus-v2 and the organizers' playbot; 80 ticks x 250 ms, 3 s auction rounds, 2 stores
per house. Every seat set its display name in LOBBY in every run, and every seat log reached FINISHED.
- r1: the first run. It found three bugs, fixed since: the prober starved its shelves, the decoy cancelled
  the cornerer's expired contracts (409), and the rehearsal script nested its output directory.
- r2: prober at 1.8x; r3: per-seat params files (`arena/seat-params`); r4: corner contracts of at least 3 ticks
  (the queued one is now cancelled in time: `DELETE` 200 instead of 409 EXPIRED).

r4 standings: rusher 385.3k, covaliu 245.5k, gta67 222.8k, vanilla-opus-v2 205.8k, decoy 114.3k,
prober 100.6k, playbot 100.0k (DNQ, no store), dumper-window 78.8k, cornerer-window 62.0k, bargain 16.1k.
Every seat owned 2 stores.

What the merged r4 report (`scoutreport --log <5 logs>`) showed, trimmed:
- **Auction probe.** The prober bid in all 10 rounds with private caps of 14-54 % of the starting cash and
  won 2 stores (14.0k and 2.0k).
  - Overtakes by rivals: vanilla-opus-v2 went over our 14.0-14.6k bids up to 20.0-24.8k on 1-zone stores;
    rusher went over 31.5k, 34.9k and 38.5k on a 2-zone 440 shelf (covaliu won it at 66.0k).
  - Willingness lower bounds: covaliu 66 % (large shelf, 2+ zones); rusher 35-41 %; gta67 22-31 %;
    vanilla-opus-v2 18-25 %.
  - Our own seats overtook each other too (house-3, house-4, house-5 appear in the overtake column). That is
    expected: they are independent houses.
- **Price window** (house-3, zone Flint Ridge at 22 vs 32, ticks 16-23). The one rival in the zone (covaliu)
  showed no reaction beyond its control: rating Δ/tick +0.005 during the window, the same as its other store;
  revenue 10.9k/tick during and after.
- **Drill window** (house-4 bought Sandfire's spare capacity, 557 units/tick, ticks 36-43). Rivals did not
  move away: rusher spent more during the window (96.8k vs 62.6k before), covaliu about the same, gta67 and
  vanilla-opus-v2 less. Lantern Carriers' use rose from 305 to 582, then fell back to 379.
- One match, one map, one seed each: these are hints about the zoo bots, not measurements.

Full reports: `arena-out/seats-rehearsal-{1..4}/report.md` (local, gitignored, like the logs and the seats file
with keys).

## Player seat reads (card #126 part 3)

The user plays one seat (decoy, player key). It now records everything a player key can read
(`bot/cmd/scout/reads.go`; details in the scout-kit report):
- the map, once per phase and after every reconnect;
- rivals' stores (stock and prices) every snapshot when the game makes stores public;
- the supplier links when the game shows them to players. If `/game/state` says they are hidden, it never asks.
  If the flag is missing, it asks once per phase, and a 403 stops it.

The report opens with "What this seat could read": each source is marked visible or **not visible**, with the
reason. It also has a "Supplier links" section: drills per rival store over time, and switches.

Checked on the local engine, 1 decoy seat + rusher, covaliu, gta67, 40 ticks:
- `--visible` (public stores, player supplier links): 6 rival stores polled, 17 link snapshots, map fetched 4
  times.
- Default flags: zero link requests, and the report says stores and links were not visible.
- After FINISHED the engine falls back to its defaults: everything hidden, links refused. The scout and the
  report keep what the game showed.

## Open risks

- **Fingerprinting between our seats.**
  - All seats send Go's User-Agent and TLS fingerprint from one source IP, so the host can group them, and
    link them to spice if spice ever runs from the same machine.
  - Without params files, the decoy-based seats behave alike: the same 6 % opening bids 2 s before the end and
    a 1000-tick first contract. Rehearsal 2 showed three seats bidding exactly 6.0k.
  - `arena/seat-params` varies what is cheap to vary.
  - Run the seats from a separate machine if linking matters (#116 OPSEC).
- **The kit bots' duration probe.** bargain and creeper probe the cap with a 1,000,000-tick contract (zoo/kit),
  which is unlike spice's 1e9 and the decoy's 1000. It is still a recognisable signature if a rival has seen
  our zoo, which is unlikely.
- **Strings in the binary.** Go keeps package paths and function names, so the binary contains
  `hackitall/bot/internal/zoo/decoy`, `prober` and `scout`. They are never sent. They only matter if the binary
  itself is handed over. `TestBinaryStrings` checks spice's own words, not these.
- **Seats that look weak.** A house that loses money looks like a sandbag. In these rooms bargain did, and the
  cornerer window costs money by design. The decoy is meant to be weaker than spice and finishes behind every
  zoo bot.
- **Optional reads cost requests.** With public stores the seat polls up to `--store-poll` stores per snapshot
  at `--max-rps` (default 20). In the 40-tick check at 250 ms ticks, a rival store was read about every other
  snapshot. Raise `--max-rps` (the server allows 1000/s) if every tick matters.
- **What the probes can tell.**
  - In a 20-house room each window touches only the rivals present in one zone or at one drill, so the price
    and drill sections may show one or two rivals.
  - Before/during/after on single matches is noisy: treat it as a hint.
  - The auction bounds are lower bounds from sampled ladder events (± one poll). An overtake "within one poll"
    hides the intermediate bids.
- **A late start.** Names can only be set in LOBBY. Seats started after the auction began keep the room's team
  names.
- **A hostile host** controls everything a seat receives. Everything in #116's OPSEC section still applies: the
  sandbox, no Sunday key, sanitized reports only, and a scrimmage profile is a hint, never a reason to tune
  spice by itself.
