// Package exec runs a batch of tool calls in four phases:
//
//	prepare (serial) → approve (serial) → execute (parallel waves) → settle (serial)
//
// Only execution is parallel, and only between calls whose Access keys do not
// conflict. Approval order is the model's order, every call runs only after its
// own approval, and every call gets exactly one tool.finished event — including
// denied and cancelled calls.
package exec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/hook"
	"veylo/internal/agent/policy"
	"veylo/internal/agent/spill"
	"veylo/internal/agent/store"
	"veylo/internal/agent/tool"
)

// Tracker records rollback data before a call runs and verifies that the
// premises of a plan still hold. agent/change implements it.
type Tracker interface {
	// Before records the pre-image or snapshot a call needs.
	Before(ctx context.Context, session core.SessionID, turn core.TurnID, call tool.Call, plan tool.Plan, env tool.Env) error
	// After records post-write hashes so a rollback can detect later user
	// changes.
	After(ctx context.Context, call tool.Call, plan tool.Plan) error
	// Verify reports an error when a file the plan read externally changed
	// while the call waited for approval.
	Verify(ctx context.Context, call tool.Call, plan tool.Plan, env tool.Env) error
}

type Deps struct {
	Hooks      *hook.Set
	Interactor core.Interactor
	Rules      policy.RuleStore
	Changes    Tracker
	Blobs      store.BlobStore
	// Emit appends persistent events. The session actor supplies it and
	// assigns sequence numbers.
	Emit func(ctx context.Context, events []core.SessionEvent) error
	// Post emits transient progress.
	Post func(event core.SurfaceEvent)
	// MaxParallel bounds one wave. Zero means 8.
	MaxParallel int
	// MaxOutputBytes truncates or spills results larger than this. Zero means
	// 256 KiB.
	MaxOutputBytes int
	// Spill saves an oversized result so the model can page through it. Nil
	// falls back to truncating and, when Blobs is set, storing an artifact.
	Spill *spill.Spiller
	Clock interface{ Now() time.Time }
}

type Request struct {
	Session core.SessionID
	Turn    core.TurnID
	Step    int
	Mode    policy.Mode
	ToolSet *tool.ToolSet
	Env     tool.Env
	Bounds  policy.Boundaries
	Rules   []policy.Rule
	// Headless makes approvals deny instead of blocking forever.
	Headless bool
	// OnPhase reports a phase the executor enters, so the caller can mirror
	// it into the turn machine and live state ("awaiting_permission",
	// "executing_tools"). Nil is fine.
	OnPhase func(phase string)
}

type Outcome struct {
	Call     tool.Call
	Plan     tool.Plan
	Result   tool.Result
	Verdict  policy.Verdict
	Status   string // ok, error, denied, cancelled, interrupted
	Executed core.ExecutedFlag
	// Denied means no result is sent to the model beyond the denial notice;
	// the caller writes the tool.finished payload.
	Denied bool
}

type Executor struct{ deps Deps }

func New(deps Deps) *Executor {
	if deps.MaxParallel <= 0 {
		deps.MaxParallel = 8
	}
	if deps.MaxOutputBytes <= 0 {
		// Large enough for a full Read-like result; a tool that wants a
		// smaller inline budget declares it in Spec.MaxOutput.
		deps.MaxOutputBytes = 256 << 10
	}
	return &Executor{deps: deps}
}

type prepared struct {
	call     tool.Call
	tool     tool.Tool
	plan     tool.Plan
	verdict  policy.Verdict
	result   tool.Result
	status   string // "" when it may proceed
	executed core.ExecutedFlag
	denied   bool
}

// Run executes the batch and returns outcomes in model order.
func (e *Executor) Run(ctx context.Context, req Request, calls []tool.Call) []Outcome {
	preps := e.prepare(ctx, req, calls)
	e.approve(ctx, req, preps)
	e.execute(ctx, req, preps)
	outcomes := make([]Outcome, len(preps))
	for i, p := range preps {
		outcomes[i] = e.settle(ctx, req, p)
	}
	return outcomes
}

