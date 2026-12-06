package host

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"veylo/internal/agent/core"
	"veylo/internal/agent/hook"
	"veylo/internal/agent/tool"
	"veylo/internal/plugin/manifest"
	sdk "veylo/sdk/api"
)

// refreshContributions reconciles the tool registry with the enabled plugins.
// It removes tools that are no longer provided and adds new ones, then tells
// the shell to refresh; the next turn freezes the new set.
func (h *Host) refreshContributions() {
	h.mu.RLock()
	live := map[string]*manifest.Plugin{}
	wanted := map[tool.ID]bool{}
	for _, id := range h.order {
		e := h.plugins[id]
		if !e.enabled || len(e.needsConsent) > 0 || e.man.Main == "" {
			continue
		}
		live[id] = e.man
		for _, t := range e.man.Contributes.Tools {
			wanted[ToolID(e.man.ID, t.Name)] = true
		}
	}
	h.mu.RUnlock()

	h.mu.Lock()
	for id := range h.registered {
		if !wanted[id] {
			h.opts.Tools.Remove(id)
			delete(h.registered, id)
		}
	}
	h.mu.Unlock()

	for _, man := range live {
		for _, spec := range man.Contributes.Tools {
			id := ToolID(man.ID, spec.Name)
			h.mu.RLock()
			exists := h.registered[id]
			h.mu.RUnlock()
			if exists {
				continue
			}
			adapter, err := h.newTool(man, spec)
			if err != nil {
				h.mu.Lock()
				if e, ok := h.plugins[man.ID]; ok {
					e.errMsg = err.Error()
				}
				h.mu.Unlock()
				continue
			}
			if err := h.opts.Tools.Add(adapter); err != nil {
				continue
			}
			h.mu.Lock()
			h.registered[id] = true
			h.mu.Unlock()
		}
	}
	if h.deps.OnChanged != nil {
		h.deps.OnChanged()
	}
}

// ToolID is a plugin tool's canonical ID: plugin/<plugin>/<name>.
func ToolID(pluginID, name string) tool.ID {
	return tool.ID("plugin/" + pluginID + "/" + name)
}

