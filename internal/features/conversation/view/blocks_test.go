package view

import "testing"

func TestSplitMarkdownBlocks(t *testing.T) {
	text := "First paragraph.\nStill first.\n\nSecond paragraph.\n\n```go\npackage main\nfunc main() {}\n```\n\nAfter."
	blocks := splitMarkdownBlocks(text)
	if len(blocks) != 4 {
		t.Fatalf("blocks = %d: %+v", len(blocks), blocks)
	}
	if blocks[0].text != "First paragraph.\nStill first." {
		t.Fatalf("first = %q", blocks[0].text)
	}
	if blocks[1].text != "Second paragraph." {
		t.Fatalf("second = %q", blocks[1].text)
	}
	if !blocks[2].code || blocks[2].lang != "go" || blocks[2].lines != 2 {
		t.Fatalf("code block = %+v", blocks[2])
	}
	if got := codeBody(blocks[2].text); got != "package main\nfunc main() {}" {
		t.Fatalf("code body = %q", got)
	}
	if blocks[3].text != "After." {
		t.Fatalf("last = %q", blocks[3].text)
	}
}

func TestSlashAndMentionQueries(t *testing.T) {
	if q, ok := slashPrefix("/sett"); !ok || q != "sett" {
		t.Fatalf("slash = %q, %v", q, ok)
	}
	if _, ok := slashPrefix("/settings now"); ok {
		t.Fatal("slash query matched after a space")
	}
	if q, ok := mentionQuery("look at @view"); !ok || q != "view" {
		t.Fatalf("mention = %q, %v", q, ok)
	}
	if _, ok := mentionQuery("mail@host"); ok {
		t.Fatal("mention matched inside a word")
	}
}
