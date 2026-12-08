package workbuddy

// The WorkBuddy settings page and its dialogs, drawn only with design-system
// tokens and components so the bundled extension has no app-private visual
// helpers.

import (
	"fmt"
	"github.com/egoist/mygo/i18n"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

type UIDeps struct {
	Dispatch      func(func())
	Invalidate    func()
	OpenURL       func(string)
	CopyText      func(string)
	ModelsChanged func()
}

// UI owns the page's interaction state. Only the UI thread touches it.
type UI struct {
	svc     *Service
	deps    UIDeps
	catalog *i18n.Catalog
	state   pageState
}

type pageState struct {
	login    *loginView
	err      string
	busy     string
	removeID string
	// rev changes whenever the page's data or state does: the mounted page
	// and dialogs follow it in ui.Dynamic, so the window's view may run once.
	rev        *ui.Signal[int]
	loginOpen  *ui.Signal[bool]
	removeOpen *ui.Signal[bool]
}

func newPageState() pageState {
	return pageState{
		rev:        ui.NewSignal(0),
		loginOpen:  ui.NewSignal(false),
		removeOpen: ui.NewSignal(false),
	}
}

type loginView struct {
	ID           string
	URL          string
	Instructions string
	AccountID    string
	State        string // waiting | failed
	Message      string
}

// Page renders the reverse-proxy settings page. It reports false for any other
// section, so the host can keep looking.
// Title is the page title the settings navigation shows.
func (u *UI) Title() string { return u.text("wbProxyTitle") }

func (u *UI) Page(section string) bool {
	if section != "proxy" {
		return false
	}
	rev := u.state.rev
	pattern.SettingsPage(pattern.SettingsPageProps{
		Title: u.text("wbProxyTitle"),
		Body: func() {
			ui.Dynamic(func() {
				rev.Get()
				snap := u.svc.Snapshot()
				if u.state.err != "" {
					u.errorBanner()
				}
				u.accounts(snap)
				u.proxy(snap)
			})
		},
	})
	return true
}

// Dialogs draws the login and remove dialogs. The host calls it from the root
// view so they survive navigation; each shows while its own signal says so.
func (u *UI) Dialogs() {
	loginOpen := u.state.loginOpen
	// Dismissing the login dialog (Escape, a click outside) cancels the login
	// the way its own button does.
	ui.Watch(loginOpen.Get, func(open, _ bool) {
		if !open && u.state.login != nil {
			u.cancelLogin()
		}
	})
	removeOpen := u.state.removeOpen
	ui.Watch(removeOpen.Get, func(open, _ bool) {
		if !open {
			u.state.removeID = ""
		}
	})
	rev := u.state.rev
	ui.Dynamic(func() {
		rev.Get()
		if loginOpen.Get() && u.state.login != nil {
			u.loginDialog()
		}
		if removeOpen.Get() {
			u.removeDialog()
		}
	})
}

// loginDialog shows the browser-login step. Its body follows the revision, so
// the waiting and failed states show without remounting the root view.
func (u *UI) loginDialog() {
	t := theme.T()
	comp.Dialog(comp.DialogProps{
		Open:  u.state.loginOpen,
		Title: u.text("wbLoginTitle"),
		Width: 460,
		Body: func() {
			ui.Dynamic(func() {
				u.state.rev.Get()
				login := u.state.login
				if login == nil {
					return
				}
				comp.Text(comp.TextProps{Text: u.text(login.Instructions), Style: t.Text.Caption, Color: t.Color.Fg.Muted, MaxLines: 4})
				comp.Text(comp.TextProps{Text: login.URL, Style: t.Text.Code, Color: t.Color.Fg.Muted, Selectable: true, MaxLines: 5})
				ui.Row().Style(s.Gap(t.Space.Px8), s.Align(s.Center)).Children(func() {
					url := login.URL
					comp.Button(comp.ButtonProps{Label: u.text("wbOpenInBrowser"), Variant: comp.Secondary, Size: comp.SizeSM}).
						OnClick(func() { u.openURL(url) })
					comp.Button(comp.ButtonProps{Label: u.text("wbCopyLink"), Variant: comp.Ghost, Size: comp.SizeSM}).
						OnClick(func() {
							if u.deps.CopyText != nil {
								u.deps.CopyText(url)
							}
						})
				})
				if login.State == "waiting" {
					ui.Row().Style(s.Gap(t.Space.Px6), s.Align(s.Center)).Children(func() {
						comp.Icon(comp.IconProps{Name: icon.Clock, Size: t.Size.IconSM})
						comp.Text(comp.TextProps{Text: u.text("wbWaitingBrowser"), Style: t.Text.Caption, Color: t.Color.Fg.Muted})
					})
				}
				if login.State == "failed" {
					comp.Text(comp.TextProps{Text: u.text(login.Message), Style: t.Text.Caption, Color: t.Color.Danger.Fg, MaxLines: 4})
				}
				ui.Row().Style(s.Gap(t.Space.Px8)).Children(func() {
					ui.Spacer()
					label := u.text("wbCancel")
					if login.State != "waiting" {
						label = u.text("wbClose")
					}
					comp.Button(comp.ButtonProps{Label: label, Variant: comp.Ghost, Size: comp.SizeSM}).
						OnClick(u.cancelLogin)
				})
			})
		},
	})
}

// removeDialog asks before removing the account chosen. Escape closes it and
// the watch in Dialogs clears the choice; the confirm button keeps the ID it
// showed, because closing the alert clears the choice first.
func (u *UI) removeDialog() {
	id := u.state.removeID
	label, preferred := "", false
	for _, account := range u.svc.Snapshot().Accounts {
		if account.ID == id {
			label, preferred = account.Label, account.Preferred
		}
	}
	desc := u.text("wbRemoveDesc")
	if preferred {
		desc += u.text("wbRemoveDescPreferred")
	}
	ui.AlertDialog(u.state.removeOpen,
		u.textf("wbRemoveTitle", map[string]any{"name": label}), desc,
		ui.AlertButton{Label: u.text("wbCancel")},
		ui.AlertButton{Label: u.text("wbRemove"), Destructive: true, OnClick: func() { u.removeAccountByID(id) }})
}

func (u *UI) errorBanner() {
	t := theme.T()
	ui.Row().Style(s.Background(t.Color.Danger.Subtle), s.Radius(t.Radius.Card), s.Padding(t.Space.Px8, t.Space.Px12), s.Gap(t.Space.Px8)).Children(func() {
		comp.Icon(comp.IconProps{Name: icon.Warning, Size: t.Size.IconSM, Color: t.Color.Danger.Fg})
		comp.Text(comp.TextProps{Text: u.state.err, Style: t.Text.Caption, Color: t.Color.Danger.Fg, Selectable: true}).Style(s.Grow(1))
		comp.IconButton(comp.IconButtonProps{Icon: icon.Close, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: u.text("wbCloseHint")}).
			OnClick(func() {
				u.state.err = ""
				u.invalidate()
			})
	})
}

func (u *UI) accounts(snap Snapshot) {
	t := theme.T()
	ui.Column().Style(s.Gap(t.Space.Px8)).Children(func() {
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			comp.Text(comp.TextProps{Text: u.text("wbAccounts"), Style: t.Text.Label, Color: t.Color.Fg.Muted}).Style(s.Grow(1))
			label := u.text("wbRefreshUsage")
			if u.state.busy == "usage" {
				label = u.text("wbRefreshing")
			}
			u.textButton(label, u.state.busy != "", func() {
				u.run("usage", func() error {
					_, err := u.svc.RefreshUsage("")
					return err
				})
			})
		})
		u.settingsCard(func() {
			if len(snap.Accounts) == 0 {
				comp.Text(comp.TextProps{
					Text:  u.text("wbNoAccounts"),
					Style: t.Text.Caption, Color: t.Color.Fg.Muted,
				}).Style(s.Padding(t.Space.Px16))
			}
			for i, account := range snap.Accounts {
				if i > 0 {
					u.divider()
				}
				u.accountRow(account)
			}
			add := comp.Button(comp.ButtonProps{Label: u.text("wbAddAccount"), Icon: icon.Plus, Variant: comp.Ghost, Disabled: u.state.busy != ""})
			if u.state.busy == "" {
				add.OnClick(func() { u.startLogin("") })
			}
		})
	})
}

