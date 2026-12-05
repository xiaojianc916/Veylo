// Package agent runs the model/tool loop, manages approvals and exposes live
// snapshots the UI can render while a reply streams in.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	agentcontext "poietica/internal/agent/context"
	"poietica/internal/agent/core"
	"poietica/internal/agent/execution"
	"poietica/internal/agent/mcp"
	"poietica/internal/agent/memory"
	"poietica/internal/agent/permission"
	"poietica/internal/agent/providers"
	"poietica/internal/agent/session"
	"poietica/internal/agent/skills"
	"poietica/internal/agent/subagent"
	"poietica/internal/agent/tasks"
	"poietica/internal/domain"
	"poietica/internal/store"
	"poietica/internal/tools"
)

// Settings keys the engine reads at the start of every run.
const (
	SettingMaxSteps      = "agent.max_steps"
	SettingContextBudget = "agent.context_budget"
	SettingMaxTokens     = "agent.max_tokens"
	SettingSystemExtra   = "agent.system_prompt"
	SettingToolTimeout   = "agent.tool_timeout_sec"
)

// ErrNoRun is returned when an approval's run is no longer active.
var ErrNoRun = errors.New("no active run for this approval")

// ErrBusy is returned when an action needs an idle thread.
var ErrBusy = errors.New("this thread is already running")

// Intent is how a message sent during a run is handled.
type Intent string

const (
	// IntentFollowUp queues the message for the next turn.
	IntentFollowUp Intent = "followup"
	// IntentSteer injects the message into the running turn at its next
	// provider round, as ZCode's steer queue does.
	IntentSteer Intent = "steer"
)

// HookInfo describes a tool call to a hook.
type HookInfo struct {
	ThreadID  string
	RunID     string
	CallID    string
	ToolName  string
	Arguments string
	Safety    domain.Safety
}

// HookResult lets a PreToolUse hook deny or rewrite a call.
type HookResult struct {
	Deny      bool
	Reason    string
	Arguments string
}

// ToolHooks observes tool calls, as ZCode's hooks do. The app wires these to
// runtime plugin events.
type ToolHooks interface {
	BeforeTool(ctx context.Context, info HookInfo) HookResult
	AfterTool(ctx context.Context, info HookInfo, result string, err error)
}

// PlanRequest is a plan waiting for the user's approval.
type PlanRequest struct {
	ID       string
	Title    string
	Markdown string
	Path     string
}

// PlanResolution is the user's answer to a plan.
type PlanResolution struct {
	Decision string // approve, revise, reject
	Feedback string
}

// QuestionOption is one choice in a question.
type QuestionOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// QuestionItem is one question of a group.
type QuestionItem struct {
	ID          string           `json:"id"`
	Header      string           `json:"header,omitempty"`
	Prompt      string           `json:"question"`
	Body        string           `json:"body,omitempty"`
	Options     []QuestionOption `json:"options"`
	MultiSelect bool             `json:"multiSelect,omitempty"`
	AllowOther  bool             `json:"allowOther,omitempty"`
	OtherLabel  string           `json:"otherLabel,omitempty"`
}

// QuestionRequest is a group of questions waiting for the user.
type QuestionRequest struct {
	ID        string
	Header    string
	Questions []QuestionItem
}

// QuestionAnswer is one answer in a response.
type QuestionAnswer struct {
	Picked  []string `json:"picked,omitempty"`
	Written string   `json:"written,omitempty"`
	Skipped bool     `json:"skipped,omitempty"`
}

// QuestionResponse is the user's answer to a group.
type QuestionResponse struct {
	ID      string                    `json:"id"`
	Answers map[string]QuestionAnswer `json:"answers"`
	Note    string                    `json:"note,omitempty"`
}

// Snapshot is an immutable view of a live run.
type Snapshot struct {
	RunID     string
	Status    domain.RunStatus
	Error     string
	Assistant *domain.Message
	Pending   *domain.Approval
	Plan      *PlanRequest
	Question  *QuestionRequest
	Usage     domain.Usage
	StartedAt time.Time
}

