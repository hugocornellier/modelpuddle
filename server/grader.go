package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// NotLoaded counts the test files (in both sets) that loaded no tests, which the totals count
// as failed: the reference is known to load every file, so a player patch broke loading.
type gradingResult struct{ PublicPassed, PublicTotal, HiddenPassed, HiddenTotal, NotLoaded int }

func (g gradingResult) passed() bool {
	return g.PublicTotal > 0 && g.HiddenTotal > 0 && g.PublicPassed == g.PublicTotal && g.HiddenPassed == g.HiddenTotal
}

type graderFunc func(context.Context, string, string, []byte) (gradingResult, error)

// graderDetailFunc is a graderFunc that also returns the hidden tests that failed.
type graderDetailFunc func(context.Context, string, string, []byte) (gradingResult, []testFailure, error)

// testFailure is one hidden test that did not pass: its full name and its failure message
// as the test runner wrote it (buildRepairReport cleans it before a model sees it).
type testFailure struct{ Name, Message string }
type gradeError struct {
	code string
	err  error
}
type cappedBuffer struct {
	bytes.Buffer
	limit    int
	overflow bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	remain := b.limit - b.Len()
	if remain > 0 {
		if remain > n {
			remain = n
		}
		b.Buffer.Write(p[:remain])
	}
	if n > remain {
		b.overflow = true
	}
	return n, nil
}

func (e gradeError) Error() string { return e.code + ": " + e.err.Error() }
func (e gradeError) Unwrap() error { return e.err }

func copyInputs(src, dst string) error {
	paths, e := releaseFiles(src)
	if e != nil {
		return e
	}
	if e = copyRelease(src, dst, paths); e != nil {
		return e
	}
	return filepath.Walk(dst, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() {
			return os.Chmod(path, 0755)
		}
		return os.Chmod(path, 0444)
	})
}

const gradingScript = `set -eu
input=$1
if [ -s "$input/final.patch" ]; then patch -p1 --fuzz=0 --batch < "$input/final.patch" >/dev/null || exit 42; fi
run_set() {
    set_name=$1
    rm -rf tests
    mkdir tests
    cp -R "$input/$set_name/." tests/
    ./node_modules/.bin/vitest run --maxWorkers=1 --reporter=json --outputFile="$set_name-report.json" >"$set_name-vitest.log" 2>&1 || true
}
run_set public
run_set grade
printf '{"public":'
if [ -s public-report.json ]; then cat public-report.json; else printf 'null'; fi
printf ',"hidden":'
if [ -s grade-report.json ]; then cat grade-report.json; else printf 'null'; fi
printf '}\n'
printf '%s\n' '=== public vitest (first 200 lines) ===' >&2
sed -n '1,200p' public-vitest.log | cut -b 1-500 >&2
printf '%s\n' '=== hidden vitest (first 200 lines) ===' >&2
sed -n '1,200p' grade-vitest.log | cut -b 1-500 >&2`

// decompileGradingScript grades a decompile challenge: the image holds the whole public
// challenge under /work, the patch applies to /work/repo, the hidden grade config comes from
// the input mount, and the challenge's own runner writes the Vitest-style reports.
const decompileGradingScript = `set -eu
input=$1
if [ -s "$input/final.patch" ]; then patch -p1 --fuzz=0 --batch < "$input/final.patch" >/dev/null || exit 42; fi
cd /work
mkdir -p secret/tests/grade
cp -R "$input/grade/." secret/tests/grade/
VITEST_JSON_OUTPUT=/work/public-report.json bash scripts/run-tests.sh public /work/repo >public-vitest.log 2>&1 || true
VITEST_JSON_OUTPUT=/work/grade-report.json bash scripts/run-tests.sh grade /work/repo >grade-vitest.log 2>&1 || true
printf '{"public":'
if [ -s public-report.json ]; then cat public-report.json; else printf 'null'; fi
printf ',"hidden":'
if [ -s grade-report.json ]; then cat grade-report.json; else printf 'null'; fi
printf '}\n'
printf '%s\n' '=== public runner (first 200 lines) ===' >&2
sed -n '1,200p' public-vitest.log | cut -b 1-500 >&2
printf '%s\n' '=== hidden runner (first 200 lines) ===' >&2
sed -n '1,200p' grade-vitest.log | cut -b 1-500 >&2`

