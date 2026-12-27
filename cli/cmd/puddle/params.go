package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/ollama"
)

// printModelParams prints one JSON line per model (or for the named model) with the digest and
// the size in bytes and parameter counts a run would record: total over every tensor, active per generated token.
// It is how the server's backfill table is generated, so the numbers match submitted runs.
func printModelParams(ctx context.Context, ollamaURL, name string, out io.Writer) error {
	u, err := url.Parse(ollamaURL)
	if err != nil {
		return err
	}
	client := api.NewClient(u, http.DefaultClient)
	list, err := client.List(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, m := range list.Models {
		if name != "" && m.Name != name && m.Model != name && m.Name != name+":latest" {
			continue
		}
		found = true
		show, err := client.Show(ctx, &api.ShowRequest{Model: m.Name})
		if err != nil {
			return fmt.Errorf("%s: %w", m.Name, err)
		}
		row := map[string]any{"name": m.Name, "digest": m.Digest, "size_bytes": m.Size, "quantization_level": show.Details.QuantizationLevel, "total_params": nil, "active_params": nil}
		if total, active, ok := ollama.Params(show); ok {
			row["total_params"], row["active_params"] = total, active
		}
		line, _ := json.Marshal(row)
		fmt.Fprintln(out, string(line))
	}
	if !found {
		return fmt.Errorf("model %q is not installed", name)
	}
	return nil
}
