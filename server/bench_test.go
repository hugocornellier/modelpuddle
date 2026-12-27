package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

var minimalPrompt = benchHarnesses["0.2.0-dev"].Presets["minimal"]
var guidedPrompt = benchHarnesses["0.2.0-dev"].Presets["guided"]
var benchNudge = benchHarnesses["0.2.0-dev"].Nudge

type benchEnv struct {
	t          *testing.T
	c          config
	db         *sql.DB
	srv        *httptest.Server
	g          *grader
	alice, bob string
}

// newBenchEnv publishes abc-001 (64K context window, 60 requests per turn) and abc-002
// (harness defaults), with a fake grader: fixPatch passes, almostPatch fails.
func newBenchEnv(t *testing.T) *benchEnv {
	t.Helper()
	return newBenchEnvWith(t, nil)
}

// newBenchEnvWith is newBenchEnv with extra files (path: content) in abc-001 as published.
func newBenchEnvWith(t *testing.T, extra map[string]string) *benchEnv {
	t.Helper()
	c := config{env: "dev", baseURL: "http://example.test", dataDir: t.TempDir()}
	db, e := openDB(c.dataDir)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	builder := func(context.Context, string, string, string) error { return nil }
	for _, id := range []string{"abc-001", "abc-002"} {
		source := fixtureChallenge(t)
		yaml := "id: " + id + "\ntitle: Fix it " + id + "\ndifficulty: easy\ndescription: description.md\nnode_version: 22.20.0\nallowed_paths: [src/]\nfeatured_model: qwen3:4b-instruct\nharness_version: 0.1.0-dev\n"
		if id == "abc-001" {
			yaml += "context_window: 65536\nmax_requests_per_turn: 60\n"
			for name, content := range extra {
				if e = os.WriteFile(filepath.Join(source, name), []byte(content), 0600); e != nil {
					t.Fatal(e)
				}
			}
		}
		if e = os.WriteFile(filepath.Join(source, "challenge.yaml"), []byte(yaml), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e = publishChallenge(context.Background(), c, db, source, builder); e != nil {
			t.Fatal(e)
		}
	}
	g := &grader{c: c, db: db}
	g.grade = func(_ context.Context, _, _ string, patch []byte) (gradingResult, error) {
		if string(patch) == fixPatch {
			return gradingResult{3, 3, 6, 6, 0}, nil
		}
		return gradingResult{3, 3, 5, 6, 0}, nil
	}
	env := &benchEnv{t: t, c: c, db: db, g: g}
	for _, name := range []string{"alice", "bob"} {
		uid := hash("dev:" + name)
		if _, e = db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES(?,?,?,?,?)", uid, "dev:"+name, name+"@secret.test", strings.ToUpper(name[:1])+name[1:], now()); e != nil {
			t.Fatal(e)
		}
		token := "pud_" + strings.Repeat(name[:1], 43)
		if _, e = db.Exec("INSERT INTO cli_tokens(token_hash,user_id,label,created_at) VALUES(?,?,?,?)", hash(token), uid, "test", now()); e != nil {
			t.Fatal(e)
		}
	}
	env.alice, env.bob = "pud_"+strings.Repeat("a", 43), "pud_"+strings.Repeat("b", 43)
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}, commands: &denyingRunner{}}
	env.srv = httptest.NewServer(a.routes())
	t.Cleanup(env.srv.Close)
	return env
}

type benchOpts struct {
	challenge, model, digest, quant, preset, text, reason string
	patch                                                 []byte
	tokens, ms                                            int
	start                                                 map[string]any // run.start overrides (nil value deletes the key)
	end                                                   map[string]any // run.end totals overrides
	harness                                               string         // bench harness; default 0.2.0-dev
	opening                                               *string        // harness.msg preset text; default: the preset text
	nudges                                                []string       // harness.msg nudge texts after the preset
	human                                                 []string       // user.msg texts (a bench run has none)
	think                                                 bool
	seed                                                  int64            // 0: a seed no other run in this test binary uses
	early                                                 []map[string]any // events between run.start and the preset
	late                                                  []map[string]any // events just before run.end
	endFields                                             map[string]any   // run.end top-level fields (machine, quiet_gate)
}

// nextSeed gives each bench run its own seed: the server takes each seed once per model and prompt.
var nextSeed atomic.Int64

func benchTrace(o benchOpts) []byte {
	if o.challenge == "" {
		o.challenge = "abc-001"
	}
	if o.model == "" {
		o.model = "qwen3:8b"
	}
	if o.digest == "" {
		o.digest = "sha256:" + strings.Repeat("8", 64)
	}
	if o.quant == "" {
		o.quant = "Q4_K_M"
	}
	if o.preset == "" {
		o.preset = "minimal"
	}
	if o.text == "" {
		o.text = minimalPrompt
	}
	if o.reason == "" {
		o.reason = "done"
	}
	if o.tokens == 0 {
		o.tokens = 1000
	}
	if o.ms == 0 {
		o.ms = 2000
	}
	if o.harness == "" {
		o.harness = "0.2.0-dev"
	}
	if o.seed == 0 {
		o.seed = 1000 + nextSeed.Add(1)
	}
	opening := o.text
	if o.opening != nil {
		opening = *o.opening
	}
	numCtx, maxRequests, maxTotal := 65536, 60, 1600000
	if o.challenge != "abc-001" { // abc-002 and abc-003 keep the harness's own settings
		numCtx, maxRequests, maxTotal = 16384, 25, 400000
	}
	textHash := sha256.Sum256([]byte(o.text))
	patchHash := sha256.Sum256(o.patch)
	start := map[string]any{"event": "run.start", "challenge_id": o.challenge, "harness_version": o.harness, "challenge_harness_version": "0.1.0-dev", "bench_rules": map[string]any{"nudge": benchNudge, "max_nudges": 3, "run_timeout_seconds": 900, "request_timeout_seconds": 600}, "model_identity": map[string]any{"name": o.model, "quantization_level": o.quant, "digest": o.digest}, "bench": true, "preset": map[string]any{"id": o.preset, "prompt_sha256": hex.EncodeToString(textHash[:]), "text": o.text}, "seed": o.seed, "sampler": map[string]any{"seed": o.seed, "temperature": 0.6, "top_k": 20}, "sampler_source": "model-defaults", "engine_version": "0.40.0", "cli_version": "0.5.0", "num_ctx": numCtx, "num_predict": 2048, "think": o.think, "think_setting": "auto", "caps": map[string]any{"max_turns": 30, "max_model_requests_per_turn": maxRequests, "max_total_tokens": maxTotal, "command_timeout_seconds": 120}, "hardware": map[string]any{"chip": "Apple M4 Max", "memory_bytes": 48 * 1024 * 1024 * 1024}}
	for k, v := range o.start {
		if v == nil {
			delete(start, k)
		} else {
			start[k] = v
		}
	}
	totals := map[string]any{"prompt_tokens": o.tokens - 100, "completion_tokens": 100, "total_tokens": o.tokens, "human_turns": 0, "inference_ms": o.ms}
	for k, v := range o.end {
		totals[k] = v
	}
	lines := []any{map[string]any{"event": "schema", "version": 1}, start}
	for _, e := range o.early {
		lines = append(lines, e)
	}
	lines = append(lines, map[string]any{"event": "harness.msg", "kind": "preset", "text": opening, "turn": 1})
	for i, m := range o.nudges {
		lines = append(lines, map[string]any{"event": "harness.msg", "kind": "nudge", "text": m, "turn": i + 2})
	}
	for _, m := range o.human {
		lines = append(lines, map[string]any{"event": "user.msg", "text": m})
	}
	lines = append(lines, map[string]any{"event": "llm.response", "text": "Done.", "prompt_eval_count": o.tokens - 100, "eval_count": 100, "prompt_eval_duration_ms": o.ms / 2, "eval_duration_ms": o.ms - o.ms/2})
	for _, e := range o.late {
		lines = append(lines, e)
	}
	end := map[string]any{"event": "run.end", "reason": o.reason, "totals": totals, "final_patch_sha256": hex.EncodeToString(patchHash[:])}
	for k, v := range o.endFields {
		end[k] = v
	}
	lines = append(lines, end)
	var out bytes.Buffer
	for _, line := range lines {
		b, _ := json.Marshal(line)
		out.Write(b)
		out.WriteByte('\n')
	}
	return out.Bytes()
}

