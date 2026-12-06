package app

// Plugin and MCP wiring: the composition root owns the plugin host, the panel
// snapshots and the MCP manager, and adapts them to the modules that may not
// import them (the integrations page) and to the agent runtime (tools, hooks,
// commands).

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/egoist/mygo/ui/command"
	"veylo/internal/agent/core"
	"veylo/internal/agent/hook"
	"veylo/internal/base/db"
	"veylo/internal/base/setting"

	"veylo/internal/contract"
	"veylo/internal/features/integrations"
	"veylo/internal/locales"
	"veylo/internal/plugin/grant"
	pluginhost "veylo/internal/plugin/host"
	"veylo/internal/plugin/mcp"
	"veylo/internal/plugin/view"
	"veylo/internal/ui/comp"
	iconset "veylo/internal/ui/icon"
	"veylo/internal/workbench/dock"
	"veylo/internal/workbench/settingsui"
	"veylo/internal/workbench/slot"
	sdk "veylo/sdk/api"
	"veylo/sdk/uischema"
)

// initPlugins creates the plugin host and the MCP manager and declares the
// plugin settings. It runs after the database and the settings registry exist
// and before the registry freezes.
func (a *App) initPlugins(database *db.Handle) {
	a.pluginGrants = grant.New(database.DB, nil)
	host, err := pluginhost.New(pluginhost.Options{
		Dir:        a.paths.Plugins,
		DataDir:    a.paths.Dir,
		AppVersion: a.opts.Version,
		ValidateWhen: func(expr string) error {
			_, err := slot.Compile(expr)
			return err
		},
		Tools:         a.chatTools,
		Logger:        a.logger,
		Timeout:       10 * time.Second,
		WatchInterval: 3 * time.Second,
	}, pluginhost.Deps{
		Grants:           a.pluginGrants,
		Settings:         a.pluginSettingValues,
		Sessions:         pluginSessions{a: a},
		Notify:           a.notify,
		Emit:             a.pluginEmitted,
		Workspace:        a.defaultWorkspace,
		OnChanged:        a.pluginsChanged,
		PanelInvalidated: a.pluginPanelInvalidated,
	}, database.DB)
	if err != nil {
		a.logger.Warn("plugin host unavailable", "err", err)
		return
	}
	a.plugins = host
	a.pluginView = view.New(view.Options{
		Host: host,
		Post: func(fn func()) { a.uiPost(fn) },
	})
	if err := a.registerPluginSettings(); err != nil {
		a.logger.Warn("plugin settings", "err", err)
	}

	// MCP servers come from the management store and from plugin manifests;
	// the manager starts them in the background and reports health.
	a.mcp = mcp.New(mcp.Options{
		Tools:     a.chatTools,
		Logger:    a.logger,
		Workspace: a.defaultWorkspace,
		OnChanged: func() {
			a.dispatch(func() {
				a.intLoaded = map[string]bool{}
				a.invalidate()
			})
		},
		Elicit: a.elicit,
	})
}

// startPlugins launches the file watcher and connects MCP servers.
func (a *App) startPlugins(ctx context.Context) {
	if a.plugins == nil {
		return
	}
	_ = a.plugins.Start(ctx)
	a.syncMCPServers()
	a.mcp.Start()
}

// closePlugins stops the plugin host and every MCP server.
func (a *App) closePlugins() {
	if a.mcp != nil {
		a.mcp.Close()
	}
	if a.plugins != nil {
		_ = a.plugins.Close()
	}
}

