package app

import (
	"context"
	"errors"

	"github.com/egoist/mygo/ui"

	"veylo/internal/features/workspace"
	workspaceview "veylo/internal/features/workspace/view"
	"veylo/internal/locales"
	"veylo/internal/ui/theme"
)

// ensureWorkspace loads the default workspace once per app session.
func (a *App) ensureWorkspace() {
	if a.wsLoaded || a.wsLoading || a.wsMod == nil {
		return
	}
	root := a.defaultWorkspace()
	if root == "" {
		a.wsLoaded = true
		a.wsView.Error = locales.WbNoDefaultWorkspace()
		return
	}
	a.wsLoading = true
	go func() {
		ctx := context.Background()
		ws, err := a.wsMod.Open(ctx, root)
		if err != nil {
			a.uiPost(func() {
				a.wsLoading = false
				a.wsLoaded = true
				a.wsView.Error = err.Error()
				a.invalidate()
			})
			return
		}
		entries, treeErr := a.wsMod.Entries(ctx, ws.Root, ".")
		status, _ := a.wsMod.GitStatus(ctx, ws.Root)
		a.uiPost(func() {
			a.wsLoading = false
			a.wsLoaded = true
			a.wsWorkspace = ws
			a.wsView.Root = ws.Root
			a.wsView.Name = ws.Name
			a.wsView.Trusted = ws.Trusted
			a.wsView.IsGit = ws.IsGit
			a.wsView.Branch = ws.Branch
			a.wsView.Error = ""
			if treeErr != nil {
				a.wsView.Error = treeErr.Error()
			} else {
				a.wsView.Entries = map[string][]workspaceview.Entry{".": convertEntries(entries)}
				a.wsView.Expanded = map[string]bool{}
			}
			a.applyGitStatus(status)
			a.invalidate()
		})
	}()
}

func convertEntries(entries []workspace.Entry) []workspaceview.Entry {
	out := make([]workspaceview.Entry, 0, len(entries))
	for _, e := range entries {
		out = append(out, workspaceview.Entry{Name: e.Name, Path: e.Path, Dir: e.Dir, Size: e.Size})
	}
	return out
}

func (a *App) applyGitStatus(status workspace.GitStatus) {
	a.wsView.IsGit = status.IsGit
	a.wsView.Branch = status.Branch
	a.wsView.ReviewFiles = a.wsView.ReviewFiles[:0]
	for _, f := range status.Files {
		a.wsView.ReviewFiles = append(a.wsView.ReviewFiles, workspaceview.GitFile{Code: f.Code, Path: f.Path})
	}
	a.wsView.ReviewSelected = -1
	a.wsView.Diff = ""
}

// workspacePage renders the workspace surface with one tab selected.
func (a *App) workspacePage(c *ui.Context, tab int) {
	if a.wsMod == nil {
		return
	}
	a.ensureWorkspace()
	a.wsView.Tab = tab
	a.wsView.OnTab = func(next int) {
		switch next {
		case 1:
			a.router.Push("/review")
		case 2:
			a.router.Push("/terminal")
		default:
			a.router.Push("/workspace")
		}
	}
	a.wsView.OnTrust = func(trusted bool) { a.setWorkspaceTrusted(trusted) }
	a.wsView.OnToggleDir = func(path string) { a.toggleWorkspaceDir(path) }
	a.wsView.OnSelectFile = func(path string) { a.selectWorkspaceFile(path) }
	a.wsView.OnRefresh = func() { a.refreshWorkspace() }
	a.wsView.OnSelectReview = func(index int) { a.selectReviewFile(index) }
	a.wsView.OnRun = func(command string) { a.runWorkspaceCommand(command) }
	a.wsView.OnClear = func() { a.wsTerminalText = "" }
	a.wsView.PreviewText = &a.wsPreviewText
	a.wsView.TerminalText = &a.wsTerminalText
	a.wsView.Command = &a.wsCommand
	a.wsView.Running = a.wsRunning

	if a.uiTheme != nil {
		res := a.uiTheme.Resolve(a.chatThemeInputs(c))
		theme.PushScope(res)
		defer theme.PopScope()
	}
	a.wsView.Page(c)
}

