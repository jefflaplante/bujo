//go:build unix

package store

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
)

// LockWait bounds how long Lock waits for another bujo process to finish.
var LockWait = 10 * time.Second

// Lock takes an exclusive lock on the data directory so that only one bujo
// process reads and changes the journal at a time: Conduit may run several
// tool calls at once, and the CLI can run beside it. The lock is an flock on
// the directory itself, so no lock file ends up in the journal's git history.
// It is released by the returned function, or when the process exits. A
// directory that does not exist yet is not locked.
func (s *Store) Lock() (unlock func(), err error) {
	f, err := os.Open(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return func() {}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("locking %s: %w", s.Dir, err)
	}
	deadline := time.Now().Add(LockWait)
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() {
				_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				f.Close()
			}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			f.Close()
			if errors.Is(err, syscall.EWOULDBLOCK) {
				return nil, fmt.Errorf("journal %s is busy: another bujo command is still running", s.Dir)
			}
			return nil, fmt.Errorf("locking %s: %w", s.Dir, err)
		}
		time.Sleep(25 * time.Millisecond)
	}
}
