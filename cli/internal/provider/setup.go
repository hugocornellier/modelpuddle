package provider

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ollama/ollama/api"
)

// Ensure opens the user's saved provider. With no saved choice, an interactive
// launch offers existing Ollama or sets up a Puddle-owned engine.
func Ensure(ctx context.Context, home, overrideURL string, input io.Reader, output io.Writer, interactive, offerDownload bool) (*Session, error) {
	if overrideURL != "" {
		return &Session{URL: overrideURL}, nil
	}
	cfg, err := Load(home)
	if err != nil {
		return nil, err
	}
	if cfg.Kind == "" {
		if !interactive {
			// Scripted use retains the documented default and never prompts.
			return &Session{URL: defaultURL}, nil
		}
		if session, models, ok, err := connectStandalone(ctx, defaultURL, output); err != nil {
			return nil, err
		} else if ok {
			if len(Suitable(models)) == 0 && offerDownload {
				if err := offerPull(ctx, session.URL, "", bufio.NewReader(input), output); err != nil {
					session.Stop()
					return nil, err
				}
			}
			if err := Save(home, Config{Kind: "external", URL: defaultURL}); err != nil {
				session.Stop()
				return nil, err
			}
			return session, nil
		}
		return Configure(ctx, home, defaultURL, input, output, offerDownload)
	}
	var session *Session
	if cfg.Kind == "external" {
		url := cfg.URL
		if url == "" {
			url = defaultURL
		}
		if _, err := Probe(ctx, url); err != nil {
			if interactive && url == defaultURL {
				if reconnected, _, ok, err := connectStandalone(ctx, defaultURL, output); err != nil {
					return nil, err
				} else if ok {
					return reconnected, nil
				}
				fmt.Fprintln(output, "Your local model engine is unavailable. Setting up Puddle instead.")
				return Configure(ctx, home, url, input, output, offerDownload)
			}
			return nil, fmt.Errorf("your chosen Ollama at %s is unavailable; start it or run puddle setup: %w", url, err)
		}
		session = &Session{URL: url}
	} else {
		if err := ValidateStore(cfg); err != nil {
			return nil, &FolderUnavailableError{Path: cfg.ModelDir, Err: err}
		}
		session, err = StartManaged(ctx, home, cfg, lineProgress(output))
		if err != nil {
			return nil, err
		}
		if !cfg.StandaloneSeen && standaloneAvailable(ctx) {
			session.Notice = "Standalone Ollama detected. Run puddle setup if you want to use its models."
			cfg.StandaloneSeen = true
			_ = Save(home, cfg)
		}
	}
	models, err := Probe(ctx, session.URL)
	if err != nil {
		session.Stop()
		return nil, err
	}
	if len(Suitable(models)) == 0 && interactive && offerDownload {
		if err := offerPull(ctx, session.URL, cfg.ModelDir, bufio.NewReader(input), output); err != nil {
			session.Stop()
			return nil, err
		}
	}
	return session, nil
}

