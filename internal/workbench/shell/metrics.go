package shell

// The shell's layout constants. They live here, not in the design system:
// 36 DIPs of chrome, a 280 DIP sidebar and a 560 DIP dock are product layout,
// not visual tokens, and features must not hard-code them.
const (
	// ChromeHeight is the title bar above the content.
	ChromeHeight float32 = 36
	// SidebarWidth is the sidebar's width.
	SidebarWidth float32 = 280
	// MainRadius rounds the main content card.
	MainRadius float32 = 16
	// OuterGap separates the cards from the window edge and each other.
	OuterGap float32 = 8
	// StatusBarHeight is the bottom status strip.
	StatusBarHeight float32 = 26
	// DockMinWidth and DockMaxWidth bound the resizable dock.
	DockMinWidth     float32 = 360
	DockMaxWidth     float32 = 900
	DockMainMinWidth float32 = 480
	// DockTabsHeight is the dock's tab strip.
	DockTabsHeight float32 = 40
	// SidebarFooterOverflow is how many footer items show before the rest
	// move into a menu.
	SidebarFooterOverflow = 3
	// StatusBarOverflow is the same for each status group.
	StatusBarOverflow = 4
)
