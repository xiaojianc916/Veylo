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

const Version = 1

const HostModule = "veylo_v1"

const (
	ExportABI        = "veylo_abi"
	ExportInit       = "veylo_init"
	ExportAlloc      = "veylo_alloc"
	ExportFree       = "veylo_free"
	ExportData       = "veylo_data"
	ExportHostResult = "veylo_host_result"
	ExportInvoke     = "veylo_invoke"
)

const HostResultCap = 1 << 20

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

var HostFunctions = []string{
	HostLog, HostKVGet, HostKVSet, HostKVDelete, HostKVList, HostSecretGet,
	HostFSRead, HostFSWrite, HostHTTPFetch, HostSessionsList, HostSessionsGet,
	HostSessionsSend, HostNotify, HostPanelInvalidate, HostEmit,
}

var InvokeFunctions = []string{
	FnActivate, FnDeactivate, FnToolPlan, FnToolCall, FnCommandRun, FnHook,
	FnPanelRender, FnPanelAction, FnEvent,
}

const (
	PermFSReadWorkspace  = "fs:read:workspace"
	PermFSWriteWorkspace = "fs:write:workspace"
	PermFSReadPlugin     = "fs:read:plugin"
	PermNetPrefix        = "net:"
	PermAgentTools       = "agent:tools"
	PermAgentHooks       = "agent:hooks"
	PermSessionsRead     = "sessions:read"
	PermSessionsWrite    = "sessions:write"
	PermUIPanel          = "ui:panel"
	PermUICommands       = "ui:commands"
	PermStorage          = "storage"
	PermSecrets          = "secrets"
	PermNotify           = "notify"
)

type Permission struct {
	Raw  string
	Kind string
	Arg  string
}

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
		suffix := pat[1:]
		return strings.HasSuffix(host, suffix) && len(host) > len(suffix)
	}
	return false
}

const (
	EffectRead        = "read"
	EffectWrite       = "write"
	EffectExec        = "exec"
	EffectNetwork     = "network"
	EffectExternal    = "external"
	EffectOutside     = "outside"
	EffectDestructive = "destructive"
)

var ToolEffects = []string{
	EffectRead, EffectWrite, EffectExec, EffectNetwork, EffectExternal,
	EffectOutside, EffectDestructive,
}

var HookEvents = []string{
	"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse",
	"PreCompact", "Stop",
}

const (
	SlotSidebarSection = "shell.sidebar.section"
	SlotStatusbarItem  = "shell.statusbar.item"
	SlotDockPanel      = "shell.dock.panel"
	SlotComposerSlash  = "conv.composer.slash"
	SlotSettingsPage   = "settings.page"
)

var PublicSlots = []string{
	SlotSidebarSection, SlotStatusbarItem, SlotDockPanel, SlotComposerSlash,
	SlotSettingsPage,
}

var PublicEvents = []string{
	"turn.started", "turn.ended", "tool.started", "tool.finished",
	"interaction.requested", "interaction.resolved", "subagent.finished",
	"recovery.applied",
}

type InitRequest struct {
	ID        string         `json:"id"`
	Version   string         `json:"version"`
	Dir       string         `json:"dir"`
	DataDir   string         `json:"data_dir"`
	Workspace string         `json:"workspace,omitempty"`
	Settings  map[string]any `json:"settings,omitempty"`
}

type ToolPlanRequest struct {
	Name      string          `json:"name"`
	Args      json.RawMessage `json:"args"`
	Session   string          `json:"session,omitempty"`
	Workspace string          `json:"workspace,omitempty"`
}

type Target struct {
	Kind     string   `json:"kind"`
	Value    string   `json:"value"`
	Argv     []string `json:"argv,omitempty"`
	Dynamic  bool     `json:"dynamic,omitempty"`
	ReadOnly bool     `json:"read_only,omitempty"`
}

type Access struct {
	Key       string `json:"key"`
	Mode      string `json:"mode"`
	Exclusive bool   `json:"exclusive,omitempty"`
}

type ToolPlanResult struct {
	Effects  []string        `json:"effects"`
	Targets  []Target        `json:"targets,omitempty"`
	Access   []Access        `json:"access,omitempty"`
	Dialect  string          `json:"dialect,omitempty"`
	Preview  json.RawMessage `json:"preview,omitempty"`
	Tracking struct {
		Level string   `json:"level,omitempty"`
		Paths []string `json:"paths,omitempty"`
	} `json:"tracking,omitempty"`
}

