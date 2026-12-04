// Package all links every strategy into a binary: import it for its side effect
// (`import _ "hackitall/bot/internal/all"`) and core.New finds them by name.
//
// To add a strategy, add ONE file here named after it (e.g. whale.go) with a single blank import of its
// package. One file per strategy, so cards that add strategies never edit the same file.
package all
