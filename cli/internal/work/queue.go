package work

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/unix"
)

// The queue of edit jobs is a folder beside the lock that keeps two jobs apart. Each queued job
// is a process of its own that waits with a numbered ticket in there and holds a lock on it. It
// starts when nobody is before it and the job that runs has ended. Nothing else runs the queue:
// a process that dies frees its ticket, whatever killed it, and those behind it move up.

// ticket is a place in the queue.
type ticket struct {
	file string
	fd   int
}

// takeTicket takes the place behind all others.
func takeTicket(lock string) (*ticket, error) {
	dir := lock + ".queue"
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("could not open the queue: %w", err)
	}
	var st unix.Stat_t
	if err := unix.Lstat(dir, &st); err != nil {
		return nil, fmt.Errorf("could not open the queue %s: %w", dir, err)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR || int(st.Uid) != os.Getuid() {
		return nil, fmt.Errorf("could not open the queue: %s is not a folder of yours", dir)
	}
	// One at a time, and only for the moment that this takes.
	turn, err := lockFile(filepath.Join(dir, "turn"), unix.LOCK_EX)
	if err != nil {
		return nil, fmt.Errorf("could not lock the queue: %w", err)
	}
	defer unlock(turn)
	last := 0
	for _, n := range tickets(dir) {
		if held(ticketFile(dir, n)) {
			last = n
		} else {
			_ = os.Remove(ticketFile(dir, n)) // its process was killed
		}
	}
	t := &ticket{file: ticketFile(dir, last+1)}
	if t.fd, err = lockFile(t.file, unix.LOCK_EX); err != nil {
		return nil, fmt.Errorf("could not join the queue: %w", err)
	}
	return t, nil
}

func ticketFile(dir string, n int) string { return filepath.Join(dir, fmt.Sprintf("%09d", n)) }

// tickets are the numbers in the queue, the first one first.
func tickets(dir string) []int {
	entries, _ := os.ReadDir(dir) // sorted
	var all []int
	for _, e := range entries {
		if n, err := strconv.Atoi(e.Name()); err == nil && n > 0 {
			all = append(all, n)
		}
	}
	return all
}

// before are the tickets of the living jobs that start before the one with this ticket.
func before(file string) []string {
	own, _ := strconv.Atoi(filepath.Base(file))
	var files []string
	for _, n := range tickets(filepath.Dir(file)) {
		if other := ticketFile(filepath.Dir(file), n); n < own && held(other) {
			files = append(files, other)
		}
	}
	return files
}

// wait returns with the lock of the job that runs once it is this one's turn.
func (t *ticket) wait(ctx context.Context, lock string) (release func(), err error) {
	for _, file := range before(t.file) {
		fd, err := unix.Open(file, unix.O_RDONLY|unix.O_CLOEXEC, 0)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			err = flockUntil(ctx, fd, unix.LOCK_SH)
		}
		if err != nil {
			return nil, fmt.Errorf("could not wait in the queue: %w", err)
		}
		unlock(fd)
	}
	fd, err := openLock(lock)
	if err == nil {
		err = flockUntil(ctx, fd, unix.LOCK_EX)
	}
	if err != nil {
		return nil, fmt.Errorf("could not wait for the lock: %w", err)
	}
	return func() { unlock(fd) }, nil
}

// leave gives up the place.
func (t *ticket) leave() {
	_ = os.Remove(t.file)
	unlock(t.fd)
}

// flockUntil is flock that gives up, and closes fd, when ctx ends.
func flockUntil(ctx context.Context, fd, how int) error {
	done := make(chan error, 1)
	go func() { done <- flock(fd, how) }()
	select {
	case err := <-done:
		if err != nil {
			unix.Close(fd)
		}
		return err
	case <-ctx.Done():
		go func() {
			<-done
			unlock(fd)
		}()
		return ctx.Err()
	}
}
