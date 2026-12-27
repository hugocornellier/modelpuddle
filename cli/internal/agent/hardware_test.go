package agent

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestHardwareBestEffortAndPrivacy(t *testing.T) {
	query := func(name string) ([]byte, error) {
		switch name {
		case "machdep.cpu.brand_string":
			return []byte("Apple M4\n"), nil
		case "hw.memsize":
			return []byte("17179869184\n"), nil
		}
		return nil, errors.New("unexpected sysctl")
	}
	h := hardwareFor("darwin", query)
	if h["chip"] != "Apple M4" || h["memory_gb"] != uint64(16) || len(h) != 2 {
		t.Fatalf("hardware = %+v", h)
	}
	encoded, _ := json.Marshal(h)
	if strings.Contains(string(encoded), "host") || strings.Contains(string(encoded), "serial") || strings.Contains(string(encoded), "user") {
		t.Fatalf("private hardware field: %s", encoded)
	}
	h = hardwareFor("linux", query)
	if h["chip"] != nil || h["memory_gb"] != nil {
		t.Fatalf("unavailable hardware = %+v", h)
	}
	h = hardwareFor("darwin", func(string) ([]byte, error) { return nil, errors.New("unavailable") })
	if h["chip"] != nil || h["memory_gb"] != nil {
		t.Fatalf("failed sysctl = %+v", h)
	}
}
