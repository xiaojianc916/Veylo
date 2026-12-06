// Package workspace owns opened folders: their trust state, file tree, file
// previews, Git status/diff and the non-interactive command runner.
//
// Reading is always allowed; running commands requires a trusted workspace,
// because an untrusted folder may contain configuration that the user has not
// reviewed. Paths are resolved through symlinks and must stay inside the root.
package workspace

import (
	"context"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"veylo/internal/base/bus"
	"veylo/internal/base/db"
	"veylo/internal/contract"
	wsview "veylo/internal/features/workspace/view"
	"veylo/internal/kit/errs"
	"veylo/internal/workbench"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Migrations returns this module's tables.
func Migrations() []db.Migration {
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		panic(err)
	}
	var out []db.Migration
	for _, e := range entries {
		data, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			panic(err)
		}
		out = append(out, db.Migration{
			Module: "workspace", Version: len(out) + 1, Name: e.Name(), SQL: string(data),
		})
	}
	return out
}

// Workspace is one opened folder.
type Workspace struct {
	ID        contract.WorkspaceID
	Root      string
	Name      string
	Trusted   bool
	IsGit     bool
	Branch    string
	OpenedAt  time.Time
	CreatedAt time.Time
}

// Info converts to the cross-feature description.
func (w Workspace) Info() contract.WorkspaceInfo {
	return contract.WorkspaceInfo{
		ID: w.ID, Root: w.Root, Name: w.Name, Trusted: w.Trusted,
		IsGit: w.IsGit, Branch: w.Branch,
	}
}

// Deps are the module's collaborators.
type Deps struct {
	DB  *db.DB
	Bus *bus.Bus
	// Dock renders this module's dock panes. The app owns the view state, so
	// it supplies the model; the module owns the contributions.
	Dock func() *wsview.Model
}

// Module is the workspace feature.
type Module struct {
	deps Deps
}

// New returns the module.
func New(deps Deps) *Module { return &Module{deps: deps} }

// Name implements the module contract.
func (m *Module) Name() string { return "workspace" }

// Migrations implements the module contract.
func (m *Module) Migrations() []db.Migration { return Migrations() }

// Contribute registers the file, review and terminal panes of the dock.
func (m *Module) Contribute(r *workbench.Registry) {
	if m.deps.Dock == nil {
		return
	}
	add := func(id, title, iconName string, rank int, render func(*wsview.Model, *ui.Context) ui.Element) {
		_ = r.Add(workbench.Contribution{
			ID: id, Slot: contract.SlotDockPanel, Title: title, Icon: iconName, Rank: rank,
			When: "dock.surface", Source: workbench.Builtin,
			Render: func(c *ui.Context, sc workbench.SlotContext) ui.Element {
				return render(m.deps.Dock(), c)
			},
		})
	}
	add("workspace.dock.files", wsview.DockTitleFiles(), "folder", 20, (*wsview.Model).DockFiles)
	add("workspace.dock.review", wsview.DockTitleReview(), "git-diff", 30, (*wsview.Model).DockReview)
	add("workspace.dock.terminal", wsview.DockTitleTerminal(), "terminal", 40, (*wsview.Model).DockTerminal)
}

// Start implements the module contract.
func (m *Module) Start(context.Context) error { return nil }

// Stop implements the module contract.
func (m *Module) Stop(context.Context) error { return nil }

// Open canonicalizes root, records it and returns the workspace. Trust is
// preserved for a known root and defaults to false for a new one.
func (m *Module) Open(ctx context.Context, root string) (Workspace, error) {
	abs, err := canonicalRoot(root)
	if err != nil {
		return Workspace{}, err
	}
	existing, err := m.byRoot(ctx, abs)
	if err == nil {
		existing.IsGit, existing.Branch = gitInfo(ctx, abs)
		existing.OpenedAt = time.Now()
		_ = m.save(ctx, existing)
		return existing, nil
	}
	if !errs.Is(err, errs.ErrNotFound) {
		return Workspace{}, err
	}
	w := Workspace{
		ID: contract.NewWorkspaceID(), Root: abs, Name: filepath.Base(abs),
		Trusted: false, OpenedAt: time.Now(), CreatedAt: time.Now(),
	}
	w.IsGit, w.Branch = gitInfo(ctx, abs)
	if err := m.save(ctx, w); err != nil {
		return Workspace{}, err
	}
	if m.deps.Bus != nil {
		bus.Publish(m.deps.Bus, contract.WorkspaceOpened{Workspace: w.Info(), At: time.Now()})
	}
	return w, nil
}

// List returns opened workspaces, most recent first.
func (m *Module) List(ctx context.Context) ([]Workspace, error) {
	rows, err := m.deps.DB.Read().QueryContext(ctx,
		`SELECT id, root, name, trusted, is_git, branch, last_opened, created_at
		 FROM workspaces ORDER BY last_opened DESC`)
	if err != nil {
		return nil, db.Classify(err)
	}
	defer rows.Close()
	var out []Workspace
	for rows.Next() {
		w, err := scanWorkspace(rows)
		if err != nil {
			return nil, db.Classify(err)
		}
		out = append(out, w)
	}
	return out, db.Classify(rows.Err())
}

