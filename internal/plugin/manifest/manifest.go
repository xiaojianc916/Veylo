// Package manifest parses and validates a plugin package's plugin.json.
//
// Parsing never executes plugin code, so a plugin's contributions are known
// before its wasm module loads: the host can list a plugin without activating
// it, and a manifest is a reviewable artifact at install time.
package manifest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"veylo/sdk/api"
)

// FileName is the manifest's name inside a plugin directory.
const FileName = "plugin.json"

// Plugin is one parsed manifest plus the paths resolved against its directory.
type Plugin struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Version     string        `json:"version"`
	Description string        `json:"description"`
	Author      string        `json:"author"`
	Engines     Engines       `json:"engines"`
	Main        string        `json:"main"`
	Activation  []string      `json:"activation"`
	Permissions []string      `json:"permissions"`
	Contributes Contributions `json:"contributes"`

	// Dir is the plugin's directory. It is not part of the manifest.
	Dir   string           `json:"-"`
	Perms []api.Permission `json:"-"`
	// Localized holds the per-language message tables, when the package ships
	// locales/*.json; Locale is the one Load resolved against.
	Localized map[string]map[string]string `json:"-"`
	Locale    string                       `json:"-"`
}

// Engines declares what the plugin needs from the host. The app field carries a
// version constraint such as ">=2.0"; api is the ABI major version.
type Engines struct {
	App string `json:"veylo"`
	API int    `json:"api"`
}

// Contributions is everything the host registers without running plugin code.
type Contributions struct {
	Tools      []Tool               `json:"tools,omitempty"`
	Commands   []Command            `json:"commands,omitempty"`
	Slots      []Slot               `json:"slots,omitempty"`
	Settings   map[string]Setting   `json:"settings,omitempty"`
	Skills     []string             `json:"skills,omitempty"`
	Agents     []string             `json:"agents,omitempty"`
	Themes     []string             `json:"themes,omitempty"`
	MCPServers map[string]MCPServer `json:"mcpServers,omitempty"`
	Hooks      []string             `json:"hooks,omitempty"`
}

type Tool struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Effects     []string `json:"effects"`
	Access      []Access `json:"access,omitempty"`
	// Schema is a path to a JSON Schema file, relative to the plugin directory.
	Schema string `json:"schema"`
	// Concurrent lets the host run calls of this tool in parallel.
	Concurrent bool `json:"concurrent,omitempty"`
	Deferred   bool `json:"deferred,omitempty"`
}

// Access declares one resource the tool touches.
type Access struct {
	Key  string `json:"key"`
	Mode string `json:"mode"` // read or write
}

type Command struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Slot is one UI contribution. Slots are declared in the manifest so the host
// can show the panel tab before the plugin is activated.
type Slot struct {
	Slot  string `json:"slot"`
	ID    string `json:"id"`
	Title string `json:"title"`
	Group string `json:"group,omitempty"`
	Rank  int    `json:"rank,omitempty"`
	When  string `json:"when,omitempty"`
}

// Setting is one setting the plugin declares. The host creates and persists it;
// the plugin reads the values at activation.
type Setting struct {
	Type        string   `json:"type"` // string, int, bool, enum
	Default     any      `json:"default,omitempty"`
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	Values      []string `json:"values,omitempty"`
}

// MCPServer is an MCP server the plugin declares. The host's MCP supervisor
// starts it, so a manifest-only plugin can extend the model without shipping
// wasm.
type MCPServer struct {
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	URL     string            `json:"url,omitempty"`
}

// Options are the host's rules for this install. The host fills them from its
// own version and slot table; the package itself knows neither.
type Options struct {
	// SupportedAPI is the ABI version the host implements.
	SupportedAPI int
	// AppVersion is the running build, checked against engines.veylo.
	AppVersion string
	// PublicSlots lists the slot IDs a plugin may contribute to.
	PublicSlots []string
	// ValidateWhen compiles a When expression. The host passes the slot
	// registry's parser so the manifest gate and the registry agree on the
	// grammar; when nil, only the character and parenthesis check runs.
	ValidateWhen func(string) error
	// Locale selects the message table for visible strings. Empty falls back
	// to en, then zh-Hans.
	Locale string
}