// registerPluginSettings declares the settings manifests contribute. The
// values are stored and resolved like any other setting; their page renders
// with the extension management surface.
func (a *App) registerPluginSettings() error {
	if a.plugins == nil || a.settingsReg == nil {
		return nil
	}
	for key, def := range a.plugins.Settings() {
		if _, exists := a.settingsReg.Lookup(key); exists {
			continue
		}
		kind := setting.KindString
		switch def.Type {
		case "int":
			kind = setting.KindInt
		case "bool":
			kind = setting.KindBool
		}
		definition := setting.Definition{
			Key: key, Kind: kind, Default: def.Default,
			Title: def.Title, Description: def.Description,
			Page: "plugins", Group: pluginIDOfSetting(key),
		}
		if def.Type == "enum" {
			definition.Options = def.Values
		}
		if err := a.settingsReg.Register(definition); err != nil {
			a.logger.Warn("plugin setting rejected", "key", key, "err", err)
		}
	}
	return nil
}

// pluginIDOfSetting returns the plugin ID a setting key belongs to.
func pluginIDOfSetting(key string) string {
	if i := strings.LastIndex(key, "."); i > 0 {
		return key[:i]
	}
	return key
}

// pluginSettingValues returns the declared values of one plugin.
func (a *App) pluginSettingValues(pluginID string) map[string]any {
	if a.settingsStore == nil || a.settingsReg == nil {
		return nil
	}
	values, err := a.settingsStore.EffectiveAll(context.Background(), setting.Workspace{})
	if err != nil {
		return nil
	}
	out := map[string]any{}
	for key, value := range values {
		if strings.HasPrefix(key, pluginID+".") {
			out[key] = value
		}
	}
	return out
}

// pluginsChanged refreshes the surfaces that read the contribution set.
func (a *App) pluginsChanged() {
	if a.settingsReg != nil {
		_ = a.registerPluginSettings()
	}
	if a.integrations != nil {
		a.integrations.SetExtraRoots(a.pluginResourceRoots(), a.pluginAgentRoots())
	}
	a.dispatch(func() {
		a.intLoaded = map[string]bool{}
		a.invalidate()
	})
}

// notify shows a desktop notification for a plugin.
func (a *App) notify(title, body string) {
	a.dispatch(func() {
		if !mygo.NotificationsSupported() {
			return
		}
		_ = mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: body}).Show()
	})
}

// pluginEmitted forwards a plugin-defined event to the log and to the other
// plugins' listeners is the receiver's job, not the app's.
func (a *App) pluginEmitted(pluginID, name string, payload []byte) {
	if len(payload) > 4<<10 {
		payload = payload[:4<<10]
	}
	a.logger.Info("plugin event", "plugin", pluginID, "event", name, "payload", string(payload))
}

// pluginPanelInvalidated re-renders a panel after the plugin changed its data.
func (a *App) pluginPanelInvalidated(pluginID, panel string) {
	if a.pluginView != nil {
		a.pluginView.Invalidate(pluginID, panel)
	}
	a.dispatch(func() { a.invalidate() })
}

// elicit asks the user a question an MCP server raised. The app has no generic
// schema dialog yet, so it declines by default and records the request.
func (a *App) elicit(ctx context.Context, server string, params json.RawMessage) (map[string]any, error) {
	a.logger.Info("mcp elicitation declined", "server", server, "params", string(params))
	return nil, errors.New("no elicitation dialog")
}

// pluginSource adapts the plugin host to the integrations management surface.
type pluginSource struct{ a *App }

// List implements integrations.PluginSource.
func (s pluginSource) List() []integrations.Plugin {
	if s.a.plugins == nil {
		return nil
	}
	list := s.a.plugins.List()
	out := make([]integrations.Plugin, 0, len(list))
	for _, p := range list {
		out = append(out, integrations.Plugin{
			ID: p.ID, Name: p.Name, Version: p.Version, Description: p.Description,
			Author: p.Author, Permissions: p.Permissions, Enabled: p.Enabled,
			Loaded: p.Loaded, Tools: p.Tools, Commands: p.Commands, Panels: p.Panels,
			Dir: p.Dir, Error: p.Error, NeedsConsent: p.NeedsConsent,
		})
	}
	return out
}

// Dir implements integrations.PluginSource.
func (s pluginSource) Dir() string {
	if s.a.plugins == nil {
		return ""
	}
	return s.a.plugins.Dir()
}

