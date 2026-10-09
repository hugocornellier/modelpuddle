package challenge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// UnicornVersion is the emulator package decompile challenges run their tests with.
const UnicornVersion = "2.1.4"

func (s Store) pythonPath() string { return filepath.Join(s.Home, "runtimes", "python-decompile") }

// ensurePython returns the bin directory of the decompile runtime: a Python virtual
// environment under PUDDLE_HOME with the pinned unicorn package, created on first use from
// the machine's python3. It also checks for a C++ compiler, which the tests build with.
func (s Store) ensurePython(ctx context.Context) (string, error) {
	if _, err := compiler(); err != nil {
		return "", err
	}
	dir := s.pythonPath()
	bin := filepath.Join(dir, "bin")
	if pythonHasUnicorn(ctx, filepath.Join(bin, "python3")) {
		return bin, nil
	}
	setup := s.SetupPython
	if setup == nil {
		setup = setupPython
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0755); err != nil {
		return "", err
	}
	if err := setup(ctx, dir); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	if !pythonHasUnicorn(ctx, filepath.Join(bin, "python3")) {
		_ = os.RemoveAll(dir)
		return "", errors.New("the emulator runtime did not set up correctly (python3 cannot import unicorn)")
	}
	return bin, nil
}

func compiler() (string, error) {
	for _, name := range []string{"c++", "g++", "clang++"} {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", errors.New("decompile challenges need a C++ compiler: on a Mac run `xcode-select --install`, on Linux install g++")
}

func pythonHasUnicorn(ctx context.Context, python string) bool {
	if info, err := os.Stat(python); err != nil || info.IsDir() {
		return false
	}
	cmd := exec.CommandContext(ctx, python, "-I", "-c", "import unicorn")
	return cmd.Run() == nil
}

// setupPython creates the venv at dir and installs the pinned unicorn into it.
func setupPython(ctx context.Context, dir string) error {
	python, err := exec.LookPath("python3")
	if err != nil {
		return errors.New("decompile challenges need python3 (3.9 or newer): on a Mac run `xcode-select --install`, on Linux install python3 and python3-venv")
	}
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, python, "-m", "venv", dir)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("could not create the emulator runtime (python3 -m venv): %s", strings.TrimSpace(lastLines(out.Bytes(), 6)))
	}
	out.Reset()
	cmd = exec.CommandContext(ctx, filepath.Join(dir, "bin", "python3"), "-m", "pip", "install", "--disable-pip-version-check", "--no-input", "unicorn=="+UnicornVersion)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("could not install unicorn into the emulator runtime: %s", strings.TrimSpace(lastLines(out.Bytes(), 6)))
	}
	return nil
}
