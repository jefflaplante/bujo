package store

import (
	"errors"
	"fmt"

	"github.com/jefflaplante/aegis-plugin-sdk/lock"
)

// LockWait bounds how long Lock waits for another bujo process to finish.
var LockWait = lock.DefaultWait

// Lock takes an exclusive lock on the data directory so that only one bujo
// process reads and changes the journal at a time: Conduit may run several
// tool calls at once, and the CLI can run beside it. The lock is an flock on
// the directory itself, so no lock file ends up in the journal's git history.
// It is released by the returned function, or when the process exits. A
// directory that does not exist yet is not locked.
func (s *Store) Lock() (unlock func(), err error) {
	unlock, err = lock.Acquire(s.Dir, LockWait)
	if errors.Is(err, lock.ErrBusy) {
		return nil, fmt.Errorf("journal %s is busy: another bujo command is still running", s.Dir)
	}
	return unlock, err
}
