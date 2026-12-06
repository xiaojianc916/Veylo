// Package assets embeds the files the app loads at run time: built-in themes
// and other static resources. Keeping them in one package means the binary
// owns them and the filesystem cannot be the source of truth at run time.
//
// Icons are not here: they are parsed once at startup by internal/ui/icon,
// which embeds its own vendored SVGs (see scripts/lucide).
package assets

import (
	"embed"
	"io/fs"
)

//
//go:embed themes/*.json
//archcheck:ui-thread-state
var content embed.FS

// Themes returns the built-in theme directory.
func Themes() fs.FS {
	sub, err := fs.Sub(content, "themes")
	if err != nil {
		panic(err) // the directory is embedded at compile time
	}
	return sub
}