// Commands returns the commands of enabled plugins in ID order.
func (h *Host) Commands() []Command {
	h.mu.RLock()
	defer h.mu.RUnlock()
	var out []Command
	for _, id := range h.order {
		e := h.plugins[id]
		if !e.enabled || len(e.needsConsent) > 0 {
			continue
		}
		for _, cmd := range e.man.Contributes.Commands {
			out = append(out, Command{PluginID: id, ID: cmd.ID, Title: cmd.Title})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Panels returns the panel contributions of enabled plugins. The view maps the
// slot string onto the contract's slot ID.
func (h *Host) Panels() []Panel {
	h.mu.RLock()
	defer h.mu.RUnlock()
	var out []Panel
	for _, id := range h.order {
		e := h.plugins[id]
		if !e.enabled || len(e.needsConsent) > 0 {
			continue
		}
		for _, s := range e.man.Contributes.Slots {
			out = append(out, Panel{
				PluginID: id, ID: s.ID, Slot: s.Slot, Title: s.Title,
				Group: s.Group, Rank: s.Rank, When: s.When,
			})
		}
	}
	return out
}

// Hooks returns the plugin hooks of enabled plugins. A plugin hook may only
// tighten a decision, so an "allow" answer is dropped and the hook's context
// survives.
func (h *Host) Hooks() []hook.Hook {
	h.mu.RLock()
	type source struct {
		id    string
		event string
	}
	var sources []source
	for _, id := range h.order {
		e := h.plugins[id]
		if !e.enabled || len(e.needsConsent) > 0 {
			continue
		}
		for _, spec := range e.hooks {
			sources = append(sources, source{id: id, event: spec.event})
		}
	}
	h.mu.RUnlock()
	out := make([]hook.Hook, 0, len(sources))
	for _, src := range sources {
		id := src.id
		event := hook.Event(src.event)
		out = append(out, hook.Func{
			HookID:     "plugin." + id + "." + src.event,
			HookSource: hook.SourcePlugin,
			HookEvents: []hook.Event{event},
			Fn: func(ctx context.Context, in hook.Input) (hook.Output, error) {
				res, err := h.ForwardHook(ctx, id, src.event, HookRequest(in))
				if err != nil {
					return hook.Output{}, err
				}
				out := hook.Output{Reason: res.Reason, Context: res.Context}
				switch strings.ToLower(res.Decision) {
				case "deny":
					out.Decision = hook.DecisionDeny
				case "ask":
					out.Decision = hook.DecisionAsk
				}
				if in.Event == hook.PreToolUse && len(res.Args) > 0 {
					out.Args = res.Args
				}
				return out, nil
			},
		})
	}
	return out
}

// HookRequest converts the agent's hook input into the ABI shape.
func HookRequest(in hook.Input) sdk.HookRequest {
	return sdk.HookRequest{
		Event: string(in.Event), Session: string(in.Session), Turn: string(in.Turn),
		Tool: in.Tool, Args: in.Args, Prompt: in.Prompt, Result: in.Result, IsError: in.IsError,
	}
}

// Settings returns every installed plugin's declared settings, keyed by
// setting key. Declarations are static, so they are registered even before the
// plugin is approved; only activation waits for consent.
func (h *Host) Settings() map[string]manifest.Setting {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := map[string]manifest.Setting{}
	for _, id := range h.order {
		e := h.plugins[id]
		for key, def := range e.man.Contributes.Settings {
			out[key] = def
		}
	}
	return out
}

// SkillRoots returns the directories that hold plugin skills, deduplicated.
func (h *Host) SkillRoots() []string {
	return h.resourceRoots(func(m *manifest.Plugin) []string { return m.Contributes.Skills })
}

// AgentRoots returns the directories that hold plugin subagent definitions.
func (h *Host) AgentRoots() []string {
	return h.resourceRoots(func(m *manifest.Plugin) []string { return m.Contributes.Agents })
}

// ThemeFiles returns the theme files the enabled plugins ship.
func (h *Host) ThemeFiles() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	var out []string
	for _, id := range h.order {
		e := h.plugins[id]
		if !e.enabled || len(e.needsConsent) > 0 {
			continue
		}
		for _, pattern := range e.man.Contributes.Themes {
			out = append(out, e.man.ResourcePaths(pattern)...)
		}
	}
	sort.Strings(out)
	return out
}

// resourceRoots expands a contribution glob to the directories containing the
// matches, which is what the integrations discovery scans.
func (h *Host) resourceRoots(pick func(*manifest.Plugin) []string) []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	seen := map[string]bool{}
	var out []string
	for _, id := range h.order {
		e := h.plugins[id]
		if !e.enabled || len(e.needsConsent) > 0 {
			continue
		}
		for _, pattern := range pick(e.man) {
			matches := e.man.ResourcePaths(pattern)
			if len(matches) == 0 {
				// A pattern that matches nothing yet still names a directory;
				// remembering its parent lets a plugin ship skills later.
				if dir := filepath.Dir(filepath.Join(e.man.Dir, filepath.FromSlash(pattern))); !seen[dir] {
					seen[dir] = true
					out = append(out, dir)
				}
				continue
			}
			for _, match := range matches {
				dir := filepath.Dir(match)
				if !seen[dir] {
					seen[dir] = true
					out = append(out, dir)
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

// effectsFromNames converts ABI effect names into the agent's bit set.
func effectsFromNames(names []string) (tool.Effects, error) {
	var out tool.Effects
	for _, name := range names {
		switch name {
		case sdk.EffectRead:
			out |= tool.EffectRead
		case sdk.EffectWrite:
			out |= tool.EffectWrite
		case sdk.EffectExec:
			out |= tool.EffectExec
		case sdk.EffectNetwork:
			out |= tool.EffectNetwork
		case sdk.EffectExternal:
			out |= tool.EffectExternal
		case sdk.EffectOutside:
			out |= tool.EffectOutside
		case sdk.EffectDestructive:
			out |= tool.EffectDestructive
		default:
			return 0, fmt.Errorf("unknown effect %q", name)
		}
	}
	return out, nil
}

// convertTargets maps ABI targets onto the agent's.
func convertTargets(list []sdk.Target) []tool.Target {
	out := make([]tool.Target, 0, len(list))
	for _, t := range list {
		kind := tool.TargetResource
		switch t.Kind {
		case "path":
			kind = tool.TargetPath
		case "command":
			kind = tool.TargetCommand
		case "host":
			kind = tool.TargetHost
		}
		out = append(out, tool.Target{
			Kind: kind, Value: t.Value, Argv: t.Argv,
			Dynamic: t.Dynamic, ReadOnly: t.ReadOnly,
		})
	}
	return out
}

// convertAccess maps ABI access entries onto the agent's.
func convertAccess(list []sdk.Access) []tool.Access {
	out := make([]tool.Access, 0, len(list))
	for _, a := range list {
		mode := tool.AccessRead
		if a.Mode == "write" {
			mode = tool.AccessWrite
		}
		out = append(out, tool.Access{Key: a.Key, Mode: mode, Exclusive: a.Exclusive})
	}
	return out
}

// convertArtifacts stores a result's artifacts and returns their references.
func (h *Host) convertArtifacts(artifacts []sdk.Artifact) []core.ArtifactRef {
	if h.deps.PutBlob == nil || len(artifacts) == 0 {
		return nil
	}
	var out []core.ArtifactRef
	for _, a := range artifacts {
		if len(a.Data) == 0 || len(a.Data) > 8<<20 {
			continue
		}
		ref, err := h.deps.PutBlob(a.Data, a.Name, a.MediaType)
		if err != nil {
			h.opts.Logger.Warn("plugin artifact rejected", "name", a.Name, "err", err)
			continue
		}
		out = append(out, ref)
	}
	return out
}

// MCPServer is an MCP server a plugin declares. The app merges it with the
// configured servers; the plugin is its source, so uninstalling the plugin
// removes it.
type MCPServer struct {
	PluginID string
	Name     string
	Command  string
	Args     []string
	Env      map[string]string
	URL      string
}

// MCPServers returns the servers of enabled plugins, sorted by name.
func (h *Host) MCPServers() []MCPServer {
	h.mu.RLock()
	defer h.mu.RUnlock()
	var out []MCPServer
	for _, id := range h.order {
		e := h.plugins[id]
		if !e.enabled || len(e.needsConsent) > 0 {
			continue
		}
		for name, server := range e.man.Contributes.MCPServers {
			out = append(out, MCPServer{
				PluginID: id, Name: name, Command: server.Command,
				Args: server.Args, Env: server.Env, URL: server.URL,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].PluginID < out[j].PluginID
	})
	return out
}
