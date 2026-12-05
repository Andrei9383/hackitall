package maps

import (
	"fmt"
	"strings"

	"hackitall/bot/internal/core"
)

// Card #132: fixed "trialfield" rooms, the organizers' trial server games re-seated with zoo imitations of the houses
// seen there (team/reports/trial/, bot/internal/zoo/trialfield and bot/internal/zoo/ra7van). Each room is the 19
// other houses, the maps and the settings; "us" takes the 20th seat. Used by league --room and tune --rooms
// trialfield (both read these definitions: keep the data here only).
//
// The real lineups (20 seats; the label of each real team is what zoofit.py maps it to):
//
//	G2 (t40a, 1 s ticks, 5 s rounds): trial-diana:2 trial-apex:2 trial-regular:2 trial-ph-sniper trial-ph-bench
//	   trial-ph-mid trial-ph-weak trial-ph-ladder absent (Team B 6 did not start) ra7van-trial:6 trial-teamd trial-teame
//	G3 (t40c, 2 s ticks, 10 s rounds): the same with trial-ph-ladder43 in the idle seat.

// TrialSeat is a strategy of a room's field and how many houses play it.
type TrialSeat struct {
	Strategy string
	Count    int
}

// TrialRoom is one fixed field: 19 houses, the suites its games rotate over and the game settings.
type TrialRoom struct {
	Name string
	Desc string
	// Field: the other houses, in seat order (the per-strategy tables list them in this order).
	Field []TrialSeat
	// Suites: suite selections (mapgen --suite names or tags). Game i plays suite i mod len(Suites), and within it
	// the maps in turn, so each suite gets the same share of games whatever its number of maps.
	Suites []string
	// Config: every game setting, complete (the trial game's export for g2/g3; the finals preset for sunday).
	Config core.GameConfig
	// Preset: "finals" when Config is the league/tune finals preset at T=500 (tune sets it by its preset table).
	Preset     string
	HideTicks  bool // the game length is not told (the trial server did not send it, nor will the finals)
	MapVisible bool // every store's zones are known before the auction (the trial server sent zones[].storeIds)
}

// Lineup is the field in league/tune lineup syntax: "a:2+b:1+…".
func (r TrialRoom) Lineup() string {
	parts := make([]string, 0, len(r.Field))
	for _, s := range r.Field {
		parts = append(parts, fmt.Sprintf("%s:%d", s.Strategy, s.Count))
	}
	return strings.Join(parts, "+")
}

// FieldSize is the number of houses of the field (19: us makes 20).
func (r TrialRoom) FieldSize() int {
	n := 0
	for _, s := range r.Field {
		n += s.Count
	}
	return n
}

// Strategies lists the field's strategy names, each once, in seat order.
func (r TrialRoom) Strategies() []string {
	out := make([]string, 0, len(r.Field))
	for _, s := range r.Field {
		out = append(out, s.Strategy)
	}
	return out
}

// trialLineup is a real trial game's lineup ("g2" or "g3", 20 seats) with one seat of `without` removed (the seat
// us takes; "" = none).
func trialLineup(game, without string) []TrialSeat {
	idle := "absent" // G2: Team B 6 did not start (never connected: 0 stores, 100,000 kept)
	if game == "g3" {
		idle = "trial-ph-ladder43"
	}
	all := []TrialSeat{
		{"trial-diana", 2}, {"trial-apex", 2}, {"trial-regular", 2},
		{"trial-ph-sniper", 1}, {"trial-ph-bench", 1}, {"trial-ph-mid", 1}, {"trial-ph-weak", 1}, {"trial-ph-ladder", 1}, {idle, 1},
		{"ra7van-trial", 6}, {"trial-teamd", 1}, {"trial-teame", 1},
	}
	var out []TrialSeat
	for _, s := range all {
		if s.Strategy == without {
			s.Count--
		}
		if s.Count > 0 {
			out = append(out, s)
		}
	}
	return out
}

