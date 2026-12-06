// Package view renders a conversation: the timeline of messages, tool cards
// and interaction cards, and the composer.
//
// It is a pure function of a Model that the app updates from session
// projections; no IO, no actor calls from inside the frame. Actions are
// callbacks the app wires to the conversation module and the interaction
// broker.
package view

import (
	"encoding/json"

	"github.com/egoist/mygo/ui"

	"poietica/internal/agent/core"
	"poietica/internal/agent/session"
	"poietica/internal/contract"
	"poietica/internal/locales"
	"poietica/internal/ui/comp"
	"poietica/internal/ui/icon"
	"poietica/internal/ui/pattern"
	"poietica/internal/ui/theme"
)

// ModelOption is one model choice in the composer.
type ModelOption struct {
	ID     string
	Name   string
	Detail string
	Active bool
}

// Model is the view state of one conversation or of the empty new-chat page.
type Model struct {
	Title      string
	Thread     contract.ThreadID
	Projection session.Projection
	Live       *session.LiveState
	Busy       bool
	Draft      *string
	List       ui.ListState
	// Expanded tracks tool cards the user opened.
	Expanded map[string]bool
	// ModelName and Mode label the composer.
	ModelName string
	Mode      string
	// Models populates the picker; ActiveModelID marks the current one and
	// ModelMenuOpen is the caller-owned menu state.
	Models        []ModelOption
	ActiveModelID string
	ModelMenuOpen *bool
	OnModelSelect func(id string)
	// Error is shown above the composer.
	Error string
	// Notice reports a non-fatal compatibility issue, such as a tool the
	// current model cannot express.
	Notice string
	// Empty is shown when the thread has no messages.
	Empty string

	OnSend    func(text string)
	OnStop    func()
	OnRespond func(id core.InteractionID, resp core.Response)
	OnLink    func(url string)
}

// Home renders the new-chat page: a title and the composer.
func (m *Model) Home(c *ui.Context) {
	t := theme.T(c)
	ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(720).Gap(t.Space.Px16).Children(func() {
			comp.Text(c, comp.TextProps{Text: locales.ConvHomeTitle(), Style: t.Text.Heading, Color: t.Color.Fg.Default})
			comp.Text(c, comp.TextProps{
				Text:  locales.ConvHomeSubtitle(),
				Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
			})
			if m.Error != "" {
				pattern.Banner(c, pattern.BannerProps{Title: locales.ConvCannotStart(), Text: m.Error, Tone: comp.RoleDanger})
			}
			if m.Notice != "" {
				pattern.Banner(c, pattern.BannerProps{Title: locales.ConvToolsUnavailable(), Text: m.Notice, Tone: comp.RoleInfo})
			}
			m.composer(c, true)
		})
	})
}

// Conversation renders an open conversation.
func (m *Model) Conversation(c *ui.Context) {
	t := theme.T(c)
	ui.Column(c).Fill().Children(func() {
		m.header(c)
		if m.Notice != "" {
			ui.Row(c).Padding(t.Space.Px8, t.Space.Px16).Children(func() {
				pattern.Banner(c, pattern.BannerProps{Title: locales.ConvToolsUnavailable(), Text: m.Notice, Tone: comp.RoleInfo})
			})
		}
		m.pendingInteractions(c)
		if m.Empty != "" && len(m.Projection.Messages) == 0 && !m.Busy {
			pattern.EmptyState(c, pattern.EmptyStateProps{
				Icon: icon.Message, Title: m.Empty,
				Description: locales.ConvTypeToStart(),
			})
		} else {
			m.timeline(c)
		}
		if m.Error != "" {
			ui.Row(c).Padding(t.Space.Px8, t.Space.Px16).Children(func() {
				pattern.Banner(c, pattern.BannerProps{Title: locales.ConvCannotContinue(), Text: m.Error, Tone: comp.RoleDanger})
			})
		}
		m.composer(c, false)
	})
}

