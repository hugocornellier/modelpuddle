package work

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestEditResultLineIsCapped(t *testing.T) {
	big := Result{Status: StatusPass, CheckBefore: &Check{false, 1}, CheckAfter: &Check{true, 0}, Patch: "/home/x/.puddle/work/edit/1/change.patch", Log: "/home/x/log.txt", Model: "m", Protected: 3, Seconds: 9, LocalTokens: 12345}
	for i := range 20 {
		big.Claims = append(big.Claims, Claim{i + 1, strings.Repeat("did <it> & \"more\" ", 9)})
	}
	for i := range 300 {
		big.Files = append(big.Files, Change{fmt.Sprintf("src/a \"quoted\"/<file>&%d.txt", i), i, 1})
	}
	many := len(big.Files)
	long := big
	long.Error = strings.Repeat("é\n\"", 5000)
	path := big
	path.Patch, path.Log = "/"+strings.Repeat("p/", 600)+"change.patch", "/"+strings.Repeat("p/", 600)+"log.txt"
	small := Result{Status: StatusLimit}
	for i := range 90 {
		small.Compactions = append(small.Compactions, [4]int{52429 + i, 20000 + i, 3, 9})
	}
	if line := small.Line(); !strings.Contains(line, "[52518,20089,3,9]]") || strings.Contains(line, "[52429,") || !strings.Contains(line, `"compactions_left_out":`) {
		t.Errorf("the latest compactions: %s", line)
	}
	big.Compactions = small.Compactions
	for name, r := range map[string]Result{"compactions": small, "files and claims": big, "error": long, "long paths": path, "zero": {}, "failed": {Status: StatusError, Error: strings.Repeat("\x01", 5000)}} {
		line := r.Line()
		var got Result
		if err := json.Unmarshal([]byte(line), &got); err != nil {
			t.Errorf("%s: %v: %s", name, err, line)
		}
		if len(line)+1 > lineBytes || strings.Contains(line, "\n") {
			t.Errorf("%s: %d bytes: %s", name, len(line), line)
		}
		if got.Status != r.Status || got.Patch != r.Patch || got.LocalTokens != r.LocalTokens || got.Files == nil {
			t.Errorf("%s: lost a field: %s", name, line)
		}
		if len(r.Files) > 0 && len(got.Files)+got.MoreFiles != many {
			t.Errorf("%s: %d files and %d left out, want %d together", name, len(got.Files), got.MoreFiles, many)
		}
	}
	if len(big.Files) != many || len(big.Compactions) != 90 || len(big.Claims) != 20 || len(big.Claims[0].ModelSays) < 100 {
		t.Error("Line changed the result")
	}
	tooLong := Result{Status: StatusPass, Patch: "/" + strings.Repeat("p", 3000)}
	if line := tooLong.Line(); len(line)+1 > lineBytes || !strings.Contains(line, `"status":"error"`) {
		t.Errorf("a path that cannot fit: %s", line)
	}
	if line := (Result{Status: StatusFail}).Line(); !strings.Contains(line, `"check_before":null,"check_after":null,"verify_after":null,"repaired":false,"retried":false,"files":[],"protected":0,"check_command_changed_files":false`) {
		t.Errorf("fields that are always there: %s", line)
	}
}

func TestEditExitCodes(t *testing.T) {
	seen := map[int]string{}
	for status, want := range map[string]int{StatusPass: 0, StatusFail: 1, StatusError: 2, StatusLimit: 3, StatusBusy: 4, StatusPartial: 5, StatusBadCheck: 6} {
		if got := ExitCode(status); got != want || seen[got] != "" {
			t.Errorf("%s: exit code %d, want %d", status, got, want)
		}
		seen[want] = status
	}
}

func TestEditJobBusy(t *testing.T) {
	t.Parallel()
	home, repo := t.TempDir(), answerRepo(t)
	lock := filepath.Join(home, "lock")
	var second Result
	var took time.Duration
	// The second job starts while the first one's model is answering.
	during := step{tool: "list_files", args: map[string]any{}, do: func() {
		start := time.Now()
		second = RunJob(context.Background(), Job{Home: t.TempDir(), Lock: lock, Repo: repo, Brief: "x", Check: "true", Connect: func(context.Context) (string, string, error) {
			t.Error("a busy job asked for the model")
			return "", "", errors.New("no")
		}})
		took = time.Since(start)
	}}
	res, _ := runSteps(t, Job{Home: home, Lock: lock, Repo: repo, Check: answerCheck}, during, fix(), use("run_tests"))
	wantStatus(t, res, StatusPass)
	if second.Status != StatusBusy || second.Error == "" || second.Log != "" || took > 5*time.Second {
		t.Errorf("the second job after %s: %s", took, second.Line())
	}
	// The lock is free again.
	res, _ = runSteps(t, Job{Home: home, Lock: lock, Repo: repo, Check: answerCheck}, fix(), use("run_tests"))
	wantStatus(t, res, StatusPass)
}

