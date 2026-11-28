package repl

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"modelpuddle.com/puddle/internal/agent"
	"modelpuddle.com/puddle/internal/harness"
	"os"
	"os/signal"
	"strings"
)

func Run(a *agent.Agent, script string) error {
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt)
	defer signal.Stop(signals)
	return RunWithInterrupts(a, script, os.Stdin, signals)
}

// RunWithInterrupts uses one interrupt channel for both prompt and generation
// states. Tests can inject interrupts without sending a process signal.
func RunWithInterrupts(a *agent.Agent, script string, input io.Reader, interrupts <-chan os.Signal) error {
	a.OnText = func(s string) { fmt.Print(s) }
	a.OnTool = func(name, path, summary string) {
		if name == "run_tests" && a.LastTest != nil {
			summary = a.LastTest.PlayerResult()
		}
		if path != "" {
			fmt.Printf("\n> %s %s\n%s\n", name, path, summary)
		} else {
			fmt.Printf("\n> %s\n%s\n", name, summary)
		}
	}
	a.OnReply = func() { fmt.Printf("\n%s\n", a.Status()) }
	a.OnReplyCut = func(n int) { fmt.Printf("\n[reply cut at %d tokens]\n", n) }
	a.OnContextFull = func(n int) { fmt.Printf("\n[reply cut: the %s context window is full]\n", harness.Tokens(n)) }
	fmt.Printf("Context window: %s tokens · requests per turn: %d · thinking: %s · reply cap: %d tokens · loop guard: %v\n", harness.Tokens(a.Config.NumCtx), a.Config.Caps.MaxModelRequestsPerTurn, a.ThinkLabel(), a.Client.ReplyCap(), a.Config.LoopGuard)
	var reader io.Reader = input
	scripted := script != ""
	if scripted {
		f, e := os.Open(script)
		if e != nil {
			return e
		}
		defer f.Close()
		reader = f
	}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	lines := make(chan string)
	scanDone := make(chan error, 1)
	go func() {
		for scanner.Scan() {
			lines <- scanner.Text()
		}
		scanDone <- scanner.Err()
	}()
	for {
		if !scripted {
			fmt.Print("puddle> ")
		}
		var raw string
		select {
		case raw = <-lines:
		case e := <-scanDone:
			if e != nil {
				return e
			}
			if scripted {
				return finish(a, "done")
			}
			return finish(a, "abandoned")
		case <-interrupts:
			return finish(a, "abandoned")
		}
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if line == "/quit" {
			break
		}
		if line == "/done" {
			return finish(a, "done")
		}
		ctx, cancel := context.WithCancel(context.Background())
		turnDone := make(chan error, 1)
		go func() { turnDone <- a.Turn(ctx, line) }()
		var e error
		interrupted := false
		select {
		case e = <-turnDone:
		case <-interrupts:
			interrupted = true
			cancel()
			e = <-turnDone
		}
		cancel()
		if interrupted || errors.Is(e, context.Canceled) {
			fmt.Printf("\n[interrupted]\n%s\n", a.Status())
			continue
		}
		if errors.Is(e, agent.ErrContextFull) {
			fmt.Printf("\n%s\n", agent.ContextFullNotice(a.Config.NumCtx))
			return finishWith(a, "cap_hit", map[string]any{"cap": e.Error()})
		}
		if e != nil && !errors.Is(e, context.Canceled) {
			fmt.Fprintln(os.Stderr, e)
			if strings.Contains(e.Error(), "cap reached") {
				return finish(a, "cap_hit")
			}
		}
	}
	return finish(a, "abandoned")
}
func finish(a *agent.Agent, reason string) error { return finishWith(a, reason, nil) }

// finishWith is finish with extra run.end fields (a cap_hit run's cap).
func finishWith(a *agent.Agent, reason string, extra map[string]any) error {
	if reason == "done" {
		fmt.Println("Running tests…")
	}
	path, e := a.EndWith(reason, extra)
	if e != nil {
		return e
	}
	fmt.Printf("%s | %s\ncontext peak: %s of the %s window · thinking %s · ~%d thinking tokens (estimated)\npatch: %s\ntrace: %s/trace.jsonl\n", reason, a.Status(), harness.Tokens(a.ContextPeak), harness.Tokens(a.Config.NumCtx), a.ThinkLabel(), a.ThinkingTokens, path, a.RunDir)
	return nil
}
