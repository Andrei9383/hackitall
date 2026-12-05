"""Card #94: one league binary that plays today's spice AND older spice commits, so an RC-vs-baseline A/B is paired
on identical rivals, sim engine and maps (only the strategy in our seat differs).

    python3 team/reports/94/hybrid.py --commits efde523,00e813d --out /tmp/league94     # prints the binary path

Builds bot/cmd/league from a temporary copy of this checkout's bot/ with each commit's bot/internal/spice package
(non-test files, read with `git show`) added as bot/internal/spice_<commit>, registered under the strategy name
spice-<commit> (house spice-<commit>-1). The current checkout's "spice" stays as it is. Nothing in the repo changes.
An old package may import only hackitall/bot/internal/core (checked); core only gained a field since efde523.

Why not two league binaries (gauntlet --baseline-league-bin)? The zoo changed since the morning (covaliu/gta67 ports
were added or replaced by #75/#76/#89/#103), so a rival room cannot be played by an old binary, and any sim change
would be confounded with spice's. identity.py checks that the hybrid's spice-<commit> plays exactly what the old
binary's spice plays where both binaries can play the room.
Stdlib only.
"""
from __future__ import annotations

import argparse
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "arena"))
import toolchain  # noqa: E402

ALLOWED = {"hackitall/bot/internal/core"}


def git(*args: str) -> str:
    return subprocess.run(["git", *args], cwd=REPO, check=True, capture_output=True, text=True).stdout


def resolve(commit: str) -> str:
    try:
        return git("rev-parse", "--verify", "--quiet", f"{commit}^{{commit}}").strip()
    except subprocess.CalledProcessError:
        # a shallow lab checkout: fetch the commit (main's history contains it)
        subprocess.run(["git", "fetch", "--quiet", "origin", commit], cwd=REPO, check=False)
        subprocess.run(["git", "fetch", "--quiet", "--unshallow", "origin"], cwd=REPO, check=False)
        return git("rev-parse", "--verify", f"{commit}^{{commit}}").strip()


def add_old_spice(bot: Path, commit: str) -> str:
    """Copy commit's spice package into bot/internal/spice_<short>; returns the strategy name."""
    full = resolve(commit)
    short = commit[:7]
    name = f"spice-{short}"
    pkg = bot / "internal" / f"spice_{short}"
    pkg.mkdir(parents=True)
    files = [f for f in git("ls-tree", "-r", "--name-only", full, "bot/internal/spice/").split() if
             f.endswith(".go") and not f.endswith("_test.go") and f.count("/") == 3]
    if not files:
        raise SystemExit(f"{commit}: no bot/internal/spice package")
    registered = 0
    for f in files:
        src = git("show", f"{full}:{f}")
        for imp in re.findall(r'"(hackitall/[^"]+)"', src):
            if imp not in ALLOWED:
                raise SystemExit(f"{commit}:{f} imports {imp}: the hybrid build supports core-only spice packages")
        src, n = re.subn(r'core\.Register\("spice",', f'core.Register("{name}",', src)
        registered += n
        (pkg / Path(f).name).write_text(src)
    if registered != 1:
        raise SystemExit(f"{commit}: expected one core.Register(\"spice\", ...), found {registered}")
    (bot / "internal" / "all" / f"spice_{short}.go").write_text(
        f'package all\n\nimport _ "hackitall/bot/internal/spice_{short}" // card #94: strategy "{name}" = spice at {full}\n')
    return name


def build(commits: list[str], out: Path) -> Path:
    tmp = Path(tempfile.mkdtemp(prefix="hybrid94-"))
    try:
        bot = tmp / "bot"
        shutil.copytree(REPO / "bot", bot, ignore=shutil.ignore_patterns("rooms", "*.jsonl", "spicebot"))
        names = [add_old_spice(bot, c) for c in commits]
        out.parent.mkdir(parents=True, exist_ok=True)
        toolchain.build_go(bot, "./cmd/league", out)
        print(f"[hybrid94] {out}: spice (this checkout {git('rev-parse', '--short', 'HEAD').strip()}) + "
              f"{', '.join(names)}", file=sys.stderr, flush=True)
        return out
    finally:
        shutil.rmtree(tmp, ignore_errors=True)


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--commits", required=True, help="comma-separated commits, e.g. efde523,00e813d")
    ap.add_argument("--out", required=True, help="path of the league binary to write")
    a = ap.parse_args()
    print(build([c.strip() for c in a.commits.split(",") if c.strip()], Path(a.out).resolve()))
    return 0


if __name__ == "__main__":
    sys.exit(main())
