"""Card #101: proof that the branch at default params plays exactly like card #95's head (bit-identical games).

    python3 team/reports/101/identity_check.py [--base REF] [--games 32] [--seed 101900] [--ticks 500,50]

A copy of team/reports/95/identity_check.py with two changes: the base is card #95's head (default: the merge base
of HEAD and origin/card/95, i.e. the #95 this branch is built on; else the merge base with origin/main), and the
negative control is bot/params/c95-pre.json (the pre-#95 premiums): #95's own control file equals #95's new
default (they differed only in tick0Premium, which #95 made 3), so it can no longer show that the comparison sees
a different param file.

Builds bot/cmd/league twice with the arena toolchain: from the base commit (`git diff base HEAD -- bot/` is
printed) and from this checkout. Plays the same cells with both and compares, game by game, every house (score,
rank, revenue, balance, telemetry, store results) and the auction rounds in the --out JSONL, after dropping only
output-only fields (spice report keys premium_*, engine telemetry premium*; card #101 adds premium_switch*,
premium_valcap*, premium_valflat* and only with its flags on). The branch is also played with the explicit file
spice@bot/params/default.json (new fields premValue/premValueEvidence/premSwitch/scarce*Premium at their defaults).
Negative control: the branch with bot/params/c95-pre.json must differ from the branch default.
Cells: the gauntlet control, warrior, covaliu, gta67 and pebble rooms (finals40, --preset finals --map-visible,
each T of --ticks) and --scenarios (control lineup, --map-visible). Stdlib only; $LAB_CPUS workers.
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
    for main in ("origin/card/95", "origin/main", None):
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


# Output-only telemetry (spice's report: premium_*; engine telemetry: premium*); everything else must match.
def strip_new(houses):
    for h in houses:
        rep = h.get("report")
        if rep:
            h["report"] = {k: v for k, v in rep.items() if not k.startswith("premium_")}
        tel = h.get("telemetry")
        if tel:
            h["telemetry"] = {k: v for k, v in tel.items() if not k.startswith("premium")}
        h.pop("strategy", None)  # the lineup label (spice vs spice@default.json), not a result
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
    ap.add_argument("--seed", type=int, default=101900)
    ap.add_argument("--ticks", default="500,50")
    argv = sys.argv[1:] + [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")
                           for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    a = ap.parse_args(argv)
    workers = int(os.environ.get("LAB_CPUS") or 0) or os.cpu_count() or 1
    base = base_commit(a.base)
    head = git("rev-parse", "HEAD")
    print(f"base {base} vs branch {head}")
    print("git diff --stat base HEAD -- bot/:\n" + (git("diff", "--stat", base, "HEAD", "--", "bot/") or "  (none)"))
    tmp = Path(tempfile.mkdtemp(prefix="c101-id-"))
    bins = toolchain.private_bin_dir()
    exe_base = toolchain.build_go(export_bot(base, tmp / "base"), "./cmd/league", bins / "league-base")
    exe_head = toolchain.build_go(REPO / "bot", "./cmd/league", bins / "league-branch")

    common = ["--games", str(a.games), "--seed", str(a.seed), "--workers", str(workers), "--map-visible"]
    explicit = f"spice@{REPO / 'bot/params/default.json'}"
    variant = f"spice@{REPO / 'bot/params/c95-pre.json'}"
    cells = []
    for t in [int(x) for x in str(a.ticks).split(",") if x.strip()]:
        finals = ["--suite", "finals40", "--preset", "finals", "--ticks", str(t)]
        for room in ("control", "warrior", "covaliu", "gta67", "pebble"):
            cells.append((f"{room} T={t}", room, finals))
    cells.append(("scenarios", "control", ["--scenarios"]))
    ok = True
    for name, room, extra in cells:
        print(f"== {name}: {a.games} games from seed {a.seed}")
        runs = {}
        arms = [("base", exe_base, "spice"), ("branch", exe_head, "spice"), ("branch+file", exe_head, explicit)]
        if room == "control":
            arms.append(("branch+c95-pre", exe_head, variant))
        for tag, exe, us in arms:
            out = tmp / f"{name.replace(' ', '_')}-{tag}.jsonl"
            cmd = [str(exe), "--lineup", gauntlet.lineup(room, us), *common, *extra, "--out", str(out)]
            p = subprocess.run(cmd, cwd=REPO, capture_output=True, text=True)
            if p.returncode != 0:
                raise SystemExit(f"{name} {tag} failed:\n{p.stderr[-2000:]}")
            runs[tag] = results(out)
            out.unlink()
        ok &= compare("base vs branch", runs["base"], runs["branch"])
        ok &= compare("branch vs branch with default.json", runs["branch"], runs["branch+file"])
        if "branch+c95-pre" in runs:
            print("  negative control (must differ): branch default vs branch with c95-pre.json")
            if compare("default vs c95-pre", runs["branch"], runs["branch+c95-pre"]):
                ok = False
                print("    the comparison does not see a different param file: broken")
        sys.stdout.flush()
    print("ALL IDENTICAL" if ok else "DIFFERENCES FOUND")
    print(f"LAB_METRIC identical={1 if ok else 0}")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
