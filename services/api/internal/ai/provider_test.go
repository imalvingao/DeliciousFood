package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var (
	_ Provider = (*MockProvider)(nil)
	_ Provider = (*DegradedProvider)(nil)
	_ Provider = (*OpenAICompatibleProvider)(nil)
)

func sampleGenRequest(taskType string) GenerateRequest {
	return GenerateRequest{
		TaskType:      taskType,
		AssistantType: "business",
		Scope:         ScopeRef{Type: ScopeMerchant, ID: "01TESTMERCHANT0000000000001"},
		InputRefs:     []string{"ref-1"},
		Evidence: EvidenceWindow{
			WindowStart: "2026-01-18T00:00:00Z",
			WindowEnd:   "2026-02-01T00:00:00Z",
			SampleSize:  7,
		},
		Constraints: map[string]any{"tone": "轻松", "data": "should-strip", "system": "should-strip"},
		Data: map[string]any{
			"dishes": []any{
				map[string]any{"dish_id": "DISH1", "name": "TEST_招牌菜", "category": "主食"},
			},
			"sales":           map[string]any{"DISH1": 3},
			"peak_hour":       21,
			"merchants_total": 3,
		},
	}
}

func TestNewProviderFactory(t *testing.T) {
	cases := []struct {
		name       string
		opts       ProviderOptions
		wantName   string
		configured bool
		wantReason string
		wantType   string
	}{
		{"empty degrades", ProviderOptions{Name: ""}, "", false, "provider_not_configured", "*ai.DegradedProvider"},
		{"blank degrades", ProviderOptions{Name: "  "}, "", false, "provider_not_configured", "*ai.DegradedProvider"},
		{"mock", ProviderOptions{Name: "mock"}, "mock", true, "", "*ai.MockProvider"},
		{"openai_compatible", ProviderOptions{Name: "openai_compatible", APIBase: "https://example.test/v1/"}, "openai_compatible", true, "", "*ai.OpenAICompatibleProvider"},
		{"openai missing base", ProviderOptions{Name: "openai_compatible"}, "openai_compatible", false, "missing_api_base", "*ai.DegradedProvider"},
		{"unsupported", ProviderOptions{Name: "other"}, "other", false, "unsupported_provider", "*ai.DegradedProvider"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, name, configured, reason := NewProvider(tc.opts)
			if p == nil {
				t.Fatal("provider 不应为 nil")
			}
			if name != tc.wantName || configured != tc.configured || reason != tc.wantReason {
				t.Fatalf("got (name=%q, configured=%v, reason=%q), want (%q, %v, %q)", name, configured, reason, tc.wantName, tc.configured, tc.wantReason)
			}
			if got := typeName(p); got != tc.wantType {
				t.Fatalf("provider 类型 = %s, want %s", got, tc.wantType)
			}
		})
	}
}

func typeName(v any) string {
	switch v.(type) {
	case *MockProvider:
		return "*ai.MockProvider"
	case *DegradedProvider:
		return "*ai.DegradedProvider"
	case *OpenAICompatibleProvider:
		return "*ai.OpenAICompatibleProvider"
	default:
		return "unknown"
	}
}

func TestMockProviderContractAllTasks(t *testing.T) {
	p := NewMockProvider()
	if p.Name() != "mock" {
		t.Fatalf("Name()=%q, want mock", p.Name())
	}
	for _, def := range AllTasks() {
		t.Run(def.Name, func(t *testing.T) {
			req := sampleGenRequest(def.Name)
			resp, err := p.Generate(context.Background(), req)
			if err != nil {
				t.Fatalf("Generate 失败: %v", err)
			}
			if resp.Degraded {
				t.Fatal("mock 不应标记 degraded")
			}
			if resp.ModelRef != "mock:"+def.Name {
				t.Fatalf("ModelRef=%q", resp.ModelRef)
			}
			if resp.Output["degraded"] != false {
				t.Fatalf("output.degraded=%v, want false", resp.Output["degraded"])
			}
			if err := ValidateOutput(def.Name, resp.Output); err != nil {
				t.Fatalf("mock 输出未通过校验: %v", err)
			}
			ev, ok := resp.Output["evidence"].(map[string]any)
			if !ok {
				t.Fatal("缺少 evidence map")
			}
			if ev["window_start"] != req.Evidence.WindowStart || ev["window_end"] != req.Evidence.WindowEnd || ev["sample_size"] != req.Evidence.SampleSize {
				t.Fatalf("evidence 不匹配: %v", ev)
			}
			note, _ := resp.Output["uncertainty_note"].(string)
			if strings.TrimSpace(note) == "" {
				t.Fatal("缺少 uncertainty_note")
			}
		})
	}
}

func TestMockProviderCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewMockProvider().Generate(ctx, sampleGenRequest("business.prep_forecast")); err == nil {
		t.Fatal("取消的 context 应返回错误")
	}
	if _, err := (&DegradedProvider{}).Generate(ctx, sampleGenRequest("business.prep_forecast")); err == nil {
		t.Fatal("取消的 context 应返回错误")
	}
}

