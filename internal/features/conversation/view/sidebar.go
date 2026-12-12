package view

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/contract"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

type SidebarNav struct {
	Label   string
	Icon    icon.Name
	Active  bool
	OnClick func()
}

type SidebarEntry struct {
	ID        contract.ThreadID
	Kind      string
	Title     string
	Pinned    bool
	Archived  bool
	UpdatedAt time.Time
	Busy      bool
	When      string
}

type Sidebar struct {
	Nav                                []SidebarNav
	Projects                           string
	SearchHint                         string
	SearchLabel, FilterLabel, NewLabel string

	Entries  []SidebarEntry
	List     *ui.ScrollState
	Selected *ui.Signal[contract.ThreadID]

	Search       *ui.Signal[string]
	SearchOpen   *ui.Signal[bool]
	ShowArchived *ui.Signal[bool]

	OnSearch func()
	OnFilter func()
	OnNew    func()

	OnOpenThread func(id contract.ThreadID)
	OnMore       func(id contract.ThreadID)
	OnAction     func(kind string, id contract.ThreadID)
}

func NewSidebar() *Sidebar {
	return &Sidebar{
		List:         ui.NewScrollState(),
		Selected:     ui.NewSignal[contract.ThreadID](""),
		Search:       ui.NewSignal(""),
		SearchOpen:   ui.NewSignal(false),
		ShowArchived: ui.NewSignal(false),
	}
}

func (m *Sidebar) View() ui.Element {
	t := theme.T()
	root := ui.Column().Style(s.Width(s.Percent(100)), s.Height(s.Fill))
	root.Children(func() {
		ui.Column().Style(s.Padding(t.Space.Px8), s.Gap(t.Space.Px2)).Children(func() {
			for _, nav := range m.Nav {
				navRow(nav.Label, nav.Icon, nav.Active, nav.OnClick)
			}
		})
		ui.Row().Style(s.Padding(12, 8, 4, 8), s.Gap(2), s.Align(s.Center)).Children(func() {
			ui.Text(m.Projects).Style(s.FontSize(t.Text.Label.Size), s.TextColor(t.Color.Fg.Muted), s.Grow(1))
			iconButton(icon.Search, m.SearchLabel, m.SearchOpen, m.OnSearch)
			iconButton(icon.Filter, m.FilterLabel, m.ShowArchived, m.OnFilter)
			iconButton(icon.Plus, m.NewLabel, nil, m.OnNew)
		})
		if m.SearchOpen != nil && m.Search != nil {
			ui.Show(m.SearchOpen, func() {
				ui.Row().Style(s.Padding(0, 8, 6, 8)).Children(func() {
					ui.TextInputBase(m.Search).
						Placeholder(m.SearchHint).
						Style(
							s.Grow(1), s.Height(t.Size.ControlSM), s.FontSize(t.Text.Label.Size), s.Padding(0, t.Space.Px8),
							s.Radius(t.Radius.Control), s.Background(t.Color.Bg.Input),
							s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default),
							s.PlaceholderColor(t.Color.Fg.Subtle),
						).
						Label(m.SearchHint)
				})
			})
		}
		m.threadList()
	})
	return root
}

func (m *Sidebar) threadList() {
	items := m.Entries
	selected := m.Selected
	if selected == nil {
		selected = ui.NewSignal[contract.ThreadID]("")
	}
	list := ui.List(items, func(e SidebarEntry) contract.ThreadID { return e.ID }, func(entry SidebarEntry, _ ui.ListRow) {
		m.entryRow(entry)
	})
	list.Style(s.Grow(1), s.Padding(0, 8), s.Gap(2))
	list.RowLabel(func(e SidebarEntry) string { return e.Title })
	list.Header(func(e SidebarEntry) bool { return e.Kind == "header" })
	list.Select(selected)
	t := theme.T()
	list.SelectionColor(t.Color.State.SelectedInactive)
	list.SelectionTextColor(t.Color.Fg.Default)
	if m.List != nil {
		list.TrackScroll(m.List)
	}
	first := true
	ui.Watch(func() contract.ThreadID { return selected.Get() }, func(id contract.ThreadID, _ contract.ThreadID) {
		if first {
			first = false
			return
		}
		m.activate(id)
	})
}

