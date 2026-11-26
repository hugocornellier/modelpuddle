package bench

import (
	"context"
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Quiet rules for speed measurements. Before each run the sweep waits until, for QuietHold
// in a row, no model runner other than the bench's own engine is running and the 1-minute
// load average is below QuietLoad (checked every GatePoll, at most MaxWait). During the run
// the machine is sampled every WatchInterval; the run is quiet when no foreign runner was
// seen and the median load stayed below QuietLoad. The server uses only quiet runs for its
// speed medians.
const (
	QuietLoad      = 6.0
	QuietHold      = 60 * time.Second
	GatePoll       = 15 * time.Second
	WatchInterval  = 10 * time.Second
	DefaultMaxWait = 2 * time.Hour
)

// Reading is one look at the machine.
type Reading struct {
	Load1 float64
	// Foreign lists the PIDs of model runners outside the bench's own engine.
	Foreign []int
}

// Gate is how a run's quiet gate went (run.end quiet_gate).
type Gate struct {
	WaitedMS int64 `json:"waited_ms"`
	// TimedOut means the machine was still busy at --max-wait and the run went anyway.
	TimedOut bool `json:"timed_out"`
	// Reason is what was still keeping the machine busy when the gate timed out.
	Reason string `json:"reason,omitempty"`
}

// Machine is the machine record of one run (run.end "machine").
type Machine struct {
	LoadMax    float64 `json:"load_max"`
	LoadMedian float64 `json:"load_median"`
	Samples    int     `json:"samples"`
	// ForeignGPUProcs is how many distinct foreign model runners were seen during the run.
	ForeignGPUProcs int  `json:"foreign_gpu_procs"`
	Quiet           bool `json:"quiet"`
	// Gate is recorded beside machine (run.end and summary quiet_gate), since the server
	// takes machine as exactly the five fields above.
	Gate Gate `json:"-"`
}

// busyReason is why a reading is not quiet, or "" when it is.
func busyReason(r Reading, err error) string {
	if err != nil {
		return "machine check failed: " + err.Error()
	}
	var why []string
	if n := len(r.Foreign); n > 0 {
		pids := make([]string, n)
		for i, p := range r.Foreign {
			pids[i] = strconv.Itoa(p)
		}
		why = append(why, fmt.Sprintf("%d other model runner(s) running (pid %s)", n, strings.Join(pids, ", ")))
	}
	if r.Load1 >= QuietLoad {
		why = append(why, fmt.Sprintf("load average %.1f, needs below %.0f", r.Load1, QuietLoad))
	}
	return strings.Join(why, "; ")
}

// quietClock tracks how long the machine has been quiet, across the gate and the watch of
// the run before it, so a machine that stayed quiet through a run passes the next gate at
// once. A gap between readings longer than staleAfter restarts the count.
type quietClock struct {
	mu        sync.Mutex
	since, at time.Time
}

const staleAfter = GatePoll + 5*time.Second

func (c *quietClock) observe(t time.Time, quiet bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case !quiet:
		c.since = time.Time{}
	case c.since.IsZero() || t.Sub(c.at) > staleAfter:
		c.since = t
	}
	c.at = t
}

func (c *quietClock) quietFor(t time.Time) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.since.IsZero() || t.Sub(c.at) > staleAfter {
		return 0
	}
	return t.Sub(c.since)
}

