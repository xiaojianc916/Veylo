package settings

import (
	"github.com/egoist/mygo/ui"

	"veylo/internal/features/models"
)

// State is the models feature's view state: the settings page's model form
// plus the cached list the composer and palette read every frame. Only the UI
// thread mutates it; reloads build new values off the UI thread and post the
// assignment.
type State struct {
	Model    Model
	Profiles []models.Profile
	Roles    map[models.Role]string
	ActiveID string
	// Hidden is the cached models.hidden preference: the profile IDs the
	// composer's picker leaves out.
	Hidden   []string
	MenuOpen *ui.Signal[bool]
}
