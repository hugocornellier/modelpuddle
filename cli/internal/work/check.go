package work

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"
)

// How much of a command's output the model sees: the start and the end, where test runners put
// their failures and their summary. Together they are the benchmark's run_tests limit.
const (
	outputHead = 4000
	outputTail = 8000
)

// headTail keeps the start and the end of what is written to it, whatever its size.
type headTail struct {
	head, tail []byte
	n          int
}

func (h *headTail) Write(p []byte) (int, error) {
	n := len(p)
	h.n += n
	if room := outputHead - len(h.head); room > 0 {
		take := min(room, len(p))
		h.head, p = append(h.head, p[:take]...), p[take:]
	}
	h.tail = append(h.tail, p...)
	if len(h.tail) > 2*outputTail {
		h.tail = append(h.tail[:0], h.tail[len(h.tail)-outputTail:]...)
	}
	return n, nil
}

func (h *headTail) String() string {
	if h.n <= outputHead+outputTail {
		return string(h.head) + string(h.tail)
	}
	return fmt.Sprintf("%s\n... (%d bytes left out) ...\n%s", h.head, h.n-outputHead-outputTail, h.tail[len(h.tail)-outputTail:])
}

var ansiCode = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)

// outcome is one run of the check or verify command.
type outcome struct {
	ok      bool
	code    int // the exit code, -1 when the command was stopped at its time limit or by a signal
	stopped bool
	output  string
	changed []string // tracked files the command changed, which were put back
}

// text tells the model how a run went.
func (o outcome) text(limit time.Duration) string {
	first := fmt.Sprintf("The tests failed (exit code %d).", o.code)
	switch {
	case o.ok:
		first = "The tests passed (exit code 0)."
	case o.stopped:
		first = fmt.Sprintf("The tests did not finish within %s and were stopped.", limit)
	}
	if o.output == "" {
		return first + " The command printed nothing."
	}
	return first + " Output:\n" + o.output
}

// failures is what a failed run of the hidden check printed, in at most limit bytes: a short
// start and mostly the end, where the failures and the summary are.
func (o outcome) failures(timeout time.Duration, limit int) string {
	text := o.output
	switch {
	case o.stopped:
		text = fmt.Sprintf("The tests did not finish within %s.\n%s", timeout, text)
	case text == "":
		text = fmt.Sprintf("The tests ended with exit code %d and printed nothing.", o.code)
	}
	const cut = "\n...\n"
	if len(text) <= limit {
		return text
	}
	head := limit / 4
	tail := limit - head - len(cut)
	return strings.ToValidUTF8(text[:head], "") + cut + strings.ToValidUTF8(text[len(text)-tail:], "")
}

// verify runs the hidden check: the hidden files are in the copy only while it runs.
func (w *workcopy) verify(ctx context.Context, command string, limit time.Duration) (outcome, error) {
	hide, err := w.showHidden(ctx)
	if err != nil {
		return outcome{}, err
	}
	o, err := w.command(ctx, command, limit)
	after, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	if e := hide(after); e != nil {
		return outcome{}, fmt.Errorf("could not take the hidden files out of the copy: %w", e)
	}
	return o, err
}

// command runs a shell command in the copy, with the copy as its working folder, and puts back
// every file it changed. There is no sandbox: the command and the code it runs can do what the
// user can. The error is not nil only when ctx ended or the copy could not be kept in order.
func (w *workcopy) command(ctx context.Context, command string, limit time.Duration) (outcome, error) {
	if err := w.accept(ctx); err != nil {
		return outcome{}, err
	}
	runCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var out headTail
	cmd := exec.CommandContext(runCtx, "/bin/sh", "-c", command)
	cmd.Dir, cmd.Env = w.dir, cleanEnv("PWD="+w.dir)
	cmd.Stdout, cmd.Stderr = &out, &out
	// As in tools.RunTests: the whole process group is stopped, and a child that keeps the
	// output open does not hold the run.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
		return os.ErrProcessDone
	}
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	// Put the files back even when the time is up: the patch still has to be made.
	after, cancelAfter := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancelAfter()
	changed, restoreErr := w.restore(after)
	if ctx.Err() != nil {
		return outcome{}, ctx.Err()
	}
	if restoreErr != nil {
		return outcome{}, restoreErr
	}
	text := strings.ToValidUTF8(ansiCode.ReplaceAllString(out.String(), ""), "?")
	text = strings.ReplaceAll(strings.ReplaceAll(text, w.dir+"/", ""), w.dir, ".")
	o := outcome{code: -1, output: strings.TrimSpace(text), changed: changed, stopped: runCtx.Err() != nil}
	var exit *exec.ExitError
	switch {
	case o.stopped:
	case err == nil || errors.Is(err, exec.ErrWaitDelay):
		o.ok, o.code = true, 0
	case errors.As(err, &exit):
		o.code = exit.ExitCode()
	default:
		return outcome{}, fmt.Errorf("the command could not start: %w", err)
	}
	return o, nil
}
