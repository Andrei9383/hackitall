package reseed

import (
	"encoding/json"
	"reflect"
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
	_ "hackitall/bot/internal/sim/baseline"
	_ "hackitall/bot/internal/spice"
	"hackitall/bot/maps"
)

func game(t *testing.T, us string, raw json.RawMessage) *sim.Result {
	t.Helper()
	var hs []sim.House
	for i := 0; i < 12; i++ {
		name, params := "baseline", json.RawMessage(nil)
		if i == 0 {
			name, params = us, raw
		}
		s, err := core.New(name, params, int64(100+i))
		if err != nil {
			t.Fatal(err)
		}
		hs = append(hs, sim.House{Name: "h" + string(rune('a'+i)), Strategy: s, LatencyMs: int64(20 + 5*i)})
	}
	r, err := sim.Run(maps.Default(), core.DefaultGameConfig(), hs, sim.Options{Seed: 3, JitterMs: 10})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Salt 0 is spice itself, bit for bit: the wrapper adds nothing but the name.
func TestSaltZeroIsSpice(t *testing.T) {
	a := game(t, "spice", nil)
	b := game(t, "spice-reseed", json.RawMessage(`{"salt":0}`))
	if !reflect.DeepEqual(a, b) {
		t.Fatal("spice-reseed with salt 0 played a different game than spice")
	}
}

func TestSeed(t *testing.T) {
	if Seed(42, 0) != 42 || Seed(42, 1) == 42 || Seed(42, 1) == Seed(42, 2) {
		t.Fatal("Seed")
	}
	if _, err := core.New("spice-reseed", json.RawMessage(`{"inner":"spice-reseed"}`), 1); err == nil {
		t.Fatal("self-wrap accepted")
	}
	if _, err := core.New("spice-reseed", json.RawMessage(`{"bogus":1}`), 1); err == nil {
		t.Fatal("unknown field accepted")
	}
}
