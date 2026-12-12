package automation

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

type ValidationError struct {
	Code ValidationCode
	Arg  string
}

func (e *ValidationError) Error() string { return "automation: " + string(e.Code) }
