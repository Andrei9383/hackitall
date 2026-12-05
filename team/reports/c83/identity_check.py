"""Card #77: proof that the sim trace extension changes no result.

    python3 team/reports/c83/identity_check.py [--base REF] [--games 32] [--seed 77500] [--ticks 500]

Builds bot/cmd/league twice with the arena toolchain: from the base commit (default: the merge base of HEAD and
origin/main, i.e. the main this branch contains; `git diff base HEAD -- bot/` is printed) and from this checkout.
Plays the same cells with both and compares, game by game, every house (score, rank, revenue, balance, telemetry,
store results) and the auction rounds in the --out JSONL. Then plays the branch again with --trace and compares
it with the branch without it (the trace must not change results). Prints "identical N/N" per comparison or the
first differences. Cells: the gauntlet control lineup and the warrior room (finals40, --preset finals
--map-visible, T=--ticks) and --scenarios (control lineup, --map-visible). Stdlib only; $LAB_CPUS workers.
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


# Card #83 adds report-only diagnostics (spice's bot report); everything else must match main exactly.
NEW_REPORT_KEYS = {"learn_censored_ticks", "learn_floor_raises", "learn_samples", "learn_selling_ticks",
                   "nosale_max_streak", "nosale_rescues", "nosale_ticks", "avg_listed_price"}


def strip_new(houses):
    for h in houses:
        rep = h.get("report")
        if rep:
            h["report"] = {k: v for k, v in rep.items() if k not in NEW_REPORT_KEYS}
    return houses


def results(path: Path) -> dict[int, str]:
    """Per game: the canonical JSON of what a result is (houses, rounds, ticks); the trace and map are dropped."""
    out = {}
    with open(path) as f:
        for line in f:
            if not line.strip():
                continue
            g = json.loads(line)
            out[g["game"]] = json.dumps({"houses": strip_new(g["houses"]), "rounds": g.get("rounds"), "ticks": g.get("ticks"),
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
    ap.add_argument("--seed", type=int, default=77500)
    ap.add_argument("--ticks", type=int, default=500)
    argv = sys.argv[1:] + [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")
                           for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    a = ap.parse_args(argv)
    workers = int(os.environ.get("LAB_CPUS") or 0) or os.cpu_count() or 1
    base = base_commit(a.base)
    head = git("rev-parse", "HEAD")
    print(f"base {base} (merge base with main) vs branch {head}")
    print("git diff --stat base HEAD -- bot/:\n" + (git("diff", "--stat", base, "HEAD", "--", "bot/") or "  (none)"))
    tmp = Path(tempfile.mkdtemp(prefix="c77-id-"))
    bins = toolchain.private_bin_dir()
    exe_base = toolchain.build_go(export_bot(base, tmp / "base"), "./cmd/league", bins / "league-base")
    exe_head = toolchain.build_go(REPO / "bot", "./cmd/league", bins / "league-branch")

    common = ["--games", str(a.games), "--seed", str(a.seed), "--workers", str(workers), "--map-visible"]
    finals = ["--suite", "finals40", "--preset", "finals", "--ticks", str(a.ticks)]
    cells = [("control", gauntlet.lineup("control", "spice"), finals),
             ("warrior", gauntlet.lineup("warrior", "spice"), finals),
             ("covaliu", gauntlet.lineup("covaliu", "spice"), finals),
             ("gta67", gauntlet.lineup("gta67", "spice"), finals),
             ("scenarios", gauntlet.lineup("control", "spice"), ["--scenarios"])]
    ok = True
    branch = {}
    for name, lineup, extra in cells:
        print(f"== {name}: {a.games} games from seed {a.seed}" + (f", T={a.ticks}" if extra is finals else ""))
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
        branch[name] = runs["branch"]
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
