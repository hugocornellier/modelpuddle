package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withMemory is quietMachine plus run.end engine_memory.
func withMemory(quiet bool, memory any) map[string]any {
	fields := quietMachine(quiet)
	fields["engine_memory"] = memory
	return fields
}

func ornithMemory(size, vram, context int64) map[string]any {
	return map[string]any{"size_bytes": size, "size_vram_bytes": vram, "context_length": context, "quantization_level": "Q4_K_M", "samples": 12}
}

// addPeakUploader puts a player on the peak memory uploader list.
func addPeakUploader(t *testing.T, db *sql.DB, name string) {
	t.Helper()
	if e := peakMemoryUploader(db, "add", name, true, io.Discard); e != nil {
		t.Fatal(e)
	}
}

// A bench run's engine_memory is stored with the num_ctx it asked for, and a model's peak is
// the largest quiet reading at the bench context (abc-001's 64K here) from a listed uploader:
// busy runs and runs at another context (abc-002's 16k) are left out, and a model without one
// shows n/a.
func TestPeakMemoryFromBenchRuns(t *testing.T) {
	env := newBenchEnv(t)
	addPeakUploader(t, env.db, "Alice")
	patch := []byte(fixPatch)
	if n, e := benchContext(env.db); e != nil || n != 65536 {
		t.Fatalf("bench context %d %v, want 65536", n, e)
	}
	small := env.bench(env.alice, benchOpts{model: "ornith:35b", patch: patch, endFields: withMemory(true, ornithMemory(21000000000, 21000000000, 65536))})
	env.bench(env.alice, benchOpts{model: "ornith:35b", patch: patch, endFields: withMemory(true, ornithMemory(22247123189, 20100000000, 65536))})
	env.bench(env.alice, benchOpts{model: "ornith:35b", patch: patch, endFields: withMemory(false, ornithMemory(30000000000, 30000000000, 65536))})
	env.bench(env.alice, benchOpts{challenge: "abc-002", model: "ornith:35b", patch: patch, endFields: withMemory(true, ornithMemory(40000000000, 40000000000, 16384))})
	env.bench(env.alice, benchOpts{model: "plain:7b", patch: patch, endFields: quietMachine(true)})
	var size, vram, context, numCtx sql.NullInt64
	if e := env.db.QueryRow("SELECT peak_mem_bytes,peak_mem_vram_bytes,peak_mem_context,peak_mem_num_ctx FROM runs WHERE id=?", small).Scan(&size, &vram, &context, &numCtx); e != nil || size.Int64 != 21000000000 || vram.Int64 != 21000000000 || context.Int64 != 65536 || numCtx.Int64 != 65536 {
		t.Fatalf("stored: %v %v %v %v %v", size, vram, context, numCtx, e)
	}
	var stored int
	if e := env.db.QueryRow("SELECT count(*) FROM runs WHERE model_name='plain:7b' AND peak_mem_bytes IS NULL AND peak_mem_num_ctx IS NULL").Scan(&stored); e != nil || stored != 1 {
		t.Fatalf("a run without engine_memory must store nulls: %d %v", stored, e)
	}
	peaks, _, e := peakMemories(env.db)
	if e != nil {
		t.Fatal(e)
	}
	if p := peaks["ornith:35b"]; p.Bytes != 22247123189 || p.VRAMBytes != 20100000000 || p.Context != 65536 || p.Quant != "Q4_K_M" {
		t.Fatalf("peak: %+v", p)
	}
	if _, ok := peaks["plain:7b"]; ok {
		t.Fatal("plain:7b has no reading")
	}
	// The overall board (home, profiles) shows the number alone; the benchmark boards add the
	// context it was read at.
	cell := ` title="22.2 GB at 64K context, Q4_K_M, 20.1 GB of it in GPU memory">22.2 GB</span><small>at 64K context</small></td>`
	overallCell := ` title="22.2 GB at 64K context, Q4_K_M, 20.1 GB of it in GPU memory">22.2 GB</span></td>`
	unknown := `<td class="mono"><a href="/about#peak-memory" target="_top" title="peak memory not measured yet for this model; it is never estimated">n/a</a></td>`
	for _, path := range []string{"/", "/bench", "/c/abc-001?preset=minimal", "/leaderboard"} {
		page := env.get(path)
		want := cell
		if path == "/" || path == "/leaderboard" {
			want = overallCell
		}
		if !strings.Contains(page, want) || !strings.Contains(page, unknown) {
			t.Errorf("%s: peak memory cells missing", path)
		}
		if big := strings.Contains(page, `<span class="token-value" title="22.2 GB`); big != (path == "/" || path == "/leaderboard") {
			t.Errorf("%s: peak memory styled like the other overall values: %v", path, big)
		}
	}
	if page := env.get("/"); !strings.Contains(page, "<p>Peak memory n/a: not measured yet for this model. It is never estimated, and the model's efficiency leaves it out.</p>") {
		t.Error("home: no n/a footnote")
	}
	// The profile's overview has no Peak memory card (Hugo, 2026-12-13): its board row has the reading.
	for _, path := range []string{"/model/ornith:35b", "/model/plain:7b"} {
		if page := env.get(path); strings.Contains(page, `<dt><a href="/about#peak-memory">Peak memory</a></dt>`) || strings.Contains(page, "leave some headroom above it") || strings.Contains(page, "never estimated</dd>") {
			t.Errorf("%s: the overview still has a Peak memory card", path)
		}
	}
	if page := env.get("/about"); !strings.Contains(page, `<div id="peak-memory"><dt>Peak memory</dt>`) || !strings.Contains(page, "larger than the model's file size") {
		t.Error("/about: no peak memory entry")
	}
}