func (u *UI) accountRow(account AccountView) {
	t := theme.T()
	ui.Column().Style(s.Padding(t.Space.Px12, t.Space.Px16), s.Gap(t.Space.Px8)).Children(func() {
		ui.Row().Style(s.Gap(t.Space.Px6), s.Align(s.Center)).Children(func() {
			comp.Text(comp.TextProps{Text: account.Label, Style: t.Text.BodyStrong, Color: t.Color.Fg.Default}).Style(s.MaxLines(1))
			plan := u.text("wbPlanUnread")
			if account.Kind == "api_key" {
				plan = "API Key"
			}
			if account.Plan != nil && *account.Plan != "" {
				plan = *account.Plan
			}
			comp.Badge(comp.BadgeProps{Label: plan})
			if account.Status == "expired" {
				comp.Badge(comp.BadgeProps{Label: u.text("wbNeedsSignIn"), Tone: comp.RoleWarning})
			}
			if account.Status == "error" {
				comp.Badge(comp.BadgeProps{Label: u.text("wbReadFailed"), Tone: comp.RoleDanger})
			}
			if label := u.restLabel(account); label != "" {
				comp.Badge(comp.BadgeProps{Label: label, Tone: comp.RoleWarning})
			}
			ui.Spacer()
			u.accountActions(account)
		})
		ui.Column().Style(s.Gap(t.Space.Px6)).Children(func() {
			u.credits(account)
			if text := u.checkinText(account); text != "" {
				comp.Text(comp.TextProps{Text: text, Style: t.Text.Caption, Color: t.Color.Success.Fg})
			}
			if account.StatusMessage != nil && account.Status != "expired" {
				comp.Text(comp.TextProps{Text: u.text(*account.StatusMessage), Style: t.Text.Caption, Color: t.Color.Danger.Fg})
			}
			if account.RestReason != nil {
				comp.Text(comp.TextProps{Text: u.text(*account.RestReason), Style: t.Text.Caption, Color: t.Color.Fg.Muted})
			}
		})
	})
}