// setWorkspaceTrusted updates trust and refreshes the view.
func (a *App) setWorkspaceTrusted(trusted bool) {
	ws := a.wsWorkspace
	go func() {
		err := a.wsMod.SetTrusted(context.Background(), ws.ID, trusted)
		a.uiPost(func() {
			if err != nil {
				a.wsView.Error = err.Error()
			} else {
				a.wsView.Trusted = trusted
				a.wsWorkspace.Trusted = trusted
			}
			a.invalidate()
		})
	}()
}

// toggleWorkspaceDir expands or collapses a directory, loading it first.
func (a *App) toggleWorkspaceDir(path string) {
	if a.wsView.Expanded[path] {
		delete(a.wsView.Expanded, path)
		return
	}
	if _, loaded := a.wsView.Entries[path]; loaded {
		a.wsView.Expanded[path] = true
		return
	}
	root := a.wsView.Root
	go func() {
		entries, err := a.wsMod.Entries(context.Background(), root, path)
		a.uiPost(func() {
			if err != nil {
				a.wsView.Error = err.Error()
			} else {
				a.wsView.Entries[path] = convertEntries(entries)
				a.wsView.Expanded[path] = true
			}
			a.invalidate()
		})
	}()
}

// selectWorkspaceFile loads a preview.
func (a *App) selectWorkspaceFile(path string) {
	root := a.wsView.Root
	go func() {
		preview, err := a.wsMod.PreviewFile(context.Background(), root, path)
		a.uiPost(func() {
			if err != nil {
				a.wsView.Error = err.Error()
				a.invalidate()
				return
			}
			a.wsView.Selected = path
			a.wsView.Preview = workspaceview.Preview{
				Path: preview.Path, Size: preview.Size, Lines: preview.Lines,
				Binary: preview.Binary, Truncated: preview.Truncated,
			}
			a.wsPreviewText = preview.Text
			a.invalidate()
		})
	}()
}

// refreshWorkspace reloads the tree and git status.
func (a *App) refreshWorkspace() {
	if a.wsView.Root == "" {
		a.wsLoaded = false
		a.ensureWorkspace()
		return
	}
	root := a.wsView.Root
	go func() {
		ctx := context.Background()
		entries, err := a.wsMod.Entries(ctx, root, ".")
		status, _ := a.wsMod.GitStatus(ctx, root)
		a.uiPost(func() {
			if err != nil {
				a.wsView.Error = err.Error()
			} else {
				a.wsView.Entries = map[string][]workspaceview.Entry{".": convertEntries(entries)}
				a.wsView.Expanded = map[string]bool{}
				a.wsView.Error = ""
			}
			a.applyGitStatus(status)
			a.invalidate()
		})
	}()
}

// selectReviewFile loads the diff for a changed file.
func (a *App) selectReviewFile(index int) {
	if index < 0 || index >= len(a.wsView.ReviewFiles) {
		return
	}
	a.wsView.ReviewSelected = index
	path := a.wsView.ReviewFiles[index].Path
	root := a.wsView.Root
	go func() {
		diff, err := a.wsMod.GitDiff(context.Background(), root, path)
		a.uiPost(func() {
			if err != nil {
				a.wsView.Diff = err.Error()
			} else {
				a.wsView.Diff = diff
			}
			a.invalidate()
		})
	}()
}

// runWorkspaceCommand executes once in a trusted workspace and appends output.
func (a *App) runWorkspaceCommand(command string) {
	if command == "" || a.wsRunning {
		return
	}
	a.wsRunning = true
	a.wsView.Running = true
	a.wsTerminalText += "\n$ " + command + "\n"
	go func() {
		res, err := a.wsMod.RunCommand(context.Background(), a.wsWorkspace, command)
		a.uiPost(func() {
			a.wsRunning = false
			a.wsView.Running = false
			if err != nil {
				if errors.Is(err, workspace.ErrUntrusted) {
					a.wsTerminalText += locales.WsUntrustedRun() + "\n"
				} else {
					a.wsTerminalText += err.Error() + "\n"
				}
			} else {
				a.wsTerminalText += res.Output + "\n"
				if res.ExitCode != 0 {
					a.wsTerminalText += "[exit " + itoaInt(res.ExitCode) + "]\n"
				}
			}
			a.wsCommand = ""
			a.invalidate()
		})
	}()
}

func itoaInt(n int) string {
	if n == 0 {
		return "0"
	}
	sign := ""
	if n < 0 {
		sign = "-"
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return sign + string(b)
}
