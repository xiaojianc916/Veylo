// Command agentbench runs the agent benchmark suite and writes one report.
//
//	go run ./scripts/agentbench
//	go run ./scripts/agentbench -benchtime 500ms
//	go run ./scripts/agentbench -no-bench
//
// It runs the deterministic capability matrix and the Go benchmarks in
// internal/agentbench, merges their output with the budgets declared in
// internal/agentbench/spec.go, and writes docs/benchmarks/REPORT.md plus
// latest.json. Exit status is non-zero only when the suite could not run; a
// capability failure is a result, not a tooling error.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"veylo/internal/agentbench"
)

func main() {
	benchTime := flag.String("benchtime", "300ms", "benchtime passed to go test -bench")
	benchCount := flag.Int("benchcount", 3, "go test -count for benchmarks; rows are medianed")
	outDir := flag.String("out", filepath.Join("docs", "benchmarks"), "directory for REPORT.md and latest.json")
	noBench := flag.Bool("no-bench", false, "skip the performance half")
	noCap := flag.Bool("no-cap", false, "skip the capability half")
	flag.Parse()

	root, err := findRoot()
	if err != nil {
		fail(err)
	}

	started := time.Now()
	var capability agentbench.CapabilityEnvelope
	var benchResults []agentbench.BenchResult
	if !*noCap {
		envelope, output, err := runCapabilities(root)
		if err != nil {
			fail(err)
		}
		capability = envelope
		if strings.TrimSpace(output) != "" {
			fmt.Print(output)
		}
	}
	if !*noBench {
		results, output, err := runBenchmarks(root, *benchTime, *benchCount)
		if err != nil {
			fail(err)
		}
		benchResults = results
		if strings.TrimSpace(output) != "" {
			fmt.Print(output)
		}
	}

	report := agentbench.Report{
		SuiteVersion: agentbench.SuiteVersion,
		GeneratedAt:  time.Now().UTC(),
		Environment:  environment(root),
		Capability:   capability.Cases,
		Performance:  benchResults,
		BenchSpecs:   agentbench.Benchmarks(),
	}
	report.Notes = buildNotes(report)

	if err := os.MkdirAll(filepath.Join(root, *outDir), 0o755); err != nil {
		fail(err)
	}
	jsonPath := filepath.Join(root, *outDir, "latest.json")
	mdPath := filepath.Join(root, *outDir, "REPORT.md")
	writeJSON(jsonPath, report)
	writeMarkdown(mdPath, report, capability)

	capScore := agentbench.ScoreCapability(report.Capability)
	perfScore := agentbench.ScorePerformance(report.Performance)
	overall := agentbench.OverallScore(capScore, perfScore)
	fmt.Printf("\nresult: capability %.1f, performance %.1f, overall %.1f (%s) in %s\n",
		capScore, perfScore, overall, agentbench.Grade(overall), time.Since(started).Truncate(time.Second))
	fmt.Printf("report: %s\n", mdPath)
	fmt.Printf("data:   %s\n", jsonPath)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "agentbench:", err)
	os.Exit(1)
}

// findRoot walks up to the module root so the command works from any subdir.
func findRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found above %s", dir)
		}
		dir = parent
	}
}

// runCapabilities executes the capability test with a JSON side channel. A
// failing case still produces a report; only a missing report is a tooling
// error.
func runCapabilities(root string) (agentbench.CapabilityEnvelope, string, error) {
	dir, err := os.MkdirTemp("", "agentbench-caps-*")
	if err != nil {
		return agentbench.CapabilityEnvelope{}, "", err
	}
	defer os.RemoveAll(dir)
	cmd := exec.Command("go", "test", "./internal/agentbench",
		"-run", "^TestCapabilities$", "-count=1", "-timeout", "20m")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "AGENT_BENCH_OUT="+dir)
	output, _ := cmd.CombinedOutput()
	data, err := os.ReadFile(filepath.Join(dir, "capabilities.json"))
	if err != nil {
		return agentbench.CapabilityEnvelope{}, string(output),
			fmt.Errorf("capability run produced no report: %w\n%s", err, output)
	}
	var envelope agentbench.CapabilityEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return agentbench.CapabilityEnvelope{}, string(output), err
	}
	return envelope, "", nil
}

