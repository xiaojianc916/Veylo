package pattern

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/egoist/mygo/ui/markdown"
	"veylo/internal/locales"

	"veylo/internal/ui/comp"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/token"
)

type MarkdownProps struct {
	Source string
	// Live, when set, is the source of a reply still being written. The view
	// follows it and parses only what was appended, and its reveal runs on
	// instead of restarting each frame; Source is then ignored.
	Live func() string
	// Done reports whether the reply is complete. The view is built with
	// markdown.Stream either way: 1.0 keeps one Stream for the whole reply and
	// lets Done finish it, instead of switching to View and dropping the reveal.
	Done   func() bool
	OnLink func(url string)
	// Size overrides the prose size in DIPs; zero keeps the interface body
	// size. The trajectory inspector uses 13, as the harness's preview does.
	Size float32
	// Quiet inks the prose and its inline code in the secondary color, for a
	// preview inside an inspector rather than a message the user is reading.
	Quiet bool
}

func MarkdownView(p MarkdownProps) ui.Element {
	t := theme.T()
	size := t.Text.Body.Size
	if p.Size > 0 {
		size = p.Size
	}
	opts := markdownOptions(t, p.OnLink, size, p.Quiet)
	done := p.Done
	if done == nil {
		done = func() bool { return true }
	}
	if p.Live != nil {
		return markdown.Stream(p.Live, done, opts).Element
	}
	return markdown.Stream(p.Source, done, opts).Element
}

