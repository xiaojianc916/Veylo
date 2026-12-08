// Package view renders a conversation: the timeline, tool cards, interaction
// cards and the composer. It is a pure function of a Model that the app updates
// from session projections; no IO or actor calls from inside the frame, only
// callbacks the app wires to the conversation module and the broker.
package view

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/ui"

	"veylo/internal/agent/core"
	"veylo/internal/agent/session"
	"veylo/internal/contract"
	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

// Card layout metrics: a 40 DIP header strip (the control line plus 8), a
// 32 DIP control and a 28 DIP title label. They are product layout, not
// tokens, so they live here rather than in the theme.
const (
	HeaderHeight  float32 = 40
	HeaderControl float32 = 32
	HeaderLabel   float32 = 28
	// ContentWidth is ZCode's max-w-6xl reading column. The scroll container
	// spans the whole card; only the content column caps here, so a wheel
	// anywhere over the transcript scrolls it.
	ContentWidth float32 = 1152
	// DraftWidth is ZCode's max-w-2xl column on the new-chat page.
	DraftWidth float32 = 672
	// TurnTopGap is ZCode's pt-14 above a turn's first row. The 20 DIP flow
	// gap above the user row is added on top, so two turns stand 76 DIP
	// apart, as ZCode's pb-5 + pt-14 do.
	TurnTopGap float32 = 56
	// RowGap is ZCode's gap-5 between the rows of a turn.
	RowGap float32 = 20
	// WorkGap is ZCode's gap-1 between consecutive tool and reasoning rows,
	// which sit in one work-items group inside the turn.
	WorkGap float32 = 4
	// UserBubbleWidth is ZCode's max-w-xl user bubble.
	UserBubbleWidth float32 = 576
	// FoldHeight caps an expanded reasoning or tool result, as ZCode's
	// max-h-60 does. The content scrolls inside it.
	FoldHeight float32 = 240
	// DockGap is the transparent gap between the transcript's last row and the
	// floating composer: enough air that a reply does not run into the input.
	DockGap float32 = 48
	// DockHeightFallback is the idle dock height used until the first layout
	// measures the real one.
	DockHeightFallback float32 = 133
)

type ModelOption struct {
	ID     string
	Name   string
	Detail string
	Active bool
	// Efforts are the reasoning levels the model accepts, in increasing order.
	Efforts []string
}

// Model is the view state of one conversation or of the empty new-chat page.
type Model struct {
	Title      string
	Thread     contract.ThreadID
	Projection session.Projection
	Live       *session.LiveState
	Busy       bool
	Draft      *string
	// List is the timeline's scroll/anchor state. It is a pointer so each
	// conversation (and the home draft) owns its own; a shared value let a stale
	// layout node see a nil state (crash in layoutList).
	List *ui.ListState
	// Expanded keeps each reasoning or tool fold open by block key; the
	// pointer values are what ui.CollapsibleBase writes.
	Expanded map[string]*bool
	// DockHeight is the last measured height of the floating composer dock,
	// in DIPs. The view writes it after laying the dock out, so the next frame
	// can reserve exactly that much room below the transcript.
	DockHeight float32
	// ComposerFocused is the composer editor's focus state from the last
	// frame; the shell publishes it as the composer.focused context key.
	ComposerFocused bool
	// ModelName is the header's model badge; Mode is the composer's permission
	// posture and ModelBand its reasoning level.
	ModelName string
	ModelBand string
	Mode      contract.Mode
	// ModeMenuOpen is the caller-owned posture menu state and OnModeSelect
	// switches the posture.
	ModeMenuOpen *bool
	OnModeSelect func(mode contract.Mode)
	// Models populates the picker; ActiveModelID marks the current one and
	// ModelMenuOpen is the caller-owned menu state.
	Models        []ModelOption
	ActiveModelID string
	ModelMenuOpen *bool
	OnModelSelect func(id string)
	// ModelPane is the selector's page: "list" shows the model choices, the
	// rest the active model's effort rail. ModelEffortIdx is the rail's
	// position among the active model's efforts, and OnModelEffort stores the
	// level the user picked.
	ModelPane      *string
	ModelEffortIdx *float64
	OnModelEffort  func(effort string)
	// Workspace and Branch feed the shelf under the composer; OnWorkspace
	// opens the project picker.
	Workspace   string
	Branch      string
	OnWorkspace func()
	Error       string
	OnAdd       func()
	// DockOpen and OnToggleDock drive the auxiliary panel toggle in the header.
	DockOpen     bool
	OnToggleDock func()
	// Pinned is the thread's pin flag and OnPin toggles it; OnRename,
	// OnExport and OnDelete are the title menu's remaining actions. A nil
	// callback hides its row, so the menu only offers what the app can do.
	Pinned        bool
	OnPin         func(pinned bool)
	OnRename      func()
	OnExport      func()
	OnDelete      func()
	TitleMenuOpen *bool
	// Notice reports a non-fatal compatibility issue, such as a tool the
	// current model cannot express.
	Notice string
	Empty  string
	// Interrupted marks a turn the previous process left unfinished. The
	// banner offers Continue, which starts a new turn that asks the model to
	// check the workspace first.
	Interrupted bool
	OnContinue  func()

	OnSend    func(text string)
	OnStop    func()
	OnRespond func(id core.InteractionID, resp core.Response)
	OnLink    func(url string)
	// Drafts keeps typed elicitation answers across frames.
	Drafts *InteractionDrafts
	// Slot renders contributions of a slot owned by this view: header actions,
	// message actions and per-tool renderers. Nil hides the region.
	Slot func(c *ui.Context, id contract.SlotID, values map[string]string) []ui.Element
	// Toolbar renders the composer toolbar contributions (the model picker and
	// whatever else a module adds). Nil falls back to the built-in picker.
	Toolbar func(c *ui.Context) []ui.Element
	// Slash returns slash-command suggestions for a prefix, and Mentions the @
	// candidates for a query. Both are fed by data-slot providers the app
	// aggregates off the UI thread.
	Slash    func(prefix string) []contract.SlashCommand
	Mentions func(query string) []contract.Mention
	// OnAttachment opens the attachment menu; it returns what to insert.
	OnAttachment func() (contract.Attachment, bool)
}

// Home renders the new-chat page: the composer, its project shelf and any
// blocking notice. The composer is the page; there is no heading.
func (m *Model) Home(c *ui.Context) {
	t := theme.T(c)
	ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		ui.Column(c).WidthPercent(100).MaxWidth(DraftWidth+48).Padding(0, t.Space.Px24).
			Gap(10).Children(func() {
			if m.Error != "" {
				pattern.Banner(c, pattern.BannerProps{Title: locales.ConvCannotStart(), Text: m.Error, Tone: comp.RoleDanger})
			}
			if m.Notice != "" {
				pattern.Banner(c, pattern.BannerProps{Title: locales.ConvToolsUnavailable(), Text: m.Notice, Tone: comp.RoleInfo})
			}
			// The home composer carries the project shelf directly under it, so
			// the two are one stack here rather than a card and a block.
			m.composerCard(c, true)
			m.shelf(c)
		})
	})
}

