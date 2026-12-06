package view

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

// The dock tab labels this module contributes.
func DockTitleFiles() string    { return locales.WsDockFiles() }
func DockTitleReview() string   { return locales.WsDockReview() }
func DockTitleTerminal() string { return locales.WsDockTerminal() }

// DockFiles draws the workspace tree, its selected preview and the branch. It
// is the file pane of the auxiliary dock; the shell owns the tab around it.
func (m *Model) DockFiles(c *ui.Context) ui.Element {
	t := theme.T(c)
	root := ui.Column(c).Fill().Padding(t.Space.Px12).Gap(t.Space.Px8)
	root.Children(func() {
		ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
			comp.Icon(c, comp.IconProps{Name: icon.Folder, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
			name := m.Name
			if name == "" && m.Root != "" {
				name = baseName(m.Root)
			}
			if name == "" {
				name = locales.WsNoWorkspaceTitle()
			}
			comp.Text(c, comp.TextProps{Text: name, Style: t.Text.Label, Color: t.Color.Fg.Default}).Grow(1).MaxLines(1)
			if m.Branch != "" {
				comp.Badge(c, comp.BadgeProps{Label: m.Branch, Tone: comp.RoleNeutral})
			}
			if refresh := comp.IconButton(c, comp.IconButtonProps{
				Icon: icon.Refresh, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: locales.WsDockRefresh(),
			}); refresh.Clicked() && m.OnRefresh != nil {
				m.OnRefresh()
			}
		})
		if m.Root == "" {
			pattern.EmptyState(c, pattern.EmptyStateProps{
				Icon: icon.Folder, Title: locales.WsNoWorkspaceTitle(), Description: locales.WsDockPickProject(),
			})
			return
		}
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(t.Space.Px0).Children(func() {
				m.dockTreeRows(c, "", 0)
			})
		})
		if m.Preview.Path != "" && m.PreviewText != nil && *m.PreviewText != "" {
			pattern.CodeBlock(c, pattern.CodeBlockProps{
				Code: *m.PreviewText, ShowLineNumbers: true, CollapseAfter: 12,
			})
		}
	})
	return root
}

// dockTreeRows renders one loaded directory, indented by depth.
func (m *Model) dockTreeRows(c *ui.Context, dir string, depth int) {
	t := theme.T(c)
	key := dir
	if key == "" {
		key = "."
	}
	for _, entry := range m.Entries[key] {
		entry := entry
		indent := float32(depth) * 14
		row := ui.ButtonBase(c).Height(26).PaddingStart(t.Space.Px6 + indent).PaddingEnd(t.Space.Px6).
			Gap(t.Space.Px4).Radius(t.Space.Px4).AlignItems(ui.Center).Label(entry.Name)
		if m.Selected == entry.Path {
			row.Background(t.Color.Accent.Subtle)
		} else if row.Hovered() {
			row.Background(t.Color.State.Hover)
		}
		row.Children(func() {
			name := icon.File
			if entry.Dir {
				name = icon.Folder
				if m.Expanded[entry.Path] {
					name = icon.Chevron
				}
			}
			comp.Icon(c, comp.IconProps{Name: name, Size: t.Size.IconSM})
			comp.Text(c, comp.TextProps{Text: entry.Name, Style: t.Text.Body, Color: t.Color.Fg.Default}).Grow(1).MaxLines(1)
		})
		if row.Clicked() {
			if entry.Dir {
				if m.OnToggleDir != nil {
					m.OnToggleDir(entry.Path)
				}
			} else if m.OnSelectFile != nil {
				m.OnSelectFile(entry.Path)
			}
		}
		if entry.Dir && m.Expanded[entry.Path] {
			m.dockTreeRows(c, entry.Path, depth+1)
		}
	}
}

