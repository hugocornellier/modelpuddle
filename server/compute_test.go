package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Least compute: nominal FLOPs (2 × active parameters × tokens) rank the board, with Fastest
// first, Least compute second and Fewest tokens third; the run page shows the datapoint and
// the home page the best value.
func TestLeastComputeBoardAndRunPage(t *testing.T) {
	c, db, first := deleteFixture(t)
	if _, e := db.Exec("UPDATE runs SET mode='blind',completed_at=1700000005000000000,inference_ms=10000,inference_source='measured',total_params=27000000000,active_params=27000000000 WHERE id=?", first); e != nil {
		t.Fatal(e)
	}
	for _, u := range []string{"bob", "carol"} {
		if _, e := db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES(?,?,?,?,1)", u, u, u+"@private.test", strings.ToUpper(u)); e != nil {
			t.Fatal(e)
		}
	}
	add := func(id, user string, tokens int64, active, ms sql.NullInt64, at int64) {
		t.Helper()
		if _, e := db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,mode,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,completed_at,inference_ms,inference_source,total_params,active_params) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", id, "abc-001", user, "passed", "blind", tokens-20, 20, tokens, 1, "moe-model", "Q4", "digest", "v1", at, at, ms, "measured", sql.NullInt64{Int64: 30000000000, Valid: active.Valid}, active); e != nil {
			t.Fatal(e)
		}
	}
	some := func(n int64) sql.NullInt64 { return sql.NullInt64{Int64: n, Valid: true} }
	bob, bobWorse, carol := strings.Repeat("b", 24), strings.Repeat("c", 24), strings.Repeat("d", 24)
	add(bob, "bob", 1000, some(3000000000), some(5000), 1700000001000000000)
	add(bobWorse, "bob", 2000, some(3000000000), some(4000), 1700000002000000000)
	add(carol, "carol", 50, sql.NullInt64{}, sql.NullInt64{}, 1700000003000000000)
	asBoardRuns(t, db)
	for _, id := range []string{first, carol} {
		dir := filepath.Join(c.dataDir, "runs", id)
		if e := os.MkdirAll(dir, 0770); e != nil {
			t.Fatal(e)
		}
		for name, body := range map[string]string{"trace.jsonl": "trace", "final.patch": "patch"} {
			if e := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); e != nil {
				t.Fatal(e)
			}
		}
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	get := func(path string) string {
		t.Helper()
		res, e := http.Get(srv.URL + path)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d %s", path, res.StatusCode, body)
		}
		return string(body)
	}
	home := get("/c/abc-001")
	nav := home[strings.Index(home, `aria-label="Ranking"`):]
	nav = nav[:strings.Index(nav, "</nav>")]
	fastest, compute, tokens := strings.Index(nav, ">Fastest</a>"), strings.Index(nav, ">Least compute</a>"), strings.Index(nav, ">Fewest tokens</a>")
	if fastest < 0 || compute < 0 || tokens < 0 || !(fastest < compute && compute < tokens) {
		t.Fatalf("sort tabs must be Fastest, Least compute, Fewest tokens: %s", nav)
	}
	if !strings.Contains(nav, `sort=time" data-turbo-frame="leaderboard" aria-current="page">Fastest</a>`) || !strings.Contains(home, "<th>Inference</th>") {
		t.Fatalf("Fastest must be the default category: %s", nav)
	}
	if strings.Index(home, "/r/"+bobWorse) < 0 || strings.Index(home, "/r/"+bobWorse) > strings.Index(home, "/r/"+first) || strings.Contains(home, "/r/"+carol) {
		t.Fatal("fastest board should rank moe-model's 4.0 s run (bob's) first and leave carol (no measured time) off")
	}
	board := get("/c/abc-001?sort=compute")
	if !strings.Contains(board, "<th>Rank</th><th>Model</th><th>Compute</th><th>Quant</th>") || !strings.Contains(infoTip(board, "How this board works"), "nominal compute</a>: 2 × active parameters × tokens") {
		t.Fatalf("compute board header or explanation missing: %s", board)
	}
	// first: 2 × 27e9 × 100 = 5.4 TFLOP; bob: 2 × 3e9 × 1000 = 6.0 TFLOP; bob's other run is 12 TFLOP.
	if strings.Index(board, "/r/"+first) > strings.Index(board, "/r/"+bob) || strings.Contains(board, "/r/"+bobWorse) || strings.Contains(board, "/r/"+carol) {
		t.Fatal("compute board order wrong: fixture run, then moe-model's best (bob's); carol has no parameter count")
	}
	for _, want := range []string{`<span class="token-value mono">5.4 TFLOP</span><span class="token-split mono score-secondary">100 tokens</span><span class="token-split mono score-secondary">27.0B active params</span>`, `<span class="token-value mono">6.0 TFLOP</span>`, `3.0B active params`, "5.4 TFLOP · 100 tokens", `sort=compute" data-turbo-frame="leaderboard" aria-current="page">Least compute</a>`} {
		if !strings.Contains(board, want) {
			t.Fatalf("compute board lacks %q: %s", want, board)
		}
	}
	if strings.Contains(board, "<th>Hardware</th>") {
		t.Fatal("compute board must not show hardware")
	}
	records, e := a.recordHistorySorted("abc-001", "", "compute")
	if e != nil || len(records) != 2 || records[0].ComputeText != "6.0 TFLOP" || records[1].ComputeText != "5.4 TFLOP" || records[1].Improvement != "0.6 TFLOP" {
		t.Fatalf("compute record history wrong: %+v %v", records, e)
	}
	run := get("/r/" + first)
	for _, want := range []string{"<dt>Compute · nominal</dt><dd class=\"big\">5.4 TFLOP</dd><dd>27.0B active params</dd>", `<dt>Board rank</dt><dd><a class="mono" href="/c/abc-001?sort=time">#2</a> fastest</dd><dd><a class="mono" href="/c/abc-001?sort=compute">#1</a> least compute</dd><dd><a class="mono" href="/c/abc-001?sort=tokens">#2</a> fewest tokens</dd>`} {
		if !strings.Contains(run, want) {
			t.Fatalf("run page lacks %q: %s", want, run)
		}
	}
	if page := get("/r/" + carol); !strings.Contains(page, `<dd class="big">n/a</dd><dd>active parameter count unknown</dd>`) || !strings.Contains(page, `<dd><span class="muted">least compute: not ranked, active parameter count unknown</span></dd><dd><a class="mono" href="/c/abc-001?sort=tokens">#1</a> fewest tokens</dd>`) {
		t.Fatalf("run without parameters wrong: %s", page)
	}
	index := get("/")
	if !strings.Contains(index, "<th>Fastest</th><th>Least compute</th><th>Fewest tokens</th>") || !strings.Contains(index, `<td class="mono">4.0 s</td><td class="mono">5.4 TFLOP</td><td class="mono">50</td>`) || !strings.Contains(index, "rank by inference time, by nominal compute, or by tokens") {
		t.Fatalf("home columns wrong: %s", index)
	}
	if res, e := http.Get(srv.URL + "/c/abc-001?sort=flops"); e != nil || res.StatusCode != 400 {
		t.Fatal("unknown sort must be rejected")
	}
}