// waitQuiet is the quiet gate before a run. It prints one waiting line with the reason,
// and when maxWait runs out it returns a timed-out Gate so the run goes anyway, flagged.
func (o *Options) waitQuiet(ctx context.Context, out *lockedWriter, label string) (Gate, error) {
	start := o.Now()
	waiting := false
	for {
		r, err := o.Sample(ctx)
		if ctx.Err() != nil {
			return Gate{}, ctx.Err()
		}
		t := o.Now()
		reason := busyReason(r, err)
		o.clock.observe(t, reason == "")
		waited := t.Sub(start)
		if reason == "" && o.clock.quietFor(t) >= QuietHold {
			if waiting {
				out.printf("%s: machine quiet after %s\n", label, waited.Round(time.Second))
			}
			return Gate{WaitedMS: waited.Milliseconds()}, nil
		}
		if reason == "" {
			reason = fmt.Sprintf("quiet for %s of the %s needed", o.clock.quietFor(t).Round(time.Second), QuietHold)
		}
		if waited >= o.MaxWait {
			out.printf("%s: machine still busy after %s (%s); running anyway, the run is flagged\n", label, waited.Round(time.Second), reason)
			return Gate{WaitedMS: waited.Milliseconds(), TimedOut: true, Reason: reason}, nil
		}
		if !waiting {
			out.printf("%s: waiting for a quiet machine: %s (checking every %s, up to %s)\n", label, reason, GatePoll, o.MaxWait)
			waiting = true
		}
		if err := o.Sleep(ctx, min(GatePoll, o.MaxWait-waited)); err != nil {
			return Gate{}, err
		}
	}
}

// Watch samples the machine during one run.
type Watch struct {
	Sample   func(ctx context.Context) (Reading, error)
	Interval time.Duration
	Gate     Gate
	clock    *quietClock
	now      func() time.Time
}

// Start takes a first sample before it returns, then one every Interval until the returned
// stop is called, which returns the run's machine record. A nil Watch records nothing.
func (w *Watch) Start(ctx context.Context) (stop func() *Machine) {
	if w == nil || w.Sample == nil {
		return func() *Machine { return nil }
	}
	now := w.now
	if now == nil {
		now = time.Now
	}
	ctx, cancel := context.WithCancel(ctx)
	var mu sync.Mutex
	var loads []float64
	foreign := map[int]bool{}
	take := func() {
		r, err := w.Sample(ctx)
		if err != nil {
			if ctx.Err() == nil && w.clock != nil {
				w.clock.observe(now(), false)
			}
			return
		}
		if w.clock != nil {
			w.clock.observe(now(), busyReason(r, nil) == "")
		}
		mu.Lock()
		defer mu.Unlock()
		loads = append(loads, r.Load1)
		for _, p := range r.Foreign {
			foreign[p] = true
		}
	}
	take()
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(w.Interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				take()
			}
		}
	}()
	return func() *Machine {
		cancel()
		<-done
		mu.Lock()
		defer mu.Unlock()
		m := &Machine{Samples: len(loads), ForeignGPUProcs: len(foreign), Gate: w.Gate}
		if len(loads) > 0 {
			sorted := append([]float64(nil), loads...)
			sort.Float64s(sorted)
			m.LoadMax = round2(sorted[len(sorted)-1])
			mid := len(sorted) / 2
			med := sorted[mid]
			if len(sorted)%2 == 0 {
				med = (sorted[mid-1] + sorted[mid]) / 2
			}
			m.LoadMedian = round2(med)
			m.Quiet = len(foreign) == 0 && med < QuietLoad
		}
		return m
	}
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

// Proc is one process of the machine.
type Proc struct {
	PID, PPID int
	Command   string
}

// IsRunner reports whether a command line is a model runner: llama-server (what current
// Ollama and the managed engine start per loaded model), ollama_llama_server (older Ollama)
// or "ollama runner" (Ollama's own engine). The executable may contain spaces.
func IsRunner(command string) bool {
	tokens := strings.Fields(command)
	for i := 0; i < len(tokens) && i < 6; i++ {
		exe := filepath.Base(strings.Join(tokens[:i+1], " "))
		switch strings.ToLower(exe) {
		case "llama-server", "ollama_llama_server":
			return true
		case "ollama":
			return i+1 < len(tokens) && tokens[i+1] == "runner"
		}
	}
	return false
}

