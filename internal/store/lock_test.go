//go:build unix

package store

import (
	"strings"
	"testing"
	"time"
)

func TestLockExcludes(t *testing.T) {
	s := New(t.TempDir())
	unlock, err := s.Lock()
	if err != nil {
		t.Fatal(err)
	}

	old := LockWait
	LockWait = 100 * time.Millisecond
	defer func() { LockWait = old }()
	if _, err := s.Lock(); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("second Lock while held: err = %v, want busy", err)
	}

	unlock()
	unlock2, err := s.Lock()
	if err != nil {
		t.Fatalf("Lock after unlock: %v", err)
	}
	unlock2()
}

func TestLockMissingDir(t *testing.T) {
	unlock, err := New(t.TempDir() + "/absent").Lock()
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}
