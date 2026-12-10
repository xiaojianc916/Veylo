// Package agentbench is the benchmark suite for Veylo's self-built agent.
//
// It has two halves that share one report:
//
//   - capability_test.go runs deterministic, scripted-provider scenarios that
//     exercise every subsystem (streaming, tools, permissions, prompt,
//     compaction, recovery, hooks, subagents, skills/memory).
//   - performance_test.go measures the same subsystems with Go benchmarks:
//     turn latency, tool throughput, projection recovery, prompt assembly,
//     policy decisions and concurrency.
//
// The suite lives outside internal/agent because the architecture check
// forbids agent subpackages from importing the agent root facade, and the
// end-to-end cases need exactly that facade.
//
// Run everything with:
//
//	go run ./scripts/agentbench
//
// or the halves separately:
//
//	go test ./internal/agentbench -run 'TestCapabilities' -v -count=1
//	go test ./internal/agentbench -run '^$' -bench . -benchmem -count=1
//
// A live-model pass is available with VEYLO_BENCH_LIVE=1 and an
// OpenAI-compatible endpoint; without credentials it reports as skipped so the
// default result stays reproducible.
package agentbench
