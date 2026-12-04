"""Stand-in for the arena runner: plays N games with a seed and reports the win rate.

Replace with the real simulator once the HackITall brief is out. Contract with the lab:
  - one seed per run: python sim.py --seed 3     (lab submit <card> --run sim --grid seed=1..16)
  - print "LAB_METRIC win_rate=<0..1>" (or write JSON to $LAB_METRICS); the leaderboard averages over seeds.
  - use $LAB_CPUS cores at most.
"""
import argparse, os, random

ap = argparse.ArgumentParser()
ap.add_argument("--seed", type=int, default=1)
ap.add_argument("--games", type=int, default=200)
a = ap.parse_args()
rng = random.Random(a.seed)
wins = sum(rng.random() < 0.55 for _ in range(a.games))
print(f"seed={a.seed} games={a.games} wins={wins} cpus={os.environ.get('LAB_CPUS', '?')} host={os.uname().nodename}")
print(f"LAB_METRIC win_rate={wins / a.games:.4f}")
