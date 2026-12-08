// Package view renders the workspace surface: the file tree and preview, the
// Git review and the command runner. It reads the signals the feature Model
// owns and calls back into the feature for loading and running.
package view

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

const (
	TabFiles = iota
	TabReview
	TabTerminal
)

type Entry struct {
	Name string
	Path string
	Dir  bool
	Size int64
}

type Preview struct {
	Path      string
	Size      int64
	Lines     int
	Binary    bool
	Truncated bool
}

type GitFile struct {
	Code string
	Path string
}

// Scroll remembers where each pane was scrolled to, so switching tabs and
// refreshing the tree do not jump back to the top. The page and the dock have
// panes of their own.
type Scroll struct {
	Tree     *ui.ScrollState
	Preview  *ui.ScrollState
	Review   *ui.ScrollState
	Diff     *ui.ScrollState
	Terminal *ui.ScrollState
	DockTree *ui.ScrollState
	DockDiff *ui.ScrollState
	DockTerm *ui.ScrollState
}

// Model is the workspace surface. The app owns it and writes its signals on
// the UI thread; the view only reads them.
type Model struct {
	Root    *ui.Signal[string]
	Name    *ui.Signal[string]
	Branch  *ui.Signal[string]
	IsGit   *ui.Signal[bool]
	Trusted *ui.Signal[bool]
	Tab     *ui.Signal[int]
	Error   *ui.Signal[string]

	Entries  *ui.Signal[map[string][]Entry]
	Expanded *ui.Signal[map[string]bool]
	Selected *ui.Signal[string]

	Preview     *ui.Signal[Preview]
	PreviewText *ui.Signal[string]

	ReviewFiles    *ui.Signal[[]GitFile]
	ReviewSelected *ui.Signal[int]
	Diff           *ui.Signal[string]

	TerminalText *ui.Signal[string]
	Command      *ui.Signal[string]
	Running      *ui.Signal[bool]

	Scroll Scroll

	OnTab          func(tab int)
	OnTrust        func(trusted bool)
	OnToggleDir    func(path string)
	OnSelectFile   func(path string)
	OnRefresh      func()
	OnSelectReview func(index int)
	OnRun          func(command string)
	OnClear        func()
}

// NewModel returns a Model with its signals made.
func NewModel() *Model {
	m := &Model{}
	m.ensure()
	return m
}

// ensure makes the signals and scroll states a zero Model lacks, so a struct
// literal works as well as NewModel.
func (m *Model) ensure() {
	if m.Root == nil {
		m.Root = ui.NewSignal("")
	}
	if m.Name == nil {
		m.Name = ui.NewSignal("")
	}
	if m.Branch == nil {
		m.Branch = ui.NewSignal("")
	}
	if m.IsGit == nil {
		m.IsGit = ui.NewSignal(false)
	}
	if m.Trusted == nil {
		m.Trusted = ui.NewSignal(false)
	}
	if m.Tab == nil {
		m.Tab = ui.NewSignal(0)
	}
	if m.Error == nil {
		m.Error = ui.NewSignal("")
	}
	if m.Entries == nil {
		m.Entries = ui.NewSignalFunc(map[string][]Entry{}, nil)
	}
	if m.Expanded == nil {
		m.Expanded = ui.NewSignalFunc(map[string]bool{}, nil)
	}
	if m.Selected == nil {
		m.Selected = ui.NewSignal("")
	}
	if m.Preview == nil {
		m.Preview = ui.NewSignal(Preview{})
	}
	if m.PreviewText == nil {
		m.PreviewText = ui.NewSignal("")
	}
	if m.ReviewFiles == nil {
		m.ReviewFiles = ui.NewSignalFunc([]GitFile(nil), nil)
	}
	if m.ReviewSelected == nil {
		m.ReviewSelected = ui.NewSignal(-1)
	}
	if m.Diff == nil {
		m.Diff = ui.NewSignal("")
	}
	if m.TerminalText == nil {
		m.TerminalText = ui.NewSignal("")
	}
	if m.Command == nil {
		m.Command = ui.NewSignal("")
	}
	if m.Running == nil {
		m.Running = ui.NewSignal(false)
	}
	if m.Scroll.Tree == nil {
		m.Scroll = Scroll{
			Tree: ui.NewScrollState(), Preview: ui.NewScrollState(),
			Review: ui.NewScrollState(), Diff: ui.NewScrollState(),
			Terminal: ui.NewScrollState(), DockTree: ui.NewScrollState(),
			DockDiff: ui.NewScrollState(), DockTerm: ui.NewScrollState(),
		}
	}
}