// post uploads a run; fields are extra multipart fields such as bench=1.
func (env *benchEnv) post(token, id string, trace, patch []byte, fields ...string) (int, map[string]any) {
	env.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("challenge_id", id)
	for i := 0; i+1 < len(fields); i += 2 {
		mw.WriteField(fields[i], fields[i+1])
	}
	f, _ := mw.CreateFormFile("trace.jsonl", "trace.jsonl")
	f.Write(trace)
	f, _ = mw.CreateFormFile("final.patch", "final.patch")
	f.Write(patch)
	mw.Close()
	req, _ := http.NewRequest("POST", env.srv.URL+"/api/runs", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	res, e := http.DefaultClient.Do(req)
	if e != nil {
		env.t.Fatal(e)
	}
	defer res.Body.Close()
	var v map[string]any
	json.NewDecoder(res.Body).Decode(&v)
	return res.StatusCode, v
}

// bench uploads a bench run that must be accepted, grades the queue, and returns the run ID.
func (env *benchEnv) bench(token string, o benchOpts) string {
	env.t.Helper()
	if o.challenge == "" {
		o.challenge = "abc-001"
	}
	status, v := env.post(token, o.challenge, benchTrace(o), o.patch, "bench", "1")
	if status != 202 || v["track"] != "benchmark" {
		env.t.Fatalf("bench upload: %d %v", status, v)
	}
	for {
		done, e := env.g.processNext(context.Background())
		if e != nil {
			env.t.Fatal(e)
		}
		if !done {
			break
		}
	}
	return v["run_id"].(string)
}

// freestyle stores a freestyle run the way admin demo-submit does (HTTP uploads are refused),
// grades the queue, and returns the run ID. name is "alice" or "bob".
func (env *benchEnv) freestyle(name string, patch []byte, tokens int, model string) string {
	env.t.Helper()
	id, e := submitValidated(env.c, env.db, hash("dev:"+name), "abc-001", "informed", makeTrace("abc-001", patch, tokens, 1, model), patch)
	if e != nil {
		env.t.Fatalf("freestyle run: %v", e)
	}
	return id
}

func (env *benchEnv) get(path string) string {
	env.t.Helper()
	res, e := http.Get(env.srv.URL + path)
	if e != nil {
		env.t.Fatal(e)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		env.t.Fatalf("%s: %d %s", path, res.StatusCode, b)
	}
	return string(b)
}

type parsedRow struct {
	rank, model, digest, score, rate, compute, coverage, time, quiet, hardware, sampler, samplerTitle string
}

var benchRowPattern = regexp.MustCompile(`<tr(?: class="[^"]*")?><td>(<span class="place(?: tie-place)?" title="[^"]*">=?\d+</span>|<span class="muted" title="[^"]*">prov\.</span>)</td><td class="model-name"><span class="model-line">` + badgeAny + `<a class="model-link" href="/model/[^"]+" title="digest ([^"]*)"><span>([^<]+)</span></a></span>(?: <span class="tag thinking">thinking</span>)?(?:<span class="token-split mono score-secondary" title="[^"]*">[^<]*</span>)?(?:<span class="token-split mono score-secondary sampler-marker" title="([^"]*)">([^<]*)</span>)?(?:<small class="stage effort-level">[^<]*</small>)?(?:<small class="provisional">(?:[^<]|<span class="cid">[^<]*</span>)*</small>)?(?:<small class="row-coverage">([^<]*)</small>)?</td><td><span class="token-value mono">([^<]+)</span></td><td><span class="token-value mono">([^<]+)</span>.*?</td><td class="mono">(?:<span title="[^"]*">)?([^<]*)(?:</span><small title="[^"]*">avg per solve</small>)?(?:<small>(\d+) quiet solves?</small>)?(?:<small class="board-place" title="[^"]*">speed rating \d+</small>)?</td><td class="mono">(?:<span(?: class="muted")? title="[^"]*">)?([^<]+)(?:</span>)?(?:<small(?: title="[^"]*")?>(?:avg )?per solve</small>)?(?:<small class="(?:board-place|size-unknown)" title="[^"]*">(?:compute rating \d+|no compute rating)</small>)?</td><td class="mono">(?:<span title="[^"]*">[^<]*</span><small>at [^<]*</small>|<a href="/about#peak-memory" target="_top" title="[^"]*">n/a</a>)</td><td class="quant mono">[^<]*</td>(?:<td class="hardware-cell"[^>]*>([^<]*)</td>)?`)

// benchRows reads the Benchmark table's rows in rank order.
func benchRows(t *testing.T, page string) []parsedRow {
	t.Helper()
	start := strings.Index(page, `aria-label="Benchmark"`)
	if start < 0 && strings.Contains(page, `<p class="empty-state">No runs with the guided prompt yet.`) {
		return nil
	}
	if start < 0 {
		t.Fatalf("no Benchmark table: %s", page)
	}
	page = page[start:]
	page = page[:strings.Index(page, "</table>")]
	var rows []parsedRow
	for _, m := range benchRowPattern.FindAllStringSubmatch(page, -1) {
		rows = append(rows, parsedRow{rank: m[1], model: m[3], digest: m[2], samplerTitle: m[4], sampler: m[5], coverage: m[6], score: m[7], rate: m[8], time: m[9], quiet: m[10], compute: m[11], hardware: m[12]})
	}
	return rows
}

func TestBenchMigrationKeepsOldRunsAsFreestyle(t *testing.T) {
	dir := t.TempDir()
	raw, e := sql.Open("sqlite", filepath.Join(dir, "modelpuddle.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = raw.Exec("CREATE TABLE schema_migrations (version TEXT PRIMARY KEY)"); e != nil {
		t.Fatal(e)
	}
	files, _ := fs.Glob(migrations, "migrations/*.sql")
	for _, name := range files {
		version := strings.TrimSuffix(filepath.Base(name), ".sql")
		if version >= "016" {
			continue
		}
		body, _ := migrations.ReadFile(name)
		if _, e = raw.Exec(string(body)); e != nil {
			t.Fatalf("%s: %v", version, e)
		}
		raw.Exec("INSERT INTO schema_migrations(version) VALUES(?)", version)
	}
	raw.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('u','dev:u','u@secret.test','U',1)")
	raw.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at) VALUES('abc-001','T','easy','D','h','i','m','0.1.0-dev',1)")
	for _, id := range []string{"old-passed", "old-failed"} {
		if _, e = raw.Exec("INSERT INTO runs(id,challenge_id,user_id,status,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,mode) VALUES(?,'abc-001','u',?,1,1,2,1,'m','q','d','0.1.0-dev',1,'blind')", id, strings.TrimPrefix(id, "old-")); e != nil {
			t.Fatal(e)
		}
	}
	raw.Close()
	db, e := openDB(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	rows, e := db.Query("SELECT id,track,bench,end_reason,preset_id IS NULL,seed IS NULL FROM runs ORDER BY id")
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var id, track, reason string
		var bench, noPreset, noSeed bool
		if e = rows.Scan(&id, &track, &bench, &reason, &noPreset, &noSeed); e != nil {
			t.Fatal(e)
		}
		if track != "freestyle" || bench || reason != "done" || !noPreset || !noSeed {
			t.Fatalf("%s migrated wrong: track %s bench %v reason %s", id, track, bench, reason)
		}
		n++
	}
	if n != 2 {
		t.Fatalf("migration lost runs: %d", n)
	}
	if _, e = db.Exec("UPDATE runs SET track='other' WHERE id='old-passed'"); e == nil {
		t.Fatal("track accepts values other than benchmark and freestyle")
	}
}

func TestBenchUploadValidation(t *testing.T) {
	env := newBenchEnv(t)
	patch := []byte(fixPatch)
	customText := "Fix the bug in src/a.js please."
	good := env.bench(env.alice, benchOpts{patch: patch, nudges: []string{benchNudge, benchNudge}, seed: 7})
	var track, preset, sha, reason, engine, cli, sampler, harness string
	var seed int64
	if e := env.db.QueryRow("SELECT track,preset_id,preset_sha256,seed,end_reason,engine_version,cli_version,sampler,harness_version FROM runs WHERE id=?", good).Scan(&track, &preset, &sha, &seed, &reason, &engine, &cli, &sampler, &harness); e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256([]byte(minimalPrompt))
	if track != "benchmark" || preset != "minimal" || sha != hex.EncodeToString(sum[:]) || seed != 7 || reason != "done" || engine != "0.40.0" || cli != "0.5.0" || sampler != `{"seed":7,"temperature":0.6,"top_k":20}` || harness != "0.2.0-dev" {
		t.Fatalf("bench columns wrong: %s %s %s %d %s %s %s %s", track, preset, sha, seed, reason, engine, cli, sampler)
	}
	cases := []struct {
		name string
		o    benchOpts
		want string
	}{
		{"human turn counted", benchOpts{end: map[string]any{"human_turns": 1}}, "human_turns must be 0"},
		{"human message", benchOpts{human: []string{"try again"}}, "has 1 human messages"},
		{"opening message differs", benchOpts{opening: &customText}, "opening message is not the preset text"},
		{"edited minimal preset", benchOpts{text: minimalPrompt + " Look in src/a.js."}, "preset text is not harness 0.2.0-dev's minimal preset"},
		{"edited nudge", benchOpts{nudges: []string{"Try src/a.js."}}, "not a frozen nudge"},
		{"too many nudges", benchOpts{nudges: []string{benchNudge, benchNudge, benchNudge, benchNudge}}, "4 nudges, harness 0.2.0-dev allows 3"},
		{"run timeout changed", benchOpts{start: map[string]any{"bench_rules": map[string]any{"nudge": benchNudge, "max_nudges": 3, "run_timeout_seconds": 3600, "request_timeout_seconds": 600}}}, "bench_rules do not match"},
		{"no digest", benchOpts{start: map[string]any{"model_identity": map[string]any{"name": "qwen3:8b", "quantization_level": "Q4_K_M"}}}, "model_identity needs digest and quantization_level"},
		{"no quantization", benchOpts{start: map[string]any{"model_identity": map[string]any{"name": "qwen3:8b", "digest": "sha256:" + strings.Repeat("8", 64)}}}, "model_identity needs digest and quantization_level"},
		{"bench rules changed", benchOpts{start: map[string]any{"bench_rules": map[string]any{"nudge": benchNudge, "max_nudges": 10, "run_timeout_seconds": 900, "request_timeout_seconds": 600}}}, "bench_rules do not match"},
		{"challenge pin differs", benchOpts{start: map[string]any{"challenge_harness_version": "0.1.3-dev"}}, `challenge_harness_version "0.1.3-dev" does not match the challenge's "0.1.0-dev"`},
		{"preset sha mismatch", benchOpts{start: map[string]any{"preset": map[string]any{"id": "minimal", "prompt_sha256": strings.Repeat("0", 64), "text": minimalPrompt}}}, "prompt_sha256 does not match"},
		{"unknown preset id", benchOpts{preset: "secret"}, `preset id "secret"`},
		{"wrong num_ctx", benchOpts{start: map[string]any{"num_ctx": 16384}}, "num_ctx 16384 does not match the challenge's 65536"},
		{"wrong caps", benchOpts{start: map[string]any{"caps": map[string]any{"max_turns": 30, "max_model_requests_per_turn": 25, "max_total_tokens": 1600000, "command_timeout_seconds": 120}}}, "caps.max_model_requests_per_turn 25 does not match the challenge's 60"},
		{"not a bench harness", benchOpts{harness: "0.1.0-dev"}, `harness_version "0.1.0-dev" is not a benchmark harness`},
		{"no seed", benchOpts{start: map[string]any{"seed": nil}}, "seed missing"},
		{"harness sampler", benchOpts{start: map[string]any{"sampler_source": "harness"}}, "sampler_source must be"},
		{"abandoned", benchOpts{reason: "abandoned"}, `end reason "abandoned"`},
		{"not a bench trace", benchOpts{start: map[string]any{"bench": nil}}, "does not say bench: true"},
		{"human.msg event", benchOpts{late: []map[string]any{{"event": "human.msg", "text": "look in src/a.js"}}}, `event "human.msg" looks like human input`},
		{"user.message event", benchOpts{late: []map[string]any{{"event": "user.message", "text": "look in src/a.js"}}}, `event "user.message" looks like human input`},
		{"capitalised User.msg", benchOpts{late: []map[string]any{{"event": "User.msg", "text": "look in src/a.js"}}}, `event "User.msg" looks like human input`},
		{"user.msg with a leading space", benchOpts{late: []map[string]any{{"event": " user.msg", "text": "look in src/a.js"}}}, `event " user.msg" looks like human input`},
		{"HUMAN.msg with spaces", benchOpts{late: []map[string]any{{"event": "\tHUMAN.msg ", "text": "look in src/a.js"}}}, `event "\tHUMAN.msg " looks like human input`},
		{"user.interrupt with a trailing space", benchOpts{reason: "timeout", late: []map[string]any{{"event": "user.interrupt "}}}, `event "user.interrupt " looks like human input`},
		{"preset after a reply", benchOpts{early: []map[string]any{{"event": "llm.response", "text": "Hi.", "prompt_eval_count": 10, "eval_count": 5, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0}}}, "preset message must come before the first model reply"},
		{"interrupt without timeout", benchOpts{late: []map[string]any{{"event": "user.interrupt"}}}, "user.interrupt is allowed only in a run that ended on timeout"},
		{"bench as a string", benchOpts{start: map[string]any{"bench": "true"}}, `run.start bench must be a JSON boolean, not "true"`},
		{"bench as a number", benchOpts{start: map[string]any{"bench": 1}}, "run.start bench must be a JSON boolean, not 1"},
		{"think as a string", benchOpts{start: map[string]any{"think": "true"}}, `run.start think must be a JSON boolean, not "true"`},
		{"think missing", benchOpts{start: map[string]any{"think": nil}}, "run.start think must be a JSON boolean, not missing"},
		{"negative seed", benchOpts{seed: -5}, "seed -5 is negative"},
		{"empty sampler", benchOpts{start: map[string]any{"sampler": map[string]any{}}}, "sampler must be a non-empty object"},
		{"sampler not an object", benchOpts{start: map[string]any{"sampler": "defaults"}}, "sampler must be a non-empty object"},
		{"sampler without seed", benchOpts{start: map[string]any{"sampler": map[string]any{"temperature": 0.6}}}, "sampler seed missing does not match"},
		{"sampler seed differs", benchOpts{seed: 41, start: map[string]any{"sampler": map[string]any{"seed": 42, "temperature": 0.6}}}, "sampler seed 42 does not match run.start's seed 41"},
		{"sampler sets num_ctx", benchOpts{seed: 43, start: map[string]any{"sampler": map[string]any{"seed": 43, "num_ctx": 1048576}}}, "sampler must not set num_ctx"},
		{"sampler sets num_predict", benchOpts{seed: 44, start: map[string]any{"sampler": map[string]any{"seed": 44, "num_predict": -1}}}, "sampler must not set num_predict"},
		{"prompt over num_ctx", benchOpts{late: []map[string]any{{"event": "llm.response", "text": "More.", "prompt_eval_count": 65537, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0}}}, "prompt_eval_count 65537 is over num_ctx 65536"},
		{"reply over num_predict", benchOpts{late: []map[string]any{{"event": "llm.response", "text": "More.", "prompt_eval_count": 0, "eval_count": 2049, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0}}}, "eval_count 2049 is over the reply cap 2048"},
		{"thinking reply over the think cap", benchOpts{think: true, late: []map[string]any{{"event": "llm.response", "text": "More.", "prompt_eval_count": 0, "eval_count": 8193, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0}}}, "eval_count 8193 is over the reply cap 8192"},
		{"thinking text with think off", benchOpts{late: []map[string]any{{"event": "llm.response", "text": "More.", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0, "thinking": "Let me look."}}}, "think is false but a reply has thinking or reasoning"},
		{"thinking as an object", benchOpts{late: []map[string]any{{"event": "llm.response", "text": "More.", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0, "thinking": map[string]any{"text": "Let me look."}}}}, "think is false but a reply has thinking or reasoning"},
		{"thinking as an array", benchOpts{late: []map[string]any{{"event": "llm.response", "text": "More.", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0, "thinking": []any{"Let me look."}}}}, "think is false but a reply has thinking or reasoning"},
		{"thinking as a number", benchOpts{late: []map[string]any{{"event": "llm.response", "text": "More.", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0, "thinking": 1}}}, "think is false but a reply has thinking or reasoning"},
		{"thinking as true", benchOpts{late: []map[string]any{{"event": "llm.response", "text": "More.", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0, "thinking": true}}}, "think is false but a reply has thinking or reasoning"},
		{"reasoning text with think off", benchOpts{late: []map[string]any{{"event": "llm.response", "text": "More.", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0, "reasoning": "Let me look."}}}, "think is false but a reply has thinking or reasoning"},
		{"reasoning as an object", benchOpts{late: []map[string]any{{"event": "llm.response", "text": "More.", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0, "reasoning": map[string]any{"summary": "look"}}}}, "think is false but a reply has thinking or reasoning"},
		{"wrong reply cap", benchOpts{start: map[string]any{"reply_cap": 8192}}, "reply_cap 8192 does not match 2048"},
		{"wrong reply cap with thinking", benchOpts{think: true, start: map[string]any{"reply_cap": 2048}}, "reply_cap 2048 does not match 8192"},
	}
	for _, tc := range cases {
		tc.o.patch = patch
		status, v := env.post(env.alice, "abc-001", benchTrace(tc.o), patch, "bench", "1")
		failure, _ := v["error"].(map[string]any)
		message, _ := failure["message"].(string)
		if status != 400 || !strings.Contains(message, tc.want) {
			t.Errorf("%s: %d %v, want a message with %q", tc.name, status, v, tc.want)
		}
	}
	if status, v := env.post(env.alice, "abc-001", benchTrace(benchOpts{patch: patch}), patch, "bench", "1", "mode", "informed"); status != 400 || !strings.Contains(v["error"].(map[string]any)["message"].(string), "blind") {
		t.Fatalf("informed bench accepted: %d %v", status, v)
	}
	// Without bench=1 an upload is freestyle and refused, whatever its trace says; the trace
	// checks below it still apply to admin demo-submit.
	if status, v := env.post(env.alice, "abc-001", benchTrace(benchOpts{patch: patch}), patch); status != 410 || v["error"].(map[string]any)["code"] != "freestyle_closed" {
		t.Fatalf("bench trace accepted without bench=1: %d %v", status, v)
	}
	var se submissionError
	if _, e := submitValidated(env.c, env.db, hash("dev:alice"), "abc-001", "informed", benchTrace(benchOpts{patch: patch, start: map[string]any{"bench": "yes"}}), patch); !errors.As(e, &se) || !strings.Contains(se.message, `bench must be a JSON boolean, not "yes"`) {
		t.Fatalf("freestyle run with a string bench: %v", e)
	}
	if _, e := submitValidated(env.c, env.db, hash("dev:alice"), "abc-001", "informed", benchTrace(benchOpts{patch: patch}), patch); !errors.As(e, &se) || se.code != "invalid_trace" || !strings.Contains(se.message, "upload it as a bench run") {
		t.Fatalf("bench trace stored as freestyle: %v", e)
	}
	if status, _ := env.post(env.alice, "abc-001", benchTrace(benchOpts{patch: patch}), patch, "bench", "yes"); status != 400 {
		t.Fatalf("bench=yes accepted: %d", status)
	}
	// With think off, a reply whose thinking or reasoning is null, "", [] or {} is accepted.
	for _, empty := range []any{nil, "", []any{}, map[string]any{}} {
		trace := benchTrace(benchOpts{patch: patch, late: []map[string]any{{"event": "llm.response", "text": "More.", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0, "thinking": empty, "reasoning": empty}}})
		if status, v := env.post(env.alice, "abc-001", trace, patch, "bench", "1"); status != 202 {
			t.Fatalf("empty thinking %#v with think off: %d %v", empty, status, v)
		}
	}
	// A reply as long as the cap, a prompt as long as num_ctx and a reply_cap the CLI reports pass;
	// with thinking on the cap is raised to 8192, and thinking text is allowed.
	env.bench(env.bob, benchOpts{patch: patch, start: map[string]any{"reply_cap": 2048}, late: []map[string]any{{"event": "llm.response", "text": "More.", "prompt_eval_count": 65536, "eval_count": 2048, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0}}})
	env.bench(env.bob, benchOpts{patch: patch, think: true, start: map[string]any{"reply_cap": 8192}, late: []map[string]any{{"event": "llm.response", "text": "More.", "prompt_eval_count": 0, "eval_count": 8192, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0, "thinking": "Let me look."}}})
	// Unknown events are not human input, and a timed-out run may carry user.interrupt.
	env.bench(env.bob, benchOpts{patch: patch, late: []map[string]any{{"event": "llm.malformed", "text": "{"}, {"event": "machine.sample", "load": 0.5}}})
	env.bench(env.bob, benchOpts{patch: patch, reason: "timeout", late: []map[string]any{{"event": "user.interrupt"}}})
	// engine_version and cli_version are stored when the CLI sends them, never required.
	env.bench(env.bob, benchOpts{patch: patch, start: map[string]any{"engine_version": nil, "cli_version": nil}})
	// abc-002 runs on the harness defaults: 16384 tokens, 25 requests per turn.
	env.bench(env.alice, benchOpts{challenge: "abc-002", patch: patch})
	if status, v := env.post(env.alice, "abc-002", benchTrace(benchOpts{challenge: "abc-002", patch: patch, start: map[string]any{"num_ctx": 65536}}), patch, "bench", "1"); status != 400 || !strings.Contains(v["error"].(map[string]any)["message"].(string), "num_ctx 65536 does not match the challenge's 16384") {
		t.Fatalf("abc-002 wrong num_ctx: %d %v", status, v)
	}
	// A freestyle upload is refused with a message the CLI prints; nothing is stored.
	status, v := postRun(t, env.srv.URL, env.bob, "abc-001", makeTrace("abc-001", patch, 500, 2, "qwen3:8b"), patch)
	if errorBody, _ := v["error"].(map[string]any); status != 410 || errorBody["code"] != "freestyle_closed" {
		t.Fatalf("freestyle upload: %d %v", status, v)
	}
	// Freestyle runs made by admin demo-submit validate as before and stay on the freestyle track.
	freestyle := env.freestyle("bob", patch, 500, "qwen3:8b")
	env.g.processNext(context.Background())
	if e := env.db.QueryRow("SELECT track FROM runs WHERE id=?", freestyle).Scan(&track); e != nil || track != "freestyle" {
		t.Fatalf("freestyle run stored on %q: %v", track, e)
	}
	capHit := makeTrace("abc-001", patch, 500, 2, "qwen3:8b")
	capHit = bytes.Replace(capHit, []byte(`"reason":"done"`), []byte(`"reason":"cap_hit"`), 1)
	if _, e := submitValidated(env.c, env.db, hash("dev:bob"), "abc-001", "informed", capHit, patch); e == nil {
		t.Fatal("freestyle cap_hit accepted")
	}
	var count int
	env.db.QueryRow("SELECT count(*) FROM runs").Scan(&count)
	if count != 12 { // 8 accepted above and the 4 empty-thinking runs
		t.Fatalf("rejected uploads created runs: %d rows", count)
	}
}

// From harness 0.2.1-dev, prompt plus reply fits num_ctx on every reply but the last reply of
// a run that the full window ended (cap_hit "context window full"), after which no tool may
// run. 0.2.0-dev keeps the old check: only the prompt must fit.
func TestBenchContextWindowRule(t *testing.T) {
	env := newBenchEnv(t)
	patch := []byte(fixPatch)
	reply := func(prompt, eval int) map[string]any {
		return map[string]any{"event": "llm.response", "text": "More.", "prompt_eval_count": prompt, "eval_count": eval, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0}
	}
	fullReply := func(prompt, eval int) map[string]any {
		r := reply(prompt, eval)
		r["context_full"] = true
		r["done_reason"] = "length"
		return r
	}
	refused := map[string]any{"event": "llm.response", "text": nil, "prompt_eval_count": nil, "eval_count": nil, "prompt_eval_duration_ms": nil, "eval_duration_ms": nil, "context_full": true, "engine_error": "400 Bad Request: the prompt is longer than the context length currently available to the model"}
	readCall := map[string]any{"event": "tool.call", "name": "read_file", "arguments": map[string]any{"path": "src/a.js"}}
	readResult := map[string]any{"event": "tool.result", "name": "read_file", "output": "x", "bytes": 1, "truncated": false}
	full := map[string]any{"cap": "context window full"}
	accepted := []struct {
		name string
		o    benchOpts
	}{
		{"0.2.0-dev: the prompt fits, the reply runs past num_ctx", benchOpts{late: []map[string]any{reply(65536, 100)}}},
		{"0.2.1-dev: a reply fills num_ctx exactly", benchOpts{harness: "0.2.1-dev", late: []map[string]any{reply(65000, 536)}}},
		{"0.2.1-dev: the last reply fills the window and ends the run", benchOpts{harness: "0.2.1-dev", reason: "cap_hit", endFields: full, late: []map[string]any{readCall, readResult, fullReply(65000, 1000)}}},
		{"0.2.1-dev: the last prompt alone is over (a soft engine limit)", benchOpts{harness: "0.2.1-dev", reason: "cap_hit", endFields: full, late: []map[string]any{readCall, readResult, fullReply(70000, 50)}}},
		{"0.2.1-dev: the engine refused the last prompt", benchOpts{harness: "0.2.1-dev", reason: "cap_hit", endFields: full, late: []map[string]any{readCall, readResult, refused}}},
	}
	var ids []string
	for _, tc := range accepted {
		tc.o.patch = patch
		ids = append(ids, env.bench(env.alice, tc.o))
	}
	run := env.get("/r/" + ids[2])
	for _, want := range []string{"<dd class=\"big\">cap hit</dd><dd>the conversation filled the context window</dd>", "The context window is full: the run ended here, and this reply&#39;s tool calls were not run", "0.2.1-dev"} {
		if !strings.Contains(run, want) {
			t.Fatalf("context-full run page lacks %q", want)
		}
	}
	if other := env.get("/r/" + ids[1]); strings.Contains(other, "filled the context window") || strings.Contains(other, "The context window is full") {
		t.Fatal("a run that did not fill the window says it did")
	}
	if about := env.get("/about"); !strings.Contains(about, "the conversation filled the model&#39;s context window") && !strings.Contains(about, "the conversation filled the model's context window") {
		t.Fatal("the cap hit glossary entry does not name the context window")
	}
	rejected := []struct {
		name string
		o    benchOpts
		want string
	}{
		{"0.2.1-dev: a reply before the last is over", benchOpts{harness: "0.2.1-dev", reason: "cap_hit", endFields: full, late: []map[string]any{fullReply(66000, 100), reply(1000, 10)}}, "prompt_eval_count 66000 plus eval_count 100 is over num_ctx 65536"},
		{"0.2.1-dev: the last reply is over but the run finished", benchOpts{harness: "0.2.1-dev", late: []map[string]any{reply(65000, 1000)}}, "prompt_eval_count 65000 plus eval_count 1000 is over num_ctx 65536"},
		{"0.2.1-dev: the last reply is over but another cap ended the run", benchOpts{harness: "0.2.1-dev", reason: "cap_hit", endFields: map[string]any{"cap": "turn cap reached"}, late: []map[string]any{reply(65000, 1000)}}, "plus eval_count 1000 is over num_ctx 65536"},
		{"0.2.1-dev: a tool ran after the full reply", benchOpts{harness: "0.2.1-dev", reason: "cap_hit", endFields: full, late: []map[string]any{fullReply(66000, 10), readCall, readResult}}, "prompt_eval_count 66000 plus eval_count 10 is over num_ctx 65536"},
		{"0.2.0-dev: a prompt over num_ctx, whatever the end", benchOpts{reason: "cap_hit", endFields: full, late: []map[string]any{fullReply(65537, 0)}}, "prompt_eval_count 65537 is over num_ctx 65536"},
	}
	for _, tc := range rejected {
		tc.o.patch = patch
		status, v := env.post(env.alice, "abc-001", benchTrace(tc.o), patch, "bench", "1")
		failure, _ := v["error"].(map[string]any)
		message, _ := failure["message"].(string)
		if status != 400 || !strings.Contains(message, tc.want) {
			t.Errorf("%s: %d %v, want a message with %q", tc.name, status, v, tc.want)
		}
	}
}

func TestBenchFailedRunsCountInDenominator(t *testing.T) {
	env := newBenchEnv(t)
	solved := env.bench(env.alice, benchOpts{patch: []byte(fixPatch), tokens: 1000})
	capHit := env.bench(env.alice, benchOpts{patch: []byte(almostPatch), reason: "cap_hit", tokens: 9000})
	timeout := env.bench(env.alice, benchOpts{reason: "timeout", tokens: 5000, seed: 7})
	capSolved := env.bench(env.alice, benchOpts{patch: []byte(fixPatch), reason: "cap_hit", tokens: 3000})
	for id, want := range map[string]string{solved: "passed", capHit: "failed", timeout: "failed", capSolved: "passed"} {
		var status, code string
		env.db.QueryRow("SELECT status,COALESCE(error_code,'') FROM runs WHERE id=?", id).Scan(&status, &code)
		if status != want || (id == timeout) != (code == "no_patch") {
			t.Fatalf("run %s: %s %s, want %s", id, status, code, want)
		}
	}
	rows := benchRows(t, env.get("/c/abc-001?preset=minimal"))
	// Solved counts every graded run; compute per solve is the median over the two solved runs:
	// 2 × 8.19B active (qwen3:8b) × 2,000 tokens = 33 TFLOP.
	if len(rows) != 1 || rows[0].rate != "2/4" || rows[0].compute != "~33 TFLOP" {
		t.Fatalf("board must count every graded run: %+v", rows)
	}
	page := env.get("/c/abc-001?preset=minimal")
	if !strings.Contains(page, ">50% solved<") || !strings.Contains(page, "2 of 4 benchmark runs solved") {
		t.Fatal("solve rate or acceptance missing")
	}
	run := env.get("/r/" + timeout)
	for _, want := range []string{"Benchmark run", "HARNESS · PRESET", "<dd class=\"big\">minimal</dd>", "<dd class=\"big\">7</dd>", "<dd class=\"big\">timed out</dd><dd>it ran out of time</dd>", "temperature 0.6 · top_k 20", "<dd>Ollama 0.40.0</dd>", "<dd>0.5.0</dd>", "FAILED · Ran out of time · No patch<small>The model never edited a file, so there was nothing to test.</small><small>It ran out of time before it had a patch.</small>"} {
		if !strings.Contains(run, want) {
			t.Fatalf("run page lacks %q", want)
		}
	}
	if !strings.Contains(env.get("/r/"+solved), "#1</a> fewest tokens") {
		t.Fatal("the solved bench run has no board rank")
	}
}

// A patch that breaks grading (the tests hang, flood the output, crash) is a failed attempt on
// the benchmark, while a server fault (Docker down, the grader's own error) is not counted.
func TestBenchGradingErrorsCountAsFailed(t *testing.T) {
	env := newBenchEnv(t)
	pass := env.g.grade
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch)})
	var failed []string
	for _, code := range []string{"grading_timeout", "grading_timeout", "output_limit", "grading_failed", "invalid_test_report", "patch_apply_failed"} {
		code := code
		env.g.grade = func(context.Context, string, string, []byte) (gradingResult, error) {
			return gradingResult{}, gradeError{code, io.EOF}
		}
		failed = append(failed, env.bench(env.alice, benchOpts{patch: []byte(almostPatch)}))
	}
	var rejected []string
	for _, err := range []error{gradeError{"challenge_tampered", io.EOF}, gradeError{"image_tampered", io.EOF}, io.ErrUnexpectedEOF} {
		err := err
		env.g.grade = func(context.Context, string, string, []byte) (gradingResult, error) { return gradingResult{}, err }
		rejected = append(rejected, env.bench(env.alice, benchOpts{patch: []byte(almostPatch)}))
	}
	env.g.grade = pass
	for _, id := range failed {
		var status string
		env.db.QueryRow("SELECT status FROM runs WHERE id=?", id).Scan(&status)
		if status != "failed" {
			t.Fatalf("patch-caused grading error on run %s: %s, want failed", id, status)
		}
	}
	for i, want := range []string{"challenge_tampered", "image_tampered", "grader_error"} {
		var status, code string
		env.db.QueryRow("SELECT status,COALESCE(error_code,'') FROM runs WHERE id=?", rejected[i]).Scan(&status, &code)
		if status != "rejected" || code != want {
			t.Fatalf("server fault: %s %s, want rejected %s", status, code, want)
		}
	}
	if rows := benchRows(t, env.get("/c/abc-001?preset=minimal")); len(rows) != 1 || rows[0].rate != "1/7" {
		t.Fatalf("1 pass + 6 grading errors must show 1/7: %+v", rows)
	}
	if run := env.get("/r/" + failed[0]); !strings.Contains(run, "The tests did not finish within the grading time limit.") {
		t.Fatal("run page does not say why grading failed")
	}
	// A freestyle run keeps the old rule: any grading error is rejected.
	env.g.grade = func(context.Context, string, string, []byte) (gradingResult, error) {
		return gradingResult{}, gradeError{"grading_timeout", io.EOF}
	}
	env.freestyle("alice", []byte(almostPatch), 50, "freestyle-model")
	env.g.processNext(context.Background())
	var status string
	env.db.QueryRow("SELECT status FROM runs WHERE model_name='freestyle-model'").Scan(&status)
	if status != "rejected" {
		t.Fatalf("freestyle grading timeout: %s, want rejected", status)
	}
}

