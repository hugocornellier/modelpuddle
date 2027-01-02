package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// A detached job (puddle work --detach) leaves these files in its folder, work/edit/<id>, for
// puddle wait. The job's process holds a lock on runningFile for as long as it lives. The
// system frees it however the process ends, so that a waiting command never waits for a dead
// job, and never mistakes another process with the same number for it.
const (
	runningFile  = "running"
	jobFile      = "job.json"      // what the job is, written again when a queued one starts
	progressFile = "progress.json" // how far it is
	resultFile   = "result.json"   // the line a foreground job prints
)

// Detached is a job that runs on its own.
type Detached struct {
	ID      string        `json:"id"`
	Repo    string        `json:"repo"`
	PID     int           `json:"pid"`
	Created time.Time     `json:"created"` // when it was handed over
	Started time.Time     `json:"started"` // zero while it is in the queue
	Limit   time.Duration `json:"limit_ns"`
	Ticket  string        `json:"ticket,omitempty"` // its place in the queue

	dir string
}

// Progress is how far a job is.
type Progress struct {
	FilesChanged int    `json:"files_changed"` // files the model has changed so far
	ChecksRun    int    `json:"checks_run"`    // runs of the check, the one before the model started included
	LastCheck    string `json:"last_check"`    // pass, fail or none
}

// JobsDir is where edit jobs keep their folders.
func JobsDir(home string) string { return filepath.Join(home, "work", "edit") }

// queue hands over a job and waits for its turn.
func (r *jobRun) queue(ctx context.Context, root string) error {
	if err := r.folder(); err != nil {
		return err
	}
	place, err := takeTicket(r.Lock)
	if err != nil {
		return err
	}
	if len(before(place.file)) == 0 {
		if r.release, err = lockJob(r.Lock); !errors.Is(err, ErrBusy) {
			place.leave()
			if err != nil {
				return err
			}
			return r.detach(root, "")
		}
	}
	// The place is left once the job is recorded as started, so that puddle wait sees it in
	// the queue or running.
	defer place.leave()
	if err := r.detach(root, place.file); err != nil {
		return err
	}
	r.logf("queued: another job is running")
	r.release, err = place.wait(ctx, r.Lock)
	r.began = time.Now()
	if ctx.Err() != nil {
		r.res.Error = "stopped before it started"
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	r.own.Started = r.began
	r.logf("started")
	return writeJSON(filepath.Join(r.dir, jobFile), r.own)
}

// detach records a job that was started with --detach and tells the caller that it runs, or
// that it waits with its ticket.
func (r *jobRun) detach(root, ticket string) error {
	if r.Started == nil {
		return nil
	}
	// The lock is taken before there is a jobFile: a job that can be found is alive or has
	// ended. It is never given up, the end of the process does that.
	fd, err := unix.Open(filepath.Join(r.dir, runningFile), unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC, 0600)
	if err != nil {
		return fmt.Errorf("could not open the job's lock: %w", err)
	}
	if err := flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		unix.Close(fd)
		return fmt.Errorf("could not take the job's lock: %w", err)
	}
	r.own = Detached{ID: filepath.Base(r.dir), Repo: root, PID: os.Getpid(), Created: time.Now(), Limit: r.Limit, Ticket: ticket, dir: r.dir}
	if ticket == "" {
		r.own.Started = r.own.Created
	}
	if err := writeJSON(filepath.Join(r.dir, jobFile), r.own); err != nil {
		return err
	}
	return r.Started(r.own)
}

// progress records how far a detached job is.
func (r *jobRun) progress() {
	if r.Started == nil {
		return
	}
	p := Progress{FilesChanged: len(r.memory.edited), ChecksRun: r.checks, LastCheck: "fail"}
	if r.last.ok {
		p.LastCheck = "pass"
	}
	if err := writeJSON(filepath.Join(r.dir, progressFile), p); err != nil {
		r.logf("could not record the progress: %v", err)
	}
}

func writeJSON(file string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeFile(file, append(b, '\n'))
}

// Log is the job's log.
func (d Detached) Log() string { return filepath.Join(d.dir, "log.txt") }

// StartedLine is what puddle work --detach prints.
func (d Detached) StartedLine() string {
	type started struct {
		Job      string `json:"job"`
		Status   string `json:"status"`
		Position int    `json:"position,omitempty"`
		Log      string `json:"log"`
	}
	if d.Started.IsZero() {
		// The next one to start is number 1.
		return line(started{d.ID, "queued", len(before(d.Ticket)) + 1, d.Log()})
	}
	return line(started{d.ID, "started", 0, d.Log()})
}

// SaveResult leaves the job's result for puddle wait.
func (d Detached) SaveResult(res Result) error {
	return writeFile(filepath.Join(d.dir, resultFile), []byte(res.Line()+"\n"))
}

