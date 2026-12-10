package agentbench

import "testing"

// TestCapabilities runs the whole deterministic matrix. Every category is
// independent; a failure is recorded and the suite continues so one report
// shows the complete picture.
func TestCapabilities(t *testing.T) {
	cases := make([]capabilityCase, 0, 96)
	cases = append(cases, streamCases()...)
	cases = append(cases, promptCases()...)
	cases = append(cases, compactionCases()...)
	cases = append(cases, fileToolCases()...)
	cases = append(cases, searchToolCases()...)
	cases = append(cases, shellToolCases()...)
	cases = append(cases, webToolCases()...)
	cases = append(cases, permissionCases()...)
	cases = append(cases, sessionCases()...)
	cases = append(cases, hookCases()...)
	cases = append(cases, subagentCases()...)
	cases = append(cases, extensionCases()...)
	validateMatrix(t, cases)
	runCapabilities(t, cases)
}

// validateMatrix keeps the report honest: every case belongs to a declared
// category and has a unique ID, so the score cannot silently lose or double a
// case.
func validateMatrix(t *testing.T, cases []capabilityCase) {
	t.Helper()
	known := map[string]bool{}
	for _, category := range Categories() {
		known[category.Name] = true
	}
	seen := map[string]bool{}
	for _, c := range cases {
		if c.ID == "" || c.Title == "" {
			t.Fatalf("case has no ID or title: %+v", c)
		}
		if seen[c.ID] {
			t.Fatalf("duplicate case ID %q", c.ID)
		}
		seen[c.ID] = true
		if !known[c.Category] {
			t.Fatalf("case %s uses unknown category %q", c.ID, c.Category)
		}
		switch c.Ref {
		case RefZCode, RefOI, RefBoth, RefCore:
		default:
			t.Fatalf("case %s has unknown reference %q", c.ID, c.Ref)
		}
		if c.Weight < 1 || c.Weight > 3 {
			t.Fatalf("case %s has weight %d", c.ID, c.Weight)
		}
	}
}
