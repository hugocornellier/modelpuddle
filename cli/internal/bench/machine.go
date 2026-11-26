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
// in a row, no busy model runner other than the bench's own engine is running and the
// 1-minute load average is below QuietLoad (checked every GatePoll, at most MaxWait). During
// the run the machine is sampled every WatchInterval; the run is quiet when no busy foreign
// runner was seen and the median load stayed below QuietLoad. A foreign runner is busy when
// it used more than BusyCPU percent of a core since the previous sample, or holds more than
// BusyRSSKB of memory (a loaded model); an idle one, such as an orphan with no model in
// memory, slows nothing and is only counted. The server uses only quiet runs for its speed
// medians.
const (
	QuietLoad      = 6.0
	QuietHold      = 60 * time.Second
	GatePoll       = 15 * time.Second
	WatchInterval  = 10 * time.Second
	DefaultMaxWait = 2 * time.Hour
	BusyCPU        = 2.0
	BusyRSSKB      = 1 << 20
)

// Reading is one look at the machine.
type Reading struct {
	Load1 float64
	// Busy lists the busy model runners outside the bench's own engine, Idle the PIDs of
	// the idle ones.
	Busy []Runner
	Idle []int
}

// Runner is a foreign model runner as one reading saw it: CPU in percent of one core,
// averaged since the previous reading, and its resident memory.
type Runner struct {
	PID   int
	CPU   float64
	RSSKB int64
}

// IsBusy reports whether the runner is doing work or holding a model in memory.
func (r Runner) IsBusy() bool { return r.CPU > BusyCPU || r.RSSKB > BusyRSSKB }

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
	// ForeignGPUProcs is how many distinct busy foreign model runners were seen during the
	// run, ForeignIdleProcs how many others were seen only idle.
	ForeignGPUProcs  int  `json:"foreign_gpu_procs"`
	ForeignIdleProcs int  `json:"foreign_idle_procs"`
	Quiet            bool `json:"quiet"`
	// Gate is recorded beside machine (run.end and summary quiet_gate), since the server
	// takes machine as exactly the fields above.
	Gate Gate `json:"-"`
}

