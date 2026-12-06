// Package view renders the workspace surface: the file tree and preview, the
// Git review and the command runner. It is a pure function of copied data and
// callbacks; loading and running happen in the feature service.
package view

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

// Tab selects one workspace pane.
const (
	TabFiles = iota
	TabReview
	TabTerminal
)

// Entry is one row of the file tree.
type Entry struct {
	Name string
	Path string
	Dir  bool
	Size int64
}

// Preview is the selected file's content.
type Preview struct {
	Path      string
	Size      int64
	Lines     int
	Binary    bool
	Truncated bool
}

// GitFile is one changed file in the review pane.
type GitFile struct {
	Code string
	Path string
}

// Model is the workspace view state.
type Model struct {
	Root    string
	Name    string
	Branch  string
	IsGit   bool
	Trusted bool
	Tab     int
	Error   string

	Entries  map[string][]Entry
	Expanded map[string]bool
	Selected string

	PreviewText *string
	Preview     Preview

	ReviewFiles    []GitFile
	ReviewSelected int
	Diff           string

	TerminalText *string
	Command      *string
	Running      bool

	OnTab          func(tab int)
	OnTrust        func(trusted bool)
	OnToggleDir    func(path string)
	OnSelectFile   func(path string)
	OnRefresh      func()
	OnSelectReview func(index int)
	OnRun          func(command string)
	OnClear        func()
}

// Page renders the whole workspace surface.
func (m *Model) Page(c *ui.Context) {
	t := theme.T(c)
	if m.Entries == nil {
		m.Entries = map[string][]Entry{}
	}
	if m.Expanded == nil {
		m.Expanded = map[string]bool{}
	}
	ui.Column(c).Fill().Children(func() {
		m.header(c)
		if !m.Trusted {
			ui.Row(c).Padding(0, t.Space.Px16, t.Space.Px8, t.Space.Px16).Children(func() {
				pattern.Banner(c, pattern.BannerProps{
					Title: locales.WsUntrustedTitle(),
					Text:  locales.WsUntrustedBody(),
					Tone:  comp.RoleWarning,
					Action: func() {
						btn := comp.Button(c, comp.ButtonProps{Label: locales.WsTrust(), Variant: comp.Primary, Size: comp.SizeSM})
						if btn.Clicked() && m.OnTrust != nil {
							m.OnTrust(true)
						}
					},
				})
			})
		}
		if m.Error != "" {
			ui.Row(c).Padding(0, t.Space.Px16, t.Space.Px8, t.Space.Px16).Children(func() {
				pattern.Banner(c, pattern.BannerProps{Title: locales.WsErrorTitle(), Text: m.Error, Tone: comp.RoleDanger})
			})
		}
		if m.Root == "" {
			pattern.EmptyState(c, pattern.EmptyStateProps{
				Icon: icon.Folder, Title: locales.WsNoWorkspaceTitle(),
				Description: locales.WsNoWorkspaceBody(),
			})
			return
		}
		m.tabs(c)
		switch m.Tab {
		case TabReview:
			m.review(c)
		case TabTerminal:
			m.terminal(c)
		default:
			m.files(c)
		}
	})
}

// header shows the root, branch, trust state and refresh.
func (m *Model) header(c *ui.Context) {
	t := theme.T(c)
	row := ui.Row(c).Height(48).Padding(0, t.Space.Px16).Gap(t.Space.Px8).AlignItems(ui.Center)
	row.Children(func() {
		comp.Icon(c, comp.IconProps{Name: icon.Folder, Size: t.Size.IconMD})
		ui.Column(c).Grow(1).Gap(t.Space.Px0).Children(func() {
			comp.Text(c, comp.TextProps{Text: m.Name, Style: t.Text.BodyStrong, Color: t.Color.Fg.Default}).MaxLines(1)
			comp.Text(c, comp.TextProps{Text: m.Root, Style: t.Text.Caption, Color: t.Color.Fg.Subtle}).MaxLines(1)
		})
		if m.IsGit && m.Branch != "" {
			comp.Badge(c, comp.BadgeProps{Label: m.Branch, Tone: comp.RoleNeutral})
		}
		if m.Trusted {
			comp.Badge(c, comp.BadgeProps{Label: locales.WsTrusted(), Tone: comp.RoleSuccess})
		}
		if m.OnRefresh != nil {
			if refresh := comp.IconButton(c, comp.IconButtonProps{Icon: icon.Refresh, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: "Refresh"}); refresh.Clicked() {
				m.OnRefresh()
			}
		}
	})
}

