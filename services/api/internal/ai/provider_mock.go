package ai

import (
	"context"
	"strings"
)

// MockProvider 是确定性的本地模拟 Provider：基于模板与真实证据数据生成结构化输出，
// 用于测试与本地演示；不调用外部网络、不产生费用。
type MockProvider struct{}

// NewMockProvider 构造 mock Provider。
func NewMockProvider() *MockProvider { return &MockProvider{} }

// Name 返回提供方名称。
func (p *MockProvider) Name() string { return "mock" }

// Generate 按统一契约生成带证据窗口与不确定性说明的结构化输出。
func (p *MockProvider) Generate(ctx context.Context, req GenerateRequest) (GenerateResponse, error) {
	if err := ctx.Err(); err != nil {
		return GenerateResponse{}, err
	}
	out := BuildTemplate(req)
	out["degraded"] = false
	// 由证据样本量与任务类型的确定性估算（非真实计费）。
	tokensIn := 64 + len(req.TaskType)*4 + req.Evidence.SampleSize
	tokensOut := 128
	return GenerateResponse{
		Output:    out,
		ModelRef:  "mock:" + req.TaskType,
		TokensIn:  tokensIn,
		TokensOut: tokensOut,
		CostFen:   0,
	}, nil
}

// DegradedProvider 是降级 Provider：不调用任何模型，直接返回模板化结果并标记 degraded=true。
type DegradedProvider struct {
	// Reason 是降级原因（如 provider_not_configured / missing_api_base）。
	Reason string
}

// Name 返回提供方名称。
func (p *DegradedProvider) Name() string { return "degraded" }

// Generate 返回模板化输出，notice 固定为「AI 模型未配置，以下为模板化结果」。
func (p *DegradedProvider) Generate(ctx context.Context, req GenerateRequest) (GenerateResponse, error) {
	if err := ctx.Err(); err != nil {
		return GenerateResponse{}, err
	}
	reason := strings.TrimSpace(p.Reason)
	if reason == "" {
		reason = "provider_not_configured"
	}
	out := WithDegradedNotice(BuildTemplate(req), reason)
	return GenerateResponse{
		Output:         out,
		ModelRef:       "template",
		Degraded:       true,
		DegradedReason: reason,
	}, nil
}
