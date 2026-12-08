package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// dialogs builds the modal dialogs in the root view so they survive page
// changes. Each dialog shows while its caller-owned signal is true.
func (a *App) dialogs() {
	for _, page := range a.bundled {
		page.Dialogs()
	}
	ui.Dialog(a.renameOpen, func(panel ui.Element) {
		panel.Style(s.Width(440), s.Padding(20), s.Gap(12)).Children(func() {
			ui.Text("Rename thread").Style(s.FontSize(17), s.FontWeight(s.Bold))
			in := ui.TextInput(a.renameText).Placeholder("Thread title")
			in.Element = in.Element.AutoFocus().Label("Thread title")
			in.OnSubmit(a.applyRename)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Spacer()
				ui.Button("Cancel").OnClick(func() { a.renameOpen.Set(false) })
				ui.PrimaryButton("Save").
					Disabled(func() bool { return strings.TrimSpace(a.renameText.Get()) == "" }).
					OnClick(a.applyRename)
			})
		})
	})

	ui.AlertDialog(a.deleteOpen, "Delete this thread?",
		"The conversation and its messages are removed from this machine. This cannot be undone.",
		ui.AlertButton{Label: "Cancel", OnClick: func() { a.deleteOpen.Set(false) }},
		ui.AlertButton{Label: "Delete", Destructive: true, OnClick: func() {
			a.DeleteThread(a.deleteID)
			a.deleteOpen.Set(false)
		}},
	)
}
