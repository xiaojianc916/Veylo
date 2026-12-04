package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"poietica/internal/agent"
)

// Plan and question panels sit above the composer, exactly where Poietica's
// PlanDock and QuestionPanel sit: they are two shapes of the same "the run is
// waiting for a person" gate.

func (a *App) syncPlanState(id string) {
	if a.planID == id {
		return
	}
	a.planID = id
	a.planDetails = false
	a.planRevising = false
	a.planFeedback = ""
}

func (a *App) planPanel(c *ui.Context, plan *agent.PlanRequest) {
	a.syncPlanState(plan.ID)
	p := a.style(c)
	ui.Column(c).FillWidth().Background(p.Sunken).Radius(16).Padding(8, 12).Gap(6).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon("sparkles")).FontSize(15).TextColor(p.Accent)
			ui.Text(c, "计划待批准："+plan.Title).FontSize(13).FontWeight(500).
				TextColor(p.Text).Grow(1).SingleLine()
			if plan.Path != "" {
				ui.Text(c, plan.Path).Font("Consolas").FontSize(10).
					TextColor(p.TextSubtle).SingleLine()
			}
		})
		if plan.Markdown != "" {
			label := "查看计划正文"
			if a.planDetails {
				label = "收起计划正文"
			}
			details := ui.ButtonBase(c).Height(24).AlignSelf(ui.Start).Radius(6).
				Padding(0, 4).Gap(4).AlignItems(ui.Center).Label(label)
			if details.Hovered() {
				details.Background(p.ControlHover)
			}
			details.Children(func() {
				ui.Text(c, label).FontSize(11).TextColor(p.TextMuted)
				dir := "chevron-right"
				if a.planDetails {
					dir = "chevron"
				}
				ui.Icon(c, icon(dir)).FontSize(11).TextColor(p.TextSubtle)
			})
			details.OnClick(func() {
				a.planDetails = !a.planDetails
				a.invalidate()
			})
			if a.planDetails {
				ui.Column(c).Height(220).Background(p.Ground).Radius(8).
					Padding(10, 12).Children(func() {
					ui.Scroll(c).Grow(1).Children(func() {
						a.markdownViewCompact(c, plan.Markdown)
					})
				})
			}
		}
		if a.planRevising {
			field := a.pTextArea(c, &a.planFeedback, 2, 5, "说说要怎么改…", "修改意见")
			field.Height(74)
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			pButton(c, "否决", "", buttonGhost, func() {
				a.resolvePlan(plan.ID, "reject", "")
			})
			pButton(c, "修改…", "", buttonSecondary, func() {
				if !a.planRevising {
					a.planRevising = true
					a.invalidate()
					return
				}
				feedback := strings.TrimSpace(a.planFeedback)
				if feedback == "" {
					return
				}
				a.resolvePlan(plan.ID, "revise", feedback)
			})
			pButton(c, "批准", "", buttonPrimary, func() {
				a.resolvePlan(plan.ID, "approve", "")
			})
		})
	})
}

func (a *App) resolvePlan(id, decision, feedback string) {
	if err := a.engine.ResolvePlan(id, decision, feedback); err != nil {
		a.logger.Warn("resolve plan", "err", err)
	}
	a.planID = ""
	a.planDetails = false
	a.planRevising = false
	a.planFeedback = ""
	a.invalidate()
}

func (a *App) syncQuestionState(id string) {
	if a.questionID == id {
		return
	}
	a.questionID = id
	a.questionPage = 0
	a.questionPicks = map[string]map[string]bool{}
	a.questionOther = map[string]*string{}
	a.questionNote = ""
	a.questionSkip = map[string]bool{}
}

func (a *App) questionPicked(questionID, optionID string) bool {
	picks := a.questionPicks[questionID]
	return picks != nil && picks[optionID]
}

func (a *App) toggleQuestionOption(q agent.QuestionItem, optionID string) {
	if a.questionPicks[q.ID] == nil {
		a.questionPicks[q.ID] = map[string]bool{}
	}
	picks := a.questionPicks[q.ID]
	if q.MultiSelect {
		picks[optionID] = !picks[optionID]
	} else {
		for key := range picks {
			delete(picks, key)
		}
		picks[optionID] = true
	}
	a.questionSkip[q.ID] = false
	if !q.MultiSelect {
		if ptr := a.questionOther[q.ID]; ptr != nil {
			*ptr = ""
		}
	}
	a.invalidate()
}

func (a *App) questionOtherValue(q agent.QuestionItem) *string {
	ptr, ok := a.questionOther[q.ID]
	if !ok {
		text := ""
		ptr = &text
		a.questionOther[q.ID] = ptr
	}
	return ptr
}

