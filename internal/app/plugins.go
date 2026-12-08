package app

// Plugin and MCP wiring: the composition root owns the plugin host, the panel
// snapshots and the MCP manager, and adapts them to the modules that may not
// import them (the integrations page) and to the agent runtime (tools, hooks,
// commands).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/egoist/mygo/ui/command"
	"veylo/internal/agent/core"
	"veylo/internal/base/db"
	"veylo/internal/base/secret"
	"veylo/internal/base/setting"

	"veylo/internal/contract"
	"veylo/internal/features/integrations"
	"veylo/internal/kit/errs"
	"veylo/internal/locales"
	"veylo/internal/plugin/grant"
	pluginhost "veylo/internal/plugin/host"
	"veylo/internal/plugin/mcp"
	"veylo/internal/plugin/view"
	"veylo/internal/workbench/settingsui"
	"veylo/internal/workbench/slot"
	sdk "veylo/sdk/api"
)

// initPlugins creates the plugin host and the MCP manager and declares the
// plugin settings. It must run after the database and settings registry exist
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
		Locale:           func() string { return i18n.Locale() },
		Secrets:          a.pluginSecret,
		PutBlob:          a.pluginBlob,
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
	a.syncPluginThemes()
	a.pluginView = view.New(view.Options{
		Host:      host,
		Post:      func(fn func()) { a.uiPost(fn) },
		OnChanged: func() { a.uiPost(a.invalidate) },
	})
	if err := a.registerPluginSettings(); err != nil {
		a.logger.Warn("plugin settings", "err", err)
	}

	// MCP servers come from the management store and from plugin manifests;
	// the manager connects them lazily on first use and reports health.
	a.mcp = mcp.New(mcp.Options{
		Tools:     a.chatTools,
		Logger:    a.logger,
		Workspace: a.defaultWorkspace,
		Lazy:      true,
		OnChanged: func() {
			a.dispatch(func() {
				a.int.Loaded = map[string]bool{}
				a.invalidate()
			})
		},
	})
}

func (a *App) startPlugins(ctx context.Context) {
	if a.plugins == nil {
		return
	}
	_ = a.plugins.Start(ctx)
	a.syncMCPServers()
	a.mcp.Start()
}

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

func pluginIDOfSetting(key string) string {
	if i := strings.LastIndex(key, "."); i > 0 {
		return key[:i]
	}
	return key
}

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

func (a *App) pluginsChanged() {
	if a.settingsReg != nil {
		_ = a.registerPluginSettings()
	}
	if a.integrations != nil {
		a.integrations.SetExtraRoots(a.pluginResourceRoots(), a.pluginAgentRoots())
	}
	a.syncPluginPanels()
	a.syncPluginThemes()
	a.dispatch(func() {
		a.int.Loaded = map[string]bool{}
		a.invalidate()
	})
}

func (a *App) notify(title, body string) {
	a.dispatch(func() {
		if !mygo.NotificationsSupported() {
			return
		}
		_ = mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: body}).Show()
	})
}

// pluginEmitted logs a plugin-defined event with its payload truncated to
// 4 KiB. Delivering it to other plugins is the receiver's job, not the app's.
func (a *App) pluginEmitted(pluginID, name string, payload []byte) {
	if len(payload) > 4<<10 {
		payload = payload[:4<<10]
	}
	a.logger.Info("plugin event", "plugin", pluginID, "event", name, "payload", string(payload))
}

func (a *App) pluginPanelInvalidated(pluginID, panel string) {
	if a.pluginView != nil {
		a.pluginView.Invalidate(pluginID, panel)
	}
	a.dispatch(func() { a.invalidate() })
}

// pluginSource adapts the plugin host to the integrations management surface.
type pluginSource struct{ a *App }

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

func (s pluginSource) Dir() string {
	if s.a.plugins == nil {
		return ""
	}
	return s.a.plugins.Dir()
}

func (s pluginSource) SetEnabled(id string, enabled bool) error {
	if s.a.plugins == nil {
		return errors.New("plugin host is unavailable")
	}
	return s.a.plugins.SetEnabled(id, enabled)
}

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

func (s pluginSource) Reload(id string) error {
	if s.a.plugins == nil {
		return errors.New("plugin host is unavailable")
	}
	return s.a.plugins.Reload(id)
}

func (s pluginSource) ReloadAll() {
	if s.a.plugins != nil {
		s.a.plugins.ReloadAll()
	}
}

// mcpStatus adapts the MCP manager to the integrations page.
type mcpStatus struct{ a *App }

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

// wakeMCP starts the lazy MCP servers on first use. The manager is created in
// lazy mode, so nothing starts at launch; the first chat turn or the MCP
// management page connects them.
func (a *App) wakeMCP() {
	if a.mcp != nil {
		a.mcp.Wake()
	}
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
				if !server.Consented {
					continue // configured but not yet accepted: never connect
				}
				list = append(list, mcp.Config{
					Name: server.Name, Command: server.Command, Args: server.Args,
					Env: server.Env, URL: server.URL, Enabled: server.Enabled,
					Trusted: server.Trusted, OAuth: a.mcpOAuth(server), Source: "user",
				})
			}
		}
	}
	list = append(list, a.workspaceMCPServers()...)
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