// ForeignRunners lists the runners that are not the engine roots in own or below them.
func ForeignRunners(procs []Proc, own []int) []int {
	parent := map[int]int{}
	for _, p := range procs {
		parent[p.PID] = p.PPID
	}
	ours := map[int]bool{}
	for _, p := range own {
		ours[p] = true
	}
	mine := func(pid int) bool {
		for depth := 0; depth < 64 && pid > 1; depth++ {
			if ours[pid] {
				return true
			}
			next, ok := parent[pid]
			if !ok || next == pid {
				return false
			}
			pid = next
		}
		return false
	}
	var out []int
	for _, p := range procs {
		if IsRunner(p.Command) && !mine(p.PID) {
			out = append(out, p.PID)
		}
	}
	sort.Ints(out)
	return out
}

// MachineSampler reads the 1-minute load average and the model runners outside the engine
// that serves ollamaURL. That engine is the process listening on the URL's port on this
// machine, and its runners are its descendants; for a remote URL every local runner is
// foreign.
func MachineSampler(ollamaURL string) func(context.Context) (Reading, error) {
	port := localPort(ollamaURL)
	return func(ctx context.Context) (Reading, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		load, err := loadAverage(ctx)
		if err != nil {
			return Reading{}, err
		}
		procs, err := listProcs(ctx)
		if err != nil {
			return Reading{}, err
		}
		var own []int
		if port != "" {
			own = listeners(ctx, port)
		}
		return Reading{Load1: load, Foreign: ForeignRunners(procs, own)}, nil
	}
}

func localPort(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	host, port := u.Hostname(), u.Port()
	if host != "localhost" && host != "0.0.0.0" {
		if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
			return ""
		}
	}
	if port == "" {
		port = "11434"
	}
	return port
}

func loadAverage(ctx context.Context) (float64, error) {
	if runtime.GOOS == "linux" {
		b, err := os.ReadFile("/proc/loadavg")
		if err != nil {
			return 0, err
		}
		return ParseLoad(string(b))
	}
	b, err := exec.CommandContext(ctx, "sysctl", "-n", "vm.loadavg").Output()
	if err != nil {
		return 0, fmt.Errorf("load average: %w", err)
	}
	return ParseLoad(string(b))
}

// ParseLoad reads the 1-minute load from /proc/loadavg ("0.52 0.58 0.59 1/389 1234") or
// sysctl vm.loadavg ("{ 1.52 1.58 1.59 }").
func ParseLoad(s string) (float64, error) {
	fields := strings.Fields(strings.Trim(strings.TrimSpace(s), "{}"))
	if len(fields) == 0 {
		return 0, fmt.Errorf("load average: cannot read %q", s)
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, fmt.Errorf("load average: cannot read %q", s)
	}
	return v, nil
}

func listProcs(ctx context.Context) ([]Proc, error) {
	b, err := exec.CommandContext(ctx, "ps", "-A", "-ww", "-o", "pid=,ppid=,command=").Output()
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	return ParsePS(string(b)), nil
}

// ParsePS reads `ps -o pid=,ppid=,command=` output.
func ParsePS(s string) []Proc {
	var out []Proc
	for _, line := range strings.Split(s, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		if err1 != nil || err2 != nil {
			continue
		}
		rest := strings.TrimSpace(line)
		rest = strings.TrimSpace(rest[len(fields[0]):])
		rest = strings.TrimSpace(rest[len(fields[1]):])
		out = append(out, Proc{PID: pid, PPID: ppid, Command: rest})
	}
	return out
}

// listeners are the PIDs listening on a TCP port; none when lsof is missing or finds none.
func listeners(ctx context.Context, port string) []int {
	b, _ := exec.CommandContext(ctx, "lsof", "-nP", "-iTCP:"+port, "-sTCP:LISTEN", "-t").Output()
	var out []int
	for _, f := range strings.Fields(string(b)) {
		if pid, err := strconv.Atoi(f); err == nil {
			out = append(out, pid)
		}
	}
	return out
}