// Engine coordinates runs for every thread.
type Engine struct {
	store         *store.Store
	tools         *tools.Registry
	artifactsDir  string
	hooks         ToolHooks
	clientFactory func(domain.Profile) (providers.Client, error)

	// Event-sourced runtime state.
	sessions *session.Manager
	rules    permission.RuleStore

	// Extension and background state.
	tasks            *tasks.Registry
	subagentsMgr     *subagent.Manager
	subagentDefs     *subagent.Registry
	skills           *skills.Registry
	memory           *memory.Store
	mcp              *mcp.Manager
	dataDir          string
	subagentNotified map[string]bool
	subagentSpawned  map[string]bool
	envMu            sync.Mutex
	envCache         map[string]agentcontext.EnvInfo
	readMu           sync.Mutex
	readStates       map[string]*execution.ReadState

	wg            sync.WaitGroup
	mu            sync.Mutex
	runs          map[string]*liveRun
	queue         map[string][]queuedMessage
	subagents     map[string]*SubagentSession
	subagentOrder []string
	listeners     map[int]func(threadID string)
	secretFor     func(profileID string) string
	nextID        int
}

type queuedMessage struct {
	msg    domain.Message
	intent Intent
}

type liveRun struct {
	threadID string
	run      domain.Run
	thread   domain.Thread
	status   domain.RunStatus
	errMsg   string

	assistant  *domain.Message
	toolIndex  map[int]*domain.ToolCall
	pending    *domain.Approval
	approveCh  chan domain.ApprovalStatus
	plan       *PlanRequest
	planCh     chan PlanResolution
	question   *QuestionRequest
	questionCh chan QuestionResponse
	usage      domain.Usage
	startedAt  time.Time
	steer      bool
	steerID    string

	cancel context.CancelFunc
}

// New returns an engine and registers its own orchestration tools.
func New(st *store.Store, registry *tools.Registry) *Engine {
	events := session.NewSQLiteEventStore(st.DB())
	e := &Engine{
		store:            st,
		tools:            registry,
		sessions:         session.NewManager(st, events),
		rules:            permission.NewSQLiteRuleStore(st.DB()),
		tasks:            tasks.NewRegistry(),
		subagentDefs:     subagent.NewRegistry(),
		skills:           skills.NewRegistry(),
		mcp:              mcp.NewManager(registry),
		runs:             map[string]*liveRun{},
		queue:            map[string][]queuedMessage{},
		subagentNotified: map[string]bool{},
		subagentSpawned:  map[string]bool{},
		envCache:         map[string]agentcontext.EnvInfo{},
		readStates:       map[string]*execution.ReadState{},
		listeners:        map[int]func(string){},
	}
	e.subagentsMgr = subagent.NewManager(childRunner{e: e}, e.tasks)
	registry.Add(e.taskTool())
	registry.Add(e.taskStopTool())
	registry.Add(e.taskOutputTool())
	registry.Add(e.planTool())
	registry.Add(e.askTool())
	registry.Add(skills.Tool(e.skills))
	e.subagentsMgr.Subscribe(e.onSubagentEvent)
	return e
}

// readStateFor returns the session-scoped read-before-edit state.
func (e *Engine) readStateFor(threadID string) *execution.ReadState {
	e.readMu.Lock()
	defer e.readMu.Unlock()
	st := e.readStates[threadID]
	if st == nil {
		st = execution.NewReadState()
		e.readStates[threadID] = st
	}
	return st
}

// envFor returns the session-start environment snapshot for a workspace. Git
// is read once per workspace so normal repository changes do not invalidate
// the prompt cache or spawn git on every model round.
func (e *Engine) envFor(workspace string) agentcontext.EnvInfo {
	e.envMu.Lock()
	defer e.envMu.Unlock()
	if env, ok := e.envCache[workspace]; ok {
		return env
	}
	env := agentcontext.DetectEnv(workspace, "")
	e.envCache[workspace] = env
	return env
}

// SetArtifactsDir is where oversized tool output is saved. It also anchors
// project memory, which lives beside the artifact directory.
func (e *Engine) SetArtifactsDir(dir string) {
	e.artifactsDir = dir
	if e.dataDir == "" {
		e.dataDir = filepath.Dir(dir)
	}
	e.memory = memory.NewStore(filepath.Join(e.dataDir, "memory"))
}

// SetDataDir overrides where runtime-owned data (memory, checkpoints) lives.
func (e *Engine) SetDataDir(dir string) {
	e.dataDir = dir
	e.memory = memory.NewStore(filepath.Join(dir, "memory"))
}