func writeGradeDiagnostics(dir string, output []byte) error {
	if dir == "" {
		return nil
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return e
	}
	defer root.Close()
	f, e := root.OpenFile("grader-output-"+random(9)+".txt", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	_, e = f.Write(output)
	return e
}

func dockerGrade(ctx context.Context, challengeDir, image string, patch []byte, commands commandRunner, diagnosticsDir string, script string) (gradingResult, error) {
	result, _, e := dockerGradeDetail(ctx, challengeDir, image, patch, commands, diagnosticsDir, script)
	return result, e
}

// dockerGradeDetail is dockerGrade, plus the hidden tests that failed.
func dockerGradeDetail(ctx context.Context, challengeDir, image string, patch []byte, commands commandRunner, diagnosticsDir string, script string) (gradingResult, []testFailure, error) {
	var failures []testFailure
	result, e := dockerGradeCore(ctx, challengeDir, image, patch, commands, diagnosticsDir, script, &failures)
	if e != nil {
		return gradingResult{}, nil, e
	}
	return result, failures, nil
}

func dockerGradeCore(ctx context.Context, challengeDir, image string, patch []byte, commands commandRunner, diagnosticsDir string, script string, hiddenFailures *[]testFailure) (gradingResult, error) {
	if e := commands.LookPath("docker"); e != nil {
		return gradingResult{}, gradeError{"docker_unavailable", errors.New("Docker executable is unavailable")}
	}
	input, e := os.MkdirTemp(filepath.Dir(challengeDir), ".grade-")
	if e != nil {
		return gradingResult{}, e
	}
	defer os.RemoveAll(input)
	if e = copyInputs(filepath.Join(challengeDir, "tests/public"), filepath.Join(input, "public")); e != nil {
		return gradingResult{}, e
	}
	if e = copyInputs(filepath.Join(challengeDir, "secret/tests/grade"), filepath.Join(input, "grade")); e != nil {
		return gradingResult{}, e
	}
	patchPath := filepath.Join(input, "final.patch")
	if e = os.WriteFile(patchPath, patch, 0444); e != nil {
		return gradingResult{}, e
	}
	if e = os.Chmod(patchPath, 0444); e != nil {
		return gradingResult{}, e
	}
	if e = os.Chmod(input, 0755); e != nil {
		return gradingResult{}, e
	}
	name := "puddle-grade-" + random(12)
	args := []string{"run", "--rm", "--name", name, "--pull", "never", "--network", "none", "--user", "10001:10001", "--memory", "768m", "--cpus", "1", "--pids-limit", "128", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--mount", "type=bind,src=" + input + ",dst=/input,readonly", "--workdir", "/work/repo", image, "sh", "-c", script, "grader", "/input"}
	limit, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	stdout, stderr := &cappedBuffer{limit: 2 * 1024 * 1024}, &cappedBuffer{limit: 256 * 1024}
	e = commands.Run(limit, "docker", args, nil, stdout, stderr)
	internalError := func(code string, cause error) (gradingResult, error) {
		if diagnosticsDir != "" {
			output := stderr.Bytes()
			if len(output) == 0 {
				output = []byte(cause.Error() + "\n")
			}
			if writeErr := writeGradeDiagnostics(diagnosticsDir, output); writeErr != nil {
				log.Printf("grader diagnostic write failed: %v", writeErr)
			}
		}
		return gradingResult{}, gradeError{code, cause}
	}
	if limit.Err() != nil {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		commands.Run(cleanupCtx, "docker", []string{"rm", "-f", name}, nil, io.Discard, io.Discard)
		return internalError("grading_timeout", limit.Err())
	}
	if stdout.overflow || stderr.overflow {
		return internalError("output_limit", errors.New("grader output exceeded limit"))
	}
	if e != nil {
		if strings.Contains(stderr.String(), "Cannot connect to the Docker daemon") || strings.Contains(stderr.String(), "permission denied") {
			return internalError("docker_unavailable", errors.New("Docker daemon unavailable to grader user"))
		}
		exit, ok := e.(interface{ ExitCode() int })
		if ok && exit.ExitCode() == 42 {
			return gradingResult{}, gradeError{"patch_apply_failed", errors.New("patch did not apply to pristine repo")}
		}
		if ok && exit.ExitCode() == 125 {
			// docker run itself failed (a missing image, a daemon error): no test ran.
			return internalError("docker_unavailable", fmt.Errorf("docker run failed: %w", e))
		}
		return internalError("grading_failed", fmt.Errorf("container exited: %w", e))
	}
	var reports struct {
		Public json.RawMessage `json:"public"`
		Hidden json.RawMessage `json:"hidden"`
	}
	if json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &reports) != nil {
		return internalError("invalid_test_report", errors.New("Vitest JSON reports missing or malformed"))
	}
	public, e := countReport(reports.Public)
	if e != nil {
		return internalError("invalid_test_report", fmt.Errorf("public report: %w", e))
	}
	hidden, e := countReport(reports.Hidden)
	if e != nil {
		return internalError("invalid_test_report", fmt.Errorf("hidden report: %w", e))
	}
	*hiddenFailures = hidden.failures
	result := gradingResult{public.passed, public.total, hidden.passed, hidden.total, len(public.notLoaded) + len(hidden.notLoaded)}
	if result.NotLoaded > 0 && diagnosticsDir != "" {
		var notes bytes.Buffer
		notes.Write(stderr.Bytes())
		notes.WriteString("=== test files that loaded no tests (each counted as failed) ===\n")
		for _, note := range append(public.notLoaded, hidden.notLoaded...) {
			notes.WriteString(note + "\n")
		}
		if writeErr := writeGradeDiagnostics(diagnosticsDir, notes.Bytes()); writeErr != nil {
			log.Printf("grader diagnostic write failed: %v", writeErr)
		}
	}
	return result, nil
}

type reportCounts struct {
	passed, total int
	notLoaded     []string // "name: message" for each test file that loaded no tests
	// failures are the tests that did not pass, and each file that loaded no tests.
	failures []testFailure
}

// countReport counts one set's Vitest-style report. A test file that loaded no tests (Vitest
// does this when the source does not parse; a challenge runner when the build fails) counts as
// one failed test, or, when no file loaded at all, as the runner's numTotalTests if that is
// larger, so a patch that breaks loading is a normal failed grade. A report that is missing or
// malformed, that has no test files, or that marks an empty file passed is still an error.
func countReport(raw json.RawMessage) (reportCounts, error) {
	var report struct {
		NumTotalTests int `json:"numTotalTests"`
		TestResults   []struct {
			Name             string `json:"name"`
			Status           string `json:"status"`
			Message          string `json:"message"`
			AssertionResults []struct {
				Status          string   `json:"status"`
				FullName        string   `json:"fullName"`
				Title           string   `json:"title"`
				FailureMessages []string `json:"failureMessages"`
			} `json:"assertionResults"`
		} `json:"testResults"`
	}
	var counts reportCounts
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, &report) != nil || len(report.TestResults) == 0 {
		return counts, errors.New("Vitest JSON report missing or malformed")
	}
	for _, suite := range report.TestResults {
		if len(suite.AssertionResults) == 0 {
			if suite.Status == "passed" {
				return reportCounts{}, errors.New("test suite loaded no assertions but passed")
			}
			message := suite.Message
			if len(message) > 500 {
				message = message[:500]
			}
			counts.notLoaded = append(counts.notLoaded, filepath.Base(suite.Name)+": "+message)
			counts.failures = append(counts.failures, testFailure{filepath.Base(suite.Name), "the test file did not load: " + message})
			counts.total++
			continue
		}
		for _, test := range suite.AssertionResults {
			counts.total++
			if test.Status == "passed" {
				counts.passed++
				continue
			}
			name := test.FullName
			if name == "" {
				name = test.Title
			}
			message := strings.Join(test.FailureMessages, "\n")
			if message == "" {
				message = "test " + test.Status
			}
			counts.failures = append(counts.failures, testFailure{name, message})
		}
	}
	if len(counts.notLoaded) == len(report.TestResults) && report.NumTotalTests > counts.total {
		counts.total = report.NumTotalTests
	}
	return counts, nil
}

