package uischema

import (
	"strings"
	"testing"
)

func TestValidateKeepsGoodTree(t *testing.T) {
	root := Node{Type: Stack, Children: []Node{
		{Type: Text, Text: "hello"},
		{Type: Button, ID: "refresh", Text: "Refresh", Action: &Action{Kind: "click"}},
	}}
	out, problems := Validate(root)
	if len(problems) != 0 {
		t.Fatalf("problems = %v", problems)
	}
	if len(out.Children) != 2 || out.Children[1].ID != "refresh" {
		t.Fatalf("tree changed: %+v", out)
	}
}

func TestValidateRejectsUnknownTypeAndFixesIt(t *testing.T) {
	out, problems := Validate(Node{Type: "iframe"})
	if len(problems) != 1 || !strings.Contains(problems[0], "unknown node type") {
		t.Fatalf("problems = %v", problems)
	}
	if out.Type != Text || out.Level != "warning" {
		t.Fatalf("out = %+v", out)
	}
}

func TestValidateClampsTextAndIds(t *testing.T) {
	long := strings.Repeat("a", MaxText+10)
	out, problems := Validate(Node{Type: Stack, Children: []Node{
		{Type: Markdown, Text: long},
		{Type: Input},
	}})
	if len(problems) != 2 {
		t.Fatalf("problems = %v", problems)
	}
	if len(out.Children[0].Text) > MaxText+4 {
		t.Fatalf("text not clamped: %d", len(out.Children[0].Text))
	}
	if out.Children[1].ID == "" {
		t.Fatal("interactive node needs a generated id")
	}
}

func TestValidateCapsNodes(t *testing.T) {
	children := make([]Node, MaxChildren+1)
	for i := range children {
		children[i] = Node{Type: Text, Text: "x"}
	}
	_, problems := Validate(Node{Type: Stack, Children: children})
	if len(problems) == 0 {
		t.Fatal("expected a child-count problem")
	}
}

func TestValidateImageSource(t *testing.T) {
	out, problems := Validate(Node{Type: Image, Source: "javascript:alert(1)"})
	if len(problems) != 1 || out.Source != "" {
		t.Fatalf("out = %+v problems = %v", out, problems)
	}
	if _, problems := Validate(Node{Type: Image, Source: "https://example.com/a.png"}); len(problems) != 0 {
		t.Fatalf("https rejected: %v", problems)
	}
}

func TestWalkVisitsEveryNode(t *testing.T) {
	root := Node{Type: Row, Children: []Node{
		{Type: Text, Text: "a"}, {Type: Card, Children: []Node{{Type: Badge, Text: "b"}}},
	}}
	var seen []Type
	Walk(root, func(n Node) { seen = append(seen, n.Type) })
	if len(seen) != 4 {
		t.Fatalf("seen = %v", seen)
	}
}