// ConnectMCP reads the mcp.servers setting (a JSON array of server configs)
// and connects every enabled server. Connection failures are non-fatal: a
// broken server must not stop the app from starting.
func (e *Engine) ConnectMCP(ctx context.Context) map[string]error {
	if e.mcp == nil {
		return nil
	}
	// The setting is the whole list: reloading must drop servers that were
	// removed or disabled, not only add new ones.
	e.mcp.Reset()
	raw, ok := e.store.GetSetting("mcp.servers")
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var cfg []mcp.ServerConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return map[string]error{"config": err}
	}
	for _, server := range cfg {
		if server.Enabled || server.Command != "" {
			e.mcp.Add(server)
		}
	}
	return e.mcp.ConnectAll(ctx)
}

// MCP returns the server manager for settings and diagnostics.
func (e *Engine) MCP() *mcp.Manager { return e.mcp }

// Tasks returns the background task registry.
func (e *Engine) Tasks() *tasks.Registry { return e.tasks }

// Skills returns the prompt-skill registry.
func (e *Engine) Skills() *skills.Registry { return e.skills }

// Memory returns the project memory store, if a data dir was configured.
func (e *Engine) Memory() *memory.Store { return e.memory }

// SetHooks installs PreToolUse/PostToolUse hooks.
func (e *Engine) SetHooks(h ToolHooks) { e.hooks = h }

// SetClientFactory replaces provider construction, for tests and for hosts
// that supply their own transport.
func (e *Engine) SetClientFactory(f func(domain.Profile) (providers.Client, error)) {
	e.clientFactory = f
}

func (e *Engine) newClient(p domain.Profile) (providers.Client, error) {
	if e.clientFactory != nil {
		return e.clientFactory(p)
	}
	return providers.New(p)
}

// Store exposes the engine's store for callers that build the app.
func (e *Engine) Store() *store.Store { return e.store }

// Subscribe registers a listener called whenever a thread's live state
// changes. The listener must not block.
func (e *Engine) Subscribe(fn func(threadID string)) (unsubscribe func()) {
	e.mu.Lock()
	id := e.nextID
	e.nextID++
	e.listeners[id] = fn
	e.mu.Unlock()
	return func() {
		e.mu.Lock()
		delete(e.listeners, id)
		e.mu.Unlock()
	}
}

func (e *Engine) notify(threadID string) {
	e.mu.Lock()
	fns := make([]func(string), 0, len(e.listeners))
	for _, fn := range e.listeners {
		fns = append(fns, fn)
	}
	e.mu.Unlock()
	for _, fn := range fns {
		fn(threadID)
	}
}

// Active reports whether a run is live for the thread.
func (e *Engine) Active(threadID string) bool {
	e.mu.Lock()
	_, ok := e.runs[threadID]
	e.mu.Unlock()
	return ok
}

// Snapshot returns the live state of a thread, if any.
func (e *Engine) Snapshot(threadID string) (Snapshot, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	lr := e.runs[threadID]
	if lr == nil {
		return Snapshot{}, false
	}
	s := Snapshot{
		RunID:     lr.run.ID,
		Status:    lr.status,
		Error:     lr.errMsg,
		Usage:     lr.usage,
		StartedAt: lr.startedAt,
	}
	if lr.assistant != nil {
		m := cloneMessage(*lr.assistant)
		s.Assistant = &m
	}
	if lr.pending != nil {
		a := *lr.pending
		s.Pending = &a
	}
	if lr.plan != nil {
		p := *lr.plan
		s.Plan = &p
	}
	if lr.question != nil {
		q := *lr.question
		s.Question = &q
	}
	return s, true
}

// Queued returns messages waiting for the current run to finish.
func (e *Engine) Queued(threadID string) []domain.Message {
	e.mu.Lock()
	defer e.mu.Unlock()
	q := e.queue[threadID]
	out := make([]domain.Message, 0, len(q))
	for _, item := range q {
		out = append(out, item.msg)
	}
	return out
}

// Send appends a follow-up user message and starts a run, or queues it when
// the thread is busy. It reports whether a run started.
func (e *Engine) Send(threadID, text string) (domain.Message, bool, error) {
	return e.SendWithIntent(threadID, text, IntentFollowUp)
}

