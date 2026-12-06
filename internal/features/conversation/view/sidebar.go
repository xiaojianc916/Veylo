package view

import (
	"time"

	"github.com/egoist/mygo/ui"

	"veylo/internal/contract"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

// SidebarNav is one navigation row above the thread list.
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
	// Busy marks the thread whose turn is running.
	Busy bool
	// When is the row's relative time, formatted by the owner.
	When string
}

// Sidebar is the conversation's section of the window sidebar: the navigation
// rows, the project and thread list, and its search. The shell owns the region
// and its footer; the feature owns what goes in the section.
type Sidebar struct {
	Nav                                []SidebarNav
	Projects                           string
	SearchHint                         string
	SearchLabel, FilterLabel, NewLabel string

	Entries []SidebarEntry
	List    *ui.ListState
	// Selected is the list's selected row; the owner writes it back after a
	// click, so it must be a pointer that survives the frame.
	Selected *int

	Search       *string
	SearchOpen   bool
	ShowArchived bool

	OnSearch func()
	OnFilter func()
	OnNew    func()

	OnOpenThread func(id contract.ThreadID)
	OnMore       func(id contract.ThreadID)
	// OnAction runs after a thread menu choice: rename, pin, unpin, archive,
	// restore, export or delete.
	OnAction func(kind string, id contract.ThreadID)
}

// View draws the sidebar section.
func (m *Sidebar) View(c *ui.Context) ui.Element {
	t := theme.T(c)
	root := ui.Column(c).WidthPercent(100).FillHeight()
	root.Children(func() {
		ui.Column(c).Padding(t.Space.Px8).Gap(t.Space.Px2).Children(func() {
			for _, nav := range m.Nav {
				item := nav
				navRow(c, item.Label, item.Icon, item.Active, item.OnClick)
			}
		})
		ui.Row(c).Padding(12, 8, 4, 8).Gap(2).AlignItems(ui.Center).Children(func() {
			ui.Text(c, m.Projects).FontSize(t.Text.Label.Size).TextColor(t.Color.Fg.Muted).Grow(1)
			iconButton(c, icon.Search, m.SearchLabel, m.SearchOpen, m.OnSearch)
			iconButton(c, icon.Filter, m.FilterLabel, m.ShowArchived, m.OnFilter)
			iconButton(c, icon.Plus, m.NewLabel, false, m.OnNew)
		})
		if m.SearchOpen && m.Search != nil {
			ui.Row(c).Padding(0, 8, 6, 8).Children(func() {
				field := ui.TextInputBase(c, m.Search).Height(t.Size.ControlSM).
					FontSize(t.Text.Label.Size).Padding(0, t.Space.Px8).
					Radius(t.Radius.Control).Background(t.Color.Bg.Input).
					Border(t.Border.Default, t.Color.Border.Default).
					Placeholder(m.SearchHint).PlaceholderColor(t.Color.Fg.Subtle).
					Label(m.SearchHint)
				_ = field
			})
		}
		m.threadList(c)
	})
	return root
}

