package agent

import (
	"context"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func hardware() map[string]any {
	return hardwareFor(runtime.GOOS, func(name string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, "sysctl", "-n", name).Output()
	})
}

func hardwareFor(goos string, sysctl func(string) ([]byte, error)) map[string]any {
	result := map[string]any{"chip": nil, "memory_gb": nil}
	if goos != "darwin" {
		return result
	}
	if raw, err := sysctl("machdep.cpu.brand_string"); err == nil {
		if chip := strings.TrimSpace(string(raw)); chip != "" {
			result["chip"] = chip
		}
	}
	if raw, err := sysctl("hw.memsize"); err == nil {
		if bytes, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64); err == nil && bytes > 0 {
			const gib = uint64(1 << 30)
			result["memory_gb"] = (bytes + gib/2) / gib
		}
	}
	return result
}
