package challenge

import (
	"strings"
	"testing"

	"modelpuddle.com/puddle/internal/harness"
)

// run_timeout_seconds in challenge.yaml may be 1200, 1800 or 2400 (or absent); a 0.3.5-dev
// 0.3.6-dev, 0.3.7-dev or 0.3.8-dev bench run uses it, and a 0.3.4-dev one keeps its own 1200.
func TestLoadRunTimeoutSeconds(t *testing.T) {
	c, err := Load(writeChallenge(t, "run_timeout_seconds: 1800\n"))
	if err != nil || c.Meta.RunTimeoutSeconds != 1800 {
		t.Fatalf("run_timeout_seconds: %d, %v", c.Meta.RunTimeoutSeconds, err)
	}
	for version, want := range map[string]int{"0.3.8-dev": 1800, "0.3.7-dev": 1800, "0.3.6-dev": 1800, "0.3.5-dev": 1800, "0.3.4-dev": 1200} {
		cfg, err := harness.ForBenchVersion(version, c.Meta.HarnessOverrides())
		if err != nil || cfg.Bench.RunTimeoutSeconds != want {
			t.Fatalf("%s: run limit %d, want %d (%v)", version, cfg.Bench.RunTimeoutSeconds, want, err)
		}
	}
	for _, ok := range []string{"", "run_timeout_seconds: 0\n", "run_timeout_seconds: 1200\n", "run_timeout_seconds: 2400\n"} {
		if _, err := Load(writeChallenge(t, ok)); err != nil {
			t.Fatalf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"run_timeout_seconds: 900\n", "run_timeout_seconds: 3000\n", "run_timeout_seconds: -1\n"} {
		if _, err := Load(writeChallenge(t, bad)); err == nil || !strings.Contains(err.Error(), "run_timeout_seconds") {
			t.Fatalf("%q: want a run_timeout_seconds error, got %v", bad, err)
		}
	}
}
