package errs

import (
	"errors"
	"fmt"
)

var (
	ErrNotFound    = errors.New("not found")
	ErrExists      = errors.New("already exists")
	ErrInvalid     = errors.New("invalid argument")
	ErrDenied      = errors.New("denied")
	ErrUnsupported = errors.New("unsupported")
	ErrConflict    = errors.New("conflict")
	ErrClosed      = errors.New("closed")
	ErrExpired     = errors.New("expired")
	ErrReadOnly    = errors.New("read only")
)

func E(err error, format string, args ...any) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", fmt.Sprintf(format, args...), err)
}

func Newf(class error, format string, args ...any) error {
	return fmt.Errorf("%w: %s", class, fmt.Sprintf(format, args...))
}

func Is(err, target error) bool { return errors.Is(err, target) }

func As(err error, target any) bool { return errors.As(err, target) }