func Load(dir string, o Options) (*Plugin, error) {
	data, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", FileName, err)
	}
	p, err := Parse(data)
	if err != nil {
		return nil, err
	}
	p.Dir = dir
	if err := p.Validate(o); err != nil {
		return nil, err
	}
	p.Localized = loadLocales(dir)
	p.Locale = o.Locale
	for i := range p.Contributes.Slots {
		p.Contributes.Slots[i].Title = p.localize(p.Contributes.Slots[i].Title)
	}
	for i := range p.Contributes.Commands {
		p.Contributes.Commands[i].Title = p.localize(p.Contributes.Commands[i].Title)
	}
	p.Name = p.localize(p.Name)
	p.Description = p.localize(p.Description)
	return p, nil
}

// Parse decodes a manifest without resolving anything against the disk.
func Parse(data []byte) (*Plugin, error) {
	var p Plugin
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("parse %s: %w", FileName, err)
	}
	return &p, nil
}

// The patterns are functions rather than package variables: the architecture
// guard forbids mutable package state, and compiling five small expressions per
// install is not worth an exception.
func idPattern() *regexp.Regexp {
	return regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z0-9][a-z0-9-]*)+$`)
}

func toolPattern() *regexp.Regexp { return regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`) }

func settingPattern() *regexp.Regexp {
	return regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z0-9][a-z0-9_-]*)+$`)
}

func mcpPattern() *regexp.Regexp { return regexp.MustCompile(`^[a-z0-9-]{1,24}$`) }

func versionPattern() *regexp.Regexp { return regexp.MustCompile(`^\d+\.\d+\.\d+$`) }

// Validate checks every field and every contribution. It is the install gate:
// a manifest that fails here is never registered.
func (p *Plugin) Validate(o Options) error {
	var errs []string
	add := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }

	if !idPattern().MatchString(p.ID) {
		add("id %q must look like acme.github: lowercase segments separated by dots", p.ID)
	}
	if len(p.ID) > 64 {
		add("id is longer than 64 characters")
	}
	if strings.TrimSpace(p.Name) == "" {
		add("name is required")
	}
	if !versionPattern().MatchString(p.Version) {
		add("version %q must be major.minor.patch", p.Version)
	}
	if p.Engines.API != o.SupportedAPI {
		add("engines.api is %d; this host implements %d", p.Engines.API, o.SupportedAPI)
	}
	if p.Engines.App != "" && o.AppVersion != "" {
		if ok, err := Satisfies(o.AppVersion, p.Engines.App); err != nil {
			add("engines.veylo %q: %v", p.Engines.App, err)
		} else if !ok {
			add("plugin needs app %s; this build is %s", p.Engines.App, o.AppVersion)
		}
	}

	seen := map[string]bool{}
	for _, raw := range p.Permissions {
		perm, err := api.ParsePermission(raw)
		if err != nil {
			add("%v", err)
			continue
		}
		if perm.Kind == "net" && perm.Arg == "*" {
			add("permission %q is too broad; name the hosts", raw)
		}
		if seen[raw] {
			add("permission %q is listed twice", raw)
		}
		seen[raw] = true
		p.Perms = append(p.Perms, perm)
	}

	if p.Main != "" {
		if !strings.HasSuffix(p.Main, ".wasm") {
			add("main %q must be a .wasm file", p.Main)
		}
		if p.Dir != "" {
			if _, err := os.Stat(filepath.Join(p.Dir, p.Main)); err != nil {
				add("main %q: %v", p.Main, err)
			}
		}
	}
	hasCode := p.Main != ""
	if !hasCode && (len(p.Contributes.Tools) > 0 || len(p.Contributes.Commands) > 0 ||
		len(p.Contributes.Slots) > 0 || len(p.Contributes.Hooks) > 0) {
		add("tools, commands, panels and hooks need main; a manifest-only plugin may declare settings, skills, agents, themes and MCP servers")
	}

	if slug := lastIDPart(p.ID); slug == "mcp" || builtinToolNames()[slug] {
		add("plugin id ends with the reserved slug %q", slug)
	}
	if len(p.Contributes.Tools) > 0 && !p.hasPerm(api.PermAgentTools) {
		add("tools need the agent:tools permission")
	}
	toolNames := map[string]bool{}
	for _, tool := range p.Contributes.Tools {
		if !toolPattern().MatchString(tool.Name) {
			add("tool name %q must be lowercase with underscores", tool.Name)
		}
		if toolNames[tool.Name] {
			add("tool %q is declared twice", tool.Name)
		}
		toolNames[tool.Name] = true
		if strings.TrimSpace(tool.Description) == "" {
			add("tool %q has no description", tool.Name)
		}
		if len(tool.Effects) == 0 {
			add("tool %q declares no effects", tool.Name)
		}
		for _, e := range tool.Effects {
			if !contains(api.ToolEffects, e) {
				add("tool %q: unknown effect %q", tool.Name, e)
			}
			if e == api.EffectOutside && !p.hasPerm(api.PermFSWriteWorkspace) {
				add("tool %q claims outside effects without fs:write:workspace", tool.Name)
			}
		}
		for _, a := range tool.Access {
			if strings.TrimSpace(a.Key) == "" {
				add("tool %q has an access entry without a key", tool.Name)
			}
			if a.Mode != "read" && a.Mode != "write" {
				add("tool %q: access mode %q must be read or write", tool.Name, a.Mode)
			}
		}
		if tool.Schema == "" {
			add("tool %q has no schema file", tool.Name)
			continue
		}
		if p.Dir != "" {
			path, err := safeJoin(p.Dir, tool.Schema)
			if err != nil {
				add("tool %q schema: %v", tool.Name, err)
				continue
			}
			data, err := os.ReadFile(path)
			if err != nil {
				add("tool %q schema: %v", tool.Name, err)
				continue
			}
			var schema map[string]any
			if err := json.Unmarshal(data, &schema); err != nil {
				add("tool %q schema is not a JSON object: %v", tool.Name, err)
			}
		}
	}

	if len(p.Contributes.Commands) > 0 && !p.hasPerm(api.PermUICommands) {
		add("commands need the ui:commands permission")
	}
	commandIDs := map[string]bool{}
	for _, cmd := range p.Contributes.Commands {
		if !strings.HasPrefix(cmd.ID, p.ID+".") || !settingPattern().MatchString(cmd.ID) {
			add("command id %q must start with %s.", cmd.ID, p.ID)
		}
		if commandIDs[cmd.ID] {
			add("command %q is declared twice", cmd.ID)
		}
		commandIDs[cmd.ID] = true
		if strings.TrimSpace(cmd.Title) == "" {
			add("command %q has no title", cmd.ID)
		}
	}

	if len(p.Contributes.Slots) > 0 && !p.hasPerm(api.PermUIPanel) {
		add("slots need the ui:panel permission")
	}
	slotIDs := map[string]bool{}
	for _, s := range p.Contributes.Slots {
		if !contains(o.PublicSlots, s.Slot) {
			add("slot %q is not open to plugins", s.Slot)
		}
		if !strings.HasPrefix(s.ID, p.ID+".") {
			add("slot contribution id %q must start with %s.", s.ID, p.ID)
		}
		if slotIDs[s.ID] {
			add("slot contribution %q is declared twice", s.ID)
		}
		slotIDs[s.ID] = true
		if s.Slot == api.SlotDockPanel && strings.TrimSpace(s.Title) == "" {
			add("panel %q has no title", s.ID)
		}
		if strings.TrimSpace(s.When) != "" {
			check := o.ValidateWhen
			if check == nil {
				check = CheckWhen
			}
			if err := check(s.When); err != nil {
				add("panel %q when: %v", s.ID, err)
			}
		}
	}

	for key, setting := range p.Contributes.Settings {
		if !settingPattern().MatchString(key) || !strings.HasPrefix(key, p.ID+".") {
			add("setting %q must start with %s.", key, p.ID)
		}
		switch setting.Type {
		case "string", "int", "bool":
		case "enum":
			if len(setting.Values) == 0 {
				add("setting %q is an enum without values", key)
			}
		default:
			add("setting %q has unknown type %q", key, setting.Type)
		}
	}

	for _, pattern := range append(append(append([]string{}, p.Contributes.Skills...), p.Contributes.Agents...), p.Contributes.Themes...) {
		if err := checkGlob(pattern); err != nil {
			add("%v", err)
		}
	}

	for name, server := range p.Contributes.MCPServers {
		if !mcpPattern().MatchString(name) {
			add("mcp server %q must match [a-z0-9-]{1,24}", name)
		}
		if (server.Command == "") == (server.URL == "") {
			add("mcp server %q needs exactly one of command and url", name)
		}
		if server.URL != "" && !strings.HasPrefix(server.URL, "http://") && !strings.HasPrefix(server.URL, "https://") {
			add("mcp server %q url must be http(s)", name)
		}
	}

	if len(p.Contributes.Hooks) > 0 && !p.hasPerm(api.PermAgentHooks) {
		add("hooks need the agent:hooks permission")
	}
	for _, event := range p.Contributes.Hooks {
		if !contains(api.HookEvents, event) {
			add("hook event %q is not a lifecycle point", event)
		}
	}

	if len(errs) > 0 {
		sort.Strings(errs)
		return fmt.Errorf("%s: %s", p.ID, strings.Join(errs, "; "))
	}
	return nil
}

func (p *Plugin) hasPerm(perm string) bool {
	for _, got := range p.Permissions {
		if got == perm {
			return true
		}
	}
	return false
}

// Allows reports whether the manifest grants perm.
func (p *Plugin) Allows(perm string) bool {
	return p.hasPerm(perm)
}

func (p *Plugin) AllowsHost(host string) bool {
	for _, perm := range p.Perms {
		if perm.AllowsHost(host) {
			return true
		}
	}
	return false
}

func (p *Plugin) ToolSchema(name string) (json.RawMessage, error) {
	for _, tool := range p.Contributes.Tools {
		if tool.Name != name {
			continue
		}
		path, err := safeJoin(p.Dir, tool.Schema)
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return data, nil
	}
	return nil, fmt.Errorf("plugin %s declares no tool %q", p.ID, name)
}

func (p *Plugin) ResourcePaths(pattern string) []string {
	matches, err := filepath.Glob(filepath.Join(p.Dir, filepath.FromSlash(pattern)))
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		rel, err := filepath.Rel(p.Dir, m)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

// localize resolves %key% through the package's message tables, falling back to
// the key; choosing the app's locale is a UI concern.
func (p *Plugin) localize(text string) string {
	if len(text) < 2 || !strings.HasPrefix(text, "%") || !strings.HasSuffix(text, "%") {
		return text
	}
	key := strings.Trim(text, "%")
	langs := []string{"en", "zh-Hans"}
	if p.Locale != "" {
		langs = append([]string{p.Locale}, langs...)
	}
	for _, lang := range langs {
		if value, ok := p.Localized[lang][key]; ok && value != "" {
			return value
		}
	}
	return key
}

// loadLocales ignores a broken file because the manifest's default text remains
// usable.
func loadLocales(dir string) map[string]map[string]string {
	out := map[string]map[string]string{}
	matches, _ := filepath.Glob(filepath.Join(dir, "locales", "*.json"))
	for _, path := range matches {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var table map[string]string
		if json.Unmarshal(data, &table) != nil {
			continue
		}
		lang := strings.TrimSuffix(filepath.Base(path), ".json")
		out[lang] = table
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// safeJoin joins rel to root, refusing absolute paths and escapes.
func safeJoin(root, rel string) (string, error) {
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("path %q must be relative", rel)
	}
	path := filepath.Join(root, filepath.FromSlash(rel))
	check, err := filepath.Rel(root, path)
	if err != nil || strings.HasPrefix(check, "..") {
		return "", fmt.Errorf("path %q escapes the plugin directory", rel)
	}
	return path, nil
}

func checkGlob(pattern string) error {
	if filepath.IsAbs(pattern) || strings.HasPrefix(pattern, "/") {
		return fmt.Errorf("resource pattern %q must be relative", pattern)
	}
	for _, part := range strings.Split(filepath.ToSlash(pattern), "/") {
		if part == ".." {
			return fmt.Errorf("resource pattern %q escapes the plugin directory", pattern)
		}
	}
	return nil
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// CheckWhen does the syntax check possible without importing the slot registry;
// the host compiles the expression when it registers the contribution.
func CheckWhen(expr string) error {
	for _, r := range expr {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.', r == '_', r == ' ', r == '&', r == '|', r == '!', r == '=', r == '(', r == ')':
		default:
			return fmt.Errorf("unexpected character %q", r)
		}
	}
	if strings.Count(expr, "(") != strings.Count(expr, ")") {
		return fmt.Errorf("unbalanced parentheses")
	}
	return nil
}

// builtinToolNames are the model-facing names of the builtin tools. A plugin
// slug may not be one of them, because its tools would shadow or be shadowed by
// a builtin name.
func builtinToolNames() map[string]bool {
	return map[string]bool{
		"read": true, "write": true, "edit": true, "shell": true, "glob": true,
		"grep": true, "fetch": true, "skill": true, "memory": true, "task": true,
		"ask": true, "plan": true, "todo": true,
	}
}

func lastIDPart(id string) string {
	if i := strings.LastIndexByte(id, '.'); i >= 0 {
		return id[i+1:]
	}
	return id
}