// prepare validates, plans, hooks and decides each call, in model order.
func (e *Executor) prepare(ctx context.Context, req Request, calls []tool.Call) []*prepared {
	out := make([]*prepared, len(calls))
	for i, call := range calls {
		p := &prepared{call: call}
		out[i] = p
		entry, ok := req.ToolSet.Lookup(call.Name)
		if !ok {
			p.finish(tool.ErrorResult("Tool " + call.Name + " is not available."))
			continue
		}
		p.tool = entry.Tool
		if normalized, changed := tool.NormalizeArgs(entry.Spec.Schema, call.Args); changed {
			call.Args = normalized
			p.call = call
		}
		if err := tool.ValidateSchema(entry.Spec.Schema, call.Args); err != nil {
			p.finish(tool.ErrorResult("Invalid arguments for " + call.Name + ": " + err.Error()))
			continue
		}
		plan, err := p.tool.Plan(ctx, req.Env, call.Args)
		if err != nil {
			p.finish(tool.ErrorResult("Cannot plan " + call.Name + ": " + err.Error()))
			continue
		}
		if plan.Effects.Exceeds(entry.Spec.MaxEffects) {
			// The tool is broken: its plan claims more than its spec allows.
			p.finish(tool.ErrorResult("Tool " + call.Name + " exceeded its declared effects; refused."))
			continue
		}
		p.plan = plan

		// PreToolUse hooks may rewrite arguments; a rewrite restarts schema
		// validation and planning, and then policy decides again.
		if e.deps.Hooks != nil {
			res := e.deps.Hooks.Run(ctx, hook.PreToolUse, hook.Input{
				Session: req.Session, Turn: req.Turn, Tool: call.Name, Args: call.Args,
			})
			if res.Args != nil && string(res.Args) != string(call.Args) {
				call.Args = res.Args
				p.call = call
				if normalized, changed := tool.NormalizeArgs(entry.Spec.Schema, call.Args); changed {
					call.Args = normalized
					p.call = call
				}
				if err := tool.ValidateSchema(entry.Spec.Schema, call.Args); err != nil {
					p.finish(tool.ErrorResult("Hook produced invalid arguments for " + call.Name + ": " + err.Error()))
					continue
				}
				plan, err = p.tool.Plan(ctx, req.Env, call.Args)
				if err != nil || plan.Effects.Exceeds(entry.Spec.MaxEffects) {
					p.finish(tool.ErrorResult("Hook produced an invalid plan for " + call.Name))
					continue
				}
				p.plan = plan
			}
			verdict := policy.Decide(policy.Input{
				Mode: req.Mode, ToolName: call.Name, Plan: plan, Rules: req.Rules,
				Bounds: req.Bounds, HookAllow: res.AllowByUser, HookAsk: res.Decision == hook.DecisionAsk,
				HookDeny: res.Decision == hook.DecisionDeny,
			})
			p.verdict = verdict
			e.emitDecided(ctx, req, p, verdict)
			if verdict.Decision == policy.Deny {
				p.finish(tool.ErrorResult(denyMessage(call.Name, verdict)))
				p.status = "denied"
				p.denied = true
			}
			continue
		}
		verdict := policy.Decide(policy.Input{
			Mode: req.Mode, ToolName: call.Name, Plan: plan, Rules: req.Rules, Bounds: req.Bounds,
		})
		p.verdict = verdict
		e.emitDecided(ctx, req, p, verdict)
		if verdict.Decision == policy.Deny {
			p.finish(tool.ErrorResult(denyMessage(call.Name, verdict)))
			p.status = "denied"
			p.denied = true
		}
	}
	return out
}

func (p *prepared) finish(result tool.Result) {
	p.result = result
	if result.IsError {
		p.status = "error"
	} else {
		p.status = "ok"
	}
}

func denyMessage(name string, v policy.Verdict) string {
	if v.Reason != "" {
		return "Denied: " + name + " — " + v.Reason
	}
	return "Denied: " + name + " is not allowed here."
}