// SendWithIntent appends a user message with a queue intent.
func (e *Engine) SendWithIntent(threadID, text string, intent Intent) (domain.Message, bool, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return domain.Message{}, false, errors.New("message is empty")
	}
	if intent != IntentSteer {
		intent = IntentFollowUp
	}
	thread, err := e.store.GetThread(threadID)
	if err != nil {
		return domain.Message{}, false, err
	}
	if e.sessions != nil {
		_, _ = e.sessions.Resume(threadID)
	}
	msg, err := e.store.AppendMessage(domain.Message{
		ThreadID: threadID,
		Role:     domain.RoleUser,
		Parts:    []domain.Part{domain.TextPart(text)},
		Status:   domain.MessageComplete,
	})
	if err != nil {
		return domain.Message{}, false, err
	}
	if e.sessions != nil {
		_, _ = e.sessions.Append(threadID, "", core.NewTraceID(), core.EventUserMessage, core.MessagePayload{
			MessageID: msg.ID, Role: string(msg.Role), Text: domain.Preview(text), Parts: len(msg.Parts),
			Status: string(msg.Status),
		})
	}
	if thread.Title == "" || thread.Title == "New thread" {
		thread.Title = domain.SummarizeTitle(text)
		_ = e.store.UpdateThread(thread)
	}
	e.mu.Lock()
	if lr, busy := e.runs[threadID]; busy {
		if intent == IntentSteer {
			lr.steer = true
		} else {
			e.queue[threadID] = append(e.queue[threadID], queuedMessage{msg: msg, intent: intent})
		}
		e.mu.Unlock()
		e.notify(threadID)
		return msg, false, nil
	}
	e.mu.Unlock()
	if err := e.start(threadID); err != nil {
		return msg, false, err
	}
	return msg, true, nil
}

// Retry removes everything after the last user message and runs it again.
func (e *Engine) Retry(threadID string) error {
	if e.Active(threadID) {
		return ErrBusy
	}
	msgs, err := e.store.ListMessages(threadID)
	if err != nil {
		return err
	}
	var last *domain.Message
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == domain.RoleUser {
			last = &msgs[i]
			break
		}
	}
	if last == nil {
		return errors.New("this thread has no user message to retry")
	}
	if err := e.store.DeleteMessagesFrom(threadID, last.Seq); err != nil {
		return err
	}
	return e.start(threadID)
}

// Stop cancels the live run and withdraws queued messages.
func (e *Engine) Stop(threadID string) {
	e.mu.Lock()
	lr := e.runs[threadID]
	delete(e.queue, threadID)
	if lr != nil {
		lr.steer = false
	}
	var cancel context.CancelFunc
	if lr != nil {
		cancel = lr.cancel
	}
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	e.notify(threadID)
}

// ResolveApproval answers a pending permission request.
func (e *Engine) ResolveApproval(approvalID string, approved bool, note string) error {
	e.mu.Lock()
	var lr *liveRun
	for _, r := range e.runs {
		if r.pending != nil && r.pending.ID == approvalID {
			lr = r
			break
		}
	}
	if lr == nil {
		e.mu.Unlock()
		return ErrNoRun
	}
	a := *lr.pending
	status := domain.ApprovalDenied
	if approved {
		status = domain.ApprovalApproved
	}
	lr.pending = nil
	lr.status = domain.RunRunning
	ch := lr.approveCh
	threadID := lr.threadID
	e.mu.Unlock()

	if err := e.store.ResolveApproval(a.ID, status, note); err != nil {
		return err
	}
	select {
	case ch <- status:
	default:
	}
	e.notify(threadID)
	return nil
}

func (e *Engine) start(threadID string) error {
	thread, err := e.store.GetThread(threadID)
	if err != nil {
		return err
	}
	e.mu.Lock()
	if _, busy := e.runs[threadID]; busy {
		e.mu.Unlock()
		return ErrBusy
	}
	ctx, cancel := context.WithCancel(context.Background())
	lr := &liveRun{
		threadID:  threadID,
		thread:    thread,
		status:    domain.RunRunning,
		run:       domain.Run{ID: domain.NewID("run"), ThreadID: threadID, Status: domain.RunRunning, StartedAt: domain.Now()},
		approveCh: make(chan domain.ApprovalStatus, 1),
		startedAt: domain.Now(),
		cancel:    cancel,
	}
	e.runs[threadID] = lr
	e.mu.Unlock()
	if e.sessions != nil {
		_, _ = e.sessions.Resume(threadID)
	}
	e.notify(threadID)
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.execute(ctx, lr)
	}()
	return nil
}

