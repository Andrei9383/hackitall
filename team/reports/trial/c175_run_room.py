"""Run one c172 scenario with the same settings as c172_place.play, keeping the --out file (bid log on)."""
import sys, types
from pathlib import Path
REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "team/reports/trial"))
import c177_place  # registers e-* scenarios
import c172_place as P
scen, games, seed, arm, out = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), sys.argv[4], sys.argv[5]
extra = " ".join(sys.argv[6:])
a = types.SimpleNamespace(games=games, seed=seed, extra=extra)
P.play(a, P.build_league(), scen, arm, Path(out).resolve())
