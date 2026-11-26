package bench

import (
	"context"
	"encoding/json"
	"errors"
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
	procs := ParsePS(`    1     0 /sbin/launchd
46077 75816 /opt/homebrew/bin/ollama serve
46100 46077 /opt/homebrew/Cellar/ollama/0.40.14/libexec/lib/ollama/llama-server --model a
46101 46100 /opt/homebrew/Cellar/ollama/0.40.14/libexec/lib/ollama/llama-server --model nested
64918     1 /Users/h/.puddle/engine/v0.34.4/llama-server --model b --port 61119
65322 65321 /tmp/eng-b/bin/ollama serve
65400 65322 /tmp/eng-b/bin/ollama runner --model c
`)
	if len(procs) != 7 || procs[1].PID != 46077 || procs[1].PPID != 75816 || procs[1].Command != "/opt/homebrew/bin/ollama serve" {
		t.Fatalf("ParsePS: %+v", procs)
	}
	if got := ForeignRunners(procs, []int{46077}); len(got) != 2 || got[0] != 64918 || got[1] != 65400 {
		t.Fatalf("foreign with own engine 46077: %v", got)
	}
	if got := ForeignRunners(procs, nil); len(got) != 4 {
		t.Fatalf("with no own engine every runner is foreign: %v", got)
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

func TestQuietGateWaitsForForeignRunnerAndLoad(t *testing.T) {
	m := &fakeMachine{now: time.Unix(1000, 0), readings: []Reading{
		{Load1: 2, Foreign: []int{65400}},
		{Load1: 2, Foreign: []int{65400}},
		{Load1: 7.5},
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
	if strings.Count(o, "waiting for a quiet machine: 1 other model runner(s) running (pid 65400)") != 1 || strings.Contains(o, "load average 7.5") || !strings.Contains(o, "machine quiet after 1m45s") {
		t.Fatalf("output:\n%s", o)
	}
	if g := (*recorded)[0].Gate; g.TimedOut || g.WaitedMS != 105000 {
		t.Fatalf("gate: %+v", g)
	}
}

func TestQuietGateTimesOutAndFlagsTheRun(t *testing.T) {
	m := &fakeMachine{now: time.Unix(1000, 0), readings: []Reading{{Load1: 9.25, Foreign: []int{64918}}}}
	opts, out, recorded := gatedSweep(t, m, 1, 40*time.Second)
	lines, err := Sweep(context.Background(), opts)
	if err != nil || len(lines) != 1 || lines[0].Reason != "done" {
		t.Fatalf("the run must still go: %+v %v", lines, err)
	}
	if want := []time.Duration{15 * time.Second, 15 * time.Second, 10 * time.Second}; len(m.sleeps) != 3 || m.sleeps[2] != want[2] {
		t.Fatalf("sleeps %v, want %v", m.sleeps, want)
	}
	mach := (*recorded)[0]
	if mach.Quiet || mach.ForeignGPUProcs != 1 || mach.LoadMax != 9.25 || !mach.Gate.TimedOut || mach.Gate.WaitedMS != 40000 || !strings.Contains(mach.Gate.Reason, "pid 64918") || !strings.Contains(mach.Gate.Reason, "load average 9.2") {
		t.Fatalf("machine: %+v", mach)
	}
	if !strings.Contains(out.String(), "machine still busy after 40s") || !strings.Contains(out.String(), "running anyway, the run is flagged") {
		t.Fatalf("output:\n%s", out.String())
	}
	b, _ := json.Marshal(mach)
	if want := `{"load_max":9.25,"load_median":9.25,"samples":`; !strings.HasPrefix(string(b), want) || !strings.HasSuffix(string(b), `,"foreign_gpu_procs":1,"quiet":false}`) {
		t.Fatalf("machine JSON: %s", b)
	}
	if b, _ := json.Marshal(mach.Gate); string(b) != `{"waited_ms":40000,"timed_out":true,"reason":"1 other model runner(s) running (pid 64918); load average 9.2, needs below 6"}` {
		t.Fatalf("quiet_gate JSON: %s", b)
	}
}

func TestQuietGateStopsWithTheSweep(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	m := &fakeMachine{now: time.Unix(1000, 0), readings: []Reading{{Load1: 20}}}
	opts, _, recorded := gatedSweep(t, m, 1, DefaultMaxWait)
	opts.Sleep = func(context.Context, time.Duration) error { cancel(); return context.Canceled }
	if _, err := Sweep(ctx, opts); !errors.Is(err, context.Canceled) || len(*recorded) != 0 {
		t.Fatalf("err %v, runs %d", err, len(*recorded))
	}
}

func TestWatchRecordsLoadAndForeignRunners(t *testing.T) {
	var mu sync.Mutex
	i := 0
	script := []Reading{{Load1: 2}, {Load1: 8, Foreign: []int{7}}, {Load1: 3, Foreign: []int{7, 9}}, {Load1: 4}}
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
	if m.Samples != 4 || m.LoadMax != 8 || m.LoadMedian != 3.5 || m.ForeignGPUProcs != 2 || m.Quiet || m.Gate.WaitedMS != 5 {
		t.Fatalf("machine: %+v", m)
	}
	if (*Watch)(nil).Start(context.Background())() != nil {
		t.Fatal("a nil watch records nothing")
	}
}

func TestRunOneRecordsMachineInRunEnd(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		return []string{testCall, stopReply}[min(i, 2)-1]
	})
	w := &Watch{Interval: time.Hour, Sample: func(context.Context) (Reading, error) { return Reading{Load1: 2.346}, nil }}
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), w)
	if err != nil {
		t.Fatal(err)
	}
	evs := events(t, line.RunDir)
	end := evs[len(evs)-1]
	m, ok := end["machine"].(map[string]any)
	if !ok || len(m) != 5 || m["load_max"] != 2.35 || m["load_median"] != 2.35 || m["samples"] != float64(1) || m["foreign_gpu_procs"] != float64(0) || m["quiet"] != true {
		t.Fatalf("run.end machine must be exactly the five fields: %v", end["machine"])
	}
	if g, ok := end["quiet_gate"].(map[string]any); !ok || g["waited_ms"] != float64(0) || g["timed_out"] != false {
		t.Fatalf("run.end quiet_gate: %v", end["quiet_gate"])
	}
	if line.Machine == nil || !line.Machine.Quiet {
		t.Fatalf("summary line machine: %+v", line.Machine)
	}
}
