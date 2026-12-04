import subprocess, sys


def test_sim_reports_win_rate():
    out = subprocess.run([sys.executable, "sim.py", "--seed", "1", "--games", "10"], capture_output=True, text=True, check=True).stdout
    assert "LAB_METRIC win_rate=" in out
