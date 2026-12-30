package harness

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// 0.3.7-dev is frozen: its config file is byte for byte the one of b4ab13f.
func TestBench037ConfigIsFrozen(t *testing.T) {
	b, err := configs.ReadFile("configs/0.3.7-dev.json")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != "c0f411d59260c23f9825ee6a40abab74adf95a7cd4f5df1831f11d60c46b8044" {
		t.Fatalf("0.3.7-dev.json changed: sha256 %s", got)
	}
}

// 0.3.8-dev is the bench harness; its config file is 0.3.7-dev's with only the version changed
// (what it marks is the managed engine, Ollama v0.40.26).
func TestBench038ChangesOnlyTheVersion(t *testing.T) {
	c, err := ForBench(Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if BenchVersion != "0.3.8-dev" || c.Version != "0.3.8-dev" {
		t.Fatalf("bench harness %s", c.Version)
	}
	was, err := configs.ReadFile("configs/0.3.7-dev.json")
	if err != nil {
		t.Fatal(err)
	}
	now, err := configs.ReadFile("configs/0.3.8-dev.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.Replace(was, []byte("0.3.7-dev"), []byte("0.3.8-dev"), 1), now) {
		t.Fatal("0.3.8-dev must keep every 0.3.7-dev setting but the version")
	}
}
