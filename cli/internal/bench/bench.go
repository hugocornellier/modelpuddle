// Package bench runs autonomous benchmark sweeps: every model gets the same conversation
// (a frozen preset, then the frozen nudge while the tests fail), with no human messages.
package bench

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"modelpuddle.com/puddle/internal/agent"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
	"modelpuddle.com/puddle/internal/tools"
)

// CheckEnvironment runs the challenge's public tests once on a fresh copy of its starting
// repo, outside any run, so a missing toolchain stops that challenge's runs instead of
// scoring each of them as unsolved.
func CheckEnvironment(ctx context.Context, home string, c challenge.Challenge) error {
	cfg, err := harness.ForBench(c.Meta.HarnessOverrides())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(home), 0700); err != nil {
		return err
	}
	scratch, err := os.MkdirTemp(Dir(home), "envcheck-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	run, ws, err := c.CreateRun(scratch)
	if err != nil {
		return err
	}
	if _, err := (tools.Runner{Challenge: c, Workspace: ws, RunDir: run, Config: cfg}).RunTests(ctx); err != nil {
		return fmt.Errorf("the tests cannot run here: %w", err)
	}
	return nil
}

// Line is one finished run in the sweep summary ($PUDDLE_HOME/bench/summary.jsonl).
type Line struct {
	RunID          string        `json:"run_id"`
	RunDir         string        `json:"run_dir"`
	Model          string        `json:"model"`
	ChallengeID    string        `json:"challenge_id"`
	Preset         string        `json:"preset"`
	PromptSHA256   string        `json:"prompt_sha256"`
	Seed           int           `json:"seed"`
	HarnessVersion string        `json:"harness_version"`
	Reason         string        `json:"reason"`
	Timeout        string        `json:"timeout,omitempty"`
	Cap            string        `json:"cap,omitempty"`
	Solved         bool          `json:"solved"`
	Passed         int           `json:"passed"`
	Total          int           `json:"total"`
	TotalTokens    int           `json:"total_tokens"`
	InferenceMS    int64         `json:"inference_ms"`
	WallMS         int64         `json:"wall_ms"`
	Nudges         int           `json:"nudges"`
	Error          string        `json:"error,omitempty"`
	Machine        *Machine      `json:"machine,omitempty"`
	QuietGate      *Gate         `json:"quiet_gate,omitempty"`
	EngineMemory   *EngineMemory `json:"engine_memory,omitempty"`
	FinishedAt     string        `json:"finished_at"`
}

// Key identifies a combination for --resume. The harness version is part of it, so a sweep on
// a new bench harness reruns combinations finished on an older one.
func (l Line) Key() string {
	return strings.Join([]string{l.Model, l.ChallengeID, l.Preset, l.PromptSHA256, fmt.Sprint(l.Seed), l.HarnessVersion}, "\x00")
}

// Finished reports whether the run is a result of the model (any end reason except an
// infrastructure error or an abandoned sweep); --resume skips finished combinations.
func (l Line) Finished() bool {
	return l.Reason == "done" || l.Reason == "cap_hit" || l.Reason == "timeout"
}

func Dir(home string) string         { return filepath.Join(home, "bench") }
func SummaryPath(home string) string { return filepath.Join(Dir(home), "summary.jsonl") }

// ReadSummary reads every line of the sweep summary; a missing file is empty.
func ReadSummary(home string) ([]Line, error) {
	return readLines[Line](SummaryPath(home))
}

func readLines[T any](path string) ([]T, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []T
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		text := strings.TrimSpace(scanner.Text())
		if text == "" {
			continue
		}
		var v T
		if err := json.Unmarshal([]byte(text), &v); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		out = append(out, v)
	}
	return out, scanner.Err()
}

