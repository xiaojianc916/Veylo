package app

import (
	"github.com/egoist/mygo/ui"

	"poietica/internal/features/conversation"
)

// archivedPage lists archived conversations from the conversation module.
func (a *App) archivedPage(c *ui.Context) {
	p := a.style(c)
	a.settingsPage(c, "已归档", func() {
		var archived []conversation.Thread
		for _, thread := range a.convThreads {
			if thread.Archived {
				archived = append(archived, thread)
			}
		}
		if len(archived) == 0 {
			a.pCard(c, 16, func() {
				ui.Text(c, "没有已归档的对话").FontSize(14).FontWeight(500).TextColor(p.Text)
				ui.Text(c, "在侧栏的对话菜单里选择「归档」，它就会出现在这里。").
					FontSize(12).TextColor(p.TextMuted)
			})
			return
		}
		ui.Column(c).Background(p.Card).Radius(10).Border(1, p.CardBorder).Children(func() {
			for i, thread := range archived {
				thread := thread
				if i > 0 {
					ui.Box(c).Height(1).FillWidth().Background(settingsDivider(p)).Margin(0, 14)
				}
				ui.Row(c).Padding(11, 14).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Text(c, thread.Title).FontSize(13).FontWeight(500).TextColor(p.Text).SingleLine()
						detail := relativeTime(thread.UpdatedAt)
						if thread.Workspace != "" {
							detail = shortPath(string(thread.Workspace)) + " · " + detail
						}
						ui.Text(c, detail).FontSize(11).TextColor(p.TextMuted).SingleLine()
					})
					pButton(c, "打开", "", buttonGhost, func() { a.OpenChat(string(thread.ID), true) })
					pButton(c, "恢复", "", buttonSecondary, func() {
						a.SetThreadArchived(string(thread.ID), false)
					})
					a.pIconButton(c, "trash", "删除对话", 28, false, func() {
						a.requestAction("delete", string(thread.ID), 0)
					})
				})
			}
		})
	})
}
