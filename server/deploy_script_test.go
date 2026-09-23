package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGraderSelftestPassesInstalledServiceProperties(t *testing.T) {
	unitDir := filepath.Join(t.TempDir(), "units")
	if e := os.Mkdir(unitDir, 0700); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"modelpuddle.service", "modelpuddle-grader.service"} {
		body, e := os.ReadFile(filepath.Join("deploy", name))
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(unitDir, name), body, 0600); e != nil {
			t.Fatal(e)
		}
	}
	body, e := os.ReadFile("deploy/grader-selftest.sh")
	if e != nil {
		t.Fatal(e)
	}
	scriptDir := t.TempDir()
	scriptPath := filepath.Join(scriptDir, "selftest.sh")
	if e = os.WriteFile(scriptPath, body, 0700); e != nil {
		t.Fatal(e)
	}
	shared, e := os.ReadFile("deploy/unit-run.sh")
	if e != nil {
		t.Fatal(e)
	}
	shared = []byte(strings.ReplaceAll(string(shared), "/etc/systemd/system/", unitDir+"/"))
	if e = os.WriteFile(filepath.Join(scriptDir, "unit-run.sh"), shared, 0600); e != nil {
		t.Fatal(e)
	}
	fakeDir := t.TempDir()
	if e = os.WriteFile(filepath.Join(fakeDir, "id"), []byte("#!/bin/sh\n[ \"$1\" = -u ] && echo 0\n"), 0700); e != nil {
		t.Fatal(e)
	}
	const fakeSystemd = `#!/bin/sh
printf 'BEGIN\n' >> "$CALL_LOG"
for argument do printf '%s\n' "$argument" >> "$CALL_LOG"; done
printf 'END\n' >> "$CALL_LOG"
`
	if e = os.WriteFile(filepath.Join(fakeDir, "systemd-run"), []byte(fakeSystemd), 0700); e != nil {
		t.Fatal(e)
	}
	callLog := filepath.Join(t.TempDir(), "calls")
	cmd := exec.Command("sh", scriptPath, "/var/lib/modelpuddle/import/abc-001")
	cmd.Env = append(os.Environ(), "PATH="+fakeDir+string(os.PathListSeparator)+os.Getenv("PATH"), "CALL_LOG="+callLog)
	if output, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("self-test script: %v: %s", e, output)
	}
	logged, e := os.ReadFile(callLog)
	if e != nil {
		t.Fatal(e)
	}
	blocks := strings.Split(strings.TrimSpace(string(logged)), "BEGIN\n")
	var calls [][]string
	for _, block := range blocks {
		if block == "" {
			continue
		}
		calls = append(calls, strings.Split(strings.TrimSuffix(block, "END\n"), "\n"))
	}
	if len(calls) != 5 {
		t.Fatalf("expected five sandboxed actions, got %d: %s", len(calls), logged)
	}
	wantUnits := []string{"modelpuddle.service", "modelpuddle-grader.service", "modelpuddle-grader.service", "modelpuddle.service", "modelpuddle-grader.service"}
	for i, args := range calls {
		if len(args) < 8 || strings.Join(args[:4], " ") != "--wait --pipe --quiet --collect" {
			t.Fatalf("action %d lacks systemd-run flags: %v", i, args)
		}
		unitBytes, e := os.ReadFile(filepath.Join(unitDir, wantUnits[i]))
		if e != nil {
			t.Fatal(e)
		}
		var want []string
		inService := false
		for _, line := range strings.Split(string(unitBytes), "\n") {
			if line == "[Service]" {
				inService = true
				continue
			}
			if strings.HasPrefix(line, "[") {
				inService = false
			}
			if !inService || !strings.Contains(line, "=") || strings.HasPrefix(line, "Type=") || strings.HasPrefix(line, "ExecStart=") || strings.HasPrefix(line, "Restart=") || strings.HasPrefix(line, "RestartSec=") {
				continue
			}
			want = append([]string{"-p", line}, want...)
		}
		if len(args) < 5+len(want) {
			t.Fatalf("action %d omitted service properties: %v", i, args)
		}
		got := args[4 : 4+len(want)]
		if strings.Join(got, "\n") != strings.Join(want, "\n") || args[4+len(want)] != "--" {
			t.Fatalf("action %d did not copy every installed service property: got %v, want %v", i, got, want)
		}
	}
	adminBody, e := os.ReadFile("deploy/admin.sh")
	if e != nil {
		t.Fatal(e)
	}
	adminPath := filepath.Join(scriptDir, "admin.sh")
	if e = os.WriteFile(adminPath, adminBody, 0700); e != nil {
		t.Fatal(e)
	}
	for _, role := range []string{"web", "grader"} {
		cmd = exec.Command("sh", adminPath, role, "delete-run", "abcdefghijklmnopqrstuvwx", "--yes")
		cmd.Env = append(os.Environ(), "PATH="+fakeDir+string(os.PathListSeparator)+os.Getenv("PATH"), "CALL_LOG="+callLog)
		if output, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("admin script %s: %v: %s", role, e, output)
		}
	}
	logged, e = os.ReadFile(callLog)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Count(string(logged), "BEGIN\n") != 7 || strings.Count(string(logged), "/usr/local/bin/modelpuddle-server\nadmin\ndelete-run\nabcdefghijklmnopqrstuvwx\n--yes\nEND\n") != 2 {
		t.Fatalf("admin wrapper did not forward command and arguments: %s", logged)
	}
}
