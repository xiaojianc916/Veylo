package app

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"poietica/internal/agent"
	"poietica/internal/domain"
)

// The right auxiliary dock mirrors Poietica's `AuxiliaryDock`: a 40 DIP tab
// strip over a pane, a launcher when nothing is open, and a resize handle on
// the pane's left edge. It is per thread (Poietica's dock bookkeeping is per
// owner), so switching threads restores that thread's tabs.
const (
	dockDefaultWidth = 560
	dockMinWidth     = 280
	dockMaxWidth     = 800
	dockMainMinWidth = 360
)

type dockTab struct {
	ID    string
	Kind  string // chat, files, file, review, terminal, browser
	Title string
	Icon  string
	Path  string
}

type dockSet struct {
	Open   bool
	Active string
	Tabs   []dockTab
}

type dockState struct {
	Width           float32
	Fullscreen      bool
	MenuOpen        bool
	Sets            map[string]*dockSet
	Files           filesState
	Preview         previewState
	Browser         browserState
	Side            map[string]*sideChat
	HiddenSubagents map[string]bool
	AutoSubagents   map[string]bool
}

type filesState struct {
	Workspace string
	Entries   map[string][]fileEntry
	Loading   map[string]bool
	Errors    map[string]string
	Expanded  map[string]bool
	Selected  string
	Query     string
}

type fileEntry struct {
	Name string
	Path string
	Dir  bool
}

type previewState struct {
	Content map[string]string
	Error   map[string]string
	Loading map[string]bool
}

type browserState struct {
	View    *mygo.WebView
	Address string
	URL     string
	Error   string
}

type sideChat struct {
	ThreadID string
	Messages []domain.Message
	List     ui.ListState
	Draft    string
	Loading  bool
	Error    string
}

func newDockState() dockState {
	return dockState{
		Width: dockDefaultWidth,
		Sets:  map[string]*dockSet{},
		Files: filesState{
			Entries:  map[string][]fileEntry{},
			Loading:  map[string]bool{},
			Errors:   map[string]string{},
			Expanded: map[string]bool{},
		},
		Preview: previewState{
			Content: map[string]string{},
			Error:   map[string]string{},
			Loading: map[string]bool{},
		},
		Side:            map[string]*sideChat{},
		HiddenSubagents: map[string]bool{},
		AutoSubagents:   map[string]bool{},
	}
}

type dockOffer struct {
	Kind  string
	Title string
	Desc  string
	Icon  string
}

func dockOffers() []dockOffer {
	return []dockOffer{
		{"chat", "辅助对话", "在当前对话旁边问一个不动手的问题", "message-square"},
		{"files", "文件", "浏览工作区文件", "folder"},
		{"review", "审查", "查看未提交的改动", "git-diff"},
		{"terminal", "终端", "在工作区运行一次命令", "terminal"},
		{"browser", "浏览器", "在内置浏览器中打开网页", "globe"},
	}
}

func (a *App) dockOwner() string {
	if a.threadID == "" {
		return ""
	}
	if strings.HasPrefix(a.router.Path(), "/threads/") {
		return a.threadID
	}
	return ""
}

func (a *App) dockSet() *dockSet {
	owner := a.dockOwner()
	if owner == "" {
		return nil
	}
	set, ok := a.dock.Sets[owner]
	if !ok {
		set = &dockSet{}
		a.dock.Sets[owner] = set
	}
	return set
}

func (a *App) dockVisible() bool {
	set := a.dockSet()
	return set != nil && set.Open
}

func (a *App) toggleDock() {
	set := a.dockSet()
	if set == nil {
		return
	}
	set.Open = !set.Open
	if !set.Open {
		a.dock.Fullscreen = false
	}
	a.invalidate()
}

func (a *App) openDock(kind string) {
	owner := a.dockOwner()
	if owner == "" {
		return
	}
	switch kind {
	case "chat":
		a.ensureSideChat(owner)
	case "browser":
		a.ensureBrowser()
	}
	if kind == "files" {
		a.ensureFilesDir("")
	}
	if kind == "review" {
		a.ensureReviewLoaded()
	}
	if kind == "terminal" {
		a.terminalFocus = true
	}
	id := kind
	title, iconName := kind, "sparkles"
	for _, offer := range dockOffers() {
		if offer.Kind == kind {
			title, iconName = offer.Title, offer.Icon
			break
		}
	}
	a.activateTab(dockTab{ID: id, Kind: kind, Title: title, Icon: iconName})
}

func (a *App) activateTab(tab dockTab) {
	set := a.dockSet()
	if set == nil {
		return
	}
	if tab.Kind == "terminal" {
		a.terminalFocus = true
	}
	if tab.Kind == "chat" {
		if state := a.dock.Side[a.dockOwner()]; state != nil && state.ThreadID != "" {
			if messages, err := a.store.ListMessages(state.ThreadID); err == nil {
				state.Messages = messages
			}
		}
	}
	for _, existing := range set.Tabs {
		if existing.ID == tab.ID {
			set.Active = existing.ID
			set.Open = true
			a.invalidate()
			return
		}
	}
	set.Tabs = append(set.Tabs, tab)
	set.Active = tab.ID
	set.Open = true
	a.invalidate()
}

func (a *App) closeTab(id string) {
	set := a.dockSet()
	if set == nil {
		return
	}
	if strings.HasPrefix(id, "subagent:") {
		a.dock.HiddenSubagents[id] = true
	} else {
		next := set.Tabs[:0]
		for _, tab := range set.Tabs {
			if tab.ID != id {
				next = append(next, tab)
			}
		}
		set.Tabs = next
	}
	if set.Active == id {
		set.Active = ""
		remaining := a.allDockTabs(set)
		if n := len(remaining); n > 0 {
			set.Active = remaining[n-1].ID
		}
	}
	if len(a.allDockTabs(set)) == 0 {
		set.Open = true // stay on the launcher, as Poietica's dock does
		a.dock.Fullscreen = false
	}
	a.invalidate()
}