// Parameter counts come from the trace's model identity when the CLI reports them; otherwise
// from the known-model table by digest, then by name. Malformed counts reject the trace.
func TestComputeParamsFromIdentityAndKnownModels(t *testing.T) {
	c, db, _ := deleteFixture(t)
	patch := []byte(fixPatch)
	withParams := func(total, active any) []byte {
		trace := makeTrace("abc-001", patch, 1000, 1, "some-model")
		return bytes.Replace(trace, []byte(`"digest":"sha256:fake"`), append([]byte(`"digest":"sha256:fake","total_params":`), []byte(jsonText(total)+`,"active_params":`+jsonText(active))...), 1)
	}
	digest := patchHashHex(patch)
	s, e := parseTrace(withParams(30000000000, 3000000000), "abc-001", digest)
	if e != nil || !s.ActiveParams.Valid || s.ActiveParams.Int64 != 3000000000 || s.TotalParams.Int64 != 30000000000 {
		t.Fatalf("identity params not parsed: %+v %v", s, e)
	}
	if s, e = parseTrace(withParams(nil, nil), "abc-001", digest); e != nil || s.ActiveParams.Valid || s.TotalParams.Valid {
		t.Fatalf("null params must be unknown: %+v %v", s, e)
	}
	if s, e = parseTrace(makeTrace("abc-001", patch, 1000, 1, "some-model"), "abc-001", digest); e != nil || s.ActiveParams.Valid {
		t.Fatalf("absent params must be unknown: %+v %v", s, e)
	}
	for _, bad := range [][]byte{withParams(30000000000, -1), withParams("x", 1), withParams(10, 20)} {
		if _, e = parseTrace(bad, "abc-001", digest); e == nil {
			t.Fatal("malformed params accepted")
		}
	}
	// Stored runs fall back to the known-model table (name match here, the digest is fake).
	id, e := storeRun(c, db, "abc-001", "user", "queued", "blind", makeTrace("abc-001", patch, 1000, 1, "qwen3:8b"), patch, score{Model: "qwen3:8b", Digest: "sha256:fake", Harness: "v1", In: 980, Out: 20, Total: 1000, Turns: 1})
	if e != nil {
		t.Fatal(e)
	}
	var active, flops sql.NullInt64
	if e = db.QueryRow("SELECT active_params,compute_flops FROM runs WHERE id=?", id).Scan(&active, &flops); e != nil || active.Int64 != 8190735360 || flops.Int64 != 2*8190735360*1000 {
		t.Fatalf("known model not filled: %v %v %v", active, flops, e)
	}
	id, e = storeRun(c, db, "abc-001", "user", "queued", "blind", makeTrace("abc-001", patch, 1000, 1, "mystery"), patch, score{Model: "mystery", Digest: "sha256:fake", Harness: "v1", In: 980, Out: 20, Total: 1000, Turns: 1})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.QueryRow("SELECT active_params,compute_flops FROM runs WHERE id=?", id).Scan(&active, &flops); e != nil || active.Valid || flops.Valid {
		t.Fatalf("unknown model must stay null: %v %v %v", active, flops, e)
	}
	known, ok := knownParams("sha256:17052f91a42e97930aa6e28a6c6c06a983e6a58dbb00434885a0cf5313e376f7", "renamed")
	if !ok || known.Name != "gpt-oss:20b" || known.ActiveParams >= known.TotalParams {
		t.Fatalf("digest lookup wrong: %+v %v", known, ok)
	}
	if _, ok = knownParams("", "north-mini-code-1.0"); !ok {
		t.Fatal("name lookup must accept a missing :latest")
	}
	if formatCompute(sql.NullInt64{Int64: 1038000000000000, Valid: true}) != "1,038 TFLOP" || formatCompute(sql.NullInt64{}) != "·" || formatParams(3353032704) != "3.4B" || formatParams(350000000) != "350M" {
		t.Fatal("compute formatting wrong")
	}
}

