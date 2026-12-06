// Command archcheck enforces the architecture rules of the v2 plan.
//
// It loads every package of the main module, checks the dependency table layer
// by layer, inspects syntax for token literals, locale ownership and
// package-level state, and compares the result with a baseline of known
// violations inherited from the pre-refactor code. New violations fail the
// command; as phases complete, entries are removed from the baseline, and
// `-strict` (used from the final phase on) ignores it entirely.
//
// Run:
//
//	go run ./scripts/archcheck
//	go run ./scripts/archcheck -write-baseline
//	go run ./scripts/archcheck -strict
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

const modulePath = "veylo"

// violation is one rule break.
type violation struct {
	Pkg    string `json:"package"`
	Rule   string `json:"rule"`
	Target string `json:"target"`
}

// baselineFile is the on-disk record of tolerated violations.
type baselineFile struct {
	Comment    string      `json:"comment"`
	Suppressed []violation `json:"suppressed"`
}

func main() {
	writeBaseline := flag.Bool("write-baseline", false, "rewrite the baseline from the current violations")
	strict := flag.Bool("strict", false, "ignore the baseline; fail on any violation")
	flag.Parse()

	root, err := findModuleRoot()
	if err != nil {
		fail(err)
	}
	vs, err := check(root)
	if err != nil {
		fail(err)
	}
	sortViolations(vs)

	baselinePath := filepath.Join(root, "scripts", "archcheck", "baseline.json")
	if *writeBaseline {
		if err := writeBaselineFile(baselinePath, vs); err != nil {
			fail(err)
		}
		fmt.Printf("archcheck: wrote %d suppressed violations to %s\n", len(vs), baselinePath)
		return
	}

	tolerated, err := readBaseline(baselinePath)
	if err != nil {
		fail(err)
	}
	var fresh []violation
	suppressed := 0
	for _, v := range vs {
		if !*strict && tolerated[key(v)] {
			suppressed++
			continue
		}
		fresh = append(fresh, v)
	}

	// Report stale baseline entries: their code has been fixed or removed, and
	// the entry must go so the baseline does not drift.
	stale := 0
	if !*strict {
		present := make(map[string]bool, len(vs))
		for _, v := range vs {
			present[key(v)] = true
		}
		for k := range tolerated {
			if !present[k] {
				stale++
			}
		}
	}

	for _, v := range fresh {
		fmt.Printf("%s: %s → %s\n", v.Pkg, v.Rule, v.Target)
	}
	fmt.Printf("archcheck: %d new violations, %d suppressed by the baseline, %d stale entries\n", len(fresh), suppressed, stale)
	if len(fresh) > 0 {
		os.Exit(1)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "archcheck:", err)
	os.Exit(2)
}

func sortViolations(vs []violation) {
	sort.Slice(vs, func(i, j int) bool {
		if vs[i].Pkg != vs[j].Pkg {
			return vs[i].Pkg < vs[j].Pkg
		}
		if vs[i].Rule != vs[j].Rule {
			return vs[i].Rule < vs[j].Rule
		}
		return vs[i].Target < vs[j].Target
	})
}

func key(v violation) string { return v.Pkg + "\x00" + v.Rule + "\x00" + v.Target }

func findModuleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no go.mod above %s", dir)
		}
		dir = parent
	}
}

func readBaseline(path string) (map[string]bool, error) {
	out := map[string]bool{}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, err
	}
	var b baselineFile
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	for _, v := range b.Suppressed {
		out[key(v)] = true
	}
	return out, nil
}

