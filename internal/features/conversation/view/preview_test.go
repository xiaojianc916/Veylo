package view_test

import (
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"veylo/assets"
	"veylo/internal/agent/core"
	"veylo/internal/agent/session"
	"veylo/internal/features/conversation/view"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/uitest"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestPreviewTimeline writes a PNG of the conversation for visual review, as
// the ZCode parity work compares the timeline against screenshots. It runs
// only when VEYLO_PREVIEW names a directory, so the suite stays headless-only.
func TestPreviewTimeline(t *testing.T) {
	dir := os.Getenv("VEYLO_PREVIEW")
	if dir == "" {
		t.Skip("set VEYLO_PREVIEW=<dir> to write the timeline preview")
	}
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("theme registry: %v", err)
	}
	mode := theme.ModeDark
	if os.Getenv("VEYLO_PREVIEW_LIGHT") != "" {
		mode = theme.ModeLight
	}
	theme.Enter(theme.NewResolver(reg).Resolve(theme.Inputs{Mode: mode}))

	call := func(name, args string) *core.ToolCall {
		return &core.ToolCall{ID: core.NewCallID(), Name: name, Args: json.RawMessage(args)}
	}
	shell := func(command string, result string, failed bool) (*core.ToolCall, *core.ToolResult) {
		c := call("shell", `{"command":`+jsonQuote(command)+`}`)
		r := &core.ToolResult{CallID: c.ID, Content: []core.Part{{Kind: core.PartText, Text: result}}}
		r.IsError = failed
		return c, r
	}
	start := time.Now().Add(-95 * time.Second)
	msg := func(role core.Role, id string, at time.Time, parts ...core.Part) core.Message {
		return core.Message{ID: id, Role: role, CreatedAt: at, Parts: parts}
	}
	text := func(s string) core.Part { return core.Part{Kind: core.PartText, Text: s} }
	reason := func(s string) core.Part { return core.Part{Kind: core.PartReasoning, Text: s} }
	callPart := func(c *core.ToolCall) core.Part { return core.Part{Kind: core.PartToolCall, Call: c} }
	resPart := func(r *core.ToolResult) core.Part { return core.Part{Kind: core.PartToolResult, Result: r} }

	c1, r1 := shell("Get-ChildItem -Force | Select-Object Mode,Name; Write-Output '---'",
		"d---- .git\nd---- cmd\n-a--- go.mod", false)
	c2, r2 := shell("Get-ChildItem -Recurse -File -Force | Where-Object { $_.FullName -notmatch '\\\\(node_modules|\\.git)\\\\' } | Group-Object Ext",
		"Count Name\n---- ----\n 812 .go\n 214 .ts", false)
	c3, r3 := shell("$excl = '\\\\(node_modules|\\.git)\\\\'", "cannot parse", true)
	c4, r4 := shell("git ls-files | Measure-Object -Line", "1204", false)
	readCall := call("read", `{"file_path":"D:/Veylo/internal/agent/core/parts.go"}`)
	readResult := &core.ToolResult{CallID: readCall.ID, Content: []core.Part{{Kind: core.PartText, Text: "package core"}}}
	writeCall := call("write", `{"file_path":"D:/Veylo/docs/notes.md"}`)
	writeResult := &core.ToolResult{CallID: writeCall.ID, Content: []core.Part{{Kind: core.PartText, Text: "ok"}}}

	m := view.NewModel()
	m.Title.Set("算算一个有多少核心代码")
	m.Mode.Set("auto")
	m.ModelName.Set("deepseek-v4.1-flash")
	m.ModelBand.Set("Max")
	msgs := []core.Message{
		msg(core.RoleUser, "u1", start, text("算算一个有多少核心代码")),
		msg(core.RoleAssistant, "a1", start.Add(2*time.Second),
			reason("用户想知道项目里有多少核心代码。先看目录结构，再看文件类型分布，最后数一下被 git 跟踪的行数。"),
			callPart(c1), resPart(r1),
			reason("先确认顶层目录；接着递归统计扩展名，注意排除 node_modules 与 .git。"),
			callPart(c2), resPart(r2),
			reason("PowerShell 的转义写错了，换一个写法。"),
			callPart(c3), resPart(r3),
			callPart(c4), resPart(r4),
			callPart(readCall), resPart(readResult),
			callPart(writeCall), resPart(writeResult),
		),
	}
	m.Projection.Set(session.Projection{
		Messages:   msgs,
		ToolStatus: map[core.CallID]string{c3.ID: "error"},
	})
	m.Busy.Set(true)
	m.Live.Set(&session.LiveState{
		Reasoning: "接下来把前一步的脚本再展开一次，统计每个目录的代码行数，最后汇总。",
	})
	tt := uitest.New(t, func() {
		theme.Enter(theme.NewResolver(reg).Resolve(theme.Inputs{Mode: mode}))
		defer theme.Exit()
		tk := theme.T()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(tk.Color.Bg.Canvas)).Children(func() {
			m.Conversation()
		})
	}, 1200, 900)
	tt.Frame()
	tt.Frame()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("preview dir: %v", err)
	}
	write := func(name string) {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("preview file: %v", err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatalf("encode: %v", err)
		}
		_ = f.Close()
	}
	write("timeline-running.png")
	for i, at := range []time.Duration{2500 * time.Millisecond, 4300 * time.Millisecond, 600 * time.Millisecond} {
		tt.Advance(at)
		tt.Frame()
		write(fmt.Sprintf("timeline-orb-%d.png", i))
	}
	tt.Advance(3 * time.Second)
	tt.Frame()
	if err := tt.Hover("正在思考"); err == nil {
		tt.Frame()
		tt.Frame()
		write("timeline-running-hover.png")
	}

	// A finished turn: the process folds behind its work-status line and the
	// answer stays out.
	m.Busy.Set(false)
	m.Live.Set(nil)
	msgs = append(msgs, msg(core.RoleAssistant, "a2", start.Add(40*time.Second),
		text("统计规则：只算被 git 跟踪的 .go 文件，空行与纯注释不算。"+
			"\n\n"+
			"总览：核心代码约 1204 行，其中 internal 742 行、cmd 462 行。"+
			"\n\n"+
			"结论：conversation 与 agent 两个子包占了大半，要我单独统计某个子包吗？"),
	))
	m.Projection.Set(session.Projection{
		Messages:   msgs,
		ToolStatus: map[core.CallID]string{c3.ID: "error"},
	})
	tt.Frame()
	tt.Frame()
	write("timeline-done.png")

	// The folded process opened again.
	label := ""
	for _, text := range tt.Texts() {
		if strings.Contains(text, "已工作") {
			label = text
		}
	}
	if label == "" {
		t.Fatalf("no work-status line in %q", tt.Texts())
	}
	if err := tt.Click(label); err != nil {
		t.Fatalf("click work status: %v", err)
	}
	tt.Frame()
	tt.Frame()
	write("timeline-open.png")

	// The summary group opened: its rows with the group's left rule.
	groupLabel := ""
	for _, text := range tt.Texts() {
		if strings.Contains(text, "命令") {
			groupLabel = text
		}
	}
	if groupLabel == "" {
		t.Fatalf("no summary group in %q", tt.Texts())
	}
	if err := tt.Click(groupLabel); err != nil {
		t.Fatalf("click group: %v", err)
	}
	tt.Frame()
	tt.Frame()
	write("timeline-group.png")

	// One shell row's detail card.
	if err := tt.Click("已执行"); err != nil {
		t.Fatalf("click shell row: %v", err)
	}
	tt.Frame()
	tt.Frame()
	write("timeline-detail.png")

	// The pointer over a summary row reveals its arrow.
	if err := tt.Hover(groupLabel); err != nil {
		t.Fatalf("hover group: %v", err)
	}
	tt.Frame()
	tt.Frame()
	write("timeline-hover.png")

	// A second turn shows the 56 DIP top gap between turns.
	msgs = append(msgs,
		msg(core.RoleUser, "u2", start.Add(60*time.Second), text("那 internal 呢？")),
		msg(core.RoleAssistant, "a3", start.Add(63*time.Second), text("internal 742 行，cmd 462 行。")),
	)
	m.Projection.Set(session.Projection{
		Messages:   msgs,
		ToolStatus: map[core.CallID]string{c3.ID: "error"},
	})
	tt.Frame()
	tt.Frame()
	write("timeline-turns.png")
	if err := tt.Hover("跳到第 2 个问题"); err == nil {
		tt.Advance(250 * time.Millisecond)
		tt.Frame()
		write("timeline-rail-hover.png")
	}

	// The conversation's second view: the segmented switch in the title bar and
	// the trajectory body above the floating composer. The stub stands in for
	// the app's ledger, whose own preview lives beside this file. A new host is
	// made for each mode because the preview closure is only rebuilt when the
	// app asks for a frame, which this Model cannot do on its own.
	m.ShowTrace = true
	m.OnViewMode = func(string) {}
	m.TraceView = func(bottomPad float32) ui.Element {
		tk := theme.T()
		body := ui.Column().Style(
			style.Width(style.Fill), style.Height(style.Fill), style.Padding(24),
			style.Background(tk.Color.Bg.Canvas),
		)
		body.Children(func() {
			ui.Text("轨迹视图").Style(style.FontSize(16), style.TextColor(tk.Color.Fg.Default))
			ui.Text(fmt.Sprintf("bottom pad %.0f", bottomPad)).Style(
				style.FontSize(12), style.TextColor(tk.Color.Fg.Subtle),
			)
		})
		return body
	}
	for _, modeName := range []string{"trace", "chat"} {
		m.ViewMode.Set(modeName)
		host := uitest.New(t, func() {
			theme.Enter(theme.NewResolver(reg).Resolve(theme.Inputs{Mode: mode}))
			defer theme.Exit()
			tk := theme.T()
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(tk.Color.Bg.Canvas)).Children(func() {
				m.Conversation()
			})
		}, 1200, 900)
		host.Frame()
		host.Frame()
		f, err := os.Create(filepath.Join(dir, "view-switch-"+modeName+".png"))
		if err != nil {
			t.Fatalf("preview file: %v", err)
		}
		if err := png.Encode(f, host.Image()); err != nil {
			t.Fatalf("encode: %v", err)
		}
		_ = f.Close()
	}
}

// jsonQuote writes s as a JSON string value, for the fixture's tool arguments.
func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
