// Package api is the plugin ABI: the names, payloads, permissions and public
// slot IDs that a plugin and the host both depend on.
//
// The ABI is versioned by Version. The host refuses a plugin whose
// engines.api is newer than it supports, and the payload shapes below are the
// wire format: changing a field name is a breaking change.
//
// # Memory protocol
//
// A plugin is a wasip1 reactor module. The host calls exports after
// _initialize:
//
//	veylo_abi()            → the ABI version
//	veylo_init()           → (status<<32)|len; error JSON in the result buffer
//	veylo_alloc(size)      → handle to a size-byte buffer
//	veylo_free(handle)     → release it
//	veylo_data(handle)     → (ptr<<32)|len of that buffer in plugin memory
//	veylo_host_result()    → (ptr<<32)|len of the fixed host-result buffer
//	veylo_invoke(fn, args) → (status<<32)|handle; status 0 ok, 1 error
//
// fn and args are handles to buffers the host allocated through veylo_alloc.
// Handles exist because a Go wasm slice's pointer does not keep the slice
// alive: the PDK holds every live buffer in a table and the host only ever
// uses handles it has received or created between calls. A host function
// writes its result into the buffer reported by veylo_host_result and returns
// (status<<32)|len; the host never calls back into the plugin while the plugin
// is inside a host call.
package api

import (
	"encoding/json"
	"fmt"
	"strings"

	"veylo/sdk/uischema"
)

// Version is the ABI major version. The host supports exactly this one, so a
// mismatch is a load error rather than a degraded mode.
const Version = 1

// HostModule is the import module a plugin declares for host functions.
const HostModule = "veylo_v1"

// Exports the host calls on a plugin.
const (
	ExportABI        = "veylo_abi"
	ExportInit       = "veylo_init"
	ExportAlloc      = "veylo_alloc"
	ExportFree       = "veylo_free"
	ExportData       = "veylo_data"
	ExportHostResult = "veylo_host_result"
	ExportInvoke     = "veylo_invoke"
)

// HostResultCap is the size of the plugin-owned buffer host functions write
// their JSON result into. Results beyond it are reported as an error instead
// of being silently cut: a plugin that returns more than a megabyte of kv data
// is a bug, not a large payload.
const HostResultCap = 1 << 20

// Invoke functions: the first argument of veylo_invoke.
const (
	FnActivate    = "activate"
	FnDeactivate  = "deactivate"
	FnToolPlan    = "tool_plan"
	FnToolCall    = "tool_call"
	FnCommandRun  = "command_run"
	FnHook        = "hook"
	FnPanelRender = "panel_render"
	FnPanelAction = "panel_action"
	FnEvent       = "event"
)

// Host functions, exported by the host module. Each takes a (ptr,len) JSON
// request and returns the length of the JSON result in the host-result buffer.
const (
	HostLog             = "log"
	HostKVGet           = "kv_get"
	HostKVSet           = "kv_set"
	HostKVDelete        = "kv_delete"
	HostKVList          = "kv_list"
	HostSecretGet       = "secret_get"
	HostFSRead          = "fs_read"
	HostFSWrite         = "fs_write"
	HostHTTPFetch       = "http_fetch"
	HostSessionsList    = "sessions_list"
	HostSessionsGet     = "sessions_get"
	HostSessionsSend    = "sessions_send"
	HostNotify          = "notify"
	HostPanelInvalidate = "panel_invalidate"
	HostEmit            = "emit"
)

// HostFunctions is every host function, for conformance tests and docs.
var HostFunctions = []string{
	HostLog, HostKVGet, HostKVSet, HostKVDelete, HostKVList, HostSecretGet,
	HostFSRead, HostFSWrite, HostHTTPFetch, HostSessionsList, HostSessionsGet,
	HostSessionsSend, HostNotify, HostPanelInvalidate, HostEmit,
}

// InvokeFunctions is every function a plugin may export through veylo_invoke.
var InvokeFunctions = []string{
	FnActivate, FnDeactivate, FnToolPlan, FnToolCall, FnCommandRun, FnHook,
	FnPanelRender, FnPanelAction, FnEvent,
}