// A grader stopped mid-run puts the run back in the queue instead of recording a timeout.
func TestGraderShutdownRequeuesRun(t *testing.T) {
	env := newBenchEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	env.g.grade = func(ctx context.Context, _, _ string, _ []byte) (gradingResult, error) {
		cancel()
		<-ctx.Done()
		return gradingResult{}, gradeError{"grading_timeout", ctx.Err()}
	}
	status, v := env.post(env.alice, "abc-001", benchTrace(benchOpts{patch: []byte(almostPatch)}), []byte(almostPatch), "bench", "1")
	if status != 202 {
		t.Fatalf("upload: %d %v", status, v)
	}
	if _, e := env.g.processNext(ctx); e != nil {
		t.Fatal(e)
	}
	var runStatus string
	var claimed sql.NullInt64
	env.db.QueryRow("SELECT status,claimed_at FROM runs WHERE id=?", v["run_id"]).Scan(&runStatus, &claimed)
	if runStatus != "queued" || claimed.Valid {
		t.Fatalf("interrupted run: %s %v, want queued", runStatus, claimed)
	}
}

// Uploading one seed twice must not count twice: the second upload is 409 duplicate_run.
func TestBenchDuplicateSeedRejected(t *testing.T) {
	env := newBenchEnv(t)
	o := benchOpts{patch: []byte(fixPatch), seed: 42}
	env.bench(env.alice, o)
	status, v := env.post(env.alice, "abc-001", benchTrace(o), o.patch, "bench", "1")
	if errorBody, _ := v["error"].(map[string]any); status != 409 || errorBody["code"] != "duplicate_run" || !strings.Contains(errorBody["message"].(string), "seed") {
		t.Fatalf("duplicate upload: %d %v, want 409 duplicate_run", status, v)
	}
	// Another seed, another user, another model or another prompt with the same seed is a new run.
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), seed: 43})
	env.bench(env.bob, o)
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), seed: 42, model: "other-model"})
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), seed: 42, think: true})
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), seed: 42, preset: "guided", text: guidedPrompt})
	// A rejected run (a server fault) does not use up its seed.
	pass := env.g.grade
	env.g.grade = func(context.Context, string, string, []byte) (gradingResult, error) {
		return gradingResult{}, gradeError{"image_tampered", io.EOF}
	}
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), seed: 44})
	env.g.grade = pass
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), seed: 44})
	if rows := benchRows(t, env.get("/c/abc-001?preset=minimal")); len(rows) != 3 || rows[0].model != "qwen3:8b" || rows[0].rate != "4/4" {
		t.Fatalf("duplicate counted: %+v", rows)
	}
	var n int
	env.db.QueryRow("SELECT COUNT(*) FROM runs").Scan(&n)
	if n != 8 {
		t.Fatalf("%d runs stored, want 8", n)
	}
	if !strings.Contains(infoTip(env.get("/bench"), "How this board works"), "Runs are self-reported. The server grades every one.") {
		t.Fatal("/bench does not say the runs are self-reported")
	}
	// Freestyle uploads are not deduplicated.
	for range 2 {
		env.freestyle("alice", []byte(fixPatch), 50, "m")
	}
}

