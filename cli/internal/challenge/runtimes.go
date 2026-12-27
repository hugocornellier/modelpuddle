package challenge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func (s Store) readyNodeRuntime(c Challenge) (string, error) {
	bin := filepath.Join(s.runtimePath(c.Meta.NodeVersion), "bin")
	for _, name := range []string{"node", "npm"} {
		if info, err := os.Stat(filepath.Join(bin, name)); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			return "", errors.New("installed Node runtime is incomplete")
		}
	}
	if info, err := os.Stat(filepath.Join(c.Dir, "repo", "node_modules")); err != nil || !info.IsDir() {
		return "", os.ErrNotExist
	}
	return bin, nil
}

func (s Store) readyPythonRuntime(c Challenge) (string, error) {
	bin := filepath.Join(s.pythonPath(), "bin")
	if _, err := os.Stat(filepath.Join(bin, "python3")); err != nil {
		return "", os.ErrNotExist
	}
	return bin, nil
}

func (s Store) prepareNodeRuntime(ctx context.Context, c Challenge, progress func(string)) (string, error) {
	progress("Setting up Node " + c.Meta.NodeVersion + "…")
	bin, err := s.ensureNode(ctx, c.Meta.NodeVersion)
	if err != nil {
		return "", err
	}
	repo := filepath.Join(c.Dir, "repo")
	progress("Installing challenge dependencies…")
	out, err := s.npm(ctx, bin, repo)
	if err != nil {
		_ = os.RemoveAll(filepath.Join(repo, "node_modules"))
		_ = os.Remove(filepath.Join(c.Dir, ".puddle-ready"))
		return "", fmt.Errorf("npm ci failed: %s", lastLines(out, 8))
	}
	if info, err := os.Stat(filepath.Join(repo, "node_modules")); err != nil || !info.IsDir() {
		_ = os.Remove(filepath.Join(c.Dir, ".puddle-ready"))
		return "", errors.New("npm ci did not install challenge dependencies")
	}
	return bin, nil
}

func (s Store) preparePythonRuntime(ctx context.Context, c Challenge, progress func(string)) (string, error) {
	progress("Setting up the PowerPC emulator…")
	return s.ensurePython(ctx)
}
