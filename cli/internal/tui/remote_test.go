package tui

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"modelpuddle.com/puddle/internal/challenge"
)

func TestServerCatalogAndVisibleSetup(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/api/challenges" {
			t.Errorf("unexpected catalog request: %s %s", r.Method, r.URL.Path)
		}
		fmt.Fprint(w, `{"challenges":[{"id":"abc-001","title":"Example","difficulty":"easy","node_version":"22.20.0","bundle":"/bundle.tgz","sha256":"`+strings.Repeat("0", 64)+`","size":100}]}`)
	}))
	defer server.Close()
	m, err := New(Options{Home: t.TempDir(), Server: server.URL, Model: "fake:latest"})
	if err != nil || requests.Load() != 1 || len(m.entries) != 1 || m.entries[0].Remote == nil {
		t.Fatalf("catalog: %+v %v requests %d", m.entries, err, requests.Load())
	}
	if !strings.Contains(ansi.Strip(m.render()), "abc-001") {
		t.Fatal("server challenge missing from browser")
	}
	cmd := special(m, tea.KeyEnter)
	if cmd == nil || !m.preparingChallenge || m.screen != challengeScreen {
		t.Fatal("first setup was not visible on the challenge page")
	}
	for _, progress := range []string{"Downloading challenge abc-001…", "Setting up Node 22.20.0…", "Installing challenge dependencies…"} {
		m.Update(setupProgressMsg(progress))
		page := ansi.Strip(m.render())
		if strings.Count(page, progress) != 1 || !strings.Contains(page, "First time only.") || !strings.Contains(page, "Included tests  -") || !strings.Contains(page, "Setting up…    m models · t thinking · esc back") || strings.Contains(page, "↵  Start challenge") {
			t.Fatalf("setup page for %q: %q", progress, page)
		}
		if strings.Index(page, progress) > strings.Index(page, "MODE 1") {
			t.Fatalf("progress was below the description area: %q", page)
		}
	}
	m.Update(setupDoneMsg{index: m.selected, err: errors.New("npm failed")})
	page := ansi.Strip(m.render())
	if m.preparingChallenge || !strings.Contains(page, "Could not set up challenge: npm failed") || !strings.Contains(page, "↵  Start challenge") {
		t.Fatalf("failed setup page: %q", page)
	}
	if retry := special(m, tea.KeyEnter); retry == nil || m.screen != playScreen {
		t.Fatal("Enter did not retry after setup failed")
	}
	m.screen = challengeScreen
	m.preparingChallenge = true
	m.notice = "Installing challenge dependencies…"
	ready, err := challenge.Load("../../../challenges/abc-001")
	if err != nil {
		t.Fatal(err)
	}
	m.Update(setupDoneMsg{index: m.selected, challenge: ready})
	page = ansi.Strip(m.render())
	if m.preparingChallenge || !strings.Contains(page, ready.Description[:20]) || !strings.Contains(page, "Included tests  3") || !strings.Contains(page, "↵  Start challenge") || strings.Contains(page, "First time only.") || strings.Contains(page, "Installing challenge dependencies…") {
		t.Fatalf("completed setup page: %q", page)
	}
	// The background command is deliberately not run here; Store.Ensure is
	// exercised with fake bundle, Node and npm services in the challenge tests.
}

func TestOfflineBrowserAndLocalOverride(t *testing.T) {
	home := t.TempDir()
	m, err := New(Options{Home: home, Server: "http://127.0.0.1:1", Model: "fake:latest"})
	if err != nil || !m.offline || len(m.entries) != 0 || !strings.Contains(ansi.Strip(m.render()), "Offline: no challenges are set up yet.") {
		t.Fatalf("fresh offline browser: %+v %v", m, err)
	}
	path := filepath.Join(home, "challenges", "abc-001-0000000000000000")
	if err := os.MkdirAll(path, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "challenge.yaml"), []byte("id: abc-001\ntitle: Cached\ndifficulty: easy\ndescription: description.md\nnode_version: 22.20.0\nallowed_paths: [src/]\npublic_tests: tests/public\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "description.md"), []byte("Cached description."), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, ".puddle-ready"), []byte("ready\n"), 0644); err != nil {
		t.Fatal(err)
	}
	node := filepath.Join(home, "runtimes", "node-v22.20.0-"+runtime.GOOS+"-"+runtime.GOARCH, "bin", "node")
	if err := os.MkdirAll(filepath.Dir(node), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(node, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(node), "npm"), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "repo", "node_modules"), 0755); err != nil {
		t.Fatal(err)
	}
	m, err = New(Options{Home: home, Server: "http://127.0.0.1:1", Model: "fake:latest"})
	if err != nil || !m.offline || len(m.entries) != 1 || !strings.Contains(ansi.Strip(m.render()), "Offline. Showing challenges already set up.") {
		t.Fatalf("cached offline browser: entries=%+v offline=%v err=%v", m.entries, m.offline, err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "unexpected catalog request", 500)
	}))
	defer server.Close()
	local, err := New(Options{Home: t.TempDir(), ChallengesDir: "../../../challenges", Server: server.URL, Model: "fake:latest"})
	if err != nil || len(local.entries) == 0 || calls.Load() != 0 {
		t.Fatalf("local override used network: entries=%d err=%v calls=%d", len(local.entries), err, calls.Load())
	}
}