// allDockTabs merges the static panes with the live subagent group. Subagent
// tabs are engine sessions, not stored pane ids: they disappear from the
// strip only when the person closes them (hidden), never because a redraw
// forgot them.
func (a *App) allDockTabs(set *dockSet) []dockTab {
	if set == nil {
		return nil
	}
	tabs := append([]dockTab(nil), set.Tabs...)
	owner := a.dockOwner()
	if owner == "" {
		return tabs
	}
	for _, info := range a.engine.Subagents(owner) {
		id := "subagent:" + info.ID
		if a.dock.HiddenSubagents[id] {
			continue
		}
		tabs = append(tabs, dockTab{
			ID:    id,
			Kind:  "subagent",
			Title: info.Title,
			Icon:  "sparkles",
			Path:  info.ID,
		})
	}
	return tabs
}

// openSubagentTab brings one delegated investigation into the dock, as
// Poietica's openSubagentTab does from a tool card or the status panel.
func (a *App) openSubagentTab(agentID string) {
	set := a.dockSet()
	if set == nil || agentID == "" {
		return
	}
	id := "subagent:" + agentID
	delete(a.dock.HiddenSubagents, id)
	a.dock.AutoSubagents[id] = true
	set.Active = id
	set.Open = true
	a.invalidate()
}

// autoOpenSubagents surfaces the first running subagent. It runs on engine
// events, so a delegation is visible without hunting for the tool card.
func (a *App) autoOpenSubagents(owner string) {
	if owner == "" {
		return
	}
	for _, info := range a.engine.Subagents(owner) {
		if info.Status != agent.SubagentRunning {
			continue
		}
		id := "subagent:" + info.ID
		if a.dock.AutoSubagents[id] || a.dock.HiddenSubagents[id] {
			continue
		}
		a.openSubagentTab(info.ID)
	}
}

func (a *App) activeTab() (dockTab, bool) {
	set := a.dockSet()
	tabs := a.allDockTabs(set)
	if len(tabs) == 0 {
		return dockTab{}, false
	}
	for _, tab := range tabs {
		if tab.ID == set.Active {
			return tab, true
		}
	}
	return tabs[len(tabs)-1], true
}

// --- shell ------------------------------------------------------------------

func (a *App) rightDock(c *ui.Context) {
	p := a.style(c)
	set := a.dockSet()
	tabs := a.allDockTabs(set)
	ui.Column(c).Fill().Background(p.Ground).Radius(16).Clip().Children(func() {
		if set == nil || len(tabs) == 0 {
			a.dockLauncher(c, p)
			return
		}
		a.dockTabStrip(c, p, set)
		if tab, ok := a.activeTab(); ok {
			ui.Column(c).Grow(1).Children(func() { a.dockPane(c, p, tab) })
		} else {
			a.dockLauncher(c, p)
		}
	})
}

func (a *App) dockTabStrip(c *ui.Context, p *palette, set *dockSet) {
	ui.Row(c).Height(40).FillWidth().Padding(0, 16, 0, 12).Gap(4).
		AlignItems(ui.Center).Children(func() {
		ui.ScrollHorizontal(c).Grow(1).Children(func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				for _, tab := range a.allDockTabs(set) {
					tab := tab
					active := tab.ID == set.Active
					row := ui.Row(c).Height(24).MinWidth(96).MaxWidth(176).Radius(6).
						Padding(0, 2).Gap(2).AlignItems(ui.Center)
					if active || row.Hovered() {
						row.Background(p.DockTabActive)
					}
					row.Children(func() {
						selectTab := ui.ButtonBase(c).Height(24).Grow(1).Radius(4).
							Padding(0, 4).Gap(2).AlignItems(ui.Center).Label(tab.Title)
						color := p.TextMuted
						if active {
							// The active surface is the product's fixed #262626
							// in both themes, so the tab's ink stays light in
							// both as well.
							color = ui.Hex("#f2f2f2")
						} else if row.Hovered() {
							color = p.Text
						}
						selectTab.Children(func() {
							ui.Icon(c, icon(tab.Icon)).FontSize(14).TextColor(color)
							ui.Text(c, tab.Title).FontSize(12).TextColor(color).SingleLine().Grow(1)
						})
						selectTab.OnClick(func() {
							set.Active = tab.ID
							a.invalidate()
						})
						if row.Hovered() {
							closeButton := ui.ButtonBase(c).Size(16, 16).Radius(4).Center().
								Label("关闭标签页")
							closeButton.Children(func() {
								closeColor := p.TextMuted
								if active {
									closeColor = ui.Hex("#f2f2f2")
								}
								ui.Icon(c, icon("x")).FontSize(11).TextColor(closeColor)
							})
							closeButton.OnClick(func() { a.closeTab(tab.ID) })
						}
					})
				}
			})
		})
		a.dockPlusButton(c, p)
		a.dockFullscreenButton(c, p)
	})
}

