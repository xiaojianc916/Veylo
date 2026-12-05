package app

// The WorkBuddy built-in plugin's settings page and model registration. The
// page is a Go port of features/workbuddy/src/ui/workbuddy-page.tsx: the same
// account rows, credit line, proxy rows and login dialog.

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"poietica/internal/domain"
	"poietica/internal/workbuddy"
)

const wbProfilesKey = "profile_ids"

type wbLoginView struct {
	ID           string
	URL          string
	Instructions string
	AccountID    string
	State        string // waiting | failed
	Message      string
}

// workbuddyLoginEvent updates the login dialog from the service's events.
func (a *App) workbuddyLoginEvent(ev workbuddy.LoginEvent) {
	a.dispatch(func() {
		switch ev.State {
		case workbuddy.LoginWaiting:
			if a.wbLogin != nil && a.wbLogin.ID == ev.LoginID {
				a.wbLogin.Message = ev.Message
			}
		case workbuddy.LoginDone:
			if a.wbLogin != nil && a.wbLogin.ID == ev.LoginID {
				a.wbLogin = nil
				a.wbLoginOpen = false
			}
			a.ReloadProfiles()
		case workbuddy.LoginFailed:
			if a.wbLogin != nil && a.wbLogin.ID == ev.LoginID {
				a.wbLogin.State = "failed"
				a.wbLogin.Message = ev.Message
			}
		}
		a.invalidate()
	})
}

// ---- model list registration ---------------------------------------------------

func (a *App) wbTrackedProfiles() []string {
	raw, _ := a.store.PluginValue(workbuddy.PluginID, wbProfilesKey)
	if raw == "" {
		return nil
	}
	var ids []string
	if json.Unmarshal([]byte(raw), &ids) != nil {
		return nil
	}
	return ids
}

func (a *App) setWbTrackedProfiles(ids []string) {
	raw, _ := json.Marshal(ids)
	_ = a.store.SetPluginValue(workbuddy.PluginID, wbProfilesKey, string(raw))
}

// registerWorkBuddyModels makes one profile per WorkBuddy chat model. The
// profiles point at the proxy's current port and secret, which change on every
// start; tracking their IDs is what lets the next start update them rather
// than create a second set.
func (a *App) registerWorkBuddyModels(baseURL string, models []workbuddy.Model) error {
	tracked := a.wbTrackedProfiles()
	trackedSet := map[string]bool{}
	profiles, err := a.store.ListProfiles()
	if err != nil {
		return err
	}
	byID := map[string]domain.Profile{}
	takenNames := map[string]bool{}
	for _, p := range profiles {
		byID[p.ID] = p
	}
	for _, id := range tracked {
		trackedSet[id] = true
	}
	for _, p := range profiles {
		if !trackedSet[p.ID] {
			takenNames[p.Name] = true
		}
	}
	byModel := map[string]domain.Profile{}
	for _, id := range tracked {
		if p, ok := byID[id]; ok {
			byModel[p.Model] = p
		}
	}
	var next []string
	for _, m := range models {
		name := "WorkBuddy · " + m.Name
		if takenNames[name] {
			name = name + " (" + m.ID + ")"
		}
		existing, ok := byModel[m.ID]
		if ok {
			existing.Name = name
			existing.Kind = domain.ProfileOpenAI
			existing.BaseURL = baseURL
			existing.Model = m.ID
			existing.APIKey = "workbuddy"
			existing.Efforts = append([]string(nil), m.Efforts...)
			existing.DefaultEffort = m.DefaultEffort
			if existing.MaxTokens <= 0 {
				existing.MaxTokens = 8192
			}
			if existing.Temperature == 0 {
				existing.Temperature = 0.7
			}
			if err := a.store.UpdateProfile(existing); err == nil {
				next = append(next, existing.ID)
				takenNames[name] = true
				continue
			}
		}
		created, err := a.store.CreateProfile(domain.Profile{
			Name:          name,
			Kind:          domain.ProfileOpenAI,
			BaseURL:       baseURL,
			Model:         m.ID,
			APIKey:        "workbuddy",
			MaxTokens:     8192,
			Temperature:   0.7,
			Efforts:       append([]string(nil), m.Efforts...),
			DefaultEffort: m.DefaultEffort,
		})
		if err != nil {
			return err
		}
		next = append(next, created.ID)
		takenNames[name] = true
	}
	for _, id := range tracked {
		keep := false
		for _, n := range next {
			if n == id {
				keep = true
				break
			}
		}
		if !keep {
			_ = a.store.DeleteProfile(id)
		}
	}
	a.setWbTrackedProfiles(next)
	return nil
}

// removeWorkBuddyModels deletes the profiles the proxy registered.
func (a *App) removeWorkBuddyModels() error {
	for _, id := range a.wbTrackedProfiles() {
		_ = a.store.DeleteProfile(id)
	}
	a.setWbTrackedProfiles(nil)
	return nil
}