// runBenchmarks executes the benchmarks and parses go test's table. The
// package also contains the capability tests, so -run '^$' keeps them out.
func runBenchmarks(root, benchtime string, count int) ([]agentbench.BenchResult, string, error) {
	cmd := exec.Command("go", "test", "./internal/agentbench",
		"-run", "^$", "-bench", "^Benchmark", "-benchmem",
		"-benchtime", benchtime, "-count", strconv.Itoa(count), "-timeout", "30m")
	cmd.Dir = root
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, string(output), fmt.Errorf("benchmark run failed: %w\n%s", err, output)
	}
	results := medianBenchmarks(parseBenchmarks(string(output)))
	if len(results) == 0 {
		return nil, string(output), fmt.Errorf("benchmark run produced no rows")
	}
	return results, "", nil
}

// medianBenchmarks folds repeated -count runs into one row per benchmark, so
// one noisy sample cannot decide the verdict.
func medianBenchmarks(rows []agentbench.BenchResult) []agentbench.BenchResult {
	grouped := map[string][]agentbench.BenchResult{}
	var order []string
	for _, row := range rows {
		if _, seen := grouped[row.Name]; !seen {
			order = append(order, row.Name)
		}
		grouped[row.Name] = append(grouped[row.Name], row)
	}
	out := make([]agentbench.BenchResult, 0, len(order))
	for _, name := range order {
		runs := grouped[name]
		out = append(out, agentbench.BenchResult{
			Name:       name,
			Iterations: len(runs),
			NSOp:       medianFloat(runs, func(r agentbench.BenchResult) float64 { return r.NSOp }),
			BytesOp:    medianFloat(runs, func(r agentbench.BenchResult) float64 { return r.BytesOp }),
			AllocsOp:   medianFloat(runs, func(r agentbench.BenchResult) float64 { return r.AllocsOp }),
		})
	}
	return out
}

func medianFloat(runs []agentbench.BenchResult, pick func(agentbench.BenchResult) float64) float64 {
	if len(runs) == 0 {
		return 0
	}
	values := make([]float64, len(runs))
	for i, run := range runs {
		values[i] = pick(run)
	}
	sort.Float64s(values)
	return values[len(values)/2]
}

// parseBenchmarks reads rows like:
//
//	BenchmarkRead1MB-20  6  50305500 ns/op  21.87 MB/s  45105796 B/op  718390 allocs/op
func parseBenchmarks(output string) []agentbench.BenchResult {
	var results []agentbench.BenchResult
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 5 || !strings.HasPrefix(fields[0], "Benchmark") {
			continue
		}
		name := strings.SplitN(strings.TrimPrefix(fields[0], "Benchmark"), "-", 2)[0]
		iterations, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}
		row := agentbench.BenchResult{Name: name, Iterations: iterations}
		for i := 2; i+1 < len(fields); i += 2 {
			value, err := strconv.ParseFloat(fields[i], 64)
			if err != nil {
				continue
			}
			switch fields[i+1] {
			case "ns/op":
				row.NSOp = value
			case "B/op":
				row.BytesOp = value
			case "allocs/op":
				row.AllocsOp = value
			}
		}
		if row.NSOp > 0 {
			results = append(results, row)
		}
	}
	return results
}

// environment records the machine, because a report without hardware context
// cannot be compared with another one.
func environment(root string) agentbench.Environment {
	env := agentbench.Environment{
		OS: runtime.GOOS, Arch: runtime.GOARCH, NumCPU: runtime.NumCPU(),
		GoVersion: runtime.Version(),
	}
	if out, err := exec.Command("git", "-C", root, "rev-parse", "--short", "HEAD").Output(); err == nil {
		env.Commit = strings.TrimSpace(string(out))
	}
	env.CPUTimeNote = cpuModel()
	return env
}

func cpuModel() string {
	switch runtime.GOOS {
	case "windows":
		if out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
			"(Get-CimInstance Win32_Processor).Name").Output(); err == nil {
			if text := strings.TrimSpace(string(out)); text != "" {
				return text
			}
		}
	case "linux":
		if data, err := os.ReadFile("/proc/cpuinfo"); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "model name") {
					_, value, _ := strings.Cut(line, ":")
					return strings.TrimSpace(value)
				}
			}
		}
	case "darwin":
		if out, err := exec.Command("sysctl", "-n", "machdep.cpu.brand_string").Output(); err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return ""
}