func writeBaselineFile(path string, vs []violation) error {
	b := baselineFile{
		Comment: "Known violations inherited from the pre-refactor code. " +
			"Remove entries as each migration phase completes; the final phase deletes this file and runs archcheck -strict.",
		Suppressed: vs,
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// check loads the module and applies every rule.
func check(root string) ([]violation, error) {
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedImports |
			packages.NeedDeps | packages.NeedSyntax | packages.NeedModule,
		Dir:   root,
		Tests: false,
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, fmt.Errorf("load packages: %w", err)
	}
	if packages.PrintErrors(pkgs) > 0 {
		return nil, fmt.Errorf("packages contain errors")
	}
	var out []violation
	for _, pkg := range pkgs {
		if pkg.Module == nil || pkg.Module.Path != modulePath {
			continue
		}
		out = append(out, checkImports(pkg)...)
		out = append(out, checkFiles(pkg)...)
	}
	return out, nil
}

// isStd reports whether path is a standard-library import: its first segment
// has no dot and it does not belong to this module. The module path itself has
// no dot, so without the second check every internal import would look
// standard.
func isStd(path string) bool {
	if path == modulePath || strings.HasPrefix(path, modulePath+"/") {
		return false
	}
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}

func hasPrefix(path string, prefixes ...string) bool {
	for _, p := range prefixes {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}

// layerOf classifies a package path.
func layerOf(pkg string) string {
	switch {
	case pkg == "veylo/internal/kit", strings.HasPrefix(pkg, "veylo/internal/kit/"):
		return "kit"
	case pkg == "veylo/internal/base", strings.HasPrefix(pkg, "veylo/internal/base/"):
		return "base"
	case pkg == "veylo/internal/contract":
		return "contract"
	case pkg == "veylo/internal/locales":
		return "locales"
	case pkg == "veylo/internal/agent", strings.HasPrefix(pkg, "veylo/internal/agent/"):
		return "agent"
	case pkg == "veylo/internal/ui", strings.HasPrefix(pkg, "veylo/internal/ui/"):
		return "ui"
	case pkg == "veylo/internal/workbench", strings.HasPrefix(pkg, "veylo/internal/workbench/"):
		return "workbench"
	case pkg == "veylo/internal/plugin/view", strings.HasPrefix(pkg, "veylo/internal/plugin/view/"):
		return "plugin-view"
	case pkg == "veylo/internal/plugin", strings.HasPrefix(pkg, "veylo/internal/plugin/"):
		return "plugin"
	case strings.HasPrefix(pkg, "veylo/internal/features/"):
		return "feature"
	case strings.HasPrefix(pkg, "veylo/internal/bundled/"):
		return "bundled"
	case pkg == "veylo/internal/app", strings.HasPrefix(pkg, "veylo/internal/app/"):
		return "app"
	case strings.HasPrefix(pkg, "veylo/cmd/"):
		return "cmd"
	case strings.HasPrefix(pkg, "veylo/scripts/"):
		return "scripts"
	}
	return "other"
}

// checkImports applies the dependency table to one package.
func checkImports(pkg *packages.Package) []violation {
	var out []violation
	layer := layerOf(pkg.PkgPath)
	if layer == "scripts" || layer == "cmd" || layer == "app" || layer == "other" {
		// The composition root may see everything; main and tooling are not
		// part of the layered architecture.
		return nil
	}
	for path := range pkg.Imports {
		if ok, rule := importAllowed(layer, pkg.PkgPath, path); !ok {
			out = append(out, violation{Pkg: pkg.PkgPath, Rule: rule, Target: path})
		}
	}
	out = append(out, checkAgentRoot(pkg, layer)...)
	return out
}

// importAllowed decides one import edge.
func importAllowed(layer, pkg, imp string) (bool, string) {
	if isStd(imp) {
		return true, ""
	}
	m := modulePath
	switch layer {
	case "kit":
		return strings.HasPrefix(imp, m+"/internal/kit/") || strings.HasPrefix(imp, "internal/"), "kit-purity"

	case "base":
		if hasPrefix(imp, m+"/internal/kit", m+"/internal/base") || imp == "modernc.org/sqlite" {
			return true, ""
		}
		// x/sys provides the process-tree primitives (Job Objects) and only
		// base/proc needs it.
		if strings.HasPrefix(imp, "golang.org/x/sys") {
			return strings.HasPrefix(pkg, m+"/internal/base/proc"), "base-layer"
		}
		// mygo is allowed only where the platform API is the point.
		if strings.HasPrefix(imp, "github.com/egoist/mygo") &&
			(strings.HasPrefix(pkg, m+"/internal/base/secret") || strings.HasPrefix(pkg, m+"/internal/base/proc")) {
			return true, ""
		}
		return false, "base-layer"

	case "contract":
		return hasPrefix(imp, m+"/internal/kit"), "contract-purity"

	case "locales":
		// The generated catalog imports mygo's own translated control
		// strings, which is the one dependency the plan allows besides i18n.
		return imp == "github.com/egoist/mygo/i18n" ||
			strings.HasPrefix(imp, "github.com/egoist/mygo/locales/"), "locales-purity"

	case "agent":
		if imp == m+"/internal/agent" {
			return false, "agent-root"
		}
		if hasPrefix(imp, m+"/internal/agent", m+"/internal/kit", m+"/internal/contract") {
			return true, ""
		}
		if strings.HasPrefix(imp, "github.com/egoist/mygo") || imp == "database/sql" || strings.HasPrefix(imp, m+"/internal/") {
			return false, "agent-purity"
		}
		return true, "" // small pure libraries such as a shell parser

	case "ui":
		if hasPrefix(imp, m+"/internal/ui", m+"/internal/kit", m+"/internal/contract", m+"/internal/locales") {
			return true, ""
		}
		if hasPrefix(imp, "github.com/egoist/mygo/ui", "github.com/egoist/mygo/i18n") {
			return true, ""
		}
		return false, "ui-purity"

	case "workbench":
		if hasPrefix(imp, m+"/internal/ui", m+"/internal/base", m+"/internal/contract",
			m+"/internal/locales", m+"/internal/kit", m+"/internal/workbench") {
			return true, ""
		}
		if strings.HasPrefix(imp, "github.com/egoist/mygo") {
			return true, ""
		}
		return false, "workbench-layer"

	case "plugin-view":
		// This is the one package that may see both the plugin host and the
		// widget toolkit (plan §6.2), so it is allowed the same mygo access as
		// the feature views.
		if hasPrefix(imp, m+"/internal/plugin", m+"/internal/workbench", m+"/internal/ui",
			m+"/sdk", m+"/internal/locales", m+"/internal/kit", m+"/internal/contract",
			m+"/internal/base") || strings.HasPrefix(imp, "github.com/egoist/mygo") {
			return true, ""
		}
		return false, "plugin-view-layer"

	case "plugin":
		// The headless plugin host. Its own subpackages are the plugin system;
		// veylo/sdk is the ABI it implements; wazero is the sanctioned sandbox
		// (plan §6.1) and only plugin/wasm may import it.
		if hasPrefix(imp, m+"/internal/plugin", m+"/internal/agent", m+"/internal/base",
			m+"/internal/contract", m+"/internal/kit", m+"/sdk") {
			return true, ""
		}
		if strings.HasPrefix(imp, "github.com/tetratelabs/wazero") {
			return strings.HasPrefix(pkg, m+"/internal/plugin/wasm"), "plugin-headless"
		}
		return false, "plugin-headless"

	case "feature":
		if otherFeature(pkg, imp) {
			return false, "feature-isolation"
		}
		if strings.HasPrefix(imp, featureRoot(pkg)) {
			return true, ""
		}
		// A feature's own subpackage may import its parent module.
		if imp == strings.TrimSuffix(featureRoot(pkg), "/") {
			return true, ""
		}
		if hasPrefix(imp, m+"/internal/agent", m+"/internal/plugin/host", m+"/internal/plugin/manifest",
			m+"/internal/plugin/mcp", m+"/internal/plugin/grant", m+"/internal/workbench",
			m+"/internal/ui", m+"/internal/base", m+"/internal/contract", m+"/internal/locales",
			m+"/internal/kit") {
			return true, ""
		}
		if strings.HasPrefix(imp, "github.com/egoist/mygo") {
			return true, ""
		}
		return false, "feature-layer"

	case "bundled":
		if strings.HasPrefix(imp, m+"/internal/features") {
			return false, "bundled-no-features"
		}
		if strings.HasPrefix(imp, bundledRoot(pkg)) {
			return true, ""
		}
		if hasPrefix(imp, m+"/internal/agent", m+"/internal/plugin", m+"/internal/workbench",
			m+"/internal/ui", m+"/internal/base", m+"/internal/contract", m+"/internal/locales",
			m+"/internal/kit") {
			return true, ""
		}
		if strings.HasPrefix(imp, "github.com/egoist/mygo") {
			return true, ""
		}
		return false, "bundled-layer"
	}
	return true, ""
}

// featureRoot returns "veylo/internal/features/<name>/" for a package in a
// feature, so its own subpackages are always allowed.
func featureRoot(pkg string) string {
	const prefix = modulePath + "/internal/features/"
	rest := strings.TrimPrefix(pkg, prefix)
	name := strings.Split(rest, "/")[0]
	return prefix + name + "/"
}

// bundledRoot is the same for official bundled extensions.
func bundledRoot(pkg string) string {
	const prefix = modulePath + "/internal/bundled/"
	rest := strings.TrimPrefix(pkg, prefix)
	name := strings.Split(rest, "/")[0]
	return prefix + name + "/"
}

// otherFeature reports whether a features/X package imports features/Y.
func otherFeature(pkg, imp string) bool {
	const prefix = "veylo/internal/features/"
	if !strings.HasPrefix(pkg, prefix) || !strings.HasPrefix(imp, prefix) {
		return false
	}
	mine := strings.Split(strings.TrimPrefix(pkg, prefix), "/")[0]
	theirs := strings.Split(strings.TrimPrefix(imp, prefix), "/")[0]
	return mine != theirs
}

// checkAgentRoot enforces that agent subpackages never import the agent root.
func checkAgentRoot(pkg *packages.Package, layer string) []violation {
	if layer != "agent" || pkg.PkgPath == modulePath+"/internal/agent" {
		return nil
	}
	var out []violation
	for path := range pkg.Imports {
		if path == modulePath+"/internal/agent" {
			out = append(out, violation{Pkg: pkg.PkgPath, Rule: "agent-root", Target: path})
		}
	}
	return out
}

// checkFiles applies the syntax-level rules:
//   - token literals in feature/bundled/plugin-view code
//   - locale imports only from view/ui/workbench/app code
//   - locale functions must carry the package's prefix
//   - no init functions
//   - no package-level mutable variables (generated files exempt)
func checkFiles(pkg *packages.Package) []violation {
	layer := layerOf(pkg.PkgPath)
	if layer == "scripts" || layer == "cmd" {
		return nil
	}
	var out []violation
	if pkg.Imports[modulePath+"/internal/locales"] != nil && !localesAllowed(pkg.PkgPath) {
		out = append(out, violation{Pkg: pkg.PkgPath, Rule: "locales-gate", Target: "veylo/internal/locales"})
	}
	allowedLocalePrefixes := localePrefixes(pkg.PkgPath)
	seen := map[string]bool{}
	add := func(rule, target string) {
		k := rule + "\x00" + target
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, violation{Pkg: pkg.PkgPath, Rule: rule, Target: target})
	}

	for _, file := range pkg.Syntax {
		fileName := pkg.Fset.Position(file.Pos()).Filename
		generated := strings.HasSuffix(fileName, "_gen.go")
		uiAlias := importAlias(file, "github.com/egoist/mygo/ui")
		locAlias := importAlias(file, modulePath+"/internal/locales")
		baseName := filepath.Base(fileName)

		// Only top-level declarations count for init and package state; a local
		// var inside a function is fine.
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.Name == "init" && !generated {
					add("init", d.Name.Name)
				}
			case *ast.GenDecl:
				if d.Tok == token.VAR && !generated && !isBlankVar(d) && !isSentinelVar(d) &&
					!hasArchcheckExemption(d.Doc) && !isEmbedVar(d) {
					add("global-var", fmt.Sprintf("%s:%d", baseName, pkg.Fset.Position(d.Pos()).Line))
				}
			}
		}

		// Expression rules apply anywhere in the file.
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if ok {
				if (layer == "feature" || layer == "bundled" || layer == "plugin-view") &&
					uiAlias != "" && isIdent(sel.X, uiAlias) &&
					(sel.Sel.Name == "Hex" || sel.Sel.Name == "RGBA") {
					add("token-literal", "ui."+sel.Sel.Name)
				}
				if locAlias != "" && isIdent(sel.X, locAlias) && len(allowedLocalePrefixes) > 0 &&
					!hasLocalePrefix(sel.Sel.Name, allowedLocalePrefixes) {
					add("locales-prefix", sel.Sel.Name)
				}
			}
			lit, ok := n.(*ast.CompositeLit)
			if ok && (layer == "feature" || layer == "bundled" || layer == "plugin-view") {
				if tsel, ok := lit.Type.(*ast.SelectorExpr); ok && uiAlias != "" &&
					isIdent(tsel.X, uiAlias) &&
					(tsel.Sel.Name == "Color" || tsel.Sel.Name == "RGBA") {
					add("token-literal", "ui."+tsel.Sel.Name+"{...}")
				}
			}
			return true
		})
	}
	return out
}

