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
	Preset string
	// Set: "" = card #132's trialfield set (tune --rooms trialfield; keep it unchanged, benchmarks depend on it);
	// "scrim" = card #143's rooms (tune --rooms trialscrim).
	Set        string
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

// FieldSize is the number of houses of the field (19 in the 20-house rooms, 11 / 12 in the scrim rooms; us makes one more).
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

// Card #143: the rival-hosted scrimmages (team/reports/trial/scout1.md, scout2.md; zoo2.md), re-seated with the
// newest imitations; us takes our decoy's seat "Yolooo 1".
//
//	S1 (t24, 12 houses): Andrei 1-3 = trial-andrei:3; Diana 1, Wildcard 2 = trial-regular-s1:2 (Team A v2 = Regular's
//	   code, one bid 1.0-1.6 s before the end); Diana 2 = trial-regular-r (Regular's ladder); Moto 2 = trial-moto2; Moto 1 = trial-moto1; ioan 1 = trial-teamd-s1; EduardNita 1 (ph0en1x's
//	   decoy, 200k) = decoy; Wildcard 1 did not connect = absent.
//	S2 (t26, 13 houses): Diana 1, Wildcard 2 = trial-regular-s2:2; Diana 2 = trial-regular-r; Andrei 2 =
//	   trial-andrei-s2; Andrei 1, 3 = trial-andrei:2; Moto 2 = trial-moto2-s2; Moto 1 = trial-moto1; Razvan Nord / Sud
//	   = ra7van-scrim:2; Wildcard 1 = trial-wildcard1; EduardNita 1 = trial-ph-ladder-r (its trial id-11 code).
//
// "-r" = the trial family with its price curve on R (3 x average list) instead of the cheapest drill (CurveRefR in
// zoo/trialfield): the real houses priced ~36 on all five maps; the -r copies do too (zoo2.md).
var (
	scrimS1Field = []TrialSeat{
		{"trial-andrei", 3}, {"trial-regular-s1", 2}, {"trial-regular-r", 1}, {"trial-moto2", 1}, {"trial-moto1", 1}, {"trial-teamd-s1", 1},
		{"decoy", 1}, {"absent", 1},
	}
	scrimS2Field = []TrialSeat{
		{"trial-regular-s2", 2}, {"trial-regular-r", 1}, {"trial-andrei-s2", 1}, {"trial-andrei", 2},
		{"trial-moto2-s2", 1}, {"trial-moto1", 1}, {"ra7van-scrim", 2}, {"trial-wildcard1", 1}, {"trial-ph-ladder-r", 1},
	}
)

// sundayV2Field: one house per team in its newest observed version (ph0en1x as `ph`: its trial benchmark or sniper,
// the two variants that won trial games and never showed in a scrim) + 11 vanilla one-shots.
func sundayV2Field(ph string) []TrialSeat {
	return []TrialSeat{
		{ph, 1}, {"ra7van-scrim", 1}, {"trial-regular-s2", 1}, {"trial-andrei-s2", 1}, {"trial-moto2-s2", 1},
		{"trial-teamd-r", 1}, {"trial-teame-r", 1}, {"trial-wildcard1", 1},
		{"vanilla-gemini-v3", 3}, {"vanilla-opus-v3", 3}, {"vanilla-gemini-v2", 3}, {"vanilla-opus-v2", 2},
	}
}

// Card #152: two 20-house practice games on a rival's server, map "Sunday40" (bot/maps/trial/s40.json, 500 x 2 s ticks,
// 10 s rounds, max 2, 100,000): game 12 and game 7. Spice was in neither. Each real house is imitated by the closest
// existing zoo name (v0: team/reports/trial/s40.md says why each); card #151 profiles these houses, so a better
// imitation is a one-line change in S40Lineup's table. us takes one real seat (the room name says which).
type S40Seat struct {
	Real     string // the house's name in the export
	Strategy string // its zoo imitation
}

