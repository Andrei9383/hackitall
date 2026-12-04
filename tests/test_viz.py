"""viz/ (the shared app, card #40): its server's log parser and command splitting, run with Node's test runner."""
import shutil
import subprocess
from pathlib import Path

import pytest

REPO = Path(__file__).resolve().parent.parent


@pytest.mark.skipif(shutil.which("node") is None, reason="no node")
def test_viz_server():
    r = subprocess.run(["node", "--test", "viz/server/parse.test.mjs"], cwd=REPO, capture_output=True, text=True, timeout=120)
    assert r.returncode == 0, r.stdout + r.stderr