// Every model with graded bench runs on modelpuddle.com is in the known-model table, found
// by the digest its runs report and by name; gemma4:e2b's per-layer embedding lookup table
// is not active, and no dense model counts fewer active than total.
func TestKnownParamsBenchModels(t *testing.T) {
	for _, m := range []struct {
		name, digest  string
		total, active int64
	}{
		{"gemma4:12b", "c7597fc90b86aff6965317f37dd5465402284e26382d9b4bf2dfe3ef1491f4b6", 11907350576, 11907350576},
		{"gemma4:e2b", "45d11505b91d888e353859f5deeeeff3ffc9b3aa42263c00904120c53851ef96", 4647450147, 2298639907},
		{"muse-glimmer:30b", "de878ce33ad81d060001db1469a02eebe4d86f0ad58cfe52dc062fdcbe4464c1", 27854794240, 27854794240},
		{"nemotron-3-nano:4b", "af872b2f353c6aee1bf9fd15e7dca62a3e23f9df17907f4c803129729f02b754", 3973556832, 3973556832},
		{"ornith:9b", "a75697c145891910e312c95e4a9fc1ccb8653e5ef543b23b0403a4665b82fd91", 8953803264, 8953803264},
		{"qwen3.5:4b", "7f3251fa6878a78a606bcb3c074283306e5ad2ea411a7774a9dd98a4bc7f2d13", 4205751296, 4205751296},
		{"qwen3.5:9b", "d63f830f28d515fefea546f213fca7a75e9dd5176ef51a6deabc952d1c99a911", 8953803264, 8953803264},
		{"qwen3.6:35b", "", 0, 0},
		{"devstral-small-2:24b", "", 0, 0},
		{"north-mini-code-1.0:latest", "", 0, 0},
	} {
		byName, ok := knownParams("", m.name)
		if !ok || byName.ActiveParams <= 0 || byName.ActiveParams > byName.TotalParams {
			t.Errorf("%s: by name %+v %v", m.name, byName, ok)
			continue
		}
		if m.digest == "" {
			continue
		}
		byDigest, ok := knownParams("sha256:"+m.digest, "renamed")
		if !ok || byDigest != byName || byName.TotalParams != m.total || byName.ActiveParams != m.active {
			t.Errorf("%s: by digest %+v %v, by name %+v", m.name, byDigest, ok, byName)
		}
	}
}

