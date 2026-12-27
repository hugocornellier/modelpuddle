package main

import (
	"context"
	"regexp"
	"strings"
	"testing"
)

// A patch that breaks a test file collapses the suite to what still loads ("0 of 1"). Next to
// "6 of 7" for the same challenge that reads as broken data, so it says the tests could not
// run, and a partial count is out of the full suite size.
func TestCollapsedSuiteReadsCouldNotRun(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "m", patch: []byte(almostPatch)}) // 5 of 6: the suite is 6
	pass := env.g.grade
	env.g.grade = func(context.Context, string, string, []byte) (gradingResult, error) {
		return gradingResult{PublicPassed: 0, PublicTotal: 1, HiddenPassed: 0, HiddenTotal: 1}, nil
	}
	collapsed := env.bench(env.alice, benchOpts{model: "m", patch: []byte(almostPatch)})
	env.g.grade = func(context.Context, string, string, []byte) (gradingResult, error) {
		return gradingResult{PublicPassed: 2, PublicTotal: 3, HiddenPassed: 2, HiddenTotal: 4}, nil
	}
	partial := env.bench(env.alice, benchOpts{model: "m", patch: []byte(almostPatch)})
	env.g.grade = pass
	link := `<a class="result-help" href="/about#could-not-run" title="the patch broke the build or the test setup">Tests could not run</a>`
	history := env.get("/model/m")
	if strings.Contains(history, "0 of 1") || strings.Contains(history, "of 4 tests") {
		t.Error("model history shows a collapsed suite size")
	}
	if !strings.Contains(history, `<td class="bad">`+link+`<small title="It stopped on its own, but its patch failed the tests.">Wrong fix</small></td>`) || !strings.Contains(history, "5 of 6 tests passed") || !strings.Contains(history, "2 of 6 tests passed") {
		t.Error("model history does not read could-not-run and full-suite counts")
	}
	runPage := env.get("/r/" + collapsed)
	if !strings.Contains(runPage, "Tests could not run") || strings.Contains(runPage, "0 of 1") {
		t.Error("run page shows the collapsed suite")
	}
	if !strings.Contains(env.get("/r/"+partial), "2 of 6 tests passed") {
		t.Error("run page partial count is not out of the full suite")
	}
	player := regexp.MustCompile(`by <a href="(/u/[^"]+)"`).FindStringSubmatch(runPage)
	if player == nil {
		t.Fatal("run page names no player")
	}
	page := env.get(player[1])
	if strings.Contains(page, "0 of 1") || strings.Contains(page, "of 4 tests") || !strings.Contains(page, `<td class="result-cell">`+link+`<small title="It stopped on its own, but its patch failed the tests.">Wrong fix</small><small>`+couldNotRunDetail+"</small></td>") || !strings.Contains(page, "2 of 6 tests passed") {
		t.Error("player page does not read could-not-run and full-suite counts")
	}
}

// The home overall board shows each model's dot, with the same colour as on /bench.
func TestOverallBoardDotsMatchBench(t *testing.T) {
	env := newBenchEnv(t)
	for _, model := range []string{"m-one", "m-two", "m-three"} {
		env.bench(env.alice, benchOpts{model: model, patch: []byte(fixPatch)})
	}
	dots := func(page string) map[string]string {
		got := map[string]string{}
		for _, m := range regexp.MustCompile(badgePattern+`<a class="model-link" href="/model/[^"]+"[^>]*><span>([^<]+)</span>`).FindAllStringSubmatch(page, -1) {
			got[m[2]] = m[1]
		}
		return got
	}
	home := env.get("/")
	overall := home[strings.Index(home, `<section id="overall"`):]
	overall = overall[:strings.Index(overall, "</section>")]
	homeDots, benchDots := dots(overall), dots(env.get("/bench"))
	if len(homeDots) != 3 || homeDots["m-one"] == homeDots["m-two"] || homeDots["m-two"] == homeDots["m-three"] {
		t.Fatalf("home overall board dots: %v", homeDots)
	}
	for model, color := range homeDots {
		if benchDots[model] != color {
			t.Errorf("%s is %s on home but %s on /bench", model, color, benchDots[model])
		}
	}
}

// Player page Recent runs: track and board are one column ("Benchmark · minimal"), after the
// challenge and its result so a phone shows the outcome without scrolling.
func TestRecentRunsOneTrackColumn(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch)})
	env.freestyle("alice", []byte(fixPatch), 100, "f")
	env.g.processNext(context.Background())
	page := env.get("/u/Alice")
	recent := page[strings.Index(page, `aria-label="Recent runs"`):]
	recent = recent[:strings.Index(recent, "</table>")]
	if !strings.Contains(recent, "<th>Challenge</th><th>Result</th><th>Track</th><th>Date (UTC)</th>") || strings.Contains(recent, "<th>Board</th>") {
		t.Error("Recent runs still splits Track and Board")
	}
	if !strings.Contains(recent, "<td>Benchmark · minimal</td>") || !strings.Contains(recent, "<td>Freestyle · informed</td>") {
		t.Errorf("Recent runs track cells: %s", recent)
	}
}
