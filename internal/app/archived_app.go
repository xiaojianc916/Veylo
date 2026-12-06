package app

import (
	"github.com/egoist/mygo/ui"

	"poietica/internal/features/conversation"
	"poietica/internal/ui/comp"

	"poietica/internal/ui/pattern"
)

// archivedPage lists archived conversations from the conversation module.
func (a *App) archivedPage(c *ui.Context) {
	a.settingsPage(c, "已归档", func() {
		var archived []conversation.Thread
		for _, thread := range a.convThreads {
			if thread.Archived {
				archived = append(archived, thread)
			}
		}
		if len(archived) == 0 {
			pattern.SettingsSection(c, pattern.SettingsSectionProps{Build: func() {
				pattern.EmptyState(c, pattern.EmptyStateProps{
					Icon: "archive", Title: "没有已归档的对话",
					Description: "在侧栏的对话菜单里选择「归档」，它就会出现在这里。",
				})
			}})
			return
		}
		pattern.SettingsSection(c, pattern.SettingsSectionProps{Title: "已归档的对话", Build: func() {
			for i, thread := range archived {
				thread := thread
				if i > 0 {
					pattern.SettingsDivider(c)
				}
				detail := relativeTime(thread.UpdatedAt)
				if thread.Workspace != "" {
					detail = shortPath(string(thread.Workspace)) + " · " + detail
				}
				pattern.SettingsRow(c, pattern.SettingsRowProps{
					Title: thread.Title, Description: detail,
					Control: func() {
						shellButton(c, "打开", "", comp.Ghost, func() { a.OpenChat(string(thread.ID), true) })
						shellButton(c, "恢复", "", comp.Secondary, func() {
							a.SetThreadArchived(string(thread.ID), false)
						})
						shellIconButton(c, "trash", "删除对话", 28, false, func() {
							a.requestAction("delete", string(thread.ID), 0)
						})
					},
				})
			}
		}})
	})
}
