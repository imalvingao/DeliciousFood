package payment

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// GatewayError 是支付渠道适配器错误（带稳定错误码，便于映射与测试）。
type GatewayError struct {
	Code    string
	Message string
}

// Error 实现 error 接口。
func (e *GatewayError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Message == "" {
		return e.Code
	}
	return e.Code + ": " + e.Message
}

// ErrorCode 返回渠道错误码。
func (e *GatewayError) ErrorCode() string {
	if e == nil {
		return ""
	}
	return e.Code
}

// 渠道错误码。
const (
	ChannelErrorUnauthorized    = "CHANNEL_UNAUTHORIZED"
	ChannelErrorNotImplemented  = "CHANNEL_NOT_IMPLEMENTED"
	ChannelErrorInvalidCallback = "CHANNEL_INVALID_CALLBACK"
)

// ErrChannelUnauthorized 表示渠道未配置（如 wechat 缺少商户配置）。
func ErrChannelUnauthorized(provider string) *GatewayError {
	return &GatewayError{Code: ChannelErrorUnauthorized, Message: "支付渠道未配置: " + provider}
}

// CreatePaymentRequest 是渠道下单请求。
type CreatePaymentRequest struct {
	PaymentID      string
	BookingID      string
	BookingNo      string
	MerchantID     string
	Provider       string
	AmountFen      int
	Subject        string
	IdempotencyKey string
}

// CreatePaymentResult 是渠道下单结果。
type CreatePaymentResult struct {
	ExternalRef string
	Params      map[string]any
}

// CallbackEvent 是经验签后的渠道回调事件（支付与退款回调共用负载形状）。
type CallbackEvent struct {
	Provider      string
	PaymentID     string
	ExternalRef   string
	RefundNo      string
	AmountFen     int
	Status        string // success / failed
	TransactionID string
	TradeState    string
	PaidAt        *time.Time
	RawBody       []byte
}

// RefundRequest 是渠道退款请求。
type RefundRequest struct {
	RefundID    string
	RefundNo    string
	PaymentID   string
	Provider    string
	ExternalRef string
	AmountFen   int
	Reason      string
}

// RefundResult 是渠道退款受理结果。
type RefundResult struct {
	ExternalRef string
	Status      string // success / processing / failed
}

// Gateway 是支付渠道适配器接口（mock / wechat 骨架）。
type Gateway interface {
	Name() string
	Configured() bool
	CreatePayment(ctx context.Context, req CreatePaymentRequest) (*CreatePaymentResult, error)
	VerifyCallback(ctx context.Context, raw []byte, headers http.Header) (*CallbackEvent, error)
	Refund(ctx context.Context, req RefundRequest) (*RefundResult, error)
	VerifyRefundCallback(ctx context.Context, raw []byte, headers http.Header) (*CallbackEvent, error)
}

// MockSignatureHeader 是 mock 渠道回调验签头。
const MockSignatureHeader = "X-Mock-Signature"

// WechatSignatureHeader 是微信渠道回调验签头（骨架约定）。
const WechatSignatureHeader = "X-Wechat-Signature"

// SignMockPayload 计算 mock 回调签名：hex(HMAC-SHA256(secret, rawBody))。
func SignMockPayload(secret string, raw []byte) string {
	if secret == "" {
		secret = "mock-secret"
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil))
}

func verifyHMAC(secret string, raw []byte, got string) bool {
	got = strings.TrimSpace(got)
	got = strings.TrimPrefix(got, "sha256=")
	if got == "" {
		return false
	}
	want := SignMockPayload(secret, raw)
	return hmac.Equal([]byte(strings.ToLower(got)), []byte(want))
}

// callbackPayload 是回调 JSON 负载（mock 与 wechat 骨架共用字段）。
type callbackPayload struct {
	Provider      string `json:"provider"`
	PaymentID     string `json:"payment_id"`
	ExternalRef   string `json:"external_ref"`
	RefundNo      string `json:"refund_no"`
	AmountFen     int    `json:"amount_fen"`
	Status        string `json:"status"`
	TradeState    string `json:"trade_state"`
	TransactionID string `json:"transaction_id"`
	PaidAt        string `json:"paid_at"`
}

