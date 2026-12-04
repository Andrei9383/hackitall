# viz — the team's visual app (card #40)

The lab serves it as the main app (`lab.toml`: `main = ["preview"]`), rebuilt after every merge. Its address is in
`lab deploys`.

| Tab | What it shows | Where the data comes from |
|---|---|---|
| Leaderboard | every strategy in one result: mean score ± CI, rank, win, DNQ, vs best; spice map by map | strategy tables in lab run logs (`league`, bench scripts) |
| Matrix | strategy × result heatmap (place, vs best, win %, DNQ %); click a column for its leaderboard | same |
| Wall of games | up to 256 games animating at once: auction, then a score race per game; click to replay | `LAB_GAME` lines (`league --game-lines`) and the showcase |
| Ghosts | every house's score curve, faint, and the mean per strategy, games piling up one by one | same |
| Replay | one game again, tick by tick: map (owners, stock, ratings), standings, score lines, auction, money flow | `league --only N --trace`, run by the server on demand |
| Tuner | fitness per generation, best parameters as they move, held-out verdict (live while it runs) | `gen N` / `BEST_SO_FAR` lines of `bot/cmd/tune` |
| Real engine | arena.py matches on the organizers' engine, per setting, one dot per seed | run metrics |

## How data gets in

- The server polls the lab API (cards, runs, run logs) every ~20 s and pushes changes to open pages (server-sent
  events). Credentials: `VIZ_LAB_SERVER` + `VIZ_LAB_TOKEN` (on the lab: `lab admin secret`), else the lab CLI's
  `~/.config/lab/config.json` (your own login when you run it locally).
- **Runs of the lab's `league` type show up on the wall / ghosts / replay by themselves**: `lab.toml` runs it with
  `--game-lines 300` (the first 300 games print a `LAB_GAME` line, ~3 KB each). A script that calls league itself
  (a bench) needs `--game-lines N` on its own command line.
- At startup the server plays a **showcase** with main's code (every strategy, finals40, T500, finals preset), so the
  wall is never empty. `VIZ_SHOWCASE=0` turns it off; `VIZ_SHOWCASE_GAMES`, `VIZ_SHOWCASE_TICKS`,
  `VIZ_SHOWCASE_LINEUP`, `VIZ_WORKERS` change it.
- Replays are exact: the run's commit is checked out in a worktree under `viz/.data/src/` and its league built there.
  If that fails (or the commit predates `--trace`), the app's own code replays it and the page says "approximate".

## Develop

```sh
cd viz && npm install
npm run server        # API on :8787 (uses your lab login)
npm run dev           # the page with hot reload, proxied to the API
npm test              # parser tests (also run by tests/test_viz.py in the lab check)
```

Stack: Vite + React + TypeScript + Tailwind, shadcn/ui components (`src/components/ui`), bklit charts
(`src/components/charts`, added with `npx shadcn add @bklit/<chart>`), canvas for the wall and ghosts. Strategy colours
are fixed per strategy family (`src/lib/colors.ts`), never by rank.
