package workbuddy

// The WorkBuddy settings page and its dialogs. It is a Go port of the old
// features/workbuddy page, drawn only with design-system tokens and
// components so the bundled extension has no app-private visual helpers.

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"poietica/internal/ui/comp"
	"poietica/internal/ui/icon"
	"poietica/internal/ui/theme"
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
	svc   *Service
	deps  UIDeps
	state pageState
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
	t := theme.T(c)
	snap := u.svc.Snapshot()
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).WidthPercent(100).MaxWidth(720).Margin(0, ui.Auto).
			Padding(t.Space.Px24, t.Space.Px32, t.Space.Px48, t.Space.Px32).
			Gap(t.Space.Px24).Children(func() {
			comp.Text(c, comp.TextProps{Text: "反向代理", Style: t.Text.Heading, Color: t.Color.Fg.Default})
			if u.state.err != "" {
				u.errorBanner(c)
			}
			u.accounts(c, snap)
			u.proxy(c, snap)
		})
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
				comp.Text(c, comp.TextProps{Text: "WorkBuddy 登录", Style: t.Text.Title, Color: t.Color.Fg.Default})
				comp.Text(c, comp.TextProps{Text: login.Instructions, Style: t.Text.Caption, Color: t.Color.Fg.Muted, MaxLines: 4})
				comp.Text(c, comp.TextProps{Text: login.URL, Style: t.Text.Code, Color: t.Color.Fg.Muted, Selectable: true, MaxLines: 5})
				ui.Row(c).Gap(t.Space.Px8).AlignItems(ui.Center).Children(func() {
					if comp.Button(c, comp.ButtonProps{Label: "在浏览器中打开", Variant: comp.Secondary, Size: comp.SizeSM}).Clicked() {
						u.openURL(login.URL)
					}
					if comp.Button(c, comp.ButtonProps{Label: "复制链接", Variant: comp.Ghost, Size: comp.SizeSM}).Clicked() {
						if u.deps.CopyText != nil {
							u.deps.CopyText(login.URL)
						}
					}
				})
				if login.State == "waiting" {
					ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
						comp.Icon(c, comp.IconProps{Name: icon.Clock, Size: t.Size.IconSM})
						comp.Text(c, comp.TextProps{Text: "等待浏览器完成授权…", Style: t.Text.Caption, Color: t.Color.Fg.Muted})
					})
				}
				if login.State == "failed" {
					comp.Text(c, comp.TextProps{Text: login.Message, Style: t.Text.Caption, Color: t.Color.Danger.Fg, MaxLines: 4})
				}
				ui.Row(c).Gap(t.Space.Px8).Children(func() {
					ui.Spacer(c)
					label := "取消"
					if login.State != "waiting" {
						label = "关闭"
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
		desc := "移除后，这个账号的令牌和积分缓存会从本机删除。"
		if preferred {
			desc += "它是当前首选账号，移除后会自动换下一个。"
		}
		choice := ui.AlertDialog(c, &u.state.removeOpen,
			fmt.Sprintf("移除 %s？", label), desc, "取消", "移除")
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
		if comp.IconButton(c, comp.IconButtonProps{Icon: icon.Close, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: "关闭提示"}).Clicked() {
			u.state.err = ""
		}
	})
}