func Configure(ctx context.Context, home, existingURL string, input io.Reader, output io.Writer, offerDownload bool) (*Session, error) {
	if existingURL == "" {
		existingURL = defaultURL
	}
	in := bufio.NewReader(input)
	current, _ := Load(home)
	models, probeErr := Probe(ctx, existingURL)
	if existingURL != defaultURL && probeErr != nil {
		return nil, fmt.Errorf("cannot connect to %s: %w", existingURL, probeErr)
	}
	fmt.Fprintln(output, "\nPUDDLE MODEL SETUP")
	if current.Kind != "" {
		fmt.Fprintf(output, "Current source: %s. Your existing models will not be deleted.\n", current.Kind)
		if current.Kind == "managed" {
			fmt.Fprintf(output, "Current model folder: %s\n", current.ModelDir)
		}
	}
	if probeErr == nil {
		fmt.Fprintf(output, "Found Ollama at %s with %d model(s), %d with tool support.\n", existingURL, len(models), len(Suitable(models)))
		prompt := "Use this Ollama and its existing model storage? [Y/n] "
		if current.Kind == "managed" {
			prompt = "Switch from Puddle-managed models to this Ollama? [y/N] "
		}
		answer, err := ask(in, output, prompt)
		if err != nil {
			return nil, err
		}
		if isYes(answer) || (answer == "" && current.Kind != "managed") {
			session := &Session{URL: existingURL}
			if len(Suitable(models)) == 0 && offerDownload {
				if err := offerPull(ctx, session.URL, "", in, output); err != nil {
					return nil, err
				}
			}
			if err := Save(home, Config{Kind: "external", URL: existingURL}); err != nil {
				return nil, err
			}
			return session, nil
		}
	} else if existingURL == defaultURL && current.Kind != "managed" {
		var unavailable *FolderUnavailableError
		if session, models, ok, err := connectStandalone(ctx, defaultURL, output); errors.As(err, &unavailable) {
			fmt.Fprintf(output, "Your existing Ollama model folder is unavailable: %s\n", unavailable.Path)
			fmt.Fprintln(output, "Choose a new model folder below, or reconnect its drive and run puddle again.")
		} else if err != nil {
			return nil, err
		} else if ok {
			if len(Suitable(models)) == 0 && offerDownload {
				if err := offerPull(ctx, session.URL, "", in, output); err != nil {
					session.Stop()
					return nil, err
				}
			}
			if err := Save(home, Config{Kind: "external", URL: defaultURL}); err != nil {
				session.Stop()
				return nil, err
			}
			return session, nil
		}
	}
	fmt.Fprintln(output, "Puddle can download and run a private local model engine for you.")
	fmt.Fprintln(output, "Models can take several GB. Challenges and run files stay in Puddle's normal folder.")
	if current.Kind == "managed" && ValidateStore(current) != nil {
		fmt.Fprintf(output, "Your current model folder is unavailable: %s\n", current.ModelDir)
		fmt.Fprintln(output, "Choose a new model folder below, or reconnect its drive and run puddle again.")
	} else if current.Kind == "managed" {
		answer, err := ask(in, output, "Keep your current model folder? [Y/n] ")
		if err != nil {
			return nil, err
		}
		if answer == "" || isYes(answer) {
			if err := ValidateStore(current); err != nil {
				return nil, err
			}
			return finishManagedSetup(ctx, home, current, in, output, offerDownload)
		}
	}
	answer, err := ask(in, output, "Store models in Puddle's folder on this computer? [Y/n] ")
	if err != nil {
		return nil, err
	}
	var cfg Config
	if answer == "" || isYes(answer) {
		cfg, err = InitStore(filepath.Join(home, "models"))
	} else {
		path, askErr := ask(in, output, "Enter an existing folder on the drive for model storage: ")
		if askErr != nil {
			return nil, askErr
		}
		if path == "" {
			return nil, errors.New("model folder is required")
		}
		cfg, err = InitCustomStore(path)
	}
	if err != nil {
		return nil, err
	}
	return finishManagedSetup(ctx, home, cfg, in, output, offerDownload)
}

func finishManagedSetup(ctx context.Context, home string, cfg Config, in *bufio.Reader, output io.Writer, offerDownload bool) (*Session, error) {
	session, err := StartManaged(ctx, home, cfg, lineProgress(output))
	if err != nil {
		return nil, err
	}
	if offerDownload {
		models, err := Probe(ctx, session.URL)
		if err != nil {
			session.Stop()
			return nil, err
		}
		if len(Suitable(models)) == 0 {
			if err := offerPull(ctx, session.URL, cfg.ModelDir, in, output); err != nil {
				session.Stop()
				return nil, err
			}
		}
	}
	cfg.StandaloneSeen = standaloneAvailable(ctx)
	if err := Save(home, cfg); err != nil {
		session.Stop()
		return nil, err
	}
	return session, nil
}

func offerPull(ctx context.Context, rawURL, modelDir string, in *bufio.Reader, output io.Writer) error {
	fmt.Fprintln(output, "No installed model with tool support was found.")
	answer, err := ask(in, output, "Download a model now? [Y/n] ")
	if err != nil {
		return err
	}
	if answer != "" && !isYes(answer) {
		return nil
	}
	name, err := ask(in, output, "Model name ["+RecommendedModel+", about 2.5 GB]: ")
	if err != nil {
		return err
	}
	if name == "" {
		name = RecommendedModel
	}
	if strings.ContainsAny(name, " \t\r\n") {
		return errors.New("model name cannot contain whitespace")
	}
	if name == RecommendedModel && modelDir != "" {
		if available, err := freeBytes(modelDir); err == nil && available < 3_000_000_000 {
			return fmt.Errorf("not enough free space for %s in %s (need about 3 GB)", name, modelDir)
		}
	}
	if err := Pull(ctx, rawURL, name, lineProgress(output)); err != nil {
		return fmt.Errorf("download model %s: %w", name, err)
	}
	fmt.Fprintf(output, "Ready: %s\n", name)
	return nil
}