func (a *App) dockPlusButton(c *ui.Context, p *palette) {
	button := ui.ButtonBase(c).Size(24, 24).Radius(6).Center().Label("新建标签页")
	if button.Hovered() || a.dock.MenuOpen {
		button.Background(p.DockTabActive)
	}
	button.Children(func() {
		ui.Icon(c, icon("plus")).FontSize(15).TextColor(p.TextMuted)
	})
	button.OnClick(func() { a.dock.MenuOpen = !a.dock.MenuOpen })
	ui.PopoverBase(c, button, &a.dock.MenuOpen, func(panel ui.Element) {
		panel.Background(p.Menu).Radius(12).Border(1, p.Border).Padding(6).
			Shadow(0, 2, 4, 0, ui.RGBA(0, 0, 0, 0.12)).
			Shadow(0, 12, 32, -8, ui.RGBA(0, 0, 0, 0.22))
		panel.Children(func() {
			for _, offer := range dockOffers() {
				offer := offer
				row := ui.ButtonBase(c).Height(32).FillWidth().Radius(8).Padding(0, 8).
					Gap(8).AlignItems(ui.Center).Label(offer.Title)
				if row.Hovered() {
					row.Background(p.MenuHover)
				}
				row.Children(func() {
					ui.Icon(c, icon(offer.Icon)).FontSize(14).TextColor(p.TextMuted)
					ui.Text(c, offer.Title).FontSize(12).TextColor(p.Text).Grow(1)
				})
				row.OnClick(func() {
					a.dock.MenuOpen = false
					a.openDock(offer.Kind)
				})
			}
		})
	})
}

func (a *App) dockFullscreenButton(c *ui.Context, p *palette) {
	label := "全屏显示"
	iconName := "maximize2"
	if a.dock.Fullscreen {
		label = "退出全屏"
		iconName = "minimize2"
	}
	button := ui.ButtonBase(c).Size(24, 24).Radius(6).Center().Label(label)
	if button.Hovered() || a.dock.Fullscreen {
		button.Background(p.DockTabActive)
	}
	button.Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(14).TextColor(p.TextMuted)
	})
	button.OnClick(func() {
		a.dock.Fullscreen = !a.dock.Fullscreen
		a.invalidate()
	})
}

func (a *App) dockLauncher(c *ui.Context, p *palette) {
	ui.Column(c).Fill().Center().Padding(24).Children(func() {
		ui.Column(c).WidthPercent(100).MaxWidth(320).Gap(2).Children(func() {
			for _, offer := range dockOffers() {
				offer := offer
				row := ui.ButtonBase(c).MinHeight(44).FillWidth().Radius(8).
					Padding(6, 10).Gap(10).AlignItems(ui.Center).Label(offer.Title)
				if row.Hovered() {
					row.Background(p.LauncherHover)
				} else {
					row.Background(p.Launcher)
				}
				row.Children(func() {
					ui.Icon(c, icon(offer.Icon)).FontSize(16).TextColor(p.TextMuted)
					ui.Column(c).Grow(1).Gap(1).Children(func() {
						ui.Text(c, offer.Title).FontSize(14).FontWeight(500).TextColor(p.Text)
						ui.Text(c, offer.Desc).FontSize(12).TextColor(p.TextMuted).SingleLine()
					})
				})
				row.OnClick(func() { a.openDock(offer.Kind) })
			}
		})
	})
}

func (a *App) dockHeader(c *ui.Context, p *palette, iconName, title, detail string, actions func()) {
	ui.Row(c).Height(32).FillWidth().Padding(0, 10).Gap(6).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(p.DockRule).Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(15).TextColor(p.TextMuted)
		ui.Text(c, title).FontSize(12).FontWeight(500).TextColor(p.TextMuted).SingleLine()
		if detail != "" {
			ui.Text(c, detail).FontSize(11).TextColor(p.TextSubtle).SingleLine().Grow(1)
		} else {
			ui.Spacer(c)
		}
		if actions != nil {
			actions()
		}
	})
}

// --- panes ------------------------------------------------------------------

func (a *App) dockPane(c *ui.Context, p *palette, tab dockTab) {
	switch tab.Kind {
	case "files":
		a.dockFiles(c, p)
	case "file":
		a.dockFilePreview(c, p, tab)
	case "review":
		a.dockReview(c, p)
	case "terminal":
		a.dockTerminal(c, p)
	case "browser":
		a.dockBrowser(c, p)
	case "chat":
		a.dockSideChat(c, p)
	case "subagent":
		a.subagentPane(c, p, tab.Path)
	default:
		ui.Column(c).Fill().Center().Children(func() {
			ui.Text(c, "这个面板还没有内容。").FontSize(12).TextColor(p.TextMuted)
		})
	}
}

// --- files ------------------------------------------------------------------

func (a *App) dockFiles(c *ui.Context, p *palette) {
	root := a.defaultWorkspace()
	if root == "" {
		ui.Column(c).Fill().Center().Padding(24).Children(func() {
			ui.Text(c, "还没有工作区").FontSize(14).FontWeight(500).TextColor(p.Text)
			ui.Text(c, "先添加一个工作区，这里会列出它的文件。").FontSize(12).TextColor(p.TextMuted)
		})
		return
	}
	if a.dock.Files.Workspace != root {
		a.dock.Files.Workspace = root
		a.dock.Files.Entries = map[string][]fileEntry{}
		a.dock.Files.Loading = map[string]bool{}
		a.dock.Files.Errors = map[string]string{}
		a.dock.Files.Expanded = map[string]bool{}
		a.dock.Files.Selected = ""
	}
	a.ensureFilesDir("")
	a.dockHeader(c, p, "folder", baseName(root), "", func() {
		a.dockAction(c, p, "list-collapse", "全部折叠", func() {
			a.dock.Files.Expanded = map[string]bool{}
		})
		a.dockAction(c, p, "refresh", "刷新", func() {
			a.dock.Files.Entries = map[string][]fileEntry{}
			a.dock.Files.Loading = map[string]bool{}
			a.dock.Files.Errors = map[string]string{}
			a.ensureFilesDir("")
		})
	})
	ui.Row(c).Padding(6, 8).Children(func() {
		filter := ui.TextInputBase(c, &a.dock.Files.Query).Height(28).Radius(999).
			Padding(0, 10).FontSize(12).Background(p.Sunken).Border(1, p.Border).
			Placeholder("筛选文件…").Label("筛选文件")
		filter.Grow(1)
		if filter.Focused() {
			filter.BorderColor(p.Accent)
		}
	})
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(0, 6, 8, 6).Children(func() {
			if err := a.dock.Files.Errors[root]; err != "" {
				ui.Text(c, err).FontSize(12).TextColor(p.Danger).Padding(8)
				return
			}
			if a.dock.Files.Loading[root] && len(a.dock.Files.Entries[root]) == 0 {
				ui.Row(c).Padding(8).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c).FontSize(13)
					ui.Text(c, "正在读取…").FontSize(12).TextColor(p.TextMuted)
				})
				return
			}
			if len(a.dock.Files.Entries[root]) == 0 {
				ui.Text(c, "这个工作区是空的。").FontSize(12).TextColor(p.TextMuted).Padding(8)
				return
			}
			query := strings.ToLower(strings.TrimSpace(a.dock.Files.Query))
			if query != "" {
				a.dockFileMatches(c, p, root, 0, query)
				return
			}
			a.dockFileEntries(c, p, root, 0)
		})
	})
}