func TestDegradedProviderContract(t *testing.T) {
	p := &DegradedProvider{Reason: "provider_not_configured"}
	if p.Name() != "degraded" {
		t.Fatalf("Name()=%q", p.Name())
	}
	for _, def := range AllTasks() {
		t.Run(def.Name, func(t *testing.T) {
			resp, err := p.Generate(context.Background(), sampleGenRequest(def.Name))
			if err != nil {
				t.Fatalf("Generate 失败: %v", err)
			}
			if !resp.Degraded || resp.DegradedReason != "provider_not_configured" || resp.ModelRef != "template" {
				t.Fatalf("resp=%+v", resp)
			}
			if resp.Output["degraded"] != true {
				t.Fatalf("output.degraded=%v, want true", resp.Output["degraded"])
			}
			if resp.Output["notice"] != NoticeDegraded {
				t.Fatalf("notice=%v, want %q", resp.Output["notice"], NoticeDegraded)
			}
			if err := ValidateOutput(def.Name, resp.Output); err != nil {
				t.Fatalf("降级输出未通过校验: %v", err)
			}
		})
	}
}

func TestOpenAICompatibleProviderSuccess(t *testing.T) {
	var gotPath, gotAuth, gotModel string
	var gotUserPayload map[string]any
	outJSON := `{"text":"测试文案","variants":["测试文案"],"evidence":{"window_start":"2026-01-18T00:00:00Z","window_end":"2026-02-01T00:00:00Z","sample_size":7},"uncertainty_note":"样本有限"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Model    string        `json:"model"`
			Messages []chatMessage `json:"messages"`
		}
		_ = json.Unmarshal(raw, &body)
		gotModel = body.Model
		if len(body.Messages) == 2 {
			_ = json.Unmarshal([]byte(body.Messages[1].Content), &gotUserPayload)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":   "test-model-1",
			"choices": []any{map[string]any{"message": map[string]any{"content": "```json\n" + outJSON + "\n```"}}},
			"usage":   map[string]any{"prompt_tokens": 21, "completion_tokens": 34},
		})
	}))
	defer srv.Close()
	p := NewOpenAICompatibleProvider(srv.URL+"/v1/", "sk-test", "", srv.Client())
	req := sampleGenRequest("material.copywriting")
	req.AssistantType = AssistantMaterial
	resp, err := p.Generate(context.Background(), req)
	if err != nil {
		t.Fatalf("Generate 失败: %v", err)
	}
	if gotPath != "/v1/chat/completions" {
		t.Fatalf("请求路径=%q", gotPath)
	}
	if gotAuth != "Bearer sk-test" {
		t.Fatalf("Authorization=%q", gotAuth)
	}
	if gotModel != "gpt-4o-mini" {
		t.Fatalf("默认模型=%q, want gpt-4o-mini", gotModel)
	}
	if resp.ModelRef != "test-model-1" || resp.TokensIn != 21 || resp.TokensOut != 34 {
		t.Fatalf("resp=%+v", resp)
	}
	if resp.Output["text"] != "测试文案" {
		t.Fatalf("output=%+v", resp.Output)
	}
	if _, ok := gotUserPayload["task_type"]; !ok {
		t.Fatalf("用户消息缺少 task_type: %+v", gotUserPayload)
	}
	constraints, _ := gotUserPayload["constraints"].(map[string]any)
	if _, ok := constraints["data"]; ok {
		t.Fatal("constraints 应剥离 data")
	}
	if _, ok := constraints["system"]; ok {
		t.Fatal("constraints 应剥离 system")
	}
	if constraints["tone"] != "轻松" {
		t.Fatalf("constraints=%+v", constraints)
	}
}

func TestOpenAICompatibleProviderErrors(t *testing.T) {
	cases := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"http 500", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) }},
		{"invalid json body", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("not-json")) }},
		{"empty choices", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"choices":[]}`)) }},
		{"empty content", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"   "}}]}`))
		}},
		{"non object content", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"[1,2,3]"}}]}`))
		}},
		{"invalid inner json", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{not-json"}}]}`))
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(tc.handler)
			defer srv.Close()
			p := NewOpenAICompatibleProvider(srv.URL, "", "m", srv.Client())
			if _, err := p.Generate(context.Background(), sampleGenRequest("material.copywriting")); err == nil {
				t.Fatal("期望返回错误")
			}
		})
	}
}

func TestOpenAICompatibleProviderNetworkError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()
	p := NewOpenAICompatibleProvider(url, "", "m", nil)
	if _, err := p.Generate(context.Background(), sampleGenRequest("material.copywriting")); err == nil {
		t.Fatal("连接失败应返回错误")
	}
}

func TestExtractJSONObject(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`{"a":1}`, `{"a":1}`},
		{"```json\n{\"a\":1}\n```", `{"a":1}`},
		{"```\n{\"a\":1}\n```", `{"a":1}`},
		{"说明文字 {\"a\":1} 结束", `{"a":1}`},
		{"no json here", ""},
	}
	for _, tc := range cases {
		if got := extractJSONObject(tc.in); got != tc.want {
			t.Errorf("extractJSONObject(%q)=%q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSanitizeConstraints(t *testing.T) {
	if got := sanitizeConstraints(nil); got == nil || len(got) != 0 {
		t.Fatalf("nil 应返回空 map: %v", got)
	}
	in := map[string]any{"tone": "a", "data": "x", "system": "y"}
	got := sanitizeConstraints(in)
	if len(got) != 1 || got["tone"] != "a" {
		t.Fatalf("sanitized=%v", got)
	}
}
