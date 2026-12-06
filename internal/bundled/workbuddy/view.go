package workbuddy

// The WorkBuddy settings page and its dialogs. It is a Go port of the old
// features/workbuddy page, drawn only with design-system tokens and
// components so the bundled extension has no app-private visual helpers.

import (
	"fmt"
	"github.com/egoist/mygo/i18n"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

// UIDeps are the host services the page needs: the UI-thread dispatcher, a
// repaint request, the browser and clipboard, and a model-list refresh.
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
	login      *loginView
	loginOpen  bool
	err        string
	busy       string
	removeID   string
	removeOpen bool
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
func (u *UI) Page(c *ui.Context, section string) bool {
	if section != "proxy" {
		return false
	}
	snap := u.svc.Snapshot()
	pattern.SettingsPage(c, pattern.SettingsPageProps{
		Title: u.text("wbProxyTitle"),
		Body: func() {
			if u.state.err != "" {
				u.errorBanner(c)
			}
			u.accounts(c, snap)
			u.proxy(c, snap)
		},
	})
	return true
}

// Dialogs draws the login and remove modals. The host calls it from the root
// view so they survive navigation.
func (u *UI) Dialogs(c *ui.Context) {
	t := theme.T(c)
	if u.state.loginOpen && u.state.login != nil {
		login := u.state.login
		ui.Modal(c, &u.state.loginOpen, func() {
			ui.Column(c).Width(460).Padding(t.Space.Px20).Gap(t.Space.Px12).Children(func() {
				comp.Text(c, comp.TextProps{Text: u.text("wbLoginTitle"), Style: t.Text.Title, Color: t.Color.Fg.Default})
				comp.Text(c, comp.TextProps{Text: u.text(login.Instructions), Style: t.Text.Caption, Color: t.Color.Fg.Muted, MaxLines: 4})
				comp.Text(c, comp.TextProps{Text: login.URL, Style: t.Text.Code, Color: t.Color.Fg.Muted, Selectable: true, MaxLines: 5})
				ui.Row(c).Gap(t.Space.Px8).AlignItems(ui.Center).Children(func() {
					if comp.Button(c, comp.ButtonProps{Label: u.text("wbOpenInBrowser"), Variant: comp.Secondary, Size: comp.SizeSM}).Clicked() {
						u.openURL(login.URL)
					}
					if comp.Button(c, comp.ButtonProps{Label: u.text("wbCopyLink"), Variant: comp.Ghost, Size: comp.SizeSM}).Clicked() {
						if u.deps.CopyText != nil {
							u.deps.CopyText(login.URL)
						}
					}
				})
				if login.State == "waiting" {
					ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
						comp.Icon(c, comp.IconProps{Name: icon.Clock, Size: t.Size.IconSM})
						comp.Text(c, comp.TextProps{Text: u.text("wbWaitingBrowser"), Style: t.Text.Caption, Color: t.Color.Fg.Muted})
					})
				}
				if login.State == "failed" {
					comp.Text(c, comp.TextProps{Text: u.text(login.Message), Style: t.Text.Caption, Color: t.Color.Danger.Fg, MaxLines: 4})
				}
				ui.Row(c).Gap(t.Space.Px8).Children(func() {
					ui.Spacer(c)
					label := u.text("wbCancel")
					if login.State != "waiting" {
						label = u.text("wbClose")
					}
					if comp.Button(c, comp.ButtonProps{Label: label, Variant: comp.Ghost, Size: comp.SizeSM}).Clicked() {
						u.cancelLogin()
					}
				})
			})
		})
		if !u.state.loginOpen && u.state.login != nil {
			u.cancelLogin()
		}
	}
	if u.state.removeOpen {
		label, preferred := "", false
		for _, account := range u.svc.Snapshot().Accounts {
			if account.ID == u.state.removeID {
				label, preferred = account.Label, account.Preferred
			}
		}
		desc := u.text("wbRemoveDesc")
		if preferred {
			desc += u.text("wbRemoveDescPreferred")
		}
		choice := ui.AlertDialog(c, &u.state.removeOpen,
			u.textf("wbRemoveTitle", map[string]any{"name": label}), desc, u.text("wbCancel"), u.text("wbRemove"))
		if choice == 1 {
			u.removeAccount()
		} else if choice >= 0 {
			u.state.removeID = ""
		}
	}
}

