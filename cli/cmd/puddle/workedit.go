package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"modelpuddle.com/puddle/internal/ollama"
	"modelpuddle.com/puddle/internal/provider"
	"modelpuddle.com/puddle/internal/tui"
	"modelpuddle.com/puddle/internal/work"
)

// exitCode ends the program with that code; what there was to say has been printed.
type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit code %d", int(e)) }

// workEditFlags are the flags that make puddle work an edit job instead of a chat.
var workEditFlags = []string{"--brief", "--check", "--check-limit", "--claims", "--compact-at", "--detach", "--draft-requests", "--draft-tokens", "--files", "--first-reply-tokens", "--fit", "--fit-reply", "--hide", "--keep", "--limit", "--no-claims", "--no-summary", "--protect", "--queue", "--stale-requests", "--steps", "--verify"}

func isWorkEdit(args []string) bool {
	return len(args) > 1 && args[0] == "work" && slices.ContainsFunc(args[1:], func(arg string) bool {
		name, _, _ := strings.Cut(arg, "=")
		return slices.Contains(workEditFlags, name)
	})
}

// workLock keeps two edit jobs apart. Tests use their own.
var workLock = work.LockFile()

// workEditOptions are the command's arguments.
type workEditOptions struct {
	job              work.Job
	brief            string // the file with the brief, or -
	model, ollamaURL string
	fit, help        bool
	noClaims         bool // the default, kept for callers that still say it
	start            bool // --detach: start the job and do not wait for it
	detached         bool // --detached: this is the process that --detach started
}

func parseWorkEdit(args []string) (workEditOptions, error) {
	var o workEditOptions
	texts := map[string]*string{"--brief": &o.brief, "--check": &o.job.Check, "--verify": &o.job.Verify, "--model": &o.model, "--ollama-url": &o.ollamaURL, "--steps": &o.job.Steps}
	lists := map[string]*[]string{"--files": &o.job.Files, "--protect": &o.job.Protect, "--hide": &o.job.Hide}
	limits := map[string]*time.Duration{"--limit": &o.job.Limit, "--check-limit": &o.job.CheckLimit}
	counts := map[string]*int{"--draft-requests": &o.job.DraftRequests, "--draft-tokens": &o.job.DraftTokens, "--stale-requests": &o.job.StaleRequests, "--first-reply-tokens": &o.job.FirstReplyTokens, "--compact-at": &o.job.CompactAt}
	switches := map[string]*bool{"--keep": &o.job.Keep, "--claims": &o.job.Claims, "--no-claims": &o.noClaims, "--no-summary": &o.job.NoSummary, "--fit-reply": &o.job.FitReply, "--fit": &o.fit, "--detach": &o.start, "--queue": &o.job.Queue, "--detached": &o.detached, "--help": &o.help, "-h": &o.help}
	for i := 0; i < len(args); i++ {
		name, value, inline := strings.Cut(args[i], "=")
		if on := switches[name]; on != nil && !inline {
			*on = true
			continue
		}
		text, list, limit, count := texts[name], lists[name], limits[name], counts[name]
		if text == nil && list == nil && limit == nil && count == nil {
			return o, fmt.Errorf("unknown argument %q for puddle work --brief", args[i])
		}
		if !inline {
			if i++; i == len(args) {
				return o, fmt.Errorf("missing value for %s", name)
			}
			value = args[i]
		}
		if value == "" {
			return o, fmt.Errorf("missing value for %s", name)
		}
		switch {
		case text != nil:
			*text = value
		case list != nil:
			*list = append(*list, value)
		case count != nil:
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 {
				return o, fmt.Errorf("%s needs a whole number, 0 for never", name)
			}
			if *count = n; n == 0 {
				*count = -1
			}
		default:
			d, err := time.ParseDuration(value)
			if err != nil || d <= 0 {
				return o, fmt.Errorf("%s needs a time such as 90s or 20m", name)
			}
			*limit = d
		}
	}
	if s := o.job.Steps; s != "" && s != work.StepsSmall && s != work.StepsOff {
		return o, fmt.Errorf("--steps is %s or %s", work.StepsSmall, work.StepsOff)
	}
	if err := work.CheckCompactAt(o.job.CompactAt); err != nil {
		return o, err
	}
	if o.job.Queue && !o.start {
		return o, errors.New("--queue needs --detach")
	}
	o.job.Claims = o.job.Claims && !o.noClaims
	return o, nil
}

