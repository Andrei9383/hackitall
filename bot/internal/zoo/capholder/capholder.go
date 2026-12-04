// Package capholder is a zoo caricature of the rating farmer who knows when to stop: it undercuts its
// zones' average (faster than creeper) until its rating reaches the cap, then raises its price for as long
// as the rating holds, because a discount at 5.0 buys nothing. In the last ticks of the game it switches
// to (R + c) / 2: ratings only buy future customers. Same controller as creeper, other defaults.
package capholder

import "hackitall/bot/internal/zoo/creeper"

// Defaults of capholder.
func Defaults() creeper.Params {
	p := creeper.Defaults()
	p.Climb, p.CapAt, p.Raise, p.EndShare, p.MinShare = 0.012, 4.9, 0.02, 0.03, 0.6
	return p
}

func init() { creeper.Register("capholder", Defaults()) }
