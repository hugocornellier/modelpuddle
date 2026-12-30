package main

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Peak memory is what the engine holds for a loaded model: weights, the KV cache for the
// context length it was loaded with, and runtime buffers (Ollama's GET /api/ps "size"). It
// grows with the context, so a reading counts only at the context the bench asks for, and a
// model's shown peak is the largest reading there: from rows an admin imported with
// import-peak-memory, and from the quiet bench runs (run.end engine_memory, migration 022) of
// the players on the peak memory uploader list (migration 024, admin peak-memory-uploader).
// Readings are client-reported and the shown peak only ever grows, so one wrong upload from
// anyone else would pin a wrong value; every run's reading is still stored.

// peakMeaning is the Peak memory column's tooltip.
const peakMeaning = "the most memory the loaded model held (weights, context cache and buffers), as the engine reports it at the bench context length; a machine needs some headroom above it"

// maxPeakMemory bounds a reading: no model a player can run holds 4 TB.
const maxPeakMemory = 4e12

// engineMemory is a bench run's run.end engine_memory, the CLI's largest /api/ps reading
// for the run's model.
type engineMemory struct {
	SizeBytes     int64
	SizeVRAMBytes int64
	ContextLength int64
}

// parseEngineMemory reads run.end engine_memory. It may be missing (older CLIs, or an
// engine without /api/ps); one that is present must be well formed. Other fields, such as
// quantization_level and samples, are not stored.
func parseEngineMemory(end map[string]json.RawMessage) (*engineMemory, error) {
	raw, ok := end["engine_memory"]
	if !ok || jsonNull(raw) {
		return nil, nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return nil, errors.New("bench run: run.end engine_memory must be an object")
	}
	m := &engineMemory{}
	for key, out := range map[string]*int64{"size_bytes": &m.SizeBytes, "size_vram_bytes": &m.SizeVRAMBytes, "context_length": &m.ContextLength} {
		if jsonNull(fields[key]) || json.Unmarshal(fields[key], out) != nil || *out < 0 {
			return nil, fmt.Errorf("bench run: run.end engine_memory %s must be a non-negative integer", key)
		}
	}
	if m.SizeBytes == 0 || m.SizeBytes > maxPeakMemory || m.SizeVRAMBytes > m.SizeBytes || m.ContextLength == 0 {
		return nil, errors.New("bench run: run.end engine_memory needs a size_bytes above 0 and under 4 TB, a size_vram_bytes no larger, and a context_length above 0")
	}
	return m, nil
}

// peakColumns are storeRun's peak_mem_* values: null without a reading.
func peakColumns(s score) (size, vram, context, numCtx any) {
	if s.Memory == nil {
		return nil, nil, nil, nil
	}
	if n, ok := startInt(s, "num_ctx"); ok && n > 0 {
		numCtx = n
	}
	return s.Memory.SizeBytes, s.Memory.SizeVRAMBytes, s.Memory.ContextLength, numCtx
}

// peakMemory is a model's shown peak.
type peakMemory struct {
	Bytes, VRAMBytes, Context int64
	Quant                     string
}

// Text is the board cell, "22.2 GB", and Title its tooltip, "22.2 GB at 64K context, Q4_K_M".
func (p peakMemory) Text() string {
	return fmt.Sprintf("%.1f GB", float64(p.Bytes)/1e9)
}

func (p peakMemory) Title() string {
	t := p.Text() + " at " + contextShort(p.Context) + " context"
	if p.Quant != "" {
		t += ", " + p.Quant
	}
	if p.VRAMBytes < p.Bytes {
		t += fmt.Sprintf(", %.1f GB of it in GPU memory", float64(p.VRAMBytes)/1e9)
	}
	return t
}

// ContextText is the context the peak was read at, "64K".
func (p peakMemory) ContextText() string { return contextShort(p.Context) }

// contextShort words a context length as the site does: 65536 is "64K", 16384 "16K".
func contextShort(n int64) string {
	if n >= 1024 && n%1024 == 0 {
		return fmt.Sprintf("%dK", n/1024)
	}
	return strconv.FormatInt(n, 10)
}

// peakKey is the name a reading is matched by: "qwen3" and "qwen3:latest" are one model.
func peakKey(model string) string {
	return strings.TrimSuffix(model, ":latest")
}

// benchContext is the context length peak memory is shown at: the largest num_ctx a bench
// run asks for, the newest bench harness's own or a challenge's larger context_window.
func benchContext(db *sql.DB) (int64, error) {
	n := harnessBases[newestBenchHarness()].NumCtx
	var window sql.NullInt64
	if e := db.QueryRow("SELECT MAX(context_window) FROM challenges").Scan(&window); e != nil {
		return 0, e
	}
	if window.Int64 > n {
		n = window.Int64
	}
	return n, nil
}