func appendLine(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Job is one run of a sweep: one model on one challenge with one seed.
type Job struct {
	Model     string
	Challenge challenge.Challenge
	Seed      int
}

// Orders of a sweep. RunsFirst (the default) is seed-major: every model and challenge gets
// its first seed before any gets its second, so a sweep that stops early still covers every
// combination; within one pass each model's runs are consecutive, so it is loaded once per
// pass. ModelFirst runs every seed of a model before the next model.
const (
	RunsFirst  = "runs-first"
	ModelFirst = "model-first"
)

// Plan lists a sweep's jobs in order.
func Plan(models []string, challenges []challenge.Challenge, runs, seedStart int, order string) []Job {
	var jobs []Job
	if order == ModelFirst {
		for _, m := range models {
			for _, c := range challenges {
				for s := 0; s < runs; s++ {
					jobs = append(jobs, Job{m, c, seedStart + s})
				}
			}
		}
		return jobs
	}
	for s := 0; s < runs; s++ {
		for _, m := range models {
			for _, c := range challenges {
				jobs = append(jobs, Job{m, c, seedStart + s})
			}
		}
	}
	return jobs
}

// RunOne runs one benchmark run to its end and always writes final.patch and run.end
// (unless the run could not start at all). A non-nil watch samples the machine while the
// model works and records it as run.end "machine". The engine's memory for the model is
// polled throughout and its peak recorded as run.end "engine_memory".
func RunOne(ctx context.Context, home, ollamaURL string, job Job, preset harness.Preset, watch *Watch) (Line, error) {
	c := job.Challenge
	line := Line{Model: job.Model, ChallengeID: c.Meta.ID, Preset: preset.ID, PromptSHA256: preset.SHA256, Seed: job.Seed, HarnessVersion: harness.BenchVersion}
	cfg, err := harness.ForBench(c.Meta.HarnessOverrides())
	if err != nil {
		return line, err
	}
	client, err := ollama.New(ollamaURL, job.Model, cfg)
	if err != nil {
		return line, err
	}
	client.Setting = harness.ThinkAuto
	a, err := agent.NewBench(ctx, c, cfg, client, home, agent.Bench{Preset: preset, Seed: job.Seed})
	if err != nil {
		return line, ollama.FriendlyError(err)
	}
	line.RunDir, line.RunID = a.RunDir, filepath.Base(a.RunDir)
	rules := *cfg.Bench
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(rules.RunTimeoutSeconds)*time.Second)
	defer cancel()
	stopMemory := watchMemory(ctx, MemoryInterval, client.LoadedMemory)
	stopWatch := watch.Start(ctx)
	nudges, turnErr := Converse(runCtx, a, preset, rules)
	machine := stopWatch()
	memory := stopMemory()
	line.Nudges = nudges
	reason, extra := EndReason(ctx, turnErr)
	extra["nudges"] = nudges
	if machine != nil {
		extra["machine"] = machine
		extra["quiet_gate"] = machine.Gate
		line.Machine, line.QuietGate = machine, &machine.Gate
	}
	if memory != nil {
		extra["engine_memory"] = memory
		line.EngineMemory = memory
	}
	line.Reason = reason
	if t, ok := extra["timeout"].(string); ok {
		line.Timeout = t
	}
	if c, ok := extra["cap"].(string); ok {
		line.Cap = c
	}
	if e, ok := extra["error"].(string); ok {
		line.Error = e
	}
	if _, err := a.EndWith(reason, extra); err != nil {
		return line, err
	}
	if a.LastTest != nil {
		line.Passed, line.Total = a.LastTest.Passed, a.LastTest.Total
	}
	line.Solved = reason == "done" && a.LastTest != nil && a.LastTest.AllPassed()
	line.TotalTokens, line.InferenceMS = a.Total(), a.InferenceMS
	line.WallMS = time.Since(a.Start).Milliseconds()
	line.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	return line, nil
}