func (u *UI) accounts(c *ui.Context, snap Snapshot) {
	t := theme.T(c)
	ui.Column(c).Gap(t.Space.Px8).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			comp.Text(c, comp.TextProps{Text: "账号", Style: t.Text.Label, Color: t.Color.Fg.Muted}).Grow(1)
			label := "刷新积分"
			if u.state.busy == "usage" {
				label = "刷新中…"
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
					Text:  "还没有 WorkBuddy 账号。登录后，这里会显示套餐、积分和每日签到。",
					Style: t.Text.Caption, Color: t.Color.Fg.Muted,
				}).Padding(t.Space.Px16)
			}
			for i, account := range snap.Accounts {
				if i > 0 {
					u.divider(c)
				}
				u.accountRow(c, account)
			}
			add := comp.Button(c, comp.ButtonProps{Label: "添加 WorkBuddy 账号", Icon: icon.Plus, Variant: comp.Ghost, Disabled: u.state.busy != ""})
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
			plan := "未读取套餐"
			if account.Kind == "api_key" {
				plan = "API Key"
			}
			if account.Plan != nil && *account.Plan != "" {
				plan = *account.Plan
			}
			comp.Badge(c, comp.BadgeProps{Label: plan})
			if account.Status == "expired" {
				comp.Badge(c, comp.BadgeProps{Label: "需要重新登录", Tone: comp.RoleWarning})
			}
			if account.Status == "error" {
				comp.Badge(c, comp.BadgeProps{Label: "读取失败", Tone: comp.RoleDanger})
			}
			if label := restLabel(account); label != "" {
				comp.Badge(c, comp.BadgeProps{Label: label, Tone: comp.RoleWarning})
			}
			ui.Spacer(c)
			u.accountActions(c, account)
		})
		ui.Column(c).Gap(t.Space.Px6).Children(func() {
			u.credits(c, account)
			if text := checkinText(account); text != "" {
				comp.Text(c, comp.TextProps{Text: text, Style: t.Text.Caption, Color: t.Color.Success.Fg})
			}
			if account.StatusMessage != nil && account.Status != "expired" {
				comp.Text(c, comp.TextProps{Text: *account.StatusMessage, Style: t.Text.Caption, Color: t.Color.Danger.Fg})
			}
			if account.RestReason != nil {
				comp.Text(c, comp.TextProps{Text: *account.RestReason, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
			}
		})
	})
}

