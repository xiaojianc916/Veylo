package automation

// ValidationCode is a stable reason a job was refused. The module owns the
// code; the view owns the wording (plan §3.11: errors reach the UI as codes,
// not sentences).
type ValidationCode string

const (
	ErrTitle     ValidationCode = "title_required"
	ErrPrompt    ValidationCode = "prompt_required"
	ErrWorkspace ValidationCode = "workspace_required"
	ErrSchedule  ValidationCode = "unknown_schedule"
	ErrInterval  ValidationCode = "interval_too_short"
	ErrMode      ValidationCode = "unknown_mode"
	ErrTime      ValidationCode = "bad_time"
)

// ValidationError is returned when a form cannot be saved. Arg carries the
// offending value for codes that name one.
type ValidationError struct {
	Code ValidationCode
	Arg  string
}

// Error implements error with the code, which is stable for logs and tests.
func (e *ValidationError) Error() string { return "automation: " + string(e.Code) }