// DockReview lists the changed files over the selected diff.
func (m *Model) DockReview(c *ui.Context) ui.Element {
	t := theme.T(c)
	root := ui.Column(c).Fill().Padding(t.Space.Px12).Gap(t.Space.Px8)
	root.Children(func() {
		label := locales.WsDockChanged()
		if !m.IsGit {
			label = locales.WsDockNotGit()
		}
		comp.Text(c, comp.TextProps{Text: label, Style: t.Text.Label, Color: t.Color.Fg.Muted})
		if len(m.ReviewFiles) == 0 {
			comp.Text(c, comp.TextProps{
				Text: locales.WsDockNoChanges(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
			})
			return
		}
		ui.Column(c).Gap(t.Space.Px2).Children(func() {
			for i, file := range m.ReviewFiles {
				index, changed := i, file
				row := ui.ButtonBase(c).Height(28).Padding(0, t.Space.Px6).Gap(t.Space.Px6).
					Radius(t.Space.Px4).AlignItems(ui.Center).Label(changed.Path)
				if m.ReviewSelected == index {
					row.Background(t.Color.Accent.Subtle)
				}
				row.Children(func() {
					comp.Badge(c, comp.BadgeProps{Label: strings.TrimSpace(changed.Code), Tone: reviewTone(changed.Code)})
					comp.Text(c, comp.TextProps{
						Text: changed.Path, Style: t.Text.Caption, Color: t.Color.Fg.Default,
					}).Grow(1).MaxLines(1)
				})
				if row.Clicked() && m.OnSelectReview != nil {
					m.OnSelectReview(index)
				}
			}
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Children(func() {
				if m.Diff == "" {
					comp.Text(c, comp.TextProps{
						Text: locales.WsDockPickDiff(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
					})
					return
				}
				pattern.DiffView(c, pattern.DiffViewProps{Diff: m.Diff, ShowLineNumbers: true})
			})
		})
	})
	return root
}

// DockTerminal runs one command in the workspace and reads its output.
func (m *Model) DockTerminal(c *ui.Context) ui.Element {
	t := theme.T(c)
	root := ui.Column(c).Fill().Padding(t.Space.Px12).Gap(t.Space.Px8)
	root.Children(func() {
		if m.TerminalText == nil || strings.TrimSpace(*m.TerminalText) == "" {
			pattern.EmptyState(c, pattern.EmptyStateProps{
				Icon: icon.Terminal, Title: locales.WsDockTerminal(), Description: locales.WsDockTerminalDetail(),
			})
		} else {
			ui.Scroll(c).Grow(1).Children(func() {
				ui.Column(c).Children(func() {
					pattern.TerminalView(c, pattern.TerminalProps{Output: *m.TerminalText, Wrap: true})
				})
			})
		}
		ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
			if m.Command != nil {
				comp.Input(c, comp.InputProps{
					Value: m.Command, Placeholder: locales.WsDockCommandPlaceholder(),
					A11yName: locales.WsDockTerminal(),
				})
			}
			if m.Running {
				comp.Spinner(c, comp.SpinnerProps{})
				return
			}
			run := comp.Button(c, comp.ButtonProps{
				Label: locales.WsDockRun(), Icon: icon.Play, Variant: comp.Primary,
				Size: comp.SizeSM, Disabled: !m.Trusted,
			})
			if run.Clicked() && m.Command != nil && m.OnRun != nil {
				m.OnRun(strings.TrimSpace(*m.Command))
			}
			clear := comp.Button(c, comp.ButtonProps{
				Label: locales.WsDockClear(), Icon: icon.Close, Variant: comp.Ghost, Size: comp.SizeSM,
			})
			if clear.Clicked() && m.OnClear != nil {
				m.OnClear()
			}
		})
	})
	return root
}

// reviewTone colors a changed file's status code.
func reviewTone(code string) comp.Role {
	switch {
	case strings.Contains(code, "?"), strings.Contains(code, "A"):
		return comp.RoleSuccess
	case strings.Contains(code, "D"):
		return comp.RoleDanger
	}
	return comp.RoleWarning
}

// baseName is a path's last segment, for the dock header.
func baseName(path string) string {
	path = strings.TrimRight(path, "/\\")
	if i := strings.LastIndexAny(path, "/\\"); i >= 0 {
		return path[i+1:]
	}
	return path
}