// Permission kinds a manifest may name.
const (
	PermFSReadWorkspace  = "fs:read:workspace"
	PermFSWriteWorkspace = "fs:write:workspace"
	PermFSReadPlugin     = "fs:read:plugin"
	// PermNetPrefix is followed by a host pattern, such as net:api.github.com
	// or net:*.github.com.
	PermNetPrefix     = "net:"
	PermAgentTools    = "agent:tools"
	PermAgentHooks    = "agent:hooks"
	PermSessionsRead  = "sessions:read"
	PermSessionsWrite = "sessions:write"
	PermUIPanel       = "ui:panel"
	PermUICommands    = "ui:commands"
	PermStorage       = "storage"
	PermSecrets       = "secrets"
	PermNotify        = "notify"
)

// Permission is a parsed permission entry.
type Permission struct {
	Raw string
	// Kind is the permission without its argument, such as "net" for
	// "net:api.github.com".
	Kind string
	// Arg is the part after the kind, such as the host pattern.
	Arg string
}

// ParsePermission validates one manifest permission.
func ParsePermission(raw string) (Permission, error) {
	p := Permission{Raw: raw}
	if strings.HasPrefix(raw, PermNetPrefix) {
		p.Kind = "net"
		p.Arg = strings.TrimSpace(strings.TrimPrefix(raw, PermNetPrefix))
		if p.Arg == "" {
			return p, fmt.Errorf("permission %q has no host pattern", raw)
		}
		return p, nil
	}
	switch raw {
	case PermFSReadWorkspace, PermFSWriteWorkspace, PermFSReadPlugin,
		PermAgentTools, PermAgentHooks, PermSessionsRead, PermSessionsWrite,
		PermUIPanel, PermUICommands, PermStorage, PermSecrets, PermNotify:
		p.Kind = raw
		return p, nil
	}
	return p, fmt.Errorf("unknown permission %q", raw)
}

// AllowsHost reports whether a net permission covers host. Patterns are exact
// or use a leading "*." wildcard for subdomains; "*" alone allows everything
// and is rejected at install time because it makes the consent screen
// meaningless.
func (p Permission) AllowsHost(host string) bool {
	if p.Kind != "net" {
		return false
	}
	host = strings.ToLower(host)
	pat := strings.ToLower(p.Arg)
	if pat == host {
		return true
	}
	if strings.HasPrefix(pat, "*.") {
		suffix := pat[1:] // ".example.com"
		return strings.HasSuffix(host, suffix) && len(host) > len(suffix)
	}
	return false
}

// ToolEffects are the effect names a manifest and a plan may use, matching the
// agent's tool.Effects.
const (
	EffectRead        = "read"
	EffectWrite       = "write"
	EffectExec        = "exec"
	EffectNetwork     = "network"
	EffectExternal    = "external"
	EffectOutside     = "outside"
	EffectDestructive = "destructive"
)

// ToolEffects is every valid effect name.
var ToolEffects = []string{
	EffectRead, EffectWrite, EffectExec, EffectNetwork, EffectExternal,
	EffectOutside, EffectDestructive,
}

// HookEvents are the lifecycle points a plugin hook may subscribe to.
var HookEvents = []string{
	"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse",
	"PreCompact", "Stop",
}

// Public slot IDs a plugin may contribute to. This is the public subset of the
// slot table in internal/contract/slot.go; the host maps one to the other and
// fails a test if they drift.
const (
	SlotSidebarSection = "shell.sidebar.section"
	SlotStatusbarItem  = "shell.statusbar.item"
	SlotDockPanel      = "shell.dock.panel"
	SlotComposerSlash  = "conv.composer.slash"
	SlotSettingsPage   = "settings.page"
)

// PublicSlots is every slot ID a plugin manifest may name.
var PublicSlots = []string{
	SlotSidebarSection, SlotStatusbarItem, SlotDockPanel, SlotComposerSlash,
	SlotSettingsPage,
}

// PublicEvents are the agent events forwarded to plugins. Everything else
// stays inside the session actor.
var PublicEvents = []string{
	"turn.started", "turn.ended", "tool.started", "tool.finished",
	"interaction.requested", "interaction.resolved", "subagent.finished",
	"recovery.applied",
}

// InitRequest is the argument of activate and of veylo_init.
type InitRequest struct {
	ID        string         `json:"id"`
	Version   string         `json:"version"`
	Dir       string         `json:"dir"`      // the plugin's own directory
	DataDir   string         `json:"data_dir"` // per-plugin storage directory
	Workspace string         `json:"workspace,omitempty"`
	Settings  map[string]any `json:"settings,omitempty"`
}