// A malformed engine_memory refuses the upload; a missing or null one is fine.
func TestEngineMemoryValidation(t *testing.T) {
	env := newBenchEnv(t)
	patch := []byte(fixPatch)
	for _, tc := range []struct {
		name   string
		memory any
		want   string
	}{
		{"not an object", "22 GB", "engine_memory must be an object"},
		{"size missing", map[string]any{"size_vram_bytes": 1, "context_length": 4096}, "engine_memory size_bytes must be a non-negative integer"},
		{"size a float", ornithMemory(0, 0, 4096), "needs a size_bytes above 0"},
		{"size fractional", map[string]any{"size_bytes": 1.5, "size_vram_bytes": 1, "context_length": 4096}, "engine_memory size_bytes must be a non-negative integer"},
		{"vram above size", ornithMemory(10, 11, 4096), "a size_vram_bytes no larger"},
		{"negative vram", ornithMemory(10, -1, 4096), "engine_memory size_vram_bytes must be a non-negative integer"},
		{"context null", map[string]any{"size_bytes": 10, "size_vram_bytes": 10, "context_length": nil}, "engine_memory context_length must be a non-negative integer"},
		{"context zero", ornithMemory(10, 10, 0), "a context_length above 0"},
		{"over 4 TB", ornithMemory(5e12, 0, 4096), "under 4 TB"},
	} {
		status, v := env.post(env.alice, "abc-001", benchTrace(benchOpts{patch: patch, endFields: map[string]any{"engine_memory": tc.memory}}), patch, "bench", "1")
		failure, _ := v["error"].(map[string]any)
		message, _ := failure["message"].(string)
		if status != 400 || !strings.Contains(message, tc.want) {
			t.Errorf("%s: %d %v, want a message with %q", tc.name, status, v, tc.want)
		}
	}
	for _, fields := range []map[string]any{{"engine_memory": nil}, {}} {
		if status, v := env.post(env.alice, "abc-001", benchTrace(benchOpts{patch: patch, endFields: fields}), patch, "bench", "1"); status != 202 {
			t.Errorf("%v: %d %v", fields, status, v)
		}
	}
}

