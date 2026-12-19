package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type challengeMeta struct {
	ID, Title, Difficulty, Description, NodeVersion, FeaturedModel, HarnessVersion string
	// ContextWindow is the model's context window in tokens (0: the harness default).
	ContextWindow int
	// Kind is "webdev" (a Node app graded by Vitest) or "decompile" (a PowerPC image graded by
	// the challenge's own emulator runner).
	Kind         string
	AllowedPaths []string
	GradeTests   []string
}

// maxContextWindow matches the CLI's bound on challenge.yaml context_window.
const maxContextWindow = 1 << 20

// defaultContextWindow is num_ctx in every harness config from 0.1.0-dev to 0.3.4-dev; a
// run of a challenge without context_window on one of them ran with it.
const defaultContextWindow = 16384

// challengeWindow is the window a challenge runs with now: its own context_window, else the
// base window of the newest bench harness (harnessBases; 65,536 tokens from 0.3.5-dev).
// A run's window is its own harness's (harnessWindowCase), not this.
func challengeWindow(contextWindow int) int {
	if contextWindow > 0 {
		return contextWindow
	}
	if b, ok := harnessBases[newestBenchHarness()]; ok && b.NumCtx > 0 {
		return int(b.NumCtx)
	}
	return defaultContextWindow
}

var safeID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
var nodePin = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

func rejectMacJunk(root string) error {
	var junk []string
	e := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Name() == ".DS_Store" || strings.HasPrefix(d.Name(), "._") {
			rel, e := filepath.Rel(root, path)
			if e != nil {
				return e
			}
			junk = append(junk, rel)
		}
		return nil
	})
	if e != nil {
		return e
	}
	if len(junk) > 0 {
		sort.Strings(junk)
		return fmt.Errorf("macOS junk files in challenge: %s", strings.Join(junk, ", "))
	}
	return nil
}

func readChallenge(dir string) (challengeMeta, error) {
	b, e := os.ReadFile(filepath.Join(dir, "challenge.yaml"))
	if e != nil {
		return challengeMeta{}, e
	}
	var m challengeMeta
	for _, line := range strings.Split(string(b), "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		key, value := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		switch key {
		case "id":
			m.ID = value
		case "title":
			m.Title = value
		case "difficulty":
			m.Difficulty = value
		case "description":
			m.Description = value
		case "node_version":
			m.NodeVersion = value
		case "featured_model":
			m.FeaturedModel = value
		case "harness_version":
			m.HarnessVersion = value
		case "kind":
			m.Kind = value
		case "context_window":
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 || n > maxContextWindow {
				return m, fmt.Errorf("invalid context_window: %q", value)
			}
			m.ContextWindow = n
		case "run_timeout_seconds":
			// The CLI's own bound (challenge.Load); loadBenchPins reads the value for each run.
			if value != "0" && value != "1200" && value != "1800" && value != "2400" {
				return m, fmt.Errorf("invalid run_timeout_seconds: %q (must be 1200, 1800 or 2400)", value)
			}
		case "grade_tests":
			if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") {
				for _, p := range strings.Split(strings.Trim(value, "[]"), ",") {
					m.GradeTests = append(m.GradeTests, strings.TrimSpace(p))
				}
			} else {
				m.GradeTests = append(m.GradeTests, value)
			}
		case "allowed_paths":
			if !strings.HasPrefix(value, "[") || !strings.HasSuffix(value, "]") {
				return m, errors.New("invalid allowed_paths")
			}
			for _, p := range strings.Split(strings.Trim(value, "[]"), ",") {
				p = strings.TrimSpace(p)
				if p != "" {
					m.AllowedPaths = append(m.AllowedPaths, p)
				}
			}
		}
	}
	kind, e := lookupChallengeKind(m.Kind)
	if e != nil {
		return m, e
	}
	m.Kind = kind.Name
	if !safeID.MatchString(m.ID) || !kind.ValidNodeVersion(m.NodeVersion) || m.Title == "" || m.HarnessVersion == "" || len(m.AllowedPaths) != 1 || m.AllowedPaths[0] != kind.editRoot() {
		return m, errors.New("invalid or unsupported challenge metadata")
	}
	if m.Description == "" || filepath.Base(m.Description) != m.Description {
		return m, errors.New("invalid description path")
	}
	for _, p := range m.GradeTests {
		if !safeBundlePath(p) {
			return m, fmt.Errorf("invalid grade_tests path: %q", p)
		}
	}
	description, e := os.ReadFile(filepath.Join(dir, m.Description))
	if e != nil {
		return m, e
	}
	m.Description = string(description)
	for _, path := range kind.RequiredPaths {
		if _, e = os.Stat(filepath.Join(dir, path)); e != nil {
			return m, fmt.Errorf("missing %s: %w", path, e)
		}
	}
	return m, nil
}

