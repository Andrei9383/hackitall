package diverse_test

import (
	"bytes"
	"encoding/json"
	"math"
	"math/rand"
	"reflect"
	"testing"

	_ "hackitall/bot/internal/all"
	"hackitall/bot/internal/core"
	"hackitall/bot/internal/spice"
	"hackitall/bot/internal/zoo/capholder"
	"hackitall/bot/internal/zoo/covaliu"
	"hackitall/bot/internal/zoo/creeper"
	"hackitall/bot/internal/zoo/gta67"
	"hackitall/bot/internal/zoo/kit/diverse"
	"hackitall/bot/internal/zoo/ref"
	"hackitall/bot/internal/zoo/rusher"
	vanillaopusv2 "hackitall/bot/internal/zoo/vanilla-opus-v2"
	vanillaopusv3 "hackitall/bot/internal/zoo/vanilla-opus-v3"
)

func TestDeterministic(t *testing.T) {
	for s := int64(0); s < 50; s++ {
		a, err := diverse.Generate(s)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := diverse.Generate(s)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("seed %d: two draws differ", s)
		}
	}
	a, _ := diverse.Generate(1)
	b, _ := diverse.Generate(2)
	if reflect.DeepEqual(a, b) {
		t.Fatal("seeds 1 and 2 drew the same room")
	}
}

func TestRoomShape(t *testing.T) {
	counts := map[int]int{}
	groups := map[string]int{}
	classes := map[int]int{}
	seats := 0
	for s := int64(0); s < 2000; s++ {
		g, err := diverse.Generate(s)
		if err != nil {
			t.Fatal(err)
		}
		counts[g.Houses]++
		if len(g.Field) != g.Houses-1 {
			t.Fatalf("seed %d: %d houses, %d seats", s, g.Houses, len(g.Field))
		}
		seen := map[string]bool{}
		params := map[string]bool{}
		for _, st := range g.Field {
			if seen[st.Label] {
				t.Fatalf("seed %d: %s seated twice", s, st.Label)
			}
			seen[st.Label] = true
			key := st.Name + string(st.Params)
			if params[key] {
				t.Fatalf("seed %d: two identical houses %s", s, key)
			}
			params[key] = true
			groups[st.Group]++
			classes[st.Class]++
			seats++
			if st.LatencyMs < 20 || st.LatencyMs > 300 || st.Skew < -diverse.SkewMs || st.Skew > diverse.SkewMs {
				t.Fatalf("seed %d: network %+v", s, st.Net)
			}
		}
	}
	for _, h := range []int{16, 18, 20, 22, 24} {
		if counts[h] == 0 {
			t.Errorf("house count %d never drawn", h)
		}
	}
	if counts[20] < counts[16]*2 {
		t.Errorf("20 houses should be the mode: %v", counts)
	}
	for grp, want := range diverse.GroupShare {
		got := float64(groups[grp]) / float64(seats)
		if math.Abs(got-want) > 0.06 {
			t.Errorf("group %s: %.3f of the seats, want ~%.2f", grp, got, want)
		}
	}
	for k, c := range diverse.NetClasses {
		got := float64(classes[k]) / float64(seats)
		if math.Abs(got-c.Share) > 0.03 {
			t.Errorf("net class %d: %.3f of the seats, want %.2f", k, got, c.Share)
		}
	}
	t.Logf("house counts %v, groups %v, net classes %v", counts, groups, classes)
}

// Every pool entry with its jittered params builds (keys exist, values pass the strategy's validation).
func TestEverySeatBuilds(t *testing.T) {
	a, err := diverse.Active()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, v := range a {
		n += len(v)
	}
	if n < 40 {
		t.Fatalf("only %d active pool entries", n)
	}
	t.Log(diverse.Describe())
	for s := int64(0); s < 300; s++ {
		g, _ := diverse.Generate(s)
		for _, st := range g.Field {
			if _, err := core.New(st.Name, st.Params, 1); err != nil {
				t.Fatalf("seed %d %s %s: %v", s, st.Label, st.Params, err)
			}
		}
	}
}

