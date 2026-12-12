// Package view renders a conversation: the timeline, tool cards, interaction
// cards and the composer. It is a pure function of a Model that the app updates
// from session projections; no IO or actor calls from inside the frame, only
// callbacks the app wires to the conversation module and the broker.
package view

import (
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/agent/core"
	"veylo/internal/agent/session"
	"veylo/internal/contract"
	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/token"
)

// ZCode timeline metrics. The turn stack is ZCode's own: a 56 DIP top gap
// above each turn, 20 DIP between the flow items of a turn, 16 DIP between the
// work items inside a turn (a 4 DIP gap plus 12 DIP of row padding), a 12 DIP
// gap above the running indicator, and 24 DIP gutters in a 1152 DIP column.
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
	// TurnTopGap is ZCode's pt-14 above a turn's first row: the user bubble.
	TurnTopGap float32 = 56
	// FlowGap is ZCode's gap-5 between the flow items of a turn: the user
	// bubble, the work block, the answer and the running indicator.
	FlowGap float32 = 20
	// WorkGap is the distance between two work rows (a tool or a thought).
	WorkGap float32 = 16
	// GroupGap is ZCode's gap-2 inside an expanded summary group.
	GroupGap float32 = 8
	// LoadingGap is the gap above the running indicator: gap-5 less the
	// indicator slot's -mt-2.
	LoadingGap float32 = 12
	// TextGap separates two paragraphs of one answer, as ZCode's prose does.
	TextGap float32 = 16
	// FoldGap is ZCode's pt-5 between the work status line and the work rows.
	FoldGap float32 = 20
	// UserBubbleWidth is ZCode's max-w-xl user bubble.
	UserBubbleWidth float32 = 576
	// FoldHeight caps an expanded reasoning or tool result, as ZCode's
	// max-h-60 does. The content scrolls inside it.
	FoldHeight float32 = 240
	// GroupFoldHeight caps an expanded summary group, as ZCode's
	// max-h-[calc(16lh+30*4px)] does at its 21 DIP line height.
	GroupFoldHeight float32 = 456
	// RowLineHeight is ZCode's 14px text at the inherited 1.5 line height.
	RowLineHeight float32 = 1.5
	// DockGap is the transparent gap between the transcript's last row and the
	// floating composer: enough air that a reply does not run into the input.
	DockGap float32 = 48
	// DockHeightFallback is the idle dock height used until the first layout
	// measures the real one.
	DockHeightFallback float32 = 133
	// ReplyActionSize is the square reply-action button under a turn's answer.
	ReplyActionSize float32 = 28
	// ReplyActionGap is the room between two reply-action buttons.
	ReplyActionGap float32 = 2
	// ReplyActionTopGap is the room between the answer and its action row.
	ReplyActionTopGap float32 = 4
)

// ReplyCopiedHold is how long the check mark stays in place of the copy icon.
const ReplyCopiedHold = 1200 * time.Millisecond

type ModelOption struct {
	ID     string
	Name   string
	Detail string
	Active bool
	// Efforts are the reasoning levels the model accepts, in increasing order.
	Efforts []string
}

// PaletteSkill is one skill row in the composer's + palette.
type PaletteSkill struct {
	Name        string
	Description string
}

// Model is the view state of one conversation or of the empty new-chat page.
//
// The fields the view binds to are signals owned by the caller: the app sets
// them as projections and session state change, and the widgets follow them.
// Plain fields are read once, as the view is made, and change only when the
// app remounts the view or bumps ChatRev.
type Model struct {
	Title      *ui.Signal[string]
	Thread     contract.ThreadID
	Projection *ui.Signal[session.Projection]
	Live       *ui.Signal[*session.LiveState]
	Busy       *ui.Signal[bool]
	Draft      *ui.Signal[string]
	// Scroll is the timeline's scroll/anchor state. It outlives the list that
	// a streaming update makes anew, so the transcript keeps its place.
	Scroll *ui.ScrollState
	// committedText and committedReasoning cache what this turn already
	// committed, so the live row can leave it out (see liveText).
	committedText      committedCache
	committedReasoning committedCache
	// splits caches the Markdown split of each committed text part. The
	// transcript is append-only, so a streaming frame reuses the split
	// instead of scanning the whole conversation again.
	splits map[string]mdSplit
	// Expanded keeps each reasoning or tool fold open by block key; the
	// signals are what ui.CollapsibleBase writes.
	Expanded map[string]*ui.Signal[bool]
	// Now is how many seconds the running turn has run. A frame loop sets it
	// while a turn runs, so the indicator counts up without remaking the
	// transcript every frame.
	Now *ui.Signal[int64]
	// runStart is when the running turn began, found from its user message the
	// first frame the clock runs; runSeen is how many messages that scan saw,
	// so a new message is noticed without scanning every frame.
	runStart time.Time
	runSeen  int
	// Choosable keeps the user's choice for the folds ZCode opens or closes
	// by itself: a turn's work history and a summary group. Zero is unset, so
	// the default still follows the turn's state; the app never writes them.
	Choosable map[string]*ui.Signal[int8]
	// groupItems holds the rows inside an expanded summary group, keyed by the
	// group row's key. blocks builds it; the row reads it.
	groupItems map[string][]block
	// rowTurns is the turn each timeline row belongs to, in row order; the
	// turn navigator reads it to find the row a question starts at.
	rowTurns []string
	// NavHover is the rail entry under the pointer, -1 for none, and NavWidth
	// the transcript's measured width, which decides whether the rail shows.
	NavHover *ui.Signal[int]
	NavWidth *ui.Signal[float32]
	// DockHeight is the last measured height of the floating composer dock,
	// in DIPs. A watch on the dock's size sets it, so the transcript reserves
	// exactly that much room below it.
	DockHeight *ui.Signal[float32]
	// ComposerFocused is the composer editor's focus state; the shell
	// publishes it as the composer.focused context key.
	ComposerFocused *ui.Signal[bool]
	// ModelName labels the assistant's side-chat lines; ModelBand is the active
	// model's reasoning level and Mode the composer's permission posture.
	ModelName *ui.Signal[string]
	ModelBand *ui.Signal[string]
	Mode      *ui.Signal[contract.Mode]
	// ModeMenuOpen is the caller-owned posture menu state and OnModeSelect
	// switches the posture.
	ModeMenuOpen *ui.Signal[bool]
	OnModeSelect func(mode contract.Mode)
	// Models populates the picker; ActiveModelID marks the current one and
	// ModelMenuOpen is the caller-owned menu state.
	Models        *ui.Signal[[]ModelOption]
	ActiveModelID *ui.Signal[string]
	ModelMenuOpen *ui.Signal[bool]
	OnModelSelect func(id string)
	// ModelPane is the selector's page: "list" shows the model choices, the
	// rest the active model's effort rail. ModelEffortIdx is the rail's
	// position among the active model's efforts, and OnModelEffort stores the
	// level the user picked.
	ModelPane      *ui.Signal[string]
	ModelEffortIdx *ui.Signal[float64]
	OnModelEffort  func(effort string)
	// Workspace and Branch feed the shelf under the composer; OnWorkspace
	// opens the project picker.
	Workspace   *ui.Signal[string]
	Branch      *ui.Signal[string]
	OnWorkspace func()
	Error       *ui.Signal[string]
	// AddMenuOpen is the + palette's state, and Skills feeds its 技能 group.
	// OnAttachment, from the composer, is the palette's 添加文件 action.
	AddMenuOpen *ui.Signal[bool]
	Skills      func() []PaletteSkill
	// DockOpen and OnToggleDock feed the shell's window-level dock toggle,
	// which stays pinned to the window's top-right corner.
	DockOpen     *ui.Signal[bool]
	OnToggleDock func()
	// Pinned is the thread's pin flag and OnPin toggles it; OnRename,
	// OnExport and OnDelete are the title menu's remaining actions. A nil
	// callback hides its row, so the menu only offers what the app can do.
	Pinned        *ui.Signal[bool]
	OnPin         func(pinned bool)
	OnRename      func()
	OnExport      func()
	OnDelete      func()
	TitleMenuOpen *ui.Signal[bool]
	// ShowTrace exposes the conversation's second view, the trajectory
	// ledger, and draws the switch beside the title. ViewMode is "chat" or
	// "trace"; OnViewMode records the choice, and TraceView builds the ledger
	// with the bottom clearance the floating composer needs.
	ShowTrace  bool
	ViewMode   *ui.Signal[string]
	OnViewMode func(mode string)
	TraceView  func(bottomPad float32) ui.Element
	// Notice reports a non-fatal compatibility issue, such as a tool the
	// current model cannot express.
	Notice *ui.Signal[string]
	Empty  *ui.Signal[string]
	// Interrupted marks a turn the previous process left unfinished. The
	// banner offers Continue, which starts a new turn that asks the model to
	// check the workspace first.
	Interrupted *ui.Signal[bool]
	OnContinue  func()

	// ChatRev is bumped by the app on a structural chat update (a new
	// projection, a title, busy state, a banner): the header and the timeline
	// remount and read the plain fields again. Streaming text arrives through
	// Projection, Busy and Live instead, so it rebuilds only the timeline.
	ChatRev *ui.Signal[uint64]
	// ComposerRev is bumped by the app when the composer's structure changes,
	// such as new model choices or toolbar contributions. The editor and its
	// focus survive it.
	ComposerRev *ui.Signal[uint64]

	OnSend    func(text string)
	OnStop    func()
	OnRespond func(id core.InteractionID, resp core.Response)
	OnLink    func(url string)
	// OnCopyText writes a turn's answer to the clipboard; the app owns the
	// clipboard. Copied names the turn that was copied last, so its button
	// shows the check mark until the frame loop clears it. OnForkReply forks
	// from a turn, which the app does not offer yet; nil leaves the button
	// disabled.
	OnCopyText  func(text string)
	Copied      *ui.Signal[string]
	OnForkReply func(turn string)
	// Drafts keeps typed elicitation answers across frames.
	Drafts *InteractionDrafts
	// Slot renders contributions of a slot owned by this view: header actions,
	// message actions and per-tool renderers. Nil hides the region.
	Slot func(id contract.SlotID, values map[string]string) []ui.Element
	// Toolbar renders the composer toolbar contributions (the model picker and
	// whatever else a module adds). Nil falls back to the built-in picker.
	Toolbar func() []ui.Element
	// Slash returns slash-command suggestions for a prefix, and Mentions the @
	// candidates for a query. Both are fed by data-slot providers the app
	// aggregates off the UI thread.
	Slash    func(prefix string) []contract.SlashCommand
	Mentions func(query string) []contract.Mention
	// OnAttachment opens the attachment menu; it returns what to insert.
	OnAttachment func() (contract.Attachment, bool)
}

// NewModel returns a conversation model with every signal the view binds to
// made, so a caller can copy it into place and set the state it knows.
func NewModel() Model {
	return Model{
		Title:           ui.NewSignal(""),
		Projection:      ui.NewSignalFunc(session.Projection{}, nil),
		Live:            ui.NewSignal[*session.LiveState](nil),
		Busy:            ui.NewSignal(false),
		Draft:           ui.NewSignal(""),
		Scroll:          ui.NewScrollState(),
		Expanded:        map[string]*ui.Signal[bool]{},
		Now:             ui.NewSignal[int64](0),
		Choosable:       map[string]*ui.Signal[int8]{},
		groupItems:      map[string][]block{},
		NavHover:        ui.NewSignal(-1),
		NavWidth:        ui.NewSignal[float32](0),
		DockHeight:      ui.NewSignal[float32](0),
		ComposerFocused: ui.NewSignal(false),
		ModelName:       ui.NewSignal(""),
		ModelBand:       ui.NewSignal(""),
		Mode:            ui.NewSignal[contract.Mode](""),
		ModeMenuOpen:    ui.NewSignal(false),
		Models:          ui.NewSignalFunc([]ModelOption(nil), nil),
		ActiveModelID:   ui.NewSignal(""),
		ModelMenuOpen:   ui.NewSignal(false),
		ModelPane:       ui.NewSignal("band"),
		ModelEffortIdx:  ui.NewSignal[float64](0),
		Workspace:       ui.NewSignal(""),
		Branch:          ui.NewSignal(""),
		Error:           ui.NewSignal(""),
		AddMenuOpen:     ui.NewSignal(false),
		DockOpen:        ui.NewSignal(false),
		Pinned:          ui.NewSignal(false),
		TitleMenuOpen:   ui.NewSignal(false),
		ViewMode:        ui.NewSignal("chat"),
		Notice:          ui.NewSignal(""),
		Empty:           ui.NewSignal(""),
		Interrupted:     ui.NewSignal(false),
		ChatRev:         ui.NewSignal[uint64](0),
		ComposerRev:     ui.NewSignal[uint64](0),
		Copied:          ui.NewSignal(""),
		Drafts:          NewInteractionDrafts(),
	}
}

// Home renders the new-chat page: the composer, its project shelf and any
// blocking notice. The composer is the page; there is no heading.
func (m *Model) Home() {
	t := theme.T()
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(DraftWidth+48), style.Padding(0, t.Space.Px24), style.Gap(10)).Children(func() {
			m.banners()
			// The home composer carries the project shelf directly under it, so
			// the two are one stack here rather than a card and a block; the
			// shelf's own negative margin then tucks it under the card, with no
			// gap between them.
			ui.Column().Style(style.Width(style.Fill)).Children(func() {
				m.composerCard(true)
				m.shelf()
			})
		})
	})
}

// banners shows the fatal and the non-fatal line above the composer, made
// anew as either text changes.
func (m *Model) banners() {
	ui.Dynamic(func() {
		if text := m.Error.Get(); text != "" {
			pattern.Banner(pattern.BannerProps{Title: locales.ConvCannotStart(), Text: text, Tone: comp.RoleDanger})
		}
		if text := m.Notice.Get(); text != "" {
			pattern.Banner(pattern.BannerProps{Title: locales.ConvToolsUnavailable(), Text: text, Tone: comp.RoleInfo})
		}
	})
}

// Conversation renders an open conversation inside the card's own ground. The
// composer is a floating dock over the transcript: the transcript fills the
// card and scrolls behind it, and its content padding keeps the last message
// above the dock at the end. There is no reserved band between the two.
func (m *Model) Conversation() {
	ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			m.header()
			// The view switch is tracked here rather than read in the body: a
			// signal read outside a binding is what the retained model forbids.
			ui.DynamicOn(func() string {
				if !m.ShowTrace || m.ViewMode == nil || m.TraceView == nil {
					return "chat"
				}
				return m.ViewMode.Get()
			}, func(mode string) {
				trace := mode == "trace"
				if !trace {
					m.chrome()
					m.pendingInteractions()
				}
				ui.Box().Style(style.Grow(1), style.Width(style.Fill)).Children(func() {
					if trace {
						// The dock height is measured after the first layout, so
						// bind it instead of reading it in the body.
						ui.DynamicOn(func() float32 { return m.dockHeight() }, func(h float32) {
							m.TraceView(h + DockGap)
						})
						return
					}
					// The transcript remounts only when it switches between the
					// empty page and the timeline, or on a structural chat change.
					// Streaming text does not remake it: the list's items are a
					// memo, so a token diffs rows and the live row follows its
					// source in place. Remaking the list per token is what made
					// output stutter as the transcript grew.
					ui.DynamicOn(func() timelineKey {
						return timelineKey{
							Rev:   m.ChatRev.Get(),
							Empty: m.Empty.Get() != "" && len(m.Projection.Get().Messages) == 0 && !m.Busy.Get(),
						}
					}, func(k timelineKey) {
						if k.Empty {
							ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.PaddingBottom(func() float32 { return m.dockHeight() + DockGap })).Children(func() {
								pattern.EmptyState(pattern.EmptyStateProps{
									Icon: icon.Message, Title: m.Empty.Peek(),
									Description: locales.ConvTypeToStart(),
								})
							})
							return
						}
						m.timeline()
					})
				})
			})
		})
		m.dock()
	})
}