// s40Lineups: every real seat of the two games, in final-score order. Game 12's five weakest houses were stopped
// mid-game (their last request to the server: ticks 222-231; stock gone by t260, score flat after): killed-* =
// faulty-kill at tick 230 (bot/internal/zoo/faulty). "g12-alive" is the same field with those seats alive all game.
var s40Lineups = map[string][]S40Seat{
	"g12": {
		{"Diana 2", "trial-regular-s2"}, {"Andrei 70%", "trial-andrei"}, {"Ioan 1", "trial-teamd-r"},
		{"Andrei 30%", "trial-andrei"}, {"Andrei 5%", "trial-andrei-s2"}, {"Stefan 1", "trial-moto2-s2"},
		{"Byte M3 Pro", "gta67-v4"}, {"Andrei 20%", "trial-andrei"}, {"Octabot 4", "ra7van-scrim"},
		{"Octabot 3", "ra7van-scrim"}, {"Stefan 2", "trial-moto1"}, {"Diana 3", "trial-regular-s1"},
		{"Diana 1", "trial-regular-s2"}, {"Ioan 2", "trial-teamd-r"}, {"Byte M3 Pro 2", "gta67-v4"},
		{"Q Jumper", "killed-trial-ph-weak-r"}, {"Echipa 13", "killed-trial-ph-weak-r"}, {"Rival Leader", "killed-filler"},
		{"Sniper", "killed-filler"}, {"Echipa 14", "faulty-noserve"},
	},
	"g7": {
		{"Nutmeg House", "trial-andrei"}, {"Clove House", "trial-andrei"}, {"Ioan 1", "trial-teamd-r"},
		{"Stefan 1", "trial-moto2-s2"}, {"Byte M3 Pro", "gta67-v4"}, {"Sumac House", "ra7van-scrim"},
		{"Andreea (Andrei era ocupat)", "trial-andrei"}, {"Fennel House", "ra7van-trial"}, {"Ioan 2", "trial-teamd-r"},
		{"Anise House", "trial-andrei-s2"}, {"Octabot", "ra7van-scrim"}, {"Rival Leader", "faulty-timeout"},
		{"Moto1", "trial-moto1"}, {"Cardamom House", "bargain"}, {"Mace House", "trial-andrei-s2"},
		{"Sniper", "trial-ph-weak-r"}, {"Echipa 13", "trial-ph-weak-r"}, {"Q Jumper", "trial-ph-weak-r"},
		{"Echipa 14", "trial-ph-weak-r"}, {"Stefan 2", "trial-moto1"},
	},
	// practice game 13, map pb13 ('practice-base-20261218'): three 2-zone stores of ~350 customers, the rest ~90-300.
	// Diana 1-3 put 0.88-0.91 x cash on those three; Stefan 1/2 one 2-zone store each (77-81k), nothing else;
	// Bot 2 bid ra7van-trial's exact 35,750 / 25,700; Bots 3-5 one round-number sealed bid (65-76k) on a 2-zone store.
	"pb13": {
		{"Diana 1", "trial-regular-pb"}, {"Diana 2", "trial-regular-pb"}, {"Andrei", "trial-andrei"},
		{"Diana 3", "trial-regular-pb"}, {"Stefan 1", "onestore-trial-andrei-s2"}, {"Bot 2", "ra7van-trial"},
		{"Stefan 2", "onestore-trial-andrei-s2"}, {"Erikobot-2", "ra7van-scrim"}, {"Bot 1", "bargain"},
		{"Echipa 14", "trial-ph-weak-r"}, {"Byte M3 Pro", "gta67-v4"}, {"Bot 5", "trial-andrei-s2"},
		{"Byte M3 Pro 2", "gta67-v4"}, {"Bot 4", "trial-andrei-s2"}, {"Bot 8", "trial-teamd-r"},
		{"Erikobot-1", "ra7van-scrim"}, {"Echipa 13", "trial-ph-weak-r"}, {"Bot 3", "trial-andrei-s2"},
		{"Bot 6", "filler"}, {"Bot 7", "filler"},
	},
	// card #160: practice game 20, map pb20 ('practice-base-20261224', 19 houses, every team's latest bot). Diana 1-3: a
	// cheap 1-zone store + one top 2-zone store sealed at 0.73-0.85 x cash < 1 s before the end; alphaZ one sealed
	// 0.8 x cash ~2 s before the end; pi exactly 0.7 x cash; beta / Sniper / Echipa 13 / kappa open ladders; Stefan
	// 1-3 sealed 60-100 ms at 0.74-0.86 x cash (Stefan 3 and kappa bought one store only); lambda / Echipa 14 two
	// cheap 1-zone stores in r3-6; gamma bid ra7van-trial's exact 35,750 / 25,700; Erikobot-1 0.92 x cash in r1.
	"pb20": {
		{"Diana 3", "trial-regular-pb20"}, {"αZ", "trial-andrei-pb20z"}, {"Diana 1", "trial-regular-pb20"},
		{"Stefan 1", "trial-stefan-pb20"}, {"β", "trial-andrei-pb20b"}, {"π", "trial-andrei-pb20pi"},
		{"Erikobot-1", "trial-erik-pb20"}, {"Sniper", "trial-sniper-pb20"}, {"Erikobot-2", "ra7van-scrim"},
		{"Stefan 3", "onestore-trial-stefan-pb20"}, {"λ", "bargain"}, {"Echipa 14", "bargain"},
		{"Wildcard2", "trial-regular-s2"}, {"Stefan 2", "trial-stefan-pb20"}, {"Diana 2", "trial-regular-pb20"},
		{"γ", "ra7van-trial"}, {"φ", "trial-andrei-s2"}, {"κ", "onestore-trial-andrei"},
		{"Echipa 13", "onestore-trial-andrei-pb20b"},
	},
	// pb20 stress: every trialfield seat on its real price curve with FreeMargin 0 ("-pb20s", card #152's stress)
	"pb20s": {
		{"Diana 3", "trial-regular-pb20-pb20s"}, {"αZ", "trial-andrei-pb20z-pb20s"}, {"Diana 1", "trial-regular-pb20-pb20s"},
		{"Stefan 1", "trial-stefan-pb20-pb20s"}, {"β", "trial-andrei-pb20b-pb20s"}, {"π", "trial-andrei-pb20pi-pb20s"},
		{"Erikobot-1", "trial-erik-pb20-pb20s"}, {"Sniper", "trial-sniper-pb20-pb20s"}, {"Erikobot-2", "ra7van-scrim"},
		{"Stefan 3", "onestore-trial-stefan-pb20-pb20s"}, {"λ", "bargain"}, {"Echipa 14", "bargain"},
		{"Wildcard2", "trial-regular-s2-pb20s"}, {"Stefan 2", "trial-stefan-pb20-pb20s"}, {"Diana 2", "trial-regular-pb20-pb20s"},
		{"γ", "ra7van-trial"}, {"φ", "trial-andrei-s2-pb20s"}, {"κ", "onestore-trial-andrei-pb20s"},
		{"Echipa 13", "onestore-trial-andrei-pb20b-pb20s"},
	},
	// card #160: practice game 17, map pb17 ('practice-base-20261222'). Stefan 1-3 never won a store (their bids were
	// BID_TOO_LOW; 0 revenue): absent. alpha / omega laddered (trial-andrei); Echipa 13 laddered then sealed 83,627 at
	// 0.46 s (trial-andrei-s2); Wildcard 1 / 2 one late bid each (89,027 / 35,773); Erikobot-1 one store for 2.
	"pb17": {
		{"Diana 2", "trial-regular-pb20"}, {"α", "trial-andrei"}, {"Diana 1", "trial-regular-pb20"},
		{"Echipa 13", "trial-andrei-s2"}, {"ω", "trial-andrei"}, {"Diana 3", "trial-regular-pb20"},
		{"Erikobot-2", "ra7van-scrim"}, {"Sniper", "trial-sniper-pb20"}, {"λ", "bargain"},
		{"Wildcard2", "trial-regular-s2"}, {"Wildcard1", "trial-regular-s2"}, {"Echipa 14", "bargain"},
		{"π", "trial-andrei-pb20pi"}, {"Byte M3 Pro", "gta67-v4"}, {"γ", "ra7van-trial"}, {"Erikobot-1", "bargain"},
		{"Stefan 1", "absent"}, {"Stefan 2", "absent"}, {"Stefan 3", "absent"},
	},
}