// The profile's Best results come from board runs only (a freestyle run left in the database
// never shows there), the stats count every run, and Recent shows each run's track and stops
// at 50 runs.
func TestProfileBestResultsAreBoardRuns(t *testing.T) {
	env := newBenchEnv(t)
	// The freestyle pass has fewer tokens: unfiltered, it would be Alice's best result.
	freestyle := env.freestyle("alice", []byte(fixPatch), 100, "freestyle-model")
	env.g.processNext(context.Background())
	bench := env.bench(env.alice, benchOpts{model: "bench-model", patch: []byte(fixPatch), tokens: 300})
	env.bench(env.alice, benchOpts{model: "bench-model", patch: []byte(almostPatch), tokens: 300})
	page := env.get("/u/Alice")
	best := page[strings.Index(page, `aria-label="Best results"`):]
	best = best[:strings.Index(best, "</table>")]
	if !strings.Contains(best, "/r/"+bench) || !strings.Contains(best, "<td>Benchmark · minimal</td>") || strings.Contains(best, "/r/"+freestyle) || strings.Contains(best, "freestyle-model") {
		t.Fatalf("best results must be board runs only: %s", best)
	}
	for _, want := range []string{"<strong>3</strong><span>Runs</span>", "<strong>2</strong><span>Passed</span>", "<strong>1</strong><span>Challenges solved</span>", "<td>Benchmark · minimal</td>", "<td>Freestyle · informed</td>"} {
		if !strings.Contains(page, want) {
			t.Fatalf("profile lacks %q", want)
		}
	}
	if strings.Contains(page, "Best freestyle results") || strings.Contains(page, "Benchmark runs solved") {
		t.Fatal("profile still splits freestyle and benchmark stats")
	}
	if strings.Contains(page, "The 50 most recent runs.") {
		t.Fatal("short profile says it is cut")
	}
	for range 50 {
		env.bench(env.alice, benchOpts{model: "sweep-model", patch: []byte(almostPatch)})
	}
	page = env.get("/u/Alice")
	recent := page[strings.Index(page, `aria-label="Recent runs"`):]
	if n := strings.Count(recent[:strings.Index(recent, "</table>")], "<tr><td><a class=\"cid\""); n != 50 || !strings.Contains(recent, "The 50 most recent runs.") || strings.Contains(recent, "/r/"+freestyle) {
		t.Fatalf("recent runs: %d rows, want the 50 newest and a note", n)
	}
}

// The grader takes freestyle runs first and lets users take turns, and one user can have only
// maxQueuedBench benchmark runs waiting.
func TestGraderClaimOrderAndBenchQueueCap(t *testing.T) {
	env := newBenchEnv(t)
	defer func(n int) { maxQueuedBench = n }(maxQueuedBench)
	maxQueuedBench = 3
	upload := func(token string, bench bool) string {
		t.Helper()
		var status int
		var v map[string]any
		if bench {
			o := benchOpts{patch: []byte(fixPatch)}
			status, v = env.post(token, "abc-001", benchTrace(o), o.patch, "bench", "1")
		} else {
			name := "alice"
			if token == env.bob {
				name = "bob"
			}
			return env.freestyle(name, []byte(fixPatch), 50, "m")
		}
		if status != 202 {
			t.Fatalf("upload: %d %v", status, v)
		}
		return v["run_id"].(string)
	}
	aliceB1, aliceB2, aliceB3 := upload(env.alice, true), upload(env.alice, true), upload(env.alice, true)
	bobB1 := upload(env.bob, true)
	aliceF, bobF := upload(env.alice, false), upload(env.bob, false)
	// Alice's fourth queued bench run is over the cap; an empty-patch bench run needs no grading.
	o := benchOpts{patch: []byte(fixPatch)}
	status, v := env.post(env.alice, "abc-001", benchTrace(o), o.patch, "bench", "1")
	if errorBody, _ := v["error"].(map[string]any); status != 429 || errorBody["code"] != "bench_queue_full" || !strings.Contains(errorBody["message"].(string), "puddle submit --bench --all-unsubmitted") {
		t.Fatalf("over the cap: %d %v, want 429 bench_queue_full", status, v)
	}
	if status, v = env.post(env.alice, "abc-001", benchTrace(benchOpts{reason: "timeout"}), nil, "bench", "1"); status != 202 {
		t.Fatalf("empty-patch bench run: %d %v", status, v)
	}
	var order []string
	for {
		job, ok, e := env.g.claimNext()
		if e != nil {
			t.Fatal(e)
		}
		if !ok {
			break
		}
		order = append(order, job.id)
	}
	if want := []string{aliceF, bobF, aliceB1, bobB1, aliceB2, aliceB3}; !reflect.DeepEqual(order, want) {
		t.Fatalf("claim order %v, want %v", order, want)
	}
	// Claimed runs are no longer waiting, so Alice can upload again.
	if status, v = env.post(env.alice, "abc-001", benchTrace(o), o.patch, "bench", "1"); status != 202 {
		t.Fatalf("upload after the queue drained: %d %v", status, v)
	}
}

func TestBenchBoardOneRowPerModel(t *testing.T) {
	env := newBenchEnv(t)
	other := "sha256:" + strings.Repeat("9", 64)
	// qwen3:8b (one digest) run by alice and bob: 3 of 4 solved, one row.
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), tokens: 1000})
	env.bench(env.alice, benchOpts{patch: []byte(almostPatch), tokens: 2000})
	env.bench(env.bob, benchOpts{patch: []byte(fixPatch), tokens: 3000, start: map[string]any{"hardware": map[string]any{"chip": "Apple M2", "memory_bytes": 16 * 1024 * 1024 * 1024}}})
	env.bench(env.bob, benchOpts{patch: []byte(fixPatch), tokens: 4000})
	// The same name with another digest is another model: 3 of 4 too, but fewer tokens.
	for _, tokens := range []int{500, 600, 700} {
		env.bench(env.bob, benchOpts{digest: other, patch: []byte(fixPatch), tokens: tokens})
	}
	env.bench(env.bob, benchOpts{digest: other, patch: []byte(almostPatch), tokens: 800})
	// llama3.2:3b solves 1 of 1: the best rate.
	env.bench(env.alice, benchOpts{model: "llama3.2:3b", patch: []byte(fixPatch), tokens: 9000})
	// A freestyle run never shows on the Benchmark board.
	env.freestyle("alice", []byte(fixPatch), 50, "freestyle-only")
	env.g.processNext(context.Background())
	page := env.get("/c/abc-001?preset=minimal")
	rows := benchRows(t, page)
	// Rows rank by Score; compute per solve breaks the tie between the two digests (median 600
	// and 3,000 tokens, × 2 × 8.19B active). llama3.2:3b has a single run, so it is provisional
	// and comes last.
	if len(rows) != 3 || rows[0].digest != other || rows[0].rate != "3/4" || rows[0].compute != "~9.8 TFLOP" || rows[1].digest != "sha256:"+strings.Repeat("8", 64) || rows[1].rate != "3/4" || rows[1].compute != "~49 TFLOP" || rows[2].model != "llama3.2:3b" || rows[2].rate != "1/1" || !strings.Contains(rows[2].rank, "prov.") {
		t.Fatalf("board rows wrong: %+v", rows)
	}
	if rows[1].hardware != "2 machines" || !strings.Contains(page, `title="Apple M4 Max; Apple M2"`) || rows[2].hardware != "Apple M4 Max" {
		t.Fatalf("hardware beside speed wrong: %+v", rows)
	}
	if strings.Contains(page, "freestyle-only") || strings.Contains(page, ">Alice<") || strings.Contains(page, ">Bob<") {
		t.Fatal("benchmark board shows freestyle runs or players")
	}
	if strings.Contains(page, "track=freestyle") || strings.Contains(page, "Freestyle") || strings.Contains(page, `aria-label="Boards"`) {
		t.Fatal("the challenge page still links to a Freestyle board")
	}
	// Overall: abc-002 adds a failed qwen3:8b run (first digest): 3 of 5 across 2 challenges.
	env.bench(env.alice, benchOpts{challenge: "abc-002", patch: []byte(almostPatch), tokens: 1500})
	overall := benchRows(t, env.get("/bench"))
	var found bool
	for _, row := range overall {
		if row.model == "qwen3:8b" && row.digest == "sha256:"+strings.Repeat("8", 64) {
			found = true
			if row.rate != "3/5" || row.coverage != "" {
				t.Fatalf("overall row wrong: %+v", row)
			}
		}
		// The other digest ran only abc-001, which the model's own coverage does not show.
		if row.model == "qwen3:8b" && row.digest == other && row.coverage != "this setup ran 1 of 2 challenges" {
			t.Fatalf("setup row coverage wrong: %+v", row)
		}
	}
	if !found || len(overall) != 3 {
		t.Fatalf("overall board wrong: %+v", overall)
	}
	if guided := benchRows(t, env.get("/bench?preset=guided")); len(guided) != 0 {
		t.Fatalf("minimal runs on the guided board: %+v", guided)
	}
}

