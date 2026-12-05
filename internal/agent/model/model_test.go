package model

import (
	"context"
	"testing"

	"poietica/internal/agent/providers"
	"poietica/internal/domain"
)

type fakeProfiles struct {
	profiles map[string]domain.Profile
	active   domain.Profile
	settings map[string]string
}

func (f fakeProfiles) GetProfile(id string) (domain.Profile, error) {
	p, ok := f.profiles[id]
	if !ok {
		return domain.Profile{}, domainErr("not found")
	}
	return p, nil
}
func (f fakeProfiles) ActiveProfile() (domain.Profile, error) { return f.active, nil }
func (f fakeProfiles) GetSetting(key string) (string, bool) {
	v, ok := f.settings[key]
	return v, ok
}

type domainErr string

func (e domainErr) Error() string { return string(e) }

func TestResolverPrecedence(t *testing.T) {
	main := domain.Profile{ID: "p-main", Model: "main-model"}
	lite := domain.Profile{ID: "p-lite", Model: "lite-model"}
	src := fakeProfiles{
		profiles: map[string]domain.Profile{"p-main": main, "p-lite": lite},
		active:   main,
		settings: map[string]string{"model_role.lite": "p-lite"},
	}
	r := Resolver{Source: src}
	p, ref, err := r.Resolve(RoleMain, "")
	if err != nil || p.ID != "p-main" || ref.Source != "active" {
		t.Fatalf("main = %+v %+v %v", p, ref, err)
	}
	p, ref, err = r.Resolve(RoleLite, "")
	if err != nil || p.ID != "p-lite" || ref.Source != "setting" {
		t.Fatalf("lite = %+v %+v %v", p, ref, err)
	}
	p, _, err = r.Resolve(RoleMain, "p-lite")
	if err != nil || p.ID != "p-lite" {
		t.Fatalf("thread profile = %+v %v", p, err)
	}
}

func TestCollectAssemblesToolCalls(t *testing.T) {
	ch := make(chan providers.Event, 8)
	ch <- providers.Event{Type: providers.EventText, Text: "hi"}
	ch <- providers.Event{Type: providers.EventToolCallStart, Index: 1, ID: "c1", Name: "read_file"}
	ch <- providers.Event{Type: providers.EventToolCallDelta, Index: 1, ArgumentsDelta: `{"path":`}
	ch <- providers.Event{Type: providers.EventToolCallDelta, Index: 1, ArgumentsDelta: `"a.txt"}`}
	ch <- providers.Event{Type: providers.EventToolCallEnd, Index: 1, ID: "c1", Name: "read_file", ArgumentsDelta: `{"path":"a.txt"}`}
	ch <- providers.Event{Type: providers.EventUsage, Usage: &domain.Usage{Input: 10, Output: 5}}
	ch <- providers.Event{Type: providers.EventDone}
	close(ch)
	res := Collect(context.Background(), ch)
	if res.Text != "hi" || len(res.ToolCalls) != 1 {
		t.Fatalf("res = %+v", res)
	}
	if res.ToolCalls[0].ID != "c1" || res.ToolCalls[0].Arguments != `{"path":"a.txt"}` {
		t.Fatalf("call = %+v", res.ToolCalls[0])
	}
	if res.Usage.Input != 10 || res.Usage.Output != 5 {
		t.Fatalf("usage = %+v", res.Usage)
	}
}
