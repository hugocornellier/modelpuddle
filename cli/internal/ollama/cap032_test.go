package ollama

import (
	"encoding/json"
	"testing"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/harness"
)

// Bench harness 0.3.2-dev (and 0.3.3-dev, 0.3.4-dev, 0.3.5-dev, 0.3.6-dev and 0.3.7-dev, its settings on engine v0.40.22, and 0.3.8-dev on v0.40.26) raises a thinking
// run's reply cap to 32,768; 0.3.1-dev and every harness without think_reply_cap keep 8,192,
// and a run that does not think keeps num_predict.
func TestThinkReplyCapPerHarness(t *testing.T) {
	for _, tc := range []struct {
		version string
		want    int
	}{{"0.3.1-dev", 8192}, {"0.3.2-dev", 32768}, {"0.3.3-dev", 32768}, {"0.3.4-dev", 32768}, {"0.3.5-dev", 32768}, {"0.3.6-dev", 32768}, {"0.3.7-dev", 32768}, {"0.3.8-dev", 32768}, {"0.1.2-dev", 8192}} {
		cfg, err := harness.ForChallenge(tc.version, harness.Overrides{})
		if err != nil {
			t.Fatal(err)
		}
		c, _ := New("http://127.0.0.1:1", "fake:latest", cfg)
		if got := c.ReplyCap(); got != cfg.NumPredict {
			t.Fatalf("%s without thinking: cap %d, want num_predict %d", tc.version, got, cfg.NumPredict)
		}
		c.Think = true
		if got := c.ReplyCap(); got != tc.want {
			t.Fatalf("%s thinking: cap %d, want %d", tc.version, got, tc.want)
		}
		c.Think, c.ThinkingSeen = false, true
		if got := c.ReplyCap(); got != tc.want {
			t.Fatalf("%s thinking anyway: cap %d, want %d", tc.version, got, tc.want)
		}
		req, body, err := c.Request([]api.Message{{Role: "user", Content: "fix"}})
		if err != nil || req.Options["num_predict"] != tc.want {
			t.Fatalf("%s request num_predict %v, err %v", tc.version, req.Options["num_predict"], err)
		}
		var sent map[string]any
		if err := json.Unmarshal([]byte(body), &sent); err != nil || sent["options"].(map[string]any)["num_predict"] != float64(tc.want) {
			t.Fatalf("%s serialized num_predict: %v %v", tc.version, sent["options"], err)
		}
	}
}

// A compaction's summary request keeps the run's window and thinking but sends no tools and
// its own reply cap.
func TestSummaryRequestHasNoToolsAndItsOwnCap(t *testing.T) {
	cfg, err := harness.ForChallenge("0.3.2-dev", harness.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := New("http://127.0.0.1:1", "fake:latest", cfg)
	c.Think = true
	msgs := []api.Message{{Role: "user", Content: "fix"}}
	main, _, err := c.Request(msgs)
	if err != nil || len(main.Tools) == 0 {
		t.Fatalf("main request tools %d, err %v", len(main.Tools), err)
	}
	req, body, err := c.SummaryRequest(msgs, 8192)
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Tools) != 0 || req.Options["num_predict"] != 8192 || req.Options["num_ctx"] != cfg.NumCtx {
		t.Fatalf("summary request: tools %d, options %v", len(req.Tools), req.Options)
	}
	if req.Think == nil || main.Think == nil || req.Think.Value != main.Think.Value {
		t.Fatalf("summary think %v, main think %v", req.Think, main.Think)
	}
	if req.Truncate == nil || *req.Truncate || req.Shift == nil || *req.Shift {
		t.Fatalf("summary request must not truncate or shift: %+v %+v", req.Truncate, req.Shift)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		t.Fatal(err)
	}
	if _, ok := sent["tools"]; ok {
		t.Fatalf("summary body sends tools: %s", body)
	}
}
