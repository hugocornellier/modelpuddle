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