func (a *App) dockAction(c *ui.Context, p *palette, iconName, label string, onClick func()) {
	button := ui.ButtonBase(c).Size(22, 22).Radius(5).Center().Label(label)
	if button.Hovered() {
		button.Background(p.ControlHover)
	}
	button.Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(13).TextColor(p.TextMuted)
	})
	button.OnClick(onClick)
}

func (a *App) ensureFilesDir(dir string) {
	root := a.defaultWorkspace()
	key := dir
	if key == "" {
		key = root
	}
	if key == "" || a.dock.Files.Loading[key] {
		return
	}
	if _, ok := a.dock.Files.Entries[key]; ok {
		return
	}
	a.dock.Files.Loading[key] = true
	go func() {
		entries, err := readDirEntries(key)
		a.dispatch(func() {
			delete(a.dock.Files.Loading, key)
			if err != nil {
				a.dock.Files.Errors[key] = err.Error()
			} else {
				a.dock.Files.Entries[key] = entries
				delete(a.dock.Files.Errors, key)
			}
			a.invalidate()
		})
	}()
}

func readDirEntries(dir string) ([]fileEntry, error) {
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]fileEntry, 0, len(items))
	for _, item := range items {
		name := item.Name()
		if name == ".git" {
			continue
		}
		out = append(out, fileEntry{
			Name: name,
			Path: filepath.Join(dir, name),
			Dir:  item.IsDir(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func (a *App) dockFileEntries(c *ui.Context, p *palette, dir string, depth int) {
	entries := a.dock.Files.Entries[dir]
	for _, entry := range entries {
		entry := entry
		row := ui.Row(c).Height(26).FillWidth().Radius(6).Gap(5).AlignItems(ui.Center).
			Padding(0, 6, 0, float32(6+depth*14)).Cursor(ui.CursorPointer)
		selected := a.dock.Files.Selected == entry.Path
		if selected || row.Hovered() {
			row.Background(p.SidebarAccent)
		}
		row.Children(func() {
			if entry.Dir {
				expanded := a.dock.Files.Expanded[entry.Path]
				chevron := "chevron-right"
				if expanded {
					chevron = "chevron"
				}
				ui.Icon(c, icon(chevron)).FontSize(12).TextColor(p.TextSubtle)
				ui.Icon(c, icon("folder")).FontSize(14).TextColor(p.TextMuted)
			} else {
				ui.Box(c).Width(12)
				ui.Icon(c, icon("file")).FontSize(14).TextColor(p.TextMuted)
			}
			ui.Text(c, entry.Name).FontSize(12).TextColor(p.Text).SingleLine().Grow(1)
		})
		row.OnClick(func() {
			if entry.Dir {
				a.dock.Files.Expanded[entry.Path] = !a.dock.Files.Expanded[entry.Path]
				if a.dock.Files.Expanded[entry.Path] {
					a.ensureFilesDir(entry.Path)
				}
				a.invalidate()
				return
			}
			a.openFileTab(entry.Path)
		})
		if entry.Dir && a.dock.Files.Expanded[entry.Path] {
			a.dockFileEntries(c, p, entry.Path, depth+1)
		}
	}
}

func (a *App) dockFileMatches(c *ui.Context, p *palette, dir string, depth int, query string) {
	if depth > 32 {
		return
	}
	entries := a.dock.Files.Entries[dir]
	for _, entry := range entries {
		entry := entry
		if entry.Dir {
			a.dockFileMatches(c, p, entry.Path, depth+1, query)
			continue
		}
		if !strings.Contains(strings.ToLower(entry.Name), query) &&
			!strings.Contains(strings.ToLower(entry.Path), query) {
			continue
		}
		row := ui.Row(c).Height(26).FillWidth().Radius(6).Gap(6).AlignItems(ui.Center).
			Padding(0, 6).Cursor(ui.CursorPointer)
		if a.dock.Files.Selected == entry.Path || row.Hovered() {
			row.Background(p.SidebarAccent)
		}
		row.Children(func() {
			ui.Icon(c, icon("file")).FontSize(14).TextColor(p.TextMuted)
			ui.Text(c, entry.Name).FontSize(12).TextColor(p.Text).SingleLine().Grow(1)
			ui.Text(c, relativeWorkspacePath(a.dock.Files.Workspace, entry.Path)).
				FontSize(10).TextColor(p.TextSubtle).SingleLine()
		})
		row.OnClick(func() { a.openFileTab(entry.Path) })
	}
}

func relativeWorkspacePath(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}

func (a *App) openFileTab(path string) {
	id := "file:" + path
	a.dock.Files.Selected = path
	a.activateTab(dockTab{
		ID:    id,
		Kind:  "file",
		Title: filepath.Base(path),
		Icon:  "file",
		Path:  path,
	})
	a.loadFilePreview(path)
}

func (a *App) loadFilePreview(path string) {
	if a.dock.Preview.Loading[path] {
		return
	}
	if _, ok := a.dock.Preview.Content[path]; ok {
		return
	}
	if _, ok := a.dock.Preview.Error[path]; ok {
		return
	}
	a.dock.Preview.Loading[path] = true
	go func() {
		data, err := os.ReadFile(path)
		message := ""
		if err != nil {
			message = err.Error()
		} else if len(data) > 512*1024 {
			data = data[:512*1024]
			message = "\n\n… 文件太大，只显示前 512 KB"
		} else {
			for _, b := range data {
				if b == 0 {
					message = "二进制文件，无法在文本面板中显示。"
					data = nil
					break
				}
			}
		}
		a.dispatch(func() {
			delete(a.dock.Preview.Loading, path)
			if message != "" && data == nil {
				a.dock.Preview.Error[path] = message
			} else {
				a.dock.Preview.Content[path] = string(data) + message
			}
			a.invalidate()
		})
	}()
}

func (a *App) dockFilePreview(c *ui.Context, p *palette, tab dockTab) {
	rel := tab.Path
	if a.dock.Files.Workspace != "" {
		rel = relativeWorkspacePath(a.dock.Files.Workspace, tab.Path)
	}
	if rel == tab.Title {
		rel = ""
	}
	a.dockHeader(c, p, "file", tab.Title, rel, func() {
		a.dockAction(c, p, "x", "关闭文件", func() { a.closeTab(tab.ID) })
	})
	if err := a.dock.Preview.Error[tab.Path]; err != "" {
		ui.Column(c).Fill().Padding(12).Children(func() {
			ui.Text(c, err).FontSize(12).TextColor(p.TextMuted).Selectable()
		})
		return
	}
	text, ok := a.dock.Preview.Content[tab.Path]
	if !ok {
		a.loadFilePreview(tab.Path)
		ui.Row(c).Fill().Center().Gap(8).Children(func() {
			ui.Spinner(c).FontSize(14)
			ui.Text(c, "正在读取…").FontSize(12).TextColor(p.TextMuted)
		})
		return
	}
	ui.ScrollBoth(c).Grow(1).Children(func() {
		ui.Text(c, text).Font("Consolas").FontSize(12).LineHeight(1.55).
			NoWrap().Selectable().Padding(12)
	})
}

// --- review -----------------------------------------------------------------

func (a *App) dockReview(c *ui.Context, p *palette) {
	if workspace := a.thread.Workspace; workspace != "" && workspace != a.reviewWorkspace {
		a.reviewWorkspace = workspace
		a.reviewLoaded = false
		a.reviewLoading = false
		a.reviewFiles = nil
		a.reviewSelected = 0
		a.reviewDiff = ""
		a.reviewDiffTitle = ""
		a.reviewError = ""
	}
	a.ensureReviewLoaded()
	workspace := a.reviewWorkspace
	if workspace == "" {
		workspace = a.defaultWorkspace()
	}
	a.dockHeader(c, p, "git-diff", "审查", shortPath(workspace), func() {
		a.dockAction(c, p, "refresh", "刷新", func() {
			a.reviewLoaded = false
			a.reviewLoading = false
			a.reviewFiles = nil
			a.reviewDiff = ""
			a.reviewError = ""
			a.ensureReviewLoaded()
		})
	})
	switch {
	case a.reviewLoading:
		ui.Row(c).Fill().Center().Gap(8).Children(func() {
			ui.Spinner(c).FontSize(14)
			ui.Text(c, "正在读取 git 状态…").FontSize(12).TextColor(p.TextMuted)
		})
	case a.reviewError != "":
		ui.Column(c).Fill().Center().Padding(20).Gap(8).Children(func() {
			ui.Icon(c, icon("warning")).FontSize(22).TextColor(p.Warning)
			ui.Text(c, a.reviewError).FontSize(12).TextColor(p.TextMuted).
				MaxWidth(420).TextAlign(ui.Center)
			pButton(c, "选择工作区", "folder", buttonSecondary, a.chooseReviewWorkspace)
		})
	default:
		ui.Column(c).Grow(1).Children(func() {
			ui.Column(c).Height(220).Children(func() {
				ui.Scroll(c).Grow(1).Children(func() {
					ui.Column(c).Padding(4, 6).Gap(1).Children(func() {
						if len(a.reviewFiles) == 0 {
							ui.Text(c, "工作区没有未提交的改动。").FontSize(12).
								TextColor(p.TextMuted).Padding(8)
						}
						for i, file := range a.reviewFiles {
							i, file := i, file
							row := ui.Row(c).Height(26).Padding(0, 8).Radius(6).Gap(8).
								Cursor(ui.CursorPointer)
							if i == a.reviewSelected {
								row.Background(p.SidebarAccent)
							}
							row.OnClick(func() {
								a.reviewSelected = i
								a.loadReviewDiff(file.Path)
							})
							row.Children(func() {
								ui.Text(c, strings.TrimSpace(file.Code)).Font("Consolas").
									FontSize(10).Width(22).TextColor(reviewColor(c, file.Code))
								ui.Text(c, file.Path).FontSize(12).TextColor(p.Text).
									SingleLine().Grow(1)
							})
						}
					})
				})
			})
			ui.Box(c).Height(1).FillWidth().Background(p.DockRule)
			title := a.reviewDiffTitle
			if title == "" {
				title = "选择一个改动文件"
			}
			ui.Row(c).Height(28).Padding(0, 10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(11).TextColor(p.Text).SingleLine()
			})
			ui.ScrollBoth(c).Grow(1).Children(func() {
				ui.Text(c, a.reviewDiff).Font("Consolas").FontSize(11).
					NoWrap().Selectable().Padding(10)
			})
		})
	}
}

// --- terminal ---------------------------------------------------------------

func (a *App) dockTerminal(c *ui.Context, p *palette) {
	workspace := a.defaultWorkspace()
	a.dockHeader(c, p, "terminal", "终端", shortPath(workspace), func() {
		a.dockAction(c, p, "x", "清空", func() {
			a.terminalOut = ""
			a.invalidate()
		})
	})
	ui.ScrollBoth(c).Grow(1).Children(func() {
		ui.TextAreaBase(c, &a.terminalOut).ReadOnly(true).Font("Consolas").
			FontSize(12).LineHeight(1.5).Padding(10).Grow(1).
			Background(p.Ground).BorderWidth(0, 0, 0, 0).Label("命令输出")
	})
	ui.Row(c).Height(42).FillWidth().Padding(6, 10).Gap(6).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(p.DockRule).Children(func() {
		ui.Text(c, "$").Font("Consolas").FontSize(12).TextColor(p.TextSubtle)
		input := ui.TextInputBase(c, &a.terminalCmd).Height(28).Radius(6).
			Padding(0, 8).FontSize(12).Background(p.Sunken).Border(1, p.Border).
			Placeholder("输入命令…").Label("命令")
		input.Grow(1)
		if a.terminalFocus {
			input.Focus()
			a.terminalFocus = false
		}
		input.OnTextKey(func(k ui.TextKey) bool {
			if k.Key == ui.KeyEnter && k.Mods == 0 {
				a.terminalCmd = k.Text()
				a.runTerminal(workspace)
				k.SetText("")
				return true
			}
			return false
		})
		if input.Submitted() && !a.terminalRunning {
			a.runTerminal(workspace)
		}
		if a.terminalRunning {
			ui.Spinner(c).FontSize(14)
		} else {
			a.dockAction(c, p, "play", "运行", func() { a.runTerminal(workspace) })
		}
	})
	ui.Text(c, "命令在工作区里执行一次。需要 agent 看到或批准的操作，请让它使用 run_command。").
		FontSize(10).TextColor(p.TextSubtle).Padding(4, 10, 8, 10)
}

// --- browser ----------------------------------------------------------------

func (a *App) ensureBrowser() {
	if a.dock.Browser.View != nil || a.win == nil || a.dock.Browser.Error != "" {
		return
	}
	view, err := a.win.NewWebView(mygo.WebViewOptions{})
	if err != nil {
		a.dock.Browser.Error = err.Error()
		return
	}
	a.dock.Browser.View = view
	if a.dock.Browser.Address == "" {
		a.dock.Browser.Address = "https://example.com"
	}
	a.navigateBrowser(a.dock.Browser.Address)
}

func normalizeURL(input string) (string, bool) {
	value := strings.TrimSpace(input)
	if value == "" {
		return "", false
	}
	lower := strings.ToLower(value)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "file://") || strings.HasPrefix(lower, "about:") {
		return value, true
	}
	if strings.Contains(value, " ") || !strings.Contains(value, ".") {
		return "https://www.bing.com/search?q=" + strings.ReplaceAll(value, " ", "+"), true
	}
	return "https://" + value, true
}

func (a *App) navigateBrowser(address string) {
	url, ok := normalizeURL(address)
	if !ok || a.dock.Browser.View == nil {
		return
	}
	a.dock.Browser.Address = address
	a.dock.Browser.URL = url
	a.dock.Browser.Error = ""
	a.dock.Browser.View.Page().LoadURL(url)
	a.invalidate()
}

func (a *App) dockBrowser(c *ui.Context, p *palette) {
	a.ensureBrowser()
	ui.Row(c).Height(40).FillWidth().Padding(0, 10).Gap(4).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(p.DockRule).Children(func() {
		address := ui.TextInputBase(c, &a.dock.Browser.Address).Height(28).Radius(999).
			Padding(0, 10).FontSize(12).Background(p.Sunken).Border(1, p.Border).
			Placeholder("输入地址或搜索…").Label("地址")
		address.Grow(1)
		if address.Focused() {
			address.BorderColor(p.Accent)
		}
		if address.Submitted() {
			a.navigateBrowser(a.dock.Browser.Address)
		}
		a.dockAction(c, p, "refresh", "重新加载", func() {
			if a.dock.Browser.View != nil {
				a.dock.Browser.View.Page().LoadURL(a.dock.Browser.URL)
			}
		})
		a.dockAction(c, p, "external", "在系统浏览器中打开", func() {
			if a.dock.Browser.URL != "" {
				_ = mygo.Shell.OpenExternal(a.dock.Browser.URL)
			}
		})
	})
	if a.dock.Browser.Error != "" {
		ui.Column(c).Fill().Center().Padding(20).Gap(8).Children(func() {
			ui.Icon(c, icon("warning")).FontSize(22).TextColor(p.Warning)
			ui.Text(c, "内置浏览器不可用").FontSize(14).FontWeight(500).TextColor(p.Text)
			ui.Text(c, a.dock.Browser.Error).FontSize(11).TextColor(p.TextMuted).
				MaxWidth(420).TextAlign(ui.Center).Selectable()
		})
		return
	}
	if a.dock.Browser.View == nil {
		ui.Row(c).Fill().Center().Gap(8).Children(func() {
			ui.Spinner(c).FontSize(14)
			ui.Text(c, "正在准备浏览器…").FontSize(12).TextColor(p.TextMuted)
		})
		return
	}
	ui.WebView(c, a.dock.Browser.View).Grow(1)
}

// --- side chat --------------------------------------------------------------

func (a *App) ensureSideChat(owner string) *sideChat {
	if owner == "" {
		return nil
	}
	state, ok := a.dock.Side[owner]
	if !ok {
		state = &sideChat{}
		a.dock.Side[owner] = state
	}
	if state.ThreadID != "" || state.Loading {
		return state
	}
	workspace := a.thread.Workspace
	if workspace == "" {
		workspace = a.defaultWorkspace()
	}
	profileID := a.thread.ProfileID
	if profileID == "" {
		profileID = a.activeProfile.ID
	}
	approval := a.thread.ApprovalMode
	if !approval.Valid() {
		approval = domain.ApprovalBuild
	}
	thread, err := a.store.CreateThread(domain.Thread{
		Title:        "辅助对话",
		Workspace:    workspace,
		ProfileID:    profileID,
		ApprovalMode: approval,
		Mode:         domain.ModeChat,
		Side:         true,
		ParentID:     owner,
	})
	if err != nil {
		state.Error = err.Error()
		return state
	}
	messages, err := a.store.ListMessages(thread.ID)
	if err != nil {
		state.Error = err.Error()
		return state
	}
	state.ThreadID = thread.ID
	state.Messages = messages
	state.Error = ""
	return state
}

func (a *App) reloadSideChat(threadID string) {
	owner := a.dockOwner()
	if owner == "" {
		return
	}
	state := a.dock.Side[owner]
	if state == nil || state.ThreadID == "" || state.ThreadID != threadID {
		return
	}
	if messages, err := a.store.ListMessages(threadID); err == nil {
		state.Messages = messages
	}
}

func (a *App) resetSideChat(owner string) {
	if owner == "" {
		return
	}
	if state := a.dock.Side[owner]; state != nil {
		state.ThreadID = ""
		state.Messages = nil
		state.Error = ""
	}
	a.ensureSideChat(owner)
}

func (a *App) sendSideChat(state *sideChat) {
	text := strings.TrimSpace(state.Draft)
	if state == nil || state.ThreadID == "" || text == "" {
		return
	}
	if _, _, err := a.engine.Send(state.ThreadID, text); err != nil {
		state.Error = err.Error()
		a.invalidate()
		return
	}
	state.Draft = ""
	state.Error = ""
	a.reloadSideChat(state.ThreadID)
	a.invalidate()
}

func (a *App) dockSideChat(c *ui.Context, p *palette) {
	owner := a.dockOwner()
	state := a.ensureSideChat(owner)
	if state == nil {
		return
	}
	a.dockHeader(c, p, "message-square", "辅助对话", "", func() {
		a.dockAction(c, p, "plus", "新开一条辅助对话", func() { a.resetSideChat(owner) })
	})
	if state.Error != "" && state.ThreadID == "" {
		ui.Column(c).Fill().Center().Padding(20).Children(func() {
			ui.Text(c, state.Error).FontSize(12).TextColor(p.Danger).Selectable()
		})
		return
	}
	live, hasLive := agent.Snapshot{}, false
	if state.ThreadID != "" {
		live, hasLive = a.engine.Snapshot(state.ThreadID)
	}
	var items []domain.Message
	for _, message := range state.Messages {
		if message.Role == domain.RoleTool {
			continue
		}
		items = append(items, message)
	}
	if hasLive && live.Assistant != nil {
		items = append(items, *live.Assistant)
	}
	state.List.Key = func(i int) any { return items[i].ID }
	state.List.Label = func(i int) string { return items[i].Text() }
	state.List.FollowEnd = true
	state.List.FollowAnimation = &ui.Smooth
	list := ui.List(c, &state.List, len(items)).Grow(1).Padding(12, 12, 8, 12).Gap(12)
	list.Rows(func(row ui.ListRow) {
		message := items[row.Index]
		ct := row.Context
		if message.Role == domain.RoleUser {
			ui.Row(ct).FillWidth().Children(func() {
				ui.Spacer(ct)
				ui.Column(ct).MaxWidth(360).Padding(8, 10).Radius(10).
					Background(p.Sunken).Children(func() {
					ui.Text(ct, message.Text()).FontSize(13).LineHeight(1.55).
						TextColor(p.Text).Selectable()
				})
			})
			return
		}
		ui.Column(ct).FillWidth().Gap(6).Children(func() {
			for _, part := range message.Parts {
				switch part.Kind {
				case domain.PartText:
					if strings.TrimSpace(part.Text) != "" {
						a.markdownViewCompact(ct, part.Text)
					}
				case domain.PartToolCall:
					if part.ToolCall != nil {
						a.sideToolRow(ct, p, *part.ToolCall)
					}
				case domain.PartError:
					ui.Text(ct, part.Text).FontSize(12).TextColor(p.Danger).Selectable()
				}
			}
			if message.Status == domain.MessageStreaming {
				ui.Row(ct).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Spinner(ct).FontSize(12)
					ui.Text(ct, "Working…").FontSize(12).TextColor(p.TextMuted)
				})
			}
		})
	})
	ui.Column(c).FillWidth().Padding(8, 10, 10, 10).Gap(6).
		BorderWidth(1, 0, 0, 0).BorderColor(p.DockRule).Children(func() {
		if live.Pending != nil {
			a.approvalCard(c, *live.Pending)
		}
		editor := ui.TextAreaBase(c, &state.Draft).Lines(1, 4).FontSize(13).
			LineHeight(1.5).Padding(6, 8).Radius(8).Background(p.Sunken).
			Border(1, p.Border).Placeholder("在这个对话旁边问一句…").Label("辅助对话输入")
		if editor.Focused() {
			editor.BorderColor(p.Accent)
		}
		editor.OnTextKey(func(k ui.TextKey) bool {
			if a.isSubmitKey(k) {
				state.Draft = k.Text()
				a.sendSideChat(state)
				k.SetText("")
				return true
			}
			return false
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			a.pModelChip(c, state.ThreadID)
			a.pSendButton(c, strings.TrimSpace(state.Draft) == "",
				"up", "发送", func() { a.sendSideChat(state) })
		})
	})
}