func (u *UI) credits(account AccountView) {
	t := theme.T()
	if account.Usage == nil {
		comp.Text(comp.TextProps{Text: u.text("wbCreditsUnread"), Style: t.Text.Caption, Color: t.Color.Fg.Muted})
		return
	}
	if len(account.Usage.Windows) == 0 {
		empty := u.text("wbNoUsageWindows")
		if account.Kind == "api_key" {
			empty = u.text("wbAPIKeyNoUsage")
		}
		if account.Usage.Error != nil && *account.Usage.Error != "" {
			empty = u.text(*account.Usage.Error)
		}
		comp.Text(comp.TextProps{Text: empty, Style: t.Text.Caption, Color: t.Color.Fg.Muted, MaxLines: 3})
		return
	}
	primary := account.Usage.Windows[0]
	for _, w := range account.Usage.Windows {
		if !w.Aside {
			primary = w
			break
		}
	}
	ui.Row().Style(s.Align(s.Center)).Children(func() {
		comp.Text(comp.TextProps{Text: u.usageLine(primary), Style: t.Text.Caption, Color: t.Color.Fg.Muted}).Style(s.Grow(1), s.MaxLines(1))
		if primary.RunsOut != nil {
			comp.Text(comp.TextProps{Text: u.textf("wbCreditsExpiring", map[string]any{"amount": formatNumber(*primary.RunsOut)}), Style: t.Text.Caption, Color: t.Color.Fg.Muted})
		}
		if primary.Refused {
			comp.Badge(comp.BadgeProps{Label: u.text("wbExhausted"), Tone: comp.RoleWarning})
		}
	})
	if percent := usagePercent(primary); percent != nil {
		ui.ProgressBar(*percent / 100).Style(s.Width(s.Fill))
	}
}

