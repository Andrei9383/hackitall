"""Card #125 (copy of team/reports/113/identity_check.py): at the server's default settings (100k starting cash,
2 stores per house) card/125 plays exactly like main, with spice's defaults (lowCashRef 100000 and slotReserveCap on)
and with the ladder-sq-v2 preset; with 22k starting cash or 3 stores per house it does not (the fix is live).

    python3 team/reports/125/identity_check.py [--base REF] [--games 32] [--seed 125500] [--ticks 500] \
        [--us spice+spice@bot/params/ladder-sq-v2.json]

Builds bot/cmd/league twice with the arena toolchain: from the base commit (default: the merge base of HEAD and
origin/main; `git diff base HEAD -- bot/` is printed) and from this checkout. Every cell is played for each --us
entry ('+'-separated: the lab splits grid values on commas), and compared game by game: every house (score, rank,
revenue, balance, telemetry, store results) and the auction rounds in the --out JSONL. The branch is played again
with --trace (the trace must not change results).

Default-settings cells (must be identical): the gauntlet control, warrior, covaliu-notoken, allin, gta67 and rusher
rooms (finals40, --preset finals --map-visible, T=--ticks), the strong field with one vanilla-gpt (suite likely,
T=--ticks), the control room on finals40 at T=50 and on likely at T=200, and --scenarios restricted to the games
whose random settings are the defaults' domain (startingBalance >= 100000 and at most 2 stores per house; the
other scenario games are counted, not judged). Settings cells (must differ in some games, else the comparison
cannot see the fix): control with --set startingBalance=22000, and with --set auctionMaxStoresPerTeam=3.
Negative control: the control and warrior lineups must differ. Stdlib only; $LAB_CPUS workers.
"""
from __future__ import annotations

import argparse
import io
import json
import os
import subprocess
import sys
import tarfile
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "arena"))
import gauntlet  # noqa: E402
import toolchain  # noqa: E402


STRONG = ("vanilla-gemini-v3:3+vanilla-opus-v3:3+vanilla-gemini-v2:3+vanilla-gemini:2+vanilla-opus:1+sniper:1+whale:1"
          "+creeper:1")


def git(*args: str) -> str:
    return subprocess.run(["git", *args], cwd=REPO, capture_output=True, text=True, check=True).stdout.strip()


def base_commit(ref: str | None) -> str:
    if ref:
        return git("rev-parse", ref)
    for main in ("origin/main", None):
        try:
            if main is None:
                git("fetch", "-q", "origin", "main")
                main = "FETCH_HEAD"
            return git("merge-base", "HEAD", main)
        except subprocess.CalledProcessError:
            continue
    raise SystemExit("no base: pass --base <commit>")


def export_bot(commit: str, dest: Path) -> Path:
    """The bot/ tree of a commit, extracted under dest (git archive: the checkout is not touched)."""
    data = subprocess.run(["git", "archive", "--format=tar", commit, "bot"], cwd=REPO, capture_output=True,
                          check=True).stdout
    with tarfile.open(fileobj=io.BytesIO(data)) as tf:
        tf.extractall(dest)
    return dest / "bot"


def default_domain(cfg: dict) -> bool:
    """The game's settings are where card #125 must be inert."""
    return cfg.get("startingBalance", 100_000) >= 100_000 and cfg.get("auctionMaxStoresPerTeam", 2) <= 2


def results(path: Path, only_default: bool = False) -> tuple[dict[int, str], int]:
    """Per game: the canonical JSON of what a result is (houses, rounds, ticks); the trace and map are dropped.
    With only_default, games outside the default settings' domain are left out (and counted)."""
    out, skipped = {}, 0
    with open(path) as f:
        for line in f:
            if not line.strip():
                continue
            g = json.loads(line)
            if only_default and not default_domain(g.get("config") or {}):
                skipped += 1
                continue
            out[g["game"]] = json.dumps({"houses": g["houses"], "rounds": g.get("rounds"), "ticks": g.get("ticks"),
                                         "map": g.get("map")}, sort_keys=True)
    return out, skipped


def first_diff(a: str, b: str) -> str:
    ga, gb = json.loads(a), json.loads(b)
    for ha, hb in zip(ga["houses"], gb["houses"]):
        for k in sorted(set(ha) | set(hb)):
            if ha.get(k) != hb.get(k):
                return f"house {ha.get('name')}: {k} {str(ha.get(k))[:120]} vs {str(hb.get(k))[:120]}"
    if ga["rounds"] != gb["rounds"]:
        return "auction rounds differ"
    return "ticks/map differ"


