package challenge

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"modelpuddle.com/puddle/internal/harness"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Meta struct {
	ID             string   `yaml:"id"`
	Title          string   `yaml:"title"`
	Difficulty     string   `yaml:"difficulty"`
	Description    string   `yaml:"description"`
	PublicTests    string   `yaml:"public_tests"`
	GradeTests     string   `yaml:"grade_tests"`
	FeaturedModel  string   `yaml:"featured_model"`
	NodeVersion    string   `yaml:"node_version"`
	AllowedPaths   []string `yaml:"allowed_paths"`
	HarnessVersion string   `yaml:"harness_version"`
	// Kind is "webdev" (a Node app, tests by Vitest) or "decompile" (a PowerPC image graded by
	// the challenge's own runner under a Python emulator).
	Kind string `yaml:"kind"`
	// ContextWindow is the model's context window in tokens for this challenge; 0 keeps
	// the harness config's num_ctx.
	ContextWindow int `yaml:"context_window"`
	// MaxRequestsPerTurn caps the model requests in one human turn; 0 keeps the harness cap.
	MaxRequestsPerTurn int `yaml:"max_requests_per_turn"`
	// MaxReplyTokens caps one model reply (num_predict); 0 keeps the harness cap.
	MaxReplyTokens int `yaml:"max_reply_tokens"`
	// RunTimeoutSeconds is a bench run's limit in seconds for this challenge: 1200, 1800 or
	// 2400; 0 keeps the harness's. Bench harness 0.3.5-dev on; older ones ignore it.
	RunTimeoutSeconds int `yaml:"run_timeout_seconds"`
}

// HarnessOverrides are the harness settings this challenge pins in its challenge.yaml.
func (m Meta) HarnessOverrides() harness.Overrides {
	return harness.Overrides{ContextWindow: m.ContextWindow, MaxRequestsPerTurn: m.MaxRequestsPerTurn, MaxReplyTokens: m.MaxReplyTokens, ID: m.ID, RunTimeoutSeconds: m.RunTimeoutSeconds}
}

// MaxContextWindow bounds context_window: far beyond any local model, small enough that
// a typo cannot ask Ollama for an absurd allocation.
const MaxContextWindow = 1 << 20

type Challenge struct {
	Dir         string
	Meta        Meta
	Description string
	RuntimeBin  string
}

func Load(dir string) (Challenge, error) {
	abs, e := filepath.Abs(dir)
	if e != nil {
		return Challenge{}, e
	}
	if info, err := os.Lstat(filepath.Join(abs, "challenge.yaml")); err != nil {
		return Challenge{}, err
	} else if info.Mode()&os.ModeSymlink != 0 {
		return Challenge{}, fmt.Errorf("challenge metadata symlink rejected")
	}
	b, e := os.ReadFile(filepath.Join(abs, "challenge.yaml"))
	if e != nil {
		return Challenge{}, e
	}
	var m Meta
	if e = yaml.Unmarshal(b, &m); e != nil {
		return Challenge{}, e
	}
	if m.ID == "" || m.Description != "description.md" || len(m.AllowedPaths) == 0 {
		return Challenge{}, fmt.Errorf("incomplete challenge metadata")
	}
	kind, e := lookupChallengeKind(m.Kind)
	if e != nil {
		return Challenge{}, e
	}
	m.Kind = kind.Name
	if m.ContextWindow < 0 || m.ContextWindow > MaxContextWindow {
		return Challenge{}, fmt.Errorf("context_window must be between 0 and %d tokens", MaxContextWindow)
	}
	if m.MaxRequestsPerTurn < 0 || m.MaxRequestsPerTurn > 10000 {
		return Challenge{}, fmt.Errorf("max_requests_per_turn must be between 0 and 10000")
	}
	if m.MaxReplyTokens < 0 || m.MaxReplyTokens > MaxContextWindow {
		return Challenge{}, fmt.Errorf("max_reply_tokens must be between 0 and %d tokens", MaxContextWindow)
	}
	if s := m.RunTimeoutSeconds; s != 0 && s != 1200 && s != 1800 && s != 2400 {
		return Challenge{}, fmt.Errorf("run_timeout_seconds must be 1200, 1800 or 2400")
	}
	if info, err := os.Lstat(filepath.Join(abs, "description.md")); err != nil {
		return Challenge{}, err
	} else if info.Mode()&os.ModeSymlink != 0 {
		return Challenge{}, fmt.Errorf("challenge description symlink rejected")
	}
	d, e := os.ReadFile(filepath.Join(abs, "description.md"))
	if e != nil {
		return Challenge{}, e
	}
	return Challenge{Dir: abs, Meta: m, Description: string(d)}, nil
}
func (c Challenge) CreateRun(home string) (string, string, error) {
	var nonce [8]byte
	if _, e := rand.Read(nonce[:]); e != nil {
		return "", "", e
	}
	id := time.Now().UTC().Format("20060102T150405") + "-" + hex.EncodeToString(nonce[:])
	run := filepath.Join(home, "runs", id)
	ws := filepath.Join(run, "workspace")
	if e := os.MkdirAll(ws, 0755); e != nil {
		return "", "", e
	}
	src := filepath.Join(c.Dir, "repo")
	e := filepath.WalkDir(src, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		rel, e := filepath.Rel(src, p)
		if e != nil {
			return e
		}
		if rel == "." {
			return nil
		}
		if rel == "node_modules" && d.IsDir() {
			return filepath.SkipDir
		}
		if strings.HasPrefix(rel, "node_modules"+string(os.PathSeparator)) {
			return nil
		}
		dst := filepath.Join(ws, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0755)
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("source symlink outside node_modules: %s", rel)
		}
		in, e := os.Open(p)
		if e != nil {
			return e
		}
		defer in.Close()
		out, e := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
		if e != nil {
			return e
		}
		_, e = io.Copy(out, in)
		ce := out.Close()
		if e != nil {
			return e
		}
		return ce
	})
	if e != nil {
		return "", "", e
	}
	if _, statErr := os.Stat(filepath.Join(src, "node_modules")); statErr == nil {
		e = os.Symlink(filepath.Join(src, "node_modules"), filepath.Join(ws, "node_modules"))
	}
	return run, ws, e
}
func Tree(ws string) (string, error) {
	var paths []string
	e := filepath.WalkDir(ws, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		rel, e := filepath.Rel(ws, p)
		if e != nil {
			return e
		}
		if rel == "." {
			return nil
		}
		if rel == "node_modules" {
			return nil
		}
		if !d.IsDir() {
			paths = append(paths, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(paths)
	return strings.Join(paths, "\n"), e
}
