package workbuddy

import (
	"embed"
	"io/fs"

	"github.com/egoist/mygo/i18n"
)

//go:embed locales/*.json
var localeFS embed.FS

func newCatalog() (*i18n.Catalog, error) {
	files, err := fs.Sub(localeFS, "locales")
	if err != nil {
		return nil, err
	}
	return i18n.NewCatalog(files, "en")
}

func (u *UI) text(key string) string {
	if key == "" {
		return ""
	}
	if u.catalog == nil {
		return key
	}
	if value := u.catalog.Format(i18n.Locale(), key, nil); value != key {
		return value
	}
	return key
}

func (u *UI) textf(key string, args map[string]any) string {
	if u.catalog == nil {
		return key
	}
	if value := u.catalog.Format(i18n.Locale(), key, args); value != key {
		return value
	}
	return key
}
