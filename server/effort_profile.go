package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// The model page's "Reasoning effort" section: each level the model has board runs at, side by
// side, and the level each round's boards show (pickEffort). It is there only for a model with
// a level other than its default, so a model without one has the page it had before levels.

// effortScore is one level's Score on one round.
type effortScore struct {
	Round string // "Qualifying", "v2" or "" (the only round)
	Text  string // the Score as the board shows it, "provisional" when the round would not place it
}

// effortLevelRow is one level of the model in the section's table.
type effortLevelRow struct {
	Level          string // "xhigh", or "default" / "high (default)"
	Shown          bool   // a board shows the model at this level
	Scores         []effortScore
	Rate, Percent  string // "41/45", "91%"
	Runs           int
	MedianTokens   string // over every run
	MedianThinking string // estimated thinking tokens (replyThinking) over every run, "none" when no run thought
	TypicalTime    string // as the board's Speed column, "" when no quiet solved run
	CapHits        int
}

// effortUse is the level one round's boards show, and why.
type effortUse struct {
	Round, Level, Why string
}

// effortSection is the section's data; nil when the model has only its default level.
type effortSection struct {
	Rows   []effortLevelRow
	Uses   []effortUse
	Rounds []string // the Score columns' rounds: "Qualifying" and "v2", or "" for the only one
	Margin float64  // effortMargin
}

// runThinking caches each run's estimated thinking tokens, as runNudges does its nudges.
var runThinking sync.Map // dataDir + "\x00" + run ID -> int64

// thinkingTokens is the run's estimated thinking tokens: replyThinking over its replies.
func thinkingTokens(dataDir, runID string) int64 {
	key := dataDir + "\x00" + runID
	if n, ok := runThinking.Load(key); ok {
		return n.(int64)
	}
	if !safeRunID.MatchString(runID) {
		return 0
	}
	b, e := os.ReadFile(filepath.Join(dataDir, "runs", runID, "trace.jsonl"))
	if e != nil {
		return 0
	}
	var total int64
	for _, line := range bytes.Split(b, []byte("\n")) {
		if !bytes.Contains(line, []byte(`"llm.response"`)) {
			continue
		}
		var v map[string]json.RawMessage
		if json.Unmarshal(line, &v) == nil && field(v, "event") == "llm.response" {
			total += replyThinking(v)
		}
	}
	runThinking.Store(key, total)
	return total
}

// effortRoundNames are the rounds picks are made on, in the section's order, with their names.
func effortRoundNames() [][2]string {
	if !v2On() {
		return [][2]string{{effortAll, ""}}
	}
	return [][2]string{{boardQualifying, "Qualifying"}, {boardV2, "v2"}}
}

// modelEffort is the "Reasoning effort" section of the model's page, nil when none of its
// board runs has a level other than the default.
func (a *app) modelEffort(name string) (*effortSection, error) {
	picks, e := a.loadEffortPicks()
	if e != nil || !picks.Levels {
		return nil, e
	}
	type agg struct {
		runs, solved, capHits int
		tokens, thinking      []int64
	}
	levels := map[string]*agg{}
	rows, e := a.db.Query(`SELECT r.id,COALESCE(r.think_effort,''),r.status,r.tokens_total,COALESCE(r.end_reason,'') FROM runs r WHERE r.model_name=? AND r.status IN ('passed','failed') AND `+boardRunsAll("r"), name)
	if e != nil {
		return nil, e
	}
	for rows.Next() {
		var id, level, status, end string
		var tokens int64
		if e = rows.Scan(&id, &level, &status, &tokens, &end); e != nil {
			rows.Close()
			return nil, e
		}
		g := levels[level]
		if g == nil {
			g = &agg{}
			levels[level] = g
		}
		g.runs++
		if status == "passed" {
			g.solved++
		}
		if end == "cap_hit" {
			g.capHits++
		}
		g.tokens = append(g.tokens, tokens)
		g.thinking = append(g.thinking, thinkingTokens(a.c.dataDir, id))
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return nil, e
	}
	other := false
	for level := range levels {
		other = other || level != ""
	}
	if !other {
		return nil, nil
	}
	order := make([]string, 0, len(levels))
	for level := range levels {
		order = append(order, level)
	}
	slices.SortFunc(order, func(x, y string) int { return effortRank(x) - effortRank(y) })
	rounds := effortRoundNames()
	s := &effortSection{Margin: effortMargin}
	for _, round := range rounds {
		s.Rounds = append(s.Rounds, round[1])
	}
	shown := map[string]bool{}
	def := ""
	for _, round := range rounds {
		p, ok := picks.Rounds[round[0]][name]
		if !ok {
			continue
		}
		def = cmp0(def, p.Default)
		shown[p.Level] = true
		s.Uses = append(s.Uses, effortUse{Round: round[1], Level: effortLevelName(p.Level, p.Default), Why: p.Why})
	}
	for _, level := range order {
		g := levels[level]
		x := effortLevelRow{Level: effortLevelName(level, def), Shown: shown[level], Runs: g.runs, CapHits: g.capHits, Rate: fmt.Sprintf("%d/%d", g.solved, g.runs), MedianTokens: formatCount(median(g.tokens)), MedianThinking: "none"}
		x.Percent = fmt.Sprintf("%.0f%%", 100*float64(g.solved)/float64(max(g.runs, 1)))
		if n := median(g.thinking); n > 0 {
			x.MedianThinking = "~" + formatCount(n)
		}
		key := name + effortSep + level
		for _, round := range rounds {
			score := effortScore{Round: round[1], Text: "not run"}
			for _, r := range picks.Scored[round[0]] {
				if r.Model != key {
					continue
				}
				score.Text = r.ScoreText
				if r.Provisional != "" {
					score.Text = "provisional"
				}
				x.TypicalTime = cmp0(r.TypicalTime, x.TypicalTime) // the last round's: v2 counts the qualifying challenges too
			}
			x.Scores = append(x.Scores, score)
		}
		s.Rows = append(s.Rows, x)
	}
	return s, nil
}

