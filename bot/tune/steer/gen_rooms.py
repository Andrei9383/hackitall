#!/usr/bin/env python3
"""Room files of card #123 (steering a rival with the decoy): run from anywhere, writes bot/tune/steer/rooms/.

Tuning rooms (the rival family F is "us", tuned for its own score):  rooms/tune-<F>-<seat>.json
    seat = spice | decoy | decoy-<v> (one file per bot/tune/steer/decoy/<v>.json: a decoy knob variant)
    F + seat + the other three ported rivals + 15 zoo houses = 20 houses; finals preset, T = 500,
    finals40 and likely suites (equal weight), map visible, game length hidden.
Evaluation rooms (spice is "us" at its defaults):  rooms/eval-<F>-k<k>-<R>.json
    R = R0 (F at its defaults) or <label> for each bot/tune/steer/params/<F>-<label>.json (a tuned F);
    k = 1: F + the same 18 others (the spice tuning room seen from spice);
    k = 4: three vanilla-gemini-v2 seats become copies of F;
    finals40 and likely × T 400 / 500 / 600 (weights 1 / 2 / 1).
Every eval file of one (F, k) has the same structure, so `tune --compare` pairs them game by game.
"""
import json
import os

HERE = os.path.dirname(os.path.abspath(__file__))
REL = "tune/steer"  # paths in lineups are relative to bot/ (tune's findFile also accepts them from the repo root)
FAMILIES = ["rusher", "covaliu", "gta67-v3"]
RIVALS = ["rusher", "covaliu", "gta67-v3", "ra7van-v2"]
# The card #116 sim field minus decoy, spice and the four rivals, plus one vanilla-opus-v2 (15 houses).
ZOO = [("vanilla-gemini-v3", 3), ("vanilla-opus-v3", 2), ("vanilla-gemini-v2", 3), ("vanilla-gemini", 2),
       ("vanilla-opus", 1), ("sniper", 1), ("whale", 1), ("creeper", 1), ("vanilla-opus-v2", 1)]
SUITES = ["finals40", "likely"]


def lineup(entries):
    return "+".join(f"{n}:{c}" for n, c in entries if c > 0)


def room(name, entries, suite, ticks, weight=1):
    return {"name": name, "lineup": lineup(entries), "preset": "finals", "suite": suite, "ticks": [ticks],
            "mapVisible": True, "weight": weight}


def others(fam, k=1):
    """The houses next to F: the other rivals and the zoo; k > 1 swaps vanilla-gemini-v2 seats for F copies."""
    out = [(r, 1) for r in RIVALS if r != fam]
    for n, c in ZOO:
        if n == "vanilla-gemini-v2":
            c -= k - 1
        out.append((n, c))
    return out


def write(name, rooms):
    os.makedirs(os.path.join(HERE, "rooms"), exist_ok=True)
    with open(os.path.join(HERE, "rooms", name + ".json"), "w") as f:
        json.dump(rooms, f, indent=1)
        f.write("\n")


def main():
    seats = {"spice": "spice", "decoy": "decoy"}
    ddir = os.path.join(HERE, "decoy")
    if os.path.isdir(ddir):
        for fn in sorted(os.listdir(ddir)):
            if fn.endswith(".json"):
                seats["decoy-" + fn[:-5]] = f"decoy@{REL}/decoy/{fn}"
    n = 0
    for fam in FAMILIES:
        for label, seat in seats.items():
            write(f"tune-{fam}-{label}",
                  [room(f"{s}/T500", [(seat, 1)] + others(fam), s, 500) for s in SUITES])
            n += 1
        variants = {"R0": fam}
        pdir = os.path.join(HERE, "params")
        for fn in sorted(os.listdir(pdir)) if os.path.isdir(pdir) else []:
            if fn.startswith(fam + "-") and fn.endswith(".json"):
                variants[fn[len(fam) + 1:-5]] = f"{fam}@{REL}/params/{fn}"
        for k in (1, 4):
            for label, f in variants.items():
                rooms = [room(f"{s}/T{t}", [(f, k)] + others(fam, k), s, t, 2 if t == 500 else 1)
                         for s in SUITES for t in (400, 500, 600)]
                write(f"eval-{fam}-k{k}-{label}", rooms)
                n += 1
    print(f"wrote {n} room files to {os.path.join(HERE, 'rooms')}")


if __name__ == "__main__":
    main()
