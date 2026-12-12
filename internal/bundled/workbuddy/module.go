package workbuddy

import (
	"context"

	"github.com/egoist/mygo/ui"

	"veylo/internal/base/db"
	"veylo/internal/contract"
	"veylo/internal/workbench"
)

type Module struct {
	*Service
	UI *UI
}

func NewModule(deps Deps, uiDeps UIDeps) *Module {
	svc := New(deps)
	extensionCatalog, _ := newCatalog()
	ui := &UI{svc: svc, deps: uiDeps, catalog: extensionCatalog, state: newPageState()}
	svc.deps.EmitLogin = ui.HandleLogin
	return &Module{Service: svc, UI: ui}
}

func (m *Module) Name() string { return "workbuddy" }

func (m *Module) Contribute(r *workbench.Registry) {
	if m.UI == nil {
		return
	}
	_ = r.Add(workbench.Contribution{
		ID: "workbuddy.settings.proxy", Slot: contract.SlotSettingsPage, Key: "proxy",
		Title: m.UI.Title(), Icon: "component",
		Group: contract.GroupSettingsExtensions, Rank: 60,
		Source: workbench.Bundled,
		Render: func(_ workbench.SlotContext) ui.Element {
			m.UI.Page("proxy")
			return ui.Element{}
		},
	})
}

func (m *Module) Migrations() []db.Migration { return Migrations() }

func (m *Module) Start(context.Context) error {
	m.Service.Start()
	return nil
}

func (m *Module) Stop(context.Context) error {
	m.Service.Stop()
	return nil
}