// Conversation renders an open conversation inside the card's own ground. The
// composer is a floating dock over the transcript: the transcript fills the
// card and scrolls behind it, and its content padding keeps the last message
// above the dock at the end. There is no reserved band between the two.
func (m *Model) Conversation(c *ui.Context) {
	ui.Box(c).Fill().Children(func() {
		ui.Column(c).Fill().Children(func() {
			m.header(c)
			if m.Interrupted && !m.Busy {
				m.strip(c, func() {
					pattern.Banner(c, pattern.BannerProps{
						Title: locales.ConvInterruptedTitle(), Text: locales.ConvInterruptedBody(),
						Tone: comp.RoleWarning,
						Action: func() {
							btn := comp.Button(c, comp.ButtonProps{
								Label: locales.ConvContinue(), Variant: comp.Primary, Size: comp.SizeSM,
							})
							if btn.Clicked() && m.OnContinue != nil {
								m.OnContinue()
							}
						},
					})
				})
			}
			if m.Notice != "" {
				m.strip(c, func() {
					pattern.Banner(c, pattern.BannerProps{Title: locales.ConvToolsUnavailable(), Text: m.Notice, Tone: comp.RoleInfo})
				})
			}
			m.pendingInteractions(c)
			ui.Box(c).Grow(1).FillWidth().Children(func() {
				if m.Empty != "" && len(m.Projection.Messages) == 0 && !m.Busy {
					ui.Box(c).Fill().PaddingBottom(m.dockHeight() + DockGap).Children(func() {
						pattern.EmptyState(c, pattern.EmptyStateProps{
							Icon: icon.Message, Title: m.Empty,
							Description: locales.ConvTypeToStart(),
						})
					})
				} else {
					m.timeline(c)
				}
			})
		})
		m.dock(c)
	})
}

// dock floats the error banner and the composer at the bottom of the card.
// Its height is measured after layout and used next frame as the transcript's
// bottom content padding, so the last message can scroll clear of it while the
// transcript itself continues behind the floating card.
func (m *Model) dock(c *ui.Context) {
	t := theme.T(c)
	dock := ui.Column(c).Absolute().Left(0).Right(0).Bottom(0).FillWidth()
	dock.Children(func() {
		if m.Error != "" {
			m.strip(c, func() {
				pattern.Banner(c, pattern.BannerProps{Title: locales.ConvCannotContinue(), Text: m.Error, Tone: comp.RoleDanger})
			})
		}
		// The card floats with a 16 DIP bottom gutter; mask that strip so the
		// transcript cannot peek out under the composer.
		ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(t.Space.Px16).
			Background(t.Color.Bg.Canvas)
		m.composer(c, false)
	})
	if b := dock.Bounds(); b.H > 0 {
		m.DockHeight = b.H
	}
}

// dockHeight is the measured dock, or the idle estimate before the first
// layout has run.
func (m *Model) dockHeight() float32 {
	if m.DockHeight > 0 {
		return m.DockHeight
	}
	return DockHeightFallback
}

// strip centers a full-width piece of chrome, such as a banner, on the same
// reading column as the transcript.
func (m *Model) strip(c *ui.Context, fn func()) {
	t := theme.T(c)
	ui.Row(c).FillWidth().Padding(t.Space.Px8, 0).Children(func() {
		ui.Column(c).WidthPercent(100).MaxWidth(ContentWidth).Margin(0, ui.Auto).
			Padding(0, t.Space.Px24).Children(fn)
	})
}

// header is the thread title bar: one 40 DIP strip on the card's own ground,
// with the icon, title and actions menu at the start and the auxiliary-panel
// toggle at the end. It keeps the card's own gutter rather than the reading
// column, so the title and panel control stay at the card's edges.
func (m *Model) header(c *ui.Context) {
	t := theme.T(c)
	row := ui.Row(c).Height(HeaderHeight).FillWidth().Padding(0, t.Space.Px20).
		Gap(t.Space.Px6).AlignItems(ui.Center)
	row.Children(func() {
		m.titleCluster(c)
		ui.Spacer(c)
		if m.Busy {
			stop := comp.IconButton(c, comp.IconButtonProps{
				Icon: icon.Stop, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: locales.ConvStop(),
			})
			if stop.Clicked() && m.OnStop != nil {
				m.OnStop()
			}
		}
		if m.Slot != nil {
			for _, action := range m.Slot(c, contract.SlotThreadHeaderAction, nil) {
				_ = action
			}
		}
		if m.OnToggleDock != nil {
			toggle := comp.IconButton(c, comp.IconButtonProps{
				Icon: icon.PanelRight, Size: comp.SizeSM, Variant: comp.Ghost,
				A11yName: locales.ConvToggleDock(),
			})
			if m.DockOpen {
				toggle = toggle.Background(t.Color.State.SelectedInactive)
			}
			if toggle.Clicked() {
				m.OnToggleDock()
			}
		}
	})
}

// titleCluster is the card's leading segment: the conversation glyph, the
// title as a 28 DIP label button that starts a rename, and the actions chevron.
// The title caps at 55% of the bar, so a long name never pushes the trailing
// controls off the card.
func (m *Model) titleCluster(c *ui.Context) {
	t := theme.T(c)
	cluster := ui.Row(c).Height(HeaderControl).Gap(t.Space.Px2).AlignItems(ui.Center)
	cluster.Children(func() {
		comp.Icon(c, comp.IconProps{Name: icon.LaptopMinimal, Size: t.Size.IconMD, Color: t.Color.Fg.Muted})
		label := ui.ButtonBase(c).Height(HeaderLabel).Radius(t.Space.Px6).
			Padding(0, t.Space.Px6).AlignItems(ui.Center).Label(m.Title)
		if label.Hovered() {
			label.Background(t.Color.State.Hover)
		}
		label.Children(func() {
			ui.Text(c, m.Title).FontSize(14).FontWeight(500).
				TextColor(t.Color.Fg.Default).MaxLines(1)
		})
		if m.OnRename != nil {
			label.OnClick(m.OnRename)
		}
		if m.TitleMenuOpen == nil {
			return
		}
		trigger := comp.IconButton(c, comp.IconButtonProps{
			Icon: icon.Chevron, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: locales.ConvThreadActions(),
		})
		trigger.OnClick(func() { *m.TitleMenuOpen = !*m.TitleMenuOpen })
		ui.PopoverBase(c, trigger, m.TitleMenuOpen, func(panel ui.Element) {
			panel.AttachTo(trigger, ui.AnchorBottomStart, ui.AnchorTopStart)
			panel = comp.MenuPanel(c, panel, 200)
			panel.Children(func() {
				m.titleMenuRow(c, icon.Pin, locales.ConvPinThread(), func() {
					if m.OnPin != nil {
						m.OnPin(!m.Pinned)
					}
				})
				m.titleMenuRow(c, icon.Pencil, locales.ConvRename(), m.OnRename)
				m.titleMenuRow(c, icon.Archive, locales.ConvExportThread(), m.OnExport)
				m.titleMenuRow(c, icon.Trash, locales.ConvDeleteThread(), m.OnDelete)
			})
		})
	})
}

