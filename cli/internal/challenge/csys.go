package challenge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// C challenges use the machine's own C compiler and make, checked here, instead of a
// downloaded toolchain: there is no official, checksummed, relocatable gcc or clang
// release for macOS arm64, a Mac's compiler is the Xcode Command Line Tools one (also
// the system linker that Rust and the Ruby build need), and grading always runs in the
// pinned gcc 12 image. The minimums cover C11 and POSIX 2008: clang 14 (Xcode 14,
// 2022) or gcc 10 (2020), and GNU Make 3.81 (the version macOS ships).
const (
	CMinClang = 14
	CMinGCC   = 10
)

var (
	cTools          = []string{"cc", "make", "nm", "ar"}
	cClangVersion   = regexp.MustCompile(`clang version (\d+)\.`)
	cGCCDumpVersion = regexp.MustCompile(`^(\d+)(\.|$)`)
	cMakeVersion    = regexp.MustCompile(`^GNU Make (\d+)\.(\d+)`)
)

const cToolchainHint = "on a Mac run `xcode-select --install`; on Linux install gcc (or clang) and make, e.g. `sudo apt install build-essential`"

func (s Store) cToolchainPath() string { return filepath.Join(s.Home, "runtimes", "c-toolchain") }

// The managed bin holds one small shim per tool, each exec'ing the absolute path
// that passed the checks, so PATH order elsewhere cannot swap the compiler.
func cShim(target string) []byte {
	return []byte("#!/bin/sh\nexec '" + strings.ReplaceAll(target, "'", `'\''`) + "' \"$@\"\n")
}

func cShimTarget(body []byte) (string, bool) {
	text := string(body)
	if !strings.HasPrefix(text, "#!/bin/sh\nexec '") || !strings.HasSuffix(text, "' \"$@\"\n") {
		return "", false
	}
	quoted := strings.TrimSuffix(strings.TrimPrefix(text, "#!/bin/sh\nexec '"), "' \"$@\"\n")
	return strings.ReplaceAll(quoted, `'\''`, "'"), true
}

func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0
}

func (s Store) readyCRuntime(_ Challenge) (string, error) {
	bin := filepath.Join(s.cToolchainPath(), "bin")
	for _, tool := range cTools {
		shim := filepath.Join(bin, tool)
		body, err := os.ReadFile(shim)
		if err != nil || !executable(shim) {
			return "", errors.New("the checked C toolchain is not set up")
		}
		target, ok := cShimTarget(body)
		if !ok || !executable(target) {
			return "", fmt.Errorf("the checked C toolchain's %s is missing", tool)
		}
	}
	return bin, nil
}

func (s Store) prepareCRuntime(ctx context.Context, _ Challenge, progress func(string)) (string, error) {
	progress("Checking the C toolchain (cc, make)…")
	return s.ensureCToolchain(ctx)
}

func toolOutput(ctx context.Context, path string, args ...string) (string, error) {
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

// checkCCompiler accepts clang >= 14 or gcc >= 10 and proves the compiler builds
// and runs a C11 program with POSIX headers.
func checkCCompiler(ctx context.Context, cc string) error {
	version, err := toolOutput(ctx, cc, "--version")
	if err != nil {
		return fmt.Errorf("the C compiler (%s) does not run: %s; %s", cc, lastLines([]byte(version), 3), cToolchainHint)
	}
	if m := cClangVersion.FindStringSubmatch(version); m != nil {
		if major, _ := strconv.Atoi(m[1]); major < CMinClang {
			return fmt.Errorf("C challenges need clang %d or newer, found %q; %s", CMinClang, firstLine(version), cToolchainHint)
		}
	} else {
		dump, err := toolOutput(ctx, cc, "-dumpversion")
		m := cGCCDumpVersion.FindStringSubmatch(dump)
		if err != nil || m == nil {
			return fmt.Errorf("cannot tell the C compiler's version from %q; %s", firstLine(version), cToolchainHint)
		}
		if major, _ := strconv.Atoi(m[1]); major < CMinGCC {
			return fmt.Errorf("C challenges need gcc %d or newer, found %s; %s", CMinGCC, dump, cToolchainHint)
		}
	}
	dir, err := os.MkdirTemp("", "puddle-cc-check-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, "check.c")
	program := "#define _POSIX_C_SOURCE 200809L\n#include <assert.h>\n#include <stdio.h>\n#include <string.h>\n#include <unistd.h>\n#include <sys/wait.h>\nint main(void) { assert(strlen(\"ok\") == 2); return getpid() > 0 ? 0 : 1; }\n"
	if err := os.WriteFile(source, []byte(program), 0644); err != nil {
		return err
	}
	if out, err := toolOutput(ctx, cc, "-std=c11", "-o", filepath.Join(dir, "check"), source); err != nil {
		return fmt.Errorf("the C compiler cannot build a test program: %s; %s", lastLines([]byte(out), 4), cToolchainHint)
	}
	if out, err := toolOutput(ctx, filepath.Join(dir, "check")); err != nil {
		return fmt.Errorf("a compiled test program does not run: %s", lastLines([]byte(out), 4))
	}
	return nil
}

func checkMake(ctx context.Context, path string) error {
	version, err := toolOutput(ctx, path, "--version")
	m := cMakeVersion.FindStringSubmatch(version)
	if err != nil || m == nil {
		return fmt.Errorf("C challenges need GNU Make, found %q; %s", firstLine(version), cToolchainHint)
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	if major < 3 || major == 3 && minor < 81 {
		return fmt.Errorf("C challenges need GNU Make 3.81 or newer, found %s.%s; %s", m[1], m[2], cToolchainHint)
	}
	return nil
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}

func (s Store) ensureCToolchain(ctx context.Context) (string, error) {
	paths := map[string]string{}
	for _, tool := range cTools {
		path, err := exec.LookPath(tool)
		if err == nil {
			path, err = filepath.Abs(path)
		}
		if err != nil {
			return "", fmt.Errorf("C challenges need %s: %s", tool, cToolchainHint)
		}
		paths[tool] = path
	}
	if err := checkCCompiler(ctx, paths["cc"]); err != nil {
		return "", err
	}
	if err := checkMake(ctx, paths["make"]); err != nil {
		return "", err
	}
	target := s.cToolchainPath()
	if bin, err := s.readyCRuntime(Challenge{}); err == nil {
		same := true
		for _, tool := range cTools {
			body, _ := os.ReadFile(filepath.Join(bin, tool))
			if got, _ := cShimTarget(body); got != paths[tool] {
				same = false
			}
		}
		if same {
			return bin, nil
		}
	}
	root := filepath.Dir(target)
	if err := os.MkdirAll(root, 0755); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(root, ".c-toolchain-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	if err := os.Mkdir(filepath.Join(stage, "bin"), 0755); err != nil {
		return "", err
	}
	for _, tool := range cTools {
		if err := os.WriteFile(filepath.Join(stage, "bin", tool), cShim(paths[tool]), 0755); err != nil {
			return "", err
		}
	}
	// The shims are tiny and regenerated whenever the machine's tools move.
	if err := os.RemoveAll(target); err != nil {
		return "", err
	}
	if err := os.Rename(stage, target); err != nil {
		return "", err
	}
	return s.readyCRuntime(Challenge{})
}
