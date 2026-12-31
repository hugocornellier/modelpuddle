package work

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// ErrBusy means that another edit job, or another Puddle, is using the local model.
var ErrBusy = errors.New("another job is using the local model on this computer; try again later")

// LockFile is the file that an edit job locks, one per user of the computer. It is outside
// PUDDLE_HOME on purpose: two homes still share one graphics card.
func LockFile() string { return fmt.Sprintf("/tmp/puddle-work-%d.lock", os.Getuid()) }

// lockJob takes the lock or returns ErrBusy at once. The system frees it when the process
// ends, however it ends, so a dead job never blocks the next one. The file stays.
func lockJob(file string) (release func(), err error) {
	fd, err := unix.Open(file, unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, fmt.Errorf("could not open the lock %s: %w", file, err)
	}
	for {
		err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB)
		if !errors.Is(err, unix.EINTR) {
			break
		}
	}
	if err != nil {
		unix.Close(fd)
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrBusy
		}
		return nil, fmt.Errorf("could not lock %s: %w", file, err)
	}
	return func() { unix.Close(fd) }, nil
}

// keepFile marks the folder of a job whose copy the caller asked to keep.
const keepFile = "keep"

// sweep removes the copies of jobs that were killed before they could. The caller holds the
// lock, so no job is running.
func sweep(home string) {
	dirs, _ := filepath.Glob(filepath.Join(home, "work", "edit", "*"))
	for _, dir := range dirs {
		if _, err := os.Lstat(filepath.Join(dir, keepFile)); err == nil {
			continue
		}
		_ = (&workcopy{job: dir, hiddenAt: filepath.Join(dir, "hidden")}).remove()
	}
}
