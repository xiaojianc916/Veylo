package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// dialogs builds the app's modal dialogs. They are part of the root view so
// they survive page changes.
func (a *App) dialogs(c *ui.Context) {
	a.workbuddyDialogs(c)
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

// workbuddyDialogs is the login dialog and the remove confirmation.
func (a *App) workbuddyDialogs(c *ui.Context) {
	p := a.style(c)
	if a.wbLoginOpen && a.wbLogin != nil {
		login := a.wbLogin
		ui.Modal(c, &a.wbLoginOpen, func() {
			ui.Column(c).Width(460).Padding(20).Gap(12).Children(func() {
				ui.Text(c, "WorkBuddy 登录").FontSize(17).FontWeight(640).TextColor(p.Text)
				ui.Text(c, login.Instructions).FontSize(12).TextColor(p.TextMuted).MaxLines(4)
				ui.Text(c, login.URL).Font("Consolas").FontSize(11).TextColor(p.TextMuted).
					Selectable().MaxLines(5).Padding(10).Radius(8).Background(p.Sunken)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					pButton(c, "在浏览器中打开", "", buttonSecondary, func() {
						_ = mygo.Shell.OpenExternal(login.URL)
					})
					pButton(c, "复制链接", "", buttonGhost, func() {
						mygo.Clipboard.WriteText(login.URL)
					})
				})
				if login.State == "waiting" {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, icon("clock")).FontSize(13).TextColor(p.TextMuted)
						ui.Text(c, "等待浏览器完成授权…").FontSize(12).TextColor(p.TextMuted)
					})
				}
				if login.State == "failed" {
					ui.Text(c, login.Message).FontSize(12).TextColor(p.Danger).MaxLines(4)
				}
				ui.Row(c).Gap(8).Children(func() {
					ui.Spacer(c)
					label := "取消"
					if login.State != "waiting" {
						label = "关闭"
					}
					pButton(c, label, "", buttonGhost, a.wbCancelLogin)
				})
			})
		})
		if !a.wbLoginOpen && a.wbLogin != nil {
			// The overlay was clicked; abandon the attempt.
			a.wbCancelLogin()
		}
	}
	if a.wbRemoveOpen {
		label, preferred := "", false
		if snap := a.workbuddy.Snapshot(); true {
			for _, account := range snap.Accounts {
				if account.ID == a.wbRemoveID {
					label, preferred = account.Label, account.Preferred
				}
			}
		}
		desc := "移除后，这个账号的令牌和积分缓存会从本机删除。"
		if preferred {
			desc += "它是当前首选账号，移除后会自动换下一个。"
		}
		choice := ui.AlertDialog(c, &a.wbRemoveOpen,
			fmt.Sprintf("移除 %s？", label), desc, "取消", "移除")
		if choice == 1 {
			a.wbRemoveAccount()
		} else if choice >= 0 {
			a.wbRemoveID = ""
		}
	}
}
