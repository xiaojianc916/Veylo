package agent_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"poietica/internal/agent"
	"poietica/internal/agent/core"
	"poietica/internal/agent/llm"
	"poietica/internal/agent/policy"
	"poietica/internal/agent/session"
	"poietica/internal/agent/store"
	"poietica/internal/agent/tool"
	"poietica/internal/agent/tools"
)

// Crash injection: kill a child process at every append boundary.
//
// The agent runs in a child process that is killed after every event append.
// The parent then reopens the same log and asserts the three invariants from
// the plan: every tool call has a result, no call ever starts twice, and no
// turn is left without turn.ended.

const (
	crashEnv = "POIETICA_CRASH_TEST"
	crashAt  = "POIETICA_CRASH_AT"
	crashDir = "POIETICA_CRASH_DIR"
)

// fileLog is a crash-safe event log: one JSON line per event, appended and
// fsynced before Append returns. It is the persistent seam the child and the
// parent share; the real app uses SQLite with synchronous=FULL for the same
// guarantee.
type fileLog struct {
	path string
	mu   sync.Mutex
}

func (f *fileLog) Append(_ context.Context, session core.SessionID, events []core.SessionEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	file, err := os.OpenFile(f.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	for _, e := range events {
		e.Session = session
		data, err := json.Marshal(e)
		if err != nil {
			return err
		}
		if _, err := file.Write(append(data, '\n')); err != nil {
			return err
		}
	}
	return file.Sync()
}

func (f *fileLog) Read(_ context.Context, session core.SessionID, from uint64, limit int) ([]core.SessionEvent, error) {
	events, err := readFileLog(f.path, session)
	if err != nil {
		return nil, err
	}
	var out []core.SessionEvent
	for _, e := range events {
		if e.Seq <= from {
			continue
		}
		out = append(out, e)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (f *fileLog) Head(ctx context.Context, session core.SessionID) (uint64, error) {
	events, err := readFileLog(f.path, session)
	if err != nil || len(events) == 0 {
		return 0, err
	}
	return events[len(events)-1].Seq, nil
}

func (f *fileLog) Delete(ctx context.Context, session core.SessionID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	events, err := readFileLog(f.path, "")
	if err != nil {
		return err
	}
	var keep []core.SessionEvent
	for _, e := range events {
		if e.Session != session {
			keep = append(keep, e)
		}
	}
	file, err := os.OpenFile(f.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	for _, e := range keep {
		data, _ := json.Marshal(e)
		if _, err := file.Write(append(data, '\n')); err != nil {
			return err
		}
	}
	return file.Sync()
}

func readFileLog(path string, session core.SessionID) ([]core.SessionEvent, error) {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer file.Close()
	var out []core.SessionEvent
	scan := bufio.NewScanner(file)
	scan.Buffer(make([]byte, 64<<10), 16<<20)
	for scan.Scan() {
		line := scan.Bytes()
		if len(line) == 0 {
			continue
		}
		var e core.SessionEvent
		if err := json.Unmarshal(line, &e); err != nil {
			// A kill can leave a torn last line; everything before it is valid.
			continue
		}
		if e.Session == session || session == "" {
			out = append(out, e)
		}
	}
	return out, scan.Err()
}

// crashLog kills the process after the Nth append, once the events are on
// disk. A kill "before" event N is the same as a kill after event N-1, so
// walking 1..N covers every boundary.
type crashLog struct {
	inner *fileLog
	at    int
	count int
}

func (c *crashLog) Append(ctx context.Context, session core.SessionID, events []core.SessionEvent) error {
	if err := c.inner.Append(ctx, session, events); err != nil {
		return err
	}
	c.count++
	if c.count >= c.at {
		os.Exit(137)
	}
	return nil
}

func (c *crashLog) Read(ctx context.Context, session core.SessionID, from uint64, limit int) ([]core.SessionEvent, error) {
	return c.inner.Read(ctx, session, from, limit)
}

func (c *crashLog) Head(ctx context.Context, session core.SessionID) (uint64, error) {
	return c.inner.Head(ctx, session)
}

func (c *crashLog) Delete(ctx context.Context, session core.SessionID) error {
	return c.inner.Delete(ctx, session)
}

// countingLog records how many append batches were made, so the parent knows
// the range of kill points before it starts killing. A batch is atomic in the
// real database, so it is the meaningful crash boundary.
type countingLog struct {
	inner *fileLog
	n     int
}

func (c *countingLog) Append(ctx context.Context, session core.SessionID, events []core.SessionEvent) error {
	if err := c.inner.Append(ctx, session, events); err != nil {
		return err
	}
	c.n++
	return nil
}

func (c *countingLog) Read(ctx context.Context, session core.SessionID, from uint64, limit int) ([]core.SessionEvent, error) {
	return c.inner.Read(ctx, session, from, limit)
}

func (c *countingLog) Head(ctx context.Context, session core.SessionID) (uint64, error) {
	return c.inner.Head(ctx, session)
}

func (c *countingLog) Delete(ctx context.Context, session core.SessionID) error {
	return c.inner.Delete(ctx, session)
}

// Count implements the optional interface runTurnWithLog reads.
func (c *countingLog) Count() int { return c.n }

// TestCrashChild is the subprocess body. It only runs when the parent sets the
// environment variable, so a normal `go test` skips it.
func TestCrashChild(t *testing.T) {
	if os.Getenv(crashEnv) != "1" {
		t.Skip("crash-injection child")
	}
	dir := os.Getenv(crashDir)
	at := 0
	if _, err := fmt.Sscanf(os.Getenv(crashAt), "%d", &at); err != nil || at <= 0 {
		t.Fatalf("bad %s", crashAt)
	}
	runTurnWithLog(t, dir, &crashLog{inner: &fileLog{path: filepath.Join(dir, "events.jsonl")}, at: at})
}

// TestCrashInjection kills a real child process at every append boundary and
// verifies recovery invariants after reopening.
func TestCrashInjection(t *testing.T) {
	if os.Getenv(crashEnv) == "1" {
		t.Skip("child process")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// First run to completion to learn how many events one turn appends.
	dir := t.TempDir()
	countLog := &countingLog{inner: &fileLog{path: filepath.Join(dir, "events.jsonl")}}
	runTurnWithLog(t, dir, countLog)
	if countLog.n == 0 {
		t.Fatal("the reference run wrote no events")
	}

	for n := 1; n <= countLog.n; n++ {
		dir := t.TempDir()
		cmd := exec.Command(exe, "-test.run=TestCrashChild", "-test.timeout=60s")
		cmd.Env = append(os.Environ(),
			crashEnv+"=1",
			fmt.Sprintf("%s=%d", crashAt, n),
			crashDir+"="+dir,
		)
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("child %d finished although it should have been killed:\n%s", n, out)
		}
		verifyRecovery(t, dir, n)
	}
}

// runTurnWithLog runs one write-tool turn against the given directory. The
// runtime is the same for the child and the reference run.
func runTurnWithLog(t *testing.T, dir string, log store.EventLog) int {
	t.Helper()
	provider := &fakeProvider{scripts: [][]llm.Chunk{
		{
			{Kind: llm.StreamText, Text: "calling"},
			{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 0, Name: "write", Args: `{"path":"out.txt","content":"hello"}`}},
		},
		{{Kind: llm.StreamText, Text: "done"}},
	}}
	registry := tool.NewRegistry()
	if err := tools.Register(registry); err != nil {
		t.Fatal(err)
	}
	rt := agent.NewRuntime(agent.Config{
		Provider: provider,
		Model:    llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048},
		System:   "crash test",
		Bounds:   policy.Boundaries{WorkspaceRoot: dir},
		MaxSteps: 10,
	}, agent.Deps{
		Log: log, Tools: registry, Interact: core.HeadlessInteractor{},
	})
	ctx := context.Background()
	sess, err := rt.Open(ctx, core.SessionID("crash-session"))
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.Submit(ctx, session.TurnInput{Text: "write it", Mode: "auto"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && sess.Snapshot().Running {
		time.Sleep(2 * time.Millisecond)
	}
	if sess.Snapshot().Running {
		t.Fatal("turn did not finish")
	}
	sess.Close()
	if counter, ok := log.(interface{ Count() int }); ok {
		return counter.Count()
	}
	return 0
}

// verifyRecovery reopens the crashed session and checks the invariants.
func verifyRecovery(t *testing.T, dir string, at int) {
	t.Helper()
	log := &fileLog{path: filepath.Join(dir, "events.jsonl")}
	events, err := readFileLog(log.path, "crash-session")
	if err != nil {
		t.Fatalf("kill %d: %v", at, err)
	}
	if len(events) == 0 {
		t.Fatalf("kill %d left no events", at)
	}
	rt := agent.NewRuntime(agent.Config{
		Provider: &fakeProvider{scripts: [][]llm.Chunk{{{Kind: llm.StreamText, Text: "unused"}}}},
		Model:    llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048},
		System:   "recovery",
		Bounds:   policy.Boundaries{WorkspaceRoot: dir},
	}, agent.Deps{Log: log, Tools: tool.NewRegistry(), Interact: core.HeadlessInteractor{}})
	sess, err := rt.Open(context.Background(), "crash-session")
	if err != nil {
		t.Fatalf("kill %d: reopen: %v", at, err)
	}
	defer sess.Close()

	repaired, err := readFileLog(log.path, "crash-session")
	if err != nil {
		t.Fatalf("kill %d: %v", at, err)
	}
	started := map[core.CallID]int{}
	finished := map[core.CallID]int{}
	turnsStarted := map[core.TurnID]bool{}
	turnsEnded := map[core.TurnID]bool{}
	var lastTurn core.TurnID
	for _, e := range repaired {
		switch e.Type {
		case core.TypeTurnStarted:
			turnsStarted[e.Turn] = true
			lastTurn = e.Turn
		case core.TypeTurnEnded:
			turnsEnded[e.Turn] = true
		case core.TypeToolStarted:
			var d core.ToolStartedData
			_ = json.Unmarshal(e.Payload, &d)
			started[d.Call]++
		case core.TypeToolFinished:
			var d core.ToolFinishedData
			_ = json.Unmarshal(e.Payload, &d)
			finished[d.Call]++
		}
	}
	for turn := range turnsStarted {
		if !turnsEnded[turn] {
			t.Errorf("kill %d: turn %s has no turn.ended", at, turn)
		}
	}
	if lastTurn != "" && !turnsEnded[lastTurn] {
		t.Errorf("kill %d: the last turn is still open", at)
	}
	for call, n := range started {
		if n > 1 {
			t.Errorf("kill %d: call %s started %d times", at, call, n)
		}
		if finished[call] != 1 {
			t.Errorf("kill %d: call %s has %d finished events", at, call, finished[call])
		}
	}
	// Every tool call in History must have a result after recovery. Repair
	// guarantees it; this assertion proves the recovery path ran.
	for _, m := range sess.Snapshot().History {
		for _, p := range m.Parts {
			if p.Kind == core.PartToolCall && p.Call != nil {
				hasResult := false
				for _, other := range m.Parts {
					if other.Kind == core.PartToolResult && other.Result != nil && other.Result.CallID == p.Call.ID {
						hasResult = true
					}
				}
				if !hasResult {
					t.Errorf("kill %d: call %s has no tool result", at, p.Call.ID)
				}
			}
		}
	}
}