func (a *App) pluginResourceRoots() []string {
	if a.plugins == nil {
		return nil
	}
	return a.plugins.SkillRoots()
}

func (a *App) pluginAgentRoots() []string {
	if a.plugins == nil {
		return nil
	}
	return a.plugins.AgentRoots()
}

func (a *App) mcpPrompts() []mcp.Prompt {
	if a.mcp == nil {
		return nil
	}
	return a.mcp.Prompts()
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

func publicEvent(name string) bool {
	for _, want := range sdk.PublicEvents {
		if want == name {
			return true
		}
	}
	return false
}

// pluginSettingsBody renders the settings plugins declare at the end of the
// plugins page; a change re-activates the plugins so the new values apply.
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

func (a *App) approvePlugin(id string) {
	if a.integrations == nil {
		return
	}
	if err := a.integrations.ApprovePlugin(context.Background(), id); err != nil {
		a.int.View.Error = err.Error()
	} else {
		a.int.View.Message = locales.WbPluginApproved(id)
	}
	a.refreshIntegrations("plugins")
	a.invalidate()
}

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
				a.chat.Notice = err.Error()
			case text != "":
				a.chat.Notice = text
			}
			a.invalidate()
		})
	}()
}

func (a *App) syncPluginPanels() {
	if a.plugins == nil || a.slots == nil || a.pluginView == nil {
		return
	}
	view.Contribute(a.slots, a.plugins.Panels(), a.pluginView)
}

// pluginSessions serves the sessions host functions from the conversation
// module.
type pluginSessions struct{ a *App }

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

func pluginMessageText(msg core.Message) string {
	var b strings.Builder
	for _, part := range msg.Parts {
		if part.Kind == core.PartText {
			b.WriteString(part.Text)
		}
	}
	return b.String()
}

// pluginSecret reads a plugin's own secret namespace. A missing key is not an
// error: the plugin can prompt for it.
func (a *App) pluginSecret(pluginID, key string) (string, bool, error) {
	if a.secrets == nil {
		return "", false, nil
	}
	value, err := a.secrets.Get(secret.Ref{Owner: "plugin/" + pluginID, Name: key})
	if errors.Is(err, errs.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return string(value), true, nil
}

// pluginBlob stores a tool artifact in the CAS and returns its reference.
func (a *App) pluginBlob(data []byte, name, mime string) (core.ArtifactRef, error) {
	if a.blobs == nil {
		return core.ArtifactRef{}, errs.Newf(errs.ErrUnsupported, "no blob store")
	}
	ref, err := a.blobs.Put(context.Background(), bytes.NewReader(data))
	if err != nil {
		return core.ArtifactRef{}, err
	}
	// Plugin artifacts have no per-session owner; the stable owner keeps GC
	// from reclaiming bytes a plugin result still references.
	_ = a.blobs.Ref(context.Background(), ref.Hash, "plugin")
	return core.ArtifactRef{Hash: ref.Hash, Size: ref.Size, Name: name, MIME: mime}, nil
}

// workspaceMCPServers reads <workspace>/.veylo/mcp.json. An untrusted folder's
// file is configuration the user has not reviewed, so it contributes nothing.
func (a *App) workspaceMCPServers() []mcp.Config {
	root := a.defaultWorkspace()
	if root == "" || !a.scopeForRoot(root).Trusted {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(root, ".veylo", "mcp.json"))
	if err != nil {
		return nil
	}
	var doc struct {
		Servers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
			URL     string            `json:"url"`
		} `json:"mcpServers"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return nil
	}
	var out []mcp.Config
	for name, spec := range doc.Servers {
		out = append(out, mcp.Config{
			Name: name, Command: spec.Command, Args: spec.Args, Env: spec.Env,
			URL: spec.URL, Enabled: true, Source: "workspace",
		})
	}
	return out
}

// mcpOAuth builds a remote server's OAuth client, reading the client secret
// from the credential store. A missing secret is allowed: a public client can
// use client credentials without one.
func (a *App) mcpOAuth(server integrations.MCPServer) *mcp.OAuthConfig {
	if server.OAuthTokenURL == "" {
		return nil
	}
	secretValue := ""
	if server.OAuthSecretRef != "" && a.secrets != nil {
		if ref, err := secret.Parse(server.OAuthSecretRef); err == nil {
			if value, err := a.secrets.Get(ref); err == nil {
				secretValue = string(value)
			}
		}
	}
	return &mcp.OAuthConfig{
		TokenURL: server.OAuthTokenURL, ClientID: server.OAuthClientID,
		ClientSecret: secretValue, Scopes: server.OAuthScopes,
	}
}
