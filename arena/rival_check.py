"""Between rounds: what did the rivals with public repos change? Read-only (GitHub API through the gh CLI).

    python3 arena/rival_check.py                         commits since the last known sha + diffs of their params
    python3 arena/rival_check.py --since covaliu=aa1e104 --since gta67=a34e81f
    python3 arena/rival_check.py --state ~/rivals.json   remember the heads seen, next run starts from them
    python3 arena/rival_check.py --all-files             also list every changed file, not only the watched ones

Only text goes over the wire (compare + contents endpoints); nothing is cloned, built or run. Their files are their
guesses (a public repo can be a bait): a diff says what they will probably run next round, not what is true.

What to look at (card #82): covaliu's DefaultConfig (spicebot/internal/strat/brain.go; the Config struct is in
types.go) and its playbook presets (spicebot/playbook/*.json: aggressive_auction, conservative_auction, balanced,
price_war; enabled.json says which is on); gta67's tuned spicebot/params/best.json and the code defaults in
spicebot/internal/params/*.go.
"""
from __future__ import annotations

import argparse
import base64
import difflib
import fnmatch
import json
import re
import subprocess
import sys
from pathlib import Path

REPOS = {
    "covaliu": {"repo": "CovaliuMihai-Sarmis/hackitall", "branch": "main", "since": "d9ff9a4",
                "watch": ["spicebot/internal/strat/brain.go", "spicebot/internal/strat/types.go",
                          "spicebot/playbook/*"],
                "funcs": {"spicebot/internal/strat/brain.go": "DefaultConfig"}},
    "gta67": {"repo": "FilipClaudiuAndrei/GTA67", "branch": "spicebot-local", "since": "a34e81f",
              "watch": ["spicebot/params/*.json", "spicebot/internal/params/*.go"], "funcs": {}},
}


def gh(path: str, raw: bool = False) -> bytes:
    cmd = ["gh", "api", path] + (["-H", "Accept: application/vnd.github.raw"] if raw else [])
    r = subprocess.run(cmd, capture_output=True, timeout=60)
    if r.returncode != 0:
        raise RuntimeError(f"gh api {path}: {r.stderr.decode(errors='replace').strip()}")
    return r.stdout


def content(repo: str, path: str, ref: str) -> str | None:
    try:
        return gh(f"repos/{repo}/contents/{path}?ref={ref}", raw=True).decode(errors="replace")
    except RuntimeError:
        return None  # added or removed in this range


def go_func(src: str, name: str) -> str | None:
    """The text of `func name(...) ... {` up to its closing brace at column 0 (gofmt'd code)."""
    m = re.search(rf"^func {re.escape(name)}\b.*$", src, re.M)
    if not m:
        return None
    end = src.find("\n}\n", m.start())
    return src[m.start(): end + 3 if end >= 0 else len(src)]


def udiff(a: str | None, b: str | None, name: str) -> list[str]:
    return list(difflib.unified_diff((a or "").splitlines(), (b or "").splitlines(), f"{name} (before)",
                                     f"{name} (now)", n=2, lineterm=""))


def check(key: str, cfg: dict, since: str, all_files: bool, max_lines: int) -> str:
    repo, branch = cfg["repo"], cfg["branch"]
    cmp = json.loads(gh(f"repos/{repo}/compare/{since}...{branch}"))
    commits = cmp.get("commits") or []
    head = commits[-1]["sha"] if commits else (cmp.get("merge_base_commit") or {}).get("sha", since)
    print(f"== {key}: github.com/{repo} ({branch}) since {since[:7]}: {cmp.get('status')}, "
          f"{len(commits)} new commit(s), head {head[:7]}")
    for c in commits:
        msg = c["commit"]["message"].splitlines()[0]
        print(f"   {c['sha'][:7]} {c['commit']['committer']['date']} {msg[:150]}")
    files = cmp.get("files") or []
    if all_files and files:
        print("   changed files: " + ", ".join(f"{f['filename']} ({f['status']})" for f in files))
    watched = [f for f in files if any(fnmatch.fnmatch(f["filename"], w) for w in cfg["watch"])]
    if not watched:
        print("   no watched parameter/config file changed" + (f" ({len(files)} other files)" if files else ""))
        return head
    base_ref = (cmp.get("merge_base_commit") or {}).get("sha", since)
    for f in watched:
        name = f["filename"]
        before = content(repo, name, base_ref) if f["status"] != "added" else None
        after = content(repo, name, head) if f["status"] != "removed" else None
        fn = cfg["funcs"].get(name)
        if fn:
            a, b = go_func(before or "", fn), go_func(after or "", fn)
            if a == b:
                print(f"-- {name} ({f['status']}, {f.get('changes', '?')} lines): {fn} unchanged")
                continue
            print(f"-- {name}: {fn} changed")
            lines = udiff(a, b, f"{name}:{fn}")
        else:
            print(f"-- {name} ({f['status']})")
            lines = udiff(before, after, name)
        for ln in lines[:max_lines]:
            print("   " + ln)
        if len(lines) > max_lines:
            print(f"   ... {len(lines) - max_lines} more diff lines (--max-lines)")
    return head


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--since", action="append", default=[], metavar="NAME=SHA", help="start point per repo")
    ap.add_argument("--state", help="JSON file with the last heads seen (read, then updated)")
    ap.add_argument("--only", help="comma-separated repo names (%s)" % ",".join(REPOS))
    ap.add_argument("--all-files", action="store_true")
    ap.add_argument("--max-lines", type=int, default=200, help="diff lines printed per file")
    a = ap.parse_args(argv)
    since = {k: c["since"] for k, c in REPOS.items()}
    state_path = Path(a.state).expanduser() if a.state else None
    if state_path and state_path.exists():
        since.update(json.loads(state_path.read_text()))
    for s in a.since:
        k, _, v = s.partition("=")
        if k not in REPOS or not v:
            ap.error(f"--since {s}: expected one of {','.join(REPOS)}=<sha>")
        since[k] = v
    heads, failed = {}, False
    for k in (a.only.split(",") if a.only else REPOS):
        try:
            heads[k] = check(k, REPOS[k], since[k], a.all_files, a.max_lines)
        except Exception as e:  # a repo made private or renamed must not stop the other check
            print(f"== {k}: FAILED {e}")
            failed = True
        print()
    if state_path:
        state_path.write_text(json.dumps({**since, **heads}, indent=1))
        print(f"heads saved to {state_path}")
    else:
        print("next time: python3 arena/rival_check.py " + " ".join(f"--since {k}={v[:7]}" for k, v in heads.items()))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