// ToolPlanRequest is the argument of tool_plan.
type ToolPlanRequest struct {
	Name      string          `json:"name"`
	Args      json.RawMessage `json:"args"`
	Session   string          `json:"session,omitempty"`
	Workspace string          `json:"workspace,omitempty"`
}

// Target is one thing a plan intends to touch.
type Target struct {
	Kind     string   `json:"kind"` // path, command, host, resource
	Value    string   `json:"value"`
	Argv     []string `json:"argv,omitempty"`
	Dynamic  bool     `json:"dynamic,omitempty"`
	ReadOnly bool     `json:"read_only,omitempty"`
}

// Access is one resource a call touches, for parallel scheduling.
type Access struct {
	Key       string `json:"key"`
	Mode      string `json:"mode"` // read or write
	Exclusive bool   `json:"exclusive,omitempty"`
}

// ToolPlanResult is what tool_plan returns. A plugin that does not export
// tool_plan gets a plan derived from the manifest's static effects.
type ToolPlanResult struct {
	Effects  []string        `json:"effects"`
	Targets  []Target        `json:"targets,omitempty"`
	Access   []Access        `json:"access,omitempty"`
	Dialect  string          `json:"dialect,omitempty"`
	Preview  json.RawMessage `json:"preview,omitempty"`
	Tracking struct {
		Level string   `json:"level,omitempty"` // none, exact, snapshot
		Paths []string `json:"paths,omitempty"`
	} `json:"tracking,omitempty"`
}

// ToolCallRequest is the argument of tool_call.
type ToolCallRequest struct {
	Name      string          `json:"name"`
	Args      json.RawMessage `json:"args"`
	CallID    string          `json:"call_id,omitempty"`
	Session   string          `json:"session,omitempty"`
	Workspace string          `json:"workspace,omitempty"`
}

// Artifact is a file a tool result produced.
type Artifact struct {
	Name      string `json:"name"`
	MediaType string `json:"media_type,omitempty"`
	Data      []byte `json:"data,omitempty"`
}

