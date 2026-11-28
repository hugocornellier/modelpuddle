package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"html/template"
	"net/http"
	"path"
	"sort"
	"strings"
	"sync"
)

// modelFamily is one row of model_families.json: a model maker's brand, the logo every model of
// it shows (static/logos, see its README for each file's source and licence) and the tag
// prefixes that pick it. A family with no logo shows its monogram.
type modelFamily struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Maker    string   `json:"maker"`
	Logo     string   `json:"logo"`
	Monogram string   `json:"monogram"`
	Dark     bool     `json:"dark"`  // a light logo: it sits on a dark disc
	Fill     bool     `json:"fill"`  // a logo with its own background: it fills the disc
	Scale    int      `json:"scale"` // the logo's size in percent when 100 looks too big or small (style.css .z90 and so on)
	Prefixes []string `json:"prefixes"`
	URL      string   `json:"url"`
}

//go:embed model_families.json
var modelFamiliesJSON []byte

var modelFamilies = loadModelFamilies(modelFamiliesJSON)

// familyPrefix is one tag prefix of a family; modelFamilyPrefixes holds them longest first, so
// "qwen3-coder" would win over "qwen" if both were listed.
type familyPrefix struct {
	prefix string
	family *modelFamily
}

var modelFamilyPrefixes = sortedFamilyPrefixes(modelFamilies)

func loadModelFamilies(b []byte) []*modelFamily {
	var out []*modelFamily
	if e := json.Unmarshal(b, &out); e != nil {
		panic("model_families.json: " + e.Error())
	}
	return out
}

func sortedFamilyPrefixes(families []*modelFamily) []familyPrefix {
	var out []familyPrefix
	for _, f := range families {
		for _, p := range f.Prefixes {
			out = append(out, familyPrefix{strings.ToLower(p), f})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i].prefix) > len(out[j].prefix) })
	return out
}

// familyOf gives a model's family by the longest matching tag prefix, matched on the name
// after any registry or namespace path ("hf.co/org/Qwen3-8B-GGUF" is a Qwen). A model no
// prefix matches gets a monogram family named for its tag's leading letters, so a new model
// never breaks a page and models sharing that word share a family.
func familyOf(model string) *modelFamily {
	name := strings.ToLower(model)
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	for _, p := range modelFamilyPrefixes {
		if strings.HasPrefix(name, p.prefix) {
			return p.family
		}
	}
	word := strings.TrimLeftFunc(name, func(r rune) bool { return r < 'a' || r > 'z' })
	if i := strings.IndexFunc(word, func(r rune) bool { return r < 'a' || r > 'z' }); i >= 0 {
		word = word[:i]
	}
	if word == "" {
		return &modelFamily{ID: "x-other", Name: "other", Monogram: "#"}
	}
	return &modelFamily{ID: "x-" + word, Name: word, Monogram: strings.ToUpper(word[:1])}
}

// modelColourCount is the size of the ring palette in style.css (--mc0 to --mc13).
const modelColourCount = 14

// modelBadge is what a page shows before a model's name: its family's logo, ringed in the
// model's colour. Colour is the palette index (-1: none assigned, a muted ring).
type modelBadge struct {
	Family *modelFamily
	Colour int
}

// modelBadges maps a board model name to its badge.
type modelBadges map[string]modelBadge

// of gives a model's badge; a name the map lacks (never on a board) gets its family and a
// muted ring.
func (b modelBadges) of(model string) modelBadge {
	if x, ok := b[colourKey(model)]; ok {
		return x
	}
	return modelBadge{Family: familyOf(model), Colour: -1}
}

// colourKey is the name a colour is kept under: "qwen3" and "qwen3:latest" are one model.
func colourKey(model string) string { return peakKey(model) }

// modelColourSalt seeds colourStart's hash. It is fixed: changing it would move where every
// model not yet coloured starts (kept colours stay as they are).
const modelColourSalt = "mp:"

// colourStart is where a model's colour search starts: FNV-1a (32-bit) of the salt and its
// colour key, mod the palette size. It looks random, so the first model of each family is not
// always the same colour, but is the same on every server and every run.
func colourStart(model string) int {
	h := fnv.New32a()
	h.Write([]byte(modelColourSalt + colourKey(model)))
	return int(h.Sum32() % modelColourCount)
}

// nextColour gives a model starting at start the first colour its family does not show yet,
// probing start, start+1 and on round the palette. When the family already shows every colour
// it repeats start's, kept under the next index the family has not used (start plus a multiple
// of the palette size), since model_colours keeps each index once per family.
func nextColour(start int, used map[int]bool) int {
	shown := map[int]bool{}
	for i := range used {
		shown[i%modelColourCount] = true
	}
	for k := 0; k < modelColourCount; k++ {
		if c := (start + k) % modelColourCount; !shown[c] {
			return c
		}
	}
	i := start
	for used[i] {
		i += modelColourCount
	}
	return i
}

var modelColourMu sync.Mutex

