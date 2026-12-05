package core

import "fmt"

// ToolDependency is the scheduler's view of one requested tool call. The
// runtime derives it from the tool contract; the scheduler never reads a tool
// name to decide concurrency.
type ToolDependency struct {
	ToolCallID     string   `json:"tool_call_id"`
	ToolName       string   `json:"tool_name"`
	DependsOn      []string `json:"depends_on,omitempty"`
	ReadOnly       bool     `json:"read_only"`
	ConcurrentSafe bool     `json:"concurrent_safe"`
	Destructive    bool     `json:"destructive,omitempty"`
	SideEffect     string   `json:"side_effect,omitempty"`
}

// ToolSchedule is the execution contract handed to the executor. The runtime
// must consume ParallelGroups; it may not collapse everything into one batch.
type ToolSchedule struct {
	Items          []ToolScheduleItem `json:"items"`
	ParallelGroups [][]string         `json:"parallel_groups"`
	ExecutionOrder []string           `json:"execution_order"`
}

// ToolScheduleItem is one scheduled call.
type ToolScheduleItem struct {
	ToolCallID     string   `json:"tool_call_id"`
	ToolName       string   `json:"tool_name"`
	Dependencies   []string `json:"dependencies,omitempty"`
	CanRunParallel bool     `json:"can_run_parallel"`
	Group          int      `json:"group"`
}

// Scheduler builds a dependency-ordered, parallel-safe plan.
type Scheduler struct{}

// Schedule orders calls by dependency and groups concurrent-safe calls.
//
// Rules (matching ZCode's ToolScheduler):
//   - read-only / concurrent-safe calls may share a group;
//   - writes, destructive calls, and calls with side effects run alone;
//   - a dependency always lands in an earlier group;
//   - cycles are rejected rather than silently reordered.
func (Scheduler) Schedule(calls []ToolDependency) (ToolSchedule, error) {
	if len(calls) == 0 {
		return ToolSchedule{}, nil
	}
	byID := make(map[string]ToolDependency, len(calls))
	order := make([]string, 0, len(calls))
	for _, c := range calls {
		if c.ToolCallID == "" {
			return ToolSchedule{}, Errorf(ErrConfiguration, "tool dependency has no id")
		}
		if _, dup := byID[c.ToolCallID]; dup {
			return ToolSchedule{}, Errorf(ErrConfiguration, "duplicate tool call id %s", c.ToolCallID)
		}
		byID[c.ToolCallID] = c
		order = append(order, c.ToolCallID)
	}
	for _, c := range calls {
		for _, dep := range c.DependsOn {
			if _, ok := byID[dep]; !ok {
				return ToolSchedule{}, Errorf(ErrConfiguration, "tool %s depends on unknown call %s", c.ToolCallID, dep)
			}
		}
	}

	remaining := make(map[string]bool, len(calls))
	for _, c := range calls {
		remaining[c.ToolCallID] = true
	}
	var layers [][]string
	for len(remaining) > 0 {
		var layer []string
		for _, id := range order {
			if !remaining[id] {
				continue
			}
			ready := true
			for _, dep := range byID[id].DependsOn {
				if remaining[dep] {
					ready = false
					break
				}
			}
			if ready {
				layer = append(layer, id)
			}
		}
		if len(layer) == 0 {
			return ToolSchedule{}, Errorf(ErrConfiguration, "tool dependencies contain a cycle")
		}
		for _, id := range layer {
			delete(remaining, id)
		}
		layers = append(layers, layer)
	}

	var schedule ToolSchedule
	groupIndex := 0
	for _, layer := range layers {
		var parallel []string
		flush := func() {
			if len(parallel) == 0 {
				return
			}
			schedule.ParallelGroups = append(schedule.ParallelGroups, parallel)
			for _, id := range parallel {
				schedule.ExecutionOrder = append(schedule.ExecutionOrder, id)
				schedule.Items = append(schedule.Items, ToolScheduleItem{
					ToolCallID: id, ToolName: byID[id].ToolName,
					Dependencies: byID[id].DependsOn, CanRunParallel: true, Group: groupIndex,
				})
			}
			parallel = nil
			groupIndex++
		}
		for _, id := range layer {
			c := byID[id]
			if c.ReadOnly && c.ConcurrentSafe && !c.Destructive {
				parallel = append(parallel, id)
				continue
			}
			flush()
			schedule.ParallelGroups = append(schedule.ParallelGroups, []string{id})
			schedule.ExecutionOrder = append(schedule.ExecutionOrder, id)
			schedule.Items = append(schedule.Items, ToolScheduleItem{
				ToolCallID: id, ToolName: c.ToolName,
				Dependencies: c.DependsOn, CanRunParallel: false, Group: groupIndex,
			})
			groupIndex++
		}
		flush()
	}
	return schedule, nil
}

// ScheduleState converts a schedule into the turn-state shape.
func (s ToolSchedule) ScheduleState() ToolScheduleState {
	out := ToolScheduleState{
		ParallelGroups: make([][]string, len(s.ParallelGroups)),
		ExecutionOrder: append([]string(nil), s.ExecutionOrder...),
	}
	copy(out.ParallelGroups, s.ParallelGroups)
	for _, item := range s.Items {
		out.Items = append(out.Items, ToolScheduleItem{
			ToolCallID: item.ToolCallID, Dependencies: item.Dependencies, CanRunParallel: item.CanRunParallel,
		})
	}
	return out
}

// Validate checks that every call appears exactly once in the execution order.
func (s ToolSchedule) Validate() error {
	seen := map[string]bool{}
	for _, id := range s.ExecutionOrder {
		if seen[id] {
			return fmt.Errorf("tool %s scheduled twice", id)
		}
		seen[id] = true
	}
	for _, item := range s.Items {
		if !seen[item.ToolCallID] {
			return fmt.Errorf("tool %s missing from execution order", item.ToolCallID)
		}
	}
	return nil
}