func (u *UI) accountActions(account AccountView) {
	t := theme.T()
	busy := u.state.busy != ""
	star := icon.Star
	starColor := s.Transparent
	starLabel := u.text("wbSetPreferred")
	if account.Preferred {
		star, starColor, starLabel = icon.StarFilled, t.Color.Warning.Solid, u.text("wbPreferred")
	}
	u.iconAction(star, starLabel, account.Preferred || busy, busy, starColor, func() {
		u.run("preferred:"+account.ID, func() error {
			return u.svc.SetPreferred(account.ID)
		})
	})
	u.iconAction(icon.LogIn, u.text("wbSignInAgain"), busy, busy, s.Transparent, func() {
		u.startLogin(account.ID)
	})
	if account.Kind != "api_key" {
		checkinBusy := u.state.busy == "checkin:"+account.ID
		label := u.text("wbCheckin")
		if account.CheckedIn {
			label = u.text("wbCheckedIn")
		}
		u.iconAction(icon.CalendarCheck, label, checkinBusy || busy || account.CheckedIn, checkinBusy || busy, s.Transparent, func() {
			u.run("checkin:"+account.ID, func() error {
				_, err := u.svc.Checkin(account.ID)
				return err
			})
		})
	}
	u.iconAction(icon.Trash, u.text("wbRemove"), busy, busy, t.Color.Danger.Fg, func() {
		u.state.removeID = account.ID
		u.state.removeOpen.Set(true)
		u.invalidate()
	})
}

// iconAction is a 26 DIP icon button. The dim look is a style state, so the
// row needs no hover poll.
func (u *UI) iconAction(name icon.Name, label string, disabled, dim bool, color s.Color, onClick func()) {
	t := theme.T()
	b := ui.ButtonBase().Style(
		s.Width(26), s.Height(26), s.Radius(t.Radius.Control),
		s.Align(s.Center), s.Justify(s.Center),
		s.When(!dim, s.Hover(s.Background(t.Color.State.Hover))),
		s.When(dim, s.Opacity(0.4)),
	).Label(label).Tooltip(label)
	ink := t.Color.Fg.Muted
	if color != s.Transparent {
		ink = color
	}
	b.Children(func() {
		comp.Icon(comp.IconProps{Name: name, Size: t.Size.IconSM, Color: ink})
	})
	if !disabled && onClick != nil {
		b.OnClick(onClick)
	}
}