// header is the thread title bar with the model and stop controls.
func (m *Model) header(c *ui.Context) {
	t := theme.T(c)
	row := ui.Row(c).Height(44).Padding(0, t.Space.Px16).Gap(t.Space.Px8).
		AlignItems(ui.Center).Border(1, t.Color.Border.Subtle)
	row.Children(func() {
		comp.Text(c, comp.TextProps{Text: m.Title, Style: t.Text.BodyStrong, Color: t.Color.Fg.Default}).Grow(1).MaxLines(1)
		if m.ModelName != "" {
			comp.Badge(c, comp.BadgeProps{Label: m.ModelName, Tone: comp.RoleNeutral})
		}
		if m.Mode != "" {
			comp.Badge(c, comp.BadgeProps{Label: m.Mode, Tone: comp.RoleAccent})
		}
		if m.Busy {
			stop := comp.Button(c, comp.ButtonProps{Label: locales.ConvStop(), Icon: icon.Stop, Variant: comp.Secondary, Size: comp.SizeSM})
			if stop.Clicked() && m.OnStop != nil {
				m.OnStop()
			}
		}
	})
}

// composer draws the input card.
func (m *Model) composer(c *ui.Context, large bool) {
	t := theme.T(c)
	if m.Draft == nil {
		m.Draft = new(string)
	}
	minHeight := float32(96)
	if large {
		minHeight = 120
	}
	card := ui.Column(c).FillWidth().Gap(t.Space.Px6).Padding(t.Space.Px8).
		Radius(t.Radius.Card).Background(t.Color.Bg.Surface).
		Border(t.Border.Default, t.Color.Border.Default)
	card.Children(func() {
		area := comp.TextArea(c, comp.TextAreaProps{
			Value: m.Draft, Placeholder: locales.ConvComposerPlaceholder(), MinHeight: minHeight,
			A11yName: locales.ConvComposerLabel(),
		})
		_ = area
		ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
			comp.Text(c, comp.TextProps{Text: m.Mode, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
			ui.Spacer(c)
			m.modelPicker(c)
			send := comp.IconButton(c, comp.IconButtonProps{
				Icon: icon.Send, Variant: comp.Primary, A11yName: locales.ConvSend(), Disabled: m.Busy,
			})
			if send.Clicked() {
				m.send(c)
			}
		})
	})
}

