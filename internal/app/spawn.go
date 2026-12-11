package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"veylo/internal/agent"
	"veylo/internal/agent/core"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/policy"
	"veylo/internal/agent/session"
	"veylo/internal/agent/tasks"
	"veylo/internal/agent/tool"
	"veylo/internal/contract"
	"veylo/internal/features/conversation"
	"veylo/internal/features/integrations"
	"veylo/internal/features/models"
)

// childSpawner implements tool.Spawner for one thread. The interactor is the
// thread's own, so a child's approvals bubble to the same cards and a headless
// parent stays headless.
type childSpawner struct {
	a        *App
	interact core.Interactor
}

// Spawn opens a child session with its own model, tool set and prompt, runs
// the first turn, and waits for it. Children cannot spawn children: the task
// tool is removed from the child's frozen tool set.
func (s childSpawner) Spawn(ctx context.Context, spec tool.ChildSpec) (tool.Child, error) {
	if s.a.chatTools == nil || s.a.convDB == nil {
		return nil, fmt.Errorf("the agent runtime is not available")
	}
	agentName := strings.TrimSpace(spec.Agent)
	if agentName == "" {
		agentName = "general-purpose"
	}
	def, ok := integrations.AgentDefinition{}, false
	if s.a.integrations != nil {
		def, ok = s.a.integrations.Agent(spec.Workspace, agentName)
	}
	if !ok {
		return nil, fmt.Errorf("no subagent named %q", agentName)
	}
	// A slot bounds how many children run at once. It is held until the child
	// settles, then released by childRun.
	release, err := s.acquireSlot(ctx)
	if err != nil {
		return nil, err
	}
	keepSlot := false
	defer func() {
		if !keepSlot {
			release()
		}
	}()

	provider, info, err := s.a.subagentProvider(ctx, def.Model)
	if err != nil {
		return nil, err
	}
	mode := strings.TrimSpace(spec.Mode)
	if mode == "" {
		mode = strings.TrimSpace(def.Mode)
	}
	if mode == "" && def.ReadOnly {
		mode = "plan"
	}
	maxSteps := spec.MaxSteps
	if maxSteps <= 0 {
		maxSteps = def.MaxSteps
	}
	if maxSteps <= 0 {
		maxSteps = 20
	}
	system := subagentSystem(def)
	if len(spec.OutputSchema) > 0 {
		system = subagentWithSchema(system, spec.OutputSchema)
	}

	scope := s.a.scopeForRoot(spec.Workspace)
	cfg := agent.Config{
		Provider: provider,
		Model:    info,
		System:   system,
		Bounds: policy.Boundaries{
			WorkspaceRoot: spec.Workspace,
			Protected:     protectedPaths(spec.Workspace),
			Sensitive:     sensitivePaths(),
			Authorized:    []string{filepath.Join(s.a.paths.Dir, "memory")},
		},
		MaxSteps:    maxSteps,
		AllowTools:  toolIDs(s.a.chatTools, def.Tools),
		DenyTools:   append(toolIDs(s.a.chatTools, def.Disallowed), "builtin/agent/task"),
		Subagent:    true,
		Environment: s.a.agentEnvironment(scope),
		OutputDir:   filepath.Join(s.a.paths.Dir, "agent"),
	}
	parentHeadless := false
	parentMode := policy.ModeAsk
	if parent, err := s.a.conv.Thread(ctx, contract.ThreadID(spec.Parent)); err == nil {
		parentHeadless = parent.Headless
		if m, perr := policy.ParseMode(parent.Mode); perr == nil {
			parentMode = m
		}
	}
	// Permissions intersect: a child may be stricter than its parent but never
	// looser. Without this a plan-mode parent could spawn an auto-mode child
	// and write through it.
	mode = intersectMode(mode, parentMode)
	changes, rewinder := s.a.changeTrackerDeps(spec.Workspace)
	deps := agent.Deps{
		Log:       conversation.NewEventLog(s.a.convDB.DB),
		Snapshots: conversation.NewSnapshots(s.a.convDB.DB),
		Drafts:    conversation.NewDrafts(s.a.convDB.DB),
		Blobs:     agentBlobs{s.a.blobs},
		Changes:   changes,
		Rewinder:  rewinder,
		Shell:     procShell{},
		Tasks:     s.a.agentTasks,
		// A child's rules are its parent's session rules plus the user and
		// workspace configuration, never the parent's tool permissions.
		Rules:     sessionRules{a: s.a, parentSession: string(spec.Parent)},
		Hooks:     s.a.hooksFor(scope, parentHeadless),
		Tools:     s.a.chatTools,
		Interact:  s.interact,
		Summarize: s.a.summarizeHistory,
		Logf:      s.a.logger.Warn,
		MemoryDir: filepath.Join(s.a.paths.Dir, "memory"),
	}
	if s.a.integrations != nil {
		cfg.Skills = s.a.integrations
		cfg.Source = s.a.integrations
		deps.Skills = s.a.integrations
	}
	rt := agent.NewRuntime(cfg, deps)
	actor, err := rt.Open(ctx, core.NewSessionID())
	if err != nil {
		return nil, err
	}
	if err := actor.Submit(ctx, session.TurnInput{
		Text: spec.Prompt, Mode: mode, Workspace: spec.Workspace,
	}); err != nil {
		actor.Close()
		return nil, err
	}
	child := &childRun{sess: actor, tasks: s.a.agentTasks, release: release, schema: spec.OutputSchema}
	if s.a.agentTasks != nil {
		task := s.a.agentTasks.Create(tasks.KindAgent, agentName, spec.Parent, spec.Call)
		child.taskID = task.ID
		s.a.agentTasks.Attach(task.ID, func() bool {
			actor.Cancel("stopped through TaskStop")
			return true
		})
	}
	s.recordSpawned(ctx, spec, child.Session())
	if spec.Background {
		// The tool call returns immediately; the wait must not inherit the
		// turn's context, which ends as soon as the step settles.
		keepSlot = true
		go s.background(spec, child, agentName)
		return child, nil
	}
	keepSlot = true
	return &trackedChild{child: child, a: s.a, parent: spec.Parent}, nil
}

