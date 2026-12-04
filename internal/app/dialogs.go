package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// dialogs builds the app's modal dialogs. They are part of the root view so
// they survive page changes.
func (a *App) dialogs(c *ui.Context) {
	if a.renameOpen {
		ui.Modal(c, &a.renameOpen, func() {
			ui.Column(c).Width(440).Padding(20).Gap(12).Children(func() {
				ui.Text(c, "Rename thread").FontSize(17).Bold()
				in := ui.TextInput(c, &a.renameText).AutoFocus().Label("Thread title").
					Placeholder("Thread title")
				if in.Submitted() {
					a.applyRename()
				}
				ui.Row(c).Gap(8).Children(func() {
					ui.Spacer(c)
					ui.Button(c, "Cancel").OnClick(func() { a.renameOpen = false })
					ui.PrimaryButton(c, "Save").Disabled(strings.TrimSpace(a.renameText) == "").
						OnClick(a.applyRename)
				})
			})
		})
	}

	if a.deleteOpen {
		choice := ui.AlertDialog(c, &a.deleteOpen, "Delete this thread?",
			"The conversation and its messages are removed from this machine. This cannot be undone.",
			"Cancel", "Delete")
		if choice == 1 {
			a.DeleteThread(a.deleteID)
			a.deleteOpen = false
		} else if choice >= 0 {
			a.deleteOpen = false
		}
	}

	if a.profileDeleteOpen {
		choice := ui.AlertDialog(c, &a.profileDeleteOpen, "Delete this provider?",
			"Threads that used it fall back to the active provider. The API key is removed.",
			"Cancel", "Delete")
		if choice == 1 {
			if a.profileDeleteID != "" {
				_ = a.store.DeleteProfile(a.profileDeleteID)
				if _, err := a.store.ActiveProfile(); err == nil {
					a.ReloadProfiles()
				}
			}
			a.profileDeleteOpen = false
			a.profileDeleteID = ""
		} else if choice >= 0 {
			a.profileDeleteOpen = false
		}
	}
}
