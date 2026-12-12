package session

import (
	"veylo/internal/agent/core"
)

// maxTreeWalk bounds a parent walk so a corrupt cycle cannot hang a load. A
// session with more entries than this has no business being opened at once.
const maxTreeWalk = 1 << 20

func parentOf(events []core.SessionEvent, index int) uint64 {
	return events[index].Parent
}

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

func leafOf(events []core.SessionEvent, from uint64) uint64 {
	if n := len(events); n > 0 {
		return events[n-1].Seq
	}
	return from
}

func hasBranchMove(events []core.SessionEvent) bool {
	for _, e := range events {
		if e.Type == core.TypeBranchMoved {
			return true
		}
	}
	return false
}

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
