// Package workbench is the shell's public surface: the extension registry a
// module contributes to and the context a contribution reads.
//
// The implementation lives in workbench/slot; this package re-exports it so
// modules depend on "workbench" rather than on the internal pieces of the
// shell, and so a future shell can change the internals without touching every
// feature.
package workbench

import (
	"poietica/internal/contract"
	"poietica/internal/workbench/slot"
)

// Registry is the slot registry.
type Registry = slot.Registry

// Contribution is one contribution to a slot.
type Contribution = slot.Contribution

// SlotContext is the read-only context passed to contributions.
type SlotContext = slot.Context

// Source says who contributed.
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

// NewContext builds a slot context.
func NewContext(thread contract.ThreadID, workspace contract.WorkspaceID, values map[string]string) SlotContext {
	return slot.ContextFrom(thread, workspace, values)
}
