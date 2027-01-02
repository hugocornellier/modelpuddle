package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/term"

	"modelpuddle.com/puddle/internal/account"
	"modelpuddle.com/puddle/internal/agent"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
	"modelpuddle.com/puddle/internal/provider"
	"modelpuddle.com/puddle/internal/repl"
	"modelpuddle.com/puddle/internal/trace"
	"modelpuddle.com/puddle/internal/tui"
	"modelpuddle.com/puddle/internal/update"
	"modelpuddle.com/puddle/internal/web"
)

var version = "dev"
var openBrowser = tui.Run
var makeChallengeStore = func(home, server string) challenge.Store { return challenge.Store{Home: home, Server: server} }

const modeSelectionHelp = "choose exactly one: --blind (no knowledge of the code or other solutions) or --informed (used that knowledge)"

type accountCalls struct {
	login  func(context.Context, account.LoginOptions) (account.Identity, error)
	logout func(string) error
	whoami func(context.Context, string) (account.Identity, error)
	submit func(context.Context, string, string, account.SubmissionMode) (account.Verdict, error)
	// submitBench uploads a benchmark run (blind, bench=1).
	submitBench func(context.Context, string, string) (account.Verdict, error)
}

func defaultAccountCalls() accountCalls {
	return accountCalls{account.Login, account.Logout, account.WhoAmI, account.Submit, account.SubmitBench}
}

