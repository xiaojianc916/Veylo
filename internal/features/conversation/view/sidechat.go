package view

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

// DockChatTitle is the dock tab label the module contributes.
func DockChatTitle() string { return locales.ConvDockAuxChat() }

// SideChatLine is one exchange of the side conversation.
type SideChatLine struct {
	Role string
	Text string
}

// SideChat is the conversation's pane of the auxiliary dock: a short read of
// the open thread's last exchanges and a composer that posts into the same
// thread.
type SideChat struct {
	Lines   []SideChatLine
	Draft   *string
	Running bool
	OnSend  func(text string)
	// OnAttach chooses a workspace for the thread; nil hides the control.
	OnAttach func()
}

// View draws the side chat.
func (m *SideChat) View(c *ui.Context) ui.Element {
	t := theme.T(c)
	root := ui.Column(c).Fill()
	root.Children(func() {
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Padding(t.Space.Px16).Gap(t.Space.Px12).Children(func() {
				comp.Text(c, comp.TextProps{
					Text: locales.ConvDockAuxHint(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
				})
				for _, line := range m.Lines {
					ui.Column(c).FillWidth().Gap(t.Space.Px2).Children(func() {
						comp.Text(c, comp.TextProps{Text: line.Role, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
						comp.Text(c, comp.TextProps{
							Text: line.Text, Style: t.Text.Body, Color: t.Color.Fg.Default, MaxLines: 8,
						})
					})
				}
			})
		})
		ui.Row(c).FillWidth().Padding(t.Space.Px8).Children(func() {
			pill := ui.Row(c).FillWidth().Height(44).Radius(t.Radius.Pill).
				Padding(t.Space.Px6, t.Space.Px8).Gap(t.Space.Px6).AlignItems(ui.Center).
				Background(t.Color.Bg.Input).Border(t.Border.Default, t.Color.Fg.Default.Alpha(0.09))
			pill.Children(func() {
				if m.OnAttach != nil {
					comp.PromptRoundButton(c, comp.PromptRoundButtonProps{
						Icon: icon.Plus, A11yName: locales.ConvAddAttachment(), OnClick: m.OnAttach,
					})
				}
				if m.Draft != nil {
					field := ui.TextInputBase(c, m.Draft).Height(30).Grow(1).
						FontSize(t.Text.Body.Size).Background(ui.Transparent).BorderWidth(0).
						Placeholder(locales.ConvDockAuxPlaceholder()).
						PlaceholderColor(t.Color.Fg.Subtle).Label(locales.ConvDockAuxChat())
					field.OnSubmit(func() { m.send() })
				}
				disabled := m.Running || m.Draft == nil || strings.TrimSpace(*m.Draft) == ""
				comp.PromptSend(c, comp.PromptSendProps{
					Disabled: disabled, A11yName: locales.ConvSend(),
					OnClick: func() { m.send() },
				})
			})
		})
	})
	return root
}

// send posts the draft and clears it.
func (m *SideChat) send() {
	if m.Draft == nil || m.OnSend == nil {
		return
	}
	text := strings.TrimSpace(*m.Draft)
	if text == "" {
		return
	}
	*m.Draft = ""
	m.OnSend(text)
}
