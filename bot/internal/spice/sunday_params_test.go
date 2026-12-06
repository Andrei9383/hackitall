package spice

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSundayParams (card #167): every params/sunday-rc2*.json parses strictly (ParseParams: unknown fields fail),
// and sunday-rc2b keeps card #163's fixed tight supply on.
func TestSundayParams(t *testing.T) {
	files, err := filepath.Glob("../../params/sunday-rc2*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no params/sunday-rc2*.json (%v)", err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		p, err := ParseParams(raw)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if filepath.Base(f) == "sunday-rc2b.json" && (!p.TightSupply || !p.TightFix) {
			t.Fatalf("%s: tightSupply %v tightFix %v, want both on", f, p.TightSupply, p.TightFix)
		}
	}
}