func TestBenchCustomPresetBoardsSeparated(t *testing.T) {
	env := newBenchEnv(t)
	customA, customB := "Fix it. Be brief.", "You are a careful engineer. Fix the failing test."
	env.bench(env.alice, benchOpts{model: "minimal-model", patch: []byte(fixPatch)})
	env.bench(env.alice, benchOpts{model: "guided-model", preset: "guided", text: guidedPrompt, patch: []byte(fixPatch)})
	env.bench(env.alice, benchOpts{model: "custom-a-model", preset: "custom", text: customA, patch: []byte(fixPatch)})
	env.bench(env.bob, benchOpts{model: "custom-b-model", preset: "custom", text: customB, patch: []byte(almostPatch)})
	env.bench(env.bob, benchOpts{model: "custom-b-model", challenge: "abc-002", preset: "custom", text: customB, patch: []byte(fixPatch)})
	shaOf := func(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
	models := func(rows []parsedRow) string {
		var names []string
		for _, r := range rows {
			names = append(names, r.model+" "+r.rate)
		}
		return strings.Join(names, ",")
	}
	for path, want := range map[string]string{
		"/c/abc-001?preset=minimal":                         "minimal-model 1/1",
		"/c/abc-001?preset=guided":                          "guided-model 1/1",
		"/c/abc-001?preset=custom&prompt=" + shaOf(customA): "custom-a-model 1/1",
		"/c/abc-001?preset=custom&prompt=" + shaOf(customB): "custom-b-model 0/1",
		"/bench": "minimal-model 1/1",
		"/bench?preset=custom&prompt=" + shaOf(customB):      "custom-b-model 1/2",
		"/bench?preset=custom&prompt=" + shaOf("never used"): "",
		"/c/abc-002?preset=custom&prompt=" + shaOf(customA):  "",
	} {
		if got := models(benchRows(t, env.get(path))); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
	list := env.get("/c/abc-001?preset=custom")
	for _, want := range []string{"<pre>" + customA + "</pre>", "<pre>" + customB + "</pre>", "/c/abc-001?preset=custom&amp;prompt=" + shaOf(customA)} {
		if !strings.Contains(list, want) {
			t.Fatalf("challenge custom prompt list lacks %q", want)
		}
	}
	if strings.Contains(list, minimalPrompt) || strings.Contains(list, guidedPrompt) {
		t.Fatal("built-in presets listed as custom prompts")
	}
	all := env.get("/bench/custom")
	if !strings.Contains(all, "<pre>"+customB+"</pre>") || !strings.Contains(all, "/bench?preset=custom&amp;prompt="+shaOf(customB)) || !strings.Contains(all, `href="/c/abc-002?preset=custom&amp;prompt=`+shaOf(customB)+`"`) {
		t.Fatal("custom prompt index wrong")
	}
	if page := env.get("/c/abc-001?preset=custom&prompt=" + shaOf(customA)); !strings.Contains(page, "<pre>"+customA+"</pre>") {
		t.Fatal("custom board does not show its prompt")
	}
	res, _ := http.Get(env.srv.URL + "/c/abc-001?preset=custom&prompt=nothex")
	if res.StatusCode != 400 {
		t.Fatalf("invalid prompt sha: %d", res.StatusCode)
	}
	res.Body.Close()
}

func TestBenchPromptVersionsNotMixed(t *testing.T) {
	revised := minimalPrompt + " Do not edit the tests."
	rules := benchHarnesses["0.2.0-dev"]
	rules.Presets = map[string]string{"minimal": revised, "guided": guidedPrompt}
	benchHarnesses["0.9.0-test"], harnessBases["0.9.0-test"] = rules, harnessBases["0.2.0-dev"]
	defer func() { delete(benchHarnesses, "0.9.0-test"); delete(harnessBases, "0.9.0-test") }()
	env := newBenchEnv(t)
	old, current := sha256.Sum256([]byte(minimalPrompt)), sha256.Sum256([]byte(revised))
	oldSHA, currentSHA := hex.EncodeToString(old[:]), hex.EncodeToString(current[:])
	// Before any run uses the newest harness's text, the default board is that text's, empty,
	// and the older version is one tab away.
	env.bench(env.alice, benchOpts{model: "early-old-model", patch: []byte(fixPatch)})
	page := env.get("/c/abc-001?preset=minimal")
	if rows := benchRows(t, page); len(rows) != 0 || !strings.Contains(page, "<pre>"+revised+"</pre>") || !strings.Contains(page, "?preset=minimal&amp;prompt="+oldSHA) {
		t.Fatalf("current prompt with no runs: %+v", rows)
	}
	// The current version comes from the newest harness, not from upload times: an upload with
	// the older text after the newer one does not make the older text current again.
	env.bench(env.alice, benchOpts{model: "new-text-model", harness: "0.9.0-test", text: revised, patch: []byte(fixPatch)})
	env.bench(env.alice, benchOpts{model: "old-text-model", patch: []byte(fixPatch)})
	page = env.get("/c/abc-001?preset=minimal")
	rows := benchRows(t, page)
	if len(rows) != 1 || rows[0].model != "new-text-model" || !strings.Contains(page, `aria-label="Prompt version"`) {
		t.Fatalf("the newest minimal prompt must be the default and versions must not mix: %+v", rows)
	}
	if first, second := strings.Index(page, "prompt="+currentSHA), strings.Index(page, "prompt="+oldSHA); first < 0 || second < first || !strings.Contains(page, currentSHA[:12]+" · current") {
		t.Fatal("the current prompt version is not listed first")
	}
	if rows = benchRows(t, env.get("/bench")); len(rows) != 1 || rows[0].model != "new-text-model" {
		t.Fatalf("overall board must count the current prompt version: %+v", rows)
	}
	if rows = benchRows(t, env.get("/c/abc-001?prompt="+oldSHA)); len(rows) != 2 || rows[0].model != "early-old-model" || rows[1].model != "old-text-model" {
		t.Fatalf("old prompt version board: %+v", rows)
	}
}

// A newest harness without a preset leaves that preset with no current version: the board
// lists only the older versions that have runs, and never slices an empty hash.
func TestPresetDroppedByNewestHarness(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{preset: "guided", text: guidedPrompt, patch: []byte(fixPatch)})
	rules := benchHarnesses["0.2.0-dev"]
	rules.Presets = map[string]string{"minimal": rules.Presets["minimal"]}
	benchHarnesses["9.9.9-test"] = rules
	defer delete(benchHarnesses, "9.9.9-test")
	a := &app{db: env.db}
	versions, e := a.presetVersions("abc-001", "guided")
	if e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256([]byte(guidedPrompt))
	old := hex.EncodeToString(sum[:])
	if len(versions) != 1 || versions[0].SHA != old || versions[0].Short != old[:12] || versions[0].Date == "current" {
		t.Fatalf("versions %+v, want only the old guided prompt", versions)
	}
	if rows := benchRows(t, env.get("/c/abc-001?preset=guided")); len(rows) != 1 {
		t.Fatalf("guided board without a current version: %+v", rows)
	}
	if !strings.Contains(env.get("/bench?preset=guided"), "No runs with the guided prompt yet.") || !strings.Contains(env.get("/c/abc-002?preset=guided"), "No runs with the guided prompt yet.") {
		t.Fatal("a guided board without a current version is not empty")
	}
	if versions, e = a.presetVersions("abc-002", "guided"); e != nil || len(versions) != 0 {
		t.Fatalf("guided versions on a challenge with no guided runs: %+v %v", versions, e)
	}
	if shortSHA("abc") != "abc" || shortSHA("") != "" {
		t.Fatal("shortSHA must not slice past the end")
	}
}

func TestNewestBenchHarness(t *testing.T) {
	for _, tc := range []struct{ a, b string }{{"0.2.0-dev", "0.9.0-test"}, {"0.9.0", "0.10.0"}, {"0.2.0", "1.0.0-dev"}, {"0.2", "0.2.1"}} {
		if !versionLess(tc.a, tc.b) || versionLess(tc.b, tc.a) {
			t.Errorf("%s must be older than %s", tc.a, tc.b)
		}
	}
	if !versionLess("0.2.0-dev", "0.2.0") || versionLess("0.2.0", "0.2.0-dev") || !versionLess("0.2-dev", "0.2.0") {
		t.Error("a release must be newer than the same version with a suffix")
	}
	if versionLess("0.2.0-dev", "0.2.0-test") || versionLess("0.2.0-test", "0.2.0-dev") || versionLess("0.2.0", "0.2.0") {
		t.Error("two suffixes, or two equal releases, must tie")
	}
	rules := benchHarnesses["0.2.0-dev"]
	benchHarnesses["0.10.0-test"], benchHarnesses["0.9.0-test"] = rules, rules
	defer func() { delete(benchHarnesses, "0.10.0-test"); delete(benchHarnesses, "0.9.0-test") }()
	if got := newestBenchHarness(); got != "0.10.0-test" {
		t.Fatalf("newest bench harness %q", got)
	}
	benchHarnesses["0.10.0"] = rules
	defer delete(benchHarnesses, "0.10.0")
	for range 20 { // map order varies; the release must win every time
		if got := newestBenchHarness(); got != "0.10.0" {
			t.Fatalf("newest bench harness %q, want the release 0.10.0 over 0.10.0-test", got)
		}
	}
}

func TestBenchRunModeAndCustomLabel(t *testing.T) {
	env := newBenchEnv(t)
	custom := "Fix it. Be brief."
	id := env.bench(env.alice, benchOpts{preset: "custom", text: custom, patch: []byte(fixPatch)})
	var out bytes.Buffer
	if e := setRunMode(env.db, id, "informed", true, &out); e == nil || !strings.Contains(e.Error(), "benchmark track") {
		t.Fatalf("bench run mode change: %v", e)
	}
	var mode string
	if e := env.db.QueryRow("SELECT mode FROM runs WHERE id=?", id).Scan(&mode); e != nil || mode != "blind" {
		t.Fatalf("bench run mode %q %v", mode, e)
	}
	sum := sha256.Sum256([]byte(custom))
	board := env.get("/bench?preset=custom&prompt=" + hex.EncodeToString(sum[:]))
	if run := env.get("/r/" + id); !strings.Contains(run, "Benchmark, custom prompt</p>") || strings.Contains(run, "Blind") || !strings.Contains(board, "<summary>Custom prompt ") {
		t.Fatal("custom prompt run or board not labeled custom prompt")
	}
	if list := env.get("/bench/custom"); !strings.Contains(list, "never mixed with Minimal or Guided") {
		t.Fatal("custom prompt list does not say its boards are not Minimal")
	}
	if profile := env.get("/u/Alice"); !strings.Contains(profile, "<td>Benchmark · custom prompt</td>") {
		t.Fatal("profile does not label the custom prompt run")
	}
}

// The server's harness table must match the CLI's harness configs, which bench runs report.
func TestHarnessBasesMatchCLIConfigs(t *testing.T) {
	dir := os.Getenv("PUDDLE_CLI_HARNESS_CONFIGS")
	if dir == "" {
		dir = "../cli/internal/harness/configs"
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if len(files) == 0 {
		t.Skip("CLI harness configs are not in this checkout")
	}
	for _, path := range files {
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		var c struct {
			Version        string           `json:"version"`
			NumCtx         int64            `json:"num_ctx"`
			NumPredict     int64            `json:"num_predict"`
			Caps           map[string]int64 `json:"caps"`
			WorkspaceAlias string           `json:"workspace_alias"`
			RunRecords     bool             `json:"run_records"`
			Bench          *struct {
				Presets               map[string]string   `json:"presets"`
				Nudge                 string              `json:"nudge"`
				NudgeUntested         string              `json:"nudge_untested"`
				NudgeEdited           string              `json:"nudge_edited"`
				NudgeThinkingCall     string              `json:"nudge_thinking_call"`
				MaxNudges             int64               `json:"max_nudges"`
				RunTimeoutSeconds     int64               `json:"run_timeout_seconds"`
				RequestTimeoutSeconds int64               `json:"request_timeout_seconds"`
				SamplerSource         string              `json:"sampler_source"`
				Repair                *repairRules        `json:"repair"`
				TokenCount            string              `json:"token_count"`
				ReplyCutThinkingChars int64               `json:"reply_cut_thinking_chars"`
				RepeatFailure         *repeatFailureRules `json:"repeat_failure"`
			} `json:"bench"`
		}
		if e = json.Unmarshal(b, &c); e != nil {
			t.Fatal(e)
		}
		want := harnessBase{c.NumCtx, c.NumPredict, c.Caps["max_turns"], c.Caps["max_model_requests_per_turn"], c.Caps["max_total_tokens"], c.Caps["command_timeout_seconds"]}
		if got, ok := harnessBases[c.Version]; !ok || got != want {
			t.Errorf("harness %s: server has %+v, CLI config %+v", c.Version, got, want)
		}
		rules, isBench := benchHarnesses[c.Version]
		if (c.Bench != nil) != isBench {
			t.Errorf("harness %s: bench harness on one side only", c.Version)
			continue
		}
		if c.Bench != nil && (!reflect.DeepEqual(rules.Presets, c.Bench.Presets) || rules.Nudge != c.Bench.Nudge || rules.NudgeUntested != c.Bench.NudgeUntested || rules.NudgeEdited != c.Bench.NudgeEdited || rules.NudgeThinkingCall != c.Bench.NudgeThinkingCall || rules.MaxNudges != c.Bench.MaxNudges || rules.RunTimeoutSeconds != c.Bench.RunTimeoutSeconds || rules.RequestTimeoutSeconds != c.Bench.RequestTimeoutSeconds || c.Bench.SamplerSource != "model-defaults") {
			t.Errorf("harness %s: server bench rules %+v, CLI %+v", c.Version, rules, *c.Bench)
		}
		if c.Bench != nil && (rules.TokenCount != c.Bench.TokenCount || rules.ReplyCutThinkingChars != c.Bench.ReplyCutThinkingChars) {
			t.Errorf("harness %s: server token_count %q and reply_cut_thinking_chars %d, CLI %q and %d", c.Version, rules.TokenCount, rules.ReplyCutThinkingChars, c.Bench.TokenCount, c.Bench.ReplyCutThinkingChars)
		}
		if c.Bench != nil && !reflect.DeepEqual(rules.Repair, c.Bench.Repair) {
			t.Errorf("harness %s: server repair rules %+v, CLI %+v", c.Version, rules.Repair, c.Bench.Repair)
		}
		if c.Bench != nil && (!reflect.DeepEqual(rules.RepeatFailure, c.Bench.RepeatFailure) || rules.WorkspaceAlias != c.WorkspaceAlias || rules.RunRecords != c.RunRecords) {
			t.Errorf("harness %s: server repeat_failure %+v, workspace_alias %q, run_records %v; CLI %+v, %q, %v", c.Version, rules.RepeatFailure, rules.WorkspaceAlias, rules.RunRecords, c.Bench.RepeatFailure, c.WorkspaceAlias, c.RunRecords)
		}
	}
}

func quietMachine(quiet bool) map[string]any {
	return map[string]any{"machine": map[string]any{"load_max": 2.0, "load_median": 1.2, "samples": 30, "foreign_gpu_procs": 0, "foreign_idle_procs": 1, "quiet": quiet}, "quiet_gate": map[string]any{"waited_ms": 61000, "timed_out": false}}
}

func TestBenchMachineRecord(t *testing.T) {
	env := newBenchEnv(t)
	patch := []byte(fixPatch)
	withExtra := quietMachine(true)
	withExtra["machine"].(map[string]any)["future_field"] = "kept"
	withExtra["future_end_field"] = 1
	quietA := env.bench(env.alice, benchOpts{model: "quiet-model", patch: patch, tokens: 1000, ms: 2000, endFields: withExtra})
	env.bench(env.alice, benchOpts{model: "quiet-model", patch: patch, tokens: 2000, ms: 4000, endFields: quietMachine(true)})
	busy := map[string]any{"machine": map[string]any{"load_max": 14.0, "load_median": 9.5, "samples": 30, "foreign_gpu_procs": 1, "foreign_idle_procs": 0, "quiet": false}, "quiet_gate": map[string]any{"waited_ms": 1800000, "timed_out": true, "reason": "load average 9.5, needs below 6"}}
	busyRun := env.bench(env.bob, benchOpts{model: "quiet-model", patch: []byte(almostPatch), tokens: 3000, ms: 100000, endFields: busy})
	unknown := env.bench(env.bob, benchOpts{model: "quiet-model", patch: patch, tokens: 4000, ms: 50000})
	timedOut := map[string]any{"machine": map[string]any{"load_max": 3.0, "load_median": 1.0, "samples": 5, "foreign_gpu_procs": 0, "quiet": true}, "quiet_gate": map[string]any{"waited_ms": 1800000, "timed_out": true, "reason": "gpu busy"}}
	gateTimedOut := env.bench(env.bob, benchOpts{model: "quiet-model", patch: patch, tokens: 5000, ms: 90000, endFields: timedOut})
	env.bench(env.bob, benchOpts{model: "unknown-model", patch: patch, ms: 3000})
	gateOnly := env.bench(env.bob, benchOpts{model: "unknown-model", patch: patch, ms: 3000, endFields: map[string]any{"quiet_gate": map[string]any{"waited_ms": 0, "timed_out": false}}})
	rows := benchRows(t, env.get("/c/abc-001?preset=minimal"))
	// quiet-model has five runs and ranks; unknown-model has two, so it is provisional.
	if len(rows) != 2 || rows[0].model != "quiet-model" || rows[0].rate != "4/5" || rows[0].compute != "n/a, size unknown" || rows[0].time != "3.0 s" || rows[0].quiet != "2" {
		t.Fatalf("speed must use quiet runs only, solve rate every run, and a model with no parameter count shows no compute: %+v", rows)
	}
	if rows[1].model != "unknown-model" || rows[1].time != "no quiet solve" || rows[1].quiet != "" {
		t.Fatalf("a run without a machine record must not count as quiet: %+v", rows)
	}
	if !strings.Contains(infoTip(env.get("/c/abc-001?preset=minimal"), "How this board works"), "Speed counts only runs on a <a href=\"/about#quiet\" target=\"_top\">quiet machine</a>.") {
		t.Fatal("board explanation does not say speed uses quiet runs")
	}
	// "~" is a no-break space.
	for id, want := range map[string]string{
		quietA:       `<dd class="big">quiet</dd><dd class="machine-why">the machine was quiet for a full minute before the run, and the system load (1-min avg) stayed under 6 during it, by the older rule</dd><dd>recorded before the core check · system load (1-min avg) median 1.2, peak 2.0 over 30 samples · other model apps: 0 busy, 1 idle · waited~1~min~1~s for a quiet minute</dd>`,
		busyRun:      `<dd class="big">busy</dd><dd class="machine-why">the machine never stayed quiet for a full minute before the run: when the 30~min wait ran out, system load (1-min avg) 9.5, needed below 6</dd><dd>recorded before the core check · system load (1-min avg) median 9.5, peak 14.0 over 30 samples · other model apps: 1 busy, 0 idle · waited~30~min for a quiet minute, then ran anyway</dd>`,
		unknown:      `<dd class="big">unknown</dd><dd>not recorded</dd>`,
		gateTimedOut: `<dd class="big">busy</dd><dd class="machine-why">the machine never stayed quiet for a full minute before the run: when the 30~min wait ran out, gpu busy</dd><dd>recorded before the core check · system load (1-min avg) median 1.0, peak 3.0 over 5 samples · other model apps: 0 busy · waited~30~min for a quiet minute, then ran anyway</dd>`,
		gateOnly:     `<dd class="big">unknown</dd><dd>machine not sampled · no wait: the machine had already been quiet for a minute</dd>`,
	} {
		if page := env.get("/r/" + id); !strings.Contains(page, strings.ReplaceAll(want, "~", " ")) {
			t.Errorf("run %s page lacks %s", id, want)
		}
	}
	var quiet sql.NullBool
	var record sql.NullString
	if e := env.db.QueryRow("SELECT machine_quiet,machine FROM runs WHERE id=?", unknown).Scan(&quiet, &record); e != nil || quiet.Valid || record.Valid {
		t.Fatalf("run without a machine record: %v %v %v", quiet, record, e)
	}
	if e := env.db.QueryRow("SELECT machine_quiet,machine FROM runs WHERE id=?", quietA).Scan(&quiet, &record); e != nil || !quiet.Valid || !quiet.Bool || record.String != `{"machine":{"foreign_gpu_procs":0,"foreign_idle_procs":1,"future_field":"kept","load_max":2,"load_median":1.2,"quiet":true,"samples":30},"quiet_gate":{"timed_out":false,"waited_ms":61000}}` {
		t.Fatalf("stored machine record: %v %v %v", quiet, record, e)
	}
	if e := env.db.QueryRow("SELECT machine_quiet FROM runs WHERE id=?", gateTimedOut).Scan(&quiet); e != nil || !quiet.Valid || quiet.Bool {
		t.Fatalf("a quiet machine whose gate timed out must be stored as not quiet: %v %v", quiet, e)
	}
	if e := env.db.QueryRow("SELECT machine_quiet,machine FROM runs WHERE id=?", gateOnly).Scan(&quiet, &record); e != nil || quiet.Valid || record.String != `{"quiet_gate":{"timed_out":false,"waited_ms":0}}` {
		t.Fatalf("a gate without a machine record: %v %v %v", quiet, record, e)
	}
	machine := func(fields map[string]any) map[string]any {
		m := map[string]any{"load_max": 2.0, "load_median": 1.2, "samples": 30, "foreign_gpu_procs": 0, "quiet": true}
		for k, v := range fields {
			if v == nil {
				delete(m, k)
			} else {
				m[k] = v
			}
		}
		return map[string]any{"machine": m}
	}
	for _, tc := range []struct {
		name   string
		fields map[string]any
		want   string
	}{
		{"machine not an object", map[string]any{"machine": "quiet"}, "run.end machine must be an object"},
		{"quiet not a boolean", machine(map[string]any{"quiet": "yes"}), "machine quiet must be a JSON boolean"},
		{"quiet missing", machine(map[string]any{"quiet": nil}), "machine quiet must be a JSON boolean"},
		{"load missing", machine(map[string]any{"load_max": nil}), "machine load_max must be a non-negative number"},
		{"negative samples", machine(map[string]any{"samples": -1}), "machine samples must be a non-negative integer"},
		{"quiet with a busy runner", machine(map[string]any{"foreign_gpu_procs": 1}), "says quiet, but"},
		{"quiet with no samples", machine(map[string]any{"samples": 0}), "says quiet, but"},
		{"gate not an object", map[string]any{"machine": machine(nil)["machine"], "quiet_gate": "waited"}, "quiet_gate must be an object"},
		{"gate without timed_out", map[string]any{"quiet_gate": map[string]any{"waited_ms": 5}}, "quiet_gate must be an object"},
		{"gate timed_out a string", map[string]any{"quiet_gate": map[string]any{"waited_ms": 5, "timed_out": "true"}}, "quiet_gate must be an object"},
		{"gate waited_ms not an integer", map[string]any{"quiet_gate": map[string]any{"waited_ms": 1.5, "timed_out": false}}, "quiet_gate must be an object"},
		{"gate reason not a string", map[string]any{"quiet_gate": map[string]any{"waited_ms": 5, "timed_out": true, "reason": 7}}, "quiet_gate reason must be a string"},
		{"gate reason null", map[string]any{"quiet_gate": map[string]any{"waited_ms": 5, "timed_out": true, "reason": nil}}, "quiet_gate reason must be a string"},
		{"gate waited_ms null", map[string]any{"quiet_gate": map[string]any{"waited_ms": nil, "timed_out": false}}, "quiet_gate must be an object"},
		{"idle runners null", machine(map[string]any{"foreign_idle_procs": json.RawMessage("null")}), "machine foreign_idle_procs must be a non-negative integer"},
		{"busy runners null", machine(map[string]any{"foreign_gpu_procs": json.RawMessage("null")}), "machine foreign_gpu_procs must be a non-negative integer"},
		{"samples null", machine(map[string]any{"samples": json.RawMessage("null")}), "machine samples must be a non-negative integer"},
		{"load median null", machine(map[string]any{"load_median": json.RawMessage("null")}), "machine load_median must be a non-negative number"},
		{"record too large", machine(map[string]any{"note": strings.Repeat("x", 5000)}), "are over 4096 bytes"},
	} {
		status, v := env.post(env.alice, "abc-001", benchTrace(benchOpts{patch: patch, endFields: tc.fields}), patch, "bench", "1")
		failure, _ := v["error"].(map[string]any)
		message, _ := failure["message"].(string)
		if status != 400 || !strings.Contains(message, tc.want) {
			t.Errorf("%s: %d %v, want a message with %q", tc.name, status, v, tc.want)
		}
	}
	// Field names match exactly on the run page as at upload: a case variant such as
	// "Timed_Out" is an unknown field there too, so the page agrees with machine_quiet. Raw
	// JSON keeps each variant after its exact key, where Go's json would let it win.
	variant := map[string]any{
		"machine":    json.RawMessage(`{"load_max":2,"load_median":1.2,"samples":30,"foreign_gpu_procs":0,"quiet":true,"Quiet":false}`),
		"quiet_gate": json.RawMessage(`{"waited_ms":5000,"timed_out":false,"Timed_Out":true,"Reason":"gpu busy"}`),
	}
	variantRun := env.bench(env.alice, benchOpts{model: "variant-model", patch: patch, ms: 3000, endFields: variant})
	if e := env.db.QueryRow("SELECT machine_quiet FROM runs WHERE id=?", variantRun).Scan(&quiet); e != nil || !quiet.Valid || !quiet.Bool {
		t.Fatalf("case-variant keys changed machine_quiet: %v %v", quiet, e)
	}
	if page := env.get("/r/" + variantRun); !strings.Contains(page, `<dd class="big">quiet</dd>`) || !strings.Contains(page, "waited 5 s for a quiet minute</dd>") || strings.Contains(page, "ran anyway") {
		t.Errorf("run page reads case-variant keys: %s", page)
	}
}

// A freestyle run left in the database (before admin scrap-freestyle, or made by admin
// demo-submit) shows on no board: the home row and the challenge page count bench runs only.
func TestFreestyleRunsStayOffBoards(t *testing.T) {
	env := newBenchEnv(t)
	free := env.freestyle("alice", []byte(fixPatch), 5000, "free-model")
	env.g.processNext(context.Background())
	env.bench(env.bob, benchOpts{model: "bench-only-model", tokens: 900, patch: []byte(fixPatch)})
	env.bench(env.bob, benchOpts{model: "bench-only-model", tokens: 1100, patch: []byte(almostPatch)})
	home := env.get("/")
	row := home[strings.Index(home, `href="/c/abc-001"`):]
	row = row[:strings.Index(row, "</tr>")]
	for _, want := range []string{"50.0%<small>1 of 2 passed</small>", "<td class=\"mono\">900<small>"} {
		if !strings.Contains(row, want) {
			t.Fatalf("home row lacks %q: %s", want, row)
		}
	}
	if strings.Contains(home, "free-model") || strings.Contains(home, "5,000") {
		t.Fatal("home counts the freestyle run")
	}
	page := env.get("/c/abc-001")
	if strings.Contains(page, "free-model") || strings.Contains(page, "Alice") || !strings.Contains(page, "1 of 2 benchmark runs solved (50.0%)") {
		t.Fatal("challenge page shows or counts the freestyle run")
	}
	if run := env.get("/r/" + free); !strings.Contains(run, "<dt>Board rank</dt><dd><span class=\"muted\">not ranked: the boards count benchmark runs only</span></dd>") || strings.Contains(run, "fewest tokens</dd>") {
		t.Fatal("a freestyle run page shows a board rank")
	}
}

func TestBenchBoardCountsOnlyGradedRuns(t *testing.T) {
	env := newBenchEnv(t)
	patch := []byte(fixPatch)
	env.bench(env.alice, benchOpts{patch: patch})
	rejected := env.bench(env.alice, benchOpts{patch: patch})
	if _, e := env.db.Exec("UPDATE runs SET status='rejected' WHERE id=?", rejected); e != nil {
		t.Fatal(e)
	}
	if status, v := env.post(env.alice, "abc-001", benchTrace(benchOpts{patch: patch}), patch, "bench", "1"); status != 202 {
		t.Fatalf("queued bench upload: %d %v", status, v)
	}
	if status, v := env.post(env.alice, "abc-001", benchTrace(benchOpts{patch: []byte(almostPatch)}), []byte(almostPatch), "bench", "1"); status != 202 {
		t.Fatalf("queued bench upload: %d %v", status, v)
	}
	if rows := benchRows(t, env.get("/c/abc-001?preset=minimal")); len(rows) != 1 || rows[0].rate != "1/1" {
		t.Fatalf("queued and rejected runs must not count: %+v", rows)
	}
}

// thoughtReply is an llm.response that carries thinking text and counts nothing.
var thoughtReply = map[string]any{"event": "llm.response", "text": "Done.", "thinking": "Let me check the tests.", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0}

func TestBenchBoardSplitsThinking(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch)})
	env.bench(env.alice, benchOpts{patch: []byte(almostPatch), think: true, late: []map[string]any{thoughtReply}})
	page := env.get("/c/abc-001?preset=minimal")
	if rows := benchRows(t, page); len(rows) != 2 || rows[0].rate != "1/1" || rows[1].rate != "0/1" || strings.Count(page, `<span class="tag thinking">thinking</span>`) != 1 {
		t.Fatalf("thinking on and off must be separate rows: %+v", rows)
	}
}

