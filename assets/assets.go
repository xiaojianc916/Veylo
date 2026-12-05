// Package assets embeds the files the app ships: built-in themes, icons and
// other static resources. Keeping them in one package means the binary owns
// them and the filesystem cannot be the source of truth at run time.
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
