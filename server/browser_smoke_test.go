package main

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Run explicitly with PUDDLE_BROWSER_SMOKE=1 when Chrome, Firefox, and Selenium are available.
func TestBrowserSmoke(t *testing.T) {
	if os.Getenv("PUDDLE_BROWSER_SMOKE") != "1" {
		t.Skip("browser smoke test is opt-in")
	}
	c, db, id := deleteFixture(t)
	if err := os.WriteFile(filepath.Join(c.dataDir, "runs", id, "final.patch"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	c.env = "dev"
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	a.c.baseURL = srv.URL
	cmd := exec.Command("python3", "../ops/review/browser_smoke.py", srv.URL)
	cmd.Env = os.Environ()
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}

// Run explicitly with PUDDLE_BROWSER_SMOKE=1 when Chrome and Selenium are available (and
// PUDDLE_CHROMEDRIVER to pick the chromedriver; otherwise Selenium Manager finds one, and
// SE_SKIP_DRIVER_IN_PATH=true skips an older one on PATH; PUDDLE_SHOTS=<dir> saves screenshots): on a phone, the home page, /bench and a profile keep the score's
// interval and rank range inside the Score cell, keep long model names in their column, mark shared places, and do not scroll sideways.
func TestBrowserPhoneScores(t *testing.T) {
	if os.Getenv("PUDDLE_BROWSER_SMOKE") != "1" {
		t.Skip("browser smoke test is opt-in")
	}
	env := newBenchEnv(t)
	for _, c := range []string{"abc-001", "abc-002"} {
		for range 3 {
			env.bench(env.alice, benchOpts{challenge: c, model: "solid", patch: []byte(fixPatch)})
			env.bench(env.alice, benchOpts{challenge: c, model: "weak", patch: []byte(almostPatch)})
			env.bench(env.alice, benchOpts{challenge: c, model: "weak2", patch: []byte(almostPatch)})
			env.bench(env.alice, benchOpts{challenge: c, model: "nemotron-cascade-2:30b", patch: []byte(fixPatch)})
		}
	}
	args := []string{"../ops/review/browser_scores.py", env.srv.URL}
	if driver := os.Getenv("PUDDLE_CHROMEDRIVER"); driver != "" {
		args = append(args, driver)
	}
	cmd := exec.Command("python3", args...)
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}