// FindJob is the detached job with that id.
func FindJob(home, id string) (Detached, error) {
	unknown := fmt.Errorf("no job %q was started with puddle work --detach", id)
	if id == "" || strings.HasPrefix(id, ".") || strings.ContainsAny(id, `/\*?[`) {
		return Detached{}, unknown
	}
	d, err := readJob(filepath.Join(JobsDir(home), id))
	if errors.Is(err, os.ErrNotExist) {
		err = unknown
	}
	return d, err
}

// NewestJob is the detached job that was started last from the repository that dir is in.
func NewestJob(ctx context.Context, home, dir string) (Detached, error) {
	out, err := git(ctx, dir, nil, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			err = errors.New("the current folder is not a git repository; name the job")
		}
		return Detached{}, err
	}
	here, err := os.Stat(strings.TrimSuffix(string(out), "\n"))
	if err != nil {
		return Detached{}, err
	}
	var newest Detached
	files, _ := filepath.Glob(filepath.Join(JobsDir(home), "*", jobFile))
	for _, file := range files {
		d, err := readJob(filepath.Dir(file))
		if err != nil || !d.Created.After(newest.Created) {
			continue
		}
		if there, err := os.Stat(d.Repo); err == nil && os.SameFile(here, there) {
			newest = d
		}
	}
	if newest.ID == "" {
		return newest, errors.New("no job was started from this repository with puddle work --detach")
	}
	return newest, nil
}

func readJob(dir string) (Detached, error) {
	d := Detached{dir: dir}
	b, err := os.ReadFile(filepath.Join(dir, jobFile))
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal(b, &d); err != nil || d.ID != filepath.Base(dir) || d.PID <= 1 {
		return d, fmt.Errorf("%s is damaged", filepath.Join(dir, jobFile))
	}
	return d, nil
}

// Running says whether the job's process is alive.
func (d Detached) Running() bool { return held(filepath.Join(d.dir, runningFile)) }

// Ended is closed when the job's process has ended. Any number of commands can wait for one
// job: they share the lock.
func (d Detached) Ended() <-chan struct{} {
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		if fd, err := unix.Open(filepath.Join(d.dir, runningFile), unix.O_RDONLY|unix.O_CLOEXEC, 0); err == nil {
			_ = flock(fd, unix.LOCK_SH)
			unlock(fd)
		}
	}()
	return ended
}

// Stop asks a running job to end, as Ctrl+C does for one in the foreground. It does not wait.
func (d Detached) Stop() error {
	if !d.Running() {
		return nil
	}
	if err := unix.Kill(d.PID, unix.SIGTERM); err != nil && !errors.Is(err, unix.ESRCH) {
		return fmt.Errorf("could not stop job %s: %w", d.ID, err)
	}
	return nil
}

// Result is the line of a job that has ended, and its status. A job whose process died leaves
// none, so it gets one that says so.
func (d Detached) Result() (line, status string) {
	b, err := os.ReadFile(filepath.Join(d.dir, resultFile))
	var res struct{ Status string }
	if err == nil {
		if err = json.Unmarshal(b, &res); err == nil && res.Status != "" {
			return strings.TrimSuffix(string(b), "\n"), res.Status
		}
	}
	lost := Result{Status: StatusError, Log: d.Log(), Error: "the job's process ended without a result: it was killed or it crashed; the log says how far it got"}
	if now, err := readJob(d.dir); err == nil && now.Started.IsZero() {
		lost.Error = "the job's process ended before it was the job's turn: it was killed or it crashed"
	}
	return lost.Line(), lost.Status
}

// RunningLine is what puddle wait prints for a job that is still running, or in the queue.
func (d Detached) RunningLine() string {
	if now, err := readJob(d.dir); err == nil {
		d = now // it may have started since it was looked up
	}
	if d.Started.IsZero() {
		return d.StartedLine()
	}
	p := Progress{LastCheck: "none"}
	if b, err := os.ReadFile(filepath.Join(d.dir, progressFile)); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	return line(struct {
		Job     string  `json:"job"`
		Status  string  `json:"status"`
		Minutes float64 `json:"minutes"`
		Progress
		Limit float64 `json:"limit_minutes"`
	}{d.ID, "running", minutes(time.Since(d.Started)), p, minutes(d.Limit)})
}

// minutes is a time in minutes, to one decimal.
func minutes(d time.Duration) float64 { return math.Round(max(d.Minutes(), 0)*10) / 10 }

// line is v as one line of JSON, without a line break.
func line(v any) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return `{"status":"error","error":"the line could not be written"}`
	}
	return strings.TrimSuffix(b.String(), "\n")
}