// busyReason is why a reading is not quiet, or "" when it is.
func busyReason(r Reading, err error) string {
	if err != nil {
		return "machine check failed: " + err.Error()
	}
	var why []string
	if n := len(r.Busy); n > 0 {
		pids := make([]string, n)
		for i, p := range r.Busy {
			pids[i] = fmt.Sprintf("%d: cpu %.1f%%, rss %s", p.PID, p.CPU, formatKB(p.RSSKB))
		}
		why = append(why, fmt.Sprintf("%d other busy model runner(s) (pid %s)", n, strings.Join(pids, "; pid ")))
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
	busy, idle := map[int]bool{}, map[int]bool{}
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
		for _, p := range r.Busy {
			busy[p.PID] = true
		}
		for _, p := range r.Idle {
			idle[p] = true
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
		for p := range busy {
			delete(idle, p)
		}
		m := &Machine{Samples: len(loads), ForeignGPUProcs: len(busy), ForeignIdleProcs: len(idle), Gate: w.Gate}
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
			m.Quiet = len(busy) == 0 && med < QuietLoad
		}
		return m
	}
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

func formatKB(kb int64) string {
	if kb >= 1<<20 {
		return fmt.Sprintf("%.1f GiB", float64(kb)/(1<<20))
	}
	return fmt.Sprintf("%.0f MiB", float64(kb)/(1<<10))
}

// Proc is one process of the machine: ps's %cpu, resident memory in KiB and CPU time used.
type Proc struct {
	PID, PPID int
	CPU       float64
	RSSKB     int64
	CPUSec    float64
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
func ForeignRunners(procs []Proc, own []int) []Proc {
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
	var out []Proc
	for _, p := range procs {
		if IsRunner(p.Command) && !mine(p.PID) {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PID < out[j].PID })
	return out
}

// cpuMeter averages each runner's CPU over the time since the previous reading saw it, from
// its CPU time. A runner seen for the first time (or a reused PID) falls back to ps's own
// %cpu, which the next reading corrects.
type cpuMeter struct {
	mu   sync.Mutex
	last map[int]cpuMark
}

type cpuMark struct {
	cpuSec float64
	at     time.Time
}

func (m *cpuMeter) classify(runners []Proc, at time.Time) (busy []Runner, idle []int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := map[int]cpuMark{}
	for _, p := range runners {
		cpu := p.CPU
		if mark, ok := m.last[p.PID]; ok && at.After(mark.at) && p.CPUSec >= mark.cpuSec {
			cpu = 100 * (p.CPUSec - mark.cpuSec) / at.Sub(mark.at).Seconds()
		}
		next[p.PID] = cpuMark{p.CPUSec, at}
		r := Runner{PID: p.PID, CPU: round2(cpu), RSSKB: p.RSSKB}
		if r.IsBusy() {
			busy = append(busy, r)
		} else {
			idle = append(idle, p.PID)
		}
	}
	m.last = next
	return busy, idle
}

// machineSys is what a sampler reads from the system; tests replace it.
type machineSys struct {
	load      func(context.Context) (float64, error)
	procs     func(context.Context) ([]Proc, error)
	listeners func(context.Context, string) []int
	now       func() time.Time
}

// MachineSampler reads the 1-minute load average and the model runners outside the engine
// that serves ollamaURL, split into busy and idle. That engine is the process listening on
// the URL's port on this machine, and its runners are its descendants; for a remote URL
// every local runner is foreign.
func MachineSampler(ollamaURL string) func(context.Context) (Reading, error) {
	return machineSampler(ollamaURL, machineSys{load: loadAverage, procs: listProcs, listeners: listeners, now: time.Now})
}

func machineSampler(ollamaURL string, sys machineSys) func(context.Context) (Reading, error) {
	port := localPort(ollamaURL)
	meter := &cpuMeter{}
	return func(ctx context.Context) (Reading, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		load, err := sys.load(ctx)
		if err != nil {
			return Reading{}, err
		}
		procs, err := sys.procs(ctx)
		if err != nil {
			return Reading{}, err
		}
		var own []int
		if port != "" {
			own = sys.listeners(ctx, port)
		}
		busy, idle := meter.classify(ForeignRunners(procs, own), sys.now())
		return Reading{Load1: load, Busy: busy, Idle: idle}, nil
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
	b, err := exec.CommandContext(ctx, "ps", "-A", "-ww", "-o", "pid=,ppid=,pcpu=,rss=,time=,command=").Output()
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	return ParsePS(string(b)), nil
}

// ParsePS reads `ps -o pid=,ppid=,pcpu=,rss=,time=,command=` output.
func ParsePS(s string) []Proc {
	var out []Proc
	for _, line := range strings.Split(s, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		cpu, err3 := strconv.ParseFloat(fields[2], 64)
		rss, err4 := strconv.ParseInt(fields[3], 10, 64)
		cpuSec, err5 := ParseCPUTime(fields[4])
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil {
			continue
		}
		rest := strings.TrimSpace(line)
		for _, f := range fields[:5] {
			rest = strings.TrimSpace(rest[len(f):])
		}
		out = append(out, Proc{PID: pid, PPID: ppid, CPU: cpu, RSSKB: rss, CPUSec: cpuSec, Command: rest})
	}
	return out
}

// ParseCPUTime reads ps's time column in seconds: "0:32.33" or "123:45.67" (macOS, minutes
// and seconds) and "00:00:32" or "2-03:04:05" (Linux, optional days).
func ParseCPUTime(s string) (float64, error) {
	days := 0
	if d, rest, ok := strings.Cut(s, "-"); ok {
		n, err := strconv.Atoi(d)
		if err != nil {
			return 0, fmt.Errorf("cpu time: cannot read %q", s)
		}
		days, s = n, rest
	}
	total := 0.0
	for _, part := range strings.Split(s, ":") {
		v, err := strconv.ParseFloat(part, 64)
		if err != nil || v < 0 {
			return 0, fmt.Errorf("cpu time: cannot read %q", s)
		}
		total = total*60 + v
	}
	return float64(days)*86400 + total, nil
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
