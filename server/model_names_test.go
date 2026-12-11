package main

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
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
		`<a class="model-link" ` + link + `>` + cell + `</a>`,
	} {
		if !strings.Contains(profile, want) {
			t.Errorf("profile lacks %q", want)
		}
	}
	board := env.get("/c/abc-001")
	for _, want := range []string{
		// the leaderboard row
		`<a class="model-link" ` + link + `>` + cell + `</a>`,
		// the record history
		`<a ` + link + ` title="Ollama tag: ` + katTag + `">KAT-Coder-V2.5-Dev</a>`,
		// the model tab
		`data-turbo-frame="leaderboard"  title="Ollama tag: ` + katTag + `">`,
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
