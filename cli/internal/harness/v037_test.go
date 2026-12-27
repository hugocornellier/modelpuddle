package harness

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// 0.3.6-dev is frozen: its config file is byte for byte the one runs were scored on (9e4b0b8).
func TestBench036ConfigIsFrozen(t *testing.T) {
	b, err := configs.ReadFile("configs/0.3.6-dev.json")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != "4700bdb9dd87c6a1ed38e838cf64eafcb0f96908d3c6b999118f43baad2ddc3e" {
		t.Fatalf("0.3.6-dev.json changed: sha256 %s", got)
	}
}

// 0.3.7-dev is the bench harness; its config file is 0.3.6-dev's with only the version changed
// (the fixed test time limit is in the tools package).
func TestBench037ChangesOnlyTheVersion(t *testing.T) {
	c, err := ForBench(Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if BenchVersion != "0.3.7-dev" || c.Version != "0.3.7-dev" || c.Caps.CommandTimeoutSeconds != 120 {
		t.Fatalf("bench harness %s: command timeout %d", c.Version, c.Caps.CommandTimeoutSeconds)
	}
	was, err := configs.ReadFile("configs/0.3.6-dev.json")
	if err != nil {
		t.Fatal(err)
	}
	now, err := configs.ReadFile("configs/0.3.7-dev.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.Replace(was, []byte("0.3.6-dev"), []byte("0.3.7-dev"), 1), now) {
		t.Fatal("0.3.7-dev must keep every 0.3.6-dev setting but the version")
	}
}