// tabs switches the pane.
func (m *Model) tabs(c *ui.Context) {
	t := theme.T(c)
	row := ui.Row(c).Padding(0, t.Space.Px16).Gap(t.Space.Px4).Height(36).AlignItems(ui.Center).
		Border(1, t.Color.Border.Subtle)
	row.Children(func() {
		for i, label := range []string{locales.WsFiles(), locales.WsReview(), locales.WsTerminal()} {
			index := i
			tab := ui.ButtonBase(c).Height(28).Padding(0, t.Space.Px12).Radius(t.Space.Px6)
			if m.Tab == index {
				tab.Background(t.Color.Accent.Subtle).TextColor(t.Color.Accent.Fg)
			} else {
				tab.TextColor(t.Color.Fg.Muted)
			}
			if tab.Hovered() {
				tab.Background(t.Color.State.Hover)
			}
			tab.Children(func() { comp.Text(c, comp.TextProps{Text: label, Style: t.Text.Label}) })
			if tab.Clicked() && m.OnTab != nil {
				m.OnTab(index)
			}
		}
	})
}

// files draws the tree and preview panes.
func (m *Model) files(c *ui.Context) {
	t := theme.T(c)
	ui.Row(c).Grow(1).Padding(t.Space.Px12).Gap(t.Space.Px12).Children(func() {
		tree := ui.Column(c).Width(320).FillHeight().Radius(t.Radius.Card).
			Background(t.Color.Bg.Surface).Border(t.Border.Default, t.Color.Border.Default).Clip()
		tree.Children(func() {
			ui.Row(c).Height(32).Padding(0, t.Space.Px12).AlignItems(ui.Center).Children(func() {
				comp.Text(c, comp.TextProps{Text: locales.WsFiles(), Style: t.Text.Label, Color: t.Color.Fg.Muted})
			})
			ui.Scroll(c).Grow(1).Children(func() {
				ui.Column(c).Padding(t.Space.Px4).Gap(t.Space.Px0).Children(func() {
					m.treeRows(c, "", 0)
				})
			})
		})
		preview := ui.Column(c).Grow(1).FillHeight().Radius(t.Radius.Card).
			Background(t.Color.Bg.Surface).Border(t.Border.Default, t.Color.Border.Default).Clip()
		preview.Children(func() {
			ui.Row(c).Height(32).Padding(0, t.Space.Px12).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
				title := locales.WsPickFile()
				if m.Preview.Path != "" {
					title = m.Preview.Path
				}
				comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Label, Color: t.Color.Fg.Default}).Grow(1).MaxLines(1)
				if m.Preview.Path != "" {
					comp.Text(c, comp.TextProps{
						Text:  fmt.Sprintf("%d %s · %s", m.Preview.Lines, locales.WsLines(), formatSize(m.Preview.Size)),
						Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
					})
				}
			})
			if m.Preview.Path == "" {
				pattern.EmptyState(c, pattern.EmptyStateProps{Icon: icon.File, Title: locales.WsPreview(), Description: locales.WsPickFileHint()})
				return
			}
			if m.Preview.Binary {
				pattern.EmptyState(c, pattern.EmptyStateProps{Icon: icon.File, Title: locales.WsBinary(), Description: locales.WsBinaryHint()})
				return
			}
			if m.PreviewText == nil {
				return
			}
			area := ui.TextAreaBase(c, m.PreviewText).ReadOnly(true).NoWrap().
				FontSize(t.Text.Code.Size).Padding(t.Space.Px12).Grow(1).
				Background(t.Color.Bg.Surface).BorderWidth(0).Label("Preview")
			_ = area
			if m.Preview.Truncated {
				comp.Text(c, comp.TextProps{Text: locales.WsPreviewTruncated(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
			}
		})
	})
}

// treeRows renders one loaded directory recursively.
func (m *Model) treeRows(c *ui.Context, dir string, depth int) {
	t := theme.T(c)
	key := dir
	if key == "" {
		key = "."
	}
	for _, entry := range m.Entries[key] {
		entry := entry
		indent := float32(depth) * 14
		row := ui.ButtonBase(c).Height(26).PaddingStart(t.Space.Px6 + indent).PaddingEnd(t.Space.Px6).
			Gap(t.Space.Px4).Radius(t.Space.Px4).AlignItems(ui.Center)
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
			m.treeRows(c, entry.Path, depth+1)
		}
	}
}

