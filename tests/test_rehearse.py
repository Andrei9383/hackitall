"""The rehearsal's log checks (arena/rehearse.py) on hand-made live-driver records."""
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "arena"))
import rehearse  # noqa: E402


def records(cancel: bool):
    q = {"contractId": 9, "supplierName": "D", "storeId": 1, "status": "QUEUED", "endTick": 9, "durationTicks": 4}
    r = []
    for tick, t in ((5, 10_000), (6, 12_000), (7, 14_000)):
        r.append({"t": t, "kind": "event", "name": "tick", "data": {"tick": tick, "phase": "PLAYING"}})
        r.append({"t": t + 50, "kind": "event", "name": "contracts", "data": {"contracts": [q]}})
        acts = [{"Kind": 3, "Contract": 9}] if cancel and tick == 6 else []
        r.append({"t": t + 60, "kind": "call", "name": "tick", "data": {"tick": tick, "phase": "PLAYING", "actions": acts}})
    for x in r:
        x["_file"] = "a.jsonl"
    return r


def test_blind_queue_is_flagged_unless_a_cancel_was_tried():
    assert len(rehearse.queue_violations(records(cancel=False), 1)) == 1
    assert rehearse.queue_violations(records(cancel=True), 1) == []


def test_unpriced_store_before_first_delivery_is_flagged():
    r = records(cancel=False)
    act = {"contractId": 8, "storeId": 1, "status": "ACTIVE", "startTick": 5, "endTick": 9, "durationTicks": 4}
    r.insert(1, {"t": 10_040, "kind": "event", "name": "contracts", "data": {"contracts": [act]}, "_file": "a.jsonl"})
    late = {"t": 12_500, "kind": "action", "name": "price", "data": {"OK": True, "Action": {"Store": 1, "Price": 40}}}
    bad, _ = rehearse.pricing_violations(r + [late], "us", 2000)
    assert len(bad) == 1 and "after it" in bad[0]
    early = {**late, "t": 11_000}
    assert rehearse.pricing_violations(sorted(r + [early], key=lambda x: x["t"]), "us", 2000)[0] == []
