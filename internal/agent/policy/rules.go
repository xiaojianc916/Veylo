package policy

import (
	"fmt"
	"path/filepath"
	"strings"

	"poietica/internal/agent/tool"
	"poietica/internal/kit/errs"
)

// RulePattern is a parsed rule:
//
//	shell(git status)            exact argv
//	shell(git log *)             argv prefix
//	edit(src/**)                 path glob
//	fetch(domain:*.github.com)   host pattern
//	mcp__github__*               tool name only
type RulePattern struct {
	Text          string
	ToolPattern   string
	TargetPattern string
}

// ParseRule parses a rule's text.
func ParseRule(text string) (RulePattern, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return RulePattern{}, errs.Newf(errs.ErrInvalid, "empty rule")
	}
	open := strings.IndexByte(text, '(')
	if open < 0 {
		if !validToolPattern(text) {
			return RulePattern{}, errs.Newf(errs.ErrInvalid, "rule %q: invalid tool pattern", text)
		}
		return RulePattern{Text: text, ToolPattern: text}, nil
	}
	if !strings.HasSuffix(text, ")") {
		return RulePattern{}, errs.Newf(errs.ErrInvalid, "rule %q: missing )", text)
	}
	toolPart := strings.TrimSpace(text[:open])
	pattern := strings.TrimSpace(text[open+1 : len(text)-1])
	if !validToolPattern(toolPart) {
		return RulePattern{}, errs.Newf(errs.ErrInvalid, "rule %q: invalid tool pattern", text)
	}
	return RulePattern{Text: text, ToolPattern: toolPart, TargetPattern: pattern}, nil
}

// validToolPattern allows the characters tool names use plus the glob star.
func validToolPattern(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '_' || c == '-' || c == '.' || c == '*' || c == '/':
		default:
			return false
		}
	}
	return true
}

// MatchesTarget reports whether the rule's target pattern matches t. root is
// the workspace root used to relativize absolute paths.
func (p RulePattern) MatchesTarget(t tool.Target, root string) bool {
	if p.TargetPattern == "" {
		return true
	}
	switch {
	case strings.HasPrefix(p.TargetPattern, "domain:"):
		host := strings.TrimPrefix(p.TargetPattern, "domain:")
		return t.Kind == tool.TargetHost && globEqual(host, t.Value)
	case t.Kind == tool.TargetCommand:
		return commandMatches(p.TargetPattern, t.Argv)
	case t.Kind == tool.TargetPath:
		rel := t.Value
		if filepath.IsAbs(rel) && root != "" {
			if r, err := filepath.Rel(root, rel); err == nil {
				rel = r
			}
		}
		return pathMatch(p.TargetPattern, rel)
	default:
		return globEqual(p.TargetPattern, t.Value)
	}
}

// commandMatches compares a pattern's argv tokens with the command's.
func commandMatches(pattern string, argv []string) bool {
	pat := strings.Fields(pattern)
	if len(pat) == 0 {
		return len(argv) == 0
	}
	for i, token := range pat {
		if token == "*" {
			return true
		}
		if i >= len(argv) {
			return false
		}
		if strings.ContainsAny(token, "*?") {
			if !globEqual(token, argv[i]) {
				return false
			}
			continue
		}
		if token != argv[i] {
			return false
		}
	}
	return len(pat) == len(argv)
}

// pathMatch matches a path glob. ** matches any number of directories and *
// matches within one segment.
func pathMatch(pattern, path string) bool {
	pattern = strings.ReplaceAll(pattern, "\\", "/")
	path = strings.ReplaceAll(path, "\\", "/")
	pattern = strings.TrimPrefix(pattern, "./")
	path = strings.TrimPrefix(path, "./")
	return matchSegments(strings.Split(pattern, "/"), strings.Split(path, "/"))
}

func matchSegments(pat, path []string) bool {
	if len(pat) == 0 {
		return len(path) == 0
	}
	if pat[0] == "**" {
		if matchSegments(pat[1:], path) {
			return true
		}
		return len(path) > 0 && matchSegments(pat, path[1:])
	}
	if len(path) == 0 {
		return false
	}
	if !globEqual(pat[0], path[0]) {
		return false
	}
	return matchSegments(pat[1:], path[1:])
}

// globEqual matches * and ? against a whole string.
func globEqual(pattern, value string) bool {
	prev := make([]bool, len(value)+1)
	prev[0] = true
	for i := 0; i < len(pattern); i++ {
		cur := make([]bool, len(value)+1)
		switch pattern[i] {
		case '*':
			cur[0] = prev[0]
			for j := 1; j <= len(value); j++ {
				cur[j] = prev[j] || cur[j-1]
			}
		case '?':
			for j := 1; j <= len(value); j++ {
				cur[j] = prev[j-1]
			}
		default:
			for j := 1; j <= len(value); j++ {
				cur[j] = prev[j-1] && pattern[i] == value[j-1]
			}
		}
		prev = cur
	}
	return prev[len(value)]
}

// String renders the pattern.
func (p RulePattern) String() string {
	if p.TargetPattern == "" {
		return p.ToolPattern
	}
	return fmt.Sprintf("%s(%s)", p.ToolPattern, p.TargetPattern)
}
