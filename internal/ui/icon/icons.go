// Package icon is the UI's icon set: Lucide, vendored byte for byte in
// lucide/ and solid where the UI needs a filled glyph in lucide-derived/.
//
// The SVGs are parsed once at startup from names_gen.go's table. Regenerate
// both with `go run ./scripts/lucide`, which is also how the set upgrades.
package icon

import (
	"embed"

	"github.com/egoist/mygo/ui"
)

// Name identifies an icon. Values are stable identifiers, not display text.
type Name string

//go:embed lucide/*.svg lucide-derived/*.svg
var files embed.FS

// archcheck:ui-thread-state
// byName holds the parsed icons. It is written once at startup and only read
// after, so it carries the exemption for package-level state. A file named by
// the generated table but missing from the module is a build-time mistake, so
// load panics instead of drawing a blank icon.
var byName = load()

func load() map[Name]*ui.SVG {
	m := make(map[Name]*ui.SVG, len(assets))
	for name, path := range assets {
		data, err := files.ReadFile(path)
		if err != nil {
			panic("icon: " + err.Error())
		}
		m[name] = ui.MustParseSVG(data)
	}
	return m
}

// SVG returns the icon, or the sparkles fallback for an unknown name.
func SVG(n Name) *ui.SVG {
	if s, ok := byName[n]; ok {
		return s
	}
	return byName[Sparkles]
}

// Names returns every icon name, in declaration order.
func Names() []Name { return append([]Name(nil), order...) }