// countTests is countReport for a report that must load every test file, as the reference's
// and the runners' own reports do.
func countTests(raw json.RawMessage) (int, int, error) {
	counts, e := countReport(raw)
	if e != nil {
		return 0, 0, e
	}
	if len(counts.notLoaded) > 0 {
		return 0, 0, errors.New("test suite loaded no assertions")
	}
	return counts.passed, counts.total, nil
}

type grader struct {
	c        config
	db       *sql.DB
	commands commandRunner
	grade    graderFunc
	// gradeDetail, when set (tests), grades instead of grade and Docker, with failures.
	gradeDetail graderDetailFunc
}
type claimedRun struct {
	id, challengeID, track string
	at                     int64
	// harness, endReason and repairState pick the repair round's step (repair.go).
	harness                string
	endReason, repairState sql.NullString
}

var safeRunID = regexp.MustCompile(`^[A-Za-z0-9_-]{24}$`)

// claimNext claims the next queued run. Freestyle runs go before benchmark runs, then the
// runs of a harness with a repair round (their CLI waits for the grade before it goes on),
// and within that users take turns: the next run is the oldest one of the user whose last
// claim on that track is the oldest, so one benchmark sweep does not hold up everyone else's
// runs for hours.
func (g *grader) claimNext() (claimedRun, bool, error) {
	var job claimedRun
	job.at = time.Now().UnixNano()
	e := g.db.QueryRow(`UPDATE runs SET status='grading',claimed_at=? WHERE id=(SELECT r.id FROM runs r WHERE r.status='queued' ORDER BY r.track='benchmark',r.harness_version NOT IN `+repairHarnesses()+`,COALESCE((SELECT MAX(q.claimed_at) FROM runs q WHERE q.user_id=r.user_id AND q.track=r.track),0),r.submitted_at,r.id LIMIT 1) AND status='queued' RETURNING id,challenge_id,track,COALESCE(harness_version,''),end_reason,repair_state`, job.at).Scan(&job.id, &job.challengeID, &job.track, &job.harness, &job.endReason, &job.repairState)
	if e == sql.ErrNoRows {
		return claimedRun{}, false, nil
	}
	if e != nil {
		return claimedRun{}, false, e
	}
	return job, true, nil
}
func noLink(path string, directory bool) error {
	st, e := os.Lstat(path)
	if e != nil {
		return e
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return errors.New("symlink in queued job")
	}
	if directory && !st.IsDir() || !directory && !st.Mode().IsRegular() {
		return errors.New("unexpected queued job file type")
	}
	return nil
}
func readQueuedPatch(root, id string) ([]byte, error) {
	if !safeRunID.MatchString(id) {
		return nil, errors.New("invalid run id")
	}
	runs := filepath.Join(root, "runs")
	dir := filepath.Join(runs, id)
	file := filepath.Join(dir, "final.patch")
	for _, p := range []string{runs, dir} {
		if e := noLink(p, true); e != nil {
			return nil, e
		}
	}
	if e := noLink(file, false); e != nil {
		return nil, e
	}
	rootHandle, e := os.OpenRoot(root)
	if e != nil {
		return nil, e
	}
	defer rootHandle.Close()
	f, e := rootHandle.Open(filepath.Join("runs", id, "final.patch"))
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, maxPatch+1))
	if e != nil {
		return nil, e
	}
	if len(b) > maxPatch {
		return nil, errors.New("patch exceeds limit")
	}
	return b, nil
}
func (g *grader) gradeClaim(ctx context.Context, job claimedRun) (gradingResult, error) {
	result, _, e := g.gradeClaimDetail(ctx, job)
	return result, e
}

