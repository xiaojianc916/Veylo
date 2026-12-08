package app

import (
	"context"
	"errors"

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
		a.ws.View.Error.Set(locales.WbNoDefaultWorkspace())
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
				a.ws.View.Error.Set(err.Error())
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
			a.ws.View.Root.Set(ws.Root)
			a.ws.View.Name.Set(ws.Name)
			a.ws.View.Trusted.Set(ws.Trusted)
			a.ws.View.IsGit.Set(ws.IsGit)
			a.ws.View.Branch.Set(ws.Branch)
			a.ws.View.Error.Set("")
			if treeErr != nil {
				a.ws.View.Error.Set(treeErr.Error())
			} else {
				a.ws.View.Entries.Set(map[string][]workspaceview.Entry{".": convertEntries(entries)})
				a.ws.View.Expanded.Set(map[string]bool{})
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
	a.ws.View.IsGit.Set(status.IsGit)
	a.ws.View.Branch.Set(status.Branch)
	files := make([]workspaceview.GitFile, 0, len(status.Files))
	for _, f := range status.Files {
		files = append(files, workspaceview.GitFile{Code: f.Code, Path: f.Path})
	}
	a.ws.View.ReviewFiles.Set(files)
	a.ws.View.ReviewSelected.Set(-1)
	a.ws.View.Diff.Set("")
}

// workspacePage draws the workspace surface. Its model is prepared in tick, so
// this only draws: preparing writes signals.
func (a *App) workspacePage(tab int) {
	if a.wsMod == nil {
		return
	}
	if a.uiTheme != nil {
		res := a.uiTheme.Resolve(a.chatThemeInputs())
		theme.PushScope(res)
		defer theme.PopScope()
	}
	a.ws.View.Page()
}

func (a *App) prepareWorkspacePage(tab int) {
	if a.wsMod == nil {
		return
	}
	a.ensureWorkspace()
	a.ws.View.Tab.Set(tab)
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
	a.ws.View.OnClear = func() { a.ws.View.TerminalText.Set("") }
}

func (a *App) setWorkspaceTrusted(trusted bool) {
	ws := a.ws.Workspace
	go func() {
		err := a.wsMod.SetTrusted(context.Background(), ws.ID, trusted)
		a.uiPost(func() {
			if err != nil {
				a.ws.View.Error.Set(err.Error())
			} else {
				a.ws.View.Trusted.Set(trusted)
				a.ws.Workspace.Trusted = trusted
			}
			a.invalidate()
		})
	}()
}

func (a *App) toggleWorkspaceDir(path string) {
	expanded := a.ws.View.Expanded.Peek()
	if expanded[path] {
		next := make(map[string]bool, len(expanded)-1)
		for k, v := range expanded {
			if k != path {
				next[k] = v
			}
		}
		a.ws.View.Expanded.Set(next)
		return
	}
	if _, loaded := a.ws.View.Entries.Peek()[path]; loaded {
		next := make(map[string]bool, len(expanded)+1)
		for k, v := range expanded {
			next[k] = v
		}
		next[path] = true
		a.ws.View.Expanded.Set(next)
		return
	}
	root := a.ws.View.Root.Peek()
	go func() {
		entries, err := a.wsMod.Entries(context.Background(), root, path)
		a.uiPost(func() {
			if err != nil {
				a.ws.View.Error.Set(err.Error())
			} else {
				tree := a.ws.View.Entries.Peek()
				next := make(map[string][]workspaceview.Entry, len(tree)+1)
				for k, v := range tree {
					next[k] = v
				}
				next[path] = convertEntries(entries)
				a.ws.View.Entries.Set(next)
				open := a.ws.View.Expanded.Peek()
				nextOpen := make(map[string]bool, len(open)+1)
				for k, v := range open {
					nextOpen[k] = v
				}
				nextOpen[path] = true
				a.ws.View.Expanded.Set(nextOpen)
			}
			a.invalidate()
		})
	}()
}

func (a *App) selectWorkspaceFile(path string) {
	root := a.ws.View.Root.Peek()
	go func() {
		preview, err := a.wsMod.PreviewFile(context.Background(), root, path)
		a.uiPost(func() {
			if err != nil {
				a.ws.View.Error.Set(err.Error())
				a.invalidate()
				return
			}
			a.ws.View.Selected.Set(path)
			a.ws.View.Preview.Set(workspaceview.Preview{
				Path: preview.Path, Size: preview.Size, Lines: preview.Lines,
				Binary: preview.Binary, Truncated: preview.Truncated,
			})
			a.ws.View.PreviewText.Set(preview.Text)
			a.invalidate()
		})
	}()
}

func (a *App) refreshWorkspace() {
	if a.ws.View.Root.Peek() == "" {
		a.ws.Loaded = false
		a.ensureWorkspace()
		return
	}
	root := a.ws.View.Root.Peek()
	go func() {
		ctx := context.Background()
		entries, err := a.wsMod.Entries(ctx, root, ".")
		status, _ := a.wsMod.GitStatus(ctx, root)
		a.uiPost(func() {
			if err != nil {
				a.ws.View.Error.Set(err.Error())
			} else {
				a.ws.View.Entries.Set(map[string][]workspaceview.Entry{".": convertEntries(entries)})
				a.ws.View.Expanded.Set(map[string]bool{})
				a.ws.View.Error.Set("")
			}
			a.applyGitStatus(status)
			a.invalidate()
		})
	}()
}

func (a *App) selectReviewFile(index int) {
	files := a.ws.View.ReviewFiles.Peek()
	if index < 0 || index >= len(files) {
		return
	}
	a.ws.View.ReviewSelected.Set(index)
	path := files[index].Path
	root := a.ws.View.Root.Peek()
	go func() {
		diff, err := a.wsMod.GitDiff(context.Background(), root, path)
		a.uiPost(func() {
			if err != nil {
				a.ws.View.Diff.Set(err.Error())
			} else {
				a.ws.View.Diff.Set(diff)
			}
			a.invalidate()
		})
	}()
}

func (a *App) runWorkspaceCommand(command string) {
	if command == "" || a.ws.View.Running.Peek() {
		return
	}
	a.ws.View.Running.Set(true)
	a.ws.View.TerminalText.Update(func(text string) string { return text + "\n$ " + command + "\n" })
	go func() {
		res, err := a.wsMod.RunCommand(context.Background(), a.ws.Workspace, command)
		a.uiPost(func() {
			a.ws.View.Running.Set(false)
			if err != nil {
				if errors.Is(err, workspace.ErrUntrusted) {
					a.ws.View.TerminalText.Update(func(text string) string { return text + locales.WsUntrustedRun() + "\n" })
				} else {
					a.ws.View.TerminalText.Update(func(text string) string { return text + err.Error() + "\n" })
				}
			} else {
				a.ws.View.TerminalText.Update(func(text string) string {
					out := text + res.Output + "\n"
					if res.ExitCode != 0 {
						out += "[exit " + itoaInt(res.ExitCode) + "]\n"
					}
					return out
				})
			}
			a.ws.View.Command.Set("")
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
