// Package wechat 实现微信渠道适配器的真实接入骨架。
//
// 骨架边界（T18）：
//   - 缺少配置（AppID/AppSecret 或商户号/APIv3 密钥）或未取得授权时返回 CHANNEL_UNAUTHORIZED；
//   - 分享卡/落地页为本地 sandbox 能力，不依赖官方 API；
//   - 微信小程序无官方内容发布 API，发布/分析能力为 unsupported（走人工发布路径）。
package wechat

import (
	"context"
	"strings"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapter"
)

const provider = "wechat"

// Config 是微信渠道适配器配置（仅读取配置判断授权状态，不落日志）。
type Config struct {
	AppID     string
	AppSecret string
	MchID     string
	APIV3Key  string
}

// Adapter 是微信渠道适配器骨架。
type Adapter struct {
	cfg Config
	now func() time.Time
}

// New 构造微信适配器骨架。
func New(cfg Config) *Adapter {
	return &Adapter{cfg: cfg, now: func() time.Time { return time.Now().UTC() }}
}

var _ adapter.ChannelAdapter = (*Adapter)(nil)

// Provider 返回渠道标识。
func (a *Adapter) Provider() string { return provider }

func (a *Adapter) loginConfigured() bool {
	return strings.TrimSpace(a.cfg.AppID) != "" && strings.TrimSpace(a.cfg.AppSecret) != ""
}

func (a *Adapter) payConfigured() bool {
	return strings.TrimSpace(a.cfg.MchID) != "" && strings.TrimSpace(a.cfg.APIV3Key) != ""
}

// Capabilities 返回微信能力矩阵：登录/支付/退款未授权，分享 sandbox，发布/分析 unsupported。
func (a *Adapter) Capabilities() adapter.Capabilities {
	loginNotes := "未配置 WECHAT_APP_ID/WECHAT_APP_SECRET"
	if a.loginConfigured() {
		loginNotes = "微信登录真实换码/授权骨架尚未接入（T18 骨架）"
	}
	payNotes := "未配置微信支付商户号/APIv3 密钥"
	if a.payConfigured() {
		payNotes = "微信支付真实下单/回调授权骨架尚未接入（T18 骨架）"
	}
	return adapter.Capabilities{
		adapter.CapabilityLogin:     {Status: adapter.StatusUnauthorized, Notes: loginNotes},
		adapter.CapabilityShare:     {Status: adapter.StatusSandbox, Notes: "分享卡/落地页为本地能力，不依赖官方 API"},
		adapter.CapabilityPayment:   {Status: adapter.StatusUnauthorized, Notes: payNotes},
		adapter.CapabilityRefund:    {Status: adapter.StatusUnauthorized, Notes: payNotes},
		adapter.CapabilityPublish:   {Status: adapter.StatusUnsupported, Notes: "微信小程序无官方内容发布 API，走人工发布"},
		adapter.CapabilityAnalytics: {Status: adapter.StatusUnsupported, Notes: "未接入微信数据分析接口"},
	}
}

// Login 微信 code2session 骨架：缺少配置或未取得真实授权时返回 CHANNEL_UNAUTHORIZED。
func (a *Adapter) Login(_ context.Context, _ adapter.LoginRequest) (adapter.LoginResult, error) {
	if !a.loginConfigured() {
		return adapter.LoginResult{}, adapter.Unauthorized("微信登录未授权：缺少 WECHAT_APP_ID/WECHAT_APP_SECRET")
	}
	return adapter.LoginResult{}, adapter.Unauthorized("微信登录真实换码流程尚未接入（T18 骨架）")
}

// Share 本地 sandbox 分享素材（确定性单号，不调用微信官方 API）。
func (a *Adapter) Share(_ context.Context, req adapter.ShareRequest) (adapter.ShareResult, error) {
	ref := adapter.DeterministicRef("WX-SHARE", req.MerchantID, req.TaskID, req.ContentID, req.SessionID, req.DishID, req.Title)
	return adapter.ShareResult{
		Provider:  provider,
		ShareRef:  ref,
		URL:       "https://wechat.local/share/" + ref,
		QRCodeURL: "https://wechat.local/share/" + ref + ".png",
		ExpiresAt: a.now().Add(7 * 24 * time.Hour),
		Simulated: true,
		Raw:       map[string]any{"provider": provider, "simulated": true, "official_api": false},
	}, nil
}

// CreatePayment 微信支付 V3 JSAPI 下单骨架：缺少配置或授权返回 CHANNEL_UNAUTHORIZED。
func (a *Adapter) CreatePayment(_ context.Context, _ adapter.PaymentRequest) (adapter.PaymentResult, error) {
	if !a.payConfigured() {
		return adapter.PaymentResult{}, adapter.Unauthorized("微信支付未授权：缺少 WECHAT_MCH_ID/WECHAT_APIV3_KEY")
	}
	return adapter.PaymentResult{}, adapter.Unauthorized("微信支付真实下单/回调流程尚未接入（T18 骨架）")
}

// Refund 微信退款骨架：缺少配置或授权返回 CHANNEL_UNAUTHORIZED。
func (a *Adapter) Refund(_ context.Context, _ adapter.RefundRequest) (adapter.RefundResult, error) {
	if !a.payConfigured() {
		return adapter.RefundResult{}, adapter.Unauthorized("微信退款未授权：缺少 WECHAT_MCH_ID/WECHAT_APIV3_KEY")
	}
	return adapter.RefundResult{}, adapter.Unauthorized("微信退款真实流程尚未接入（T18 骨架）")
}

// Publish 微信无官方内容发布 API，返回 CHANNEL_UNSUPPORTED（走人工发布）。
func (a *Adapter) Publish(_ context.Context, _ adapter.PublishRequest) (adapter.PublishResult, error) {
	return adapter.PublishResult{}, adapter.Unsupported("微信小程序无官方内容发布 API，请走人工发布")
}

// Analytics 未接入微信数据分析接口，返回 CHANNEL_UNSUPPORTED。
func (a *Adapter) Analytics(_ context.Context, _ adapter.AnalyticsRequest) (adapter.AnalyticsResult, error) {
	return adapter.AnalyticsResult{}, adapter.Unsupported("未接入微信数据分析接口")
}
