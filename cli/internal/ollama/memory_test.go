package ollama

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"modelpuddle.com/puddle/internal/harness"
)

// A real GET /api/ps reply (Ollama 0.32, trimmed): the client's model is matched by name,
// model or the :latest alias, and a model the engine does not hold is not ok.
func TestLoadedMemoryReadsTheProcessList(t *testing.T) {
	const ps = `{"models":[{"name":"decoy:1b","model":"decoy:1b","size":5,"size_vram":5,"context_length":4096},{"name":"ornith:35b","model":"ornith:35b","size":22247123189,"digest":"5a47","details":{"format":"gguf","family":"qwen35moe","quantization_level":"Q4_K_M"},"expires_at":"2026-11-28T09:56:29Z","size_vram":22247123189,"context_length":65536,"runner":"llamacpp"},{"name":"tiny:latest","model":"tiny:latest","size":7,"size_vram":0,"context_length":2048}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/ps" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, ps)
	}))
	defer srv.Close()
	for _, tc := range []struct {
		model string
		ok    bool
		want  Loaded
	}{
		{"ornith:35b", true, Loaded{Size: 22247123189, SizeVRAM: 22247123189, ContextLength: 65536, Quant: "Q4_K_M", Runner: "llamacpp"}},
		{"tiny", true, Loaded{Size: 7, ContextLength: 2048}},
		{"missing:7b", false, Loaded{}},
	} {
		client, err := New(srv.URL, tc.model, harness.Config{})
		if err != nil {
			t.Fatal(err)
		}
		got, ok, err := client.LoadedMemory(context.Background())
		if err != nil || ok != tc.ok || got != tc.want {
			t.Fatalf("%s: %+v %v %v", tc.model, got, ok, err)
		}
	}
}

// The process list is read from the engine's own JSON, so the runner newer engines send is
// kept although the bundled api package has no field for it; a failing engine is an error,
// and a client made without a URL still reads the list (without the runner).
func TestLoadedMemoryRunnerAndErrors(t *testing.T) {
	status, body := http.StatusOK, `{"models":[{"name":"m:1b","model":"m:1b","size":9,"size_vram":4,"context_length":8192,"details":{"quantization_level":"Q8_0"},"runner":"ollama"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	client, err := New(srv.URL+"/", "m:1b", harness.Config{})
	if err != nil {
		t.Fatal(err)
	}
	want := Loaded{Size: 9, SizeVRAM: 4, ContextLength: 8192, Quant: "Q8_0", Runner: "ollama"}
	if got, ok, err := client.LoadedMemory(context.Background()); err != nil || !ok || got != want {
		t.Fatalf("raw: %+v %v %v", got, ok, err)
	}
	client.URL = ""
	want.Runner = ""
	if got, ok, err := client.LoadedMemory(context.Background()); err != nil || !ok || got != want {
		t.Fatalf("api client: %+v %v %v", got, ok, err)
	}
	client.URL = srv.URL
	for _, tc := range []struct {
		status int
		body   string
	}{{http.StatusInternalServerError, "boom"}, {http.StatusNotFound, "404 page not found"}, {http.StatusOK, "not json"}} {
		status, body = tc.status, tc.body
		if _, ok, err := client.LoadedMemory(context.Background()); err == nil || ok {
			t.Fatalf("%d %q: ok %v err %v", tc.status, tc.body, ok, err)
		}
	}
}
