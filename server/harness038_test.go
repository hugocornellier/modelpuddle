package main

import (
	"reflect"
	"testing"
)

// Harness 0.3.8-dev has 0.3.7-dev's rules and base settings on engine Ollama 0.40.26, it is the
// newest bench harness, and the server takes its runs from that engine only.
func TestBench038IsBench037OnTheNewEngine(t *testing.T) {
	if !reflect.DeepEqual(benchHarnesses["0.3.8-dev"], benchHarnesses["0.3.7-dev"]) || benchEngines["0.3.8-dev"] != "0.40.26" || harnessBases["0.3.8-dev"] != harnessBases["0.3.7-dev"] {
		t.Fatal("0.3.8-dev is not 0.3.7-dev's rules and base settings on engine 0.40.26")
	}
	if !versionLess("0.3.7-dev", "0.3.8-dev") || newestBenchHarness() != "0.3.8-dev" {
		t.Fatalf("order: newest %q", newestBenchHarness())
	}
	env := newBenchEnv(t)
	publishPlain(t, env, "ruby-001", "")
	run := func(harness, engine string) benchOpts {
		o := on036(benchOpts{challenge: "ruby-001"}, 1800)
		o.harness, o.start["engine_version"] = harness, engine
		return o
	}
	env.bench(env.alice, run("0.3.8-dev", "0.40.26"))
	var n int
	if e := env.db.QueryRow(`SELECT count(*) FROM runs WHERE harness_version='0.3.8-dev'`).Scan(&n); e != nil || n != 1 {
		t.Fatalf("0.3.8-dev runs: %d, %v", n, e)
	}
}
