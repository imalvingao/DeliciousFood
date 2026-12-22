package ai

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// ScopeRef 是生成任务归属的作用域。
type ScopeRef struct {
	Type string
	ID   string
}

// EvidenceWindow 是本次生成所依据的证据窗口与样本量。
type EvidenceWindow struct {
	WindowStart string `json:"window_start"`
	WindowEnd   string `json:"window_end"`
	SampleSize  int    `json:"sample_size"`
}

// ToMap 转为输出中的 evidence 字段。
func (e EvidenceWindow) ToMap() map[string]any {
	return map[string]any{
		"window_start": e.WindowStart,
		"window_end":   e.WindowEnd,
		"sample_size":  e.SampleSize,
	}
}

// GenerateRequest 是统一 AI Provider 抽象的输入。
type GenerateRequest struct {
	TaskType      string
	AssistantType string
	Scope         ScopeRef
	InputRefs     []string
	Evidence      EvidenceWindow
	Constraints   map[string]any
	Data          map[string]any
	PromptVersion string
}

// GenerateResponse 是统一 AI Provider 抽象的输出。
type GenerateResponse struct {
	Output         map[string]any
	ModelRef       string
	TokensIn       int
	TokensOut      int
	CostFen        int
	Degraded       bool
	DegradedReason string
}

// Provider 是统一 AI 提供方抽象：mock / openai_compatible / DegradedProvider 均实现该接口。
type Provider interface {
	Generate(ctx context.Context, req GenerateRequest) (GenerateResponse, error)
	Name() string
}

// ProviderOptions 是 Provider 工厂配置。
type ProviderOptions struct {
	Name       string
	APIBase    string
	APIKey     string
	Model      string
	HTTPClient *http.Client
	Timeout    time.Duration
}

// NewProvider 根据配置构造 Provider；无法构造可用模型时返回 DegradedProvider。
// 返回值依次为：provider、规范化名称、是否已配置真实模型、降级原因。
func NewProvider(opts ProviderOptions) (Provider, string, bool, string) {
	name := strings.ToLower(strings.TrimSpace(opts.Name))
	switch name {
	case "":
		return &DegradedProvider{Reason: "provider_not_configured"}, "", false, "provider_not_configured"
	case "mock":
		return NewMockProvider(), "mock", true, ""
	case "openai_compatible":
		base := strings.TrimRight(strings.TrimSpace(opts.APIBase), "/")
		if base == "" {
			return &DegradedProvider{Reason: "missing_api_base"}, "openai_compatible", false, "missing_api_base"
		}
		return NewOpenAICompatibleProvider(base, opts.APIKey, opts.Model, opts.HTTPClient), "openai_compatible", true, ""
	default:
		return &DegradedProvider{Reason: "unsupported_provider"}, name, false, "unsupported_provider"
	}
}