func (a *App) questionPanel(c *ui.Context, request *agent.QuestionRequest) {
	a.syncQuestionState(request.ID)
	p := a.style(c)
	if len(request.Questions) == 0 {
		return
	}
	if a.questionPage < 0 {
		a.questionPage = 0
	}
	if a.questionPage >= len(request.Questions) {
		a.questionPage = len(request.Questions) - 1
	}
	current := request.Questions[a.questionPage]
	ui.Column(c).FillWidth().Background(p.Sunken).Radius(16).Padding(14, 18, 10, 18).Gap(10).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, fmtInt(a.questionPage+1)+"/"+fmtInt(len(request.Questions))).
				FontSize(10).TextColor(p.TextSubtle).Width(30)
			ui.Text(c, firstNonEmpty(current.Header, request.Header, "提问")).
				FontSize(10).TextColor(p.TextSubtle).Grow(1).SingleLine()
			a.dockAction(c, p, "x", "撤下这组题", a.dismissQuestion)
		})
		ui.Text(c, current.Prompt).FontSize(14).FontWeight(500).TextColor(p.Text)
		if current.Body != "" {
			ui.Text(c, current.Body).FontSize(12).TextColor(p.TextMuted)
		}
		ui.Column(c).Gap(2).Children(func() {
			for i, option := range current.Options {
				option := option
				selected := a.questionPicked(current.ID, option.ID)
				row := ui.ButtonBase(c).FillWidth().Height(34).Radius(8).Padding(4, 10).
					Gap(10).AlignItems(ui.Center).Label(option.Label)
				if selected {
					row.Background(p.Selection)
				} else if row.Hovered() {
					row.Background(p.MenuHover)
				}
				row.Children(func() {
					ui.Text(c, fmtInt(i+1)).FontSize(10).TextColor(p.TextSubtle).Width(12)
					mark := "circle"
					if selected {
						mark = "check"
					}
					ui.Icon(c, icon(mark)).FontSize(14).TextColor(p.TextMuted)
					ui.Column(c).Grow(1).Gap(1).Children(func() {
						ui.Text(c, option.Label).FontSize(12).TextColor(p.Text)
						if option.Description != "" {
							ui.Text(c, option.Description).FontSize(10).TextColor(p.TextMuted)
						}
					})
				})
				row.OnClick(func() { a.toggleQuestionOption(current, option.ID) })
			}
			if current.AllowOther {
				other := a.questionOtherValue(current)
				if !current.MultiSelect && strings.TrimSpace(*other) != "" && len(a.questionPicks[current.ID]) > 0 {
					a.questionPicks[current.ID] = map[string]bool{}
				}
				input := ui.TextInputBase(c, other).Height(32).Radius(8).Padding(0, 10).
					FontSize(12).Background(p.Input).Border(1, p.InputBorder).
					Placeholder(firstNonEmpty(current.OtherLabel, "其他") + "…").
					Label(firstNonEmpty(current.OtherLabel, "其他"))
				_ = input
			}
		})
		note := ui.TextInputBase(c, &a.questionNote).Height(30).Radius(8).Padding(0, 10).
			FontSize(11).Background(p.Input).Border(1, p.InputBorder).
			Placeholder("备注（可选，随这组题一起送出）").Label("整组题的备注")
		_ = note
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			a.dockAction(c, p, "chevron-left", "上一题", func() {
				if a.questionPage > 0 {
					a.questionPage--
					a.invalidate()
				}
			})
			a.dockAction(c, p, "chevron-right", "下一题", func() {
				if a.questionPage < len(request.Questions)-1 {
					a.questionPage++
					a.invalidate()
				}
			})
			ui.Spacer(c)
			label := "跳过这题"
			if a.questionSkip[current.ID] {
				label = "答这题"
			}
			pButton(c, label, "", buttonGhost, func() {
				a.questionSkip[current.ID] = !a.questionSkip[current.ID]
				a.invalidate()
			})
			last := a.questionPage == len(request.Questions)-1
			label = "下一题"
			if last {
				label = "提交"
			}
			pButton(c, label, "", buttonPrimary, func() {
				if !last {
					a.questionPage++
					a.invalidate()
					return
				}
				a.submitQuestions(request)
			})
		})
	})
}

func (a *App) submitQuestions(request *agent.QuestionRequest) {
	answers := map[string]agent.QuestionAnswer{}
	for _, question := range request.Questions {
		answer := agent.QuestionAnswer{Skipped: a.questionSkip[question.ID]}
		for optionID, picked := range a.questionPicks[question.ID] {
			if picked {
				answer.Picked = append(answer.Picked, optionID)
			}
		}
		if ptr := a.questionOther[question.ID]; ptr != nil {
			answer.Written = strings.TrimSpace(*ptr)
		}
		if len(answer.Picked) == 0 && answer.Written == "" {
			answer.Skipped = true
		}
		answers[question.ID] = answer
	}
	if err := a.engine.ResolveQuestion(agent.QuestionResponse{
		ID: request.ID, Answers: answers, Note: a.questionNote,
	}); err != nil {
		a.logger.Warn("resolve questions", "err", err)
	}
	a.questionID = ""
	a.questionPage = 0
	a.questionNote = ""
	a.invalidate()
}

func (a *App) dismissQuestion() {
	request := a.currentQuestion()
	if request == nil {
		return
	}
	answers := map[string]agent.QuestionAnswer{}
	for _, question := range request.Questions {
		answers[question.ID] = agent.QuestionAnswer{Skipped: true}
	}
	if err := a.engine.ResolveQuestion(agent.QuestionResponse{
		ID: request.ID, Answers: answers, Note: "dismissed",
	}); err != nil {
		a.logger.Warn("dismiss questions", "err", err)
	}
	a.questionID = ""
	a.invalidate()
}

func (a *App) currentQuestion() *agent.QuestionRequest {
	snapshot, ok := a.engine.Snapshot(a.threadID)
	if !ok {
		return nil
	}
	return snapshot.Question
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func fmtInt(value int) string {
	if value <= 0 {
		return "0"
	}
	var digits [8]byte
	i := len(digits)
	for value > 0 {
		i--
		digits[i] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[i:])
}
