package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	"modelpuddle.com/puddle/internal/work"
)

// detachLimit is the longest a detached job may take to start: it checks its arguments, asks
// git for the repository and takes the lock.
const detachLimit = time.Minute

// detach starts the job as a process of its own and prints one line once it runs. That process
// is puddle again with the same arguments and --detached. It has its own session, so neither
// the end of the caller's shell or terminal nor a signal to the caller's process group reaches
// it. A job that does not start prints its result here, as in the foreground.
func (o *workEditOptions) detach(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	line, code, err := "", 0, o.prepare(stdin)
	if err == nil {
		line, code, err = startDetached(ctx, args, o.job.Brief, stderr)
	}
	if err != nil {
		res := work.Result{Status: work.StatusError, Error: err.Error()}
		line, code = res.Line(), work.ExitCode(res.Status)
	}
	fmt.Fprintln(stdout, line)
	if code != 0 {
		return exitCode(code)
	}
	return nil
}

// startDetached returns the line the job's process printed, and its exit code when it did not
// start the job.
func startDetached(ctx context.Context, args []string, brief string, stderr io.Writer) (string, int, error) {
	self, err := os.Executable()
	if err != nil {
		return "", 0, err
	}
	read, write, err := os.Pipe()
	if err != nil {
		return "", 0, err
	}
	defer read.Close()
	// What else the caller left open, such as a pipe it reads to the end, is not for the job.
	for fd := 3; fd < 256; fd++ {
		unix.CloseOnExec(fd)
	}
	cmd := exec.Command(self, append([]string{"work", "--detached"}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(brief), write, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err = cmd.Start()
	write.Close()
	if err != nil {
		return "", 0, fmt.Errorf("could not start the job: %w", err)
	}
	limited, cancel := context.WithTimeout(ctx, detachLimit)
	defer cancel()
	release := context.AfterFunc(limited, func() { _ = cmd.Process.Kill() })
	// The job closes its end as soon as it runs, or ends.
	out, _ := io.ReadAll(read)
	release()
	out = bytes.TrimSuffix(out, []byte("\n"))
	last := string(out[bytes.LastIndexByte(out, '\n')+1:])
	var said struct{ Job, Status string }
	if json.Unmarshal([]byte(last), &said) == nil && said.Job != "" {
		return last, 0, nil
	}
	err = cmd.Wait()
	switch {
	case said.Status != "":
		return last, cmd.ProcessState.ExitCode(), nil
	case ctx.Err() != nil:
		err = errors.New("interrupted")
	case limited.Err() != nil:
		err = fmt.Errorf("the job did not start within %s", detachLimit)
	default:
		err = fmt.Errorf("the job did not start: %v", err)
	}
	return "", 0, err
}

// letGo is called in the job's process once the job runs or is in the queue: it tells the caller
// and then drops everything of the caller's. What the process prints from here on goes to the
// job's log.
func letGo(job work.Detached) error {
	null, err := os.Open(os.DevNull)
	if err != nil {
		return err
	}
	defer null.Close()
	log, err := os.OpenFile(job.Log(), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return err
	}
	defer log.Close()
	if err := errors.Join(unix.Dup2(int(null.Fd()), 0), unix.Dup2(int(log.Fd()), 2)); err != nil {
		return err
	}
	if _, err := fmt.Println(job.StartedLine()); err != nil {
		return err
	}
	return unix.Dup2(int(log.Fd()), 1)
}