// Get returns a workspace by ID.
func (m *Module) Get(ctx context.Context, id contract.WorkspaceID) (Workspace, error) {
	row := m.deps.DB.Read().QueryRowContext(ctx,
		`SELECT id, root, name, trusted, is_git, branch, last_opened, created_at
		 FROM workspaces WHERE id = ?`, string(id))
	w, err := scanWorkspace(row)
	if err != nil {
		return Workspace{}, db.Classify(err)
	}
	return w, nil
}

// Workspace implements contract.WorkspaceReader.
func (m *Module) Workspace(ctx context.Context, id contract.WorkspaceID) (contract.WorkspaceInfo, error) {
	w, err := m.Get(ctx, id)
	if err != nil {
		return contract.WorkspaceInfo{}, err
	}
	return w.Info(), nil
}

// ActiveWorkspace implements contract.WorkspaceReader: the most recently
// opened folder.
func (m *Module) ActiveWorkspace(ctx context.Context) (contract.WorkspaceInfo, bool) {
	list, err := m.List(ctx)
	if err != nil || len(list) == 0 {
		return contract.WorkspaceInfo{}, false
	}
	return list[0].Info(), true
}

// Inside implements contract.PathGuard: the path, after following symlinks,
// must stay inside the workspace root.
func (m *Module) Inside(ctx context.Context, id contract.WorkspaceID, path string) (bool, error) {
	w, err := m.Get(ctx, id)
	if err != nil {
		return false, err
	}
	abs, err := safeJoin(w.Root, path)
	if err != nil {
		return false, nil
	}
	rel, err := filepath.Rel(w.Root, abs)
	if err != nil {
		return false, nil
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)), nil
}

// SetTrusted updates the trust flag and publishes the change.
func (m *Module) SetTrusted(ctx context.Context, id contract.WorkspaceID, trusted bool) error {
	w, err := m.Get(ctx, id)
	if err != nil {
		return err
	}
	w.Trusted = trusted
	if err := m.save(ctx, w); err != nil {
		return err
	}
	if m.deps.Bus != nil {
		bus.Publish(m.deps.Bus, contract.WorkspaceTrustChanged{Workspace: id, Trusted: trusted, At: time.Now()})
	}
	return nil
}

func (m *Module) byRoot(ctx context.Context, root string) (Workspace, error) {
	row := m.deps.DB.Read().QueryRowContext(ctx,
		`SELECT id, root, name, trusted, is_git, branch, last_opened, created_at
		 FROM workspaces WHERE root = ?`, root)
	w, err := scanWorkspace(row)
	if err != nil {
		return Workspace{}, db.Classify(err)
	}
	return w, nil
}

func (m *Module) save(ctx context.Context, w Workspace) error {
	_, err := m.deps.DB.Write().ExecContext(ctx,
		`INSERT INTO workspaces (id, root, name, trusted, is_git, branch, last_opened, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		  name = excluded.name, trusted = excluded.trusted, is_git = excluded.is_git,
		  branch = excluded.branch, last_opened = excluded.last_opened`,
		string(w.ID), w.Root, w.Name, boolInt(w.Trusted), boolInt(w.IsGit), w.Branch,
		w.OpenedAt.Unix(), w.CreatedAt.Unix())
	return db.Classify(err)
}

type scanner interface{ Scan(dest ...any) error }

func scanWorkspace(s scanner) (Workspace, error) {
	var w Workspace
	var id, root, name, branch string
	var trusted, isGit int
	var opened, created int64
	if err := s.Scan(&id, &root, &name, &trusted, &isGit, &branch, &opened, &created); err != nil {
		return Workspace{}, err
	}
	w.ID = contract.WorkspaceID(id)
	w.Root, w.Name, w.Branch = root, name, branch
	w.Trusted = trusted != 0
	w.IsGit = isGit != 0
	w.OpenedAt = time.Unix(opened, 0)
	w.CreatedAt = time.Unix(created, 0)
	return w, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// canonicalRoot resolves a folder to an absolute path with symlinks resolved.
func canonicalRoot(root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", errs.Newf(errs.ErrInvalid, "workspace root is empty")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("workspace %s: %w", root, err)
	}
	if !info.IsDir() {
		return "", errs.Newf(errs.ErrInvalid, "%s is not a directory", root)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	return filepath.Clean(abs), nil
}

// safeJoin resolves rel under root, following symlinks when the target exists,
// and rejects anything that escapes the root.
func safeJoin(root, rel string) (string, error) {
	if root == "" {
		return "", errs.Newf(errs.ErrInvalid, "workspace has no root")
	}
	rel = strings.TrimPrefix(filepath.ToSlash(rel), "/")
	abs := filepath.Join(root, filepath.FromSlash(rel))
	abs = filepath.Clean(abs)
	inside := func(p string) bool {
		r, err := filepath.Rel(root, p)
		return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
	}
	if !inside(abs) {
		return "", errs.Newf(errs.ErrDenied, "path %s is outside the workspace", rel)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		if !inside(resolved) {
			return "", errs.Newf(errs.ErrDenied, "path %s resolves outside the workspace", rel)
		}
		return resolved, nil
	}
	return abs, nil
}

// sortEntries orders directories first, then names.
func sortEntries(entries []Entry) {
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Dir != entries[j].Dir {
			return entries[i].Dir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
}
