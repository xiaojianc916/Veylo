package icon

import (
	"embed"

	"github.com/egoist/mygo/ui"
)

type Name string

//go:embed lucide/*.svg lucide-derived/*.svg
var files embed.FS

// archcheck:ui-thread-state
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

func SVG(n Name) *ui.SVG {
	if s, ok := byName[n]; ok {
		return s
	}
	return byName[Sparkles]
}

func Names() []Name { return append([]Name(nil), order...) }