// S40Lineup is a practice game's 20 real seats ("g12", "g12-alive", "g7" on s40; "pb13" on pb13) with their imitations.
func S40Lineup(game string) []S40Seat {
	if game == "g12-alive" {
		out := S40Lineup("g12")
		for i, s := range out {
			out[i].Strategy = strings.TrimPrefix(s.Strategy, "killed-")
		}
		return out
	}
	l, ok := s40Lineups[game]
	if !ok {
		panic("maps: no Sunday40 game " + game)
	}
	return append([]S40Seat(nil), l...)
}

// s40Field: the game's seats without the real house `without` (us takes it), merged per strategy in seat order.
func s40Field(game, without string) []TrialSeat {
	var out []TrialSeat
	at := map[string]int{}
	found := false
	for _, s := range S40Lineup(game) {
		if s.Real == without && !found {
			found = true
			continue
		}
		if i, ok := at[s.Strategy]; ok {
			out[i].Count++
			continue
		}
		at[s.Strategy] = len(out)
		out = append(out, TrialSeat{s.Strategy, 1})
	}
	if !found {
		panic("maps: Sunday40 " + game + " has no seat " + without)
	}
	return out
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
	// card #143: the scrimmage rooms and the Sunday v2 mix (tune --rooms trialscrim)
	scrim := func(r TrialRoom) TrialRoom { r.Set = "scrim"; return r }
	v2Suites := []string{"trial", "triallike", "finals40", "trial-scrim"}
	out = append(out,
		scrim(room("trialfield-scrim-t24", "scrimmage S1 (t24 'T Twenty-Four', 12 houses, 2 s ticks, 10 s rounds); us in our decoy's seat",
			scrimS1Field, []string{"trial-t24"}, trialConfig("t24"), "")),
		scrim(room("trialfield-scrim-t26", "scrimmage S2 (t26 'T Twenty-Six', 13 houses, 2 s ticks, 10 s rounds); us in our decoy's seat",
			scrimS2Field, []string{"trial-t26"}, trialConfig("t26"), "")),
		scrim(room("trialfield-sunday-v2", "one house per team, newest versions (ph0en1x = trial-ph-bench-r) + 11 vanilla bots, finals settings, suites trial/triallike/finals40/trial-scrim in turn",
			sundayV2Field("trial-ph-bench-r"), v2Suites, sun, "finals")),
		scrim(room("trialfield-sunday-v2-sniper", "trialfield-sunday-v2 with ph0en1x = trial-ph-sniper-r",
			sundayV2Field("trial-ph-sniper-r"), v2Suites, sun, "finals")),
		scrim(room("trialfield-sunday-v2-scrim", "trialfield-sunday-v2 on suite trial-scrim only (t24 + t26 with 20 houses)",
			sundayV2Field("trial-ph-bench-r"), []string{"trial-scrim"}, sun, "finals")),
	)
	// card #152: the Sunday40 practice games (Set "s40": in no tune room set)
	s40 := func(name, desc, game, seat string) TrialRoom {
		m := "s40"
		switch game {
		case "pb13", "pb17", "pb20":
			m = game
		case "pb20s":
			m = "pb20"
		}
		r := room(name, desc, s40Field(game, seat), []string{"trial-" + m}, trialConfig(m), "")
		r.Set = "s40"
		return r
	}
	out = append(out,
		s40("trialfield-s40-g12", "Sunday40 practice game 12 (s40, 20 houses, 2 s ticks, 10 s rounds); us in Diana 2's seat (the winner)", "g12", "Diana 2"),
		s40("trialfield-s40-g12-weak", "Sunday40 practice game 12; us in Echipa 14's seat (last, a broken bot)", "g12", "Echipa 14"),
		s40("trialfield-s40-g12-alive", "trialfield-s40-g12 (us in Diana 2's seat) with the four killed weak houses alive all game", "g12-alive", "Diana 2"),
		s40("trialfield-s40-g7", "Sunday40 practice game 7 (s40, 20 houses, 2 s ticks, 10 s rounds); us in Nutmeg House's seat (the winner)", "g7", "Nutmeg House"),
		s40("trialfield-s40-g7-weak", "Sunday40 practice game 7; us in Stefan 2's seat (last)", "g7", "Stefan 2"),
		s40("trialfield-pb13", "practice game 13 (pb13, 20 houses, 2 s ticks, 10 s rounds; 3 dominant 2-zone stores); us in Diana 1's seat (the winner)", "pb13", "Diana 1"),
		s40("trialfield-pb13-weak", "practice game 13; us in Bot 7's seat (last)", "pb13", "Bot 7"),
		// card #160: practice games 20 and 17 (19 houses: us = a 19th seat taken from a real house)
		s40("trialfield-pb20", "practice game 20 (pb20, 19 houses, every team's latest bot; 2 s ticks, 10 s rounds); us in Diana 3's seat (the winner)", "pb20", "Diana 3"),
		s40("trialfield-pb20-weak", "practice game 20; us in Echipa 13's seat (last)", "pb20", "Echipa 13"),
		s40("trialfield-pb20-stress", "trialfield-pb20 (us in Diana 3's seat) with the real price curves and congested cheap drills (FreeMargin 0)", "pb20s", "Diana 3"),
		s40("trialfield-pb20-stress-weak", "trialfield-pb20-stress with us in Echipa 13's seat", "pb20s", "Echipa 13"),
		s40("trialfield-pb17", "practice game 17 (pb17, 19 houses; Stefan 1-3 never got a store); us in Diana 2's seat (the winner)", "pb17", "Diana 2"),
		s40("trialfield-pb17-weak", "practice game 17; us in Stefan 1's seat (absent in the real game)", "pb17", "Stefan 1"),
	)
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
