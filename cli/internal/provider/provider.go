package provider

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/ollama/ollama/api"
)

const (
	defaultURL       = "http://127.0.0.1:11434"
	markerName       = ".puddle-model-store"
	RecommendedModel = "qwen3:4b-instruct"
)

type Config struct {
	Kind           string `json:"kind"`
	URL            string `json:"url,omitempty"`
	ModelDir       string `json:"model_dir,omitempty"`
	StoreID        string `json:"store_id,omitempty"`
	StandaloneSeen bool   `json:"standalone_seen,omitempty"`
}

type Session struct {
	URL    string
	Notice string
	// Managed is whether this session started the Puddle engine itself (StartManaged, with
	// managedEnv); false for --ollama-url, the player's own Ollama, or one it launched.
	Managed bool
	stop    func()
}

func (s *Session) Stop() {
	if s != nil && s.stop != nil {
		s.stop()
	}
}

func Load(home string) (Config, error) {
	b, err := os.ReadFile(filepath.Join(home, "provider.json"))
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return Config{}, fmt.Errorf("read Puddle provider settings: %w", err)
	}
	if cfg.Kind != "external" && cfg.Kind != "managed" {
		return Config{}, fmt.Errorf("unknown Puddle model provider %q; run puddle setup", cfg.Kind)
	}
	return cfg, nil
}

func Save(home string, cfg Config) error {
	if cfg.Kind != "external" && cfg.Kind != "managed" {
		return fmt.Errorf("invalid model provider %q", cfg.Kind)
	}
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	name := filepath.Join(home, "provider.json")
	tmp, err := os.CreateTemp(home, ".provider-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), name)
}

func Probe(ctx context.Context, rawURL string) ([]api.ListModelResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid Ollama address %q", rawURL)
	}
	client := api.NewClient(u, &http.Client{Timeout: 3 * time.Second})
	resp, err := client.List(ctx)
	if err != nil {
		return nil, err
	}
	for i := range resp.Models {
		if len(resp.Models[i].Capabilities) != 0 {
			continue
		}
		show, err := client.Show(ctx, &api.ShowRequest{Model: resp.Models[i].Name})
		if err == nil {
			resp.Models[i].Capabilities = show.Capabilities
		}
	}
	return resp.Models, nil
}

func Suitable(models []api.ListModelResponse) []api.ListModelResponse {
	var out []api.ListModelResponse
	for _, model := range models {
		for _, capability := range model.Capabilities {
			if capability == "tools" {
				out = append(out, model)
				break
			}
		}
	}
	return out
}

func Pull(ctx context.Context, rawURL, name string, progress func(string)) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	client := api.NewClient(u, &http.Client{Timeout: 0})
	last := ""
	err = client.Pull(ctx, &api.PullRequest{Model: name}, func(p api.ProgressResponse) error {
		message := p.Status
		if p.Total > 0 {
			message = fmt.Sprintf("%s: %d%%", p.Status, p.Completed*100/p.Total)
		}
		if progress != nil && message != last {
			progress(message)
			last = message
		}
		return nil
	})
	if err != nil {
		return err
	}
	models, err := Probe(ctx, rawURL)
	if err != nil {
		return err
	}
	for _, model := range Suitable(models) {
		if model.Name == name || model.Model == name {
			return nil
		}
	}
	return fmt.Errorf("%s downloaded but does not report tool support", name)
}

func InitStore(path string) (Config, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return Config{}, err
	}
	if err := verifyVolume(path); err != nil {
		return Config{}, err
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		return Config{}, fmt.Errorf("create model folder: %w", err)
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return Config{}, err
	}
	if err := verifyMounted(path); err != nil {
		return Config{}, err
	}
	marker := filepath.Join(path, markerName)
	if b, err := os.ReadFile(marker); err == nil {
		id := strings.TrimSpace(string(b))
		if id != "" {
			return Config{Kind: "managed", ModelDir: path, StoreID: id}, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return Config{}, err
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return Config{}, err
	}
	id := hex.EncodeToString(random[:])
	f, err := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return Config{}, fmt.Errorf("write model folder marker: %w", err)
	}
	if _, err := io.WriteString(f, id+"\n"); err != nil {
		f.Close()
		return Config{}, err
	}
	if err := f.Close(); err != nil {
		return Config{}, err
	}
	return Config{Kind: "managed", ModelDir: path, StoreID: id}, nil
}

func InitCustomStore(path string) (Config, error) {
	// For a chosen drive, require the folder to exist before creating any data.
	// Otherwise an unmounted Linux drive could look like a new local folder.
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return Config{}, fmt.Errorf("choose an existing, mounted folder for models: %s", path)
	}
	return InitStore(path)
}

