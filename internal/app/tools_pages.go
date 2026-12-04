package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// --- usage ------------------------------------------------------------------

func (a *App) usagePage(c *ui.Context) {
	p := a.style(c)
	ui.Column(c).Fill().Background(p.Ground).Children(func() {
		ui.Row(c).Padding(20, 24, 8, 24).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, "用量").FontSize(22).Bold().TextColor(p.Text)
				ui.Text(c, "本机记录最近 30 天的 token 用量").
					FontSize(13).TextColor(p.TextMuted)
			})
			pButton(c, "刷新", "refresh", buttonSecondary, a.refreshUsage)
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).MaxWidth(900).Padding(0, 24, 24, 24).Gap(16).Children(func() {
				a.usageBody(c)
			})
		})
	})
}

func (a *App) usageBody(c *ui.Context) {
	p := a.style(c)
	if !a.usageLoaded {
		a.refreshUsage()
	}
	ui.Row(c).Gap(12).Wrap().Children(func() {
		a.statCard(c, "输入 tokens", humanInt(a.usage.Input))
		a.statCard(c, "输出 tokens", humanInt(a.usage.Output))
		a.statCard(c, "模型调用", humanInt(a.usage.ModelCalls))
	})
	if len(a.usage.ByDay) == 0 {
		a.pCard(c, 16, func() {
			ui.Text(c, "暂无用量").FontSize(14).Bold().TextColor(p.Text)
			ui.Text(c, "发一条消息或运行离线演示，就会记录一次模型调用。").
				FontSize(12).TextColor(p.TextMuted)
		})
		return
	}
	a.pCard(c, 14, func() {
		ui.Text(c, "按日期").FontSize(14).Bold().TextColor(p.Text).PaddingBottom(4)
		ui.Row(c).Gap(8).Padding(4, 8).Children(func() {
			ui.Text(c, "日期").FontSize(11).Bold().TextColor(p.TextMuted).Width(110)
			ui.Text(c, "输入").FontSize(11).Bold().TextColor(p.TextMuted).Width(100).TextAlign(ui.End)
			ui.Text(c, "输出").FontSize(11).Bold().TextColor(p.TextMuted).Width(100).TextAlign(ui.End)
			ui.Text(c, "次数").FontSize(11).Bold().TextColor(p.TextMuted).Width(80).TextAlign(ui.End)
		})
		for _, day := range a.usage.ByDay {
			ui.Row(c).Gap(8).Padding(3, 8).Children(func() {
				ui.Text(c, day.Day).FontSize(12).TextColor(p.Text).Width(110)
				ui.Text(c, humanInt(day.Input)).FontSize(12).TextColor(p.Text).Width(100).TextAlign(ui.End)
				ui.Text(c, humanInt(day.Output)).FontSize(12).TextColor(p.Text).Width(100).TextAlign(ui.End)
				ui.Text(c, humanInt(day.ModelCalls)).FontSize(12).TextColor(p.Text).Width(80).TextAlign(ui.End)
			})
		}
	})
	if len(a.usage.ByModel) > 0 {
		a.pCard(c, 14, func() {
			ui.Text(c, "按模型").FontSize(14).Bold().TextColor(p.Text).PaddingBottom(4)
			for _, day := range a.usage.ByModel {
				ui.Row(c).Gap(8).Padding(3, 8).Children(func() {
					ui.Text(c, day.Day).FontSize(12).TextColor(p.Text).Grow(1).SingleLine()
					ui.Text(c, fmt.Sprintf("%s in · %s out · %s calls",
						humanInt(day.Input), humanInt(day.Output), humanInt(day.ModelCalls))).
						FontSize(11).TextColor(p.TextMuted)
				})
			}
		})
	}
}

func (a *App) statCard(c *ui.Context, label, value string) {
	p := a.style(c)
	ui.Column(c).Background(p.Card).Radius(12).Padding(14).Gap(2).
		Border(1, p.CardBorder).MinWidth(180).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(p.TextMuted)
		ui.Text(c, value).FontSize(24).Bold().TextColor(p.Text)
	})
}

// --- review -----------------------------------------------------------------

type reviewFile struct {
	Code string
	Path string
}

