// Command jobqd runs the job broker.
//
//	jobqd -addr 127.0.0.1:7420 -journal /var/lib/jobqd/journal
//	jobqd -dump /var/lib/jobqd/journal
//	jobqd -submit -url http://127.0.0.1:7420 -kind thumbnail -payload img/42.png
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	jobq "example.com/jobq/src"
	"example.com/jobq/src/backoff"
	"example.com/jobq/src/clock"
	"example.com/jobq/src/job"
	"example.com/jobq/src/journal"
	"example.com/jobq/src/worker"
)

func main() {
	var (
		addr     = flag.String("addr", "127.0.0.1:7420", "listen address")
		path     = flag.String("journal", "jobqd.journal", "journal file")
		policy   = flag.String("backoff", backoff.Default.String(), "retry backoff, base*factor<=max")
		timeout  = flag.Duration("timeout", jobq.DefaultTimeout, "default lease timeout")
		attempts = flag.Int("attempts", jobq.DefaultMaxAttempts, "default max attempts")
		reap     = flag.Duration("reap", 2*time.Second, "longest wait between lease sweeps")
		dump     = flag.String("dump", "", "print the events in a journal file and exit")
		submit   = flag.Bool("submit", false, "submit one job to a running jobqd and exit")
		base     = flag.String("url", "http://127.0.0.1:7420", "jobqd URL for -submit")
		kind     = flag.String("kind", "", "job kind for -submit")
		payload  = flag.String("payload", "", "job payload for -submit")
	)
	flag.Parse()

	switch {
	case *dump != "":
		f, err := os.Open(*dump)
		if err != nil {
			log.Fatal(err)
		}
		defer f.Close()
		if err := journal.Dump(os.Stdout, f); err != nil {
			log.Fatal(err)
		}
		return
	case *submit:
		c := &worker.HTTPClient{Base: *base}
		id, err := c.Submit(job.Spec{Kind: *kind, Payload: *payload})
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(id)
		return
	}

	p, err := backoff.Parse(*policy)
	if err != nil {
		log.Fatal(err)
	}
	b, f, err := openJournal(*path, jobq.Options{
		Clock:              clock.Real{},
		Backoff:            p,
		DefaultTimeout:     *timeout,
		DefaultMaxAttempts: *attempts,
	})
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go sweep(ctx, b, *reap)

	srv := &http.Server{Addr: *addr, Handler: jobq.Handler(b), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()
	s := b.Stats()
	log.Printf("jobqd on %s: %d pending, %d running", *addr, s.Pending, s.Running)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// openJournal replays the journal file, if there is one, and keeps it open
// so new events are appended to it.
func openJournal(path string, opts jobq.Options) (*jobq.Broker, *os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, nil, err
	}
	if err := truncateTorn(f); err != nil {
		f.Close()
		return nil, nil, err
	}
	// Open reads to the end of the file before it writes anything, so new
	// events land after the replayed ones.
	opts.Journal = f
	b, err := jobq.Open(opts, f)
	if err != nil {
		f.Close()
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	return b, f, nil
}

// truncateTorn cuts the file after its last complete line, so new events
// never follow a half-written one, and rewinds it.
func truncateTorn(f *os.File) error {
	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	if cut := bytes.LastIndexByte(data, '\n') + 1; cut < len(data) {
		if err := f.Truncate(int64(cut)); err != nil {
			return err
		}
	}
	_, err = f.Seek(0, io.SeekStart)
	return err
}

// sweep expires run-out leases, waking when the broker next has work to do.
func sweep(ctx context.Context, b *jobq.Broker, most time.Duration) {
	for {
		wait := most
		if t, ok := b.NextWake(); ok {
			if d := time.Until(t); d < wait {
				wait = d
			}
		}
		if wait < 10*time.Millisecond {
			wait = 10 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if n, err := b.Reap(); err != nil {
			log.Printf("reap: %v", err)
		} else if n > 0 {
			log.Printf("expired %d lease(s)", n)
		}
	}
}
