package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"modelpuddle.com/puddle/internal/account"
	"modelpuddle.com/puddle/internal/bench"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
)

func TestParseBenchArgs(t *testing.T) {
	b, err := parseBenchArgs([]string{"--preset", "minimal", "--challenge", "go-001", "--models", "qwen3:4b-instruct,qwen3:8b", "--runs", "2"})
	if err != nil || b.preset != "minimal" || b.challenges != "go-001" || b.runs != 2 || b.seedStart != 1 || b.order != bench.RunsFirst || !b.download || b.submit || b.resume {
		t.Fatalf("%+v %v", b, err)
	}
	if got := splitList(b.models); len(got) != 2 || got[1] != "qwen3:8b" {
		t.Fatalf("models: %q", got)
	}
	b, err = parseBenchArgs([]string{"--preset", "x.txt", "--challenges", "all", "--order", "model-first", "--seed-start", "4", "--resume", "--submit", "--no-download"})
	if err != nil || b.models != "all" || b.runs != 3 || b.seedStart != 4 || b.order != bench.ModelFirst || b.download || !b.submit || !b.resume || b.maxWait != bench.DefaultMaxWait {
		t.Fatalf("%+v %v", b, err)
	}
	if b, err = parseBenchArgs([]string{"--preset", "minimal", "--challenge", "a", "--max-wait", "30s"}); err != nil || b.maxWait != 30*time.Second {
		t.Fatalf("--max-wait: %+v %v", b, err)
	}
	for _, args := range [][]string{
		{"--challenge", "go-001"},
		{"--preset", "minimal"},
		{"--preset", "minimal", "--challenge", "a", "--challenges", "all"},
		{"--preset", "minimal", "--challenge", "a", "--runs", "0"},
		{"--preset", "minimal", "--challenge", "a", "--order", "random"},
		{"--preset", "minimal", "--challenge", "a", "--informed"},
		{"--preset", "minimal", "--challenge", "a", "--max-wait", "soon"},
		{"--preset", "minimal", "--challenge", "a", "--max-wait", "-1m"},
	} {
		if _, err := parseBenchArgs(args); err == nil {
			t.Errorf("%q must fail", args)
		}
	}
}

