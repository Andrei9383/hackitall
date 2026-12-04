# HackITall 2026 — The Spice Rush

Team repo. Work is coordinated through the lab (cards, runs, messages): see `AGENTS.md`.
**Start with `team/brief.md`**: the challenge, how it's judged, the rules on one page, the schedule.

- Board: `lab board` · what's going on: `lab status` · your inbox: `lab inbox` · shared plan: `lab brief`

## What's where

| Path | What |
|---|---|
| `team/brief.md` | the challenge, judging, schedule, rules cheat sheet, engine facts, open questions |
| `spicerush/` | **the organizers' repo, vendored unchanged** (`spicerush/UPSTREAM` = commit). Don't edit; refresh with `arena/sync_upstream.sh` |
| `spicerush/docs/GAME_MANUAL.md` | the rules (read first) |
| `spicerush/docs/slides-competitors.html` | the kickoff slides (open in a browser); text version: `docs/slides-en.md` |
| `spicerush/README.md` | server setup, local keys, full REST API |
| `spicerush/game-server/` | the engine (Java 25, Spring Boot). The code is the final word on the rules |
| `spicerush/playbot/` | the organizers' reference bot (Go). The arena's opponents run it |
| `spicerush/player-console/` | play by hand in the browser (served by the server at `/player/index.html`) |
| `bot/` | **our bot** (Go). Started as an exact copy of `playbot`; this is what runs on Sunday |
| `arena/` | the arena: one real match on the real engine, our bot vs a field (`arena.py`), the toolchain (`toolchain.py`) |
| `tests/` | the checks every `lab submit` runs |

## Run a match

```sh
python3 arena/arena.py --seed 1          # 20 houses: our bot + 19 reference bots, 50 ticks; ~1.5 min
python3 arena/arena.py --help            # ticks, tick speed, round length, houses, copies of our bot, …
```

The first run on a machine downloads Java 25 / Maven / Go if missing and builds the engine (a few minutes),
cached in `~/.cache/spicerush` (`/cache/spicerush` in lab sandboxes). It prints the final standings and
`LAB_METRIC` lines; logs of the server and of every bot go to `arena-out/<time>/`.

On the lab (many matches at once on every machine; the leaderboard averages over seeds):

```sh
lab submit <card> --run sim --grid seed=1..16                         # our bot as committed on the card
lab submit <card> --run sim --grid seed=1..16 --grid ticks=50,200     # match settings: see arena.py
lab submit <card> --run sim --grid seed=1..16 --grid price_margin=1.2,1.5   # → our bot gets --price-margin
lab top                                                               # compare (net_worth, mean ± CI)
```

Matches run faster than the competition (200 ms ticks, 2 s auction rounds by default; the arena build of the
engine allows ticks under 500 ms, nothing else is changed). A bot must act on events, not on a wall clock.

## Play by hand / watch a match

```sh
java -jar ~/.cache/spicerush/jars/game-server-*.jar --spring.profiles.active=local   # http://localhost:8080
# or, with Maven:  cd spicerush/game-server && mvn spring-boot:run "-Dspring-boot.run.profiles=local"
```

Then open http://localhost:8080/player/index.html (team key `alpha-key-0000000100000000000000`, organizer
secret `changeme-local`) and http://localhost:8080/admin/dashboard.html. Keys of the local demo teams:
`spicerush/README.md` § 2.

## Our bot against a server (Sunday)

```sh
cd bot && go build -o spicebot ./cmd/bot
./spicebot --server https://THEIR_SERVER --api-key OUR_KEY
```

Start it while the server is in LOBBY (before the auction). It exits when the game finishes.

## Keeping up with the organizers

They may push fixes to https://github.com/lmarsanu/SpiceRush during the event: `arena/sync_upstream.sh`,
review, commit on a card. If the slides changed: `python3 arena/slides_to_md.py
spicerush/docs/slides-competitors.html > docs/slides-en.md` and refresh the Library (`lab library add`).