func (u *UI) proxy(snap Snapshot) {
	t := theme.T()
	view := snap.Proxy
	providerText := map[string]string{
		"disabled":   "wbProviderDisabled",
		"registered": "wbProviderRegistered",
		"missing":    "wbProviderMissing",
		"conflict":   "wbProviderConflict",
		"error":      "wbProviderError",
	}[view.ProviderState]
	if providerText == "" {
		providerText = "wbProviderMissing"
	}
	providerText = u.text(providerText)
	providerDesc := u.text("wbProviderDesc")
	if view.ProviderMessage != "" {
		providerDesc = u.text(view.ProviderMessage)
	}
	endpoint := u.text("wbEndpointNotStarted")
	if view.Endpoint != "" {
		endpoint = view.Endpoint
	}
	ui.Column().Style(s.Gap(t.Space.Px8)).Children(func() {
		comp.Text(comp.TextProps{Text: u.text("wbProxySection"), Style: t.Text.Label, Color: t.Color.Fg.Muted})
		u.settingsCard(func() {
			u.switchRow(u.text("wbEnableProxy"), u.text("wbEnableProxyDesc"), view.Enabled, u.state.busy != "", func(on bool) {
				u.run("enabled", func() error {
					_, err := u.svc.SetEnabled(on)
					return err
				})
			})
			u.divider()
			u.row(u.text("wbLocalEndpoint"), u.text("wbLocalEndpointDesc"), func() {
				comp.Text(comp.TextProps{Text: endpoint, Style: t.Text.Code, Color: t.Color.Fg.Muted}).Style(s.MaxLines(1))
			})
			u.divider()
			u.row(u.text("wbProvider"), providerDesc, func() {
				ui.Row().Style(s.Gap(t.Space.Px6), s.Align(s.Center)).Children(func() {
					comp.Text(comp.TextProps{Text: providerText, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
					if len(snap.Accounts) > 0 && view.Enabled && view.ProviderState != "registered" {
						u.textButton(u.text("wbRegisterAgain"), u.state.busy != "", func() {
							u.run("repair", func() error {
								_, err := u.svc.RepairProvider()
								return err
							})
						})
					}
				})
			})
			u.divider()
			u.switchRow(u.text("wbAutoCheckin"), u.text("wbAutoCheckinDesc"), snap.AutoCheckin, u.state.busy != "", func(on bool) {
				u.run("auto", func() error {
					_, err := u.svc.SetAutoCheckin(on)
					return err
				})
			})
		})
	})
}

func (u *UI) switchRow(title, desc string, value bool, disabled bool, onChange func(bool)) {
	u.row(title, desc, func() {
		v := ui.NewSignal(value)
		e := comp.Switch(comp.SwitchProps{On: v, Disabled: disabled, A11yName: title})
		if !disabled && onChange != nil {
			e.OnChange(func() { onChange(v.Peek()) })
		}
	})
}

// row is a settings row via pattern.SettingsRow, so the page measures like
// every other settings surface.
func (u *UI) row(title, desc string, control func()) {
	pattern.SettingsRow(pattern.SettingsRowProps{
		Title: title, Description: desc, Control: control,
	})
}

func (u *UI) settingsCard(build func()) {
	pattern.SettingsCard(build)
}

func (u *UI) divider() {
	pattern.SettingsDivider()
}

func (u *UI) textButton(label string, disabled bool, onClick func()) {
	b := comp.Button(comp.ButtonProps{Label: label, Variant: comp.Ghost, Size: comp.SizeSM, Disabled: disabled})
	if !disabled && onClick != nil {
		b.OnClick(onClick)
	}
}

// run performs one page action off the UI thread and refreshes when it ends.
func (u *UI) run(key string, fn func() error) {
	if u.state.busy != "" {
		return
	}
	u.state.busy = key
	u.state.err = ""
	u.invalidate()
	go func() {
		err := fn()
		u.publish(func() {
			u.state.busy = ""
			if err != nil {
				u.state.err = u.text(err.Error())
			}
			if u.deps.ModelsChanged != nil {
				u.deps.ModelsChanged()
			}
			u.invalidate()
		})
	}()
}

func (u *UI) startLogin(accountID string) {
	if u.state.busy != "" {
		return
	}
	u.state.busy = "login"
	u.state.err = ""
	u.invalidate()
	go func() {
		id, url, instructions, err := u.svc.StartBrowserLogin(accountID)
		if err == nil {
			u.openURL(url)
		}
		u.publish(func() {
			u.state.busy = ""
			if err != nil {
				u.state.err = u.text(err.Error())
				u.invalidate()
				return
			}
			u.state.login = &loginView{
				ID: id, URL: url, Instructions: instructions,
				AccountID: accountID, State: "waiting",
			}
			u.state.loginOpen.Set(true)
			u.invalidate()
		})
	}()
}

func (u *UI) cancelLogin() {
	if u.state.login != nil {
		u.svc.CancelLogin(u.state.login.ID)
	}
	u.state.login = nil
	u.state.loginOpen.Set(false)
	u.invalidate()
}

// removeAccountByID removes the account the dialog was opened for: the alert
// closes the dialog's signal before the button runs, which clears the stored
// choice, so the ID is captured when the dialog is built.
func (u *UI) removeAccountByID(id string) {
	if id == "" {
		return
	}
	u.state.removeID = ""
	u.run("remove", func() error { return u.svc.RemoveAccount(id) })
}

// HandleLogin applies a service login event on the UI thread.
func (u *UI) HandleLogin(ev LoginEvent) {
	u.publish(func() {
		switch ev.State {
		case LoginWaiting:
			if u.state.login != nil && u.state.login.ID == ev.LoginID {
				u.state.login.Message = ev.Message
			}
		case LoginDone:
			if u.state.login != nil && u.state.login.ID == ev.LoginID {
				u.state.login = nil
				u.state.loginOpen.Set(false)
			}
			if u.deps.ModelsChanged != nil {
				u.deps.ModelsChanged()
			}
		case LoginFailed:
			if u.state.login != nil && u.state.login.ID == ev.LoginID {
				u.state.login.State = "failed"
				u.state.login.Message = ev.Message
			}
		}
		u.invalidate()
	})
}

func (u *UI) publish(fn func()) {
	if u.deps.Dispatch != nil {
		u.deps.Dispatch(fn)
		return
	}
	fn()
}

func (u *UI) invalidate() {
	u.state.rev.Update(func(n int) int { return n + 1 })
	if u.deps.Invalidate != nil {
		u.deps.Invalidate()
	}
}

func (u *UI) openURL(url string) {
	if u.deps.OpenURL != nil {
		u.deps.OpenURL(url)
	}
}

// formatNumber renders a credit count: up to two decimals, thousands
// separators, no trailing zeros.
func formatNumber(f float64) string {
	neg := f < 0
	if neg {
		f = -f
	}
	whole := int64(f)
	frac := f - float64(whole)
	intPart := fmt.Sprintf("%d", whole)
	var b strings.Builder
	for i, r := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	out := b.String()
	if frac >= 0.005 {
		cents := fmt.Sprintf("%.2f", frac)
		out += strings.TrimPrefix(cents, "0")
		out = strings.TrimRight(out, "0")
		out = strings.TrimRight(out, ".")
	}
	if neg {
		out = "-" + out
	}
	return out
}

func usageRemaining(w UsageWindow) *float64 {
	if w.Amount != nil && w.Limit != nil {
		left := *w.Limit - *w.Amount
		if left < 0 {
			left = 0
		}
		return &left
	}
	return w.Balance
}

func usagePercent(w UsageWindow) *float64 {
	if w.Amount == nil || w.Limit == nil || *w.Limit <= 0 {
		return nil
	}
	p := 100 * (*w.Limit - *w.Amount) / *w.Limit
	if p < 0 {
		p = 0
	}
	if p > 100 {
		p = 100
	}
	return &p
}

func (u *UI) usageLine(w UsageWindow) string {
	var value string
	if left := usageRemaining(w); left != nil {
		value = formatNumber(*left)
		if w.Limit != nil {
			value += " / " + formatNumber(*w.Limit)
		}
	} else if w.Display != nil {
		value = *w.Display
	}
	name := w.Name
	if name == "" {
		name = u.text("wbCreditsName")
	}
	if value == "" {
		return name
	}
	return name + " · " + value
}

func (u *UI) restLabel(account AccountView) string {
	left := account.RestUntil - time.Now().UnixMilli()
	if left <= 0 {
		return ""
	}
	minutes := int((left + 59999) / 60000)
	if minutes < 1 {
		minutes = 1
	}
	if minutes >= 60 {
		return u.textf("wbCooldownHours", map[string]any{"hours": minutes / 60, "minutes": minutes % 60})
	}
	return u.textf("wbCooldownMinutes", map[string]any{"minutes": minutes})
}

func (u *UI) checkinText(account AccountView) string {
	c := account.Checkin
	if c == nil {
		return ""
	}
	if account.CheckedIn {
		text := u.text("wbCheckinToday")
		if c.Credit != nil {
			text += " +" + formatNumber(*c.Credit)
		}
		if c.Streak != nil {
			text += " · " + u.textf("wbCheckinStreak", map[string]any{"count": *c.Streak})
		}
		return text
	}
	labels := map[CheckinOutcome]string{
		CheckinDone: "wbCheckinDone", CheckinClaimed: "wbCheckinDone",
		CheckinFailed: "wbCheckinFailed", CheckinIneligible: "wbCheckinIneligible",
		CheckinInactive: "wbCheckinInactive",
	}
	outcome := u.text(labels[c.Outcome])
	today := time.Now().Format("2006-01-02")
	if c.Day == today {
		text := u.textf("wbCheckinTodayState", map[string]any{"state": outcome})
		if c.Message != "" {
			text += " · " + u.text(c.Message)
		}
		return text
	}
	return u.textf("wbCheckinLast", map[string]any{"date": time.UnixMilli(c.At).Format("01/02")})
}