// backfill-compute fills runs that predate the datapoint: from the trace when it has counts,
// else from the known-model table; unknown models are reported and left null.
func TestBackfillCompute(t *testing.T) {
	c, db, first := deleteFixture(t)
	if _, e := db.Exec("UPDATE runs SET model_name='qwen3:8b',model_digest='' WHERE id=?", first); e != nil {
		t.Fatal(e)
	}
	patch := []byte(fixPatch)
	add := func(id, model, trace string) {
		t.Helper()
		if _, e := db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,mode,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)", id, "abc-001", "user", "passed", "blind", 980, 20, 1000, 1, model, "Q4", "sha256:fake", "v1", 1700000001000000000); e != nil {
			t.Fatal(e)
		}
		dir := filepath.Join(c.dataDir, "runs", id)
		if e := os.MkdirAll(dir, 0770); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(filepath.Join(dir, "trace.jsonl"), []byte(trace), 0600); e != nil {
			t.Fatal(e)
		}
	}
	traced := strings.Replace(string(makeTrace("abc-001", patch, 1000, 1, "fresh-model")), `"digest":"sha256:fake"`, `"digest":"sha256:fake","total_params":2000000000,"active_params":1000000000`, 1)
	add(strings.Repeat("b", 24), "fresh-model", traced)
	add(strings.Repeat("c", 24), "mystery", "trace")
	var out bytes.Buffer
	if e := adminCommand(context.Background(), c, db, []string{"admin", "backfill-compute"}); e != nil {
		t.Fatal(e)
	}
	var filled int
	if db.QueryRow("SELECT count(*) FROM runs WHERE active_params IS NOT NULL").Scan(&filled); filled != 0 {
		t.Fatal("dry run changed rows")
	}
	if e := backfillCompute(c, db, true, &out); e != nil {
		t.Fatal(e)
	}
	text := out.String()
	for _, want := range []string{"qwen3:8b 8.2B active of 8.2B, 100 tokens, 1.6 TFLOP (name)", "fresh-model 1.0B active of 2.0B, 1,000 tokens, 2.0 TFLOP (trace)", "mystery unknown, skipped", "Backfilled 2 runs, 1 unknown."} {
		if !strings.Contains(text, want) {
			t.Fatalf("backfill output lacks %q: %s", want, text)
		}
	}
	var active sql.NullInt64
	if db.QueryRow("SELECT active_params FROM runs WHERE id=?", first).Scan(&active); active.Int64 != 8190735360 {
		t.Fatalf("fixture run not filled: %v", active)
	}
	if db.QueryRow("SELECT active_params FROM runs WHERE id=?", strings.Repeat("c", 24)).Scan(&active); active.Valid {
		t.Fatal("unknown model filled")
	}
	out.Reset()
	if e := backfillCompute(c, db, true, &out); e != nil || !strings.Contains(out.String(), "Backfilled 0 runs, 1 unknown.") {
		t.Fatalf("second pass wrong: %v %s", e, out.String())
	}
}

func jsonText(v any) string { b, _ := json.Marshal(v); return string(b) }
func patchHashHex(patch []byte) string {
	h := sha256.Sum256(patch)
	return hex.EncodeToString(h[:])
}
