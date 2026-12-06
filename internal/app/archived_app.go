package app

import (
	"github.com/egoist/mygo/ui"

	"veylo/internal/features/conversation"
	"veylo/internal/ui/comp"

	"veylo/internal/locales"
	"veylo/internal/ui/pattern"
)

// archivedPage lists archived conversations from the conversation module.
func (a *App) archivedPage(c *ui.Context) {
	a.settingsPage(c, locales.WbArchived(), func() {
		var archived []conversation.Thread
		for _, thread := range a.convThreads {
			if thread.Archived {
				archived = append(archived, thread)
			}
		}
		if len(archived) == 0 {
			pattern.SettingsSection(c, pattern.SettingsSectionProps{Build: func() {
				pattern.EmptyState(c, pattern.EmptyStateProps{
					Icon: "archive", Title: locales.WbArchivedEmpty(),
					Description: locales.WbArchivedEmptyHint(),
				})
			}})
			return
		}
		pattern.SettingsSection(c, pattern.SettingsSectionProps{Title: locales.WbArchivedSection(), Build: func() {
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
						shellButton(c, locales.WbOpen(), "", comp.Ghost, func() { a.OpenChat(string(thread.ID), true) })
						shellButton(c, locales.WbRestore(), "", comp.Secondary, func() {
							a.SetThreadArchived(string(thread.ID), false)
						})
						shellIconButton(c, "trash", locales.WbDeleteConversation(), 28, false, func() {
							a.requestAction("delete", string(thread.ID), 0)
						})
					},
				})
			}
		}})
	})
}
