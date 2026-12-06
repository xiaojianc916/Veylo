package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"veylo/internal/plugin/wasm"
	sdk "veylo/sdk/api"
)

// job is one request for a plugin's worker.
type job struct {
	ctx  context.Context
	run  func(ctx context.Context, inst *wasm.Instance) error
	done chan error
}

// worker serializes every call into one plugin instance. The instance is
// created lazily on the first job and recreated after a trap or a deadline;
// only this goroutine touches it, which is the plan's single-writer mailbox.
type worker struct {
	host *Host
	id   string

	high chan *job
	mid  chan *job
	low  chan *job
	quit chan struct{}
	done chan struct{}

	inst *wasm.Instance
}

// newWorker starts a worker for a plugin.
func newWorker(h *Host, id string) *worker {
	w := &worker{
		host: h, id: id,
		high: make(chan *job, 32), mid: make(chan *job, 16), low: make(chan *job, 32),
		quit: make(chan struct{}), done: make(chan struct{}),
	}
	go w.loop()
	return w
}

// submit queues a job and waits for it. A full channel blocks the caller, which
// is the backpressure the plan wants: the agent waits, the UI never does (it
// submits panels asynchronously through plugin/view).
func (w *worker) submit(ctx context.Context, prio Priority, run func(context.Context, *wasm.Instance) error) error {
	j := &job{ctx: ctx, run: run, done: make(chan error, 1)}
	var ch chan *job
	switch prio {
	case PriorityTool:
		ch = w.high
	case PriorityPanel:
		ch = w.mid
	default:
		ch = w.low
	}
	select {
	case ch <- j:
	case <-ctx.Done():
		return ctx.Err()
	case <-w.quit:
		return fmt.Errorf("plugin %s is not running", w.id)
	}
	select {
	case err := <-j.done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-w.quit:
		return fmt.Errorf("plugin %s stopped", w.id)
	}
}

// loop drains the three mailboxes in priority order.
func (w *worker) loop() {
	defer close(w.done)
	for {
		if j, ok := w.next(); ok {
			w.run(j)
			continue
		}
		select {
		case <-w.quit:
			w.shutdown()
			return
		case j := <-w.high:
			w.run(j)
		case j := <-w.mid:
			w.run(j)
		case j := <-w.low:
			w.run(j)
		}
	}
}

// next takes a queued job in priority order, if any.
func (w *worker) next() (*job, bool) {
	select {
	case j := <-w.high:
		return j, true
	default:
	}
	select {
	case j := <-w.mid:
		return j, true
	default:
	}
	select {
	case j := <-w.low:
		return j, true
	default:
	}
	return nil, false
}

// run executes one job and accounts for a failure that killed the instance.
func (w *worker) run(j *job) {
	inst, err := w.instance(j.ctx)
	if err != nil {
		j.done <- err
		return
	}
	if err := j.run(j.ctx, inst); err != nil {
		var pluginErr *wasm.PluginError
		if !errors.As(err, &pluginErr) {
			// A trap or a deadline leaves the module unusable; drop it so the
			// next job reactivates, and escalate to the host.
			w.dropInstance()
			w.host.recordFailure(w.id, err)
		}
		j.done <- err
		return
	}
	w.host.recordSuccess(w.id)
	j.done <- nil
}

// instance returns the live instance, activating the plugin if needed.
func (w *worker) instance(ctx context.Context) (*wasm.Instance, error) {
	if w.inst != nil && !w.inst.Broken() {
		return w.inst, nil
	}
	w.dropInstance()
	inst, err := w.activate(ctx)
	if err != nil {
		w.host.recordFailure(w.id, err)
		return nil, err
	}
	w.inst = inst
	w.host.markLoaded(w.id, true)
	return inst, nil
}