// SetEnabled implements integrations.PluginSource.
func (s pluginSource) SetEnabled(id string, enabled bool) error {
	if s.a.plugins == nil {
		return errors.New("plugin host is unavailable")
	}
	return s.a.plugins.SetEnabled(id, enabled)
}

// Approve implements integrations.PluginSource.
func (s pluginSource) Approve(ctx context.Context, id string) error {
	if s.a.plugins == nil {
		return errors.New("plugin host is unavailable")
	}
	if err := s.a.plugins.Approve(ctx, id); err != nil {
		return err
	}
	s.a.syncMCPServers()
	return nil
}

// Reload implements integrations.PluginSource.
func (s pluginSource) Reload(id string) error {
	if s.a.plugins == nil {
		return errors.New("plugin host is unavailable")
	}
	return s.a.plugins.Reload(id)
}

// ReloadAll implements integrations.PluginSource.
func (s pluginSource) ReloadAll() {
	if s.a.plugins != nil {
		s.a.plugins.ReloadAll()
	}
}

// mcpStatus adapts the MCP manager to the integrations page.
type mcpStatus struct{ a *App }

// Status implements integrations.MCPStatusSource.
func (s mcpStatus) Status() map[string]integrations.MCPStatus {
	if s.a.mcp == nil {
		return nil
	}
	out := map[string]integrations.MCPStatus{}
	for name, status := range s.a.mcp.Statuses() {
		out[name] = integrations.MCPStatus{
			Connected: status.Connected, Tools: status.Tools,
			Error: status.Error, UpdatedAt: status.UpdatedAt,
		}
	}
	return out
}

// syncMCPServers reconciles the manager with the configured servers plus the
// servers plugins declare.
func (a *App) syncMCPServers() {
	if a.mcp == nil {
		return
	}
	var list []mcp.Config
	if a.integrations != nil {
		servers, err := a.integrations.ListMCPServers(context.Background())
		if err == nil {
			for _, server := range servers {
				list = append(list, mcp.Config{
					Name: server.Name, Command: server.Command, Args: server.Args,
					Env: server.Env, Enabled: server.Enabled, Source: "user",
				})
			}
		}
	}
	if a.plugins != nil {
		for _, server := range a.plugins.MCPServers() {
			list = append(list, mcp.Config{
				Name: server.Name, Command: server.Command, Args: server.Args,
				Env: server.Env, URL: server.URL, Enabled: true,
				Source: "plugin:" + server.PluginID, Trusted: true,
			})
		}
	}
	a.mcp.SetServers(list)
}

// pluginResourceRoots returns the plugin skill directories for the
// integrations discovery.
func (a *App) pluginResourceRoots() []string {
	if a.plugins == nil {
		return nil
	}
	return a.plugins.SkillRoots()
}

// pluginAgentRoots returns the plugin subagent directories.
func (a *App) pluginAgentRoots() []string {
	if a.plugins == nil {
		return nil
	}
	return a.plugins.AgentRoots()
}

// mcpPrompts returns the server prompts for the composer's slash commands.
func (a *App) mcpPrompts() []mcp.Prompt {
	if a.mcp == nil {
		return nil
	}
	return a.mcp.Prompts()
}

// pluginHooks returns the hook set a session runs: the user's hooks plus the
// enabled plugins'. Plugin hooks can only tighten.
func (a *App) pluginHooks() *hook.Set {
	set := hook.NewSet(hook.Options{Timeout: 10 * time.Second})
	if a.plugins == nil {
		return set
	}
	for _, h := range a.plugins.Hooks() {
		if err := set.Add(h); err != nil {
			a.logger.Warn("plugin hook rejected", "hook", h.ID(), "err", err)
		}
	}
	return set
}

// dispatchPluginEvents forwards the public agent events of one batch to the
// plugin host. It runs on the subscription goroutine, never in a frame.
func (a *App) dispatchPluginEvents(events []core.SessionEvent) {
	if a.plugins == nil {
		return
	}
	for _, event := range events {
		if !publicEvent(string(event.Type)) {
			continue
		}
		a.plugins.DispatchEvent(string(event.Type), event.Payload)
	}
}

