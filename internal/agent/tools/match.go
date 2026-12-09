package tools

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// MatchStrategy names how an edit's old text was found. The order is the order
// the matcher tries: exact first, then increasingly forgiving forms. A broad
// match is only accepted when it identifies one unique block, so an edit can
// repair a copy/paste mismatch without ever guessing between two candidates.
type MatchStrategy string

const (
	MatchExact              MatchStrategy = "exact"
	MatchQuoteNormalized    MatchStrategy = "quote_normalized"
	MatchLineNumberStripped MatchStrategy = "line_number_prefix_stripped"
	MatchEscapeNormalized   MatchStrategy = "escape_normalized"
	MatchUnicodeEscape      MatchStrategy = "unicode_escape_normalized"
	MatchLineTrimmed        MatchStrategy = "line_trimmed"
	MatchIndentationFlex    MatchStrategy = "indentation_flexible"
	MatchBlockAnchor        MatchStrategy = "block_anchor"
)

// MatchResult is the outcome of findEditMatch. ActualString is the exact text
// in the file, which is what gets replaced; Strategy explains the repair.
type MatchResult struct {
	Status         string // matched, ambiguous, not_found
	ActualString   string
	Strategy       MatchStrategy
	CandidateCount int
}

const blockAnchorMinSimilarity = 0.8

func isBroadMatcher(strategy MatchStrategy) bool {
	switch strategy {
	case MatchLineTrimmed, MatchIndentationFlex, MatchBlockAnchor:
		return true
	}
	return false
}

// findEditMatch locates search in content using the ZCode matcher ladder.
func findEditMatch(content, search string, replaceAll bool) MatchResult {
	if candidates := exactCandidates(content, search); len(candidates) > 0 {
		return matchResult(MatchExact, candidates)
	}
	strategies := []MatchStrategy{
		MatchQuoteNormalized, MatchLineNumberStripped, MatchEscapeNormalized,
		MatchUnicodeEscape, MatchLineTrimmed, MatchIndentationFlex, MatchBlockAnchor,
	}
	for _, strategy := range strategies {
		if replaceAll && isBroadMatcher(strategy) {
			continue
		}
		candidates := strategyCandidates(strategy, content, search)
		if len(candidates) == 0 {
			continue
		}
		return matchResult(strategy, candidates)
	}
	return MatchResult{Status: "not_found"}
}

type candidate struct {
	value string
	index int
}

func matchResult(strategy MatchStrategy, candidates []candidate) MatchResult {
	unique := map[string]bool{}
	for _, c := range candidates {
		unique[c.value] = true
	}
	if len(unique) != 1 {
		return MatchResult{Status: "ambiguous", Strategy: strategy, CandidateCount: len(candidates)}
	}
	for value := range unique {
		return MatchResult{Status: "matched", ActualString: value, Strategy: strategy, CandidateCount: len(candidates)}
	}
	return MatchResult{Status: "not_found"}
}

func strategyCandidates(strategy MatchStrategy, content, search string) []candidate {
	switch strategy {
	case MatchQuoteNormalized:
		return normalizedCandidates(content, search, normalizeQuotes)
	case MatchLineNumberStripped:
		stripped := stripReadLineNumberPrefixes(search)
		if stripped == "" || stripped == search {
			return nil
		}
		return exactCandidates(content, stripped)
	case MatchEscapeNormalized:
		unescaped := unescapeVisible(search)
		if unescaped == search {
			return nil
		}
		return exactCandidates(content, unescaped)
	case MatchUnicodeEscape:
		unescaped := unescapeUnicode(search)
		if unescaped == search {
			return nil
		}
		return exactCandidates(content, unescaped)
	case MatchLineTrimmed:
		return lineTrimmedCandidates(content, search)
	case MatchIndentationFlex:
		return indentationFlexibleCandidates(content, search)
	case MatchBlockAnchor:
		return blockAnchorCandidates(content, search)
	}
	return nil
}

func exactCandidates(content, search string) []candidate {
	if search == "" {
		return nil
	}
	var out []candidate
	start := 0
	for {
		i := strings.Index(content[start:], search)
		if i < 0 {
			break
		}
		index := start + i
		out = append(out, candidate{value: search, index: index})
		start = index + len(search)
	}
	return out
}