// review draws the changed files and the diff.
func (m *Model) review(c *ui.Context) {
	t := theme.T(c)
	ui.Row(c).Grow(1).Padding(t.Space.Px12).Gap(t.Space.Px12).Children(func() {
		list := ui.Column(c).Width(320).FillHeight().Radius(t.Radius.Card).
			Background(t.Color.Bg.Surface).Border(t.Border.Default, t.Color.Border.Default).Clip()
		list.Children(func() {
			ui.Row(c).Height(32).Padding(0, t.Space.Px12).AlignItems(ui.Center).Children(func() {
				label := locales.WsUncommitted()
				if !m.IsGit {
					label = locales.WsNotGit()
				}
				comp.Text(c, comp.TextProps{Text: label, Style: t.Text.Label, Color: t.Color.Fg.Muted})
			})
			ui.Scroll(c).Grow(1).Children(func() {
				ui.Column(c).Padding(t.Space.Px4).Children(func() {
					if len(m.ReviewFiles) == 0 {
						comp.Text(c, comp.TextProps{
							Text: locales.WsNoChanges(), Style: t.Text.Caption,
							Color: t.Color.Fg.Subtle,
						}).Padding(t.Space.Px8)
						return
					}
					for i, file := range m.ReviewFiles {
						index := i
						f := file
						row := ui.ButtonBase(c).Height(30).Padding(0, t.Space.Px8).Gap(t.Space.Px6).
							Radius(t.Space.Px4).AlignItems(ui.Center)
						if m.ReviewSelected == index {
							row.Background(t.Color.Accent.Subtle)
						}
						row.Children(func() {
							comp.Badge(c, comp.BadgeProps{Label: strings.TrimSpace(f.Code), Tone: statusTone(f.Code)})
							comp.Text(c, comp.TextProps{Text: f.Path, Style: t.Text.Body, Color: t.Color.Fg.Default}).Grow(1).MaxLines(1)
						})
						if row.Clicked() && m.OnSelectReview != nil {
							m.OnSelectReview(index)
						}
					}
				})
			})
		})
		diffCard := ui.Column(c).Grow(1).FillHeight().Radius(t.Radius.Card).
			Background(t.Color.Bg.Surface).Border(t.Border.Default, t.Color.Border.Default).Clip()
		diffCard.Children(func() {
			ui.Row(c).Height(32).Padding(0, t.Space.Px12).AlignItems(ui.Center).Children(func() {
				title := locales.WsPickChange()
				if m.ReviewSelected >= 0 && m.ReviewSelected < len(m.ReviewFiles) {
					title = m.ReviewFiles[m.ReviewSelected].Path
				}
				comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Label, Color: t.Color.Fg.Default}).MaxLines(1)
			})
			ui.Scroll(c).Grow(1).Children(func() {
				ui.Column(c).Padding(t.Space.Px8).Children(func() {
					if m.Diff == "" {
						comp.Text(c, comp.TextProps{Text: locales.WsPickChangeHint(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
						return
					}
					if strings.HasPrefix(m.Diff, "diff ") || strings.HasPrefix(m.Diff, "@@") {
						pattern.DiffView(c, pattern.DiffViewProps{Diff: m.Diff, ShowLineNumbers: true})
						return
					}
					pattern.CodeBlock(c, pattern.CodeBlockProps{Code: m.Diff, ShowLineNumbers: true})
				})
			})
		})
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

// terminal draws the command runner.
func (m *Model) terminal(c *ui.Context) {
	t := theme.T(c)
	ui.Column(c).Grow(1).Padding(t.Space.Px12).Children(func() {
		card := ui.Column(c).Fill().Radius(t.Radius.Card).
			Background(t.Color.Bg.Surface).Border(t.Border.Default, t.Color.Border.Default).Clip()
		card.Children(func() {
			if m.TerminalText != nil && strings.TrimSpace(*m.TerminalText) != "" {
				ui.Scroll(c).Grow(1).Children(func() {
					ui.Column(c).Padding(t.Space.Px8).Children(func() {
						pattern.TerminalView(c, pattern.TerminalProps{Output: *m.TerminalText, Wrap: true})
					})
				})
			} else {
				pattern.EmptyState(c, pattern.EmptyStateProps{
					Icon: icon.Terminal, Title: locales.WsCommandOutput(),
					Description: locales.WsCommandHint(),
				})
			}
			ui.Row(c).Padding(t.Space.Px8).Gap(t.Space.Px6).AlignItems(ui.Center).
				Border(1, t.Color.Border.Subtle).Children(func() {
				if m.Command != nil {
					field := comp.Input(c, comp.InputProps{Value: m.Command, Placeholder: locales.WsCommandPlaceholder(), A11yName: locales.WsCommandLabel()})
					_ = field
				}
				if m.Running {
					comp.Spinner(c, comp.SpinnerProps{})
				} else {
					run := comp.Button(c, comp.ButtonProps{Label: locales.WsRun(), Icon: icon.Play, Variant: comp.Primary, Size: comp.SizeSM, Disabled: !m.Trusted})
					if run.Clicked() && m.OnRun != nil && m.Command != nil {
						m.OnRun(strings.TrimSpace(*m.Command))
					}
					if clear := comp.Button(c, comp.ButtonProps{Label: locales.WsClear(), Icon: icon.Close, Variant: comp.Ghost, Size: comp.SizeSM}); clear.Clicked() && m.OnClear != nil {
						m.OnClear()
					}
				}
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