// think true is what the CLI asked for (the engine listed the model as able to think), not a
// sign that the model thought: a row is tagged thinking only when one of its runs has thinking
// text, while think stays in the row key.
func TestBenchBoardThinkingTagNeedsThinkingText(t *testing.T) {
	env := newBenchEnv(t)
	quiet := env.bench(env.alice, benchOpts{model: "qwen3:4b-instruct", patch: []byte(fixPatch), think: true})
	env.bench(env.alice, benchOpts{model: "qwen3:4b-instruct", patch: []byte(almostPatch)})
	thought := env.bench(env.alice, benchOpts{model: "qwen3:8b", patch: []byte(fixPatch), think: true, late: []map[string]any{thoughtReply}})
	env.bench(env.alice, benchOpts{model: "qwen3:8b", patch: []byte(almostPatch), think: true})
	tag := `<span class="tag thinking">thinking</span>`
	page := env.get("/c/abc-001?preset=minimal")
	if rows := benchRows(t, page); len(rows) != 3 || strings.Count(page, tag) != 1 || !strings.Contains(page, "<span>qwen3:8b</span></a></span> "+tag) || strings.Contains(page, "<span>qwen3:4b-instruct</span></a></span> "+tag) {
		t.Fatalf("only the qwen3:8b row, whose runs include thinking text, must be tagged thinking: %+v", rows)
	}
	// The /bench ranking, like the leaderboard, leaves the tag out; its rows stay split by think.
	if page = env.get("/bench"); len(benchRows(t, page)) != 3 || strings.Contains(page, tag) {
		t.Fatalf("/bench keeps the 3 rows and shows no thinking tag: %+v", benchRows(t, page))
	}
	var seen []sql.NullBool
	for _, id := range []string{quiet, thought} {
		var v sql.NullBool
		if e := env.db.QueryRow("SELECT thinking_seen FROM runs WHERE id=?", id).Scan(&v); e != nil {
			t.Fatal(e)
		}
		seen = append(seen, v)
	}
	if !seen[0].Valid || seen[0].Bool || !seen[1].Valid || !seen[1].Bool {
		t.Fatalf("thinking_seen stored as %+v, want 0 then 1", seen)
	}
	// A run stored before migration 021 has no thinking_seen and keeps the tag its think gave it.
	if _, e := env.db.Exec("UPDATE runs SET thinking_seen=NULL WHERE id=?", quiet); e != nil {
		t.Fatal(e)
	}
	if page := env.get("/c/abc-001?preset=minimal"); strings.Count(page, tag) != 2 || !strings.Contains(page, "<span>qwen3:4b-instruct</span></a></span> "+tag) {
		t.Fatal("a think run stored before migration 021 must keep its thinking tag")
	}
}

