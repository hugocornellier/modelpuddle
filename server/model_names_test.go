package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

const katTag = "hf.co/bartowski/Kwaipilot_KAT-Coder-V2.5-Dev-GGUF:Q4_K_M"

// hrefAttr matches a link's target, where the full tag stays.
var hrefAttr = regexp.MustCompile(`href="[^"]*"`)

func TestModelDisplayName(t *testing.T) {
	if got := modelDisplayName(katTag); got != "KAT-Coder-V2.5-Dev" {
		t.Errorf("KAT shows as %q", got)
	}
	if got := modelAliasTag(katTag); got != katTag {
		t.Errorf("KAT's full tag: %q", got)
	}
	// A model without a display_name shows as its tag, listed or not.
	for _, tag := range []string{"qwen3.5:9b", "hf.co/org/m:q4", "flint-1.1:40b-a2b"} {
		if got := modelDisplayName(tag); got != tag {
			t.Errorf("%s shows as %q", tag, got)
		}
		if got := modelAliasTag(tag); got != "" {
			t.Errorf("%s has an alias tag %q", tag, got)
		}
	}
	// The link, badge family and colour key stay on the full tag.
	if got := modelURL(katTag); got != "/model/hf.co/bartowski/Kwaipilot_KAT-Coder-V2.5-Dev-GGUF:Q4_K_M" {
		t.Errorf("KAT's link: %q", got)
	}
	if f := familyOf(katTag); f.ID != "x-kwaipilot" || f.Monogram != "K" {
		t.Errorf("KAT's family: %+v", f)
	}
}

func TestModelDisplayNamePages(t *testing.T) {
	env := newBenchEnv(t)
	fix := []byte(fixPatch)
	run := env.bench(env.alice, benchOpts{challenge: "abc-001", model: katTag, patch: fix, tokens: 1000, endFields: quietMachine(true)})
	env.bench(env.alice, benchOpts{challenge: "abc-002", model: katTag, patch: fix, tokens: 1200, endFields: quietMachine(true)})

	link := `href="/model/hf.co/bartowski/Kwaipilot_KAT-Coder-V2.5-Dev-GGUF:Q4_K_M"`
	cell := `<span title="Ollama tag: ` + katTag + `">KAT-Coder-V2.5-Dev</span>`
	profile := env.get("/model/" + katTag)
	for _, want := range []string{
		"<title>KAT-Coder-V2.5-Dev · ModelPuddle</title>",
		"<h1>KAT-Coder-V2.5-Dev</h1>",
		`<small>Ollama tag: <span class="mono">` + katTag + `</span></small></p>`,
	} {
		if !strings.Contains(profile, want) {
			t.Errorf("profile lacks %q", want)
		}
	}
	if !strings.Contains(env.get("/leaderboard"), `<a class="model-link" `+link+`>`+cell+`</a>`) {
		t.Error("/leaderboard lacks the display name linked to the profile")
	}
	board := env.get("/c/abc-001")
	for _, want := range []string{
		// the leaderboard row
		`<a class="model-link" ` + link + `>` + cell + `</a>`,
		// the record history
		`<a ` + link + ` title="Ollama tag: ` + katTag + `">KAT-Coder-V2.5-Dev</a>`,
	} {
		if !strings.Contains(board, want) {
			t.Errorf("challenge board lacks %q", want)
		}
	}
	runPage := env.get("/r/" + run)
	if !strings.Contains(runPage, "<title>KAT-Coder-V2.5-Dev · abc-001 · ModelPuddle</title>") || !strings.Contains(runPage, `<a `+link+` title="Ollama tag: `+katTag+`">KAT-Coder-V2.5-Dev</a> on`) {
		t.Error("run page must show the display name, linked by the full tag")
	}
	// The full tag is shown only in tooltips, links and the profile's tag line.
	for path, page := range map[string]string{"profile": profile, "board": board, "run": runPage} {
		rest := strings.NewReplacer(`title="Ollama tag: `+katTag+`"`, "", `<span class="mono">`+katTag+`</span>`, "").Replace(hrefAttr.ReplaceAllString(page, ""))
		if strings.Contains(rest, "Kwaipilot_KAT") {
			i := strings.Index(rest, "Kwaipilot_KAT")
			t.Errorf("%s shows the full tag as text: %q", path, rest[max(0, i-120):min(len(rest), i+60)])
		}
	}
	// The profile URL is the full tag; the short name is no URL.
	res, e := http.Get(env.srv.URL + "/model/KAT-Coder-V2.5-Dev")
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Errorf("/model/KAT-Coder-V2.5-Dev: %d, want 404", res.StatusCode)
	}
}

