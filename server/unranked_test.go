package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const unrankedTSV = "# comment\n" + unrankedHeader + "\n" +
	"ministral-3:14b\tQ4_K_M\t2026-11-27\ttool-calls\tfinal\tAnswered in plain text instead of calling the read tool.\n" +
	"\n" +
	"gemma4:26b\tnvfp4\t2026-11-27\tstuck\tretrying\tKept searching in a loop & changed no file.\n" +
	"benched:7b\tQ4_K_M\t2026-11-20\tengine-error\tfinal\tOllama failed to load it.\n"

func writeUnranked(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "unranked.tsv")
	if e := os.WriteFile(path, []byte(text), 0600); e != nil {
		t.Fatal(e)
	}
	return path
}

// admin import-unranked checks every line, writes nothing without --yes, and makes the table
// match the file: changed models are updated and models left out of it are removed.
func TestImportUnranked(t *testing.T) {
	env := newBenchEnv(t)
	count := func() (n int) {
		t.Helper()
		if e := env.db.QueryRow("SELECT count(*) FROM unranked_models").Scan(&n); e != nil {
			t.Fatal(e)
		}
		return n
	}
	path := writeUnranked(t, unrankedTSV)
	var out bytes.Buffer
	if e := importUnranked(env.db, path, false, &out); e != nil {
		t.Fatal(e)
	}
	if count() != 0 || !strings.Contains(out.String(), "would add gemma4:26b: stuck, retrying, tested 2026-11-27\n") || !strings.Contains(out.String(), "Dry run: 3 changes;") {
		t.Fatalf("dry run wrote rows or printed %q", out.String())
	}
	out.Reset()
	if e := importUnranked(env.db, path, true, &out); e != nil {
		t.Fatal(e)
	}
	if count() != 3 || !strings.Contains(out.String(), "Applied 3 changes; 3 models listed.") {
		t.Fatalf("import: %d rows, printed %q", count(), out.String())
	}
	out.Reset()
	if e := importUnranked(env.db, path, true, &out); e != nil || !strings.Contains(out.String(), "Applied 0 changes;") {
		t.Fatalf("an unchanged file must change nothing: %v %q", e, out.String())
	}
	out.Reset()
	changed := unrankedHeader + "\nministral-3:14b\tQ4_K_M\t2026-11-28\ttool-calls\tretrying\tAnswered in plain text.\n"
	if e := importUnranked(env.db, writeUnranked(t, changed), true, &out); e != nil {
		t.Fatal(e)
	}
	for _, want := range []string{"update ministral-3:14b: tool-calls, retrying, tested 2026-11-28\n", "remove gemma4:26b\n", "remove benched:7b\n", "Applied 3 changes; 1 model listed."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("sync output lacks %q: %q", want, out.String())
		}
	}
	var status, tested string
	if e := env.db.QueryRow("SELECT status,tested FROM unranked_models WHERE model='ministral-3:14b'").Scan(&status, &tested); e != nil || status != "retrying" || tested != "2026-11-28" || count() != 1 {
		t.Fatalf("update: %v %s %s, %d rows", e, status, tested, count())
	}
	bad := map[string]string{
		"no header":      "ministral-3:14b\tQ4_K_M\t2026-11-27\ttool-calls\tfinal\tx\n",
		"empty":          "# only a comment\n",
		"fields":         unrankedHeader + "\nministral-3:14b\tQ4_K_M\t2026-11-27\ttool-calls\tfinal\n",
		"reason":         unrankedHeader + "\nministral-3:14b\tQ4_K_M\t2026-11-27\tslow\tfinal\tx\n",
		"status":         unrankedHeader + "\nministral-3:14b\tQ4_K_M\t2026-11-27\ttool-calls\tdone\tx\n",
		"date":           unrankedHeader + "\nministral-3:14b\tQ4_K_M\t27 Nov 2026\ttool-calls\tfinal\tx\n",
		"impossible day": unrankedHeader + "\nministral-3:14b\tQ4_K_M\t2026-02-30\ttool-calls\tfinal\tx\n",
		"model":          unrankedHeader + "\nbad model\tQ4_K_M\t2026-11-27\ttool-calls\tfinal\tx\n",
		"no detail":      unrankedHeader + "\nministral-3:14b\tQ4_K_M\t2026-11-27\ttool-calls\tfinal\t \n",
		"twice":          unrankedHeader + "\na:1b\tQ4_K_M\t2026-11-27\ttool-calls\tfinal\tx\na:1b\tQ4_K_M\t2026-11-27\ttool-calls\tfinal\ty\n",
	}
	for name, text := range bad {
		if e := importUnranked(env.db, writeUnranked(t, text), true, &out); e == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if count() != 1 {
		t.Fatalf("a rejected file must change nothing: %d rows", count())
	}
}

