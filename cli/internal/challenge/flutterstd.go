package challenge

import (
	"archive/tar"
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const FlutterStdVersion = "3.47.9"

type flutterStdArchive struct{ platform, archive, sha256, host string }

// Latest stable at least two weeks old on 2026-11-22: 2026-10-29, Dart 3.13.7.
// Official releases_macos.json and releases_linux.json under
// https://storage.googleapis.com/flutter_infra_release/releases/ (2026-11-22).
// These sums are compiled in, never fetched alongside the archive.
func (s Store) flutterStdArchive() (flutterStdArchive, error) {
	osName, arch := s.OS, s.Arch
	if osName == "" {
		osName = runtime.GOOS
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	switch osName + "/" + arch {
	case "darwin/arm64":
		// Both Mac archives use this directory name; this tester is native arm64.
		return flutterStdArchive{"darwin-arm64", "stable/macos/flutter_macos_arm64_3.47.9-stable.zip", "6545b85938745dc5070e9faf2adf70233c1811009d87fe6d27bfcda5a04b7698", "darwin-x64"}, nil
	case "darwin/amd64":
		return flutterStdArchive{"darwin-amd64", "stable/macos/flutter_macos_3.47.9-stable.zip", "0dc38b4038a0b002a6258696a5b327a58473c175c9e334b9f329ef7d79a4fdcd", "darwin-x64"}, nil
	case "linux/amd64":
		return flutterStdArchive{"linux-amd64", "stable/linux/flutter_linux_3.47.9-stable.tar.xz", "25ed8c3c29d51a7353f2a944310b478af8214920639524b19c50a19e6c044c5a", "linux-x64"}, nil
	}
	return flutterStdArchive{}, fmt.Errorf("Flutter %s runtime is not available for %s/%s (official releases have no linux arm64 archive)", FlutterStdVersion, osName, arch)
}

func (s Store) flutterStdPath(pin flutterStdArchive) string {
	return filepath.Join(s.Home, "runtimes", "flutter-"+FlutterStdVersion+"-"+pin.platform)
}

func flutterStdBin(target string, pin flutterStdArchive) (string, error) {
	for _, name := range []string{"bin/flutter", "bin/dart", "bin/cache/dart-sdk/bin/dart", "bin/cache/artifacts/engine/" + pin.host + "/flutter_tester"} {
		info, err := os.Stat(filepath.Join(target, filepath.FromSlash(name)))
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			return "", fmt.Errorf("installed Flutter runtime lacks executable %s", name)
		}
	}
	return filepath.Join(target, "bin"), nil
}

func flutterPubKey(c Challenge) (string, error) {
	h := sha256.New()
	for _, name := range []string{"pubspec.yaml", "pubspec.lock"} {
		b, err := os.ReadFile(filepath.Join(c.Dir, "repo", name))
		if err != nil {
			return "", err
		}
		h.Write([]byte(name + "\x00"))
		h.Write(b)
	}
	return fmt.Sprintf(".pub-ready-%x", h.Sum(nil)), nil
}

func (s Store) readyFlutterStdRuntime(c Challenge) (string, error) {
	pin, err := s.flutterStdArchive()
	if err != nil {
		return "", err
	}
	target := s.flutterStdPath(pin)
	key, err := flutterPubKey(c)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(target, key))
	if err != nil {
		return "", err
	}
	var prepared struct {
		Pubspec, Lock string
		Config        json.RawMessage
		Graph         json.RawMessage
	}
	if json.Unmarshal(data, &prepared) != nil || len(prepared.Config) == 0 || len(prepared.Graph) == 0 {
		return "", errors.New("prepared Flutter package configuration is invalid")
	}
	spec, err := os.ReadFile(filepath.Join(c.Dir, "repo", "pubspec.yaml"))
	if err != nil {
		return "", err
	}
	lock, err := os.ReadFile(filepath.Join(c.Dir, "repo", "pubspec.lock"))
	if err != nil {
		return "", err
	}
	if prepared.Pubspec != string(spec) || prepared.Lock != string(lock) {
		return "", errors.New("prepared Flutter manifests do not match")
	}
	var config struct {
		Packages []struct {
			RootURI string `json:"rootUri"`
		}
	}
	if json.Unmarshal(prepared.Config, &config) != nil {
		return "", errors.New("invalid Flutter package configuration")
	}
	for _, pkg := range config.Packages {
		u, err := url.Parse(pkg.RootURI)
		if err != nil {
			return "", err
		}
		if u.IsAbs() {
			info, err := os.Stat(filepath.FromSlash(u.Path))
			if u.Scheme != "file" || err != nil || !info.IsDir() {
				return "", errors.New("prepared Flutter package cache is incomplete")
			}
		}
	}
	if info, err := os.Stat(filepath.Join(target, "pub-cache")); err != nil || !info.IsDir() {
		return "", errors.New("Flutter pub cache is missing")
	}
	return flutterStdBin(target, pin)
}

