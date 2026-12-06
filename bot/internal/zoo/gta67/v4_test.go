package gta67

import (
	"encoding/json"
	"reflect"
	"testing"

	"hackitall/bot/internal/core"
)

func TestV4FilesKnownKeys(t *testing.T) {
	known := map[string]bool{}
	for _, f := range reflect.VisibleFields(reflect.TypeOf(Params{})) {
		known[f.Name] = true
	}
	for name, f := range map[string][]byte{"competition-v4": competitionV4JSON, "adaptive-v4": adaptiveV4JSON, "hybrid-v4": hybridV4JSON} {
		var m map[string]any
		if err := json.Unmarshal(f, &m); err != nil {
			t.Fatal(err)
		}
		for k := range m {
			if !known[k] {
				t.Errorf("%s: key %s has no Params field", name, k)
			}
		}
	}
	v4, ad := layered(competitionV4JSON, codeV4JSON), layered(adaptiveV4JSON, codeV4JSON)
	if !v4.CodeV4 || !v4.SupPremiumAdapt || v4.SupFreeShare != 0.5 || v4.AucReserveDurFrac != 0.3 || v4.SupBufferAdapt {
		t.Fatalf("gta67-v4 params: %+v", v4)
	}
	if !ad.SupBufferAdapt || !ad.SupCashAdapt || !ad.PosAdapt || ad.PosChaseCut != 0.04 {
		t.Fatalf("gta67-v4-adaptive params: %+v", ad)
	}
	hy := layered(hybridV4JSON, codeV4JSON)
	if hy.SupContestedDuration != 0.75 || !hy.CodeV4 {
		t.Fatalf("gta67-v4-hybrid params: %+v", hy)
	}
	if hy.SupContestedDuration = 0; !reflect.DeepEqual(hy, v4) {
		t.Fatal("gta67-v4-hybrid must be gta67-v4 plus SupContestedDuration only")
	}
	if layered(loopJSON).CodeV4 || layered(competitionJSON).CodeV4 {
		t.Fatal("v3 names must not get CodeV4")
	}
}

func TestV4Thermostats(t *testing.T) {
	if got := adaptBufMult(0, 0, 100, 5); got != 1.15 {
		t.Fatalf("empty shelf: %v", got)
	}
	if got := adaptBufMult(0.55, 90, 100, 5); got != 0.5 {
		t.Fatalf("full shelf floor: %v", got)
	}
	if got := adaptCashShare(0, 0.5, true); got != 0.55 {
		t.Fatalf("starved: %v", got)
	}
	if got := adaptCashShare(0.74, 0.5, true); got != 0.75 {
		t.Fatalf("starved cap 1.5 x base: %v", got)
	}
	if got := adaptCashShare(0.6, 0.5, false); got != 0.582 {
		t.Fatalf("drift back: %v", got)
	}
}

func TestStandingMode(t *testing.T) {
	lb := []core.Team{{Name: "a", Score: 100}, {Name: "b", Score: 90}, {Name: "c", Score: 80}, {Name: "me", Score: 50}, {Name: "d", Score: 40}}
	if m := standingMode(lb, "me", 100, 500); m != 0 {
		t.Fatalf("first quarter: %d", m)
	}
	if m := standingMode(lb, "me", 200, 500); m != 1 {
		t.Fatalf("chase: %d", m)
	}
	lb[3].Score = 79
	if m := standingMode(lb, "a", 200, 500); m != -1 {
		t.Fatalf("safe: %d", m)
	}
}