type ToolCallRequest struct {
	Name      string          `json:"name"`
	Args      json.RawMessage `json:"args"`
	CallID    string          `json:"call_id,omitempty"`
	Session   string          `json:"session,omitempty"`
	Workspace string          `json:"workspace,omitempty"`
}

type Artifact struct {
	Name      string `json:"name"`
	MediaType string `json:"media_type,omitempty"`
	Data      []byte `json:"data,omitempty"`
}

type ToolCallResult struct {
	Text      string          `json:"text"`
	Display   json.RawMessage `json:"display,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
	Artifacts []Artifact      `json:"artifacts,omitempty"`
}

type CommandRunRequest struct {
	ID        string `json:"id"`
	Session   string `json:"session,omitempty"`
	Workspace string `json:"workspace,omitempty"`
}

type CommandRunResult struct {
	Text string `json:"text,omitempty"`
}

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

type HookResult struct {
	Decision string          `json:"decision,omitempty"`
	Reason   string          `json:"reason,omitempty"`
	Args     json.RawMessage `json:"args,omitempty"`
	Context  string          `json:"context,omitempty"`
}

type PanelRenderRequest struct {
	Panel     string            `json:"panel"`
	Form      map[string]string `json:"form,omitempty"`
	Session   string            `json:"session,omitempty"`
	Workspace string            `json:"workspace,omitempty"`
}

type PanelActionRequest struct {
	Panel   string            `json:"panel"`
	Node    string            `json:"node"`
	Kind    string            `json:"kind,omitempty"`
	Value   string            `json:"value,omitempty"`
	Form    map[string]string `json:"form,omitempty"`
	Payload json.RawMessage   `json:"payload,omitempty"`
}

type PanelResult struct {
	Title string        `json:"title,omitempty"`
	Root  uischema.Node `json:"root"`
}

type EventRequest struct {
	Name    string          `json:"name"`
	Payload json.RawMessage `json:"payload,omitempty"`
	Lagged  int             `json:"lagged,omitempty"`
}

type LogRequest struct {
	Level   string `json:"level"`
	Message string `json:"message"`
}

type KVGetRequest struct {
	Key string `json:"key"`
}

type KVGetResult struct {
	Value string `json:"value,omitempty"`
	Found bool   `json:"found"`
}

type KVSetRequest struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type KVDeleteRequest struct {
	Key string `json:"key"`
}

type KVListRequest struct {
	Prefix string `json:"prefix,omitempty"`
}

type KVListResult struct {
	Keys []string `json:"keys"`
}

type SecretRequest struct {
	Key string `json:"key"`
}

type SecretResult struct {
	Value string `json:"value,omitempty"`
	Found bool   `json:"found"`
}

type FSReadRequest struct {
	Path string `json:"path"`
}

type FSReadResult struct {
	Data      []byte `json:"data,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

type FSWriteRequest struct {
	Path   string `json:"path"`
	Data   []byte `json:"data"`
	Create bool   `json:"create,omitempty"`
}

type HTTPRequest struct {
	Method  string            `json:"method,omitempty"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    []byte            `json:"body,omitempty"`
}

type HTTPResponse struct {
	Status    int               `json:"status"`
	Headers   map[string]string `json:"headers,omitempty"`
	Body      []byte            `json:"body,omitempty"`
	Truncated bool              `json:"truncated,omitempty"`
}

type SessionSummary struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	UpdatedAt int64  `json:"updated_at"`
	Headless  bool   `json:"headless,omitempty"`
}

type SessionsListRequest struct {
	Limit int `json:"limit,omitempty"`
}

type SessionsListResult struct {
	Sessions []SessionSummary `json:"sessions"`
}

type SessionGetRequest struct {
	ID string `json:"id"`
}

type Message struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type SessionGetResult struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Messages  []Message `json:"messages"`
	More      bool      `json:"more,omitempty"`
	Workspace string    `json:"workspace,omitempty"`
}

type SessionSendRequest struct {
	ID        string `json:"id,omitempty"`
	Prompt    string `json:"prompt"`
	Workspace string `json:"workspace,omitempty"`
}

type SessionSendResult struct {
	ID string `json:"id"`
}

type NotifyRequest struct {
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
}

type PanelInvalidateRequest struct {
	Panel string `json:"panel"`
}

type EmitRequest struct {
	Name    string          `json:"name"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type Error struct {
	Error string `json:"error"`
}
