package app

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"veylo/internal/contract"
	chatview "veylo/internal/features/conversation/view"
	"veylo/internal/locales"
)

// composerData is the app's cache for the composer's data slots. Slash
// commands are cheap (cached catalogs) and answered immediately; file mentions
// touch the disk, so a miss returns nothing once and a background scan fills
// the cache for the next frame. That is the owner's side of the contract in
// plan 4.8: debounce, at most one request in flight, results back through the
// dispatcher.
type composerData struct {
	mu       sync.Mutex
	mentions map[string]mentionEntry
	inflight bool
}

type mentionEntry struct {
	items []contract.Mention
	at    time.Time
}

const (
	mentionDebounce = 80 * time.Millisecond
	mentionTTL      = 10 * time.Second
)

// slashCommands merges the built-in commands, plugin commands, MCP prompts and
// skills for the prefix.
func (a *App) slashCommands(prefix string) []contract.SlashCommand {
	prefix = strings.ToLower(strings.TrimSpace(prefix))
	var out []contract.SlashCommand
	add := func(cmd contract.SlashCommand) {
		if prefix != "" && !strings.HasPrefix(strings.ToLower(cmd.Name), prefix) {
			return
		}
		out = append(out, cmd)
	}
	add(contract.SlashCommand{
		Name: "new", Description: locales.WbNewChat(),
		Action: func() { a.router.Push("/") },
	})
	add(contract.SlashCommand{
		Name: "settings", Description: locales.WbSettings(),
		Action: func() { a.router.Push("/settings/general") },
	})
	add(contract.SlashCommand{
		Name: "automations", Description: locales.WbAutomations(),
		Action: func() { a.router.Push("/automations") },
	})
	add(contract.SlashCommand{
		Name: "usage", Description: locales.WbNavUsage(),
		Action: func() { a.router.Push("/settings/usage") },
	})
	if a.chat.Thread != "" {
		threadID := a.chat.Thread
		add(contract.SlashCommand{
			Name: "export", Description: locales.WbCmdExport(),
			Action: func() { a.ExportThread(threadID) },
		})
	}
	for _, item := range a.pluginCommandItems() {
		id := strings.TrimPrefix(item.ID, "plugin:")
		add(contract.SlashCommand{
			Name: id, Description: item.Title,
			Action: func() { a.runPluginCommand("plugin:" + id) },
		})
	}
	for _, p := range a.mcpPrompts() {
		server, name := p.Server, p.Name
		add(contract.SlashCommand{
			Name: server + "/" + name, Description: p.Title,
			Action: func() { a.expandPrompt(server, name) },
		})
	}
	if a.integrations != nil {
		if skills, err := a.integrations.ListSkills(context.Background(), a.defaultWorkspace()); err == nil {
			for _, skill := range skills {
				if !skill.Enabled {
					continue
				}
				name := skill.Name
				add(contract.SlashCommand{
					Name: skill.Name, Description: skill.Description,
					Insert: "Use the skill " + name + " for this task. ",
				})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// paletteSkills lists the enabled skills the composer's + palette offers.
func (a *App) paletteSkills() []chatview.PaletteSkill {
	if a.integrations == nil {
		return nil
	}
	skills, err := a.integrations.ListSkills(context.Background(), a.defaultWorkspace())
	if err != nil {
		return nil
	}
	out := make([]chatview.PaletteSkill, 0, len(skills))
	for _, skill := range skills {
		if !skill.Enabled {
			continue
		}
		out = append(out, chatview.PaletteSkill{Name: skill.Name, Description: skill.Description})
	}
	return out
}

// expandPrompt resolves an MCP prompt and puts its text in the composer. It
// runs off the UI thread because expanding may need a round trip to the server.
func (a *App) expandPrompt(server, name string) {
	if a.mcp == nil {
		return
	}
	go func() {
		text, err := a.mcp.ExpandPrompt(context.Background(), server, name, nil)
		a.uiPost(func() {
			if err != nil {
				a.chat.Err = err.Error()
				a.invalidate()
				return
			}
			a.chat.Draft = text
			a.invalidate()
		})
	}()
}

// mentionCandidates returns file paths under the workspace that match the
// query. A cache miss starts a debounced scan and returns what is already
// known.
func (a *App) mentionCandidates(query string) []contract.Mention {
	key := strings.ToLower(query)
	a.composer.mu.Lock()
	if a.composer.mentions == nil {
		a.composer.mentions = map[string]mentionEntry{}
	}
	entry, ok := a.composer.mentions[key]
	a.composer.mu.Unlock()
	if ok && time.Since(entry.at) < mentionTTL {
		return entry.items
	}
	if !a.composer.inflight {
		a.composer.inflight = true
		go func() {
			time.Sleep(mentionDebounce)
			items := a.scanMentions(query)
			a.uiPost(func() {
				a.composer.mu.Lock()
				a.composer.mentions[key] = mentionEntry{items: items, at: time.Now()}
				a.composer.inflight = false
				a.composer.mu.Unlock()
				a.invalidate()
			})
		}()
	}
	return nil
}

// scanMentions walks the workspace breadth-first, skipping the folders that
// would make every query noisy, and stops at a bounded number of matches.
func (a *App) scanMentions(query string) []contract.Mention {
	root := a.defaultWorkspace()
	if root == "" || a.wsMod == nil {
		return nil
	}
	ctx := context.Background()
	needle := strings.ToLower(query)
	var out []contract.Mention
	type dir struct {
		rel   string
		depth int
	}
	queue := []dir{{rel: "", depth: 0}}
	seen := 0
	for len(queue) > 0 && len(out) < 24 && seen < 4000 {
		cur := queue[0]
		queue = queue[1:]
		entries, err := a.wsMod.Entries(ctx, root, cur.rel)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			seen++
			rel := entry.Name
			if cur.rel != "" {
				rel = filepath.ToSlash(filepath.Join(cur.rel, entry.Name))
			}
			if entry.Dir {
				switch entry.Name {
				case ".git", "node_modules", "vendor", "dist", "build", ".veylo":
					continue
				}
				if cur.depth < 3 {
					queue = append(queue, dir{rel: rel, depth: cur.depth + 1})
				}
				continue
			}
			if needle != "" && !strings.Contains(strings.ToLower(rel), needle) {
				continue
			}
			out = append(out, contract.Mention{
				Kind: "file", ID: rel, Label: filepath.Base(rel), Detail: rel, Icon: "file",
			})
			if len(out) >= 24 {
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Detail < out[j].Detail })
	return out
}

// chooseAttachment opens the file picker and returns the chosen path.
func (a *App) chooseAttachment() (contract.Attachment, bool) {
	if a.win == nil {
		return contract.Attachment{}, false
	}
	files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: a.win, Title: locales.ConvAddAttachment(),
	})
	if err != nil || len(files) == 0 {
		return contract.Attachment{}, false
	}
	return contract.Attachment{Path: files[0], MIME: ""}, true
}