func parseCallbackEvent(provider string, raw []byte, paidAtFallback time.Time) (*CallbackEvent, error) {
	var p callbackPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, &GatewayError{Code: ChannelErrorInvalidCallback, Message: "回调负载不是合法 JSON"}
	}
	status := strings.ToLower(strings.TrimSpace(p.Status))
	if status == "" {
		status = strings.ToLower(strings.TrimSpace(p.TradeState))
	}
	switch status {
	case "success", "succeeded", "paid", "successful":
		status = "success"
	case "failed", "fail", "closed":
		status = "failed"
	default:
		return nil, &GatewayError{Code: ChannelErrorInvalidCallback, Message: "回调状态非法"}
	}
	ref := strings.TrimSpace(p.ExternalRef)
	if ref == "" {
		ref = strings.TrimSpace(p.RefundNo)
	}
	if ref == "" {
		return nil, &GatewayError{Code: ChannelErrorInvalidCallback, Message: "回调缺少 external_ref"}
	}
	var paidAt *time.Time
	if strings.TrimSpace(p.PaidAt) != "" {
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(p.PaidAt)); err == nil {
			u := t.UTC()
			paidAt = &u
		}
	}
	if paidAt == nil && status == "success" {
		u := paidAtFallback.UTC()
		paidAt = &u
	}
	return &CallbackEvent{
		Provider:      provider,
		PaymentID:     strings.TrimSpace(p.PaymentID),
		ExternalRef:   ref,
		RefundNo:      strings.TrimSpace(p.RefundNo),
		AmountFen:     p.AmountFen,
		Status:        status,
		TransactionID: strings.TrimSpace(p.TransactionID),
		TradeState:    p.TradeState,
		PaidAt:        paidAt,
		RawBody:       raw,
	}, nil
}

// ---- mock 网关 ----

// MockGateway 是本地/测试用支付网关：真实状态机 + 可预测外部单号 + HMAC 验签回调。
type MockGateway struct {
	secret string
	clk    func() time.Time
}

// NewMockGateway 构造 mock 网关；secret 为空时使用默认开发密钥。
func NewMockGateway(secret string, clk func() time.Time) *MockGateway {
	if secret == "" {
		secret = "mock-secret"
	}
	if clk == nil {
		clk = func() time.Time { return time.Now().UTC() }
	}
	return &MockGateway{secret: secret, clk: clk}
}

// Name 实现 Gateway。
func (g *MockGateway) Name() string { return ProviderMock }

// Configured 实现 Gateway。
func (g *MockGateway) Configured() bool { return true }

// CreatePayment 生成可预测的 mock 外部单号（MOCK-PAY-<paymentID>）。
func (g *MockGateway) CreatePayment(_ context.Context, req CreatePaymentRequest) (*CreatePaymentResult, error) {
	if req.PaymentID == "" {
		return nil, &GatewayError{Code: ChannelErrorInvalidCallback, Message: "缺少 payment_id"}
	}
	ext := "MOCK-PAY-" + req.PaymentID
	return &CreatePaymentResult{
		ExternalRef: ext,
		Params: map[string]any{
			"provider":     ProviderMock,
			"payment_id":   req.PaymentID,
			"external_ref": ext,
			"amount_fen":   req.AmountFen,
			"mock_confirm": true,
		},
	}, nil
}

// VerifyCallback 校验 mock 回调 HMAC 签名并解析事件。
func (g *MockGateway) VerifyCallback(_ context.Context, raw []byte, headers http.Header) (*CallbackEvent, error) {
	got := ""
	if headers != nil {
		got = headers.Get(MockSignatureHeader)
	}
	if !verifyHMAC(g.secret, raw, got) {
		return nil, &GatewayError{Code: ChannelErrorInvalidCallback, Message: "回调验签失败"}
	}
	return parseCallbackEvent(ProviderMock, raw, g.clk())
}

// Refund 受理 mock 退款并返回可预测的渠道退款单号（MOCK-REF-<refundNo>）。
func (g *MockGateway) Refund(_ context.Context, req RefundRequest) (*RefundResult, error) {
	if req.AmountFen <= 0 {
		return nil, &GatewayError{Code: ChannelErrorInvalidCallback, Message: "退款金额必须大于 0"}
	}
	if req.RefundNo == "" {
		return nil, &GatewayError{Code: ChannelErrorInvalidCallback, Message: "缺少 refund_no"}
	}
	return &RefundResult{ExternalRef: "MOCK-REF-" + req.RefundNo, Status: RefundStatusSuccess}, nil
}

// VerifyRefundCallback 校验 mock 退款回调签名并解析事件。
func (g *MockGateway) VerifyRefundCallback(_ context.Context, raw []byte, headers http.Header) (*CallbackEvent, error) {
	got := ""
	if headers != nil {
		got = headers.Get(MockSignatureHeader)
	}
	if !verifyHMAC(g.secret, raw, got) {
		return nil, &GatewayError{Code: ChannelErrorInvalidCallback, Message: "回调验签失败"}
	}
	return parseCallbackEvent(ProviderMock, raw, g.clk())
}

