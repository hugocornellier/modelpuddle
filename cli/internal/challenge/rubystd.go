package challenge

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const (
	RubyStdVersion      = "4.0.9"
	RubyMinitestVersion = "6.0.0"
	// Ruby 4.0.9 (ruby-4.0.9.tar.gz dated 2026-10-23) is the newest stable release at
	// least two weeks old on 2026-12-12; 4.1 is still a preview. SHA-256 source:
	// https://cache.ruby-lang.org/pub/ruby/index.txt (2026-12-12). The checksum is
	// compiled in, never downloaded alongside the archive. minitest 6.0.0 ships
	// inside the tarball as a bundled gem, so nothing else is fetched.
	rubyStdURL    = "https://cache.ruby-lang.org/pub/ruby/4.0/ruby-4.0.9.tar.gz"
	rubyStdSHA256 = "c35350682ff050b79702d57ade4516e7336063f510155d19fb2fb5b3f3909511"
	// The source tree unpacks to about 150 MiB; the build stays inside the setup folder.
	rubyStdExtractLimit = 1 << 30
)

// No official prebuilt, relocatable Ruby exists for macOS or Linux, so the CLI builds
// the checksummed release source once with the machine's C compiler and make (the
// same toolchain C challenges check) into Store.Home/runtimes.
func (s Store) rubyStdPlatform() (string, error) {
	osName, arch := s.OS, s.Arch
	if osName == "" {
		osName = runtime.GOOS
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	switch osName + "/" + arch {
	case "darwin/arm64", "darwin/amd64", "linux/amd64", "linux/arm64":
		return osName + "-" + arch, nil
	}
	return "", fmt.Errorf("Ruby %s runtime is not available for %s/%s", RubyStdVersion, osName, arch)
}

func (s Store) rubyStdPath(platform string) string {
	return filepath.Join(s.Home, "runtimes", "ruby-"+RubyStdVersion+"-"+platform)
}

func rubyStdBin(target string) (string, error) {
	bin := filepath.Join(target, "bin")
	if !executable(filepath.Join(bin, "ruby")) {
		return "", errors.New("installed Ruby runtime lacks an executable bin/ruby")
	}
	spec := filepath.Join(target, "lib", "ruby", "gems", "4.0.0", "specifications", "minitest-"+RubyMinitestVersion+".gemspec")
	if info, err := os.Stat(spec); err != nil || !info.Mode().IsRegular() {
		return "", errors.New("installed Ruby runtime lacks minitest " + RubyMinitestVersion)
	}
	return bin, nil
}

func (s Store) readyRubyStdRuntime(_ Challenge) (string, error) {
	platform, err := s.rubyStdPlatform()
	if err != nil {
		return "", err
	}
	return rubyStdBin(s.rubyStdPath(platform))
}

func (s Store) prepareRubyStdRuntime(ctx context.Context, _ Challenge, progress func(string)) (string, error) {
	platform, err := s.rubyStdPlatform()
	if err != nil {
		return "", err
	}
	target := s.rubyStdPath(platform)
	if bin, err := rubyStdBin(target); err == nil {
		return bin, nil
	}
	progress("Setting up Ruby " + RubyStdVersion + " (built from source once; this takes a few minutes)…")
	return s.installRubyStd(ctx, target, rubyStdSHA256)
}

// expectedSHA is always rubyStdSHA256 outside tests.
func (s Store) installRubyStd(ctx context.Context, target, expectedSHA string) (string, error) {
	build := s.BuildRuby
	if build == nil {
		if _, err := s.ensureCToolchain(ctx); err != nil {
			return "", fmt.Errorf("building Ruby needs the C toolchain: %w", err)
		}
		build = buildRuby
	}
	root := filepath.Dir(target)
	if err := os.MkdirAll(root, 0755); err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(root, ".ruby-setup-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	archive := filepath.Join(work, "ruby-"+RubyStdVersion+".tar.gz")
	if err := os.WriteFile(archive, nil, 0600); err != nil {
		return "", err
	}
	if err := s.download(ctx, rubyStdURL, archive, -1, expectedSHA); err != nil {
		return "", fmt.Errorf("download Ruby source: %w", err)
	}
	source := filepath.Join(work, "source")
	if err := os.Mkdir(source, 0755); err != nil {
		return "", err
	}
	if err := extractArchive(archive, source, rubyStdExtractLimit, "ruby-"+RubyStdVersion, false); err != nil {
		return "", fmt.Errorf("extract Ruby source: %w", err)
	}
	if err := restoreSourceTimes(archive, source, "ruby-"+RubyStdVersion); err != nil {
		return "", fmt.Errorf("extract Ruby source: %w", err)
	}
	_ = os.Remove(archive)
	prefix := filepath.Join(work, "ruby")
	if err := build(ctx, source, prefix); err != nil {
		return "", err
	}
	if _, err := rubyStdBin(prefix); err != nil {
		return "", err
	}
	// --enable-load-relative makes the install relocatable: prove it after the move.
	check := `print RUBY_VERSION; gem "minitest", "= ` + RubyMinitestVersion + `"; require "minitest"; require "json"`
	if err := os.Rename(prefix, target); err != nil {
		return "", err
	}
	out, err := toolOutput(ctx, filepath.Join(target, "bin", "ruby"), "-e", check)
	if err != nil || out != RubyStdVersion {
		_ = os.RemoveAll(target)
		return "", fmt.Errorf("the built Ruby runtime does not work: %s", lastLines([]byte(out), 4))
	}
	return rubyStdBin(target)
}

// buildRuby configures, builds and installs the Ruby source tree into prefix.
func buildRuby(ctx context.Context, source, prefix string) error {
	jobs := runtime.GOMAXPROCS(0)
	if jobs > 8 {
		jobs = 8
	}
	env := []string{}
	for _, item := range os.Environ() {
		name, _, _ := strings.Cut(item, "=")
		switch name {
		case "RUBYOPT", "RUBYLIB", "GEM_HOME", "GEM_PATH", "BUNDLE_GEMFILE", "CFLAGS", "CPPFLAGS", "LDFLAGS", "LIBS", "CC", "CPP",
			"MAKEFLAGS", "MFLAGS", "GNUMAKEFLAGS", "DESTDIR", "PKG_CONFIG_PATH":
			continue
		}
		env = append(env, item)
	}
	env = append(env, "LC_ALL=C", "TZ=UTC")
	for _, step := range [][]string{
		{"./configure", "--prefix=" + prefix, "--disable-install-doc", "--enable-load-relative", "--without-baseruby", "--disable-yjit", "--disable-zjit"},
		{"make", "-j" + strconv.Itoa(jobs)},
		{"make", "install"},
	} {
		var out bytes.Buffer
		cmd := exec.CommandContext(ctx, step[0], step[1:]...)
		cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = source, env, &out, &out
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("building Ruby %s failed at `%s`: %s", RubyStdVersion, strings.Join(step, " "), lastLines(out.Bytes(), 8))
		}
	}
	return nil
}

// restoreSourceTimes gives the extracted regular files their archived modification
// times. The release tarball ships generated sources (id.h, miniprelude.c, parse.c)
// that make would otherwise treat as stale and regenerate, which needs a host Ruby.
func restoreSourceTimes(archivePath, destination, stripRoot string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		// extractArchive already accepted every name; skip anything it would not place.
		rel, err := safeArchivePath(hdr.Name)
		if err != nil || !strings.HasPrefix(rel, stripRoot+"/") {
			continue
		}
		path := filepath.Join(destination, filepath.FromSlash(strings.TrimPrefix(rel, stripRoot+"/")))
		if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
			continue
		}
		if err := os.Chtimes(path, hdr.ModTime, hdr.ModTime); err != nil {
			return err
		}
	}
}
