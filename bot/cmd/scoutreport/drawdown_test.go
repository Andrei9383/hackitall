package main

import "testing"

func TestRatingDrawdown(t *testing.T) {
	own := func(n int) map[int64]string {
		m := map[int64]string{}
		for i := 0; i < n; i++ {
			m[int64(i)] = "H"
		}
		return m
	}
	series := func(vs ...float64) map[int64]float64 {
		m := map[int64]float64{}
		for i, v := range vs {
			m[int64(i)] = v
		}
		return m
	}
	cases := []struct {
		name     string
		r        map[int64]float64
		collapse bool
	}{
		{"climbs 3.0 to 4.8", series(3.0, 3.6, 4.2, 4.81), false},
		{"falls 4.5 to 2.5", series(3.0, 4.5, 3.5, 2.5), true},
		{"ends at 0.6", series(3.0, 2.0, 1.2, 0.6), true},
		{"dips 1.0 and recovers", series(3.0, 2.0, 3.5), false},
	}
	for _, c := range cases {
		p, tr, last, ok := ratingDrawdown(c.r, own(len(c.r)), "H")
		got := ok && (p-tr >= 1.5 || last <= 1.0)
		if got != c.collapse {
			t.Errorf("%s: collapse=%v want %v (peak %.2f trough %.2f last %.2f)", c.name, got, c.collapse, p, tr, last)
		}
	}
	if _, _, _, ok := ratingDrawdown(series(3.0, 1.0), map[int64]string{0: "X", 1: "X"}, "H"); ok {
		t.Error("ticks owned by another house must not count")
	}
}