// ---- sections ----------------------------------------------------------------------

func (u *UI) errorBanner(c *ui.Context) {
	t := theme.T(c)
	ui.Row(c).Background(t.Color.Danger.Subtle).Radius(t.Radius.Card).
		Padding(t.Space.Px8, t.Space.Px12).Gap(t.Space.Px8).Children(func() {
		comp.Icon(c, comp.IconProps{Name: icon.Warning, Size: t.Size.IconSM, Color: t.Color.Danger.Fg})
		comp.Text(c, comp.TextProps{Text: u.state.err, Style: t.Text.Caption, Color: t.Color.Danger.Fg, Selectable: true}).Grow(1)
		if comp.IconButton(c, comp.IconButtonProps{Icon: icon.Close, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: u.text("wbCloseHint")}).Clicked() {
			u.state.err = ""
		}
	})
}

func (u *UI) accounts(c *ui.Context, snap Snapshot) {
	t := theme.T(c)
	ui.Column(c).Gap(t.Space.Px8).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			comp.Text(c, comp.TextProps{Text: u.text("wbAccounts"), Style: t.Text.Label, Color: t.Color.Fg.Muted}).Grow(1)
			label := u.text("wbRefreshUsage")
			if u.state.busy == "usage" {
				label = u.text("wbRefreshing")
			}
			u.textButton(c, label, u.state.busy != "", func() {
				u.run("usage", func() error {
					_, err := u.svc.RefreshUsage("")
					return err
				})
			})
		})
		u.settingsCard(c, func() {
			if len(snap.Accounts) == 0 {
				comp.Text(c, comp.TextProps{
					Text:  u.text("wbNoAccounts"),
					Style: t.Text.Caption, Color: t.Color.Fg.Muted,
				}).Padding(t.Space.Px16)
			}
			for i, account := range snap.Accounts {
				if i > 0 {
					u.divider(c)
				}
				u.accountRow(c, account)
			}
			add := comp.Button(c, comp.ButtonProps{Label: u.text("wbAddAccount"), Icon: icon.Plus, Variant: comp.Ghost, Disabled: u.state.busy != ""})
			if add.Clicked() {
				u.startLogin("")
			}
		})
	})
}

func (u *UI) accountRow(c *ui.Context, account AccountView) {
	t := theme.T(c)
	ui.Column(c).Padding(t.Space.Px12, t.Space.Px16).Gap(t.Space.Px8).Children(func() {
		ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
			comp.Text(c, comp.TextProps{Text: account.Label, Style: t.Text.BodyStrong, Color: t.Color.Fg.Default}).SingleLine()
			plan := u.text("wbPlanUnread")
			if account.Kind == "api_key" {
				plan = "API Key"
			}
			if account.Plan != nil && *account.Plan != "" {
				plan = *account.Plan
			}
			comp.Badge(c, comp.BadgeProps{Label: plan})
			if account.Status == "expired" {
				comp.Badge(c, comp.BadgeProps{Label: u.text("wbNeedsSignIn"), Tone: comp.RoleWarning})
			}
			if account.Status == "error" {
				comp.Badge(c, comp.BadgeProps{Label: u.text("wbReadFailed"), Tone: comp.RoleDanger})
			}
			if label := u.restLabel(account); label != "" {
				comp.Badge(c, comp.BadgeProps{Label: label, Tone: comp.RoleWarning})
			}
			ui.Spacer(c)
			u.accountActions(c, account)
		})
		ui.Column(c).Gap(t.Space.Px6).Children(func() {
			u.credits(c, account)
			if text := u.checkinText(account); text != "" {
				comp.Text(c, comp.TextProps{Text: text, Style: t.Text.Caption, Color: t.Color.Success.Fg})
			}
			if account.StatusMessage != nil && account.Status != "expired" {
				comp.Text(c, comp.TextProps{Text: u.text(*account.StatusMessage), Style: t.Text.Caption, Color: t.Color.Danger.Fg})
			}
			if account.RestReason != nil {
				comp.Text(c, comp.TextProps{Text: u.text(*account.RestReason), Style: t.Text.Caption, Color: t.Color.Fg.Muted})
			}
		})
	})
}