func TestJitterMovesKnobs(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	file := json.RawMessage(`{"Alpha": 0.6375, "LeadShiftMs": 100, "TokenFrac": 0.10, "NoTokenBid": true}`)
	out, err := diverse.Jitter("covaliu", file, rng)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(out, &m)
	if m["NoTokenBid"] != true {
		t.Fatalf("a non-knob key was lost: %s", out)
	}
	if a := m["Alpha"].(float64); a < 0.6375*0.85-1e-9 || a > 0.6375*1.15+1e-9 || a == 0.6375 {
		t.Fatalf("Alpha %v not jittered around the file's 0.6375", a)
	}
	if l := m["LeadShiftMs"].(float64); l < 60 || l > 140 {
		t.Fatalf("LeadShiftMs %v not within 100 ± 40", l)
	}
	// a strategy without knobs is seated as it is
	if out, _ := diverse.Jitter("idle", nil, rng); out != nil {
		t.Fatalf("idle got params %s", out)
	}
	// faulty-*: the inner vanilla-gemini-v3's knobs under "params"
	out, _ = diverse.Jitter("faulty-crash", nil, rng)
	if !bytes.Contains(out, []byte(`"params":{`)) || !bytes.Contains(out, []byte("snipeLeadMs")) {
		t.Fatalf("faulty: %s", out)
	}
	if _, err := core.New("faulty-crash", out, 1); err != nil {
		t.Fatal(err)
	}
}

// The knob bases are the strategies' defaults, where the package exports them.
func TestKnobBases(t *testing.T) {
	defaults := map[string]any{
		"spice": spice.DefaultParams(), "covaliu": covaliu.DefaultParams(), "gta67": gta67.Defaults(),
		"rusher": rusher.Defaults(), "creeper": creeper.Defaults(), "capholder": capholder.Defaults(),
		"ref": ref.DefaultParams(), "vanilla-opus-v2": vanillaopusv2.DefaultParams(),
		"vanilla-opus-v3": vanillaopusv3.DefaultParams(),
	}
	for name, d := range defaults {
		b, _ := json.Marshal(d)
		m := map[string]any{}
		_ = json.Unmarshal(b, &m)
		for _, k := range diverse.Knobs[name] {
			v, ok := m[k.Key].(float64)
			if !ok {
				t.Errorf("%s: no numeric default for %s", name, k.Key)
				continue
			}
			if math.Abs(v-k.Base) > 1e-9 {
				t.Errorf("%s.%s: base %v, default %v", name, k.Key, k.Base, v)
			}
		}
	}
}

func TestSetShares(t *testing.T) {
	saved := map[string]float64{}
	for k, v := range diverse.GroupShare {
		saved[k] = v
	}
	defer func() {
		for k, v := range saved {
			diverse.GroupShare[k] = v
		}
	}()
	if err := diverse.SetShares("rival:40+strong:0+llm:40+weak:20"); err != nil {
		t.Fatal(err)
	}
	if diverse.GroupShare[diverse.Strong] != 0 || math.Abs(diverse.GroupShare[diverse.Rival]-0.4) > 1e-9 {
		t.Fatalf("shares %v", diverse.GroupShare)
	}
	for s := int64(0); s < 100; s++ {
		g, _ := diverse.Generate(s)
		for _, st := range g.Field {
			if st.Group == diverse.Strong && len(g.Field) < 40 {
				t.Fatalf("seed %d: a strong seat with share 0 (%s)", s, st.Label)
			}
		}
	}
	for _, bad := range []string{"nope:1", "rival", "rival:-1", "rival:0+strong:0+llm:0+weak:0"} {
		if diverse.SetShares(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestBasesOverride(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	out, err := diverse.Jitter("covaliu-snipermax", nil, rng)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]float64
	_ = json.Unmarshal(out, &m)
	if m["ShareBase"] < 2.0*0.85-1e-9 || m["ShareBase"] > 2.0*1.15+1e-9 || m["Alpha"] > 1 || m["Alpha"] < 0.85-1e-9 {
		t.Fatalf("snipermax not jittered around its preset: %s", out)
	}
}

func TestGenerateSharesLeavesGlobalAlone(t *testing.T) {
	sh, err := diverse.ParseShares("strong:0")
	if err != nil {
		t.Fatal(err)
	}
	a, _ := diverse.GenerateShares(9, sh)
	for _, st := range a.Field {
		if st.Group == diverse.Strong {
			t.Fatalf("strong seat %s with share 0", st.Label)
		}
	}
	if diverse.GroupShare[diverse.Strong] != 0.25 {
		t.Fatalf("GroupShare changed: %v", diverse.GroupShare)
	}
	b, _ := diverse.Generate(9)
	c, _ := diverse.GenerateShares(9, diverse.GroupShare)
	if !reflect.DeepEqual(b, c) {
		t.Fatal("Generate != GenerateShares(GroupShare)")
	}
}
