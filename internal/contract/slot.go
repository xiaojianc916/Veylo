// owner: workbench/slot

package contract

import "context"

// SlotID names a place in the interface that several modules may extend. The
// region's owner declares the ID; contributions and ranking are described in
// workbench/slot.
type SlotID string

// The slot table. Adding a slot is a contract change: its owner, kind and
// cardinality must be documented here and in the design system docs.
const (
	// shell.sidebar.section holds the sections of the sidebar: thread lists,
	// projects, plugin panels. workbench/shell owns it.
	SlotSidebarSection SlotID = "shell.sidebar.section"
	// shell.sidebar.footer holds the footer entries, overflow beyond three.
	SlotSidebarFooter SlotID = "shell.sidebar.footer"
	// shell.statusbar.item holds status items, split into leading and
	// trailing groups.
	SlotStatusbarItem SlotID = "shell.statusbar.item"
	// shell.dock.panel holds dock panels, presented as tabs.
	SlotDockPanel SlotID = "shell.dock.panel"
	// route.page holds the page for each route path, one contribution per
	// path.
	SlotRoutePage SlotID = "route.page"

	// conv.composer.toolbar holds the buttons around the composer, in
	// leading and trailing groups.
	SlotComposerToolbar SlotID = "conv.composer.toolbar"
	// conv.composer.mention is a data slot: mention candidates.
	SlotComposerMention SlotID = "conv.composer.mention"
	// conv.composer.slash is a data slot: slash commands.
	SlotComposerSlash SlotID = "conv.composer.slash"
	// conv.composer.attachment is a data slot: attachment sources.
	SlotComposerAttachment SlotID = "conv.composer.attachment"
	// conv.thread.header.action holds thread header actions, overflow beyond
	// three.
	SlotThreadHeaderAction SlotID = "conv.thread.header.action"
	// conv.message.action holds message actions, overflow beyond four.
	SlotMessageAction SlotID = "conv.message.action"
	// conv.tool.renderer holds one renderer per tool or display kind.
	SlotToolRenderer SlotID = "conv.tool.renderer"

	// settings.page holds setting pages, rendered or schema-generated.
	SlotSettingsPage SlotID = "settings.page"
)

// Slot groups a contribution may belong to. A contribution naming an
// undeclared group is rejected.
const (
	GroupLeading  = "leading"
	GroupTrailing = "trailing"
	GroupMain     = "main"

	// The settings page slot's groups, in navigation order.
	GroupSettingsApp        = "settings.app"
	GroupSettingsExtensions = "settings.extensions"
	GroupSettingsSystem     = "settings.system"
)

// Context keys are the only inputs a slot's When expression may read. The
// owning module sets them each frame.
const (
	CtxThreadActive    = "thread.active"
	CtxThreadRunning   = "thread.running"
	CtxThreadEmpty     = "thread.empty"
	CtxWorkspaceOpen   = "workspace.open"
	CtxWorkspaceGit    = "workspace.isGit"
	CtxWorkspaceTrust  = "workspace.trusted"
	CtxComposerFocused = "composer.focused"
	CtxComposerEmpty   = "composer.empty"
	CtxDockOpen        = "dock.open"
	CtxDevBuild        = "app.dev"
)

// MentionQuery asks a provider for candidates.
type MentionQuery struct {
	// Text is what the user typed after the @ sign.
	Text      string
	Thread    ThreadID
	Workspace WorkspaceID
	Limit     int
}

type Mention struct {
	// Kind lets the owner group candidates; providers use their own names.
	Kind string
	// ID identifies the candidate for Resolve.
	ID    string
	Label string
	// Detail is secondary text, such as a path.
	Detail string
	// Icon is an icon name from the design system, when the provider knows one.
	Icon string
}

// Attachment is what a resolved mention inserts.
type Attachment struct {
	// Path is a file path, when the attachment is a file.
	Path string
	// Text is literal text to insert, when it is not a file.
	Text string
	// MIME describes embedded content.
	MIME string
}

// MentionProvider is implemented by a data-slot contributor. Owners call it on
// a background goroutine and cancel ctx when the query changes.
type MentionProvider interface {
	Suggest(ctx context.Context, q MentionQuery) ([]Mention, error)
	Resolve(ctx context.Context, m Mention) (Attachment, error)
}

type SlashQuery struct {
	Prefix string
	Thread ThreadID
}

type SlashCommand struct {
	Name        string
	Description string
	// Insert is the text inserted; empty uses "/name ".
	Insert string
	// Action, when set, runs instead of inserting text: a command that opens a
	// page or calls a host action is not something the model should receive as
	// a message.
	Action func()
}

type SlashProvider interface {
	Commands(ctx context.Context, q SlashQuery) ([]SlashCommand, error)
}

// AttachmentSource supplies attachments other than files, such as clipboard
// images.
type AttachmentSource interface {
	// Label names the source in the attachment menu.
	Label() string
	// Pick asks the user, through the source's own UI, for one attachment.
	Pick(ctx context.Context) (Attachment, error)
}

// TextOrPath is what inserting an attachment should add to the draft: the file
// path when there is one, otherwise the literal text.
func (a Attachment) TextOrPath() string {
	if a.Path != "" {
		return a.Path
	}
	return a.Text
}