func (u *UI) credits(c *ui.Context, account AccountView) {
	t := theme.T(c)
	if account.Usage == nil {
		comp.Text(c, comp.TextProps{Text: "积分尚未读取，点右上角刷新。", Style: t.Text.Caption, Color: t.Color.Fg.Muted})
		return
	}
	if len(account.Usage.Windows) == 0 {
		empty := "上游没有返回积分窗口。"
		if account.Kind == "api_key" {
			empty = "API Key 账号不提供积分读数。"
		}
		if account.Usage.Error != nil && *account.Usage.Error != "" {
			empty = *account.Usage.Error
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
		comp.Text(c, comp.TextProps{Text: usageLine(primary), Style: t.Text.Caption, Color: t.Color.Fg.Muted}).Grow(1).SingleLine()
		if primary.RunsOut != nil {
			comp.Text(c, comp.TextProps{Text: formatNumber(*primary.RunsOut) + " 积分即将到期", Style: t.Text.Caption, Color: t.Color.Fg.Muted})
		}
		if primary.Refused {
			comp.Badge(c, comp.BadgeProps{Label: "已用尽", Tone: comp.RoleWarning})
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
	starLabel := "设为首选"
	if account.Preferred {
		star, starColor, starLabel = icon.StarFilled, t.Color.Warning.Solid, "首选"
	}
	u.iconAction(c, star, starLabel, account.Preferred || busy, busy, starColor, func() {
		u.run("preferred:"+account.ID, func() error {
			return u.svc.SetPreferred(account.ID)
		})
	})
	u.iconAction(c, icon.LogIn, "重新登录", busy, busy, ui.Transparent, func() {
		u.startLogin(account.ID)
	})
	if account.Kind != "api_key" {
		checkinBusy := u.state.busy == "checkin:"+account.ID
		label := "签到"
		if account.CheckedIn {
			label = "今日已签到"
		}
		u.iconAction(c, icon.CalendarCheck, label, checkinBusy || busy || account.CheckedIn, checkinBusy || busy, ui.Transparent, func() {
			u.run("checkin:"+account.ID, func() error {
				_, err := u.svc.Checkin(account.ID)
				return err
			})
		})
	}
	u.iconAction(c, icon.Trash, "移除", busy, busy, t.Color.Danger.Fg, func() {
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
		"disabled": "未启用", "registered": "已注册为模型服务商",
		"missing": "未注册", "conflict": "workbuddy 已被占用", "error": "注册失败",
	}[view.ProviderState]
	if providerText == "" {
		providerText = "未注册"
	}
	providerDesc := "注册后会在「模型」里出现 WorkBuddy 服务商。"
	if view.ProviderMessage != "" {
		providerDesc = view.ProviderMessage
	}
	endpoint := "未启动"
	if view.Endpoint != "" {
		endpoint = view.Endpoint
	}
	ui.Column(c).Gap(t.Space.Px8).Children(func() {
		comp.Text(c, comp.TextProps{Text: "反代", Style: t.Text.Label, Color: t.Color.Fg.Muted})
		u.settingsCard(c, func() {
			u.switchRow(c, "启用内置反代", "只监听本机，只把 OpenAI 兼容的对话请求转发到 WorkBuddy；不代理其它站点。", view.Enabled, u.state.busy != "", func(on bool) {
				u.run("enabled", func() error {
					_, err := u.svc.SetEnabled(on)
					return err
				})
			})
			u.divider(c)
			u.row(c, "本地端点", "omp 用这条地址访问本地反代。", func() {
				comp.Text(c, comp.TextProps{Text: endpoint, Style: t.Text.Code, Color: t.Color.Fg.Muted}).SingleLine()
			})
			u.divider(c)
			u.row(c, "模型服务商", providerDesc, func() {
				ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
					comp.Text(c, comp.TextProps{Text: providerText, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
					if len(snap.Accounts) > 0 && view.Enabled && view.ProviderState != "registered" {
						u.textButton(c, "重新注册", u.state.busy != "", func() {
							u.run("repair", func() error {
								_, err := u.svc.RepairProvider()
								return err
							})
						})
					}
				})
			})
			u.divider(c)
			u.switchRow(c, "每日自动签到", "应用运行时，每天第一次打开就替所有已登录账号领一次；失败会在账号下写明。", snap.AutoCheckin, u.state.busy != "", func(on bool) {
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

// row is one settings row: title and description on the left, control on the
// right.
func (u *UI) row(c *ui.Context, title, desc string, control func()) {
	t := theme.T(c)
	ui.Row(c).Padding(t.Space.Px12, t.Space.Px16).Gap(t.Space.Px16).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Gap(t.Space.Px2).Children(func() {
			comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Body, Color: t.Color.Fg.Default})
			if desc != "" {
				comp.Text(c, comp.TextProps{Text: desc, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
			}
		})
		if control != nil {
			control()
		}
	})
}

func (u *UI) settingsCard(c *ui.Context, build func()) {
	t := theme.T(c)
	card := ui.Column(c).Background(t.Color.Bg.Surface).Radius(t.Radius.Card).
		Border(t.Border.Default, t.Color.Border.Default).Clip()
	card.Children(build)
}

func (u *UI) divider(c *ui.Context) {
	t := theme.T(c)
	ui.Box(c).Height(t.Border.Default).FillWidth().Background(t.Color.Border.Subtle).Margin(0, t.Space.Px16)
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
				u.state.err = err.Error()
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
				u.state.err = err.Error()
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

func usageLine(w UsageWindow) string {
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
		name = "Credits"
	}
	if value == "" {
		return name
	}
	return name + " · " + value
}

func restLabel(account AccountView) string {
	left := account.RestUntil - time.Now().UnixMilli()
	if left <= 0 {
		return ""
	}
	minutes := int((left + 59999) / 60000)
	if minutes < 1 {
		minutes = 1
	}
	if minutes >= 60 {
		return fmt.Sprintf("冷却中 · %d 小时 %d 分后重试", minutes/60, minutes%60)
	}
	return fmt.Sprintf("冷却中 · %d 分钟后重试", minutes)
}

func checkinText(account AccountView) string {
	c := account.Checkin
	if c == nil {
		return ""
	}
	if account.CheckedIn {
		text := "今日已签到"
		if c.Credit != nil {
			text += " +" + formatNumber(*c.Credit)
		}
		if c.Streak != nil {
			text += fmt.Sprintf(" · 连续 %d 天", *c.Streak)
		}
		return text
	}
	labels := map[CheckinOutcome]string{
		CheckinDone: "已签到", CheckinClaimed: "已签到",
		CheckinFailed: "失败", CheckinIneligible: "不可用",
		CheckinInactive: "未开放",
	}
	today := time.Now().Format("2006-01-02")
	if c.Day == today {
		text := "今日签到：" + labels[c.Outcome]
		if c.Message != "" {
			text += " · " + c.Message
		}
		return text
	}
	return "上次签到 " + time.UnixMilli(c.At).Format("01/02")
}
