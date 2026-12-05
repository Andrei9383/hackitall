package trialfield_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	_ "hackitall/bot/internal/all"
	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
	"hackitall/bot/maps"
)

type spy struct {
	core.Strategy
	log        *strings.Builder
	from, upto int64
}

func (s *spy) Act(o *core.Obs) ([]core.Action, int64) {
	acts, w := s.Strategy.Act(o)
	if o.Phase == core.Playing && o.Tick >= s.from && o.Tick <= s.upto {
		for _, r := range o.Results {
			if !r.OK || r.Action.Kind == core.Sign {
				fmt.Fprintf(s.log, "  t%d result kind=%d ok=%v code=%s qty=%d dur=%d sup=%d\n", o.Tick, r.Action.Kind, r.OK, r.Code, r.Action.Qty, r.Action.Dur, r.Action.Supplier)
			}
		}
		if o.Why == core.WhyTick {
			fmt.Fprintf(s.log, "t%d bal=%d mine=%v contracts=%d\n", o.Tick, o.Balance, o.Mine, len(o.Contracts))
			for _, c := range o.Contracts {
				fmt.Fprintf(s.log, "    c%d sup%d store%d q%d p%d d%d st%d end%d %s\n", c.ID, c.SupplierID, c.StoreID, c.Qty, c.Price, c.Duration, c.StartTick, c.EndTick, c.Status)
			}
		}
		for _, a := range acts {
			fmt.Fprintf(s.log, "  t%d act %+v\n", o.Tick, a)
		}
	}
	return acts, w
}

func TestDebugGame(t *testing.T) {
	who := os.Getenv("TF_DEBUG")
	if who == "" {
		t.Skip("TF_DEBUG=<strategy> to trace one house")
	}
	tm, _ := maps.TrialByFile("t40c")
	cfg := *tm.Config
	lineup := []string{"trial-ph-bench", "trial-ph-sniper", "trial-ph-mid", "trial-ph-weak", "trial-ph-ladder", "trial-ph-ladder43",
		"trial-diana", "trial-diana", "trial-apex", "trial-apex", "trial-regular", "trial-regular",
		"ra7van-v2", "ra7van-v2", "ra7van-v2", "ra7van-v2", "ra7van-v2", "ra7van-v2", "trial-teamd", "trial-teame"}
	var hs []sim.House
	var log strings.Builder
	for i, n := range lineup {
		s, err := core.New(n, nil, int64(100+i))
		if err != nil {
			t.Fatal(err)
		}
		if n == who && !strings.Contains(log.String(), "#") {
			log.WriteString("# " + n + "\n")
			var from, upto int64 = 0, 12
			fmt.Sscan(os.Getenv("TF_FROM"), &from)
			fmt.Sscan(os.Getenv("TF_TO"), &upto)
			s = &spy{Strategy: s, log: &log, from: from, upto: upto}
		}
		hs = append(hs, sim.House{Name: fmt.Sprintf("%s-%d", n, i), Strategy: s, LatencyMs: 40})
	}
	r, err := sim.Run(tm.Map, cfg, hs, sim.Options{Seed: 7, MapVisible: true, HideTicks: true, JitterMs: 10})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Print(log.String())
	for _, h := range r.Houses {
		fmt.Printf("%-24s %9d rank %2d stores %d paid %d rev %d contr %d refunds %d ovf %d deliv %d sold %d\n", h.Name, h.Score, h.Rank, h.Stores, h.Tel.AuctionSpend, h.Revenue, h.Tel.ContractSpend, h.Tel.Refunds, h.Tel.Overflow, h.Tel.Delivered, h.Tel.Sold)
	}
}