func TestFlint11KnownParams(t *testing.T) {
	for _, q := range [][2]string{{"", "flint-1.1:40b-a2b"}, {"sha256:fd5e8b6be24e29d617936417fdf0aa52f976e67d2fc1d77c9596e9d000a0e90a", "renamed"}} {
		m, ok := knownParams(q[0], q[1])
		if !ok || m.ActiveParams != 2500000000 || m.TotalParams != 39785287456 || m.Source == "" {
			t.Errorf("flint-1.1 params by %q: %+v, %v", q, m, ok)
		}
	}
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{challenge: "abc-001", model: "flint-1.1:40b-a2b", patch: []byte(fixPatch), tokens: 1000, endFields: quietMachine(true)})
	// 2 × 2.5B active × 1,000 tokens.
	var flops int64
	if e := env.db.QueryRow("SELECT compute_flops FROM runs WHERE model_name='flint-1.1:40b-a2b'").Scan(&flops); e != nil || flops != 5000000000000 {
		t.Errorf("flint-1.1 run compute: %d, %v", flops, e)
	}
	page := env.get("/model/flint-1.1:40b-a2b")
	if strings.Contains(page, "n/a, size unknown</span>") || !strings.Contains(page, "5.0 TFLOP") {
		t.Error("flint-1.1's profile must show its compute")
	}
}

// releaseDateExceptions lists the model_params.json entries that have no official datable
// source at all, each with why. It is empty: every entry has its date.
var releaseDateExceptions = map[string]string{}

// Every model has its official release date (Hugo, 2026-12-18): each entry of model_params.json
// carries a "released" date, YYYY-MM-DD, from 2020-01-01 up to the day the test runs, and a
// "released_source" URL. An entry in releaseDateExceptions must have no date, so the list
// cannot go stale.
func TestEveryKnownModelHasReleaseDate(t *testing.T) {
	var models []knownModel
	if e := json.Unmarshal(modelParamsJSON, &models); e != nil {
		t.Fatal(e)
	}
	today := time.Now().Format(time.DateOnly)
	for _, m := range models {
		if why, ok := releaseDateExceptions[m.Name]; ok {
			if m.Released != "" || m.ReleasedSource != "" {
				t.Errorf("%s has a release date now (%q): take it off the exception list (%s)", m.Name, m.Released, why)
			}
			continue
		}
		d, e := time.Parse(time.DateOnly, m.Released)
		if e != nil || m.Released < "2020-01-01" || m.Released > today || d.Format(time.DateOnly) != m.Released {
			t.Errorf("%s: release date %q is not a YYYY-MM-DD date from 2020-01-01 to today: add the official release date before the model is benched", m.Name, m.Released)
		}
		if !strings.HasPrefix(m.ReleasedSource, "https://") {
			t.Errorf("%s: release source %q is not an https:// URL: add the official release date before the model is benched", m.Name, m.ReleasedSource)
		}
	}
}

// The models queued for the Dec 11 sweep have official counts in the table: each is found by
// its tag (and a :latest tag also by its bare name), and a run of it gets a TFLOP value.
func TestQueuedModelsKnownParams(t *testing.T) {
	models := []struct {
		name          string
		total, active int64
	}{
		{"bonsai-2:27b", 26895998464, 26895998464},
		{"lfm3:latest", 1728801536, 1728801536},
		{"mistral-small3.2:24b", 24011361280, 23572403200},
		{"nemotron-3.5-bolt:74b-a9b", 74042720768, 9000000000},
		{"ornith-1.5:35b", 34660610688, 3454988928},
		{"ornith-1.5:9b", 8953803264, 8953803264},
		{"phi4-reasoning:14b", 14659507200, 14659507200},
		{"phi4:latest", 14659507200, 14659507200},
		{"qwen3:32b", 32762123264, 32762123264},
		{"ripple-preview:65b-q4_K_M", 64782689360, 64782689360},
	}
	for _, m := range models {
		names := []string{m.name}
		if bare, ok := strings.CutSuffix(m.name, ":latest"); ok {
			names = append(names, bare)
		}
		for _, n := range names {
			k, ok := knownParams("", n)
			if !ok || k.TotalParams != m.total || k.ActiveParams != m.active || k.Source == "" {
				t.Errorf("%s params: %+v, %v", n, k, ok)
			}
		}
	}
	env := newBenchEnv(t)
	for _, m := range models {
		env.bench(env.alice, benchOpts{challenge: "abc-001", model: m.name, patch: []byte(fixPatch), tokens: 1000, endFields: quietMachine(true)})
		// 2 × active × 1,000 tokens.
		var flops int64
		if e := env.db.QueryRow("SELECT compute_flops FROM runs WHERE model_name=?", m.name).Scan(&flops); e != nil || flops != 2*m.active*1000 {
			t.Errorf("%s run compute: %d, %v", m.name, flops, e)
			continue
		}
		page := env.get("/model/" + m.name)
		if want := formatCompute(sql.NullInt64{Int64: flops, Valid: true}); strings.Contains(page, "n/a, size unknown</span>") || !strings.Contains(page, want) {
			t.Errorf("%s's profile must show its compute %s", m.name, want)
		}
	}
}
