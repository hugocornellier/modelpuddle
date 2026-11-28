package jobq

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"example.com/jobq/src/backoff"
	"example.com/jobq/src/clock"
	"example.com/jobq/src/job"
)

var t0 = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

// rig is a broker on a fake clock whose journal lives in memory, so a test
// can restart it at any point.
type rig struct {
	t   *testing.T
	clk *clock.Fake
	log *bytes.Buffer
	b   *Broker
}

func opts(clk *clock.Fake, log *bytes.Buffer) Options {
	return Options{Clock: clk, Journal: log, Backoff: backoff.Policy{Base: 10 * time.Second, Factor: 2, Max: 5 * time.Minute}}
}

func newRig(t *testing.T) *rig {
	t.Helper()
	clk, log := clock.NewFake(t0), &bytes.Buffer{}
	return &rig{t: t, clk: clk, log: log, b: New(opts(clk, log))}
}

// restart replays the journal into a new broker that appends to it.
func (r *rig) restart() {
	r.t.Helper()
	saved := append([]byte(nil), r.log.Bytes()...)
	b, err := Open(opts(r.clk, r.log), bytes.NewReader(saved))
	if err != nil {
		r.t.Fatalf("restart: %v", err)
	}
	r.b = b
}

func (r *rig) advance(d time.Duration) { r.clk.Advance(d) }

func (r *rig) submit(max int) job.ID {
	r.t.Helper()
	id, err := r.b.Submit(job.Spec{Kind: "render", Payload: "frame", MaxAttempts: max, Timeout: 30 * time.Second})
	if err != nil {
		r.t.Fatalf("submit: %v", err)
	}
	return id
}

func (r *rig) claim(worker string) Task {
	r.t.Helper()
	task, ok, err := r.b.Claim(worker)
	if err != nil || !ok {
		r.t.Fatalf("%s: claim = %v, %v; want a task", worker, ok, err)
	}
	return task
}

func (r *rig) noClaim(worker string) {
	r.t.Helper()
	if task, ok, err := r.b.Claim(worker); err != nil || ok {
		r.t.Fatalf("%s: claim = %+v, %v, %v; want nothing ready", worker, task, ok, err)
	}
}

func (r *rig) reap(want int) {
	r.t.Helper()
	n, err := r.b.Reap()
	if err != nil || n != want {
		r.t.Fatalf("reap = %d, %v; want %d", n, err, want)
	}
}

func (r *rig) job(id job.ID) job.Job {
	r.t.Helper()
	j, err := r.b.Job(id)
	if err != nil {
		r.t.Fatalf("job %s: %v", id, err)
	}
	return j
}

func (r *rig) state(id job.ID, state job.State, attempts int) job.Job {
	r.t.Helper()
	j := r.job(id)
	if j.State != state || j.Attempts != attempts {
		r.t.Fatalf("%s: state %s after %d attempts, want %s after %d", id, j.State, j.Attempts, state, attempts)
	}
	return j
}

func (r *rig) complete(task Task, result string) {
	r.t.Helper()
	if err := r.b.Complete(task.Job, task.Token, result); err != nil {
		r.t.Fatalf("complete %s: %v", task.Job, err)
	}
}

func (r *rig) heartbeat(task Task) {
	r.t.Helper()
	if _, err := r.b.Heartbeat(task.Job, task.Token); err != nil {
		r.t.Fatalf("heartbeat %s: %v", task.Job, err)
	}
}

// timeOut lets a claimed task's 30 s lease run out and sweeps it.
func (r *rig) timeOut(n int) {
	r.t.Helper()
	r.advance(31 * time.Second)
	r.reap(n)
}

// refused checks that every report quoting task's lease against id is
// refused with ErrLeaseLost and changes no job at all.
func (r *rig) refused(id job.ID, task Task) {
	r.t.Helper()
	before := r.b.Jobs()
	_, hb := r.b.Heartbeat(id, task.Token)
	fail := r.b.Fail(id, task.Token, "worker gave up")
	done := r.b.Complete(id, task.Token, "late result")
	for i, err := range []error{hb, fail, done} {
		if !errors.Is(err, ErrLeaseLost) {
			r.t.Errorf("%s of %s quoting %s's lease = %v, want ErrLeaseLost", [...]string{"heartbeat", "fail", "complete"}[i], id, task.Job, err)
		}
	}
	if after := r.b.Jobs(); !reflect.DeepEqual(before, after) {
		r.t.Fatalf("refused reports changed jobs:\nbefore %+v\nafter  %+v", before, after)
	}
}