// markdownOptions maps tokens onto mygo's Markdown theme, so prose, code and
// tables match the rest of the interface. The reading scale follows ZCode:
// 14 DIP at the inherited 1.5 line height, with 18/16/14 DIP headings.
func markdownOptions(t *token.Set, onLink func(string), size float32, quiet bool) *markdown.Options {
	text, strong, code := t.Color.Fg.Default, t.Color.Fg.Default, t.Syntax.Foreground
	if quiet {
		text, strong, code = t.Color.Fg.Muted, t.Color.Fg.Muted, t.Color.Fg.Muted
	}
	th := &markdown.Theme{
		FontSize: size,
		// ZCode's prose inherits the interface's 1.5 line height: 21 DIP at
		// the 14 DIP reading size.
		LineHeight:     1.5,
		CodeFont:       t.Fonts.Code,
		CodeLineHeight: 1.5,
		Text:           text,
		Muted:          t.Color.Fg.Muted,
		Link:           t.Color.Fg.Link,
		Strong:         strong,
		StrongWeight:   600,
		LinkWeight:     500,
		Code:           code,
		CodeBackground: t.Syntax.InlineBackground,
		CodeSize:       0.875,
		InlineCodeSize: 0.9,
		BlockSpacing:   0.9,
		ItemSpacing:    0.3,
		ListIndent:     1.6,
		Headings: [6]markdown.HeadingStyle{
			{Size: 1.2857, Weight: 600, Top: 1.7, Bottom: 1.1},
			{Size: 1.1429, Weight: 600, Top: 1.7, Bottom: 1.1},
			{Size: 1, Weight: 600, Top: 1.7, Bottom: 1.1},
			{Size: 1, Weight: 600, Top: 1.7, Bottom: 1.1},
			{Size: 1, Weight: 500, Top: 1.7, Bottom: 1.1},
			{Size: 1, Weight: 400, Top: 1.7, Bottom: 1.1},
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

type CodeBlockProps struct {
	Code            string
	Language        string
	ShowLineNumbers bool
	// CollapseAfter hides lines beyond this count; zero means no limit.
	CollapseAfter int
	// Expanded is the caller-owned collapse state. Nil disables collapsing.
	Expanded *ui.Signal[bool]
}

func CodeBlock(p CodeBlockProps) ui.Element {
	t := theme.T()
	lines := strings.Split(strings.TrimRight(p.Code, "\n"), "\n")
	block := ui.Column().Style(style.Radius(t.Radius.Control), style.Background(t.Syntax.Background), style.BorderWidth(t.Border.Hairline), style.BorderColor(t.Color.Border.Subtle), style.Overflow(style.Clip))
	block.Children(func() {
		header := ui.Row().Style(style.Padding(t.Space.Px6, t.Space.Px12), style.Gap(t.Space.Px8), style.Align(style.Center))
		_ = header
		if p.Language != "" {
			comp.Text(comp.TextProps{Text: p.Language, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
		}
		ui.Dynamic(func() {
			limit := len(lines)
			collapsed := false
			if p.CollapseAfter > 0 && p.Expanded != nil && !p.Expanded.Get() && len(lines) > p.CollapseAfter {
				limit = p.CollapseAfter
				collapsed = true
			}
			body := ui.Column().Style(style.Padding(t.Space.Px8, t.Space.Px12), style.Gap(t.Space.Px0))
			body.Children(func() {
				for i := 0; i < limit; i++ {
					row := ui.Row().Style(style.Gap(t.Space.Px12), style.Align(style.Start))
					_ = row
					if p.ShowLineNumbers {
						comp.Text(comp.TextProps{
							Text:  itoa(i + 1),
							Style: t.Text.Code,
							Color: t.Color.Fg.Disabled,
						}).Style(style.Width(t.Space.Px24))
					}
					comp.Text(comp.TextProps{
						Text:       replaceTabs(lines[i]),
						Style:      t.Text.Code,
						Color:      t.Syntax.Foreground,
						Selectable: true,
					})
				}
				if collapsed && p.Expanded != nil {
					expanded := p.Expanded
					comp.Button(comp.ButtonProps{Label: locales.DsShowAllLines(len(lines)), Variant: comp.Ghost, Size: comp.SizeSM}).
						OnClick(func() { expanded.Set(true) })
				}
			})
		})
	})
	return block
}

type DiffLineKind uint8

const (
	DiffContext DiffLineKind = iota
	DiffAdd
	DiffDel
	DiffHunk
)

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

type DiffViewProps struct {
	Diff string
	// ShowLineNumbers draws the old and new line numbers.
	ShowLineNumbers bool
}

func DiffView(p DiffViewProps) ui.Element {
	t := theme.T()
	lines := ParseUnifiedDiff(p.Diff)
	segments := diffSegments(lines)
	view := ui.Column().Style(style.Radius(t.Radius.Control), style.Background(t.Syntax.Background), style.BorderWidth(t.Border.Hairline), style.BorderColor(t.Color.Border.Subtle), style.Overflow(style.Clip))
	view.Children(func() {
		for i, line := range lines {
			bg := style.Color{}
			fg := t.Color.Fg.Muted
			switch line.Kind {
			case DiffAdd:
				bg, fg = t.Diff.AddBg, t.Diff.AddFg
			case DiffDel:
				bg, fg = t.Diff.DelBg, t.Diff.DelFg
			case DiffHunk:
				bg, fg = t.Color.Bg.Sunken, t.Color.Fg.Subtle
			}
			row := ui.Row().Style(style.Padding(0, t.Space.Px8), style.Gap(t.Space.Px12), style.Align(style.Start), style.Background(bg))
			row.Children(func() {
				if p.ShowLineNumbers {
					oldText, newText := "", ""
					if line.OldLine > 0 {
						oldText = itoa(line.OldLine)
					}
					if line.NewLine > 0 {
						newText = itoa(line.NewLine)
					}
					comp.Text(comp.TextProps{Text: oldText, Style: t.Text.Code, Color: t.Diff.Gutter}).Style(style.Width(t.Space.Px24))
					comp.Text(comp.TextProps{Text: newText, Style: t.Text.Code, Color: t.Diff.Gutter}).Style(style.Width(t.Space.Px24))
				}
				marker := " "
				switch line.Kind {
				case DiffAdd:
					marker = "+"
				case DiffDel:
					marker = "-"
				}
				if segs := segments[i]; len(segs) > 0 {
					ui.Row().Style(style.Gap(t.Space.Px0)).Children(func() {
						for idx, seg := range segs {
							text := seg.text
							if idx == 0 {
								text = marker + text
							}
							e := comp.Text(comp.TextProps{
								Text: replaceTabs(text), Style: t.Text.Code, Color: fg, Selectable: true,
							})
							if seg.changed {
								word := t.Diff.AddWord
								if line.Kind == DiffDel {
									word = t.Diff.DelWord
								}
								e.Style(style.Background(word))
							}
						}
					})
					return
				}
				comp.Text(comp.TextProps{Text: marker + replaceTabs(line.Text), Style: t.Text.Code, Color: fg, Selectable: true})
			})
		}
	})
	return view
}

// diffSegment is a run of one line's text, marked when it changed within the
// paired old/new lines.
type diffSegment struct {
	text    string
	changed bool
}

// diffSegments pairs the deletion and addition lines of each hunk and marks the
// words that differ. Unpaired lines are shown whole.
func diffSegments(lines []DiffLine) map[int][]diffSegment {
	out := map[int][]diffSegment{}
	for i := 0; i < len(lines); {
		if lines[i].Kind != DiffDel {
			i++
			continue
		}
		delStart := i
		for i < len(lines) && lines[i].Kind == DiffDel {
			i++
		}
		addStart := i
		for i < len(lines) && lines[i].Kind == DiffAdd {
			i++
		}
		pairs := minInt(i-addStart, addStart-delStart)
		for p := 0; p < pairs; p++ {
			oldSegs, newSegs := wordDiff(lines[delStart+p].Text, lines[addStart+p].Text)
			out[delStart+p] = oldSegs
			out[addStart+p] = newSegs
		}
	}
	return out
}

// wordDiff is a word-level LCS; only inside a hunk, and only for paired lines.
func wordDiff(oldLine, newLine string) (oldSegs, newSegs []diffSegment) {
	oldWords := splitWords(oldLine)
	newWords := splitWords(newLine)
	if len(oldWords) > 400 || len(newWords) > 400 {
		return nil, nil
	}
	n, m := len(oldWords), len(newWords)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if oldWords[i] == newWords[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	i, j := 0, 0
	for i < n && j < m {
		if oldWords[i] == newWords[j] {
			oldSegs = append(oldSegs, diffSegment{text: oldWords[i]})
			newSegs = append(newSegs, diffSegment{text: newWords[j]})
			i++
			j++
			continue
		}
		if dp[i+1][j] >= dp[i][j+1] {
			oldSegs = append(oldSegs, diffSegment{text: oldWords[i], changed: true})
			i++
		} else {
			newSegs = append(newSegs, diffSegment{text: newWords[j], changed: true})
			j++
		}
	}
	for ; i < n; i++ {
		oldSegs = append(oldSegs, diffSegment{text: oldWords[i], changed: true})
	}
	for ; j < m; j++ {
		newSegs = append(newSegs, diffSegment{text: newWords[j], changed: true})
	}
	return mergeSegments(oldSegs), mergeSegments(newSegs)
}

// splitWords keeps whitespace as tokens so reassembling the line is lossless.
func splitWords(line string) []string {
	var out []string
	start := 0
	space := false
	for i := 0; i < len(line); i++ {
		isSpace := line[i] == ' ' || line[i] == '	'
		if i == 0 {
			space = isSpace
			continue
		}
		if isSpace != space {
			out = append(out, line[start:i])
			start = i
			space = isSpace
		}
	}
	if start < len(line) {
		out = append(out, line[start:])
	}
	return out
}

func mergeSegments(segs []diffSegment) []diffSegment {
	var out []diffSegment
	for _, seg := range segs {
		if len(out) > 0 && out[len(out)-1].changed == seg.changed {
			out[len(out)-1].text += seg.text
			continue
		}
		out = append(out, seg)
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

type TerminalProps struct {
	Output string
	// Wrap wraps long lines instead of scrolling horizontally.
	Wrap bool
}

// TerminalView renders command output, translating ANSI SGR colors into the
// terminal tokens. Other escape sequences are stripped.
func TerminalView(p TerminalProps) ui.Element {
	t := theme.T()
	lines := strings.Split(strings.TrimRight(p.Output, "\n"), "\n")
	view := ui.Column().Style(style.Padding(t.Space.Px8, t.Space.Px12), style.Gap(t.Space.Px0), style.Radius(t.Radius.Control), style.Background(t.Terminal.Background), style.Overflow(style.Clip))
	view.Children(func() {
		for _, line := range lines {
			segments := parseANSI(line, t)
			row := ui.Row().Style(style.Gap(t.Space.Px0))
			if p.Wrap {
				row = row.Style(style.Wrap(true))
			}
			row.Children(func() {
				for _, seg := range segments {
					if seg.Text == "" {
						continue
					}
					attrs := []style.Attr{}
					if seg.Bold {
						attrs = append(attrs, style.FontWeight(600))
					}
					comp.Text(comp.TextProps{Text: replaceTabs(seg.Text), Style: t.Text.Code, Color: seg.Color}).
						Style(attrs...)
				}
			})
		}
	})
	return view
}

type ansiSegment struct {
	Text  string
	Color style.Color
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
			seg.Color = style.RGB(uint8(atoi(fields[i+2])), uint8(atoi(fields[i+3])), uint8(atoi(fields[i+4])))
			i += 4
		}
	}
}

func ansiColor(t *token.Set, i int) style.Color {
	colors := [16]style.Color{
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
func ansi256(t *token.Set, n int) style.Color {
	if n < 16 {
		return ansiColor(t, n)
	}
	if n < 232 {
		n -= 16
		r := n / 36
		g := (n / 6) % 6
		b := n % 6
		level := func(v int) uint8 { return uint8(55 + v*40) }
		return style.RGB(level(r), level(g), level(b))
	}
	g := uint8(8 + (n-232)*10)
	return style.RGB(g, g, g)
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