// gradeClaimDetail is gradeClaim, plus the hidden tests that failed (nil from a plain g.grade).
func (g *grader) gradeClaimDetail(ctx context.Context, job claimedRun) (gradingResult, []testFailure, error) {
	var failures []testFailure
	result, e := g.gradeClaimInner(ctx, job, &failures)
	if e != nil {
		return result, nil, e
	}
	return result, failures, nil
}

// gradingTarget is a published challenge as the grader uses it: its directory, its image and
// its kind, after the checks that the stored hash, the image name and the files on disk all
// agree. The errors are gradeErrors with the codes a run's grade would get.
type gradingTarget struct{ dir, image, kind, digest string }

func checkedGradingTarget(c config, db *sql.DB, challengeID string) (gradingTarget, error) {
	if !safeID.MatchString(challengeID) {
		return gradingTarget{}, gradeError{"invalid_job", errors.New("invalid challenge id")}
	}
	var digest, storedImage, kind string
	e := db.QueryRow("SELECT content_hash,image,kind FROM challenges WHERE id=?", challengeID).Scan(&digest, &storedImage, &kind)
	if e != nil || len(digest) != 64 {
		return gradingTarget{}, gradeError{"invalid_job", errors.New("missing published challenge hash")}
	}
	for _, ch := range digest {
		if !strings.ContainsRune("0123456789abcdef", ch) {
			return gradingTarget{}, gradeError{"invalid_job", errors.New("invalid published challenge hash")}
		}
	}
	image := "modelpuddle-challenge-" + challengeID + ":" + digest[:16]
	if storedImage != image {
		return gradingTarget{}, gradeError{"image_tampered", errors.New("stored image name differs from published content hash")}
	}
	dir := filepath.Join(c.dataDir, "challenges", challengeID)
	if e = noLink(filepath.Join(c.dataDir, "challenges"), true); e != nil {
		return gradingTarget{}, gradeError{"invalid_job", e}
	}
	if e = noLink(dir, true); e != nil {
		return gradingTarget{}, gradeError{"invalid_job", e}
	}
	files, e := releaseFiles(dir)
	if e != nil {
		return gradingTarget{}, gradeError{"invalid_job", e}
	}
	actual, e := challengeHash(dir, files)
	if e != nil || actual != digest {
		return gradingTarget{}, gradeError{"challenge_tampered", errors.New("published challenge content hash mismatch")}
	}
	return gradingTarget{dir: dir, image: image, kind: kind, digest: digest}, nil
}

