package tools_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/tool"
)

func TestFetchPlanAndRun(t *testing.T) {
	env, byName := setup(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("no user agent")
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("hello from the web"))
	}))
	defer srv.Close()

	plan, err := byName["fetch"].Plan(context.Background(), env, mustJSON(t, map[string]any{"url": srv.URL}))
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if !plan.Effects.Has(tool.EffectNetwork) || len(plan.Targets) != 1 || plan.Targets[0].Kind != tool.TargetHost {
		t.Fatalf("plan = %+v", plan)
	}
	res, err := run(t, byName["fetch"], env, map[string]any{"url": srv.URL})
	if err != nil || res.IsError {
		t.Fatalf("fetch = %+v, %v", res, err)
	}
	if !strings.Contains(res.Content[0].Text, "hello from the web") {
		t.Fatalf("body = %q", res.Content[0].Text)
	}
}

func TestFetchRejectsNonHTTPSchemes(t *testing.T) {
	env, byName := setup(t)
	if _, err := byName["fetch"].Plan(context.Background(), env, mustJSON(t, map[string]any{"url": "file:///etc/passwd"})); err == nil {
		t.Fatal("file scheme was accepted")
	}
}

func TestFetchRejectsBinaryContent(t *testing.T) {
	env, byName := setup(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte{0, 1, 2})
	}))
	defer srv.Close()
	res, err := run(t, byName["fetch"], env, map[string]any{"url": srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(res.Content[0].Text, "Unsupported content type") {
		t.Fatalf("res = %+v", res)
	}
}

type fakeSkills map[string]string

func (f fakeSkills) LoadSkill(_, name string) (string, bool) {
	body, ok := f[name]
	return body, ok
}

func TestSkillLoadsBody(t *testing.T) {
	env, byName := setup(t)
	env.Skills = fakeSkills{"deploy": "Run make deploy."}
	res, err := run(t, byName["skill"], env, map[string]any{"name": "deploy"})
	if err != nil || res.IsError {
		t.Fatalf("skill = %+v, %v", res, err)
	}
	if !strings.Contains(res.Content[0].Text, "make deploy") {
		t.Fatalf("body = %q", res.Content[0].Text)
	}
	res, err = run(t, byName["skill"], env, map[string]any{"name": "missing"})
	if err != nil || !res.IsError {
		t.Fatalf("missing = %+v, %v", res, err)
	}
}

func TestMemoryWriteReadListAndIndex(t *testing.T) {
	env, byName := setup(t)
	env.MemoryDir = filepath.Join(t.TempDir(), "memory")

	res, err := run(t, byName["memory"], env, map[string]any{
		"action": "write", "name": "build", "content": "# Build notes\nUse make test.\n",
	})
	if err != nil || res.IsError {
		t.Fatalf("write = %+v, %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(env.MemoryDir, "build.md")); err != nil {
		t.Fatalf("note missing: %v", err)
	}
	index, err := os.ReadFile(filepath.Join(env.MemoryDir, "MEMORY.md"))
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	if !strings.Contains(string(index), "build: Build notes") {
		t.Fatalf("index = %q", index)
	}

	res, err = run(t, byName["memory"], env, map[string]any{"action": "read", "name": "build.md"})
	if err != nil || res.IsError || !strings.Contains(res.Content[0].Text, "make test") {
		t.Fatalf("read = %+v, %v", res, err)
	}
	res, err = run(t, byName["memory"], env, map[string]any{"action": "list"})
	if err != nil || res.IsError || !strings.Contains(res.Content[0].Text, "build") {
		t.Fatalf("list = %+v, %v", res, err)
	}
}

func TestMemoryProjectScopeUsesWorkspace(t *testing.T) {
	env, byName := setup(t)
	res, err := run(t, byName["memory"], env, map[string]any{
		"action": "write", "scope": "project", "name": "repo", "content": "project note",
	})
	if err != nil || res.IsError {
		t.Fatalf("write = %+v, %v", res, err)
	}
	path := filepath.Join(env.WorkspaceRoot, ".veylo", "memory", "repo.md")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("project note missing: %v", err)
	}
}

func TestMemoryWritePlanDeclaresExactTracking(t *testing.T) {
	env, byName := setup(t)
	env.MemoryDir = t.TempDir()
	plan, err := byName["memory"].Plan(context.Background(), env, mustJSON(t, map[string]any{
		"action": "write", "name": "a", "content": "x",
	}))
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if plan.Tracking.Level != tool.TrackingExact || len(plan.Tracking.Paths) != 1 {
		t.Fatalf("tracking = %+v", plan.Tracking)
	}
	if !plan.Effects.Has(tool.EffectWrite) {
		t.Fatalf("effects = %s", plan.Effects)
	}
}

func TestMemoryRejectsEscapingNames(t *testing.T) {
	env, byName := setup(t)
	for _, name := range []string{"../secret", "a/b", "", ".."} {
		if _, err := byName["memory"].Plan(context.Background(), env, mustJSON(t, map[string]any{
			"action": "read", "name": name,
		})); err == nil {
			t.Fatalf("name %q was accepted", name)
		}
	}
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

type fakeChild struct {
	spec   tool.ChildSpec
	waited bool
}

func (f *fakeChild) Session() core.SessionID { return core.SessionID("child-1") }

func (f *fakeChild) Wait(context.Context) (tool.Result, error) {
	f.waited = true
	return tool.TextResult("found 3 places, see a.go:10"), nil
}

type fakeSpawner struct {
	got   tool.ChildSpec
	child tool.Child
}

func (f *fakeSpawner) Spawn(_ context.Context, spec tool.ChildSpec) (tool.Child, error) {
	f.got = spec
	if f.child == nil {
		f.child = &fakeChild{spec: spec}
	}
	return f.child, nil
}

func TestTaskSpawnsChildAndReturnsReport(t *testing.T) {
	env, byName := setup(t)
	spawner := &fakeSpawner{}
	env.Spawner = spawner
	res, err := run(t, byName["task"], env, map[string]any{
		"agent": "Explore", "prompt": "find the callers",
	})
	if err != nil || res.IsError {
		t.Fatalf("task = %+v, %v", res, err)
	}
	if !strings.Contains(res.Content[0].Text, "Subagent \"Explore\" report") ||
		!strings.Contains(res.Content[0].Text, "a.go:10") {
		t.Fatalf("text = %q", res.Content[0].Text)
	}
	if spawner.got.Agent != "Explore" || spawner.got.Prompt != "find the callers" || spawner.got.Workspace != env.WorkspaceRoot {
		t.Fatalf("spec = %+v", spawner.got)
	}
}

func TestTaskWithoutSpawnerIsAnErrorResult(t *testing.T) {
	env, byName := setup(t)
	res, err := run(t, byName["task"], env, map[string]any{"agent": "Explore", "prompt": "x"})
	if err != nil || !res.IsError {
		t.Fatalf("res = %+v, %v", res, err)
	}
}

func TestTaskPlanHasNoEffects(t *testing.T) {
	env, byName := setup(t)
	plan, err := byName["task"].Plan(context.Background(), env, mustJSON(t, map[string]any{"agent": "Explore", "prompt": "x"}))
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if plan.Effects != 0 {
		t.Fatalf("effects = %s", plan.Effects)
	}
	if len(plan.Targets) != 1 || plan.Targets[0].Kind != tool.TargetResource {
		t.Fatalf("targets = %+v", plan.Targets)
	}
}

func TestTodoValidatesAndFormats(t *testing.T) {
	env, byName := setup(t)
	res, err := run(t, byName["todo"], env, map[string]any{"todos": []map[string]any{
		{"content": "read the code", "status": "completed"},
		{"content": "write the fix", "status": "in_progress"},
		{"content": "run tests", "status": "pending"},
	}})
	if err != nil || res.IsError {
		t.Fatalf("todo = %+v, %v", res, err)
	}
	text := res.Content[0].Text
	if !strings.Contains(text, "[x] read the code") || !strings.Contains(text, "[~] write the fix") || !strings.Contains(text, "1 of 3") {
		t.Fatalf("text = %q", text)
	}
	if _, err := byName["todo"].Plan(context.Background(), env, mustJSON(t, map[string]any{
		"todos": []map[string]any{{"content": "x", "status": "nope"}},
	})); err == nil {
		t.Fatal("invalid status was accepted")
	}
}

func TestTaskBackgroundDoesNotWait(t *testing.T) {
	env, byName := setup(t)
	spawner := &fakeSpawner{}
	env.Spawner = spawner
	env.Session = core.SessionID("parent-1")
	res, err := run(t, byName["task"], env, map[string]any{
		"agent": "Explore", "prompt": "find the callers", "background": true,
	})
	if err != nil || res.IsError {
		t.Fatalf("task = %+v, %v", res, err)
	}
	if !strings.Contains(res.Content[0].Text, "background") {
		t.Fatalf("text = %q", res.Content[0].Text)
	}
	if !spawner.got.Background || spawner.got.Parent != env.Session {
		t.Fatalf("spec = %+v", spawner.got)
	}
	if child, ok := spawner.child.(*fakeChild); ok && child.waited {
		t.Fatal("background task waited for the child")
	}
}

func TestMemoryAppendSearchAndDelete(t *testing.T) {
	env, byName := setup(t)
	env.MemoryDir = filepath.Join(env.WorkspaceRoot, "mem")
	res, err := run(t, byName["memory"], env, map[string]any{
		"action": "write", "scope": "user", "name": "build", "content": "Use make build for the backend.",
	})
	if err != nil || res.IsError {
		t.Fatalf("write = %+v, %v", res, err)
	}
	res, _ = run(t, byName["memory"], env, map[string]any{
		"action": "append", "scope": "user", "name": "build", "content": "The tests need a database.",
	})
	if res.IsError {
		t.Fatalf("append = %+v", res)
	}
	res, _ = run(t, byName["memory"], env, map[string]any{
		"action": "search", "scope": "user", "query": "database",
	})
	if !strings.Contains(res.Content[0].Text, "build.md") || !strings.Contains(res.Content[0].Text, "database") {
		t.Fatalf("search = %q", res.Content[0].Text)
	}
	res, _ = run(t, byName["memory"], env, map[string]any{
		"action": "delete", "scope": "user", "name": "build",
	})
	if res.IsError {
		t.Fatalf("delete = %+v", res)
	}
	res, _ = run(t, byName["memory"], env, map[string]any{
		"action": "search", "scope": "user", "query": "database",
	})
	if !strings.Contains(res.Content[0].Text, "No user memory matches") {
		t.Fatalf("search after delete = %q", res.Content[0].Text)
	}
}

type fakeSkillCatalog map[string]string

func (f fakeSkillCatalog) LoadSkill(_, name string) (string, bool) {
	body, ok := f[name]
	return body, ok
}

func (f fakeSkillCatalog) SkillNames(string) []string {
	out := make([]string, 0, len(f))
	for name := range f {
		out = append(out, name)
	}
	return out
}

func TestSkillSuggestsAndPassesArguments(t *testing.T) {
	env, byName := setup(t)
	env.Skills = fakeSkillCatalog{"deploy": "Run make deploy."}
	res, _ := run(t, byName["skill"], env, map[string]any{"name": "deply"})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "Did you mean deploy") {
		t.Fatalf("suggestion = %q", res.Content[0].Text)
	}
	res, _ = run(t, byName["skill"], env, map[string]any{"name": "deploy", "arguments": "staging"})
	if res.IsError || !strings.Contains(res.Content[0].Text, "Arguments: staging") {
		t.Fatalf("arguments = %+v", res)
	}
}