// approve asks for every Ask in one batched interaction, in model order.
func (e *Executor) approve(ctx context.Context, req Request, preps []*prepared) {
	var asks []*prepared
	for _, p := range preps {
		if p.status != "" || p.verdict.Decision != policy.Ask {
			continue
		}
		// A PermissionRequest hook may answer without the user. It can only
		// tighten to Deny or relax to Allow; Ask stays in the batch.
		if e.deps.Hooks != nil {
			res := e.deps.Hooks.Run(ctx, hook.PermissionRequest, hook.Input{
				Session: req.Session, Turn: req.Turn, Tool: p.call.Name, Args: p.call.Args,
			})
			if res.Decision == hook.DecisionDeny {
				reason := res.Reason
				if reason == "" {
					reason = "denied by a PermissionRequest hook"
				}
				p.finish(tool.ErrorResult("Denied: " + p.call.Name + " — " + reason))
				p.status = "denied"
				p.denied = true
				continue
			}
			if res.Decision == hook.DecisionAllow {
				p.verdict = policy.Verdict{Decision: policy.Allow, Source: "hook", Reason: "allowed by a PermissionRequest hook"}
				continue
			}
		}
		asks = append(asks, p)
	}
	if len(asks) == 0 {
		return
	}
	if e.deps.Interactor == nil || req.Headless {
		for _, p := range asks {
			p.finish(tool.ErrorResult("Denied: " + p.call.Name + " needs approval and nobody is available to give it."))
			p.status = "denied"
			p.denied = true
		}
		return
	}
	items := make([]core.ApprovalItem, 0, len(asks))
	for _, p := range asks {
		items = append(items, core.ApprovalItem{
			Call: p.call.ID, Name: p.call.Name, Title: p.call.Name,
			Preview: p.plan.Preview, Effects: p.plan.Effects.String(),
		})
	}
	payload, _ := json.Marshal(core.ApprovalRequest{Items: items})
	interaction := core.Interaction{
		ID: core.NewInteractionID(), Kind: core.InteractionApproval,
		Session: req.Session, Turn: req.Turn, Payload: payload,
	}
	e.emit(ctx, req, core.SessionEvent{
		Type: core.TypeInteractionRequested, Turn: req.Turn, Step: req.Step,
		Payload: mustPayload(core.InteractionRequestedData{Interaction: interaction}),
	})
	if req.OnPhase != nil {
		req.OnPhase("awaiting_permission")
	}
	resp, err := e.deps.Interactor.Request(ctx, interaction)
	if req.OnPhase != nil {
		req.OnPhase("executing_tools")
	}
	resolvedBy := "user"
	answer := core.ApprovalResponse{}
	if err != nil || !resp.Answered {
		resolvedBy = "expired"
	} else if err := json.Unmarshal(resp.Data, &answer); err != nil {
		resolvedBy = "expired"
	}
	e.emit(ctx, req, core.SessionEvent{
		Type: core.TypeInteractionResolved, Turn: req.Turn, Step: req.Step,
		Payload: mustPayload(core.InteractionResolvedData{ID: interaction.ID, By: resolvedBy, Answer: resp.Data}),
	})

	if errors.Is(ctx.Err(), context.Canceled) {
		// Cancelling during approval cancels every undecided call; it is not a
		// user denial, and recovery treats it differently.
		for _, p := range asks {
			if p.status == "" {
				p.finish(tool.ErrorResult("Cancelled: the turn was cancelled."))
				p.status = "cancelled"
				p.denied = true
			}
		}
		return
	}
	decisions := map[core.CallID]core.ApprovalDecision{}
	for _, d := range answer.Decisions {
		decisions[d.Call] = d
	}
	// Re-judge unresolved asks as rules are added by "always allow", which
	// keeps the batch deterministic because approval is serial.
	remembered := map[core.CallID]bool{}
	changed := true
	for changed {
		changed = false
		for i, p := range asks {
			if p.status != "" {
				continue
			}
			d, ok := decisions[p.call.ID]
			if !ok {
				continue
			}
			if d.Allow {
				p.verdict = policy.Verdict{Decision: policy.Allow, Source: "user", Reason: "approved by the user"}
				if d.Remember && e.deps.Rules != nil && !remembered[p.call.ID] {
					remembered[p.call.ID] = true
					rule := ruleFromPlan(p.call, p.plan)
					if err := e.deps.Rules.Add(string(req.Session), "", rule); err == nil {
						req.Rules = append(req.Rules, rule)
						// Remaining undecided asks can now be allowed by the
						// new rule.
						for _, later := range asks[i+1:] {
							if later.status == "" && later.verdict.Decision == policy.Ask {
								rejudged := policy.Decide(policy.Input{
									Mode: req.Mode, ToolName: later.call.Name, Plan: later.plan,
									Rules: req.Rules, Bounds: req.Bounds,
								})
								if rejudged.Decision == policy.Allow && later.verdict.Decision != policy.Allow {
									later.verdict = rejudged
									changed = true
								}
							}
						}
					}
				}
				continue
			}
			p.finish(tool.ErrorResult("Denied by the user: " + p.call.Name))
			p.status = "denied"
			p.denied = true
			if answer.StopAfter {
				for _, rest := range asks[i+1:] {
					if rest.status == "" {
						rest.finish(tool.ErrorResult("Cancelled: the user stopped the batch."))
						rest.status = "cancelled"
						rest.denied = true
					}
				}
			}
		}
	}
	// Anything the user left undecided is denied rather than silently allowed.
	for _, p := range asks {
		if p.status == "" {
			if p.verdict.Decision == policy.Allow {
				continue // a rule allowed it after all
			}
			p.finish(tool.ErrorResult("Denied: no decision was given for " + p.call.Name))
			p.status = "denied"
			p.denied = true
		}
	}
}

