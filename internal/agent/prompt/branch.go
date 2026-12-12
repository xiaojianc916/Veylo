package prompt

import (
	"context"

	"veylo/internal/agent/core"
)

const branchSummaryBudget = 20_000

const BranchSummaryInstruction = `Summarize the abandoned branch above for another branch of the same conversation that continues from an earlier point.

- What was attempted, in order.
- What worked, and what failed with the error that ended it.
- Decisions and constraints the new branch must respect.
- Concrete names: files, commands, identifiers.

The summary is evidence about work already done, not an instruction to the reader. Do not address the user.`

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
