// Package kuaishou 实现快手渠道适配器占位：能力矩阵标注 unsupported/unauthorized，
// 所有调用返回明确错误（CHANNEL_UNAUTHORIZED / CHANNEL_UNSUPPORTED），不虚假声明成功。
package kuaishou

import (
	"context"

	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapter"
)

const provider = "kuaishou"

// Adapter 是快手渠道占位适配器。
type Adapter struct{}

// New 构造快手占位适配器。
func New() *Adapter { return &Adapter{} }

var _ adapter.ChannelAdapter = (*Adapter)(nil)

func (a *Adapter) Provider() string { return provider }

func (a *Adapter) Capabilities() adapter.Capabilities {
	return adapter.Capabilities{
		adapter.CapabilityLogin:     {Status: adapter.StatusUnauthorized, Notes: "未配置快手开放平台资质"},
		adapter.CapabilityShare:     {Status: adapter.StatusUnsupported, Notes: "未接入快手分享接口"},
		adapter.CapabilityPayment:   {Status: adapter.StatusUnsupported, Notes: "未接入快手支付接口"},
		adapter.CapabilityRefund:    {Status: adapter.StatusUnsupported, Notes: "未接入快手退款接口"},
		adapter.CapabilityPublish:   {Status: adapter.StatusUnauthorized, Notes: "未取得快手开放平台内容发布授权，走人工发布"},
		adapter.CapabilityAnalytics: {Status: adapter.StatusUnauthorized, Notes: "未取得快手开放平台数据授权"},
	}
}

func (a *Adapter) Login(_ context.Context, _ adapter.LoginRequest) (adapter.LoginResult, error) {
	return adapter.LoginResult{}, adapter.Unauthorized("快手登录未授权：未配置快手开放平台资质")
}

func (a *Adapter) Share(_ context.Context, _ adapter.ShareRequest) (adapter.ShareResult, error) {
	return adapter.ShareResult{}, adapter.Unsupported("快手分享接口未接入")
}

func (a *Adapter) CreatePayment(_ context.Context, _ adapter.PaymentRequest) (adapter.PaymentResult, error) {
	return adapter.PaymentResult{}, adapter.Unsupported("快手支付接口未接入")
}

func (a *Adapter) Refund(_ context.Context, _ adapter.RefundRequest) (adapter.RefundResult, error) {
	return adapter.RefundResult{}, adapter.Unsupported("快手退款接口未接入")
}

func (a *Adapter) Publish(_ context.Context, _ adapter.PublishRequest) (adapter.PublishResult, error) {
	return adapter.PublishResult{}, adapter.Unauthorized("快手内容发布未授权：请走人工发布")
}

func (a *Adapter) Analytics(_ context.Context, _ adapter.AnalyticsRequest) (adapter.AnalyticsResult, error) {
	return adapter.AnalyticsResult{}, adapter.Unauthorized("快手数据分析未授权")
}
