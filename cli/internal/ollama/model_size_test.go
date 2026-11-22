package ollama

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/harness"
)

func TestIdentityModelSizeFromMatchedListEntry(t *testing.T) {
	for _, tc := range []struct {
		name, model, entryName, entryModel string
		matched                            bool
	}{
		{"name", "vision:latest", "vision:latest", "other", true},
		{"model field", "vision:latest", "other", "vision:latest", true},
		{"latest alias", "vision", "vision:latest", "other", true},
		{"not installed", "missing", "vision:latest", "vision:latest", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/tags":
					json.NewEncoder(w).Encode(api.ListResponse{Models: []api.ListModelResponse{
						{Name: "decoy", Digest: "wrong", Size: 100},
						{Name: tc.entryName, Model: tc.entryModel, Digest: "matched-digest", Size: 18593967008},
					}})
				case "/api/show":
					json.NewEncoder(w).Encode(api.ShowResponse{Details: api.ModelDetails{QuantizationLevel: "Q4_K_M"}})
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			client, err := New(srv.URL, tc.model, harness.Config{})
			if err != nil {
				t.Fatal(err)
			}
			identity, err := client.Identity(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(identity)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(b, &fields); err != nil {
				t.Fatal(err)
			}
			wantSize, wantDigest := "null", "null"
			if tc.matched {
				wantSize, wantDigest = "18593967008", `"matched-digest"`
			}
			if string(fields["size_bytes"]) != wantSize || string(fields["digest"]) != wantDigest {
				t.Fatalf("identity %s, want size %s and digest %s", b, wantSize, wantDigest)
			}
		})
	}
}
