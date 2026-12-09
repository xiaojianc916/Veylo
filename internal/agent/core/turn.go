package core

import (
	"errors"
	"fmt"
	"time"
)

// TurnPhase is the observable phase of one turn. It mirrors ZCode's
// TurnPhase: every step goes through input processing, a model request,
// streaming, tool scheduling, execution, aggregation and completion.
type TurnPhase string

const (
	PhaseIdle               TurnPhase = "idle"
	PhaseProcessingInput    TurnPhase = "processing_input"
	PhaseAwaitingModel      TurnPhase = "awaiting_model_response"
	PhaseStreaming          TurnPhase = "streaming"
	PhaseSchedulingTools    TurnPhase = "scheduling_tools"
	PhaseExecutingTools     TurnPhase = "executing_tools"
	PhaseAwaitingPermission TurnPhase = "awaiting_permission"
	PhaseAggregatingResults TurnPhase = "aggregating_results"
	PhaseCompleting         TurnPhase = "completing"
	PhaseError              TurnPhase = "error"
)

// String implements fmt.Stringer.
func (p TurnPhase) String() string { return string(p) }

// TurnState is the machine's snapshot.
type TurnState struct {
	Turn      TurnID
	Phase     TurnPhase
	Step      int
	StartedAt time.Time
	// Error is set when the machine entered PhaseError.
	Error string
}

// transitions is the legal edge set. It is deliberately small: a phase that
// can jump anywhere gives the UI and recovery no invariant to rely on.
func transitions(from TurnPhase) []TurnPhase {
	switch from {
	case PhaseIdle:
		return []TurnPhase{PhaseProcessingInput}
	case PhaseProcessingInput:
		return []TurnPhase{PhaseAwaitingModel, PhaseError}
	case PhaseAwaitingModel:
		return []TurnPhase{PhaseStreaming, PhaseError}
	case PhaseStreaming:
		return []TurnPhase{PhaseSchedulingTools, PhaseCompleting, PhaseError}
	case PhaseSchedulingTools:
		return []TurnPhase{PhaseExecutingTools, PhaseCompleting, PhaseError}
	case PhaseExecutingTools:
		return []TurnPhase{PhaseAwaitingPermission, PhaseAggregatingResults, PhaseError}
	case PhaseAwaitingPermission:
		return []TurnPhase{PhaseExecutingTools, PhaseError}
	case PhaseAggregatingResults:
		return []TurnPhase{PhaseAwaitingModel, PhaseCompleting, PhaseError}
	case PhaseCompleting, PhaseError:
		return []TurnPhase{PhaseIdle}
	}
	return nil
}

// ErrInvalidPhaseTransition reports an illegal transition.
var ErrInvalidPhaseTransition = errors.New("invalid turn phase transition")

// TurnMachine guards one turn's phase transitions. It is not shared between
// goroutines; the loop owns it and mirrors the phase into LiveState.
type TurnMachine struct {
	state TurnState
	now   func() time.Time
}

// NewTurnMachine starts a turn in ProcessingInput, the only phase reachable
// from Idle.
func NewTurnMachine(turn TurnID) *TurnMachine {
	m := &TurnMachine{now: time.Now}
	m.state = TurnState{Turn: turn, Phase: PhaseIdle, StartedAt: m.now()}
	return m
}

// State returns a copy.
func (m *TurnMachine) State() TurnState { return m.state }

// Phase returns the current phase.
func (m *TurnMachine) Phase() TurnPhase { return m.state.Phase }

// CanTransition reports whether to is reachable from the current phase.
func (m *TurnMachine) CanTransition(to TurnPhase) bool {
	for _, allowed := range transitions(m.state.Phase) {
		if allowed == to {
			return true
		}
	}
	return false
}

// Transition moves to to, or returns ErrInvalidTurnPhase. Step is recorded for
// the next phase so a state dump explains which model step was in flight.
func (m *TurnMachine) Transition(to TurnPhase, step int) error {
	if !m.CanTransition(to) {
		return fmt.Errorf("%w: %s → %s", ErrInvalidPhaseTransition, m.state.Phase, to)
	}
	m.state.Phase = to
	m.state.Step = step
	if to == PhaseError {
		m.state.Error = "turn failed"
	}
	return nil
}

// Fail records a reason and enters PhaseError. A machine already in Error is
// left alone, so the first failure wins.
func (m *TurnMachine) Fail(reason string) {
	if m.state.Phase == PhaseError {
		return
	}
	m.state.Phase = PhaseError
	m.state.Error = reason
}

// Reset returns a completed/error machine to idle, ready for another turn.
func (m *TurnMachine) Reset(turn TurnID) {
	m.state = TurnState{Turn: turn, Phase: PhaseIdle, StartedAt: m.now()}
}
