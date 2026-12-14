package main

import (
	"bufio"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
)

// unrankedReasons are the reason categories of a model that was tested but not benchmarked,
// in the plain words the "Tested, not ranked" section shows.
var unrankedReasons = map[string]string{
	"tool-calls":   "Tool calls do not work",
	"stuck":        "Got stuck on the trial task",
	"too-big":      "Too big for the bench Mac",
	"engine-error": "Ollama could not run it",
	"other":        "Other",
}

// unrankedHeader is the first line of the TSV that admin import-unranked reads.
const unrankedHeader = "model\tquant\ttested\treason\tstatus\tdetail"

var unrankedModelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$`)

type unrankedModel struct {
	Model, Quant, Tested, Reason, Status, Detail string
}

func (u unrankedModel) ReasonText() string { return unrankedReasons[u.Reason] }

// Retrying is true when another try is queued; a final entry stays until the model's Ollama
// build or the harness changes.
func (u unrankedModel) Retrying() bool { return u.Status == "retrying" }

// parseUnranked reads the lead's TSV: the header line, then one model per line. Blank lines and
// lines starting with # are skipped.
func parseUnranked(r io.Reader) ([]unrankedModel, error) {
	var out []unrankedModel
	seen := map[string]bool{}
	scan := bufio.NewScanner(r)
	line, header := 0, false
	for scan.Scan() {
		line++
		text := strings.TrimRight(scan.Text(), "\r")
		if strings.TrimSpace(text) == "" || strings.HasPrefix(text, "#") {
			continue
		}
		if !header {
			if text != unrankedHeader {
				return nil, fmt.Errorf("line %d: the header must be %q", line, strings.ReplaceAll(unrankedHeader, "\t", "<tab>"))
			}
			header = true
			continue
		}
		f := strings.Split(text, "\t")
		if len(f) != 6 {
			return nil, fmt.Errorf("line %d: %d fields, want 6 (%s)", line, len(f), strings.ReplaceAll(unrankedHeader, "\t", ", "))
		}
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		u := unrankedModel{Model: f[0], Quant: f[1], Tested: f[2], Reason: f[3], Status: f[4], Detail: f[5]}
		if !unrankedModelName.MatchString(u.Model) {
			return nil, fmt.Errorf("line %d: invalid model tag %q", line, u.Model)
		}
		if seen[u.Model] {
			return nil, fmt.Errorf("line %d: %s is listed twice", line, u.Model)
		}
		seen[u.Model] = true
		if u.Quant == "" || len(u.Quant) > 40 {
			return nil, fmt.Errorf("line %d: quant must be 1 to 40 characters", line)
		}
		if d, e := time.Parse("2006-01-02", u.Tested); e != nil || d.Format("2006-01-02") != u.Tested {
			return nil, fmt.Errorf("line %d: tested must be a date like 2026-11-27, not %q", line, u.Tested)
		}
		if _, ok := unrankedReasons[u.Reason]; !ok {
			return nil, fmt.Errorf("line %d: unknown reason %q (tool-calls, stuck, too-big, engine-error or other)", line, u.Reason)
		}
		if u.Status != "final" && u.Status != "retrying" {
			return nil, fmt.Errorf("line %d: status must be final or retrying, not %q", line, u.Status)
		}
		if u.Detail == "" || len(u.Detail) > 300 {
			return nil, fmt.Errorf("line %d: detail must be 1 to 300 characters", line)
		}
		out = append(out, u)
	}
	if e := scan.Err(); e != nil {
		return nil, e
	}
	if !header {
		return nil, errors.New("empty file: the header line is missing")
	}
	return out, nil
}

// importUnranked makes the unranked_models table match the TSV at path: new and changed models
// are written, models no longer in it are removed. Without yes it only prints what it would do.
func importUnranked(db *sql.DB, path string, yes bool, out io.Writer) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	list, e := parseUnranked(f)
	f.Close()
	if e != nil {
		return fmt.Errorf("%s: %w", path, e)
	}
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	old := map[string]unrankedModel{}
	rows, e := tx.Query("SELECT model,quant,tested,reason,status,detail FROM unranked_models")
	if e != nil {
		return e
	}
	for rows.Next() {
		var u unrankedModel
		if e = rows.Scan(&u.Model, &u.Quant, &u.Tested, &u.Reason, &u.Status, &u.Detail); e != nil {
			rows.Close()
			return e
		}
		old[u.Model] = u
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return e
	}
	verb := "would "
	if yes {
		verb = ""
	}
	changes := 0
	keep := map[string]bool{}
	for _, u := range list {
		keep[u.Model] = true
		before, had := old[u.Model]
		if had && before == u {
			continue
		}
		changes++
		action := "add"
		if had {
			action = "update"
		}
		var benched int
		if e = tx.QueryRow("SELECT count(*) FROM runs r WHERE r.model_name=? AND r.status IN ('passed','failed') AND "+boardRunsAll("r"), u.Model).Scan(&benched); e != nil {
			return e
		}
		note := ""
		if benched > 0 {
			note = fmt.Sprintf(" (it has %d graded %s on the board, so the section does not show it)", benched, plural(benched, "run", "runs"))
		}
		if _, e = fmt.Fprintf(out, "%s%s %s: %s, %s, tested %s%s\n", verb, action, u.Model, u.Reason, u.Status, u.Tested, note); e != nil {
			return e
		}
		if yes {
			if _, e = tx.Exec("INSERT INTO unranked_models(model,quant,tested,reason,status,detail,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(model) DO UPDATE SET quant=excluded.quant,tested=excluded.tested,reason=excluded.reason,status=excluded.status,detail=excluded.detail,updated_at=excluded.updated_at", u.Model, u.Quant, u.Tested, u.Reason, u.Status, u.Detail, now()); e != nil {
				return e
			}
		}
	}
	for model := range old {
		if keep[model] {
			continue
		}
		changes++
		if _, e = fmt.Fprintf(out, "%sremove %s\n", verb, model); e != nil {
			return e
		}
		if yes {
			if _, e = tx.Exec("DELETE FROM unranked_models WHERE model=?", model); e != nil {
				return e
			}
		}
	}
	if !yes {
		_, e = fmt.Fprintf(out, "Dry run: %d %s; run again with --yes to apply.\n", changes, plural(changes, "change", "changes"))
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	_, e = fmt.Fprintf(out, "Applied %d %s; %d %s listed.\n", changes, plural(changes, "change", "changes"), len(list), plural(len(list), "model", "models"))
	return e
}

// unrankedModels lists the tested, not ranked models, newest test first. A model with a graded
// run on the minimal benchmark board is left out: once it is benched it is on the board instead.
func (a *app) unrankedModels() ([]unrankedModel, error) {
	rows, e := a.db.Query("SELECT u.model,u.quant,u.tested,u.reason,u.status,u.detail FROM unranked_models u WHERE NOT EXISTS (SELECT 1 FROM runs r WHERE r.model_name=u.model AND r.status IN ('passed','failed') AND " + boardRunsAll("r") + ") ORDER BY u.tested DESC,u.model")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []unrankedModel
	for rows.Next() {
		var u unrankedModel
		if e = rows.Scan(&u.Model, &u.Quant, &u.Tested, &u.Reason, &u.Status, &u.Detail); e != nil {
			return nil, e
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// unrankedBody is the "Tested, not ranked" section under the overall board (/leaderboard) and the
// minimal benchmark board (/bench). It renders nothing when no model is listed.
var unrankedBody = `{{if .}}<section id="tested-not-ranked" class="tested-not-ranked"><div class="section-head help-head"><h2 class="section-label table-title">Tested, not ranked</h2><span class="muted mono section-meta">{{len .}} {{if eq (len .) 1}}model{{else}}models{{end}} · not on the board</span>` + helpTip("unranked", "Why no score?", "tested-not-ranked") + `</div>` + helpDialog("unranked", "Why no score?", `<p>We tried these models but could not benchmark them. So they have no score. Each one says why.</p><p><strong>Retrying</strong>: another try is queued.</p><p><strong>Final</strong>: no new try until its Ollama build or our harness changes.</p><p class="info-more"><a href="/about#tested-not-ranked" target="_top">What this means</a></p>`) + `<ul class="tested-list">{{range .}}<li><div class="tested-model"><span class="mono"{{with modelAliasTag .Model}} title="Ollama tag: {{.}}"{{end}}>{{modelName .Model}}</span> <span class="quant mono">{{.Quant}}</span></div><div class="tested-why"><strong>{{.ReasonText}}</strong><small>{{.Detail}}</small></div><div class="tested-meta mono">{{if .Retrying}}<span class="tag retrying" title="another try is queued">retrying</span>{{else}}<span class="tag" title="not retested until its Ollama build or our harness changes">final</span>{{end}}<small>tested {{.Tested}}</small></div></li>{{end}}</ul></section>{{end}}`
