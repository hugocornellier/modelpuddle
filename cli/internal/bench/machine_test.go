package bench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"modelpuddle.com/puddle/internal/challenge"
)

func TestIsRunner(t *testing.T) {
	for cmd, want := range map[string]bool{
		"/Users/h/.puddle/engine/v0.34.4/llama-server --model /m/blobs/sha256-85e4 --port 61119":     true,
		"/opt/homebrew/Cellar/ollama/0.40.14/libexec/lib/ollama/llama-server --model x":              true,
		"/usr/local/lib/ollama/runners/metal/ollama_llama_server --model x":                          true,
		"/Applications/Ollama.app/Contents/Resources/ollama runner --model x --port 5000":            true,
		"/Applications/My Apps/Ollama.app/Contents/Resources/ollama runner --ollama-engine --port 1": true,
		"/opt/homebrew/bin/ollama serve":            false,
		"grep llama-server":                         false,
		"/usr/bin/vim llama-server.log":             false,
		"puddle bench --preset minimal":             false,
		"/bin/zsh -c ollama runner --model x":       false,
		"/Users/h/.puddle/engine/v0.34.4/ollama ps": false,
	} {
		if got := IsRunner(cmd); got != want {
			t.Errorf("IsRunner(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func TestForeignRunnersExcludesOwnEngineTree(t *testing.T) {
	procs := ParsePS(`    1     0   0.0  12000   1:02.10 /sbin/launchd
46077 75816   0.3  80000   0:04.00 /opt/homebrew/bin/ollama serve
46100 46077  95.0 5242880  10:00.00 /opt/homebrew/Cellar/ollama/0.40.14/libexec/lib/ollama/llama-server --model a
46101 46100   0.0    900   0:00.01 /opt/homebrew/Cellar/ollama/0.40.14/libexec/lib/ollama/llama-server --model nested
64918     1   0.1    912   0:32.33 /Users/h/.puddle/engine/v0.34.4/llama-server --model b --port 61119
65322 65321   0.0  40000   0:01.00 /tmp/eng-b/bin/ollama serve
65400 65322  40.0 3145728   2:00.50 /tmp/eng-b/bin/ollama runner --model c
`)
	if len(procs) != 7 || procs[1].PID != 46077 || procs[1].PPID != 75816 || procs[1].Command != "/opt/homebrew/bin/ollama serve" {
		t.Fatalf("ParsePS: %+v", procs)
	}
	if p := procs[4]; p.CPU != 0.1 || p.RSSKB != 912 || p.CPUSec != 32.33 || p.Command != "/Users/h/.puddle/engine/v0.34.4/llama-server --model b --port 61119" {
		t.Fatalf("ParsePS columns: %+v", p)
	}
	if got := ForeignRunners(procs, []int{46077}); len(got) != 2 || got[0].PID != 64918 || got[1].PID != 65400 {
		t.Fatalf("foreign with own engine 46077: %v", got)
	}
	if got := ForeignRunners(procs, nil); len(got) != 4 {
		t.Fatalf("with no own engine every runner is foreign: %v", got)
	}
}

func TestParseCPUTime(t *testing.T) {
	for in, want := range map[string]float64{"0:32.33": 32.33, "123:45.50": 7425.5, "00:00:32": 32, "01:02:03": 3723, "2-03:04:05": 2*86400 + 3*3600 + 4*60 + 5} {
		if got, err := ParseCPUTime(in); err != nil || math.Abs(got-want) > 1e-9 {
			t.Errorf("ParseCPUTime(%q) = %v %v, want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "x:10", "1-", "-1:00"} {
		if _, err := ParseCPUTime(in); err == nil {
			t.Errorf("ParseCPUTime(%q) must fail", in)
		}
	}
}

func TestCPUMeterAveragesOverTheWindow(t *testing.T) {
	m := &cpuMeter{}
	t0 := time.Unix(1000, 0)
	idle := Proc{PID: 64918, PPID: 1, CPU: 0.1, RSSKB: 912, CPUSec: 32.33}
	working := Proc{PID: 70000, CPU: 0.5, RSSKB: 2000, CPUSec: 100}
	loaded := Proc{PID: 70001, CPU: 0, RSSKB: 4 << 20, CPUSec: 5}
	fresh := Proc{PID: 70002, CPU: 50, RSSKB: 2000, CPUSec: 1}
	look := func(procs []Proc, at time.Time) ([]Runner, []int) { return classify(procs, m.measure(procs, at)) }
	busy, idlePIDs := look([]Proc{idle, working, loaded, fresh}, t0)
	if len(busy) != 2 || busy[0].PID != 70001 || busy[1].PID != 70002 || busy[1].CPU != 50 || len(idlePIDs) != 2 || idlePIDs[0] != 64918 || idlePIDs[1] != 70000 {
		t.Fatalf("first look uses ps %%cpu: busy %+v idle %v", busy, idlePIDs)
	}
	working.CPUSec += 3 // 3 s of CPU in 15 s: 20% of a core
	fresh.CPUSec += 0.15
	busy, idlePIDs = look([]Proc{idle, working, loaded, fresh}, t0.Add(15*time.Second))
	if len(busy) != 2 || busy[0].PID != 70000 || busy[0].CPU != 20 || busy[1].PID != 70001 || len(idlePIDs) != 2 || idlePIDs[0] != 64918 || idlePIDs[1] != 70002 {
		t.Fatalf("second look averages the window: busy %+v idle %v", busy, idlePIDs)
	}
	reused := Proc{PID: 70000, CPU: 0, RSSKB: 2000, CPUSec: 0.01}
	if busy, _ = look([]Proc{reused}, t0.Add(30*time.Second)); len(busy) != 0 {
		t.Fatalf("a reused PID falls back to ps %%cpu: %+v", busy)
	}
	if (Runner{CPU: 2}).IsBusy() || !(Runner{CPU: 2.01}).IsBusy() || (Runner{RSSKB: 1 << 20}).IsBusy() || !(Runner{RSSKB: 1<<20 + 1}).IsBusy() {
		t.Fatal("busy is CPU above 2% or RSS above 1 GiB")
	}
}

func TestParseLoadAndLocalPort(t *testing.T) {
	for in, want := range map[string]float64{"{ 17.91 62.69 64.38 }\n": 17.91, "0.52 0.58 0.59 1/389 1234\n": 0.52} {
		if got, err := ParseLoad(in); err != nil || got != want {
			t.Errorf("ParseLoad(%q) = %v %v", in, got, err)
		}
	}
	if _, err := ParseLoad("{ }"); err == nil {
		t.Error("empty load must fail")
	}
	for in, want := range map[string]string{
		"http://127.0.0.1:11499":   "11499",
		"http://localhost":         "11434",
		"http://[::1]:8080":        "8080",
		"http://gpu-box.lan:11434": "",
	} {
		if got := localPort(in); got != want {
			t.Errorf("localPort(%q) = %q, want %q", in, got, want)
		}
	}
}

// fakeMachine plays a scripted list of readings, then repeats the last one, on a fake clock
// that only Sleep moves.
type fakeMachine struct {
	mu       sync.Mutex
	now      time.Time
	readings []Reading
	n        int
	sleeps   []time.Duration
}

func (f *fakeMachine) sample(context.Context) (Reading, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.readings[min(f.n, len(f.readings)-1)]
	f.n++
	return r, nil
}

func (f *fakeMachine) clock() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *fakeMachine) sleep(_ context.Context, d time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
	f.sleeps = append(f.sleeps, d)
	return nil
}

func gatedSweep(t *testing.T, m *fakeMachine, runs int, maxWait time.Duration) (Options, *strings.Builder, *[]*Machine) {
	t.Helper()
	opts := fakeSweep(t.TempDir(), &sweepLog{}, Plan([]string{"a"}, []challenge.Challenge{chal("x")}, runs, 1, RunsFirst), func(Job) string { return "done" })
	opts.Sample, opts.Now, opts.Sleep, opts.MaxWait = m.sample, m.clock, m.sleep, maxWait
	opts.WatchInterval = time.Millisecond
	var recorded []*Machine
	inner := opts.Run
	opts.Run = func(ctx context.Context, j Job, w *Watch) (Line, error) {
		stop := w.Start(ctx)
		l, err := inner(ctx, j, w)
		l.Machine = stop()
		recorded = append(recorded, l.Machine)
		return l, err
	}
	var out strings.Builder
	opts.Out = &out
	return opts, &out, &recorded
}

func TestQuietGateHoldsSixtySecondsThenCarriesOverToTheNextRun(t *testing.T) {
	m := &fakeMachine{now: time.Unix(1000, 0), readings: []Reading{{Load1: 1.5}}}
	opts, out, recorded := gatedSweep(t, m, 2, DefaultMaxWait)
	lines, err := Sweep(context.Background(), opts)
	if err != nil || len(lines) != 2 {
		t.Fatal(lines, err)
	}
	if len(m.sleeps) != 4 {
		t.Fatalf("a quiet machine needs 60 s of 15 s polls before the first run, then none: slept %v", m.sleeps)
	}
	if strings.Count(out.String(), "waiting for a quiet machine") != 1 || !strings.Contains(out.String(), "quiet for 0s of the 1m0s needed") {
		t.Fatalf("output:\n%s", out.String())
	}
	for _, mach := range *recorded {
		if mach == nil || !mach.Quiet || mach.Samples < 1 || mach.LoadMedian != 1.5 || mach.Gate.TimedOut {
			t.Fatalf("machine: %+v", mach)
		}
	}
	if (*recorded)[0].Gate.WaitedMS != 60000 || (*recorded)[1].Gate.WaitedMS != 0 {
		t.Fatalf("gate waits: %+v %+v", (*recorded)[0].Gate, (*recorded)[1].Gate)
	}
}

func TestQuietGateWaitsForForeignRunnerAndOtherCPU(t *testing.T) {
	m := &fakeMachine{now: time.Unix(1000, 0), readings: []Reading{
		{Load1: 2, Busy: []Runner{{PID: 65400, CPU: 50, RSSKB: 3 << 20}}},
		{Load1: 2, Busy: []Runner{{PID: 65400, CPU: 50, RSSKB: 3 << 20}}},
		{Load1: 7.5, OtherCPU: 750, Busiest: Usage{PID: 70, CPU: 600}},
		{Load1: 3}, {Load1: 3}, {Load1: 3}, {Load1: 3}, {Load1: 3},
	}}
	opts, out, recorded := gatedSweep(t, m, 1, DefaultMaxWait)
	if _, err := Sweep(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if got := len(m.sleeps); got != 7 {
		t.Fatalf("slept %d times, want 3 busy polls then 4 quiet ones", got)
	}
	o := out.String()
	if strings.Count(o, "waiting for a quiet machine: 1 other busy model runner(s) (pid 65400: cpu 50.0%, rss 3.0 GiB)") != 1 || strings.Contains(o, "other programs use 7.5 cores") || !strings.Contains(o, "machine quiet after 1m45s") {
		t.Fatalf("output:\n%s", o)
	}
	if g := (*recorded)[0].Gate; g.TimedOut || g.WaitedMS != 105000 {
		t.Fatalf("gate: %+v", g)
	}
}

func TestQuietGateTimesOutAndFlagsTheRun(t *testing.T) {
	m := &fakeMachine{now: time.Unix(1000, 0), readings: []Reading{{Load1: 9.25, OtherCPU: 925, Busiest: Usage{PID: 70, CPU: 400}, Busy: []Runner{{PID: 64918, CPU: 12.5, RSSKB: 2048}}, Idle: []int{65727}}}}
	opts, out, recorded := gatedSweep(t, m, 1, 40*time.Second)
	lines, err := Sweep(context.Background(), opts)
	if err != nil || len(lines) != 1 || lines[0].Reason != "done" {
		t.Fatalf("the run must still go: %+v %v", lines, err)
	}
	if want := []time.Duration{15 * time.Second, 15 * time.Second, 10 * time.Second}; len(m.sleeps) != 3 || m.sleeps[2] != want[2] {
		t.Fatalf("sleeps %v, want %v", m.sleeps, want)
	}
	mach := (*recorded)[0]
	if mach.Quiet || mach.ForeignGPUProcs != 1 || mach.ForeignIdleProcs != 1 || mach.LoadMax != 9.25 || !mach.Gate.TimedOut || mach.Gate.WaitedMS != 40000 || !strings.Contains(mach.Gate.Reason, "pid 64918") || !strings.Contains(mach.Gate.Reason, "other programs use 9.2 cores") {
		t.Fatalf("machine: %+v", mach)
	}
	if !strings.Contains(out.String(), "machine still busy after 40s") || !strings.Contains(out.String(), "running anyway, the run is flagged") {
		t.Fatalf("output:\n%s", out.String())
	}
	b, _ := json.Marshal(mach)
	if want := `{"load_max":9.25,"load_median":9.25,"other_cpu_max":925,"other_cpu_median":925,"samples":`; !strings.HasPrefix(string(b), want) || !strings.HasSuffix(string(b), `,"foreign_gpu_procs":1,"foreign_idle_procs":1,"quiet":false}`) {
		t.Fatalf("machine JSON: %s", b)
	}
	if b, _ := json.Marshal(mach.Gate); string(b) != `{"waited_ms":40000,"timed_out":true,"reason":"1 other busy model runner(s) (pid 64918: cpu 12.5%, rss 2 MiB); other programs use 9.2 cores, needs below 2.0 (busiest pid 70: cpu 400.0%)"}` {
		t.Fatalf("quiet_gate JSON: %s", b)
	}
}

// psMachine is a machine sampler over fake ps output: the bench's own engine 46077 with a
// busy runner of its own, this process 500 with a busy test command, plus the foreign
// processes that rows(now) returns.
func psMachine(m *fakeMachine, rows func(now time.Time) string) func(context.Context) (Reading, error) {
	return machineSampler("http://127.0.0.1:11499", machineSys{
		load: func(context.Context) (float64, error) { return 1.5, nil },
		procs: func(context.Context) ([]Proc, error) {
			return ParsePS(`46077     1   0.3  80000   0:04.00 /opt/homebrew/bin/ollama serve
46100 46077  95.0 5242880  10:00.00 /opt/homebrew/lib/ollama/llama-server --model own
  500   300   1.0  30000   0:02.00 puddle bench --preset minimal
  501   500 900.0 900000   9:00.00 /usr/local/bin/flutter test
` + rows(m.clock())), nil
		},
		listeners: func(_ context.Context, port string) []int {
			if port != "11499" {
				return nil
			}
			return []int{46077}
		},
		now:  m.clock,
		self: 500,
	})
}

func TestMachineSamplerCountsOnlyOtherPrograms(t *testing.T) {
	start := time.Unix(1000, 0)
	m := &fakeMachine{now: start}
	sample := psMachine(m, func(now time.Time) string {
		s := now.Sub(start).Seconds()
		// The test command's own children, a detached engine of another app and a busy
		// program. Seconds of CPU time grow with the fake clock: the child at 3 cores, the
		// program at 1.5 cores, the orphan runner not at all.
		return fmt.Sprintf(`  502   501  50.0   9000   %s /usr/local/bin/dart test.dart
  900     1 100.0  50000   %s /Applications/Xcode.app/Contents/MacOS/Xcode
64918     1   0.0    912   0:32.33 /Users/h/.puddle/engine/v0.34.4/llama-server --model b
    2     0   9.0      0   0:01.00 [kworker/0:1]
`, cpuTime(10+3*s), cpuTime(100+1.5*s))
	})
	r, err := sample(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// First look: ps's own %cpu. Only Xcode counts; the engine (46077 and its runner), this
	// process (500), its test commands (501, 502) and the kernel thread do not.
	if r.OtherCPU != 100 || r.Busiest != (Usage{PID: 900, CPU: 100}) || len(r.Busy) != 0 || len(r.Idle) != 1 || r.Idle[0] != 64918 {
		t.Fatalf("first reading: %+v", r)
	}
	m.now = m.now.Add(10 * time.Second)
	if r, err = sample(context.Background()); err != nil || r.OtherCPU != 150 || r.Busiest != (Usage{PID: 900, CPU: 150}) || r.Load1 != 1.5 {
		t.Fatalf("second reading averages CPU time: %+v %v", r, err)
	}
}

// cpuTime formats seconds like ps's time column.
func cpuTime(sec float64) string {
	return fmt.Sprintf("%d:%05.2f", int(sec)/60, math.Mod(sec, 60))
}

func TestQuietGateIgnoresTheBenchsOwnLoad(t *testing.T) {
	// A large model and a heavy test suite push the load average far up; other programs use
	// little CPU, so the gate passes and the run is quiet.
	m := &fakeMachine{now: time.Unix(1000, 0), readings: []Reading{{Load1: 147, OtherCPU: 199.9}}}
	opts, out, recorded := gatedSweep(t, m, 1, DefaultMaxWait)
	if _, err := Sweep(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if len(m.sleeps) != 4 || strings.Contains(out.String(), "other programs use") {
		t.Fatalf("slept %v, output:\n%s", m.sleeps, out.String())
	}
	if mach := (*recorded)[0]; !mach.Quiet || mach.LoadMedian != 147 || mach.OtherCPUMedian != 199.9 || mach.Gate.TimedOut {
		t.Fatalf("machine: %+v", mach)
	}
}

func TestQuietGatePassesWithIdleOrphanRunners(t *testing.T) {
	m := &fakeMachine{now: time.Unix(1000, 0)}
	orphans := func(time.Time) string {
		return `64918     1   0.0    912   0:32.33 /Users/h/.puddle/engine/v0.34.4/llama-server --model b --port 61119
65727     1   0.0    928   0:28.69 /Users/h/.puddle/engine/v0.34.4/llama-server --model c --port 61140
`
	}
	opts, out, recorded := gatedSweep(t, m, 1, DefaultMaxWait)
	opts.Sample = psMachine(m, orphans)
	if _, err := Sweep(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if len(m.sleeps) != 4 || strings.Contains(out.String(), "busy model runner") {
		t.Fatalf("idle orphans must not hold the gate: slept %v, output:\n%s", m.sleeps, out.String())
	}
	mach := (*recorded)[0]
	if !mach.Quiet || mach.ForeignGPUProcs != 0 || mach.ForeignIdleProcs != 2 || mach.Gate.TimedOut || mach.Gate.WaitedMS != 60000 {
		t.Fatalf("machine: %+v", mach)
	}
}

func TestQuietGateHoldsForBusyForeignRunner(t *testing.T) {
	start := time.Unix(1000, 0)
	for _, tc := range []struct {
		name, want string
		row        func(now time.Time) string
	}{
		{"cpu", "pid 64918: cpu 33.3%", func(now time.Time) string {
			// A third of a core since the last look, whatever ps's own %cpu says.
			return fmt.Sprintf("64918     1   0.0   2048   0:%05.2f /Users/h/.puddle/engine/v0.34.4/llama-server --model b\n", 10+now.Sub(start).Seconds()/3)
		}},
		{"memory", "pid 64918: cpu 0.0%, rss 4.0 GiB", func(time.Time) string {
			return "64918     1   0.0 4194304   0:32.33 /Users/h/.puddle/engine/v0.34.4/llama-server --model b\n"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &fakeMachine{now: start}
			opts, out, recorded := gatedSweep(t, m, 1, 40*time.Second)
			opts.Sample = psMachine(m, func(now time.Time) string {
				return tc.row(now) + "65727     1   0.0    928   0:28.69 /Users/h/.puddle/engine/v0.34.4/llama-server --model c\n"
			})
			if _, err := Sweep(context.Background(), opts); err != nil {
				t.Fatal(err)
			}
			mach := (*recorded)[0]
			if !mach.Gate.TimedOut || !strings.Contains(mach.Gate.Reason, "1 other busy model runner(s) ("+tc.want) || strings.Contains(mach.Gate.Reason, "65727") || strings.Contains(mach.Gate.Reason, "46100") {
				t.Fatalf("gate: %+v\noutput:\n%s", mach.Gate, out.String())
			}
			if tc.name == "memory" && (mach.Quiet || mach.ForeignGPUProcs != 1 || mach.ForeignIdleProcs != 1) {
				t.Fatalf("machine: %+v", mach)
			}
		})
	}
}

func TestQuietGateStopsWithTheSweep(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	m := &fakeMachine{now: time.Unix(1000, 0), readings: []Reading{{Load1: 20, OtherCPU: 2000}}}
	opts, _, recorded := gatedSweep(t, m, 1, DefaultMaxWait)
	opts.Sleep = func(context.Context, time.Duration) error { cancel(); return context.Canceled }
	if _, err := Sweep(ctx, opts); !errors.Is(err, context.Canceled) || len(*recorded) != 0 {
		t.Fatalf("err %v, runs %d", err, len(*recorded))
	}
}

func TestWatchRecordsLoadAndForeignRunners(t *testing.T) {
	var mu sync.Mutex
	i := 0
	script := []Reading{{Load1: 2, OtherCPU: 10, Idle: []int{7, 11}}, {Load1: 8, OtherCPU: 500, Busy: []Runner{{PID: 7, CPU: 40}}}, {Load1: 3, OtherCPU: 30, Busy: []Runner{{PID: 7, CPU: 40}, {PID: 9, RSSKB: 2 << 20}}, Idle: []int{11}}, {Load1: 4, OtherCPU: 20.5}}
	w := &Watch{Interval: time.Millisecond, Gate: Gate{WaitedMS: 5}, Sample: func(context.Context) (Reading, error) {
		mu.Lock()
		defer mu.Unlock()
		if i >= len(script) {
			return Reading{}, errors.New("ps failed")
		}
		i++
		return script[i-1], nil
	}}
	stop := w.Start(context.Background())
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		n := i
		mu.Unlock()
		if n >= len(script) || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	m := stop()
	if m.Samples != 4 || m.LoadMax != 8 || m.LoadMedian != 3.5 || m.OtherCPUMax != 500 || m.OtherCPUMedian != 25.25 || m.ForeignGPUProcs != 2 || m.ForeignIdleProcs != 1 || m.Quiet || m.Gate.WaitedMS != 5 {
		t.Fatalf("machine: %+v", m)
	}
	if (*Watch)(nil).Start(context.Background())() != nil {
		t.Fatal("a nil watch records nothing")
	}
}

func TestWatchQuietIsTheMedianOfOtherPrograms(t *testing.T) {
	for _, tc := range []struct {
		others []float64
		quiet  bool
	}{
		{[]float64{50, 900, 100}, true}, // one busy sample does not spoil the run
		{[]float64{150, 250}, false},    // median 200 is not below 200
		{[]float64{199, 199.98}, true},
	} {
		var mu sync.Mutex
		i := 0
		w := &Watch{Interval: time.Millisecond, Sample: func(context.Context) (Reading, error) {
			mu.Lock()
			defer mu.Unlock()
			if i >= len(tc.others) {
				return Reading{}, errors.New("done")
			}
			i++
			return Reading{Load1: 100, OtherCPU: tc.others[i-1]}, nil
		}}
		stop := w.Start(context.Background())
		deadline := time.Now().Add(5 * time.Second)
		for {
			mu.Lock()
			n := i
			mu.Unlock()
			if n >= len(tc.others) || time.Now().After(deadline) {
				break
			}
			time.Sleep(time.Millisecond)
		}
		if m := stop(); m.Samples != len(tc.others) || m.Quiet != tc.quiet {
			t.Fatalf("%v: machine %+v, want quiet %v", tc.others, m, tc.quiet)
		}
	}
}

func TestRunOneRecordsMachineInRunEnd(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		return []string{testCall, stopReply}[min(i, 2)-1]
	})
	w := &Watch{Interval: time.Hour, Sample: func(context.Context) (Reading, error) { return Reading{Load1: 2.346, OtherCPU: 40.126}, nil }}
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), w)
	if err != nil {
		t.Fatal(err)
	}
	evs := events(t, line.RunDir)
	end := evs[len(evs)-1]
	m, ok := end["machine"].(map[string]any)
	if !ok || len(m) != 8 || m["foreign_idle_procs"] != float64(0) || m["load_max"] != 2.35 || m["load_median"] != 2.35 || m["other_cpu_max"] != 40.13 || m["other_cpu_median"] != 40.13 || m["samples"] != float64(1) || m["foreign_gpu_procs"] != float64(0) || m["quiet"] != true {
		t.Fatalf("run.end machine must be exactly the eight fields: %v", end["machine"])
	}
	if g, ok := end["quiet_gate"].(map[string]any); !ok || g["waited_ms"] != float64(0) || g["timed_out"] != false {
		t.Fatalf("run.end quiet_gate: %v", end["quiet_gate"])
	}
	if line.Machine == nil || !line.Machine.Quiet {
		t.Fatalf("summary line machine: %+v", line.Machine)
	}
}
