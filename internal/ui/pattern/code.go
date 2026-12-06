package pattern

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/egoist/mygo/ui/markdown"
	"poietica/internal/locales"

	"poietica/internal/ui/comp"
	"poietica/internal/ui/theme"
	"poietica/internal/ui/token"
)

// MarkdownProps configures MarkdownView.
type MarkdownProps struct {
	Source string
	// Streaming uses the incremental parser for the last, still growing block.
	Streaming bool
	// OnLink handles clicks on links.
	OnLink func(url string)
}

// MarkdownView renders Markdown with the theme's syntax and prose tokens.
func MarkdownView(c *ui.Context, p MarkdownProps) ui.Element {
	t := theme.T(c)
	opts := markdownOptions(t, p.OnLink)
	if p.Streaming {
		return markdown.Stream(c, p.Source, opts)
	}
	return markdown.View(c, p.Source, opts)
}

// markdownOptions maps tokens onto mygo's Markdown theme, so prose, code and
// tables match the rest of the interface under every appearance and text
// scale.
func markdownOptions(t *token.Set, onLink func(string)) *markdown.Options {
	th := &markdown.Theme{
		FontSize:       t.Text.Prose.Size,
		LineHeight:     t.Text.Prose.LineHeight,
		CodeFont:       t.Fonts.Code,
		CodeLineHeight: 1.5,
		Text:           t.Color.Fg.Default,
		Muted:          t.Color.Fg.Muted,
		Link:           t.Color.Fg.Link,
		Strong:         t.Color.Fg.Default,
		StrongWeight:   600,
		LinkWeight:     500,
		Code:           t.Syntax.Foreground,
		CodeBackground: t.Syntax.InlineBackground,
		CodeSize:       0.875,
		InlineCodeSize: 0.9,
		BlockSpacing:   0.7,
		ItemSpacing:    0.25,
		ListIndent:     1.6,
		Headings: [6]markdown.HeadingStyle{
			{Size: 1.5, Weight: 600, Top: 1.2, Bottom: 0.6},
			{Size: 1.3, Weight: 600, Top: 1.1, Bottom: 0.5},
			{Size: 1.15, Weight: 600, Top: 1.0, Bottom: 0.5},
			{Size: 1, Weight: 600, Top: 0.9, Bottom: 0.4},
			{Size: 1, Weight: 600, Top: 0.9, Bottom: 0.4},
			{Size: 1, Weight: 600, Top: 0.9, Bottom: 0.4},
		},
		QuoteBar:            t.Color.Border.Default,
		QuoteText:           t.Color.Fg.Muted,
		QuoteBarWidth:       3,
		Rule:                t.Color.Border.Subtle,
		CodeBlockBackground: t.Syntax.Background,
		CodeBlockBorder:     t.Color.Border.Subtle,
		CodeBlockRadius:     t.Radius.Control,
		CodeBlockPadding:    0.85,
		TableBorder:         t.Color.Border.Default,
		TableHeader:         t.Color.Bg.Sunken,
		Mark:                t.Color.Selection,
		Checkbox:            t.Color.Accent.Solid,
	}
	return &markdown.Options{Theme: th, OnLink: onLink}
}

// CodeBlockProps configures CodeBlock.
type CodeBlockProps struct {
	Code     string
	Language string
	// ShowLineNumbers draws a gutter.
	ShowLineNumbers bool
	// CollapseAfter hides lines beyond this count; zero means no limit.
	CollapseAfter int
	// Expanded is the caller-owned collapse state. Nil disables collapsing.
	Expanded *bool
}

