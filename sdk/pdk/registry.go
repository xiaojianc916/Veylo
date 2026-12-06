package pdk

import (
	"encoding/json"
	"fmt"
	"sync"

	"veylo/sdk/api"
)

// Context is what activation learned about the running plugin.
type Context struct {
	ID        string         `json:"id"`
	Version   string         `json:"version"`
	Dir       string         `json:"dir"`
	DataDir   string         `json:"data_dir"`
	Workspace string         `json:"workspace,omitempty"`
	Settings  map[string]any `json:"settings,omitempty"`
}

// ToolHandler runs one tool call.
type ToolHandler func(ctx Context, args json.RawMessage) (*api.ToolCallResult, error)

// ToolPlanHandler declares a call's side effects before it runs.
type ToolPlanHandler func(ctx Context, args json.RawMessage) (*api.ToolPlanResult, error)

// CommandHandler runs one command.
type CommandHandler func(ctx Context) (*api.CommandRunResult, error)

// PanelHandler renders a panel.
type PanelHandler func(ctx Context, req api.PanelRenderRequest) (*api.PanelResult, error)

// PanelActionHandler answers a click inside a panel. It returns the raw JSON
// result; most panels return another PanelResult, but the host does not
// require it.
type PanelActionHandler func(ctx Context, req api.PanelActionRequest) ([]byte, error)

// HookHandler answers one lifecycle hook.
type HookHandler func(ctx Context, req api.HookRequest) (*api.HookResult, error)

// EventHandler receives one public event.
type EventHandler func(ctx Context, req api.EventRequest) error

// Reg is the value a registration call returns, so a plugin can register from
// package-level variable initialization: var _ = pdk.OnTool(...).
type Reg struct{ fn string }

// registry holds every handler. A plugin is single-threaded in wasm, but the
// host-side tests call Invoke from Go, so the map is guarded.
var registry = struct {
	mu       sync.RWMutex
	ctx      Context
	active   func(Context) error
	deactive func(Context) error
	tools    map[string]ToolHandler
	plans    map[string]ToolPlanHandler
	commands map[string]CommandHandler
	panels   map[string]PanelHandler
	actions  map[string]PanelActionHandler
	hooks    map[string][]HookHandler
	events   map[string][]EventHandler
}{
	tools: map[string]ToolHandler{}, plans: map[string]ToolPlanHandler{},
	commands: map[string]CommandHandler{}, panels: map[string]PanelHandler{},
	actions: map[string]PanelActionHandler{}, hooks: map[string][]HookHandler{},
	events: map[string][]EventHandler{},
}

// OnActivate registers the activation handler, called once with the plugin's
// context before any other function.
func OnActivate(fn func(Context) error) *Reg {
	registry.mu.Lock()
	registry.active = fn
	registry.mu.Unlock()
	return &Reg{fn: api.FnActivate}
}

// OnDeactivate registers the deactivation handler, called when the plugin is
// disabled or the app exits.
func OnDeactivate(fn func(Context) error) *Reg {
	registry.mu.Lock()
	registry.deactive = fn
	registry.mu.Unlock()
	return &Reg{fn: api.FnDeactivate}
}

// OnTool registers a tool implementation under its manifest name.
func OnTool(name string, fn ToolHandler) *Reg {
	registry.mu.Lock()
	registry.tools[name] = fn
	registry.mu.Unlock()
	return &Reg{fn: api.FnToolCall}
}

// OnToolPlan registers an optional plan handler for a tool. Without one the
// host uses the effects the manifest declares.
func OnToolPlan(name string, fn ToolPlanHandler) *Reg {
	registry.mu.Lock()
	registry.plans[name] = fn
	registry.mu.Unlock()
	return &Reg{fn: api.FnToolPlan}
}

// OnCommand registers a command implementation by its manifest ID.
func OnCommand(id string, fn CommandHandler) *Reg {
	registry.mu.Lock()
	registry.commands[id] = fn
	registry.mu.Unlock()
	return &Reg{fn: api.FnCommandRun}
}

// OnPanel registers a panel renderer by its declared panel ID.
func OnPanel(id string, fn PanelHandler) *Reg {
	registry.mu.Lock()
	registry.panels[id] = fn
	registry.mu.Unlock()
	return &Reg{fn: api.FnPanelRender}
}

// OnPanelAction registers the action handler of a panel.
func OnPanelAction(id string, fn PanelActionHandler) *Reg {
	registry.mu.Lock()
	registry.actions[id] = fn
	registry.mu.Unlock()
	return &Reg{fn: api.FnPanelAction}
}

// OnHook subscribes to a lifecycle event. Handlers run in registration order.
func OnHook(event string, fn HookHandler) *Reg {
	registry.mu.Lock()
	registry.hooks[event] = append(registry.hooks[event], fn)
	registry.mu.Unlock()
	return &Reg{fn: api.FnHook}
}

// OnEvent subscribes to a public agent event by name.
func OnEvent(name string, fn EventHandler) *Reg {
	registry.mu.Lock()
	registry.events[name] = append(registry.events[name], fn)
	registry.mu.Unlock()
	return &Reg{fn: api.FnEvent}
}

// registered reports whether any handler exists, which a wasm plugin must have
// to be useful.
func registered() bool {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	return registry.active != nil || len(registry.tools) > 0 ||
		len(registry.commands) > 0 || len(registry.panels) > 0 ||
		len(registry.hooks) > 0 || len(registry.events) > 0
}