// Ticket 1: a timed-out attempt waits the same backoff as a failed one.
func TestTimeoutBacksOffLikeFailure(t *testing.T) {
	r := newRig(t)
	id := r.submit(4)
	r.claim("w1")
	r.timeOut(1)
	r.state(id, job.Pending, 1)
	r.noClaim("w2")
	r.advance(5 * time.Second)
	r.noClaim("w2")
	r.advance(6 * time.Second)
	r.claim("w2")
	r.timeOut(1)
	r.advance(15 * time.Second)
	r.noClaim("w3")
	r.advance(6 * time.Second)
	r.claim("w3")
	r.timeOut(1)
	r.advance(35 * time.Second)
	r.noClaim("w4")
	r.advance(6 * time.Second)
	r.claim("w4")
	r.state(id, job.Running, 4)
}

// Ticket 1: a job that keeps timing out is dead after max_attempts.
func TestTimeoutsUseUpAttempts(t *testing.T) {
	r := newRig(t)
	id := r.submit(3)
	r.claim("w1")
	r.timeOut(1)
	r.advance(11 * time.Second)
	r.claim("w2")
	r.timeOut(1)
	r.advance(21 * time.Second)
	r.claim("w3")
	r.timeOut(1)
	j := r.state(id, job.Dead, 3)
	if j.LastError != "lease expired" {
		t.Fatalf("last_error = %q, want %q", j.LastError, "lease expired")
	}
	r.advance(time.Hour)
	other := r.submit(3)
	got := r.claim("w4")
	if got.Job != other {
		t.Fatalf("w4 got %s, want the other job %s", got.Job, other)
	}
	r.noClaim("w5")
	r.state(id, job.Dead, 3)
}

// Ticket 1: timeouts and failures count against the same max_attempts.
func TestTimeoutsAndFailuresShareAttempts(t *testing.T) {
	r := newRig(t)
	a := r.submit(2)
	task := r.claim("w1")
	if err := r.b.Fail(a, task.Token, "disk full"); err != nil {
		t.Fatal(err)
	}
	r.advance(11 * time.Second)
	r.claim("w2")
	r.timeOut(1)
	if j := r.state(a, job.Dead, 2); j.LastError != "lease expired" {
		t.Fatalf("last_error = %q, want %q", j.LastError, "lease expired")
	}

	b := r.submit(2)
	r.claim("w3")
	r.timeOut(1)
	r.advance(11 * time.Second)
	task = r.claim("w4")
	if err := r.b.Fail(b, task.Token, "disk full"); err != nil {
		t.Fatal(err)
	}
	if j := r.state(b, job.Dead, 2); j.LastError != "disk full" {
		t.Fatalf("last_error = %q, want %q", j.LastError, "disk full")
	}
}

// Ticket 2: once its lease timed out and the job was claimed again, the old
// worker's heartbeat, fail and complete are all refused and change nothing.
func TestTimedOutLeaseRefusedAfterReclaim(t *testing.T) {
	r := newRig(t)
	id := r.submit(3)
	old := r.claim("w1")
	r.timeOut(1)
	r.advance(11 * time.Second)
	cur := r.claim("w2")
	r.refused(id, old)
	r.noClaim("w3")
	r.heartbeat(cur)
	r.advance(20 * time.Second)
	r.reap(0)
	r.complete(cur, "from w2")
	j := r.state(id, job.Done, 2)
	if j.Result != "from w2" {
		t.Fatalf("result = %q, want the new worker's", j.Result)
	}
	r.refused(id, old)
}

// Ticket 2: a late fail must not put a job that another worker is running
// back in line.
func TestLateFailDoesNotRunJobTwice(t *testing.T) {
	r := newRig(t)
	id := r.submit(5)
	old := r.claim("w1")
	r.timeOut(1)
	r.advance(11 * time.Second)
	cur := r.claim("w2")
	if err := r.b.Fail(id, old.Token, "crashed"); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("late fail = %v, want ErrLeaseLost", err)
	}
	r.advance(25 * time.Second)
	r.noClaim("w3")
	r.heartbeat(cur)
	r.complete(cur, "ok")
	if j := r.state(id, job.Done, 2); j.Result != "ok" || j.LastError != "" {
		t.Fatalf("job = %+v", j)
	}
}

