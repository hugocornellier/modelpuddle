package bench

import "testing"

// A 0.3.6-dev bench run reports 1800 for ruby-001 (the medium challenge, from the harness
// table), 2400 for the four hard challenges, the challenge's own run_timeout_seconds when it
// sets one, and 1200 otherwise, with the 64K window.
func TestBench036RunStartReportsTheAppliedRunLimit(t *testing.T) {
	checkRunStartLimits(t, "0.3.6-dev", []runLimitCase{{"ruby-001", 0, 1800}, {"decompile-003", 0, 2400}, {"go-003", 0, 2400}, {"dart-002", 0, 2400}, {"go-002", 0, 2400}, {"ruby-001", 1200, 1200}, {"go-001", 1800, 1800}, {"abc-001", 0, 1200}})
}
