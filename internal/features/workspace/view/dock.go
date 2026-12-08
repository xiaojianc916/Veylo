package view

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

func DockTitleFiles() string    { return locales.WsDockFiles() }
func DockTitleReview() string   { return locales.WsDockReview() }
func DockTitleTerminal() string { return locales.WsDockTerminal() }

// DockFiles draws the workspace tree, its selected preview and the branch in
// the auxiliary dock; the shell owns the tab around it.
func (m *Model) DockFiles() ui.Element {
	m.ensure()
	t := theme.T()
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(t.Space.Px12), s.Gap(t.Space.Px8))
	root.Children(func() {
		ui.Row().Style(s.Gap(t.Space.Px6), s.Align(s.Center)).Children(func() {
			comp.Icon(comp.IconProps{Name: icon.Folder, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
			ui.Dynamic(func() {
				name := m.Name.Get()
				if name == "" && m.Root.Get() != "" {
					name = baseName(m.Root.Get())
				}
				if name == "" {
					name = locales.WsNoWorkspaceTitle()
				}
				comp.Text(comp.TextProps{Text: name, Style: t.Text.Label, Color: t.Color.Fg.Default}).Style(s.Grow(1), s.MaxLines(1))
			})
			ui.Dynamic(func() {
				if branch := m.Branch.Get(); branch != "" {
					comp.Badge(comp.BadgeProps{Label: branch, Tone: comp.RoleNeutral})
				}
			})
			if m.OnRefresh != nil {
				refresh := comp.IconButton(comp.IconButtonProps{
					Icon: icon.Refresh, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: locales.WsDockRefresh(),
				})
				refresh.OnClick(m.OnRefresh)
			}
		})
		ui.Show(func() bool { return m.Root.Get() == "" }, func() {
			pattern.EmptyState(pattern.EmptyStateProps{
				Icon: icon.Folder, Title: locales.WsNoWorkspaceTitle(), Description: locales.WsDockPickProject(),
			})
		})
		ui.Show(func() bool { return m.Root.Get() != "" }, func() {
			ui.ScrollView().Style(s.Grow(1)).TrackScroll(m.Scroll.DockTree).Children(func() {
				ui.Column().Style(s.Gap(t.Space.Px0)).Children(func() {
					ui.Dynamic(func() { m.dockTreeRows("", 0) })
				})
			})
		})
		ui.Show(func() bool {
			preview := m.Preview.Get()
			return preview.Path != "" && m.PreviewText.Get() != ""
		}, func() {
			ui.Dynamic(func() {
				pattern.CodeBlock(pattern.CodeBlockProps{
					Code: m.PreviewText.Get(), ShowLineNumbers: true, CollapseAfter: 12,
				})
			})
		})
	})
	return root
}

// dockTreeRows draws one directory's rows; it reads the entries signal, so the
// caller keeps it in a Dynamic.
func (m *Model) dockTreeRows(dir string, depth int) {
	key := dir
	if key == "" {
		key = "."
	}
	for _, entry := range m.Entries.Get()[key] {
		m.dockTreeRow(entry, depth)
	}
}

func (m *Model) dockTreeRow(entry Entry, depth int) {
	t := theme.T()
	indent := float32(depth) * 14
	selected := func() bool { return m.Selected.Get() == entry.Path }
	row := ui.ButtonBase().Style(
		s.Height(26), s.PaddingStart(t.Space.Px6+indent), s.PaddingEnd(t.Space.Px6),
		s.Gap(t.Space.Px4), s.Radius(t.Space.Px4), s.Align(s.Center),
		s.Hover(s.Background(t.Color.State.Hover)),
		s.When(selected, s.Background(t.Color.Accent.Subtle)),
	).Label(entry.Name)
	row.Children(func() {
		ui.Dynamic(func() {
			name := icon.File
			if entry.Dir {
				name = icon.Folder
				if m.Expanded.Get()[entry.Path] {
					name = icon.Chevron
				}
			}
			comp.Icon(comp.IconProps{Name: name, Size: t.Size.IconSM})
		})
		comp.Text(comp.TextProps{Text: entry.Name, Style: t.Text.Body, Color: t.Color.Fg.Default}).Style(s.Grow(1), s.MaxLines(1))
	})
	row.OnClick(func() {
		if entry.Dir {
			if m.OnToggleDir != nil {
				m.OnToggleDir(entry.Path)
			}
		} else if m.OnSelectFile != nil {
			m.OnSelectFile(entry.Path)
		}
	})
	if entry.Dir {
		ui.Show(func() bool { return m.Expanded.Get()[entry.Path] }, func() {
			m.dockTreeRows(entry.Path, depth+1)
		})
	}
}

func (m *Model) DockReview() ui.Element {
	m.ensure()
	t := theme.T()
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(t.Space.Px12), s.Gap(t.Space.Px8))
	root.Children(func() {
		ui.Dynamic(func() {
			label := locales.WsDockChanged()
			if !m.IsGit.Get() {
				label = locales.WsDockNotGit()
			}
			comp.Text(comp.TextProps{Text: label, Style: t.Text.Label, Color: t.Color.Fg.Muted})
		})
		ui.Dynamic(func() {
			files := m.ReviewFiles.Get()
			if len(files) == 0 {
				comp.Text(comp.TextProps{
					Text: locales.WsDockNoChanges(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
				})
				return
			}
			ui.Column().Style(s.Gap(t.Space.Px2)).Children(func() {
				for i, file := range files {
					m.dockReviewRow(i, file)
				}
			})
		})
		ui.ScrollView().Style(s.Grow(1)).TrackScroll(m.Scroll.DockDiff).Children(func() {
			ui.Column().Children(func() {
				ui.Dynamic(func() {
					diff := m.Diff.Get()
					if diff == "" {
						comp.Text(comp.TextProps{
							Text: locales.WsDockPickDiff(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
						})
						return
					}
					pattern.DiffView(pattern.DiffViewProps{Diff: diff, ShowLineNumbers: true})
				})
			})
		})
	})
	return root
}

func (m *Model) dockReviewRow(index int, file GitFile) {
	t := theme.T()
	selected := func() bool { return m.ReviewSelected.Get() == index }
	row := ui.ButtonBase().Style(
		s.Height(28), s.Padding(0, t.Space.Px6), s.Gap(t.Space.Px6), s.Radius(t.Space.Px4), s.Align(s.Center),
		s.Hover(s.Background(t.Color.State.Hover)),
		s.When(selected, s.Background(t.Color.Accent.Subtle)),
	).Label(file.Path)
	row.Children(func() {
		comp.Badge(comp.BadgeProps{Label: strings.TrimSpace(file.Code), Tone: reviewTone(file.Code)})
		comp.Text(comp.TextProps{
			Text: file.Path, Style: t.Text.Caption, Color: t.Color.Fg.Default,
		}).Style(s.Grow(1), s.MaxLines(1))
	})
	row.OnClick(func() {
		if m.OnSelectReview != nil {
			m.OnSelectReview(index)
		}
	})
}

func (m *Model) DockTerminal() ui.Element {
	m.ensure()
	t := theme.T()
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(t.Space.Px12), s.Gap(t.Space.Px8))
	root.Children(func() {
		ui.Show(func() bool { return strings.TrimSpace(m.TerminalText.Get()) == "" }, func() {
			pattern.EmptyState(pattern.EmptyStateProps{
				Icon: icon.Terminal, Title: locales.WsDockTerminal(), Description: locales.WsDockTerminalDetail(),
			})
		}, func() {
			ui.ScrollView().Style(s.Grow(1)).TrackScroll(m.Scroll.DockTerm).Children(func() {
				ui.Column().Children(func() {
					ui.Dynamic(func() {
						pattern.TerminalView(pattern.TerminalProps{Output: m.TerminalText.Get(), Wrap: true})
					})
				})
			})
		})
		ui.Row().Style(s.Gap(t.Space.Px6), s.Align(s.Center)).Children(func() {
			comp.Input(comp.InputProps{
				Value: m.Command, Placeholder: locales.WsDockCommandPlaceholder(),
				A11yName: locales.WsDockTerminal(),
			}).Style(s.Grow(1))
			ui.Show(func() bool { return m.Running.Get() }, func() {
				comp.Spinner(comp.SpinnerProps{})
			}, func() {
				run := comp.Button(comp.ButtonProps{
					Label: locales.WsDockRun(), Icon: icon.Play, Variant: comp.Primary,
					Size: comp.SizeSM,
				})
				run.Disabled(func() bool { return !m.Trusted.Get() })
				run.OnClick(func() {
					if m.OnRun != nil {
						m.OnRun(strings.TrimSpace(m.Command.Peek()))
					}
				})
				clear := comp.Button(comp.ButtonProps{
					Label: locales.WsDockClear(), Icon: icon.Close, Variant: comp.Ghost, Size: comp.SizeSM,
				})
				clear.OnClick(func() {
					if m.OnClear != nil {
						m.OnClear()
					}
				})
			})
		})
	})
	return root
}

func reviewTone(code string) comp.Role {
	switch {
	case strings.Contains(code, "?"), strings.Contains(code, "A"):
		return comp.RoleSuccess
	case strings.Contains(code, "D"):
		return comp.RoleDanger
	}
	return comp.RoleWarning
}

func baseName(path string) string {
	path = strings.TrimRight(path, "/\\")
	if i := strings.LastIndexAny(path, "/\\"); i >= 0 {
		return path[i+1:]
	}
	return path
}
