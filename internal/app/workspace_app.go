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

func (a *App) ensureWorkspace() {
	if a.ws.Loaded || a.ws.Loading || a.wsMod == nil {
		return
	}
	root := a.defaultWorkspace()
	if root == "" {
		a.ws.Loaded = true
		a.ws.View.Error = locales.WbNoDefaultWorkspace()
		return
	}
	a.ws.Loading = true
	go func() {
		ctx := context.Background()
		ws, err := a.wsMod.Open(ctx, root)
		if err != nil {
			a.uiPost(func() {
				a.ws.Loading = false
				a.ws.Loaded = true
				a.ws.View.Error = err.Error()
				a.invalidate()
			})
			return
		}
		entries, treeErr := a.wsMod.Entries(ctx, ws.Root, ".")
		status, _ := a.wsMod.GitStatus(ctx, ws.Root)
		a.uiPost(func() {
			a.ws.Loading = false
			a.ws.Loaded = true
			a.ws.Workspace = ws
			a.ws.View.Root = ws.Root
			a.ws.View.Name = ws.Name
			a.ws.View.Trusted = ws.Trusted
			a.ws.View.IsGit = ws.IsGit
			a.ws.View.Branch = ws.Branch
			a.ws.View.Error = ""
			if treeErr != nil {
				a.ws.View.Error = treeErr.Error()
			} else {
				a.ws.View.Entries = map[string][]workspaceview.Entry{".": convertEntries(entries)}
				a.ws.View.Expanded = map[string]bool{}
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
	a.ws.View.IsGit = status.IsGit
	a.ws.View.Branch = status.Branch
	a.ws.View.ReviewFiles = a.ws.View.ReviewFiles[:0]
	for _, f := range status.Files {
		a.ws.View.ReviewFiles = append(a.ws.View.ReviewFiles, workspaceview.GitFile{Code: f.Code, Path: f.Path})
	}
	a.ws.View.ReviewSelected = -1
	a.ws.View.Diff = ""
}

func (a *App) workspacePage(c *ui.Context, tab int) {
	if a.wsMod == nil {
		return
	}
	a.ensureWorkspace()
	a.ws.View.Tab = tab
	a.ws.View.OnTab = func(next int) {
		switch next {
		case 1:
			a.router.Push("/review")
		case 2:
			a.router.Push("/terminal")
		default:
			a.router.Push("/workspace")
		}
	}
	a.ws.View.OnTrust = func(trusted bool) { a.setWorkspaceTrusted(trusted) }
	a.ws.View.OnToggleDir = func(path string) { a.toggleWorkspaceDir(path) }
	a.ws.View.OnSelectFile = func(path string) { a.selectWorkspaceFile(path) }
	a.ws.View.OnRefresh = func() { a.refreshWorkspace() }
	a.ws.View.OnSelectReview = func(index int) { a.selectReviewFile(index) }
	a.ws.View.OnRun = func(command string) { a.runWorkspaceCommand(command) }
	a.ws.View.OnClear = func() { a.ws.TerminalText = "" }
	a.ws.View.PreviewText = &a.ws.PreviewText
	a.ws.View.TerminalText = &a.ws.TerminalText
	a.ws.View.Command = &a.ws.Command
	a.ws.View.Running = a.ws.Running

	if a.uiTheme != nil {
		res := a.uiTheme.Resolve(a.chatThemeInputs(c))
		theme.PushScope(res)
		defer theme.PopScope()
	}
	a.ws.View.Page(c)
}

func (a *App) setWorkspaceTrusted(trusted bool) {
	ws := a.ws.Workspace
	go func() {
		err := a.wsMod.SetTrusted(context.Background(), ws.ID, trusted)
		a.uiPost(func() {
			if err != nil {
				a.ws.View.Error = err.Error()
			} else {
				a.ws.View.Trusted = trusted
				a.ws.Workspace.Trusted = trusted
			}
			a.invalidate()
		})
	}()
}

func (a *App) toggleWorkspaceDir(path string) {
	if a.ws.View.Expanded[path] {
		delete(a.ws.View.Expanded, path)
		return
	}
	if _, loaded := a.ws.View.Entries[path]; loaded {
		a.ws.View.Expanded[path] = true
		return
	}
	root := a.ws.View.Root
	go func() {
		entries, err := a.wsMod.Entries(context.Background(), root, path)
		a.uiPost(func() {
			if err != nil {
				a.ws.View.Error = err.Error()
			} else {
				a.ws.View.Entries[path] = convertEntries(entries)
				a.ws.View.Expanded[path] = true
			}
			a.invalidate()
		})
	}()
}

func (a *App) selectWorkspaceFile(path string) {
	root := a.ws.View.Root
	go func() {
		preview, err := a.wsMod.PreviewFile(context.Background(), root, path)
		a.uiPost(func() {
			if err != nil {
				a.ws.View.Error = err.Error()
				a.invalidate()
				return
			}
			a.ws.View.Selected = path
			a.ws.View.Preview = workspaceview.Preview{
				Path: preview.Path, Size: preview.Size, Lines: preview.Lines,
				Binary: preview.Binary, Truncated: preview.Truncated,
			}
			a.ws.PreviewText = preview.Text
			a.invalidate()
		})
	}()
}

func (a *App) refreshWorkspace() {
	if a.ws.View.Root == "" {
		a.ws.Loaded = false
		a.ensureWorkspace()
		return
	}
	root := a.ws.View.Root
	go func() {
		ctx := context.Background()
		entries, err := a.wsMod.Entries(ctx, root, ".")
		status, _ := a.wsMod.GitStatus(ctx, root)
		a.uiPost(func() {
			if err != nil {
				a.ws.View.Error = err.Error()
			} else {
				a.ws.View.Entries = map[string][]workspaceview.Entry{".": convertEntries(entries)}
				a.ws.View.Expanded = map[string]bool{}
				a.ws.View.Error = ""
			}
			a.applyGitStatus(status)
			a.invalidate()
		})
	}()
}

func (a *App) selectReviewFile(index int) {
	if index < 0 || index >= len(a.ws.View.ReviewFiles) {
		return
	}
	a.ws.View.ReviewSelected = index
	path := a.ws.View.ReviewFiles[index].Path
	root := a.ws.View.Root
	go func() {
		diff, err := a.wsMod.GitDiff(context.Background(), root, path)
		a.uiPost(func() {
			if err != nil {
				a.ws.View.Diff = err.Error()
			} else {
				a.ws.View.Diff = diff
			}
			a.invalidate()
		})
	}()
}

func (a *App) runWorkspaceCommand(command string) {
	if command == "" || a.ws.Running {
		return
	}
	a.ws.Running = true
	a.ws.View.Running = true
	a.ws.TerminalText += "\n$ " + command + "\n"
	go func() {
		res, err := a.wsMod.RunCommand(context.Background(), a.ws.Workspace, command)
		a.uiPost(func() {
			a.ws.Running = false
			a.ws.View.Running = false
			if err != nil {
				if errors.Is(err, workspace.ErrUntrusted) {
					a.ws.TerminalText += locales.WsUntrustedRun() + "\n"
				} else {
					a.ws.TerminalText += err.Error() + "\n"
				}
			} else {
				a.ws.TerminalText += res.Output + "\n"
				if res.ExitCode != 0 {
					a.ws.TerminalText += "[exit " + itoaInt(res.ExitCode) + "]\n"
				}
			}
			a.ws.Command = ""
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
