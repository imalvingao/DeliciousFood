// Package mock 实现 mock 渠道适配器：本地/测试用模拟，不接入任何真实渠道。
//
// mock 适配器真实执行内部状态机（由 channel 服务驱动 distribution_task）：
//   - 外部单号确定性（同输入同单号）；
//   - 发布经 outbox_task 异步消费（模拟异步回调）；
//   - 能力矩阵全部为 sandbox（禁止对外宣称真实接入）。
package mock

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapter"
)

const provider = "mock"

// Adapter 是 mock 渠道适配器。
type Adapter struct {
	now func() time.Time
}

// New 构造 mock 适配器。
func New() *Adapter { return &Adapter{now: func() time.Time { return time.Now().UTC() }} }

// NewWithClock 构造使用指定时钟的 mock 适配器（测试用）。
func NewWithClock(now func() time.Time) *Adapter {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &Adapter{now: now}
}

var _ adapter.ChannelAdapter = (*Adapter)(nil)

// Provider 返回渠道标识。
func (a *Adapter) Provider() string { return provider }

// Capabilities 返回 mock 能力矩阵（全部 sandbox）。
func (a *Adapter) Capabilities() adapter.Capabilities {
	return adapter.Capabilities{
		adapter.CapabilityLogin:     {Status: adapter.StatusSandbox, Notes: "mock 适配器：本地/测试模拟登录，非真实接入"},
		adapter.CapabilityShare:     {Status: adapter.StatusSandbox, Notes: "mock 适配器：本地/测试生成分享素材，非真实接入"},
		adapter.CapabilityPayment:   {Status: adapter.StatusSandbox, Notes: "mock 适配器：模拟支付下单/回调，非真实接入"},
		adapter.CapabilityRefund:    {Status: adapter.StatusSandbox, Notes: "mock 适配器：模拟退款，非真实接入"},
		adapter.CapabilityPublish:   {Status: adapter.StatusSandbox, Notes: "mock 适配器：真实执行内部状态机与 outbox 异步模拟回调，非真实接入"},
		adapter.CapabilityAnalytics: {Status: adapter.StatusSandbox, Notes: "mock 适配器：模拟分析数据，非真实接入"},
	}
}

// Login 模拟登录：生成确定性外部用户引用与会话引用。
func (a *Adapter) Login(_ context.Context, req adapter.LoginRequest) (adapter.LoginResult, error) {
	ref := adapter.DeterministicRef("MOCK-LOGIN", req.Code, req.AppID, req.RedirectURI, req.State)
	return adapter.LoginResult{
		Provider:        provider,
		ExternalUserRef: adapter.DeterministicRef("MOCK-USER", req.Code, req.AppID),
		SessionRef:      ref,
		ExpiresAt:       a.now().Add(time.Hour),
		Raw: map[string]any{
			"provider": provider, "simulated": true,
			"code_hash": adapter.DeterministicRef("MOCK-CODE", req.Code),
		},
	}, nil
}

// Share 模拟生成分享素材（确定性分享单号与落地 URL）。
func (a *Adapter) Share(_ context.Context, req adapter.ShareRequest) (adapter.ShareResult, error) {
	ref := adapter.DeterministicRef("MOCK-SHARE", req.MerchantID, req.TaskID, req.ContentID, req.SessionID, req.DishID, req.Title)
	return adapter.ShareResult{
		Provider:  provider,
		ShareRef:  ref,
		URL:       "https://mock.channel.local/share/" + ref,
		QRCodeURL: "https://mock.channel.local/share/" + ref + ".png",
		ExpiresAt: a.now().Add(7 * 24 * time.Hour),
		Simulated: true,
		Raw:       map[string]any{"provider": provider, "simulated": true},
	}, nil
}

