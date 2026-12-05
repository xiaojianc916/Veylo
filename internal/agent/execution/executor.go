package execution

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"poietica/internal/agent/core"
	"poietica/internal/agent/hooks"
	"poietica/internal/agent/permission"
	"poietica/internal/domain"
	"poietica/internal/tools"
)

// Executor runs one tool call through the full contract.
type Executor struct {
	Registry    *tools.Registry
	Permissions *permission.Service
	Broker      permission.BrokerPort
	Rules       permission.RuleStore
	Hooks       *hooks.Runner
	ReadState   *ReadState
	Config      Config

	// OnPermissionWait / OnPermissionResolved let the runtime mirror broker
	// waits into the turn state machine. They are optional and never decide
	// policy themselves.
	OnPermissionWait     func()
	OnPermissionResolved func()
}

// New builds an executor with safe defaults.
func New(registry *tools.Registry, permissions *permission.Service, broker permission.BrokerPort, hookRunner *hooks.Runner, cfg Config) *Executor {
	if cfg.DefaultTimeout <= 0 {
		cfg.DefaultTimeout = 120 * time.Second
	}
	if cfg.DefaultMaxOutput <= 0 {
		cfg.DefaultMaxOutput = 48 << 10
	}
	if broker == nil {
		broker = permission.DenyAll{}
	}
	if hookRunner == nil {
		hookRunner = hooks.NewRunner()
	}
	if permissions == nil {
		permissions = permission.New(permission.Config{})
	}
	return &Executor{
		Registry: registry, Permissions: permissions, Broker: broker,
		Hooks: hookRunner, ReadState: NewReadState(), Config: cfg,
	}
}