func normalizedCandidates(content, search string, normalize func(string) string) []candidate {
	// Normalizing both sides can change byte lengths (curly quotes are 3
	// bytes, straight ones are 1), so map normalized offsets back to the
	// original content by walking runes.
	normalizedContent := normalize(content)
	normalizedSearch := normalize(search)
	if normalizedSearch == search {
		return nil
	}
	offsets := normalizeOffsets(content, normalize)
	var out []candidate
	start := 0
	for {
		i := strings.Index(normalizedContent[start:], normalizedSearch)
		if i < 0 {
			break
		}
		ns := start + i
		ne := ns + len(normalizedSearch)
		os, oe := offsets[ns], offsets[ne]
		out = append(out, candidate{value: content[os:oe]})
		start = ne
	}
	return out
}

// normalizeOffsets maps an offset in the normalized string to the original.
func normalizeOffsets(content string, normalize func(string) string) map[int]int {
	out := map[int]int{0: 0}
	var normalized strings.Builder
	origBytes := 0
	for _, r := range content {
		piece := normalize(string(r))
		normalized.WriteString(piece)
		origBytes += utf8.RuneLen(r)
		out[normalized.Len()] = origBytes
	}
	return out
}

func lineTrimmedCandidates(content, search string) []candidate {
	contentLines := splitLines(content)
	searchLines := trimTrailingEmpty(splitLines(search))
	if len(searchLines) == 0 {
		return nil
	}
	var out []candidate
	for i := 0; i+len(searchLines) <= len(contentLines); i++ {
		ok := true
		for j := range searchLines {
			if strings.TrimSpace(contentLines[i+j]) != strings.TrimSpace(searchLines[j]) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, candidate{value: joinLines(contentLines[i : i+len(searchLines)]), index: i})
		}
	}
	return out
}

func indentationFlexibleCandidates(content, search string) []candidate {
	contentLines := splitLines(content)
	searchLines := trimTrailingEmpty(splitLines(search))
	if len(searchLines) < 2 {
		return nil
	}
	want := removeCommonIndent(searchLines)
	var out []candidate
	for i := 0; i+len(searchLines) <= len(contentLines); i++ {
		block := contentLines[i : i+len(searchLines)]
		if removeCommonIndent(block) == want {
			out = append(out, candidate{value: joinLines(block), index: i})
		}
	}
	return out
}

func blockAnchorCandidates(content, search string) []candidate {
	contentLines := splitLines(content)
	searchLines := trimTrailingEmpty(splitLines(search))
	if len(searchLines) < 3 {
		return nil
	}
	first := strings.TrimSpace(searchLines[0])
	last := strings.TrimSpace(searchLines[len(searchLines)-1])
	var out []candidate
	for i := 0; i+len(searchLines) <= len(contentLines); i++ {
		block := contentLines[i : i+len(searchLines)]
		if strings.TrimSpace(block[0]) != first || strings.TrimSpace(block[len(block)-1]) != last {
			continue
		}
		if averageMiddleSimilarity(block, searchLines) < blockAnchorMinSimilarity {
			continue
		}
		out = append(out, candidate{value: joinLines(block), index: i})
	}
	return out
}

func averageMiddleSimilarity(block, search []string) float64 {
	if len(search) <= 2 {
		return 1
	}
	total := 0.0
	for i := 1; i < len(search)-1; i++ {
		total += lineSimilarity(block[i], search[i])
	}
	return total / float64(len(search)-2)
}

// lineSimilarity is 1 - normalized edit distance.
func lineSimilarity(a, b string) float64 {
	ar, br := []rune(a), []rune(b)
	longest := max(len(ar), len(br))
	if longest == 0 {
		return 1
	}
	return 1 - float64(levenshteinDistance(a, b))/float64(longest)
}

func trimTrailingEmpty(lines []string) []string {
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func removeCommonIndent(lines []string) string {
	minIndent := -1
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if minIndent < 0 || indent < minIndent {
			minIndent = indent
		}
	}
	if minIndent <= 0 {
		return joinLines(lines)
	}
	out := make([]string, len(lines))
	for i, line := range lines {
		if len(line) >= minIndent {
			out[i] = line[minIndent:]
		} else {
			out[i] = line
		}
	}
	return joinLines(out)
}