// activate loads the module and runs the plugin's activation with its identity,
// data directory and settings.
func (w *worker) activate(ctx context.Context) (*wasm.Instance, error) {
	h := w.host
	e, ok := h.lookup(w.id)
	if !ok {
		return nil, fmt.Errorf("plugin %s is not installed", w.id)
	}
	man := e.man
	if !e.enabled || len(e.needsConsent) > 0 {
		return nil, fmt.Errorf("plugin %s is not enabled", w.id)
	}
	if man.Main == "" {
		return nil, fmt.Errorf("plugin %s has no wasm module", w.id)
	}
	bin, err := os.ReadFile(filepath.Join(man.Dir, man.Main))
	if err != nil {
		return nil, fmt.Errorf("plugin %s: read %s: %w", w.id, man.Main, err)
	}
	dataDir := h.pluginDataDir(w.id)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("plugin %s: data directory: %w", w.id, err)
	}
	inst, err := h.wasm.Instantiate(ctx, w.id, bin, h)
	if err != nil {
		return nil, err
	}
	init := sdk.InitRequest{
		ID: w.id, Version: man.Version, Dir: man.Dir, DataDir: dataDir,
		Workspace: h.workspace(), Settings: h.settings(w.id),
	}
	if err := inst.Invoke(ctx, sdk.FnActivate, init, nil); err != nil {
		inst.Close()
		return nil, err
	}
	h.opts.Logger.Info("plugin activated", "plugin", w.id, "version", man.Version)
	return inst, nil
}

// dropInstance closes the current instance, if any.
func (w *worker) dropInstance() {
	if w.inst == nil {
		return
	}
	w.inst.Close()
	w.inst = nil
	w.host.markLoaded(w.id, false)
}

// close stops the worker, answering queued jobs with an error.
func (w *worker) close() {
	select {
	case <-w.quit:
		<-w.done
		return
	default:
	}
	close(w.quit)
	<-w.done
}

// shutdown drains the queues and releases the instance.
func (w *worker) shutdown() {
	for {
		j, ok := w.next()
		if !ok {
			break
		}
		j.done <- fmt.Errorf("plugin %s stopped", w.id)
	}
	if w.inst != nil {
		if _, err := w.inst.Call(context.Background(), sdk.FnDeactivate, nil); err != nil {
			w.host.opts.Logger.Debug("plugin deactivate failed", "plugin", w.id, "err", err)
		}
	}
	w.dropInstance()
}

// call submits a job to a plugin's worker.
func (h *Host) call(ctx context.Context, id string, prio Priority, fn func(context.Context, *wasm.Instance) error) error {
	h.mu.RLock()
	e, ok := h.plugins[id]
	var w *worker
	if ok {
		w = e.worker
	}
	h.mu.RUnlock()
	if !ok {
		return fmt.Errorf("plugin %s is not installed", id)
	}
	if w == nil {
		var err error
		w, err = h.ensureWorker(id)
		if err != nil {
			return err
		}
	}
	return w.submit(ctx, prio, fn)
}

// ensureWorker starts a plugin's worker if it has none.
func (h *Host) ensureWorker(id string) (*worker, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	e, ok := h.plugins[id]
	if !ok {
		return nil, fmt.Errorf("plugin %s is not installed", id)
	}
	if !e.enabled {
		return nil, fmt.Errorf("plugin %s is disabled", id)
	}
	if len(e.needsConsent) > 0 {
		return nil, fmt.Errorf("plugin %s needs permission consent first", id)
	}
	if e.worker == nil {
		e.worker = newWorker(h, id)
	}
	return e.worker, nil
}

// invoke runs an ABI function and decodes its result.
func (h *Host) invoke(ctx context.Context, id string, prio Priority, fn string, req, out any) error {
	return h.call(ctx, id, prio, func(ctx context.Context, inst *wasm.Instance) error {
		return inst.Invoke(ctx, fn, req, out)
	})
}

// recordFailure counts a crash. Three in a row disable the plugin, which is the
// plan's crash-isolation rule: a broken plugin goes quiet instead of breaking
// every turn.
func (h *Host) recordFailure(id string, err error) {
	h.mu.Lock()
	e, ok := h.plugins[id]
	if !ok {
		h.mu.Unlock()
		return
	}
	e.failures++
	e.errMsg = err.Error()
	disable := e.failures >= 3
	if disable {
		e.enabled = false
		e.errMsg = fmt.Sprintf("disabled after repeated failures: %v", err)
	}
	h.mu.Unlock()
	h.opts.Logger.Warn("plugin failure", "plugin", id, "err", err, "disabled", disable)
	if disable {
		_ = h.kv.setEnabled(id, false)
		h.deactivate(id)
		h.refreshContributions()
	}
}

// recordSuccess clears the failure streak.
func (h *Host) recordSuccess(id string) {
	h.mu.Lock()
	if e, ok := h.plugins[id]; ok {
		e.failures = 0
	}
	h.mu.Unlock()
}