func (u *UI) credits(c *ui.Context, account AccountView) {
	t := theme.T(c)
	if account.Usage == nil {
		comp.Text(c, comp.TextProps{Text: u.text("wbCreditsUnread"), Style: t.Text.Caption, Color: t.Color.Fg.Muted})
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
		comp.Text(c, comp.TextProps{Text: empty, Style: t.Text.Caption, Color: t.Color.Fg.Muted, MaxLines: 3})
		return
	}
	primary := account.Usage.Windows[0]
	for _, w := range account.Usage.Windows {
		if !w.Aside {
			primary = w
			break
		}
	}
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		comp.Text(c, comp.TextProps{Text: u.usageLine(primary), Style: t.Text.Caption, Color: t.Color.Fg.Muted}).Grow(1).SingleLine()
		if primary.RunsOut != nil {
			comp.Text(c, comp.TextProps{Text: u.textf("wbCreditsExpiring", map[string]any{"amount": formatNumber(*primary.RunsOut)}), Style: t.Text.Caption, Color: t.Color.Fg.Muted})
		}
		if primary.Refused {
			comp.Badge(c, comp.BadgeProps{Label: u.text("wbExhausted"), Tone: comp.RoleWarning})
		}
	})
	if percent := usagePercent(primary); percent != nil {
		ui.Progress(c, *percent/100).FillWidth()
	}
}

func (u *UI) accountActions(c *ui.Context, account AccountView) {
	t := theme.T(c)
	busy := u.state.busy != ""
	star := icon.Star
	starColor := ui.Transparent
	starLabel := u.text("wbSetPreferred")
	if account.Preferred {
		star, starColor, starLabel = icon.StarFilled, t.Color.Warning.Solid, u.text("wbPreferred")
	}
	u.iconAction(c, star, starLabel, account.Preferred || busy, busy, starColor, func() {
		u.run("preferred:"+account.ID, func() error {
			return u.svc.SetPreferred(account.ID)
		})
	})
	u.iconAction(c, icon.LogIn, u.text("wbSignInAgain"), busy, busy, ui.Transparent, func() {
		u.startLogin(account.ID)
	})
	if account.Kind != "api_key" {
		checkinBusy := u.state.busy == "checkin:"+account.ID
		label := u.text("wbCheckin")
		if account.CheckedIn {
			label = u.text("wbCheckedIn")
		}
		u.iconAction(c, icon.CalendarCheck, label, checkinBusy || busy || account.CheckedIn, checkinBusy || busy, ui.Transparent, func() {
			u.run("checkin:"+account.ID, func() error {
				_, err := u.svc.Checkin(account.ID)
				return err
			})
		})
	}
	u.iconAction(c, icon.Trash, u.text("wbRemove"), busy, busy, t.Color.Danger.Fg, func() {
		u.state.removeID = account.ID
		u.state.removeOpen = true
	})
}

func (u *UI) iconAction(c *ui.Context, name icon.Name, label string, disabled, dim bool, color ui.Color, onClick func()) {
	t := theme.T(c)
	b := ui.ButtonBase(c).Size(26, 26).Radius(t.Radius.Control).Center().Label(label).Tooltip(label)
	if dim {
		b.Opacity(0.4)
	} else if b.Hovered() {
		b.Background(t.Color.State.Hover)
	}
	ink := t.Color.Fg.Muted
	if color != ui.Transparent {
		ink = color
	}
	b.Children(func() {
		comp.Icon(c, comp.IconProps{Name: name, Size: t.Size.IconSM, Color: ink})
	})
	if !disabled && onClick != nil {
		b.OnClick(onClick)
	}
}

