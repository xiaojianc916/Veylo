package session

import (
	"veylo/internal/agent/core"
)

// maxTreeWalk bounds a parent walk so a corrupt cycle cannot hang a load. A
// session with more entries than this has no business being opened at once.
const maxTreeWalk = 1 << 20

// parentOf is the entry this one continues from; zero is the session root.
func parentOf(events []core.SessionEvent, index int) uint64 {
	return events[index].Parent
}

// pathTo returns the entries from the root through leaf, oldest first. Entries
// that sit on abandoned branches are not included.
func pathTo(events []core.SessionEvent, leaf uint64) []core.SessionEvent {
	if leaf == 0 || len(events) == 0 {
		return nil
	}
	index := make(map[uint64]int, len(events))
	for i, e := range events {
		index[e.Seq] = i
	}
	var out []core.SessionEvent
	seen := make(map[uint64]bool, 64)
	for seq := leaf; seq != 0 && len(out) < maxTreeWalk; {
		i, ok := index[seq]
		if !ok || seen[seq] {
			break
		}
		seen[seq] = true
		out = append(out, events[i])
		seq = bridge(index, parentOf(events, i), seq)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// bridge keeps a path walk alive across a missing entry. A durable write that
// failed leaves a hole in the log; the entry written after it still names it as
// its parent, so the walk steps back to the nearest entry that exists instead of
// truncating the transcript.
func bridge(index map[uint64]int, parent, current uint64) uint64 {
	for steps := 0; steps < 16 && parent != 0; steps++ {
		if _, ok := index[parent]; ok {
			return parent
		}
		if parent >= current {
			return 0
		}
		parent--
	}
	return parent
}

// leafOf returns the leaf after replaying entries: the newest one.
func leafOf(events []core.SessionEvent, from uint64) uint64 {
	if n := len(events); n > 0 {
		return events[n-1].Seq
	}
	return from
}

// hasBranchMove reports whether any entry moves the leaf, so a purely linear
// log skips parent walking entirely.
func hasBranchMove(events []core.SessionEvent) bool {
	for _, e := range events {
		if e.Type == core.TypeBranchMoved {
			return true
		}
	}
	return false
}

// abandonedMessages returns the conversation a move to `to` leaves behind: the
// entries after the two paths diverge, with their tool results attached.
func abandonedMessages(events []core.SessionEvent, from, to uint64) []core.Message {
	fromPath, toPath := pathTo(events, from), pathTo(events, to)
	common := 0
	for common < len(fromPath) && common < len(toPath) && fromPath[common].Seq == toPath[common].Seq {
		common++
	}
	p := newProjState()
	for _, e := range fromPath[common:] {
		p.reduce(e)
	}
	return p.snapshot().Messages
}

// turnStartParent is the entry before the turn's first entry on the path: where
// a branch that re-asks the turn's question has to continue from.
func turnStartParent(path []core.SessionEvent, turn core.TurnID) uint64 {
	for i, e := range path {
		if e.Turn != turn {
			continue
		}
		if i == 0 {
			return 0
		}
		return path[i-1].Seq
	}
	return 0
}

// messageText is a message's text, for restoring a prompt into the composer.
func messageText(m core.Message) string {
	var b []byte
	for _, part := range m.Parts {
		if part.Kind == core.PartText {
			b = append(b, part.Text...)
		}
	}
	return string(b)
}