func (m *Model) Page() {
	m.ensure()
	t := theme.T()
	root := func() string { return m.Root.Get() }
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		m.header()
		ui.Show(func() bool { return !m.Trusted.Get() }, func() {
			ui.Row().Style(s.Padding(0, t.Space.Px16, t.Space.Px8, t.Space.Px16)).Children(func() {
				pattern.Banner(pattern.BannerProps{
					Title: locales.WsUntrustedTitle(),
					Text:  locales.WsUntrustedBody(),
					Tone:  comp.RoleWarning,
					Action: func() {
						btn := comp.Button(comp.ButtonProps{Label: locales.WsTrust(), Variant: comp.Primary, Size: comp.SizeSM})
						btn.OnClick(func() {
							if m.OnTrust != nil {
								m.OnTrust(true)
							}
						})
					},
				})
			})
		})
		ui.Dynamic(func() {
			if problem := m.Error.Get(); problem != "" {
				ui.Row().Style(s.Padding(0, t.Space.Px16, t.Space.Px8, t.Space.Px16)).Children(func() {
					pattern.Banner(pattern.BannerProps{Title: locales.WsErrorTitle(), Text: problem, Tone: comp.RoleDanger})
				})
			}
		})
		ui.Show(func() bool { return root() == "" }, func() {
			pattern.EmptyState(pattern.EmptyStateProps{
				Icon: icon.Folder, Title: locales.WsNoWorkspaceTitle(),
				Description: locales.WsNoWorkspaceBody(),
			})
		})
		ui.Show(func() bool { return root() != "" }, func() {
			m.tabs()
			ui.DynamicOn(func() int { return m.Tab.Get() }, func(tab int) {
				switch tab {
				case TabReview:
					m.review()
				case TabTerminal:
					m.terminal()
				default:
					m.files()
				}
			})
		})
	})
}

func (m *Model) header() {
	t := theme.T()
	row := ui.Row().Style(s.Height(48), s.Padding(0, t.Space.Px16), s.Gap(t.Space.Px8), s.Align(s.Center))
	row.Children(func() {
		comp.Icon(comp.IconProps{Name: icon.Folder, Size: t.Size.IconMD})
		ui.Column().Style(s.Grow(1), s.Gap(t.Space.Px0)).Children(func() {
			ui.Dynamic(func() {
				name := m.Name.Get()
				if name == "" && m.Root.Get() != "" {
					name = baseName(m.Root.Get())
				}
				if name == "" {
					name = locales.WsNoWorkspaceTitle()
				}
				comp.Text(comp.TextProps{Text: name, Style: t.Text.BodyStrong, Color: t.Color.Fg.Default}).Style(s.MaxLines(1))
			})
			ui.Show(func() bool { return m.Root.Get() != "" }, func() {
				ui.Dynamic(func() {
					comp.Text(comp.TextProps{Text: m.Root.Get(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle}).Style(s.MaxLines(1))
				})
			})
		})
		ui.Dynamic(func() {
			branch := m.Branch.Get()
			if m.IsGit.Get() && branch != "" {
				comp.Badge(comp.BadgeProps{Label: branch, Tone: comp.RoleNeutral})
			}
		})
		ui.Show(func() bool { return m.Trusted.Get() }, func() {
			comp.Badge(comp.BadgeProps{Label: locales.WsTrusted(), Tone: comp.RoleSuccess})
		})
		if m.OnRefresh != nil {
			refresh := comp.IconButton(comp.IconButtonProps{Icon: icon.Refresh, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: "Refresh"})
			refresh.OnClick(m.OnRefresh)
		}
	})
}

func (m *Model) tabs() {
	t := theme.T()
	row := ui.Row().Style(s.Padding(0, t.Space.Px16), s.Gap(t.Space.Px4), s.Height(36), s.Align(s.Center), s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Subtle))
	row.Children(func() {
		for i, label := range []string{locales.WsFiles(), locales.WsReview(), locales.WsTerminal()} {
			index := i
			selected := func() bool { return m.Tab.Get() == index }
			tab := ui.ButtonBase().Style(
				s.Height(28), s.Padding(0, t.Space.Px12), s.Radius(t.Space.Px6),
				s.TextColor(t.Color.Fg.Muted),
				s.Hover(s.Background(t.Color.State.Hover)),
				s.When(selected, s.Background(t.Color.Accent.Subtle), s.TextColor(t.Color.Accent.Fg)),
			)
			tab.Children(func() { comp.Text(comp.TextProps{Text: label, Style: t.Text.Label}) })
			tab.OnClick(func() {
				if m.OnTab != nil {
					m.OnTab(index)
				}
			})
		}
	})
}