func (a *App) reviewPage(c *ui.Context) {
	p := a.style(c)
	a.ensureReviewLoaded()
	ui.Column(c).Fill().Background(p.Ground).Children(func() {
		ui.Row(c).Padding(20, 24, 8, 24).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, "代码审查").FontSize(22).Bold().TextColor(p.Text)
				ui.Text(c, shortPath(a.reviewWorkspace)).FontSize(12).TextColor(p.TextMuted).SingleLine()
			})
			pButton(c, "选择工作区", "folder", buttonSecondary, a.chooseReviewWorkspace)
			pButton(c, "刷新", "refresh", buttonSecondary, func() {
				a.reviewLoaded = false
				a.reviewLoading = false
				a.reviewFiles = nil
				a.reviewDiff = ""
				a.reviewError = ""
				a.ensureReviewLoaded()
			})
		})
		switch {
		case a.reviewLoading:
			ui.Row(c).Grow(1).Center().Gap(8).Children(func() {
				ui.Spinner(c)
				ui.Text(c, "正在读取 git 状态…").FontSize(13).TextColor(p.TextMuted)
			})
		case a.reviewError != "":
			ui.Column(c).Grow(1).Center().Gap(10).Padding(24).Children(func() {
				ui.Icon(c, icon("warning")).FontSize(28).TextColor(p.Warning)
				ui.Text(c, a.reviewError).FontSize(13).TextColor(p.TextMuted).
					MaxWidth(560).TextAlign(ui.Center)
				pButton(c, "选择其他工作区", "folder", buttonSecondary, a.chooseReviewWorkspace)
			})
		default:
			ui.Row(c).Grow(1).Padding(0, 24, 24, 24).Gap(12).Children(func() {
				ui.Column(c).Width(320).FillHeight().Background(p.Card).Radius(12).
					Border(1, p.CardBorder).Clip().Children(func() {
					ui.Scroll(c).Grow(1).Children(func() {
						ui.Column(c).Padding(6).Gap(1).Children(func() {
							if len(a.reviewFiles) == 0 {
								ui.Text(c, "工作区没有未提交的改动。").FontSize(12).
									TextColor(p.TextMuted).Padding(10)
							}
							for i, file := range a.reviewFiles {
								i, file := i, file
								row := ui.Row(c).Height(32).Padding(0, 10).Radius(8).Gap(8).
									Cursor(ui.CursorPointer)
								if i == a.reviewSelected {
									row.Background(p.SidebarAccent)
								}
								row.OnClick(func() {
									a.reviewSelected = i
									a.loadReviewDiff(file.Path)
								})
								row.Children(func() {
									ui.Text(c, strings.TrimSpace(file.Code)).Font("Consolas").
										FontSize(11).Width(26).TextColor(reviewColor(c, file.Code))
									ui.Text(c, file.Path).FontSize(12).TextColor(p.Text).SingleLine().Grow(1)
								})
							}
						})
					})
				})
				ui.Column(c).Grow(1).Background(p.Card).Radius(12).
					Border(1, p.CardBorder).Clip().Children(func() {
					ui.Row(c).Height(36).Padding(0, 12).AlignItems(ui.Center).
						BorderWidth(0, 0, 1, 0).BorderColor(p.BorderSubtle).Children(func() {
						title := a.reviewDiffTitle
						if title == "" {
							title = "选择一个改动文件"
						}
						ui.Text(c, title).FontSize(12).TextColor(p.Text).Bold().SingleLine()
					})
					diff := ui.TextAreaBase(c, &a.reviewDiff).ReadOnly(true).NoWrap().
						Font("Consolas").FontSize(12).Padding(12).Grow(1).
						Background(p.Ground).BorderWidth(0, 0, 0, 0).Label("Diff")
					_ = diff
				})
			})
		}
	})
}

func (a *App) chooseReviewWorkspace() {
	if a.win == nil {
		return
	}
	dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: a.win, Title: "Review workspace", Directory: true, ButtonLabel: "Use folder",
	})
	if err == nil && len(dirs) > 0 {
		a.reviewWorkspace = dirs[0]
		a.reviewLoaded = false
		a.reviewLoading = false
		a.reviewFiles = nil
		a.reviewDiff = ""
		a.reviewError = ""
	}
}

func (a *App) ensureReviewLoaded() {
	if a.reviewLoading || a.reviewLoaded {
		return
	}
	if a.reviewWorkspace == "" {
		a.reviewWorkspace = a.defaultWorkspace()
	}
	if a.reviewWorkspace == "" {
		a.reviewLoaded = true
		a.reviewError = "Choose a workspace folder to review its git changes."
		return
	}
	ws := a.reviewWorkspace
	a.reviewLoading = true
	a.reviewLoaded = true
	go func() {
		files, err := gitStatus(ws)
		a.dispatch(func() {
			a.reviewLoading = false
			a.reviewFiles = files
			if err != nil {
				a.reviewError = err.Error()
			} else {
				a.reviewError = ""
			}
			a.invalidate()
		})
	}()
}

func gitStatus(ws string) ([]reviewFile, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", ws, "status", "--porcelain=v1", "--branch")
	out, err := cmd.CombinedOutput()
	text := string(out)
	if err != nil {
		return nil, fmt.Errorf("git status: %s", strings.TrimSpace(text))
	}
	var files []reviewFile
	for _, line := range strings.Split(text, "\n") {
		if len(line) < 4 || strings.HasPrefix(line, "##") {
			continue
		}
		code := line[:2]
		path := strings.TrimSpace(line[3:])
		if i := strings.Index(path, " -> "); i >= 0 {
			path = path[i+4:]
		}
		files = append(files, reviewFile{Code: code, Path: path})
	}
	return files, nil
}

