#!/usr/bin/env bash
# The CLI supplies its pinned Go runtime first on PATH. No third-party tools.
set -euo pipefail
ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
if [[ $# != 2 || ( "$1" != public && "$1" != grade ) ]]; then
  echo "Usage: $0 <public|grade> <workspace>" >&2
  exit 2
fi
trap 'echo "Environment error: Go test setup failed." >&2; exit 2' ERR
export GOTOOLCHAIN=local GOFLAGS= GOPROXY=off GOSUMDB=off GO111MODULE=on CGO_ENABLED=0 TZ=UTC LC_ALL=C.UTF-8
# Ignore user Go configuration and workspace/toolchain overrides as well.
export GOENV=off GOWORK=off GOEXPERIMENT= GODEBUG=
unset GOROOT GOOS GOARCH
if ! version=$(go version 2>/dev/null) || [[ "$version" != "go version go1.27.3 "* ]]; then
  echo "Environment error: Go 1.27.3 is required. Run puddle challenge setup first." >&2
  exit 2
fi
suite="$ROOT_DIR/tests/public"
if [[ "$1" == grade ]]; then suite="$ROOT_DIR/secret/tests/grade"; fi
if [[ ! -d "$2/src" || ! -d "$suite" ]]; then
  echo "Environment error: workspace or test directory is missing." >&2
  exit 2
fi
temp=$(mktemp -d)
trap 'rm -rf "$temp"' EXIT
export GOCACHE="$temp/cache" GOPATH="$temp/gopath" GOTMPDIR="$temp/build"
mkdir -p "$GOCACHE" "$GOPATH" "$GOTMPDIR" "$temp/repo"
# A base image can supply a warmed cache. Every run gets a private writable copy.
warm=$(go env GOROOT)/pkg/puddle-cache
if [[ -d "$warm" ]]; then cp -R "$warm/." "$GOCACHE/"; fi
cp -R "$2/." "$temp/repo/"
# Delete submitted tests, including TestMain and init, anywhere in the workspace.
find "$temp/repo" -name '*_test.go' -exec rm -f {} +
for file in "$suite"/*_test.go; do
  if [[ -f "$file" ]]; then cp "$file" "$temp/repo/src/"; fi
done
# Embedded stdlib converter keeps the fixed public bundle allowlist unchanged.
cat > "$temp/report.go" <<'GO'
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

type assertion struct {
	FullName string `json:"fullName"`
	Status string `json:"status"`
	FailureMessages []string `json:"failureMessages"`
}

func main() {
	mode, events, diagnostics, exit, output := os.Args[1], os.Args[2], os.Args[3], os.Args[4], os.Args[5]
	f, err := os.Open(events)
	if err != nil { fmt.Fprintln(os.Stderr, "Environment error:", err); os.Exit(2) }
	defer f.Close()
	rows := map[string]*assertion{}
	logs := map[string]string{}
	buildLog := ""
	broken := false
	decoder := json.NewDecoder(f)
	for {
		var event struct { Action, Package, Test, Output string }
		err := decoder.Decode(&event)
		if err == io.EOF { break }
		if err != nil { broken = true; break }
		key := event.Package + "/" + event.Test
		if (event.Action == "build-output" || (event.Action == "output" && event.Test == "")) && len(buildLog) < 2000 {
			buildLog += event.Output
			if len(buildLog) > 2000 { buildLog = buildLog[:2000] }
		}
		if event.Action == "output" && len(logs[key]) < 2000 {
			logs[key] += event.Output
			if len(logs[key]) > 2000 { logs[key] = logs[key][:2000] }
		}
		if event.Test == "" { continue }
		if rows[key] == nil { rows[key] = &assertion{key, "failed", []string{}} }
		if event.Action == "pass" { rows[key].Status = "passed" }
	}
	keys := make([]string, 0, len(rows))
	for key := range rows { keys = append(keys, key) }
	sort.Strings(keys)
	results := []assertion{}
	passed := 0
	for _, key := range keys {
		row := rows[key]
		if row.Status == "passed" { passed++ } else {
			message := strings.TrimSpace(logs[key])
			if message == "" { message = "Test did not pass (failed, skipped, or incomplete)" }
			row.FailureMessages = []string{message}
		}
		results = append(results, *row)
	}
	// Build failures, TestMain exits, and empty suites must never pass vacuously.
	if len(results) == 0 || broken || (exit != "0" && passed == len(results)) {
		message := "No tests discovered or go test failed"
		if buildLog != "" { message += ": " + strings.TrimSpace(buildLog) }
		if data, err := os.ReadFile(diagnostics); err == nil && len(data) > 0 {
			if len(data) > 2000 { data = data[:2000] }
			message += ": " + string(data)
		}
		results = append(results, assertion{"go test", "failed", []string{message}})
	}
	total := len(results)
	report := map[string]any{
		"numTotalTests": total, "numPassedTests": passed,
		"numFailedTests": total-passed, "numPendingTests": 0,
		"success": passed == total,
		"testResults": []any{map[string]any{"name": mode, "assertionResults": results}},
	}
	destination := os.Stdout
	if output != "-" {
		destination, err = os.Create(output)
		if err != nil { fmt.Fprintln(os.Stderr, "Environment error:", err); os.Exit(2) }
	}
	if err := json.NewEncoder(destination).Encode(report); err != nil {
		fmt.Fprintln(os.Stderr, "Environment error:", err); os.Exit(2)
	}
	if err := destination.Close(); err != nil { fmt.Fprintln(os.Stderr, "Environment error:", err); os.Exit(2) }
	if passed != total { os.Exit(1) }
}
GO
if ! go build -o "$temp/report" "$temp/report.go"; then
  echo "Environment error: cannot build the Go test reporter." >&2
  exit 2
fi
status=0
(cd "$temp/repo" && go test -json -count=1 -timeout=10s ./src) >"$temp/events.json" 2>"$temp/build.log" || status=$?
sed -n '1,200p' "$temp/build.log" | cut -b 1-500 >&2
trap - ERR
"$temp/report" "$1" "$temp/events.json" "$temp/build.log" "$status" "${VITEST_JSON_OUTPUT:--}"
