// Package view renders a conversation: the timeline, tool cards, interaction
// cards and the composer. It is a pure function of a Model that the app updates
// from session projections; no IO or actor calls from inside the frame, only
// callbacks the app wires to the conversation module and the broker.
package view

import (
	"encoding/json"
	"strings"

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
		Notice:          ui.NewSignal(""),
		Empty:           ui.NewSignal(""),
		Interrupted:     ui.NewSignal(false),
		ChatRev:         ui.NewSignal[uint64](0),
		ComposerRev:     ui.NewSignal[uint64](0),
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
			m.chrome()
			m.pendingInteractions()
			ui.Box().Style(style.Grow(1), style.Width(style.Fill)).Children(func() {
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
		ui.Spacer()
		if m.Slot != nil {
			for _, action := range m.Slot(contract.SlotThreadHeaderAction, nil) {
				_ = action
			}
		}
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
	// The list owns the whole card, not just the reading column: a wheel over
	// either gutter scrolls the transcript, as it does in ZCode. Each row
	// centers its own content on ContentWidth.
	ui.Box().Style(style.Grow(1), style.Width(style.Fill)).Children(func() {
		list := ui.List(rows, func(b block) string { return b.key }, func(b block, _ ui.ListRow) {
			m.blockRow(b)
		}).Style(
			style.Width(style.Fill), style.Height(style.Fill),
			style.Gap(WorkGap),
			style.PaddingBottom(func() float32 { return m.dockHeight() + DockGap }),
		)
		list.FollowEnd()
		if m.Scroll != nil {
			list.TrackScroll(m.Scroll)
		}
		// Visible is (0, -1) until the list has laid out once; until then the
		// control stays hidden rather than flashing.
		m.jumpToLatest(list)
	})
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
	live       bool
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
	msgs := m.Projection.Get().Messages
	for _, msg := range msgs {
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
				// A committed message is complete: the caret belongs to the
				// live row only, or a step already persisted would still
				// reveal while its tools run.
				pieces := m.splitBlocks(key, part.Text)
				for si, piece := range pieces {
					add(block{
						kind: "text", key: key + "#" + itoa(si), msgID: msg.ID, role: msg.Role,
						text: piece.text, first: first,
						code: piece.code, codeLang: piece.lang, codeLines: piece.lines,
					})
					first = false
				}
			case core.PartReasoning:
				if part.Text == "" {
					continue
				}
				add(block{kind: "reasoning", key: key, msgID: msg.ID, role: msg.Role, text: part.Text, first: first})
				first = false
			case core.PartToolCall:
				if part.Call == nil {
					continue
				}
				add(block{
					kind: "tool", key: key, msgID: msg.ID, role: msg.Role, first: first,
					toolCall: part.Call, toolResult: findResult(msg, part.Call.ID),
				})
				first = false
			}
		}
	}
	if m.Busy.Get() {
		thinking := m.liveReasoning() != ""
		if thinking {
			add(block{kind: "reasoning", key: "live-reasoning", role: core.RoleAssistant, live: true})
		}
		if m.liveText() != "" {
			add(block{kind: "text", key: "live", role: core.RoleAssistant, live: true})
		} else if !thinking {
			// Before the first token the transcript is otherwise unchanged, so
			// the turn has to announce itself; a silent wait reads as a
			// dropped request, especially while retries back off. A streaming
			// thought already announces it.
			add(block{kind: "busy", key: "busy"})
		}
	}
	return out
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

// blockRow lays a row across the whole scroll viewport and centers its
// content on the reading column. Keeping the row full width is what makes a
// wheel over either gutter scroll the transcript.
func (m *Model) blockRow(b block) {
	t := theme.T()
	var top float32
	if b.first {
		top = TurnTopGap
	}
	// The list's gap is the tight work-items gap; a flow item adds the rest
	// of ZCode's 20 DIP above itself.
	if b.gap > WorkGap {
		top += b.gap - WorkGap
	}
	ui.Row().Style(style.Width(style.Fill)).Children(func() {
		ui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(ContentWidth), style.Margin(0, style.AutoMargin), style.Padding(top, t.Space.Px24, 0, t.Space.Px24)).Children(func() {
			m.blockBody(b)
		})
	})
}