// hasArchcheckExemption reports whether a declaration carries the explicit
// marker for state that must be package-level, such as the UI-thread token
// scope stack. The marker is reviewed like code: it is the only way to keep a
// package-level var.
func hasArchcheckExemption(doc *ast.CommentGroup) bool {
	if doc == nil {
		return false
	}
	for _, c := range doc.List {
		if strings.Contains(c.Text, "archcheck:ui-thread-state") {
			return true
		}
	}
	return false
}

// isEmbedVar reports whether a var declaration only holds embed.FS values,
// which are immutable and required by //go:embed.
func isEmbedVar(decl *ast.GenDecl) bool {
	for _, spec := range decl.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			return false
		}
		sel, ok := vs.Type.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "FS" {
			return false
		}
	}
	return true
}

// isBlankVar reports whether a var declaration only paints blank identifiers, as
// in `var _ io.Closer = (*T)(nil)` assertions.
func isBlankVar(decl *ast.GenDecl) bool {
	for _, spec := range decl.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			return false
		}
		for _, name := range vs.Names {
			if name.Name != "_" {
				return false
			}
		}
	}
	return true
}

// isSentinelVar reports whether a var declaration only defines error sentinels,
// the one package-level var convention the codebase keeps (var ErrX = errors.New…).
func isSentinelVar(decl *ast.GenDecl) bool {
	for _, spec := range decl.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			return false
		}
		for _, name := range vs.Names {
			if !strings.HasPrefix(name.Name, "Err") {
				return false
			}
		}
	}
	return true
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

