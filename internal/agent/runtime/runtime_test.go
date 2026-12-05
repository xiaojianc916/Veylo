package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"poietica/internal/agent/compact"
	"poietica/internal/agent/core"
	"poietica/internal/agent/execution"
	"poietica/internal/agent/permission"
	"poietica/internal/agent/providers"
	"poietica/internal/domain"
	"poietica/internal/tools"
)

type fakeHost struct {
	mu        sync.Mutex
	thread    domain.Thread
	messages  []domain.Message
	assistant *domain.Message
	toolIndex map[int]*domain.ToolCall
	client    providers.Client
	profile   domain.Profile
	tools     *tools.Registry
	exec      *execution.Executor
	compactor *compact.Service
	steer     bool
	events    []core.EventType
	maxSteps  int
	window    int
}

func newFakeHost(reg *tools.Registry, client providers.Client) *fakeHost {
	h := &fakeHost{
		thread: domain.Thread{ID: "sess", Workspace: ".", ApprovalMode: domain.ApprovalYolo},
		client: client, profile: domain.Profile{ID: "p", Model: "test"},
		tools: reg, toolIndex: map[int]*domain.ToolCall{}, maxSteps: 8, window: 100000,
	}
	h.exec = execution.New(reg, permission.New(permission.Config{}), permission.DenyAll{}, nil, execution.Config{})
	return h
}

func (h *fakeHost) SessionID() string     { return h.thread.ID }
func (h *fakeHost) RunID() string         { return "run1" }
func (h *fakeHost) Thread() domain.Thread { return h.thread }
func (h *fakeHost) Messages() ([]domain.Message, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]domain.Message(nil), h.messages...), nil
}
func (h *fakeHost) AppendMessage(m domain.Message) (domain.Message, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	m.Seq = int64(len(h.messages) + 1)
	h.messages = append(h.messages, m)
	return m, nil
}
func (h *fakeHost) BeginAssistant(model string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.assistant = &domain.Message{ID: "a", ThreadID: "sess", Role: domain.RoleAssistant, Status: domain.MessageStreaming, Model: model}
	h.toolIndex = map[int]*domain.ToolCall{}
}
func (h *fakeHost) AppendText(text string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.assistant != nil {
		h.assistant.Parts = append(h.assistant.Parts, domain.TextPart(text))
	}
}
func (h *fakeHost) AppendReasoning(string) {}
func (h *fakeHost) StartToolCall(index int, id, name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	call := &domain.ToolCall{ID: id, Name: name, Status: domain.ToolPending}
	h.assistant.Parts = append(h.assistant.Parts, domain.ToolCallPart(*call))
	h.toolIndex[index] = h.assistant.Parts[len(h.assistant.Parts)-1].ToolCall
}
func (h *fakeHost) DeltaToolCall(index int, delta string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if c := h.toolIndex[index]; c != nil {
		c.Arguments += delta
	}
}
func (h *fakeHost) EndToolCall(index int, id, name, args string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.toolIndex[index]
	if c == nil {
		return
	}
	if id != "" {
		c.ID = id
	}
	if name != "" {
		c.Name = name
	}
	if args != "" {
		c.Arguments = args
	}
}
func (h *fakeHost) FinishAssistant(status domain.MessageStatus) (domain.Message, error) {
	h.mu.Lock()
	asst := h.assistant
	h.assistant = nil
	h.toolIndex = nil
	if asst == nil || len(asst.Parts) == 0 {
		h.mu.Unlock()
		return domain.Message{}, nil
	}
	asst.Status = status
	asst.Seq = int64(len(h.messages) + 1)
	h.messages = append(h.messages, *asst)
	stored := *asst
	h.mu.Unlock()
	return stored, nil
}
func (h *fakeHost) UpdateToolCall(assistantID string, call *domain.ToolCall) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.messages {
		if h.messages[i].ID != assistantID {
			continue
		}
		for j := range h.messages[i].Parts {
			if h.messages[i].Parts[j].ToolCall != nil && h.messages[i].Parts[j].ToolCall.ID == call.ID {
				copied := *call
				h.messages[i].Parts[j].ToolCall = &copied
			}
		}
	}
}
func (h *fakeHost) AppendToolResult(call *domain.ToolCall, text string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.messages = append(h.messages, domain.Message{
		ThreadID: "sess", Role: domain.RoleTool, Status: domain.MessageComplete,
		Parts: []domain.Part{{Kind: domain.PartToolResult, Text: text, ToolCallID: call.ID, ToolName: call.Name}},
	})
}
func (h *fakeHost) SetStatus(domain.RunStatus) {}
func (h *fakeHost) Notify()                    {}
func (h *fakeHost) Model() (providers.Client, domain.Profile, error) {
	return h.client, h.profile, nil
}
func (h *fakeHost) MaxTokens(domain.Profile) int   { return 1024 }
func (h *fakeHost) SystemPrompt() string           { return "system" }
func (h *fakeHost) Tools() []tools.Tool            { return h.tools.List() }
func (h *fakeHost) Executor() *execution.Executor  { return h.exec }
func (h *fakeHost) Compactor() *compact.Service    { return h.compactor }
func (h *fakeHost) ContextWindow() int             { return h.window }
func (h *fakeHost) MaxSteps() int                  { return h.maxSteps }
func (h *fakeHost) RecordUsage(domain.UsageRecord) {}
func (h *fakeHost) ConsumeSteer() bool {
	steer := h.steer
	h.steer = false
	return steer
}
func (h *fakeHost) RecordEvent(typ core.EventType, _ any) {
	h.events = append(h.events, typ)
}