func buildNotes(report agentbench.Report) []string {
	var notes []string
	failed := 0
	for _, c := range report.Capability {
		if c.Status == "fail" {
			failed++
		}
	}
	if failed > 0 {
		notes = append(notes, fmt.Sprintf("%d capability cases failed; see the failure table for the exact behaviour.", failed))
	}
	measured := map[string]agentbench.BenchResult{}
	for _, r := range report.Performance {
		measured[r.Name] = r
	}
	type ratio struct {
		spec  agentbench.BenchmarkSpec
		value float64
	}
	var tight []ratio
	missing := 0
	for _, spec := range report.BenchSpecs {
		r, ok := measured[spec.Name]
		if !ok {
			missing++
			continue
		}
		if spec.BudgetNS > 0 {
			tight = append(tight, ratio{spec: spec, value: r.NSOp / spec.BudgetNS})
		}
	}
	if missing > 0 {
		notes = append(notes, fmt.Sprintf("%d benchmarks produced no measurement.", missing))
	}
	sort.Slice(tight, func(i, j int) bool { return tight[i].value > tight[j].value })
	for i := 0; i < len(tight) && i < 3; i++ {
		if tight[i].value >= 0.5 {
			notes = append(notes, fmt.Sprintf("%s uses %.0f%% of its budget (%s); it is the closest to a regression.",
				tight[i].spec.Title, tight[i].value*100, agentbench.FormatDuration(tight[i].spec.BudgetNS)))
		}
	}
	return notes
}

func writeJSON(path string, report agentbench.Report) {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		fail(err)
	}
}

// writeMarkdown renders the human-readable half. Tables use the same numbers
// as the JSON, so the two never drift.
func writeMarkdown(path string, report agentbench.Report, envelope agentbench.CapabilityEnvelope) {
	var b strings.Builder
	env := report.Environment
	capScore := agentbench.ScoreCapability(report.Capability)
	perfScore := agentbench.ScorePerformance(report.Performance)
	overall := agentbench.OverallScore(capScore, perfScore)

	fmt.Fprintf(&b, "# Veylo Agent 基准测试报告\n\n")
	fmt.Fprintf(&b, "- 套件版本：%s\n", report.SuiteVersion)
	fmt.Fprintf(&b, "- 生成时间：%s\n", report.GeneratedAt.Local().Format("2006-01-02 15:04:05"))
	if env.Commit != "" {
		fmt.Fprintf(&b, "- 提交：`%s`\n", env.Commit)
	}
	fmt.Fprintf(&b, "- 环境：%s / %s，%d 核，Go %s", env.OS, env.Arch, env.NumCPU, env.GoVersion)
	if env.CPUTimeNote != "" {
		fmt.Fprintf(&b, "，%s", env.CPUTimeNote)
	}
	b.WriteString("\n")
	if envelope.Duration > 0 {
		fmt.Fprintf(&b, "- 能力用例耗时：%.2fs\n", envelope.Duration/1000)
	}
	b.WriteString("\n")

	passed, failed, skipped := 0, 0, 0
	for _, c := range report.Capability {
		switch c.Status {
		case "pass":
			passed++
		case "fail":
			failed++
		case "skip":
			skipped++
		}
	}
	fmt.Fprintf(&b, "## 总览\n\n")
	fmt.Fprintf(&b, "| 指标 | 得分 |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| 能力（%d 用例：%d 通过 / %d 失败 / %d 跳过） | %.1f |\n", len(report.Capability), passed, failed, skipped, capScore)
	fmt.Fprintf(&b, "| 性能（%d/%d 基准） | %.1f |\n", len(report.Performance), len(report.BenchSpecs), perfScore)
	fmt.Fprintf(&b, "| 综合（能力 60%% + 性能 40%%） | **%.1f（%s）** |\n\n",
		overall, agentbench.Grade(overall))

	b.WriteString("能力得分是按权重计算的通过率；性能得分按预算分档：预算内 100，两倍预算内 70，超过 0。")
	b.WriteString("预算是回归护栏（基线的约 3 倍），不是行业基准。\n\n")

	writeCapabilitySection(&b, report)
	writePerformanceSection(&b, report)
	b.WriteString("## 复现\n\n```bash\ngo run ./scripts/agentbench\n```\n\n")
	b.WriteString("实时模型用例（可选，需要凭据）：\n\n```bash\nVEYLO_BENCH_LIVE=1 VEYLO_BENCH_BASE_URL=... VEYLO_BENCH_API_KEY=... VEYLO_BENCH_MODEL=... \\\n  go test ./internal/agentbench -run '^TestLiveCapabilities$' -v -count=1\n```\n\n")

	if len(report.Notes) > 0 {
		b.WriteString("## 备注\n\n")
		for _, note := range report.Notes {
			fmt.Fprintf(&b, "- %s\n", note)
		}
		b.WriteString("\n")
	}

	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		fail(err)
	}
}

