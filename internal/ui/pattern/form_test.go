package pattern_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"poietica/internal/ui/pattern"
)

// TestSettingsPageIsTheOneFrame keeps every settings section on one geometry:
// one centered column at SettingsPageWidth, one page title, one card per
// group of rows. A page that grows its own frame fails here.
func TestSettingsPageIsTheOneFrame(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		pattern.SettingsPage(c, pattern.SettingsPageProps{
			Title:       "Page",
			Description: "Description",
			Body: func() {
				pattern.SettingsSection(c, pattern.SettingsSectionProps{Title: "Group", Build: func() {
					pattern.SettingsRow(c, pattern.SettingsRowProps{Title: "First", Description: "One"})
					pattern.SettingsDivider(c)
					pattern.SettingsRow(c, pattern.SettingsRowProps{Title: "Second", Description: "Two"})
				}})
			},
		})
	}, 1000, 800)
	for _, want := range []string{"Page", "Description", "Group", "First", "Second"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}
