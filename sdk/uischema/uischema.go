// Package uischema is the declarative UI tree a plugin returns for a panel and
// for a tool's rich result.
//
// The tree is data, never code: the host validates it, stores it as an
// immutable snapshot and renders it on the UI thread. A plugin cannot reach the
// host's widgets, state or event loop through it. Node IDs are stable for the
// life of a panel, which is what lets the host keep form values and route an
// action back to the node that produced it.
package uischema

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Limits are the host's hard caps. A tree beyond them is truncated, never
// trusted as-is.
const (
	MaxNodes    = 2000
	MaxDepth    = 32
	MaxText     = 64 << 10
	MaxChildren = 512
)

// Type is a node kind. The set is closed: a plugin cannot invent a widget.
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

// types is the closed set, used by validation.
var types = map[Type]bool{
	Text: true, Markdown: true, Stack: true, Row: true, Card: true,
	Divider: true, Spacer: true, Button: true, Input: true, Textarea: true,
	Select: true, Checkbox: true, Table: true, List: true, Badge: true,
	Progress: true, Image: true,
}

// Node is one element of the tree. Only the fields the node's Type uses are
// meaningful; the rest stay empty. The JSON shape is the ABI, so field names
// are stable.
type Node struct {
	Type Type `json:"type"`

	// ID is required for interactive nodes (button, input, textarea, select,
	// checkbox) and for list rows that carry an action. It is the key the host
	// keeps form values under and echoes back in an Action.
	ID string `json:"id,omitempty"`

	// Text is the body of text, markdown, button, badge and link nodes.
	Text string `json:"text,omitempty"`
	// Label is the caption of a form control or the column header prefix.
	Label string `json:"label,omitempty"`
	// Hint is secondary copy under a control.
	Hint string `json:"hint,omitempty"`
	// Placeholder is the empty-state copy of an input.
	Placeholder string `json:"placeholder,omitempty"`

	// Value is the initial value of a form control. Form values the user edits
	// live in the host, keyed by ID; this field is only the fallback.
	Value   string   `json:"value,omitempty"`
	Checked bool     `json:"checked,omitempty"`
	Options []Option `json:"options,omitempty"`
	// Rows is the content of a table; the first row is the header.
	Rows [][]string `json:"rows,omitempty"`
	// Fraction is 0..1 for a progress node.
	Fraction float64 `json:"fraction,omitempty"`
	// Level tints a badge or a text block: "info", "success", "warning" or
	// "danger".
	Level string `json:"level,omitempty"`
	// Source is an https image URL or a data: URL for an image node.
	Source string `json:"source,omitempty"`

	// Children are laid out by stack, row, card and list.
	Children []Node `json:"children,omitempty"`

	// Action makes a button, a list row or a link invoke the plugin. A button
	// without an action is disabled.
	Action *Action `json:"action,omitempty"`
	// OnChange calls the plugin when an input, textarea, select or checkbox
	// changes. Without it, typing only updates the host-held form value.
	OnChange bool `json:"on_change,omitempty"`
}

// Option is one choice of a select.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Action is what the host sends back when the user activates a node. The
// plugin receives the node ID and the current form values; Payload is the
// plugin's own opaque data, echoed unchanged.
type Action struct {
	// Kind is "click" for buttons, "submit" for forms and "row" for list rows.
	Kind    string          `json:"kind,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// interactive reports whether a node type carries user input.
func interactive(t Type) bool {
	switch t {
	case Button, Input, Textarea, Select, Checkbox:
		return true
	}
	return false
}

// Validate walks the tree and reports the first structural problem. It also
// returns a truncated copy that always satisfies the limits, so the host can
// show something instead of nothing: over-long text is cut, excess children
// and nodes are dropped, and a too-deep subtree becomes a notice.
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

// clamp cuts s at n bytes on a rune boundary and marks the cut.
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

// Walk visits every node in document order. The host uses it to collect
// form defaults and the set of valid action targets.
func Walk(n Node, fn func(Node)) {
	fn(n)
	for _, c := range n.Children {
		Walk(c, fn)
	}
}