func writeCapabilitySection(b *strings.Builder, report agentbench.Report) {
	b.WriteString("## 能力矩阵\n\n")
	b.WriteString("| 类别 | 通过/总数 | 加权得分 |\n| --- | --- | --- |\n")
	grouped := agentbench.CapabilityByCategory(report.Capability)
	for _, category := range agentbench.Categories() {
		cases := grouped[category.Name]
		if len(cases) == 0 {
			continue
		}
		passed, total := 0, 0
		for _, c := range cases {
			total++
			if c.Status == "pass" {
				passed++
			}
		}
		fmt.Fprintf(b, "| %s | %d/%d | %.0f |\n", category.Title, passed, total, agentbench.ScoreCapability(cases))
	}
	b.WriteString("\n")

	if len(report.Capability) == 0 {
		return
	}
	b.WriteString("### 失败用例\n\n")
	failures := 0
	for _, c := range report.Capability {
		if c.Status != "fail" {
			continue
		}
		failures++
		fmt.Fprintf(b, "- **%s**（%s）：%s\n", c.Title, c.ID, compactDetail(c.Detail))
	}
	if failures == 0 {
		b.WriteString("无。\n")
	}
	b.WriteString("\n本套件发现的历史缺陷与修复记录见 [FINDINGS.md](FINDINGS.md)。\n\n")

	b.WriteString("### 参考覆盖\n\n")
	b.WriteString("| 参考来源 | 用例数 | 通过 |\n| --- | --- | --- |\n")
	sources := []struct {
		ref   string
		label string
	}{
		{agentbench.RefZCode, "ZCode"},
		{agentbench.RefOI, "oi"},
		{agentbench.RefBoth, "ZCode + oi"},
		{agentbench.RefCore, "Veylo 不变量"},
	}
	for _, source := range sources {
		count, passed := 0, 0
		for _, c := range report.Capability {
			if c.Ref != source.ref {
				continue
			}
			count++
			if c.Status == "pass" {
				passed++
			}
		}
		if count > 0 {
			fmt.Fprintf(b, "| %s | %d | %d |\n", source.label, count, passed)
		}
	}
	b.WriteString("\n")
}

// compactDetail makes one failure readable: newlines collapse, pathological
// runs of one character shrink, and the whole thing is capped.
func compactDetail(detail string) string {
	if detail == "" {
		return "（无详情）"
	}
	detail = strings.ReplaceAll(detail, "\n", " ")
	detail = strings.Join(strings.Fields(detail), " ")
	detail = collapseRuns(detail, 40)
	if len([]rune(detail)) > 320 {
		detail = string([]rune(detail)[:320]) + "…"
	}
	return detail
}

// collapseRuns shortens a repeated character run such as the body of a large
// file echoed by a failed assertion.
func collapseRuns(text string, limit int) string {
	runes := []rune(text)
	var b strings.Builder
	for i := 0; i < len(runes); {
		j := i + 1
		for j < len(runes) && runes[j] == runes[i] {
			j++
		}
		if j-i > limit {
			b.WriteRune(runes[i])
			b.WriteString("…")
		} else {
			b.WriteString(string(runes[i:j]))
		}
		i = j
	}
	return b.String()
}

func writePerformanceSection(b *strings.Builder, report agentbench.Report) {
	b.WriteString("## 性能基准\n\n")
	b.WriteString("单次操作耗时；B/op 与 allocs/op 来自 `-benchmem`。\n\n")
	b.WriteString("| 基准 | 分类 | 耗时 | B/op | allocs/op | 预算 | 预算占用 | 判定 |\n")
	b.WriteString("| --- | --- | ---: | ---: | ---: | ---: | ---: | --- |\n")
	measured := map[string]agentbench.BenchResult{}
	for _, r := range report.Performance {
		measured[r.Name] = r
	}
	for _, spec := range report.BenchSpecs {
		r, ok := measured[spec.Name]
		if !ok {
			fmt.Fprintf(b, "| %s | %s | — | — | — | %s | — | 未运行 |\n",
				spec.Title, spec.Category, agentbench.FormatDuration(spec.BudgetNS))
			continue
		}
		score := agentbench.ScoreBenchmark(r.NSOp, spec.BudgetNS)
		verdict := "通过"
		if score == 0 {
			verdict = "超出预算"
		} else if score < 100 {
			verdict = "接近上限"
		}
		ratio := 0.0
		if spec.BudgetNS > 0 {
			ratio = r.NSOp / spec.BudgetNS * 100
		}
		fmt.Fprintf(b, "| %s | %s | %s | %.0f | %.0f | %s | %.0f%% | %s |\n",
			spec.Title, spec.Category, agentbench.FormatDuration(r.NSOp),
			r.BytesOp, r.AllocsOp, agentbench.FormatDuration(spec.BudgetNS), ratio, verdict)
	}
	b.WriteString("\n")
}