func (m *Model) blockBody(b block) {
	t := theme.T()
	switch b.kind {
	case "text":
		if b.role == core.RoleUser {
			ui.Row().Style(style.Width(style.Fill)).Children(func() {
				ui.Spacer()
				bubble := ui.Column().Style(style.MaxWidth(UserBubbleWidth), style.Padding(t.Space.Px12, t.Space.Px16), style.Background(t.Color.Bg.Sunken), style.Radius(t.Radius.Card, t.Space.Px4, t.Radius.Card, t.Radius.Card))
				bubble.Children(func() {
					comp.Text(comp.TextProps{
						Text: b.text, Style: t.Text.Body, Color: t.Color.Fg.Default, Selectable: true,
					})
					m.messageActions(b.msgID, b.role)
				})
			})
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
			m.messageActions(b.msgID, b.role)
			return
		}
		pattern.MarkdownView(pattern.MarkdownProps{
			Source: b.text, OnLink: m.OnLink,
		})
		m.messageActions(b.msgID, b.role)
	case "busy":
		ui.Row().Style(style.Gap(t.Space.Px8), style.Align(style.Center)).Children(func() {
			comp.Spinner(comp.SpinnerProps{Size: t.Size.IconMD})
			comp.Text(comp.TextProps{Text: locales.ConvThinking(), Style: t.Text.Body, Color: t.Color.Fg.Subtle})
		})
	case "reasoning":
		m.reasoningRow(b)
	case "tool":
		m.toolRow(b)
	}
}

// reasoningRow is ZCode's folded thought: a brain, the label, the last line
// while it streams, and a chevron that turns as the panel opens.
func (m *Model) reasoningRow(b block) {
	t := theme.T()
	open := m.fold(b.key)
	parts := ui.CollapsibleBase(open)
	trigger := parts.Trigger.Style(style.Gap(t.Space.Px8), style.Align(style.Center)).
		Label(locales.ConvReasoning())
	trigger.Children(func() {
		comp.Icon(comp.IconProps{Name: icon.Brain, Size: t.Size.IconMD, Color: t.Color.Fg.Subtle})
		comp.Text(comp.TextProps{Text: locales.ConvReasoning(), Style: t.Text.Body, Color: t.Color.Fg.Subtle})
		if b.live {
			// The live line is bound, not captured: it shows the newest line
			// the step wrote, without remaking the row on every token.
			line := func() string { return lastLine(m.liveReasoning()) }
			ui.Text(line).Style(style.FontSize(t.Text.Body.Size), style.LineHeight(t.Text.Body.LineHeight), style.TextColor(t.Color.Fg.Disabled), style.MaxLines(1), style.Grow(1))
		}
		comp.Icon(comp.IconProps{Name: icon.ChevronRight, Size: t.Size.IconMD, Color: t.Color.Fg.Subtle}).
			Style(style.Rotate(func() float32 {
				if open.Get() {
					return 90
				}
				return 0
			}))
	})
	parts.Panel(func(panel ui.Element) {
		panel.Style(style.PaddingTop(t.Space.Px12))
		ui.Column().Style(style.Margin(0, 0, 0, t.Space.Px8), style.Padding(0, 0, 0, t.Space.Px12), style.BorderColor(t.Color.Border.Default), style.BorderWidth(0, 0, 0, t.Border.Default)).Children(func() {
			ui.ScrollView().Style(style.MaxHeight(FoldHeight)).Children(func() {
				if b.live {
					ui.Text(func() string { return m.liveReasoning() }).Style(
						style.FontSize(t.Text.Body.Size), style.LineHeight(t.Text.Body.LineHeight),
						style.TextColor(t.Color.Fg.Subtle),
					).Selectable()
					return
				}
				comp.Text(comp.TextProps{
					Text: b.text, Style: t.Text.Body, Color: t.Color.Fg.Subtle, Selectable: true,
				})
			})
		})
	})
}