func (a *App) sideToolRow(c *ui.Context, p *palette, call domain.ToolCall) {
	status := toolStatusLabel(call.Status)
	ui.Row(c).Height(24).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icon(toolIconName(call.Name))).FontSize(13).TextColor(p.TextSubtle)
		ui.Text(c, toolSummaryLine(call)).FontSize(12).TextColor(p.TextMuted).SingleLine().Grow(1)
		ui.Text(c, status).FontSize(10).TextColor(p.TextSubtle)
	})
}

// markdownViewCompact renders prose at the side panel's 14/1.55 scale. It
// borrows the app's markdown options instead of copying them: markdown.Options
// holds a sync.Map, so a copy is both invalid and unnecessary for one render.
func (a *App) markdownViewCompact(c *ui.Context, text string) {
	original := a.md.Theme
	if original != nil {
		theme := *original
		theme.FontSize = 14
		theme.LineHeight = 1.55
		a.md.Theme = &theme
		defer func() { a.md.Theme = original }()
	}
	markdown.View(c, text, &a.md)
}

// --- subagents --------------------------------------------------------------

func subagentStatusLabel(status agent.SubagentStatus) string {
	switch status {
	case agent.SubagentRunning:
		return "运行中"
	case agent.SubagentCompleted:
		return "已完成"
	case agent.SubagentFailed:
		return "失败"
	case agent.SubagentCancelled:
		return "已停止"
	default:
		return string(status)
	}
}