// titleMenuRow is one row of the title menu; a nil action drops the row.
func (m *Model) titleMenuRow(c *ui.Context, name icon.Name, label string, action func()) {
	if action == nil {
		return
	}
	t := theme.T(c)
	row := ui.ButtonBase(c).Label(label)
	clicked := comp.MenuRow(c, row, comp.MenuRowProps{Build: func() {
		comp.Icon(c, comp.IconProps{Name: name, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
		comp.Text(c, comp.TextProps{Text: label, Style: t.Text.Body, Color: t.Color.Fg.Default}).Grow(1)
	}})
	if clicked {
		if m.TitleMenuOpen != nil {
			*m.TitleMenuOpen = false
		}
		action()
	}
}

// composer draws the input card. ZCode's composer dock is slightly wider than
// the transcript's text column, so the shell keeps an 8 DIP gutter while the
// turns keep 24. The dock itself provides the gap above it.
func (m *Model) composer(c *ui.Context, large bool) {
	t := theme.T(c)
	if m.Draft == nil {
		m.Draft = new(string)
	}
	ui.Row(c).FillWidth().Padding(0, t.Space.Px8, t.Space.Px16).Children(func() {
		ui.Column(c).WidthPercent(100).MaxWidth(ContentWidth).Margin(0, ui.Auto).Children(func() {
			m.composerCard(c, large)
		})
	})
}

func (m *Model) composerCard(c *ui.Context, large bool) {
	t := theme.T(c)
	ui.Column(c).FillWidth().Gap(t.Space.Px8).Children(func() {
		m.suggestions(c)
		comp.PromptInput(c, comp.PromptInputProps{
			Value: m.Draft, Placeholder: locales.ConvComposerPlaceholder(),
			A11yName: locales.ConvComposerLabel(), MinHeight: 65,
			Focused: &m.ComposerFocused, Key: "conv.composer",
			Toolbar: func() {
				if m.OnAdd != nil {
					comp.PromptRoundButton(c, comp.PromptRoundButtonProps{
						Icon: icon.Plus, A11yName: locales.ConvAddAttachment(), OnClick: m.OnAdd,
					})
				}
				if m.OnAttachment != nil {
					attach := comp.PromptRoundButton(c, comp.PromptRoundButtonProps{
						Icon: icon.Paperclip, A11yName: locales.ConvAddAttachment(),
						OnClick: func() {
							if a, ok := m.OnAttachment(); ok {
								m.insert(a.TextOrPath())
							}
						},
					})
					_ = attach
				}
				m.modePicker(c)
				ui.Spacer(c)
				if m.Toolbar != nil {
					if items := m.Toolbar(c); len(items) > 0 {
						for _, el := range items {
							_ = el
						}
					} else {
						m.modelPicker(c)
					}
				} else {
					m.modelPicker(c)
				}
				// The home composer needs a project before it can send; an open
				// thread already has one.
				disabled := trimSpace(*m.Draft) == "" || (large && m.Workspace == "")
				comp.PromptSend(c, comp.PromptSendProps{
					Disabled: disabled, A11yName: locales.ConvSend(),
					OnClick: func() { m.send(c) },
				})
			},
		})
	})
}

// suggestions renders slash-command or @-mention candidates above the input.
// Both are data slots: the list is what providers returned, and the owner (this
// view) owns the popup's appearance and keyboard-free click selection.
func (m *Model) suggestions(c *ui.Context) {
	if m.Draft == nil {
		return
	}
	draft := *m.Draft
	if prefix, ok := slashPrefix(draft); ok && m.Slash != nil {
		items := m.Slash(prefix)
		if len(items) > 8 {
			items = items[:8]
		}
		if len(items) == 0 {
			return
		}
		m.suggestionPanel(c, len(items), func(i int) (icon.Name, string, string, func()) {
			item := items[i]
			insert := item.Insert
			if insert == "" {
				insert = "/" + item.Name + " "
			}
			action := item.Action
			return icon.Slash, "/" + item.Name, item.Description, func() {
				if action != nil {
					m.replaceDraft("")
					action()
					return
				}
				m.replaceDraft(insert)
			}
		})
		return
	}
	if query, ok := mentionQuery(draft); ok && m.Mentions != nil {
		items := m.Mentions(query)
		if len(items) > 8 {
			items = items[:8]
		}
		if len(items) == 0 {
			return
		}
		m.suggestionPanel(c, len(items), func(i int) (icon.Name, string, string, func()) {
			item := items[i]
			name := icon.File
			if item.Icon != "" {
				name = icon.Name(item.Icon)
			}
			insert := item.Detail
			if insert == "" {
				insert = item.Label
			}
			return name, item.Label, insert, func() { m.replaceMention(insert) }
		})
	}
}

// suggestionPanel draws the candidate list in a card. Each row is a full-width
// button so the click target is the row, not just the label.
func (m *Model) suggestionPanel(c *ui.Context, n int, row func(int) (icon.Name, string, string, func())) {
	t := theme.T(c)
	box := ui.Column(c).FillWidth().Padding(t.Space.Px4).Gap(t.Space.Px2).
		Radius(t.Radius.Card).Border(t.Border.Default, t.Color.Border.Subtle).
		Background(t.Color.Bg.Overlay).Shadow(t.Elevation.Overlay.X, t.Elevation.Overlay.Y, t.Elevation.Overlay.Blur, t.Elevation.Overlay.Spread, t.Elevation.Overlay.Color)
	box.Children(func() {
		for i := 0; i < n; i++ {
			iconName, label, detail, action := row(i)
			item := ui.ButtonBase(c).FillWidth().Height(32).Radius(t.Space.Px6).
				Padding(0, t.Space.Px8).Gap(t.Space.Px8).AlignItems(ui.Center).Label(label)
			if item.Hovered() {
				item.Background(t.Color.State.Hover)
			}
			item.Children(func() {
				comp.Icon(c, comp.IconProps{Name: iconName, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
				comp.Text(c, comp.TextProps{Text: label, Style: t.Text.Body, Color: t.Color.Fg.Default})
				if detail != "" {
					comp.Text(c, comp.TextProps{Text: detail, Style: t.Text.Caption, Color: t.Color.Fg.Subtle}).Grow(1)
				}
			})
			item.OnClick(action)
		}
	})
}

// slashPrefix returns the text after "/" while the draft is a single command
// word.
func slashPrefix(draft string) (string, bool) {
	if !strings.HasPrefix(draft, "/") {
		return "", false
	}
	word := draft[1:]
	if strings.ContainsAny(word, " \n\t") {
		return "", false
	}
	return word, true
}

// mentionQuery returns what follows the last @ that starts a word.
func mentionQuery(draft string) (string, bool) {
	i := strings.LastIndexByte(draft, '@')
	if i < 0 {
		return "", false
	}
	if i > 0 {
		prev := draft[i-1]
		if prev != ' ' && prev != '\n' && prev != '\t' {
			return "", false
		}
	}
	word := draft[i+1:]
	if strings.ContainsAny(word, " \n\t") {
		return "", false
	}
	return word, true
}

func (m *Model) replaceDraft(text string) {
	if m.Draft != nil {
		*m.Draft = text
	}
}

// replaceMention swaps the @word being typed for the chosen reference, keeping
// the text before it.
func (m *Model) replaceMention(text string) {
	if m.Draft == nil {
		return
	}
	draft := *m.Draft
	i := strings.LastIndexByte(draft, '@')
	if i < 0 {
		*m.Draft = draft + "@" + text
		return
	}
	*m.Draft = draft[:i] + "@" + text + " "
}

func (m *Model) insert(text string) {
	if m.Draft == nil || text == "" {
		return
	}
	draft := *m.Draft
	if draft != "" && !strings.HasSuffix(draft, " ") {
		draft += " "
	}
	*m.Draft = draft + text
}

type modeOption struct {
	Mode   contract.Mode
	Label  string
	Detail string
	Icon   icon.Name
	Alert  bool
}

func modeOptions() []modeOption {
	return []modeOption{
		{contract.ModeAsk, locales.ConvModeAsk(), locales.ConvModeAskDetail(), icon.Hand, false},
		{contract.ModeAutoEdit, locales.ConvModeAutoEdit(), locales.ConvModeAutoEditDetail(), icon.ShieldCheck, false},
		{contract.ModeAuto, locales.ConvModeAuto(), locales.ConvModeAutoDetail(), icon.ShieldAlert, true},
		{contract.ModePlan, locales.ConvModePlan(), locales.ConvModePlanDetail(), icon.Sparkles, false},
	}
}

func modeOf(mode contract.Mode) modeOption {
	options := modeOptions()
	for _, opt := range options {
		if opt.Mode == mode {
			return opt
		}
	}
	return options[0]
}

// modePicker draws the posture chip and, when the caller owns the state, its
// menu: 336 wide, 44 DIP rows with the icon, the label and the one-line
// consequence.
func (m *Model) modePicker(c *ui.Context) {
	t := theme.T(c)
	opt := modeOf(m.Mode)
	chip := comp.PromptModeChip(c, comp.PromptModeChipProps{
		Icon: opt.Icon, Label: opt.Label, Alert: opt.Alert,
		A11yName: locales.ConvApprovalMode(),
	})
	if m.ModeMenuOpen == nil || m.OnModeSelect == nil {
		return
	}
	chip.OnClick(func() { *m.ModeMenuOpen = !*m.ModeMenuOpen })
	ui.PopoverBase(c, chip, m.ModeMenuOpen, func(panel ui.Element) {
		panel = comp.MenuPanel(c, panel, 336)
		panel.Children(func() {
			for _, option := range modeOptions() {
				option := option
				row := ui.ButtonBase(c).Height(44).FillWidth().Radius(6).Padding(4, 8).
					Gap(8).AlignItems(ui.Center).Label(option.Label)
				if row.Hovered() {
					row.Background(t.Color.State.Hover)
				}
				row.Children(func() {
					ink := t.Color.Fg.Default
					if option.Alert {
						ink = t.Color.Alert
					}
					comp.Icon(c, comp.IconProps{Name: option.Icon, Size: t.Size.IconMD, Color: ink})
					ui.Column(c).Grow(1).Gap(t.Space.Px2).Children(func() {
						ui.Text(c, option.Label).FontSize(14).TextColor(ink)
						ui.Text(c, option.Detail).FontSize(12).TextColor(t.Color.Fg.Subtle)
					})
					if option.Mode == m.Mode {
						comp.Icon(c, comp.IconProps{Name: icon.Check, Size: t.Size.IconMD, Color: t.Color.Fg.Default})
					}
				})
				row.OnClick(func() {
					m.OnModeSelect(option.Mode)
					*m.ModeMenuOpen = false
				})
			}
		})
	})
}

// shelf is the project and branch strip tucked under the home composer. It
// sits one radius behind the card, so the card's rounded bottom edge stays
// visible above it.
func (m *Model) shelf(c *ui.Context) {
	if m.Workspace == "" {
		return
	}
	t := theme.T(c)
	label := baseName(m.Workspace)
	if label == "" {
		label = m.Workspace
	}
	ui.Row(c).FillWidth().Background(t.Color.Bg.Shelf).Radius(0, 0, 16, 16).
		Margin(-16, 0, 0, 0).ZIndex(-1).
		Padding(20, 10, 4, 10).MinHeight(58).Gap(6).
		AlignItems(ui.Center).Children(func() {
		project := ui.ButtonBase(c).Height(32).Radius(18).Padding(0, 10).Gap(6).
			AlignItems(ui.Center).Label(locales.ConvProject())
		if project.Hovered() {
			project.Background(t.Color.State.Hover)
		}
		project.Children(func() {
			comp.Icon(c, comp.IconProps{Name: icon.Folder, Size: t.Size.IconMD, Color: t.Color.Fg.Default})
			ui.Text(c, label).FontSize(13).TextColor(t.Color.Fg.Default).SingleLine()
		})
		if m.OnWorkspace != nil {
			project.OnClick(m.OnWorkspace)
		}
		if m.Branch == "" {
			return
		}
		branch := ui.ButtonBase(c).Height(32).Radius(18).Padding(0, 10).Gap(6).
			AlignItems(ui.Center).Label(locales.ConvBranch())
		if branch.Hovered() {
			branch.Background(t.Color.State.Hover)
		}
		branch.Children(func() {
			comp.Icon(c, comp.IconProps{Name: icon.Git, Size: t.Size.IconMD, Color: t.Color.Fg.Default})
			ui.Text(c, m.Branch).FontSize(13).TextColor(t.Color.Fg.Default).SingleLine()
		})
	})
}

func baseName(path string) string {
	path = strings.TrimRight(path, `/\`)
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		return path[i+1:]
	}
	return path
}

// The model selector's metrics: the 224 DIP card, its 29 DIP model rows and
// the ten rows the list shows before it scrolls. The rail is 24 DIP with a
// 28 DIP thumb, so the thumb overhangs it by two on each side.
const (
	modelPanelWidth float32 = 224
	modelRowHeight  float32 = 29
	modelListRows   float32 = 10
	modelRailHeight float32 = 24
	modelThumbSize  float32 = 28
)

// modelPicker is the composer's model selector: the effort rail for the active
// model with the model list behind its header. The chip shows the model and its
// level.
func (m *Model) modelPicker(c *ui.Context) {
	t := theme.T(c)
	if len(m.Models) == 0 {
		comp.Text(c, comp.TextProps{Text: locales.ConvModelMissing(), Style: t.Text.Caption, Color: t.Color.Danger.Fg})
		return
	}
	if m.ModelMenuOpen == nil {
		return
	}
	active := m.Models[0]
	for _, option := range m.Models {
		if option.Active {
			active = option
		}
	}
	chip := comp.PromptModelChip(c, comp.PromptModelChipProps{
		Name: active.Name, Band: m.ModelBand, A11yName: locales.ConvChooseModel(),
	})
	chip.OnClick(func() {
		// The card always opens on the rail.
		if !*m.ModelMenuOpen && m.ModelPane != nil {
			*m.ModelPane = "band"
		}
		*m.ModelMenuOpen = !*m.ModelMenuOpen
	})
	// The chip keeps the focus while the card opens, so Escape reaches this
	// before the popover's own close: from the list it goes back to the rail.
	chip.OnShortcut(0, ui.KeyEscape, func() {
		if m.backToEffort(active) {
			return
		}
		*m.ModelMenuOpen = false
	})
	ui.PopoverBase(c, chip, m.ModelMenuOpen, func(panel ui.Element) {
		panel.AttachTo(chip, ui.AnchorBottomEnd, ui.AnchorTopEnd)
		panel.Width(modelPanelWidth).Padding(t.Space.Px4).
			Radius(t.Radius.Panel).Background(t.Color.Bg.Raised).
			Border(t.Border.Default, t.Color.Border.Default).
			Shadow(t.Elevation.Overlay.X, t.Elevation.Overlay.Y,
				t.Elevation.Overlay.Blur, t.Elevation.Overlay.Spread, t.Elevation.Overlay.Color)
		pane := "band"
		if m.ModelPane != nil {
			pane = *m.ModelPane
		}
		if len(active.Efforts) == 0 {
			pane = "list"
		}
		// Changing pages replaces the focused control, so the keyboard focus
		// moves to the page that arrived; Escape keeps working on either.
		shown := ui.Local(panel, "model-pane", func() string { return "" })
		previous := *shown
		*shown = pane
		var target ui.Element
		panel.Children(func() {
			if pane == "list" {
				target = m.modelList(c, active)
				return
			}
			target = m.effortPane(c, active)
		})
		if previous != pane && (pane == "list" || previous == "list") {
			target.Focus()
		}
	})
}

// backToEffort moves the card from the model list back to the rail. It
// reports whether the key was handled; a model without levels has no rail.
func (m *Model) backToEffort(active ModelOption) bool {
	if m.ModelPane == nil || *m.ModelPane != "list" || len(active.Efforts) == 0 {
		return false
	}
	*m.ModelPane = "band"
	return true
}

// effortPane is the card's first page: level and model name over the rail.
// Clicking the head opens the model list. It returns the head, the page's focus
// target.
func (m *Model) effortPane(c *ui.Context, active ModelOption) ui.Element {
	t := theme.T(c)
	var head ui.Element
	ui.Column(c).FillWidth().Gap(t.Space.Px12).
		Padding(t.Space.Px8, t.Space.Px8, t.Space.Px12, t.Space.Px8).Children(func() {
		head = ui.ButtonBase(c).Label(active.Name)
		// Two text lines and a little air: the head grows with the text scale.
		headHeight := t.Text.Body.Size*t.Text.Body.LineHeight +
			t.Text.Caption.Size*t.Text.Caption.LineHeight + t.Space.Px8
		head.FillWidth().Height(headHeight).Radius(t.Space.Px6).
			AlignItems(ui.Center).Justify(ui.Center)
		if head.Hovered() {
			head.Background(t.Color.State.Hover)
		}
		head.Children(func() {
			ui.Column(c).AlignItems(ui.Center).Gap(t.Space.Px2).Children(func() {
				level := ui.Row(c).AlignItems(ui.Center).Gap(t.Space.Px4)
				level.Children(func() {
					comp.Text(c, comp.TextProps{Text: m.ModelBand, Style: t.Text.Body}).
						FontWeight(600).TextColor(t.Color.Accent.Solid)
					comp.Icon(c, comp.IconProps{Name: icon.ChevronRight, Size: 12, Color: t.Color.Fg.Subtle})
				})
				comp.Text(c, comp.TextProps{
					Text: active.Name, Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
				}).MaxLines(1)
			})
		})
		head.OnClick(func() {
			if m.ModelPane != nil {
				*m.ModelPane = "list"
			}
		})
		head.OnShortcut(0, ui.KeyEscape, func() {
			if m.backToEffort(active) {
				return
			}
			*m.ModelMenuOpen = false
		})
		m.effortRail(c, active)
	})
	return head
}

// effortRail is the discrete rail: the passed levels fill in the accent, the
// levels sit as dots on the track, and a white thumb marks the current one.
func (m *Model) effortRail(c *ui.Context, active ModelOption) {
	t := theme.T(c)
	idx := m.ModelEffortIdx
	if idx == nil {
		idx = new(float64)
	}
	last := len(active.Efforts) - 1
	rail := ui.SliderBase(c, idx, 0, float64(last)).
		Height(modelThumbSize).PaddingX(modelThumbSize / 2).Step(1).
		Label(locales.ConvModelEffort()).Value(m.ModelBand)
	face := t.Color.Fg.Default.Alpha(0.14)
	fill := t.Color.Accent.Solid
	dot := t.Color.Fg.Default.Alpha(0.26)
	passed := t.Color.Accent.OnSolid.Alpha(0.30)
	thumb := t.Color.Accent.OnSolid
	edge := t.Color.Fg.Default.Alpha(0.08)
	rail.Draw(func(p *ui.Painter, r ui.Rect) {
		cy := r.Y + r.H/2
		track := ui.Rect{
			X: r.X + modelThumbSize/2, Y: cy - modelRailHeight/2,
			W: r.W - modelThumbSize, H: modelRailHeight,
		}
		p.Fill(track, face, modelRailHeight/2)
		ratio := float32(0)
		if last > 0 {
			ratio = float32(*idx) / float32(last)
		}
		center := track.X + ratio*track.W
		if center > track.X {
			p.Fill(ui.Rect{X: track.X, Y: track.Y, W: center - track.X, H: track.H}, fill, track.H/2)
		}
		for i := range active.Efforts {
			at := float32(0)
			if last > 0 {
				at = float32(i) / float32(last)
			}
			x := track.X + at*track.W
			color := dot
			if float64(i) <= *idx {
				color = passed
			}
			p.Fill(ui.Rect{X: x - 2, Y: cy - 2, W: 4, H: 4}, color, 2)
		}
		thumbRect := ui.Rect{
			X: center - modelThumbSize/2, Y: cy - modelThumbSize/2,
			W: modelThumbSize, H: modelThumbSize,
		}
		p.Fill(thumbRect, thumb, modelThumbSize/2)
		p.Stroke(thumbRect, edge, modelThumbSize/2, t.Border.Default)
	})
	if rail.Changed() && m.OnModelEffort != nil {
		i := int(*idx + 0.5)
		if i < 0 {
			i = 0
		}
		if i > last {
			i = last
		}
		m.OnModelEffort(active.Efforts[i])
	}
}

// modelList is the card's second page: models in a scroll capped at ten rows,
// the current one checked. It returns the first row, the page's focus target.
func (m *Model) modelList(c *ui.Context, active ModelOption) ui.Element {
	t := theme.T(c)
	var first ui.Element
	list := ui.Scroll(c).FillWidth().
		MaxHeight(modelListRows*modelRowHeight+t.Space.Px12).
		ScrollbarAxes(false, false)
	list.Children(func() {
		ui.Column(c).FillWidth().Padding(t.Space.Px6, 0).Children(func() {
			for i, option := range m.Models {
				option := option
				row := ui.ButtonBase(c).Label(option.Name)
				if i == 0 {
					first = row
				}
				row.Height(modelRowHeight).FillWidth().Radius(t.Space.Px6).
					Padding(0, t.Space.Px8).Gap(t.Space.Px8).AlignItems(ui.Center)
				if row.Hovered() {
					row.Background(t.Color.State.Hover)
				}
				row.Children(func() {
					comp.Text(c, comp.TextProps{
						Text: option.Name, Style: t.Text.Body, Color: t.Color.Fg.Default,
					}).Grow(1).MaxLines(1)
					if option.Active {
						comp.Icon(c, comp.IconProps{Name: icon.Check, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
					}
				})
				row.OnClick(func() {
					if m.OnModelSelect != nil {
						m.OnModelSelect(option.ID)
					}
					*m.ModelMenuOpen = false
				})
				row.OnShortcut(0, ui.KeyEscape, func() {
					if m.backToEffort(active) {
						return
					}
					*m.ModelMenuOpen = false
				})
			}
		})
	})
	return first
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

func (m *Model) timeline(c *ui.Context) {
	blocks := m.blocks()
	ls := m.List
	if ls == nil {
		ls = &ui.ListState{FollowEnd: true}
	}
	// Keys keep a row's place and state as parts stream in; the blocks are
	// rebuilt every frame, so the key must come from the projection.
	ls.Key = func(i int) any {
		if i < 0 || i >= len(blocks) {
			return i
		}
		return blocks[i].key
	}
	// The list owns the whole card, not just the reading column: a wheel over
	// either gutter scrolls the transcript, as it does in ZCode. Each row
	// centers its own content on ContentWidth.
	ui.Box(c).Grow(1).FillWidth().Children(func() {
		ui.List(c, ls, len(blocks)).Fill().Gap(WorkGap).Padding(0, 0, m.dockHeight()+DockGap, 0).
			Rows(func(row ui.ListRow) {
				m.blockRow(row.Context, blocks[row.Index])
			})
		// Visible is (0, -1) until the list has laid out once; until then
		// AtEnd is still its zero value and would flash the control.
		if _, last := ls.Visible(); last >= 0 && !ls.AtEnd() {
			m.jumpToLatest(c, ls)
		}
	})
}

// jumpToLatest floats the round back-to-bottom control over the bottom of the
// transcript, just above the composer, as ZCode's ConversationBackToBottomButton
// does.
func (m *Model) jumpToLatest(c *ui.Context, ls *ui.ListState) {
	t := theme.T(c)
	ui.Row(c).Absolute().Left(0).Right(0).Bottom(m.dockHeight() + DockGap + t.Space.Px4).Justify(ui.Center).Children(func() {
		b := ui.ButtonBase(c).Size(t.Size.ControlMD, t.Size.ControlMD).Radius(t.Radius.Pill).
			Center().Label(locales.ConvJumpToLatest())
		b.Background(t.Color.Bg.Input).Border(t.Border.Default, t.Color.Border.Default)
		b.Shadow(0, 2, 6, 0, t.Color.Scrim.Alpha(0.18))
		if b.Hovered() {
			b.Background(t.Color.Bg.Raised)
		}
		b.Children(func() {
			comp.Icon(c, comp.IconProps{Name: icon.Down, Size: t.Size.IconMD, Color: t.Color.Fg.Muted})
		})
		b.OnClick(func() { ls.ScrollToEnd() })
	})
}

// fold returns the persisted open state of one collapsible row. Rows are built
// from list callbacks, so the pointer must stay stable across frames.
func (m *Model) fold(key string) *bool {
	if m.Expanded == nil {
		m.Expanded = map[string]*bool{}
	}
	open, ok := m.Expanded[key]
	if !ok {
		open = new(bool)
		m.Expanded[key] = open
	}
	return open
}

type block struct {
	kind       string
	key        string
	msg        core.Message
	text       string
	streaming  bool
	first      bool
	gap        float32
	toolCall   *core.ToolCall
	toolResult *core.ToolResult
	// code marks a fenced code block split out of a message, with its language
	// and line count: a long one folds at 40 lines.
	code      bool
	codeLang  string
	codeLines int
}

// toolSummary is the one-line description ZCode shows for a tool call: the
// tool's kind, its target and an icon. It is derived from the call's JSON
// arguments, never from the result, so it is stable while the tool runs.
type toolSummary struct {
	label  string
	detail string
	icon   icon.Name
}

// blocks flattens messages into rows: a long answer becomes several rows so
// virtualization works, and each tool call gets its own foldable row. A user
// row carries first so the turn's top gap lands once, above the bubble.
//
// ZCode nests consecutive reasoning and tool rows in one work-items group with
// gap-1, while text and user rows are flow items with gap-5. The flat list has
// one gap, so each row records the gap it wants above it; blockRow turns the
// difference into top padding.
// mdBlock is one top-level Markdown structure: a paragraph group or a fenced
// code block. Splitting at this level keeps a long answer from becoming one
// enormous list row, which is what makes ui.List's virtualisation effective.
type mdBlock struct {
	text  string
	code  bool
	lang  string
	lines int
}

// splitMarkdownBlocks separates fenced code from prose and splits prose at
// blank lines. It is deliberately shallow: it never tries to parse inline
// Markdown, so mygo's parser still does the rendering.
func splitMarkdownBlocks(src string) []mdBlock {
	lines := strings.Split(src, "\n")
	var out []mdBlock
	var prose []string
	flush := func() {
		text := strings.TrimSpace(strings.Join(prose, "\n"))
		if text != "" {
			out = append(out, mdBlock{text: text})
		}
		prose = nil
	}
	for i := 0; i < len(lines); {
		trimmed := strings.TrimSpace(lines[i])
		if fence, lang, ok := fenceStart(trimmed); ok {
			flush()
			start := i
			i++
			for i < len(lines) {
				if strings.HasPrefix(strings.TrimSpace(lines[i]), fence) {
					i++
					break
				}
				i++
			}
			block := strings.Join(lines[start:i], "\n")
			out = append(out, mdBlock{
				text: block, code: true, lang: lang, lines: i - start - 2,
			})
			continue
		}
		if trimmed == "" {
			flush()
			i++
			continue
		}
		prose = append(prose, lines[i])
		i++
	}
	flush()
	if len(out) == 0 {
		return []mdBlock{{text: src}}
	}
	return out
}

// fenceStart reports the fence marker and language of a code fence's opening
// line.
func fenceStart(line string) (fence, lang string, ok bool) {
	if !strings.HasPrefix(line, "```") && !strings.HasPrefix(line, "~~~") {
		return "", "", false
	}
	fence = line[:3]
	lang = strings.TrimSpace(line[3:])
	if f := strings.Fields(lang); len(f) > 0 {
		lang = f[0]
	}
	return fence, lang, true
}

// codeBody strips the fences so pattern.CodeBlock can draw the lines itself.
func codeBody(block string) string {
	lines := strings.Split(block, "\n")
	if len(lines) >= 2 {
		lines = lines[1:]
	}
	if len(lines) > 0 && (strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") ||
		strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "~~~")) {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

func (m *Model) blocks() []block {
	var out []block
	prevWork := false
	add := func(b block) {
		work := b.kind == "tool" || b.kind == "reasoning"
		switch {
		case len(out) == 0:
			b.gap = 0
		case prevWork && work:
			b.gap = WorkGap
		default:
			b.gap = RowGap
		}
		out = append(out, b)
		prevWork = work
	}
	msgs := m.Projection.Messages
	for mi, msg := range msgs {
		if msg.Role != core.RoleUser && msg.Role != core.RoleAssistant {
			continue // system reminders are implementation detail
		}
		first := msg.Role == core.RoleUser
		for pi, part := range msg.Parts {
			key := msg.ID + "/" + itoa(pi)
			switch part.Kind {
			case core.PartText:
				if trimSpace(part.Text) == "" {
					continue
				}
				streaming := m.Busy && mi == len(msgs)-1 && pi == lastTextPart(msg)
				pieces := splitMarkdownBlocks(part.Text)
				for si, piece := range pieces {
					b := block{
						kind: "text", key: key + "#" + itoa(si), msg: msg, text: piece.text,
						streaming: streaming && si == len(pieces)-1, first: first,
						code: piece.code, codeLang: piece.lang, codeLines: piece.lines,
					}
					add(b)
					first = false
				}
			case core.PartReasoning:
				if part.Text == "" {
					continue
				}
				add(block{kind: "reasoning", key: key, msg: msg, text: part.Text, first: first})
				first = false
			case core.PartToolCall:
				if part.Call == nil {
					continue
				}
				add(block{
					kind: "tool", key: key, msg: msg, first: first,
					toolCall: part.Call, toolResult: findResult(msg, part.Call.ID),
				})
				first = false
			}
		}
	}
	if m.Busy {
		if live := m.liveReasoning(); live != "" {
			add(block{kind: "reasoning", key: "live-reasoning", text: live, streaming: true})
		}
		if m.Live != nil && trimSpace(m.Live.Text) != "" {
			add(block{kind: "text", key: "live", msg: core.Message{Role: core.RoleAssistant}, text: m.Live.Text, streaming: true})
		} else {
			// Before the first token the transcript is otherwise unchanged, so
			// the turn has to announce itself; a silent wait reads as a
			// dropped request, especially while retries back off.
			add(block{kind: "busy", key: "busy"})
		}
	}
	return out
}

// liveReasoning returns the reasoning of the step still streaming. LiveState
// is per turn and accumulates across its steps, so the reasoning already
// committed after this turn's user message is cut from the front; the
// remainder is what the summary line shows.
func (m *Model) liveReasoning() string {
	if m.Live == nil || m.Live.Reasoning == "" {
		return ""
	}
	msgs := m.Projection.Messages
	turnStart := 0
	for i, msg := range msgs {
		if msg.Role == core.RoleUser {
			turnStart = i + 1
		}
	}
	var committed strings.Builder
	for _, msg := range msgs[turnStart:] {
		for _, p := range msg.Parts {
			if p.Kind == core.PartReasoning {
				committed.WriteString(p.Text)
			}
		}
	}
	live := m.Live.Reasoning
	if prefix := committed.String(); prefix != "" {
		if !strings.HasPrefix(live, prefix) {
			return ""
		}
		live = live[len(prefix):]
	}
	return live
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

// messageActions renders the conv.message.action contributions for one
// message. Extra values carry the message identity; the When expressions only
// see declared context keys.
func (m *Model) messageActions(c *ui.Context, msg core.Message) {
	if m.Slot == nil {
		return
	}
	t := theme.T(c)
	actions := m.Slot(c, contract.SlotMessageAction, map[string]string{
		"message.id": msg.ID, "message.role": string(msg.Role),
	})
	if len(actions) == 0 {
		return
	}
	ui.Row(c).Gap(t.Space.Px2).Children(func() {
		for _, action := range actions {
			_ = action
		}
	})
}

// blockRow lays a row across the whole scroll viewport and centers its
// content on the reading column. Keeping the row full width is what makes a
// wheel over either gutter scroll the transcript.
func (m *Model) blockRow(c *ui.Context, b block) {
	t := theme.T(c)
	var top float32
	if b.first {
		top = TurnTopGap
	}
	// The list's gap is the tight work-items gap; a flow item adds the rest
	// of ZCode's 20 DIP above itself.
	if b.gap > WorkGap {
		top += b.gap - WorkGap
	}
	ui.Row(c).FillWidth().Children(func() {
		ui.Column(c).WidthPercent(100).MaxWidth(ContentWidth).Margin(0, ui.Auto).
			Padding(top, t.Space.Px24, 0, t.Space.Px24).Children(func() {
			m.blockBody(c, b)
		})
	})
}

func (m *Model) blockBody(c *ui.Context, b block) {
	t := theme.T(c)
	switch b.kind {
	case "text":
		if b.msg.Role == core.RoleUser {
			ui.Row(c).FillWidth().Children(func() {
				ui.Spacer(c)
				bubble := ui.Column(c).MaxWidth(UserBubbleWidth).
					Padding(t.Space.Px12, t.Space.Px16).
					Radius(t.Radius.Card, t.Space.Px4, t.Radius.Card, t.Radius.Card).
					Background(t.Color.Bg.Sunken)
				bubble.Children(func() {
					comp.Text(c, comp.TextProps{
						Text: b.text, Style: t.Text.Body, Color: t.Color.Fg.Default, Selectable: true,
					})
					m.messageActions(c, b.msg)
				})
			})
			return
		}
		if b.code && b.codeLines > 40 {
			pattern.CodeBlock(c, pattern.CodeBlockProps{
				Code: codeBody(b.text), Language: b.codeLang,
				CollapseAfter: 40, Expanded: m.fold(b.key),
			})
			m.messageActions(c, b.msg)
			return
		}
		pattern.MarkdownView(c, pattern.MarkdownProps{
			Source: b.text, Streaming: b.streaming, OnLink: m.OnLink,
		})
		m.messageActions(c, b.msg)
	case "busy":
		ui.Row(c).Gap(t.Space.Px8).AlignItems(ui.Center).Children(func() {
			comp.Spinner(c, comp.SpinnerProps{Size: t.Size.IconMD})
			comp.Text(c, comp.TextProps{Text: locales.ConvThinking(), Style: t.Text.Body, Color: t.Color.Fg.Subtle})
		})
	case "reasoning":
		m.reasoningRow(c, b)
	case "tool":
		m.toolRow(c, b)
	}
}

// reasoningRow is ZCode's folded thought: a brain, the label, the last line
// while it streams, and a chevron that turns as the panel opens.
func (m *Model) reasoningRow(c *ui.Context, b block) {
	t := theme.T(c)
	parts := ui.CollapsibleBase(c, m.fold(b.key))
	trigger := parts.Trigger.Gap(t.Space.Px8).AlignItems(ui.Center).
		Label(locales.ConvReasoning())
	trigger.Children(func() {
		comp.Icon(c, comp.IconProps{Name: icon.Brain, Size: t.Size.IconMD, Color: t.Color.Fg.Subtle})
		comp.Text(c, comp.TextProps{Text: locales.ConvReasoning(), Style: t.Text.Body, Color: t.Color.Fg.Subtle})
		if b.streaming {
			if line := lastLine(b.text); line != "" {
				comp.Text(c, comp.TextProps{Text: line, Style: t.Text.Body, Color: t.Color.Fg.Disabled}).
					MaxLines(1).Grow(1)
			}
		}
		comp.Icon(c, comp.IconProps{Name: icon.ChevronRight, Size: t.Size.IconMD, Color: t.Color.Fg.Subtle}).
			Rotate(90 * parts.Progress())
	})
	if panel := parts.Panel(func() {
		ui.Column(c).MarginLeft(t.Space.Px8).PaddingLeft(t.Space.Px12).
			BorderWidth(0, 0, 0, t.Border.Default).BorderColor(t.Color.Border.Default).Children(func() {
			ui.Scroll(c).MaxHeight(FoldHeight).Children(func() {
				comp.Text(c, comp.TextProps{
					Text: b.text, Style: t.Text.Body, Color: t.Color.Fg.Subtle, Selectable: true,
				})
			})
		})
	}); panel.Valid() {
		panel.PaddingTop(t.Space.Px12)
	}
}

// toolRow is ZCode's compact tool summary. The details, including a failed
// result, are one click away in a bordered panel that scrolls at 240 DIP.
func (m *Model) toolRow(c *ui.Context, b block) {
	t := theme.T(c)
	info := describeTool(b.toolCall)
	parts := ui.CollapsibleBase(c, m.fold(b.key))
	trigger := parts.Trigger.Gap(t.Space.Px8).AlignItems(ui.Center).
		MaxWidthPercent(100).Label(info.label)
	trigger.Children(func() {
		comp.Icon(c, comp.IconProps{Name: info.icon, Size: t.Size.IconMD, Color: t.Color.Fg.Subtle})
		comp.Text(c, comp.TextProps{Text: info.label, Style: t.Text.Body, Color: t.Color.Fg.Subtle})
		if info.detail != "" {
			comp.Text(c, comp.TextProps{Text: info.detail, Style: t.Text.Body, Color: t.Color.Fg.Disabled}).
				MaxLines(1)
		}
		comp.Text(c, comp.TextProps{
			Text: m.toolStatus(b), Style: t.Text.Body, Color: m.toolStatusColor(c, b),
		})
		comp.Icon(c, comp.IconProps{Name: icon.ChevronRight, Size: t.Size.IconMD, Color: t.Color.Fg.Subtle}).
			Rotate(90 * parts.Progress())
	})
	if panel := parts.Panel(func() {
		m.toolDetail(c, b)
	}); panel.Valid() {
		panel.PaddingTop(t.Space.Px8)
	}
}

func (m *Model) toolStatus(b block) string {
	if b.toolCall != nil {
		if status := m.Projection.ToolStatus[b.toolCall.ID]; status == "interrupted" {
			return locales.ConvToolInterrupted()
		}
	}
	switch {
	case b.toolResult == nil && m.Busy:
		return locales.ConvToolRunning()
	case b.toolResult == nil:
		return locales.ConvToolPending()
	case b.toolResult.IsError:
		return locales.ConvToolFailed()
	default:
		return locales.ConvToolDone()
	}
}

func (m *Model) toolStatusColor(c *ui.Context, b block) ui.Color {
	t := theme.T(c)
	if b.toolResult != nil && b.toolResult.IsError {
		return t.Color.Danger.Fg
	}
	return t.Color.Fg.Subtle
}

// toolDetail is the folded body: a registered renderer for this tool or display
// kind when one exists, otherwise the tool's output.
func (m *Model) toolDetail(c *ui.Context, b block) {
	t := theme.T(c)
	if m.Slot != nil && b.toolCall != nil {
		values := map[string]string{
			"tool.name": b.toolCall.Name, "tool.call": string(b.toolCall.ID),
			"tool.display": "",
		}
		if b.toolResult != nil {
			values["tool.display"] = displayKind(b.toolResult.Display)
			values["tool.display_json"] = string(b.toolResult.Display)
		}
		if rendered := m.Slot(c, contract.SlotToolRenderer, values); len(rendered) > 0 {
			for _, el := range rendered {
				_ = el
			}
			return
		}
	}
	box := ui.Column(c).FillWidth().Padding(t.Space.Px12).Gap(t.Space.Px8).
		Radius(t.Radius.Card).Border(t.Border.Default, t.Color.Border.Default).
		Background(t.Color.Bg.Surface)
	box.Children(func() {
		switch {
		case b.toolResult == nil:
			comp.Text(c, comp.TextProps{Text: locales.ConvToolWaiting(), Style: t.Text.Body, Color: t.Color.Fg.Subtle})
		case trimSpace(resultText(b.toolResult)) == "":
			comp.Text(c, comp.TextProps{Text: locales.ConvToolNoOutput(), Style: t.Text.Body, Color: t.Color.Fg.Subtle})
		default:
			color := t.Color.Fg.Muted
			if b.toolResult.IsError {
				color = t.Color.Danger.Fg
			}
			text := resultText(b.toolResult)
			lines := strings.Split(text, "\n")
			expanded := m.fold(b.key + ":full")
			hidden := 0
			// Ten lines over the plan's twenty: a large output is an artifact by
			// then, and the tail is what a failure usually needs.
			if !*expanded && len(lines) > 20 {
				hidden = len(lines) - 20
				text = strings.Join(lines[hidden:], "\n")
			}
			ui.Scroll(c).MaxHeight(FoldHeight).Children(func() {
				comp.Text(c, comp.TextProps{
					Text: text, Style: t.Text.Code, Color: color, Selectable: true,
				})
			})
			if hidden > 0 {
				more := comp.Button(c, comp.ButtonProps{
					Label: locales.ConvShowAllLines(itoa(len(lines))), Variant: comp.Ghost, Size: comp.SizeSM,
				})
				if more.Clicked() {
					*expanded = true
				}
			}
		}
	})
}

// describeTool maps a call's arguments to the summary ZCode shows. Unknown
// tools fall back to their model-facing name and compact arguments.
func describeTool(call *core.ToolCall) toolSummary {
	if call == nil {
		return toolSummary{icon: icon.Component}
	}
	args := map[string]any{}
	_ = json.Unmarshal(call.Args, &args)
	str := func(key string) string {
		v, _ := args[key].(string)
		return v
	}
	firstLine := func(s string) string {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[:i]
		}
		return trimSpace(s)
	}
	switch call.Name {
	case "read":
		return toolSummary{locales.ConvToolRead(), str("path"), icon.File}
	case "write":
		return toolSummary{locales.ConvToolWrite(), str("path"), icon.File}
	case "edit":
		return toolSummary{locales.ConvToolEdit(), str("path"), icon.Pencil}
	case "shell":
		return toolSummary{locales.ConvToolShell(), firstLine(str("command")), icon.Terminal}
	case "glob":
		return toolSummary{locales.ConvToolGlob(), str("pattern"), icon.Search}
	case "grep":
		detail := str("pattern")
		if path := str("path"); path != "" {
			detail += " · " + path
		}
		return toolSummary{locales.ConvToolGrep(), detail, icon.Search}
	case "fetch":
		return toolSummary{locales.ConvToolFetch(), str("url"), icon.Globe}
	case "skill":
		return toolSummary{locales.ConvToolSkill(), str("name"), icon.Sparkles}
	case "memory":
		return toolSummary{locales.ConvToolMemory(), trimSpace(str("action") + " " + str("name")), icon.Brain}
	case "task":
		return toolSummary{locales.ConvToolTask(), firstLine(str("prompt")), icon.Fork}
	case "ask":
		return toolSummary{locales.ConvToolAsk(), firstLine(str("question")), icon.Help}
	case "plan":
		return toolSummary{locales.ConvToolPlan(), firstLine(str("plan")), icon.ListCollapse}
	case "todo":
		return toolSummary{locales.ConvToolTodo(), "", icon.Check}
	}
	detail := strings.ReplaceAll(trimSpace(string(call.Args)), "\n", " ")
	return toolSummary{call.Name, detail, icon.Component}
}

// lastLine is the streaming summary of a thought: the latest non-empty line.
func lastLine(s string) string {
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := trimSpace(lines[i]); line != "" {
			return line
		}
	}
	return ""
}

// pendingInteractions draws interaction cards above the composer, where their
// buttons are ordinary controls rather than list rows.
func (m *Model) pendingInteractions(c *ui.Context) {
	if len(m.Projection.Pending) == 0 {
		return
	}
	t := theme.T(c)
	m.strip(c, func() {
		ui.Column(c).FillWidth().Gap(t.Space.Px6).Children(func() {
			for i := range m.Projection.Pending {
				InteractionCard(c, m.Projection.Pending[i], m.OnRespond, m.Drafts)
			}
		})
	})
}

// InteractionCard renders an approval, a question, a plan review or an MCP
// elicitation. It is exported so a card can be tested on its own.
func InteractionCard(c *ui.Context, in core.Interaction, onRespond func(core.InteractionID, core.Response), drafts *InteractionDrafts) {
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
		if in.Expired {
			comp.Text(c, comp.TextProps{
				Text: locales.ConvInteractionExpired(), Style: t.Text.Caption, Color: t.Color.Warning.Fg,
			})
		}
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
		case core.InteractionElicitation:
			elicitationCard(c, in, onRespond, drafts)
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
		ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Wrap().Children(func() {
			deny := comp.Button(c, comp.ButtonProps{Label: locales.ConvRejectAll(), Variant: comp.Secondary, Size: comp.SizeSM})
			if deny.Clicked() && onRespond != nil {
				onRespond(in.ID, approvalResponse(req, false, false, false))
			}
			stop := comp.Button(c, comp.ButtonProps{Label: locales.ConvDenyStop(), Variant: comp.Ghost, Size: comp.SizeSM})
			if stop.Clicked() && onRespond != nil {
				onRespond(in.ID, approvalResponse(req, false, false, true))
			}
			always := comp.Button(c, comp.ButtonProps{Label: locales.ConvAlwaysAllow(), Variant: comp.Secondary, Size: comp.SizeSM})
			if always.Clicked() && onRespond != nil {
				onRespond(in.ID, approvalResponse(req, true, true, false))
			}
			allow := comp.Button(c, comp.ButtonProps{Label: locales.ConvAllowAll(), Variant: comp.Primary, Size: comp.SizeSM})
			if allow.Clicked() && onRespond != nil {
				onRespond(in.ID, approvalResponse(req, true, false, false))
			}
		})
	})
}

func approvalResponse(req core.ApprovalRequest, allow, remember, stop bool) core.Response {
	resp := core.ApprovalResponse{StopAfter: stop}
	for _, item := range req.Items {
		resp.Decisions = append(resp.Decisions, core.ApprovalDecision{
			Call: item.Call, Allow: allow, Remember: remember,
		})
	}
	raw, err := json.Marshal(resp)
	if err != nil {
		return core.Response{Answered: false}
	}
	return core.Response{Answered: true, Data: raw}
}

// displayKind reads the root kind of a uischema document without importing the
// SDK into the view: the renderer slot keys on it.
func displayKind(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var doc struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return ""
	}
	return doc.Kind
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