// CodeBlock shows source code with the syntax token colors.
func CodeBlock(c *ui.Context, p CodeBlockProps) ui.Element {
	t := theme.T(c)
	lines := strings.Split(strings.TrimRight(p.Code, "\n"), "\n")
	limit := len(lines)
	collapsed := false
	if p.CollapseAfter > 0 && p.Expanded != nil && !*p.Expanded && len(lines) > p.CollapseAfter {
		limit = p.CollapseAfter
		collapsed = true
	}
	block := ui.Column(c).Radius(t.Radius.Control).Background(t.Syntax.Background).
		Border(t.Border.Default, t.Color.Border.Subtle).Clip()
	block.Children(func() {
		header := ui.Row(c).Padding(t.Space.Px6, t.Space.Px12).Gap(t.Space.Px8).
			AlignItems(ui.Center)
		_ = header
		if p.Language != "" {
			comp.Text(c, comp.TextProps{Text: p.Language, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
		}
		ui.Column(c).Padding(t.Space.Px8, t.Space.Px12).Gap(t.Space.Px0)
		for i := 0; i < limit; i++ {
			row := ui.Row(c).Gap(t.Space.Px12).AlignItems(ui.Start)
			if p.ShowLineNumbers {
				gutter := t.Syntax
				_ = gutter
				comp.Text(c, comp.TextProps{
					Text:  itoa(i + 1),
					Style: t.Text.Code,
					Color: t.Color.Fg.Disabled,
				}).Width(t.Space.Px24)
			}
			comp.Text(c, comp.TextProps{
				Text:       replaceTabs(lines[i]),
				Style:      t.Text.Code,
				Color:      t.Syntax.Foreground,
				Selectable: true,
			})
			_ = row
		}
		if collapsed {
			btn := comp.Button(c, comp.ButtonProps{Label: locales.DsShowAllLines(len(lines)), Variant: comp.Ghost, Size: comp.SizeSM})
			if btn.Clicked() && p.Expanded != nil {
				*p.Expanded = true
			}
		}
	})
	return block
}

// DiffLineKind is the role of a unified diff line.
type DiffLineKind uint8

const (
	DiffContext DiffLineKind = iota
	DiffAdd
	DiffDel
	DiffHunk
)

// DiffLine is one parsed line of a diff.
type DiffLine struct {
	Kind    DiffLineKind
	OldLine int
	NewLine int
	Text    string
}

// ParseUnifiedDiff parses a unified diff into renderable lines. It is
// deliberately simple: the conversation feature uses it for tool output, and
// the full-file view uses mygo's editors.
func ParseUnifiedDiff(diff string) []DiffLine {
	var out []DiffLine
	oldN, newN := 0, 0
	for _, raw := range strings.Split(strings.TrimRight(diff, "\n"), "\n") {
		switch {
		case strings.HasPrefix(raw, "@@"):
			out = append(out, DiffLine{Kind: DiffHunk, Text: raw})
			oldN, newN = parseHunkStart(raw)
		case strings.HasPrefix(raw, "+++") || strings.HasPrefix(raw, "---"):
			out = append(out, DiffLine{Kind: DiffHunk, Text: raw})
		case strings.HasPrefix(raw, "+"):
			out = append(out, DiffLine{Kind: DiffAdd, NewLine: newN, Text: raw[1:]})
			newN++
		case strings.HasPrefix(raw, "-"):
			out = append(out, DiffLine{Kind: DiffDel, OldLine: oldN, Text: raw[1:]})
			oldN++
		default:
			out = append(out, DiffLine{Kind: DiffContext, OldLine: oldN, NewLine: newN, Text: strings.TrimPrefix(raw, " ")})
			oldN++
			newN++
		}
	}
	return out
}

// parseHunkStart reads the old and new start lines from "@@ -a,b +c,d @@".
func parseHunkStart(line string) (int, int) {
	rest := strings.TrimSpace(strings.TrimPrefix(line, "@@"))
	oldN, newN := 1, 1
	for _, field := range strings.Fields(rest) {
		switch {
		case strings.HasPrefix(field, "-"):
			oldN = atoi(strings.TrimPrefix(field, "-"))
		case strings.HasPrefix(field, "+"):
			newN = atoi(strings.TrimPrefix(field, "+"))
		}
	}
	return oldN, newN
}

// DiffViewProps configures DiffView.
type DiffViewProps struct {
	Diff string
	// ShowLineNumbers draws the old and new line numbers.
	ShowLineNumbers bool
}

// DiffView renders a unified diff with the diff tokens.
func DiffView(c *ui.Context, p DiffViewProps) ui.Element {
	t := theme.T(c)
	lines := ParseUnifiedDiff(p.Diff)
	view := ui.Column(c).Radius(t.Radius.Control).Background(t.Syntax.Background).
		Border(t.Border.Default, t.Color.Border.Subtle).Clip()
	view.Children(func() {
		for _, line := range lines {
			bg := ui.Color{}
			fg := t.Color.Fg.Muted
			switch line.Kind {
			case DiffAdd:
				bg, fg = t.Diff.AddBg, t.Diff.AddFg
			case DiffDel:
				bg, fg = t.Diff.DelBg, t.Diff.DelFg
			case DiffHunk:
				bg, fg = t.Color.Bg.Sunken, t.Color.Fg.Subtle
			}
			row := ui.Row(c).Padding(0, t.Space.Px8).Gap(t.Space.Px12).
				AlignItems(ui.Start).Background(bg)
			_ = row
			if p.ShowLineNumbers {
				oldText, newText := "", ""
				if line.OldLine > 0 {
					oldText = itoa(line.OldLine)
				}
				if line.NewLine > 0 {
					newText = itoa(line.NewLine)
				}
				comp.Text(c, comp.TextProps{Text: oldText, Style: t.Text.Code, Color: t.Diff.Gutter}).Width(t.Space.Px24)
				comp.Text(c, comp.TextProps{Text: newText, Style: t.Text.Code, Color: t.Diff.Gutter}).Width(t.Space.Px24)
			}
			marker := " "
			switch line.Kind {
			case DiffAdd:
				marker = "+"
			case DiffDel:
				marker = "-"
			}
			comp.Text(c, comp.TextProps{Text: marker + replaceTabs(line.Text), Style: t.Text.Code, Color: fg, Selectable: true})
		}
	})
	return view
}

// TerminalProps configures TerminalView.
type TerminalProps struct {
	Output string
	// Wrap wraps long lines instead of scrolling horizontally.
	Wrap bool
}

// TerminalView renders command output, translating ANSI SGR colors into the
// terminal tokens. Other escape sequences are stripped.
func TerminalView(c *ui.Context, p TerminalProps) ui.Element {
	t := theme.T(c)
	lines := strings.Split(strings.TrimRight(p.Output, "\n"), "\n")
	view := ui.Column(c).Padding(t.Space.Px8, t.Space.Px12).Gap(t.Space.Px0).
		Radius(t.Radius.Control).Background(t.Terminal.Background).Clip()
	view.Children(func() {
		for _, line := range lines {
			segments := parseANSI(line, t)
			row := ui.Row(c).Gap(t.Space.Px0)
			if p.Wrap {
				row = row.Wrap()
			}
			for _, seg := range segments {
				if seg.Text == "" {
					continue
				}
				e := comp.Text(c, comp.TextProps{Text: replaceTabs(seg.Text), Style: t.Text.Code, Color: seg.Color})
				if seg.Bold {
					e = e.FontWeight(600)
				}
			}
		}
	})
	return view
}

// ansiSegment is a run of text with one color.
type ansiSegment struct {
	Text  string
	Color ui.Color
	Bold  bool
}

// parseANSI splits a line on SGR sequences and maps the colors to the
// terminal tokens. Sequences it does not understand are skipped.
func parseANSI(line string, t *token.Set) []ansiSegment {
	var out []ansiSegment
	cur := ansiSegment{Color: t.Terminal.Foreground}
	flush := func(text string) {
		if text == "" {
			return
		}
		seg := cur
		seg.Text = text
		out = append(out, seg)
	}
	start := 0
	for i := 0; i < len(line); {
		if line[i] == 0x1b && i+1 < len(line) && line[i+1] == '[' {
			flush(line[start:i])
			end := i + 2
			for end < len(line) && !(line[end] >= '@' && line[end] <= '~') {
				end++
			}
			if end < len(line) {
				if line[end] == 'm' {
					applySGR(&cur, line[i+2:end], t)
				}
				end++
			}
			i = end
			start = i
			continue
		}
		i++
	}
	flush(line[start:])
	if len(out) == 0 {
		out = append(out, ansiSegment{Text: "", Color: t.Terminal.Foreground})
	}
	return out
}

// applySGR applies one SGR parameter list to seg.
func applySGR(seg *ansiSegment, params string, t *token.Set) {
	if params == "" {
		*seg = ansiSegment{Color: t.Terminal.Foreground}
		return
	}
	fields := strings.Split(params, ";")
	for i := 0; i < len(fields); i++ {
		code := atoi(fields[i])
		switch {
		case code == 0:
			*seg = ansiSegment{Color: t.Terminal.Foreground}
		case code == 1:
			seg.Bold = true
		case code == 22:
			seg.Bold = false
		case code >= 30 && code <= 37:
			seg.Color = ansiColor(t, code-30)
		case code == 39:
			seg.Color = t.Terminal.Foreground
		case code >= 90 && code <= 97:
			seg.Color = ansiColor(t, code-90+8)
		case code == 38 && i+2 < len(fields) && fields[i+1] == "5":
			seg.Color = ansi256(t, atoi(fields[i+2]))
			i += 2
		case code == 38 && i+4 < len(fields) && fields[i+1] == "2":
			seg.Color = ui.RGB(uint8(atoi(fields[i+2])), uint8(atoi(fields[i+3])), uint8(atoi(fields[i+4])))
			i += 4
		}
	}
}

// ansiColor maps the first sixteen ANSI colors.
func ansiColor(t *token.Set, i int) ui.Color {
	colors := [16]ui.Color{
		t.Terminal.Black, t.Terminal.Red, t.Terminal.Green, t.Terminal.Yellow,
		t.Terminal.Blue, t.Terminal.Magenta, t.Terminal.Cyan, t.Terminal.White,
		t.Terminal.BrightBlack, t.Terminal.BrightRed, t.Terminal.BrightGreen, t.Terminal.BrightYellow,
		t.Terminal.BrightBlue, t.Terminal.BrightMagenta, t.Terminal.BrightCyan, t.Terminal.BrightWhite,
	}
	if i < 0 || i >= len(colors) {
		return t.Terminal.Foreground
	}
	return colors[i]
}

// ansi256 approximates the 256-color palette: the first sixteen map exactly,
// the rest to grays or the nearest token hue.
func ansi256(t *token.Set, n int) ui.Color {
	if n < 16 {
		return ansiColor(t, n)
	}
	if n < 232 {
		n -= 16
		r := n / 36
		g := (n / 6) % 6
		b := n % 6
		level := func(v int) uint8 { return uint8(55 + v*40) }
		return ui.RGB(level(r), level(g), level(b))
	}
	g := uint8(8 + (n-232)*10)
	return ui.RGB(g, g, g)
}

func itoa(n int) string { return strconv.Itoa(n) }

// replaceTabs expands tabs for display; a tab in terminal output would
// otherwise collapse the row's alignment.
func replaceTabs(s string) string { return strings.ReplaceAll(s, "	", "    ") }

func atoi(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}