// runWorkEdit runs puddle work --brief. Standard output gets exactly one line, the result;
// progress goes to standard error.
func runWorkEdit(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	o, err := parseWorkEdit(args)
	if o.help {
		fmt.Fprint(stdout, usage())
		return nil
	}
	if o.fit {
		return o.runFit(ctx, err, stdout, stderr)
	}
	if o.detached {
		o.brief = "-"
	} else if o.start && err == nil {
		return o.detach(ctx, args, stdin, stdout, stderr)
	}
	var res work.Result
	var own *work.Detached // the job, when it runs on its own
	// The result is printed first: stopping Puddle's own engine can take a while.
	stop, release := func() {}, func() {}
	defer func() { stop(); release() }()
	if err == nil {
		err = o.prepare(stdin)
	}
	if err != nil {
		res = work.Result{Status: work.StatusError, Error: err.Error()}
	} else {
		o.job.Log, o.job.Lock = stderr, workLock
		// The next job, which may be waiting for this one, needs the engine too.
		o.job.Hold = func(free func()) { release = free }
		if o.detached {
			o.job.Log = io.Discard // standard error is the job's log too
			o.job.Started = func(job work.Detached) error {
				err := letGo(job)
				if err == nil {
					own = &job
				}
				return err
			}
		}
		o.job.Connect = func(ctx context.Context) (string, string, error) {
			session, model, err := connectWork(ctx, o.job.Home, o.ollamaURL, o.model, stderr)
			if session != nil {
				stop = session.Stop
			}
			if err != nil {
				return "", "", err
			}
			return session.URL, model, nil
		}
		res = work.RunJob(ctx, o.job)
	}
	if own == nil {
		fmt.Fprintln(stdout, res.Line())
	} else if err := own.SaveResult(res); err != nil {
		fmt.Fprintln(stderr, "could not save the result:", err)
	}
	if code := work.ExitCode(res.Status); code != 0 {
		return exitCode(code)
	}
	return nil
}

// runFit runs puddle work --fit: one line with the model and the hardest work to give it.
func (o workEditOptions) runFit(ctx context.Context, err error, stdout, stderr io.Writer) error {
	fit := work.Fit{Level: work.LevelNone}
	var session *provider.Session
	if err == nil && o.start {
		err = errors.New("--fit answers at once; it does not take --detach")
	}
	if err == nil && (o.brief != "" || o.job.Check != "" || o.job.Verify != "") {
		err = errors.New("--fit only names the model; it does not take a brief or a check")
	}
	if err == nil {
		var home, model string
		if home, err = puddleHome(); err == nil {
			session, model, err = connectWork(ctx, home, o.ollamaURL, o.model, stderr)
		}
		if err == nil {
			fit, err = work.FitOf(model)
		}
	}
	if err != nil {
		fit.Error = err.Error()
	}
	fmt.Fprintln(stdout, fit.Line())
	if session != nil {
		session.Stop()
	}
	switch {
	case errors.Is(err, work.ErrBusy):
		return exitCode(work.ExitCode(work.StatusBusy))
	case err != nil:
		return exitCode(work.ExitCode(work.StatusError))
	}
	return nil
}

// prepare reads the brief and fills in the folders.
func (o *workEditOptions) prepare(stdin io.Reader) error {
	if o.brief == "" || o.job.Check == "" {
		return errors.New("puddle work needs both --brief and --check")
	}
	var b []byte
	var err error
	if o.brief == "-" {
		b, err = io.ReadAll(stdin)
	} else {
		b, err = os.ReadFile(o.brief)
	}
	if err != nil {
		return fmt.Errorf("--brief: %w", err)
	}
	o.job.Brief = string(b)
	if o.job.Repo, err = os.Getwd(); err != nil {
		return err
	}
	o.job.Home, err = puddleHome()
	return err
}

// connectWork opens the saved engine without asking anything and chooses the model. The
// session is returned with an error too when it was opened, so that it can be stopped.
func connectWork(ctx context.Context, home, url, want string, stderr io.Writer) (*provider.Session, string, error) {
	session, err := provider.Ensure(ctx, home, url, strings.NewReader(""), stderr, false, false)
	if err != nil {
		// Puddle's own engine serves one Puddle at a time.
		if strings.Contains(err.Error(), "already in use by another Puddle window") {
			err = work.ErrBusy
		}
		return nil, "", err
	}
	models, err := provider.Probe(ctx, session.URL)
	if err != nil {
		return session, "", ollama.FriendlyError(err)
	}
	model, err := work.ChooseModel(models, want, tui.LastUsedModel(home))
	return session, model, err
}