// acquireSlot reserves one subagent slot for the app, or returns a no-op when
// no limit is configured. The release is idempotent.
func (s childSpawner) acquireSlot(ctx context.Context) (func(), error) {
	if s.a.agentSlots == nil {
		return func() {}, nil
	}
	select {
	case s.a.agentSlots <- struct{}{}:
		var once sync.Once
		return func() { once.Do(func() { <-s.a.agentSlots }) }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// trackedChild emits subagent.finished after a foreground child settles.
type trackedChild struct {
	child  *childRun
	a      *App
	parent core.SessionID
}

func (t *trackedChild) Session() core.SessionID { return t.child.Session() }

func (t *trackedChild) Wait(ctx context.Context) (tool.Result, error) {
	res, err := t.child.Wait(ctx)
	status := "completed"
	if err != nil {
		status = "failed"
	} else if res.IsError {
		status = "failed"
	}
	t.a.recordSubagentFinished(context.Background(), t.parent, t.child.Session(), status)
	return res, err
}

// background waits for a child outside the parent turn, records the finish and
// delivers a structured report event. The parent sees it at its next step (or
// as a standalone report when idle); a headless parent starts a turn to act on
// it, which is what makes "delegate and continue" work for automation.
func (s childSpawner) background(spec tool.ChildSpec, child *childRun, agentName string) {
	ctx := context.Background()
	res, err := child.Wait(ctx)
	status := "completed"
	text := resultText(res.Content)
	if err != nil {
		status = "failed"
		text = err.Error()
	} else if res.IsError {
		status = "failed"
	}
	s.a.recordSubagentFinished(ctx, spec.Parent, child.Session(), status)
	footer := fmt.Sprintf("[agent %s · %s · %d in / %d out tokens · id %s]",
		agentName, status, child.usage.InputTokens, child.usage.OutputTokens, child.Session())
	s.a.appendParentReport(ctx, spec.Parent, core.SubagentReportData{
		Child: child.Session(), Agent: agentName, Status: status, Report: text,
		Footer: footer, Usage: child.usage,
	})
	// A headless thread has nobody to read the report: start a turn so the
	// parent can act on it.
	if s.a.conv == nil || s.a.convDB == nil {
		return
	}
	thread, terr := s.a.conv.Thread(ctx, contract.ThreadID(spec.Parent))
	if terr != nil || !thread.Headless {
		return
	}
	sess, serr := s.a.conv.Session(ctx, contract.ThreadID(spec.Parent))
	if serr != nil {
		s.a.logger.Warn("deliver subagent report", "err", serr)
		return
	}
	if sess.Snapshot().Running {
		return
	}
	_ = sess.Submit(ctx, session.TurnInput{
		Text:      "A background agent finished. Read its report above and continue the work if it changes the plan.",
		Mode:      thread.Mode,
		Workspace: string(thread.Workspace),
	})
}

func (s childSpawner) recordSpawned(ctx context.Context, spec tool.ChildSpec, child core.SessionID) {
	if spec.Parent == "" || s.a.conv == nil {
		return
	}
	sess, err := s.a.conv.Session(ctx, contract.ThreadID(spec.Parent))
	if err != nil {
		s.a.logger.Warn("record subagent", "err", err)
		return
	}
	payload := mustJSON(core.SubagentSpawnedData{
		Child: child, Call: spec.Call, Agent: spec.Agent, Workspace: spec.Workspace,
		Mode: spec.Mode, MaxSteps: spec.MaxSteps, Background: spec.Background,
	})
	if err := sess.Append(ctx, core.SessionEvent{Type: core.TypeSubagentSpawned, Payload: payload}); err != nil {
		s.a.logger.Warn("record subagent", "err", err)
	}
}

func (a *App) recordSubagentFinished(ctx context.Context, parent, child core.SessionID, status string) {
	if parent == "" || a.conv == nil {
		return
	}
	sess, err := a.conv.Session(ctx, contract.ThreadID(parent))
	if err != nil {
		a.logger.Warn("record subagent finish", "err", err)
		return
	}
	payload := mustJSON(core.SubagentFinishedData{Child: child, Status: status})
	if err := sess.Append(ctx, core.SessionEvent{Type: core.TypeSubagentFinished, Payload: payload}); err != nil {
		a.logger.Warn("record subagent finish", "err", err)
	}
}

// appendParentReport records a background child's report as a typed event, so
// the timeline can render it as a card and the model receives it as framed
// evidence rather than a user message.
func (a *App) appendParentReport(ctx context.Context, parent core.SessionID, report core.SubagentReportData) {
	if parent == "" || a.conv == nil {
		return
	}
	sess, err := a.conv.Session(ctx, contract.ThreadID(parent))
	if err != nil {
		a.logger.Warn("deliver subagent report", "err", err)
		return
	}
	if err := sess.Append(ctx, core.SessionEvent{
		Type: core.TypeSubagentReport, Payload: mustJSON(report),
	}); err != nil {
		a.logger.Warn("deliver subagent report", "err", err)
	}
}

func resultText(parts []core.Part) string {
	var b strings.Builder
	for _, p := range parts {
		if p.Kind == core.PartText {
			if b.Len() > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString(p.Text)
		}
	}
	return strings.TrimSpace(b.String())
}

func mustJSON(v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return raw
}

// subagentProvider resolves the subagent role, then the model the definition
// names, then the main role.
func (a *App) subagentProvider(ctx context.Context, defModel string) (llm.Provider, llm.ModelInfo, error) {
	if a.models == nil {
		return nil, llm.ModelInfo{}, fmt.Errorf("models are not available")
	}
	roles := []models.Role{models.RoleSubagent}
	if defModel != "" && models.Role(defModel).Valid() {
		roles = append([]models.Role{models.Role(defModel)}, roles...)
	}
	roles = append(roles, models.RoleMain)
	var lastErr error
	for _, role := range roles {
		profile, err := a.models.Resolve(ctx, role)
		if err != nil {
			lastErr = err
			continue
		}
		return a.models.Provider(ctx, profile.ID)
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no model for the subagent role")
	}
	return nil, llm.ModelInfo{}, lastErr
}

func subagentSystem(def integrations.AgentDefinition) string {
	system := strings.TrimSpace(def.SystemPrompt)
	if system == "" {
		system = "You are Veylo, running as a delegated subagent. Complete the task and report the result."
	}
	if def.Description != "" {
		system += "\n\nYour role: " + def.Description
	}
	return system + "\n\nYou cannot spawn another subagent and you cannot ask the user questions."
}

// subagentWithSchema appends the structured-report requirement to a child's
// system prompt. The child's final message is the whole report, so the schema
// is stated once, with no surrounding prose.
func subagentWithSchema(system string, schema json.RawMessage) string {
	return system + "\n\nYour final message must be a single JSON value (no prose around it) matching this JSON Schema:\n" + string(schema)
}

// toolIDs maps definition tool names to canonical IDs. A name may be the
// model-facing name (read) or the canonical ID (builtin/fs/read); unknown
// names are ignored, because a stale definition must not break the session.
func toolIDs(reg *tool.Registry, names []string) []tool.ID {
	if reg == nil || len(names) == 0 {
		return nil
	}
	var out []tool.ID
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		for _, t := range reg.All() {
			id := t.Spec().ID
			if strings.EqualFold(string(id), name) || strings.EqualFold(tool.ModelName(id), name) {
				out = append(out, id)
				break
			}
		}
	}
	if len(out) == 0 && len(names) > 0 {
		// The definition named tools but none resolved. Deny everything
		// rather than silently granting the full registry.
		return []tool.ID{"builtin/none/none"}
	}
	return out
}

// childRun waits for one child turn and turns its last assistant message into
// the tool result the parent model sees.
type childRun struct {
	sess   *session.Actor
	tasks  *tasks.Registry
	taskID string
	// release returns the subagent slot; nil when no limit is configured.
	release func()
	// schema is the optional JSON Schema the report must satisfy.
	schema json.RawMessage
	// usage is the child's total token usage, captured when it settles.
	usage core.TokenUsage
}

func (c *childRun) Session() core.SessionID { return c.sess.ID() }

// Wait blocks until the child turn ends. Cancelling the parent's context
// cancels the child and reports why.
func (c *childRun) Wait(ctx context.Context) (tool.Result, error) {
	defer func() {
		if c.release != nil {
			c.release()
		}
	}()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		snap := c.sess.Snapshot()
		if !snap.Running {
			text := lastAssistantText(snap.Messages)
			c.usage = snap.Usage
			if len(c.schema) > 0 && strings.TrimSpace(text) != "" && !json.Valid([]byte(strings.TrimSpace(text))) {
				text += "\n(note: the report is not valid JSON for the requested output_schema)"
			}
			c.sess.Close()
			if strings.TrimSpace(text) == "" {
				c.finish(tasks.StatusFailed, "the subagent finished without a report")
				return tool.Result{}, fmt.Errorf("the subagent finished without a report")
			}
			c.finish(tasks.StatusCompleted, text)
			return tool.TextResult(text), nil
		}
		select {
		case <-ctx.Done():
			c.usage = c.sess.Snapshot().Usage
			c.sess.Cancel("subagent cancelled")
			c.sess.Close()
			c.finish(tasks.StatusFailed, "cancelled")
			return tool.Result{}, ctx.Err()
		case <-ticker.C:
		}
	}
}

