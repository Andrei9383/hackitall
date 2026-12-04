package pricekit

import (
	"testing"

	"hackitall/bot/internal/core"
)

// The brain sees its own price, not ours; Send sends only changes and re-sends after a refusal.
func TestOverride(t *testing.T) {
	v := New()
	o := &core.Obs{Mine: []core.MyStore{{ID: 1, Price: -1}, {ID: 2, Price: 30}}}
	rest := v.Absorb([]core.Action{{Kind: core.SetPrice, Store: 1, Price: 40}, {Kind: core.Sign, Store: 1}})
	if len(rest) != 1 || rest[0].Kind != core.Sign {
		t.Fatalf("absorb kept %+v", rest)
	}
	acts := v.Send(o, func(m core.MyStore) (int64, bool) {
		if m.ID == 1 {
			return 7, true
		}
		return 30, true // already the server's price
	})
	if len(acts) != 1 || acts[0].Store != 1 || acts[0].Price != 7 || acts[0].Tag != Tag {
		t.Fatalf("send %+v", acts)
	}
	o.Mine[0].Price = 7
	o.Results = []core.Result{{Action: acts[0], OK: true}, {Action: core.Action{Kind: core.Sign}, OK: true}}
	view := v.View(o)
	if view.Mine[0].Price != 40 || view.Mine[1].Price != 30 || len(view.Results) != 1 || o.Mine[0].Price != 7 {
		t.Fatalf("view %+v / %+v", view.Mine, view.Results)
	}
	if again := v.Send(o, func(core.MyStore) (int64, bool) { return 7, true }); len(again) != 1 || again[0].Store != 2 {
		t.Fatalf("resent an unchanged price: %+v", again)
	}
	o.Results = []core.Result{{Action: core.Action{Kind: core.SetPrice, Store: 1, Price: 7, Tag: Tag}, Code: "X"}}
	v.Observe(o)
	o.Mine[0].Price = 40
	if again := v.Send(o, func(m core.MyStore) (int64, bool) { return 7, m.ID == 1 }); len(again) != 1 || again[0].Price != 7 {
		t.Fatalf("no re-send after a refusal: %+v", again)
	}
}
