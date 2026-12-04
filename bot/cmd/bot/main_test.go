package main

import (
	"flag"
	"reflect"
	"testing"
)

func TestSplitArgs(t *testing.T) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	fs.String("server", "", "")
	fs.String("api-key", "", "")
	fs.Bool("exit-on-finish", true, "")
	known, sets := splitArgs(fs, []string{"--server", "http://x", "--price-margin", "1.5", "--api-key=k",
		"--exit-on-finish", "--contract_dur=4"})
	if !reflect.DeepEqual(known, []string{"--server", "http://x", "--api-key=k", "--exit-on-finish"}) {
		t.Fatalf("known: %v", known)
	}
	if !reflect.DeepEqual(sets, []string{"priceMargin=1.5", "contractDur=4"}) {
		t.Fatalf("sets: %v", sets)
	}
}

func TestBuildParams(t *testing.T) {
	p, err := buildParams("", []string{"priceMargin=1.5", "name=abc", "flag=true"})
	if err != nil || string(p) != `{"flag":true,"name":"abc","priceMargin":1.5}` {
		t.Fatalf("%s %v", p, err)
	}
	if p, _ := buildParams("", nil); p != nil {
		t.Fatalf("no params: %s", p)
	}
}
