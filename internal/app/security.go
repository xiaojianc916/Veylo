package app

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"veylo/internal/agent/hook"
	"veylo/internal/agent/policy"
	"veylo/internal/agent/tool"
	"veylo/internal/base/proc"
	"veylo/internal/base/setting"
	"veylo/internal/features/conversation"
	"veylo/internal/features/preferences"
	"veylo/internal/locales"
)

func sensitivePaths() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	dirs := []string{
		".ssh", ".aws", ".gnupg", ".config/gh", ".docker", ".kube",
		".password-store", ".local/share/keyrings",
	}
	out := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		out = append(out, filepath.Join(home, filepath.FromSlash(dir)))
	}
	return out
}

type commandRunner struct{}

func (commandRunner) Run(ctx context.Context, argv []string, stdin []byte, timeout time.Duration) ([]byte, int, error) {
	if len(argv) == 0 {
		return nil, -1, nil
	}
	res, err := proc.Run(ctx, proc.Spec{
		Path: argv[0], Args: argv[1:], Stdin: stdin, Timeout: timeout, MaxOutput: 256 << 10,
	})
	if err != nil {
		return []byte(res.Stdout), res.ExitCode, err
	}
	return []byte(res.Stdout), res.ExitCode, nil
}

type procShell struct{}

func (procShell) Run(ctx context.Context, path string, args []string, dir string, env map[string]string, timeout time.Duration) (tool.ShellResult, error) {
	res, err := proc.Run(ctx, proc.Spec{
		Path: path, Args: args, Dir: dir, Env: env, Timeout: timeout, MaxOutput: 64 << 10,
	})
	return tool.ShellResult{Stdout: res.Stdout, Stderr: res.Stderr, Code: res.ExitCode, Truncated: res.Truncated}, err
}

type sessionRules struct {
	a             *App
	parentSession string
}

func (s sessionRules) Rules(session, workspace string) ([]policy.Rule, error) {
	base := conversation.NewRuleStore(s.a.convDB.DB)
	out, err := base.Rules(session, workspace)
	if err != nil {
		return nil, err
	}
	if s.parentSession != "" && s.parentSession != session {
		parent, err := base.Rules(s.parentSession, workspace)
		if err != nil {
			return nil, err
		}
		out = append(out, parent...)
	}
	if s.a.settingsStore != nil {
		scope := s.a.scopeForRoot(workspace)
		if value, err := s.a.settingsStore.Effective(context.Background(), scope, preferences.KeyAgentRules); err == nil {
			specs, perr := preferences.ParseRules(value)
			if perr == nil {
				out = append(out, preferences.Rules(specs, policy.ScopeUser)...)
			}
		}
	}
	return dedupeRules(out), nil
}

func (s sessionRules) Add(session, workspace string, rule policy.Rule) error {
	return conversation.NewRuleStore(s.a.convDB.DB).Add(session, workspace, rule)
}

func dedupeRules(in []policy.Rule) []policy.Rule {
	seen := map[string]bool{}
	out := in[:0]
	for _, r := range in {
		key := r.ID
		if key == "" {
			key = r.Text
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, r)
	}
	return out
}

func (a *App) hooksFor(scope setting.Workspace, headless bool) *hook.Set {
	set := hook.NewSet(hook.Options{
		TrustedWorkspace: scope.Trusted,
		Headless:         headless,
		Timeout:          10 * time.Second,
		Budget:           30 * time.Second,
		OnDisabled: func(id string) {
			a.notify(locales.PrefHooksDisabledTitle(), locales.PrefHooksDisabledBody(id))
		},
	})
	a.addCommandHooks(set, scope)
	if a.plugins != nil {
		for _, h := range a.plugins.Hooks() {
			if err := set.Add(h); err != nil {
				a.logger.Warn("plugin hook rejected", "hook", h.ID(), "err", err)
			}
		}
	}
	return set
}

func (a *App) addCommandHooks(set *hook.Set, scope setting.Workspace) {
	if a.settingsStore == nil {
		return
	}
	ctx := context.Background()
	userValue, _ := a.settingsStore.Effective(ctx, setting.Workspace{}, preferences.KeyAgentHooks)
	userSpecs, _ := preferences.ParseHooks(userValue)
	run := commandRunner{}.Run
	for _, spec := range userSpecs {
		h, err := hook.NewCommandHook("user."+spec.ID, hook.SourceUser, commandSpec(spec), run)
		if err != nil {
			a.logger.Warn("user hook rejected", "hook", spec.ID, "err", err)
			continue
		}
		if err := set.Add(h); err != nil {
			a.logger.Warn("user hook rejected", "hook", spec.ID, "err", err)
		}
	}
	if scope.Root == "" {
		return
	}
	effective, _ := a.settingsStore.Effective(ctx, scope, preferences.KeyAgentHooks)
	allSpecs, _ := preferences.ParseHooks(effective)
	for i := len(userSpecs); i < len(allSpecs); i++ {
		spec := allSpecs[i]
		spec.FailureBlock = false
		h, err := hook.NewCommandHook("workspace."+spec.ID, hook.SourceWorkspace, commandSpec(spec), run)
		if err != nil {
			a.logger.Warn("workspace hook rejected", "hook", spec.ID, "err", err)
			continue
		}
		if err := set.Add(h); err != nil {
			a.logger.Warn("workspace hook rejected", "hook", spec.ID, "err", err)
		}
	}
}

func commandSpec(spec preferences.HookSpec) hook.CommandSpec {
	return hook.CommandSpec{
		ID: spec.ID, Events: spec.Events, Command: spec.Command,
		TimeoutMS: spec.TimeoutMS, FailureBlock: spec.FailureBlock,
	}
}

func (a *App) scopeForRoot(root string) setting.Workspace {
	if root == "" {
		return setting.Workspace{}
	}
	trusted := false
	if a.wsMod != nil {
		if list, err := a.wsMod.List(context.Background()); err == nil {
			for _, w := range list {
				if w.Root == root {
					trusted = w.Trusted
					break
				}
			}
		}
	}
	return setting.Workspace{Root: root, Trusted: trusted}
}

func protectedPaths(root string) []string {
	home, _ := os.UserHomeDir()
	var out []string
	if root != "" {
		out = append(out,
			filepath.Join(root, ".git"),
			filepath.Join(root, ".veylo", "settings.json"),
		)
	}
	if home != "" {
		out = append(out,
			filepath.Join(home, ".ssh"),
			filepath.Join(home, ".bashrc"),
			filepath.Join(home, ".zshrc"),
			filepath.Join(home, ".profile"),
			filepath.Join(home, ".config", "fish"),
		)
	}
	return out
}
