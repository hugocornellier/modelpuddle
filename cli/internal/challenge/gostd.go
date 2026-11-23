package challenge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const GoStdVersion = "1.27.3"

type goStdArchive struct{ platform, sha256 string }

// Go 1.27.3, released 2026-10-19, is the newest supported patch at least two
// weeks old on 2026-11-22. Source: https://go.dev/doc/devel/release
// Archive SHA-256 source: https://go.dev/dl/?mode=json&include=all (2026-11-22).
// Checksums are compiled in, never downloaded alongside a runtime archive.
func (s Store) goStdArchive() (goStdArchive, error) {
	osName, arch := s.OS, s.Arch
	if osName == "" {
		osName = runtime.GOOS
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	switch osName + "/" + arch {
	case "darwin/arm64":
		return goStdArchive{"darwin-arm64", "dd3908cf20959d798c1e06ebe5b72213f0505ce01373b40ce3110975a6cd99c2"}, nil
	case "darwin/amd64":
		return goStdArchive{"darwin-amd64", "b6f8e931e4ab497fcde6da8ae4499a58f9d258e55c8a80824a516eae5950a750"}, nil
	case "linux/amd64":
		return goStdArchive{"linux-amd64", "65efbc80fdc1fa2cd2631cad5b481777a68e8725f34e89f50fc6ac714e379b40"}, nil
	case "linux/arm64":
		return goStdArchive{"linux-arm64", "a06e99309dbcbdca1a8ccd2282c3ee146e55930886e26b4f1193269587165f49"}, nil
	}
	return goStdArchive{}, fmt.Errorf("Go %s runtime is not available for %s/%s", GoStdVersion, osName, arch)
}

func (s Store) goStdPath(pin goStdArchive) string {
	return filepath.Join(s.Home, "runtimes", "go-"+GoStdVersion+"-"+pin.platform)
}

func goStdBin(target string) (string, error) {
	bin := filepath.Join(target, "bin")
	info, err := os.Stat(filepath.Join(bin, "go"))
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return "", errors.New("installed Go runtime lacks an executable bin/go")
	}
	return bin, nil
}

func (s Store) readyGoStdRuntime(_ Challenge) (string, error) {
	pin, err := s.goStdArchive()
	if err != nil {
		return "", err
	}
	return goStdBin(s.goStdPath(pin))
}

func (s Store) prepareGoStdRuntime(ctx context.Context, _ Challenge, progress func(string)) (string, error) {
	pin, err := s.goStdArchive()
	if err != nil {
		return "", err
	}
	progress("Setting up Go " + GoStdVersion + "…")
	return s.installGoStd(ctx, pin)
}

func (s Store) installGoStd(ctx context.Context, pin goStdArchive) (string, error) {
	target := s.goStdPath(pin)
	if bin, err := goStdBin(target); err == nil {
		return bin, nil
	}
	root := filepath.Dir(target)
	if err := os.MkdirAll(root, 0755); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(root, ".go-download-*")
	if err != nil {
		return "", err
	}
	archive := file.Name()
	file.Close()
	defer os.Remove(archive)
	name := "go" + GoStdVersion + "." + pin.platform + ".tar.gz"
	url := "https://go.dev/dl/" + name
	if err := s.download(ctx, url, archive, -1, pin.sha256); err != nil {
		return "", fmt.Errorf("download Go runtime: %w", err)
	}
	stage, err := os.MkdirTemp(root, ".go-extract-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	if err := extractArchive(archive, stage, 500<<20, "go", false); err != nil {
		return "", fmt.Errorf("extract Go runtime: %w", err)
	}
	if _, err := goStdBin(stage); err != nil {
		return "", err
	}
	if err := os.Rename(stage, target); err != nil {
		return "", err
	}
	return goStdBin(target)
}