func (g *grader) gradeClaimInner(ctx context.Context, job claimedRun, failures *[]testFailure) (gradingResult, error) {
	target, e := checkedGradingTarget(g.c, g.db, job.challengeID)
	if e != nil {
		return gradingResult{}, e
	}
	dir, image, kind := target.dir, target.image, target.kind
	patch, e := readQueuedPatch(g.c.dataDir, job.id)
	if e != nil {
		return gradingResult{}, gradeError{"invalid_patch", e}
	}
	if e = validatePatchForKind(patch, filepath.Join(dir, "repo"), kind); e != nil {
		return gradingResult{}, gradeError{"invalid_patch", e}
	}
	if g.gradeDetail != nil {
		result, found, e := g.gradeDetail(ctx, dir, image, patch)
		*failures = found
		return result, e
	}
	if g.grade != nil {
		return g.grade(ctx, dir, image, patch)
	}
	definition, e := lookupChallengeKind(kind)
	if e != nil {
		return gradingResult{}, gradeError{"invalid_job", e}
	}
	return dockerGradeCore(ctx, dir, image, patch, g.commands, filepath.Join(g.c.dataDir, "runs", job.id), definition.GradingScript, failures)
}

// patchGradeErrors are the grading errors the patch itself causes: the tests hung, flooded the
// output, crashed the container or wrote no report, or the patch did not apply. Every other
// code (Docker down, a tampered challenge, an invalid job, grader_error for the grader's own
// failures) is the server's fault.
var patchGradeErrors = map[string]bool{"grading_timeout": true, "output_limit": true, "grading_failed": true, "invalid_test_report": true, "patch_apply_failed": true}