// Ticket 2: the old worker is refused even before anyone claims the job
// again.
func TestTimedOutLeaseRefusedBeforeReclaim(t *testing.T) {
	r := newRig(t)
	id := r.submit(3)
	old := r.claim("w1")
	r.timeOut(1)
	r.refused(id, old)
	r.state(id, job.Pending, 1)
	r.advance(11 * time.Second)
	cur := r.claim("w2")
	r.complete(cur, "done by w2")
	if j := r.state(id, job.Done, 2); j.Result != "done by w2" {
		t.Fatalf("result = %q", j.Result)
	}
}

// Ticket 2: the old lease stays refused on the attempt that ends the job.
func TestTimedOutLeaseRefusedWhenDead(t *testing.T) {
	r := newRig(t)
	id := r.submit(1)
	old := r.claim("w1")
	r.timeOut(1)
	r.state(id, job.Dead, 1)
	r.refused(id, old)
}

// Ticket 2: over HTTP the refusal is a 409.
func TestTimedOutLeaseIs409OverHTTP(t *testing.T) {
	r := newRig(t)
	id := r.submit(3)
	old := r.claim("w1")
	r.timeOut(1)
	r.advance(11 * time.Second)
	r.claim("w2")
	h := Handler(r.b)
	for _, action := range []string{"heartbeat", "complete", "fail"} {
		body := `{"token":"` + old.Token + `","result":"late","error":"late"}`
		req := httptest.NewRequest(http.MethodPost, "/jobs/"+string(id)+"/"+action, strings.NewReader(body))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusConflict {
			t.Errorf("%s with the timed-out lease: %d %s, want 409", action, rec.Code, rec.Body)
		}
	}
	r.state(id, job.Running, 2)
}

// Ticket 2: with several leases timing out together, only the timed-out
// ones are refused.
func TestOnlyTimedOutLeasesRefused(t *testing.T) {
	r := newRig(t)
	a, b, c := r.submit(3), r.submit(3), r.submit(3)
	ta := r.claim("w1")
	tb := r.claim("w2")
	r.advance(20 * time.Second)
	tc := r.claim("w3")
	r.heartbeat(tb)
	r.advance(11 * time.Second)
	r.reap(1)
	r.refused(a, ta)
	r.heartbeat(tb)
	r.heartbeat(tc)
	r.complete(tb, "b")
	r.complete(tc, "c")
	r.state(b, job.Done, 1)
	r.state(c, job.Done, 1)
	r.state(a, job.Pending, 1)
}

// Ticket 3: workers running across a restart are not disturbed by leases
// handed out after it.
func TestRestartKeepsLeasesApart(t *testing.T) {
	r := newRig(t)
	j1, j2 := r.submit(3), r.submit(3)
	t1 := r.claim("w1")
	t2 := r.claim("w2")
	r.advance(5 * time.Second)
	r.restart()
	j3, j4 := r.submit(3), r.submit(3)
	t3 := r.claim("w3")
	t4 := r.claim("w4")
	r.heartbeat(t1)
	r.heartbeat(t2)
	r.complete(t1, "r1")
	if j := r.state(j1, job.Done, 1); j.Result != "r1" {
		t.Fatalf("%s result = %q, want r1", j1, j.Result)
	}
	r.state(j3, job.Running, 1)
	r.heartbeat(t3)
	r.complete(t3, "r3")
	if j := r.state(j3, job.Done, 1); j.Result != "r3" {
		t.Fatalf("%s result = %q, want r3", j3, j.Result)
	}
	r.complete(t4, "r4")
	r.complete(t2, "r2")
	for id, want := range map[job.ID]string{j2: "r2", j4: "r4"} {
		if j := r.state(id, job.Done, 1); j.Result != want {
			t.Fatalf("%s result = %q, want %q", id, j.Result, want)
		}
	}
}

