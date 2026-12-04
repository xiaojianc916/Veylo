package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"poietica/internal/plugins"
)

// skillDocument is the payload of the settings-only "技能文档" pane. A
// runtime plugin is the rewrite's skill: its manifest and contributions are
// the document, so the pane never needs a second registry.
type skillDocument struct {
	PluginID    string
	Name        string
	Description string
	Path        string
	Markdown    string
	Preview     bool
}

func (a *App) openSkillDocument(info plugins.Info) {
	path := filepath.Join(info.Dir, "plugin.json")
	if a.skillDoc != nil && a.skillDoc.PluginID == info.ID && a.skillDoc.Path == path {
		a.skillDoc = nil
		a.invalidate()
		return
	}
	a.skillDoc = &skillDocument{
		PluginID:    info.ID,
		Name:        info.Name,
		Description: info.Description,
		Path:        path,
		Markdown:    skillMarkdown(info),
		Preview:     true,
	}
	a.invalidate()
}

func skillMarkdown(info plugins.Info) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", info.Name)
	if info.Description != "" {
		b.WriteString(info.Description + "\n\n")
	}
	b.WriteString("## 清单\n\n")
	fmt.Fprintf(&b, "- id: `%s`\n", info.ID)
	fmt.Fprintf(&b, "- version: `%s`\n", info.Version)
	if info.Author != "" {
		fmt.Fprintf(&b, "- author: %s\n", info.Author)
	}
	fmt.Fprintf(&b, "- entry: `plugin.json` + JavaScript\n")
	if len(info.Permissions) > 0 {
		fmt.Fprintf(&b, "- permissions: %s\n", "`"+strings.Join(info.Permissions, "`, `")+"`")
	}
	b.WriteString("\n## 贡献\n\n")
	fmt.Fprintf(&b, "- 工具 %d\n- 命令 %d\n- 面板 %d\n", info.Tools, info.Commands, info.Panels)
	b.WriteString("\n## 调用\n\n")
	fmt.Fprintf(&b, "在对话里输入 `/skill:%s`，或让模型通过工具注册表调用它。", info.ID)
	b.WriteString("每次调用都经过与内置工具相同的权限、审批和 PreToolUse/PostToolUse 钩子。\n")
	return b.String()
}

func (a *App) settingsDockVisible() bool {
	if a.skillDoc == nil {
		return false
	}
	return strings.HasPrefix(a.router.Path(), "/settings/skills")
}

func (a *App) skillDocumentPane(c *ui.Context) {
	p := a.style(c)
	doc := a.skillDoc
	if doc == nil {
		return
	}
	ui.Column(c).Fill().Background(p.Ground).Radius(16).Clip().Children(func() {
		ui.Row(c).Height(34).FillWidth().Padding(0, 10).Gap(8).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(p.CardBorder).Children(func() {
			ui.Icon(c, icon("file")).FontSize(13).TextColor(p.TextMuted)
			ui.Row(c).Grow(1).Gap(5).AlignItems(ui.Center).Children(func() {
				crumbs := pathCrumbs(doc.Path)
				for i, crumb := range crumbs {
					if i > 0 {
						ui.Text(c, "›").FontSize(11).TextColor(p.TextSubtle)
					}
					color := p.TextMuted
					if i == len(crumbs)-1 {
						color = p.Text
					}
					ui.Text(c, crumb).FontSize(11).TextColor(color).SingleLine()
				}
			})
			for _, mode := range []struct {
				label   string
				preview bool
			}{{"Preview", true}, {"Source", false}} {
				mode := mode
				button := ui.ButtonBase(c).Height(22).Radius(5).Padding(0, 6).
					AlignItems(ui.Center).Label(mode.label)
				if doc.Preview == mode.preview {
					button.Background(p.SidebarAccent)
				} else if button.Hovered() {
					button.Background(p.ControlHover)
				}
				button.Children(func() {
					ui.Text(c, mode.label).FontSize(10).TextColor(p.TextMuted)
				})
				button.OnClick(func() {
					doc.Preview = mode.preview
					a.invalidate()
				})
			}
			a.dockAction(c, p, "x", "关闭技能文档", func() {
				a.skillDoc = nil
				a.invalidate()
			})
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Padding(14, 16, 28, 16).Gap(10).Children(func() {
				if doc.Preview {
					a.skillPreview(c, p, doc)
				} else {
					lineCount := len(strings.Split(doc.Markdown, "\n"))
					var numbers strings.Builder
					for i := 1; i <= lineCount; i++ {
						fmt.Fprintf(&numbers, "%d\n", i)
					}
					ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
						ui.Text(c, numbers.String()).Font("Consolas").FontSize(11).
							LineHeight(1.65).TextColor(p.TextSubtle).NoWrap()
						ui.Text(c, doc.Markdown).Font("Consolas").FontSize(11).
							LineHeight(1.65).TextColor(p.Text).NoWrap().Selectable()
					})
				}
			})
		})
	})
}

func (a *App) skillPreview(c *ui.Context, p *palette, doc *skillDocument) {
	ui.Text(c, doc.Name).FontSize(16).FontWeight(600).TextColor(p.Text)
	if doc.Description != "" {
		ui.Text(c, doc.Description).FontSize(12).TextColor(p.TextMuted)
	}
	facts := [][2]string{
		{"名称", doc.Name},
		{"说明", doc.Description},
		{"调用", "/skill:" + doc.PluginID},
		{"方式", "可手动调用，也可由模型调用"},
		{"类型", "runtime-plugin"},
	}
	ui.Column(c).Children(func() {
		for i, fact := range facts {
			if i > 0 {
				ui.Box(c).Height(1).FillWidth().Background(p.CardBorder)
			}
			ui.Row(c).Padding(7, 0).Gap(10).Children(func() {
				ui.Text(c, fact[0]).FontSize(11).TextColor(p.TextMuted).Width(62)
				ui.Text(c, fact[1]).FontSize(11).TextColor(p.Text).Grow(1).Selectable()
			})
		}
	})
	ui.Box(c).Height(12)
	a.markdownViewCompact(c, doc.Markdown)
}

func pathCrumbs(path string) []string {
	path = strings.ReplaceAll(path, "\\", "/")
	parts := strings.Split(path, "/")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