func (m *Sidebar) activate(id contract.ThreadID) {
	for _, entry := range m.Entries {
		if entry.ID != id {
			continue
		}
		switch entry.Kind {
		case "chat":
			if m.OnOpenThread != nil {
				m.OnOpenThread(entry.ID)
			}
		case "more":
			if m.OnMore != nil {
				m.OnMore(entry.ID)
			}
		}
		return
	}
}

func (m *Sidebar) entryRow(entry SidebarEntry) {
	t := theme.T()
	switch entry.Kind {
	case "header":
		ui.Row().Style(s.Height(32), s.Padding(0, 8), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(icon.SVG(icon.Folder)).Style(s.FontSize(15), s.TextColor(t.Color.Fg.Muted))
			ui.Text(entry.Title).Style(s.FontSize(13), s.TextColor(t.Color.Fg.Default), s.SingleLine(true), s.Grow(1))
		})
		return
	case "more":
		row := ui.Row().Style(
			s.Height(28), s.Padding(0, 8, 0, 32), s.Align(s.Center),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(t.Color.State.SelectedInactive)),
		)
		row.OnClick(func() {
			if m.OnMore != nil {
				m.OnMore(entry.ID)
			}
		})
		row.Children(func() {
			ui.Text(entry.Title).Style(s.FontSize(12), s.TextColor(t.Color.Fg.Muted), s.SingleLine(true))
		})
		return
	}
	r := ui.Row().Style(
		s.Height(32), s.Radius(10), s.Padding(0, 8, 0, 32), s.Gap(8), s.Align(s.Center),
		s.Hover(s.Background(t.Color.State.SelectedInactive)),
	)
	r.Children(func() {
		ui.Text(entry.Title).Style(s.FontSize(13), s.SingleLine(true), s.TextColor(t.Color.Fg.Default), s.Grow(1))
		ui.Show(func() bool { return entry.Busy }, func() {
			ui.Spinner().Style(s.FontSize(12))
		})
		ui.Show(func() bool { return !entry.Busy && entry.Pinned }, func() {
			ui.Icon(icon.SVG(icon.Pin)).Style(s.FontSize(12), s.TextColor(t.Color.Fg.Subtle))
		})
		ui.Text(entry.When).Style(s.FontSize(10), s.TextColor(t.Color.Fg.Subtle), s.SingleLine(true))
	})
	r.ContextMenu(func(menu *ui.Menu) {
		id := entry.ID
		onAction := func(kind string) {
			if m.OnAction != nil {
				m.OnAction(kind, id)
			}
		}
		menu.Item("Rename…").OnClick(func() { onAction("rename") })
		label := "Pin"
		if entry.Pinned {
			label = "Unpin"
		}
		menu.Item(label).OnClick(func() {
			kind := "pin"
			if entry.Pinned {
				kind = "unpin"
			}
			onAction(kind)
		})
		arch := "Archive"
		if entry.Archived {
			arch = "Restore"
		}
		menu.Item(arch).OnClick(func() {
			kind := "archive"
			if entry.Archived {
				kind = "restore"
			}
			onAction(kind)
		})
		menu.Separator()
		menu.Item("Export as Markdown…").OnClick(func() { onAction("export") })
		menu.Item("Delete…").OnClick(func() { onAction("delete") })
	})
}

func navRow(label string, iconName icon.Name, active bool, onClick func()) {
	comp.NavRow(comp.NavRowProps{Label: label, Icon: iconName, Active: active, OnClick: onClick})
}

func iconButton(name icon.Name, label string, active *ui.Signal[bool], onClick func()) {
	t := theme.T()
	attrs := []s.Attr{
		s.Width(t.Size.ControlSM), s.Height(t.Size.ControlSM), s.Radius(t.Radius.Control),
		s.Align(s.Center), s.Justify(s.Center),
		s.Hover(s.Background(t.Color.State.Hover)),
	}
	if active != nil {
		attrs = append(attrs, s.When(active, s.Background(t.Color.State.SelectedInactive)))
	}
	b := ui.ButtonBase().Style(attrs...).Label(label).Tooltip(label)
	b.Children(func() {
		ink := t.Color.Fg.Muted
		if active != nil && active.Peek() {
			ink = t.Color.Fg.Default
		}
		ui.Icon(icon.SVG(name)).Style(s.FontSize(t.Size.IconSM), s.TextColor(ink))
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
}