// Ticket 3: the same holds over two restarts in a row.
func TestTwoRestartsKeepLeasesApart(t *testing.T) {
	r := newRig(t)
	var tasks []Task
	for i := 0; i < 3; i++ {
		r.submit(3)
		r.submit(3)
		tasks = append(tasks, r.claim("a"), r.claim("b"))
		r.advance(time.Second)
		r.restart()
	}
	for i, task := range tasks {
		r.heartbeat(task)
		r.complete(task, "out-"+string(task.Job))
		for _, other := range tasks[i+1:] {
			r.state(other.Job, job.Running, 1)
		}
	}
	for _, task := range tasks {
		if j := r.state(task.Job, job.Done, 1); j.Result != "out-"+string(task.Job) {
			t.Fatalf("%s result = %q", task.Job, j.Result)
		}
	}
}

// Ticket 3: leases stay apart across a restart when jobs before it were
// retried, finished or failed, so more leases were handed out than there are
// jobs or running leases.
func TestRestartKeepsRetriedLeasesApart(t *testing.T) {
	r := newRig(t)
	a, b, c := r.submit(3), r.submit(3), r.submit(3)
	ta := r.claim("w1")
	tb := r.claim("w2")
	if err := r.b.Fail(b, tb.Token, "flaky"); err != nil {
		t.Fatal(err)
	}
	r.complete(r.claim("w3"), "c")
	r.advance(11 * time.Second)
	tb = r.claim("w4")
	r.restart()
	d := r.submit(3)
	td := r.claim("w5")
	r.heartbeat(ta)
	r.heartbeat(tb)
	r.heartbeat(td)
	r.complete(tb, "b")
	r.state(d, job.Running, 1)
	r.complete(td, "d")
	r.state(a, job.Running, 1)
	r.complete(ta, "a")
	for id, want := range map[job.ID]string{a: "a", b: "b", c: "c", d: "d"} {
		if j := r.job(id); j.State != job.Done || j.Result != want {
			t.Fatalf("%s: %s with result %q, want done with %q", id, j.State, j.Result, want)
		}
	}
}

// Ticket 3: a report quoting another job's lease is refused and changes
// neither job.
func TestReportForOtherJobRefused(t *testing.T) {
	r := newRig(t)
	j1, j2 := r.submit(3), r.submit(3)
	t1 := r.claim("w1")
	t2 := r.claim("w2")
	r.refused(j2, t1)
	r.refused(j1, t2)
	r.complete(t1, "one")
	r.complete(t2, "two")
	if a, b := r.job(j1), r.job(j2); a.Result != "one" || b.Result != "two" {
		t.Fatalf("results %q, %q; want one, two", a.Result, b.Result)
	}
}

// Ticket 3: over HTTP a report against the wrong job is a 409.
func TestReportForOtherJobIs409OverHTTP(t *testing.T) {
	r := newRig(t)
	j1, j2 := r.submit(3), r.submit(3)
	t1 := r.claim("w1")
	r.claim("w2")
	h := Handler(r.b)
	req := httptest.NewRequest(http.MethodPost, "/jobs/"+string(j2)+"/complete", strings.NewReader(`{"token":"`+t1.Token+`","result":"x"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("complete of %s with %s's lease: %d %s, want 409", j2, j1, rec.Code, rec.Body)
	}
	r.state(j1, job.Running, 1)
	r.state(j2, job.Running, 1)
}

// Ticket "after a restart": a timed-out attempt keeps its backoff and the
// old lease stays refused.
func TestRestartAfterTimeout(t *testing.T) {
	r := newRig(t)
	id := r.submit(3)
	old := r.claim("w1")
	r.timeOut(1)
	r.restart()
	r.state(id, job.Pending, 1)
	r.refused(id, old)
	r.advance(5 * time.Second)
	r.noClaim("w2")
	r.advance(6 * time.Second)
	cur := r.claim("w2")
	r.restart()
	r.refused(id, old)
	r.complete(cur, "fine")
	r.state(id, job.Done, 2)
}

// Ticket "after a restart": a job that ran out of attempts by timing out is
// still dead, with the same error.
func TestRestartAfterTimeoutsKillJob(t *testing.T) {
	r := newRig(t)
	id := r.submit(2)
	r.claim("w1")
	r.timeOut(1)
	r.advance(11 * time.Second)
	r.claim("w2")
	r.timeOut(1)
	before := r.state(id, job.Dead, 2)
	r.restart()
	after := r.state(id, job.Dead, 2)
	if after.LastError != "lease expired" || !reflect.DeepEqual(before, after) {
		t.Fatalf("after restart %+v, before %+v", after, before)
	}
	r.advance(time.Hour)
	r.noClaim("w3")
}
