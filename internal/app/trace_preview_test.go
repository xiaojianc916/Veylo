package app

// A visual preview of the 轨迹 panel, for comparing it against
// deepseek-harness's screenshots. It runs only when VEYLO_PREVIEW names a
// directory, so the suite stays headless-only.

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/assets"
	"veylo/internal/agent/core"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/uitest"
)

func TestPreviewTracePanel(t *testing.T) {
	dir := os.Getenv("VEYLO_PREVIEW")
	if dir == "" {
		t.Skip("set VEYLO_PREVIEW=<dir> to write the trajectory preview")
	}
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("theme registry: %v", err)
	}
	mode := theme.ModeDark
	if os.Getenv("VEYLO_PREVIEW_LIGHT") != "" {
		mode = theme.ModeLight
	}
	shown := theme.NewResolver(reg).Resolve(theme.Inputs{Mode: mode})
	theme.Enter(shown)
	defer theme.Exit()

	base := time.Date(2026, 12, 9, 20, 49, 0, 0, time.Local)
	at := func(offset time.Duration) time.Time { return base.Add(offset) }
	shell := func(id, command, result string) []core.SessionEvent {
		call := core.ToolCall{ID: core.CallID(id), Name: "shell", Args: json.RawMessage(`{"command":` + quote(command) + `}`)}
		return []core.SessionEvent{
			traceEvent(t, core.TypeMessageAssistant, at(0), core.MessageData{
				Message: core.Message{Parts: []core.Part{
					{Kind: core.PartReasoning, Text: "The command's output will tell whether the binary is tracked."},
					traceTextPart("Let me inspect the repository before changing anything."),
					{Kind: core.PartToolCall, Call: &call},
				}},
				Trace: &core.MessageTrace{
					StartedAt:     at(0).Add(-5*time.Second - 390*time.Millisecond),
					FirstTokenAt:  at(0).Add(-4*time.Second - 506*time.Millisecond),
					CompletedAt:   at(0),
					Usage:         core.TokenUsage{OutputTokens: 323, ReasoningTokens: 115},
					UsageReported: true,
				},
			}),
			traceEvent(t, core.TypeToolStarted, at(0), core.ToolStartedData{Call: call.ID, Name: "shell"}),
			traceEvent(t, core.TypeToolFinished, at(40*time.Second), core.ToolFinishedData{
				Call: call.ID, Name: "shell", Status: "ok",
				Result: &core.MessageData{Message: core.Message{Parts: []core.Part{traceTextPart(result)}}},
			}),
		}
	}

	events := []core.SessionEvent{
		traceEvent(t, core.TypeSessionCreated, at(0), core.SessionCreatedData{Thread: "4uxyfae7rje3vjinfvutshmqra", Workspace: `D:\Veylo`, Origin: "user"}),
		traceEvent(t, core.TypeTurnStarted, at(time.Second), core.TurnStartedData{Model: "deepseek-v4.1-flash"}),
		traceEvent(t, core.TypeMessageUser, at(2*time.Second), traceMessageData(traceTextPart("根目录里怎么冒出来一个 buildplugins.exe？帮我看看它是从哪来的，然后挪走。"))),
	}
	events = append(events, shell("c1",
		`Get-ChildItem -Path D:\Veylo -Recurse -Force -Filter buildplugins*`,
		`'; $LASTEXITCODE = $null; $_s = 1; try { Invoke-Expression "Get-ChildItem -Path D:\Veylo -Recurse -Force -Filter buildplugins"`,
	)...)
	events = append(events, shell("c2",
		`cd D:\Veylo; Get-ChildItem -Recurse -Force -File -Include .go,.js,.json | Select-String buildplugins.exe`,
		`'; $LASTEXITCODE = $null; $_s = 1; try { Invoke-Expression "cd D:\Veylo; Get-ChildItem -Recurse -Force -File -Include .go,.js,.json"`,
	)...)
	events = append(events, traceEvent(t, core.TypeMessageAssistant, at(80*time.Second), traceMessageData(
		traceTextPart("So buildplugins.exe is a stray binary artifact from running go build ./scripts/buildplugins in root, or from go run (go run doesn't produce exe in root... actually go run does)."),
	)))
	events = append(events, shell("c3",
		`cd D:\Veylo; Write-Output "=== .gitignore ==="; Get-Content .gitignore`,
		`'; $LASTEXITCODE = $null; $_s = 1; try { Invoke-Expression "cd D:\Veylo; Write-Output "=== .gitignore ==="; Get-Content .gitignore"`,
	)...)
	events = append(events, shell("c4",
		`cd D:\Veylo; Write-Output "=== build/ ==="; Get-ChildItem build -Force`,
		`'; $LASTEXITCODE = $null; $_s = 1; try { Invoke-Expression "cd D:\Veylo; Write-Output "=== build/ ==="; Get-ChildItem build -Force"`,
	)...)
	events = append(events, traceEvent(t, core.TypeMessageAssistant, at(160*time.Second), traceMessageData(
		traceTextPart("So buildplugins.exe is gitignored (matched by /*.exe). It's an untracked build artifact at repo root. Let's move it to build/ and confirm the tree is clean."),
	)))
	events = append(events, shell("c5",
		`New-Item -ItemType Directory -Force build/tools | Out-Null; Move-Item -Force buildplugins.exe build/tools/buildplugins.exe`,
		`'; $LASTEXITCODE = $null; $_s = 1; try { Invoke-Expression "New-Item -ItemType Directory -Force build/tools; Move-Item -Force buildplugins.exe build/tools/buildplugins.exe"`,
	)...)
	events = append(events, traceEvent(t, core.TypeMessageAssistant, at(200*time.Second), traceMessageData(
		traceTextPart("Moved. Root is clean. Let me verify and also add a convenience script so this is reproducible."),
	)))
	events = append(events, core.SessionEvent{
		Type: core.TypeTurnEnded, At: at(210 * time.Second),
	})
	events = append(events,
		traceEvent(t, core.TypeTurnStarted, at(220*time.Second), core.TurnStartedData{Model: "deepseek-v4.1-flash"}),
		traceEvent(t, core.TypeMessageUser, at(221*time.Second), traceMessageData(
			traceTextPart("顺便把 README 里的构建步骤也更新一下。"),
		)),
	)
	events = append(events, []core.SessionEvent{
		traceEvent(t, core.TypeMessageReminder, at(222*time.Second), traceMessageData(
			traceTextPart("workspace reminder: keep the README build steps in sync with scripts/buildplugins."),
		)),
		traceEvent(t, core.TypeMessageAssistant, at(225*time.Second), traceMessageData(
			traceTextPart("I'll update the README's build section and point it at the script."),
		)),
	}...)

	a := &App{}
	a.traceQuery = ui.NewSignal("")
	a.traceActual = ui.NewSignal(false)
	a.traceTurns = ui.NewSignal(false)
	a.traceCalls = ui.NewSignal(false)
	a.traceSubs = ui.NewSignal(false)
	a.traceMode = ui.NewSignal("chat")
	a.traceSel = ui.NewSignal(-1)
	a.traceTab = ui.NewSignal(traceTabOverview)
	a.traceThink = ui.NewSignal(true)
	a.traceScroll = ui.NewScrollState()
	led := buildTrace(events)
	detail := os.Getenv("VEYLO_PREVIEW_DETAIL") != ""
	if detail {
		for i, row := range led.rows {
			if row.kind == traceMessage {
				a.traceSel.Set(i)
				break
			}
		}
		switch tab := os.Getenv("VEYLO_PREVIEW_DETAIL_TAB"); tab {
		case traceTabPreview, traceTabRaw:
			a.traceTab.Set(tab)
		}
	}

	width, height := float32(800), float32(880)
	if detail {
		width = 1280
	}
	tt := uitest.New(t, func() {
		ui.Column().Style(
			style.Width(style.Percent(100)), style.Height(style.Percent(100)),
			style.Background(style.RGB(35, 35, 36)),
		).Children(func() {
			ui.Column().Style(style.Width(width), style.Height(height)).Children(func() {
				a.traceSurface(led, 0)
			})
		})
	}, width, height)
	if lang := os.Getenv("VEYLO_PREVIEW_LANG"); lang != "" {
		tt.SetLocale(lang)
	}
	tt.Frame()
	img := tt.Image()
	out := filepath.Join(dir, "trace-panel.png")
	if detail {
		out = filepath.Join(dir, "trace-detail.png")
		if tab := os.Getenv("VEYLO_PREVIEW_DETAIL_TAB"); tab != "" {
			out = filepath.Join(dir, "trace-detail-"+tab+".png")
		}
	}
	file, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s", out)
}

func quote(s string) string {
	data, _ := json.Marshal(s)
	return string(data)
}
