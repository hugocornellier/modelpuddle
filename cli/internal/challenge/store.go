package challenge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

var safeID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)
var safeVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
var shaPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Remote struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Difficulty  string `json:"difficulty"`
	NodeVersion string `json:"node_version"`
	Kind        string `json:"kind"`
	Bundle      string `json:"bundle"`
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size"`
	LocalDir    string `json:"-"`
}

type Store struct {
	Home     string
	Server   string
	NodeBase string
	Client   *http.Client
	RunNPM   func(context.Context, string, string) ([]byte, error)
	// SetupPython creates the decompile runtime (a venv with unicorn) at dir; nil uses the
	// real one.
	SetupPython func(context.Context, string) error
	OS          string
	Arch        string
}

func (s Store) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Timeout: 5 * time.Minute}
}

func (s Store) nodeBase() string {
	if s.NodeBase != "" {
		return strings.TrimRight(s.NodeBase, "/")
	}
	return "https://nodejs.org/dist"
}

func (s Store) challengePath(r Remote) string {
	return filepath.Join(s.Home, "challenges", r.ID+"-"+r.SHA256[:16])
}

func (s Store) runtimePath(version string) string {
	osName, arch := s.OS, s.Arch
	if osName == "" {
		osName = runtime.GOOS
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	return filepath.Join(s.Home, "runtimes", "node-v"+version+"-"+osName+"-"+arch)
}

func (s Store) get(ctx context.Context, address string, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download returned HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, errors.New("download exceeds size limit")
	}
	return b, nil
}

func (s Store) bundleURL(raw string) (string, error) {
	base, err := url.Parse(strings.TrimRight(s.Server, "/") + "/")
	if err != nil {
		return "", err
	}
	link, err := url.Parse(raw)
	if err != nil || raw == "" {
		return "", errors.New("invalid challenge bundle URL")
	}
	resolved := base.ResolveReference(link)
	if resolved.Scheme != "https" && resolved.Scheme != "http" {
		return "", errors.New("invalid challenge bundle URL")
	}
	return resolved.String(), nil
}

func validateRemote(r Remote) error {
	nodeOK := safeVersion.MatchString(r.NodeVersion)
	if r.Kind == "decompile" {
		nodeOK = r.NodeVersion == ""
	}
	if !safeID.MatchString(r.ID) || r.Title == "" || r.Difficulty == "" || !nodeOK || !shaPattern.MatchString(r.SHA256) || r.Size <= 0 || r.Size > 50<<20 || r.Bundle == "" {
		return fmt.Errorf("invalid challenge catalog entry")
	}
	return nil
}

// List reads the server catalog, falling back to ready local challenges offline.
func (s Store) List(ctx context.Context) ([]Remote, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	b, err := s.get(ctx, strings.TrimRight(s.Server, "/")+"/api/challenges?kinds=webdev,decompile", 2<<20)
	if err != nil {
		local := s.localReady()
		return local, true, nil
	}
	var payload struct {
		Challenges []Remote `json:"challenges"`
	}
	if err := json.Unmarshal(b, &payload); err != nil || payload.Challenges == nil {
		return nil, false, errors.New("invalid challenge catalog")
	}
	seen := map[string]bool{}
	for i := range payload.Challenges {
		r := &payload.Challenges[i]
		if validateRemote(*r) != nil || seen[r.ID] {
			return nil, false, errors.New("invalid challenge catalog")
		}
		seen[r.ID] = true
		if _, err := s.bundleURL(r.Bundle); err != nil {
			return nil, false, err
		}
		path := s.challengePath(*r)
		if _, err := os.Stat(filepath.Join(path, ".puddle-ready")); err == nil {
			r.LocalDir = path
		}
	}
	sort.Slice(payload.Challenges, func(i, j int) bool { return payload.Challenges[i].ID < payload.Challenges[j].ID })
	return payload.Challenges, false, nil
}

func (s Store) localReady() []Remote {
	entries, _ := os.ReadDir(filepath.Join(s.Home, "challenges"))
	var out []Remote
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		path := filepath.Join(s.Home, "challenges", entry.Name())
		if _, err := os.Stat(filepath.Join(path, ".puddle-ready")); err != nil {
			continue
		}
		c, err := Load(path)
		if err != nil || !safeID.MatchString(c.Meta.ID) || (c.Meta.Kind != "decompile" && !safeVersion.MatchString(c.Meta.NodeVersion)) {
			continue
		}
		r := Remote{ID: c.Meta.ID, Title: c.Meta.Title, Difficulty: c.Meta.Difficulty, NodeVersion: c.Meta.NodeVersion, Kind: c.Meta.Kind, LocalDir: path}
		if _, err := s.LoadReady(r); err == nil {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s Store) LoadReady(r Remote) (Challenge, error) {
	path := r.LocalDir
	if path == "" && shaPattern.MatchString(r.SHA256) {
		path = s.challengePath(r)
	}
	if path == "" {
		return Challenge{}, os.ErrNotExist
	}
	if _, err := os.Stat(filepath.Join(path, ".puddle-ready")); err != nil {
		return Challenge{}, err
	}
	c, err := Load(path)
	if err != nil {
		return Challenge{}, err
	}
	if c.Meta.ID != r.ID || c.Meta.NodeVersion != r.NodeVersion {
		return Challenge{}, errors.New("installed challenge metadata does not match catalog")
	}
	if c.Meta.Kind == "decompile" {
		bin := filepath.Join(s.pythonPath(), "bin")
		if _, err := os.Stat(filepath.Join(bin, "python3")); err != nil {
			return Challenge{}, os.ErrNotExist
		}
		c.RuntimeBin = bin
		return c, nil
	}
	bin := filepath.Join(s.runtimePath(r.NodeVersion), "bin")
	if info, err := os.Stat(filepath.Join(bin, "node")); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return Challenge{}, errors.New("installed Node runtime is incomplete")
	}
	if info, err := os.Stat(filepath.Join(bin, "npm")); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return Challenge{}, errors.New("installed Node runtime is incomplete")
	}
	if info, err := os.Stat(filepath.Join(path, "repo", "node_modules")); err != nil || !info.IsDir() {
		return Challenge{}, os.ErrNotExist
	}
	c.RuntimeBin = bin
	return c, nil
}

