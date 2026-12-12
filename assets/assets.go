package assets

import (
	"embed"
	"io/fs"
)

//go:embed themes/*.json
//archcheck:ui-thread-state
var content embed.FS

func Themes() fs.FS {
	sub, err := fs.Sub(content, "themes")
	if err != nil {
		panic(err)
	}
	return sub
}
