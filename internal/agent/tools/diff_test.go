package tools

import (
	"strings"
	"testing"
)

func TestCreateDiffShrinksCommonEdges(t *testing.T) {
	var oldB, newB strings.Builder
	for i := 0; i < 3000; i++ {
		oldB.WriteString("line\n")
		newB.WriteString("line\n")
		if i == 1500 {
			newB.WriteString("inserted\n")
		}
	}
	hunks := createDiff("a.txt", oldB.String(), newB.String())
	if len(hunks) != 1 {
		t.Fatalf("hunks = %d", len(hunks))
	}
	joined := strings.Join(hunks[0].Lines, "\n")
	if !strings.Contains(joined, "+inserted") {
		t.Fatalf("insertion missing:\n%s", joined)
	}
}

func TestCreateDiffLargeRewriteIsCoarseButBounded(t *testing.T) {
	var oldB, newB strings.Builder
	for i := 0; i < 5000; i++ {
		oldB.WriteString("old line " + strings.Repeat("x", 20) + "\n")
		newB.WriteString("new line " + strings.Repeat("y", 20) + "\n")
	}
	hunks := createDiff("a.txt", oldB.String(), newB.String())
	if len(hunks) == 0 {
		t.Fatal("no hunks for a full rewrite")
	}
	lines := 0
	for _, hunk := range hunks {
		lines += len(hunk.Lines)
	}
	if lines > diffMaxLines*2 {
		t.Fatalf("diff output is not bounded: %d lines", lines)
	}
}