// The "Tested, not ranked" section lists each model with its reason, detail, date and status
// under the full overall board (/leaderboard) and the minimal /bench board, never on the home
// page; it leaves out a model that has board runs, is absent with no rows and on the guided board,
// and /about explains it.
func TestTestedNotRankedSection(t *testing.T) {
	env := newBenchEnv(t)
	if page := env.get("/leaderboard"); strings.Contains(page, `id="tested-not-ranked"`) {
		t.Fatal("no section without rows")
	}
	env.bench(env.alice, benchOpts{model: "benched:7b", patch: []byte(fixPatch)})
	var out bytes.Buffer
	if e := importUnranked(env.db, writeUnranked(t, unrankedTSV), true, &out); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(out.String(), "add benched:7b: engine-error, final, tested 2026-11-20 (it has 1 graded run on the board, so the section does not show it)") {
		t.Errorf("import must say a benched model is hidden: %q", out.String())
	}
	for _, path := range []string{"/leaderboard", "/bench", "/bench?preset=minimal"} {
		page := env.get(path)
		i := strings.Index(page, `<section id="tested-not-ranked" class="tested-not-ranked">`)
		if i < 0 {
			t.Fatalf("%s: no section", path)
		}
		if board := strings.Index(page, "board-explanation"); board < 0 || board > i {
			t.Errorf("%s: the section must come after the board", path)
		}
		section := page[i:]
		section = section[:strings.Index(section, "</section>")]
		for _, want := range []string{
			`<h2 class="section-label table-title">Tested, not ranked</h2><span class="muted mono section-meta">2 models · not on the board</span>`,
			`<a href="/about#tested-not-ranked" target="_top">What this means</a>`,
			`<li><div class="tested-model"><span class="mono">gemma4:26b</span> <span class="quant mono">nvfp4</span></div><div class="tested-why"><strong>Got stuck on the trial task</strong><small>Kept searching in a loop &amp; changed no file.</small></div><div class="tested-meta mono"><span class="tag retrying" title="another try is queued">retrying</span><small>tested 2026-11-27</small></div></li>`,
			`<span class="mono">ministral-3:14b</span> <span class="quant mono">Q4_K_M</span></div><div class="tested-why"><strong>Tool calls do not work</strong><small>Answered in plain text instead of calling the read tool.</small></div><div class="tested-meta mono"><span class="tag" title="not retested until its Ollama build or our harness changes">final</span><small>tested 2026-11-27</small>`,
		} {
			if !strings.Contains(section, want) {
				t.Errorf("%s: section lacks %q", path, want)
			}
		}
		if strings.Contains(section, "benched:7b") || strings.Contains(section, "model-badge") || strings.Contains(section, "<table") {
			t.Errorf("%s: a benched model must drop out, and the section is not a board table", path)
		}
	}
	if page := env.get("/bench?preset=guided"); strings.Contains(page, `id="tested-not-ranked"`) {
		t.Error("the guided board has no tested, not ranked section")
	}
	if page := env.get("/"); strings.Contains(page, `id="tested-not-ranked"`) {
		t.Error("the home page shows only the board's top rows, without the section")
	}
	about := env.get("/about")
	if !strings.Contains(about, `<div id="tested-not-ranked"><dt>Tested, not ranked</dt>`) || !strings.Contains(about, "until its Ollama build or our harness changes; then it can be retested") || !strings.Contains(about, "Once a model has benchmark runs, it is on the board and leaves the list.") {
		t.Error("/about must explain tested, not ranked and retesting")
	}
	if _, e := env.db.Exec("DELETE FROM unranked_models WHERE model!='benched:7b'"); e != nil {
		t.Fatal(e)
	}
	if page := env.get("/leaderboard"); strings.Contains(page, `id="tested-not-ranked"`) {
		t.Error("with only benched models listed, the section is not shown")
	}
}
