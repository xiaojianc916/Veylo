// Package workbench is the shell's public surface: the extension registry a
// module contributes to and the context a contribution reads.
//
// The implementation lives in workbench/slot; this package re-exports it so
// modules depend on "workbench" rather than on the shell's internals.
package workbench

import (
	"veylo/internal/contract"
	"veylo/internal/workbench/slot"
)

type Registry = slot.Registry

type Contribution = slot.Contribution

type SlotContext = slot.Context

type Source = slot.Source

// Slot source values.
const (
	Builtin = slot.Builtin
	Bundled = slot.Bundled
	Plugin  = slot.Plugin
)

// Cardinality kinds.
const (
	Many     = slot.Many
	One      = slot.One
	Overflow = slot.Overflow
	PerKey   = slot.PerKey
)

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return slot.New() }

func NewContext(thread contract.ThreadID, workspace contract.WorkspaceID, values map[string]string) SlotContext {
	return slot.ContextFrom(thread, workspace, values)
}