type scriptedClient struct {
	mu      sync.Mutex
	round   int
	respond func(round int, req providers.Request) []providers.Event
}

func (c *scriptedClient) Stream(ctx context.Context, req providers.Request) (<-chan providers.Event, error) {
	c.mu.Lock()
	c.round++
	round := c.round
	c.mu.Unlock()
	ch := make(chan providers.Event, 16)
	go func() {
		defer close(ch)
		for _, ev := range c.respond(round, req) {
			select {
			case ch <- ev:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch, nil
}

func TestRunCompletesWithoutTools(t *testing.T) {
	client := &scriptedClient{respond: func(int, providers.Request) []providers.Event {
		return []providers.Event{{Type: providers.EventText, Text: "hello"}, {Type: providers.EventDone}}
	}}
	host := newFakeHost(tools.NewRegistry(), client)
	out := New(host).Run(context.Background())
	if out.Status != domain.RunCompleted || out.Steps != 1 {
		t.Fatalf("out = %+v", out)
	}
	if len(host.messages) != 1 || host.messages[0].Text() != "hello" {
		t.Fatalf("messages = %+v", host.messages)
	}
}

func TestRunExecutesToolAndContinues(t *testing.T) {
	reg := tools.NewRegistry(tools.Tool{
		Name: "echo", ReadOnly: true, SideEffect: "none", Permission: "read", Risk: "low",
		Parameters: tools.ParamSchema(map[string]any{"text": tools.Prop("string", "text")}),
		Run: func(_ context.Context, args json.RawMessage, _ tools.Env) (string, error) {
			var in struct {
				Text string `json:"text"`
			}
			_ = json.Unmarshal(args, &in)
			return "echo:" + in.Text, nil
		},
	})
	client := &scriptedClient{respond: func(round int, req providers.Request) []providers.Event {
		if round == 1 {
			return []providers.Event{
				{Type: providers.EventToolCallStart, Index: 0, ID: "c1", Name: "echo"},
				{Type: providers.EventToolCallEnd, Index: 0, ID: "c1", Name: "echo", ArgumentsDelta: `{"text":"hi"}`},
				{Type: providers.EventDone},
			}
		}
		return []providers.Event{{Type: providers.EventText, Text: "done"}, {Type: providers.EventDone}}
	}}
	host := newFakeHost(reg, client)
	out := New(host).Run(context.Background())
	if out.Status != domain.RunCompleted || out.Steps != 2 {
		t.Fatalf("out = %+v", out)
	}
	var toolResult string
	var status domain.ToolStatus
	for _, m := range host.messages {
		if m.Role == domain.RoleTool && len(m.Parts) > 0 {
			toolResult = m.Parts[0].Text
		}
		for _, tc := range m.ToolCalls() {
			if tc.ID == "c1" {
				status = tc.Status
			}
		}
	}
	if !strings.Contains(toolResult, "echo:hi") || status != domain.ToolDone {
		t.Fatalf("result=%q status=%s messages=%+v", toolResult, status, host.messages)
	}
}

func TestRunDrainsSteer(t *testing.T) {
	client := &scriptedClient{respond: func(round int, req providers.Request) []providers.Event {
		if round == 1 {
			return []providers.Event{{Type: providers.EventText, Text: "first"}, {Type: providers.EventDone}}
		}
		return []providers.Event{{Type: providers.EventText, Text: "second"}, {Type: providers.EventDone}}
	}}
	host := newFakeHost(tools.NewRegistry(), client)
	host.steer = true
	out := New(host).Run(context.Background())
	if out.Status != domain.RunCompleted || out.Steps != 2 {
		t.Fatalf("out = %+v", out)
	}
}

func TestRunCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	host := newFakeHost(tools.NewRegistry(), &scriptedClient{})
	out := New(host).Run(ctx)
	if out.Status != domain.RunCancelled {
		t.Fatalf("out = %+v", out)
	}
}

func TestRunMaxSteps(t *testing.T) {
	reg := tools.NewRegistry(tools.Tool{
		Name: "loop", ReadOnly: true, SideEffect: "none", Permission: "read", Risk: "low",
		Run: func(context.Context, json.RawMessage, tools.Env) (string, error) { return "again", nil },
	})
	client := &scriptedClient{respond: func(int, providers.Request) []providers.Event {
		return []providers.Event{
			{Type: providers.EventToolCallStart, Index: 0, ID: "c", Name: "loop"},
			{Type: providers.EventToolCallEnd, Index: 0, ID: "c", Name: "loop", ArgumentsDelta: `{}`},
			{Type: providers.EventDone},
		}
	}}
	host := newFakeHost(reg, client)
	host.maxSteps = 2
	out := New(host).Run(context.Background())
	if out.Status != domain.RunFailed || !strings.Contains(out.Error, "safety limit") {
		t.Fatalf("out = %+v", out)
	}
}
