package core

import (
	"errors"
	"fmt"
	"time"
)

// ErrorType classifies a runtime failure. The set mirrors ZCode's CoreError
// taxonomy; callers switch on the type instead of matching strings.
type ErrorType string

const (
	ErrSessionNotFound      ErrorType = "session_not_found"
	ErrSessionCorrupted     ErrorType = "session_corrupted"
	ErrTurnNotFound         ErrorType = "turn_not_found"
	ErrTurnInProgress       ErrorType = "turn_in_progress"
	ErrInvalidTurnPhase     ErrorType = "invalid_turn_phase"
	ErrModel                ErrorType = "model_error"
	ErrModelTimeout         ErrorType = "model_timeout"
	ErrModelRateLimited     ErrorType = "model_rate_limited"
	ErrModelContextExceeded ErrorType = "model_context_exceeded"
	ErrToolNotFound         ErrorType = "tool_not_found"
	ErrToolExecution        ErrorType = "tool_execution_failed"
	ErrToolTimeout          ErrorType = "tool_timeout"
	ErrToolCancelled        ErrorType = "tool_cancelled"
	ErrPermissionDenied     ErrorType = "permission_denied"
	ErrPermissionTimeout    ErrorType = "permission_timeout"
	ErrInvalidTransition    ErrorType = "invalid_state_transition"
	ErrEventOutOfOrder      ErrorType = "event_out_of_order"
	ErrStorage              ErrorType = "storage_error"
	ErrConfiguration        ErrorType = "configuration_error"
	ErrCanceled             ErrorType = "canceled"
	ErrUnknown              ErrorType = "unknown_error"
)

// CoreError is a typed runtime error with recovery hints. Every layer wraps
// failures in this shape so the turn loop can decide whether to retry, compact,
// ask, or stop without inspecting provider-specific strings.
type CoreError struct {
	Type        ErrorType
	Code        string
	Message     string
	Cause       error
	Context     map[string]any
	Recoverable bool
	Retryable   bool
	Timestamp   time.Time
}

// Error implements error.
func (e *CoreError) Error() string {
	if e == nil {
		return ""
	}
	if e.Cause != nil && e.Message != "" {
		return e.Message + ": " + e.Cause.Error()
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return string(e.Type)
}

// Unwrap exposes the cause to errors.Is / errors.As.
func (e *CoreError) Unwrap() error { return e.Cause }

// NewError builds a typed error.
func NewError(typ ErrorType, message string, cause error) *CoreError {
	return &CoreError{
		Type:        typ,
		Code:        string(typ),
		Message:     message,
		Cause:       cause,
		Recoverable: true,
		Retryable:   isRetryableType(typ),
		Timestamp:   time.Now(),
	}
}

// Errorf builds a typed error with a formatted message.
func Errorf(typ ErrorType, format string, args ...any) *CoreError {
	return NewError(typ, fmt.Sprintf(format, args...), nil)
}

// WithContext attaches structured context for diagnostics.
func (e *CoreError) WithContext(k string, v any) *CoreError {
	if e.Context == nil {
		e.Context = map[string]any{}
	}
	e.Context[k] = v
	return e
}

// IsCoreError reports whether err is or wraps a *CoreError.
func IsCoreError(err error) bool {
	var ce *CoreError
	return errors.As(err, &ce)
}

// ErrorTypeOf returns the classified type, or ErrUnknown.
func ErrorTypeOf(err error) ErrorType {
	var ce *CoreError
	if errors.As(err, &ce) {
		return ce.Type
	}
	return ErrUnknown
}

// IsRetryable reports whether err is a typed retryable error.
func IsRetryable(err error) bool {
	var ce *CoreError
	return errors.As(err, &ce) && ce.Retryable
}

// IsRecoverable reports whether err is a typed recoverable error.
func IsRecoverable(err error) bool {
	var ce *CoreError
	return errors.As(err, &ce) && ce.Recoverable
}

func isRetryableType(t ErrorType) bool {
	switch t {
	case ErrModel, ErrModelTimeout, ErrModelRateLimited, ErrToolTimeout, ErrToolExecution:
		return true
	}
	return false
}
