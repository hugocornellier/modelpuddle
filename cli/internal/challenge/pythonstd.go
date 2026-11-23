package challenge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const PythonStdVersion = "3.12.12"
const pythonStdBuild = "20251014"

type pythonStdArchive struct{ platform, sha256 string }

// Source: gh api --method GET repos/astral-sh/python-build-standalone/releases/tags/20251014
// asset name and digest fields, retrieved 2026-11-22. install_only, not stripped.
// Checksums are compiled in, never downloaded alongside a runtime archive.
func (s Store) pythonStdArchive() (pythonStdArchive, error) {
	osName, arch := s.OS, s.Arch
	if osName == "" {
		osName = runtime.GOOS
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	switch osName + "/" + arch {
	case "darwin/arm64":
		return pythonStdArchive{"aarch64-apple-darwin", "6ceba34fe78802853a30bde6f303a0a54f71f6ab07a673da34e90c0aa06c786e"}, nil
	case "darwin/amd64":
		return pythonStdArchive{"x86_64-apple-darwin", "9b8589eefb153cbe7cb652993d0ecc94aeb2fa13c1a2e8bc240f5f74f23bb21b"}, nil
	case "linux/amd64":
		return pythonStdArchive{"x86_64-unknown-linux-gnu", "1ab2b6594d1c3d76cbebea09d6bc3e6ba68d8eb3b6322080375c4cc3dd188f34"}, nil
	case "linux/arm64":
		return pythonStdArchive{"aarch64-unknown-linux-gnu", "d32487b853d6f5709019a471770be5e5d3e6bd2ac507e5629e2d6825565d3e71"}, nil
	}
	return pythonStdArchive{}, fmt.Errorf("Python %s runtime is not available for %s/%s", PythonStdVersion, osName, arch)
}

func (s Store) pythonStdPath(pin pythonStdArchive) string {
	return filepath.Join(s.Home, "runtimes", "python-"+PythonStdVersion+"-"+pythonStdBuild+"-"+pin.platform)
}

func pythonStdBin(target string) (string, error) {
	bin := filepath.Join(target, "bin")
	info, err := os.Stat(filepath.Join(bin, "python3"))
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return "", errors.New("installed Python runtime lacks an executable bin/python3")
	}
	return bin, nil
}

func (s Store) readyPythonStdRuntime(_ Challenge) (string, error) {
	pin, err := s.pythonStdArchive()
	if err != nil {
		return "", err
	}
	return pythonStdBin(s.pythonStdPath(pin))
}

func (s Store) preparePythonStdRuntime(ctx context.Context, _ Challenge, progress func(string)) (string, error) {
	pin, err := s.pythonStdArchive()
	if err != nil {
		return "", err
	}
	progress("Setting up Python " + PythonStdVersion + "…")
	return s.installPythonStd(ctx, pin)
}

func (s Store) installPythonStd(ctx context.Context, pin pythonStdArchive) (string, error) {
	target := s.pythonStdPath(pin)
	if bin, err := pythonStdBin(target); err == nil {
		return bin, nil
	}
	root := filepath.Dir(target)
	if err := os.MkdirAll(root, 0755); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(root, ".python-download-*")
	if err != nil {
		return "", err
	}
	archive := file.Name()
	file.Close()
	defer os.Remove(archive)
	name := "cpython-" + PythonStdVersion + "%2B" + pythonStdBuild + "-" + pin.platform + "-install_only.tar.gz"
	url := "https://github.com/astral-sh/python-build-standalone/releases/download/" + pythonStdBuild + "/" + name
	if err := s.download(ctx, url, archive, -1, pin.sha256); err != nil {
		return "", fmt.Errorf("download Python runtime: %w", err)
	}
	stage, err := os.MkdirTemp(root, ".python-extract-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	if err := extractArchive(archive, stage, 500<<20, "python", true); err != nil {
		return "", fmt.Errorf("extract Python runtime: %w", err)
	}
	if _, err := pythonStdBin(stage); err != nil {
		return "", err
	}
	if err := os.Rename(stage, target); err != nil {
		return "", err
	}
	return pythonStdBin(target)
}
