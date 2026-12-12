package contract

import "context"

type SlotID string

const (
	SlotSidebarSection SlotID = "shell.sidebar.section"
	SlotSidebarFooter  SlotID = "shell.sidebar.footer"
	SlotStatusbarItem  SlotID = "shell.statusbar.item"
	SlotDockPanel      SlotID = "shell.dock.panel"
	SlotRoutePage      SlotID = "route.page"

	SlotComposerToolbar    SlotID = "conv.composer.toolbar"
	SlotComposerMention    SlotID = "conv.composer.mention"
	SlotComposerSlash      SlotID = "conv.composer.slash"
	SlotComposerAttachment SlotID = "conv.composer.attachment"
	SlotThreadHeaderAction SlotID = "conv.thread.header.action"
	SlotMessageAction      SlotID = "conv.message.action"
	SlotToolRenderer       SlotID = "conv.tool.renderer"

	SlotSettingsPage SlotID = "settings.page"
)

const (
	GroupLeading  = "leading"
	GroupTrailing = "trailing"
	GroupMain     = "main"

	GroupSettingsApp        = "settings.app"
	GroupSettingsExtensions = "settings.extensions"
	GroupSettingsSystem     = "settings.system"
)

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

type MentionQuery struct {
	Text      string
	Thread    ThreadID
	Workspace WorkspaceID
	Limit     int
}

type Mention struct {
	Kind   string
	ID     string
	Label  string
	Detail string
	Icon   string
}

type Attachment struct {
	Path string
	Text string
	MIME string
}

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
	Insert      string
	Action      func()
}

type SlashProvider interface {
	Commands(ctx context.Context, q SlashQuery) ([]SlashCommand, error)
}

type AttachmentSource interface {
	Label() string
	Pick(ctx context.Context) (Attachment, error)
}

func (a Attachment) TextOrPath() string {
	if a.Path != "" {
		return a.Path
	}
	return a.Text
}
