"""Card #113 (copy of team/reports/100/identity_check.py): with ladderFitFloor 0 (the default; ladderFitScope is
then inert), card/113 plays exactly like main, both with spice's defaults and with the ladder-sq preset.

    python3 team/reports/113/identity_check.py [--base REF] [--games 32] [--seed 113500] [--ticks 500] \
        [--us spice+spice@bot/params/ladder-sq.json]

Builds bot/cmd/league twice with the arena toolchain: from the base commit (default: the merge base of HEAD and
origin/main; `git diff base HEAD -- bot/` is printed) and from this checkout. Every cell is played
for each --us entry ('+'-separated: the lab splits grid values on commas).
Plays the same cells with both and compares, game by game, every house (score, rank, revenue, balance, telemetry,
store results) and the auction rounds in the --out JSONL. Then plays the branch again with --trace and compares
it with the branch without it (the trace must not change results). Prints "identical N/N" per comparison or the
first differences. Cells: the gauntlet control, warrior, covaliu-notoken, allin, faulty-crash, gta67, rusher and
rusher-mild rooms (finals40, --preset finals --map-visible, T=--ticks), the strong field with one rusher (card #99,
suite likely, T=--ticks), suite likely at T=200 and --scenarios (control lineup). Negative control: the control and
warrior lineups must differ. Stdlib only; $LAB_CPUS workers.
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


STRONG = ("vanilla-gemini-v3:3+vanilla-opus-v3:3+vanilla-gemini-v2:3+vanilla-gemini:2+vanilla-opus:2+sniper:1+whale:1"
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


# Card #113 adds no output fields: every house and every auction round field must match main exactly.
NEW_ROUND_KEYS: set[str] = set()


def strip_new(rounds):
    return [{k: v for k, v in r.items() if k not in NEW_ROUND_KEYS} for r in (rounds or [])]


def results(path: Path) -> dict[int, str]:
    """Per game: the canonical JSON of what a result is (houses, rounds, ticks); the trace and map are dropped."""
    out = {}
    with open(path) as f:
        for line in f:
            if not line.strip():
                continue
            g = json.loads(line)
            out[g["game"]] = json.dumps({"houses": g["houses"], "rounds": strip_new(g.get("rounds")), "ticks": g.get("ticks"),
                                         "map": g.get("map")}, sort_keys=True)
    return out


def first_diff(a: str, b: str) -> str:
    ga, gb = json.loads(a), json.loads(b)
    for ha, hb in zip(ga["houses"], gb["houses"]):
        for k in sorted(set(ha) | set(hb)):
            if ha.get(k) != hb.get(k):
                return f"house {ha.get('name')}: {k} {str(ha.get(k))[:120]} vs {str(hb.get(k))[:120]}"
    if ga["rounds"] != gb["rounds"]:
        return "auction rounds differ"
    return "ticks/map differ"


def compare(label: str, a: dict[int, str], b: dict[int, str]) -> bool:
    games = sorted(a.keys() | b.keys())
    same = [g for g in games if g in a and g in b and a[g] == b[g]]
    print(f"  {label}: identical {len(same)}/{len(games)}")
    for g in [g for g in games if g not in same][:3]:
        if g in a and g in b:
            print(f"    game {g}: {first_diff(a[g], b[g])}")
        else:
            print(f"    game {g}: missing on one side")
    return len(same) == len(games) and len(games) > 0


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--base")
    ap.add_argument("--games", type=int, default=32)
    ap.add_argument("--seed", type=int, default=113500)
    ap.add_argument("--us", default="spice+spice@bot/params/ladder-sq.json")
    ap.add_argument("--ticks", type=int, default=500)
    ap.add_argument("--tag", default="", help="ignored (labels a lab run)")
    argv = sys.argv[1:] + [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")
                           for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    a = ap.parse_args(argv)
    workers = int(os.environ.get("LAB_CPUS") or 0) or os.cpu_count() or 1
    base = base_commit(a.base)
    head = git("rev-parse", "HEAD")
    print(f"base {base} vs branch {head}")
    print("git diff --stat base HEAD -- bot/:\n" + (git("diff", "--stat", base, "HEAD", "--", "bot/") or "  (none)"))
    tmp = Path(tempfile.mkdtemp(prefix="c113-id-"))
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
        cells = [("control", gauntlet.lineup("control", us), finals),
                 ("warrior", gauntlet.lineup("warrior", us), finals),
                 ("covaliu-notoken", gauntlet.lineup("covaliu-notoken", us), finals),
                 ("allin", gauntlet.lineup("allin", us), finals),
                 ("faulty-crash", gauntlet.lineup("faulty-crash", us), finals),
                 ("gta67", gauntlet.lineup("gta67", us), finals),
                 ("rusher", gauntlet.lineup("rusher", us), finals),
                 ("rusher-mild", gauntlet.lineup("rusher@" + str(REPO / "bot/params/zoo/rusher-mild.json"), us), finals),
                 ("rusher-strong", f"{us}:1+rusher:1+vanilla-opus-v2:2+{STRONG}",
                  ["--suite", "likely", "--preset", "finals", "--ticks", str(a.ticks)]),
                 ("likely", gauntlet.lineup("control", us), ["--suite", "likely", "--preset", "finals", "--ticks", "200"]),
                 ("scenarios", gauntlet.lineup("control", us), ["--scenarios"])]
        for name, lineup, extra in cells:
            print(f"== us={us.rsplit('/', 1)[-1]} {name}: {a.games} games from seed {a.seed}" + (f", T={a.ticks}" if extra is finals else ""))
            runs = {}
            for tag, exe, trace in (("base", exe_base, False), ("branch", exe_head, False), ("branch+trace", exe_head, True)):
                out = tmp / f"{name}-{tag}.jsonl"
                cmd = [str(exe), "--lineup", lineup, *common, *extra, "--out", str(out)] + (["--trace"] if trace else [])
                p = subprocess.run(cmd, cwd=REPO, capture_output=True, text=True)
                if p.returncode != 0:
                    raise SystemExit(f"{name} {tag} failed:\n{p.stderr[-2000:]}")
                runs[tag] = results(out)
                out.unlink()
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