// ---- page -------------------------------------------------------------------------

func (a *App) workbuddyPage(c *ui.Context) {
	p := a.style(c)
	snap := a.workbuddy.Snapshot()
	a.settingsPage(c, "反向代理", func() {
		if a.wbError != "" {
			ui.Row(c).Background(p.Card).Radius(10).Padding(10, 12).Gap(8).
				BorderWidth(0, 0, 0, 3).BorderColor(p.Danger).Children(func() {
				ui.Icon(c, icon("warning")).FontSize(14).TextColor(p.Danger)
				ui.Text(c, a.wbError).FontSize(12).TextColor(p.Danger).Selectable().Grow(1)
				a.pIconButton(c, "x", "关闭提示", 24, false, func() { a.wbError = "" })
			})
		}
		a.wbAccountsGroup(c, snap)
		a.wbProxyGroup(c, snap)
	})
}

func (a *App) wbAccountsGroup(c *ui.Context, snap workbuddy.Snapshot) {
	p := a.style(c)
	ui.Column(c).Gap(8).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "账号").FontSize(11).FontWeight(600).TextColor(p.TextMuted).Padding(0, 2).Grow(1)
			label := "刷新积分"
			if a.wbBusy == "usage" {
				label = "刷新中…"
			}
			a.wbTextButton(c, label, a.wbBusy != "", func() {
				a.wbRun("usage", func() error {
					_, err := a.workbuddy.RefreshUsage("")
					return err
				})
			})
		})
		surface := ui.Column(c).Background(p.Card).Radius(10).Border(1, p.CardBorder).Clip()
		surface.Children(func() {
			if len(snap.Accounts) == 0 {
				ui.Row(c).Padding(14, 14).Children(func() {
					ui.Text(c, "还没有 WorkBuddy 账号。登录后，这里会显示套餐、积分和每日签到。").
						FontSize(12).TextColor(p.TextMuted)
				})
			}
			for i, account := range snap.Accounts {
				account := account
				if i > 0 {
					ui.Box(c).Height(1).FillWidth().Background(settingsDivider(p)).Margin(0, 14)
				}
				a.wbAccountRow(c, account)
			}
			add := ui.ButtonBase(c).Height(40).FillWidth().Padding(0, 14).Gap(8).
				AlignItems(ui.Center).Justify(ui.Start).Label("添加 WorkBuddy 账号")
			if add.Hovered() {
				add.Background(p.MenuHover)
			}
			add.Children(func() {
				ui.Icon(c, icon("plus")).FontSize(14).TextColor(p.TextMuted)
				ui.Text(c, "添加 WorkBuddy 账号").FontSize(12).TextColor(p.TextMuted)
			})
			if a.wbBusy != "" {
				add.Disabled(true)
				add.Opacity(0.45)
			} else {
				add.OnClick(func() { a.wbStartLogin("") })
			}
		})
	})
}

func (a *App) wbAccountRow(c *ui.Context, account workbuddy.AccountView) {
	p := a.style(c)
	ui.Column(c).Padding(12, 14).Gap(8).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, account.Label).FontSize(13).FontWeight(600).TextColor(p.Text).SingleLine()
			plan := "未读取套餐"
			if account.Kind == "api_key" {
				plan = "API Key"
			}
			if account.Plan != nil && *account.Plan != "" {
				plan = *account.Plan
			}
			pBadge(c, plan, p.TextMuted)
			if account.Status == "expired" {
				pBadge(c, "需要重新登录", p.Warning)
			}
			if account.Status == "error" {
				pBadge(c, "读取失败", p.Danger)
			}
			if label := wbRestLabel(account); label != "" {
				pBadge(c, label, p.Warning)
			}
			ui.Spacer(c)
			a.wbAccountActions(c, account)
		})
		ui.Column(c).Gap(5).Children(func() {
			a.wbCredits(c, account)
			if text := wbCheckinText(account); text != "" {
				ui.Text(c, text).FontSize(11).TextColor(p.Success)
			}
			if account.StatusMessage != nil && account.Status != "expired" {
				ui.Text(c, *account.StatusMessage).FontSize(11).TextColor(p.Danger)
			}
			if account.RestReason != nil {
				ui.Text(c, *account.RestReason).FontSize(11).TextColor(p.TextMuted)
			}
		})
	})
}

