"""arena/whalewatch.py (card #96) on synthetic live-driver logs: the round-1 whale-flag recommendation."""
import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "arena"))
import whalewatch  # noqa: E402

N = 24  # stores on the map: first half = rounds 0..11 (to come >= 12)


def write_log(path: Path, rounds):
    """rounds: list of [(team, amount, seconds before the deadline), ...] per round, in sale order; the last
    leader wins. A negative time = seen only in the closing event."""
    recs, t = [], 1_000_000
    stores = [{"id": i, "name": f"S{i}", "owner": None} for i in range(1, N + 1)]
    state = {"phase": "AUCTION", "gameName": "final-1", "tick": 0, "stores": stores, "zones": [],
             "auctionSettings": {"startingBalance": 100000, "roundDurationSeconds": 10, "pollIntervalMs": 250,
                                 "bidCooldownMs": 500, "maxStoresPerTeam": 2, "minBid": 1, "maxBid": 1000000}}
    recs.append({"t": t, "kind": "rest", "name": "game/state", "data": state})
    for k, seq in enumerate(rounds):
        ends = t + 10_000
        ev = {"roundId": k + 1, "storeName": f"S{k + 1}", "shelfCapacity": 300, "currentHighBid": 0,
              "endsAtEpochMs": ends, "status": "OPEN", "zoneNames": ["Z1"]}
        recs.append({"t": t + 50, "kind": "event", "name": "auction", "data": dict(ev)})
        high, leader = 0, ""
        for team, amount, s in seq:
            high, leader = amount, team
            if s >= 0:
                recs.append({"t": ends - int(s * 1000), "kind": "event", "name": "auction",
                             "data": dict(ev, currentHighBid=high, currentLeader=leader)})
        closed = dict(ev, currentHighBid=high, currentLeader=leader, status="CLOSED",
                      winOutcome="HIGH_BIDDER" if leader else "NO_BIDS")
        recs.append({"t": ends + 100, "kind": "event", "name": "auction", "data": closed})
        t = ends + 300
    path.write_text("\n".join(json.dumps(r) for r in recs) + "\n")


def run(tmp_path, rounds, us="us"):
    p = tmp_path / f"final-1_{us}.jsonl"
    write_log(p, rounds)
    rs, n, start, me, max_s = whalewatch.read_live([p])
    assert n == N and start == 100_000 and me == us and max_s == 2
    return whalewatch.verdict(rs, n, start, me, max_s)


def quiet_whale(team):
    return [(team, 30000, 9.5)]


def answered_control(k):
    return [(f"early{k}", 12000, 9), (f"sniper{k}", 15000, 0.3)]


def rich_snipe(team, amount=36000):
    """A first-half non-whale round won late at >= the flag: the team can and will pay that much."""
    return [("early", 9000, 9), (team, amount, 0.3)]


def test_quiet_whales_and_an_abandoner_turn_the_flag_on(tmp_path):
    # gem pays 36k on two ordinary rounds but stays out of the three whale rounds while it has a free slot
    rounds = [quiet_whale("ref1"), quiet_whale("ref2"), quiet_whale("ref3"), rich_snipe("gem", 36000)]
    rounds += [answered_control(k) for k in range(3)] + [[] for _ in range(N - 7)]
    v = run(tmp_path, rounds)
    assert len(v.whales) == 3 and v.abandoners == ["gem"]
    assert v.on, v.reason


def test_quiet_whales_without_an_abandoner_are_low_caps(tmp_path):
    # nobody ever paid >= 30k outside the whale rounds: quiet = low caps, a flag would only overpay
    rounds = [quiet_whale("ref1"), quiet_whale("ref2"), quiet_whale("ref3")]
    rounds += [answered_control(k) for k in range(4)] + [[] for _ in range(N - 7)]
    v = run(tmp_path, rounds)
    assert not v.on and "low caps" in v.reason and v.abandoners == []


def test_a_rich_rival_that_answers_whales_is_no_abandoner(tmp_path):
    rounds = [[("ref1", 30000, 9.5), ("gem", 31000, 6)], quiet_whale("ref2"), quiet_whale("ref3"),
              quiet_whale("ref4"), rich_snipe("gem")] + [[] for _ in range(N - 5)]
    v = run(tmp_path, rounds)
    assert "gem" not in v.abandoners and not v.on


def test_a_late_snipe_on_a_whale_round_keeps_it_off(tmp_path):
    rounds = [quiet_whale("ref1"), quiet_whale("ref2"), [("ref3", 30000, 9.5), ("shark", 33000, -1)],
              rich_snipe("gem")]
    rounds += [answered_control(k) for k in range(3)] + [[] for _ in range(N - 7)]
    v = run(tmp_path, rounds)
    assert not v.on and "late" in v.reason
    assert [c["late"] for c in v.whales] == [False, False, True]


def test_answered_whales_keep_it_off(tmp_path):
    fought = [("ref", 30000, 9), ("opus", 32000, 7), ("ref2", 34000, 5)]
    rounds = [fought, list(fought), list(fought), quiet_whale("x")] + [[] for _ in range(N - 4)]
    v = run(tmp_path, rounds)
    assert not v.on and "answered" in v.reason


def test_too_few_whales_or_only_our_own_or_second_half(tmp_path):
    # two rival whales, one of ours, one in the second half (round 12: 11 to come < 12)
    rounds = [quiet_whale("ref1"), quiet_whale("ref2"), quiet_whale("us")] + [[] for _ in range(9)]
    rounds += [quiet_whale("ref3")] + [[] for _ in range(N - 13)]
    v = run(tmp_path, rounds)
    assert len(v.whales) == 2 and not v.on and "no evidence" in v.reason


def test_report_prints_a_recommendation(tmp_path):
    rounds = [quiet_whale("ref1")] + [[] for _ in range(N - 1)]
    v = run(tmp_path, rounds)
    lines = whalewatch.report(v, N, 100_000)
    assert lines[-1].startswith("RECOMMEND: whale flag OFF")


def test_our_own_snipe_on_a_whale_round_does_not_count(tmp_path):
    rounds = [quiet_whale("ref1"), quiet_whale("ref2"), [("ref3", 30000, 9.5), ("us", 31000, -1)],
              rich_snipe("gem")]
    rounds += [answered_control(k) for k in range(3)] + [[] for _ in range(N - 7)]
    v = run(tmp_path, rounds)
    assert [c["answered"] for c in v.whales] == [False, False, False] and v.on, v.reason
