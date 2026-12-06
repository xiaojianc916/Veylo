package workbuddy

import (
	"context"

	"veylo/internal/base/db"
)

// Module is the bundled WorkBuddy extension: the service, its settings page
// and its dialogs, behind the same module contract as a feature.
//
// The composition root knows only this interface. Nothing in features,
// workbench or app refers to WorkBuddy's internals.
type Module struct {
	*Service
	UI *UI
}

// NewModule builds the service and wires its login events to the page.
func NewModule(deps Deps, uiDeps UIDeps) *Module {
	svc := New(deps)
	extensionCatalog, _ := newCatalog()
	ui := &UI{svc: svc, deps: uiDeps, catalog: extensionCatalog}
	svc.deps.EmitLogin = ui.HandleLogin
	return &Module{Service: svc, UI: ui}
}

// Name implements the module contract.
func (m *Module) Name() string { return "workbuddy" }

// Migrations implements the module contract.
func (m *Module) Migrations() []db.Migration { return Migrations() }

// Start implements the module contract. The service starts its own goroutines
// and returns immediately, which keeps the first frame fast.
func (m *Module) Start(context.Context) error {
	m.Service.Start()
	return nil
}

// Stop implements the module contract.
func (m *Module) Stop(context.Context) error {
	m.Service.Stop()
	return nil
}
