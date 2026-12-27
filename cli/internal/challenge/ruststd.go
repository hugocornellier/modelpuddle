package challenge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	RustStdVersion = "1.100.1"
	rustStdDate    = "2026-11-27"
)

type rustStdArchive struct {
	triple string
	// SHA-256 of the rustc, cargo and rust-std component tarballs, in that order.
	rustc, cargo, std string
}

// Rust 1.100.1 (rustc "1.100.1 (20ddd0171 2026-11-25)", channel date 2026-11-27) is
// the newest stable release at least two weeks old on 2026-12-12. Tarball SHA-256 source:
// https://static.rust-lang.org/dist/channel-rust-1.100.1.toml, whose own SHA-256
// 5b7037aed7436905b9c8ebc5af92554df9e045408a294a8f08f216ff7687d273 matched
// channel-rust-1.100.1.toml.sha256 (2026-12-12). Checksums are compiled in, never
// downloaded alongside a runtime archive. Only rustc, cargo and the standard library
// are installed: no rustup, no crates, no registry index.
func (s Store) rustStdArchive() (rustStdArchive, error) {
	osName, arch := s.OS, s.Arch
	if osName == "" {
		osName = runtime.GOOS
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	switch osName + "/" + arch {
	case "darwin/arm64":
		return rustStdArchive{"aarch64-apple-darwin",
			"587b18cf659f0e559485c4cf37eae773bba70b416b6cb9d5a5ce54dcd128fd20",
			"38746e6966b59952ef65d26ecf0a43739674c0f66e9864b0c326259c9ddbb4b7",
			"ef8d90d82e0b10592f1408c5626be69db3b2f84d08cd2ad972d86393eb63df99"}, nil
	case "darwin/amd64":
		return rustStdArchive{"x86_64-apple-darwin",
			"22deb5e9172f6760d08f13ecb38e845dd37a4aaaccb4818c22b5a2ea795609d0",
			"5ac3d039762ac3cddde7a672f5627af8b2208f14a8076c70cc71e0c41dc01f46",
			"fc1eb9cee40d8bd0a1752330f23ac6e57c250e9cedc6345b52eba0da3a655eac"}, nil
	case "linux/amd64":
		return rustStdArchive{"x86_64-unknown-linux-gnu",
			"11c38d8d8e935a7ad871227d51053eb7f8d0a9e3c998b6f500d7ad35eb4120d9",
			"965d154ea193f8f446482b627bf636690923ea05acebc95a54ffc9545065ed96",
			"ceaa1fd4662ec04a1d3008f3d4bfe9f781773ae6e25eedb3419b348a72a9db40"}, nil
	case "linux/arm64":
		return rustStdArchive{"aarch64-unknown-linux-gnu",
			"c7d99abaedc213b0d0f2671d1fab706547e54f88f1682d62d777f2cca80fd751",
			"f5093f119f1390caea4acbc7d97476e53b88f959964ebfe57718773c7ed693b7",
			"49d26d5591cb129588397dfb4fd3156206a9f5ab8323bb189533536f0fc88ba0"}, nil
	}
	return rustStdArchive{}, fmt.Errorf("Rust %s runtime is not available for %s/%s", RustStdVersion, osName, arch)
}

func (s Store) rustStdPath(pin rustStdArchive) string {
	return filepath.Join(s.Home, "runtimes", "rust-"+RustStdVersion+"-"+pin.triple)
}

func rustStdBin(target string) (string, error) {
	bin := filepath.Join(target, "bin")
	for _, name := range []string{"rustc", "cargo"} {
		if !executable(filepath.Join(bin, name)) {
			return "", fmt.Errorf("installed Rust runtime lacks an executable bin/%s", name)
		}
	}
	return bin, nil
}

func (s Store) readyRustStdRuntime(_ Challenge) (string, error) {
	pin, err := s.rustStdArchive()
	if err != nil {
		return "", err
	}
	return rustStdBin(s.rustStdPath(pin))
}

func (s Store) prepareRustStdRuntime(ctx context.Context, _ Challenge, progress func(string)) (string, error) {
	pin, err := s.rustStdArchive()
	if err != nil {
		return "", err
	}
	// rustc links test binaries with the system C compiler driver.
	if _, err := exec.LookPath("cc"); err != nil {
		return "", errors.New("Rust challenges need a C compiler as the linker: " + cToolchainHint)
	}
	progress("Setting up Rust " + RustStdVersion + "…")
	return s.installRustStd(ctx, pin)
}

// The largest component (rustc for Linux x86_64) is 137 MiB, above the shared
// 128 MiB runtime default; installed, the toolchain is under 1 GiB.
const (
	rustStdDownloadLimit = 512 << 20
	rustStdExtractLimit  = 2 << 30
)

func (s Store) installRustStd(ctx context.Context, pin rustStdArchive) (string, error) {
	target := s.rustStdPath(pin)
	if bin, err := rustStdBin(target); err == nil {
		return bin, nil
	}
	root := filepath.Dir(target)
	if err := os.MkdirAll(root, 0755); err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(root, ".rust-setup-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	stage := filepath.Join(work, "toolchain")
	if err := os.Mkdir(stage, 0755); err != nil {
		return "", err
	}
	for _, component := range []struct{ name, sha, inner string }{
		{"rustc", pin.rustc, "rustc"},
		{"cargo", pin.cargo, "cargo"},
		{"rust-std", pin.std, "rust-std-" + pin.triple},
	} {
		name := component.name + "-" + RustStdVersion + "-" + pin.triple
		archive := filepath.Join(work, name+".tar.gz")
		if err := os.WriteFile(archive, nil, 0600); err != nil {
			return "", err
		}
		url := "https://static.rust-lang.org/dist/" + rustStdDate + "/" + name + ".tar.gz"
		if err := s.downloadLimit(ctx, url, archive, -1, component.sha, rustStdDownloadLimit); err != nil {
			return "", fmt.Errorf("download Rust %s: %w", component.name, err)
		}
		extracted := filepath.Join(work, component.name)
		if err := os.Mkdir(extracted, 0755); err != nil {
			return "", err
		}
		if err := extractArchive(archive, extracted, rustStdExtractLimit, name, false); err != nil {
			return "", fmt.Errorf("extract Rust %s: %w", component.name, err)
		}
		_ = os.Remove(archive)
		// Each tarball holds its component tree under one directory, as install.sh reads it.
		if err := mergeTree(filepath.Join(extracted, component.inner), stage); err != nil {
			return "", fmt.Errorf("install Rust %s: %w", component.name, err)
		}
	}
	bin, err := rustStdBin(stage)
	if err != nil {
		return "", err
	}
	for _, tool := range []string{"rustc", "cargo"} {
		out, err := toolOutput(ctx, filepath.Join(bin, tool), "--version")
		if err != nil || !strings.HasPrefix(out, tool+" "+RustStdVersion+" (") {
			return "", fmt.Errorf("the Rust runtime's %s does not run: %s", tool, lastLines([]byte(out), 3))
		}
	}
	if err := os.Rename(stage, target); err != nil {
		return "", err
	}
	return rustStdBin(target)
}

// mergeTree moves the regular files under src into dst, creating directories and
// refusing to overwrite a file another component already installed. Component
// metadata (manifest.in) stays behind.
func mergeTree(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil || !info.IsDir() {
		return errors.New("component directory missing from archive")
	}
	return filepath.WalkDir(src, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if rel == "manifest.in" {
			return nil
		}
		out := filepath.Join(dst, rel)
		if entry.IsDir() {
			if err := os.Mkdir(out, 0755); err != nil && !os.IsExist(err) {
				return err
			}
			if info, err := os.Lstat(out); err != nil || !info.IsDir() {
				return errors.New("component directory collides with a file")
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return errors.New("unexpected entry in component")
		}
		if _, err := os.Lstat(out); err == nil {
			return fmt.Errorf("two components install %s", filepath.ToSlash(rel))
		}
		return os.Rename(path, out)
	})
}
