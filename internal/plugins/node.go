package plugins

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Node is one element of a plugin panel's declarative UI tree. The host
// renders it with MyGo Native UI widgets; plugins never draw directly.
type Node struct {
	Type        string  `json:"type"`
	Text        string  `json:"text,omitempty"`
	ID          string  `json:"id,omitempty"`
	Action      string  `json:"action,omitempty"`
	Placeholder string  `json:"placeholder,omitempty"`
	Value       string  `json:"value,omitempty"`
	Language    string  `json:"language,omitempty"`
	Level       int     `json:"level,omitempty"`
	Bold        bool    `json:"bold,omitempty"`
	Muted       bool    `json:"muted,omitempty"`
	Gap         float32 `json:"gap,omitempty"`
	Padding     float32 `json:"padding,omitempty"`
	Align       string  `json:"align,omitempty"`
	Children    []Node  `json:"children,omitempty"`
}

var nodeTypes = map[string]bool{
	"column":         true,
	"row":            true,
	"text":           true,
	"heading":        true,
	"muted":          true,
	"button":         true,
	"primary_button": true,
	"input":          true,
	"code":           true,
	"divider":        true,
	"spacer":         true,
	"badge":          true,
	"progress":       true,
}

const (
	maxNodeDepth = 24
	maxNodes     = 800
	maxTextLen   = 20_000
)

// decodeNode converts an exported JavaScript value into a validated Node.
func decodeNode(v any) (Node, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return Node{}, fmt.Errorf("panel returned a value that is not JSON: %w", err)
	}
	if len(raw) > 1<<20 {
		return Node{}, fmt.Errorf("panel tree is larger than 1 MB")
	}
	var n Node
	if err := json.Unmarshal(raw, &n); err != nil {
		return Node{}, fmt.Errorf("panel tree: %w", err)
	}
	count := 0
	if err := validateNode(&n, 0, &count); err != nil {
		return Node{}, err
	}
	return n, nil
}

func validateNode(n *Node, depth int, count *int) error {
	if depth > maxNodeDepth {
		return fmt.Errorf("panel tree is deeper than %d levels", maxNodeDepth)
	}
	*count++
	if *count > maxNodes {
		return fmt.Errorf("panel tree has more than %d nodes", maxNodes)
	}
	n.Type = strings.ToLower(strings.TrimSpace(n.Type))
	if !nodeTypes[n.Type] {
		return fmt.Errorf("unknown panel node type %q", n.Type)
	}
	if len(n.Text) > maxTextLen {
		return fmt.Errorf("panel text is longer than %d characters", maxTextLen)
	}
	n.ID = cleanRef(n.ID)
	n.Action = cleanRef(n.Action)
	n.Language = cleanRef(n.Language)
	if n.Gap < 0 {
		n.Gap = 0
	}
	if n.Gap > 64 {
		n.Gap = 64
	}
	if n.Padding < 0 {
		n.Padding = 0
	}
	if n.Padding > 64 {
		n.Padding = 64
	}
	switch strings.ToLower(n.Align) {
	case "start", "center", "end":
		n.Align = strings.ToLower(n.Align)
	default:
		n.Align = ""
	}
	if len(n.Children) > 200 {
		return fmt.Errorf("a panel node has more than 200 children")
	}
	for i := range n.Children {
		if err := validateNode(&n.Children[i], depth+1, count); err != nil {
			return err
		}
	}
	return nil
}

func cleanRef(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 128 {
		s = s[:128]
	}
	return s
}

// InputKey is the stable key the host uses for one input's value.
func InputKey(pluginID, panelID, nodeID string) string {
	return pluginID + "/" + panelID + "/" + nodeID
}

// FormatVersion is the panel schema version plugins may check.
const FormatVersion = 1