// TestEditLockHolder is the other process of TestEditJobAfterADeadOne: it takes the lock and
// waits to be killed. On its own it does nothing.
func TestEditLockHolder(t *testing.T) {
	file := os.Getenv("PUDDLE_TEST_LOCK")
	if file == "" {
		return
	}
	if _, err := lockJob(file); err != nil {
		t.Fatal(err)
	}
	fmt.Println("\nlocked")
	time.Sleep(10 * time.Minute)
}

func TestEditJobAfterADeadOne(t *testing.T) {
	t.Parallel()
	home, repo := t.TempDir(), answerRepo(t)
	lock := filepath.Join(home, "lock")
	cmd := exec.Command(os.Args[0], "-test.run=^TestEditLockHolder$")
	cmd.Env = append(os.Environ(), "PUDDLE_TEST_LOCK="+lock)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	for lines.Scan() && lines.Text() != "locked" {
	}
	busy, _ := runSteps(t, Job{Home: home, Lock: lock, Repo: repo, Check: answerCheck})
	if busy.Status != StatusBusy {
		t.Errorf("while the other process lives: %s", busy.Line())
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	// What the killed job left behind goes, a copy that was kept on purpose stays.
	jobs := filepath.Join(home, "work", "edit")
	put(t, jobs, "dead/copy/repo/a.txt", "x")
	put(t, jobs, "dead/base.git/HEAD", "x")
	put(t, jobs, "dead/hidden/h", "x")
	put(t, jobs, "dead/log.txt", "x")
	keeper, _ := runSteps(t, Job{Home: filepath.Join(home, "kept"), Lock: lock, Repo: repo, Check: answerCheck, Keep: true}, fix(), use("run_tests"))
	wantStatus(t, keeper, StatusPass)
	if err := os.Rename(filepath.Dir(keeper.Log), filepath.Join(jobs, "kept")); err != nil {
		t.Fatal(err)
	}
	e := &scripted{t: t, steps: []step{fix(), use("run_tests")}}
	url := e.start()
	res := RunJob(context.Background(), Job{Home: home, Lock: lock, Repo: repo, Brief: "x", Check: answerCheck, Connect: func(context.Context) (string, string, error) { return url, "test:latest", nil }})
	wantStatus(t, res, StatusPass)
	left, _ := filepath.Glob(filepath.Join(jobs, "*", "*"))
	for i := range left {
		left[i], _ = filepath.Rel(jobs, left[i])
	}
	for name, want := range map[string]bool{"dead/copy": false, "dead/base.git": false, "dead/hidden": false, "dead/log.txt": true, "kept/copy": true} {
		if slices.Contains(left, name) != want {
			t.Errorf("%s: there = %v; all: %v", name, !want, left)
		}
	}
}

func TestEditJobClaims(t *testing.T) {
	t.Parallel()
	e := &scripted{t: t, steps: []step{fix(), use("run_tests")}, plain: "Here:\n1. Set the answer to 42.\n**2**: not done\n7: invented\n"}
	res := runEngine(t, context.Background(), Job{Repo: answerRepo(t), Check: answerCheck, Brief: "Do this:\n1. The answer is 42.\n2) Say why.\n3. Keep the readme.\nNot 4. a requirement", Claims: true}, e)
	wantStatus(t, res, StatusPass)
	if want := []Claim{{1, "Set the answer to 42."}, {2, "not done"}}; !slices.Equal(res.Claims, want) {
		t.Errorf("claims %v, want %v", res.Claims, want)
	}
	contains(t, res.Line(), `"claims":[{"requirement":1,"model_says":"Set the answer to 42."}`)
	// It is not asked by default.
	e = &scripted{t: t, steps: []step{fix(), use("run_tests")}, plain: "1. Set it."}
	res = runEngine(t, context.Background(), Job{Repo: answerRepo(t), Check: answerCheck, Brief: "Do this:\n1. The answer is 42."}, e)
	wantStatus(t, res, StatusPass)
	if len(e.plains) != 0 || res.Claims != nil {
		t.Errorf("%d requests for claims: %s", len(e.plains), res.Line())
	}
	// Without numbered lines the model is not asked.
	res, _ = runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck, Brief: "Make version 1.2 say 42.", Claims: true}, fix(), use("run_tests"))
	if res.Claims != nil || strings.Contains(res.Line(), "claims") {
		t.Errorf("claims without requirements: %s", res.Line())
	}
}