func TestBenchMaxReplyTokensOverride(t *testing.T) {
	env := newBenchEnv(t)
	source := fixtureChallenge(t)
	yaml := "id: abc-003\ntitle: Fix it abc-003\ndifficulty: easy\ndescription: description.md\nnode_version: 22.20.0\nallowed_paths: [src/]\nfeatured_model: qwen3:4b-instruct\nharness_version: 0.1.0-dev\nmax_reply_tokens: 4096\n"
	if e := os.WriteFile(filepath.Join(source, "challenge.yaml"), []byte(yaml), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := publishChallenge(context.Background(), env.c, env.db, source, func(context.Context, string, string, string) error { return nil }); e != nil {
		t.Fatal(e)
	}
	patch := []byte(fixPatch)
	status, v := env.post(env.alice, "abc-003", benchTrace(benchOpts{challenge: "abc-003", patch: patch}), patch, "bench", "1")
	if message, _ := v["error"].(map[string]any)["message"].(string); status != 400 || !strings.Contains(message, "num_predict 2048 does not match the challenge's 4096") {
		t.Fatalf("harness num_predict on a max_reply_tokens challenge: %d %v", status, v)
	}
	long := map[string]any{"event": "llm.response", "text": "More.", "prompt_eval_count": 0, "eval_count": 4000, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0}
	env.bench(env.alice, benchOpts{challenge: "abc-003", patch: patch, start: map[string]any{"num_predict": 4096, "reply_cap": 4096}, late: []map[string]any{long}})
}

// Parallel uploads cannot pass the bench queue cap: the count and the insert are one statement.
func TestBenchQueueCapHoldsUnderParallelUploads(t *testing.T) {
	env := newBenchEnv(t)
	defer func(n int) { maxQueuedBench = n }(maxQueuedBench)
	maxQueuedBench = 3
	patch := []byte(fixPatch)
	traces := make([][]byte, 30)
	for i := range traces {
		traces[i] = benchTrace(benchOpts{patch: patch})
	}
	statuses := make([]int, len(traces))
	var wg sync.WaitGroup
	for i, trace := range traces {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i], _ = env.post(env.alice, "abc-001", trace, patch, "bench", "1")
		}()
	}
	wg.Wait()
	counts := map[int]int{}
	for _, status := range statuses {
		counts[status]++
	}
	var queued int
	if e := env.db.QueryRow("SELECT COUNT(*) FROM runs WHERE user_id=(SELECT user_id FROM runs LIMIT 1) AND status='queued'").Scan(&queued); e != nil {
		t.Fatal(e)
	}
	if counts[202] != 3 || counts[429] != 27 || queued != 3 {
		t.Fatalf("30 parallel uploads with a cap of 3: statuses %v, %d queued; want 3 accepted and 3 queued", counts, queued)
	}
	entries, e := os.ReadDir(filepath.Join(env.c.dataDir, "runs"))
	if e != nil || len(entries) != 3 {
		t.Fatalf("refused uploads must leave no run directory: %d entries, %v", len(entries), e)
	}
}

// When Docker does not answer, the run goes back to the queue (not rejected, so a Docker outage
// does not reject the whole queue in milliseconds) and the grader waits longer each time.
func TestGraderRequeuesWhenDockerIsDown(t *testing.T) {
	env := newBenchEnv(t)
	env.g.grade = func(context.Context, string, string, []byte) (gradingResult, error) {
		return gradingResult{}, gradeError{"docker_unavailable", io.EOF}
	}
	status, v := env.post(env.alice, "abc-001", benchTrace(benchOpts{patch: []byte(fixPatch)}), []byte(fixPatch), "bench", "1")
	if status != 202 {
		t.Fatalf("upload: %d %v", status, v)
	}
	id := v["run_id"].(string)
	if done, e := env.g.processNext(context.Background()); done || !errors.Is(e, errDockerDown) {
		t.Fatalf("processNext with Docker down: %v %v, want errDockerDown", done, e)
	}
	var runStatus string
	var claimed, completed sql.NullInt64
	var code sql.NullString
	env.db.QueryRow("SELECT status,claimed_at,completed_at,error_code FROM runs WHERE id=?", id).Scan(&runStatus, &claimed, &completed, &code)
	if runStatus != "queued" || claimed.Valid || completed.Valid || code.String != "" {
		t.Fatalf("run after Docker was down: %s claimed %v completed %v code %q, want queued", runStatus, claimed, completed, code.String)
	}
	var waits []time.Duration
	for wait := time.Duration(0); len(waits) < 6; {
		wait = nextDockerBackoff(wait)
		waits = append(waits, wait)
	}
	if want := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 5 * time.Minute, 5 * time.Minute}; !reflect.DeepEqual(waits, want) {
		t.Fatalf("backoff %v, want %v", waits, want)
	}
	// The loop backs off between attempts and grades the run once Docker answers.
	defer func(start, max time.Duration) { dockerBackoffStart, dockerBackoffMax = start, max }(dockerBackoffStart, dockerBackoffMax)
	dockerBackoffStart, dockerBackoffMax = 20*time.Millisecond, 80*time.Millisecond
	var mu sync.Mutex
	var attempts []time.Time
	env.g.grade = func(context.Context, string, string, []byte) (gradingResult, error) {
		mu.Lock()
		defer mu.Unlock()
		attempts = append(attempts, time.Now())
		if len(attempts) <= 4 {
			return gradingResult{}, gradeError{"docker_unavailable", io.EOF}
		}
		return gradingResult{3, 3, 6, 6, 0}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { env.g.loop(ctx); close(stopped) }()
	deadline := time.Now().Add(10 * time.Second)
	for runStatus != "passed" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		env.db.QueryRow("SELECT status FROM runs WHERE id=?", id).Scan(&runStatus)
	}
	cancel()
	<-stopped
	if runStatus != "passed" {
		t.Fatalf("run %s once Docker answered, want passed", runStatus)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(attempts) != 5 {
		t.Fatalf("%d grading attempts, want 5", len(attempts))
	}
	for i, want := range []time.Duration{20, 40, 80, 80} {
		if gap := attempts[i+1].Sub(attempts[i]); gap < want*time.Millisecond {
			t.Fatalf("attempt %d came %s after the one before, want at least %dms", i+2, gap, want)
		}
	}
}

