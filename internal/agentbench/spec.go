package agentbench

import (
	"fmt"
	"sort"
	"time"
)

const SuiteVersion = "1.0.0"

const (
	RefZCode = "zcode"
	RefOI    = "oi"
	RefBoth  = "both"
	RefCore  = "core"
)

type Category struct {
	Name  string
	Title string
	Note  string
}

func Categories() []Category {
	return []Category{
		{"stream", "流式与回合循环", "文本/推理/工具增量聚合、续写、重试、取消、多步循环"},
		{"tools-fs", "文件工具", "Read/Write/Edit/ApplyPatch 的窗口、stale、模糊匹配与编码保持"},
		{"tools-search", "搜索工具", "Glob/Grep 的模式、排序、上下文与输出模式"},
		{"tools-shell", "Shell 与后台任务", "退出码、超时、后台进程、输出读取与终止"},
		{"tools-web", "Web 工具", "私网阻断、HTML 转文本、重定向与缓存"},
		{"permissions", "权限与安全", "模式矩阵、规则、边界、保护路径、批量审批、fail-closed"},
		{"prompt", "Prompt 与工具契约", "分区、schema 方言、deferred 工具、历史修复"},
		{"compaction", "上下文压缩", "micro/summary boundary、反应式压缩、read 水合"},
		{"session", "会话与恢复", "投影纯函数、快照、崩溃恢复、fork/rewind、steer"},
		{"hooks", "生命周期 Hooks", "提示词拒绝、参数改写、审批钩子、Stop 续跑"},
		{"subagents", "子代理与任务", "前台/后台、工具过滤、终止、深度限制"},
		{"extensions", "Skill/Memory/交互", "技能加载、记忆作用域、ask_user、submit_plan"},
	}
}

type BenchmarkSpec struct {
	Name     string
	Title    string
	Category string
	Impact   string
	Weight   int
	BudgetNS float64
}

func Benchmarks() []BenchmarkSpec {
	return []BenchmarkSpec{
		{"TurnEmpty", "空回合（1 次模型调用）", "turn", "每次对话往返的固定开销", 3, 1e6},
		{"TurnOneTool", "单工具回合（读文件后回答）", "turn", "最常见的一问一工具路径", 3, 4e6},
		{"TurnFourSteps", "四步工具回合", "turn", "多步任务的循环与事件开销", 3, 15e6},
		{"TurnParallelTools8", "8 个并行只读工具", "turn", "并行调度与冲突分组", 2, 24e6},
		{"Read1MB", "读取 1 MB 文本", "tools-fs", "大文件读取与行号格式化", 3, 120e6},
		{"Read2000Lines", "读取 2000 行窗口", "tools-fs", "默认窗口的常规读取", 2, 6e6},
		{"Grep200Files", "跨 200 文件 grep", "tools-search", "代码库内容检索", 2, 35e6},
		{"Glob1000Files", "1000 文件 glob", "tools-search", "文件模式匹配与 mtime 排序", 2, 60e6},
		{"EditExact", "精确 edit", "tools-fs", "常规替换路径", 2, 3e6},
		{"EditFuzzy", "模糊 edit（缩进/引号漂移）", "tools-fs", "模型参数漂移时的修复路径", 2, 3e6},
		{"ApplyPatch", "apply_patch 多段更新", "tools-fs", "结构化补丁的全量预检与写入", 2, 3e6},
		{"WriteAtomic", "原子写文件", "tools-fs", "写入与编码保持", 2, 4e6},
		{"PromptAssemble20", "组装 20 条历史", "prompt", "短会话每步的 prompt 开销", 3, 1e5},
		{"PromptAssemble1000", "组装 1000 条历史", "prompt", "长会话每步的 prompt 开销", 3, 1e6},
		{"Estimate1000Messages", "估算 1000 条消息 tokens", "prompt", "压缩阈值判断的每次开销", 2, 250e3},
		{"Microcompact500", "microcompact 500 条结果", "compaction", "旧工具结果的压缩", 2, 1500e3},
		{"Repair1000", "修复 1000 条历史", "prompt", "每个 provider 请求前的协议修复", 2, 5e6},
		{"ProjectionReplay1000", "重放 1000 个事件", "session", "打开会话的投影成本", 3, 15e6},
		{"SessionOpen1000", "打开含 1000 轮的会话", "session", "恢复长线程的用户等待", 3, 25e6},
		{"EventAppend", "追加单个事件", "session", "每步事件写入吞吐", 3, 12e3},
		{"SchemaValidate", "校验工具参数 schema", "tools-fs", "每次工具调用的前置校验", 2, 50e3},
		{"PolicyDecide", "权限决策", "permissions", "每次工具调用的策略判断", 3, 4e6},
		{"ResolveToolSet50", "解析 50 个工具的集合", "prompt", "每轮重新解析工具集", 2, 200e3},
		{"ToolSearch", "deferred 工具检索", "prompt", "超大工具集的按需加载", 1, 80e3},
		{"Fork1000", "fork 1000 事件会话", "session", "从历史分叉新会话", 2, 15e6},
		{"ConcurrentTurns8", "8 个会话并发回合", "turn", "多会话并行时的伸缩性", 2, 5e6},
		{"ShellForeground", "前台 shell 往返", "tools-shell", "进程启动与输出捕获", 1, 1.5e9},
		{"JSONEncodeEvent", "事件 JSON 编码", "session", "事件写入的序列化成本", 2, 20e3},
		{"TokenEstimate1MB", "估算 1 MB 文本 tokens", "prompt", "大结果进入预算判断的成本", 1, 1500e3},
	}
}

