package app

import (
	"strings"
	"testing"

	"veylo/internal/bundled/workbuddy"
	"veylo/internal/features/models"
)

func TestRegisterBundledModels(t *testing.T) {
	a := newTestApp(t)
	active := a.modelState.ActiveID
	base := "http://127.0.0.1:5000/p/secret/v1"
	if err := a.registerBundledModels(base, []workbuddy.Model{
		{ID: "glm-5.3", Name: "GLM-5.3"},
		{ID: "deepseek-v4.1-flash", Name: "DeepSeek-V4.1-Flash"},
	}); err != nil {
		t.Fatal(err)
	}
	a.reloadModels()
	var wb []models.Profile
	for _, p := range a.modelState.Profiles {
		if strings.HasPrefix(p.Name, "WorkBuddy · ") {
			wb = append(wb, p)
		}
	}
	if len(wb) != 2 || len(a.trackedProfiles()) != 2 {
		t.Fatalf("profiles = %+v tracked=%v", wb, a.trackedProfiles())
	}
	found := false
	for _, profile := range wb {
		if profile.Model == "glm-5.3" && profile.BaseURL == base && profile.Family == "openai-chat" {
			found = true
		}
	}
	if !found {
		t.Fatalf("profiles = %+v", wb)
	}
	if a.modelState.ActiveID != active {
		t.Fatalf("registration changed the active profile: %s -> %s", active, a.modelState.ActiveID)
	}

	// A second start updates the same rows instead of adding a duplicate set.
	next := "http://127.0.0.1:5001/p/other/v1"
	if err := a.registerBundledModels(next, []workbuddy.Model{{ID: "glm-5.3", Name: "GLM-5.3"}}); err != nil {
		t.Fatal(err)
	}
	a.reloadModels()
	wb = nil
	for _, p := range a.modelState.Profiles {
		if strings.HasPrefix(p.Name, "WorkBuddy · ") {
			wb = append(wb, p)
		}
	}
	if len(wb) != 1 || wb[0].BaseURL != next || wb[0].ID == "" {
		t.Fatalf("after re-register = %+v", wb)
	}

	if err := a.removeBundledModels(); err != nil {
		t.Fatal(err)
	}
	a.reloadModels()
	for _, p := range a.modelState.Profiles {
		if strings.HasPrefix(p.Name, "WorkBuddy · ") {
			t.Fatalf("profile left after remove: %+v", p)
		}
	}
}
