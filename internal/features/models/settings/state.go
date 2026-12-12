package settings

import (
	"github.com/egoist/mygo/ui"

	"veylo/internal/features/models"
)

type State struct {
	Model    Model
	Profiles []models.Profile
	Roles    map[models.Role]string
	ActiveID string
	Hidden   []string
	MenuOpen *ui.Signal[bool]
}