type CaseResult struct {
	ID       string             `json:"id"`
	Category string             `json:"category"`
	Ref      string             `json:"ref"`
	Title    string             `json:"title"`
	Weight   int                `json:"weight"`
	Status   string             `json:"status"`
	Detail   string             `json:"detail,omitempty"`
	Duration float64            `json:"duration_ms"`
	Metrics  map[string]float64 `json:"metrics,omitempty"`
}

type BenchResult struct {
	Name       string  `json:"name"`
	Iterations int     `json:"iterations"`
	NSOp       float64 `json:"ns_op"`
	BytesOp    float64 `json:"bytes_op"`
	AllocsOp   float64 `json:"allocs_op"`
}

type Environment struct {
	OS          string `json:"os"`
	Arch        string `json:"arch"`
	NumCPU      int    `json:"num_cpu"`
	GoVersion   string `json:"go_version"`
	Commit      string `json:"commit,omitempty"`
	CPUTimeNote string `json:"cpu_note,omitempty"`
}

type Report struct {
	SuiteVersion string          `json:"suite_version"`
	GeneratedAt  time.Time       `json:"generated_at"`
	Environment  Environment     `json:"environment"`
	Capability   []CaseResult    `json:"capability"`
	Performance  []BenchResult   `json:"performance"`
	BenchSpecs   []BenchmarkSpec `json:"bench_specs"`
	Notes        []string        `json:"notes,omitempty"`
}

func CapabilityByCategory(cases []CaseResult) map[string][]CaseResult {
	out := map[string][]CaseResult{}
	for _, c := range cases {
		out[c.Category] = append(out[c.Category], c)
	}
	return out
}

func ScoreCapability(cases []CaseResult) float64 {
	total, passed := 0, 0
	for _, c := range cases {
		if c.Status == "skip" {
			continue
		}
		total += c.Weight
		if c.Status == "pass" {
			passed += c.Weight
		}
	}
	if total == 0 {
		return 0
	}
	return 100 * float64(passed) / float64(total)
}

func ScoreBenchmark(ns, budget float64) float64 {
	if budget <= 0 || ns <= 0 {
		return 0
	}
	switch {
	case ns <= budget:
		return 100
	case ns <= budget*2:
		return 70
	default:
		return 0
	}
}

func ScorePerformance(results []BenchResult) float64 {
	measured := map[string]BenchResult{}
	for _, r := range results {
		measured[r.Name] = r
	}
	total, sum := 0, 0.0
	for _, spec := range Benchmarks() {
		total += spec.Weight
		if r, ok := measured[spec.Name]; ok {
			sum += float64(spec.Weight) * ScoreBenchmark(r.NSOp, spec.BudgetNS)
		}
	}
	if total == 0 {
		return 0
	}
	return sum / float64(total)
}

func OverallScore(capability, performance float64) float64 {
	return 0.6*capability + 0.4*performance
}

func Grade(score float64) string {
	switch {
	case score >= 95:
		return "A+"
	case score >= 90:
		return "A"
	case score >= 80:
		return "B"
	case score >= 70:
		return "C"
	case score >= 60:
		return "D"
	}
	return "F"
}

func FormatDuration(ns float64) string {
	switch {
	case ns >= 1e9:
		return fmt.Sprintf("%.2fs", ns/1e9)
	case ns >= 1e6:
		return fmt.Sprintf("%.2fms", ns/1e6)
	case ns >= 1e3:
		return fmt.Sprintf("%.1fµs", ns/1e3)
	}
	return fmt.Sprintf("%.0fns", ns)
}

func SortedBenchNames(results []BenchResult) []string {
	names := make([]string, 0, len(results))
	for _, r := range results {
		names = append(names, r.Name)
	}
	sort.Strings(names)
	return names
}

type CapabilityEnvelope struct {
	SuiteVersion string         `json:"suite_version"`
	GeneratedAt  time.Time      `json:"generated_at"`
	Environment  Environment    `json:"environment"`
	Cases        []CaseResult   `json:"capability"`
	Duration     float64        `json:"duration_ms"`
	Notes        []string       `json:"notes,omitempty"`
	Extra        map[string]any `json:"extra,omitempty"`
}