// Runs whose sampler settings differ (the seed aside) never share a board row, and the rows of
// a model with more than one sampler carry a short sampler marker.
func TestBenchSamplerSplitsRows(t *testing.T) {
	env := newBenchEnv(t)
	sampler := func(seed int64, settings map[string]any) map[string]any {
		out := map[string]any{"seed": seed}
		for k, v := range settings {
			out[k] = v
		}
		return out
	}
	for i := range 2 {
		seed := int64(7000 + i)
		// Key order and number spelling do not matter, only the settings.
		env.bench(env.alice, benchOpts{patch: []byte(fixPatch), seed: seed, start: map[string]any{"sampler": json.RawMessage(fmt.Sprintf(`{"top_k":20,"seed":%d,"temperature":0.60}`, seed))}})
	}
	env.bench(env.bob, benchOpts{patch: []byte(almostPatch), tokens: 9000, seed: 7002, start: map[string]any{"sampler": sampler(7002, map[string]any{"temperature": 1.0, "top_k": 20})}})
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), model: "other-model", seed: 7003})
	rows := benchRows(t, env.get("/c/abc-001?preset=minimal"))
	if len(rows) != 3 {
		t.Fatalf("rows %+v, want 3 (two samplers of qwen3:8b, one other-model)", rows)
	}
	var defaults, warm parsedRow
	for _, r := range rows {
		switch {
		case r.model == "other-model":
			if r.sampler != "" {
				t.Fatalf("a model with one sampler shows a marker: %+v", r)
			}
		case r.rate == "2/2":
			defaults = r
		case r.rate == "0/1":
			warm = r
		default:
			t.Fatalf("unexpected row %+v", r)
		}
	}
	want := func(settings string) string {
		sum := sha256.Sum256([]byte(settings))
		return "sampler " + hex.EncodeToString(sum[:])[:6]
	}
	if defaults.sampler != want(`{"temperature":0.6,"top_k":20}`) || defaults.samplerTitle != "temperature 0.60 · top_k 20" {
		t.Fatalf("default sampler row %+v", defaults)
	}
	if warm.sampler != want(`{"temperature":1,"top_k":20}`) || warm.samplerTitle != "temperature 1 · top_k 20" {
		t.Fatalf("second sampler row %+v", warm)
	}
	var stored []string
	rowsDB, e := env.db.Query("SELECT sampler_sha256 FROM runs WHERE model_name='qwen3:8b' ORDER BY seed")
	if e != nil {
		t.Fatal(e)
	}
	for rowsDB.Next() {
		var sha string
		rowsDB.Scan(&sha)
		stored = append(stored, sha)
	}
	rowsDB.Close()
	if len(stored) != 3 || stored[0] != stored[1] || stored[0] == stored[2] || len(stored[0]) != 64 {
		t.Fatalf("stored sampler hashes %v", stored)
	}
	// A run stored before migration 020 has no hash; the board hashes its sampler instead.
	if _, e = env.db.Exec("UPDATE runs SET sampler_sha256=NULL WHERE model_name='qwen3:8b' AND seed=7000"); e != nil {
		t.Fatal(e)
	}
	if again := benchRows(t, env.get("/c/abc-001?preset=minimal")); !reflect.DeepEqual(again, rows) {
		t.Fatalf("rows after clearing a stored hash %+v, want %+v", again, rows)
	}
}

// A long quiet-gate reason is cut on a character boundary: 200 characters and "...", never
// half of a multi-byte character, both in the Machine card's line (a run with no machine
// sample) and in the reason under quiet or busy.
func TestMachineTextCutsReasonByCharacter(t *testing.T) {
	record := `{"quiet_gate":{"waited_ms":1000,"timed_out":true,"reason":"` + strings.Repeat("€", 300) + `"}}`
	text := machineText(sql.NullString{String: record, Valid: true})
	if !utf8.ValidString(text) || !strings.Contains(text, "("+strings.Repeat("€", 200)+"...)") || strings.Count(text, "€") != 200 {
		t.Fatalf("reason cut badly: %q", text)
	}
	short := `{"quiet_gate":{"waited_ms":1000,"timed_out":true,"reason":"` + strings.Repeat("€", 200) + `"}}`
	if text = machineText(sql.NullString{String: short, Valid: true}); !strings.HasSuffix(text, "("+strings.Repeat("€", 200)+")") {
		t.Fatalf("a 200-character reason must be shown whole: %q", text)
	}
	sampled := `{"machine":{"load_max":1,"load_median":1,"other_cpu_max":10,"other_cpu_median":5,"samples":3,"foreign_gpu_procs":0,"quiet":true},"quiet_gate":{"waited_ms":1000,"timed_out":true,"reason":"` + strings.Repeat("€", 300) + `"}}`
	if why := machineWhy(sql.NullString{String: sampled, Valid: true}); !utf8.ValidString(why) || !strings.HasSuffix(why, strings.Repeat("€", 200)+"...") || strings.Count(why, "€") != 200 {
		t.Fatalf("reason under busy cut badly: %q", why)
	}
}

// Harness 0.2.3-dev has a nudge for each test state and tells the model when the reply cap cut
// a reply before any tool call; older harnesses keep the one nudge.
func TestBenchStateNudgesAndReplyCut(t *testing.T) {
	env := newBenchEnv(t)
	patch := []byte(fixPatch)
	untested := "The tests have not run yet. Run them and keep working until they all pass."
	edited := "You edited files after the last test run. Run the tests again and keep working until they all pass."
	rules023 := map[string]any{"nudge": benchNudge, "nudge_untested": untested, "nudge_edited": edited, "max_nudges": 3, "run_timeout_seconds": 900, "request_timeout_seconds": 600}
	cut := "Your reply reached the 2048-token limit before any tool call. Call a tool now."
	cutReply := []map[string]any{
		{"event": "llm.response", "text": "Let me think", "prompt_eval_count": 100, "eval_count": 2048, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0, "done_reason": "length"},
		{"event": "llm.reply_cut", "text": cut, "reply_cap": 2048},
	}
	id := env.bench(env.alice, benchOpts{harness: "0.2.3-dev", patch: patch, start: map[string]any{"bench_rules": rules023}, nudges: []string{untested, benchNudge, edited}, late: cutReply})
	run := env.get("/r/" + id)
	for _, want := range []string{"0.2.3-dev", "HARNESS · REPLY CUT", html.EscapeString(cut), html.EscapeString(untested), html.EscapeString(edited), `<dt>Nudges</dt><dd class="big">3</dd>`} {
		if !strings.Contains(run, want) {
			t.Errorf("0.2.3-dev run page lacks %q", want)
		}
	}
	refused := []struct {
		name string
		o    benchOpts
		want string
	}{
		{"0.2.3-dev without the state nudges in bench_rules", benchOpts{harness: "0.2.3-dev"}, "bench_rules do not match"},
		{"0.2.3-dev with an edited state nudge", benchOpts{harness: "0.2.3-dev", start: map[string]any{"bench_rules": map[string]any{"nudge": benchNudge, "nudge_untested": untested + " Look in src/a.js.", "nudge_edited": edited, "max_nudges": 3, "run_timeout_seconds": 900, "request_timeout_seconds": 600}}}, "bench_rules do not match"},
		{"0.2.3-dev with an unknown nudge", benchOpts{harness: "0.2.3-dev", start: map[string]any{"bench_rules": rules023}, nudges: []string{"Look in src/a.js."}}, "not a frozen nudge"},
		{"0.2.3-dev with too many state nudges", benchOpts{harness: "0.2.3-dev", start: map[string]any{"bench_rules": rules023}, nudges: []string{untested, edited, benchNudge, benchNudge}}, "4 nudges, harness 0.2.3-dev allows 3"},
		{"0.2.2-dev with a state nudge", benchOpts{harness: "0.2.2-dev", nudges: []string{untested}}, "not a frozen nudge"},
		{"0.2.2-dev reporting state nudges", benchOpts{harness: "0.2.2-dev", start: map[string]any{"bench_rules": rules023}}, "bench_rules do not match"},
	}
	for _, tc := range refused {
		tc.o.patch = patch
		status, v := env.post(env.alice, "abc-001", benchTrace(tc.o), patch, "bench", "1")
		failure, _ := v["error"].(map[string]any)
		message, _ := failure["message"].(string)
		if status != 400 || !strings.Contains(message, tc.want) {
			t.Errorf("%s: %d %v, want a message with %q", tc.name, status, v, tc.want)
		}
	}
}

// Harness 0.2.4-dev opens the nudge with a line saying the tool call was inside the thinking,
// then sends the usual state nudge; the line exists in 0.2.4-dev only, and never alone.
func TestBenchThinkingCallNudge(t *testing.T) {
	env := newBenchEnv(t)
	patch := []byte(fixPatch)
	untested := benchRules023.NudgeUntested
	edited := benchRules023.NudgeEdited
	thinking := "Your tool call was inside your thinking, so it was not run. Call the tool outside your thinking."
	rules023 := map[string]any{"nudge": benchNudge, "nudge_untested": untested, "nudge_edited": edited, "max_nudges": 3, "run_timeout_seconds": 900, "request_timeout_seconds": 600}
	rules024 := map[string]any{"nudge": benchNudge, "nudge_untested": untested, "nudge_edited": edited, "nudge_thinking_call": thinking, "max_nudges": 3, "run_timeout_seconds": 900, "request_timeout_seconds": 600}
	id := env.bench(env.alice, benchOpts{harness: "0.2.4-dev", patch: patch, start: map[string]any{"bench_rules": rules024}, nudges: []string{thinking + " " + untested, edited, thinking + " " + benchNudge}})
	run := env.get("/r/" + id)
	for _, want := range []string{"0.2.4-dev", html.EscapeString(thinking + " " + untested), html.EscapeString(thinking + " " + benchNudge), `<dt>Nudges</dt><dd class="big">3</dd>`} {
		if !strings.Contains(run, want) {
			t.Errorf("0.2.4-dev run page lacks %q", want)
		}
	}
	env.bench(env.alice, benchOpts{harness: "0.2.4-dev", patch: patch, start: map[string]any{"bench_rules": rules024}, nudges: []string{untested, thinking + " " + edited}})
	env.bench(env.alice, benchOpts{harness: "0.2.3-dev", patch: patch, start: map[string]any{"bench_rules": rules023}, nudges: []string{untested, benchNudge, edited}})
	without := map[string]any{}
	for k, v := range rules024 {
		without[k] = v
	}
	delete(without, "nudge_thinking_call")
	changed := map[string]any{}
	for k, v := range rules024 {
		changed[k] = v
	}
	changed["nudge_thinking_call"] = thinking + " Look in src/a.js."
	refused := []struct {
		name string
		o    benchOpts
		want string
	}{
		{"0.2.4-dev with the thinking line before another text", benchOpts{harness: "0.2.4-dev", start: map[string]any{"bench_rules": rules024}, nudges: []string{thinking + " Look in src/a.js."}}, "not a frozen nudge"},
		{"0.2.4-dev with the thinking line alone", benchOpts{harness: "0.2.4-dev", start: map[string]any{"bench_rules": rules024}, nudges: []string{thinking}}, "not a frozen nudge"},
		{"0.2.4-dev with the thinking line and no space", benchOpts{harness: "0.2.4-dev", start: map[string]any{"bench_rules": rules024}, nudges: []string{thinking + untested}}, "not a frozen nudge"},
		{"0.2.4-dev with the thinking line twice", benchOpts{harness: "0.2.4-dev", start: map[string]any{"bench_rules": rules024}, nudges: []string{thinking + " " + thinking + " " + untested}}, "not a frozen nudge"},
		{"0.2.4-dev with the thinking line after the state nudge", benchOpts{harness: "0.2.4-dev", start: map[string]any{"bench_rules": rules024}, nudges: []string{untested + " " + thinking}}, "not a frozen nudge"},
		{"0.2.4-dev with too many nudges", benchOpts{harness: "0.2.4-dev", start: map[string]any{"bench_rules": rules024}, nudges: []string{thinking + " " + untested, edited, benchNudge, thinking + " " + benchNudge}}, "4 nudges, harness 0.2.4-dev allows 3"},
		{"0.2.4-dev without nudge_thinking_call in bench_rules", benchOpts{harness: "0.2.4-dev", start: map[string]any{"bench_rules": without}}, "bench_rules do not match"},
		{"0.2.4-dev with an edited nudge_thinking_call", benchOpts{harness: "0.2.4-dev", start: map[string]any{"bench_rules": changed}}, "bench_rules do not match"},
		{"0.2.3-dev with a thinking-call nudge", benchOpts{harness: "0.2.3-dev", start: map[string]any{"bench_rules": rules023}, nudges: []string{thinking + " " + untested}}, "not a frozen nudge"},
		{"0.2.3-dev reporting nudge_thinking_call", benchOpts{harness: "0.2.3-dev", start: map[string]any{"bench_rules": rules024}}, "bench_rules do not match"},
		{"0.2.2-dev with a thinking-call nudge", benchOpts{harness: "0.2.2-dev", nudges: []string{thinking + " " + benchNudge}}, "not a frozen nudge"},
	}
	for _, tc := range refused {
		tc.o.patch = patch
		status, v := env.post(env.alice, "abc-001", benchTrace(tc.o), patch, "bench", "1")
		failure, _ := v["error"].(map[string]any)
		message, _ := failure["message"].(string)
		if status != 400 || !strings.Contains(message, tc.want) {
			t.Errorf("%s: %d %v, want a message with %q", tc.name, status, v, tc.want)
		}
	}
}
