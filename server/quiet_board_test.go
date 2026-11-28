package main

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
)

// boardTable is the challenge board's leaderboard table.
func boardTable(t *testing.T, page string) string {
	t.Helper()
	i := strings.Index(page, `aria-label="Leaderboard"`)
	if i < 0 {
		t.Fatalf("no leaderboard table: %s", page)
	}
	table := page[i:]
	return table[:strings.Index(table, "</table>")]
}

// Fastest ranks quiet runs only, but a model whose passing runs were all on a busy machine
// (or not recorded) is still shown, after the ranked rows, with its time and no rank. A model
// with a quiet run shows only that run, even when a busy run of it was faster.
func TestFastestShowsBusyOnlyModelsUnranked(t *testing.T) {
	env := newBenchEnv(t)
	patch := []byte(fixPatch)
	quietA := env.bench(env.alice, benchOpts{model: "model-a", patch: patch, ms: 3000, endFields: quietMachine(true)})
	busyA := env.bench(env.alice, benchOpts{model: "model-a", patch: patch, ms: 1000, endFields: quietMachine(false)})
	busyB := env.bench(env.alice, benchOpts{model: "model-b", patch: patch, ms: 500, endFields: quietMachine(false)})
	fasterBusyB := env.bench(env.alice, benchOpts{model: "model-b", patch: patch, ms: 400, endFields: quietMachine(false)})
	quietC := env.bench(env.alice, benchOpts{model: "model-c", patch: patch, ms: 4000, endFields: quietMachine(true)})
	unrecordedD := env.bench(env.alice, benchOpts{model: "model-d", patch: patch, ms: 200})

	board := env.get("/c/abc-001?sort=time")
	table := boardTable(t, board)
	order := []string{quietA, quietC, unrecordedD, fasterBusyB} // unranked rows by time too
	last := -1
	for _, id := range order {
		i := strings.Index(table, "/r/"+id)
		if i < last {
			t.Fatalf("rows out of order, want %v: %s", order, table)
		}
		last = i
	}
	if strings.Count(table, "<tr><td>") != 2 || strings.Count(table, `<tr class="unranked"><td><span class="muted rank-label" title="not ranked: no passing run on a quiet machine">not ranked</span></td>`) != 2 || strings.Count(table, `<tr class="unranked-head">`) != 1 || strings.Index(table, `<tr class="unranked-head">`) > strings.Index(table, "/r/"+unrecordedD) || strings.Index(table, `<tr class="unranked-head">`) < strings.Index(table, "/r/"+quietC) || strings.Contains(table, "/r/"+busyA) || strings.Contains(table, "/r/"+busyB) {
		t.Fatalf("two ranked rows, then model-b's fastest busy run and model-d's unrecorded run unranked: %s", table)
	}
	if !strings.Contains(table, "<tr><td>1</td>") || !strings.Contains(table, "<tr><td>2</td>") || strings.Contains(table, "<tr><td>3</td>") {
		t.Fatalf("unranked rows must not take a rank: %s", table)
	}
	if !strings.Contains(infoTip(board, "How this board works"), "are ranked.</p><p>A model whose passing runs were all on a busy machine is listed under Not ranked, with its time.") {
		t.Fatal("fastest note does not explain the unranked rows")
	}
	if !strings.Contains(board, `href="/c/abc-001?sort=time&amp;model=model-b"`) {
		t.Fatal("an unranked model needs its model tag")
	}
	if one := boardTable(t, env.get("/c/abc-001?sort=time&model=model-b")); strings.Count(one, `<tr class="unranked">`) != 1 || !strings.Contains(one, "/r/"+fasterBusyB) {
		t.Fatalf("model-b alone: %s", one)
	}
	// The record history and the home page's Fastest stay quiet only.
	history := board[strings.Index(board, "Record history"):]
	if strings.Contains(history, "0.4 s") || strings.Contains(history, "0.2 s") || !strings.Contains(history, "3.0 s") {
		t.Fatalf("record history must count quiet runs only: %s", history)
	}
	home := env.get("/")
	row := home[strings.Index(home, `href="/c/abc-001"`):]
	if row = row[:strings.Index(row, "</tr>")]; !strings.Contains(row, `<td class="mono">3.0 s</td>`) {
		t.Fatalf("home Fastest must be the quiet run: %s", row)
	}
	// Tokens and compute rank every passing run, quiet or not.
	tokens := boardTable(t, env.get("/c/abc-001?sort=tokens"))
	if strings.Count(tokens, "<tr><td>") != 4 || strings.Contains(tokens, "unranked") {
		t.Fatalf("tokens must rank every model: %s", tokens)
	}
	// With only unranked rows, the board shows them rather than "no passing runs".
	if one := boardTable(t, env.get("/c/abc-001?sort=time&model=model-d")); strings.Contains(one, "No passing runs") || !strings.Contains(one, "/r/"+unrecordedD) {
		t.Fatalf("model-d alone: %s", one)
	}
	if quiet := env.get("/c/abc-001?sort=time&model=model-c"); strings.Contains(quiet, "listed last") {
		t.Fatal("the unranked note shows only when there are unranked rows")
	}
}