// TrialLineup is a real trial game's 20 seats ("g2" or "g3"), as TrialSeats.
func TrialLineup(game string) []TrialSeat { return trialLineup(game, "") }

func trialConfig(file string) core.GameConfig {
	t, ok := TrialByFile(file)
	if !ok || t.Config == nil {
		panic("maps: trial rooms need trial/" + file + ".config.json")
	}
	return *t.Config
}

// FinalsConfig is the finals preset of league/tune (what the organizers announced: SEQUENTIAL, 10 s rounds, 2 s
// ticks, max 2 stores, 100,000 to start) at the given game length.
func FinalsConfig(ticks int) core.GameConfig {
	c := core.DefaultGameConfig()
	c.PlayingTicks = ticks
	c.AuctionRoundDurationSeconds = 10
	c.TickIntervalMs = 2000
	c.AuctionStrategy = "SEQUENTIAL"
	c.AuctionMaxStoresPerTeam = 2
	c.StartingBalance = 100_000
	return c
}

// sundayField: one house per trial family and 12 vanilla one-shots (the LLM bots most teams will field).
var sundayField = []TrialSeat{
	{"trial-ph-bench", 1}, {"ra7van-trial", 1}, {"trial-diana", 1}, {"trial-regular", 1}, {"trial-teamd", 1},
	{"trial-teame", 1}, {"trial-apex", 1},
	{"vanilla-gemini-v3", 3}, {"vanilla-gemini-v2", 3}, {"vanilla-opus-v3", 3}, {"vanilla-opus-v2", 3},
}

// TrialRooms returns every trialfield room, in a fixed order.
func TrialRooms() []TrialRoom {
	g2, g3 := trialConfig("t40a"), trialConfig("t40c")
	sun := FinalsConfig(500)
	room := func(name, desc string, field []TrialSeat, suites []string, cfg core.GameConfig, preset string) TrialRoom {
		return TrialRoom{Name: name, Desc: desc, Field: field, Suites: suites, Config: cfg, Preset: preset,
			HideTicks: true, MapVisible: true}
	}
	sunSuites := []string{"trial", "finals40", "triallike"}
	out := []TrialRoom{
		room("trialfield-g2", "trial game 2 (t40a, 1 s ticks, 5 s rounds); us in a trial-apex seat",
			trialLineup("g2", "trial-apex"), []string{"trial-t40a"}, g2, ""),
		room("trialfield-g2-bench", "trial game 2 (t40a, 1 s ticks, 5 s rounds); us in the trial-ph-bench seat",
			trialLineup("g2", "trial-ph-bench"), []string{"trial-t40a"}, g2, ""),
		room("trialfield-g3", "trial game 3 (t40c, 2 s ticks, 10 s rounds); us in a trial-apex seat",
			trialLineup("g3", "trial-apex"), []string{"trial-t40c"}, g3, ""),
		room("trialfield-g3-bench", "trial game 3 (t40c, 2 s ticks, 10 s rounds); us in the trial-ph-bench seat",
			trialLineup("g3", "trial-ph-bench"), []string{"trial-t40c"}, g3, ""),
		room("trialfield-sunday", "one house per trial family + 12 vanilla bots, finals settings, suites trial/finals40/triallike in turn",
			sundayField, sunSuites, sun, "finals"),
	}
	for _, s := range sunSuites {
		out = append(out, room("trialfield-sunday-"+s, "trialfield-sunday on suite "+s+" only", sundayField, []string{s}, sun, "finals"))
	}
	return out
}

// TrialRoomByName finds a trialfield room.
func TrialRoomByName(name string) (TrialRoom, bool) {
	for _, r := range TrialRooms() {
		if r.Name == name {
			return r, true
		}
	}
	return TrialRoom{}, false
}

// TrialRoomNames lists the trialfield rooms' names.
func TrialRoomNames() []string {
	var out []string
	for _, r := range TrialRooms() {
		out = append(out, r.Name)
	}
	return out
}