// errDockerDown is processNext's error when Docker did not answer. The run is back in the
// queue, since the fault is the server's, and the loop waits before it tries again.
var errDockerDown = errors.New("docker unavailable, run requeued")

// dockerBackoffStart and dockerBackoffMax bound the loop's wait while Docker is down: it
// starts at dockerBackoffStart and doubles up to dockerBackoffMax.
var dockerBackoffStart, dockerBackoffMax = 30 * time.Second, 5 * time.Minute

func nextDockerBackoff(previous time.Duration) time.Duration {
	if previous <= 0 {
		return dockerBackoffStart
	}
	return min(2*previous, dockerBackoffMax)
}

func (g *grader) processNext(ctx context.Context) (bool, error) {
	job, ok, e := g.claimNext()
	if e != nil || !ok {
		return false, e
	}
	result, failures, gradeErr := g.gradeClaimDetail(ctx, job)
	if gradeErr != nil && ctx.Err() != nil {
		// The grader is stopping, so the run was cut short, not graded: queue it again.
		_, e = g.db.Exec("UPDATE runs SET status='queued',claimed_at=NULL WHERE id=? AND status='grading' AND claimed_at=?", job.id, job.at)
		return false, e
	}
	if ge := (gradeError{}); errors.As(gradeErr, &ge) && ge.code == "docker_unavailable" {
		if _, e = g.db.Exec("UPDATE runs SET status='queued',claimed_at=NULL WHERE id=? AND status='grading' AND claimed_at=?", job.id, job.at); e != nil {
			return false, e
		}
		return false, fmt.Errorf("%w: run %s: %v", errDockerDown, job.id, gradeErr)
	}
	status, code := "failed", ""
	if gradeErr != nil {
		status = "rejected"
		var ge gradeError
		if errors.As(gradeErr, &ge) {
			code = ge.code
		} else {
			code = "grader_error"
		}
		log.Printf("grading run %s: %v", job.id, gradeErr)
		if job.track == "benchmark" && patchGradeErrors[code] {
			// On the benchmark a patch that breaks grading is a failed attempt: it stays in
			// the solve rate's denominator instead of disappearing from it.
			status = "failed"
		}
	} else if result.passed() && !(job.track == "benchmark" && job.endReason.String == endRepeatAbort) {
		status = "passed"
	} else if result.NotLoaded > 0 {
		log.Printf("grading run %s: %d test file(s) loaded no tests, counted as failed tests", job.id, result.NotLoaded)
	}
	var pp, pt, hp, ht any = result.PublicPassed, result.PublicTotal, result.HiddenPassed, result.HiddenTotal
	if gradeErr != nil {
		pp, pt, hp, ht = nil, nil, nil, nil
	}
	if rules := benchHarnesses[job.harness]; job.track == "benchmark" && rules.Repair != nil {
		return true, g.finishRepairStep(job, *rules.Repair, status, code, result, failures, gradeErr)
	}
	_, e = g.db.Exec("UPDATE runs SET status=?,error_code=?,public_passed=?,public_total=?,hidden_passed=?,hidden_total=?,completed_at=? WHERE id=? AND status='grading' AND claimed_at=?", status, code, pp, pt, hp, ht, time.Now().UnixNano(), job.id, job.at)
	return true, e
}
func (g *grader) loop(ctx context.Context) {
	if _, e := g.db.Exec("UPDATE runs SET status='queued',claimed_at=NULL WHERE status='grading' AND (claimed_at IS NULL OR claimed_at<?)", time.Now().Add(-5*time.Minute).UnixNano()); e != nil {
		log.Printf("grader recovery: %v", e)
	}
	var backoff time.Duration
	for {
		for {
			done, e := g.processNext(ctx)
			if errors.Is(e, errDockerDown) {
				backoff = nextDockerBackoff(backoff)
				log.Printf("grader queue: %v; trying again in %s", e, backoff)
				break
			}
			backoff = 0
			if e != nil {
				log.Printf("grader queue: %v", e)
			}
			if e != nil || !done {
				break
			}
		}
		wait := time.Second
		if backoff > 0 {
			wait = backoff
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