// The challenge board's thinking tag follows thinking_seen (the run showed thinking text),
// not think (the CLI asked the engine for thinking because it listed the capability). Runs
// stored before thinking_seen existed fall back to think.
func TestChallengeBoardThinkingTagFollowsThinkingSeen(t *testing.T) {
	env := newBenchEnv(t)
	patch := []byte(fixPatch)
	asked := env.bench(env.alice, benchOpts{model: "qwen3:4b-instruct", patch: patch, think: true})
	env.bench(env.alice, benchOpts{model: "qwen3:8b", patch: patch, think: true, late: []map[string]any{thoughtReply}})
	old := env.bench(env.alice, benchOpts{model: "old-model", patch: patch, think: true})
	oldOff := env.bench(env.alice, benchOpts{model: "old-model-off", patch: patch})
	if _, e := env.db.Exec("UPDATE runs SET thinking_seen=NULL WHERE id IN (?,?)", old, oldOff); e != nil {
		t.Fatal(e)
	}
	var seen sql.NullBool
	if e := env.db.QueryRow("SELECT thinking_seen FROM runs WHERE id=?", asked).Scan(&seen); e != nil || !seen.Valid || seen.Bool {
		t.Fatalf("think on without thinking text must store thinking_seen=0: %v %v", seen, e)
	}
	tag := `<span class="tag thinking">thinking</span>`
	for _, sort := range []string{"time", "tokens"} {
		table := boardTable(t, env.get("/c/abc-001?sort="+sort))
		if !strings.Contains(table, "<span>qwen3:8b</span></a></span> "+tag) || !strings.Contains(table, "<span>old-model</span></a></span> "+tag) || strings.Contains(table, "<span>qwen3:4b-instruct</span></a></span> "+tag) || strings.Contains(table, "<span>old-model-off</span></a></span> "+tag) || strings.Count(table, tag) != 2 {
			t.Fatalf("sort=%s: thinking tags: %s", sort, table)
		}
	}
}

// A machine record may carry other programs' CPU, which newer CLIs judge quiet by. It must be
// a non-negative number when present, and the run page shows it in cores.
func TestMachineRecordOtherCPU(t *testing.T) {
	end := func(machine map[string]any) map[string]json.RawMessage {
		b, _ := json.Marshal(machine)
		return map[string]json.RawMessage{"machine": b}
	}
	base := func() map[string]any {
		return map[string]any{"load_max": 147.0, "load_median": 60.5, "other_cpu_max": 150.25, "other_cpu_median": 40, "samples": 30, "foreign_gpu_procs": 0, "foreign_idle_procs": 1, "quiet": true}
	}
	record, e := parseMachine(end(base()))
	if e != nil || record.Machine.OtherCPUMedian == nil || *record.Machine.OtherCPUMedian != 40 || *record.Machine.OtherCPUMax != 150.25 || record.quiet() != true {
		t.Fatalf("a quiet run with a high load average and little other CPU: %+v %v", record, e)
	}
	if text := machineText(sql.NullString{String: record.Stored, Valid: true}); text != "during the run: other programs used 0.4 cores (median of 30 samples, limit 2.0), peak 1.5 cores · other model apps: 0 busy, 1 idle" {
		t.Fatalf("machine text: %q", text)
	}
	for _, bad := range []any{-1, "40", nil, true} {
		m := base()
		m["other_cpu_median"] = bad
		if _, e := parseMachine(end(m)); e == nil || !strings.Contains(e.Error(), "other_cpu_median must be a non-negative number") {
			t.Fatalf("other_cpu_median %v: %v", bad, e)
		}
	}
	m := base()
	delete(m, "other_cpu_max")
	delete(m, "other_cpu_median")
	if record, e = parseMachine(end(m)); e != nil || record.Machine.OtherCPUMedian != nil {
		t.Fatalf("an older CLI's record has no other CPU: %+v %v", record, e)
	}
	if text := machineText(sql.NullString{String: record.Stored, Valid: true}); strings.Contains(text, "other programs") || !strings.HasPrefix(text, "recorded before the core check · system load (1-min avg) median 60.5, peak 147.0 over 30 samples") {
		t.Fatalf("machine text without other CPU: %q", text)
	}
}
