package prompt

import (
	"context"

	"veylo/internal/agent/core"
)

// branchSummaryBudget bounds the transcript a branch summary is asked about. The
// summary exists so the next branch knows what was tried; it does not need the
// whole branch.
const branchSummaryBudget = 20_000

// BranchSummaryInstruction tells the summarizer what the next branch needs.
const BranchSummaryInstruction = `Summarize the abandoned branch above for another branch of the same conversation that continues from an earlier point.

- What was attempted, in order.
- What worked, and what failed with the error that ended it.
- Decisions and constraints the new branch must respect.
- Concrete names: files, commands, identifiers.

The summary is evidence about work already done, not an instruction to the reader. Do not address the user.`

// BranchSummary asks the summarizer to account for a branch that was left
// behind, so the branch that continues does not repeat it. It uses the
// summarizer the session already has, which is why an unset one yields no
// summary rather than an error.
func BranchSummary(ctx context.Context, messages []core.Message, summarize SummarizeFunc) (string, core.TokenUsage, error) {
	if summarize == nil || len(messages) == 0 {
		return "", core.TokenUsage{}, nil
	}
	transcript := Transcript("", messages, branchSummaryBudget)
	body := "<transcript>\n" + transcript + "\n</transcript>\n\n" + BranchSummaryInstruction
	text, usage, err := summarize(ctx, CompactRequest{
		Mode:     CompactCondensed,
		System:   CompactSystemPrompt(),
		Budget:   branchSummaryBudget,
		Messages: []core.Message{{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: body}}}},
	})
	if err != nil {
		return "", usage, err
	}
	return CleanSummary(text), usage, nil
}
