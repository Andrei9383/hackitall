"""Card #95: arena/gauntlet.py for one variant in our seat, then every game as one line in the log.

    python3 team/reports/95/run.py --us spice@bot/params/c95-Bs.json --ticks 500 --games 128 --seed 95000 \
        --rooms covaliu,gta67 [any gauntlet.py flag]

On the lab the --grid values arrive as LAB_PARAM_* and are passed to gauntlet.py as flags (like gauntlet.py itself
reads them). The arms of an A/B are separate runs with the same --seed/--games/--suite/--rooms: the sim is
deterministic, so team/reports/95/analyze.py pairs them game by game from the logs (`lab logs <run>`).

After gauntlet's own report (tails vs this arm's control), one header line and one line per game and room:

    PG95H <field names>
    PG95 <suite> <seed> <room> <T> <game> <map> <values in header order>

with our house's score, rank, stores, customers, the engine telemetry (contract spend, premium classes of card #95,
queue and cancel leaks) and spice's own report (premium by source; 0 for other strategies), plus the premium the
rest of the field paid. Stdlib only.
"""
from __future__ import annotations

import json
import os
import re
import sys
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "arena"))
import gauntlet  # noqa: E402

TEL = ["contractSpend", "premiumSpend", "premiumIdle", "premiumDecisive", "premiumMissed", "premiumT0",
       "premiumT0Decisive", "expiredInQueue", "cancelPenalty", "refunds", "queuedTicks", "delivered", "overflow",
       "sold", "stockoutTicks", "auctionSpend"]
REP = ["premium_spend", "premium_t0", "premium_bump", "premium_busy", "premium_offer", "premium_queued",
       "premium_unc", "premium_freed", "premium_blind", "premium_other", "premium_miss", "premium_miss_t0",
       "offer_escalations", "contracts_signed", "blind_signs"]
FIELDS = ["score", "rank", "stores", "customers"] + [f"tel.{k}" for k in TEL] + [f"rep.{k}" for k in REP] + \
    ["field_premium", "field_contract"]


def flag(argv: list[str], name: str, default: str) -> str:
    for i, a in enumerate(argv):
        if a == name and i + 1 < len(argv):
            return argv[i + 1]
        if a.startswith(name + "="):
            return a.split("=", 1)[1]
    return default


def num(v) -> str:
    if isinstance(v, float) and v != int(v):
        return f"{v:.2f}"
    return str(int(v or 0))


def dump(out: Path, us: str, suite: str, seed: str) -> None:
    name = gauntlet.us_name(us)
    print("PG95H " + " ".join(FIELDS))
    for path in sorted(out.glob("*.jsonl")):
        m = re.match(r"(.*)-T(\d+)$", path.stem)
        if not m or path.stem.startswith("base-"):
            continue
        room, t = m.group(1), m.group(2)
        games = [json.loads(line) for line in open(path) if line.strip()]
        for g in sorted(games, key=lambda g: g["game"]):
            h = gauntlet.find_us(g, name)
            tel, rep = h.get("telemetry") or {}, h.get("report") or {}
            cust = sum(s.get("customers", 0) for s in h.get("storeResults") or [])
            others = [x for x in g["houses"] if x["name"] != name]
            fp = sum((x.get("telemetry") or {}).get("premiumSpend", 0) for x in others)
            fc = sum((x.get("telemetry") or {}).get("contractSpend", 0) for x in others)
            vals = [h["score"], h.get("rank", 0), h.get("stores", 0), cust] + [tel.get(k, 0) for k in TEL] + \
                [rep.get(k, 0) for k in REP] + [fp, fc]
            print(f"PG95 {suite} {seed} {room} {t} {g['game']} {g.get('map', '-') or '-'} " + " ".join(num(v) for v in vals))


def main() -> int:
    # LAB_PARAM_CELL only labels a batch: the lab replaces earlier runs with the same grid parameters whatever
    # the --cmd, so batches that share us/ticks need a distinct cell=... to coexist.
    argv = sys.argv[1:] + [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_") and k != "LAB_PARAM_CELL"
                           for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    if "--baseline" in argv:
        raise SystemExit("run.py plays one arm: run the baseline as its own --us and pair with analyze.py")
    out = Path(os.environ["LAB_OUTPUT_DIR"]) / "g95" if os.environ.get("LAB_OUTPUT_DIR") else \
        Path(tempfile.mkdtemp(prefix="g95-"))
    out.mkdir(parents=True, exist_ok=True)
    rc = gauntlet.main(argv + ["--out", str(out)])
    sys.stdout.flush()
    dump(out, flag(argv, "--us", "spice"), flag(argv, "--suite", "finals40"), flag(argv, "--seed", "1"))
    return rc


if __name__ == "__main__":
    sys.exit(main())
