package workbuddy

import (
	"embed"
	"io/fs"

	"github.com/egoist/mygo/i18n"
)

// The extension's messages live here rather than in the app's catalog, so the
// extension can leave the repository unchanged (plan §3.11). The language
// follows the app's, and a missing key shows as the key rather than as nothing.
//
//go:embed locales/*.json
var localeFS embed.FS

// newCatalog loads the extension's messages. The files are embedded and tested,
// so a parse error is a build-time mistake, not a runtime condition; a nil
// catalog falls back to the raw keys.
func newCatalog() (*i18n.Catalog, error) {
	files, err := fs.Sub(localeFS, "locales")
	if err != nil {
		return nil, err
	}
	return i18n.NewCatalog(files, "en")
}

// text returns key in the app's language, or the key itself when the catalog
// has no such message. A stored value that is already a sentence (an old row)
// also passes through, which keeps cached data readable.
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

// textf returns key with its placeholders filled.
func (u *UI) textf(key string, args map[string]any) string {
	if u.catalog == nil {
		return key
	}
	if value := u.catalog.Format(i18n.Locale(), key, args); value != key {
		return value
	}
	return key
}
