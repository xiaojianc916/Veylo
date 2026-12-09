package core_test

import (
	"errors"
	"testing"

	"veylo/internal/agent/core"
)

func TestTurnMachineLegalPath(t *testing.T) {
	m := core.NewTurnMachine(core.NewTurnID())
	if m.Phase() != core.PhaseIdle {
		t.Fatalf("initial phase = %s", m.Phase())
	}
	steps := []core.TurnPhase{
		core.PhaseProcessingInput, core.PhaseAwaitingModel, core.PhaseStreaming,
		core.PhaseSchedulingTools, core.PhaseExecutingTools, core.PhaseAggregatingResults,
		core.PhaseAwaitingModel, core.PhaseStreaming, core.PhaseCompleting,
	}
	for _, phase := range steps {
		if err := m.Transition(phase, 1); err != nil {
			t.Fatalf("transition to %s: %v", phase, err)
		}
	}
	if m.State().Phase != core.PhaseCompleting {
		t.Fatalf("state = %+v", m.State())
	}
}

func TestTurnMachineRejectsIllegalTransitions(t *testing.T) {
	m := core.NewTurnMachine(core.NewTurnID())
	err := m.Transition(core.PhaseExecutingTools, 1)
	if !errors.Is(err, core.ErrInvalidPhaseTransition) {
		t.Fatalf("err = %v", err)
	}
	if m.Phase() != core.PhaseIdle {
		t.Fatalf("illegal transition changed phase to %s", m.Phase())
	}
	if err := m.Transition(core.PhaseProcessingInput, 0); err != nil {
		t.Fatal(err)
	}
	if err := m.Transition(core.PhaseCompleting, 0); !errors.Is(err, core.ErrInvalidPhaseTransition) {
		t.Fatalf("processing_input → completing = %v", err)
	}
}

func TestTurnMachineFailAndReset(t *testing.T) {
	m := core.NewTurnMachine(core.NewTurnID())
	_ = m.Transition(core.PhaseProcessingInput, 0)
	_ = m.Transition(core.PhaseAwaitingModel, 0)
	m.Fail("provider down")
	if m.Phase() != core.PhaseError || m.State().Error != "provider down" {
		t.Fatalf("state = %+v", m.State())
	}
	// The first failure wins.
	m.Fail("something else")
	if m.State().Error != "provider down" {
		t.Fatalf("error overwritten: %+v", m.State())
	}
	m.Reset(core.NewTurnID())
	if m.Phase() != core.PhaseIdle {
		t.Fatalf("reset phase = %s", m.Phase())
	}
}
