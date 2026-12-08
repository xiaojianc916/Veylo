package view

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/contract"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

type SidebarNav struct {
	Label   string
	Icon    icon.Name
	Active  bool
	OnClick func()
}

// SidebarEntry is one row of the thread list: a header, a thread, or the "more"
// row that expands a project.
type SidebarEntry struct {
	// ID is the row's key: the thread ID for a chat row, the group for a
	// header, "more:<group>" for the expander.
	ID        contract.ThreadID
	Kind      string // header, chat, more
	Title     string
	Pinned    bool
	Archived  bool
	UpdatedAt time.Time
	Busy      bool
	// When is the row's relative time, formatted by the owner.
	When string
}

// Sidebar is the conversation's section of the window sidebar: the navigation
// rows, the project and thread list, and its search. The shell owns the region
// and its footer; the feature owns what goes in the section.
//
// Entries and Nav are data the owner refreshes; the signals here are the state
// widgets and the view follow: the search text, the list's place and the
// selected row.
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
	// OnAction runs after a thread menu choice: rename, pin, unpin, archive,
	// restore, export or delete.
	OnAction func(kind string, id contract.ThreadID)
}

// NewSidebar returns the section's state with its signals made.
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
							s.Height(t.Size.ControlSM), s.FontSize(t.Text.Label.Size), s.Padding(0, t.Space.Px8),
							s.Radius(t.Radius.Control), s.Background(t.Color.Bg.Input),
							s.BorderWidth(t.Border.Default), s.BorderColor(t.Color.Border.Default),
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

// threadList draws the rows; the list owns selection and scroll.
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
	if m.List != nil {
		list.TrackScroll(m.List)
	}
	// A selection the user makes opens its thread, as the list's own
	// selection changed before 1.0. The first apply is the route's current
	// row, which is already open.
	first := true
	ui.Watch(func() contract.ThreadID { return selected.Get() }, func(id contract.ThreadID, _ contract.ThreadID) {
		if first {
			first = false
			return
		}
		m.activate(id)
	})
}

// activate runs the action of the row with the given key.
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

// entryRow draws one row of the thread list: a header, the thread, or the
// expander.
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
	t := theme.T()
	b := ui.ButtonBase().Style(
		s.Height(32), s.Width(s.Fill), s.Radius(t.Radius.Control), s.Padding(0, t.Space.Px8),
		s.Gap(t.Space.Px8), s.Align(s.Center),
		s.Hover(s.Background(t.Color.State.Hover)),
		s.When(active, s.Background(t.Color.State.SelectedInactive)),
	).Label(label)
	b.Children(func() {
		ui.Icon(icon.SVG(iconName)).Style(s.FontSize(t.Size.IconMD), s.TextColor(t.Color.Fg.Muted))
		ui.Text(label).Style(s.FontSize(t.Text.Label.Size), s.TextColor(t.Color.Fg.Default), s.Grow(1))
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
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
