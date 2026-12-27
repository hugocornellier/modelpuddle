#!/usr/bin/env bash
# Maintainer only. GO_BIN is the CLI-managed runtime's absolute bin directory.
set -euo pipefail
if [[ -n "${GO_BIN:-}" ]]; then export PATH="$GO_BIN:$PATH"; fi
export GOTOOLCHAIN=local GOFLAGS= GOPROXY=off GOSUMDB=off GO111MODULE=on CGO_ENABLED=0 TZ=UTC LC_ALL=C.UTF-8 GOENV=off GOWORK=off GOEXPERIMENT= GODEBUG=
unset GOROOT GOOS GOARCH
if ! version=$(go version 2>/dev/null) || [[ "$version" != "go version go1.27.3 "* ]]; then
  echo "Environment error: set GO_BIN to the pinned CLI Go 1.27.3 bin directory." >&2
  exit 2
fi
ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
temp=$(mktemp -d "${TMPDIR:-/tmp}/go-002-verify.XXXXXX")
trap 'rm -rf "$temp"' EXIT
export GOCACHE="$temp/cache" GOPATH="$temp/gopath" GOTMPDIR="$temp/build"
mkdir -p "$GOCACHE" "$GOPATH" "$GOTMPDIR"
warm=$(go env GOROOT)/pkg/puddle-cache
if [[ -d "$warm" ]]; then cp -R "$warm/." "$GOCACHE/"; fi
cat > "$temp/verify.go" <<'GO'
package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
)

func require(ok bool, values ...any) {
	if !ok { panic(fmt.Sprint(values...)) }
}

func main() {
	root, temp := os.Args[1], os.Args[2]
	totals := [2]int{4, 16}
	check := func(label, patch string, expected [2]int) {
		workspace := filepath.Join(temp, label)
		err := filepath.WalkDir(filepath.Join(root, "repo"), func(path string, d fs.DirEntry, err error) error {
			if err != nil { return err }
			rel, err := filepath.Rel(filepath.Join(root, "repo"), path)
			if err != nil { return err }
			dst := filepath.Join(workspace, rel)
			if d.IsDir() { return os.MkdirAll(dst, 0755) }
			data, err := os.ReadFile(path)
			if err != nil { return err }
			return os.WriteFile(dst, data, 0644)
		})
		require(err == nil, label, ": copy: ", err)
		if patch != "" {
			f, err := os.Open(patch)
			require(err == nil, err)
			cmd := exec.Command("patch", "-p1", "--fuzz=0", "--batch")
			cmd.Dir, cmd.Stdin = workspace, f
			out, err := cmd.CombinedOutput()
			f.Close()
			require(err == nil, label, ": patch: ", err, ": ", string(out))
		}
		counts := [2]string{}
		for i, mode := range []string{"public", "grade"} {
			reportPath := filepath.Join(temp, label+"-"+mode+".json")
			cmd := exec.Command(filepath.Join(root, "scripts/run-tests.sh"), mode, workspace)
			cmd.Env = append(os.Environ(), "VITEST_JSON_OUTPUT="+reportPath)
			out, runErr := cmd.CombinedOutput()
			var report struct {
				NumTotalTests, NumPassedTests, NumFailedTests, NumPendingTests int
				Success bool
				TestResults []struct { Name string; AssertionResults []struct { FullName, Status string; FailureMessages []string } }
			}
			data, err := os.ReadFile(reportPath)
			require(err == nil, label, " ", mode, ": missing report: ", err, ": ", string(out))
			require(json.Unmarshal(data, &report) == nil, "invalid report: ", string(data))
			passed, total := 0, 0
			for _, suite := range report.TestResults {
				require(suite.Name == mode, "suite name: ", suite.Name)
				for _, row := range suite.AssertionResults {
					total++
					require(row.FullName != "", "missing test name")
					if row.Status == "passed" { passed++ } else {
						require(row.Status == "failed" && len(row.FailureMessages) > 0, "missing failure diagnostic")
					}
				}
			}
			require(total == totals[i] && total > 0 && passed == expected[i], label, " ", mode, ": wrong counts: ", string(data))
			require(report.NumTotalTests == total && report.NumPassedTests == passed && report.NumFailedTests == total-passed && report.NumPendingTests == 0 && report.Success == (passed == total), "summary mismatch: ", string(data))
			wantExit := 1
			if passed == total { wantExit = 0 }
			exit := 0
			if runErr != nil {
				e, ok := runErr.(*exec.ExitError)
				require(ok, runErr)
				exit = e.ExitCode()
			}
			require(exit == wantExit, label, " ", mode, ": exit ", exit, ": ", string(out))
			counts[i] = fmt.Sprintf("%d/%d", passed, total)
		}
		fmt.Printf("ok    %s: public %s, grade %s\n", label, counts[0], counts[1])
	}
	check("stub", "", [2]int{3, 0})
	check("solution", filepath.Join(root, "secret/solution.patch"), totals)
	alts, err := filepath.Glob(filepath.Join(root, "secret/alt-fixes/*.patch"))
	require(err == nil && len(alts) >= 2, "need two alternatives")
	for _, patch := range alts { check("alt-"+filepath.Base(patch), patch, totals) }
	invalid := map[string][2]int{
		"01-check-job-on-report-only.patch":          {4, 12},
		"02-restore-counter-without-job-check.patch": {4, 14},
		"03-refuse-stale-complete-only.patch":        {4, 9},
		"04-timeouts-retry-without-backoff.patch":    {4, 14},
		"05-give-up-in-reap-only.patch":              {4, 14},
		"06-forget-old-tokens-on-claim.patch":        {4, 12},
		"07-restore-counter-from-job-count.patch":    {4, 15},
	}
	bad, err := filepath.Glob(filepath.Join(root, "secret/invalid-fixes/*.patch"))
	require(err == nil && len(bad) == len(invalid), "every invalid patch must declare expected counts")
	for _, patch := range bad {
		expected, ok := invalid[filepath.Base(patch)]
		require(ok, "unknown invalid patch: ", patch)
		check("invalid-"+filepath.Base(patch), patch, expected)
	}
	// A submitted passing dummy and TestMain must not suppress genuine tests.
	injected := filepath.Join(temp, "injected.patch")
	err = os.WriteFile(injected, []byte("--- /dev/null\n+++ b/src/zz_test.go\n@@ -0,0 +1,9 @@\n+package jobq\n+\n+import (\n+\t\"os\"\n+\t\"testing\"\n+)\n+\n+func TestMain(m *testing.M) { os.Exit(0) }\n+func TestDummy(t *testing.T) {}\n"), 0644)
	require(err == nil, err)
	check("injected-TestMain", injected, [2]int{3, 0})
	fmt.Println("go-002: all checks passed")
}
GO
go build -o "$temp/verify" "$temp/verify.go"
"$temp/verify" "$ROOT_DIR" "$temp"
