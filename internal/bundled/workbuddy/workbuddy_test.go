package workbuddy

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"poietica/internal/base/db"
)

func TestUsageOfSplitsPlanAndExtra(t *testing.T) {
	sum := map[string]any{
		"IsPaidUser": false,
		"CreditGroups": []any{
			map[string]any{"Kind": "plan_base", "CycleTotalCapacity": "3771", "CycleUsedCapacity": "826.42"},
			map[string]any{"Kind": "plan_bonus", "CycleTotalCapacity": "300", "CycleUsedCapacity": "0"},
		},
	}
	usage := usageOf(sum, "")
	if usage.Plan == nil || *usage.Plan != "Free plan" {
		t.Fatalf("plan = %v", usage.Plan)
	}
	if len(usage.Windows) != 3 {
		t.Fatalf("windows = %d, want 3", len(usage.Windows))
	}
	credits, extra, total := usage.Windows[0], usage.Windows[1], usage.Windows[2]
	if credits.Name != "Credits" || !credits.Aside {
		t.Fatalf("credits = %+v", credits)
	}
	if extra.Name != "Extra credits" || !extra.Aside {
		t.Fatalf("extra = %+v", extra)
	}
	if total.Name != "Total credits" || total.Aside {
		t.Fatalf("total = %+v", total)
	}
	if *total.Limit != 4071 || *total.Amount != 826.42 {
		t.Fatalf("total amount/limit = %v/%v", *total.Amount, *total.Limit)
	}
	if !strings.HasPrefix(*total.Display, "826.42 / 4071") {
		t.Fatalf("display = %q", *total.Display)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   FailureKind
	}{
		{"restricted", 403, `{"code":11140,"msg":"request illegal"}`, FailRestricted},
		{"exhausted 429", 429, `{"error":{"code":14018}}`, FailExhausted},
		{"rate limit", 429, `{"msg":"too many"}`, FailRateLimit},
		{"exhausted 400", 400, `{"code":14018}`, FailExhausted},
		{"model state", 400, `{"error":{"message":"Invalid request parameters"},"code":11133}`, FailModelState},
		{"upstream", 502, `oops`, FailUnknown},
		{"sign in", 401, `{}`, FailSignIn},
	}
	for _, tc := range cases {
		got := classify(tc.status, []byte(tc.body), "deepseek-v4.1-flash")
		if got == nil {
			t.Fatalf("%s: nil failure", tc.name)
		}
		if got.Kind != tc.want {
			t.Fatalf("%s: kind = %s, want %s", tc.name, got.Kind, tc.want)
		}
	}
	if classify(400, []byte(`{"error":{"message":"bad tool"}}`), "m") != nil {
		t.Fatal("a plain 400 must not rotate accounts")
	}
}

func TestPrepareChat(t *testing.T) {
	raw := []byte(`{
		"model":"deepseek-v4.1-flash",
		"messages":[{"role":"developer","content":"You are a helpful assistant."},{"role":"user","content":"hi"}],
		"max_completion_tokens":2048,
		"tools":[{"type":"function","function":{"name":"a.b","parameters":{"properties":{"x":{"type":"String"}}}}}]
	}`)
	prep, err := prepareChat(raw, nil, "", Credentials{}, "salt", newExtraStore("salt"))
	if err != nil {
		t.Fatal(err)
	}
	var chat map[string]any
	if err := json.Unmarshal(prep.raw, &chat); err != nil {
		t.Fatal(err)
	}
	if _, ok := chat["max_completion_tokens"]; ok {
		t.Fatal("max_completion_tokens was not renamed")
	}
	if chat["max_tokens"] != float64(2048) {
		t.Fatalf("max_tokens = %v", chat["max_tokens"])
	}
	msgs := chat["messages"].([]any)
	first := msgs[0].(map[string]any)
	if first["role"] != "system" {
		t.Fatalf("first role = %v", first["role"])
	}
	tools := chat["tools"].([]any)
	fn := tools[0].(map[string]any)["function"].(map[string]any)
	if fn["name"] != "a_b" {
		t.Fatalf("tool name = %v", fn["name"])
	}
	if prep.names["a_b"] != "a.b" {
		t.Fatalf("names = %v", prep.names)
	}
	params := fn["parameters"].(map[string]any)
	if params["type"] != "object" {
		t.Fatalf("root type = %v", params["type"])
	}
	props := params["properties"].(map[string]any)
	x := props["x"].(map[string]any)
	if x["type"] != "string" {
		t.Fatalf("x type = %v", x["type"])
	}
}

func TestSystemOnInsertsDefault(t *testing.T) {
	chat := map[string]any{
		"model":    "glm-5.3",
		"messages": []any{map[string]any{"role": "user", "content": "hello"}},
	}
	if !systemOn(chat) {
		t.Fatal("systemOn reported no change")
	}
	first := chat["messages"].([]any)[0].(map[string]any)
	if first["role"] != "system" || first["content"] != defaultSystem {
		t.Fatalf("first = %+v", first)
	}
}

func TestReasoningContentBecomesReasoning(t *testing.T) {
	chat := map[string]any{
		"messages": []any{map[string]any{
			"role": "assistant", "content": "answer",
			"reasoning_content": "thought",
			"reasoning_details": []any{map[string]any{"text": " more"}},
		}},
	}
	if !asReasoning(chat["messages"].([]any)) {
		t.Fatal("no change")
	}
	m := chat["messages"].([]any)[0].(map[string]any)
	if m["reasoning"] != "thought" {
		t.Fatalf("reasoning = %v", m["reasoning"])
	}
	if _, ok := m["reasoning_content"]; ok {
		t.Fatal("reasoning_content kept")
	}
}