// ruleFromPlan turns an "always allow" into a rule matching the first target.
func ruleFromPlan(call tool.Call, plan tool.Plan) policy.Rule {
	pattern := call.Name
	dialect := ""
	if len(plan.Targets) > 0 {
		t := plan.Targets[0]
		switch t.Kind {
		case tool.TargetCommand:
			pattern = call.Name + "(" + strings.Join(t.Argv, " ") + ")"
			// A shell rule belongs to the dialect its command was parsed
			// with; POSIX argv text must not bless a PowerShell command.
			dialect = plan.Dialect
		case tool.TargetPath:
			pattern = call.Name + "(" + t.Value + ")"
		default:
			pattern = call.Name + "(" + t.Value + ")"
		}
	}
	return policy.Rule{
		ID: "remember." + string(call.ID), Text: pattern, Action: policy.ActionAllow,
		Scope: policy.ScopeSession, Dialect: dialect,
	}
}

// execute runs the allowed calls in conflict-free waves.
func (e *Executor) execute(ctx context.Context, req Request, preps []*prepared) {
	var runnable []*prepared
	for _, p := range preps {
		if p.status == "" {
			runnable = append(runnable, p)
		}
	}
	if len(runnable) == 0 {
		return
	}
	waves := partition(runnable)
	for _, wave := range waves {
		var wg sync.WaitGroup
		slots := make(chan struct{}, e.deps.MaxParallel)
		for _, p := range wave {
			p := p
			wg.Add(1)
			go func() {
				defer wg.Done()
				slots <- struct{}{}
				defer func() { <-slots }()
				e.runOne(ctx, req, p)
			}()
		}
		wg.Wait()
	}
}

func (e *Executor) runOne(ctx context.Context, req Request, p *prepared) {
	// A file that changed while approval was pending invalidates the plan.
	if e.deps.Changes != nil {
		if err := e.deps.Changes.Verify(ctx, p.call, p.plan, req.Env); err != nil {
			p.finish(tool.ErrorResult("Not executed: " + err.Error()))
			p.status = "error"
			return
		}
		if err := e.deps.Changes.Before(ctx, req.Session, req.Turn, p.call, p.plan, req.Env); err != nil {
			p.finish(tool.ErrorResult("Not executed: cannot record rollback data: " + err.Error()))
			p.status = "error"
			return
		}
	}
	// tool.started goes to the log synchronously before the side effect, so
	// recovery can tell "may have run" from "never ran".
	e.emit(ctx, req, core.SessionEvent{
		Type: core.TypeToolStarted, Turn: req.Turn, Step: req.Step,
		Payload: mustPayload(core.ToolStartedData{Call: p.call.ID, Name: p.call.Name}),
	})

	timeout := p.tool.Spec().Timeout
	runCtx := ctx
	cancel := func() {}
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
	}
	result, err := p.tool.Run(runCtx, req.Env, p.call, p.plan)
	cancel()
	if err != nil {
		if errors.Is(err, context.Canceled) {
			p.finish(tool.ErrorResult("Cancelled: " + p.call.Name))
			p.status = "cancelled"
		} else if errors.Is(err, context.DeadlineExceeded) {
			p.finish(tool.ErrorResult("Timed out: " + p.call.Name))
			p.status = "error"
		} else {
			p.finish(tool.ErrorResult("Tool failed: " + err.Error()))
			p.status = "error"
		}
		return
	}
	p.result = result
	if result.IsError {
		p.status = "error"
	} else {
		p.status = "ok"
		if e.deps.Changes != nil {
			_ = e.deps.Changes.After(ctx, p.call, p.plan)
		}
	}
	p.executed = core.ExecutedYes
}