func (s Store) prepareFlutterStdRuntime(ctx context.Context, c Challenge, progress func(string)) (string, error) {
	pin, err := s.flutterStdArchive()
	if err != nil {
		return "", err
	}
	progress("Setting up Flutter " + FlutterStdVersion + "…")
	bin, err := s.installFlutterStd(ctx, pin)
	if err != nil {
		return "", err
	}
	if ready, err := s.readyFlutterStdRuntime(c); err == nil {
		return ready, nil
	}
	progress("Preparing locked Flutter test packages…")
	target := s.flutterStdPath(pin)
	temp, err := os.MkdirTemp(filepath.Dir(target), ".flutter-pub-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temp)
	for _, name := range []string{"pubspec.yaml", "pubspec.lock"} {
		b, err := os.ReadFile(filepath.Join(c.Dir, "repo", name))
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(temp, name), b, 0644); err != nil {
			return "", err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	for _, args := range [][]string{{"flutter", "config", "--no-analytics"}, {"dart", "--disable-analytics"}, {"flutter", "pub", "get", "--enforce-lockfile"}} {
		cmd := exec.CommandContext(ctx, filepath.Join(bin, args[0]), args[1:]...)
		cmd.Dir = temp
		cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "HOME="+temp,
			"PUB_CACHE="+filepath.Join(target, "pub-cache"), "PUB_HOSTED_URL=https://pub.dev", "FLUTTER_STORAGE_BASE_URL=http://127.0.0.1:9",
			"FLUTTER_SUPPRESS_ANALYTICS=true", "CI=true", "TZ=UTC", "LC_ALL=C.UTF-8")
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("prepare Flutter packages: %w: %s", err, lastLines(out, 8))
		}
	}
	key, err := flutterPubKey(c)
	if err != nil {
		return "", err
	}
	// PUB_HOSTED_URL changes pub's cache namespace even in offline mode. Save
	// the enforced resolution instead: tests compare both manifests verbatim,
	// copy this configuration into their private .dart_tool, then use --no-pub.
	data, err := os.ReadFile(filepath.Join(temp, ".dart_tool", "package_config.json"))
	if err != nil {
		return "", err
	}
	var config map[string]any
	if err := json.Unmarshal(data, &config); err != nil {
		return "", err
	}
	packages, ok := config["packages"].([]any)
	if !ok {
		return "", errors.New("Flutter did not write package configuration")
	}
	base := &url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(temp, ".dart_tool")) + "/"}
	for _, value := range packages {
		pkg, ok := value.(map[string]any)
		if !ok {
			return "", errors.New("invalid Flutter package configuration")
		}
		ref, ok := pkg["rootUri"].(string)
		if !ok {
			return "", errors.New("invalid Flutter package root")
		}
		u, err := url.Parse(ref)
		if err != nil {
			return "", err
		}
		resolved := base.ResolveReference(u)
		if strings.TrimSuffix(resolved.Path, "/") == filepath.ToSlash(temp) {
			pkg["rootUri"] = "../"
		} else {
			pkg["rootUri"] = resolved.String()
		}
	}
	spec, _ := os.ReadFile(filepath.Join(temp, "pubspec.yaml"))
	lock, _ := os.ReadFile(filepath.Join(temp, "pubspec.lock"))
	graph, err := os.ReadFile(filepath.Join(temp, ".dart_tool", "package_graph.json"))
	if err != nil {
		return "", err
	}
	if !json.Valid(graph) {
		return "", errors.New("invalid Flutter package graph")
	}
	data, err = json.Marshal(map[string]any{"pubspec": string(spec), "lock": string(lock), "config": config, "graph": json.RawMessage(graph)})
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(target, key), data, 0644); err != nil {
		return "", err
	}
	return bin, nil
}