func (m *Model) files() {
	t := theme.T()
	ui.Row().Style(s.Grow(1), s.Padding(t.Space.Px12), s.Gap(t.Space.Px12)).Children(func() {
		tree := ui.Column().Style(s.Width(320), s.Height(s.Fill), s.Radius(t.Radius.Card), s.Background(t.Color.Bg.Surface), s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default), s.Overflow(s.Clip))
		tree.Children(func() {
			ui.Row().Style(s.Height(32), s.Padding(0, t.Space.Px12), s.Align(s.Center)).Children(func() {
				comp.Text(comp.TextProps{Text: locales.WsFiles(), Style: t.Text.Label, Color: t.Color.Fg.Muted})
			})
			ui.ScrollView().Style(s.Grow(1)).TrackScroll(m.Scroll.Tree).Children(func() {
				ui.Column().Style(s.Padding(t.Space.Px4), s.Gap(t.Space.Px0)).Children(func() {
					ui.Dynamic(func() { m.treeRows("", 0) })
				})
			})
		})
		preview := ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.Radius(t.Radius.Card), s.Background(t.Color.Bg.Surface), s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default), s.Overflow(s.Clip))
		preview.Children(func() {
			ui.Row().Style(s.Height(32), s.Padding(0, t.Space.Px12), s.Gap(t.Space.Px6), s.Align(s.Center)).Children(func() {
				ui.Dynamic(func() {
					preview := m.Preview.Get()
					title := locales.WsPickFile()
					if preview.Path != "" {
						title = preview.Path
					}
					comp.Text(comp.TextProps{Text: title, Style: t.Text.Label, Color: t.Color.Fg.Default}).Style(s.Grow(1), s.MaxLines(1))
					if preview.Path != "" {
						comp.Text(comp.TextProps{
							Text:  fmt.Sprintf("%d %s · %s", preview.Lines, locales.WsLines(), formatSize(preview.Size)),
							Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
						})
					}
				})
			})
			ui.Show(func() bool { return m.Preview.Get().Path == "" }, func() {
				pattern.EmptyState(pattern.EmptyStateProps{Icon: icon.File, Title: locales.WsPreview(), Description: locales.WsPickFileHint()})
			})
			ui.Show(func() bool { return m.Preview.Get().Binary }, func() {
				pattern.EmptyState(pattern.EmptyStateProps{Icon: icon.File, Title: locales.WsBinary(), Description: locales.WsBinaryHint()})
			})
			ui.Show(func() bool {
				preview := m.Preview.Get()
				return preview.Path != "" && !preview.Binary
			}, func() {
				area := ui.TextAreaBase(m.PreviewText).ReadOnly(true).Style(s.NoWrap(true),
					s.FontSize(t.Text.Code.Size), s.Padding(t.Space.Px12), s.Grow(1),
					s.Background(t.Color.Bg.Surface), s.BorderWidth(0))
				area.Label("Preview")
				ui.Show(func() bool { return m.Preview.Get().Truncated }, func() {
					comp.Text(comp.TextProps{Text: locales.WsPreviewTruncated(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
				})
			})
		})
	})
}

