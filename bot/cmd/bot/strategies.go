package main

// Every strategy the binary can play, by name (--strategy): the same set as the league, from internal/all
// (one file per strategy there). spice is the default when it is linked.
import (
	_ "hackitall/bot/internal/all"
	_ "hackitall/bot/internal/zoo/ref"
)
