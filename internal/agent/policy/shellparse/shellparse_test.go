package shellparse_test

import (
	"testing"

	"poietica/internal/agent/policy/shellparse"
	"poietica/internal/agent/tool"
)

func TestSimpleReadOnlyCommand(t *testing.T) {
	r := shellparse.Analyze(shellparse.POSIX, "git status")
	if r.Dynamic {
		t.Fatalf("unexpected dynamic: %v", r.Reasons)
	}
	if len(r.Commands) != 1 || !r.Commands[0].ReadOnly {
		t.Fatalf("commands = %+v", r.Commands)
	}
}

func TestChainedCommandsAreAllChecked(t *testing.T) {
	r := shellparse.Analyze(shellparse.POSIX, "git status && rm -rf build")
	if r.Dynamic {
		t.Fatalf("unexpected dynamic: %v", r.Reasons)
	}
	if len(r.Commands) != 2 {
		t.Fatalf("commands = %+v", r.Commands)
	}
	if !r.Commands[0].ReadOnly {
		t.Errorf("git status not read-only: %+v", r.Commands[0])
	}
	if r.Commands[1].ReadOnly {
		t.Errorf("rm marked read-only: %+v", r.Commands[1])
	}
}

func TestPipeline(t *testing.T) {
	r := shellparse.Analyze(shellparse.POSIX, "grep x f | wc -l")
	if len(r.Commands) != 2 {
		t.Fatalf("commands = %+v", r.Commands)
	}
	for _, c := range r.Commands {
		if !c.ReadOnly {
			t.Errorf("%v not read-only", c.Argv)
		}
	}
}

func TestDynamicForms(t *testing.T) {
	cases := map[string]string{
		"variable command": "$CMD --version",
		"eval":             "eval ls",
		"source":           "source script.sh",
		"dash c literal":   `bash -c "$CMD"`,
		"heredoc":          "bash <<EOF\nrm -rf x\nEOF",
		"relative path":    "./git status",
		"xargs":            "echo x | xargs rm",
		"git -c":           "git -c core.pager=less status",
		"sensitive env":    "LD_PRELOAD=/x ls",
	}
	for name, script := range cases {
		r := shellparse.Analyze(shellparse.POSIX, script)
		if !r.Dynamic {
			t.Errorf("%s: %q not dynamic (commands %+v)", name, script, r.Commands)
		}
	}
}

func TestDashCLiteralIsRecursed(t *testing.T) {
	r := shellparse.Analyze(shellparse.POSIX, `bash -c 'git status'`)
	if r.Dynamic {
		t.Fatalf("unexpected dynamic: %v", r.Reasons)
	}
	if len(r.Commands) != 1 || r.Commands[0].Argv[0] != "git" || r.Commands[0].Argv[1] != "status" {
		t.Fatalf("commands = %+v", r.Commands)
	}
	if !r.Commands[0].ReadOnly {
		t.Fatal("inner git status not read-only")
	}
}

func TestRedirectionIsAWrite(t *testing.T) {
	r := shellparse.Analyze(shellparse.POSIX, "echo hi > out.txt")
	found := false
	for _, w := range r.Writes {
		if w == "out.txt" {
			found = true
		}
	}
	if !found {
		t.Fatalf("writes = %v", r.Writes)
	}
	for _, target := range r.Targets {
		if target.Kind == tool.TargetPath && target.Value == "out.txt" {
			return
		}
	}
	t.Fatalf("no path target in %+v", r.Targets)
}

func TestSubstitutionMakesScriptDynamic(t *testing.T) {
	r := shellparse.Analyze(shellparse.POSIX, "echo $(rm -rf x)")
	if !r.Dynamic {
		t.Fatal("command substitution not dynamic")
	}
}

func TestParseErrorIsDynamic(t *testing.T) {
	r := shellparse.Analyze(shellparse.POSIX, "if then")
	if !r.Dynamic || len(r.Reasons) == 0 {
		t.Fatalf("unparsable script = %+v", r)
	}
}

func TestPowerShellConservative(t *testing.T) {
	r := shellparse.Analyze(shellparse.PowerShell, "Get-ChildItem .")
	if r.Dynamic {
		t.Fatalf("plain Get-ChildItem dynamic: %v", r.Reasons)
	}
	if len(r.Commands) != 1 || !r.Commands[0].ReadOnly {
		t.Fatalf("commands = %+v", r.Commands)
	}
	r = shellparse.Analyze(shellparse.PowerShell, "Invoke-Expression $x")
	if !r.Dynamic {
		t.Fatal("Invoke-Expression not dynamic")
	}
}

func TestPowerShellAliasNormalization(t *testing.T) {
	r := shellparse.Analyze(shellparse.PowerShell, "ls .")
	if len(r.Commands) != 1 || r.Commands[0].Argv[0] != "Get-ChildItem" {
		t.Fatalf("alias = %+v", r.Commands)
	}
}

func TestCmdMetacharActorIsDynamic(t *testing.T) {
	r := shellparse.Analyze(shellparse.Cmd, "dir & del x")
	if !r.Dynamic {
		t.Fatal("cmd metacharacter not dynamic")
	}
}
