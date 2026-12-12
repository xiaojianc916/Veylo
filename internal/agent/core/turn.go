package core

import (
	"errors"
	"fmt"
	"time"
)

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

func (p TurnPhase) String() string { return string(p) }

type TurnState struct {
	Turn      TurnID
	Phase     TurnPhase
	Step      int
	StartedAt time.Time
	Error     string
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

var ErrInvalidPhaseTransition = errors.New("invalid turn phase transition")

type TurnMachine struct {
	state TurnState
	now   func() time.Time
}

func NewTurnMachine(turn TurnID) *TurnMachine {
	m := &TurnMachine{now: time.Now}
	m.state = TurnState{Turn: turn, Phase: PhaseIdle, StartedAt: m.now()}
	return m
}

func (m *TurnMachine) State() TurnState { return m.state }

func (m *TurnMachine) Phase() TurnPhase { return m.state.Phase }

func (m *TurnMachine) CanTransition(to TurnPhase) bool {
	for _, allowed := range transitions(m.state.Phase) {
		if allowed == to {
			return true
		}
	}
	return false
}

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

func (m *TurnMachine) Fail(reason string) {
	if m.state.Phase == PhaseError {
		return
	}
	m.state.Phase = PhaseError
	m.state.Error = reason
}

func (m *TurnMachine) Reset(turn TurnID) {
	m.state = TurnState{Turn: turn, Phase: PhaseIdle, StartedAt: m.now()}
}