// effortRank orders levels in the section: the default first, then from least to most effort.
func effortRank(level string) int {
	if level == "" {
		return -1
	}
	if i := slices.Index(effortLevels, level); i >= 0 {
		return i
	}
	return len(effortLevels)
}

// effortLevelName is a level as the section names it: "xhigh", or for the default "high
// (default)" when its name is known and "default" when not.
func effortLevelName(level, def string) string {
	switch {
	case level != "":
		return level
	case def != "":
		return def + " (default)"
	}
	return "default"
}

func cmp0(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// effortBody is the section's template, after the Overview.
var effortBody = `{{with .Effort}}<section id="effort"><div class="help-head"><h2 class="section-label table-title">Reasoning effort</h2>` + helpTip("effort", "How the level is chosen", "effort") + `</div><div class="table-scroll" role="region" aria-label="Reasoning effort" tabindex="0"><table class="fastest-table model-effort"><thead><tr><th>Level</th>{{range .Rounds}}<th>{{with .}}{{.}} Score{{else}}Score{{end}}</th>{{end}}<th>Solved</th><th title="median tokens of a run">Median tokens</th><th title="median estimated thinking tokens of a run">Median thinking</th><th title="{{typicalMeaning}}">Typical time</th><th><a href="/about#cap-hit">Cap hits</a></th></tr></thead><tbody>{{range .Rows}}<tr{{if .Shown}} class="current-model"{{end}}><td class="mono">{{.Level}}{{if .Shown}}<small>on the boards</small>{{end}}</td>{{range .Scores}}<td class="mono">{{.Text}}</td>{{end}}<td><span class="token-value mono">{{.Rate}}</span><small class="mono">{{.Percent}} solved</small></td><td class="mono">{{.MedianTokens}}</td><td class="mono">{{.MedianThinking}}</td><td class="mono">{{with .TypicalTime}}{{.}}{{else}}<span class="muted">no quiet solve</span>{{end}}</td><td class="mono">{{.CapHits}} of {{.Runs}}</td></tr>{{end}}</tbody></table></div><ul class="board-note effort-uses">{{range .Uses}}<li>{{with .Round}}{{.}} boards{{else}}The boards{{end}} show <b>{{.Level}}</b>: {{.Why}}.</li>{{end}}</ul>` + helpDialog("effort", "How the level is chosen", `<p>Each level is scored on its own runs, as if it were a model of its own. The boards show one row per model, at one level. Levels are never pooled.</p><p>The default level stays unless another complete level's Score beats it by more than {{printf "%.2f" .Margin}}. That margin guards against a level that only looks better by luck. Ties go to the default, then the faster level, then the one with less compute.</p><p class="info-more"><a href="/about#effort">Full details</a></p>`) + `</section>{{end}}`