func releaseFiles(root string) ([]string, error) {
	var paths []string
	var junk []string
	e := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, e := filepath.Rel(root, path)
		if e != nil {
			return e
		}
		if rel == "." {
			return nil
		}
		if d.Name() == ".DS_Store" || strings.HasPrefix(d.Name(), "._") {
			junk = append(junk, rel)
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "node_modules" && d.IsDir() {
			return filepath.SkipDir
		}
		if d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return errors.New("nested git file")
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink in challenge: %s", rel)
		}
		if !d.IsDir() {
			if !d.Type().IsRegular() {
				return fmt.Errorf("nonregular challenge file: %s", rel)
			}
			paths = append(paths, rel)
		}
		return nil
	})
	sort.Strings(paths)
	if e == nil && len(junk) > 0 {
		return nil, fmt.Errorf("macOS junk files in challenge: %s", strings.Join(junk, ", "))
	}
	return paths, e
}
func challengeHash(root string, paths []string) (string, error) {
	h := sha256.New()
	for _, rel := range paths {
		b, e := os.ReadFile(filepath.Join(root, rel))
		if e != nil {
			return "", e
		}
		io.WriteString(h, filepath.ToSlash(rel))
		h.Write([]byte{0})
		h.Write(b)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func copyRelease(src, dst string, paths []string) error {
	for _, rel := range paths {
		from := filepath.Join(src, rel)
		to := filepath.Join(dst, rel)
		if e := os.MkdirAll(filepath.Dir(to), 0770); e != nil {
			return e
		}
		b, e := os.ReadFile(from)
		if e != nil {
			return e
		}
		if e = os.WriteFile(to, b, 0660); e != nil {
			return e
		}
	}
	return nil
}

type imageBuilder func(context.Context, string, string, string) error

func dockerBuild(ctx context.Context, challengeDir, image, version string, commands commandRunner) error {
	if e := commands.LookPath("docker"); e != nil {
		return errors.New("Docker unavailable: install Docker and grant the grader user daemon access")
	}
	buildDir, e := os.MkdirTemp(filepath.Dir(challengeDir), ".build-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(buildDir)
	meta, e := readChallenge(challengeDir)
	if e != nil {
		return e
	}
	kind, e := lookupChallengeKind(meta.Kind)
	if e != nil {
		return e
	}
	source := filepath.Join(challengeDir, kind.ImageSource)
	paths, e := releaseFiles(source)
	if e != nil {
		return e
	}
	if e = copyRelease(source, filepath.Join(buildDir, kind.ImageTarget), kind.imageFiles(paths)); e != nil {
		return e
	}
	dockerfile, e := kind.dockerfile(version)
	if e != nil {
		return e
	}
	if e = os.WriteFile(filepath.Join(buildDir, "Dockerfile"), []byte(dockerfile), 0600); e != nil {
		return e
	}
	stdout, stderr := &cappedBuffer{limit: 2 * 1024 * 1024}, &cappedBuffer{limit: 2 * 1024 * 1024}
	args := []string{"build"}
	if kind.PullBase {
		args = append(args, "--pull")
	}
	args = append(args, "-t", image, buildDir)
	e = commands.Run(ctx, "docker", args, nil, stdout, stderr)
	if e != nil {
		return fmt.Errorf("Docker image build failed: %w: %s", e, limitedOutput(stderr.Bytes()))
	}
	return nil
}
func limitedOutput(b []byte) string {
	if len(b) > 2048 {
		b = b[len(b)-2048:]
	}
	return string(b)
}

func publishChallenge(ctx context.Context, c config, db *sql.DB, source string, build imageBuilder) (challengeMeta, error) {
	if e := rejectMacJunk(source); e != nil {
		return challengeMeta{}, e
	}
	m, e := readChallenge(source)
	if e != nil {
		return m, e
	}
	if e = refuseRemovedChallenge(db, m.ID); e != nil {
		return m, e
	}
	paths, e := releaseFiles(source)
	if e != nil {
		return m, e
	}
	digest, e := challengeHash(source, paths)
	if e != nil {
		return m, e
	}
	bundle, bundleHash, e := buildChallengeBundle(source, m)
	if e != nil {
		return m, e
	}
	var existing string
	e = db.QueryRow("SELECT content_hash FROM challenges WHERE id=?", m.ID).Scan(&existing)
	if e == nil {
		if existing == digest {
			storedDir := filepath.Join(c.dataDir, "challenges", m.ID)
			storedFiles, e := releaseFiles(storedDir)
			if e != nil {
				return m, fmt.Errorf("existing challenge unreadable: %w", e)
			}
			storedHash, e := challengeHash(storedDir, storedFiles)
			if e != nil || storedHash != digest {
				return m, errors.New("existing challenge content differs from published hash")
			}
			if _, e = storeChallengeBundle(c.dataDir, m.ID, bundleHash, bundle); e != nil {
				return m, e
			}
			_, e = db.Exec("UPDATE challenges SET node_version=?,bundle_sha256=?,bundle_size=? WHERE id=?", m.NodeVersion, bundleHash, len(bundle), m.ID)
			if e != nil {
				return m, e
			}
			return m, nil
		}
		return m, errors.New("challenge id already published with different content")
	}
	if e != sql.ErrNoRows {
		return m, e
	}
	root := filepath.Join(c.dataDir, "challenges")
	if e = os.MkdirAll(root, 0770); e != nil {
		return m, e
	}
	tmp, e := mkdirSharedTemp(root, ".publish-")
	if e != nil {
		return m, e
	}
	defer os.RemoveAll(tmp)
	if e = copyRelease(source, tmp, paths); e != nil {
		return m, e
	}
	image := "modelpuddle-challenge-" + m.ID + ":" + digest[:16]
	if e = build(ctx, tmp, image, m.NodeVersion); e != nil {
		return m, e
	}
	dst := filepath.Join(root, m.ID)
	if _, e = os.Stat(dst); e == nil {
		return m, errors.New("challenge directory already exists")
	} else if !os.IsNotExist(e) {
		return m, e
	}
	if e = os.Rename(tmp, dst); e != nil {
		return m, e
	}
	committed := false
	defer func() {
		if !committed {
			os.RemoveAll(dst)
		}
	}()
	if _, e = storeChallengeBundle(c.dataDir, m.ID, bundleHash, bundle); e != nil {
		return m, e
	}
	tx, e := db.Begin()
	if e != nil {
		return m, e
	}
	defer tx.Rollback()
	_, e = tx.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at,node_version,bundle_sha256,bundle_size,context_window,kind) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)", m.ID, m.Title, m.Difficulty, m.Description, digest, image, m.FeaturedModel, m.HarnessVersion, now(), m.NodeVersion, bundleHash, len(bundle), m.ContextWindow, m.Kind)
	if e != nil {
		return m, e
	}
	// A new challenge that takes an id renamed away earlier replaces that id's alias, so
	// /c/<id> shows it and a later rename of it can record a fresh alias.
	if _, e = tx.Exec("DELETE FROM challenge_aliases WHERE old_id=?", m.ID); e != nil {
		return m, e
	}
	if e = tx.Commit(); e != nil {
		return m, e
	}
	committed = true
	return m, nil
}