// importAlias returns the name a file uses for an import path, or "" if the
// file does not import it.
func importAlias(file *ast.File, path string) string {
	for _, imp := range file.Imports {
		if imp.Path.Value != `"`+path+`"` {
			continue
		}
		if imp.Name != nil {
			return imp.Name.Name
		}
		parts := strings.Split(path, "/")
		return parts[len(parts)-1]
	}
	return ""
}

// localesAllowed implements "only view, ui, workbench, plugin/view and app".
func localesAllowed(pkg string) bool {
	switch layerOf(pkg) {
	case "ui", "workbench", "plugin-view", "app":
		return true
	case "feature", "bundled":
		// Settings packages are views too; the plan's boundary is "no copy in
		// domain code", and these packages only render. The preferences module
		// is the settings surface itself: its module code declares the settings
		// metadata and draws the custom pages, so its copy comes from the
		// catalog like a view's.
		return strings.Contains(pkg, "/view") || strings.HasSuffix(pkg, "/view") ||
			strings.Contains(pkg, "/settings") || pkg == modulePath+"/internal/features/preferences"
	}
	return false
}

// localePrefixes maps a package to the message prefixes it may call.
func localePrefixes(pkg string) []string {
	switch layerOf(pkg) {
	case "ui":
		return []string{"ds"}
	case "workbench":
		return []string{"wb"}
	case "plugin-view":
		return []string{"plug"}
	case "feature", "bundled":
		rest := strings.TrimPrefix(strings.TrimPrefix(pkg, modulePath+"/internal/features/"), modulePath+"/internal/bundled/")
		name := strings.Split(rest, "/")[0]
		switch name {
		case "conversation":
			return []string{"conv"}
		case "workspace":
			return []string{"ws"}
		case "models":
			return []string{"model"}
		case "automation":
			return []string{"auto"}
		case "integrations":
			return []string{"integ"}
		case "usage":
			return []string{"usage"}
		case "preferences":
			return []string{"pref"}
		case "workbuddy":
			return []string{"wb."} // bundled extensions own a prefix of their id
		}
	}
	return nil
}

// hasLocalePrefix checks the generated function name against the allowed
// prefixes. Names are CamelCase (ConvSend, WbClose); prefixes are lowercase.
func hasLocalePrefix(name string, prefixes []string) bool {
	lower := strings.ToLower(name)
	for _, p := range prefixes {
		if strings.HasPrefix(lower, strings.ReplaceAll(p, ".", "")) {
			return true
		}
	}
	return false
}
