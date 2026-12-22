// Package meituan 提供美团渠道的占位适配器（架构 §4.7）：美团仅作为外部店铺/可验证渠道登记，不抓取；
// 登录/发布返回 ErrUnsupported。
package meituan

import (
	"context"

	channel "github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter"
)

// Adapter 是美团渠道占位适配器。
type Adapter struct{}

var _ channel.ChannelAdapter = (*Adapter)(nil)

// New 构造美团适配器。
func New() *Adapter { return &Adapter{} }

// Provider 返回规范 provider 编码。
func (a *Adapter) Provider() string { return channel.ProviderMeituan }

// Capabilities 返回能力矩阵：全部为 unsupported/unauthorized 占位；不抓取，不虚假声明。
func (a *Adapter) Capabilities() channel.CapabilityMatrix {
	return channel.CapabilityMatrix{
		Login:     channel.Capability{Status: channel.StatusUnsupported, Notes: "美团仅作为外部店铺/可验证渠道登记，不抓取，登录拒绝"},
		Share:     channel.Capability{Status: channel.StatusUnsupported, Notes: "未接入"},
		Payment:   channel.Capability{Status: channel.StatusUnsupported, Notes: "未接入"},
		Refund:    channel.Capability{Status: channel.StatusUnsupported, Notes: "未接入"},
		Publish:   channel.Capability{Status: channel.StatusUnsupported, Notes: "不抓取，走人工登记"},
		Analytics: channel.Capability{Status: channel.StatusUnsupported, Notes: "未接入"},
	}
}

// Login 不支持，返回 ErrUnsupported。
func (a *Adapter) Login(_ context.Context, _ channel.LoginRequest) (channel.LoginResult, error) {
	return channel.LoginResult{}, channel.ErrUnsupported
}

// Share 不支持。
func (a *Adapter) Share(_ context.Context, _ channel.ShareRequest) (channel.ShareResult, error) {
	return channel.ShareResult{}, channel.ErrUnsupported
}

// CreatePayment 不支持。
func (a *Adapter) CreatePayment(_ context.Context, _ channel.PayRequest) (channel.PayResult, error) {
	return channel.PayResult{}, channel.ErrUnsupported
}

// Refund 不支持。
func (a *Adapter) Refund(_ context.Context, _ channel.RefundRequest) (channel.RefundResult, error) {
	return channel.RefundResult{}, channel.ErrUnsupported
}

// Publish 不支持（人工登记）。
func (a *Adapter) Publish(_ context.Context, _ channel.PublishRequest) (channel.PublishResult, error) {
	return channel.PublishResult{}, channel.ErrUnsupported
}

// Analytics 不支持，available=false。
func (a *Adapter) Analytics(_ context.Context, _ channel.AnalyticsRequest) (channel.AnalyticsResult, error) {
	return channel.AnalyticsResult{Available: false, Reason: "美团渠道不抓取，无分析数据"}, nil
}