// Readings are client-reported and the shown peak only grows, so only listed uploaders' runs
// count: an unlisted player's larger quiet reading is stored but not shown, until an admin
// adds that player; removing the player takes it off again. Imported rows always count.
// A reading under half the model's file is never shown (Ollama's undercount, about 0.5 GB for a
// 34 GB model), while one a little under the file is, and an imported reading always is.
func TestPeakMemoryImpossibleReading(t *testing.T) {
	env := newBenchEnv(t)
	addPeakUploader(t, env.db, "Alice")
	patch := []byte(fixPatch)
	for _, m := range []struct {
		model      string
		size, file int64
	}{{"split:95b", 475392900, 34087000000}, {"under:7b", 4999999999, 10000000000}, {"half:7b", 5000000000, 10000000000}, {"partial:35b", 32900000000, 36700000000}, {"nofile:7b", 475392900, 0}} {
		id := env.bench(env.alice, benchOpts{model: m.model, patch: patch, endFields: withMemory(true, ornithMemory(m.size, m.size, 65536))})
		var file any
		if m.file > 0 {
			file = m.file
		}
		if _, e := env.db.Exec("UPDATE runs SET model_bytes=? WHERE id=?", file, id); e != nil {
			t.Fatal(e)
		}
	}
	peaks, _, e := peakMemories(env.db)
	if e != nil {
		t.Fatal(e)
	}
	for model, want := range map[string]int64{"split:95b": 0, "under:7b": 0, "half:7b": 5000000000, "partial:35b": 32900000000, "nofile:7b": 475392900} {
		if got := peaks[model].Bytes; got != want {
			t.Errorf("%s: peak %d, want %d", model, got, want)
		}
	}
	path := filepath.Join(t.TempDir(), "peak.tsv")
	if e = os.WriteFile(path, []byte("2026-12-30 14:53:10\tsplit:95b\t33433269018\t33433269018\t65536\tIQ2_S\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = importPeakMemory(env.db, path, true, io.Discard); e != nil {
		t.Fatal(e)
	}
	if peaks, _, e = peakMemories(env.db); e != nil || peaks["split:95b"].Bytes != 33433269018 {
		t.Fatalf("imported: %+v %v", peaks["split:95b"], e)
	}
}

func TestPeakMemoryTrustedUploaders(t *testing.T) {
	env := newBenchEnv(t)
	patch := []byte(fixPatch)
	env.bench(env.alice, benchOpts{model: "ornith:35b", patch: patch, endFields: withMemory(true, ornithMemory(22000000000, 22000000000, 65536))})
	wrong := env.bench(env.bob, benchOpts{model: "ornith:35b", patch: patch, endFields: withMemory(true, ornithMemory(90000000000, 90000000000, 65536))})
	env.bench(env.bob, benchOpts{model: "bobonly:7b", patch: patch, endFields: withMemory(true, ornithMemory(5000000000, 5000000000, 65536))})
	var stored int64
	if e := env.db.QueryRow("SELECT peak_mem_bytes FROM runs WHERE id=?", wrong).Scan(&stored); e != nil || stored != 90000000000 {
		t.Fatalf("an unlisted player's reading must still be stored: %d %v", stored, e)
	}
	shown := func() map[string]peakMemory {
		t.Helper()
		peaks, _, e := peakMemories(env.db)
		if e != nil {
			t.Fatal(e)
		}
		return peaks
	}
	if peaks := shown(); len(peaks) != 0 {
		t.Fatalf("nobody is listed, so no run reading is shown: %+v", peaks)
	}
	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if e := peakMemoryUploader(env.db, args[0], args[1], len(args) == 3, &out); e != nil {
			t.Fatal(e)
		}
		return out.String()
	}
	if out := run("add", "alice"); !strings.Contains(out, "Player: Alice (1 quiet bench runs with a peak memory reading at 64K)") || !strings.Contains(out, "Dry run: Alice would be added to the list.") {
		t.Fatalf("dry run: %s", out)
	}
	if peaks := shown(); len(peaks) != 0 {
		t.Fatal("a dry run must not add the player")
	}
	if out := run("add", "Alice", "--yes"); !strings.Contains(out, "Alice added to the list.") {
		t.Fatalf("add: %s", out)
	}
	if out := run("add", "Alice", "--yes"); !strings.Contains(out, "Nothing to do: Alice is on the list.") {
		t.Fatalf("add twice: %s", out)
	}
	peaks := shown()
	if p := peaks["ornith:35b"]; p.Bytes != 22000000000 {
		t.Fatalf("Bob's 90 GB reading must not count: %+v", p)
	}
	if _, ok := peaks["bobonly:7b"]; ok {
		t.Fatal("bobonly:7b has only Bob's reading")
	}
	cell := ` title="22.0 GB at 64K context, Q4_K_M">22.0 GB</span>`
	for _, path := range []string{"/", "/bench", "/leaderboard"} {
		if page := env.get(path); !strings.Contains(page, cell) || strings.Contains(page, "90.0 GB") {
			t.Errorf("%s: shows an unlisted player's reading", path)
		}
	}
	if page := env.get("/about"); !strings.Contains(page, "quiet runs uploaded by the bench Mac's account and readings we measured and imported") {
		t.Error("/about does not say where peak memory comes from")
	}
	path := filepath.Join(t.TempDir(), "peak.tsv")
	if e := os.WriteFile(path, []byte("2026-11-28 09:00:00\tbobonly:7b\t6000000000\t6000000000\t65536\tQ4_K_M\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := importPeakMemory(env.db, path, true, io.Discard); e != nil {
		t.Fatal(e)
	}
	if p := shown()["bobonly:7b"]; p.Bytes != 6000000000 {
		t.Fatalf("an imported row always counts: %+v", p)
	}
	run("add", "Bob", "--yes")
	if p := shown()["ornith:35b"]; p.Bytes != 90000000000 {
		t.Fatalf("once Bob is listed his reading counts: %+v", p)
	}
	var list bytes.Buffer
	if e := adminCommand(t.Context(), env.c, env.db, []string{"admin", "peak-memory-uploader", "list"}); e != nil {
		t.Fatal(e)
	}
	if e := peakMemoryUploader(env.db, "list", "", false, &list); e != nil || list.String() != "Alice\nBob\n2 peak memory uploaders.\n" {
		t.Fatalf("list: %q %v", list.String(), e)
	}
	if out := run("remove", "Bob"); !strings.Contains(out, "Dry run: Bob would be removed from the list.") {
		t.Fatalf("remove dry run: %s", out)
	}
	if out := run("remove", "Bob", "--yes"); !strings.Contains(out, "Bob removed from the list.") {
		t.Fatalf("remove: %s", out)
	}
	if out := run("remove", "Bob", "--yes"); !strings.Contains(out, "Nothing to do: Bob is not on the list.") {
		t.Fatalf("remove twice: %s", out)
	}
	if p := shown()["ornith:35b"]; p.Bytes != 22000000000 {
		t.Fatalf("after removing Bob: %+v", p)
	}
	if e := peakMemoryUploader(env.db, "add", "nobody", true, io.Discard); e == nil || !strings.Contains(e.Error(), "user not found: nobody") {
		t.Fatalf("unknown player: %v", e)
	}
	for _, args := range [][]string{{"admin", "peak-memory-uploader"}, {"admin", "peak-memory-uploader", "add"}, {"admin", "peak-memory-uploader", "add", "Bob", "--no"}, {"admin", "peak-memory-uploader", "drop", "Bob"}, {"admin", "peak-memory-uploader", "list", "Bob"}} {
		if e := adminCommand(t.Context(), env.c, env.db, args); e == nil || !strings.Contains(e.Error(), "usage: admin peak-memory-uploader list | admin peak-memory-uploader add|remove <name> [--yes]") {
			t.Errorf("%v: %v", args, e)
		}
	}
}

func TestParsePeakTSV(t *testing.T) {
	rows, e := parsePeakTSV(strings.NewReader("# time\tmodel\n2026-11-28 08:51:29\tornith:35b\t22247123189\t22247123189\t65536\tQ4_K_M\n\n2026-11-28 09:00:00\tshort:7b\t5000000000\t5000000000\t32768\tQ8_0\t65536\r\n"))
	if e != nil || len(rows) != 2 {
		t.Fatalf("%+v %v", rows, e)
	}
	if r := rows[0]; r.Line != 2 || r.Model != "ornith:35b" || r.Size != 22247123189 || r.VRAM != 22247123189 || r.Context != 65536 || r.NumCtx != 65536 || r.Quant != "Q4_K_M" || r.At != "2026-11-28 08:51:29" {
		t.Fatalf("row 1: %+v", r)
	}
	if r := rows[1]; r.Context != 32768 || r.NumCtx != 65536 {
		t.Fatalf("row 2 (engine capped the context): %+v", r)
	}
	for text, want := range map[string]string{
		"t\tm\t1\t1\t1\n":                    "want 6 or 7",
		"t\tm\tbig\t1\t1\tQ4\n":              "field 3",
		"t\tm\t10\t11\t1\tQ4\n":              "size_vram no larger",
		"t\tm\t10\t10\t0\tQ4\n":              "context_length above 0",
		"t\tm\t10\t10\t4096\tQ4\t0\n":        "num_ctx must be a positive integer",
		"\tm\t10\t10\t4096\tQ4\n":            "time and model",
		"t\tm\t5000000000000\t1\t4096\tQ4\n": "under 4 TB",
	} {
		if _, e := parsePeakTSV(strings.NewReader(text)); e == nil || !strings.Contains(e.Error(), want) {
			t.Errorf("%q: %v, want %q", text, e, want)
		}
	}
}

// import-peak-memory previews by default, stores the largest reading per model and num_ctx
// with --yes, never lowers a stored one, and the boards show imported rows at the bench
// context like run readings.
func TestImportPeakMemory(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "ornith:35b", patch: []byte(fixPatch), endFields: quietMachine(true)})
	path := filepath.Join(t.TempDir(), "peak.tsv")
	write := func(text string) {
		if e := os.WriteFile(path, []byte(text), 0600); e != nil {
			t.Fatal(e)
		}
	}
	write("2026-11-28 08:51:29\tornith:35b\t22000000000\t22000000000\t65536\tQ4_K_M\n2026-11-28 08:59:00\tornith:35b\t22247123189\t22247123189\t65536\tQ4_K_M\n2026-11-28 09:10:00\tornith:35b:latest\t9000000000\t9000000000\t16384\tQ4_K_M\n")
	var out bytes.Buffer
	if e := importPeakMemory(env.db, path, false, &out); e != nil {
		t.Fatal(e)
	}
	count := func() int {
		var n int
		if e := env.db.QueryRow("SELECT count(*) FROM model_peak_memory").Scan(&n); e != nil {
			t.Fatal(e)
		}
		return n
	}
	if count() != 0 || !strings.Contains(out.String(), "ornith:35b: 22.2 GB at 64K context, Q4_K_M (line 2, new)") || !strings.Contains(out.String(), "not shown: the bench runs at 64K") || !strings.Contains(out.String(), "Dry run: 2 readings would be stored, from 3 lines.") {
		t.Fatalf("dry run: %d rows, %s", count(), out.String())
	}
	if !strings.Contains(env.get("/"), `<a href="/about#peak-memory" target="_top" title="peak memory not measured yet for this model; it is never estimated">n/a</a>`) {
		t.Error("before the import the board must show n/a")
	}
	out.Reset()
	if e := importPeakMemory(env.db, path, true, &out); e != nil || count() != 2 || !strings.Contains(out.String(), "Stored 2 readings, from 3 lines.") {
		t.Fatalf("import: %d rows, %v, %s", count(), e, out.String())
	}
	cell := ` title="22.2 GB at 64K context, Q4_K_M">22.2 GB</span>`
	for _, path := range []string{"/", "/bench", "/leaderboard"} {
		if !strings.Contains(env.get(path), cell) {
			t.Errorf("%s: imported peak not shown", path)
		}
	}
	write("2026-11-29 10:00:00\tornith:35b\t21000000000\t21000000000\t65536\tQ4_K_M\n")
	out.Reset()
	if e := importPeakMemory(env.db, path, true, &out); e != nil || !strings.Contains(out.String(), "kept, stored 22.2 GB is not smaller") || !strings.Contains(out.String(), "Stored 0 readings") {
		t.Fatalf("smaller reading: %v %s", e, out.String())
	}
	write("2026-11-29 10:00:00\tornith:35b\t23000000000\t23000000000\t65536\tQ4_K_M\n")
	out.Reset()
	var size int64
	if e := importPeakMemory(env.db, path, true, &out); e != nil || !strings.Contains(out.String(), "replaces 22.2 GB") {
		t.Fatalf("larger reading: %v %s", e, out.String())
	}
	if e := env.db.QueryRow("SELECT size_bytes FROM model_peak_memory WHERE model_name='ornith:35b' AND num_ctx=65536").Scan(&size); e != nil || size != 23000000000 {
		t.Fatalf("stored %d %v", size, e)
	}
	write("bad line\n")
	if e := importPeakMemory(env.db, path, true, &out); e == nil || !strings.Contains(e.Error(), "line 1") {
		t.Fatalf("bad file: %v", e)
	}
	if e := adminCommand(t.Context(), env.c, env.db, []string{"admin", "import-peak-memory"}); e == nil || !strings.Contains(e.Error(), "usage: admin import-peak-memory <peak.tsv> [--yes]") {
		t.Fatalf("usage: %v", e)
	}
}

// The CLI's run.end engine_memory, as cli/internal/bench.EngineMemory marshals it.
func TestEngineMemoryMatchesCLIShape(t *testing.T) {
	var end map[string]json.RawMessage
	if e := json.Unmarshal([]byte(`{"engine_memory":{"size_bytes":22247123189,"size_vram_bytes":22247123189,"context_length":65536,"quantization_level":"Q4_K_M","samples":40}}`), &end); e != nil {
		t.Fatal(e)
	}
	m, e := parseEngineMemory(end)
	if e != nil || m == nil || *m != (engineMemory{22247123189, 22247123189, 65536}) {
		t.Fatalf("%+v %v", m, e)
	}
}
