package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ollama/ollama/api"
)

func TestPrintModelParamsIncludesSizeBytes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/tags":
			json.NewEncoder(w).Encode(api.ListResponse{Models: []api.ListModelResponse{{Name: "small:latest", Digest: "digest-small", Size: 2497293803}, {Name: "large:latest", Digest: "digest-large", Size: 18593967008}}})
		case "/api/show":
			json.NewEncoder(w).Encode(api.ShowResponse{Details: api.ModelDetails{QuantizationLevel: "Q4"}, Tensors: []api.Tensor{{Name: "token_embd.weight", Shape: []uint64{100, 8}}}})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	for _, name := range []string{"", "large"} {
		var out bytes.Buffer
		if err := printModelParams(context.Background(), srv.URL, name, &out); err != nil {
			t.Fatal(err)
		}
		lines := bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n"))
		wantRows := 2
		if name != "" {
			wantRows = 1
		}
		if len(lines) != wantRows {
			t.Fatalf("wrong rows: %s", out.String())
		}
		for _, line := range lines {
			var row map[string]json.RawMessage
			if err := json.Unmarshal(line, &row); err != nil {
				t.Fatal(err)
			}
			want := "18593967008"
			if string(row["name"]) == `"small:latest"` {
				want = "2497293803"
			}
			if string(row["size_bytes"]) != want || string(row["total_params"]) != "800" || string(row["active_params"]) != "800" {
				t.Fatalf("incomplete model row: %s", line)
			}
		}
	}
}
