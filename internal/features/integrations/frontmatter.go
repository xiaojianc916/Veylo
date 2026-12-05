package integrations

import (
	"strconv"
	"strings"
)

// frontmatter is the parsed YAML-ish header of a Markdown definition. It
// supports the flat keys skills and agents use; nested structures are not
// needed and are left in the body.
type frontmatter struct {
	Values map[string]string
	Body   string
}

func parseFrontmatter(raw string) frontmatter {
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	out := frontmatter{Values: map[string]string{}, Body: strings.TrimSpace(text)}
	if !strings.HasPrefix(text, "---\n") {
		return out
	}
	end := strings.Index(text[4:], "\n---")
	if end < 0 {
		return out
	}
	header := text[4 : 4+end]
	body := text[4+end+4:]
	out.Body = strings.TrimSpace(strings.TrimPrefix(body, "\n"))
	for _, line := range strings.Split(header, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		value = strings.Trim(value, `"'`)
		if key == "" || value == "" {
			continue
		}
		out.Values[key] = value
	}
	return out
}

// list reads a comma-separated or bracketed list.
func (f frontmatter) list(key string) []string {
	value := f.Values[key]
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "[")
	value = strings.TrimSuffix(value, "]")
	if value == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(value, ",") {
		part = strings.Trim(strings.TrimSpace(part), `"'`)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (f frontmatter) bool(key string) bool {
	value, err := strconv.ParseBool(strings.ToLower(f.Values[key]))
	return err == nil && value
}

func (f frontmatter) int(key string) int {
	n, _ := strconv.Atoi(f.Values[key])
	return n
}