// chrome shows the interrupted-turn and compatibility banners above the
// transcript, made anew as their state changes.
func (m *Model) chrome() {
	ui.Dynamic(func() {
		if m.Interrupted.Get() && !m.Busy.Get() {
			m.strip(func() {
				pattern.Banner(pattern.BannerProps{
					Title: locales.ConvInterruptedTitle(), Text: locales.ConvInterruptedBody(),
					Tone: comp.RoleWarning,
					Action: func() {
						btn := comp.Button(comp.ButtonProps{
							Label: locales.ConvContinue(), Variant: comp.Primary, Size: comp.SizeSM,
						})
						btn.OnClick(func() {
							if m.OnContinue != nil {
								m.OnContinue()
							}
						})
					},
				})
			})
		}
		if text := m.Notice.Get(); text != "" {
			m.strip(func() {
				pattern.Banner(pattern.BannerProps{Title: locales.ConvToolsUnavailable(), Text: text, Tone: comp.RoleInfo})
			})
		}
	})
}

// dock floats the error banner and the composer at the bottom of the card.
// Its height is measured by a watch on its size and used as the transcript's
// bottom content padding, so the last message can scroll clear of it while the
// transcript itself continues behind the floating card.
func (m *Model) dock() {
	t := theme.T()
	dock := ui.Column().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Width(style.Fill))
	dock.Children(func() {
		ui.Dynamic(func() {
			text := m.Error.Get()
			if text == "" {
				return
			}
			m.strip(func() {
				pattern.Banner(pattern.BannerProps{Title: locales.ConvCannotContinue(), Text: text, Tone: comp.RoleDanger})
			})
		})
		// The card floats with a 16 DIP bottom gutter; mask that strip so the
		// transcript cannot peek out under the composer.
		ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(t.Space.Px16), style.Background(t.Color.Bg.Canvas))
		m.composer(false)
	})
	if m.DockHeight != nil {
		height := dock.Size()
		ui.Watch(func() float32 { return height.Get().Height }, func(h, _ float32) {
			if h > 0 {
				m.DockHeight.Set(h)
			}
		})
	}
}

// dockHeight is the measured dock, or the idle estimate before the first
// layout has run.
func (m *Model) dockHeight() float32 {
	if m.DockHeight != nil {
		if h := m.DockHeight.Get(); h > 0 {
			return h
		}
	}
	return DockHeightFallback
}

// strip centers a full-width piece of chrome, such as a banner, on the same
// reading column as the transcript.
func (m *Model) strip(fn func()) {
	t := theme.T()
	ui.Row().Style(style.Width(style.Fill), style.Padding(t.Space.Px8, 0)).Children(func() {
		ui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(ContentWidth), style.Margin(0, style.AutoMargin), style.Padding(0, t.Space.Px24)).Children(fn)
	})
}

// header is the thread title bar: one 40 DIP strip on the card's own ground,
// with the icon, title and actions menu at the start and the auxiliary-panel
// toggle at the end. It keeps the card's own gutter rather than the reading
// column, so the title and panel control stay at the card's edges.
func (m *Model) header() {
	t := theme.T()
	row := ui.Row().Style(style.Height(HeaderHeight), style.Width(style.Fill), style.Padding(0, t.Space.Px20), style.Gap(t.Space.Px6), style.Align(style.Center))
	row.Children(func() {
		m.titleCluster()
		m.viewSwitch()
		ui.Spacer()
		if m.Slot != nil {
			for _, action := range m.Slot(contract.SlotThreadHeaderAction, nil) {
				_ = action
			}
		}
	})
}

// viewSwitch is the segmented 对话 / 轨迹 control just after the title.
// It is this app's own treatment, not the reference's underlined tabs: a
// sunken track with a raised active pill, so the two views read as one control.
func (m *Model) viewSwitch() {
	if !m.ShowTrace || m.ViewMode == nil {
		return
	}
	t := theme.T()
	track := ui.Row().Style(
		style.Height(26), style.MarginLeft(10), style.Padding(2), style.Gap(2), style.Radius(8), style.Align(style.Center),
		style.Background(t.Color.Bg.Sunken),
		style.BorderWidth(t.Border.Hairline), style.BorderColor(t.Color.Border.Subtle),
	)
	track.Children(func() {
		ui.Dynamic(func() {
			active := m.ViewMode.Get()
			for _, option := range []struct{ id, label string }{
				{"chat", locales.ConvViewChat()},
				{"trace", locales.ConvViewTrace()},
			} {
				on := active == option.id
				color := t.Color.Fg.Muted
				if on {
					color = t.Color.Fg.Default
				}
				btn := ui.ButtonBase().Style(
					style.Height(20), style.Padding(0, 10), style.Radius(6), style.Align(style.Center), style.Justify(style.Center),
					style.TextColor(color),
					style.When(on,
						style.Background(t.Color.Bg.Raised),
						style.BorderWidth(t.Border.Hairline), style.BorderColor(t.Color.Border.Default),
					),
					style.When(!on, style.Hover(style.Background(t.Color.State.Hover), style.TextColor(t.Color.Fg.Default))),
				).Label(option.label)
				id := option.id
				btn.OnClick(func() {
					if m.ViewMode.Peek() == id {
						return
					}
					m.ViewMode.Set(id)
					if m.OnViewMode != nil {
						m.OnViewMode(id)
					}
				})
				btn.Children(func() {
					ui.Text(option.label).Style(
						style.FontSize(12), style.FontWeight(500), style.LineHeight(1.5), style.TextColor(color),
					)
				})
			}
		})
	})
}

// titleCluster is the card's leading segment: the conversation glyph, the
// title as a 28 DIP label button that starts a rename, and the actions chevron.
// The title caps at 55% of the bar, so a long name never pushes the trailing
// controls off the card.
func (m *Model) titleCluster() {
	t := theme.T()
	cluster := ui.Row().Style(style.Height(HeaderControl), style.Gap(t.Space.Px2), style.Align(style.Center))
	cluster.Children(func() {
		comp.Icon(comp.IconProps{Name: icon.LaptopMinimal, Size: t.Size.IconMD, Color: t.Color.Fg.Muted})
		label := ui.ButtonBase().Style(
			style.Height(HeaderLabel), style.Radius(t.Space.Px6), style.Padding(0, t.Space.Px6), style.Align(style.Center),
			style.Hover(style.Background(t.Color.State.Hover)),
		).Label(m.Title)
		label.Children(func() {
			ui.Text(m.Title).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(t.Color.Fg.Default), style.MaxLines(1))
		})
		if m.OnRename != nil {
			label.OnClick(m.OnRename)
		}
		if m.TitleMenuOpen == nil {
			return
		}
		trigger := comp.IconButton(comp.IconButtonProps{
			Icon: icon.Chevron, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: locales.ConvThreadActions(),
		})
		open := m.TitleMenuOpen
		trigger.OnClick(func() { open.Set(!open.Peek()) })
		ui.PopoverBase(trigger, open, func(panel ui.Element) {
			panel = comp.MenuPanel(panel, 200)
			panel.Children(func() {
				m.titleMenuRow(icon.Pin, locales.ConvPinThread(), func() {
					onPin := m.OnPin
					pinned := m.Pinned
					if onPin != nil {
						onPin(!pinned.Peek())
					}
				})
				m.titleMenuRow(icon.Pencil, locales.ConvRename(), m.OnRename)
				m.titleMenuRow(icon.Archive, locales.ConvExportThread(), m.OnExport)
				m.titleMenuRow(icon.Trash, locales.ConvDeleteThread(), m.OnDelete)
			})
		})
	})
}

// titleMenuRow is one row of the title menu; a nil action drops the row.
func (m *Model) titleMenuRow(name icon.Name, label string, action func()) {
	if action == nil {
		return
	}
	t := theme.T()
	row := ui.ButtonBase().Label(label)
	comp.MenuRow(row, comp.MenuRowProps{
		OnClick: func() {
			if m.TitleMenuOpen != nil {
				m.TitleMenuOpen.Set(false)
			}
			action()
		},
		Build: func() {
			comp.Icon(comp.IconProps{Name: name, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
			comp.Text(comp.TextProps{Text: label, Style: t.Text.Body, Color: t.Color.Fg.Default}).Style(style.Grow(1))
		},
	})
}

// composer draws the input card. ZCode's composer dock is slightly wider than
// the transcript's text column, so the shell keeps an 8 DIP gutter while the
// turns keep 24. The dock itself provides the gap above it.
func (m *Model) composer(large bool) {
	t := theme.T()
	ui.Row().Style(style.Width(style.Fill), style.Padding(0, t.Space.Px8, t.Space.Px16)).Children(func() {
		ui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(ContentWidth), style.Margin(0, style.AutoMargin)).Children(func() {
			m.composerCard(large)
		})
	})
}

func (m *Model) composerCard(large bool) {
	t := theme.T()
	ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space.Px8)).Children(func() {
		m.suggestions()
		card := comp.PromptInput(comp.PromptInputProps{
			Value: m.Draft, Placeholder: locales.ConvComposerPlaceholder(),
			A11yName: locales.ConvComposerLabel(), MinHeight: 65,
			Focused: m.ComposerFocused, Key: "conv.composer",
			OnKey: func(k ui.TextKey) bool { return m.composerKey(k, large) },
			Toolbar: func() {
				// The + opens the composer palette and keeps its pressed face
				// while the card is open.
				if m.AddMenuOpen != nil {
					ui.Dynamic(func() {
						open := m.AddMenuOpen.Get()
						plus := comp.PromptRoundButton(comp.PromptRoundButtonProps{
							Icon: icon.Plus, A11yName: locales.ConvPaletteAdd(),
							OnClick: func() { m.AddMenuOpen.Set(!open) },
						})
						if open {
							plus = plus.Style(style.Background(t.Color.Bg.InputHover))
						}
					})
				}
				m.modePicker()
				ui.Spacer()
				// The toolbar's structure changes with the app's contributions;
				// ComposerRev remakes it without touching the editor above.
				ui.Dynamic(func() {
					if m.ComposerRev != nil {
						m.ComposerRev.Get()
					}
					if m.Toolbar != nil {
						if items := m.Toolbar(); len(items) > 0 {
							for _, el := range items {
								_ = el
							}
							return
						}
					}
					m.modelPicker()
				})
				// The action slot is one control: submit while the thread is idle,
				// and stop while a turn runs, as the reference's composer does.
				ui.Dynamic(func() {
					if m.Busy.Get() && m.OnStop != nil {
						comp.PromptStop(comp.PromptStopProps{
							A11yName: locales.ConvStop(), OnClick: m.OnStop,
						})
						return
					}
					// The home composer needs a project before it can send; an open
					// thread already has one. Both bind, so the button follows the
					// draft as it is typed.
					send := comp.PromptSend(comp.PromptSendProps{
						Disabled: false, A11yName: locales.ConvSend(),
						OnClick: func() { m.send() },
					})
					send.Disabled(func() bool {
						return trimSpace(m.Draft.Get()) == "" || (large && m.Workspace.Get() == "")
					})
				})
			},
		})
		m.composerPalette(card)
	})
}

// promptPaletteText is a palette row's label size, one step below body text.
const promptPaletteText float32 = 13

// paletteMaxHeight is the tallest the + palette grows before it scrolls.
const paletteMaxHeight float32 = 290

