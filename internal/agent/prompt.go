package agent

import (
	"time"

	agentcontext "poietica/internal/agent/context"
	"poietica/internal/domain"
)

// buildSystemPrompt composes the stable instructions for one run through the
// context builder: identity, environment, collaboration posture, workspace
// instructions (AGENTS.md/CLAUDE.md), skills/memory hooks, and user additions.
func (e *Engine) buildSystemPrompt(t domain.Thread) string {
	var skillsListing, memoryBlock string
	if e.skills != nil && t.Workspace != "" {
		_, _ = e.skills.LoadWorkspace(t.Workspace)
		skillsListing = e.skills.Listing()
	}
	if e.memory != nil && t.Workspace != "" {
		memoryBlock = e.memory.PromptBlock(t.Workspace)
	}
	env := e.envFor(t.Workspace)
	if profile, err := e.profileFor(t); err == nil {
		env.Model = profile.Model
	}
	res := agentcontext.New(agentcontext.Config{
		Workspace:     t.Workspace,
		Shell:         agentcontext.ShellForWorkspace(t.Workspace),
		ApprovalMode:  string(t.ApprovalMode),
		ThreadMode:    string(t.Mode),
		Goal:          t.Goal,
		Date:          time.Now(),
		Env:           env,
		Instructions:  agentcontext.ResolveInstructions(t.Workspace, 0),
		ExtraSystem:   e.systemExtra(),
		Skills:        skillsListing,
		Memory:        memoryBlock,
		ContextWindow: e.settingInt(SettingContextBudget, 96000),
	}).Build()
	if res.MetaUser != "" {
		return res.System + "\n\n" + res.MetaUser
	}
	return res.System
}
