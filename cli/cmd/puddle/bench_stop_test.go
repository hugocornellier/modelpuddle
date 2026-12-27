package main

import (
	"context"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// The first stop signal closes drain and keeps the context alive (even though main's own
// context is cancelled by it); the second cancels the context.
func TestBenchStopFirstSignalDrainsSecondCancels(t *testing.T) {
	sigs := make(chan os.Signal, 2)
	released := false
	saved := benchSignals
	benchSignals = func() (<-chan os.Signal, func()) { return sigs, func() { released = true } }
	defer func() { benchSignals = saved }()
	parent, cancelParent := context.WithCancel(context.Background())
	var out syncBuffer
	ctx, drain, release := benchStop(parent, &out)
	sigs <- syscall.SIGTERM
	cancelParent()
	select {
	case <-drain:
	case <-time.After(5 * time.Second):
		t.Fatal("the first signal did not close drain")
	}
	time.Sleep(20 * time.Millisecond)
	if ctx.Err() != nil {
		t.Fatal("the first signal cancelled the run")
	}
	sigs <- syscall.SIGTERM
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the second signal did not cancel")
	}
	release()
	if !released || !strings.Contains(out.String(), "Stopping after the current run, its repair round and its upload.") || !strings.Contains(out.String(), "Stopping now.") {
		t.Fatalf("released %v, output %q", released, out.String())
	}
}

// release without any signal stops listening and cancels the context.
func TestBenchStopRelease(t *testing.T) {
	saved := benchSignals
	released := false
	benchSignals = func() (<-chan os.Signal, func()) { return make(chan os.Signal), func() { released = true } }
	defer func() { benchSignals = saved }()
	ctx, drain, release := benchStop(context.Background(), &syncBuffer{})
	release()
	release()
	select {
	case <-drain:
		t.Fatal("release closed drain")
	default:
	}
	if ctx.Err() == nil || !released {
		t.Fatal("release did not cancel and stop listening")
	}
}