func (u *UI) proxy(c *ui.Context, snap Snapshot) {
	t := theme.T(c)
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
	ui.Column(c).Gap(t.Space.Px8).Children(func() {
		comp.Text(c, comp.TextProps{Text: u.text("wbProxySection"), Style: t.Text.Label, Color: t.Color.Fg.Muted})
		u.settingsCard(c, func() {
			u.switchRow(c, u.text("wbEnableProxy"), u.text("wbEnableProxyDesc"), view.Enabled, u.state.busy != "", func(on bool) {
				u.run("enabled", func() error {
					_, err := u.svc.SetEnabled(on)
					return err
				})
			})
			u.divider(c)
			u.row(c, u.text("wbLocalEndpoint"), u.text("wbLocalEndpointDesc"), func() {
				comp.Text(c, comp.TextProps{Text: endpoint, Style: t.Text.Code, Color: t.Color.Fg.Muted}).SingleLine()
			})
			u.divider(c)
			u.row(c, u.text("wbProvider"), providerDesc, func() {
				ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
					comp.Text(c, comp.TextProps{Text: providerText, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
					if len(snap.Accounts) > 0 && view.Enabled && view.ProviderState != "registered" {
						u.textButton(c, u.text("wbRegisterAgain"), u.state.busy != "", func() {
							u.run("repair", func() error {
								_, err := u.svc.RepairProvider()
								return err
							})
						})
					}
				})
			})
			u.divider(c)
			u.switchRow(c, u.text("wbAutoCheckin"), u.text("wbAutoCheckinDesc"), snap.AutoCheckin, u.state.busy != "", func(on bool) {
				u.run("auto", func() error {
					_, err := u.svc.SetAutoCheckin(on)
					return err
				})
			})
		})
	})
}

func (u *UI) switchRow(c *ui.Context, title, desc string, value bool, disabled bool, onChange func(bool)) {
	u.row(c, title, desc, func() {
		v := value
		e := comp.Switch(c, comp.SwitchProps{On: &v, Disabled: disabled, A11yName: title})
		if !disabled && e.Changed() {
			onChange(v)
		}
	})
}

// row is one settings row: title and description on the left, controls on the
// right. It is pattern.SettingsRow, so the page measures like every other
// settings surface.
func (u *UI) row(c *ui.Context, title, desc string, control func()) {
	pattern.SettingsRow(c, pattern.SettingsRowProps{
		Title: title, Description: desc, Control: control,
	})
}

// settingsCard is the surface the page's sections draw their rows on.
func (u *UI) settingsCard(c *ui.Context, build func()) {
	pattern.SettingsCard(c, build)
}

// divider is the inset rule between two rows of one card.
func (u *UI) divider(c *ui.Context) {
	pattern.SettingsDivider(c)
}

func (u *UI) textButton(c *ui.Context, label string, disabled bool, onClick func()) {
	b := comp.Button(c, comp.ButtonProps{Label: label, Variant: comp.Ghost, Size: comp.SizeSM, Disabled: disabled})
	if !disabled && b.Clicked() {
		onClick()
	}
}

// ---- actions -----------------------------------------------------------------------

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
			u.state.loginOpen = true
			u.invalidate()
		})
	}()
}

func (u *UI) cancelLogin() {
	if u.state.login != nil {
		u.svc.CancelLogin(u.state.login.ID)
	}
	u.state.login = nil
	u.state.loginOpen = false
	u.invalidate()
}

func (u *UI) removeAccount() {
	id := u.state.removeID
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
				u.state.loginOpen = false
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
	if u.deps.Invalidate != nil {
		u.deps.Invalidate()
	}
}

func (u *UI) openURL(url string) {
	if u.deps.OpenURL != nil {
		u.deps.OpenURL(url)
	}
}

// ---- formatting --------------------------------------------------------------------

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