func ask(in *bufio.Reader, out io.Writer, prompt string) (string, error) {
	fmt.Fprint(out, prompt)
	line, err := in.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if errors.Is(err, io.EOF) && line == "" {
		return "", io.EOF
	}
	return strings.TrimSpace(line), nil
}

func isYes(answer string) bool {
	return answer == "y" || answer == "Y" || strings.EqualFold(answer, "yes")
}

func lineProgress(out io.Writer) func(string) {
	last := ""
	return func(message string) {
		if message != last {
			fmt.Fprintln(out, message)
			last = message
		}
	}
}

func hasStandaloneOllama() bool {
	if _, err := exec.LookPath("ollama"); err == nil {
		return true
	}
	if runtime.GOOS == "darwin" {
		if _, err := os.Stat("/Applications/Ollama.app"); err == nil {
			return true
		}
	}
	return false
}

func standaloneAvailable(ctx context.Context) bool {
	if hasStandaloneOllama() {
		return true
	}
	_, err := Probe(ctx, defaultURL)
	return err == nil
}

// connectStandalone reuses a running local engine, or starts an installed one.
// A CLI-started process belongs to this Puddle session and stops with it.
func connectStandalone(ctx context.Context, rawURL string, output io.Writer) (*Session, []api.ListModelResponse, bool, error) {
	if models, err := Probe(ctx, rawURL); err == nil {
		fmt.Fprintln(output, "Using your existing local models.")
		return &Session{URL: rawURL}, models, true, nil
	}
	if rawURL != defaultURL || !hasStandaloneOllama() {
		return nil, nil, false, nil
	}
	if err := missingStandaloneStore(); err != nil {
		return nil, nil, false, err
	}
	fmt.Fprintln(output, "Starting your local model engine…")
	var stop func()
	appStarted := false
	if runtime.GOOS == "darwin" && appInstalled() {
		appStarted = exec.Command("open", "-a", "Ollama").Run() == nil
	}
	if !appStarted {
		stop = launchStandaloneCLI()
	}
	if !appStarted && stop == nil {
		return nil, nil, false, nil
	}
	for i := 0; i < 15; i++ {
		if models, err := Probe(ctx, rawURL); err == nil {
			return &Session{URL: rawURL, stop: stop}, models, true, nil
		}
		select {
		case <-ctx.Done():
			if stop != nil {
				stop()
			}
			return nil, nil, false, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	if stop != nil {
		stop()
	}
	fmt.Fprintln(output, "Could not start the installed model engine. Continuing with Puddle setup.")
	return nil, nil, false, nil
}

func missingStandaloneStore() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return missingStandaloneStoreAt(home)
}

func missingStandaloneStoreAt(home string) error {
	store := filepath.Join(home, ".ollama", "models")
	target, err := os.Readlink(store)
	if err != nil {
		return nil
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(store), target)
	}
	if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
		return &FolderUnavailableError{Path: target}
	}
	return nil
}

// FolderUnavailableError reports a saved model folder Puddle cannot reach,
// usually because the drive holding it is disconnected.
type FolderUnavailableError struct {
	Path string
	Err  error
}

func (e *FolderUnavailableError) Error() string {
	return fmt.Sprintf("your model folder is unavailable: %s. Reconnect its drive, then run puddle again. To choose another folder, run puddle setup", e.Path)
}

func (e *FolderUnavailableError) Unwrap() error { return e.Err }

// Warning is the in-app text: models cannot run until the folder is back or replaced.
func (e *FolderUnavailableError) Warning() string {
	return fmt.Sprintf("Model folder unavailable: %s. Its drive may be disconnected. Models cannot run until Puddle has a model folder it can reach: reconnect the drive, or press s to choose a new model folder.", e.Path)
}

func appInstalled() bool {
	_, err := os.Stat("/Applications/Ollama.app")
	return err == nil
}

func launchStandaloneCLI() func() {
	path, err := exec.LookPath("ollama")
	if err != nil {
		return nil
	}
	cmd := exec.Command(path, "serve")
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil
	}
	go cmd.Wait()
	return func() { _ = cmd.Process.Kill() }
}