// toolRow is ZCode's compact tool summary. The details, including a failed
// result, are one click away in a bordered panel that scrolls at 240 DIP.
func (m *Model) toolRow(b block) {
	t := theme.T()
	info := describeTool(b.toolCall)
	open := m.fold(b.key)
	parts := ui.CollapsibleBase(open)
	trigger := parts.Trigger.Style(style.Gap(t.Space.Px8), style.Align(style.Center), style.MaxWidth(style.Percent(100))).
		Label(info.label)
	trigger.Children(func() {
		comp.Icon(comp.IconProps{Name: info.icon, Size: t.Size.IconMD, Color: t.Color.Fg.Subtle})
		comp.Text(comp.TextProps{Text: info.label, Style: t.Text.Body, Color: t.Color.Fg.Subtle})
		if info.detail != "" {
			comp.Text(comp.TextProps{Text: info.detail, Style: t.Text.Body, Color: t.Color.Fg.Disabled}).
				Style(style.MaxLines(1))
		}
		ui.Text(func() string { return m.toolStatus(b) }).Style(
			style.FontSize(t.Text.Body.Size), style.LineHeight(t.Text.Body.LineHeight),
			style.TextColor(m.toolStatusColor(b)),
		)
		comp.Icon(comp.IconProps{Name: icon.ChevronRight, Size: t.Size.IconMD, Color: t.Color.Fg.Subtle}).
			Style(style.Rotate(func() float32 {
				if open.Get() {
					return 90
				}
				return 0
			}))
	})
	parts.Panel(func(panel ui.Element) {
		panel.Style(style.PaddingTop(t.Space.Px8))
		m.toolDetail(b)
	})
}

func (m *Model) toolStatus(b block) string {
	if b.toolCall != nil {
		if status := m.Projection.Get().ToolStatus[b.toolCall.ID]; status == "interrupted" {
			return locales.ConvToolInterrupted()
		}
	}
	switch {
	case b.toolResult == nil && m.Busy.Get():
		return locales.ConvToolRunning()
	case b.toolResult == nil:
		return locales.ConvToolPending()
	case b.toolResult.IsError:
		return locales.ConvToolFailed()
	default:
		return locales.ConvToolDone()
	}
}

func (m *Model) toolStatusColor(b block) style.Color {
	t := theme.T()
	if b.toolResult != nil && b.toolResult.IsError {
		return t.Color.Danger.Fg
	}
	return t.Color.Fg.Subtle
}

// toolDetail is the folded body: a registered renderer for this tool or display
// kind when one exists, otherwise the tool's output.
func (m *Model) toolDetail(b block) {
	t := theme.T()
	if m.Slot != nil && b.toolCall != nil {
		values := map[string]string{
			"tool.name": b.toolCall.Name, "tool.call": string(b.toolCall.ID),
			"tool.display": "",
		}
		if b.toolResult != nil {
			values["tool.display"] = displayKind(b.toolResult.Display)
			values["tool.display_json"] = string(b.toolResult.Display)
		}
		if rendered := m.Slot(contract.SlotToolRenderer, values); len(rendered) > 0 {
			for _, el := range rendered {
				_ = el
			}
			return
		}
	}
	box := ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space.Px12), style.Gap(t.Space.Px8), style.Radius(t.Radius.Card), style.BorderWidth(t.Border.Hairline), style.BorderColor(t.Color.Border.Default), style.Background(t.Color.Bg.Surface))
	box.Children(func() {
		switch {
		case b.toolResult == nil:
			comp.Text(comp.TextProps{Text: locales.ConvToolWaiting(), Style: t.Text.Body, Color: t.Color.Fg.Subtle})
		case trimSpace(resultText(b.toolResult)) == "":
			comp.Text(comp.TextProps{Text: locales.ConvToolNoOutput(), Style: t.Text.Body, Color: t.Color.Fg.Subtle})
		default:
			color := t.Color.Fg.Muted
			if b.toolResult.IsError {
				color = t.Color.Danger.Fg
			}
			text := resultText(b.toolResult)
			lines := strings.Split(text, "\n")
			expanded := m.fold(b.key + ":full")
			ui.Dynamic(func() {
				hidden := 0
				// Ten lines over the plan's twenty: a large output is an artifact
				// by then, and the tail is what a failure usually needs.
				if full := expanded.Get(); !full && len(lines) > 20 {
					hidden = len(lines) - 20
					text = strings.Join(lines[hidden:], "\n")
				}
				ui.ScrollView().Style(style.MaxHeight(FoldHeight)).Children(func() {
					comp.Text(comp.TextProps{
						Text: text, Style: t.Text.Code, Color: color, Selectable: true,
					})
				})
				if hidden > 0 {
					more := comp.Button(comp.ButtonProps{
						Label: locales.ConvShowAllLines(itoa(len(lines))), Variant: comp.Ghost, Size: comp.SizeSM,
					})
					more.OnClick(func() { expanded.Set(true) })
				}
			})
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