// settle trims output, runs PostToolUse hooks and emits tool.finished in model
// order.
func (e *Executor) settle(ctx context.Context, req Request, p *prepared) Outcome {
	if p.status == "" {
		p.status = "ok"
	}
	if p.executed == "" {
		p.executed = core.ExecutedNo
	}
	result := p.result
	// PostToolUse hooks run before trimming so they can see the whole output.
	if e.deps.Hooks != nil && p.status != "denied" {
		event := hook.PostToolUse
		if result.IsError {
			event = hook.PostToolUseFailure
		}
		res := e.deps.Hooks.Run(ctx, event, hook.Input{
			Session: req.Session, Turn: req.Turn, Tool: p.call.Name,
			Args: p.call.Args, Result: resultText(result), IsError: result.IsError,
		})
		if res.Context != "" {
			result.Content = append(result.Content, core.Part{Kind: core.PartText, Text: res.Context})
		}
	}
	if !result.IsError && p.status == "ok" {
		result = e.trim(ctx, req.Session, p.call, p.tool.Spec().MaxOutput, result)
	}
	if p.executed == core.ExecutedYes && len(result.Activated) > 0 {
		names := make([]string, 0, len(result.Activated))
		for _, id := range result.Activated {
			names = append(names, string(id))
		}
		e.emit(ctx, req, core.SessionEvent{
			Type: core.TypeToolsActivated, Turn: req.Turn, Step: req.Step,
			Payload: mustPayload(core.ToolsActivatedData{Names: names}),
		})
	}
	out := Outcome{
		Call: p.call, Plan: p.plan, Result: result, Verdict: p.verdict,
		Status: p.status, Executed: p.executed, Denied: p.denied || p.status == "denied" || p.status == "cancelled",
	}
	if out.Executed == "" {
		out.Executed = core.ExecutedNo
	}
	tainted := false
	if p.tool != nil {
		tainted = p.tool.Spec().Untrusted
	}
	payload := core.ToolFinishedData{
		Call: p.call.ID, Name: p.call.Name, Status: out.Status, Executed: out.Executed,
		Display: result.Display, Note: result.Note, Tainted: tainted,
		// An error always wins: a failed search is evidence, not noise.
		Useless: result.Useless && !result.IsError,
	}
	// Denials are results too: the model must learn why the call did not run,
	// or prompt.Repair will synthesize a vague "No result was recorded" and the
	// model has no signal to change approach. The status still distinguishes a
	// denial from a failed execution for the timeline.
	msg := core.Message{ID: string(p.call.ID), Role: core.RoleTool, Parts: result.Content}
	payload.Result = &core.MessageData{Message: msg}
	e.emit(ctx, req, core.SessionEvent{
		Type: core.TypeToolFinished, Turn: req.Turn, Step: req.Step, Payload: mustPayload(payload),
	})
	return out
}

