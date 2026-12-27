//go:build !windows

package provider

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// startFakeEngine runs a shell script as the engine; the script starts a sleeping
// "runner" and writes its pid to the file passed as $1.
func startFakeEngine(t *testing.T, ctx context.Context, script string) (*engineProcess, int) {
	t.Helper()
	pidFile := filepath.Join(t.TempDir(), "runner.pid")
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", script, "sh", pidFile)
	p, err := startEngineProcess(cmd, nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, err := os.ReadFile(pidFile)
		if pid, convErr := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && convErr == nil && pid > 0 {
			if syscall.Kill(pid, 0) != nil {
				t.Fatalf("fake runner %d is not running", pid)
			}
			t.Cleanup(func() {
				if t.Failed() {
					syscall.Kill(pid, syscall.SIGKILL)
				}
			})
			return p, pid
		}
		if time.Now().After(deadline) {
			p.stop(time.Second)
			t.Fatal("fake engine did not start its runner")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		if time.Now().After(deadline) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("runner %d outlived the engine", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStoppedEngineLeavesNoRunner(t *testing.T) {
	for _, tc := range []struct {
		name, script string
		minimum      time.Duration
	}{
		{"runner stops on terminate", `sleep 300 & echo $! > "$1"; wait`, 0},
		{"runner ignores terminate after the engine exits", `(trap "" TERM; exec sleep 300) & echo $! > "$1"; wait`, 0},
		{"engine ignores terminate", `trap "" TERM; sleep 300 & echo $! > "$1"; wait`, 300 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, runner := startFakeEngine(t, context.Background(), tc.script)
			start := time.Now()
			p.stop(300 * time.Millisecond)
			if took := time.Since(start); took < tc.minimum || took > 5*time.Second {
				t.Fatalf("stop took %v", took)
			}
			waitGone(t, runner)
		})
	}
}

func TestCancelledEngineContextStopsRunner(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	p, runner := startFakeEngine(t, ctx, `sleep 300 & echo $! > "$1"; wait`)
	cancel()
	select {
	case <-p.exited:
	case <-time.After(5 * time.Second):
		p.stop(time.Second)
		t.Fatal("engine kept running after its context was cancelled")
	}
	waitGone(t, runner)
}
