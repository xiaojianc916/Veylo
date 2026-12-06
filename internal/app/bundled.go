package app

// Composition of the official bundled extensions. This is the only file that
// names them; the rest of the app sees a generic page/dialog interface and the
// module contract.

import (
	"context"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"veylo/internal/base/db"
	"veylo/internal/bundled/workbuddy"
	modelsmod "veylo/internal/features/models"
	"veylo/internal/kit/id"
)

// bundledPage is the UI surface a bundled extension contributes. The shell
// renders pages by section id and dialogs from the root view.
type bundledPage interface {
	Page(c *ui.Context, section string) bool
	Dialogs(c *ui.Context)
}

// profileTracker is the model-profile bookkeeping a bundled model provider
// exposes. The app only sees this interface, never the extension's type.
type profileTracker interface {
	ProfileIDs() []string
	SetProfileIDs(ids []string)
}

// moduleLifecycle is the module contract's lifecycle half, as the composition
// root consumes it.
type moduleLifecycle interface {
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

// bundledMigrations returns the tables bundled extensions own. It runs before
// the modules exist, because the database must be opened first.
func bundledMigrations() []db.Migration {
	return workbuddy.Migrations()
}

// initBundled constructs the official extensions. A failure leaves the shell
// working without them.
func (a *App) initBundled() {
	if a.convDB == nil {
		return
	}
	module := workbuddy.NewModule(workbuddy.Deps{
		DB:     a.convDB.DB,
		Logger: a.logger,
		EmitChanged: func() {
			a.dispatch(func() {
				a.reloadModels()
				a.invalidate()
			})
		},
		RegisterModels: a.registerBundledModels,
		RemoveModels:   a.removeBundledModels,
	}, workbuddy.UIDeps{
		Dispatch:      a.dispatch,
		Invalidate:    a.invalidate,
		OpenURL:       func(url string) { _ = mygo.Shell.OpenExternal(url) },
		CopyText:      func(text string) { mygo.Clipboard.WriteText(text) },
		ModelsChanged: a.reloadModels,
	})
	a.bundledModels = module
	a.bundledMods = append(a.bundledMods, module)
	a.bundled = append(a.bundled, module.UI)
}

// ---- model registration -----------------------------------------------------------

// trackedProfiles are the profiles the last proxy start registered.
func (a *App) trackedProfiles() []string {
	if a.bundledModels == nil {
		return nil
	}
	return a.bundledModels.ProfileIDs()
}

func (a *App) setTrackedProfiles(ids []string) {
	if a.bundledModels != nil {
		a.bundledModels.SetProfileIDs(ids)
	}
}

// registerBundledModels makes one profile per proxy model. The profiles point
// at the proxy's current port and key, which change on every start; tracking
// their IDs is what lets the next start update them rather than create a
// second set.
func (a *App) registerBundledModels(baseURL string, models []workbuddy.Model) error {
	if a.models == nil {
		return nil
	}
	ctx := context.Background()
	tracked := a.trackedProfiles()
	trackedSet := map[string]bool{}
	for _, id := range tracked {
		trackedSet[id] = true
	}
	profiles, err := a.models.Profiles(ctx)
	if err != nil {
		return err
	}
	byID := map[string]modelsmod.Profile{}
	byModel := map[string]modelsmod.Profile{}
	takenNames := map[string]bool{}
	for _, profile := range profiles {
		byID[profile.ID] = profile
		if !trackedSet[profile.ID] {
			takenNames[profile.Name] = true
		}
	}
	for _, id := range tracked {
		if profile, ok := byID[id]; ok {
			byModel[profile.Model] = profile
		}
	}
	var next []string
	for _, model := range models {
		name := "WorkBuddy · " + model.Name
		if takenNames[name] {
			name = name + " (" + model.ID + ")"
		}
		existing, ok := byModel[model.ID]
		if !ok {
			existing = modelsmod.Profile{ID: string(id.New()), Family: "openai-chat", ContextWindow: 128000}
		}
		existing.Name = name
		existing.Family = "openai-chat"
		existing.BaseURL = baseURL
		existing.Model = model.ID
		existing.MaxOutput = 8192
		if existing.Temperature == 0 {
			existing.Temperature = 0.7
		}
		existing.Caps.ReasoningLevels = append([]string(nil), model.Efforts...)
		existing.ReasoningLevels = append([]string(nil), model.Efforts...)
		// A level the user picked from the composer survives a refresh; only a
		// level the catalogue no longer offers falls back to its default.
		if existing.DefaultReasoning == "" || !slices.Contains(model.Efforts, existing.DefaultReasoning) {
			existing.DefaultReasoning = model.DefaultEffort
		}
		if err := a.models.Save(ctx, existing); err != nil {
			return err
		}
		if err := a.models.SetAPIKey(ctx, existing.ID, "workbuddy"); err != nil {
			return err
		}
		next = append(next, existing.ID)
		takenNames[name] = true
	}
	for _, id := range tracked {
		keep := false
		for _, n := range next {
			if n == id {
				keep = true
				break
			}
		}
		if !keep {
			_ = a.models.Delete(ctx, id)
		}
	}
	a.setTrackedProfiles(next)
	a.reloadModels()
	return nil
}

// removeBundledModels deletes the profiles the proxy registered.
func (a *App) removeBundledModels() error {
	if a.models == nil {
		return nil
	}
	for _, id := range a.trackedProfiles() {
		_ = a.models.Delete(context.Background(), id)
	}
	a.setTrackedProfiles(nil)
	a.reloadModels()
	return nil
}
