package tools

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
)

// A process the tests start must not hold run_tests open: the time limit applies while it keeps
// the output pipes, in the script's process group or in a session of its own, and a script that
// ends by itself gets its result. What is left of the group is killed.
func TestRunTestsLimitHoldsForLeftoverProcesses(t *testing.T) {
	const (
		child   = "sleep 60 & echo $! > \"$PUDDLE_TEST_PID\"\n"
		session = "perl -MPOSIX -e 'POSIX::setsid() > 0 or die; exec \"sleep\", \"60\"' & echo $! > \"$PUDDLE_TEST_PID\"\n"
		report  = "printf '{\"numTotalTests\":1,\"numPassedTests\":1,\"testResults\":[]}' > \"$VITEST_JSON_OUTPUT\"\n"
	)
	cfg, err := harness.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, script string
		limit        int
		timeout      bool // the run ends at the time limit
		killed       bool // the leftover process is in the script's group
	}{
		{"child, script waits", child + "wait\n", 2, true, true},
		{"own session, script waits", session + "wait\n", 2, true, false},
		{"child, script passes", child + report, 50, false, true},
		{"child, script fails", child + report + "exit 1\n", 50, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "scripts", "run-tests.sh"), []byte("#!/bin/sh\n"+tc.script), 0755); err != nil {
				t.Fatal(err)
			}
			pidFile := filepath.Join(dir, "pid")
			t.Setenv("PUDDLE_TEST_PID", pidFile)
			cfg.Caps.CommandTimeoutSeconds = tc.limit
			r := Runner{Challenge: challenge.Challenge{Dir: dir}, Workspace: t.TempDir(), RunDir: t.TempDir(), Config: cfg}
			start := time.Now()
			sum, err := r.RunTests(context.Background())
			if took := time.Since(start); took > 30*time.Second {
				t.Errorf("run_tests took %s", took)
			}
			b, readErr := os.ReadFile(pidFile)
			pid, convErr := strconv.Atoi(strings.TrimSpace(string(b)))
			if readErr != nil || convErr != nil {
				t.Fatalf("leftover pid %q: %v %v", b, readErr, convErr)
			}
			if !tc.killed {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
			if tc.timeout && ErrorKind(err) != KindTimeout {
				t.Errorf("error %v, want a timeout", err)
			}
			if !tc.timeout && (err != nil || sum.Passed != 1) {
				t.Errorf("summary %+v, error %v", sum, err)
			}
			if tc.killed {
				waitGone(t, pid)
			}
		})
	}
}

// waitGone waits for init to reap a killed process.
func waitGone(t *testing.T, pid int) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if syscall.Kill(pid, 0) == syscall.ESRCH {
			return
		}
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	t.Errorf("process %d is still running", pid)
}
