package main

// Every strategy the binary can play, by name (--strategy). Add a line when a package registers a new one.
import (
	_ "hackitall/bot/internal/zoo/ref"
	_ "hackitall/bot/internal/zoo/vanilla-opus"
)