// treeRows draws one directory's rows. Each level reads the entries and the
// expansion set inside its own Dynamic, so a load or a toggle remounts only the
// affected subtree.
func (m *Model) treeRows(dir string, depth int) {
	key := dir
	if key == "" {
		key = "."
	}
	for _, entry := range m.Entries.Get()[key] {
		m.treeRow(entry, depth)
	}
}

func (m *Model) treeRow(entry Entry, depth int) {
	t := theme.T()
	indent := float32(depth) * 14
	selected := func() bool { return m.Selected.Get() == entry.Path }
	row := ui.ButtonBase().Style(
		s.Height(26), s.PaddingStart(t.Space.Px6+indent), s.PaddingEnd(t.Space.Px6),
		s.Gap(t.Space.Px4), s.Radius(t.Space.Px4), s.Align(s.Center),
		s.Hover(s.Background(t.Color.State.Hover)),
		s.When(selected, s.Background(t.Color.Accent.Subtle)),
	)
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
			// The children read the entries signal, so they need a Dynamic of
			// their own: Show's body runs at mount, where reads do not follow.
			ui.Dynamic(func() { m.treeRows(entry.Path, depth+1) })
		})
	}
}

func (m *Model) review() {
	t := theme.T()
	ui.Row().Style(s.Grow(1), s.Padding(t.Space.Px12), s.Gap(t.Space.Px12)).Children(func() {
		list := ui.Column().Style(s.Width(320), s.Height(s.Fill), s.Radius(t.Radius.Card), s.Background(t.Color.Bg.Surface), s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default), s.Overflow(s.Clip))
		list.Children(func() {
			ui.Row().Style(s.Height(32), s.Padding(0, t.Space.Px12), s.Align(s.Center)).Children(func() {
				ui.Dynamic(func() {
					label := locales.WsUncommitted()
					if !m.IsGit.Get() {
						label = locales.WsNotGit()
					}
					comp.Text(comp.TextProps{Text: label, Style: t.Text.Label, Color: t.Color.Fg.Muted})
				})
			})
			ui.ScrollView().Style(s.Grow(1)).TrackScroll(m.Scroll.Review).Children(func() {
				ui.Column().Style(s.Padding(t.Space.Px4)).Children(func() {
					ui.Dynamic(func() {
						files := m.ReviewFiles.Get()
						if len(files) == 0 {
							comp.Text(comp.TextProps{
								Text: locales.WsNoChanges(), Style: t.Text.Caption,
								Color: t.Color.Fg.Subtle,
							}).Style(s.Padding(t.Space.Px8))
							return
						}
						for i, file := range files {
							m.reviewRow(i, file)
						}
					})
				})
			})
		})
		diffCard := ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.Radius(t.Radius.Card), s.Background(t.Color.Bg.Surface), s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default), s.Overflow(s.Clip))
		diffCard.Children(func() {
			ui.Row().Style(s.Height(32), s.Padding(0, t.Space.Px12), s.Align(s.Center)).Children(func() {
				ui.Dynamic(func() {
					title := locales.WsPickChange()
					files := m.ReviewFiles.Get()
					if index := m.ReviewSelected.Get(); index >= 0 && index < len(files) {
						title = files[index].Path
					}
					comp.Text(comp.TextProps{Text: title, Style: t.Text.Label, Color: t.Color.Fg.Default}).Style(s.MaxLines(1))
				})
			})
			ui.ScrollView().Style(s.Grow(1)).TrackScroll(m.Scroll.Diff).Children(func() {
				ui.Column().Style(s.Padding(t.Space.Px8)).Children(func() {
					ui.Dynamic(func() {
						diff := m.Diff.Get()
						if diff == "" {
							comp.Text(comp.TextProps{Text: locales.WsPickChangeHint(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
							return
						}
						if strings.HasPrefix(diff, "diff ") || strings.HasPrefix(diff, "@@") {
							pattern.DiffView(pattern.DiffViewProps{Diff: diff, ShowLineNumbers: true})
							return
						}
						pattern.CodeBlock(pattern.CodeBlockProps{Code: diff, ShowLineNumbers: true})
					})
				})
			})
		})
	})
}

