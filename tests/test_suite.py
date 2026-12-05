"""The map suite (bot/internal/mapgen/suite.go, team/maps.md): committed files match the generator, and the real
game server accepts every map. The upload test starts the engine, so it runs only where the server jar is
already built (the sim machines); elsewhere it is skipped. Run it by hand: python3 -m pytest -q tests/test_suite.py"""
import os
import subprocess
import sys
import tempfile
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "arena"))
import arena  # noqa: E402
import toolchain  # noqa: E402

SUITE = toolchain.REPO / "bot" / "maps" / "suite"
TRIAL = toolchain.REPO / "bot" / "maps" / "trial"  # the organizers' trial maps (card #128, arena/trial/world2map.py)


def generate(dest: Path) -> None:
    subprocess.run([str(toolchain.go()), "run", "./cmd/mapgen", "--suite", "all", "--dir", str(dest)],
                   cwd=toolchain.REPO / "bot", env=toolchain.go_env(), check=True, stdout=subprocess.DEVNULL)


def test_committed_suite_matches_generator(tmp_path):
    generate(tmp_path)
    fresh = sorted(p.name for p in tmp_path.glob("*.json"))
    committed = sorted(p.name for p in SUITE.glob("*.json"))
    assert fresh == committed, "bot/maps/suite is stale: cd bot && go run ./cmd/mapgen --suite all --dir maps/suite"
    for name in fresh:
        assert (tmp_path / name).read_bytes() == (SUITE / name).read_bytes(), f"{name} differs from the generator"


def test_trial_zips_match_json(tmp_path):
    for js in sorted(TRIAL.glob("*.json")):
        if js.name.endswith(".config.json"):
            continue
        base = tmp_path / js.stem
        subprocess.run([str(toolchain.go()), "run", "./cmd/mapgen", "--from", str(js), "--out", str(base)],
                       cwd=toolchain.REPO / "bot", env=toolchain.go_env(), check=True, stdout=subprocess.DEVNULL)
        assert (TRIAL / f"{js.stem}.zip").read_bytes() == base.with_suffix(".zip").read_bytes(), \
            f"bot/maps/trial/{js.stem}.zip is stale: cd bot && go run ./cmd/mapgen --from maps/trial/{js.name} --out maps/trial/{js.stem}"


def jar_ready() -> bool:
    try:
        return (toolchain.tools_dir() / "jars" / f"game-server-{toolchain.source_hash()}.jar").exists()
    except Exception:
        return False


@pytest.mark.skipif(not jar_ready() and not os.environ.get("SUITE_UPLOAD"), reason="server jar not built here")
def test_server_accepts_every_suite_map():
    out = Path(tempfile.mkdtemp(prefix="suite-upload-"))
    srv = arena.start_server(out, 2)
    try:
        failures = []
        for z in sorted(SUITE.glob("*.zip")) + sorted(TRIAL.glob("*.zip")):
            try:
                arena.upload_map(srv, z)
            except Exception as e:  # noqa: BLE001
                failures.append(f"{z.name}: {e}")
        assert not failures, "\n".join(failures)
    finally:
        for p in arena.PROCS:
            p.kill()