func puddleHome() (string, error) {
	if home := os.Getenv("PUDDLE_HOME"); home != "" {
		return home, nil
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(userHome, ".puddle"), nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		var code exitCode
		if errors.As(err, &code) {
			os.Exit(int(code))
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	web.Version = version
	agent.CLIVersion = version
	return runWithAccount(ctx, args, defaultAccountCalls())
}

// readSecret reads one line, without echoing it when stdin is a terminal.
func readSecret() (string, error) {
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		b, err := term.ReadPassword(fd)
		fmt.Println()
		return string(b), err
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return line, err
}

func usage() string {
	return "puddle: play local model challenges\n\n" +
		"Usage:\n" +
		"  puddle start [--challenges <dir>] [--server <url>]\n" +
		"  puddle [--challenges <dir>] [--server <url>]  (same as start)\n" +
		"  puddle play <challenge-dir-or-id> [--model <name>] [--think | --no-think] [--plain] [--script <file>] [--ollama-url <url>] [--server <url>]\n" +
		"  puddle login [--server <url>]\n" +
		"  puddle setup [--ollama-url <url>]  (choose existing Ollama or Puddle-managed models)\n" +
		"  puddle setup --search-key  (optional: search with an Ollama API key instead of DuckDuckGo)\n" +
		"  puddle work  (general local assistant with resumable sessions and web access)\n" +
		"  puddle work --brief <file or -> --check \"<command>\" [--protect <path or glob>] [--verify \"<command>\"] [--hide <path or glob>]\n" +
		"               [--files <path>] [--model <name>] [--limit <20m>] [--check-limit <5m>] [--keep] [--ollama-url <url>]\n" +
		"               [--draft-requests <30>] [--draft-tokens <30000>] [--stale-requests <3>] [--first-reply-tokens <n>]\n" +
		"               [--steps <small|off>] [--claims] [--no-summary] [--compact-at <50 to 85>] [--fit-reply]  (one coding task without a screen: a local model works in a copy of this repository\n" +
		"               until the check passes; prints one line of JSON with the path of a patch; the repository itself is not changed)\n" +
		waitUsage +
		"  puddle work --fit [--model <name>] [--ollama-url <url>]  (one line of JSON: the local model that would do it and the hardest work to give it)\n" +
		"  puddle models list | pull <name> | params [<name>]  (params: parameter counts as recorded in a run)\n" +
		"  puddle logout [--server <url>]\n" +
		"  puddle whoami [--server <url>]\n" +
		"  puddle submit [--last | <run-id>] (--blind | --informed) [--server <url>]\n" +
		"  puddle bench --preset <minimal|guided|file.txt> (--challenge <id> | --challenges all) [--models <a,b>|all] [--runs N] [--seed-start N]\n" +
		"               [--order runs-first|model-first] [--think-effort <level>] [--resume] [--submit] [--no-download] [--ollama-url <url>]  (autonomous model comparison)\n" +
		"  puddle submit --bench [--last | <run-id> | --all-unsubmitted] [--server <url>]  (benchmark runs, always blind)\n" +
		"  puddle update [--check] [--server <url>]\n" +
		"  puddle --update [--check] [--server <url>]\n" +
		"  puddle version | --version\n\n" +
		"Server: --server, then PUDDLE_SERVER, then https://modelpuddle.com.\n" +
		"Thinking: your choice per run (--think, --no-think, or t on the challenge screen); by default on when the model supports it. Shown on the board.\n" +
		"Reasoning effort: puddle bench --think-effort off|low|medium|high|xhigh|max runs at that level; only the levels the model lists are taken (default: the model's own).\n" +
		"Runs: $PUDDLE_HOME/runs (default ~/.puddle).\n" +
		"Challenges: --challenges or PUDDLE_CHALLENGES for local files; otherwise the server catalog and ready offline copies.\n"
}

func runWithAccount(ctx context.Context, args []string, calls accountCalls) error {
	if len(args) == 1 && (args[0] == "version" || args[0] == "--version") {
		cfg, err := harness.LoadDefault()
		if err != nil {
			return err
		}
		fmt.Printf("puddle %s (harness %s, bench harness %s)\n", version, cfg.Version, harness.BenchVersion)
		return nil
	}
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h" || args[0] == "help") {
		fmt.Print(usage())
		return nil
	}
	if len(args) > 0 && args[0] == "bench" {
		home, err := puddleHome()
		if err != nil {
			return err
		}
		return runBench(ctx, args[1:], home, calls)
	}
	if isWorkEdit(args) {
		return runWorkEdit(ctx, args[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "wait" {
		return runWait(ctx, args[1:], os.Stdout, os.Stderr)
	}
	command := ""
	if len(args) > 0 {
		switch args[0] {
		case "start":
			args = args[1:]
		case "play", "login", "logout", "whoami", "submit", "setup", "models", "work", "update", "--update":
			command, args = args[0], args[1:]
			if command == "--update" {
				command = "update"
			}
		}
	}
	model, script, ollamaURL, challengesDir, serverFlag := "", "", "", "", ""
	dir, runID, modelsAction, modelsName := "", "", "", ""
	plain, last, updateCheck, searchKey := false, false, false, false
	benchSubmit, allUnsubmitted := false, false
	blindFlags, informedFlags := 0, 0
	think := ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--help", "-h":
			fmt.Print(usage())
			return nil
		case "--plain":
			plain = true
		case "--last":
			last = true
		case "--bench":
			benchSubmit = true
		case "--all-unsubmitted":
			allUnsubmitted = true
		case "--check":
			updateCheck = true
		case "--search-key":
			searchKey = true
		case "--blind":
			blindFlags++
		case "--informed":
			informedFlags++
		case "--think":
			think = "on"
		case "--no-think":
			think = "off"
		case "--model", "--script", "--ollama-url", "--challenges", "--server":
			if i+1 >= len(args) {
				return fmt.Errorf("missing value for %s", args[i])
			}
			i++
			switch args[i-1] {
			case "--model":
				model = args[i]
			case "--script":
				script = args[i]
			case "--ollama-url":
				ollamaURL = args[i]
			case "--challenges":
				challengesDir = args[i]
			case "--server":
				serverFlag = args[i]
			}
		default:
			if len(args[i]) > 0 && args[i][0] == '-' {
				return fmt.Errorf("unknown flag %s", args[i])
			}
			switch command {
			case "play":
				if dir != "" {
					return fmt.Errorf("play takes one challenge directory")
				}
				dir = args[i]
			case "submit":
				if runID != "" {
					return fmt.Errorf("submit takes one run ID")
				}
				runID = args[i]
			case "models":
				if modelsAction == "" {
					modelsAction = args[i]
				} else if modelsName == "" {
					modelsName = args[i]
				} else {
					return fmt.Errorf("usage: puddle models list | pull <name> | params [<name>]")
				}
			default:
				return fmt.Errorf("unexpected argument %q", args[i])
			}
		}
	}
	if command != "play" && (plain || script != "" || model != "") {
		return fmt.Errorf("play flags require puddle play")
	}
	if command != "play" && command != "setup" && ollamaURL != "" {
		return fmt.Errorf("--ollama-url requires puddle play or puddle setup")
	}
	if searchKey && (command != "setup" || ollamaURL != "") {
		return fmt.Errorf("--search-key is used alone: puddle setup --search-key")
	}
	if command != "" && command != "play" && challengesDir != "" {
		return fmt.Errorf("--challenges is for the challenge browser")
	}
	if command != "submit" && last {
		return fmt.Errorf("--last requires puddle submit")
	}
	if command != "submit" && (benchSubmit || allUnsubmitted) {
		return fmt.Errorf("--bench and --all-unsubmitted require puddle submit")
	}
	if allUnsubmitted && !benchSubmit {
		return fmt.Errorf("--all-unsubmitted requires --bench")
	}
	if benchSubmit && informedFlags > 0 {
		return fmt.Errorf("benchmark runs are always submitted blind")
	}
	if command != "update" && updateCheck {
		return fmt.Errorf("--check requires puddle update")
	}
	if command != "submit" && blindFlags+informedFlags > 0 {
		return fmt.Errorf("--blind and --informed require puddle submit")
	}
	if command == "play" && dir == "" {
		return fmt.Errorf("usage: puddle play <challenge-dir-or-id> [--model <name>]")
	}
	if command == "submit" && benchSubmit && !last && runID == "" && !allUnsubmitted {
		return fmt.Errorf("usage: puddle submit --bench [--last | <run-id> | --all-unsubmitted]")
	}
	if command == "submit" && !benchSubmit && !last && runID == "" {
		return fmt.Errorf("usage: puddle submit [--last | <run-id>] (--blind | --informed); %s", modeSelectionHelp)
	}
	if command == "models" && !((modelsAction == "list" && modelsName == "") || (modelsAction == "pull" && modelsName != "") || modelsAction == "params") {
		return fmt.Errorf("usage: puddle models list | pull <name> | params [<name>]")
	}
	server, err := account.ResolveServer(serverFlag)
	if err != nil {
		return err
	}
	if command == "login" {
		_, err := calls.login(ctx, account.LoginOptions{Server: server}) // Login prints its own DEV banner.
		return err
	}
	if command == "logout" || command == "whoami" || command == "submit" {
		if banner := account.ServerBanner(server); banner != "" {
			fmt.Println(banner)
		}
	}
	switch command {
	case "logout":
		return calls.logout(server)
	case "whoami":
		id, err := calls.whoami(ctx, server)
		if err != nil {
			return err
		}
		fmt.Printf("Signed in to %s as %s (%s)\n", server, id.Name, id.Email)
		return nil
	}
	home, err := puddleHome()
	if err != nil {
		return err
	}
	if command == "submit" && benchSubmit {
		return submitBench(ctx, calls, home, server, runID, last, allUnsubmitted)
	}
	if command == "submit" {
		runDir, err := account.SelectRun(home, runID, last)
		if err != nil {
			return err
		}
		if err := trace.CheckSubmission(runDir); err != nil {
			return err
		}
		if blindFlags+informedFlags != 1 {
			return fmt.Errorf("%s", modeSelectionHelp)
		}
		mode := account.ModeBlind
		if informedFlags == 1 {
			mode = account.ModeInformed
		}
		verdict, err := calls.submit(ctx, server, runDir, mode)
		if err != nil {
			return err
		}
		fmt.Println(account.FormatVerdict(verdict))
		return nil
	}
	if searchKey {
		return provider.ConfigureSearchKey(ctx, os.Stdout, readSecret)
	}
	if command == "setup" {
		session, err := provider.Configure(ctx, home, ollamaURL, os.Stdin, os.Stdout, true)
		if session != nil {
			defer session.Stop()
		}
		return err
	}
	updater := update.Updater{Version: version, Server: server}
	if command == "update" {
		message, err := updater.Run(ctx, updateCheck)
		if err != nil {
			return err
		}
		fmt.Println(message)
		return nil
	}
	if challengesDir == "" {
		challengesDir = os.Getenv("PUDDLE_CHALLENGES")
	}
	interactive := term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
	session, err := provider.Ensure(ctx, home, ollamaURL, os.Stdin, os.Stdout, interactive, command != "models")
	modelWarning := ""
	var unavailable *provider.FolderUnavailableError
	opensTUI := command == "" || command == "work" || (command == "play" && !plain && script == "")
	if errors.As(err, &unavailable) && interactive && opensTUI {
		// Open Puddle anyway: it shows the warning in red and s runs setup.
		session, err, modelWarning = &provider.Session{URL: ollamaURL}, nil, unavailable.Warning()
	}
	if err != nil {
		return err
	}
	defer func() { session.Stop() }()
	ollamaURL = session.URL
	runTUI := func(opts tui.Options) error {
		opts.ModelWarning = modelWarning
		err := openBrowser(opts)
		if !errors.Is(err, tui.ErrSetupRequested) {
			return err
		}
		next, err := provider.Configure(ctx, home, "", os.Stdin, os.Stdout, true)
		if err != nil {
			return err
		}
		session.Stop()
		session = next
		opts.OllamaURL, opts.ModelWarning = next.URL, ""
		return openBrowser(opts)
	}
	if command == "work" {
		return runTUI(tui.Options{Home: home, Think: think, ChallengesDir: challengesDir, OllamaURL: ollamaURL, Model: tui.LastUsedModel(home), Server: server, InitialWork: true})
	}
	if command == "models" {
		if modelsAction == "params" {
			return printModelParams(ctx, ollamaURL, modelsName, os.Stdout)
		}
		if modelsAction == "pull" {
			last := ""
			err := provider.Pull(ctx, ollamaURL, modelsName, func(message string) {
				if message != last {
					fmt.Println(message)
					last = message
				}
			})
			return err
		}
		models, err := provider.Probe(ctx, ollamaURL)
		if err != nil {
			return err
		}
		if cfg, err := provider.Load(home); err == nil {
			switch cfg.Kind {
			case "managed":
				fmt.Printf("Source: Puddle-managed · models: %s\n", cfg.ModelDir)
			case "external":
				fmt.Printf("Source: existing Ollama · %s\n", ollamaURL)
			default:
				fmt.Printf("Source: existing Ollama · %s (not saved; run puddle setup)\n", ollamaURL)
			}
		}
		if len(models) == 0 {
			fmt.Println("No models installed. Run: puddle models pull " + provider.RecommendedModel)
		}
		for _, m := range models {
			status := "tool support unknown"
			if len(m.Capabilities) > 0 {
				status = "no tools"
			}
			for _, capability := range m.Capabilities {
				if capability == "tools" {
					status = "tools"
					break
				}
			}
			fmt.Printf("%s  %.1f GB  %s\n", m.Name, float64(m.Size)/1e9, status)
		}
		return nil
	}
	if command == "play" && model == "" && (plain || script != "") {
		model = tui.LastUsedModel(home)
		if model == "" {
			names, err := tui.InstalledModelNames(ollamaURL)
			if err != nil {
				return ollama.FriendlyError(err)
			}
			if len(names) == 0 {
				return fmt.Errorf("choose a model with --model; no models are installed")
			}
			return fmt.Errorf("choose a model with --model; installed models: %s", strings.Join(names, ", "))
		}
	}
	if command == "" {
		return runTUI(tui.Options{Home: home, Think: think, ChallengesDir: challengesDir, OllamaURL: ollamaURL, Model: model, Server: server, UpdateNotice: strings.TrimSpace(updater.Notice(ctx, home) + " " + session.Notice)})
	}
	c, err := challenge.Load(dir)
	var remote *challenge.Remote
	if err != nil && errors.Is(err, os.ErrNotExist) && !strings.ContainsAny(dir, `/\`) && dir != "." && dir != ".." {
		if challengesDir != "" {
			c, err = challenge.Load(filepath.Join(challengesDir, dir))
		} else {
			store := makeChallengeStore(home, server)
			items, offline, listErr := store.List(ctx)
			if listErr != nil {
				return listErr
			}
			for i := range items {
				if items[i].ID == dir {
					remote = &items[i]
					break
				}
			}
			if remote == nil {
				if offline && len(items) == 0 {
					return fmt.Errorf("Offline: no challenges are set up yet.")
				}
				return fmt.Errorf("challenge %q is not available", dir)
			}
			if plain || script != "" {
				c, err = store.Ensure(ctx, *remote, func(message string) { fmt.Println(message) })
			} else {
				err = nil
			}
		}
	}
	if err != nil {
		return err
	}
	if !plain && script == "" {
		opts := tui.Options{Home: home, Think: think, ChallengesDir: challengesDir, OllamaURL: ollamaURL, Model: model, Server: server, UpdateNotice: strings.TrimSpace(updater.Notice(ctx, home) + " " + session.Notice)}
		if remote != nil {
			opts.InitialRemote = remote
			store := makeChallengeStore(home, server)
			opts.Store = &store
		} else {
			opts.InitialChallenge = &c
		}
		return runTUI(opts)
	}
	if script == "" {
		if notice := updater.Notice(ctx, home); notice != "" {
			fmt.Println(notice)
		}
	}
	if banner := account.ServerBanner(server); banner != "" {
		fmt.Println(banner)
	}
	var cfg harness.Config
	cfg, err = harness.ForChallenge(c.Meta.HarnessVersion, c.Meta.HarnessOverrides())
	if err != nil {
		return err
	}
	if c.Meta.HarnessVersion == "TBD" {
		fmt.Println("Notice: unfrozen harness " + cfg.Version)
	}
	if err := tui.RememberModel(home, model); err != nil {
		return fmt.Errorf("save model selection: %w", err)
	}
	client, err := ollama.New(ollamaURL, model, cfg)
	if err != nil {
		return err
	}
	if think == "" {
		think = tui.LastUsedThink(home)
	}
	if client.Setting, err = harness.ParseThink(think); err != nil {
		return err
	}
	a, err := agent.New(c, cfg, client, home)
	if err != nil {
		return ollama.FriendlyError(err)
	}
	return repl.Run(a, script)
}