// ToolCallResult is what tool_call returns.
type ToolCallResult struct {
	Text      string          `json:"text"`
	Display   json.RawMessage `json:"display,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
	Artifacts []Artifact      `json:"artifacts,omitempty"`
}

// CommandRunRequest is the argument of command_run.
type CommandRunRequest struct {
	ID        string `json:"id"`
	Session   string `json:"session,omitempty"`
	Workspace string `json:"workspace,omitempty"`
}

// CommandRunResult is what command_run returns.
type CommandRunResult struct {
	Text string `json:"text,omitempty"`
}

// HookRequest is the argument of hook.
type HookRequest struct {
	Event   string          `json:"event"`
	Session string          `json:"session,omitempty"`
	Turn    string          `json:"turn,omitempty"`
	Tool    string          `json:"tool,omitempty"`
	Args    json.RawMessage `json:"args,omitempty"`
	Prompt  string          `json:"prompt,omitempty"`
	Result  string          `json:"result,omitempty"`
	IsError bool            `json:"is_error,omitempty"`
}

// HookResult is what hook returns. Decision is none, allow, ask or deny; a
// plugin hook may only tighten, which the host enforces.
type HookResult struct {
	Decision string          `json:"decision,omitempty"`
	Reason   string          `json:"reason,omitempty"`
	Args     json.RawMessage `json:"args,omitempty"`
	Context  string          `json:"context,omitempty"`
}

// PanelRenderRequest is the argument of panel_render.
type PanelRenderRequest struct {
	Panel     string            `json:"panel"`
	Form      map[string]string `json:"form,omitempty"`
	Session   string            `json:"session,omitempty"`
	Workspace string            `json:"workspace,omitempty"`
}

// PanelActionRequest is the argument of panel_action: the node the user
// activated plus the current form values.
type PanelActionRequest struct {
	Panel string            `json:"panel"`
	Node  string            `json:"node"`
	Kind  string            `json:"kind,omitempty"`
	Value string            `json:"value,omitempty"`
	Form  map[string]string `json:"form,omitempty"`
	// Payload is the action's opaque data, echoed from the rendered node.
	Payload json.RawMessage `json:"payload,omitempty"`
}

// PanelResult is what panel_render and panel_action return.
type PanelResult struct {
	Title string        `json:"title,omitempty"`
	Root  uischema.Node `json:"root"`
}

// EventRequest is the argument of event.
type EventRequest struct {
	Name    string          `json:"name"`
	Payload json.RawMessage `json:"payload,omitempty"`
	// Lagged is how many earlier events this plugin's queue dropped. It is
	// sent with the next delivered event, so the plugin knows to re-query.
	Lagged int `json:"lagged,omitempty"`
}

// LogRequest is the argument of the log host function.
type LogRequest struct {
	Level   string `json:"level"` // debug, info, warn, error
	Message string `json:"message"`
}

// KVGetRequest, KVSetRequest, KVDeleteRequest and KVListRequest address the
// plugin's private key-value store under the storage permission.
type KVGetRequest struct {
	Key string `json:"key"`
}

// KVGetResult is the answer to KVGetRequest.
type KVGetResult struct {
	Value string `json:"value,omitempty"`
	Found bool   `json:"found"`
}

// KVSetRequest writes one key.
type KVSetRequest struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// KVDeleteRequest removes one key.
type KVDeleteRequest struct {
	Key string `json:"key"`
}

// KVListRequest lists keys with a prefix.
type KVListRequest struct {
	Prefix string `json:"prefix,omitempty"`
}

// KVListResult is the answer to KVListRequest.
type KVListResult struct {
	Keys []string `json:"keys"`
}

// SecretRequest reads a secret from the plugin's namespace.
type SecretRequest struct {
	Key string `json:"key"`
}

// SecretResult is the answer to SecretRequest.
type SecretResult struct {
	Value string `json:"value,omitempty"`
	Found bool   `json:"found"`
}

// FSReadRequest reads a file the plugin is allowed to see.
type FSReadRequest struct {
	Path string `json:"path"`
}

// FSReadResult is the answer to FSReadRequest; a file beyond the cap is
// reported as truncated rather than returned whole.
type FSReadResult struct {
	Data      []byte `json:"data,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

// FSWriteRequest writes a file inside the allowed roots.
type FSWriteRequest struct {
	Path   string `json:"path"`
	Data   []byte `json:"data"`
	Create bool   `json:"create,omitempty"`
}

// HTTPRequest is an outbound request, allowed only for the manifest's hosts.
type HTTPRequest struct {
	Method  string            `json:"method,omitempty"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    []byte            `json:"body,omitempty"`
}

// HTTPResponse is the answer to HTTPRequest.
type HTTPResponse struct {
	Status    int               `json:"status"`
	Headers   map[string]string `json:"headers,omitempty"`
	Body      []byte            `json:"body,omitempty"`
	Truncated bool              `json:"truncated,omitempty"`
}

// SessionSummary is one row of sessions_list.
type SessionSummary struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	UpdatedAt int64  `json:"updated_at"`
	Headless  bool   `json:"headless,omitempty"`
}

// SessionsListRequest filters sessions_list.
type SessionsListRequest struct {
	Limit int `json:"limit,omitempty"`
}

// SessionsListResult is the answer to SessionsListRequest.
type SessionsListResult struct {
	Sessions []SessionSummary `json:"sessions"`
}

// SessionGetRequest reads one session's transcript.
type SessionGetRequest struct {
	ID string `json:"id"`
}

// Message is one transcript line.
type Message struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// SessionGetResult is the answer to SessionGetRequest.
type SessionGetResult struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Messages  []Message `json:"messages"`
	More      bool      `json:"more,omitempty"`
	Workspace string    `json:"workspace,omitempty"`
}

// SessionSendRequest starts or continues a session.
type SessionSendRequest struct {
	ID        string `json:"id,omitempty"`
	Prompt    string `json:"prompt"`
	Workspace string `json:"workspace,omitempty"`
}

// SessionSendResult is the answer to SessionSendRequest.
type SessionSendResult struct {
	ID string `json:"id"`
}

// NotifyRequest raises a system notification.
type NotifyRequest struct {
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
}

// PanelInvalidateRequest asks the host to re-render a panel.
type PanelInvalidateRequest struct {
	Panel string `json:"panel"`
}

// EmitRequest sends a plugin-defined event to the host and to other plugins.
type EmitRequest struct {
	Name    string          `json:"name"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// Error is the body of a failed invoke or host call.
type Error struct {
	Error string `json:"error"`
}
