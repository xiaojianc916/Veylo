package shell

// The shell's layout constants: product layout, not visual tokens, so features
// must not hard-code them.
const (
	// ChromeHeight is the title bar above the content.
	ChromeHeight float32 = 36
	// SidebarDefaultWidth is the sidebar's width until the user drags its edge.
	SidebarDefaultWidth float32 = 280
	// SidebarMinWidth and SidebarMaxWidth bound the resizable sidebar.
	SidebarMinWidth float32 = 220
	SidebarMaxWidth float32 = 360
	// SidebarSplitterHit is the grab area of the sidebar's edge, centred on it:
	// the reference takes eight divider widths.
	SidebarSplitterHit float32 = 8
	// MainRadius rounds the main content card.
	MainRadius float32 = 16
	// OuterGap separates the cards from the window edge and each other.
	OuterGap        float32 = 8
	StatusBarHeight float32 = 26
	// DockWidth is the auxiliary dock's default width.
	DockWidth float32 = 560
	// DockMinWidth and DockMaxWidth bound the resizable dock.
	DockMinWidth   float32 = 360
	DockMaxWidth   float32 = 900
	DockTabsHeight float32 = 40
	// SidebarFooterOverflow is how many footer items show before the rest
	// move into a menu.
	SidebarFooterOverflow = 3
	// StatusBarOverflow is the same for each status group.
	StatusBarOverflow = 4
	// IconButton is the square size of a shell icon button.
	IconButton float32 = 28
	// IconButtonSmall is the compact variant used in dense rows.
	IconButtonSmall float32 = 24
	// ChromeButtonWidth is a window-control cell in the title bar.
	ChromeButtonWidth float32 = 46
	DockTabHeight     float32 = 24
	// DockTabMinWidth and DockTabMaxWidth bound a tab; longer labels clip.
	DockTabMinWidth float32 = 96
	DockTabMaxWidth float32 = 176
	// DockTabClose is the close control a tab reveals under the pointer.
	DockTabClose float32 = 16
	// DockLauncherWidth is the centred launcher column, and
	// DockLauncherRowHeight is one pane offer in it.
	DockLauncherWidth     float32 = 320
	DockLauncherRowHeight float32 = 40
)
