"""Fast checks that run on every `lab submit` (no game server needed; a real match is `--run sim`)."""
import random
import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "arena"))
import arena  # noqa: E402
import toolchain  # noqa: E402


def test_grid_params_become_bot_flags(monkeypatch):
    monkeypatch.setenv("LAB_PARAM_SEED", "3")        # a match setting: not a bot flag
    monkeypatch.setenv("LAB_PARAM_TICKS", "200")     # a match setting: not a bot flag
    monkeypatch.setenv("LAB_PARAM_PRICE_MARGIN", "1.5")
    assert arena.bot_flags_from_env_and_args(["bid-multiplier=0.2"]) == ["--price-margin", "1.5", "--bid-multiplier", "0.2"]


def test_reference_opponents_sign_contracts_the_server_accepts():
    rng = random.Random(1)
    for ticks in (10, 50, 1800):
        cap = max(1, int(ticks * 0.1))
        for _ in range(50):
            f = arena.reference_flags(rng, ticks)
            assert 1 <= int(f[f.index("--contract-dur") + 1]) <= cap


def test_go_bots_build_and_vet(tmp_path):
    for module in (toolchain.REPO / "bot", toolchain.REPO / "spicerush" / "playbot"):
        toolchain.build_go(module, "./cmd/bot", tmp_path / module.name)
        subprocess.run([str(toolchain.go()), "vet", "./..."], cwd=module, env=toolchain.go_env(), check=True)
        subprocess.run([str(toolchain.go()), "test", "./..."], cwd=module, env=toolchain.go_env(), check=True)
