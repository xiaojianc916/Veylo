package view

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

func DockChatTitle() string { return locales.ConvDockAuxChat() }

type SideChatLine struct {
	Role string
	Text string
}

// SideChat is the conversation's pane of the auxiliary dock: a short read of
// the open thread's last exchanges and a composer that posts into the same
// thread.
type SideChat struct {
	Lines   *ui.Signal[[]SideChatLine]
	Draft   *ui.Signal[string]
	Running *ui.Signal[bool]
	OnSend  func(text string)
	// OnAttach chooses a workspace for the thread; nil hides the control.
	OnAttach func()
}

// NewSideChat returns the pane's state with its signals made.
func NewSideChat() *SideChat {
	return &SideChat{
		Lines:   ui.NewSignalFunc([]SideChatLine(nil), nil),
		Draft:   ui.NewSignal(""),
		Running: ui.NewSignal(false),
	}
}

func (m *SideChat) View() ui.Element {
	t := theme.T()
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill))
	root.Children(func() {
		ui.ScrollView().Style(s.Grow(1)).Children(func() {
			ui.Dynamic(func() {
				lines := m.Lines.Get()
				ui.Column().Style(s.Padding(t.Space.Px16), s.Gap(t.Space.Px12)).Children(func() {
					comp.Text(comp.TextProps{
						Text: locales.ConvDockAuxHint(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
					})
					for _, line := range lines {
						ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space.Px2)).Children(func() {
							comp.Text(comp.TextProps{Text: line.Role, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
							comp.Text(comp.TextProps{
								Text: line.Text, Style: t.Text.Body, Color: t.Color.Fg.Default, MaxLines: 8,
							})
						})
					}
				})
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Padding(t.Space.Px8)).Children(func() {
			pill := ui.Row().Style(s.Width(s.Fill), s.Height(44), s.Radius(t.Radius.Pill), s.Padding(t.Space.Px6, t.Space.Px8), s.Gap(t.Space.Px6), s.Align(s.Center), s.Background(t.Color.Bg.Input), s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Fg.Default.Alpha(0.09)))
			pill.Children(func() {
				if m.OnAttach != nil {
					comp.PromptRoundButton(comp.PromptRoundButtonProps{
						Icon: icon.Plus, A11yName: locales.ConvAddAttachment(), OnClick: m.OnAttach,
					})
				}
				ui.TextInputBase(m.Draft).
					Placeholder(locales.ConvDockAuxPlaceholder()).
					OnSubmit(m.send).
					Style(s.Height(30), s.Grow(1), s.FontSize(t.Text.Body.Size), s.Background(s.Transparent), s.BorderWidth(0), s.PlaceholderColor(t.Color.Fg.Subtle)).
					Label(locales.ConvDockAuxChat())
				send := comp.PromptSend(comp.PromptSendProps{
					Disabled: false, A11yName: locales.ConvSend(),
					OnClick: m.send,
				})
				send.Disabled(func() bool {
					running := m.Running != nil && m.Running.Get()
					return running || strings.TrimSpace(m.Draft.Get()) == ""
				})
			})
		})
	})
	return root
}

func (m *SideChat) send() {
	if m.OnSend == nil {
		return
	}
	text := strings.TrimSpace(m.Draft.Peek())
	if text == "" {
		return
	}
	m.Draft.Set("")
	m.OnSend(text)
}
