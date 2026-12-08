package shellparse_test

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"veylo/internal/agent/policy/shellparse"
)

// TestPowerShellHelper exercises the real resident parser once, then reuses it
// for every shape. It skips when PowerShell is not installed; that is exactly
// the fallback path's situation.
func TestPowerShellHelper(t *testing.T) {
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		if _, legacy := exec.LookPath("powershell"); legacy != nil {
			t.Skip("no PowerShell installed")
		}
	}
	helper := shellparse.NewPowerShellHelper()
	defer helper.Close()
	ctx := context.Background()

	start := time.Now()
	tree, err := helper.ParsePowerShell(ctx, `Get-ChildItem -Recurse | Where-Object { $_.Name -like '*.go' }`)
	if err != nil {
		t.Fatalf("first parse: %v", err)
	}
	t.Logf("first parse, including start-up: %s", time.Since(start).Round(time.Millisecond))
	if len(tree.Commands) != 2 {
		t.Fatalf("commands = %+v", tree.Commands)
	}
	if tree.Commands[0].Argv[0] != "Get-ChildItem" || tree.Commands[1].Argv[0] != "Where-Object" {
		t.Fatalf("argv = %+v", tree.Commands)
	}
	if tree.Commands[0].Dynamic || tree.Commands[1].Dynamic {
		t.Fatalf("pipeline marked dynamic: %+v", tree.Commands)
	}

	reused := time.Now()
	if _, err := helper.ParsePowerShell(ctx, `Get-Content README.md | Select-Object -First 10`); err != nil {
		t.Fatalf("reused parse: %v", err)
	}
	reusedFor := time.Since(reused)
	t.Logf("reused parse: %s", reusedFor.Round(time.Millisecond))
	if reusedFor > 200*time.Millisecond {
		t.Fatalf("reused parse took %s, over the reuse guard", reusedFor)
	}

	tree, err = helper.ParsePowerShell(ctx, `Get-Content x > out.txt`)
	if err != nil {
		t.Fatalf("redirection parse: %v", err)
	}
	if len(tree.Commands) != 1 || len(tree.Commands[0].Writes) != 1 || tree.Commands[0].Writes[0] != "out.txt" {
		t.Fatalf("redirection = %+v", tree.Commands)
	}

	// Anything the AST cannot resolve is Dynamic.
	for _, script := range []string{
		`& $cmd x`,
		`Get-Content $path`,
		`. .\env.ps1`,
		`Invoke-Expression 'Remove-Item x'`,
		`Write-Output "$(Get-Date)"`,
	} {
		tree, err := helper.ParsePowerShell(ctx, script)
		if err != nil {
			t.Fatalf("%q: %v", script, err)
		}
		if len(tree.Commands) == 0 || !tree.Commands[0].Dynamic {
			t.Fatalf("%q not dynamic: %+v", script, tree.Commands)
		}
	}

	// Common shapes classify as the approval card should explain them. `&&`
	// needs pwsh 7; without it the parser returns errors and the analyzer
	// falls back, which the next test covers.
	if pwsh != "" {
		cases := []struct {
			script   string
			dynamic  bool
			readOnly bool
			writes   int
		}{
			{`gci -Recurse`, false, true, 0},
			{`gci | ? { $_.Length -gt 0 }`, false, true, 0},
			{`Get-ChildItem | Remove-Item x`, false, false, 0},
			{`Get-ChildItem && Remove-Item x`, false, false, 0},
			{`Get-Content x > out.txt`, false, true, 1},
			{`Get-Content $p`, true, false, 0},
		}
		for _, tc := range cases {
			result := shellparse.AnalyzeContext(ctx, shellparse.PowerShell, tc.script, helper)
			allRead := len(result.Commands) > 0
			for _, cmd := range result.Commands {
				if !cmd.ReadOnly {
					allRead = false
				}
			}
			if result.Dynamic != tc.dynamic || allRead != tc.readOnly || len(result.Writes) != tc.writes {
				t.Fatalf("%q: dynamic=%v readOnly=%v writes=%v; commands=%+v reasons=%v",
					tc.script, result.Dynamic, allRead, result.Writes, result.Commands, result.Reasons)
			}
		}
	}
}

// TestAnalyzeContextFallsBack checks that a missing or failing parser uses the
// conservative tokenizer, and that a tree from the parser is classified with
// the same read-only rules.
func TestAnalyzeContextFallsBack(t *testing.T) {
	failing := failingParser{}
	fellBack := shellparse.AnalyzeContext(context.Background(), shellparse.PowerShell,
		`Remove-Item x & Get-ChildItem`, failing)
	if !fellBack.Dynamic {
		t.Fatalf("fallback did not mark the script dynamic: %+v", fellBack)
	}
	if fellBack.Commands[0].ReadOnly {
		t.Fatalf("fallback marked a write read-only: %+v", fellBack.Commands[0])
	}

	fixed := fixedParser{tree: shellparse.PowerShellTree{Commands: []shellparse.PowerShellCommand{
		{Argv: []string{"gci", "-Recurse"}},
		{Argv: []string{"Remove-Item", "x"}},
	}}}
	result := shellparse.AnalyzeContext(context.Background(), shellparse.PowerShell, `gci -Recurse; Remove-Item x`, fixed)
	if len(result.Commands) != 2 {
		t.Fatalf("commands = %+v", result.Commands)
	}
	if !result.Commands[0].ReadOnly || result.Commands[0].Argv[0] != "Get-ChildItem" {
		t.Fatalf("alias/read-only = %+v", result.Commands[0])
	}
	if result.Commands[1].ReadOnly {
		t.Fatalf("write read-only = %+v", result.Commands[1])
	}
	if result.Dynamic {
		t.Fatalf("literal commands marked dynamic: %+v", result.Reasons)
	}
}

// TestPowerShellSyntaxErrorFallsBack checks a script PowerShell cannot parse
// (5.1 has no &&) degrades instead of guessing.
func TestPowerShellSyntaxErrorFallsBack(t *testing.T) {
	if _, err := exec.LookPath("pwsh"); err != nil {
		t.Skip("pwsh 7 is required to parse &&")
	}
	helper := shellparse.NewPowerShellHelper()
	defer helper.Close()
	tree, err := helper.ParsePowerShell(context.Background(), `Get-ChildItem && Remove-Item x`)
	if err == nil && len(tree.Errors) == 0 {
		return // pwsh 7 parsed it; the classification test covers this shape
	}
	result := shellparse.AnalyzeContext(context.Background(), shellparse.PowerShell,
		`Get-ChildItem && Remove-Item x`, helper)
	if !result.Dynamic || !strings.Contains(strings.Join(result.Reasons, ";"), "&") {
		t.Fatalf("syntax-error fallback = %+v", result)
	}
}

type failingParser struct{}

func (failingParser) ParsePowerShell(context.Context, string) (shellparse.PowerShellTree, error) {
	return shellparse.PowerShellTree{}, errors.New("no helper")
}

type fixedParser struct{ tree shellparse.PowerShellTree }

func (f fixedParser) ParsePowerShell(context.Context, string) (shellparse.PowerShellTree, error) {
	return f.tree, nil
}
