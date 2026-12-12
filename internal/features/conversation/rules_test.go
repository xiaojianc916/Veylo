package conversation_test

import (
	"context"
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/policy"
	"veylo/internal/agent/session"
	"veylo/internal/contract"
	"veylo/internal/features/conversation"
)

func TestRuleStoreScopes(t *testing.T) {
	h := openDB(t)
	store := conversation.NewRuleStore(h.DB)

	session := policy.Rule{ID: "s1", Text: "shell(git status)", Action: policy.ActionAllow}
	if err := store.Add("session-a", "", session); err != nil {
		t.Fatalf("add session rule: %v", err)
	}
	workspace := policy.Rule{ID: "w1", Text: "shell(rm *)", Action: policy.ActionDeny, Scope: policy.ScopeWorkspace}
	if err := store.Add("", "/repo", workspace); err != nil {
		t.Fatalf("add workspace rule: %v", err)
	}
	user := policy.Rule{ID: "u1", Text: "fetch(domain:*.example.com)", Action: policy.ActionAsk, Scope: policy.ScopeUser}
	if err := store.Add("session-a", "/repo", user); err != nil {
		t.Fatalf("add user rule: %v", err)
	}

	got, err := store.Rules("session-a", "/repo")
	if err != nil {
		t.Fatalf("Rules: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("rules for matching session/workspace = %+v, want 3", got)
	}
	if _, err := store.Rules("session-b", "/other"); err != nil {
		t.Fatalf("Rules other: %v", err)
	}
	other, _ := store.Rules("session-b", "/other")
	if len(other) != 1 || other[0].ID != "u1" {
		t.Fatalf("rules leaked outside their session/workspace: %+v", other)
	}

	if err := store.Delete("u1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if rules, _ := store.Rules("session-a", "/repo"); len(rules) != 2 {
		t.Fatalf("deleted rule still applies: %+v", rules)
	}
	userRules, err := store.UserRules()
	if err != nil || len(userRules) != 0 {
		t.Fatalf("UserRules = %+v, %v", userRules, err)
	}
}

func TestRuleStoreRejectsWideningWorkspaceRule(t *testing.T) {
	h := openDB(t)
	store := conversation.NewRuleStore(h.DB)
	err := store.Add("", "/repo", policy.Rule{
		ID: "w", Text: "shell(git status)", Action: policy.ActionAllow, Scope: policy.ScopeWorkspace,
	})
	if err == nil {
		t.Fatal("workspace allow rule was stored")
	}
}

func TestThreadDeleteAndForkCarrySessionRules(t *testing.T) {
	h := openDB(t)
	ctx := context.Background()
	log := conversation.NewEventLog(h.DB)
	var src *session.Actor
	m := conversation.New(conversation.Deps{
		DB: h.DB,
		Open: func(ctx context.Context, id core.SessionID) (conversation.Session, error) {
			if src == nil {
				actor, err := session.NewActor(ctx, session.ActorDeps{Log: log}, id)
				if err != nil {
					return nil, err
				}
				src = actor
				return actor, nil
			}
			return src, nil
		},
	})
	id, err := m.StartThread(ctx, contract.StartSpec{Workspace: "w", Title: "rules"})
	if err != nil {
		t.Fatalf("StartThread: %v", err)
	}
	msg := core.Message{Role: core.RoleUser, ID: "u", Parts: []core.Part{{Kind: core.PartText, Text: "one"}}}
	if err := src.Append(ctx, core.SessionEvent{
		Type: core.TypeMessageUser, Payload: mustJSON(core.MessageData{Message: msg}),
	}); err != nil {
		t.Fatalf("Append: %v", err)
	}
	store := conversation.NewRuleStore(h.DB)
	if err := store.Add(string(id), "", policy.Rule{ID: "r1", Text: "shell(ls)", Action: policy.ActionAllow}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	fork, err := m.Fork(ctx, id, 0, "fork")
	if err != nil {
		t.Fatalf("Fork: %v", err)
	}
	if rules, _ := store.Rules(string(fork), ""); len(rules) != 1 {
		t.Fatalf("fork rules = %+v, want the copied rule", rules)
	}
	events, err := log.Read(ctx, core.SessionID(fork), 0, 0)
	if err != nil || len(events) < 2 {
		t.Fatalf("fork events = %d, %v", len(events), err)
	}
	last := events[len(events)-1]
	if last.Type != core.TypeSessionForked {
		t.Fatalf("last fork event = %s", last.Type)
	}
	if events[len(events)-2].Type != core.TypeMessageUser {
		t.Fatalf("copy ends with %s, want the turn's message", events[len(events)-2].Type)
	}
	if err := m.Delete(ctx, id); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if rules, _ := store.Rules(string(id), ""); len(rules) != 0 {
		t.Fatalf("session rules survived thread delete: %+v", rules)
	}
}

func TestOpenRecordsLastOpened(t *testing.T) {
	h := openDB(t)
	ctx := context.Background()
	fake := &fakeSession{}
	m := conversation.New(conversation.Deps{
		DB: h.DB,
		Open: func(context.Context, core.SessionID) (conversation.Session, error) {
			return fake, nil
		},
	})
	id, err := m.StartThread(ctx, contract.StartSpec{Workspace: "w", Title: "opened"})
	if err != nil {
		t.Fatalf("StartThread: %v", err)
	}
	thread, err := m.Thread(ctx, id)
	if err != nil {
		t.Fatalf("Thread: %v", err)
	}
	if thread.LastOpenedAt.IsZero() {
		t.Fatal("opening a thread did not record last_opened_at")
	}
}