// CreatePayment 模拟下单：订单号/金额/主题决定确定性支付单号。
func (a *Adapter) CreatePayment(_ context.Context, req adapter.PaymentRequest) (adapter.PaymentResult, error) {
	if req.AmountFen <= 0 {
		return adapter.PaymentResult{}, adapter.Failed("mock 支付金额必须大于 0")
	}
	ref := adapter.DeterministicRef("MOCK-PAY", req.OrderID, strconv.Itoa(req.AmountFen), req.Subject)
	return adapter.PaymentResult{
		Provider:   provider,
		PaymentRef: ref,
		PrepayID:   adapter.DeterministicRef("MOCK-PREPAY", ref),
		Params: map[string]any{
			"provider": provider, "simulated": true, "payment_ref": ref,
			"nonce": adapter.DeterministicRef("MOCK-NONCE", ref),
		},
		ExpiresAt: a.now().Add(15 * time.Minute),
		Simulated: true,
	}, nil
}

// Refund 模拟退款：支付单号/退款单/金额决定确定性退款单号。
func (a *Adapter) Refund(_ context.Context, req adapter.RefundRequest) (adapter.RefundResult, error) {
	if strings.TrimSpace(req.PaymentRef) == "" {
		return adapter.RefundResult{}, adapter.Failed("mock 退款缺少支付单号")
	}
	if req.AmountFen <= 0 {
		return adapter.RefundResult{}, adapter.Failed("mock 退款金额必须大于 0")
	}
	ref := adapter.DeterministicRef("MOCK-REFUND", req.PaymentRef, req.RefundID, strconv.Itoa(req.AmountFen))
	return adapter.RefundResult{
		Provider:   provider,
		RefundRef:  ref,
		Status:     "succeeded",
		RefundedAt: a.now(),
		Simulated:  true,
	}, nil
}

// Publish 模拟发布：任务/内容/账号决定确定性发布单号；标题或正文含 [mock:fail] 时模拟失败。
func (a *Adapter) Publish(_ context.Context, req adapter.PublishRequest) (adapter.PublishResult, error) {
	if strings.Contains(req.Title, adapter.MockFailMarker) || strings.Contains(req.Body, adapter.MockFailMarker) {
		return adapter.PublishResult{}, adapter.Failed("mock 适配器模拟发布失败（" + adapter.MockFailMarker + "）")
	}
	ref := adapter.DeterministicRef("MOCK-PUB", req.TaskID, req.ContentID, req.AccountExternalID, req.Title)
	raw, _ := json.Marshal(map[string]any{
		"provider": provider, "simulated": true, "publish_ref": ref,
		"attribution": req.Attribution,
	})
	var rawMap map[string]any
	_ = json.Unmarshal(raw, &rawMap)
	return adapter.PublishResult{
		Provider:    provider,
		PublishRef:  ref,
		PublishURL:  "https://mock.channel.local/publish/" + ref,
		PublishedAt: a.now(),
		Simulated:   true,
		Raw:         rawMap,
	}, nil
}

// Analytics 返回确定性的模拟分析数据（不编造真实渠道数据）。
func (a *Adapter) Analytics(_ context.Context, req adapter.AnalyticsRequest) (adapter.AnalyticsResult, error) {
	seed := adapter.DeterministicRef("MOCK-ANALYTICS", req.ResourceType, req.ResourceID, req.AccountExternalID)
	// 使用确定性单号的十六进制前缀生成稳定模拟指标。
	val := func(offset int, span int) int {
		if offset >= len(seed) {
			return 0
		}
		h := hexVal(seed[offset])
		return (h * 17) % span
	}
	views := 100 + val(4, 900)
	clicks := val(5, 100)
	bookings := val(6, 10)
	return adapter.AnalyticsResult{
		Provider:   provider,
		ResourceID: req.ResourceID,
		Views:      views,
		Clicks:     clicks,
		Bookings:   bookings,
		GMVFen:     0,
		Simulated:  true,
		Note:       "mock 适配器模拟分析数据，非真实渠道统计",
		Raw:        map[string]any{"provider": provider, "simulated": true, "seed": seed},
	}, nil
}

func hexVal(b byte) int {
	switch {
	case b >= '0' && b <= '9':
		return int(b - '0')
	case b >= 'A' && b <= 'F':
		return int(b-'A') + 10
	case b >= 'a' && b <= 'f':
		return int(b-'a') + 10
	default:
		return 0
	}
}