func TestTidyLine(t *testing.T) {
	line := `data: {"choices":[{"delta":{"content":"hi","tool_calls":[],"reasoning_content":""},"finish_reason":""}]}`
	out := tidyLine(line, nil, nil)
	if strings.Contains(out, `"tool_calls":[]`) || strings.Contains(out, `"reasoning_content":""`) {
		t.Fatalf("not tidied: %s", out)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(strings.TrimPrefix(out, "data: ")), &v); err != nil {
		t.Fatal(err)
	}
	choice := v["choices"].([]any)[0].(map[string]any)
	if choice["finish_reason"] != nil {
		t.Fatalf("finish_reason = %v", choice["finish_reason"])
	}
}

func TestTidyRenamesToolsBack(t *testing.T) {
	line := `data: {"choices":[{"delta":{"tool_calls":[{"function":{"name":"a_b","arguments":"{}"}}]}}]}`
	out := tidyLine(line, map[string]string{"a_b": "a.b"}, nil)
	if !strings.Contains(out, `"name":"a.b"`) {
		t.Fatalf("not renamed: %s", out)
	}
}

func TestExtraFieldsRoundTrip(t *testing.T) {
	extras := newExtraStore("test-salt")
	scope := hashID("test-salt", "extra-test", []string{randomHex(8)})
	tap := extras.tap(scope)
	if tap == nil {
		t.Fatal("no tap")
	}
	tap.chunk(map[string]any{"choices": []any{map[string]any{
		"index": float64(0),
		"delta": map[string]any{
			"content":           "hello",
			"reasoning_content": "thinking",
			"extra_fields": map[string]any{
				"reasoning_detail": map[string]any{"content_signature": "sig", "text": "thinking"},
			},
		},
	}}})
	tap.end()
	chat := map[string]any{"messages": []any{map[string]any{
		"role": "assistant", "content": "hello", "reasoning": "thinking",
	}}}
	if n := extras.fieldsOn(chat, scope); n != 1 {
		t.Fatalf("attached = %d", n)
	}
	msg := chat["messages"].([]any)[0].(map[string]any)
	fields, ok := msg["extra_fields"].(map[string]any)
	if !ok || fields["reasoning_detail"] == nil {
		t.Fatalf("extra_fields = %v", msg["extra_fields"])
	}
	if n := extras.fieldsOn(chat, scope); n != 0 {
		t.Fatalf("attached twice: %d", n)
	}
	if !withoutExtraFields(chat) {
		t.Fatal("withoutExtraFields reported no change")
	}
	if _, ok := msg["extra_fields"]; ok {
		t.Fatal("extra_fields left")
	}
}

func TestCheckinNextTryAt(t *testing.T) {
	at := time.Date(2026, 12, 5, 2, 0, 0, 0, beijingZone()).UnixMilli()
	if got := checkinNextTryAt(CheckinFailed, at); got != at+int64(checkinRetry/time.Millisecond) {
		t.Fatalf("failed next = %d", got)
	}
	if got := checkinNextTryAt(CheckinIneligible, at); got == 0 {
		t.Fatal("ineligible before noon should retry")
	}
	after := time.Date(2026, 12, 5, 13, 0, 0, 0, beijingZone()).UnixMilli()
	if got := checkinNextTryAt(CheckinIneligible, after); got != 0 {
		t.Fatalf("ineligible after noon next = %d", got)
	}
	if got := checkinNextTryAt(CheckinClaimed, at); got != 0 {
		t.Fatalf("claimed next = %d", got)
	}
}

func TestProxyHealthAndModels(t *testing.T) {
	p, err := StartProxy(ProxyOptions{
		Secret: "s3cret",
		Models: func() []Model { return []Model{{ID: "glm-5.3", Name: "GLM-5.3"}} },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	res, err := http.Get(p.BaseURL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !bytes.Contains(body, []byte(`"ok":true`)) {
		t.Fatalf("health = %d %s", res.StatusCode, body)
	}
	res, err = http.Get(p.BaseURL + "/models")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if !bytes.Contains(body, []byte(`"id":"glm-5.3"`)) {
		t.Fatalf("models = %s", body)
	}
	// An unauthenticated path is a 404 JSON, never a bare HTML page.
	res, err = http.Get(strings.Replace(p.BaseURL, "/p/s3cret/v1", "/p/wrong/v1", 1) + "/chat/completions")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("wrong secret = %d", res.StatusCode)
	}
}

func TestServiceSnapshotAndEnabled(t *testing.T) {
	h, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path: filepath.Join(t.TempDir(), "test.db"), Migrations: Migrations(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	svc := New(Deps{DB: h.DB})
	defer svc.Stop()
	snap := svc.Snapshot()
	if snap.Proxy.ProviderState != "missing" || !snap.Proxy.Enabled {
		t.Fatalf("initial = %+v", snap.Proxy)
	}
	snap, err = svc.SetEnabled(false)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Proxy.ProviderState != "disabled" || snap.Proxy.Enabled {
		t.Fatalf("disabled = %+v", snap.Proxy)
	}
	snap, err = svc.SetEnabled(true)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Proxy.ProviderState != "missing" {
		t.Fatalf("re-enabled = %+v", snap.Proxy)
	}
	if snap.Proxy.Endpoint != "" || snap.Proxy.Running {
		t.Fatalf("proxy must not run without accounts: %+v", snap.Proxy)
	}
}
