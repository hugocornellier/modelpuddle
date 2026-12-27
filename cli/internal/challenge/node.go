package challenge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func (s Store) nodePlatform() (string, string, error) {
	osName, arch := s.OS, s.Arch
	if osName == "" {
		osName = runtime.GOOS
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	if osName != "darwin" && osName != "linux" || arch != "amd64" && arch != "arm64" {
		return "", "", fmt.Errorf("Node runtime is not available for %s/%s", osName, arch)
	}
	nodeArch := arch
	if arch == "amd64" {
		nodeArch = "x64"
	}
	return osName, nodeArch, nil
}

func shasumFor(b []byte, filename string) (string, error) {
	for _, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == filename && shaPattern.MatchString(fields[0]) {
			return fields[0], nil
		}
	}
	return "", errors.New("Node archive is missing from SHASUMS256.txt")
}

func (s Store) ensureNode(ctx context.Context, version string) (string, error) {
	if !safeVersion.MatchString(version) {
		return "", errors.New("invalid Node version")
	}
	osName, nodeArch, err := s.nodePlatform()
	if err != nil {
		return "", err
	}
	target := s.runtimePath(version)
	bin := filepath.Join(target, "bin")
	if info, err := os.Stat(filepath.Join(bin, "node")); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
		if npm, err := os.Stat(filepath.Join(bin, "npm")); err == nil && npm.Mode().IsRegular() && npm.Mode().Perm()&0111 != 0 {
			return bin, nil
		}
	}
	root := filepath.Join(s.Home, "runtimes")
	if err := os.MkdirAll(root, 0755); err != nil {
		return "", err
	}
	filename := fmt.Sprintf("node-v%s-%s-%s.tar.gz", version, osName, nodeArch)
	base := fmt.Sprintf("%s/v%s", s.nodeBase(), version)
	sums, err := s.get(ctx, base+"/SHASUMS256.txt", 2<<20)
	if err != nil {
		return "", fmt.Errorf("download Node checksums: %w", err)
	}
	expected, err := shasumFor(sums, filename)
	if err != nil {
		return "", err
	}
	archiveFile, err := os.CreateTemp(root, ".node-*")
	if err != nil {
		return "", err
	}
	archivePath := archiveFile.Name()
	archiveFile.Close()
	defer os.Remove(archivePath)
	if err := s.download(ctx, base+"/"+filename, archivePath, -1, expected); err != nil {
		if strings.Contains(err.Error(), "sha256 did not match") {
			return "", errors.New("Node SHASUMS256 mismatch")
		}
		return "", fmt.Errorf("download Node runtime: %w", err)
	}
	stage, err := os.MkdirTemp(root, ".node-extract-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	strip := strings.TrimSuffix(filename, ".tar.gz")
	if err := extractArchive(archivePath, stage, 300<<20, strip, true); err != nil {
		return "", err
	}
	node, err := os.Stat(filepath.Join(stage, "bin", "node"))
	if err != nil || !node.Mode().IsRegular() || node.Mode().Perm()&0111 == 0 {
		return "", errors.New("Node archive lacks an executable bin/node")
	}
	if npm, err := os.Stat(filepath.Join(stage, "bin", "npm")); err != nil || !npm.Mode().IsRegular() || npm.Mode().Perm()&0111 == 0 {
		return "", errors.New("Node archive lacks bin/npm")
	}
	if err := os.Rename(stage, target); err != nil {
		return "", err
	}
	return bin, nil
}