// Execute runs one call. It always returns a Result; errors are reported in
// Result.Error so the loop can inject a tool result and continue.
func (e *Executor) Execute(ctx context.Context, req Request) Result {
	res := Result{CallID: req.CallID, ToolName: req.ToolName}
	if e.Registry == nil {
		return failed(res, "tool registry is not configured")
	}
	tool, ok := e.Registry.Get(req.ToolName)
	if !ok {
		return failed(res, "unknown tool "+req.ToolName)
	}
	if len(e.Config.AllowedTools) > 0 && !e.Config.AllowedTools[tool.Name] {
		res.Denied = true
		res.Decision = permission.Deny
		res.Error = "this tool is not available to this agent"
		res.Output = "Permission denied: " + res.Error
		return res
	}
	args := strings.TrimSpace(req.Arguments)
	if args == "" {
		args = "{}"
	}
	if !json.Valid([]byte(args)) {
		return failed(res, "tool arguments are not valid JSON")
	}
	cap := permission.CapabilityFromTool(tool, json.RawMessage(args))
	res.Safety = string(tool.Safety)
	res.Risk = string(cap.Risk)

	// 1. PreToolUse hooks may deny or rewrite the input. They run before the
	// permission decision, matching ZCode's hook-before-permission order.
	if e.Hooks != nil {
		hookRes := e.Hooks.Run(ctx, hooks.Input{
			Event: hooks.PreToolUse, SessionID: req.SessionID, TurnID: req.TurnID,
			TraceID: req.TraceID.S(), ToolCallID: req.CallID, ToolName: req.ToolName,
			Arguments: args, Safety: tool.Safety,
		})
		if hookRes.Decision == hooks.DecisionDeny {
			res.Denied = true
			res.Decision = permission.Deny
			res.Error = "blocked by a tool hook: " + hookRes.Reason
			res.Output = "Permission denied: " + res.Error
			return res
		}
		if hookRes.ModifiedInput != "" && hookRes.ModifiedInput != args {
			if json.Valid([]byte(hookRes.ModifiedInput)) {
				args = hookRes.ModifiedInput
			}
		}
	}

	// 2. Synchronous policy.
	decision := e.Permissions.Decide(domain.ApprovalMode(req.Mode), cap, args)
	res.Decision = decision.Decision
	res.RuleID = decision.RuleID
	switch decision.Decision {
	case permission.Deny:
		res.Denied = true
		res.Error = decision.Reason
		res.Output = "Permission denied: " + decision.Reason
		return res
	case permission.Ask:
		resolved, ok := e.ask(ctx, req, cap, decision, args)
		if !ok {
			res.Denied = true
			res.Output = "The user denied permission to run this tool."
			return res
		}
		args = resolved
	}

	// 3. Read-before-edit, when the host opts in.
	if e.Config.EnforceReadBeforeEdit && tool.RequiresRead && e.ReadState != nil {
		path := pathFromArgs(args)
		if path != "" && !e.ReadState.WasRead(resolvePath(req.Workspace, path)) {
			return failed(res, "read the file before editing it: "+path)
		}
	}

	// 4. Execute with a timeout. The tool sees the workspace-confined env.
	timeout := tool.Timeout
	if timeout <= 0 {
		timeout = e.Config.DefaultTimeout
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	start := time.Now()
	output, err := e.Registry.Execute(tctx, req.ToolName, json.RawMessage(args), tools.Env{
		Workspace: req.Workspace, ThreadID: req.SessionID, ProfileID: req.ProfileID,
		RunID: req.RunID, CallID: req.CallID, Depth: req.Depth, Mode: domain.ApprovalMode(req.Mode),
	})
	cancel()
	res.DurationMS = time.Since(start).Milliseconds()

	// 5. Post hooks observe the settled call.
	if e.Hooks != nil {
		event := hooks.PostToolUse
		if err != nil {
			event = hooks.PostToolUseFailure
		}
		e.Hooks.Run(ctx, hooks.Input{
			Event: event, SessionID: req.SessionID, TurnID: req.TurnID,
			TraceID: req.TraceID.S(), ToolCallID: req.CallID, ToolName: req.ToolName,
			Arguments: args, Result: output, Error: errorText(err), Safety: tool.Safety,
		})
	}

	// 6. Bound the output and update read state.
	settled := Settle(tool, req.CallID, output, e.Config.ArtifactsDir, e.Config.DefaultMaxOutput)
	res.Output = settled.Output
	res.Display = settled.Display
	res.ArtifactPath = settled.ArtifactPath
	res.Truncated = settled.Truncated
	if err != nil {
		res.Error = err.Error()
		res.Output = "Error: " + err.Error()
		if strings.TrimSpace(output) != "" {
			res.Output += "\n" + settled.Output
		}
		return res
	}
	res.Success = true
	e.trackReadState(tool, args, req.Workspace, output)
	return res
}

func (e *Executor) ask(ctx context.Context, req Request, cap permission.Capability, decision permission.Result, args string) (string, bool) {
	broker := e.Broker
	if broker == nil {
		broker = permission.DenyAll{}
	}
	if e.OnPermissionWait != nil {
		e.OnPermissionWait()
	}
	resolution, err := broker.Request(ctx, permission.Request{
		ID: core.NewID("permreq"), SessionID: req.SessionID, TurnID: req.TurnID,
		TraceID: req.TraceID.S(), ToolCallID: req.CallID, ToolName: req.ToolName,
		Input: args, Mode: req.Mode, RuleID: decision.RuleID, Reason: decision.Reason,
		RiskLevel: string(cap.Risk), SideEffect: cap.SideEffect,
	})
	if e.OnPermissionResolved != nil {
		e.OnPermissionResolved()
	}
	if err != nil {
		return args, false
	}
	switch resolution.Decision {
	case permission.Allow, permission.Escalate:
		if resolution.Remember && e.Rules != nil {
			rule, err := e.Rules.Add(permission.Rule{
				Scope: resolution.Scope, Project: e.Config.Project, Tool: req.ToolName,
				Decision: permission.Allow, Reason: "remembered by the user",
			})
			if err == nil {
				e.Permissions.SetRules(append(e.Permissions.Rules(), rule))
			}
		}
		if resolution.ModifiedInput != "" && json.Valid([]byte(resolution.ModifiedInput)) {
			return resolution.ModifiedInput, true
		}
		return args, true
	default:
		return args, false
	}
}

func (e *Executor) trackReadState(tool tools.Tool, args, workspace, output string) {
	if e.ReadState == nil {
		return
	}
	path := pathFromArgs(args)
	if path == "" {
		return
	}
	abs := resolvePath(workspace, path)
	switch {
	case tool.Permission == "read" || (tool.ReadOnly && strings.EqualFold(tool.Name, "read_file")):
		e.ReadState.MarkRead(abs, []byte(output), time.Now())
	case tool.Permission == "edit" || strings.EqualFold(tool.Name, "write_file") || strings.EqualFold(tool.Name, "edit_file"):
		e.ReadState.MarkEdited(abs)
	}
}

func failed(res Result, message string) Result {
	res.Error = message
	res.Output = "Error: " + message
	return res
}

func pathFromArgs(args string) string {
	var m map[string]any
	if err := json.Unmarshal([]byte(args), &m); err != nil {
		return ""
	}
	for _, key := range []string{"path", "file_path", "filePath"} {
		if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func resolvePath(workspace, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	if workspace == "" {
		return filepath.Clean(path)
	}
	return filepath.Join(workspace, path)
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
