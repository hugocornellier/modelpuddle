package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"modelpuddle.com/puddle/internal/work"
)

const waitUsage = "  puddle work --detach <the flags of puddle work --brief>  (starts the job on its own and prints its id at once)\n" +
	"  puddle work --detach --queue <...>  (when another job runs, this one is queued instead of refused, and starts by itself after those before it)\n" +
	"  puddle wait [<job> ...] [--timeout <minutes>]  (waits until the jobs have ended and prints the result line of each; without a job,\n" +
	"               the newest one of this repository; after the timeout it prints a line with \"status\":\"running\" and exits with 3)\n" +
	"  puddle wait --stop [<job> ...]  (ends the job and prints its result line)\n" +
	"               Waiting costs the calling agent one turn per call: use one long wait, not many short ones.\n"

// Exit codes of puddle wait that are not a job's own.
const (
	exitUnknownJob   = 2
	exitStillRunning = 3
	exitInterrupted  = 130
)

// waitOptions are the arguments of puddle wait.
type waitOptions struct {
	jobs       []string
	timeout    time.Duration // less than 0 is none
	stop, help bool
}

func parseWait(args []string) (waitOptions, error) {
	o := waitOptions{timeout: -1}
	for i := 0; i < len(args); i++ {
		name, value, inline := strings.Cut(args[i], "=")
		switch {
		case (name == "--help" || name == "-h") && !inline:
			o.help = true
		case name == "--stop" && !inline:
			o.stop = true
		case name == "--timeout":
			if !inline {
				if i++; i == len(args) {
					return o, errors.New("missing value for --timeout")
				}
				value = args[i]
			}
			var err error
			if o.timeout, err = parseMinutes(value); err != nil {
				return o, err
			}
		case strings.HasPrefix(args[i], "-"):
			return o, fmt.Errorf("unknown argument %q for puddle wait", args[i])
		default:
			o.jobs = append(o.jobs, args[i])
		}
	}
	return o, nil
}

// parseMinutes reads a number of minutes, or a time such as 90s, which the limits of puddle
// work take.
func parseMinutes(value string) (time.Duration, error) {
	bad := errors.New("--timeout needs a number of minutes, such as 30")
	if n, err := strconv.ParseFloat(value, 64); err == nil {
		if math.IsNaN(n) || n < 0 || n > 1e6 {
			return 0, bad
		}
		return time.Duration(n * float64(time.Minute)), nil
	}
	d, err := time.ParseDuration(value)
	if err != nil || d < 0 {
		return 0, bad
	}
	return d, nil
}

// runWait runs puddle wait. Standard output gets one line for each job, at the end, and nothing
// before. The jobs do not notice: one that is waited for goes on when the waiting stops.
func runWait(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	o, err := parseWait(args)
	if o.help {
		fmt.Fprint(stdout, "Usage:\n"+waitUsage)
		return nil
	}
	var jobs []work.Detached
	if err == nil {
		jobs, err = o.find(ctx)
	}
	if o.stop && err == nil {
		// The last one first: a queued job would start when the one before it ends.
		for _, job := range slices.Backward(jobs) {
			err = errors.Join(err, job.Stop())
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, "puddle wait:", err)
		return exitCode(exitUnknownJob)
	}
	waiting := ctx
	if o.timeout >= 0 {
		var cancel context.CancelFunc
		waiting, cancel = context.WithTimeout(ctx, o.timeout)
		defer cancel()
	}
	for _, job := range jobs {
		select {
		case <-job.Ended():
		case <-waiting.Done():
		}
	}
	if ctx.Err() != nil {
		fmt.Fprintln(stderr, "puddle wait: interrupted; a job that was running goes on")
		return exitCode(exitInterrupted)
	}
	// The exit code is that of the first job that did not pass; one that still runs comes first.
	code := 0
	for _, job := range jobs {
		if job.Running() {
			fmt.Fprintln(stdout, job.RunningLine())
			code = exitStillRunning
			continue
		}
		line, status := job.Result()
		fmt.Fprintln(stdout, line)
		if code == 0 {
			code = work.ExitCode(status)
		}
	}
	if code != 0 {
		return exitCode(code)
	}
	return nil
}

// find looks up the jobs that were named, or the newest one of this repository.
func (o waitOptions) find(ctx context.Context) ([]work.Detached, error) {
	home, err := puddleHome()
	if err == nil {
		home, err = filepath.Abs(home)
	}
	if err != nil {
		return nil, err
	}
	if len(o.jobs) == 0 {
		here, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		job, err := work.NewestJob(ctx, home, here)
		return []work.Detached{job}, err
	}
	var jobs []work.Detached
	for _, id := range o.jobs {
		job, err := work.FindJob(home, id)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, nil
}
