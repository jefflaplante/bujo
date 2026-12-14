//go:build !unix

package store

// Lock is a no-op where flock is unavailable.
func (s *Store) Lock() (unlock func(), err error) { return func() {}, nil }