// BuildMockCallbackPayload 构造 mock 回调负载（供模拟回调与测试使用）。
func BuildMockCallbackPayload(ev CallbackEvent) []byte {
	p := callbackPayload{
		Provider:      ProviderMock,
		PaymentID:     ev.PaymentID,
		ExternalRef:   ev.ExternalRef,
		RefundNo:      ev.RefundNo,
		AmountFen:     ev.AmountFen,
		Status:        ev.Status,
		TransactionID: ev.TransactionID,
	}
	if ev.PaidAt != nil {
		p.PaidAt = ev.PaidAt.UTC().Format(time.RFC3339)
	}
	b, _ := json.Marshal(p)
	return b
}

// ---- wechat 骨架 ----

// WechatConfig 是微信支付配置。
type WechatConfig struct {
	AppID      string
	AppSecret  string
	MchID      string
	APIV3Key   string
	CertSerial string
}

// WechatGateway 是微信支付适配器骨架：未配置时所有操作返回 CHANNEL_UNAUTHORIZED。
// 已配置时保留下单/退款调用位（首期不接入真实渠道，返回 CHANNEL_NOT_IMPLEMENTED），回调验签骨架可用。
type WechatGateway struct {
	cfg WechatConfig
	clk func() time.Time
}

// NewWechatGateway 构造微信网关骨架。
func NewWechatGateway(cfg WechatConfig, clk func() time.Time) *WechatGateway {
	if clk == nil {
		clk = func() time.Time { return time.Now().UTC() }
	}
	return &WechatGateway{cfg: cfg, clk: clk}
}

// Name 实现 Gateway。
func (g *WechatGateway) Name() string { return ProviderWechat }

// Configured 判断微信支付配置是否齐全。
func (g *WechatGateway) Configured() bool {
	return strings.TrimSpace(g.cfg.AppID) != "" &&
		strings.TrimSpace(g.cfg.MchID) != "" &&
		strings.TrimSpace(g.cfg.APIV3Key) != ""
}

// CreatePayment 实现 Gateway（骨架）。
func (g *WechatGateway) CreatePayment(_ context.Context, req CreatePaymentRequest) (*CreatePaymentResult, error) {
	if !g.Configured() {
		return nil, ErrChannelUnauthorized(ProviderWechat)
	}
	return nil, &GatewayError{Code: ChannelErrorNotImplemented, Message: "微信支付下单骨架未接入真实渠道"}
}

// VerifyCallback 实现 Gateway（骨架）：未配置返回 CHANNEL_UNAUTHORIZED；已配置按 HMAC 验签。
func (g *WechatGateway) VerifyCallback(_ context.Context, raw []byte, headers http.Header) (*CallbackEvent, error) {
	if !g.Configured() {
		return nil, ErrChannelUnauthorized(ProviderWechat)
	}
	got := ""
	if headers != nil {
		got = headers.Get(WechatSignatureHeader)
	}
	if !verifyHMAC(g.cfg.APIV3Key, raw, got) {
		return nil, &GatewayError{Code: ChannelErrorInvalidCallback, Message: "回调验签失败"}
	}
	return parseCallbackEvent(ProviderWechat, raw, g.clk())
}

// Refund 实现 Gateway（骨架）。
func (g *WechatGateway) Refund(_ context.Context, req RefundRequest) (*RefundResult, error) {
	if !g.Configured() {
		return nil, ErrChannelUnauthorized(ProviderWechat)
	}
	return nil, &GatewayError{Code: ChannelErrorNotImplemented, Message: "微信支付退款骨架未接入真实渠道"}
}

// VerifyRefundCallback 实现 Gateway（骨架）。
func (g *WechatGateway) VerifyRefundCallback(_ context.Context, raw []byte, headers http.Header) (*CallbackEvent, error) {
	if !g.Configured() {
		return nil, ErrChannelUnauthorized(ProviderWechat)
	}
	got := ""
	if headers != nil {
		got = headers.Get(WechatSignatureHeader)
	}
	if !verifyHMAC(g.cfg.APIV3Key, raw, got) {
		return nil, &GatewayError{Code: ChannelErrorInvalidCallback, Message: "回调验签失败"}
	}
	return parseCallbackEvent(ProviderWechat, raw, g.clk())
}