func (a *App) loadReviewDiff(path string) {
	a.reviewDiffTitle = path
	a.reviewDiff = "Loading diff…"
	ws := a.reviewWorkspace
	go func() {
		diff, err := reviewDiff(ws, path)
		a.dispatch(func() {
			if err != nil {
				a.reviewDiff = err.Error()
			} else {
				a.reviewDiff = diff
			}
			a.invalidate()
		})
	}()
}

func reviewDiff(ws, path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", ws, "diff", "--no-color", "HEAD", "--", path)
	out, err := cmd.CombinedOutput()
	text := string(out)
	if err != nil && strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("git diff: %v", err)
	}
	if strings.TrimSpace(text) != "" {
		return limitString(text, 200_000), nil
	}
	full := filepath.Join(ws, path)
	data, readErr := os.ReadFile(full)
	if readErr != nil {
		return "No diff available for " + path, nil
	}
	return "Untracked file: " + path + "\n\n" + limitString(string(data), 200_000), nil
}

func reviewColor(c *ui.Context, code string) ui.Color {
	p := paletteFor(c.Theme().Dark)
	switch {
	case strings.Contains(code, "?"):
		return p.Success
	case strings.Contains(code, "D"):
		return p.Danger
	case strings.Contains(code, "A"):
		return p.Success
	default:
		return p.Warning
	}
}

// --- command runner ---------------------------------------------------------

func (a *App) terminalPage(c *ui.Context) {
	p := a.style(c)
	ws := a.defaultWorkspace()
	ui.Column(c).Fill().Background(p.Ground).Children(func() {
		ui.Row(c).Padding(20, 24, 8, 24).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, "命令运行器").FontSize(22).Bold().TextColor(p.Text)
				ui.Text(c, shortPath(ws)+" · 非交互").FontSize(12).TextColor(p.TextMuted)
			})
			pButton(c, "选择工作区", "folder", buttonSecondary, a.ChooseWorkspace)
			pButton(c, "清空", "x", buttonGhost, func() { a.terminalOut = "" })
		})
		ui.Column(c).Grow(1).Padding(0, 24, 24, 24).Children(func() {
			ui.Column(c).Fill().Background(p.Card).Radius(12).Border(1, p.CardBorder).
				Clip().Children(func() {
				ui.TextAreaBase(c, &a.terminalOut).ReadOnly(true).NoWrap().Grow(1).
					Font("Consolas").FontSize(12).Padding(12).Background(p.Ground).
					BorderWidth(0, 0, 0, 0).Label("Command output")
				ui.Row(c).Padding(10, 12).Gap(8).BorderWidth(1, 0, 0, 0).
					BorderColor(p.BorderSubtle).Children(func() {
					in := a.pInput(c, &a.terminalCmd, "输入命令…", "命令")
					in.Grow(1)
					if in.Submitted() && !a.terminalRunning {
						a.runTerminal(ws)
					}
					if a.terminalRunning {
						ui.Spinner(c).FontSize(16)
					} else {
						pButton(c, "运行", "play", buttonPrimary, func() { a.runTerminal(ws) })
					}
				})
			})
		})
		ui.Text(c, "命令只执行一次。需要 agent 看到或批准的操作，请让它使用 run_command。").
			FontSize(10).TextColor(p.TextSubtle).Padding(0, 24, 12, 24)
	})
}

func (a *App) runTerminal(ws string) {
	cmdline := strings.TrimSpace(a.terminalCmd)
	if cmdline == "" || a.terminalRunning {
		return
	}
	if ws == "" {
		a.terminalOut += "\nNo workspace selected.\n"
		return
	}
	a.terminalRunning = true
	a.terminalOut += "\n$ " + cmdline + "\n"
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		var cmd *exec.Cmd
		if runtime.GOOS == "windows" {
			cmd = exec.CommandContext(ctx, "cmd", "/C", cmdline)
		} else {
			cmd = exec.CommandContext(ctx, "/bin/sh", "-c", cmdline)
		}
		cmd.Dir = ws
		out, err := cmd.CombinedOutput()
		if runtime.GOOS == "windows" && !utf8.Valid(out) {
			// cmd writes its builtins and most legacy tools in the OEM code
			// page (GBK on a Chinese Windows). Decode that instead of showing
			// replacement characters in the terminal pane.
			if decoded, decodeErr := simplifiedchinese.GBK.NewDecoder().Bytes(out); decodeErr == nil {
				out = decoded
			}
		}
		a.dispatch(func() {
			a.terminalOut += limitString(string(out), 200_000)
			if err != nil {
				a.terminalOut += "\n[exit] " + err.Error()
			}
			a.terminalOut += "\n"
			a.terminalRunning = false
			a.terminalCmd = ""
			a.invalidate()
		})
	}()
}

func limitString(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n… truncated"
}

func gitBranch(ws string) string {
	if strings.TrimSpace(ws) == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", ws, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
