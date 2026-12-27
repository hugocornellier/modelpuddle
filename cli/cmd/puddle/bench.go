package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"modelpuddle.com/puddle/internal/account"
	"modelpuddle.com/puddle/internal/bench"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
	"modelpuddle.com/puddle/internal/provider"
	"modelpuddle.com/puddle/internal/trace"
)

const benchUsage = "usage: puddle bench --preset <minimal|guided|file.txt> (--challenge <id> | --challenges all|<id,id>) [--models <a,b>|all] [--runs N] [--seed-start N] [--order runs-first|model-first] [--think-effort off|low|medium|high|xhigh|max] [--resume] [--submit] [--no-download] [--max-wait <duration>] [--ollama-url <url>] [--server <url>]"

type benchArgs struct {
	preset, challenges, models, order, ollamaURL, server string
	thinkEffort                                          string
	runs, seedStart                                      int
	resume, submit, download                             bool
	maxWait                                              time.Duration
}

func parseBenchArgs(args []string) (benchArgs, error) {
	b := benchArgs{models: "all", order: bench.RunsFirst, runs: 3, seedStart: 1, download: true, maxWait: bench.DefaultMaxWait}
	challengeSet := 0
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--help", "-h":
			return b, errors.New(benchUsage)
		case "--resume":
			b.resume = true
		case "--submit":
			b.submit = true
		case "--no-download":
			b.download = false
		case "--preset", "--challenge", "--challenges", "--models", "--runs", "--seed-start", "--order", "--ollama-url", "--server", "--max-wait", "--think-effort":
			if i+1 >= len(args) {
				return b, fmt.Errorf("missing value for %s", args[i])
			}
			flag, value := args[i], args[i+1]
			i++
			switch flag {
			case "--preset":
				b.preset = value
			case "--challenge", "--challenges":
				b.challenges = value
				challengeSet++
			case "--models":
				b.models = value
			case "--order":
				b.order = value
			case "--ollama-url":
				b.ollamaURL = value
			case "--server":
				b.server = value
			case "--think-effort":
				if !ollama.KnownEffort(value) {
					return b, fmt.Errorf("--think-effort must be one of %s", strings.Join(ollama.EffortLevels, ", "))
				}
				b.thinkEffort = value
			case "--max-wait":
				d, err := time.ParseDuration(value)
				if err != nil || d < 0 {
					return b, errors.New("--max-wait must be a duration such as 2h or 30m")
				}
				b.maxWait = d
			case "--runs", "--seed-start":
				n, err := strconv.Atoi(value)
				if err != nil || n < 1 || (flag == "--runs" && n > 1000) {
					return b, fmt.Errorf("%s must be a whole number from 1", flag)
				}
				if flag == "--runs" {
					b.runs = n
				} else {
					b.seedStart = n
				}
			}
		default:
			return b, fmt.Errorf("unexpected argument %q; %s", args[i], benchUsage)
		}
	}
	if b.preset == "" || challengeSet != 1 || b.challenges == "" || b.models == "" {
		return b, errors.New(benchUsage)
	}
	if b.order != bench.RunsFirst && b.order != bench.ModelFirst {
		return b, fmt.Errorf("--order must be %s or %s", bench.RunsFirst, bench.ModelFirst)
	}
	return b, nil
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// benchChallenges loads the sweep's challenges: a challenge directory, an ID under
// PUDDLE_CHALLENGES, or an ID from the server catalog (downloaded when needed); "all" is
// every challenge of that source.
func benchChallenges(ctx context.Context, home, server, spec string) ([]challenge.Challenge, error) {
	local := os.Getenv("PUDDLE_CHALLENGES")
	var ids []string
	if spec == "all" {
		if local != "" {
			entries, err := os.ReadDir(local)
			if err != nil {
				return nil, err
			}
			for _, e := range entries {
				if _, err := os.Stat(filepath.Join(local, e.Name(), "challenge.yaml")); err == nil {
					ids = append(ids, e.Name())
				}
			}
		}
	} else {
		ids = splitList(spec)
	}
	var store *challenge.Store
	var remotes map[string]challenge.Remote
	if spec == "all" && local == "" {
		s := makeChallengeStore(home, server)
		store = &s
		items, _, err := store.List(ctx)
		if err != nil {
			return nil, err
		}
		remotes = map[string]challenge.Remote{}
		for _, item := range items {
			ids = append(ids, item.ID)
			remotes[item.ID] = item
		}
	}
	sort.Strings(ids)
	var out []challenge.Challenge
	for _, id := range ids {
		if c, err := challenge.Load(id); err == nil {
			out = append(out, c)
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("challenge %s: %w", id, err)
		}
		if strings.ContainsAny(id, `/\`) {
			return nil, fmt.Errorf("challenge %s not found", id)
		}
		if local != "" {
			c, err := challenge.Load(filepath.Join(local, id))
			if err != nil {
				return nil, fmt.Errorf("challenge %s: %w", id, err)
			}
			out = append(out, c)
			continue
		}
		if store == nil {
			s := makeChallengeStore(home, server)
			store = &s
			items, offline, err := store.List(ctx)
			if err != nil {
				return nil, err
			}
			if offline && len(items) == 0 {
				return nil, fmt.Errorf("Offline: no challenges are set up yet.")
			}
			remotes = map[string]challenge.Remote{}
			for _, item := range items {
				remotes[item.ID] = item
			}
		}
		remote, ok := remotes[id]
		if !ok {
			return nil, fmt.Errorf("challenge %q is not available", id)
		}
		c, err := store.Ensure(ctx, remote, func(message string) { fmt.Println(message) })
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, errors.New("no challenges to run")
	}
	return out, nil
}

// benchModels is the --models list, or every installed model with tool support for "all".
func benchModels(ctx context.Context, ollamaURL, spec string) ([]string, error) {
	if spec != "all" {
		return splitList(spec), nil
	}
	models, err := provider.Probe(ctx, ollamaURL)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, m := range provider.Suitable(models) {
		names = append(names, m.Name)
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, errors.New("no installed models with tool support")
	}
	return names, nil
}

// modelStore is where the sweep's models are kept, for the free-disk floor of downloads.
func modelStore(home string) string {
	if cfg, err := provider.Load(home); err == nil && cfg.Kind == "managed" && cfg.ModelDir != "" {
		return cfg.ModelDir
	}
	if dir := os.Getenv("OLLAMA_MODELS"); dir != "" {
		return dir
	}
	if userHome, err := os.UserHomeDir(); err == nil {
		return filepath.Join(userHome, ".ollama", "models")
	}
	return home
}

// benchSignals delivers the signals puddle bench handles itself; tests replace it.
var benchSignals = func() (<-chan os.Signal, func()) {
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	return ch, func() { signal.Stop(ch) }
}

// benchStop handles stop signals for puddle bench. The first one (INT, TERM or HUP) closes
// drain, so the sweep finishes the run it is in (with its repair round and upload) and then
// stops; the second cancels the returned context, which stops everything at once. The
// returned context ignores parent's cancellation, which main ties to the first signal.
func benchStop(parent context.Context, out io.Writer) (context.Context, <-chan struct{}, func()) {
	hard, cancel := context.WithCancel(context.WithoutCancel(parent))
	sigs, release := benchSignals()
	drain := make(chan struct{})
	done := make(chan struct{})
	var once sync.Once
	go func() {
		first := true
		for {
			select {
			case <-sigs:
				if first {
					first = false
					fmt.Fprintln(out, "\nStopping after the current run, its repair round and its upload. Send the signal again to stop now.")
					close(drain)
					continue
				}
				fmt.Fprintln(out, "\nStopping now.")
				cancel()
				return
			case <-done:
				return
			}
		}
	}()
	return hard, drain, func() {
		once.Do(func() {
			close(done)
			release()
			cancel()
		})
	}
}

func runBench(ctx context.Context, args []string, home string, calls accountCalls) error {
	b, err := parseBenchArgs(args)
	if err != nil {
		return err
	}
	// A signal that came before benchStop was set up stops at once.
	if ctx.Err() != nil {
		return ctx.Err()
	}
	ctx, drain, release := benchStop(ctx, os.Stdout)
	defer release()
	server, err := account.ResolveServer(b.server)
	if err != nil {
		return err
	}
	rules, err := harness.ForBench(harness.Overrides{})
	if err != nil {
		return err
	}
	preset, err := rules.Bench.ResolvePreset(b.preset, os.ReadFile)
	if err != nil {
		return err
	}
	if banner := account.ServerBanner(server); banner != "" && b.submit {
		fmt.Println(banner)
	}
	session, err := provider.Ensure(ctx, home, b.ollamaURL, os.Stdin, os.Stdout, false, false)
	if err != nil {
		return err
	}
	defer func() { session.Stop() }()
	challenges, err := benchChallenges(ctx, home, server, b.challenges)
	if err != nil {
		return err
	}
	models, err := benchModels(ctx, session.URL, b.models)
	if err != nil {
		return err
	}
	jobs := bench.Plan(models, challenges, b.runs, b.seedStart, b.order)
	fmt.Printf("Bench: preset %s (%s) · harness %s · %d models x %d challenges x %d seeds = %d runs · order %s\n", preset.ID, preset.SHA256[:12], harness.BenchVersion, len(models), len(challenges), b.runs, len(jobs), b.order)
	if b.thinkEffort != "" {
		fmt.Printf("Reasoning effort: %s (a model that does not offer it is skipped)\n", b.thinkEffort)
	}
	opts := bench.Options{ThinkEffort: b.thinkEffort, Home: home, OllamaURL: session.URL, EngineManaged: session.Managed, Preset: preset, Jobs: jobs, Resume: b.resume, Download: b.download, ModelDir: modelStore(home), Server: server, Out: os.Stdout, Sample: bench.MachineSampler(session.URL), MaxWait: b.maxWait, Stop: drain}
	if b.submit {
		opts.Submit = func(ctx context.Context, runDir string) (account.Verdict, error) {
			return submitBenchRun(ctx, calls, server, runDir)
		}
	} else if rules.Bench.Repair != nil {
		fmt.Printf("Note: harness %s has a repair round, which runs only with --submit (the server grades attempt 1 during the run). Runs made without it never get one.\n", harness.BenchVersion)
	}
	lines, sweepErr := bench.Sweep(ctx, opts)
	fmt.Println()
	bench.PrintTable(os.Stdout, bench.Table(lines))
	fmt.Printf("summary: %s\n", bench.SummaryPath(home))
	if sweepErr == nil && len(lines) == 0 {
		return errors.New("no benchmark run finished; see the skipped runs above")
	}
	return sweepErr
}

// benchBackoff waits out a full server queue between uploads; tests replace it.
var benchBackoff = func(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func submitBenchRun(ctx context.Context, calls accountCalls, server, runDir string) (account.Verdict, error) {
	if err := trace.CheckBenchSubmission(runDir); err != nil {
		return account.Verdict{}, err
	}
	return calls.submitBench(ctx, server, runDir)
}

// submitBench handles puddle submit --bench: one run (an ID or --last), or every finished
// benchmark run not yet uploaded to this server.
func submitBench(ctx context.Context, calls accountCalls, home, server, runID string, last, all bool) error {
	var dirs []string
	if all {
		if last || runID != "" {
			return errors.New("--all-unsubmitted takes no run ID or --last")
		}
		lines, err := bench.Unsubmitted(home, server)
		if err != nil {
			return err
		}
		if len(lines) == 0 {
			fmt.Println("No unsubmitted benchmark runs.")
			return nil
		}
		for _, l := range lines {
			dirs = append(dirs, filepath.Join(home, "runs", l.RunID))
		}
	} else {
		dir, err := account.SelectRun(home, runID, last)
		if err != nil {
			return err
		}
		dirs = []string{dir}
	}
	failed := 0
	var resume time.Time
	for _, dir := range dirs {
		id := filepath.Base(dir)
		if wait := time.Until(resume); wait > 0 {
			if err := benchBackoff(ctx, wait); err != nil {
				return err
			}
		}
		v, err := submitBenchRun(ctx, calls, server, dir)
		if account.IsDuplicateRun(err) {
			if err := bench.MarkSubmitted(home, server, id, bench.DuplicateVerdict); err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
			fmt.Printf("%s: this seed is already on the server (duplicate_run); marked submitted\n", id)
			continue
		}
		if account.IsRepairClosed(err) {
			if err := bench.MarkSubmitted(home, server, id, account.Verdict{Status: account.CodeRepairClosed, Attempt: 2}); err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
			fmt.Printf("%s: the server has no open repair for this run (repair_closed); attempt 1 stands, marked submitted\n", id)
			continue
		}
		if account.IsBenchQueueFull(err) && all {
			failed++
			resume = time.Now().Add(bench.QueueFullBackoff)
			fmt.Printf("%s: the server's benchmark queue is full (bench_queue_full); kept unsubmitted, next upload in %s\n", id, bench.QueueFullBackoff)
			continue
		}
		if err != nil {
			if !all {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			failed++
			fmt.Printf("%s: %v\n", id, err)
			continue
		}
		if err := bench.MarkSubmitted(home, server, id, v); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		fmt.Printf("%s:\n%s\n", id, account.FormatVerdict(v))
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d benchmark runs were not submitted", failed, len(dirs))
	}
	return nil
}
