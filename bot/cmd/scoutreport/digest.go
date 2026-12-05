package main

// Digest is the machine-readable side of the report (--json): what the markdown claims, in a shape a checker
// can score against a host's export (arena/trial/scout_vs_host.py --report). Every string in it went through
// Clean like the markdown.
type Digest struct {
	Game      string             `json:"game"`
	RoundSec  int                `json:"roundSec"`
	PollMs    int64              `json:"pollMs"`
	DurCap    int                `json:"durCap"`
	GameTicks [2]int             `json:"gameTicks"` // [lo, hi], zeros = unknown
	Ticks     int                `json:"ticksSeen"`
	Replay    []int64            `json:"replayTicks"`
	Phantoms  []string           `json:"phantoms"`
	Houses    []string           `json:"houses"` // profiled houses
	Rounds    []DigestRound      `json:"rounds"`
	Spends    map[string][]Spend `json:"spends"`
	Latency   map[string]Latency `json:"latency"`
	Shelves   map[int64]int      `json:"shelves"` // store id -> shelf
}

type DigestRound struct {
	ID        int64       `json:"id"`
	Index     int         `json:"index"`
	Store     string      `json:"store"`
	Timing    string      `json:"timing"`
	ClockStep int64       `json:"clockStep"`
	Winner    string      `json:"winner"`
	Price     int64       `json:"price"`
	Obs       []DigestObs `json:"obs"`
}

type DigestObs struct {
	Leader  string `json:"leader"`
	Amount  int64  `json:"amount"`
	T       int64  `json:"t"`
	Left    int64  `json:"left"`
	AtClose bool   `json:"atClose"`
	Lo      int64  `json:"lo"`
	Hi      int64  `json:"hi"`
}

func (r *Room) Digest() Digest {
	d := Digest{Game: r.Game, RoundSec: r.RoundSec, PollMs: r.PollMs, DurCap: r.DurCap, Ticks: len(r.Ticks),
		Phantoms: append([]string{}, r.Phantoms...), Spends: map[string][]Spend{}, Latency: map[string]Latency{},
		Shelves: map[int64]int{}}
	if lo, hi, ok := r.GameTicks(); ok {
		d.GameTicks = [2]int{lo, hi}
	}
	for _, tk := range r.Ticks {
		if r.Replay[tk] {
			d.Replay = append(d.Replay, tk)
		}
	}
	for _, p := range r.Profiles() {
		d.Houses = append(d.Houses, p.Name)
		d.Spends[p.Name] = append(append([]Spend{}, p.Buys...), p.Refunds...)
		if p.Lat != nil {
			d.Latency[p.Name] = *p.Lat
		}
	}
	for _, ro := range r.Rounds {
		dr := DigestRound{ID: ro.ID, Index: ro.Index, Store: ro.Store, Timing: ro.Timing, ClockStep: ro.ClockStep,
			Winner: ro.Winner, Price: ro.Price}
		for _, o := range ro.Obs {
			dr.Obs = append(dr.Obs, DigestObs{o.Leader, o.Amount, o.T, o.Left, o.AtClose, o.Lo, o.Hi})
		}
		d.Rounds = append(d.Rounds, dr)
	}
	for id, s := range r.Stores {
		d.Shelves[id] = s.Shelf
	}
	return d
}
