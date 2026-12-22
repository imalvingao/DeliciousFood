// Package meituan 实现美团渠道占位适配器：仅作为外部店铺/可验证渠道登记，不抓取、不发布，
// 能力矩阵全部 unsupported，所有调用返回 CHANNEL_UNSUPPORTED。
package meituan

import (
	"context"

	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapter"
)

const provider = "meituan"

// Adapter 是美团渠道占位适配器（仅登记，不抓取）。
type Adapter struct{}

// New 构造美团占位适配器。
func New() *Adapter { return &Adapter{} }

var _ adapter.ChannelAdapter = (*Adapter)(nil)

func (a *Adapter) Provider() string { return provider }

func (a *Adapter) Capabilities() adapter.Capabilities {
	return adapter.Capabilities{
		adapter.CapabilityLogin:     {Status: adapter.StatusUnsupported, Notes: "美团仅作为外部店铺登记，不提供登录"},
		adapter.CapabilityShare:     {Status: adapter.StatusUnsupported, Notes: "美团仅登记不抓取"},
		adapter.CapabilityPayment:   {Status: adapter.StatusUnsupported, Notes: "美团仅登记不抓取"},
		adapter.CapabilityRefund:    {Status: adapter.StatusUnsupported, Notes: "美团仅登记不抓取"},
		adapter.CapabilityPublish:   {Status: adapter.StatusUnsupported, Notes: "美团仅登记不抓取/不发布"},
		adapter.CapabilityAnalytics: {Status: adapter.StatusUnsupported, Notes: "美团仅登记不抓取"},
	}
}

func (a *Adapter) Login(_ context.Context, _ adapter.LoginRequest) (adapter.LoginResult, error) {
	return adapter.LoginResult{}, adapter.Unsupported("美团仅作为外部店铺登记，不支持登录")
}

func (a *Adapter) Share(_ context.Context, _ adapter.ShareRequest) (adapter.ShareResult, error) {
	return adapter.ShareResult{}, adapter.Unsupported("美团仅登记不抓取，不支持分享接口")
}

func (a *Adapter) CreatePayment(_ context.Context, _ adapter.PaymentRequest) (adapter.PaymentResult, error) {
	return adapter.PaymentResult{}, adapter.Unsupported("美团仅登记不抓取，不支持支付接口")
}

func (a *Adapter) Refund(_ context.Context, _ adapter.RefundRequest) (adapter.RefundResult, error) {
	return adapter.RefundResult{}, adapter.Unsupported("美团仅登记不抓取，不支持退款接口")
}

func (a *Adapter) Publish(_ context.Context, _ adapter.PublishRequest) (adapter.PublishResult, error) {
	return adapter.PublishResult{}, adapter.Unsupported("美团仅登记不抓取/不发布")
}

func (a *Adapter) Analytics(_ context.Context, _ adapter.AnalyticsRequest) (adapter.AnalyticsResult, error) {
	return adapter.AnalyticsResult{}, adapter.Unsupported("美团仅登记不抓取，不提供分析数据")
}