func (a *App) subagentPane(c *ui.Context, p *palette, agentID string) {
	session, ok := a.engine.Subagent(agentID)
	if !ok {
		ui.Column(c).Fill().Center().Children(func() {
			ui.Text(c, "这个子代理已经不在内存里了。").FontSize(12).TextColor(p.TextMuted)
		})
		return
	}
	statusColor := p.TextMuted
	switch session.Status {
	case agent.SubagentRunning:
		statusColor = p.Accent
	case agent.SubagentCompleted:
		statusColor = p.Success
	case agent.SubagentFailed:
		statusColor = p.Danger
	}
	ui.Row(c).Height(44).FillWidth().Padding(0, 12).Gap(8).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(p.DockRule).Children(func() {
		face := ui.Box(c).Size(22, 22).Radius(999).Background(p.Accent).Center()
		face.Children(func() {
			ui.Icon(c, icon("sparkles")).FontSize(12).TextColor(p.AccentText)
		})
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			ui.Text(c, session.Title).FontSize(12).FontWeight(500).TextColor(p.Text).SingleLine()
			ui.Text(c, session.Task).FontSize(10).TextColor(p.TextSubtle).SingleLine()
		})
		ui.Text(c, subagentStatusLabel(session.Status)).FontSize(11).TextColor(statusColor)
		if session.Status == agent.SubagentRunning {
			pButton(c, "停止", "stop", buttonGhost, func() {
				a.engine.CancelSubagent(agentID)
			})
		}
	})
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(12, 12, 10, 12).Gap(10).Children(func() {
			for _, message := range session.Messages {
				switch message.Role {
				case "user":
					ui.Row(c).Children(func() {
						ui.Spacer(c)
						ui.Column(c).MaxWidth(380).Padding(8, 10).Radius(10).
							Background(p.Sunken).Children(func() {
							ui.Text(c, message.Text).FontSize(12).LineHeight(1.55).
								TextColor(p.Text).Selectable()
						})
					})
				case "assistant":
					a.markdownViewCompact(c, message.Text)
				case "tool":
					toolColor := p.TextSubtle
					if message.Status == "error" {
						toolColor = p.Danger
					}
					row := ui.Row(c).Height(26).Gap(6).AlignItems(ui.Center).Cursor(ui.CursorPointer)
					row.OnClick(func() {
						a.expandedTools[message.CallID] = !a.expandedTools[message.CallID]
						a.invalidate()
					})
					row.Children(func() {
						ui.Icon(c, icon("terminal")).FontSize(13).TextColor(toolColor)
						ui.Text(c, message.Tool).Font("Consolas").FontSize(11).
							TextColor(p.TextMuted).Grow(1).SingleLine()
						ui.Text(c, message.Status).FontSize(10).TextColor(toolColor)
					})
					if a.expandedTools[message.CallID] && message.Text != "" {
						ui.Column(c).Background(p.Drawer).Radius(8).Padding(8, 10).
							Children(func() {
								ui.Text(c, message.Text).Font("Consolas").FontSize(11).
									TextColor(p.TextMuted).Selectable().MaxLines(16)
							})
					}
				}
			}
			if session.Status == agent.SubagentRunning {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c).FontSize(12)
					ui.Text(c, "子代理运行中…").FontSize(12).TextColor(p.TextMuted)
				})
			}
			if session.Error != "" {
				ui.Text(c, session.Error).FontSize(11).TextColor(p.Danger).Selectable()
			}
		})
	})
	ui.Text(c, "只读研究子代理 · 停止它不会影响主对话").
		FontSize(10).TextColor(p.TextSubtle).Padding(4, 12, 8, 12)
}
