package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"modelpuddle.com/puddle/internal/account"
	"modelpuddle.com/puddle/internal/agent"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
	"modelpuddle.com/puddle/internal/repl"
	"modelpuddle.com/puddle/internal/trace"
	"modelpuddle.com/puddle/internal/tui"
	"modelpuddle.com/puddle/internal/update"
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
}

func defaultAccountCalls() accountCalls {
	return accountCalls{account.Login, account.Logout, account.WhoAmI, account.Submit}
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return runWithAccount(ctx, args, defaultAccountCalls())
}

func usage() string {
	return "puddle: play local model challenges\n\n" +
		"Usage:\n" +
		"  puddle start [--challenges <dir>] [--server <url>]\n" +
		"  puddle [--challenges <dir>] [--server <url>]  (same as start)\n" +
		"  puddle play <challenge-dir-or-id> [--model <name>] [--plain] [--script <file>] [--ollama-url <url>] [--server <url>]\n" +
		"  puddle login [--server <url>]\n" +
		"  puddle logout [--server <url>]\n" +
		"  puddle whoami [--server <url>]\n" +
		"  puddle submit [--last | <run-id>] (--blind | --informed) [--server <url>]\n" +
		"  puddle update [--check] [--server <url>]\n" +
		"  puddle --update [--check] [--server <url>]\n" +
		"  puddle version | --version\n\n" +
		"Server: --server, then PUDDLE_SERVER, then https://modelpuddle.com.\n" +
		"Runs: $PUDDLE_HOME/runs (default ~/.puddle).\n" +
		"Challenges: --challenges or PUDDLE_CHALLENGES for local files; otherwise the server catalog and ready offline copies.\n"
}

func runWithAccount(ctx context.Context, args []string, calls accountCalls) error {
	if len(args) == 1 && (args[0] == "version" || args[0] == "--version") {
		cfg, err := harness.LoadDefault()
		if err != nil {
			return err
		}
		fmt.Printf("puddle %s (harness %s)\n", version, cfg.Version)
		return nil
	}
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h" || args[0] == "help") {
		fmt.Print(usage())
		return nil
	}
	command := ""
	if len(args) > 0 {
		switch args[0] {
		case "start":
			args = args[1:]
		case "play", "login", "logout", "whoami", "submit", "update", "--update":
			command, args = args[0], args[1:]
			if command == "--update" {
				command = "update"
			}
		}
	}
	model, script, ollamaURL, challengesDir, serverFlag := "", "", "http://localhost:11434", "", ""
	dir, runID := "", ""
	plain, last, updateCheck := false, false, false
	blindFlags, informedFlags := 0, 0
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--help", "-h":
			fmt.Print(usage())
			return nil
		case "--plain":
			plain = true
		case "--last":
			last = true
		case "--check":
			updateCheck = true
		case "--blind":
			blindFlags++
		case "--informed":
			informedFlags++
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
			default:
				return fmt.Errorf("unexpected argument %q", args[i])
			}
		}
	}
	if command != "play" && (plain || script != "" || model != "" || ollamaURL != "http://localhost:11434") {
		return fmt.Errorf("play flags require puddle play")
	}
	if command != "" && command != "play" && challengesDir != "" {
		return fmt.Errorf("--challenges is for the challenge browser")
	}
	if command != "submit" && last {
		return fmt.Errorf("--last requires puddle submit")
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
	if command == "submit" && !last && runID == "" {
		return fmt.Errorf("usage: puddle submit [--last | <run-id>] (--blind | --informed); %s", modeSelectionHelp)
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
	home := os.Getenv("PUDDLE_HOME")
	if home == "" {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		home = filepath.Join(userHome, ".puddle")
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
		return openBrowser(tui.Options{Home: home, ChallengesDir: challengesDir, OllamaURL: ollamaURL, Model: model, Server: server, UpdateNotice: updater.Notice(ctx, home)})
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
		opts := tui.Options{Home: home, ChallengesDir: challengesDir, OllamaURL: ollamaURL, Model: model, Server: server, UpdateNotice: updater.Notice(ctx, home)}
		if remote != nil {
			opts.InitialRemote = remote
			store := makeChallengeStore(home, server)
			opts.Store = &store
		} else {
			opts.InitialChallenge = &c
		}
		return tui.Run(opts)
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
	if c.Meta.HarnessVersion == "TBD" {
		cfg, err = harness.LoadDefault()
	} else {
		cfg, err = harness.Load(c.Meta.HarnessVersion)
	}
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
	a, err := agent.New(c, cfg, client, home)
	if err != nil {
		return ollama.FriendlyError(err)
	}
	return repl.Run(a, script)
}