// modelPicker is the composer's model menu.
func (m *Model) modelPicker(c *ui.Context) {
	t := theme.T(c)
	if len(m.Models) == 0 {
		comp.Text(c, comp.TextProps{Text: locales.ConvModelMissing(), Style: t.Text.Caption, Color: t.Color.Danger.Fg})
		return
	}
	if m.ModelMenuOpen == nil {
		return
	}
	activeName := locales.ConvChooseModel()
	for _, option := range m.Models {
		if option.Active {
			activeName = option.Name
		}
	}
	items := make([]comp.MenuAction, 0, len(m.Models))
	for _, option := range m.Models {
		opt := option
		checked := opt.Active
		items = append(items, comp.MenuAction{
			Label: opt.Name + " · " + opt.Detail, Checked: &checked,
			OnClick: func() {
				if m.OnModelSelect != nil {
					m.OnModelSelect(opt.ID)
				}
			},
		})
	}
	comp.Menu(c, comp.MenuProps{
		Open: m.ModelMenuOpen, Width: 280,
		Trigger: func() {
			comp.Text(c, comp.TextProps{Text: activeName, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
			comp.Icon(c, comp.IconProps{Name: icon.Chevron, Size: t.Size.IconSM})
		},
		Items: items,
	})
}

func (m *Model) send(c *ui.Context) {
	if m.OnSend == nil || m.Draft == nil {
		return
	}
	text := trimSpace(*m.Draft)
	if text == "" {
		return
	}
	*m.Draft = ""
	m.OnSend(text)
}

// timeline draws the message list.
func (m *Model) timeline(c *ui.Context) {
	t := theme.T(c)
	blocks := m.blocks()
	ui.List(c, &m.List, len(blocks)).Grow(1).Padding(t.Space.Px16, t.Space.Px24).
		Gap(t.Space.Px16).Justify(ui.End).
		Rows(func(row ui.ListRow) {
			m.blockRow(row.Context, blocks[row.Index])
		})
	if !m.List.AtEnd() {
		comp.Button(c, comp.ButtonProps{Label: locales.ConvJumpToLatest(), Variant: comp.Ghost, Size: comp.SizeSM}).OnClick(func() {
			m.List.ScrollToEnd()
		})
	}
}

// block is one row of the timeline.
type block struct {
	kind        string // text, reasoning, tool, interaction
	key         string
	msg         core.Message
	text        string
	streaming   bool
	toolCall    *core.ToolCall
	toolResult  *core.ToolResult
	interaction *core.Interaction
}

// blocks flattens messages into rows: a long answer becomes several rows so
// virtualization works, and tool calls get their own cards.
func (m *Model) blocks() []block {
	var out []block
	msgs := m.Projection.Messages
	for mi, msg := range msgs {
		if msg.Role != core.RoleUser && msg.Role != core.RoleAssistant && msg.Role != core.RoleSystem {
			continue
		}
		if msg.Role == core.RoleSystem {
			continue // reminders are implementation detail
		}
		sawText := false
		for pi, part := range msg.Parts {
			key := msg.ID + "/" + itoa(pi)
			switch part.Kind {
			case core.PartText:
				if trimSpace(part.Text) == "" {
					continue
				}
				streaming := m.Busy && mi == len(msgs)-1 && pi == lastTextPart(msg)
				out = append(out, block{kind: "text", key: key, msg: msg, text: part.Text, streaming: streaming})
				sawText = true
			case core.PartReasoning:
				if part.Text == "" {
					continue
				}
				out = append(out, block{kind: "reasoning", key: key, msg: msg, text: part.Text})
			case core.PartToolCall:
				if part.Call == nil {
					continue
				}
				out = append(out, block{kind: "tool", key: key, msg: msg, toolCall: part.Call, toolResult: findResult(msg, part.Call.ID)})
			}
		}
		if !sawText && msg.Role == core.RoleAssistant {
			for _, part := range msg.Parts {
				if part.Kind == core.PartToolCall {
					// A tool-only assistant message is already represented.
					sawText = true
				}
			}
		}
	}
	if m.Busy && m.Live != nil && trimSpace(m.Live.Text) != "" {
		out = append(out, block{kind: "text", key: "live", msg: core.Message{Role: core.RoleAssistant}, text: m.Live.Text, streaming: true})
	}
	return out
}

func lastTextPart(m core.Message) int {
	last := -1
	for i, p := range m.Parts {
		if p.Kind == core.PartText {
			last = i
		}
	}
	return last
}

func findResult(m core.Message, id core.CallID) *core.ToolResult {
	for _, p := range m.Parts {
		if p.Kind == core.PartToolResult && p.Result != nil && p.Result.CallID == id {
			return p.Result
		}
	}
	return nil
}

// blockRow renders one block.
func (m *Model) blockRow(c *ui.Context, b block) {
	t := theme.T(c)
	switch b.kind {
	case "text":
		if b.msg.Role == core.RoleUser {
			ui.Row(c).FillWidth().Children(func() {
				ui.Spacer(c)
				ui.Column(c).MaxWidth(560).Padding(t.Space.Px8, t.Space.Px12).
					Radius(t.Radius.Card).Background(t.Color.Bg.Sunken).Children(func() {
					comp.Text(c, comp.TextProps{Text: b.text, Style: t.Text.Body, Color: t.Color.Fg.Default, Selectable: true})
				})
			})
			return
		}
		ui.Column(c).WidthPercent(100).MaxWidth(760).Margin(0, ui.Auto).Children(func() {
			pattern.MarkdownView(c, pattern.MarkdownProps{
				Source: b.text, Streaming: b.streaming, OnLink: m.OnLink,
			})
		})
	case "reasoning":
		comp.Text(c, comp.TextProps{Text: locales.ConvReasoning(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
		comp.Text(c, comp.TextProps{
			Text: b.text, Style: t.Text.Caption, Color: t.Color.Fg.Muted, MaxLines: 6,
		})
	case "tool":
		m.toolCard(c, b)
	}
}

// toolCard renders one tool call and its result.
func (m *Model) toolCard(c *ui.Context, b block) {
	t := theme.T(c)
	card := ui.Column(c).FillWidth().Gap(t.Space.Px4).Padding(t.Space.Px8).
		Radius(t.Radius.Card).Background(t.Color.Bg.Sunken).
		Border(t.Border.Default, t.Color.Border.Subtle)
	card.Children(func() {
		head := ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center)
		head.Children(func() {
			comp.Icon(c, comp.IconProps{Name: icon.Terminal, Size: t.Size.IconSM})
			comp.Text(c, comp.TextProps{Text: b.toolCall.Name, Style: t.Text.Label, Color: t.Color.Fg.Default}).Grow(1)
			switch {
			case b.toolResult == nil:
				comp.Spinner(c, comp.SpinnerProps{Size: t.Size.IconSM})
			case b.toolResult.IsError:
				comp.Badge(c, comp.BadgeProps{Label: locales.ConvFailed(), Tone: comp.RoleDanger})
			default:
				comp.Badge(c, comp.BadgeProps{Label: locales.ConvDone(), Tone: comp.RoleSuccess})
			}
			comp.Icon(c, comp.IconProps{Name: icon.Chevron, Size: t.Size.IconSM})
		})
		if b.toolResult != nil {
			text := resultText(b.toolResult)
			limit := 10
			color := t.Color.Fg.Muted
			if b.toolResult.IsError {
				color = t.Color.Danger.Fg
			}
			comp.Text(c, comp.TextProps{
				Text: text, Style: t.Text.Code, Color: color, MaxLines: limit,
			})
		}
	})
}

// pendingInteractions draws the approval and question cards above the
// composer, where their buttons are ordinary controls rather than list rows.
func (m *Model) pendingInteractions(c *ui.Context) {
	if len(m.Projection.Pending) == 0 {
		return
	}
	t := theme.T(c)
	col := ui.Column(c).FillWidth().Padding(t.Space.Px8, t.Space.Px16).Gap(t.Space.Px6)
	col.Children(func() {
		for i := range m.Projection.Pending {
			InteractionCard(c, m.Projection.Pending[i], m.OnRespond)
		}
	})
}

// InteractionCard renders an approval or question. It is exported so the
// card can be tested on its own and reused by the conversation view while the
// migration finishes.
func InteractionCard(c *ui.Context, in core.Interaction, onRespond func(core.InteractionID, core.Response)) {
	t := theme.T(c)
	card := ui.Column(c).FillWidth().Gap(t.Space.Px6).Padding(t.Space.Px12).
		Radius(t.Radius.Card).Background(t.Color.Bg.Raised).
		Border(t.Border.Default, t.Color.Border.Default)
	card.Children(func() {
		head := ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center)
		head.Children(func() {
			comp.Icon(c, comp.IconProps{Name: icon.ShieldAlert, Size: t.Size.IconSM, Color: t.Color.Warning.Solid})
			title := locales.ConvNeedsConfirmation()
			if in.Kind != core.InteractionApproval {
				title = locales.ConvNeedsAnswer()
			}
			comp.Text(c, comp.TextProps{Text: title, Style: t.Text.BodyStrong, Color: t.Color.Fg.Default})
		})
		switch in.Kind {
		case core.InteractionQuestion:
			var req core.QuestionRequest
			if err := json.Unmarshal(in.Payload, &req); err != nil {
				comp.Text(c, comp.TextProps{Text: locales.ConvBadQuestion(), Style: t.Text.Caption, Color: t.Color.Danger.Fg})
				return
			}
			comp.Text(c, comp.TextProps{Text: req.Question, Style: t.Text.Body, Color: t.Color.Fg.Default})
			ui.Row(c).Gap(t.Space.Px6).Children(func() {
				for _, option := range req.Options {
					answer := option
					b := comp.Button(c, comp.ButtonProps{Label: answer, Variant: comp.Secondary, Size: comp.SizeSM})
					if b.Clicked() && onRespond != nil {
						raw, _ := json.Marshal(core.QuestionResponse{Answer: answer})
						onRespond(in.ID, core.Response{Answered: true, Data: raw})
					}
				}
			})
			return
		case core.InteractionPlanReview:
			var req core.PlanReviewRequest
			if err := json.Unmarshal(in.Payload, &req); err != nil {
				comp.Text(c, comp.TextProps{Text: locales.ConvBadPlan(), Style: t.Text.Caption, Color: t.Color.Danger.Fg})
				return
			}
			comp.Text(c, comp.TextProps{Text: req.Plan, Style: t.Text.Body, Color: t.Color.Fg.Default})
			ui.Row(c).Gap(t.Space.Px6).Children(func() {
				deny := comp.Button(c, comp.ButtonProps{Label: locales.ConvReject(), Variant: comp.Secondary, Size: comp.SizeSM})
				if deny.Clicked() && onRespond != nil {
					raw, _ := json.Marshal(core.PlanReviewResponse{Approved: false})
					onRespond(in.ID, core.Response{Answered: true, Data: raw})
				}
				allow := comp.Button(c, comp.ButtonProps{Label: locales.ConvApprovePlan(), Variant: comp.Primary, Size: comp.SizeSM})
				if allow.Clicked() && onRespond != nil {
					raw, _ := json.Marshal(core.PlanReviewResponse{Approved: true})
					onRespond(in.ID, core.Response{Answered: true, Data: raw})
				}
			})
			return
		}
		if in.Kind != core.InteractionApproval {
			comp.Text(c, comp.TextProps{Text: string(in.Payload), Style: t.Text.Caption, Color: t.Color.Fg.Muted})
			return
		}
		var req core.ApprovalRequest
		if err := json.Unmarshal(in.Payload, &req); err != nil {
			comp.Text(c, comp.TextProps{Text: locales.ConvBadApproval(), Style: t.Text.Caption, Color: t.Color.Danger.Fg})
			return
		}
		for _, item := range req.Items {
			row := ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center)
			row.Children(func() {
				comp.Text(c, comp.TextProps{Text: item.Title, Style: t.Text.Body, Color: t.Color.Fg.Default}).Grow(1)
				if item.Effects != "" {
					comp.Badge(c, comp.BadgeProps{Label: item.Effects, Tone: comp.RoleWarning})
				}
			})
		}
		ui.Row(c).Gap(t.Space.Px6).Children(func() {
			deny := comp.Button(c, comp.ButtonProps{Label: locales.ConvRejectAll(), Variant: comp.Secondary, Size: comp.SizeSM})
			if deny.Clicked() && onRespond != nil {
				onRespond(in.ID, approvalResponse(req, false))
			}
			allow := comp.Button(c, comp.ButtonProps{Label: locales.ConvAllowAll(), Variant: comp.Primary, Size: comp.SizeSM})
			if allow.Clicked() && onRespond != nil {
				onRespond(in.ID, approvalResponse(req, true))
			}
		})
	})
}

// approvalResponse answers every item of a batched approval.
func approvalResponse(req core.ApprovalRequest, allow bool) core.Response {
	resp := core.ApprovalResponse{}
	for _, item := range req.Items {
		resp.Decisions = append(resp.Decisions, core.ApprovalDecision{Call: item.Call, Allow: allow})
	}
	raw, err := json.Marshal(resp)
	if err != nil {
		return core.Response{Answered: false}
	}
	return core.Response{Answered: true, Data: raw}
}

func resultText(r *core.ToolResult) string {
	var b []byte
	for _, p := range r.Content {
		b = append(b, p.Text...)
		if len(b) > 0 {
			b = append(b, '\n')
		}
	}
	return string(b)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var out []byte
	for n > 0 {
		out = append([]byte{byte('0' + n%10)}, out...)
		n /= 10
	}
	return string(out)
}

func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\n' || s[start] == '\t' || s[start] == '\r') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\n' || s[end-1] == '\t' || s[end-1] == '\r') {
		end--
	}
	return s[start:end]
}
