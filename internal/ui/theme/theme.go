package theme

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/egoist/mygo/style"

	"veylo/internal/kit/jsonx"
	"veylo/internal/ui/token"
)

type File struct {
	Schema       int                    `json:"schema"`
	ID           string                 `json:"id"`
	Name         string                 `json:"name"`
	Variants     map[string]VariantFile `json:"variants"`
	HighContrast map[string]Overrides   `json:"highContrast,omitempty"`
	Fonts        *Fonts                 `json:"fonts,omitempty"`

	builtin bool
}

type VariantFile struct {
	Seed SeedFile `json:"seed"`
	Overrides
}

type SeedFile struct {
	Neutral string `json:"neutral"`
	Accent  string `json:"accent"`
}

type Overrides struct {
	Colors   map[string]string `json:"colors,omitempty"`
	Syntax   map[string]string `json:"syntax,omitempty"`
	Diff     map[string]string `json:"diff,omitempty"`
	Terminal map[string]string `json:"terminal,omitempty"`
}

type Fonts struct {
	UI   string `json:"ui,omitempty"`
	Code string `json:"code,omitempty"`
}

func validThemeID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	return regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`).MatchString(id)
}

func Parse(data []byte) (*File, error) {
	var f File
	if err := jsonx.UnmarshalStrict(data, &f); err != nil {
		return nil, fmt.Errorf("theme: %w", err)
	}
	if err := f.validate(); err != nil {
		return nil, err
	}
	return &f, nil
}

func (f *File) validate() error {
	if f.Schema != 1 {
		return fmt.Errorf("theme %q: schema %d, want 1", f.ID, f.Schema)
	}
	if !validThemeID(f.ID) {
		return fmt.Errorf("theme %q: invalid id", f.ID)
	}
	if strings.TrimSpace(f.Name) == "" {
		return fmt.Errorf("theme %q: empty name", f.ID)
	}
	if len(f.Variants) == 0 {
		return fmt.Errorf("theme %q: no variants", f.ID)
	}
	for name, v := range f.Variants {
		if name != "light" && name != "dark" {
			return fmt.Errorf("theme %q: unknown variant %q", f.ID, name)
		}
		if v.Seed.Neutral != "" {
			if _, err := parseColor(v.Seed.Neutral); err != nil {
				return fmt.Errorf("theme %q %s seed.neutral: %w", f.ID, name, err)
			}
		}
		if v.Seed.Accent != "" {
			if _, err := parseColor(v.Seed.Accent); err != nil {
				return fmt.Errorf("theme %q %s seed.accent: %w", f.ID, name, err)
			}
		}
		if err := v.Overrides.validate(f.ID, name); err != nil {
			return err
		}
	}
	for name, o := range f.HighContrast {
		if name != "light" && name != "dark" {
			return fmt.Errorf("theme %q: unknown highContrast variant %q", f.ID, name)
		}
		if err := o.validate(f.ID, name+"(highContrast)"); err != nil {
			return err
		}
	}
	return nil
}

func (f *File) Variant(app token.Appearance) (VariantFile, bool) {
	v, ok := f.Variants[app.String()]
	return v, ok
}

func (f *File) Appearances() []token.Appearance {
	var out []token.Appearance
	for _, a := range []token.Appearance{token.Light, token.Dark} {
		if _, ok := f.Variants[a.String()]; ok {
			out = append(out, a)
		}
	}
	return out
}

func (o Overrides) validate(id, where string) error {
	colors, syntax, diff, terminal := overrideTargets()
	for key := range o.Colors {
		if _, ok := colors[key]; !ok {
			return fmt.Errorf("theme %q %s: unknown color token %q", id, where, key)
		}
	}
	for key := range o.Syntax {
		if _, ok := syntax[key]; !ok {
			return fmt.Errorf("theme %q %s: unknown syntax token %q", id, where, key)
		}
	}
	for key := range o.Diff {
		if _, ok := diff[key]; !ok {
			return fmt.Errorf("theme %q %s: unknown diff token %q", id, where, key)
		}
	}
	for key := range o.Terminal {
		if _, ok := terminal[key]; !ok {
			return fmt.Errorf("theme %q %s: unknown terminal token %q", id, where, key)
		}
	}
	for _, m := range []map[string]string{o.Colors, o.Syntax, o.Diff, o.Terminal} {
		for key, value := range m {
			if _, err := parseColor(value); err != nil {
				return fmt.Errorf("theme %q %s %s: %w", id, where, key, err)
			}
		}
	}
	return nil
}

func parseColor(s string) (style.Color, error) {
	s = strings.TrimSpace(s)
	if len(s) != 4 && len(s) != 5 && len(s) != 7 && len(s) != 9 {
		return style.Color{}, fmt.Errorf("invalid color %q", s)
	}
	if s[0] != '#' {
		return style.Color{}, fmt.Errorf("invalid color %q", s)
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
			return style.Color{}, fmt.Errorf("invalid color %q", s)
		}
	}
	return style.Hex(s), nil
}
