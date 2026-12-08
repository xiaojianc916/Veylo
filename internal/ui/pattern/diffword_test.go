package pattern

import "testing"

func TestWordDiffMarksOnlyChangedWords(t *testing.T) {
	oldSegs, newSegs := wordDiff("keep old tail", "keep new tail")
	if joined(oldSegs) != "keep old tail" {
		t.Fatalf("old text lost: %q", joined(oldSegs))
	}
	if joined(newSegs) != "keep new tail" {
		t.Fatalf("new text lost: %q", joined(newSegs))
	}
	var changedOld, changedNew []string
	for _, seg := range oldSegs {
		if seg.changed {
			changedOld = append(changedOld, seg.text)
		}
	}
	for _, seg := range newSegs {
		if seg.changed {
			changedNew = append(changedNew, seg.text)
		}
	}
	if len(changedOld) != 1 || changedOld[0] != "old" {
		t.Fatalf("old changed = %v", changedOld)
	}
	if len(changedNew) != 1 || changedNew[0] != "new" {
		t.Fatalf("new changed = %v", changedNew)
	}
}

func TestDiffSegmentsPairLines(t *testing.T) {
	lines := ParseUnifiedDiff("@@ -1,1 +1,1 @@\n-before value\n+after value\n")
	segs := diffSegments(lines)
	if len(segs) != 2 {
		t.Fatalf("segments = %v", segs)
	}
	if joined(segs[1]) != "before value" || joined(segs[2]) != "after value" {
		t.Fatalf("segs = %v", segs)
	}
}

func joined(segs []diffSegment) string {
	var out string
	for _, seg := range segs {
		out += seg.text
	}
	return out
}
