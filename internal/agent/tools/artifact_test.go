package tools_test

import (
	"strings"
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/spill"
	"veylo/internal/agent/tool"
)

// TestReadAndGrepStoredArtifact covers the shipped contract: an oversized result
// is stored and handed out as local://N, and read/grep page through it by that
// reference instead of a filesystem path.
func TestReadAndGrepStoredArtifact(t *testing.T) {
	env, byName := setup(t)
	spiller := spill.New(t.TempDir())
	env.Session = core.SessionID("s_1")
	env.Artifacts = spiller

	content := "alpha\n" + strings.Repeat("noise line\n", 4000) + "omega\n"
	spilled, ok := spiller.Write(env.Session, "shell", content)
	if !ok {
		t.Fatal("spill failed")
	}
	if !strings.HasPrefix(spilled.Ref, core.ArtifactScheme) {
		t.Fatalf("ref = %q", spilled.Ref)
	}

	res, err := run(t, byName["read"], env, map[string]any{"file_path": spilled.Ref})
	if err != nil || res.IsError {
		t.Fatalf("read %s: %v %+v", spilled.Ref, err, res)
	}
	if got := artifactText(res); !strings.Contains(got, "1\talpha") {
		t.Fatalf("read did not start at the first line: %.120q", got)
	}

	res, err = run(t, byName["grep"], env, map[string]any{
		"pattern": "omega", "path": spilled.Ref, "output_mode": "content",
	})
	if err != nil || res.IsError {
		t.Fatalf("grep %s: %v %+v", spilled.Ref, err, res)
	}
	if got := artifactText(res); !strings.Contains(got, "omega") {
		t.Fatalf("grep did not find the tail: %.120q", got)
	}
}

// TestArtifactRefsAreSessionScoped makes sure a reference from another session,
// and an edit aimed at stored output, both fail instead of touching the data
// directory.
func TestArtifactRefsAreSessionScoped(t *testing.T) {
	env, byName := setup(t)
	spiller := spill.New(t.TempDir())
	env.Session = core.SessionID("s_1")
	env.Artifacts = spiller
	spilled, ok := spiller.Write(env.Session, "shell", strings.Repeat("row\n", 5000))
	if !ok {
		t.Fatal("spill failed")
	}

	other := env
	other.Session = core.SessionID("s_2")
	if _, err := run(t, byName["read"], other, map[string]any{"file_path": spilled.Ref}); err == nil {
		t.Fatalf("another session resolved %s", spilled.Ref)
	}

	if _, err := run(t, byName["edit"], env, map[string]any{
		"path": spilled.Ref, "old_string": "row", "new_string": "rows",
	}); err == nil {
		t.Fatal("edit accepted a stored artifact")
	}
}

func artifactText(res tool.Result) string {
	var b strings.Builder
	for _, part := range res.Content {
		if part.Kind == core.PartText {
			b.WriteString(part.Text)
		}
	}
	return b.String()
}
