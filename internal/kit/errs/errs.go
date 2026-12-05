// Package errs defines the error vocabulary shared by modules.
//
// Callers classify failures with errors.Is against the sentinels below rather
// than matching message text, and wrap them with E to add context without
// losing the class:
//
//	if _, err := store.Get(ctx, ref); errors.Is(err, errs.ErrNotFound) { … }
package errs

import (
	"errors"
	"fmt"
)

// Sentinels. A module wraps one of these and never invents a parallel set.
var (
	// ErrNotFound: the requested row, file or value does not exist.
	ErrNotFound = errors.New("not found")
	// ErrExists: creating the item would overwrite one that exists.
	ErrExists = errors.New("already exists")
	// ErrInvalid: the caller passed a value that fails validation.
	ErrInvalid = errors.New("invalid argument")
	// ErrDenied: policy or the user refused the operation.
	ErrDenied = errors.New("denied")
	// ErrUnsupported: the platform or backend cannot do this at all.
	ErrUnsupported = errors.New("unsupported")
	// ErrConflict: the operation raced with another change.
	ErrConflict = errors.New("conflict")
	// ErrClosed: the resource has been closed.
	ErrClosed = errors.New("closed")
	// ErrExpired: a deadline passed before the operation completed.
	ErrExpired = errors.New("expired")
	// ErrReadOnly: the store was opened for reading only.
	ErrReadOnly = errors.New("read only")
)

// E annotates err with context. When err is nil it returns nil, so call sites
// can use it in the last return position without a nil check:
//
//	return errs.E(err, "blob %s", ref)
func E(err error, format string, args ...any) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", fmt.Sprintf(format, args...), err)
}

// Newf creates an error with a class and a message:
//
//	return errs.Newf(errs.ErrInvalid, "port %d", p)
func Newf(class error, format string, args ...any) error {
	return fmt.Errorf("%w: %s", class, fmt.Sprintf(format, args...))
}

// Is is errors.Is, re-exported so call sites only import this package.
func Is(err, target error) bool { return errors.Is(err, target) }

// As is errors.As.
func As(err error, target any) bool { return errors.As(err, target) }
