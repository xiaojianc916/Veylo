package workbench

import (
	"veylo/internal/contract"
	"veylo/internal/workbench/slot"
)

type Registry = slot.Registry

type Contribution = slot.Contribution

type SlotContext = slot.Context

type Source = slot.Source

const (
	Builtin = slot.Builtin
	Bundled = slot.Bundled
	Plugin  = slot.Plugin
)

const (
	Many     = slot.Many
	One      = slot.One
	Overflow = slot.Overflow
	PerKey   = slot.PerKey
)

func NewRegistry() *Registry { return slot.New() }

func NewContext(thread contract.ThreadID, workspace contract.WorkspaceID, values map[string]string) SlotContext {
	return slot.ContextFrom(thread, workspace, values)
}
