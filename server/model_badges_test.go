package main

import (
	"bytes"
	"encoding/xml"
	"io"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// badgePattern matches a small model badge and captures its colour class; badgeAny matches one
// without capturing.
const badgePattern = `<span class="model-badge (c\d+)[^"]*" title="[^"]*" aria-hidden="true">(?:<img src="[^"]*" alt="">|[^<]*)</span>`
const badgeAny = `<span class="model-badge c\d+[^"]*" title="[^"]*" aria-hidden="true">(?:<img src="[^"]*" alt="">|[^<]*)</span>`

// Every model the boards carry falls in its maker's family by tag prefix, longest first, after
// any registry path; a model no prefix matches gets a monogram family named for its tag's first
// word, so models sharing that word share it.
func TestFamilyOf(t *testing.T) {
	for family, models := range map[string][]string{
		"qwen":             {"qwen3.5:9b", "qwen3.5:4b", "qwen3.5:27b", "qwen3.5:35b", "qwen3:4b-instruct", "qwen3:8b", "qwen3:14b", "qwen3.8:27b", "qwen3.6:27b", "qwen3.6:35b", "qwen3-coder:30b", "hf.co/org/Qwen3-8B-GGUF:Q4_K_M"},
		"gemma":            {"gemma4:12b", "gemma4:e2b", "gemma4:e4b", "gemma4:26b", "gemma4:31b"},
		"meta":             {"llama3.2:3b", "muse-glimmer:30b"},
		"mistral":          {"devstral:24b", "devstral-small-2:24b", "ministral-3:3b", "ministral-3:8b", "ministral-3:14b", "mistral-small3.2:24b"},
		"nvidia":           {"nemotron-3.5-bolt:e4b", "nemotron-3-nano:4b", "nemotron-3-nano:30b", "nemotron-cascade-2:30b", "nemotron-3.5-lightning:30b"},
		"ibm":              {"granite4.1:3b", "granite4.1:8b", "granite4.1:30b"},
		"microsoft":        {"phi4-mini"},
		"openai":           {"gpt-oss:20b"},
		"zai":              {"glm-4.7-flash"},
		"xiaomi":           {"mimo-v2.6:9b"},
		"liquid":           {"lfm2.5:24b", "lfm2.5:8b"},
		"deepseek":         {"deepseek-r1:8b"},
		"cohere":           {"north-mini-code-1.0"},
		"poolside":         {"laguna-xs-2.1"},
		"thinkingmachines": {"inkling-2-mini"},
		"ornith":           {"ornith:35b", "ornith:9b"},
		"prismml":          {"bonsai-2"},
		"recursive":        {"flint:40b"},
		"x-mystery":        {"mystery:7b", "Mystery-2", "hf.co/someone/mystery-coder"},
		"x-other":          {"", "7:8"},
	} {
		for _, m := range models {
			if got := familyOf(m).ID; got != family {
				t.Errorf("%q is in %s, want %s", m, got, family)
			}
		}
	}
	if f := familyOf("mystery:7b"); f.Monogram != "M" || f.Logo != "" {
		t.Errorf("an unknown maker shows its monogram: %+v", f)
	}
	if f := familyOf("inkling-2-mini"); f.Monogram != "T" || f.Logo != "" {
		t.Errorf("Thinking Machines has only a wordmark, so a monogram: %+v", f)
	}
	ids := map[string]bool{}
	prefixes := map[string]string{}
	for _, f := range modelFamilies {
		if ids[f.ID] || strings.HasPrefix(f.ID, "x-") || f.Name == "" || len(f.Prefixes) == 0 || f.URL == "" {
			t.Errorf("family %+v needs a unique id, a name, prefixes and a URL", f)
		}
		ids[f.ID] = true
		if (f.Logo == "") == (f.Monogram == "") {
			t.Errorf("%s needs exactly one of a logo or a monogram", f.ID)
		}
		if f.Logo != "" {
			if _, e := assets.ReadFile("static/logos/" + f.Logo); e != nil {
				t.Errorf("%s: logo %s is not vendored", f.ID, f.Logo)
			}
		}
		for _, p := range f.Prefixes {
			if other, ok := prefixes[p]; ok {
				t.Errorf("prefix %q is in both %s and %s", p, other, f.ID)
			}
			prefixes[p] = f.ID
		}
	}
}

// A family's logo can fill the disc and be scaled, and style.css has a rule for each: the fill
// rule comes after the size rules (a large badge's fixed logo size must not undo it) and every
// scale in model_families.json has its class.
func TestBadgeFillAndScale(t *testing.T) {
	for _, c := range []struct {
		model, size, want string
	}{
		{"granite4.1:8b", "large", `<span class="model-badge large c2 fill" role="img" aria-label="IBM Granite (IBM)" title="IBM Granite (IBM)"><img src="/static/logos/ibm-granite.svg" alt=""></span>`},
		{"flint:40b", "", `<span class="model-badge c2 dark z125" title="Recursive Superintelligence" aria-hidden="true"><img src="/static/logos/recursive.png" alt=""></span>`},
		{"gemma4:12b", "", `<span class="model-badge c2" title="Gemma (Google)" aria-hidden="true"><img src="/static/logos/gemma.svg" alt=""></span>`},
		{"mimo-v2.6:9b", "medium", `<span class="model-badge medium c2 z90" role="img" aria-label="Xiaomi MiMo (Xiaomi)" title="Xiaomi MiMo (Xiaomi)"><img src="/static/logos/xiaomi.svg" alt=""></span>`},
	} {
		if got := string(badgeHTML(modelBadge{Family: familyOf(c.model), Colour: 2}, c.size)); got != c.want {
			t.Errorf("%s: %s, want %s", c.model, got, c.want)
		}
	}
	css := string(mustAsset(t, "static/style.css"))
	fill := strings.Index(css, ".model-badge.fill img{width:100%;height:100%}")
	for _, size := range []string{".model-badge img{", ".model-badge.medium img{", ".model-badge.large img{", ".tag .model-badge img{"} {
		if i := strings.Index(css, size); i < 0 || fill < i {
			t.Errorf("the fill rule must come after %s (fill at %d, it at %d)", size, fill, i)
		}
	}
	for _, f := range modelFamilies {
		if f.Scale == 0 {
			continue
		}
		if f.Scale < 50 || f.Scale > 150 || f.Logo == "" || !strings.Contains(css, ".model-badge.z"+strconv.Itoa(f.Scale)+" img{transform:scale(") {
			t.Errorf("%s: scale %d has no style.css rule or no logo", f.ID, f.Scale)
		}
	}
}

// The vendored logos are plain drawings: an SVG holds only shape, gradient and title elements,
// with no scripts, links or external references, and a PNG is at least 128 px square.
func TestLogoFiles(t *testing.T) {
	allowed := map[string]bool{"svg": true, "title": true, "path": true, "g": true, "rect": true, "circle": true, "defs": true, "linearGradient": true, "radialGradient": true, "stop": true, "clipPath": true, "mask": true}
	for _, f := range modelFamilies {
		if f.Logo == "" {
			continue
		}
		b := mustAsset(t, "static/logos/"+f.Logo)
		switch path.Ext(f.Logo) {
		case ".svg":
			d := xml.NewDecoder(bytes.NewReader(b))
			for {
				tok, e := d.Token()
				if e == io.EOF {
					break
				}
				if e != nil {
					t.Fatalf("%s: %v", f.Logo, e)
				}
				el, ok := tok.(xml.StartElement)
				if !ok {
					continue
				}
				if !allowed[el.Name.Local] {
					t.Errorf("%s: element %s", f.Logo, el.Name.Local)
				}
				for _, a := range el.Attr {
					v := strings.ToLower(a.Value)
					if strings.Contains(strings.ToLower(a.Name.Local), "href") || strings.HasPrefix(strings.ToLower(a.Name.Local), "on") || (strings.Contains(v, "url(") && !strings.Contains(v, "url(#")) {
						t.Errorf("%s: attribute %s=%q", f.Logo, a.Name.Local, a.Value)
					}
				}
			}
		case ".png":
			if len(b) < 24 || !bytes.HasPrefix(b, []byte("\x89PNG")) {
				t.Fatalf("%s is not a PNG", f.Logo)
			}
			w, h := int(b[16])<<24|int(b[17])<<16|int(b[18])<<8|int(b[19]), int(b[20])<<24|int(b[21])<<16|int(b[22])<<8|int(b[23])
			if w < 128 || w != h {
				t.Errorf("%s is %dx%d, want a square of at least 128 px", f.Logo, w, h)
			}
		default:
			t.Errorf("%s: an SVG or a PNG", f.Logo)
		}
	}
}

// Colours are kept, not worked out from position: a model's colour is the lowest free one in
// its family when it is first seen, oldest first run first, and a model added later (even one
// with an older run) never changes another's. "qwen3" and "qwen3:latest" are one model.
func TestModelColoursStable(t *testing.T) {
	env := newBenchEnv(t)
	a := &app{c: env.c, db: env.db}
	fix := []byte(fixPatch)
	for _, m := range []string{"qwen3:8b", "gemma4:12b", "qwen3.5:9b", "mystery:7b", "qwen3", "gemma4:e4b"} {
		env.bench(env.alice, benchOpts{model: m, patch: fix})
	}
	before, e := a.modelBadges()
	if e != nil {
		t.Fatal(e)
	}
	want := map[string]int{"qwen3:8b": 0, "qwen3.5:9b": 1, "qwen3": 2, "gemma4:12b": 0, "gemma4:e4b": 1, "mystery:7b": 0}
	for m, c := range want {
		if got := before.of(m); got.Colour != c || got.Family.ID != familyOf(m).ID {
			t.Errorf("%s: %+v, want colour %d", m, got, c)
		}
	}
	env.bench(env.alice, benchOpts{model: "qwen3:latest", patch: fix})
	// A new Qwen whose first run is older than every other run still takes the next free index.
	env.bench(env.alice, benchOpts{model: "qwen3.6:27b", patch: fix})
	if _, e = env.db.Exec("UPDATE runs SET submitted_at=1 WHERE model_name='qwen3.6:27b'"); e != nil {
		t.Fatal(e)
	}
	after, e := a.modelBadges()
	if e != nil {
		t.Fatal(e)
	}
	for m, c := range want {
		if after.of(m).Colour != c {
			t.Errorf("%s changed colour to %d when models were added", m, after.of(m).Colour)
		}
	}
	if after.of("qwen3:latest") != after.of("qwen3") || len(after) != 7 {
		t.Errorf("qwen3:latest is qwen3: %+v %+v, %d models", after.of("qwen3:latest"), after.of("qwen3"), len(after))
	}
	if after.of("qwen3.6:27b").Colour != 3 {
		t.Errorf("the fourth Qwen takes colour 3: %+v", after.of("qwen3.6:27b"))
	}
	// Sixteen Qwens never share an index; past the palette size the shown colours wrap.
	for i := 0; i < 12; i++ {
		env.bench(env.alice, benchOpts{model: "qwen-extra" + strconv.Itoa(i), patch: fix})
	}
	var n, distinct int
	if e = env.db.QueryRow("SELECT count(*),count(DISTINCT colour_index) FROM model_colours WHERE family='qwen'").Scan(&n, &distinct); e != nil {
		t.Fatal(e)
	}
	if _, e = a.modelBadges(); e != nil {
		t.Fatal(e)
	}
	if e = env.db.QueryRow("SELECT count(*),count(DISTINCT colour_index) FROM model_colours WHERE family='qwen'").Scan(&n, &distinct); e != nil || n != 16 || distinct != 16 {
		t.Errorf("16 Qwens need 16 indexes: %d %d %v", n, distinct, e)
	}
	shown := map[int]bool{}
	for _, b := range must(a.modelBadges()) {
		if b.Family.ID == "qwen" {
			shown[b.Colour] = true
		}
	}
	if len(shown) != modelColourCount {
		t.Errorf("16 Qwens use all %d colours: %v", modelColourCount, shown)
	}
	// A model whose family changed (the table learned its maker) gets a colour in its new family.
	if _, e = env.db.Exec("UPDATE model_colours SET family='x-gemma',colour_index=7 WHERE model_name='gemma4:e4b'"); e != nil {
		t.Fatal(e)
	}
	if b := must(a.modelBadges()).of("gemma4:e4b"); b.Family.ID != "gemma" || b.Colour != 1 {
		t.Errorf("gemma4:e4b back in Gemma: %+v", b)
	}
}

func must(b modelBadges, e error) modelBadges {
	if e != nil {
		panic(e)
	}
	return b
}

// Migration 025 adds model_colours once; reopening the database keeps the colours.
func TestModelColoursMigrationOnce(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "gemma4:12b", patch: []byte(fixPatch)})
	if _, e := (&app{c: env.c, db: env.db}).modelBadges(); e != nil {
		t.Fatal(e)
	}
	again, e := openDB(env.c.dataDir)
	if e != nil {
		t.Fatal(e)
	}
	defer again.Close()
	var versions, rows, index int
	if e = again.QueryRow("SELECT count(*) FROM schema_migrations WHERE version='025_model_colours'").Scan(&versions); e != nil || versions != 1 {
		t.Fatalf("025 recorded %d times: %v", versions, e)
	}
	if e = again.QueryRow("SELECT count(*),MAX(colour_index) FROM model_colours WHERE model_name='gemma4:12b' AND family='gemma'").Scan(&rows, &index); e != nil || rows != 1 || index != 0 {
		t.Fatalf("gemma4:12b kept: %d rows, index %d, %v", rows, index, e)
	}
	if _, e = again.Exec("INSERT INTO model_colours(model_name,family,colour_index,assigned_at) VALUES('other','gemma',0,1)"); e == nil {
		t.Error("two models of one family must not share an index")
	}
}