func (a *App) wbCredits(c *ui.Context, account workbuddy.AccountView) {
	p := a.style(c)
	if account.Usage == nil {
		ui.Text(c, "积分尚未读取，点右上角刷新。").FontSize(11).TextColor(p.TextMuted)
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
		ui.Text(c, empty).FontSize(11).TextColor(p.TextMuted).MaxLines(3)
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
		ui.Text(c, wbUsageLine(primary)).FontSize(11).TextColor(p.TextMuted).Grow(1).SingleLine()
		if primary.RunsOut != nil {
			ui.Text(c, wbNumber(*primary.RunsOut)+" 积分即将到期").FontSize(10).TextColor(p.TextMuted)
		}
		if primary.Refused {
			pBadge(c, "已用尽", p.Warning)
		}
	})
	if percent := wbPercent(primary); percent != nil {
		ui.Progress(c, *percent/100).FillWidth()
	}
}

func (a *App) wbAccountActions(c *ui.Context, account workbuddy.AccountView) {
	p := a.style(c)
	busy := a.wbBusy != ""
	star := "star"
	starInk := ui.Color{}
	starLabel := "设为首选"
	if account.Preferred {
		star, starInk, starLabel = "star-filled", ui.Hex("#e6b34a"), "首选"
	}
	a.wbIconAction(c, star, starLabel, account.Preferred || busy, busy, starInk, func() {
		a.wbRun("preferred:"+account.ID, func() error {
			return a.workbuddy.SetPreferred(account.ID)
		})
	})
	a.wbIconAction(c, "log-in", "重新登录", busy, busy, ui.Color{}, func() {
		a.wbStartLogin(account.ID)
	})
	if account.Kind != "api_key" {
		checkinBusy := a.wbBusy == "checkin:"+account.ID
		label := "签到"
		if account.CheckedIn {
			label = "今日已签到"
		}
		a.wbIconAction(c, "calendar-check", label, checkinBusy || busy || account.CheckedIn, checkinBusy || busy, ui.Color{}, func() {
			a.wbRun("checkin:"+account.ID, func() error {
				_, err := a.workbuddy.Checkin(account.ID)
				return err
			})
		})
	}
	a.wbIconAction(c, "trash", "移除", busy, busy, p.Danger, func() {
		a.wbRemoveID = account.ID
		a.wbRemoveOpen = true
	})
}

// wbIconAction is one 26 DIP account-row action. dim lowers the ink for a
// disabled action; the preferred star stays at full strength because it reads
// as state, not as a disabled button.
func (a *App) wbIconAction(c *ui.Context, iconName, label string, disabled, dim bool, color ui.Color, onClick func()) {
	p := a.style(c)
	b := ui.ButtonBase(c).Size(26, 26).Radius(6).Center().Label(label).Tooltip(label)
	if dim {
		b.Opacity(0.4)
	} else if b.Hovered() {
		b.Background(p.MenuHover)
	}
	ink := p.TextMuted
	if color != (ui.Color{}) {
		ink = color
	}
	b.Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(15).TextColor(ink)
	})
	if !disabled && onClick != nil {
		b.OnClick(onClick)
	}
}

func (a *App) wbProxyGroup(c *ui.Context, snap workbuddy.Snapshot) {
	p := a.style(c)
	view := snap.Proxy
	providerText := map[string]string{
		"disabled": "未启用", "registered": "已注册为模型服务商",
		"missing": "未注册", "conflict": "workbuddy 已被占用", "error": "注册失败",
	}[view.ProviderState]
	if providerText == "" {
		providerText = "未注册"
	}
	providerDesc := "注册后会在「模型」里出现 WorkBuddy 服务商。"
	if view.ProviderState == "conflict" {
		providerDesc = "注册后会在「模型」里出现 WorkBuddy 服务商。"
	} else if view.ProviderMessage != "" {
		providerDesc = view.ProviderMessage
	}
	endpoint := "未启动"
	if view.Endpoint != "" {
		endpoint = view.Endpoint
	}
	a.settingsGroup(c, "反代",
		settingsRowSpec{
			label: "启用内置反代",
			desc:  "只监听本机，只把 OpenAI 兼容的对话请求转发到 WorkBuddy；不代理其它站点。",
			control: func() {
				a.wbSwitch(c, view.Enabled, "启用内置反代", a.wbBusy != "", func(on bool) {
					a.wbRun("enabled", func() error {
						_, err := a.workbuddy.SetEnabled(on)
						return err
					})
				})
			},
		},
		settingsRowSpec{
			label: "本地端点",
			desc:  "omp 用这条地址访问本地反代。",
			control: func() {
				ui.Text(c, endpoint).Font("Consolas").FontSize(11).TextColor(p.TextMuted).SingleLine()
			},
		},
		settingsRowSpec{
			label: "模型服务商",
			desc:  providerDesc,
			control: func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, providerText).FontSize(11).TextColor(p.TextMuted)
					if len(snap.Accounts) > 0 && view.Enabled && view.ProviderState != "registered" {
						a.wbTextButton(c, "重新注册", a.wbBusy != "", func() {
							a.wbRun("repair", func() error {
								_, err := a.workbuddy.RepairProvider()
								return err
							})
						})
					}
				})
			},
		},
		settingsRowSpec{
			label: "每日自动签到",
			desc:  "应用运行时，每天第一次打开就替所有已登录账号领一次；失败会在账号下写明。",
			control: func() {
				a.wbSwitch(c, snap.AutoCheckin, "每日自动签到", a.wbBusy != "", func(on bool) {
					a.wbRun("auto", func() error {
						_, err := a.workbuddy.SetAutoCheckin(on)
						return err
					})
				})
			},
		},
	)
}