// modelBadges gives every model with a run its badge. Colours are kept in model_colours: a
// model seen for the first time takes nextColour from its colourStart, models in order of
// their first run, so adding a model never changes another's colour, and two models of one
// family never share one until the family outgrows the palette. A model whose family changed
// (model_families.json learned its maker) is given a colour in its new family. This is the only
// place colours are given; the mutex and one transaction keep concurrent pages from racing, and
// UNIQUE(family,colour_index) backs them.
func (a *app) modelBadges() (modelBadges, error) {
	modelColourMu.Lock()
	defer modelColourMu.Unlock()
	rows, e := a.db.Query("SELECT model_name,MIN(submitted_at) FROM runs GROUP BY model_name")
	if e != nil {
		return nil, e
	}
	first := map[string]int64{}
	for rows.Next() {
		var name string
		var at int64
		if e = rows.Scan(&name, &at); e != nil {
			rows.Close()
			return nil, e
		}
		key := colourKey(name)
		if t, ok := first[key]; !ok || at < t {
			first[key] = at
		}
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return nil, e
	}
	type kept struct {
		family string
		index  int
	}
	stored := map[string]kept{}
	used := map[string]map[int]bool{}
	rows, e = a.db.Query("SELECT model_name,family,colour_index FROM model_colours")
	if e != nil {
		return nil, e
	}
	for rows.Next() {
		var name string
		var k kept
		if e = rows.Scan(&name, &k.family, &k.index); e != nil {
			rows.Close()
			return nil, e
		}
		stored[name] = k
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return nil, e
	}
	var fresh []string
	for name := range first {
		k, ok := stored[name]
		if ok && k.family == familyOf(name).ID {
			if used[k.family] == nil {
				used[k.family] = map[int]bool{}
			}
			used[k.family][k.index] = true
			continue
		}
		fresh = append(fresh, name)
	}
	sort.Slice(fresh, func(i, j int) bool {
		if first[fresh[i]] != first[fresh[j]] {
			return first[fresh[i]] < first[fresh[j]]
		}
		return fresh[i] < fresh[j]
	})
	if len(fresh) > 0 {
		tx, e := a.db.Begin()
		if e != nil {
			return nil, e
		}
		for _, name := range fresh {
			family := familyOf(name).ID
			if used[family] == nil {
				used[family] = map[int]bool{}
			}
			i := nextColour(colourStart(name), used[family])
			used[family][i] = true
			if _, e = tx.Exec("INSERT INTO model_colours(model_name,family,colour_index,assigned_at) VALUES(?,?,?,?) ON CONFLICT(model_name) DO UPDATE SET family=excluded.family,colour_index=excluded.colour_index,assigned_at=excluded.assigned_at", name, family, i, now()); e != nil {
				tx.Rollback()
				return nil, fmt.Errorf("model colour for %s: %w", name, e)
			}
			stored[name] = kept{family, i}
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
	}
	out := modelBadges{}
	for name := range first {
		out[name] = modelBadge{Family: familyOf(name), Colour: stored[name].index % modelColourCount}
	}
	return out, nil
}

// badgeHTML renders a badge: the logo (or monogram) on a neutral disc, in a ring of the model's
// colour, at size "" (boards), "medium" (a run page) or "large" (a model profile). The maker is
// the hover title; screen readers skip the small badges on boards, where the model name
// follows each one, and read a page heading's badge by its label.
func badgeHTML(b modelBadge, size string) template.HTML {
	f := b.Family
	if f == nil {
		f = &modelFamily{ID: "x-other", Name: "other", Monogram: "#"}
	}
	class := "model-badge"
	if size != "" {
		class += " " + size
	}
	if b.Colour >= 0 {
		class += fmt.Sprintf(" c%d", b.Colour)
	}
	inner := ""
	switch {
	case f.Logo != "":
		if f.Dark {
			class += " dark"
		}
		if f.Fill {
			class += " fill"
		}
		if f.Scale != 0 {
			class += fmt.Sprintf(" z%d", f.Scale)
		}
		inner = `<img src="/static/logos/` + template.HTMLEscapeString(f.Logo) + `" alt="">`
	default:
		class += " monogram"
		if f.Dark {
			class += " dark"
		}
		inner = template.HTMLEscapeString(f.Monogram)
	}
	title := template.HTMLEscapeString(familyTitle(f))
	if size != "" {
		return template.HTML(`<span class="` + class + `" role="img" aria-label="` + title + `" title="` + title + `">` + inner + `</span>`)
	}
	return template.HTML(`<span class="` + class + `" title="` + title + `" aria-hidden="true">` + inner + `</span>`)
}

// familyTitle names the family and, when it differs, its maker: "Qwen (Alibaba)", "NVIDIA".
func familyTitle(f *modelFamily) string {
	if strings.HasPrefix(f.ID, "x-") {
		return f.Name + " (maker not listed)"
	}
	if f.Maker == "" {
		return f.Name
	}
	if strings.HasPrefix(f.Maker, f.Name) {
		return f.Maker
	}
	return f.Name + " (" + f.Maker + ")"
}

// familyLogo serves a family logo from static/logos; only the files model_families.json names.
func (a *app) familyLogo(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	for _, f := range modelFamilies {
		if f.Logo != name || name == "" {
			continue
		}
		b, e := assets.ReadFile("static/logos/" + name)
		if e != nil {
			break
		}
		switch path.Ext(name) {
		case ".svg":
			w.Header().Set("Content-Type", "image/svg+xml")
		case ".png":
			w.Header().Set("Content-Type", "image/png")
		}
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.Write(b)
		return
	}
	a.notFound(w, r)
}