func writeBenchRun(t *testing.T, home, id string) bench.Line {
	t.Helper()
	dir := filepath.Join(home, "runs", id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	trace := "{\"event\":\"schema\",\"version\":1}\n{\"event\":\"run.start\",\"challenge_id\":\"abc-001\",\"harness_version\":\"0.2.0-dev\",\"bench\":true,\"seed\":1,\"sampler\":{\"seed\":1}}\n{\"event\":\"run.end\",\"reason\":\"timeout\",\"totals\":{\"human_turns\":0,\"harness_turns\":1}}\n"
	if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), []byte(trace), 0600); err != nil {
		t.Fatal(err)
	}
	l := bench.Line{RunID: id, RunDir: dir, Model: "m", ChallengeID: "abc-001", Preset: "minimal", Seed: len(id), Reason: "timeout"}
	if err := os.MkdirAll(bench.Dir(home), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(bench.SummaryPath(home), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	json.NewEncoder(f).Encode(l)
	return l
}

// puddle submit --bench --all-unsubmitted marks a duplicate_run as submitted, keeps a run the
// full queue refused, and waits 60 s before the next upload.
func TestBenchThinkFlag(t *testing.T) {
	for value, want := range map[string]harness.ThinkSetting{"": harness.ThinkAuto, "auto": harness.ThinkAuto, "on": harness.ThinkOn, "off": harness.ThinkOff} {
		args := []string{"--preset", "minimal", "--challenge", "a"}
		if value != "" {
			args = append(args, "--think", value)
		}
		if b, err := parseBenchArgs(args); err != nil || b.think != want {
			t.Fatalf("--think %q: %v %v", value, b.think, err)
		}
	}
	if _, err := parseBenchArgs([]string{"--preset", "minimal", "--challenge", "a", "--think", "maybe"}); err == nil || !strings.Contains(err.Error(), "--think must be auto, on or off") {
		t.Fatalf("bad --think: %v", err)
	}
}

// --think off is refused before the sweep starts for a model named in --models that cannot
// turn thinking off; with --models all that model is left out.
func TestThinkOffModels(t *testing.T) {
	check := func(ctx context.Context, model string) error {
		if strings.HasPrefix(model, "gpt-oss") {
			return fmt.Errorf("%s: %w (Ollama runs it with gpt-oss reasoning, which has no off setting)", model, ollama.ErrThinkingNotDisabled)
		}
		return nil
	}
	ctx := context.Background()
	if _, err := thinkOffModels(ctx, []string{"qwen3:8b", "gpt-oss:20b"}, false, check); err == nil || !strings.Contains(err.Error(), "--think off cannot be honoured: gpt-oss:20b: the model cannot disable thinking") {
		t.Fatalf("named model: %v", err)
	}
	if kept, err := thinkOffModels(ctx, []string{"gpt-oss:20b", "qwen3:8b"}, true, check); err != nil || strings.Join(kept, ",") != "qwen3:8b" {
		t.Fatalf("all: %v %v", kept, err)
	}
	if _, err := thinkOffModels(ctx, []string{"gpt-oss:20b"}, true, check); err == nil {
		t.Fatal("no model left must refuse the sweep")
	}
	if kept, err := thinkOffModels(ctx, []string{"qwen3:8b"}, false, check); err != nil || len(kept) != 1 {
		t.Fatalf("fine model: %v %v", kept, err)
	}
}

func TestSubmitBenchDuplicateAndFullQueue(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PUDDLE_HOME", home)
	t.Setenv("PUDDLE_SERVER", "http://127.0.0.1:1")
	for _, id := range []string{"r1", "r2", "r3"} {
		writeBenchRun(t, home, id)
	}
	var waits []time.Duration
	saved := benchBackoff
	benchBackoff = func(ctx context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	}
	defer func() { benchBackoff = saved }()
	answers := map[string]error{
		"r1": &account.ServerError{Status: 409, Code: account.CodeDuplicateRun, Message: "this seed was already submitted"},
		"r2": &account.ServerError{Status: 429, Code: account.CodeBenchQueueFull, Message: "queue full"},
	}
	var sent []string
	calls := accountCalls{
		submitBench: func(ctx context.Context, server, dir string) (account.Verdict, error) {
			id := filepath.Base(dir)
			sent = append(sent, id)
			if err := answers[id]; err != nil {
				return account.Verdict{}, err
			}
			return account.Verdict{RunID: "remote-" + id, Status: "passed", Mode: account.ModeBlind}, nil
		},
	}
	err := runWithAccount(context.Background(), []string{"submit", "--bench", "--all-unsubmitted"}, calls)
	if err == nil || !strings.Contains(err.Error(), "1 of 3") || strings.Join(sent, ",") != "r1,r2,r3" {
		t.Fatalf("first pass: %v, sent %v", err, sent)
	}
	if len(waits) != 1 || waits[0] <= 50*time.Second || waits[0] > bench.QueueFullBackoff {
		t.Fatalf("want one wait of up to 60 s before r3, got %v", waits)
	}
	delete(answers, "r2")
	sent, waits = nil, nil
	if err := runWithAccount(context.Background(), []string{"submit", "--bench", "--all-unsubmitted"}, calls); err != nil || strings.Join(sent, ",") != "r2" || len(waits) != 0 {
		t.Fatalf("retry: %v, sent %v, waits %v", err, sent, waits)
	}
}

func TestSubmitBenchAllUnsubmitted(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PUDDLE_HOME", home)
	t.Setenv("PUDDLE_SERVER", "http://127.0.0.1:1")
	writeBenchRun(t, home, "r1")
	writeBenchRun(t, home, "r22")
	var sent []string
	fail := true
	calls := accountCalls{
		submit: func(context.Context, string, string, account.SubmissionMode) (account.Verdict, error) {
			t.Fatal("benchmark runs must not use the normal submit")
			return account.Verdict{}, nil
		},
		submitBench: func(ctx context.Context, server, dir string) (account.Verdict, error) {
			sent = append(sent, filepath.Base(dir))
			if fail && filepath.Base(dir) == "r22" {
				return account.Verdict{}, errors.New("network failure")
			}
			return account.Verdict{RunID: "remote-" + filepath.Base(dir), Status: "failed", Mode: account.ModeBlind}, nil
		},
	}
	err := runWithAccount(context.Background(), []string{"submit", "--bench", "--all-unsubmitted"}, calls)
	if err == nil || !strings.Contains(err.Error(), "1 of 2") || strings.Join(sent, ",") != "r1,r22" {
		t.Fatalf("first pass: %v, sent %v", err, sent)
	}
	fail, sent = false, nil
	if err := runWithAccount(context.Background(), []string{"submit", "--bench", "--all-unsubmitted"}, calls); err != nil || strings.Join(sent, ",") != "r22" {
		t.Fatalf("retry: %v, sent %v", err, sent)
	}
	sent = nil
	if err := runWithAccount(context.Background(), []string{"submit", "--bench", "--all-unsubmitted"}, calls); err != nil || len(sent) != 0 {
		t.Fatalf("nothing left: %v, sent %v", err, sent)
	}
	if err := runWithAccount(context.Background(), []string{"submit", "--bench", "r1"}, calls); err != nil || strings.Join(sent, ",") != "r1" {
		t.Fatalf("single: %v, sent %v", err, sent)
	}
	for _, args := range [][]string{
		{"submit", "--bench", "--informed", "r1"},
		{"submit", "--all-unsubmitted"},
		{"submit", "--bench"},
		{"--bench"},
	} {
		if err := runWithAccount(context.Background(), args, calls); err == nil {
			t.Errorf("%q must fail", args)
		}
	}
}