// snapshot returns what one invoke needs, without holding the lock while
// plugin code runs.
func snapshot() Context {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	return registry.ctx
}

// Invoke runs one ABI function with a raw JSON request and returns the raw
// JSON result. The host calls it through veylo_invoke; host-side tests call it
// directly to exercise handlers without a wasm runtime.
func Invoke(fn string, in []byte) ([]byte, error) {
	switch fn {
	case api.FnActivate:
		var init api.InitRequest
		if err := decode(in, &init); err != nil {
			return nil, err
		}
		ctx := Context{
			ID: init.ID, Version: init.Version, Dir: init.Dir,
			DataDir: init.DataDir, Workspace: init.Workspace,
			Settings: init.Settings,
		}
		registry.mu.Lock()
		registry.ctx = ctx
		active := registry.active
		registry.mu.Unlock()
		if active != nil {
			if err := active(ctx); err != nil {
				return nil, err
			}
		}
		return []byte("{}"), nil
	case api.FnDeactivate:
		registry.mu.RLock()
		deactive := registry.deactive
		registry.mu.RUnlock()
		if deactive != nil {
			if err := deactive(snapshot()); err != nil {
				return nil, err
			}
		}
		return []byte("{}"), nil
	case api.FnToolCall:
		var req api.ToolCallRequest
		if err := decode(in, &req); err != nil {
			return nil, err
		}
		registry.mu.RLock()
		handler, ok := registry.tools[req.Name]
		registry.mu.RUnlock()
		if !ok {
			return nil, fmt.Errorf("no tool %q is registered", req.Name)
		}
		res, err := handler(snapshot(), req.Args)
		if err != nil {
			return nil, err
		}
		return encode(res)
	case api.FnToolPlan:
		var req api.ToolPlanRequest
		if err := decode(in, &req); err != nil {
			return nil, err
		}
		registry.mu.RLock()
		handler, ok := registry.plans[req.Name]
		registry.mu.RUnlock()
		if !ok {
			// No plan handler is not an error: the manifest's effects are the
			// plan. The host treats an empty body as "use the manifest".
			return []byte("{}"), nil
		}
		res, err := handler(snapshot(), req.Args)
		if err != nil {
			return nil, err
		}
		return encode(res)
	case api.FnCommandRun:
		var req api.CommandRunRequest
		if err := decode(in, &req); err != nil {
			return nil, err
		}
		registry.mu.RLock()
		handler, ok := registry.commands[req.ID]
		registry.mu.RUnlock()
		if !ok {
			return nil, fmt.Errorf("no command %q is registered", req.ID)
		}
		res, err := handler(snapshot())
		if err != nil {
			return nil, err
		}
		return encode(res)
	case api.FnPanelRender:
		var req api.PanelRenderRequest
		if err := decode(in, &req); err != nil {
			return nil, err
		}
		registry.mu.RLock()
		handler, ok := registry.panels[req.Panel]
		registry.mu.RUnlock()
		if !ok {
			return nil, fmt.Errorf("no panel %q is registered", req.Panel)
		}
		res, err := handler(snapshot(), req)
		if err != nil {
			return nil, err
		}
		return encode(res)
	case api.FnPanelAction:
		var req api.PanelActionRequest
		if err := decode(in, &req); err != nil {
			return nil, err
		}
		registry.mu.RLock()
		handler, ok := registry.actions[req.Panel]
		registry.mu.RUnlock()
		if !ok {
			return nil, fmt.Errorf("no action handler for panel %q", req.Panel)
		}
		return handler(snapshot(), req)
	case api.FnHook:
		var req api.HookRequest
		if err := decode(in, &req); err != nil {
			return nil, err
		}
		registry.mu.RLock()
		handlers := append([]HookHandler(nil), registry.hooks[req.Event]...)
		registry.mu.RUnlock()
		out := api.HookResult{}
		for _, handler := range handlers {
			res, err := handler(snapshot(), req)
			if err != nil {
				return nil, err
			}
			if res != nil {
				out = mergeHook(out, *res)
			}
		}
		return encode(out)
	case api.FnEvent:
		var req api.EventRequest
		if err := decode(in, &req); err != nil {
			return nil, err
		}
		registry.mu.RLock()
		handlers := append([]EventHandler(nil), registry.events[req.Name]...)
		registry.mu.RUnlock()
		for _, handler := range handlers {
			if err := handler(snapshot(), req); err != nil {
				return nil, err
			}
		}
		return []byte("{}"), nil
	}
	return nil, fmt.Errorf("unknown function %q", fn)
}

// mergeHook keeps the strictest decision and the last rewrite/context, the
// same precedence the host applies across hook sources.
func mergeHook(a, b api.HookResult) api.HookResult {
	rank := func(d string) int {
		switch d {
		case "deny":
			return 3
		case "ask":
			return 2
		case "allow":
			return 1
		}
		return 0
	}
	if rank(b.Decision) >= rank(a.Decision) {
		a.Decision = b.Decision
		if b.Reason != "" {
			a.Reason = b.Reason
		}
	}
	if b.Args != nil {
		a.Args = b.Args
	}
	if b.Context != "" {
		if a.Context != "" {
			a.Context += "\n"
		}
		a.Context += b.Context
	}
	return a
}

func decode(in []byte, v any) error {
	if len(in) == 0 {
		return nil
	}
	if err := json.Unmarshal(in, v); err != nil {
		return fmt.Errorf("decode %T: %w", v, err)
	}
	return nil
}

func encode(v any) ([]byte, error) {
	if v == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(v)
}
