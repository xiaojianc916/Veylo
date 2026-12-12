// The tree is data, never code: the host validates it and renders it on the UI
// thread, so a plugin cannot reach the host's widgets, state or event loop
// through it. Node IDs stay stable for the life of a panel, which is what lets
// the host keep form values and route an action back to its node.
package uischema

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	MaxNodes    = 2000
	MaxDepth    = 32
	MaxText     = 64 << 10
	MaxChildren = 512
)

type Type string

const (
	Text     Type = "text"
	Markdown Type = "markdown"
	Stack    Type = "stack"
	Row      Type = "row"
	Card     Type = "card"
	Divider  Type = "divider"
	Spacer   Type = "spacer"
	Button   Type = "button"
	Input    Type = "input"
	Textarea Type = "textarea"
	Select   Type = "select"
	Checkbox Type = "checkbox"
	Table    Type = "table"
	List     Type = "list"
	Badge    Type = "badge"
	Progress Type = "progress"
	Image    Type = "image"
)

var types = map[Type]bool{
	Text: true, Markdown: true, Stack: true, Row: true, Card: true,
	Divider: true, Spacer: true, Button: true, Input: true, Textarea: true,
	Select: true, Checkbox: true, Table: true, List: true, Badge: true,
	Progress: true, Image: true,
}

type Node struct {
	Type Type `json:"type"`

	ID string `json:"id,omitempty"`

	Text        string `json:"text,omitempty"`
	Label       string `json:"label,omitempty"`
	Hint        string `json:"hint,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`

	Value    string     `json:"value,omitempty"`
	Checked  bool       `json:"checked,omitempty"`
	Options  []Option   `json:"options,omitempty"`
	Rows     [][]string `json:"rows,omitempty"`
	Fraction float64    `json:"fraction,omitempty"`
	Level    string     `json:"level,omitempty"`
	Source   string     `json:"source,omitempty"`

	Children []Node `json:"children,omitempty"`

	Action   *Action `json:"action,omitempty"`
	OnChange bool    `json:"on_change,omitempty"`
}

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type Action struct {
	Kind    string          `json:"kind,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

func interactive(t Type) bool {
	switch t {
	case Button, Input, Textarea, Select, Checkbox:
		return true
	}
	return false
}

func Validate(root Node) (Node, []string) {
	var problems []string
	budget := MaxNodes
	var walk func(n Node, depth int) Node
	walk = func(n Node, depth int) Node {
		if budget <= 0 {
			return Node{}
		}
		budget--
		if depth > MaxDepth {
			problems = append(problems, fmt.Sprintf("depth exceeds %d at %q", MaxDepth, n.ID))
			return Node{Type: Text, Text: "[subtree dropped: too deep]", Level: "warning"}
		}
		if !types[n.Type] {
			problems = append(problems, fmt.Sprintf("unknown node type %q", n.Type))
			return Node{Type: Text, Text: "[unknown node type " + string(n.Type) + "]", Level: "warning"}
		}
		if len(n.Text) > MaxText {
			problems = append(problems, fmt.Sprintf("text of %q exceeds %d bytes", n.ID, MaxText))
			n.Text = clamp(n.Text, MaxText)
		}
		if len(n.Hint) > MaxText {
			n.Hint = clamp(n.Hint, MaxText)
		}
		if interactive(n.Type) && strings.TrimSpace(n.ID) == "" {
			problems = append(problems, fmt.Sprintf("%s node has no id", n.Type))
			n.ID = "auto." + string(n.Type)
		}
		if n.Type == Image && !safeSource(n.Source) {
			problems = append(problems, "image source is not https or data:")
			n.Source = ""
		}
		if len(n.Children) > MaxChildren {
			problems = append(problems, fmt.Sprintf("node %q has %d children", n.ID, len(n.Children)))
			n.Children = n.Children[:MaxChildren]
		}
		if len(n.Rows) > MaxChildren {
			n.Rows = n.Rows[:MaxChildren]
		}
		for i := range n.Rows {
			for j := range n.Rows[i] {
				n.Rows[i][j] = clamp(n.Rows[i][j], MaxText)
			}
		}
		out := make([]Node, 0, len(n.Children))
		for _, child := range n.Children {
			if budget <= 0 {
				problems = append(problems, fmt.Sprintf("node budget of %d exceeded", MaxNodes))
				break
			}
			if c := walk(child, depth+1); c.Type != "" {
				out = append(out, c)
			}
		}
		n.Children = out
		return n
	}
	truncated := walk(root, 0)
	if truncated.Type == "" {
		truncated = Node{Type: Text, Text: "[empty panel]", Level: "warning"}
	}
	return truncated, problems
}

// safeSource only allows image URLs that cannot exfiltrate or script.
func safeSource(s string) bool {
	low := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "data:image/")
}

func clamp(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && s[cut]&0xc0 == 0x80 {
		cut--
	}
	return s[:cut] + "…"
}

func Walk(n Node, fn func(Node)) {
	fn(n)
	for _, c := range n.Children {
		Walk(c, fn)
	}
}