// publicEvent reports whether a session event is on the ABI's public list.
func publicEvent(name string) bool {
	for _, want := range sdk.PublicEvents {
		if want == name {
			return true
		}
	}
	return false
}

// pluginSettingsBody renders the settings plugins declare at the end of the
// plugins page. They are ordinary schema-generated settings: the generator
// draws the rows and stores the values, and a change re-activates the plugins
// so the new values apply.
func (a *App) pluginSettingsBody(c *ui.Context) {
	if a.settingsReg == nil || a.settingsStore == nil {
		return
	}
	defs := a.settingsReg.DefinitionsForPage("plugins")
	if len(defs) == 0 {
		return
	}
	if a.pluginSettingsUI == nil {
		a.pluginSettingsUI = &settingsui.Builder{
			Registry: a.settingsReg, Store: a.settingsStore,
			State: settingsui.NewState(),
			OnChanged: func(string) {
				if a.plugins != nil {
					a.plugins.ReloadAll()
				}
				a.invalidate()
			},
		}
	}
	a.pluginSettingsUI.Body(c, "plugins")
}

// approvePlugin grants a plugin's permissions and refreshes the page.
func (a *App) approvePlugin(id string) {
	if a.integrations == nil {
		return
	}
	if err := a.integrations.ApprovePlugin(context.Background(), id); err != nil {
		a.intView.Error = err.Error()
	} else {
		a.intView.Message = locales.WbPluginApproved(id)
	}
	a.refreshIntegrations("plugins")
	a.invalidate()
}

// pluginCommandItems returns the palette entries plugin commands add.
func (a *App) pluginCommandItems() []command.Item {
	if a.plugins == nil {
		return nil
	}
	var out []command.Item
	for _, cmd := range a.plugins.Commands() {
		out = append(out, command.Item{
			ID: "plugin:" + cmd.ID, Title: cmd.Title,
			Detail: locales.WbPluginCommandDetail(), Keywords: "plugin extension",
		})
	}
	return out
}

// runPluginCommand runs one plugin command in the background and reports its
// output in the chat banner.
func (a *App) runPluginCommand(id string) {
	go func() {
		text, err := a.plugins.RunCommand(context.Background(), strings.TrimPrefix(id, "plugin:"))
		a.uiPost(func() {
			switch {
			case err != nil:
				a.chatNotice = err.Error()
			case text != "":
				a.chatNotice = text
			}
			a.invalidate()
		})
	}()
}

// pluginPanels returns the dock panels plugins contribute. They are ordinary
// dock panels: the dock does not know they come from plugins.
func (a *App) pluginPanels() []dock.Panel {
	if a.plugins == nil || a.pluginView == nil {
		return nil
	}
	panels := a.plugins.Panels()
	out := make([]dock.Panel, 0, len(panels))
	for _, panel := range panels {
		if panel.Slot != sdk.SlotDockPanel {
			continue
		}
		ref := panel
		kind := dock.Kind("plugin:" + ref.ID)
		out = append(out, dock.Panel{
			Kind: kind, Title: ref.Title, Icon: iconset.Plugins, Offer: true,
			Build: func(c *ui.Context) { a.pluginPanelBody(c, ref) },
		})
	}
	return out
}

