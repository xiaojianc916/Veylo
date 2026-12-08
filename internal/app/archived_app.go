package app

import (
	"veylo/internal/features/conversation"
	"veylo/internal/ui/comp"

	"veylo/internal/locales"
	"veylo/internal/ui/pattern"
)

func (a *App) archivedPage() {
	a.settingsPage(locales.WbArchived(), func() {
		var archived []conversation.Thread
		for _, thread := range a.chat.Threads {
			if thread.Archived {
				archived = append(archived, thread)
			}
		}
		if len(archived) == 0 {
			pattern.SettingsSection(pattern.SettingsSectionProps{Build: func() {
				pattern.EmptyState(pattern.EmptyStateProps{
					Icon: "archive", Title: locales.WbArchivedEmpty(),
					Description: locales.WbArchivedEmptyHint(),
				})
			}})
			return
		}
		pattern.SettingsSection(pattern.SettingsSectionProps{Title: locales.WbArchivedSection(), Build: func() {
			for i, thread := range archived {
				thread := thread
				if i > 0 {
					pattern.SettingsDivider()
				}
				detail := relativeTime(thread.UpdatedAt)
				if thread.Workspace != "" {
					detail = shortPath(string(thread.Workspace)) + " · " + detail
				}
				pattern.SettingsRow(pattern.SettingsRowProps{
					Title: thread.Title, Description: detail,
					Control: func() {
						shellButton(locales.WbOpen(), "", comp.Ghost, func() { a.OpenChat(string(thread.ID), true) })
						shellButton(locales.WbRestore(), "", comp.Secondary, func() {
							a.SetThreadArchived(string(thread.ID), false)
						})
						shellIconButton("", "trash", locales.WbDeleteConversation(), 28, false, func() {
							a.requestAction("delete", string(thread.ID), 0)
						})
					},
				})
			}
		}})
	})
}