func (s Store) installFlutterStd(ctx context.Context, pin flutterStdArchive) (string, error) {
	target := s.flutterStdPath(pin)
	if bin, err := flutterStdBin(target, pin); err == nil {
		return bin, nil
	}
	root := filepath.Dir(target)
	if err := os.MkdirAll(root, 0755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(root, ".flutter-download-*")
	if err != nil {
		return "", err
	}
	archive := f.Name()
	f.Close()
	defer os.Remove(archive)
	if err := s.downloadLimit(ctx, "https://storage.googleapis.com/flutter_infra_release/releases/"+pin.archive, archive, -1, pin.sha256, 3<<30); err != nil {
		return "", fmt.Errorf("download Flutter runtime: %w", err)
	}
	stage, err := os.MkdirTemp(root, ".flutter-extract-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	if err := extractFlutterArchive(ctx, archive, stage, strings.HasSuffix(pin.archive, ".zip")); err != nil {
		return "", fmt.Errorf("extract Flutter runtime: %w", err)
	}
	if _, err := flutterStdBin(stage, pin); err != nil {
		return "", err
	}
	if err := os.Rename(stage, target); err != nil {
		return "", err
	}
	return flutterStdBin(target, pin)
}

// ZIP uses archive/zip. XZ uses the system xz decompressor, then archive/tar.
// Never delegate path creation to unzip/tar: validate every entry and parent.
func extractFlutterArchive(ctx context.Context, archive, destination string, zipped bool) error {
	var total int64
	write := func(name string, mode os.FileMode, size int64, source io.Reader, link string) error {
		rel, err := safeArchivePath(name)
		if err != nil {
			return err
		}
		if rel == "flutter" && mode.IsDir() {
			return nil
		}
		if !strings.HasPrefix(rel, "flutter/") {
			return errors.New("unsafe Flutter archive root")
		}
		rel = strings.TrimPrefix(rel, "flutter/")
		if err := checkParents(destination, rel); err != nil {
			return err
		}
		dst := filepath.Join(destination, filepath.FromSlash(rel))
		switch {
		case mode.IsDir():
			if info, err := os.Lstat(dst); err == nil {
				if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
					return errors.New("unsafe Flutter archive directory")
				}
				return nil
			}
			return os.Mkdir(dst, 0755)
		case mode&os.ModeSymlink != 0:
			if !safeLink(rel, link) {
				return errors.New("unsafe Flutter archive symlink")
			}
			return os.Symlink(link, dst)
		case mode.IsRegular():
			if size < 0 || size > (8<<30)-total {
				return errors.New("Flutter archive exceeds size limit")
			}
			total += size
			f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm())
			if err != nil {
				return err
			}
			_, err = io.CopyN(f, source, size)
			closeErr := f.Close()
			if err != nil {
				return err
			}
			return closeErr
		}
		return errors.New("unsafe Flutter archive entry")
	}
	if zipped {
		z, err := zip.OpenReader(archive)
		if err != nil {
			return err
		}
		defer z.Close()
		for _, file := range z.File {
			r, err := file.Open()
			if err != nil {
				return err
			}
			link := ""
			if file.Mode()&os.ModeSymlink != 0 {
				b, err := io.ReadAll(io.LimitReader(r, 4097))
				r.Close()
				if err != nil || len(b) > 4096 {
					return errors.New("invalid Flutter symlink")
				}
				link = string(b)
			}
			err = write(file.Name, file.Mode(), int64(file.UncompressedSize64), r, link)
			r.Close()
			if err != nil {
				return err
			}
		}
		return nil
	}
	cmd := exec.CommandContext(ctx, "xz", "-dc", archive)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("xz is required to unpack Flutter: %w", err)
	}
	tr := tar.NewReader(pipe)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err == nil {
			mode := h.FileInfo().Mode()
			if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA && h.Typeflag != tar.TypeDir && h.Typeflag != tar.TypeSymlink {
				err = errors.New("unsafe Flutter tar entry")
			} else {
				err = write(h.Name, mode, h.Size, tr, h.Linkname)
			}
		}
		if err != nil {
			pipe.Close()
			_ = cmd.Wait()
			return err
		}
	}
	// tar stops at its end markers before xz necessarily reaches its checksum.
	// Drain bounded tar padding so closing the pipe cannot SIGPIPE a valid xz.
	n, drainErr := io.Copy(io.Discard, io.LimitReader(pipe, (1<<20)+1))
	pipe.Close()
	waitErr := cmd.Wait()
	if drainErr != nil {
		return drainErr
	}
	if n > 1<<20 {
		return errors.New("Flutter tar has excessive trailing data")
	}
	return waitErr
}