// Converse sends the preset, then a nudge each time the model ends its turn while the last
// test run is not all passing, at most rules.MaxNudges times. The nudge says the run's test
// state (rules.NudgeFor), so it never claims the tests fail when no run has said so, and
// first says so when the model's tool call was inside its thinking (rules.AfterThinkingCall).
func Converse(ctx context.Context, a *agent.Agent, preset harness.Preset, rules harness.BenchRules) (int, error) {
	nudges := 0
	err := a.HarnessTurn(ctx, "preset", preset.Text)
	for err == nil {
		if a.LastTest != nil && a.LastTest.AllPassed() {
			break
		}
		if nudges >= rules.MaxNudges {
			break
		}
		nudges++
		nudge := rules.NudgeFor(a.LastTest == nil, a.EditedSinceTest)
		if a.ThinkingCall {
			nudge = rules.AfterThinkingCall(nudge)
		}
		err = a.HarnessTurn(ctx, "nudge", nudge)
	}
	return nudges, err
}

// EndReason maps the conversation's error to the run's end reason and the extra run.end
// fields: done, cap_hit (with cap), timeout (with timeout: request or run), abandoned
// (the sweep was interrupted) or error (with error).
func EndReason(sweep context.Context, err error) (string, map[string]any) {
	var timeout *agent.TimeoutError
	switch {
	case err == nil:
		return "done", map[string]any{}
	case errors.As(err, &timeout):
		return "timeout", map[string]any{"timeout": timeout.Limit}
	case strings.Contains(err.Error(), "cap reached"):
		return "cap_hit", map[string]any{"cap": err.Error()}
	case errors.Is(err, agent.ErrContextFull):
		return "cap_hit", map[string]any{"cap": agent.ErrContextFull.Error()}
	case sweep.Err() != nil || errors.Is(err, context.Canceled):
		return "abandoned", map[string]any{}
	}
	return "error", map[string]any{"error": err.Error()}
}

// Row is one line of the final table.
type Row struct {
	Model, Challenge string
	Runs, Solved     int
	// Quiet counts the runs with a machine record that was quiet.
	Quiet                           int
	MedianTokens                    int
	MedianInferenceMS, MedianWallMS int64
}

// Table groups lines by model and challenge, in the order they first appear.
func Table(lines []Line) []Row {
	var order []string
	groups := map[string][]Line{}
	for _, l := range lines {
		k := l.Model + "\x00" + l.ChallengeID
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], l)
	}
	var rows []Row
	for _, k := range order {
		g := groups[k]
		r := Row{Model: g[0].Model, Challenge: g[0].ChallengeID, Runs: len(g)}
		var tokens, inference, wall []int64
		for _, l := range g {
			if l.Solved {
				r.Solved++
			}
			if l.Machine != nil && l.Machine.Quiet {
				r.Quiet++
			}
			tokens = append(tokens, int64(l.TotalTokens))
			inference = append(inference, l.InferenceMS)
			wall = append(wall, l.WallMS)
		}
		r.MedianTokens = int(median(tokens))
		r.MedianInferenceMS, r.MedianWallMS = median(inference), median(wall)
		rows = append(rows, r)
	}
	return rows
}

func median(v []int64) int64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]int64(nil), v...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

// PrintTable writes the final table.
func PrintTable(w io.Writer, rows []Row) {
	headers := []string{"model", "challenge", "solved/N", "quiet/N", "median tokens", "median inference", "median wall"}
	cells := [][]string{headers}
	for _, r := range rows {
		cells = append(cells, []string{r.Model, r.Challenge, fmt.Sprintf("%d/%d", r.Solved, r.Runs), fmt.Sprintf("%d/%d", r.Quiet, r.Runs), fmt.Sprint(r.MedianTokens), seconds(r.MedianInferenceMS), seconds(r.MedianWallMS)})
	}
	widths := make([]int, len(headers))
	for _, row := range cells {
		for i, c := range row {
			if len(c) > widths[i] {
				widths[i] = len(c)
			}
		}
	}
	for _, row := range cells {
		parts := make([]string, len(row))
		for i, c := range row {
			parts[i] = c + strings.Repeat(" ", widths[i]-len(c))
		}
		fmt.Fprintln(w, strings.TrimRight(strings.Join(parts, "  "), " "))
	}
}

func seconds(ms int64) string { return fmt.Sprintf("%.1f s", float64(ms)/1000) }
