package plugins

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/dop251/goja"

	"poietica/internal/domain"
)

var toolNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,48}$`)

// installHost builds the `host` object a plugin may use. Everything not
// exposed here is unreachable: no require, no filesystem, no network.
func (m *Manager) installHost(in *Instance) {
	vm := in.vm
	console := vm.NewObject()
	logFn := func(call goja.FunctionCall) goja.Value {
		parts := make([]string, 0, len(call.Arguments))
		for _, a := range call.Arguments {
			parts = append(parts, fmt.Sprint(a.Export()))
		}
		m.bridge.Log(in.ID, strings.Join(parts, " "))
		return goja.Undefined()
	}
	_ = console.Set("log", logFn)
	_ = console.Set("info", logFn)
	_ = console.Set("warn", logFn)
	_ = console.Set("error", logFn)
	_ = vm.Set("console", console)

	host := vm.NewObject()
	_ = host.Set("version", FormatVersion)
	_ = host.Set("plugin", map[string]any{
		"id":      in.ID,
		"name":    in.Name,
		"version": in.Version,
		"dir":     in.Dir,
	})
	_ = host.Set("log", logFn)
	_ = host.Set("notify", func(call goja.FunctionCall) goja.Value {
		in.require(PermNotify)
		title := argString(call, 0)
		body := argString(call, 1)
		m.bridge.Notify(title, body)
		return goja.Undefined()
	})

	threads := vm.NewObject()
	_ = threads.Set("list", func(call goja.FunctionCall) goja.Value {
		in.require(PermThreadsRead)
		list := m.bridge.ListThreads()
		out := make([]any, 0, len(list))
		for _, t := range list {
			out = append(out, threadMap(t))
		}
		return vm.ToValue(out)
	})
	_ = threads.Set("get", func(call goja.FunctionCall) goja.Value {
		in.require(PermThreadsRead)
		id := argString(call, 0)
		t, msgs, err := m.bridge.GetThread(id)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		out := threadMap(t)
		arr := make([]any, 0, len(msgs))
		for _, msg := range msgs {
			arr = append(arr, map[string]any{
				"id":        msg.ID,
				"role":      string(msg.Role),
				"text":      msg.Text(),
				"createdAt": msg.CreatedAt.Format(time.RFC3339),
			})
		}
		out["messages"] = arr
		return vm.ToValue(out)
	})
	_ = threads.Set("create", func(call goja.FunctionCall) goja.Value {
		in.require(PermThreadsCreate)
		t, err := m.bridge.CreateThread(argString(call, 0))
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return vm.ToValue(threadMap(t))
	})
	_ = threads.Set("send", func(call goja.FunctionCall) goja.Value {
		in.require(PermAgentSend)
		if err := m.bridge.SendMessage(argString(call, 0), argString(call, 1)); err != nil {
			panic(vm.NewGoError(err))
		}
		return goja.Undefined()
	})
	_ = host.Set("threads", threads)

	storage := vm.NewObject()
	_ = storage.Set("get", func(call goja.FunctionCall) goja.Value {
		in.require(PermStorage)
		key := argString(call, 0)
		if v, ok := m.store.PluginValue(in.ID, key); ok {
			return vm.ToValue(v)
		}
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) {
			return call.Argument(1)
		}
		return goja.Null()
	})
	_ = storage.Set("set", func(call goja.FunctionCall) goja.Value {
		in.require(PermStorage)
		key := argString(call, 0)
		if key == "" {
			panic(vm.NewTypeError("storage key is required"))
		}
		if err := m.store.SetPluginValue(in.ID, key, valueString(call.Argument(1))); err != nil {
			panic(vm.NewGoError(err))
		}
		return goja.Undefined()
	})
	_ = storage.Set("remove", func(call goja.FunctionCall) goja.Value {
		in.require(PermStorage)
		key := argString(call, 0)
		_ = m.store.SetPluginValue(in.ID, key, "")
		return goja.Undefined()
	})
	_ = host.Set("storage", storage)

	toolsObj := vm.NewObject()
	_ = toolsObj.Set("register", func(call goja.FunctionCall) goja.Value {
		in.require(PermAgentTools)
		spec := exportMap(call.Argument(0))
		name := mapString(spec, "name")
		if !toolNamePattern.MatchString(name) {
			panic(vm.NewTypeError("tool name %q must be lowercase letters, digits or '_'", name))
		}
		fn, ok := goja.AssertFunction(call.Argument(1))
		if !ok {
			panic(vm.NewTypeError("tool %q needs a function", name))
		}
		if _, exists := in.tools[name]; exists {
			panic(vm.NewTypeError("tool %q is already registered", name))
		}
		params := json.RawMessage(`{"type":"object","properties":{}}`)
		if raw, exists := spec["parameters"]; exists && raw != nil {
			if data, err := json.Marshal(raw); err == nil && json.Valid(data) {
				params = data
			}
		}
		safety := domain.Safety(mapString(spec, "safety"))
		if safety == "" {
			safety = domain.Safety(in.Safety)
		}
		switch safety {
		case domain.SafetyRead, domain.SafetyWrite, domain.SafetyShell:
		default:
			panic(vm.NewTypeError("tool safety must be read, write or shell"))
		}
		in.tools[name] = toolDef{
			Name:        name,
			Description: mapString(spec, "description"),
			Parameters:  params,
			Safety:      safety,
			Fn:          fn,
		}
		return goja.Undefined()
	})
	_ = host.Set("tools", toolsObj)

	commands := vm.NewObject()
	_ = commands.Set("register", func(call goja.FunctionCall) goja.Value {
		in.require(PermUICommands)
		id := cleanRef(argString(call, 0))
		title := strings.TrimSpace(argString(call, 1))
		fn, ok := goja.AssertFunction(call.Argument(2))
		if id == "" || title == "" || !ok {
			panic(vm.NewTypeError("commands.register(id, title, fn) needs an id, a title and a function"))
		}
		if _, exists := in.commands[id]; exists {
			panic(vm.NewTypeError("command %q is already registered", id))
		}
		in.commands[id] = commandDef{ID: id, Title: title, Fn: fn}
		return goja.Undefined()
	})
	_ = host.Set("commands", commands)

	ui := vm.NewObject()
	_ = ui.Set("panel", func(call goja.FunctionCall) goja.Value {
		in.require(PermUIPanel)
		spec := exportMap(call.Argument(0))
		id := cleanRef(mapString(spec, "id"))
		title := strings.TrimSpace(mapString(spec, "title"))
		fn, ok := goja.AssertFunction(call.Argument(1))
		if id == "" || title == "" || !ok {
			panic(vm.NewTypeError("ui.panel({id,title}, render) needs an id, a title and a render function"))
		}
		if _, exists := in.panels[id]; exists {
			panic(vm.NewTypeError("panel %q is already registered", id))
		}
		in.panels[id] = panelDef{
			ID:          id,
			Title:       title,
			Description: mapString(spec, "description"),
			Render:      fn,
		}
		return goja.Undefined()
	})
	_ = host.Set("ui", ui)

	actions := vm.NewObject()
	_ = actions.Set("register", func(call goja.FunctionCall) goja.Value {
		in.require(PermUIPanel)
		id := cleanRef(argString(call, 0))
		fn, ok := goja.AssertFunction(call.Argument(1))
		if id == "" || !ok {
			panic(vm.NewTypeError("actions.register(id, fn) needs an id and a function"))
		}
		if _, exists := in.actions[id]; exists {
			panic(vm.NewTypeError("action %q is already registered", id))
		}
		in.actions[id] = fn
		return goja.Undefined()
	})
	_ = host.Set("actions", actions)

	events := vm.NewObject()
	_ = events.Set("on", func(call goja.FunctionCall) goja.Value {
		in.require(PermEvents)
		name := cleanRef(argString(call, 0))
		fn, ok := goja.AssertFunction(call.Argument(1))
		if name == "" || !ok {
			panic(vm.NewTypeError("events.on(name, fn) needs a name and a function"))
		}
		in.events[name] = append(in.events[name], fn)
		return goja.Undefined()
	})
	_ = host.Set("events", events)

	_ = vm.Set("host", host)
}

func (in *Instance) require(permission string) {
	if !in.Manifest.Has(permission) {
		panic(in.vm.NewTypeError("permission %q is not granted in plugin.json", permission))
	}
}

func argString(call goja.FunctionCall, i int) string {
	if i >= len(call.Arguments) {
		return ""
	}
	v := call.Argument(i)
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return ""
	}
	if s, ok := v.Export().(string); ok {
		return s
	}
	return fmt.Sprint(v.Export())
}

func threadMap(t domain.Thread) map[string]any {
	return map[string]any{
		"id":           t.ID,
		"title":        t.Title,
		"workspace":    t.Workspace,
		"pinned":       t.Pinned,
		"archived":     t.Archived,
		"messageCount": t.MessageCount,
		"preview":      t.Preview,
		"updatedAt":    t.UpdatedAt.Format(time.RFC3339),
	}
}
