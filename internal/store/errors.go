package store

import (
	"errors"
	"fmt"
)

// InvalidError is a mistake the caller can fix: an id that matches nothing,
// a date in the wrong form, a collection that is not there, a value that
// breaks one of the journal's rules, a journal that needs `bujo init` or
// `bujo upgrade` first. ErrRewrite is one too. Every other error from the store is a fault: a file
// that cannot be read or written, one that does not parse, a failed commit.
type InvalidError struct{ err error }

func (e *InvalidError) Error() string { return e.err.Error() }

func (e *InvalidError) Unwrap() error { return e.err }

// invalidf makes an InvalidError; the format is fmt.Errorf's.
func invalidf(format string, a ...any) error {
	return &InvalidError{fmt.Errorf(format, a...)}
}

// IsInvalid reports whether err, or an error it wraps, is a mistake the
// caller can fix.
func IsInvalid(err error) bool {
	var e *InvalidError
	var r ErrRewrite
	return errors.As(err, &e) || errors.As(err, &r)
}