// threadList draws the rows; the widget keeps the selection and scroll.
func (m *Sidebar) threadList(c *ui.Context) {
	items := m.Entries
	list := m.List
	if list == nil {
		list = &ui.ListState{}
	}
	t := theme.T(c)
	list.Key = func(i int) any { return string(items[i].ID) }
	list.Label = func(i int) string { return items[i].Title }
	list.Header = func(i int) bool { return items[i].Kind == "header" }
	list.SelectionColor = t.Color.State.SelectedInactive
	list.SelectionTextColor = t.Color.Fg.Default
	widget := ui.List(c, list, len(items)).Grow(1).Padding(0, 8).Gap(2).
		Rows(func(row ui.ListRow) {
			if row.Index < 0 || row.Index >= len(items) {
				return
			}
			entry := items[row.Index]
			ct := row.Context
			ctT := theme.T(ct)
			switch entry.Kind {
			case "header":
				ui.Row(ct).Height(32).Padding(0, 8).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(ct, icon.SVG(icon.Folder)).FontSize(15).TextColor(ctT.Color.Fg.Muted)
					ui.Text(ct, entry.Title).FontSize(13).TextColor(ctT.Color.Fg.Default).SingleLine().Grow(1)
				})
				return
			case "more":
				rowEl := ui.Row(ct).Height(28).Padding(0, 8, 0, 32).AlignItems(ui.Center).
					Cursor(ui.CursorPointer)
				if rowEl.Hovered() {
					rowEl.Background(ctT.Color.State.SelectedInactive)
				}
				if rowEl.Clicked() && m.OnMore != nil {
					m.OnMore(entry.ID)
				}
				rowEl.Children(func() {
					ui.Text(ct, entry.Title).FontSize(12).TextColor(ctT.Color.Fg.Muted).SingleLine()
				})
				return
			}
			color := ctT.Color.Fg.Default
			r := ui.Row(ct).Height(32).Radius(10).Padding(0, 8, 0, 32).Gap(8).
				AlignItems(ui.Center)
			if row.Hovered() && !row.Emphasized() {
				r.Background(ctT.Color.State.SelectedInactive)
			}
			r.Children(func() {
				ui.Text(ct, entry.Title).FontSize(13).SingleLine().TextColor(color).Grow(1)
				if entry.Busy {
					ui.Spinner(ct).FontSize(12)
				} else if entry.Pinned {
					ui.Icon(ct, icon.SVG(icon.Pin)).FontSize(12).TextColor(ctT.Color.Fg.Subtle)
				}
				tc := ctT.Color.Fg.Subtle
				if row.Emphasized() {
					tc = ctT.Color.Fg.Default
				}
				ui.Text(ct, entry.When).FontSize(10).
					TextColor(tc).SingleLine()
			})
			r.ContextMenu(func(menu *ui.Menu) {
				id := entry.ID
				if menu.Item("Rename…").Chosen() && m.OnAction != nil {
					m.OnAction("rename", id)
				}
				label := "Pin"
				if entry.Pinned {
					label = "Unpin"
				}
				if menu.Item(label).Chosen() && m.OnAction != nil {
					kind := "pin"
					if entry.Pinned {
						kind = "unpin"
					}
					m.OnAction(kind, id)
				}
				arch := "Archive"
				if entry.Archived {
					arch = "Restore"
				}
				if menu.Item(arch).Chosen() && m.OnAction != nil {
					kind := "archive"
					if entry.Archived {
						kind = "restore"
					}
					m.OnAction(kind, id)
				}
				menu.Separator()
				if menu.Item("Export as Markdown…").Chosen() && m.OnAction != nil {
					m.OnAction("export", id)
				}
				if menu.Item("Delete…").Chosen() && m.OnAction != nil {
					m.OnAction("delete", id)
				}
			})
		})
	if widget.Changed() && m.Selected != nil {
		index := *m.Selected
		if index >= 0 && index < len(items) {
			entry := items[index]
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
		}
	}
}

// navRow is one navigation row of the sidebar.
func navRow(c *ui.Context, label string, iconName icon.Name, active bool, onClick func()) {
	t := theme.T(c)
	b := ui.ButtonBase(c).Height(32).FillWidth().Radius(t.Radius.Control).
		Padding(0, t.Space.Px8).Gap(t.Space.Px8).AlignItems(ui.Center).Label(label)
	switch {
	case active:
		b.Background(t.Color.State.SelectedInactive)
	case b.Hovered():
		b.Background(t.Color.State.Hover)
	}
	b.Children(func() {
		ui.Icon(c, icon.SVG(iconName)).FontSize(t.Size.IconMD).TextColor(t.Color.Fg.Muted)
		ui.Text(c, label).FontSize(t.Text.Label.Size).TextColor(t.Color.Fg.Default).Grow(1)
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
}

// iconButton is one small sidebar icon control.
func iconButton(c *ui.Context, name icon.Name, label string, active bool, onClick func()) {
	t := theme.T(c)
	b := ui.ButtonBase(c).Size(t.Size.ControlSM, t.Size.ControlSM).Radius(t.Radius.Control).
		Center().Label(label).Tooltip(label)
	if active {
		b.Background(t.Color.State.SelectedInactive)
	} else if b.Hovered() {
		b.Background(t.Color.State.Hover)
	}
	b.Children(func() {
		ink := t.Color.Fg.Muted
		if active {
			ink = t.Color.Fg.Default
		}
		ui.Icon(c, icon.SVG(name)).FontSize(t.Size.IconSM).TextColor(ink)
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
}