func (m *Model) reviewRow(index int, file GitFile) {
	t := theme.T()
	selected := func() bool { return m.ReviewSelected.Get() == index }
	row := ui.ButtonBase().Style(
		s.Height(30), s.Padding(0, t.Space.Px8), s.Gap(t.Space.Px6), s.Radius(t.Space.Px4), s.Align(s.Center),
		s.Hover(s.Background(t.Color.State.Hover)),
		s.When(selected, s.Background(t.Color.Accent.Subtle)),
	)
	row.Children(func() {
		comp.Badge(comp.BadgeProps{Label: strings.TrimSpace(file.Code), Tone: statusTone(file.Code)})
		comp.Text(comp.TextProps{Text: file.Path, Style: t.Text.Body, Color: t.Color.Fg.Default}).Style(s.Grow(1), s.MaxLines(1))
	})
	row.OnClick(func() {
		if m.OnSelectReview != nil {
			m.OnSelectReview(index)
		}
	})
}

func statusTone(code string) comp.Role {
	switch {
	case strings.Contains(code, "?"):
		return comp.RoleSuccess
	case strings.Contains(code, "A"):
		return comp.RoleSuccess
	case strings.Contains(code, "D"):
		return comp.RoleDanger
	}
	return comp.RoleWarning
}

func (m *Model) terminal() {
	t := theme.T()
	ui.Column().Style(s.Grow(1), s.Padding(t.Space.Px12)).Children(func() {
		card := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(t.Radius.Card), s.Background(t.Color.Bg.Surface), s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default), s.Overflow(s.Clip))
		card.Children(func() {
			ui.Show(func() bool { return strings.TrimSpace(m.TerminalText.Get()) != "" }, func() {
				ui.ScrollView().Style(s.Grow(1)).TrackScroll(m.Scroll.Terminal).Children(func() {
					ui.Column().Style(s.Padding(t.Space.Px8)).Children(func() {
						ui.Dynamic(func() {
							pattern.TerminalView(pattern.TerminalProps{Output: m.TerminalText.Get(), Wrap: true})
						})
					})
				})
			}, func() {
				pattern.EmptyState(pattern.EmptyStateProps{
					Icon: icon.Terminal, Title: locales.WsCommandOutput(),
					Description: locales.WsCommandHint(),
				})
			})
			ui.Row().Style(s.Padding(t.Space.Px8), s.Gap(t.Space.Px6), s.Align(s.Center), s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Subtle)).Children(func() {
				comp.Input(comp.InputProps{Value: m.Command, Placeholder: locales.WsCommandPlaceholder(), A11yName: locales.WsCommandLabel()}).Style(s.Grow(1))
				ui.Show(func() bool { return m.Running.Get() }, func() {
					comp.Spinner(comp.SpinnerProps{})
				}, func() {
					run := comp.Button(comp.ButtonProps{Label: locales.WsRun(), Icon: icon.Play, Variant: comp.Primary, Size: comp.SizeSM})
					run.Disabled(func() bool { return !m.Trusted.Get() })
					run.OnClick(func() {
						if m.OnRun != nil {
							m.OnRun(strings.TrimSpace(m.Command.Peek()))
						}
					})
					clear := comp.Button(comp.ButtonProps{Label: locales.WsClear(), Icon: icon.Close, Variant: comp.Ghost, Size: comp.SizeSM})
					clear.OnClick(func() {
						if m.OnClear != nil {
							m.OnClear()
						}
					})
				})
			})
		})
	})
}

func formatSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%d B", n)
	}
}