// composerPalette is the + card: add file, the approval postures, and the
// enabled skills. It opens above the composer card and matches its width, as
// the reference palette does.
func (m *Model) composerPalette(anchor ui.Element) {
	if m.AddMenuOpen == nil {
		return
	}
	t := theme.T()
	ui.PopoverBase(anchor, m.AddMenuOpen, func(panel ui.Element) {
		panel.Style(
			style.Radius(t.Space.Px12), style.Background(t.Color.Menu.Surface),
			style.BorderWidth(t.Border.Hairline), style.BorderColor(t.Color.Menu.Border),
			style.Overflow(style.Clip),
		)
		panel.Children(func() {
			ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(paletteMaxHeight)).
				ScrollbarAxes(false, false).Children(func() {
				row := func(iconName icon.Name, label, detail, hint string, alert, chosen bool, onClick func()) {
					ink := t.Color.Fg.Default
					if alert {
						ink = t.Color.Alert
					}
					r := ui.ButtonBase().Style(
						style.Height(t.Size.ControlSM), style.Width(style.Fill), style.Radius(t.Radius.Control),
						style.Padding(0, t.Space.Px8), style.Gap(t.Space.Px8), style.Align(style.Center),
						style.Hover(style.Background(t.Color.Menu.Hover)),
						style.FocusVisible(style.Background(t.Color.Menu.Hover)),
					).Label(label)
					r.Children(func() {
						comp.Icon(comp.IconProps{Name: iconName, Size: t.Size.IconMD, Color: t.Color.Fg.Muted})
						ui.Text(label).Style(style.FontSize(promptPaletteText), style.TextColor(ink), style.SingleLine(true))
						if detail != "" {
							ui.Text(detail).Style(
								style.FontSize(t.Text.Micro.Size), style.LineHeight(t.Text.Micro.LineHeight),
								style.TextColor(t.Color.Fg.Subtle), style.Grow(1), style.SingleLine(true),
							)
						} else {
							ui.Spacer()
						}
						if hint != "" {
							ui.Text(hint).Style(style.FontSize(t.Text.Micro.Size), style.TextColor(t.Color.Fg.Subtle), style.SingleLine(true))
						}
						if chosen {
							comp.Icon(comp.IconProps{Name: icon.Check, Size: t.Size.IconSM, Color: t.Color.Fg.Default})
						}
					})
					r.OnClick(onClick)
				}
				closed := func(fn func()) func() {
					return func() {
						m.AddMenuOpen.Set(false)
						fn()
					}
				}
				group := func(heading string, build func()) {
					ui.Column().Style(style.Padding(t.Space.Px4)).Children(func() {
						ui.Text(heading).Style(
							style.FontSize(t.Text.Micro.Size), style.LineHeight(t.Text.Micro.LineHeight),
							style.TextColor(t.Color.Fg.Subtle), style.Padding(t.Space.Px2, t.Space.Px8, t.Space.Px4, t.Space.Px8),
						)
						build()
					})
				}
				group(locales.ConvPaletteAdd(), func() {
					hint := "Ctrl+U"
					if m.OnAttachment == nil {
						hint = ""
					}
					row(icon.Paperclip, locales.ConvAddFile(), "", hint, false, false, closed(func() {
						if m.OnAttachment != nil {
							if a, ok := m.OnAttachment(); ok {
								m.insert(a.TextOrPath())
							}
						}
					}))
				})
				ui.Row().Style(style.Height(t.Border.Hairline), style.Background(t.Color.Menu.Line))
				group(locales.ConvPaletteModes(), func() {
					for _, option := range modeOptions() {
						opt := option
						row(opt.Icon, opt.Label, opt.Detail, "", opt.Alert, opt.Mode == m.Mode.Peek(), closed(func() {
							if m.OnModeSelect != nil {
								m.OnModeSelect(opt.Mode)
							}
						}))
					}
				})
				if m.Skills != nil {
					if skills := m.Skills(); len(skills) > 0 {
						ui.Row().Style(style.Height(t.Border.Hairline), style.Background(t.Color.Menu.Line))
						group(locales.ConvPaletteSkills(), func() {
							for _, skill := range skills {
								sk := skill
								row(icon.Package, sk.Name, sk.Description, "", false, false, closed(func() {
									m.insert("Use the skill " + sk.Name + " for this task. ")
								}))
							}
						})
					}
				}
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: style.Start, Offset: 8, MatchWidth: true})
}

// maxSuggestions caps the popup list; more candidates would push the composer
// too far up the card.
const maxSuggestions = 8

// suggestion is one candidate of the composer's slash-command or @-mention
// popup, with the action that puts it in the draft.
type suggestion struct {
	Icon   icon.Name
	Label  string
	Detail string
	Apply  func()
}

// suggestionList is what the composer offers for the draft, in draw order. The
// popup rows and the Enter key share it, so Enter takes the first row.
func (m *Model) suggestionList() []suggestion {
	draft := m.Draft.Peek()
	if prefix, ok := slashPrefix(draft); ok && m.Slash != nil {
		items := m.Slash(prefix)
		if len(items) > maxSuggestions {
			items = items[:maxSuggestions]
		}
		out := make([]suggestion, 0, len(items))
		for _, item := range items {
			insert := item.Insert
			if insert == "" {
				insert = "/" + item.Name + " "
			}
			action := item.Action
			out = append(out, suggestion{
				Icon: icon.Slash, Label: "/" + item.Name, Detail: item.Description,
				Apply: func() {
					if action != nil {
						m.replaceDraft("")
						action()
						return
					}
					m.replaceDraft(insert)
				},
			})
		}
		return out
	}
	if query, ok := mentionQuery(draft); ok && m.Mentions != nil {
		items := m.Mentions(query)
		if len(items) > maxSuggestions {
			items = items[:maxSuggestions]
		}
		out := make([]suggestion, 0, len(items))
		for _, item := range items {
			name := icon.File
			if item.Icon != "" {
				name = icon.Name(item.Icon)
			}
			insert := item.Detail
			if insert == "" {
				insert = item.Label
			}
			out = append(out, suggestion{
				Icon: name, Label: item.Label, Detail: insert,
				Apply: func() { m.replaceMention(insert) },
			})
		}
		return out
	}
	return nil
}

// suggestions renders slash-command or @-mention candidates above the input.
// Both are data slots: the list is what providers returned, and the owner (this
// view) owns the popup's appearance and click selection.
func (m *Model) suggestions() {
	if m.Slash == nil && m.Mentions == nil {
		return
	}
	ui.Dynamic(func() {
		m.Draft.Get()
		items := m.suggestionList()
		if len(items) == 0 {
			return
		}
		m.suggestionPanel(len(items), func(i int) (icon.Name, string, string, func()) {
			s := items[i]
			return s.Icon, s.Label, s.Detail, s.Apply
		})
	})
}

// suggestionPanel draws the candidate list in a card. Each row is a full-width
// button so the click target is the row, not just the label.
func (m *Model) suggestionPanel(n int, row func(int) (icon.Name, string, string, func())) {
	t := theme.T()
	box := ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space.Px4), style.Gap(t.Space.Px2), style.Radius(t.Radius.Card), style.BorderWidth(t.Border.Hairline), style.BorderColor(t.Color.Border.Subtle), style.Background(t.Color.Bg.Overlay), style.Shadow(style.BoxShadow{X: t.Elevation.Overlay.X, Y: t.Elevation.Overlay.Y, Blur: t.Elevation.Overlay.Blur, Spread: t.Elevation.Overlay.Spread, Color: t.Elevation.Overlay.Color}))
	box.Children(func() {
		for i := 0; i < n; i++ {
			iconName, label, detail, action := row(i)
			item := ui.ButtonBase().Style(
				style.Width(style.Fill), style.Height(32), style.Radius(t.Space.Px6),
				style.Padding(0, t.Space.Px8), style.Gap(t.Space.Px8), style.Align(style.Center),
				style.Hover(style.Background(t.Color.State.Hover)),
			).Label(label)
			item.Children(func() {
				comp.Icon(comp.IconProps{Name: iconName, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
				comp.Text(comp.TextProps{Text: label, Style: t.Text.Body, Color: t.Color.Fg.Default})
				if detail != "" {
					comp.Text(comp.TextProps{Text: detail, Style: t.Text.Caption, Color: t.Color.Fg.Subtle}).Style(style.Grow(1))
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
	m.Draft.Set(text)
}

// replaceMention swaps the @word being typed for the chosen reference, keeping
// the text before it.
func (m *Model) replaceMention(text string) {
	draft := m.Draft.Peek()
	i := strings.LastIndexByte(draft, '@')
	if i < 0 {
		m.Draft.Set(draft + "@" + text)
		return
	}
	m.Draft.Set(draft[:i] + "@" + text + " ")
}

func (m *Model) insert(text string) {
	if text == "" {
		return
	}
	draft := m.Draft.Peek()
	if draft != "" && !strings.HasSuffix(draft, " ") {
		draft += " "
	}
	m.Draft.Set(draft + text)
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
// menu: the 336 DIP card's rows carry the icon, the label and the one-line
// consequence.
func (m *Model) modePicker() {
	t := theme.T()
	ui.Dynamic(func() {
		opt := modeOf(m.Mode.Get())
		chip := comp.PromptModeChip(comp.PromptModeChipProps{
			Icon: opt.Icon, Label: opt.Label, Alert: opt.Alert,
			A11yName: locales.ConvApprovalMode(),
		})
		if m.ModeMenuOpen == nil || m.OnModeSelect == nil {
			return
		}
		open := m.ModeMenuOpen
		chip.OnClick(func() { open.Set(!open.Peek()) })
		ui.PopoverBase(chip, open, func(panel ui.Element) {
			panel = comp.MenuPanel(panel, 336)
			panel.Children(func() {
				for _, option := range modeOptions() {
					row := ui.ButtonBase().Style(
						style.MinHeight(t.Size.ControlSM), style.Width(style.Fill), style.Radius(t.Space.Px6),
						style.Padding(t.Space.Px4, t.Space.Px8), style.Gap(t.Space.Px6), style.Align(style.Center),
						style.Hover(style.Background(t.Color.Menu.Hover)),
						style.FocusVisible(style.Background(t.Color.Menu.Hover)),
					).Label(option.Label)
					row.Children(func() {
						// The alert posture inks its glyph and name orange; every
						// other row's glyph is the menu's quieter icon ink.
						glyph, name := t.Color.Menu.Icon, t.Color.Menu.Ink
						if option.Alert {
							glyph, name = t.Color.Alert, t.Color.Alert
						}
						comp.Icon(comp.IconProps{Name: option.Icon, Size: t.Size.IconMD, Color: glyph})
						ui.Column().Style(style.Grow(1), style.Gap(t.Space.Px2)).Children(func() {
							comp.Text(comp.TextProps{Text: option.Label, Style: t.Text.Body, Color: name})
							comp.Text(comp.TextProps{Text: option.Detail, Style: t.Text.Micro, Color: t.Color.Menu.Label})
						})
						if option.Mode == m.Mode.Peek() {
							comp.Icon(comp.IconProps{Name: icon.Check, Size: t.Size.IconMD, Color: t.Color.Menu.Icon})
						}
					})
					row.OnClick(func() {
						m.OnModeSelect(option.Mode)
						open.Set(false)
					})
				}
			})
		})
	})
}

// shelf is the project and branch strip tucked under the home composer. It
// sits one radius behind the card, so the card's rounded bottom edge stays
// visible above it.
func (m *Model) shelf() {
	ui.Dynamic(func() {
		workspace := m.Workspace.Get()
		if workspace == "" {
			return
		}
		t := theme.T()
		label := baseName(workspace)
		if label == "" {
			label = workspace
		}
		ui.Row().Style(style.Width(style.Fill), style.Background(t.Color.Bg.Shelf), style.Margin(-comp.PromptRadius, 0, 0, 0), style.ZIndex(-1), style.Padding(comp.PromptRadius+t.Space.Px4, 10, 4, 10), style.MinHeight(58), style.Gap(6), style.Align(style.Center), style.Radius(0, 0, comp.PromptRadius, comp.PromptRadius)).Children(func() {
			project := ui.ButtonBase().Style(
				style.Height(32), style.Radius(comp.PromptRadius), style.Padding(0, 10), style.Gap(6), style.Align(style.Center),
				style.Hover(style.Background(t.Color.State.Hover)),
			).Label(locales.ConvProject())
			project.Children(func() {
				comp.Icon(comp.IconProps{Name: icon.Folder, Size: t.Size.IconMD, Color: t.Color.Fg.Default})
				ui.Text(label).Style(style.FontSize(13), style.TextColor(t.Color.Fg.Default), style.SingleLine(true))
			})
			if m.OnWorkspace != nil {
				project.OnClick(m.OnWorkspace)
			}
			ui.Show(func() bool { return m.Branch.Get() != "" }, func() {
				item := ui.ButtonBase().Style(
					style.Height(32), style.Radius(comp.PromptRadius), style.Padding(0, 10), style.Gap(6), style.Align(style.Center),
					style.Hover(style.Background(t.Color.State.Hover)),
				).Label(locales.ConvBranch())
				item.Children(func() {
					comp.Icon(comp.IconProps{Name: icon.Git, Size: t.Size.IconMD, Color: t.Color.Fg.Default})
					ui.Text(func() string { return m.Branch.Get() }).Style(style.FontSize(13), style.TextColor(t.Color.Fg.Default), style.SingleLine(true))
				})
			})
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
	modelHeadRadius float32 = 10
)

// modelPicker is the composer's model selector: the effort rail for the active
// model with the model list behind its header. The chip shows the model and its
// level.
func (m *Model) modelPicker() {
	t := theme.T()
	if m.ModelMenuOpen == nil {
		return
	}
	ui.Dynamic(func() {
		models := m.Models.Get()
		if len(models) == 0 {
			comp.Text(comp.TextProps{Text: locales.ConvModelMissing(), Style: t.Text.Caption, Color: t.Color.Danger.Fg})
			return
		}
		active := models[0]
		for _, option := range models {
			if option.Active {
				active = option
			}
		}
		open := m.ModelMenuOpen
		chip := comp.PromptModelChip(comp.PromptModelChipProps{
			Name: active.Name, Band: m.ModelBand.Get(), A11yName: locales.ConvChooseModel(),
		})
		chip.OnClick(func() {
			// The card always opens on the rail.
			if !open.Peek() {
				m.ModelPane.Set("band")
			}
			open.Set(!open.Peek())
		})
		// The chip keeps the focus while the card opens, so Escape reaches this
		// before the popover's own close: from the list it goes back to the rail.
		chip.OnShortcut(0, ui.KeyEscape, func() {
			if m.backToEffort(active) {
				return
			}
			open.Set(false)
		})
		ui.PopoverBase(chip, open, func(panel ui.Element) {
			panel.Style(
				style.Width(modelPanelWidth), style.Padding(t.Space.Px4),
				style.Radius(t.Radius.Panel), style.Background(t.Color.Bg.Raised),
				style.BorderWidth(t.Border.Hairline), style.BorderColor(t.Color.Model.PanelEdge),
				// A 1 DIP seat and a wider lift: the reference's card sits one
				// layer above the toolbar, lighter than a menu.
				style.Shadow(
					style.BoxShadow{Y: 1, Blur: 2, Color: t.Color.Model.PanelSeat},
					style.BoxShadow{Y: 6, Blur: 16, Spread: -6, Color: t.Color.Model.PanelLift},
				),
			)
			// Changing pages replaces the focused control, so the keyboard focus
			// moves to the page that arrived; Escape keeps working on either.
			panel.Children(func() {
				ui.Dynamic(func() {
					pane := m.ModelPane.Get()
					if len(active.Efforts) == 0 {
						pane = "list"
					}
					// Only the pane the card shows is made: drawing both left
					// the effort rail above the model list, one page stacked on
					// the other.
					var target ui.Element
					if pane == "list" {
						target = m.modelList(active)
					} else {
						target = m.effortPane(active)
					}
					if target.Valid() {
						target.AutoFocus()
					}
				})
			})
		}, ui.Placement{Side: ui.SideTop, Align: style.End})
	})
}

// backToEffort moves the card from the model list back to the rail. It
// reports whether the key was handled; a model without levels has no rail.
func (m *Model) backToEffort(active ModelOption) bool {
	if m.ModelPane == nil || m.ModelPane.Peek() != "list" || len(active.Efforts) == 0 {
		return false
	}
	m.ModelPane.Set("band")
	return true
}

// effortPane is the card's first page: level and model name over the rail.
// Clicking the head opens the model list. It returns the pane, the page's
// focus target.
func (m *Model) effortPane(active ModelOption) ui.Element {
	t := theme.T()
	// The pane takes the focus the card gives on arrival. It is not a tab
	// stop, so Tab goes on into the head and the rail, and it paints no ring:
	// a pointer open must not leave a highlight on the head. Its own Escape
	// keeps working before the popover's close.
	pane := ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space.Px12), style.Padding(t.Space.Px8, t.Space.Px8, t.Space.Px12, t.Space.Px8)).
		Focusable().TabStop(false).FocusRing(false)
	pane.OnShortcut(0, ui.KeyEscape, func() {
		if !m.backToEffort(active) {
			m.ModelMenuOpen.Set(false)
		}
	})
	pane.Children(func() {
		// The head is two centred lines, sized by their text and centred in
		// the card: the hover covers the block, not the whole card width.
		head := ui.ButtonBase().Style(
			style.Padding(t.Space.Px4, t.Space.Px6), style.Radius(modelHeadRadius),
			style.Align(style.Center), style.Justify(style.Center), style.AlignSelf(style.Center),
			style.Hover(style.Background(t.Color.State.Hover)),
		).Label(active.Name)
		head.Children(func() {
			ui.Column().Style(style.Align(style.Center)).Children(func() {
				level := ui.Row().Style(style.Align(style.Center), style.Gap(t.Space.Px4))
				level.Children(func() {
					ui.Text(func() string { return m.ModelBand.Get() }).Style(
						style.FontSize(t.Text.ModelLevel.Size), style.LineHeight(t.Text.ModelLevel.LineHeight),
						style.FontWeight(t.Text.ModelLevel.Weight), style.TextColor(t.Color.Model.Level),
					)
					comp.Icon(comp.IconProps{Name: icon.ChevronRight, Size: 12, Color: t.Color.Model.Quiet})
				})
				comp.Text(comp.TextProps{
					Text: active.Name, Style: t.Text.ModelName, Color: t.Color.Model.Name, MaxLines: 1,
				})
			})
		})
		head.OnClick(func() {
			m.ModelPane.Set("list")
		})
		m.effortRail(active)
	})
	return pane
}

// effortRail is the discrete rail: the passed levels fill in the selector's
// blue, the levels sit as dots on the track, and a white thumb marks the
// current one.
func (m *Model) effortRail(active ModelOption) {
	t := theme.T()
	idx := m.ModelEffortIdx
	if idx == nil {
		idx = ui.NewSignal[float64](0)
	}
	last := len(active.Efforts) - 1
	rail := ui.SliderBase(idx, 0, float64(last), ui.SliderOptions{Step: 1}).
		Style(style.Height(modelThumbSize), style.Padding(0, modelThumbSize/2, 0, modelThumbSize/2)).
		Label(locales.ConvModelEffort()).Value(m.ModelBand)
	face := t.Color.Model.RailFace
	fill := t.Color.Model.Level
	dot := t.Color.Model.Dot
	passed := t.Color.Model.PassedDot
	thumb := t.Color.Model.Thumb
	edge := t.Color.Model.ThumbEdge
	// Draw paints without tracking signals: read Peek and repaint as the rail
	// moves.
	rail.Draw(func(p *ui.Painter, r ui.Rect) {
		cy := r.Y + r.H/2
		track := ui.Rect{
			X: r.X + modelThumbSize/2, Y: cy - modelRailHeight/2,
			W: r.W - modelThumbSize, H: modelRailHeight,
		}
		// The face runs the rail's full width; the fill starts at its left
		// edge and ends under the thumb, as the reference's background-size
		// does, so the first level has blue to its left.
		p.Fill(ui.Rect{X: r.X, Y: track.Y, W: r.W, H: track.H}, face, modelRailHeight/2)
		ratio := float32(0)
		if last > 0 {
			ratio = float32(idx.Peek()) / float32(last)
		}
		center := track.X + ratio*track.W
		if center > r.X {
			p.Fill(ui.Rect{X: r.X, Y: track.Y, W: center - r.X, H: track.H}, fill, track.H/2)
		}
		for i := range active.Efforts {
			at := float32(0)
			if last > 0 {
				at = float32(i) / float32(last)
			}
			x := track.X + at*track.W
			color := dot
			if float64(i) <= idx.Peek() {
				color = passed
			}
			p.Fill(ui.Rect{X: x - 2, Y: cy - 2, W: 4, H: 4}, color, 2)
		}
		thumbRect := ui.Rect{
			X: center - modelThumbSize/2, Y: cy - modelThumbSize/2,
			W: modelThumbSize, H: modelThumbSize,
		}
		p.Shadow(thumbRect, modelThumbSize/2, 0, 1, 3, 0, t.Color.Model.ThumbLift)
		p.Fill(thumbRect, thumb, modelThumbSize/2)
		p.Border(thumbRect, edge, t.Border.Hairline, modelThumbSize/2)
	})
	ui.Watch(func() float64 { return idx.Get() }, func(_, _ float64) { rail.Repaint() })
	rail.OnChange(func() {
		if m.OnModelEffort == nil {
			return
		}
		i := int(idx.Peek() + 0.5)
		if i < 0 {
			i = 0
		}
		if i > last {
			i = last
		}
		m.OnModelEffort(active.Efforts[i])
	})
}

// modelList is the card's second page: models in a scroll capped at ten rows,
// the current one checked. It returns the list, the page's focus target.
func (m *Model) modelList(active ModelOption) ui.Element {
	t := theme.T()
	// As the effort pane: the list itself takes the page's focus without a
	// ring, and Tab goes on into the rows. Escape is the page's, before the
	// popover's own close.
	list := ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(modelListRows*modelRowHeight+t.Space.Px12)).
		ScrollbarAxes(false, false).
		Focusable().TabStop(false).FocusRing(false)
	list.OnShortcut(0, ui.KeyEscape, func() {
		if !m.backToEffort(active) {
			m.ModelMenuOpen.Set(false)
		}
	})
	list.Children(func() {
		ui.Dynamic(func() {
			models := m.Models.Get()
			ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space.Px6, 0)).Children(func() {
				for _, option := range models {
					row := ui.ButtonBase().Style(
						style.Height(modelRowHeight), style.Width(style.Fill), style.Radius(t.Space.Px6),
						style.Padding(0, t.Space.Px8), style.Gap(t.Space.Px8), style.Align(style.Center),
						style.Hover(style.Background(t.Color.State.Hover)),
					).Label(option.Name)
					row.Children(func() {
						comp.Text(comp.TextProps{
							Text: option.Name, Style: t.Text.Body, Color: t.Color.Fg.Default,
						}).Style(style.Grow(1), style.MaxLines(1))
						if option.Active {
							comp.Icon(comp.IconProps{Name: icon.Check, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
						}
					})
					row.OnClick(func() {
						if m.OnModelSelect != nil {
							m.OnModelSelect(option.ID)
						}
						m.ModelMenuOpen.Set(false)
					})
				}
			})
		})
	})
	return list
}

// composerKey gates the editor's keys before it takes them. A bare Enter sends
// the draft, as the submit control does; Shift+Enter and Ctrl/Meta+Enter keep
// the editor's newline. While the suggestion popup is open Enter takes its
// first row instead of sending a half-typed word, and while the composer
// cannot send — a running turn, or the home page before a project is chosen —
// the key falls through to the editor, so typed text is never swallowed.
func (m *Model) composerKey(k ui.TextKey, large bool) bool {
	if k.Key != ui.KeyEnter || k.Mods&(ui.Shift|ui.Ctrl|ui.Alt|ui.Super) != 0 {
		return false
	}
	if items := m.suggestionList(); len(items) > 0 {
		items[0].Apply()
		return true
	}
	if trimSpace(k.Text()) == "" || m.Busy.Peek() || (large && m.Workspace.Get() == "") {
		return false
	}
	m.send()
	return true
}

func (m *Model) send() {
	if m.OnSend == nil {
		return
	}
	text := trimSpace(m.Draft.Peek())
	if text == "" {
		return
	}
	m.Draft.Set("")
	m.OnSend(text)
}

// timelineKey decides when the transcript itself is remade. Everything that
// changes per token arrives through the list's items memo, so it is left out
// here on purpose.
type timelineKey struct {
	Rev   uint64
	Empty bool
}

func (m *Model) timeline() {
	// The rows are a memo the list follows. The list diffs items by key and
	// remakes only the rows whose block changed, so a token touches the live
	// row alone: the rest keep their elements, their Markdown and their
	// measured heights instead of being disposed and built again.
	rows := ui.NewMemoFunc(m.blocks, nil)
	// ZCode's turn stack owns the space above each row, so the list itself has
	// no gap: a row's padding is the gap its place in the turn calls for.
	ui.Box().Style(style.Grow(1), style.Width(style.Fill), style.Position(style.Relative)).Children(func() {
		list := ui.List(rows, func(b block) string { return b.key }, func(b block, _ ui.ListRow) {
			m.blockRow(b)
		}).Style(
			style.Width(style.Fill), style.Height(style.Fill),
			style.PaddingBottom(func() float32 { return m.dockHeight() + DockGap }),
			// ZCode gives the transcript 12 DIP of room beside the navigator
			// while it shows.
			style.MarginLeft(func() float32 {
				if m.railShown(len(railEntries(m.Projection.Get().Messages))) {
					return 12
				}
				return 0
			}),
		)
		list.OnWidth(func(w float32) {
			if m.NavWidth != nil && m.NavWidth.Peek() != w {
				m.NavWidth.Set(w)
			}
		})
		list.FollowEnd()
		if m.Scroll != nil {
			list.TrackScroll(m.Scroll)
		}
		// Visible is (0, -1) until the list has laid out once; until then the
		// control stays hidden rather than flashing.
		m.jumpToLatest(list)
		m.turnRail(list)
	})
	m.clock()
	m.copyFeedback()
}

// copyFeedback restores the copy icon ReplyCopiedHold after a click, as
// ZCode's copy action does, so the check mark reads as feedback for one action
// rather than a state.
func (m *Model) copyFeedback() {
	if m.Copied == nil {
		return
	}
	left := time.Duration(0)
	loop := ui.OnFrame(func(f ui.Frame) bool {
		left -= f.Delta
		if left > 0 {
			return true
		}
		m.Copied.Set("")
		return false
	})
	loop.Stop()
	ui.Watch(func() string { return m.Copied.Get() }, func(key, _ string) {
		if key == "" {
			return
		}
		left = ReplyCopiedHold
		loop.Start()
	})
}

// clock drives the running rows' elapsed time. ZCode counts "工作中 12 秒" from
// the frame clock, so a second signal is written only when the second it shows
// changes, and the frame loop stops when the turn does.
func (m *Model) clock() {
	if m.Now == nil {
		return
	}
	now := m.Now
	loop := ui.OnFrame(func(f ui.Frame) bool {
		if start, ok := m.elapsedStart(); ok {
			sec := int64(f.Now.Sub(start) / time.Second)
			if sec < 0 {
				sec = 0
			}
			if sec != now.Peek() {
				now.Set(sec)
			}
		} else if now.Peek() != 0 {
			now.Set(0)
		}
		return m.Busy.Peek()
	})
	ui.Watch(func() bool { return m.Busy.Get() }, func(running, _ bool) {
		// A new turn counts from its own first message.
		m.resetClock()
		if running {
			loop.Start()
		}
	})
}

// railShown reports whether ZCode's turn navigator has room: two questions
// and 864 DIP of transcript.
func (m *Model) railShown(entries int) bool {
	if entries < 2 {
		return false
	}
	if m.NavWidth == nil {
		return true
	}
	return m.NavWidth.Get() >= 864
}

// railEntries are the turn navigator's entries: one per user question, in
// order, named by the turn it opens.
func railEntries(msgs []core.Message) []railEntry {
	var out []railEntry
	for index, msg := range msgs {
		if msg.Role != core.RoleUser {
			continue
		}
		for _, part := range msg.Parts {
			if part.Kind == core.PartText && trimSpace(part.Text) != "" {
				out = append(out, railEntry{key: turnKey(msg, index), label: part.Text})
				break
			}
		}
	}
	return out
}

// railEntry is one entry of the turn navigator: the user question it stands
// for and the turn key that finds its row.
type railEntry struct {
	key   string
	label string
}

// railRow is the first row of a turn, or zero while the list has not laid
// out that turn yet.
func (m *Model) railRow(key string) int {
	for i, turn := range m.rowTurns {
		if turn == key {
			return i
		}
	}
	return 0
}

// turnRail is ZCode's turn navigator: a 24 DIP column of 12×2 ticks at the
// transcript's left, one per user question, centered vertically. The tick of
// the question at the top of the view takes the foreground ink; the pointer
// raises that entry and its neighbors into a ridge.
func (m *Model) turnRail(list *ui.ListElement[block, string]) {
	if m.NavHover == nil {
		return
	}
	t := theme.T()
	ui.Dynamic(func() {
		entries := railEntries(m.Projection.Get().Messages)
		if !m.railShown(len(entries)) {
			return
		}
		// The scroll position decides which question stands at the top; the
		// list reports the rows it shows, not a signal, so read the scroll too.
		_ = m.Scroll.Y()
		first, _ := list.Visible()
		active := 0
		for i := range entries {
			if m.railRow(entries[i].key) <= first {
				active = i
			}
		}
		ui.Column().Style(
			style.Position(style.Absolute), style.Left(t.Space.Px12), style.Top(0), style.Bottom(0),
			style.Width(24), style.ZIndex(10), style.Padding(t.Space.Px48, 0),
			style.Justify(style.Center), style.Align(style.Start),
		).Children(func() {
			ui.ScrollView().Style(style.Width(24), style.MaxHeight(style.Percent(100)), style.Gap(0)).
				ScrollbarAxes(false, false).Children(func() {
				ui.Column().Style(style.Width(24)).Children(func() {
					for i := range entries {
						m.railTick(i, entries[i], active, list, t)
					}
				})
			})
		})
	})
}

// railTick is one question's 10 DIP slot and the tick inside it. The peak of
// the ridge is the pointer's entry at 2.6×, its neighbors 1.7× and 1.25×, as
// ZCode's navigator scales them.
func (m *Model) railTick(i int, entry railEntry, active int, list *ui.ListElement[block, string], t *token.Set) {
	state := func() (float32, float32, style.Color) {
		hover := m.NavHover.Get()
		if hover < 0 {
			if i == active {
				return 1, 0.9, t.Color.Fg.Default
			}
			return 1, 0.58, rowFaint(t)
		}
		switch d := absIndex(i - hover); d {
		case 0:
			return 2.6, 1, t.Color.Fg.Default
		case 1:
			return 1.7, 0.86, rowFaint(t)
		case 2:
			return 1.25, 0.72, rowFaint(t)
		default:
			return 1, 0.58, rowFaint(t)
		}
	}
	slot := ui.ButtonBase().Style(
		style.Width(24), style.Height(10), style.Justify(style.Start), style.Align(style.Center),
		style.Radius(2),
	).Label(locales.ConvTurnJump(itoa(i + 1)))
	slot.Children(func() {
		ui.Box().Style(
			style.Height(2), style.Radius(1),
			style.Width(func() float32 { scale, _, _ := state(); return 12 * scale }),
			style.Background(func() style.Color { _, _, ink := state(); return ink }),
			style.Opacity(func() float32 { _, o, _ := state(); return o }),
			ui.Animate(&ui.Transition{
				Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut},
				Size:      true, Colors: true, Opacity: true,
			}),
		)
	})
	slot.OnHover(func(in bool) {
		if in {
			m.NavHover.Set(i)
			return
		}
		if m.NavHover.Peek() == i {
			m.NavHover.Set(-1)
		}
	})
	slot.OnClick(func() {
		list.ScrollTo(m.railRow(entry.key), style.Start, ui.Smooth)
	})
}

// absIndex is the distance between two rail entries.
func absIndex(d int) int {
	if d < 0 {
		return -d
	}
	return d
}

// jumpToLatest floats the round back-to-bottom control over the bottom of the
// transcript, just above the composer, as ZCode's ConversationBackToBottomButton
// does. It follows the list's end as the user scrolls.
func (m *Model) jumpToLatest(list *ui.ListElement[block, string]) {
	t := theme.T()
	ui.Row().Style(
		style.Position(style.Absolute), style.Left(0), style.Right(0),
		style.Bottom(func() float32 { return m.dockHeight() + DockGap + t.Space.Px4 }),
		style.Justify(style.Center),
	).Children(func() {
		b := ui.ButtonBase().Style(
			style.Width(t.Size.ControlMD), style.Height(t.Size.ControlMD), style.Radius(t.Radius.Pill),
			style.Align(style.Center), style.Justify(style.Center),
			style.Background(t.Color.Bg.Input), style.BorderWidth(t.Border.Hairline), style.BorderColor(t.Color.Border.Default),
			style.Shadow(style.BoxShadow{Y: 2, Blur: 6, Color: t.Color.Scrim.Alpha(0.18)}),
			style.Hover(style.Background(t.Color.Bg.Raised)),
		).Label(locales.ConvJumpToLatest())
		b.Children(func() {
			comp.Icon(comp.IconProps{Name: icon.Down, Size: t.Size.IconMD, Color: t.Color.Fg.Muted})
		})
		b.OnClick(list.ScrollToEnd)
		b.Hidden(func() bool {
			_, last := list.Visible()
			return last < 0 || list.AtEnd()
		})
	})
}

// fold returns the persisted open state of one collapsible row. Rows are built
// from list callbacks, so the signal must stay stable across rebuilds.
func (m *Model) fold(key string) *ui.Signal[bool] {
	if m.Expanded == nil {
		m.Expanded = map[string]*ui.Signal[bool]{}
	}
	open, ok := m.Expanded[key]
	if !ok {
		open = ui.NewSignal(false)
		m.Expanded[key] = open
	}
	return open
}

type block struct {
	kind string
	key  string
	// msgID and role stand in for the message. A block is compared with ==
	// as the list diffs its rows, and a core.Message holds a parts slice, so
	// keeping the message here would deep-compare the transcript on every
	// token instead of the one row that changed.
	msgID string
	role  core.Role
	text  string
	// live marks the step still streaming. Its text is bound into the row as
	// a source the Markdown view follows, not stored in text, so a token
	// re-parses what was appended instead of remaking the row.
	live bool
	// gap is the space above the row, from the turn's own stack.
	gap float32
	// turn and turnStatus carry the running state and the work-status line a
	// finished turn shows above its folded process.
	turn       string
	turnStatus bool
	// worked is the finished turn's duration label, empty when unknown.
	worked string
	// foldKey is the turn or group whose fold the header toggles.
	foldKey string
	// foldable says the work-status line toggles a fold; without rows behind
	// it the label stands still.
	foldable bool
	// foldDefault is whether ZCode opens the fold before any click.
	foldDefault bool
	// state is a tool's terminal state: running, done, failed, interrupted or
	// pending.
	state string
	// group marks a summary group header; its rows are groupItems[key]. A
	// closed group still running shows the summary of its active row instead
	// of the statistics, as ZCode rolls the current work through its header.
	// preview is a value, not a pointer: the group row must stay equal while
	// tokens stream, or the list would remake it on every token.
	group        bool
	groupRunning bool
	preview      summaryPreview
	icon         icon.Name
	toolCall     *core.ToolCall
	toolResult   *core.ToolResult
	// code marks a fenced code block split out of a message, with its language
	// and line count: a long one folds at 40 lines.
	code      bool
	codeLang  string
	codeLines int
	// reasoningAt is when the thought ran, for its "持续了 N 秒" label.
	reasoningAt time.Duration
	// reasoningLive marks the thought still streaming.
	reasoningLive bool
	// reply marks the answer row that ends a finished turn; the row carries
	// its action buttons and the text they copy. latest marks the newest
	// turn, whose actions stay visible.
	reply    bool
	latest   bool
	copyText string
	// forkID names the user message that opened the turn, so the fork action
	// knows which turn it branches from.
	forkID string
}

// toolSummary is the summary ZCode shows for a tool call: the status word it
// leads with, the target it names and an icon. It is derived from the call's
// JSON arguments, so it is stable while the tool runs.
type toolSummary struct {
	label  string
	detail string
	icon   icon.Name
	// toggle says the row opens a detail card, as ZCode's shell and edit rows
	// do; a read or a search is a line and nothing more.
	toggle bool
	// file says the detail is a file name ZCode shows as a chip: the icon of
	// the file beside the name at full strength.
	file bool
	// detailTone is the detail's ink: ZCode inks a command's text one step
	// below the status, while a file name reads at full strength.
	detailTone detailTone
	// status is the extra word a failed or stopped call shows after the target.
	status string
	// category is the summary group the call counts in: explore, run, change,
	// or empty for a call that stands on its own.
	category string
}

type detailTone int

const (
	toneSubtle detailTone = iota
	toneSubtlest
	toneStrong
)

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

// mdSplit is one committed text part's split, kept so a stream does not scan
// it again on every token.
type mdSplit struct {
	src    string
	blocks []mdBlock
}

// splitBlocks returns a committed part's split from the cache when its text is
// unchanged. Message IDs are unique and their text is immutable, so a key
// whose text differs is a new message reusing an old ID and is re-split.
func (m *Model) splitBlocks(key, src string) []mdBlock {
	if len(m.splits) > 4096 {
		clear(m.splits)
	}
	if e, ok := m.splits[key]; ok && e.src == src {
		return e.blocks
	}
	blocks := splitMarkdownBlocks(src)
	if m.splits == nil {
		m.splits = map[string]mdSplit{}
	}
	m.splits[key] = mdSplit{src: src, blocks: blocks}
	return blocks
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

// choice returns the user's choice for a fold ZCode decides by itself, as
// an int8 signal: 1 open, 0 closed, -1 untouched. blocks reads it while it
// builds the rows, so a click on a work-status line or a group header remakes
// them; leaving it untouched keeps the default following the turn's state.
func (m *Model) choice(key string) *ui.Signal[int8] {
	if m.Choosable == nil {
		m.Choosable = map[string]*ui.Signal[int8]{}
	}
	sig, ok := m.Choosable[key]
	if !ok {
		sig = ui.NewSignal[int8](-1)
		m.Choosable[key] = sig
	}
	return sig
}

// foldOpen reports whether a fold shows its rows: the user's choice when it
// is set, otherwise the state the turn implies.
func (m *Model) foldOpen(key string, def bool) bool {
	switch m.choice(key).Get() {
	case 1:
		return true
	case 0:
		return false
	}
	return def
}

// setFold records a click on a fold's header.
func (m *Model) setFold(key string, open bool) {
	var v int8
	if open {
		v = 1
	}
	m.choice(key).Set(v)
}

// turnView is one user turn and everything the assistant did in it: the user
// bubble, then the work and the answers in the order they arrived. ZCode
// folds the work that precedes the last answer, so it needs the turn whole.
type turnView struct {
	key   string
	start time.Time
	end   time.Time
	// user holds the user's own rows, which stay visible.
	user []turnItem
	// items are the assistant rows in order.
	items []turnItem
	// textStarts holds the item index each answer part begins at. A part is
	// one assistant text message, rendered as several Markdown rows; ZCode
	// keeps the last whole part outside the fold, not its last paragraph.
	textStarts []int
	// reply holds the assistant text parts, which the copy button writes out
	// whole as ZCode does.
	reply []string
	// userID is the user message that opened the turn; the fork action names
	// this turn by it.
	userID string
}

// duration is how long the turn ran, or zero when the transcript has no
// timestamps.
func (t *turnView) duration(now time.Time) time.Duration {
	if t.start.IsZero() {
		return 0
	}
	end := t.end
	if end.IsZero() {
		end = now
	}
	if d := end.Sub(t.start); d > 0 {
		return d
	}
	return 0
}

// hasWork reports whether the assistant used a tool or thought in the turn.
func (t *turnView) hasWork() bool {
	for _, it := range t.items {
		if it.kind != "text" {
			return true
		}
	}
	return false
}

// lastText is the item index the answer ZCode keeps outside the folded work
// begins at: the first Markdown row of the turn's last answer part, or -1 when
// the turn wrote no text. Cutting at a part's start keeps every paragraph,
// heading and table of the answer.
func (t *turnView) lastText() int {
	if n := len(t.textStarts); n > 0 {
		return t.textStarts[n-1]
	}
	return -1
}

// replyText is the turn's answer as one string: every text part joined as
// paragraphs.
func (t *turnView) replyText() string {
	return trimSpace(strings.Join(t.reply, "\n\n"))
}

// turnKey names a turn by its opening message, falling back to its place for
// a transcript written without ids.
func turnKey(msg core.Message, index int) string {
	if msg.ID != "" {
		return "turn/" + msg.ID
	}
	return "turn/@" + itoa(index)
}

// turnItem is one row of a turn before it becomes a block: a piece of text,
// a thought, or a tool call with the result found beside it.
type turnItem struct {
	kind       string
	key        string
	msgID      string
	role       core.Role
	text       string
	live       bool
	at         time.Time
	toolCall   *core.ToolCall
	toolResult *core.ToolResult
	code       bool
	codeLang   string
	codeLines  int
}

// turnsFrom groups the transcript into turns. A user message opens one; the
// assistant rows that follow belong to it. A transcript that starts with an
// answer still opens a turn, so the renderer never loses a row.
func (m *Model) turnsFrom(msgs []core.Message) []turnView {
	var turns []turnView
	cur := -1
	for index, msg := range msgs {
		switch msg.Role {
		case core.RoleUser:
			turns = append(turns, turnView{key: turnKey(msg, index), start: msg.CreatedAt, userID: msg.ID})
			cur = len(turns) - 1
			for _, part := range msg.Parts {
				if part.Kind == core.PartText && trimSpace(part.Text) != "" {
					turns[cur].user = append(turns[cur].user, turnItem{
						kind: "text", key: turnKey(msg, index) + "/text", msgID: msg.ID,
						role: core.RoleUser, text: part.Text,
					})
				}
			}
		case core.RoleAssistant:
			if cur < 0 {
				turns = append(turns, turnView{key: turnKey(msg, index), start: msg.CreatedAt})
				cur = len(turns) - 1
			}
			t := &turns[cur]
			for pi, part := range msg.Parts {
				key := msg.ID + "/" + itoa(pi)
				switch part.Kind {
				case core.PartText:
					if trimSpace(part.Text) == "" {
						continue
					}
					t.reply = append(t.reply, part.Text)
					pieces := m.splitBlocks(key, part.Text)
					if len(pieces) > 0 {
						t.textStarts = append(t.textStarts, len(t.items))
					}
					for si, piece := range pieces {
						t.items = append(t.items, turnItem{
							kind: "text", key: key + "#" + itoa(si), msgID: msg.ID, role: core.RoleAssistant,
							text: piece.text, code: piece.code, codeLang: piece.lang, codeLines: piece.lines,
						})
					}
				case core.PartReasoning:
					if part.Text == "" {
						continue
					}
					t.items = append(t.items, turnItem{
						kind: "reasoning", key: key, msgID: msg.ID, role: core.RoleAssistant, text: part.Text,
					})
				case core.PartToolCall:
					if part.Call == nil {
						continue
					}
					t.items = append(t.items, turnItem{
						kind: "tool", key: key, msgID: msg.ID, role: core.RoleAssistant,
						toolCall: part.Call, toolResult: findResult(msg, part.Call.ID),
					})
				}
			}
			if !msg.CreatedAt.IsZero() {
				t.end = msg.CreatedAt
			}
		}
	}
	return turns
}

// blocks flattens the transcript into rows the way ZCode lays a turn out: the
// user bubble, then a work-status line over the folded process of a finished
// turn, then the answer, then the running indicator.
func (m *Model) blocks() []block {
	msgs := m.Projection.Get().Messages
	running := m.Busy.Get()
	turns := m.turnsFrom(msgs)
	if running && len(turns) == 0 {
		// A turn that has not written a user row yet still shows its live
		// step and its running indicator.
		turns = append(turns, turnView{key: "turn/live"})
	}
	if running && len(turns) > 0 {
		t := &turns[len(turns)-1]
		if reasoning := m.liveReasoning(); reasoning != "" {
			t.items = append(t.items, turnItem{
				kind: "reasoning", key: "live-reasoning", role: core.RoleAssistant, live: true,
			})
		}
		if text := m.liveText(); text != "" {
			t.items = append(t.items, turnItem{
				kind: "text", key: "live", role: core.RoleAssistant, live: true,
			})
		}
	}
	var out []block
	for i := range turns {
		m.emitTurn(&turns[i], running && i == len(turns)-1, i == len(turns)-1, i > 0, &out)
	}
	if running && len(turns) == 0 {
		out = append(out, block{kind: "busy", key: "busy"})
	}
	// The turn navigator finds each question's first row through this.
	m.rowTurns = m.rowTurns[:0]
	for _, b := range out {
		m.rowTurns = append(m.rowTurns, b.turn)
	}
	return out
}

// emitTurn lays one turn out in ZCode's order and stack. running marks the
// turn still streaming; last marks the newest turn, whose status the
// projection explains; after says another turn stands above, whose pb-5 adds
// to this turn's pt-14.
func (m *Model) emitTurn(t *turnView, running, last, after bool, out *[]block) {
	prev := ""
	gapOf := func(kind string, work bool) float32 {
		var gap float32
		switch {
		case prev == "":
			// A turn opens with pt-14; the turn above it ended with pb-5.
			gap = TurnTopGap
			if after {
				gap += FlowGap
			}
		case work && prev == "work":
			gap = WorkGap
		case work && prev == "status":
			// ZCode's pt-5 under the work-status line.
			gap = FoldGap
		case kind == "text" && prev == "text":
			gap = TextGap
		case kind == "busy":
			gap = LoadingGap
		default:
			gap = FlowGap
		}
		prev = kind
		return gap
	}
	push := func(kind string, work bool, b block) {
		b.gap = gapOf(kind, work)
		b.turn = t.key
		*out = append(*out, b)
	}

	for _, item := range t.user {
		b := m.textBlock(item)
		push("user", false, b)
	}
	hasText := t.lastText() >= 0
	// The reply-action row sits under the turn's last answer, as ZCode puts
	// its copy and fork row. The row keeps its space and hides until the
	// answer is hovered; the newest turn shows it at rest.
	finish := func() {
		if running || !hasText {
			return
		}
		for i := len(*out) - 1; i >= 0; i-- {
			b := &(*out)[i]
			if b.turn != t.key || b.kind != "text" || b.role != core.RoleAssistant {
				continue
			}
			b.reply = true
			b.forkID = t.userID
			b.latest = last
			b.copyText = t.replyText()
			break
		}
	}
	status := !running && (t.hasWork() || t.duration(time.Time{}) > 0)
	if status {
		foldKey := t.key + "/history"
		open := m.foldOpen(foldKey, !hasText)
		push("status", false, block{
			kind: "status", key: foldKey + "/label", foldKey: foldKey,
			worked: m.workedLabel(t, last), foldable: t.hasWork(), foldDefault: !hasText,
		})
		cut := t.lastText()
		if cut < 0 {
			cut = len(t.items)
		}
		if open {
			m.emitItems(t, t.items[:cut], running, false, push)
		}
		m.emitItems(t, t.items[cut:], running, false, push)
		finish()
		return
	}
	m.emitItems(t, t.items, running, running, push)
	// A turn waiting for the user shows the interaction, not a clock, as
	// ZCode's chat loading does.
	if running && len(m.Projection.Peek().Pending) == 0 {
		push("busy", false, block{kind: "busy", key: "busy"})
	}
	finish()
}

// emitItems writes the assistant rows of a turn. Work items that ZCode folds
// into a summary group stand as one group row; text and single tools stand
// alone.
func (m *Model) emitItems(t *turnView, items []turnItem, running bool, tail bool, push func(kind string, work bool, b block)) {
	// The group that ends the turn keeps its running wording while the turn
	// runs; an earlier group has closed.
	lastWork := -1
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].kind != "text" {
			lastWork = i
			break
		}
	}
	for i := 0; i < len(items); {
		if items[i].kind == "text" {
			push("text", false, m.textBlock(items[i]))
			i++
			continue
		}
		j := i
		for j < len(items) && items[j].kind != "text" && m.groupable(items[j]) {
			j++
		}
		if j < len(items) && items[j].kind != "text" {
			j++ // a tool that stands outside the group
		}
		run := items[i:j]
		endRun := i + len(run) - 1
		tailRunning := running && tail && endRun == lastWork
		m.emitWorkRun(run, tailRunning, push)
		i = j
	}
}

// emitWorkRun writes consecutive work items, grouping the ones ZCode counts
// into a summary when there are two or more of them.
func (m *Model) emitWorkRun(items []turnItem, tailRunning bool, push func(kind string, work bool, b block)) {
	i := 0
	for i < len(items) {
		if !m.groupable(items[i]) {
			push("work", true, m.workBlock(items[i]))
			i++
			continue
		}
		j := i
		for j < len(items) && m.groupable(items[j]) {
			j++
		}
		if j-i < 2 {
			push("work", true, m.workBlock(items[i]))
			i = j
			continue
		}
		completed := !(tailRunning && j == len(items))
		group := m.groupBlock(items[i:j], completed)
		push("group", true, group)
		i = j
	}
}

// groupable reports whether ZCode counts an item in a summary group: a
// thought, or a tool whose family the summary knows.
func (m *Model) groupable(item turnItem) bool {
	if item.kind == "reasoning" {
		return true
	}
	if item.kind != "tool" || item.toolCall == nil {
		return false
	}
	return toolCategory(item.toolCall.Name) != ""
}

// groupBlock is one summary group row and the rows it folds away. The rows
// live in the model so the block itself stays comparable.
func (m *Model) groupBlock(items []turnItem, completed bool) block {
	key := "group/" + items[0].key
	children := make([]block, 0, len(items))
	for i, item := range items {
		b := m.workBlock(item)
		if i > 0 {
			b.gap = GroupGap
		}
		children = append(children, b)
	}
	if m.groupItems == nil {
		m.groupItems = map[string][]block{}
	}
	m.groupItems[key] = children
	text, name := groupStatistics(items, completed)
	out := block{kind: "group", key: key, foldKey: key, group: true, text: text, icon: name, groupRunning: !completed}
	// The closed header names what the group is doing right now: the active
	// row, or the last one when nothing is streaming.
	active := len(children) - 1
	for i := len(children) - 1; i >= 0; i-- {
		if children[i].live || children[i].state == "running" || children[i].state == "pending" {
			active = i
			break
		}
	}
	if active >= 0 {
		out.preview = summaryPreviewOf(children[active])
	}
	return out
}

// summaryPreview is a group header's active row, reduced to what the header
// draws: a value, so a streaming token does not remake the row.
type summaryPreview struct {
	reasoning bool
	live      bool
	duration  time.Duration
	state     string
	info      toolSummary
	valid     bool
}

// summaryPreviewOf reads a work block into a header preview.
func summaryPreviewOf(b block) summaryPreview {
	p := summaryPreview{valid: true}
	if b.kind == "reasoning" {
		p.reasoning = true
		p.live = b.reasoningLive
		p.duration = b.reasoningAt
		return p
	}
	p.state = b.state
	p.info = describeTool(b.toolCall, b.state)
	return p
}

// textBlock turns a text item into a row; a live one binds its source.
func (m *Model) textBlock(item turnItem) block {
	return block{
		kind: "text", key: item.key, msgID: item.msgID, role: item.role, text: item.text,
		live: item.live, code: item.code, codeLang: item.codeLang, codeLines: item.codeLines,
	}
}

// workBlock turns a thought or a tool call into a row.
func (m *Model) workBlock(item turnItem) block {
	b := block{
		kind: "reasoning", key: item.key, msgID: item.msgID, role: item.role,
		text: item.text, live: item.live, reasoningLive: item.live,
	}
	if item.kind == "tool" {
		b.kind = "tool"
		b.toolCall, b.toolResult = item.toolCall, item.toolResult
		b.state = m.toolState(item.toolCall, item.toolResult)
	}
	return b
}

// toolState is how a call ended, read once as blocks are built so a row body
// does not subscribe the whole projection and rebuild on every token.
func (m *Model) toolState(call *core.ToolCall, result *core.ToolResult) string {
	if call == nil {
		return "done"
	}
	if status := m.Projection.Peek().ToolStatus[call.ID]; status == "interrupted" {
		return "interrupted"
	}
	if result != nil {
		if result.IsError {
			return "failed"
		}
		return "done"
	}
	if m.Busy.Peek() {
		return "running"
	}
	return "pending"
}

// workedLabel is the work-status line ZCode writes over a finished turn's
// process: the duration it ran, or the plain "worked" word when the
// transcript carries no timestamps, or "stopped" for a turn that was cut.
func (m *Model) workedLabel(t *turnView, last bool) string {
	if status := m.Projection.Peek().TurnStatus; last && (status == "interrupted" || status == "cancelled") {
		return locales.ConvStopped()
	}
	if d := t.duration(time.Time{}); d > 0 {
		return locales.ConvWorkedFor(workDuration(d, false))
	}
	return locales.ConvWorked()
}

// liveText returns the text of the step still streaming. LiveState is per turn
// and accumulates over its steps, so the text already committed after this
// turn's user message is cut from the front; the remainder is what the live
// row shows. Without the cut a finished step would show twice: once as its
// message and once in the live block.
func (m *Model) liveText() string {
	state := m.Live.Get()
	if state == nil || state.Text == "" {
		return ""
	}
	return dropCommitted(state.Text, m.committedTurn(core.PartText))
}

// liveReasoning returns the reasoning of the step still streaming, past the
// reasoning already committed in this turn (see liveText).
func (m *Model) liveReasoning() string {
	state := m.Live.Get()
	if state == nil || state.Reasoning == "" {
		return ""
	}
	return dropCommitted(state.Reasoning, m.committedTurn(core.PartReasoning))
}

// dropCommitted cuts what this turn already committed from the front of a live
// string. LiveState restarts when the loop settles a step, so a mismatch means
// live holds the current step alone, and the whole of it is new.
func dropCommitted(live, committed string) string {
	if committed == "" {
		return live
	}
	if strings.HasPrefix(live, committed) {
		return live[len(committed):]
	}
	return live
}

// committedTurn returns the text or reasoning of this turn's committed
// messages, concatenated in order. It is cached by the transcript's shape, so
// a token does not walk the whole conversation.
func (m *Model) committedTurn(kind core.PartKind) string {
	msgs := m.Projection.Get().Messages
	slot := &m.committedReasoning
	if kind == core.PartText {
		slot = &m.committedText
	}
	shape := itoa(len(msgs))
	if len(msgs) > 0 {
		shape += "|" + msgs[len(msgs)-1].ID
	}
	if slot.shape == shape {
		return slot.text
	}
	turnStart := 0
	for i, msg := range msgs {
		if msg.Role == core.RoleUser {
			turnStart = i + 1
		}
	}
	var committed strings.Builder
	for _, msg := range msgs[turnStart:] {
		for _, p := range msg.Parts {
			if p.Kind == kind {
				committed.WriteString(p.Text)
			}
		}
	}
	slot.shape, slot.text = shape, committed.String()
	return slot.text
}

// committedText and committedReasoning cache the current turn's committed
// strings; the transcript is append-only, so its shape names the content.
type committedCache struct {
	shape string
	text  string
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
func (m *Model) messageActions(msgID string, role core.Role) {
	if m.Slot == nil {
		return
	}
	t := theme.T()
	actions := m.Slot(contract.SlotMessageAction, map[string]string{
		"message.id": msgID, "message.role": string(role),
	})
	if len(actions) == 0 {
		return
	}
	ui.Row().Style(style.Gap(t.Space.Px2)).Children(func() {
		for _, action := range actions {
			_ = action
		}
	})
}

// replyActions is Poietica's reply-action row under a finished turn's answer.
// Its buttons keep their space and hide until the answer is hovered or one of
// them takes focus; the newest turn shows them at rest. Copy writes the whole
// answer and shows a check mark for ReplyCopiedHold; fork is drawn, and the
// app does not wire it yet.
func (m *Model) replyActions(b block) {
	row := ui.Row().Style(
		style.Height(ReplyActionSize), style.Gap(ReplyActionGap),
		style.Align(style.Center), style.Margin(ReplyActionTopGap, 0, 0, 0),
		ui.Animate(&ui.Transition{
			Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut},
			Opacity:   true,
		}),
		style.Opacity(func() float32 {
			if b.latest {
				return 1
			}
			return 0
		}),
		style.GroupHover(style.Opacity(1)),
		style.GroupFocusWithin(style.Opacity(1)),
	)
	row.Children(func() {
		ui.DynamicOn(func() bool { return m.Copied.Get() == b.key }, func(copied bool) {
			name, label := icon.Copy, locales.ConvReplyCopy()
			if copied {
				name, label = icon.Check, locales.ConvReplyCopied()
			}
			replyButton(name, label, false, func() {
				if m.OnCopyText != nil {
					m.OnCopyText(b.copyText)
				}
				m.Copied.Set(b.key)
			})
		})
		var fork func()
		if m.OnForkReply != nil && b.forkID != "" {
			fork = func() { m.OnForkReply(b.forkID) }
		}
		replyButton(icon.Fork, locales.ConvReplyFork(), fork == nil, fork)
	})
}

// replyButton is one square ghost button of the reply-action row, with the
// 14 DIP glyph Poietica gives it. A disabled button keeps its quiet ink and
// takes no input.
func replyButton(name icon.Name, label string, disabled bool, action func()) ui.Element {
	t := theme.T()
	b := ui.ButtonBase().Group().Style(
		style.Width(ReplyActionSize), style.Height(ReplyActionSize),
		style.Align(style.Center), style.Justify(style.Center),
		style.Radius(t.Radius.Control),
	).Label(label)
	if disabled {
		b = b.Disabled(true).DimDisabled(false)
	} else {
		b = b.Style(
			style.Hover(style.Background(t.Color.State.Hover)),
			style.Pressed(style.Background(t.Color.State.Pressed)),
		)
	}
	if action != nil {
		b = b.OnClick(action)
	}
	b.Children(func() {
		glyph := comp.Icon(comp.IconProps{Name: name, Size: t.Size.IconSM, Color: rowFaint(t)})
		if !disabled {
			glyph = glyph.Style(ui.Animate(rowInkMotion()), style.GroupHover(style.TextColor(t.Color.Fg.Default)))
		}
		_ = glyph
	})
	return b
}

// blockRow lays a row across the whole scroll viewport and centers its
// content on the reading column. The row's own top padding carries the turn
// stack: ZCode gives each place in a turn its own gap, so the list holds none.
func (m *Model) blockRow(b block) {
	t := theme.T()
	ui.Row().Style(style.Width(style.Fill)).Children(func() {
		col := ui.Column().Style(
			style.Width(style.Percent(100)), style.MaxWidth(ContentWidth), style.Margin(0, style.AutoMargin),
			style.Padding(b.gap, t.Space.Px24, 0, t.Space.Px24),
		)
		if b.reply {
			// The action row follows the answer's own row as its group, so
			// hovering the answer reveals the buttons.
			col = col.Group()
		}
		col.Children(func() {
			m.blockBody(b)
		})
	})
}

func (m *Model) blockBody(b block) {
	switch b.kind {
	case "text":
		if b.role == core.RoleUser {
			m.userBubble(b)
			return
		}
		if b.live {
			// The live source is a binding, not a snapshot: the Markdown
			// view follows it and parses only what was appended, so a token
			// costs the tail of the reply instead of all of it, and the
			// reveal runs on across frames rather than restarting.
			pattern.MarkdownView(pattern.MarkdownProps{
				Live: m.liveText, Done: func() bool { return !m.Busy.Peek() }, OnLink: m.OnLink,
			})
			m.messageActions(b.msgID, b.role)
			return
		}
		if b.code && b.codeLines > 40 {
			pattern.CodeBlock(pattern.CodeBlockProps{
				Code: codeBody(b.text), Language: b.codeLang,
				CollapseAfter: 40, Expanded: m.fold(b.key),
			})
		} else {
			pattern.MarkdownView(pattern.MarkdownProps{
				Source: b.text, OnLink: m.OnLink,
			})
		}
		m.messageActions(b.msgID, b.role)
		if b.reply {
			m.replyActions(b)
		}
	case "busy":
		m.busyRow(b)
	case "status":
		m.statusRow(b)
	case "group":
		m.groupRow(b)
	case "reasoning", "tool":
		m.workRow(b, false)
	}
}

// userBubble is ZCode's user message: a 576 DIP card at the end of the row,
// 12 DIP corners with the top-right squared to 4, a hairline and the surface
// fill, 16 by 12 DIP of padding and the interface's own font size.
func (m *Model) userBubble(b block) {
	t := theme.T()
	ui.Row().Style(style.Width(style.Fill), style.Justify(style.End)).Children(func() {
		bubble := ui.Column().Style(
			style.MaxWidth(UserBubbleWidth),
			style.Padding(t.Space.Px12, t.Space.Px16), style.Gap(t.Space.Px8),
			style.Background(t.Color.Bg.Surface),
			style.BorderWidth(t.Border.Hairline), style.BorderColor(rowBorder(t)),
			style.Radius(t.Radius.Card, t.Space.Px4, t.Radius.Card, t.Radius.Card),
		)
		bubble.Children(func() {
			comp.Text(comp.TextProps{
				Text: b.text, Style: rowText(t), Color: t.Color.Fg.Default, Selectable: true,
			})
			m.messageActions(b.msgID, b.role)
		})
	})
}

// rowText is ZCode's row type: the interface's 14 DIP at the inherited 1.5
// line height, which makes a summary row 21 DIP tall.
func rowText(t *token.Set) token.TextStyle {
	st := t.Text.Body
	st.LineHeight = RowLineHeight
	return st
}

// codeRow is ZCode's mono text in the timeline: the interface's 14 DIP at a
// 20 DIP line, as its leading-5 does.
func codeRow(t *token.Set) token.TextStyle {
	st := t.Text.Code
	st.Size = t.Text.Body.Size
	st.LineHeight = 20.0 / st.Size
	return st
}

// rowBorder is ZCode's hairline ink for a card or a rail: 10% white, where
// the chrome's own border token is a little heavier.
func rowBorder(t *token.Set) style.Color {
	return t.Color.Border.Default.Alpha(0.625)
}

// rowFaint is ZCode's subtlest ink: the tertiary text of a command, a
// duration or a thought's body, and the resting color of a row's arrow.
func rowFaint(t *token.Set) style.Color {
	return t.Color.Fg.Subtle.Alpha(0.62)
}

// muted is a row text element that turns to the foreground ink while the row
// it belongs to is hovered, as ZCode's summary rows do.
func muted(t *token.Set, text string, st token.TextStyle, c style.Color) ui.Element {
	// ZCode's kind word never shrinks or wraps: it is the row's anchor, and a
	// long command beside it gives way first (whitespace-nowrap shrink-0).
	return comp.Text(comp.TextProps{Text: text, Style: st, Color: c}).
		Style(
			style.NoShrink(true), style.SingleLine(true),
			ui.Animate(rowInkMotion()), style.GroupHover(style.TextColor(t.Color.Fg.Default)),
		)
}

// rowMotion is ZCode's transition for a row's arrow and its hover ink: a
// 200 ms ease-out on the pose and the opacity.
func rowMotion() *ui.Transition {
	return &ui.Transition{
		Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut},
		Pose:      true,
		Opacity:   true,
	}
}

// rowInkMotion is the 150 ms ease-out ZCode gives a summary row's hover ink.
func rowInkMotion() *ui.Transition {
	return &ui.Transition{
		Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut},
		Colors:    true,
	}
}

// rowChevron is the 16 DIP disclosure arrow of a summary row: invisible
// until the row is hovered or the panel is open, and turned a quarter when
// open. ZCode keeps it in the row's trailing edge.
func rowChevron(t *token.Set, open func() bool, always bool) ui.Element {
	opacity := func() float32 {
		if always || open() {
			return 1
		}
		return 0
	}
	return comp.Icon(comp.IconProps{Name: icon.ChevronRight, Size: t.Size.IconMD, Color: rowFaint(t)}).
		Style(
			style.NoShrink(true), ui.Animate(rowMotion()),
			style.Opacity(opacity),
			style.GroupHover(style.Opacity(1)),
			style.Rotate(func() float32 {
				if open() {
					return 90
				}
				return 0
			}),
		)
}

// statusRow is ZCode's work-status line over a finished turn's process:
// "已工作 12 秒" on the reading column with a hairline under it, and a
// chevron that folds the process away.
func (m *Model) statusRow(b block) {
	t := theme.T()
	open := func() bool { return m.foldOpen(b.foldKey, b.foldDefault) }
	row := ui.Row().Style(
		style.Width(style.Fill), style.Padding(0, 0, t.Space.Px8, 0),
		style.BorderWidth(0, 0, t.Border.Hairline, 0), style.BorderColor(t.Color.Border.Default.Alpha(0.3)),
	)
	row.Children(func() {
		label := b.worked
		trigger := ui.ButtonBase().Style(
			style.Gap(t.Space.Px8), style.Align(style.Center), style.AlignSelf(style.Start),
			style.MaxWidth(style.Percent(100)),
		).Label(label)
		trigger.Children(func() {
			comp.Text(comp.TextProps{Text: label, Style: rowText(t), Color: t.Color.Fg.Subtle})
			if b.foldable && !b.foldDefault {
				// ZCode keeps this arrow at 70% so the line reads as chrome.
				comp.Icon(comp.IconProps{Name: icon.ChevronRight, Size: t.Size.IconMD, Color: rowFaint(t)}).
					Style(style.NoShrink(true), ui.Animate(rowMotion()), style.Opacity(0.7), style.Rotate(func() float32 {
						if open() {
							return 90
						}
						return 0
					}))
			}
		})
		if b.foldable {
			trigger.OnClick(func() { m.setFold(b.foldKey, !open()) })
		}
		ui.Spacer()
	})
}

// groupRow is ZCode's summary group: one line naming what the grouped tools
// did, over the rows themselves behind a left rule when it is open.
func (m *Model) groupRow(b block) {
	t := theme.T()
	open := func() bool { return m.foldOpen(b.foldKey, false) }
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		trigger := ui.ButtonBase().Group().Style(
			style.Gap(t.Space.Px8), style.Align(style.Center), style.AlignSelf(style.Start),
			style.MaxWidth(style.Percent(100)),
		).Label(b.text)
		trigger.Children(func() {
			// The header swaps between what the group is doing now and what it
			// did, so its content follows the fold.
			ui.Dynamic(func() {
				ui.Row().Style(style.Gap(t.Space.Px8), style.Align(style.Center)).Children(func() {
					if !open() && b.groupRunning && b.preview.valid {
						m.previewSummaryChildren(b.preview)
					} else {
						comp.Icon(comp.IconProps{Name: b.icon, Size: t.Size.IconMD, Color: t.Color.Fg.Subtle}).
							Style(style.NoShrink(true), ui.Animate(rowInkMotion()), style.GroupHover(style.TextColor(t.Color.Fg.Default)))
						ui.Text(b.text).Style(
							style.FontSize(t.Text.Body.Size), style.LineHeight(RowLineHeight),
							style.TextColor(t.Color.Fg.Subtle), style.MaxLines(1), style.MinWidth(0), style.Shrink(1),
							style.GroupHover(style.TextColor(t.Color.Fg.Default)),
						)
					}
					rowChevron(t, open, false)
				})
			})
		})
		trigger.OnClick(func() { m.setFold(b.foldKey, !open()) })
		ui.Dynamic(func() {
			if !open() {
				return
			}
			ui.Column().Style(style.PaddingTop(t.Space.Px8)).Children(func() {
				ui.ScrollView().Style(style.MaxHeight(GroupFoldHeight)).Children(func() {
					// ZCode's rule is a pseudo-element at the group's left edge
					// (ml-2 + pl-4), so the rows start at 24 DIP: the same x as
					// the group's statistics. A layout border takes its pixel,
					// hence 15 DIP of padding here.
					ui.Column().Style(
						style.Margin(0, 0, 0, t.Space.Px8), style.Padding(0, 0, 0, t.Space.Px16-1),
						style.BorderWidth(0, 0, 0, t.Border.Hairline), style.BorderColor(rowBorder(t)),
					).Children(func() {
						for _, child := range m.groupItems[b.key] {
							child := child
							ui.Column().Style(style.PaddingTop(child.gap)).Children(func() {
								m.workRow(child, true)
							})
						}
					})
				})
			})
		})
	})
}

// workRow is one thought or tool summary. ZCode shows the icon, the status
// word, the target and an arrow that only a hover reveals; inside a summary
// group the icon is left out, because the group's rule marks the depth.
func (m *Model) workRow(b block, inGroup bool) {
	t := theme.T()
	if b.kind == "reasoning" {
		m.reasoningRow(b, inGroup)
		return
	}
	info := describeTool(b.toolCall, b.state)
	base := style.Of(
		style.Gap(t.Space.Px8), style.Align(style.Center), style.AlignSelf(style.Start),
		style.MaxWidth(style.Percent(100)),
	)
	if !info.toggle {
		// A read, a search or a fetch is a line: ZCode gives it no fold, so
		// it is not a disclosure either.
		ui.Row().Group().Style(base).Label(info.label).Children(func() {
			m.toolSummaryChildren(info, b.state, inGroup)
		})
		return
	}
	open := m.fold(b.key)
	parts := ui.CollapsibleBase(open)
	trigger := parts.Trigger.Group().Style(base).Label(info.label)
	trigger.Children(func() {
		m.toolSummaryChildren(info, b.state, inGroup)
		rowChevron(t, func() bool { return open.Get() }, false)
	})
	parts.Panel(func(panel ui.Element) {
		panel.Style(style.PaddingTop(t.Space.Px8))
		m.toolDetail(b)
	})
}

// workSummaryChildren writes one work row's leading content without its
// disclosure arrow, so a closed summary group can show the active row's
// summary inside its own header.
func (m *Model) workSummaryChildren(b block, inGroup bool) {
	if b.kind == "reasoning" {
		m.reasoningSummaryChildren(b.reasoningLive, b.reasoningAt, inGroup)
		return
	}
	m.toolSummaryChildren(describeTool(b.toolCall, b.state), b.state, inGroup)
}

// previewSummaryChildren writes the closed group header's active row, which
// is a summary value rather than a block.
func (m *Model) previewSummaryChildren(p summaryPreview) {
	if p.reasoning {
		m.reasoningSummaryChildren(p.live, p.duration, false)
		return
	}
	m.toolSummaryChildren(p.info, p.state, false)
}

// toolSummaryChildren is a tool row's icon, status word, target and any
// failure word, in ZCode's order and inks.
func (m *Model) toolSummaryChildren(info toolSummary, state string, inGroup bool) {
	t := theme.T()
	if !inGroup {
		comp.Icon(comp.IconProps{Name: info.icon, Size: t.Size.IconMD, Color: t.Color.Fg.Subtle}).
			Style(style.NoShrink(true), ui.Animate(rowInkMotion()), style.GroupHover(style.TextColor(t.Color.Fg.Default)))
	}
	if state == "running" {
		comp.ShineText(comp.ShineTextProps{
			Text: info.label, Size: t.Text.Body.Size, LineHeight: RowLineHeight,
			Strong: t.Color.Fg.Default, Soft: t.Color.Fg.Subtle.Alpha(0.22),
		})
	} else {
		muted(t, info.label, rowText(t), t.Color.Fg.Subtle)
	}
	if info.detail != "" && info.file {
		// ZCode's file chip: the file's icon beside its name at full
		// strength, the whole chip shrinking before the row wraps.
		chip := ui.Row().Style(
			style.Gap(t.Space.Px6), style.Align(style.Center),
			style.MinWidth(0), style.Shrink(1), style.MaxWidth(240),
		)
		chip.Children(func() {
			comp.Icon(comp.IconProps{Name: icon.File, Size: t.Size.IconMD, Color: t.Color.Fg.Default}).
				Style(style.NoShrink(true))
			ui.Text(info.detail).Style(
				style.FontSize(t.Text.Body.Size), style.LineHeight(RowLineHeight),
				style.TextColor(t.Color.Fg.Default), style.MaxLines(1), style.MinWidth(0),
			)
		})
	} else if info.detail != "" {
		tone := rowFaint(t)
		if info.detailTone == toneStrong {
			tone = t.Color.Fg.Default
		}
		ui.Text(info.detail).Style(
			style.FontSize(t.Text.Body.Size), style.LineHeight(RowLineHeight), style.TextColor(tone),
			style.MaxLines(1), style.MinWidth(0), style.Shrink(1),
			ui.Animate(rowInkMotion()), style.GroupHover(style.TextColor(t.Color.Fg.Default)),
		)
	}
	if info.status != "" {
		comp.Text(comp.TextProps{Text: info.status, Style: rowText(t), Color: t.Color.Fg.Subtle}).
			Style(style.NoShrink(true), ui.Animate(rowInkMotion()), style.GroupHover(style.TextColor(t.Color.Fg.Default)))
	}
}

// reasoningRow is ZCode's folded thought: a brain, the label, the last line
// while it streams, the duration it took, and a chevron that turns as the
// panel opens.
func (m *Model) reasoningRow(b block, inGroup bool) {
	t := theme.T()
	open := m.fold(b.key)
	parts := ui.CollapsibleBase(open)
	trigger := parts.Trigger.Group().Style(
		style.Gap(t.Space.Px8), style.Align(style.Center), style.AlignSelf(style.Start),
		style.MaxWidth(style.Percent(100)),
	).Label(locales.ConvReasoning())
	trigger.Children(func() {
		m.reasoningSummaryChildren(b.reasoningLive, b.reasoningAt, inGroup)
		rowChevron(t, func() bool { return open.Get() }, false)
	})
	parts.Panel(func(panel ui.Element) {
		// ZCode pulls the thought's top padding in to 4 DIP inside a group:
		// the group's own rule already marks the depth.
		top := t.Space.Px12
		if inGroup {
			top = t.Space.Px4
		}
		panel.Style(style.PaddingTop(top))
		rail := ui.Column()
		if !inGroup {
			rail.Style(
				style.Margin(0, 0, 0, t.Space.Px8), style.Padding(0, 0, 0, reasoningTextInset),
				style.BorderWidth(0, 0, 0, t.Border.Hairline), style.BorderColor(rowBorder(t)),
			)
		}
		rail.Children(func() {
			ui.ScrollView().Style(style.MaxHeight(FoldHeight)).Children(func() {
				if b.live {
					ui.Text(func() string { return m.liveReasoning() }).Style(
						style.FontSize(t.Text.Body.Size), style.LineHeight(RowLineHeight),
						style.TextColor(rowFaint(t)),
					).Selectable()
					return
				}
				comp.Text(comp.TextProps{
					Text: b.text, Style: rowText(t), Color: rowFaint(t), Selectable: true,
				})
			})
		})
	})
}

// reasoningSummaryChildren is a thought row's leading content: the brain,
// the streaming label with its newest line, or the finished label with the
// time it took.
func (m *Model) reasoningSummaryChildren(live bool, at time.Duration, inGroup bool) {
	t := theme.T()
	if !inGroup {
		comp.Icon(comp.IconProps{Name: icon.Brain, Size: t.Size.IconMD, Color: t.Color.Fg.Subtle}).
			Style(style.NoShrink(true), ui.Animate(rowInkMotion()), style.GroupHover(style.TextColor(t.Color.Fg.Default)))
	}
	if live {
		comp.ShineText(comp.ShineTextProps{
			Text: locales.ConvThinkingNow(), Size: t.Text.Body.Size, LineHeight: RowLineHeight,
			Strong: t.Color.Fg.Default, Soft: t.Color.Fg.Subtle.Alpha(0.22),
		})
		// The live line is bound, not captured: it shows the newest line the
		// step wrote, without remaking the row on every token.
		line := func() string { return lastLine(m.liveReasoning()) }
		ui.Text(line).Style(
			style.FontSize(t.Text.Body.Size), style.LineHeight(RowLineHeight),
			style.TextColor(rowFaint(t)), style.MaxLines(1), style.MinWidth(0), style.Shrink(1),
			style.GroupHover(style.TextColor(t.Color.Fg.Default)),
		)
		return
	}
	muted(t, locales.ConvReasoning(), rowText(t), t.Color.Fg.Subtle)
	duration := locales.ConvThoughtFewSeconds()
	if at >= time.Second {
		duration = locales.ConvThoughtDuration(itoa(int(at / time.Second)))
	}
	comp.Text(comp.TextProps{Text: duration, Style: rowText(t), Color: rowFaint(t)}).
		Style(style.GroupHover(style.TextColor(t.Color.Fg.Default)))
}

// reasoningTextInset is ZCode's pl-3.5 inside a thought's left rule.
const reasoningTextInset float32 = 14

// busyRow is ZCode's running indicator: the orb, the shimmering "工作中" and
// the seconds it has run, in the reading column's own font scale.
func (m *Model) busyRow(b block) {
	t := theme.T()
	ui.Row().Style(style.Gap(t.Space.Px8), style.Align(style.Center), style.MinHeight(t.Space.Px20)).Children(func() {
		// The 20 DIP orb sits in a 16 DIP slot, as ZCode's does.
		ui.Box().Style(
			style.Width(t.Size.IconMD), style.Height(t.Size.IconMD), style.NoShrink(true),
			style.Align(style.Center), style.Justify(style.Center), style.Overflow(style.Visible),
		).Children(func() {
			m.loadingOrb()
		})
		comp.ShineText(comp.ShineTextProps{
			Text: locales.ConvThinking(), Size: t.Text.Body.Size, LineHeight: RowLineHeight,
			Strong: t.Color.Fg.Default, Soft: t.Color.Fg.Subtle.Alpha(0.22),
		})
		ui.Text(func() string { return m.elapsed() }).Style(
			style.FontSize(t.Text.Caption.Size), style.LineHeight(RowLineHeight),
			style.Font(t.Fonts.Code), style.TextColor(t.Color.Fg.Subtle),
		)
	})
}

// elapsed is how long the running turn has run, as ZCode's mono clock shows
// it. The label follows the clock signal, so it changes once a second rather
// than remaking the transcript.
func (m *Model) elapsed() string {
	var seconds int64
	if m.Now != nil {
		seconds = m.Now.Get()
	}
	if seconds < 0 {
		seconds = 0
	}
	return workDuration(time.Duration(seconds)*time.Second, true)
}

// elapsedStart is when the running turn began: its last user message's time.
// Without timestamps the clock has nothing to count from.
func (m *Model) elapsedStart() (time.Time, bool) {
	msgs := m.Projection.Peek().Messages
	if len(msgs) != m.runSeen {
		// A guide message starts the clock again, as ZCode's work segments do.
		m.runSeen = len(msgs)
		m.runStart = time.Time{}
		for i := len(msgs) - 1; i >= 0; i-- {
			if msgs[i].Role == core.RoleUser {
				m.runStart = msgs[i].CreatedAt
				break
			}
		}
	}
	return m.runStart, !m.runStart.IsZero()
}

// resetClock makes the next frame find the running turn's start anew.
func (m *Model) resetClock() {
	m.runStart = time.Time{}
	m.runSeen = -1
}

// workDuration writes a duration the way ZCode does: at most two units, in
// the interface's language, with the seconds rounded up on a finished turn.
func workDuration(d time.Duration, running bool) string {
	if d < 0 {
		d = 0
	}
	total := int(d / time.Second)
	if !running {
		total = int((d + 500*time.Millisecond) / time.Second)
		if total < 1 {
			total = 1
		}
	}
	if running {
		// ZCode's running clock counts whole seconds and writes the minutes
		// even at zero once an hour has passed.
		hours := total / 3600
		minutes := (total % 3600) / 60
		seconds := total % 60
		if hours > 0 {
			return locales.ConvDurationHoursMinutesSeconds(itoa(hours), itoa(minutes), itoa(seconds))
		}
		if minutes > 0 {
			return locales.ConvDurationMinutesSeconds(itoa(minutes), itoa(seconds))
		}
		return locales.ConvDurationSeconds(itoa(seconds))
	}
	days := total / 86400
	hours := (total % 86400) / 3600
	minutes := (total % 3600) / 60
	seconds := total % 60
	switch {
	case days > 0:
		return locales.ConvDurationDaysHours(itoa(days), itoa(hours))
	case hours > 0:
		return locales.ConvDurationHoursMinutes(itoa(hours), itoa(minutes))
	case minutes > 0:
		return locales.ConvDurationMinutesSeconds(itoa(minutes), itoa(seconds))
	}
	return locales.ConvDurationSeconds(itoa(seconds))
}

// describeTool maps a call's arguments and state to the summary ZCode shows.
// Unknown tools fall back to their model-facing name and compact arguments.
func describeTool(call *core.ToolCall, state string) toolSummary {
	running := state == "running"
	if call == nil {
		return toolSummary{icon: icon.Wrench}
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
	summary := toolSummary{icon: icon.Component}
	switch call.Name {
	case "read":
		summary = toolSummary{label: locales.ConvToolReadDone(), detail: baseName(str("file_path")), icon: icon.Search,
			file: true, category: "explore"}
		if running {
			summary.label = locales.ConvToolReadRunning()
		}
	case "write":
		summary = toolSummary{label: locales.ConvToolWriteDone(), detail: baseName(str("file_path")), icon: icon.Pencil,
			file: true, toggle: true, category: "change"}
		if running {
			summary.label = locales.ConvToolWriteRunning()
		}
	case "edit":
		summary = toolSummary{label: locales.ConvToolEditDone(), detail: baseName(str("file_path")), icon: icon.Pencil,
			file: true, toggle: true, category: "change"}
		if running {
			summary.label = locales.ConvToolEditRunning()
		}
	case "shell":
		summary = toolSummary{label: locales.ConvToolDone(), detail: firstLine(str("command")), icon: icon.SquareTerminal,
			detailTone: toneSubtlest, toggle: true, category: "run"}
		if running {
			summary.label = locales.ConvToolRunningLabel()
		}
	case "glob":
		summary = toolSummary{label: locales.ConvToolSearchDone(), detail: str("pattern"), icon: icon.Search,
			category: "explore"}
		if running {
			summary.label = locales.ConvToolSearchRunning()
		}
	case "grep":
		detail := str("pattern")
		if path := str("path"); path != "" {
			detail += " · " + path
		}
		summary = toolSummary{label: locales.ConvToolSearchDone(), detail: detail, icon: icon.Search,
			category: "explore"}
		if running {
			summary.label = locales.ConvToolSearchRunning()
		}
	case "fetch":
		summary = toolSummary{label: locales.ConvToolFetch(), detail: str("url"), icon: icon.Globe,
			category: "explore"}
		if running {
			summary.label = locales.ConvToolFetchRunning()
		}
	case "skill":
		summary = toolSummary{label: locales.ConvToolSkill(), detail: str("name"), icon: icon.Sparkles, toggle: true}
		if running {
			summary.label = locales.ConvToolSkillRunning()
		}
	case "memory":
		summary = toolSummary{label: locales.ConvToolMemory(), detail: trimSpace(str("action") + " " + str("name")),
			icon: icon.Brain, toggle: true}
	case "task":
		summary = toolSummary{label: locales.ConvToolTask(), detail: firstLine(str("prompt")), icon: icon.Fork, toggle: true}
	case "ask":
		summary = toolSummary{label: locales.ConvToolAsk(), detail: firstLine(str("question")), icon: icon.Help, toggle: true}
	case "plan":
		summary = toolSummary{label: locales.ConvToolPlan(), detail: firstLine(str("plan")), icon: icon.NotepadText, toggle: true}
	case "todo":
		summary = toolSummary{label: locales.ConvToolTodo(), detail: "", icon: icon.Check, toggle: true}
	default:
		summary = toolSummary{
			label: call.Name, detail: strings.ReplaceAll(trimSpace(string(call.Args)), "\n", " "),
			icon: icon.Wrench, toggle: true,
		}
	}
	switch state {
	case "failed":
		summary.status = locales.ConvToolFailed()
	case "interrupted":
		summary.status = locales.ConvToolInterrupted()
	case "pending":
		summary.status = locales.ConvToolPending()
	}
	return summary
}

// toolCategory is the summary count a tool belongs to, as ZCode's groups see
// it: a tool outside these families breaks a group.
func toolCategory(name string) string {
	switch name {
	case "read", "glob", "grep", "fetch":
		return "explore"
	case "shell":
		return "run"
	case "write", "edit":
		return "change"
	}
	return ""
}

// toolPath is the file a change tool touched, for the group's file count.
func toolPath(call *core.ToolCall) string {
	if call == nil {
		return ""
	}
	args := map[string]any{}
	_ = json.Unmarshal(call.Args, &args)
	path, _ := args["file_path"].(string)
	return trimSpace(path)
}

// groupStatistics is the line a summary group heads with: what the tools did,
// in ZCode's wording and order, over the icon of the most telling one.
func groupStatistics(items []turnItem, completed bool) (string, icon.Name) {
	explore, run, unresolved := 0, 0, 0
	files := map[string]bool{}
	for _, item := range items {
		if item.kind != "tool" || item.toolCall == nil {
			continue
		}
		switch toolCategory(item.toolCall.Name) {
		case "explore":
			explore++
		case "run":
			run++
		case "change":
			if path := toolPath(item.toolCall); path != "" {
				files[path] = true
			} else {
				unresolved++
			}
		}
	}
	name := icon.Brain
	switch {
	case len(files) > 0 || unresolved > 0:
		name = icon.Pencil
	case run > 0:
		name = icon.SquareTerminal
	case explore > 0:
		name = icon.Search
	}
	var parts []string
	pick := func(n int, one, other func(string) string) string {
		if n == 1 {
			return one(itoa(n))
		}
		return other(itoa(n))
	}
	if explore > 0 {
		if completed {
			parts = append(parts, pick(explore, locales.ConvGroupExploreDoneOne, locales.ConvGroupExploreDoneOther))
		} else {
			parts = append(parts, pick(explore, locales.ConvGroupExploreOne, locales.ConvGroupExploreOther))
		}
	}
	if run > 0 {
		if completed {
			parts = append(parts, pick(run, locales.ConvGroupRunDoneOne, locales.ConvGroupRunDoneOther))
		} else {
			parts = append(parts, pick(run, locales.ConvGroupRunOne, locales.ConvGroupRunOther))
		}
	}
	if n := len(files); n > 0 {
		if completed {
			parts = append(parts, pick(n, locales.ConvGroupChangeDoneOne, locales.ConvGroupChangeDoneOther))
		} else {
			parts = append(parts, pick(n, locales.ConvGroupChangeOne, locales.ConvGroupChangeOther))
		}
	}
	if unresolved > 0 {
		if completed {
			parts = append(parts, pick(unresolved, locales.ConvGroupUnresolvedDoneOne, locales.ConvGroupUnresolvedDoneOther))
		} else {
			parts = append(parts, pick(unresolved, locales.ConvGroupUnresolvedOne, locales.ConvGroupUnresolvedOther))
		}
	}
	if len(parts) == 0 {
		return locales.ConvReasoning(), icon.Brain
	}
	return strings.Join(parts, locales.ConvGroupSeparator()), name
}

// loadingOrb paints ZCode's running indicator: 105 points on a turning
// sphere, every third one showing, which every 8.24 seconds folds into a "Z"
// and back. It rests as the Z when the desktop asks for less motion.
func (m *Model) loadingOrb() {
	t := theme.T()
	ink := t.Color.Accent.Solid
	sphere, targets := orbSphere(), orbZTargets()
	box := ui.Box().Style(style.Width(20), style.Height(20), style.NoShrink(true), style.Overflow(style.Visible))
	var started time.Time
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		now := p.Now()
		if started.IsZero() {
			started = now
		}
		reduced := p.ReduceMotion()
		if !reduced {
			p.RepaintNext()
		}
		elapsed := float64(now.Sub(started)) / float64(time.Millisecond)
		morph := 0.0
		if !reduced {
			phase := math.Mod(elapsed, 8240)
			switch {
			case phase < 5000:
				morph = 0
			case phase < 6296:
				morph = easeOrb((phase - 5000) / 1296)
			case phase < 7160:
				morph = 1
			case phase < 7952:
				morph = 1 - easeOrb((phase-7160)/792)
			}
		} else {
			morph = 1
		}
		angle := elapsed / 2500 * 2 * math.Pi
		cos, sin := math.Cos(angle), math.Sin(angle)
		for i := 0; i < orbPoints; i++ {
			point := sphere[i]
			sx, sy, sz := point[0], point[1], point[2]
			orbX := 10 + 8.5*(sx*cos+sz*sin)
			orbY := 10 - 8.5*sy
			depth := (-sx*sin + sz*cos + 1) / 2
			opacity := 0.0
			if i%3 == 0 {
				opacity = 0.35 + 0.6*depth
			}
			target, hasTarget := targets[i]
			zx, zy := orbX, orbY
			if hasTarget {
				zx, zy = target[0], target[1]
			}
			stagger := morph
			if morph != 0 && morph != 1 {
				stagger = math.Max(0, math.Min(1, morph+(float64(i)/orbPoints-0.5)*0.06))
			}
			dx, dy := zx-orbX, zy-orbY
			length := math.Hypot(dx, dy)
			if length == 0 {
				length = 1
			}
			sign := 1.0
			if i%2 == 0 {
				sign = -1
			}
			arc := math.Sin(math.Pi*stagger) * 0.45 * sign
			x := orbX + dx*stagger - (dy/length)*arc
			y := orbY + dy*stagger + (dx/length)*arc
			reveal := 0.0
			if hasTarget {
				reveal = 1
			}
			a := opacity + (reveal-opacity)*stagger
			if a < 0.005 {
				continue
			}
			p.Fill(ui.Rect{X: r.X + float32(x) - 0.5, Y: r.Y + float32(y) - 0.5, W: 1, H: 1}, ink.Alpha(float32(a)), 0.5)
		}
	})
}

// orbPoints is how many circles ZCode's orb draws.
const orbPoints = 105

// orbSphere is the Fibonacci sphere the orb starts as.
func orbSphere() [orbPoints][3]float64 {
	var out [orbPoints][3]float64
	for i := range out {
		y := 1 - (float64(i)/float64(orbPoints-1))*2
		radius := math.Sqrt(math.Max(0, 1-y*y))
		theta := math.Pi * (3 - math.Sqrt(5)) * float64(i)
		out[i] = [3]float64{math.Cos(theta) * radius, y, math.Sin(theta) * radius}
	}
	return out
}

// orbZTargets is where each point lands in the Z, in the 20 DIP view box:
// ZCode's glyph points spread across the sphere's indices.
func orbZTargets() map[int][2]float64 {
	glyph := [][2]float64{
		{3, 4}, {5, 4}, {7, 4}, {9, 4}, {13, 4}, {15, 4}, {17, 4},
		{11, 6}, {13, 6}, {15, 6},
		{9, 8}, {11, 8}, {13, 8},
		{9, 10}, {11, 10},
		{7, 12}, {9, 12}, {11, 12},
		{5, 14}, {7, 14}, {9, 14},
		{3, 16}, {5, 16}, {7, 16}, {11, 16}, {13, 16}, {15, 16}, {17, 16},
	}
	out := make(map[int][2]float64, len(glyph))
	for i, point := range glyph {
		out[i*orbPoints/len(glyph)] = point
	}
	return out
}

// easeOrb is the orb's morph curve, as ZCode's easeOrbMorph.
func easeOrb(t float64) float64 {
	if t < 0.5 {
		return 4 * t * t * t
	}
	return 1 - math.Pow(-2*t+2, 3)/2
}

// toolDetail is the folded body: a registered renderer for this tool or
// display kind when one exists, otherwise ZCode's tool card: the command for
// a shell call over its output, or the result alone, in the panel surface.
func (m *Model) toolDetail(b block) {
	t := theme.T()
	// A registered renderer draws above the card; it never replaces it. A
	// contribution that renders nothing must not leave an empty fold, which is
	// how opening a tool row could show nothing at all.
	if m.Slot != nil && b.toolCall != nil {
		values := map[string]string{
			"tool.name": b.toolCall.Name, "tool.call": string(b.toolCall.ID),
			"tool.display": "",
		}
		if b.toolResult != nil {
			values["tool.display"] = displayKind(b.toolResult.Display)
			values["tool.display_json"] = string(b.toolResult.Display)
		}
		_ = m.Slot(contract.SlotToolRenderer, values)
	}
	card := ui.Column().Style(
		style.Width(style.Fill), style.Padding(t.Space.Px12, t.Space.Px16), style.Gap(t.Space.Px12),
		style.Radius(t.Radius.Card), style.BorderWidth(t.Border.Hairline), style.BorderColor(rowBorder(t)),
		style.Background(t.Color.Bg.Surface), style.Margin(0, 0, t.Space.Px8, 0),
	)
	card.Children(func() {
		if b.toolCall != nil && b.toolCall.Name == "shell" {
			command := shellCommand(b.toolCall)
			if command != "" {
				m.commandLine(command)
			}
		}
		if b.toolResult == nil {
			comp.Text(comp.TextProps{Text: locales.ConvToolWaiting(), Style: rowText(t), Color: t.Color.Fg.Subtle})
			return
		}
		if trimSpace(resultText(b.toolResult)) == "" {
			comp.Text(comp.TextProps{Text: locales.ConvToolNoOutput(), Style: rowText(t), Color: t.Color.Fg.Subtle})
			return
		}
		ui.ScrollView().Style(style.MaxHeight(FoldOutputHeight)).Children(func() {
			comp.Text(comp.TextProps{
				Text: resultText(b.toolResult), Style: codeRow(t), Color: t.Color.Fg.Subtle, Selectable: true,
			})
		})
	})
}

// FoldOutputHeight caps a tool card's output at ZCode's five lines.
const FoldOutputHeight float32 = 100

// commandLine is ZCode's command block: a shell prompt and the command in the
// mono face, three lines tall until the user asks for the rest.
func (m *Model) commandLine(command string) {
	t := theme.T()
	row := ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space.Px8), style.Align(style.Start))
	row.Children(func() {
		comp.Text(comp.TextProps{Text: "$", Style: codeRow(t), Color: t.Color.Fg.Subtle})
		ui.ScrollView().Style(style.Grow(1), style.MaxHeight(FoldCommandHeight)).Children(func() {
			comp.Text(comp.TextProps{Text: command, Style: codeRow(t), Color: t.Color.Fg.Default, Selectable: true})
		})
	})
}

// FoldCommandHeight caps a command at ZCode's three lines.
const FoldCommandHeight float32 = 60

// shellCommand is the command a shell call runs, for its detail card.
func shellCommand(call *core.ToolCall) string {
	args := map[string]any{}
	_ = json.Unmarshal(call.Args, &args)
	command, _ := args["command"].(string)
	return trimSpace(command)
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
func (m *Model) pendingInteractions() {
	ui.Dynamic(func() {
		pending := m.Projection.Get().Pending
		if len(pending) == 0 {
			return
		}
		t := theme.T()
		m.strip(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space.Px6)).Children(func() {
				for i := range pending {
					InteractionCard(pending[i], m.OnRespond, m.Drafts)
				}
			})
		})
	})
}