// peakMemories is every model's shown peak, by peakKey, with the context it is shown at. A
// run the harness ceiling holds back gives no reading until the boards count its harness.
// A reading under half the model's own file is not one either: the weights alone are larger.
// Ollama up to v0.40.26 can send that for a llama.cpp model, since it counts only the last of
// the weight buffers it loaded (ollama/ollama#20886); ops/peak-memory-from-log.py measures
// those models. Half, not all: an engine may leave parts of a file, such as vision, unloaded.
func peakMemories(db *sql.DB) (map[string]peakMemory, int64, error) {
	numCtx, e := benchContext(db)
	if e != nil {
		return nil, 0, e
	}
	peaks := map[string]peakMemory{}
	rows, e := db.Query(`SELECT r.model_name,r.peak_mem_bytes,r.peak_mem_vram_bytes,r.peak_mem_context,COALESCE(r.model_quant,'') FROM runs r WHERE r.track='benchmark' AND r.status IN ('passed','failed') AND r.machine_quiet=1 AND r.peak_mem_bytes IS NOT NULL AND r.peak_mem_num_ctx=? AND r.peak_mem_bytes*2>=COALESCE(r.model_bytes,0) AND r.user_id IN (SELECT user_id FROM peak_memory_uploaders)`+andCond(ceilingCond("r"))+`
		UNION ALL SELECT model_name,size_bytes,size_vram_bytes,context_length,quant FROM model_peak_memory WHERE num_ctx=?`, numCtx, numCtx)
	if e != nil {
		return nil, 0, e
	}
	defer rows.Close()
	for rows.Next() {
		var model string
		var p peakMemory
		if e = rows.Scan(&model, &p.Bytes, &p.VRAMBytes, &p.Context, &p.Quant); e != nil {
			return nil, 0, e
		}
		if old, ok := peaks[peakKey(model)]; !ok || p.Bytes > old.Bytes {
			peaks[peakKey(model)] = p
		}
	}
	return peaks, numCtx, rows.Err()
}

// peakRow is one line of a peak memory log: time, model, size bytes, size_vram bytes,
// context_length and quant, tab-separated, as /api/ps reported them; an optional seventh
// field is the num_ctx the model was loaded with, when the engine capped it (a model whose
// own context is shorter), and is context_length otherwise.
type peakRow struct {
	Line                        int
	At, Model, Quant            string
	Size, VRAM, Context, NumCtx int64
}

func parsePeakTSV(r io.Reader) ([]peakRow, error) {
	var out []peakRow
	s := bufio.NewScanner(r)
	for line := 1; s.Scan(); line++ {
		text := strings.TrimRight(s.Text(), "\r")
		if strings.TrimSpace(text) == "" || strings.HasPrefix(text, "#") {
			continue
		}
		f := strings.Split(text, "\t")
		if len(f) != 6 && len(f) != 7 {
			return nil, fmt.Errorf("line %d: want 6 or 7 tab-separated fields (time, model, size, size_vram, context_length, quant[, num_ctx]), got %d", line, len(f))
		}
		p := peakRow{Line: line, At: strings.TrimSpace(f[0]), Model: strings.TrimSpace(f[1]), Quant: strings.TrimSpace(f[5])}
		if p.At == "" || p.Model == "" {
			return nil, fmt.Errorf("line %d: time and model must not be empty", line)
		}
		var e error
		for i, out := range map[int]*int64{2: &p.Size, 3: &p.VRAM, 4: &p.Context} {
			if *out, e = strconv.ParseInt(strings.TrimSpace(f[i]), 10, 64); e != nil || *out < 0 {
				return nil, fmt.Errorf("line %d: field %d must be a non-negative integer", line, i+1)
			}
		}
		p.NumCtx = p.Context
		if len(f) == 7 {
			if p.NumCtx, e = strconv.ParseInt(strings.TrimSpace(f[6]), 10, 64); e != nil || p.NumCtx <= 0 {
				return nil, fmt.Errorf("line %d: num_ctx must be a positive integer", line)
			}
		}
		if p.Size == 0 || p.Size > maxPeakMemory || p.VRAM > p.Size || p.Context == 0 {
			return nil, fmt.Errorf("line %d: size must be above 0 and under 4 TB, size_vram no larger, context_length above 0", line)
		}
		out = append(out, p)
	}
	return out, s.Err()
}

