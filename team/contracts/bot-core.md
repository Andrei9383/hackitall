# Contract: bot core (`bot/internal/core`)

The interface between a strategy and its driver. The code is the contract (`core.go`, `rules.go`); this page
says who owns what and the rules the types cannot express. Changing either is a team event: `lab announce`.

## Layout of `bot/`

| Package | Owns | Depends on |
|---|---|---|
| `internal/core` | `Obs`, `Action`, `Result`, `Strategy`, registry, the engine's arithmetic (`rules.go`) | nothing |
| `internal/live` | the server: SSE, REST, reconnect, clock offset, timers, the JSONL event log | `core`, `client` |
| `internal/sim` | the in-process engine (auction, contracts, shopping, ratings, score), match runner, telemetry | `core` |
| `internal/spice` | our strategy: world model, auction, pricing, supply; one `Params` struct ↔ JSON file | `core` |
| `internal/zoo/<name>` | opponent strategies, one package each, registered by name | `core` |
| `internal/all` | links every strategy into a binary: **one file per strategy** with a blank import (`whale.go`), so strategy cards never edit the same file | strategies |
| `maps` | the Default map (embedded) and the hook the map generator fills (`maps.Scenario`) | `core` |
| `cmd/bot` | the live binary: `--server --api-key --strategy spice --params file.json --ticks N` | all |
| `cmd/league` | many simulated matches: lineup × maps × seeds → table, JSON lines, `LAB_METRIC` | all |

A strategy package imports only `core` (and the standard library). It never imports `live`, `sim`, `client`
or another strategy.

## Rules for strategies

- Deterministic: no network, no wall clock (`Obs.NowMs` is the time), no goroutines, no global `math/rand`
  (seed a private generator from the Factory's seed). Same observations → same actions.
- `Act` returns quickly (well under 50 ms) and never panics on missing data: every `Settings` field and
  every store's zones may be unknown (zero / `ZonesKnown == false`).
- Hardcode nothing about the map or the settings. Defaults for unreadable settings come from `core.Def*`.
- `Obs` is read-only and only valid during the call: copy what you keep, copy before sorting a slice of it.
- Register in the package's `init` (`core.Register("name", factory)`) and add `bot/internal/all/<name>.go`.
- Never answer a refused action by sending it again unchanged in the same call chain (a driver may stop
  calling a strategy that loops: the simulator allows 64 calls between two server broadcasts).
- Parameters: one JSON object; unknown fields are an error (catches typos in a tuned file); missing fields
  take the default. `Factory(nil, seed)` must work.

## Rules for drivers (live and sim behave the same)

- Call order in a game: `WhyStart` once; `WhyAuction` on every round open/change/close; `WhyTick` with
  `Tick == 0` once, as soon as PLAYING starts (the live driver polls `/game/state` when the auction ends,
  it does not wait for the first tick event); `WhyTick` after every completed tick, with `Mine`,
  `Contracts`, `Suppliers`, `Teams`, store ratings and owners all describing that tick; `WhyResults` when
  results arrive between those; `WhyTimer` at the time the strategy asked for. There is one timer: the
  `wakeAtMs` returned by **every** `Act` call replaces it, and 0 clears it. A strategy that still wants its
  wake-up returns it again on each call.
- Private fields are current at every call: `Balance`, `Contracts` and `MyStore.Price` already include the
  strategy's accepted actions (the live driver updates them from the responses and `GET /teams/me`).
  Public fields (`Stores`, `Suppliers`, `Teams`, rounds) and `MyStore.Stock` / `Rating` are as of the last
  broadcast (tick or auction poll), delayed by the house's latency in the simulator.
- Actions are sent in the returned order. Each produces exactly one `Result`, delivered in `Obs.Results` of a
  later call. A refused request is a `Result` with `OK == false`, never an error that stops the game.
- `Settings.MaxContractDur`: when a `Sign` is refused for its duration, the driver parses the limit from the
  server's message, sets it here and reports `Code == "DURATION_LIMIT"` with `Limit`.
- `Store.Zones`: from map data when the server has it, from each auction round's zone names, complete after
  the first `zone-stats`. `Team.Stores` is counted from store owners.
- `MyStore.Price` is the last price the server accepted (−1 before any).
- `Obs.NowMs` in live mode = local clock + estimated offset to the server clock (from response `Date`
  headers / round deadlines); the driver also exposes its measured round trip to the logs.
- The simulator applies an action after a configurable latency and enforces the same refusals as the server
  (bid cooldown, `ALREADY_LEADING`, store limit, funds, duration cap, phase).

## Simulator (`internal/sim`, `cmd/league`)

- `sim.Run(map, config, houses, options)` plays one game; same inputs → same result. Per house: score, rank
  (DNQ below every house with a store), engine-side telemetry (`sim.Telemetry`: auction and contract spend,
  refunds and penalties, units delivered / destroyed / sold / wanted, stockout ticks, queued ticks, …) and
  the strategy's `Report()`.
- Time is simulated: each house has a one-way latency; it sees a broadcast that much later and its actions
  arrive that much later. Auction state is broadcast on the poll interval, as on the server.
- Zone membership is hidden until a store's round opens unless `Options.MapVisible`; the game length is
  given in `Settings.PlayingTicks` unless `Options.HideTicks`.
- `league --lineup us:1,rival:19 --games N --seed S`: game i uses seed S+i for everything, so two lineups
  with the same seeds are a paired comparison. `--set name=value` overrides any game setting.
- Simulator results count as evidence only after the fidelity card (#15) passes; until then confirm on
  the real arena.

## Parameters and results on disk

- `bot/params/<name>.json`: parameter files for `spice` (`default.json` = what the binary uses without
  `--params`). Tuned files are committed with the card that measured them.
- League output: one JSON object per match with, per house: strategy, score, rank, stores, auction spend,
  revenue, and the strategy's `Report()` counters. `lab` metrics: `LAB_METRIC name=value`.