// finish records the child's report in the shared task registry, so TaskOutput
// can read a background subagent's result even after its reminder was shown.
func (c *childRun) finish(status tasks.Status, text string) {
	if c.tasks == nil || c.taskID == "" {
		return
	}
	if task, ok := c.tasks.Get(c.taskID); ok && task.Output != "" {
		_ = os.MkdirAll(c.tasks.Dir(), 0o755)
		_ = os.WriteFile(task.Output, []byte(text), 0o644)
	}
	code := 0
	if status == tasks.StatusFailed {
		code = 1
	}
	c.tasks.Finish(c.taskID, status, code, nil)
}

func lastAssistantText(messages []core.Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role != core.RoleAssistant {
			continue
		}
		var b strings.Builder
		for _, p := range messages[i].Parts {
			if p.Kind == core.PartText {
				b.WriteString(p.Text)
			}
		}
		if strings.TrimSpace(b.String()) != "" {
			return b.String()
		}
	}
	return ""
}

// intersectMode keeps the stricter of a child's requested mode and its
// parent's mode. An empty child mode means the loop's Ask default.
func intersectMode(child string, parent policy.Mode) string {
	childMode := policy.ModeAsk
	if m, err := policy.ParseMode(child); err == nil {
		childMode = m
	}
	if childMode.Rank() > parent.Rank() {
		return parent.String()
	}
	return child
}