func (a *App) wbSwitch(c *ui.Context, value bool, label string, disabled bool, onChange func(bool)) {
	v := value
	sw := ui.Switch(c, &v).Size(40, 22).Label(label)
	if disabled {
		sw.Disabled(true).Opacity(0.5)
	} else if sw.Changed() {
		onChange(v)
	}
}

// wbTextButton is the compact text action beside a section label.
func (a *App) wbTextButton(c *ui.Context, label string, disabled bool, onClick func()) {
	p := a.style(c)
	b := ui.ButtonBase(c).Height(26).Radius(7).Padding(0, 8).AlignItems(ui.Center).Label(label)
	if disabled {
		b.Opacity(0.45)
	} else if b.Hovered() {
		b.Background(p.MenuHover)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(p.TextMuted)
	})
	if !disabled {
		b.OnClick(onClick)
	}
}

// ---- actions -----------------------------------------------------------------------

// wbRun performs one page action off the UI thread and refreshes when it ends.
func (a *App) wbRun(key string, fn func() error) {
	if a.wbBusy != "" {
		return
	}
	a.wbBusy = key
	a.wbError = ""
	a.invalidate()
	go func() {
		err := fn()
		a.dispatch(func() {
			a.wbBusy = ""
			if err != nil {
				a.wbError = err.Error()
			}
			a.ReloadProfiles()
			a.invalidate()
		})
	}()
}

func (a *App) wbStartLogin(accountID string) {
	if a.wbBusy != "" {
		return
	}
	a.wbBusy = "login"
	a.wbError = ""
	a.invalidate()
	go func() {
		id, url, instructions, err := a.workbuddy.StartBrowserLogin(accountID)
		if err == nil {
			_ = mygo.Shell.OpenExternal(url)
		}
		a.dispatch(func() {
			a.wbBusy = ""
			if err != nil {
				a.wbError = err.Error()
				a.invalidate()
				return
			}
			a.wbLogin = &wbLoginView{
				ID: id, URL: url, Instructions: instructions,
				AccountID: accountID, State: "waiting",
			}
			a.wbLoginOpen = true
			a.invalidate()
		})
	}()
}

func (a *App) wbCancelLogin() {
	if a.wbLogin != nil {
		a.workbuddy.CancelLogin(a.wbLogin.ID)
	}
	a.wbLogin = nil
	a.wbLoginOpen = false
	a.invalidate()
}

func (a *App) wbRemoveAccount() {
	id := a.wbRemoveID
	if id == "" {
		return
	}
	a.wbRemoveID = ""
	a.wbRun("remove", func() error { return a.workbuddy.RemoveAccount(id) })
}

// ---- formatting --------------------------------------------------------------------

// wbNumber formats a credit count as the old page did: up to two decimals,
// thousands separators, no trailing zeros.
func wbNumber(f float64) string {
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

func wbRemaining(w workbuddy.UsageWindow) *float64 {
	if w.Amount != nil && w.Limit != nil {
		left := *w.Limit - *w.Amount
		if left < 0 {
			left = 0
		}
		return &left
	}
	return w.Balance
}

func wbPercent(w workbuddy.UsageWindow) *float64 {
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

func wbUsageLine(w workbuddy.UsageWindow) string {
	var value string
	if left := wbRemaining(w); left != nil {
		value = wbNumber(*left)
		if w.Limit != nil {
			value += " / " + wbNumber(*w.Limit)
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

func wbRestLabel(account workbuddy.AccountView) string {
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

func wbCheckinText(account workbuddy.AccountView) string {
	c := account.Checkin
	if c == nil {
		return ""
	}
	if account.CheckedIn {
		text := "今日已签到"
		if c.Credit != nil {
			text += " +" + wbNumber(*c.Credit)
		}
		if c.Streak != nil {
			text += fmt.Sprintf(" · 连续 %d 天", *c.Streak)
		}
		return text
	}
	labels := map[workbuddy.CheckinOutcome]string{
		workbuddy.CheckinDone: "已签到", workbuddy.CheckinClaimed: "已签到",
		workbuddy.CheckinFailed: "失败", workbuddy.CheckinIneligible: "不可用",
		workbuddy.CheckinInactive: "未开放",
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