func (s Store) download(ctx context.Context, address, destination string, size int64, expectedSHA string) error {
	if size == 0 || !shaPattern.MatchString(expectedSHA) {
		return errors.New("invalid download metadata")
	}
	max := size
	if size < 0 {
		max = 128 << 20
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	resp, err := s.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(destination, os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, hash), io.LimitReader(resp.Body, max+1))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n > max || size > 0 && n != size {
		return errors.New("download size did not match")
	}
	if hex.EncodeToString(hash.Sum(nil)) != expectedSHA {
		return errors.New("download sha256 did not match")
	}
	return nil
}

func (s Store) npm(ctx context.Context, runtimeBin, repo string) ([]byte, error) {
	if s.RunNPM != nil {
		return s.RunNPM(ctx, runtimeBin, repo)
	}
	cmd := exec.CommandContext(ctx, filepath.Join(runtimeBin, "npm"), "ci", "--ignore-scripts", "--no-audit", "--no-fund")
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "PATH="+runtimeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return cmd.CombinedOutput()
}

func lastLines(b []byte, limit int) string {
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	message := strings.Join(lines, "\n")
	if len(message) > 2000 {
		message = message[len(message)-2000:]
	}
	return message
}

// Ensure prepares the challenge, pinned Node runtime, and dependencies once.
func (s Store) Ensure(ctx context.Context, r Remote, progress func(string)) (Challenge, error) {
	if c, err := s.LoadReady(r); err == nil {
		return c, nil
	}
	if validateRemote(r) != nil {
		return Challenge{}, errors.New("challenge is not available offline")
	}
	if progress == nil {
		progress = func(string) {}
	}
	root := filepath.Join(s.Home, "challenges")
	if err := os.MkdirAll(root, 0755); err != nil {
		return Challenge{}, err
	}
	path := s.challengePath(r)
	if _, err := os.Stat(filepath.Join(path, "challenge.yaml")); errors.Is(err, os.ErrNotExist) {
		progress("Downloading challenge " + r.ID + "…")
		bundleURL, err := s.bundleURL(r.Bundle)
		if err != nil {
			return Challenge{}, err
		}
		archiveFile, err := os.CreateTemp(root, ".bundle-*")
		if err != nil {
			return Challenge{}, err
		}
		archivePath := archiveFile.Name()
		archiveFile.Close()
		defer os.Remove(archivePath)
		if err := s.download(ctx, bundleURL, archivePath, r.Size, r.SHA256); err != nil {
			return Challenge{}, err
		}
		stage, err := os.MkdirTemp(root, ".extract-*")
		if err != nil {
			return Challenge{}, err
		}
		defer os.RemoveAll(stage)
		progress("Unpacking challenge " + r.ID + "…")
		if err := extractArchive(archivePath, stage, 50<<20, "", false); err != nil {
			return Challenge{}, err
		}
		c, err := Load(stage)
		if err != nil || c.Meta.ID != r.ID || c.Meta.NodeVersion != r.NodeVersion {
			return Challenge{}, errors.New("downloaded challenge metadata does not match catalog")
		}
		if err := os.Rename(stage, path); err != nil {
			return Challenge{}, err
		}
	}
	c, err := Load(path)
	if err != nil {
		return Challenge{}, err
	}
	if c.Meta.ID != r.ID || c.Meta.NodeVersion != r.NodeVersion {
		return Challenge{}, errors.New("installed challenge metadata does not match catalog")
	}
	if c.Meta.Kind == "decompile" {
		progress("Setting up the PowerPC emulator…")
		bin, err := s.ensurePython(ctx)
		if err != nil {
			return Challenge{}, err
		}
		if err := os.WriteFile(filepath.Join(path, ".puddle-ready"), []byte("ready\n"), 0644); err != nil {
			return Challenge{}, err
		}
		c.RuntimeBin = bin
		progress("Challenge ready.")
		return c, nil
	}
	progress("Setting up Node " + r.NodeVersion + "…")
	bin, err := s.ensureNode(ctx, r.NodeVersion)
	if err != nil {
		return Challenge{}, err
	}
	repo := filepath.Join(path, "repo")
	progress("Installing challenge dependencies…")
	out, err := s.npm(ctx, bin, repo)
	if err != nil {
		_ = os.RemoveAll(filepath.Join(repo, "node_modules"))
		_ = os.Remove(filepath.Join(path, ".puddle-ready"))
		return Challenge{}, fmt.Errorf("npm ci failed: %s", lastLines(out, 8))
	}
	if info, err := os.Stat(filepath.Join(repo, "node_modules")); err != nil || !info.IsDir() {
		_ = os.Remove(filepath.Join(path, ".puddle-ready"))
		return Challenge{}, errors.New("npm ci did not install challenge dependencies")
	}
	if err := os.WriteFile(filepath.Join(path, ".puddle-ready"), []byte("ready\n"), 0644); err != nil {
		return Challenge{}, err
	}
	c.RuntimeBin = bin
	progress("Challenge ready.")
	return c, nil
}