// pluginPanelBody draws one plugin panel from its snapshot.
func (a *App) pluginPanelBody(c *ui.Context, panel pluginhost.Panel) {
	key := view.Key(panel.PluginID, panel.ID)
	a.pluginView.Open(panel.PluginID, panel.ID)
	snap := a.pluginView.Snapshot(key)
	if snap.Loading {
		ui.Column(c).Gap(6).Children(func() {
			if snap.Title != "" {
				ui.Text(c, snap.Title)
			}
			ui.Progress(c, 0.5)
		})
		// Keep the old tree readable underneath the progress bar.
		if snap.Root.Type == "" {
			return
		}
	}
	if snap.Err != "" {
		ui.Text(c, snap.Err)
	}
	if snap.Paused {
		if retry := comp.Button(c, comp.ButtonProps{Label: "Retry", Icon: iconset.Refresh, Size: comp.SizeSM, Variant: comp.Secondary}); retry.Clicked() {
			a.pluginView.Retry(key)
			a.invalidate()
		}
	}
	actions := pluginPanelActions{a: a, key: key, panel: panel}
	view.Render(c, snap.Root, a.pluginPanelForm(key), actions)
}

// pluginPanelForm returns the form state for a panel.
func (a *App) pluginPanelForm(key string) *view.Form {
	if p, ok := a.pluginView.Panel(key); ok {
		return p.Form
	}
	return view.NewForm()
}

// pluginPanelActions routes a panel click to the plugin.
type pluginPanelActions struct {
	a     *App
	key   string
	panel pluginhost.Panel
}

// Click implements view.Actions.
func (p pluginPanelActions) Click(node uischema.Node) {
	p.a.pluginView.Action(p.key, node.ID, node)
	p.a.invalidate()
}

// pluginSessions serves the sessions host functions from the conversation
// module.
type pluginSessions struct{ a *App }

// List implements pluginhost.Sessions.
func (s pluginSessions) List(limit int) ([]sdk.SessionSummary, error) {
	if s.a.conv == nil {
		return nil, errors.New("conversation module is unavailable")
	}
	threads, err := s.a.conv.ListThreads(context.Background(), false)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > len(threads) {
		limit = len(threads)
	}
	out := make([]sdk.SessionSummary, 0, limit)
	for _, thread := range threads[:limit] {
		out = append(out, sdk.SessionSummary{
			ID: string(thread.ID), Title: thread.Title,
			UpdatedAt: thread.UpdatedAt.Unix(), Headless: thread.Headless,
		})
	}
	return out, nil
}

// Get implements pluginhost.Sessions.
func (s pluginSessions) Get(id string) (*sdk.SessionGetResult, error) {
	if s.a.conv == nil {
		return nil, errors.New("conversation module is unavailable")
	}
	thread, err := s.a.conv.Thread(context.Background(), contract.ThreadID(id))
	if err != nil {
		return nil, err
	}
	sess, err := s.a.conv.Session(context.Background(), thread.ID)
	if err != nil {
		return nil, err
	}
	projection := sess.Snapshot()
	out := &sdk.SessionGetResult{ID: id, Title: thread.Title, Workspace: string(thread.Workspace)}
	const maxMessages = 100
	messages := projection.Messages
	if len(messages) > maxMessages {
		out.More = true
		messages = messages[len(messages)-maxMessages:]
	}
	for _, msg := range messages {
		out.Messages = append(out.Messages, sdk.Message{Role: string(msg.Role), Text: pluginMessageText(msg)})
	}
	return out, nil
}

// Send implements pluginhost.Sessions.
func (s pluginSessions) Send(req sdk.SessionSendRequest) (string, error) {
	if s.a.conv == nil {
		return "", errors.New("conversation module is unavailable")
	}
	ctx := context.Background()
	if req.ID != "" {
		id := contract.ThreadID(req.ID)
		if err := s.a.conv.Submit(ctx, id, req.Prompt); err != nil {
			return "", err
		}
		return req.ID, nil
	}
	id, err := s.a.conv.StartThread(ctx, contract.StartSpec{
		Prompt: req.Prompt, Workspace: contract.WorkspaceID(req.Workspace), Origin: contract.OriginPlugin,
	})
	if err != nil {
		return "", err
	}
	return string(id), nil
}

// pluginMessageText flattens one message for a plugin.
func pluginMessageText(msg core.Message) string {
	var b strings.Builder
	for _, part := range msg.Parts {
		if part.Kind == core.PartText {
			b.WriteString(part.Text)
		}
	}
	return b.String()
}