// stripReadLineNumberPrefixes removes the "  12\t" prefix Read adds, so a
// model that copies a numbered block can still edit.
func stripReadLineNumberPrefixes(text string) string {
	prefix := regexp.MustCompile(`^\s*\d+\t`)
	lines := splitLines(text)
	matched := 0
	for i, line := range lines {
		if prefix.MatchString(line) {
			lines[i] = prefix.ReplaceAllString(line, "")
			matched++
		}
	}
	if matched == 0 {
		return text
	}
	return joinLines(lines)
}

// unescapeVisible turns literal \n, \t, \", \\ sequences from a model's JSON
// quoting back into characters. It scans instead of using a replacer, so an
// escaped backslash followed by "n" stays a backslash and an n.
func unescapeVisible(text string) string {
	if !strings.Contains(text, `\`) {
		return text
	}
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] != '\\' || i+1 >= len(text) {
			b.WriteByte(text[i])
			continue
		}
		switch text[i+1] {
		case 'n':
			b.WriteByte('\n')
			i++
		case 't':
			b.WriteByte('\t')
			i++
		case 'r':
			b.WriteByte('\r')
			i++
		case '"':
			b.WriteByte('"')
			i++
		case '\'':
			b.WriteByte('\'')
			i++
		case '\\':
			b.WriteByte('\\')
			i++
		default:
			b.WriteByte(text[i])
		}
	}
	return b.String()
}

func unescapeUnicode(text string) string {
	escape := regexp.MustCompile(`\\u([0-9a-fA-F]{4})`)
	return escape.ReplaceAllStringFunc(text, func(m string) string {
		var r rune
		fmt.Sscanf(m[2:], "%04x", &r)
		if r == 0 {
			return m
		}
		return string(r)
	})
}

const (
	leftSingleCurly  = "‘"
	rightSingleCurly = "’"
	leftDoubleCurly  = "“"
	rightDoubleCurly = "”"
)

func normalizeQuotes(text string) string {
	return strings.NewReplacer(
		leftSingleCurly, "'", rightSingleCurly, "'",
		leftDoubleCurly, `"`, rightDoubleCurly, `"`,
	).Replace(text)
}

// preserveQuoteStyle rewrites the replacement with curly quotes when the
// matched original used them, so an edit does not change typography.
func preserveQuoteStyle(oldString, actualOld, newString string) string {
	if oldString == actualOld {
		return newString
	}
	out := newString
	if strings.ContainsAny(actualOld, leftDoubleCurly+rightDoubleCurly) {
		out = applyCurlyDouble(out)
	}
	if strings.ContainsAny(actualOld, leftSingleCurly+rightSingleCurly) {
		out = applyCurlySingle(out)
	}
	return out
}

func applyCurlyDouble(text string) string {
	var b strings.Builder
	open := true
	for _, r := range text {
		if r != '"' {
			b.WriteRune(r)
			continue
		}
		if open {
			b.WriteString(leftDoubleCurly)
		} else {
			b.WriteString(rightDoubleCurly)
		}
		open = !open
	}
	return b.String()
}

func applyCurlySingle(text string) string {
	var b strings.Builder
	open := true
	for _, r := range text {
		if r != '\'' {
			b.WriteRune(r)
			continue
		}
		if open {
			b.WriteString(leftSingleCurly)
		} else {
			b.WriteString(rightSingleCurly)
		}
		open = !open
	}
	return b.String()
}

// normalizeReplacementForMatch undoes visible escapes when the search matched
// through the escape-normalized strategy, so the file receives real newlines.
func normalizeReplacementForMatch(strategy MatchStrategy, newString string) string {
	if strategy == MatchEscapeNormalized {
		return unescapeVisible(newString)
	}
	return newString
}

// applyEdit replaces the matched text. replaceAll uses strings.Replace in
// contrast to the single call, which is already guaranteed unique by the matcher.
func applyEdit(content, actualOld, actualNew string, replaceAll bool) string {
	if replaceAll {
		return strings.ReplaceAll(content, actualOld, actualNew)
	}
	return strings.Replace(content, actualOld, actualNew, 1)
}

// countOccurrences is used to enforce uniqueness after a fuzzy match narrowed
// the block.
func countOccurrences(content, text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(content, text)
}
