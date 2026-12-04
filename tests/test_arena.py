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


def test_set_params_become_strategy_overrides(monkeypatch):
    monkeypatch.setenv("LAB_PARAM_SET_REPUTATION_WEIGHT", "0.5")
    monkeypatch.setenv("LAB_PARAM_DEMAND_PER_CUSTOMER", "1.2")  # a game setting: not a bot flag
    assert arena.bot_flags_from_env_and_args([]) == ["--set", "reputationWeight=0.5"]


def test_zoo_field_deals_strategies_in_turn():
    f = arena.make_field("zoo:whale,filler", 5, random.Random(1), 50)
    assert [k for k, _ in f] == ["zoo-whale", "zoo-filler", "zoo-whale", "zoo-filler", "zoo-whale"]
    assert f[1][1] == ["--strategy", "filler"]
    assert [k for k, _ in arena.make_field("ref", 3, random.Random(1), 50)] == ["ref"] * 3


def test_game_settings_are_init_fields():
    src = (toolchain.GAME_SERVER / "src/main/java/com/hackathon/retail/dto/GameInitRequest.java").read_text()
    for field in arena.GAME_SETTINGS.values():
        assert f" {field}," in src or f" {field}\n" in src, field


def test_mapgen_scenario_files(tmp_path):
    zip_path, sc = arena.scenario_files(3, tmp_path)
    import zipfile
    names = set(zipfile.ZipFile(zip_path).namelist())
    assert {"map.yaml", "stores.yaml", "zones.yaml", "suppliers.yaml"} <= names
    assert sc["config"]["playingTicks"] > 0 and sc["houses"] >= 4


def test_hint_ticks_is_a_match_setting_not_a_bot_flag(monkeypatch):
    monkeypatch.setenv("LAB_PARAM_HINT_TICKS", "1")
    assert arena.bot_flags_from_env_and_args([]) == []