// finish closes a run, clears its live state and starts the next queued
// message.
func (e *Engine) finish(lr *liveRun, status domain.RunStatus, errMsg string) {
	e.mu.Lock()
	lr.status = status
	lr.errMsg = errMsg
	e.mu.Unlock()

	_ = e.store.FinishRun(lr.run.ID, status, errMsg, lr.run.Steps, lr.usage)
	_ = e.store.ExpireApprovals(lr.run.ID)

	e.mu.Lock()
	delete(e.runs, lr.threadID)
	var next *domain.Message
	if q := e.queue[lr.threadID]; len(q) > 0 {
		m := q[0].msg
		next = &m
		if len(q) == 1 {
			delete(e.queue, lr.threadID)
		} else {
			e.queue[lr.threadID] = q[1:]
		}
	}
	e.mu.Unlock()

	e.notify(lr.threadID)
	if next != nil {
		_ = e.start(lr.threadID)
	}
}

func cloneMessage(m domain.Message) domain.Message {
	out := m
	out.Parts = make([]domain.Part, len(m.Parts))
	for i, p := range m.Parts {
		out.Parts[i] = p
		if p.ToolCall != nil {
			tc := *p.ToolCall
			out.Parts[i].ToolCall = &tc
		}
	}
	return out
}

func (e *Engine) settingInt(key string, def int) int {
	if v, ok := e.store.GetSetting(key); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func (e *Engine) maxSteps() int {
	n := e.settingInt(SettingMaxSteps, 0)
	if n > 500 {
		n = 500
	}
	return n
}

func (e *Engine) toolTimeout() time.Duration {
	n := e.settingInt(SettingToolTimeout, 120)
	if n > 600 {
		n = 600
	}
	return time.Duration(n) * time.Second
}

func (e *Engine) systemExtra() string {
	v, _ := e.store.GetSetting(SettingSystemExtra)
	return v
}

func (e *Engine) maxTokens(profile domain.Profile) int {
	if n := e.settingInt(SettingMaxTokens, 0); n > 0 {
		return n
	}
	if profile.MaxTokens > 0 {
		return profile.MaxTokens
	}
	return 4096
}

func (e *Engine) profileFor(thread domain.Thread) (domain.Profile, error) {
	if thread.ProfileID != "" {
		if p, err := e.GetProfile(thread.ProfileID); err == nil {
			return p, nil
		}
	}
	return e.ActiveProfile()
}

// SetSecretResolver installs the credential lookup for model profiles. The
// database keeps only an empty APIKey column after migration; the key lives in
// the system credential store.
func (e *Engine) SetSecretResolver(fn func(profileID string) string) { e.secretFor = fn }

// GetProfile implements model.ProfileSource and attaches the credential.
func (e *Engine) GetProfile(id string) (domain.Profile, error) {
	p, err := e.store.GetProfile(id)
	if err != nil {
		return p, err
	}
	return e.withSecret(p), nil
}

// ActiveProfile implements model.ProfileSource and attaches the credential.
func (e *Engine) ActiveProfile() (domain.Profile, error) {
	p, err := e.store.ActiveProfile()
	if err != nil {
		return p, err
	}
	return e.withSecret(p), nil
}

// GetSetting implements model.ProfileSource.
func (e *Engine) GetSetting(key string) (string, bool) { return e.store.GetSetting(key) }

func (e *Engine) withSecret(p domain.Profile) domain.Profile {
	if p.APIKey == "" && e.secretFor != nil {
		p.APIKey = e.secretFor(p.ID)
	}
	return p
}

func (e *Engine) toolSafety(name string) domain.Safety {
	if t, ok := e.tools.Get(name); ok {
		return t.Safety
	}
	return domain.SafetyWrite
}

func (e *Engine) toolList() []tools.Tool { return e.tools.List() }

func (e *Engine) execute(ctx context.Context, lr *liveRun) {
	// Implementation lives in run.go.
	e.runLoop(ctx, lr)
}

// StopAll cancels every live run and withdraws every queue. Used on quit.
func (e *Engine) StopAll() {
	e.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(e.runs))
	for _, lr := range e.runs {
		cancels = append(cancels, lr.cancel)
	}
	e.queue = map[string][]queuedMessage{}
	e.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	if e.subagentsMgr != nil {
		e.subagentsMgr.StopAll("system")
	}
	if e.mcp != nil {
		e.mcp.Close()
	}
	e.wg.Wait()
}
