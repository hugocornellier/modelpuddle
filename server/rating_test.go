package main

import (
	"regexp"
	"strings"
	"testing"
)

// overallCells is each row's Speed and Compute cells (the 5th and 6th) on the board table
// that starts at anchor, by model.
func overallCells(t *testing.T, page, anchor string) map[string][2]string {
	t.Helper()
	i := strings.Index(page, anchor)
	if i < 0 {
		t.Fatalf("no table at %s", anchor)
	}
	table := page[i:]
	table = table[strings.Index(table, "<tbody>"):strings.Index(table, "</tbody>")]
	cells := map[string][2]string{}
	for _, row := range strings.Split(table, "</tr>") {
		model := regexp.MustCompile(`<a class="model-link" href="/model/[^"]+"[^>]*><span>([^<]+)</span>`).FindStringSubmatch(row)
		if model == nil {
			continue
		}
		tds := regexp.MustCompile(`<td[^>]*>(.*?)</td>`).FindAllStringSubmatch(row, -1)
		if len(tds) < 6 {
			t.Fatalf("%s: row with %d cells: %s", anchor, len(tds), row)
		}
		cells[model[1]] = [2]string{tds[4][1], tds[5][1]}
	}
	return cells
}

// On the overall boards (home, a model profile, /bench) the Speed cell is two lines, the time
// and "avg per challenge", and the Compute cell is two lines, the value in TFLOP with no "~"
// and "per solve". Neither shows a speed or compute rating, or (on /bench) a quiet-solve count;
// a model with no value shows one short line instead. No header, toggle or /about names a
// rating, and "score" only ever means the Score column. One challenge's board is unchanged.
func TestOverallSpeedComputeCellsTwoLines(t *testing.T) {
	env := newBenchEnv(t)
	fix, almost := []byte(fixPatch), []byte(almostPatch)
	for _, c := range []string{"abc-001", "abc-002"} {
		for range 3 {
			env.bench(env.alice, benchOpts{challenge: c, model: "qwen3.5:9b", patch: fix, tokens: 3000, ms: 19000, endFields: quietMachine(true)})
			env.bench(env.alice, benchOpts{challenge: c, model: "qwen3:8b", patch: fix, tokens: 2000})
			env.bench(env.alice, benchOpts{challenge: c, model: "mystery", patch: fix, tokens: 700})
			env.bench(env.alice, benchOpts{challenge: c, model: "qwen3:4b-instruct", patch: almost, tokens: 500, endFields: quietMachine(true)})
		}
	}
	speed := regexp.MustCompile(`^<span(?: class="token-value")? title="typical time: [^"~]*">\d+\.\d s</span><small title="typical time: [^"~]*">avg per challenge</small>$`)
	compute := regexp.MustCompile(`^<span(?: class="token-value")? title="typical compute per solve, averaged per challenge: [^"~]*">\d[\d.,]* TFLOP</span><small title="typical compute per solve, averaged per challenge: [^"~]*">per solve</small>$`)
	single := regexp.MustCompile(`^(?:<span class="muted"(?: title="[^"]*")?>)?(no quiet run|no quiet solve|no solves|n/a, size unknown)(?:</span>)?$`)
	for _, c := range []struct{ path, anchor string }{{"/", `id="overall"`}, {"/model/qwen3.5:9b", `id="overall"`}, {"/bench", `aria-label="Benchmark"`}} {
		page := env.get(c.path)
		cells := overallCells(t, page, c.anchor)
		if len(cells) != 4 {
			t.Fatalf("%s: rows %v", c.path, cells)
		}
		for model, cell := range cells {
			timed, sized := model == "qwen3.5:9b", model == "qwen3.5:9b" || model == "qwen3:8b"
			if timed && !speed.MatchString(cell[0]) || !timed && !single.MatchString(cell[0]) {
				t.Errorf("%s: %s's Speed cell: %s", c.path, model, cell[0])
			}
			if sized && !compute.MatchString(cell[1]) || !sized && !single.MatchString(cell[1]) {
				t.Errorf("%s: %s's Compute cell: %s", c.path, model, cell[1])
			}
			for _, bad := range []string{"~", "rating", "quiet solves", "<small class=\"board-place\"", "<small class=\"size-unknown\""} {
				if strings.Contains(cell[0]+cell[1], bad) {
					t.Errorf("%s: %s's cells show %q: %v", c.path, model, bad, cell)
				}
			}
		}
		if got := cells["mystery"][1]; !strings.Contains(got, ">n/a, size unknown</span>") {
			t.Errorf("%s: mystery's compute: %s", c.path, got)
		}
		if got := cells["qwen3:4b-instruct"]; !strings.Contains(got[0], "no solves") || !strings.Contains(got[1], "no solves") {
			t.Errorf("%s: an unsolved model reads no solves: %v", c.path, got)
		}
		head := page[strings.Index(page, c.anchor):]
		head = head[:strings.Index(head, "</thead>")]
		if strings.Contains(head, "rating") || !strings.Contains(head, `title="typical compute per solve, averaged per challenge: `) {
			t.Errorf("%s: the headers must not name a rating: %s", c.path, head)
		}
		for _, tip := range []string{infoTip(page, "How scoring works"), infoTip(page, "How this board works")} {
			if strings.Contains(tip, "rating") {
				t.Errorf("%s: an info toggle names a rating: %s", c.path, tip)
			}
		}
	}
	for _, path := range []string{"/", "/bench", "/model/qwen3.5:9b", "/model/mystery", "/about"} {
		page := strings.ToLower(env.get(path))
		for _, old := range []string{"board score", "compute score", "speed score", "speed rating", "compute rating"} {
			// /about explains the ratings that only a challenge's own board shows.
			if strings.Contains(page, old) && !(path == "/about" && strings.HasSuffix(old, "rating")) {
				t.Errorf("%s still says %q", path, old)
			}
		}
	}
	about := env.get("/about")
	if !strings.Contains(about, "On a challenge's own board, the speed and compute ratings (0 to 100) show how high the model places on that challenge's Fastest and Least compute boards: 100 is first, 0 is last or not solved.") {
		t.Error("/about must explain the per-challenge speed and compute ratings")
	}
	if !strings.Contains(about, "Equal times go by how high the model places on the challenges&#39; Fastest boards, then the one whose runs passed more hidden tests, then by name.") && !strings.Contains(about, "Equal times go by how high the model places on the challenges' Fastest boards, then the one whose runs passed more hidden tests, then by name.") {
		t.Error("/about must give the tie order in plain words")
	}
	// One challenge's per-preset board keeps its "~", per solve, quiet solves and ratings.
	board := env.get("/c/abc-001?preset=minimal")
	for _, want := range []string{"<small>3 quiet solves</small>", ">speed rating ", ">compute rating "} {
		if !strings.Contains(board, want) {
			t.Errorf("one challenge's board lacks %q", want)
		}
	}
	if !regexp.MustCompile(`<td class="mono">~\d[\d.,]* TFLOP<small>per solve</small>`).MatchString(board) {
		t.Error("one challenge's board keeps the ~ on its compute per solve")
	}
}
