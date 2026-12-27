package bench

import (
	"context"
	"testing"

	"modelpuddle.com/puddle/internal/agent"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
)

// A 0.3.5-dev bench run reports the run limit that applies to its challenge in run.start's
// bench_rules: 2400 for decompile-003 (the harness table), the challenge's own
// run_timeout_seconds when it sets one, and 1200 otherwise (ruby-001 too), with the 64K window.
func TestBench035RunStartReportsTheAppliedRunLimit(t *testing.T) {
	checkRunStartLimits(t, "0.3.5-dev", []runLimitCase{{"decompile-003", 0, 2400}, {"go-003", 1800, 1800}, {"ruby-001", 0, 1200}, {"abc-001", 0, 1200}})
}

type runLimitCase struct {
	id   string
	own  int
	want int
}

// checkRunStartLimits starts a bench run of abc-001, given each case's id and own
// run_timeout_seconds, on bench harness version, and checks the limit run.start reports.
func checkRunStartLimits(t *testing.T, version string, cases []runLimitCase) {
	t.Helper()
	f := newFakeOllama(t, func(int) string { return stopReply })
	for _, tc := range cases {
		c := loadABC(t)
		c.Meta.ID, c.Meta.RunTimeoutSeconds = tc.id, tc.own
		cfg, err := harness.ForBenchVersion(version, c.Meta.HarnessOverrides())
		if err != nil {
			t.Fatal(err)
		}
		client, err := ollama.New(f.URL, "fake:latest", cfg)
		if err != nil {
			t.Fatal(err)
		}
		a, err := agent.NewBench(context.Background(), c, cfg, client, t.TempDir(), agent.Bench{Preset: minimal(t), Seed: 1})
		if err != nil {
			t.Fatal(err)
		}
		evs := events(t, a.RunDir)
		start := evs[1]
		r := start["bench_rules"].(map[string]any)
		if start["event"] != "run.start" || start["harness_version"] != version || start["challenge_id"] != tc.id || r["run_timeout_seconds"] != float64(tc.want) || start["num_ctx"] != float64(65536) {
			t.Fatalf("%s %s (own %d): run.start %v", version, tc.id, tc.own, start)
		}
		if _, ok := r["run_timeout_overrides"]; ok {
			t.Fatalf("%s %s: run.start reports the table: %v", version, tc.id, r)
		}
	}
}
