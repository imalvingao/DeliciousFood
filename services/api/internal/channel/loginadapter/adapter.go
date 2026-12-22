package loginadapter

import (
	"context"
	"errors"
)

// 能力状态（架构 §4.7）：前端按状态展示（production/sandbox 可用；unsupported/unauthorized 置灰并说明原因）。
const (
	StatusUnsupported  = "unsupported"
	StatusUnauthorized = "unauthorized"
	StatusSandbox      = "sandbox"
	StatusProduction   = "production"
)

// 能力名（与能力矩阵 JSON 键一致）。
const (
	CapLogin     = "login"
	CapShare     = "share"
	CapPayment   = "payment"
	CapRefund    = "refund"
	CapPublish   = "publish"
	CapAnalytics = "analytics"
)

// 哨兵错误：适配器以 errors.Is 判定（不直接暴露底层细节）。
var (
	// ErrUnsupported 表示该渠道不支持该能力（如无官方 API 的发布/登录）。
	ErrUnsupported = errors.New("channel: capability unsupported")
	// ErrUnauthorized 表示渠道缺少授权配置或凭据无效（对外映射为 CHANNEL_UNAUTHORIZED 503）。
	ErrUnauthorized = errors.New("channel: unauthorized")
)

// Capability 是单项能力的状态与说明。
type Capability struct {
	Status string `json:"status"`
	Notes  string `json:"notes,omitempty"`
}

// CapabilityMatrix 是每个渠道的能力矩阵（不允许虚假声明为 production）。
type CapabilityMatrix struct {
	Login     Capability `json:"login"`
	Share     Capability `json:"share"`
	Payment   Capability `json:"payment"`
	Refund    Capability `json:"refund"`
	Publish   Capability `json:"publish"`
	Analytics Capability `json:"analytics"`
}

// LoginRequest 是登录授权码交换请求（code → external_subject）。
type LoginRequest struct {
	AppID string
	Code  string
}

// LoginResult 是登录授权码交换结果；绝不凭昵称/头像合并不同身份。
type LoginResult struct {
	ExternalSubject string
	UnionID         string
	DisplayName     string
	AvatarURL       string
}

// ShareRequest 是分享卡/二维码/链接生成请求（T18 完善）。
type ShareRequest struct {
	MerchantID string
	SessionID  string
	ShareToken string
}

// ShareResult 是分享生成结果。
type ShareResult struct {
	ShareToken string
	URL        string
	QRCodeURL  string
	CardURL    string
}

// PayRequest 是支付下单请求（统一内部订单号 booking_no）。
type PayRequest struct {
	BookingNo string
	AmountFen int64
	OpenID    string
}

// PayResult 是支付下单结果。
type PayResult struct {
	ExternalTradeNo string
	PrepayID        string
}

// RefundRequest 是退款请求。
type RefundRequest struct {
	BookingNo       string
	RefundNo        string
	AmountFen       int64
	ExternalTradeNo string
}

// RefundResult 是退款结果。
type RefundResult struct {
	ExternalRefundNo string
}

// PublishRequest 是内容发布请求。
type PublishRequest struct {
	TaskID  string
	MediaID string
	Title   string
	Body    string
}

// PublishResult 是内容发布结果。
type PublishResult struct {
	ExternalID string
}

// AnalyticsRequest 是渠道数据分析请求。
type AnalyticsRequest struct {
	ChannelID string
	From      string
	To        string
}

// AnalyticsResult 是渠道数据分析结果；数据不足时 Available=false 并附 Reason。
type AnalyticsResult struct {
	Available bool
	Reason    string
	Metrics   map[string]float64
}

// ChannelAdapter 是渠道适配器接口（架构 §4.7）。
// 每个 provider 实现；无配置/无授权的调用返回 ErrUnauthorized，无官方能力的调用返回 ErrUnsupported。
type ChannelAdapter interface {
	Provider() string
	Capabilities() CapabilityMatrix
	Login(ctx context.Context, req LoginRequest) (LoginResult, error)
	Share(ctx context.Context, req ShareRequest) (ShareResult, error)
	CreatePayment(ctx context.Context, req PayRequest) (PayResult, error)
	Refund(ctx context.Context, req RefundRequest) (RefundResult, error)
	Publish(ctx context.Context, req PublishRequest) (PublishResult, error)
	Analytics(ctx context.Context, req AnalyticsRequest) (AnalyticsResult, error)
}
