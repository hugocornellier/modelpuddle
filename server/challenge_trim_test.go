package main

import (
	"strings"
	"testing"
)

// The challenge page keeps its size tabs and drops the model chips and the "Every run here"
// line, on every ranking. An old ?model= link still loads and shows every model.
func TestChallengePageTrimmed(t *testing.T) {
	env := newBenchEnv(t)
	a := env.bench(env.alice, benchOpts{model: "model-a", patch: []byte(fixPatch), tokens: 900, endFields: quietMachine(true)})
	b := env.bench(env.alice, benchOpts{model: "model-b", patch: []byte(fixPatch), tokens: 800, endFields: quietMachine(true)})
	for _, path := range []string{"/c/abc-001", "/c/abc-001?sort=time", "/c/abc-001?sort=compute", "/c/abc-001?sort=tokens", "/c/abc-001?sort=time&model=model-a", "/c/abc-001?sort=tokens&model=model-b"} {
		page := env.get(path)
		if !strings.Contains(page, `<nav class="tabs size-tabs" aria-label="Model size">`) || !strings.Contains(page, ">Any size</a>") || !strings.Contains(page, ">≤ 32 GB</a>") {
			t.Errorf("%s: the size tabs must stay", path)
		}
		if strings.Contains(page, `aria-label="Models"`) || strings.Contains(page, ">All models</a>") || strings.Contains(page, "model=") {
			t.Errorf("%s: no model chips and no ?model= links", path)
		}
		if strings.Contains(page, "Every run here") {
			t.Errorf("%s: no Every run here line", path)
		}
		if table := boardTable(t, page); !strings.Contains(table, "/r/"+a) || !strings.Contains(table, "/r/"+b) || strings.Contains(page, "Record history for") {
			t.Errorf("%s: every model is listed: %s", path, table)
		}
	}
	// The size tabs still filter: model-a's run grows past 4 GB and drops out of that board.
	if _, e := env.db.Exec("UPDATE runs SET model_bytes=? WHERE id=?", int64(8_000_000_000), a); e != nil {
		t.Fatal(e)
	}
	if _, e := env.db.Exec("UPDATE runs SET model_bytes=? WHERE id=?", int64(2_000_000_000), b); e != nil {
		t.Fatal(e)
	}
	small := boardTable(t, env.get("/c/abc-001?size=4"))
	if strings.Contains(small, "/r/"+a) || !strings.Contains(small, "/r/"+b) {
		t.Errorf("the 4 GB tab must filter by size: %s", small)
	}
}