func ValidateStore(cfg Config) error {
	if cfg.ModelDir == "" || cfg.StoreID == "" {
		return errors.New("model folder is not configured; run puddle setup")
	}
	if err := verifyMounted(cfg.ModelDir); err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(cfg.ModelDir, markerName))
	if err != nil || strings.TrimSpace(string(b)) != cfg.StoreID {
		return fmt.Errorf("model drive is missing or has changed: %s; reconnect it or run puddle setup", cfg.ModelDir)
	}
	f, err := os.CreateTemp(cfg.ModelDir, ".puddle-write-check-*")
	if err != nil {
		return fmt.Errorf("model folder is not writable: %w", err)
	}
	f.Close()
	os.Remove(f.Name())
	return nil
}

func verifyMounted(path string) error {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("model folder is unavailable: %s", path)
	}
	return verifyVolume(path)
}

func verifyVolume(path string) error {
	// A missing macOS volume can leave /Volumes/Name as an ordinary directory.
	// Never use that directory as a fallback destination.
	if runtime.GOOS == "darwin" {
		parts := strings.Split(filepath.Clean(path), string(filepath.Separator))
		if len(parts) >= 3 && parts[1] == "Volumes" {
			mount := filepath.Join("/Volumes", parts[2])
			parent, e1 := os.Stat("/Volumes")
			volume, e2 := os.Stat(mount)
			if e1 != nil || e2 != nil || device(parent) == device(volume) {
				return fmt.Errorf("external model drive is not mounted: %s", mount)
			}
		}
	}
	return nil
}

func device(info os.FileInfo) uint64 {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(stat.Dev)
	}
	return 0
}

func freeBytes(path string) (uint64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, err
	}
	return uint64(stat.Bavail) * uint64(stat.Bsize), nil
}

func StartManaged(ctx context.Context, home string, cfg Config, progress func(string)) (*Session, error) {
	if err := ValidateStore(cfg); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(home, 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(home, "engine.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, errors.New("Puddle's model engine is already in use by another Puddle window")
	}
	locked := true
	defer func() {
		if locked {
			syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
			lock.Close()
		}
	}()
	binary, err := EnsureBinary(ctx, home, progress)
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	addr := listener.Addr().String()
	listener.Close()
	cmd := exec.CommandContext(ctx, binary, "serve")
	cmd.Env = managedEnv(os.Environ(), addr, cfg.ModelDir)
	logDir := filepath.Join(home, "logs")
	if err := os.MkdirAll(logDir, 0700); err != nil {
		return nil, err
	}
	log, err := os.OpenFile(filepath.Join(logDir, "ollama.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return nil, err
	}
	cmd.Stdout, cmd.Stderr = log, log
	engine, err := startEngineProcess(cmd, func() { log.Close() })
	if err != nil {
		log.Close()
		return nil, err
	}
	url := "http://" + addr
	stop := func() {
		engine.stop(engineStopGrace)
		syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
		lock.Close()
	}
	startupDeadline := time.NewTimer(60 * time.Second)
	defer startupDeadline.Stop()
	for {
		probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_, probeErr := Probe(probeCtx, url)
		cancel()
		if probeErr == nil {
			locked = false
			return &Session{URL: url, Managed: true, stop: stop}, nil
		}
		select {
		case <-engine.exited:
			engine.stop(engineStopGrace)
			return nil, fmt.Errorf("Puddle's model engine stopped: %v (see %s)", engine.err, filepath.Join(logDir, "ollama.log"))
		case <-ctx.Done():
			engine.stop(engineStopGrace)
			return nil, ctx.Err()
		case <-startupDeadline.C:
			engine.stop(engineStopGrace)
			return nil, fmt.Errorf("Puddle's model engine did not start within one minute (see %s)", filepath.Join(logDir, "ollama.log"))
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// managedEnv is the managed engine's environment: the player's environment without any
// OLLAMA_* setting or LLAMA_ARG_* setting for the engine's llama-server runner (flash
// attention, KV cache type and the like would change results unseen), plus the settings
// Puddle needs.
func managedEnv(environ []string, addr, modelDir string) []string {
	env := make([]string, 0, len(environ)+3)
	for _, kv := range environ {
		if !strings.HasPrefix(kv, "OLLAMA_") && !strings.HasPrefix(kv, "LLAMA_ARG_") {
			env = append(env, kv)
		}
	}
	return append(env, "OLLAMA_HOST="+addr, "OLLAMA_MODELS="+modelDir, "OLLAMA_NO_CLOUD=1")
}

func DefaultURL() string { return defaultURL }