// Every page that names a model gives it the same badge: the boards on home, /bench and each
// challenge, the model tags, a run page, a player page and, large, the model profile. The logos
// are served from the family table only.
func TestBadgesOnEveryPage(t *testing.T) {
	env := newBenchEnv(t)
	fix := []byte(fixPatch)
	run := env.bench(env.alice, benchOpts{model: "qwen3:8b", patch: fix})
	env.bench(env.alice, benchOpts{model: "qwen3.5:9b", patch: fix})
	env.bench(env.alice, benchOpts{model: "mystery:7b", patch: fix})
	qwen0 := `<span class="model-badge c0" title="Qwen (Alibaba)" aria-hidden="true"><img src="/static/logos/qwen-color.svg" alt=""></span>`
	qwen1 := `<span class="model-badge c1" title="Qwen (Alibaba)" aria-hidden="true"><img src="/static/logos/qwen-color.svg" alt=""></span>`
	mystery := `<span class="model-badge c0 monogram" title="mystery (maker not listed)" aria-hidden="true">M</span>`
	home := env.get("/")
	overall := home[strings.Index(home, `<section id="overall"`):]
	for path, page := range map[string]string{"/ overall": overall[:strings.Index(overall, "</section>")], "/bench": env.get("/bench"), "/c/abc-001": env.get("/c/abc-001"), "/c/abc-001?sort=tokens": env.get("/c/abc-001?sort=tokens")} {
		for _, want := range []string{qwen0 + `<a class="model-link" href="/model/qwen3:8b"`, qwen1 + `<a class="model-link" href="/model/qwen3.5:9b"`, mystery + `<a class="model-link" href="/model/mystery:7b"`} {
			if !strings.Contains(page, want) {
				t.Errorf("%s lacks %s", path, want)
			}
		}
		if strings.Contains(page, "model-dot") {
			t.Errorf("%s still has a dot", path)
		}
	}
	if board := env.get("/c/abc-001?sort=tokens"); !strings.Contains(board, qwen1+`qwen3.5:9b</a>`) || strings.Contains(board, `</span>All models</a>`) {
		t.Error("the model tags carry the badge, All models does not")
	}
	if page := env.get("/r/" + run); !strings.Contains(page, `<div class="run-head"><span class="model-badge medium c0" role="img" aria-label="Qwen (Alibaba)" title="Qwen (Alibaba)"><img src="/static/logos/qwen-color.svg" alt=""></span><h1><a href="/model/qwen3:8b">qwen3:8b</a>`) {
		t.Error("the run page heads with the model's badge")
	}
	if page := env.get("/u/Alice"); !strings.Contains(page, `<td class="model-name"><span class="model-line">`+qwen0+`<span>qwen3:8b</span></span></td>`) {
		t.Error("Best results carries the badge")
	}
	profile := env.get("/model/qwen3.5:9b")
	if !strings.Contains(profile, `<div class="model-head"><span class="model-badge large c1" role="img" aria-label="Qwen (Alibaba)" title="Qwen (Alibaba)"><img src="/static/logos/qwen-color.svg" alt=""></span><div><p class="eyebrow">model profile</p><h1>qwen3.5:9b</h1><p class="model-maker">Qwen (Alibaba)</p></div></div>`) {
		t.Error("the profile heads with the large badge and the maker")
	}
	if !strings.Contains(env.get("/model/mystery:7b"), `<span class="model-badge large c0 monogram" role="img" aria-label="mystery (maker not listed)" title="mystery (maker not listed)">M</span>`) {
		t.Error("an unknown maker's profile shows its monogram")
	}
	if about := env.get("/about"); !strings.Contains(about, `<h2 id="logos">Logos</h2>`) || !strings.Contains(about, "Logos are trademarks of their owners, used only to show who made each model; no endorsement is implied.") {
		t.Error("/about needs the Logos note")
	}
	for path, want := range map[string]int{"/static/logos/qwen-color.svg": 200, "/static/logos/ornith.png": 200, "/static/logos/README.md": 404, "/static/logos/zhipu-color.svg": 404, "/static/logos/..%2fstyle.css": 404} {
		res, e := http.Get(env.srv.URL + path)
		if e != nil {
			t.Fatal(e)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("%s: %d, want %d", path, res.StatusCode, want)
		}
		if want == 200 && (len(b) == 0 || !strings.HasPrefix(res.Header.Get("Content-Type"), "image/")) {
			t.Errorf("%s: %q", path, res.Header.Get("Content-Type"))
		}
	}
	css := string(mustAsset(t, "static/style.css"))
	for i := 0; i < modelColourCount; i++ {
		if !strings.Contains(css, ".model-badge.c"+strconv.Itoa(i)+"{--ring:var(--mc"+strconv.Itoa(i)+")}") || !regexp.MustCompile(`--mc`+strconv.Itoa(i)+`:#[0-9a-f]{6}[;}]`).MatchString(css) {
			t.Errorf("c%d has no ring colour", i)
		}
	}
}
