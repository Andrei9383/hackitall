"""arena/standings.py on small live-driver logs (record shape as bot/internal/live/log.go writes them) and
arena/rival_check.py's offline helpers."""
import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "arena"))
import rival_check  # noqa: E402
import standings  # noqa: E402


def entry(team, score, cls=None):
    e = {"teamName": team, "score": score, "balance": score - 500, "totalRevenue": score // 2,
         "classificationStatus": cls, "dsqReason": None}
    return e


def write_log(path: Path, boards, finished=True, junk_tail=True):
    """boards: list of (tick, [entries]); the last one is the FINISHED tick when finished=True."""
    t = 1_700_000_000_000
    lines = [{"t": t, "kind": "rest", "name": "game/state", "data": {"gameName": "final round", "phase": "AUCTION"}}]
    for i, (tick, lb) in enumerate(boards):
        t += 2000
        phase = "FINISHED" if finished and i == len(boards) - 1 else "PLAYING"
        lines.append({"t": t, "kind": "event", "name": "tick", "data": {"tick": tick, "phase": phase, "leaderboard": lb}})
        lines.append({"t": t + 1, "kind": "event", "name": "market", "data": {"stores": []}})
    path.parent.mkdir(parents=True, exist_ok=True)
    text = "\n".join(json.dumps(r) for r in lines) + "\n"
    if junk_tail:
        text += '{"t": 1, "kind": "event", "na'  # a kill -9 cut the last line
    path.write_text(text)


def test_two_rounds_from_logs(tmp_path, capsys):
    # round 1: our bot restarted once (two files); the FINISHED board is in the second one
    write_log(tmp_path / "r1" / "20261206-090000_final_round_Our_Team.jsonl",
              [(10, [entry("Our Team", 150_000), entry("Rival A", 160_000), entry("Rival B", 90_000)])], finished=False)
    write_log(tmp_path / "r1" / "20261206-091500_final_round_Our_Team.jsonl",
              [(49, [entry("Our Team", 2_400_000), entry("Rival A", 2_000_000), entry("Rival B", 100_000, "DNQ")]),
               (50, [entry("Our Team", 2_500_000), entry("Rival A", 2_100_000), entry("Rival B", 100_000, "DNQ")])])
    write_log(tmp_path / "r2" / "20261206-100000_final_round_2_Our_Team.jsonl",
              [(50, [entry("Our Team", 1_000_000), entry("Rival A", 1_900_000), entry("Rival B", 800_000)])])
    assert standings.main([str(tmp_path / "r1"), str(tmp_path / "r2"), "--rounds", "3"]) == 0
    out = capsys.readouterr().out
    cum = out[out.index("CUMULATIVE"):]
    rows = [ln.split() for ln in cum.splitlines()[2:5]]
    assert rows[0][1:3] == ["Rival", "A"] and rows[0][3] == "4,000,000"
    assert rows[1][1:3] == ["Our", "Team"] and rows[1][3] == "3,500,000" and rows[1][4] == "-500,000"
    assert "<- us" in cum.splitlines()[3]
    assert "DNQ" in cum.splitlines()[4]
    assert "gap to best rival (Rival A) -500,000" in out
    # scale = 0.2 x mean winning net worth (2.5M, 1.9M) = 440,000
    assert "= -500,000 / (440,000 x sqrt(1)) = -1.14" in out
    assert "FINISHED tick 50" in out and "PARTIAL" not in out
    # the DNQ house ranks below the classified ones within the round, whatever its score
    r1 = out[: out.index("ROUND 2")]
    assert r1.index("Rival A") < r1.index("Rival B")


def test_fallbacks_saved_leaderboard_and_partial(tmp_path, capsys):
    # round 1: bot died before the end, but the operator saved GET /leaderboard
    write_log(tmp_path / "r1" / "x_g_Us.jsonl", [(30, [entry("Us", 5), entry("Them", 7)])], finished=False)
    (tmp_path / "r1" / "leaderboard.json").write_text(json.dumps([entry("Them", 900), entry("Us", 1000)]))
    # round 2: only a partial log
    write_log(tmp_path / "r2" / "y_g_Us.jsonl", [(40, [entry("Us", 300), entry("Them", 100)])], finished=False)
    assert standings.main([str(tmp_path / "r1"), str(tmp_path / "r2")]) == 0
    cap = capsys.readouterr()
    assert "leaderboard.json (GET /leaderboard)" in cap.out
    assert "[PARTIAL]" in cap.out and "PARTIAL" in cap.err
    cum = cap.out[cap.out.index("CUMULATIVE"):]
    first = cum.splitlines()[2].split()
    assert first[1] == "Us" and first[2] == "1,300"


def test_log_and_saved_board_disagree_warns(tmp_path, capsys):
    write_log(tmp_path / "r1" / "x_g_Us.jsonl", [(50, [entry("Us", 10), entry("Them", 20)])])
    (tmp_path / "r1" / "leaderboard.json").write_text(json.dumps([entry("Us", 11), entry("Them", 20)]))
    standings.main([str(tmp_path / "r1"), "--me", "Us"])
    cap = capsys.readouterr()
    assert "disagree on 1 scores" in cap.err
    assert "FINISHED tick 50" in cap.out


def test_arena_results_json(tmp_path, capsys):
    p = tmp_path / "results.json"
    p.write_text(json.dumps({"results": {"standings": [
        {"rank": 1, "teamName": "us-1", "finalScore": 400, "balance": 1, "totalRevenue": 2},
        {"rank": 2, "teamName": "ref-2", "finalScore": 300, "balance": 1, "totalRevenue": 2}]}}))
    standings.main([str(p), "--me", "us-1"])
    out = capsys.readouterr().out
    assert "US (us-1): place 1" in out and "+100" in out


def test_rival_check_go_func_and_diff():
    before = "package strat\n\nfunc DefaultConfig() Config {\n\treturn Config{\n\t\tA: 1,\n\t}\n}\n\nfunc X() {}\n"
    after = before.replace("A: 1,", "A: 1,\n\t\tPremiumK: 1,")
    a, b = rival_check.go_func(before, "DefaultConfig"), rival_check.go_func(after, "DefaultConfig")
    assert a.startswith("func DefaultConfig") and a.rstrip().endswith("}") and "func X" not in a
    diff = rival_check.udiff(a, b, "brain.go:DefaultConfig")
    assert any(ln.startswith("+") and "PremiumK" in ln for ln in diff)
    assert rival_check.go_func(before, "Missing") is None


def test_real_engine_log_line(capsys):
    """The FINISHED tick line of a real-engine arena match (lab sim#4878, seed 82001): its board equals the
    official /admin/game/{id}/results standings of that match for all 20 houses."""
    f = Path(__file__).resolve().parent / "fixtures" / "20261205-094530_arena_seed_82001_us-1.jsonl"
    assert standings.main([str(f), "--rounds", "3"]) == 0
    out = capsys.readouterr().out
    assert "FINISHED tick 50" in out
    assert "US (us-1): place 1, total 397,522, gap to best rival (ref-2) +290,367" in out
    rnd = out[: out.index("CUMULATIVE")]
    assert rnd.count("DNQ") == 2 and rnd.splitlines()[-2].split()[1] == "ref-10"
