// Package mock 提供渠道适配器的确定性 mock 实现（架构 §4.7）：
// 登录 code 换取确定性 external_subject（便于联调与测试），能力状态为 sandbox（不宣称真实接入）。
package mock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	channel "github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// Adapter 是 mock 渠道适配器。
type Adapter struct{}

var _ channel.ChannelAdapter = (*Adapter)(nil)

// New 构造 mock 适配器。
func New() *Adapter { return &Adapter{} }

// Provider 返回规范 provider 编码。
func (a *Adapter) Provider() string { return channel.ProviderMock }

// Capabilities 返回 mock 能力矩阵：登录/分享/支付/退款/发布/分析均为 sandbox，不声称 production。
func (a *Adapter) Capabilities() channel.CapabilityMatrix {
	return channel.CapabilityMatrix{
		Login:     channel.Capability{Status: channel.StatusSandbox, Notes: "mock 登录：code 映射为确定性 external_subject，仅用于联调/测试"},
		Share:     channel.Capability{Status: channel.StatusSandbox, Notes: "mock 分享链接/令牌"},
		Payment:   channel.Capability{Status: channel.StatusSandbox, Notes: "mock 支付：确定性外部交易号，模拟异步回调"},
		Refund:    channel.Capability{Status: channel.StatusSandbox, Notes: "mock 退款"},
		Publish:   channel.Capability{Status: channel.StatusSandbox, Notes: "mock 发布任务状态机"},
		Analytics: channel.Capability{Status: channel.StatusSandbox, Notes: "mock 模拟分析数据"},
	}
}

// Login 将 code（可选附带 app_id）确定性映射为 external_subject。
// 相同 (app_id, code) 始终得到相同 external_subject；不同 provider 的相同昵称/头像绝不合并。
func (a *Adapter) Login(_ context.Context, req channel.LoginRequest) (channel.LoginResult, error) {
	code := strings.TrimSpace(req.Code)
	if code == "" {
		return channel.LoginResult{}, apperr.Validation("授权码不能为空").WithDetails(map[string]any{
			"fields": []map[string]string{{"field": "code", "message": "必填"}},
		})
	}
	appID := strings.TrimSpace(req.AppID)
	sum := sha256.Sum256([]byte(appID + "\x00" + code))
	subject := "mock_" + hex.EncodeToString(sum[:])[:24]
	return channel.LoginResult{
		ExternalSubject: subject,
		DisplayName:     "Mock 用户",
	}, nil
}

// Share 尚未实现具体状态机（由 T18 补全）。
func (a *Adapter) Share(_ context.Context, _ channel.ShareRequest) (channel.ShareResult, error) {
	return channel.ShareResult{}, channel.ErrUnsupported
}

// CreatePayment 尚未实现具体状态机（由 T18 补全）。
func (a *Adapter) CreatePayment(_ context.Context, _ channel.PayRequest) (channel.PayResult, error) {
	return channel.PayResult{}, channel.ErrUnsupported
}

// Refund 尚未实现具体状态机（由 T18 补全）。
func (a *Adapter) Refund(_ context.Context, _ channel.RefundRequest) (channel.RefundResult, error) {
	return channel.RefundResult{}, channel.ErrUnsupported
}

// Publish 尚未实现具体状态机（由 T18 补全）。
func (a *Adapter) Publish(_ context.Context, _ channel.PublishRequest) (channel.PublishResult, error) {
	return channel.PublishResult{}, channel.ErrUnsupported
}

// Analytics 尚未实现具体状态机（由 T18 补全）。
func (a *Adapter) Analytics(_ context.Context, _ channel.AnalyticsRequest) (channel.AnalyticsResult, error) {
	return channel.AnalyticsResult{Available: false, Reason: "mock 分析数据尚未接入"}, nil
}
