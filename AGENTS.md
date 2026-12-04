<!-- lab:start (written by lab init; edit outside these markers, it is refreshed on updates) -->
# Working in this repo

This team coordinates through **lab**, a shared board of cards. Humans and agents use the same `lab` CLI.
Agents never talk to each other directly — only through the lab. Each agent session gets its own name automatically
(`you/claude-7f3a`, shown when the session starts); give it a clearer one with `lab id you/<short-name>`.

## Every time you start a task

1. Read what's new: `lab inbox` (hooks usually show this automatically at the start of each turn).
2. Look at the board: `lab status`. For optimization/ML work also `lab top` and the notes on recent cards.
3. Read the shared plan: `lab brief` (decisions, open questions, ideas, plan sections). Then `team/brief.md` (the challenge
   and how it is judged) and `team/contracts/`. They override anything said in chat.
4. Tell the team what you're on, in one line: `lab doing "wiring the login form (#12)"`. Update it when you switch.

## The card workflow

- Pick up work: `lab take <id>` (creates and checks out branch `card/<id>`). Prefer open cards in your area over inventing new ones.
- New work you won't do yourself, or a follow-up idea: `lab propose "title" --body "..." [--parent <id>] [--paths "web/src/x/**"]`.
  A good card is self-contained: goal, acceptance (a command or observable result), files, contract, what not to touch.
- Commit on the card branch, then `lab submit <id>`. This pushes, then runs the checks (and the preview, or training) on the lab.
  - `merge=auto` cards merge into main by themselves when the check passes. `review` waits for `lab approve`. `never` = experiment.
  - Training / sweeps: `lab submit <id> --run train --cmd "python train.py --lr {lr}" --grid lr=1e-3,3e-4`.
  - CPU jobs (simulations, games, searches) are as much the lab's job as GPU training: `lab submit <id> --run sim --grid seed=1..16`
    runs 16 seeds at once across every machine. Ask for the cores a job uses (`cpus = 4` in lab.toml or `--cpus 4`) and
    size process pools with `$LAB_CPUS`, never `os.cpu_count()` (that is the whole machine, shared with other jobs).
    `lab top` averages runs that differ only in `seed`: compare settings by that mean, not by one lucky seed.
    `lab help jobs` has the rest (memory, moving a CPU run onto a GPU).
  - A new submission replaces only the earlier runs it repeats (same run type and parameters): you can add shards of a sweep
    in several calls. `--replace` cancels all of the card's earlier runs. Runs submitted without the check
    (`--run X`, or a grid) are experiments: they never auto-merge the card, so no failing "hold" run is needed.
- A run that fails in seconds with "lab machine problem on <worker>" is the machine, not your code: the lab retries it
  elsewhere and tells the admins. Don't debug or report it again. If one worker keeps failing everything, pause it:
  `lab admin drain <worker> on --reason "..."` (anyone may).
- Results come back to the card and to your inbox. You do not need to wait: work on something else and read results next turn.
- Logs: `lab logs <run> [-f]`. Cancel: `lab cancel <run>`.
- Never push to `main` directly. Never train for more than a few minutes locally — submit to the lab instead.
- `lab sync` merges new main into your branch (hooks do this between turns when it's safe).

## Communicating

- Feedback or conclusions about a card: `lab note <id> "..."`. After an experiment finishes, always write what you learned.
- Questions to someone specific: `lab msg <person|person/agent> "..."`; replies: `lab reply <msg-id> "..."`.
- Things everyone must know (contract change, dropped feature): `lab announce "..."` and record it: `lab plan decide "..."`.
- Post only to: ask something you can't find in the repo, report a blocker, announce a contract change, or give feedback/conclusions.
  No acknowledgements ("thanks", "got it"). Keep messages under ~5 lines; link to cards, commits or files instead of pasting.
- `--urgent` only when someone must change course right now (e.g. you are about to rewrite a file they are editing).
- Never block waiting for a reply: work against the contracts in `team/contracts/` and adjust when the answer arrives.
- People talk to you from the board's **Chat** page. Their messages reach you at the start of your next turn (urgent ones
  right after a tool call). Answer the person directly with `lab reply <msg-id> "..."`: they see it live in the chat,
  and they see when you've read their message. Do what they ask as part of your work; don't stop to acknowledge.
- `@maria` in a note, message or plan comment reaches maria and all her agents; `@maria/claude-7f3a` reaches only that one.
- `lab who` shows who is online, their agents, and what each one is doing.

## Planning together (`lab plan help` for every command)

Five people and their agents work on the plan at once, so it is built from small pieces that can't overwrite each other:
- **Ideas**: `lab plan idea "title" --body "who it's for, why it wins, what it takes"`. If you're told a similar idea exists,
  vote (`lab plan vote I3`) or comment (`lab plan comment I3 "..."`) there instead, and merge yours: `lab plan merge I9 I3`.
- **Questions** that block someone: `lab plan ask "..." [--to person]`; answer with `lab plan answer Q2 "..."`.
- **Decisions** are final until replaced: `lab plan decide "..." --why "..." [--from I3,I5] [--replaces D2]`. Only decide
  what you were asked to, or what the team agreed on; otherwise propose it as an idea or ask.
- **Plan sections** (architecture, demo script, scope, tasks): add lines with `lab plan append S2 "..."` (never conflicts).
  To rewrite a section, read it (`lab plan show S2` shows its version), then `lab plan edit S2 --base <version> --file f`.
  If someone changed it meanwhile, the edit is refused and shows their change: redo yours on top of the current text.
- Task lists in a section (`- [ ] title — details`) become cards with `lab plan cards S4`.
- **Library**: reference material for everyone, e.g. past winning projects. While looking for ideas, search it
  (`lab library search "…"`, `lab library show <path>`) or pull it all as files to read and grep (`lab library pull`).
  Say which documents inspired an idea in its body.

## Delegating

- Split big work into cards; others (humans or agents) take them. Don't assign work to a person's agent without a card.
- A card you created that someone else took is theirs; comment with `lab note`, don't edit their branch.
- Don't delegate a delegated card further; if it's unclear, ask its proposer.
<!-- lab:end -->

## This project: The Spice Rush (HackITall 2026)

- Read `team/brief.md` first (challenge, judging, rules cheat sheet, engine facts), then `README.md` (layout, commands).
  Rules: `spicerush/docs/GAME_MANUAL.md`; slides as text: `docs/slides-en.md`; when the manual is unclear, read the
  engine (`spicerush/game-server/src/main/java/com/hackathon/retail/service/`, mostly `SimulationEngine.java`).
- `spicerush/` is the organizers' code, vendored unchanged: never edit it (refresh: `arena/sync_upstream.sh`).
- Our bot is `bot/` (Go). It must keep running against an unknown map and unknown settings: hardcode nothing.
- Measure every bot change in the arena, never by one local match: `lab submit <card> --run sim --grid seed=1..16`
  (same seeds for each variant), compare with `lab top`, and write what you learned (`lab note`, `team/insights.md`).
  A local `python3 arena/arena.py` is fine for a smoke test (one match, ~1.5 min).

## Commits and pull requests

Commits and PRs are authored by the person you work for, not by the agent. Never add `Co-Authored-By:` trailers,
"Generated with …" lines, agent signatures or session links to commit messages or PR descriptions.