// InteractionCard renders an approval, a question, a plan review or an MCP
// elicitation. It is exported so a card can be tested on its own.
func InteractionCard(in core.Interaction, onRespond func(core.InteractionID, core.Response), drafts *InteractionDrafts) {
	t := theme.T()
	card := ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space.Px6), style.Padding(t.Space.Px12), style.Radius(t.Radius.Card), style.Background(t.Color.Bg.Raised), style.BorderWidth(t.Border.Hairline), style.BorderColor(t.Color.Border.Default))
	card.Children(func() {
		head := ui.Row().Style(style.Gap(t.Space.Px6), style.Align(style.Center))
		head.Children(func() {
			comp.Icon(comp.IconProps{Name: icon.ShieldAlert, Size: t.Size.IconSM, Color: t.Color.Warning.Solid})
			title := locales.ConvNeedsConfirmation()
			if in.Kind != core.InteractionApproval {
				title = locales.ConvNeedsAnswer()
			}
			comp.Text(comp.TextProps{Text: title, Style: t.Text.BodyStrong, Color: t.Color.Fg.Default})
		})
		if in.Expired {
			comp.Text(comp.TextProps{
				Text: locales.ConvInteractionExpired(), Style: t.Text.Caption, Color: t.Color.Warning.Fg,
			})
		}
		switch in.Kind {
		case core.InteractionQuestion:
			var req core.QuestionRequest
			if err := json.Unmarshal(in.Payload, &req); err != nil {
				comp.Text(comp.TextProps{Text: locales.ConvBadQuestion(), Style: t.Text.Caption, Color: t.Color.Danger.Fg})
				return
			}
			comp.Text(comp.TextProps{Text: req.Question, Style: t.Text.Body, Color: t.Color.Fg.Default})
			ui.Row().Style(style.Gap(t.Space.Px6)).Children(func() {
				for _, option := range req.Options {
					answer := option
					b := comp.Button(comp.ButtonProps{Label: answer, Variant: comp.Secondary, Size: comp.SizeSM})
					b.OnClick(func() {
						if onRespond == nil {
							return
						}
						raw, _ := json.Marshal(core.QuestionResponse{Answer: answer})
						onRespond(in.ID, core.Response{Answered: true, Data: raw})
					})
				}
			})
			return
		case core.InteractionElicitation:
			elicitationCard(in, onRespond, drafts)
			return
		case core.InteractionPlanReview:
			var req core.PlanReviewRequest
			if err := json.Unmarshal(in.Payload, &req); err != nil {
				comp.Text(comp.TextProps{Text: locales.ConvBadPlan(), Style: t.Text.Caption, Color: t.Color.Danger.Fg})
				return
			}
			comp.Text(comp.TextProps{Text: req.Plan, Style: t.Text.Body, Color: t.Color.Fg.Default})
			ui.Row().Style(style.Gap(t.Space.Px6)).Children(func() {
				deny := comp.Button(comp.ButtonProps{Label: locales.ConvReject(), Variant: comp.Secondary, Size: comp.SizeSM})
				deny.OnClick(func() {
					if onRespond == nil {
						return
					}
					raw, _ := json.Marshal(core.PlanReviewResponse{Approved: false})
					onRespond(in.ID, core.Response{Answered: true, Data: raw})
				})
				allow := comp.Button(comp.ButtonProps{Label: locales.ConvApprovePlan(), Variant: comp.Primary, Size: comp.SizeSM})
				allow.OnClick(func() {
					if onRespond == nil {
						return
					}
					raw, _ := json.Marshal(core.PlanReviewResponse{Approved: true})
					onRespond(in.ID, core.Response{Answered: true, Data: raw})
				})
			})
			return
		}
		if in.Kind != core.InteractionApproval {
			comp.Text(comp.TextProps{Text: string(in.Payload), Style: t.Text.Caption, Color: t.Color.Fg.Muted})
			return
		}
		var req core.ApprovalRequest
		if err := json.Unmarshal(in.Payload, &req); err != nil {
			comp.Text(comp.TextProps{Text: locales.ConvBadApproval(), Style: t.Text.Caption, Color: t.Color.Danger.Fg})
			return
		}
		for _, item := range req.Items {
			row := ui.Row().Style(style.Gap(t.Space.Px6), style.Align(style.Center))
			row.Children(func() {
				comp.Text(comp.TextProps{Text: item.Title, Style: t.Text.Body, Color: t.Color.Fg.Default}).Style(style.Grow(1))
				if item.Effects != "" {
					comp.Badge(comp.BadgeProps{Label: item.Effects, Tone: comp.RoleWarning})
				}
			})
		}
		ui.Row().Style(style.Gap(t.Space.Px6), style.Align(style.Center), style.Wrap(true)).Children(func() {
			deny := comp.Button(comp.ButtonProps{Label: locales.ConvRejectAll(), Variant: comp.Secondary, Size: comp.SizeSM})
			deny.OnClick(func() {
				if onRespond != nil {
					onRespond(in.ID, approvalResponse(req, false, false, false))
				}
			})
			stop := comp.Button(comp.ButtonProps{Label: locales.ConvDenyStop(), Variant: comp.Ghost, Size: comp.SizeSM})
			stop.OnClick(func() {
				if onRespond != nil {
					onRespond(in.ID, approvalResponse(req, false, false, true))
				}
			})
			always := comp.Button(comp.ButtonProps{Label: locales.ConvAlwaysAllow(), Variant: comp.Secondary, Size: comp.SizeSM})
			always.OnClick(func() {
				if onRespond != nil {
					onRespond(in.ID, approvalResponse(req, true, true, false))
				}
			})
			allow := comp.Button(comp.ButtonProps{Label: locales.ConvAllowAll(), Variant: comp.Primary, Size: comp.SizeSM})
			allow.OnClick(func() {
				if onRespond != nil {
					onRespond(in.ID, approvalResponse(req, true, false, false))
				}
			})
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
