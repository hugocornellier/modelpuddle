package main

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"
	"sync"
	"time"
)

// Nominal compute is 2 × active parameters × total tokens: the forward-pass FLOPs a run would
// take with nothing cached, counting every prompt token on every request exactly as the stored
// token count does. It depends only on the model and the transcript, never on the hardware. The
// runs.compute_flops column is generated from active_params and tokens_total.

// noActiveParams says why a model has no compute figure, in the same words on every page:
// compute needs the active count, and for a model with no known one (Ollama gave no tensors
// and model_params.json does not list it) the total Ollama reports is no stand-in, since a
// mixture-of-experts model runs only part of it per token.
const noActiveParams = "active parameter count unknown"

// knownModel is one row of model_params.json: model bytes and parameter counts reported by
// puddle models params, or for a model with a source, the counts its official model card
// gives (mixture of experts: the active count), used when a trace does not carry them.
type knownModel struct {
	Name         string `json:"name"`
	Digest       string `json:"digest"`
	Quantization string `json:"quantization_level"`
	TotalParams  int64  `json:"total_params"`
	ActiveParams int64  `json:"active_params"`
	SizeBytes    int64  `json:"size_bytes"`
	Source       string `json:"source"`       // the model card the counts come from, when not measured here
	DisplayName  string `json:"display_name"` // the name pages show for the tag, "" for the tag itself (model_names.go)
	// Released is the model's official public release date, YYYY-MM-DD, from the maker's
	// announcement, its Hugging Face card or repo, or its Ollama library page, which
	// ReleasedSource names. Every entry needs one before the model is benched
	// (TestEveryKnownModelHasReleaseDate enforces it); only a tag that is not in the file has
	// none, and its profile then shows no Released tile.
	Released       string `json:"released,omitempty"`
	ReleasedSource string `json:"released_source,omitempty"`
}

// releasedText is the profile's Released tile, "Dec 3, 2026", or "" for a tag that is not in
// model_params.json.
func releasedText(tag string) string {
	m, ok := knownByTag(tag)
	if !ok || m.Released == "" {
		return ""
	}
	d, e := time.Parse(time.DateOnly, m.Released)
	if e != nil {
		return ""
	}
	return d.Format("Jan 2, 2006")
}

//go:embed model_params.json
var modelParamsJSON []byte

var (
	knownModelsOnce sync.Once
	knownByDigest   map[string]knownModel
	knownByName     map[string]knownModel
)

func loadKnownModels() {
	var models []knownModel
	if err := json.Unmarshal(modelParamsJSON, &models); err != nil {
		panic("model_params.json: " + err.Error())
	}
	knownByDigest, knownByName = map[string]knownModel{}, map[string]knownModel{}
	for _, m := range models {
		if m.Digest != "" {
			knownByDigest[m.Digest] = m
		}
		knownByName[m.Name] = m
		knownByName[strings.TrimSuffix(m.Name, ":latest")] = m
	}
}

// knownParams finds a model's parameter counts by Ollama digest, then by name (the name match
// covers runs whose identity has no digest, and the same tag pulled on another machine).
func knownParams(digest, name string) (knownModel, bool) {
	knownModelsOnce.Do(loadKnownModels)
	if m, ok := knownByDigest[strings.TrimPrefix(digest, "sha256:")]; ok && digest != "" {
		return m, true
	}
	if m, ok := knownByName[name]; ok {
		return m, true
	}
	m, ok := knownByName[strings.TrimSuffix(name, ":latest")]
	return m, ok
}

// fillParams completes a score's parameter counts from the known-model table when the trace
// did not report them.
func fillParams(s *score) {
	if s.ActiveParams.Valid {
		return
	}
	if m, ok := knownParams(s.Digest, s.Model); ok {
		s.TotalParams = sql.NullInt64{Int64: m.TotalParams, Valid: true}
		s.ActiveParams = sql.NullInt64{Int64: m.ActiveParams, Valid: true}
	}
}

// formatCompute shows nominal FLOPs in TFLOP: 1,038 TFLOP; under 10 TFLOP with one decimal.
func formatCompute(flops sql.NullInt64) string {
	if !flops.Valid {
		return "·"
	}
	t := float64(flops.Int64) / 1e12
	if t < 10 {
		return fmt.Sprintf("%.1f TFLOP", t)
	}
	return formatCount(int64(math.Round(t))) + " TFLOP"
}

