package execution

import (
	"context"
	"sync"

	"poietica/internal/agent/core"
)

// Schedule builds the dependency-ordered plan for a batch of calls.
func (e *Executor) Schedule(reqs []Request) core.ToolSchedule {
	deps := make([]core.ToolDependency, 0, len(reqs))
	for _, req := range reqs {
		dep := core.ToolDependency{ToolCallID: req.CallID, ToolName: req.ToolName, DependsOn: req.DependsOn}
		if e.Registry != nil {
			if tool, ok := e.Registry.Get(req.ToolName); ok {
				dep.ReadOnly = tool.ReadOnly
				dep.ConcurrentSafe = tool.ConcurrentSafe && tool.ReadOnly
				dep.Destructive = tool.Destructive
				dep.SideEffect = tool.SideEffect
			}
		}
		deps = append(deps, dep)
	}
	schedule, err := (core.Scheduler{}).Schedule(deps)
	if err != nil {
		// A malformed dependency graph degrades to sequential execution rather
		// than dropping calls.
		schedule = core.ToolSchedule{}
		for _, req := range reqs {
			schedule.ParallelGroups = append(schedule.ParallelGroups, []string{req.CallID})
			schedule.ExecutionOrder = append(schedule.ExecutionOrder, req.CallID)
			schedule.Items = append(schedule.Items, core.ToolScheduleItem{ToolCallID: req.CallID, ToolName: req.ToolName})
		}
	}
	return schedule
}

// ExecuteSchedule consumes a schedule exactly as produced. Read-only groups
// run concurrently; writes and side effects run alone; every call receives a
// Result, including skipped calls after cancellation.
func (e *Executor) ExecuteSchedule(ctx context.Context, reqs []Request, schedule core.ToolSchedule) []Result {
	byID := make(map[string]Request, len(reqs))
	index := make(map[string]int, len(reqs))
	for i, req := range reqs {
		byID[req.CallID] = req
		index[req.CallID] = i
	}
	results := make([]Result, len(reqs))
	done := make([]bool, len(reqs))

	for _, group := range schedule.ParallelGroups {
		if ctx.Err() != nil {
			break
		}
		if len(group) == 1 {
			id := group[0]
			req, ok := byID[id]
			if !ok {
				continue
			}
			results[index[id]] = e.Execute(ctx, req)
			done[index[id]] = true
			continue
		}
		var wg sync.WaitGroup
		var mu sync.Mutex
		for _, id := range group {
			req, ok := byID[id]
			if !ok {
				continue
			}
			wg.Add(1)
			go func(req Request) {
				defer wg.Done()
				res := e.Execute(ctx, req)
				mu.Lock()
				results[index[req.CallID]] = res
				done[index[req.CallID]] = true
				mu.Unlock()
			}(req)
		}
		wg.Wait()
	}

	for i, req := range reqs {
		if done[i] {
			continue
		}
		res := Result{CallID: req.CallID, ToolName: req.ToolName, Skipped: true, Cancelled: ctx.Err() != nil}
		if res.Cancelled {
			res.Error = "the turn was cancelled before this tool ran"
			res.Output = "The user doesn't want to proceed with this tool use. The tool use was rejected."
		} else {
			res.Error = "the tool was not scheduled"
			res.Output = "Error: the tool was not scheduled"
		}
		results[i] = res
	}
	return results
}