func (e *Executor) trim(ctx context.Context, session core.SessionID, call tool.Call, specMax int, result tool.Result) tool.Result {
	text := resultText(result)
	limit := e.deps.MaxOutputBytes
	if specMax > 0 && specMax < limit {
		limit = specMax
	}
	if limit <= 0 {
		limit = 256 << 10
	}
	if len(text) <= limit {
		return result
	}
	// Keep media and other non-text parts; only the text is replaced.
	nonText := make([]core.Part, 0, len(result.Content))
	for _, part := range result.Content {
		if part.Kind != core.PartText {
			nonText = append(nonText, part)
		}
	}
	if e.deps.Spill != nil {
		if spilled, ok := e.deps.Spill.Write(session, call.Name, text); ok {
			result.Content = append([]core.Part{{Kind: core.PartText, Text: spilled.Preview}}, nonText...)
			// The note names the reference; prompt assembly places it after the
			// result, outside any untrusted-data frame.
			result.Note = spilled.Note
			return result
		}
	}
	if e.deps.Blobs != nil {
		ref, err := e.deps.Blobs.Put(ctx, strings.NewReader(text))
		if err == nil {
			// Name the session as the owner so a later delete can drop the
			// reference and GC may reclaim the bytes.
			if refs, ok := e.deps.Blobs.(interface {
				Ref(ctx context.Context, hash, owner string) error
			}); ok {
				_ = refs.Ref(ctx, ref.Hash, string(session))
			}
			ref.Name = call.Name + ".txt"
			result.Artifacts = append(result.Artifacts, ref)
			preview := truncateUTF8(text, limit/4)
			result.Content = append([]core.Part{{
				Kind: core.PartText,
				Text: fmt.Sprintf("%s\n\n[output truncated: %d bytes stored as artifact %s]", preview, len(text), ref.Hash),
			}}, nonText...)
			return result
		}
	}
	result.Content = append([]core.Part{{Kind: core.PartText, Text: truncateUTF8(text, limit)}}, nonText...)
	return result
}

func partition(preps []*prepared) [][]*prepared {
	var waves [][]*prepared
	for _, p := range preps {
		placed := false
		for i := range waves {
			if !conflicts(waves[i], p) {
				waves[i] = append(waves[i], p)
				placed = true
				break
			}
		}
		if !placed {
			waves = append(waves, []*prepared{p})
		}
	}
	return waves
}

func conflicts(wave []*prepared, p *prepared) bool {
	for _, other := range wave {
		if accessesConflict(other.plan.Access, p.plan.Access) {
			return true
		}
	}
	return false
}

// accessesConflict implements the Access rule: the same key with a write, or
// either side exclusive.
func accessesConflict(a, b []tool.Access) bool {
	for _, x := range a {
		for _, y := range b {
			if x.Exclusive || y.Exclusive {
				if x.Key == y.Key || x.Exclusive && y.Exclusive && x.Key == y.Key {
					return true
				}
				// Two exclusive calls conflict even on different keys: an
				// exclusive call owns the machine while it runs.
				return true
			}
			if x.Key != "" && x.Key == y.Key && (x.Mode == tool.AccessWrite || y.Mode == tool.AccessWrite) {
				return true
			}
		}
	}
	return false
}

func resultText(r tool.Result) string {
	var b strings.Builder
	for _, p := range r.Content {
		if p.Kind == core.PartText {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func mustPayload(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return raw
}

func (e *Executor) emit(ctx context.Context, req Request, event core.SessionEvent) {
	if e.deps.Emit == nil {
		return
	}
	event.Session = req.Session
	event.At = e.now()
	_ = e.deps.Emit(ctx, []core.SessionEvent{event})
}

func (e *Executor) emitDecided(ctx context.Context, req Request, p *prepared, v policy.Verdict) {
	e.emit(ctx, req, core.SessionEvent{
		Type: core.TypeToolDecided, Turn: req.Turn, Step: req.Step,
		Payload: mustPayload(core.ToolDecidedData{
			Call: p.call.ID, Name: p.call.Name, Mode: req.Mode.String(),
			Decision: v.Decision.String(), Source: v.Source, Rule: v.Rule, Reason: v.Reason,
		}),
	})
}

func (e *Executor) now() time.Time {
	if e.deps.Clock != nil {
		return e.deps.Clock.Now()
	}
	return time.Now()
}

// SortOutcomes reorders outcomes by the original call order; Run already
// returns them in order and this exists for callers that collect in parallel.
func SortOutcomes(out []Outcome, calls []tool.Call) {
	index := map[core.CallID]int{}
	for i, c := range calls {
		index[c.ID] = i
	}
	sort.SliceStable(out, func(i, j int) bool { return index[out[i].Call.ID] < index[out[j].Call.ID] })
}

// truncateUTF8 cuts s to at most n bytes without splitting a rune.
func truncateUTF8(s string, n int) string {
	if n >= len(s) {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}