def compare(label: str, a: dict[int, str], b: dict[int, str], show: bool = True) -> bool:
    games = sorted(a.keys() | b.keys())
    same = [g for g in games if g in a and g in b and a[g] == b[g]]
    print(f"  {label}: identical {len(same)}/{len(games)}")
    for g in [g for g in games if g not in same][:3 if show else 0]:
        if g in a and g in b:
            print(f"    game {g}: {first_diff(a[g], b[g])}")
        else:
            print(f"    game {g}: missing on one side")
    return len(same) == len(games) and len(games) > 0


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--base")
    ap.add_argument("--games", type=int, default=32)
    ap.add_argument("--seed", type=int, default=125500)
    ap.add_argument("--us", default="spice+spice@bot/params/ladder-sq-v2.json")
    ap.add_argument("--ticks", type=int, default=500)
    ap.add_argument("--tag", default="", help="ignored (labels a lab run)")
    ap.add_argument("--ab", default="", help="ignored (labels a lab run)")
    argv = sys.argv[1:] + [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")
                           for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    a = ap.parse_args(argv)
    workers = int(os.environ.get("LAB_CPUS") or 0) or os.cpu_count() or 1
    base = base_commit(a.base)
    head = git("rev-parse", "HEAD")
    print(f"base {base} vs branch {head}")
    print("git diff --stat base HEAD -- bot/:\n" + (git("diff", "--stat", base, "HEAD", "--", "bot/") or "  (none)"))
    tmp = Path(tempfile.mkdtemp(prefix="c125-id-"))
    bins = toolchain.private_bin_dir()
    exe_base = toolchain.build_go(export_bot(base, tmp / "base"), "./cmd/league", bins / "league-base")
    exe_head = toolchain.build_go(REPO / "bot", "./cmd/league", bins / "league-branch")

    common = ["--games", str(a.games), "--seed", str(a.seed), "--workers", str(workers), "--map-visible"]
    finals = ["--suite", "finals40", "--preset", "finals", "--ticks", str(a.ticks)]
    ok = True
    branch = {}
    for us in [u for u in a.us.split("+") if u]:
        if "@" in us:
            us = us.split("@")[0] + "@" + str((REPO / us.split("@", 1)[1]).resolve())
        control = gauntlet.lineup("control", us)
        # (name, lineup, extra args, mode): "same" = must be identical, "differ" = the fix must act
        cells = [("control", control, finals, "same"),
                 ("warrior", gauntlet.lineup("warrior", us), finals, "same"),
                 ("covaliu-notoken", gauntlet.lineup("covaliu-notoken", us), finals, "same"),
                 ("allin", gauntlet.lineup("allin", us), finals, "same"),
                 ("gta67", gauntlet.lineup("gta67", us), finals, "same"),
                 ("rusher", gauntlet.lineup("rusher", us), finals, "same"),
                 ("gpt-strong", f"{us}:1+vanilla-gpt:1+vanilla-opus-v2:3+{STRONG}",
                  ["--suite", "likely", "--preset", "finals", "--ticks", str(a.ticks)], "same"),
                 ("T50", control, ["--suite", "finals40", "--preset", "finals", "--ticks", "50"], "same"),
                 ("likely-T200", control, ["--suite", "likely", "--preset", "finals", "--ticks", "200"], "same"),
                 ("scenarios", control, ["--scenarios"], "same-default"),
                 ("start22k", control, finals + ["--set", "startingBalance=22000"], "differ"),
                 ("stores3", control, finals + ["--set", "auctionMaxStoresPerTeam=3"], "differ")]
        for name, lineup, extra, mode in cells:
            print(f"== us={us.rsplit('/', 1)[-1]} {name}: {a.games} games from seed {a.seed} ({mode})")
            runs, skipped = {}, 0
            for tag, exe, trace in (("base", exe_base, False), ("branch", exe_head, False), ("branch+trace", exe_head, True)):
                if mode == "differ" and trace:
                    continue
                out = tmp / f"{name}-{tag}.jsonl"
                cmd = [str(exe), "--lineup", lineup, *common, *extra, "--out", str(out)] + (["--trace"] if trace else [])
                p = subprocess.run(cmd, cwd=REPO, capture_output=True, text=True)
                if p.returncode != 0:
                    raise SystemExit(f"{name} {tag} failed:\n{p.stderr[-2000:]}")
                runs[tag], skipped = results(out, only_default=(mode == "same-default"))
                out.unlink()
            if mode == "differ":
                if compare("base vs branch (the fix must act)", runs["base"], runs["branch"], show=False):
                    ok = False
                    print("    no game differs: the fix is not live in this setting")
                continue
            if skipped:
                print(f"  ({skipped} scenario games outside the default settings' domain left out)")
            ok &= compare("base vs branch", runs["base"], runs["branch"])
            ok &= compare("branch vs branch --trace", runs["branch"], runs["branch+trace"])
            branch.setdefault(name, runs["branch"])
            sys.stdout.flush()
    print("== negative control (the comparison is not vacuous): control vs warrior lineup, same games, must differ")
    if compare("control vs warrior", branch["control"], branch["warrior"]):
        ok = False
        print("    the comparison does not see a different lineup: broken")
    print("ALL IDENTICAL" if ok else "DIFFERENCES FOUND")
    print(f"LAB_METRIC identical={1 if ok else 0}")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