// markLoaded records whether an instance is live.
func (h *Host) markLoaded(id string, loaded bool) {
	h.mu.Lock()
	if e, ok := h.plugins[id]; ok {
		e.loaded = loaded
	}
	h.mu.Unlock()
}

// settings returns a plugin's setting values.
func (h *Host) settings(id string) map[string]any {
	if h.deps.Settings == nil {
		return nil
	}
	return h.deps.Settings(id)
}

// workspace returns the active workspace root, or "".
func (h *Host) workspace() string {
	if h.deps.Workspace == nil {
		return ""
	}
	return h.deps.Workspace()
}

// pluginDataDir is <data>/plugin-data/<id>.
func (h *Host) pluginDataDir(id string) string {
	return filepath.Join(h.opts.DataDir, "plugin-data", sanitizeID(id))
}

// sanitizeID keeps a plugin ID usable as one directory name.
func sanitizeID(id string) string {
	return strings.ReplaceAll(id, "/", "_")
}

// RunCommand runs a plugin command with the tool priority: a command is a user
// action the UI is waiting on.
func (h *Host) RunCommand(ctx context.Context, id string) (string, error) {
	pluginID, ok := splitCommandID(h, id)
	if !ok {
		return "", fmt.Errorf("command %s is not provided by a plugin", id)
	}
	var res sdk.CommandRunResult
	if err := h.invoke(ctx, pluginID, PriorityTool, sdk.FnCommandRun, sdk.CommandRunRequest{ID: id, Workspace: h.workspace()}, &res); err != nil {
		return "", err
	}
	return res.Text, nil
}

// splitCommandID finds the plugin that contributes a command.
func splitCommandID(h *Host, commandID string) (string, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, id := range h.order {
		e := h.plugins[id]
		for _, cmd := range e.man.Contributes.Commands {
			if cmd.ID == commandID {
				return id, true
			}
		}
	}
	return "", false
}

// RenderPanel renders a panel and returns its validated tree.
func (h *Host) RenderPanel(ctx context.Context, pluginID, panel string, form map[string]string) (sdk.PanelResult, error) {
	var res sdk.PanelResult
	err := h.invoke(ctx, pluginID, PriorityPanel, sdk.FnPanelRender, sdk.PanelRenderRequest{
		Panel: panel, Form: form, Workspace: h.workspace(),
	}, &res)
	return res, err
}

// PanelAction forwards a click and returns the replacement tree.
func (h *Host) PanelAction(ctx context.Context, pluginID string, req sdk.PanelActionRequest) (sdk.PanelResult, error) {
	var res sdk.PanelResult
	err := h.invoke(ctx, pluginID, PriorityPanel, sdk.FnPanelAction, req, &res)
	return res, err
}

// DispatchEvent forwards a public agent event to every active plugin that
// subscribes to it. It never blocks the publisher: the job goes to the
// background mailbox and the agent's event is dropped for a slow plugin.
func (h *Host) DispatchEvent(name string, payload json.RawMessage) {
	h.mu.RLock()
	ids := make([]string, 0, len(h.plugins))
	for _, id := range h.order {
		e := h.plugins[id]
		if !e.enabled || len(e.needsConsent) > 0 {
			continue
		}
		for _, hook := range e.hooks {
			if hook.event == name {
				ids = append(ids, id)
				break
			}
		}
	}
	h.mu.RUnlock()
	for _, id := range ids {
		h.mu.RLock()
		e, ok := h.plugins[id]
		var w *worker
		if ok {
			w = e.worker
		}
		h.mu.RUnlock()
		if !ok || w == nil {
			continue
		}
		req := sdk.EventRequest{Name: name, Payload: payload}
		j := &job{
			ctx: context.Background(),
			run: func(ctx context.Context, inst *wasm.Instance) error {
				_, err := inst.Call(ctx, sdk.FnEvent, req)
				return err
			},
			done: make(chan error, 1),
		}
		select {
		case w.low <- j:
		default:
			// The plugin is behind; dropping the event is the documented
			// behavior for a slow extension.
		}
	}
}

// ForwardHook runs a plugin's hook for an event.
func (h *Host) ForwardHook(ctx context.Context, pluginID, event string, req sdk.HookRequest) (sdk.HookResult, error) {
	var res sdk.HookResult
	err := h.invoke(ctx, pluginID, PriorityTool, sdk.FnHook, req, &res)
	return res, err
}
