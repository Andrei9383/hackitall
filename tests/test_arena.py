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
    assert f[1][1] == ["--strategy", "filler", "--tick0", "classic"]
    assert arena.make_field("zoo:whale", 1, random.Random(1), 50, "fast")[0][1] == ["--strategy", "whale", "--tick0", "fast"]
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


def test_field_tick0_is_a_match_setting_not_a_bot_flag(monkeypatch):
    monkeypatch.setenv("LAB_PARAM_FIELD_TICK0", "fast")
    monkeypatch.setenv("LAB_PARAM_TICK0", "classic")  # ours: a bot flag
    assert arena.bot_flags_from_env_and_args([]) == ["--tick0", "classic"]


def test_playing_window_from_server_log(tmp_path):
    log = tmp_path / "server.log"
    log.write_text("10:00:00.100 [game=1 tick=0 team=game-loop request=] INFO  c.h.r.s.SimulationEngine - "
                   "all auction rounds closed; phase=PLAYING reason=auctions_complete\n"
                   "10:00:01.850 [game=1 tick=1 team=game-loop request=] INFO  c.h.r.s.SimulationEngine - "
                   "tick=1 deliveredUnits=0 activated=12 expired=0 sold=0 revenue=0\n")
    assert arena.playing_window(log) == 1750
    assert arena.playing_window(tmp_path / "missing.log") is None


def test_botlog_tick0_reads_the_engine_truth(tmp_path):
    import json
    import botlog
    recs = [
        {"t": 1000, "kind": "event", "name": "auction", "data": {"roundId": 40, "status": "CLOSED"}},
        {"t": 1001, "kind": "driver", "name": "tick0-fast", "data": {}},
        {"t": 1060, "kind": "call", "name": "tick", "data": {"tick": 0, "phase": "PLAYING"}},
        {"t": 1065, "kind": "action", "name": "sign", "data": {"OK": False, "Code": "DURATION_LIMIT",
                                                                 "Action": {"Dur": 1_000_000_000}}},
        {"t": 1120, "kind": "action", "name": "sign", "data": {"OK": True, "Action": {"Dur": 50}}},
        {"t": 1900, "kind": "event", "name": "tick", "data": {"tick": 1, "phase": "PLAYING"}},
        {"t": 1950, "kind": "event", "name": "contracts", "data": {"contracts": [
            {"contractId": 1, "quantityPerTick": 30, "durationTicks": 50, "endTick": 50, "status": "ACTIVE"},
            {"contractId": 2, "quantityPerTick": 9, "durationTicks": 50, "endTick": 51, "status": "QUEUED"}]}},
    ]
    p = tmp_path / "x.jsonl"
    p.write_text("\n".join(json.dumps(r) for r in recs))
    k = botlog.tick0(p)
    assert k["hit"] is True and k["tick0_contracts"] == 1 and k["tick0_qty"] == 30 and k["fast"] is True
    assert (k["close_to_call"], k["close_to_sign"], k["close_to_tick1"]) == (60, 120, 900)
    assert k["signs_before_tick1"] == 1
