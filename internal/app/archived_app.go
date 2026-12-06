package app

import (
	"github.com/egoist/mygo/ui"

	"poietica/internal/features/conversation"
	"poietica/internal/ui/comp"
	"poietica/internal/ui/theme"
)

// archivedPage lists archived conversations from the conversation module.
func (a *App) archivedPage(c *ui.Context) {
	t := theme.T(c)
	a.settingsPage(c, "已归档", func() {
		var archived []conversation.Thread
		for _, thread := range a.convThreads {
			if thread.Archived {
				archived = append(archived, thread)
			}
		}
		if len(archived) == 0 {
			shellCard(c, t.Space.Px16, func() {
				comp.Text(c, comp.TextProps{Text: "没有已归档的对话", Style: t.Text.BodyStrong, Color: t.Color.Fg.Default})
				comp.Text(c, comp.TextProps{Text: "在侧栏的对话菜单里选择「归档」，它就会出现在这里。", Style: t.Text.Caption, Color: t.Color.Fg.Muted})
			})
			return
		}
		ui.Column(c).Background(t.Color.Bg.Surface).Radius(t.Radius.Card).
			Border(t.Border.Default, t.Color.Border.Subtle).Children(func() {
			for i, thread := range archived {
				thread := thread
				if i > 0 {
					ui.Box(c).Height(t.Border.Default).FillWidth().Background(shellDivider(c)).Margin(0, t.Space.Px16)
				}
				ui.Row(c).Padding(t.Space.Px12, t.Space.Px16).Gap(t.Space.Px8).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Gap(t.Space.Px2).Children(func() {
						ui.Text(c, thread.Title).FontSize(t.Text.Body.Size).FontWeight(t.Text.Label.Weight).TextColor(t.Color.Fg.Default).SingleLine()
						detail := relativeTime(thread.UpdatedAt)
						if thread.Workspace != "" {
							detail = shortPath(string(thread.Workspace)) + " · " + detail
						}
						ui.Text(c, detail).FontSize(t.Text.Caption.Size).TextColor(t.Color.Fg.Muted).SingleLine()
					})
					shellButton(c, "打开", "", comp.Ghost, func() { a.OpenChat(string(thread.ID), true) })
					shellButton(c, "恢复", "", comp.Secondary, func() {
						a.SetThreadArchived(string(thread.ID), false)
					})
					shellIconButton(c, "trash", "删除对话", 28, false, func() {
						a.requestAction("delete", string(thread.ID), 0)
					})
				})
			}
		})
	})
}