// formatComputeShort shows nominal compute compactly for a narrow cell, always in TFLOP so rows
// compare at a glance: 0.4 TFLOP, 850 TFLOP, 8.1k TFLOP, 31k TFLOP.
func formatComputeShort(flops int64) string {
	t := float64(flops) / 1e12
	if t < 10 {
		return fmt.Sprintf("%.1f TFLOP", t)
	}
	return formatTokensShort(int64(math.Round(t))) + " TFLOP"
}

// formatParams shows a parameter count as 27.3B or 350M.
func formatParams(n int64) string {
	if n >= 1e9 {
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	}
	return fmt.Sprintf("%.0fM", float64(n)/1e6)
}

// backfillCompute fills parameter counts for runs that have none: from the run's own trace
// when its model identity reports them, otherwise from the known-model table by digest, then
// by name. Runs of unknown models are listed and left alone.
func backfillCompute(c config, db *sql.DB, yes bool, out io.Writer) error {
	rows, err := db.Query("SELECT id,model_name,COALESCE(model_digest,''),tokens_total FROM runs WHERE active_params IS NULL ORDER BY submitted_at,id")
	if err != nil {
		return err
	}
	type target struct {
		id, model, digest string
		tokens            int64
	}
	var targets []target
	for rows.Next() {
		var t target
		if err = rows.Scan(&t.id, &t.model, &t.digest, &t.tokens); err != nil {
			rows.Close()
			return err
		}
		targets = append(targets, t)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	type update struct {
		id            string
		total, active int64
	}
	var updates []update
	unknown := 0
	for _, t := range targets {
		var total, active int64
		source := ""
		if trace, readErr := readRunTrace(c.dataDir, t.id); readErr == nil {
			if tp, ap, ok := traceParams(trace); ok {
				total, active, source = tp, ap, "trace"
			}
		}
		if source == "" {
			if m, ok := knownParams(t.digest, t.model); ok {
				total, active = m.TotalParams, m.ActiveParams
				source = "name"
				if t.digest != "" && strings.TrimPrefix(t.digest, "sha256:") == m.Digest {
					source = "digest"
				}
			}
		}
		if source == "" {
			unknown++
			if _, err = fmt.Fprintf(out, "Run %s: %s unknown, skipped\n", t.id, t.model); err != nil {
				return err
			}
			continue
		}
		flops := sql.NullInt64{Int64: 2 * active * t.tokens, Valid: true}
		if _, err = fmt.Fprintf(out, "Run %s: %s %s active of %s, %s tokens, %s (%s)\n", t.id, t.model, formatParams(active), formatParams(total), formatCount(t.tokens), formatCompute(flops), source); err != nil {
			return err
		}
		updates = append(updates, update{t.id, total, active})
	}
	if !yes {
		_, err = fmt.Fprintf(out, "Dry run: %d runs would be updated, %d unknown.\n", len(updates), unknown)
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, u := range updates {
		if _, err = tx.Exec("UPDATE runs SET total_params=?,active_params=? WHERE id=? AND active_params IS NULL", u.total, u.active, u.id); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Backfilled %d runs, %d unknown.\n", len(updates), unknown)
	return err
}

// traceParams reads the parameter counts a trace's run.start model identity reports, if any.
func traceParams(trace []byte) (total, active int64, ok bool) {
	for _, line := range strings.Split(string(trace), "\n") {
		if !strings.Contains(line, `"run.start"`) {
			continue
		}
		var v map[string]json.RawMessage
		if json.Unmarshal([]byte(line), &v) != nil || field(v, "event") != "run.start" {
			continue
		}
		var identity map[string]json.RawMessage
		if json.Unmarshal(v["model_identity"], &identity) != nil {
			return 0, 0, false
		}
		tp, ap, err := identityParams(identity)
		return tp.Int64, ap.Int64, err == nil && ap.Valid
	}
	return 0, 0, false
}

// identityParams parses the optional total_params and active_params of a model identity:
// absent, null or 0 means unknown; anything else must be a positive integer.
func identityParams(identity map[string]json.RawMessage) (total, active sql.NullInt64, err error) {
	for key, dst := range map[string]*sql.NullInt64{"total_params": &total, "active_params": &active} {
		n, present, e := optionalNonnegative(identity[key])
		if e != nil {
			return total, active, fmt.Errorf("invalid %s", key)
		}
		if present && n > 0 {
			*dst = sql.NullInt64{Int64: n, Valid: true}
		}
	}
	if active.Valid && total.Valid && active.Int64 > total.Int64 {
		return total, active, fmt.Errorf("active_params exceeds total_params")
	}
	if active.Valid && !total.Valid {
		total = active
	}
	return total, active, nil
}