// importPeakMemory loads a peak memory log: per model and num_ctx the largest reading, kept
// only when it is larger than the stored one. It previews unless yes.
func importPeakMemory(db *sql.DB, path string, yes bool, out io.Writer) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	parsed, e := parsePeakTSV(f)
	f.Close()
	if e != nil {
		return fmt.Errorf("%s: %w", path, e)
	}
	numCtx, e := benchContext(db)
	if e != nil {
		return e
	}
	type key struct {
		model  string
		numCtx int64
	}
	best := map[key]peakRow{}
	var order []key
	for _, p := range parsed {
		k := key{peakKey(p.Model), p.NumCtx}
		old, seen := best[k]
		if !seen {
			order = append(order, k)
		}
		if !seen || p.Size > old.Size {
			best[k] = p
		}
	}
	var changes []peakRow
	for _, k := range order {
		p := best[k]
		var stored sql.NullInt64
		if e = db.QueryRow("SELECT size_bytes FROM model_peak_memory WHERE model_name=? AND num_ctx=?", k.model, k.numCtx).Scan(&stored); e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		note := "new"
		switch {
		case stored.Valid && stored.Int64 >= p.Size:
			note = fmt.Sprintf("kept, stored %.1f GB is not smaller", float64(stored.Int64)/1e9)
		case stored.Valid:
			note = fmt.Sprintf("replaces %.1f GB", float64(stored.Int64)/1e9)
		}
		if k.numCtx != numCtx {
			note += fmt.Sprintf(", not shown: the bench runs at %s", contextShort(numCtx))
		}
		m := peakMemory{Bytes: p.Size, VRAMBytes: p.VRAM, Context: p.Context, Quant: p.Quant}
		if _, e = fmt.Fprintf(out, "%s: %s (line %d, %s)\n", k.model, m.Title(), p.Line, note); e != nil {
			return e
		}
		if !stored.Valid || stored.Int64 < p.Size {
			p.Model = k.model
			changes = append(changes, p)
		}
	}
	if !yes {
		_, e = fmt.Fprintf(out, "Dry run: %d readings would be stored, from %d lines.\n", len(changes), len(parsed))
		return e
	}
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	at := now()
	for _, p := range changes {
		if _, e = tx.Exec("INSERT INTO model_peak_memory(model_name,num_ctx,size_bytes,size_vram_bytes,context_length,quant,measured_at,imported_at) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(model_name,num_ctx) DO UPDATE SET size_bytes=excluded.size_bytes,size_vram_bytes=excluded.size_vram_bytes,context_length=excluded.context_length,quant=excluded.quant,measured_at=excluded.measured_at,imported_at=excluded.imported_at WHERE excluded.size_bytes>model_peak_memory.size_bytes", p.Model, p.NumCtx, p.Size, p.VRAM, p.Context, p.Quant, p.At, at); e != nil {
			return e
		}
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	_, e = fmt.Fprintf(out, "Stored %d readings, from %d lines.\n", len(changes), len(parsed))
	return e
}

// peakMemoryUploader lists, adds or removes a player on the peak memory uploader list. Adding
// or removing previews unless yes.
func peakMemoryUploader(db *sql.DB, action, name string, yes bool, out io.Writer) error {
	if action == "list" {
		rows, e := db.Query("SELECT u.name FROM peak_memory_uploaders p JOIN users u ON u.id=p.user_id ORDER BY u.name COLLATE NOCASE")
		if e != nil {
			return e
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			var player string
			if e = rows.Scan(&player); e != nil {
				return e
			}
			if _, e = fmt.Fprintln(out, player); e != nil {
				return e
			}
			n++
		}
		if e = rows.Err(); e != nil {
			return e
		}
		_, e = fmt.Fprintf(out, "%d peak memory uploaders.\n", n)
		return e
	}
	var id, player string
	var listed bool
	e := db.QueryRow("SELECT id,name,EXISTS(SELECT 1 FROM peak_memory_uploaders WHERE user_id=users.id) FROM users WHERE name=? COLLATE NOCASE", name).Scan(&id, &player, &listed)
	if errors.Is(e, sql.ErrNoRows) {
		return fmt.Errorf("user not found: %s", name)
	}
	if e != nil {
		return e
	}
	numCtx, e := benchContext(db)
	if e != nil {
		return e
	}
	var readings int
	if e = db.QueryRow("SELECT count(*) FROM runs WHERE user_id=? AND track='benchmark' AND status IN ('passed','failed') AND machine_quiet=1 AND peak_mem_bytes IS NOT NULL AND peak_mem_num_ctx=?", id, numCtx).Scan(&readings); e != nil {
		return e
	}
	if _, e = fmt.Fprintf(out, "Player: %s (%d quiet bench runs with a peak memory reading at %s)\n", player, readings, contextShort(numCtx)); e != nil {
		return e
	}
	change := "added to the list"
	if action == "remove" {
		change = "removed from the list"
	}
	if listed == (action == "add") {
		where := "not on the list"
		if listed {
			where = "on the list"
		}
		_, e = fmt.Fprintf(out, "Nothing to do: %s is %s.\n", player, where)
		return e
	}
	if !yes {
		_, e = fmt.Fprintf(out, "Dry run: %s would be %s.\n", player, change)
		return e
	}
	if action == "add" {
		_, e = db.Exec("INSERT INTO peak_memory_uploaders(user_id,added_at) VALUES(?,?)", id, now())
	} else {
		_, e = db.Exec("DELETE FROM peak_memory_uploaders WHERE user_id=?", id)
	}
	if e != nil {
		return e
	}
	_, e = fmt.Fprintf(out, "%s %s.\n", player, change)
	return e
}
