# Red team: find the largest leak, propose one structural change

The red team is an agent on the strongest model. Each pass reads a leak report, our bot and the best rival's
bot, and ends with **one** experiment card: a structural change with a predicted gain and the metric that will
show it. It never tunes constants by hand (that is the tuner's job, #16) and never edits `spice` itself: the
card's taker does, and the arena and the simulator decide.

## 1. Make the inputs (about 2 minutes, any machine with Go)

Use the field we expect on Sunday: confirmed finals settings (plan S11 and team/brief.md: 40 stores, max 2 per
team, SEQUENTIAL auction, game length hidden). Adjust the lineup and ticks when the organizers' answers change.

```sh
cd bot
F=+vanilla-gemini-v2:4+vanilla-opus-v2:4+vanilla-gemini:2+vanilla-opus:2+baseline:2+sniper:1+whale:1+bargain:1+filler:1+dumper:1
go run ./cmd/league --lineup "spice:1$F" --suite finals40 --ticks 500 --preset finals --games 200 --seed 1000 --out /tmp/rt/base.jsonl
go run ./cmd/league --lineup "spice:1$F" --scenarios --preset finals --games 200 --seed 5000 --out /tmp/rt/scen.jsonl
cd ..
python3 arena/report.py /tmp/rt/base.jsonl --out team/reports/$(date +%F)-baseline.md
python3 arena/report.py /tmp/rt/scen.jsonl --out team/reports/$(date +%F)-scenarios.md
```

On the lab instead (the run's log is the report; `lab logs <run>`):

```sh
lab submit <card> --run league --cmd "python3 arena/gorun.py league --lineup spice:1$F --suite finals40 --ticks 500 \
  --preset finals --games 200 --seed 1000 --out games.jsonl && python3 arena/report.py bot/games.jsonl"
```

(gorun runs league in `bot/`, so the file lands in `bot/games.jsonl`.) Also read the latest `lab top` and the
notes on the experiment cards (#19, #20, #21 …) so you do not propose what is already being tested.

## 2. The prompt

Give the agent exactly this, with the two reports attached:

> You are the red team for our Spice Rush bot (`bot/internal/spice`). Read `team/brief.md`, `team/strategy.md`
> §3–4, `bot/internal/spice/*.go`, the best rival's code (the report names it; its folder is
> `bot/internal/zoo/<name>/`) and the attached leak reports (`team/reports/…-baseline.md`, `…-scenarios.md`).
> Where the rules are unclear, the engine is right (`bot/internal/sim`, which matches the server tick for tick).
>
> 1. From the leak table, pick the largest **credit** leak where we are worse than the best rival
>    ("us − rival" column), and the scenario families where our rank is worst.
> 2. Find the cause in our code: the decision that produces it. Show it from a game: replay one of the worst
>    games (`cd bot && go run ./cmd/<replay command from the report> --out g.jsonl`) and read our house's
>    `storeResults` and `report` there.
> 3. Read how the best rival avoids that leak (or why it does not have it).
> 4. Propose ONE structural change: a different rule or decision, not a different constant. If it needs a new
>    parameter, give a default and let the tuner set it later.
> 5. Write the card. Do not edit any code.
>
> Output: one `lab propose` command (below). If the largest leak is already covered by an open experiment
> card, take the next one and say why.

## 3. The card it writes

```sh
lab propose "Experiment: <change in a few words>" --merge never --tag redteam \
  --paths "bot/internal/spice/<file>.go" --body "
Leak: <line of the leak table>, <us> vs <rival> credits/game (report: team/reports/<file>.md).
Cause: <function/decision in spice, with file:line>, seen in game seed <s> (<replay command>).
Change: <the structural change; what stays the same>.
Prediction: <metric> moves by <amount> (e.g. cancel penalties −150k/game, score +100k ± 50k, rank −0.3).
Measure: A/B on the same games, then the arena:
  league A and B with the same --seed/--games (commands in the report), then
  python3 arena/report.py --compare A.jsonl B.jsonl --out team/reports/<date>-ab-<name>.md
  lab submit <card> --run sim --grid seed=1..16   (same seeds as the baseline)
Accept if: the score difference's 95 % interval excludes 0 in the simulator AND the arena mean does not drop.
Do not touch: core, sim, other strategies."
```

## 4. Close the loop

The card's taker implements it, runs the A/B (`arena/report.py --compare`), commits the comparison under
`team/reports/`, writes the result on the card (`lab note`) and one line in `team/insights.md`, whether it won
or not. A change that wins is promoted only after the arena agrees (strategy.md §5). Then run the red team
again on a new baseline.

## What the report measures (`arena/report.py`)

| Section | Lines | Source |
|---|---|---|
| auction | spend; overpay vs the cheapest store sold with as many zones; store profit before its price; payback; stores that lost money | `rounds`, `storeResults` |
| supply | cancel penalties; contracts expired in a queue; paid contract-ticks with no delivery (queue, the activation tick, the end-of-game tail); units destroyed on a full shelf; queued contract-ticks | `telemetry`, `storeResults` |
| sales | sales lost to stockouts; stockout and shield ticks; average price vs the static optimum (R + c)/2; demand priced out; rating gap to the zone's best rival store | `telemetry`, `storeResults`, `reservation` |
| end game | leftover units; their cost above their score value | `storeResults`, `minPrice` |

Each house's store profits add up exactly to its score minus the starting balance (tested in
`bot/internal/sim`), so the per-store lines can be trusted. `--compare` pairs games by (seed, map): run A and B
with the same `--seed` and `--games`, and it prints B − A per metric with a 95 % interval (bold = excludes 0).

## Tail risk: the adversarial gauntlet (`arena/gauntlet.py`, cards #48 and #54)

The report above finds where we leak on average. The gauntlet finds who can hurt us and in how many games:

    python3 arena/gauntlet.py --us spice --baseline spice@bot/params/guard-off.json --ticks 500,50 --seed 9
    lab submit <card> --run league --cmd "python3 arena/gauntlet.py --games 32" --grid us=spice@bot/params/x.json --grid baseline=spice --grid ticks=500,50 --grid seed=9,10

It plays a control room and one room per adversary (4 copies each: allin, whale, sniper, jammer, driver, filler, creeper, capholder, warrior, pulse, oscillator, unpriced, ...) on the same seeds and prints, per room, the paired change, the rank, the number of games below -25 % of the control and the cause of the worst games (stores or operations). With `--baseline` it is an A/B of two variants: read `ab_mean`, `ab_mean_min` (worst room), `ab_tail_us` against `ab_tail_base`, `ab_dnq`.
Rules that cost us a round of work when ignored: tune on one seed and report on seeds the change never saw; look at T=50 as well as T=500 (a rule that waits for better stores wins long games and loses short ones); a mean with a +-20 % interval is not a result.
