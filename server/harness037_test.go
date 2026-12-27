package main

import (
	"reflect"
	"testing"
)

// Harness 0.3.7-dev has 0.3.6-dev's rules, engine and base settings (it marks the CLI's fixed
// test time limit), it is the newest bench harness, and the server takes its runs.
func TestBench037IsBench036(t *testing.T) {
	if !reflect.DeepEqual(benchHarnesses["0.3.7-dev"], benchRules036) || benchEngines["0.3.7-dev"] != "0.40.22" || harnessBases["0.3.7-dev"] != harnessBases["0.3.6-dev"] {
		t.Fatal("0.3.7-dev's rules, engine or base settings are not 0.3.6-dev's")
	}
	if !versionLess("0.3.6-dev", "0.3.7-dev") || newestBenchHarness() != "0.3.7-dev" {
		t.Fatalf("order: newest %q", newestBenchHarness())
	}
	env := newBenchEnv(t)
	publishPlain(t, env, "ruby-001", "")
	o := on036(benchOpts{challenge: "ruby-001"}, 1800)
	o.harness = "0.3.7-dev"
	env.bench(env.alice, o)
	var n int
	if e := env.db.QueryRow(`SELECT count(*) FROM runs WHERE harness_version='0.3.7-dev'`).Scan(&n); e != nil || n != 1 {
		t.Fatalf("0.3.7-dev runs: %d, %v", n, e)
	}
}
