// Package adapter 定义渠道适配器边界（ChannelAdapter）与能力矩阵、请求/响应及错误契约。
//
// 设计依据：架构 v0.1 §4.7 / §8.1（ChannelAdapter 接口、capabilities 状态 unsupported/unauthorized/sandbox/production）。
// 所有渠道适配器（mock/wechat/douyin/kuaishou/meituan）实现同一接口，业务层只依赖本包定义的类型，
// 不直接引用任何渠道 SDK 或 HTTP 细节。
package adapter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// 能力名称（与 channel.capabilities_json 的 6 个键一致）。
const (
	CapabilityLogin     = "login"
	CapabilityShare     = "share"
	CapabilityPayment   = "payment"
	CapabilityRefund    = "refund"
	CapabilityPublish   = "publish"
	CapabilityAnalytics = "analytics"
)

// CapabilityNames 返回能力矩阵的固定键集合（顺序固定，便于展示与测试）。
func CapabilityNames() []string {
	return []string{
		CapabilityLogin,
		CapabilityShare,
		CapabilityPayment,
		CapabilityRefund,
		CapabilityPublish,
		CapabilityAnalytics,
	}
}

// CapabilityStatus 是单项能力的状态（与 channel.capabilities_json[*].status 一致）。
type CapabilityStatus string

const (
	StatusUnsupported  CapabilityStatus = "unsupported"
	StatusUnauthorized CapabilityStatus = "unauthorized"
	StatusSandbox      CapabilityStatus = "sandbox"
	StatusProduction   CapabilityStatus = "production"
)

// Valid 判断能力状态是否为合法枚举值。
func (s CapabilityStatus) Valid() bool {
	switch s {
	case StatusUnsupported, StatusUnauthorized, StatusSandbox, StatusProduction:
		return true
	default:
		return false
	}
}

// Usable 判断状态是否为可用能力（sandbox/production）。
func (s CapabilityStatus) Usable() bool {
	return s == StatusSandbox || s == StatusProduction
}

// CapabilityInfo 描述单项能力的当前状态与说明。
type CapabilityInfo struct {
	Status CapabilityStatus `json:"status"`
	Notes  string           `json:"notes,omitempty"`
}

// Capabilities 是渠道 6 类能力的矩阵（键为 Capability* 常量）。
type Capabilities map[string]CapabilityInfo

// Usable 判断指定能力当前是否可用。
func (c Capabilities) Usable(name string) bool {
	info, ok := c[name]
	return ok && info.Status.Usable()
}

// HasUsable 判断是否至少存在一项可用能力。
func (c Capabilities) HasUsable() bool {
	for _, name := range CapabilityNames() {
		if c.Usable(name) {
			return true
		}
	}
	return false
}

// Validate 校验能力矩阵包含 6 个键且状态合法。
func (c Capabilities) Validate() error {
	for _, name := range CapabilityNames() {
		info, ok := c[name]
		if !ok {
			return fmt.Errorf("adapter: 缺少能力 %q", name)
		}
		if !info.Status.Valid() {
			return fmt.Errorf("adapter: 能力 %q 状态非法: %q", name, info.Status)
		}
	}
	return nil
}

// ---- 适配器统一错误 ----

// 适配器错误码（业务层转为 503 DEPENDENCY_UNAVAILABLE details.channel_code）。
const (
	CodeUnauthorized = "CHANNEL_UNAUTHORIZED"
	CodeUnsupported  = "CHANNEL_UNSUPPORTED"
	CodeFailed       = "CHANNEL_FAILED"
)

// ChannelError 是适配器边界统一错误。
type ChannelError struct {
	Code    string
	Message string
}

func (e *ChannelError) Error() string {
	if e == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Unauthorized 构造“渠道未授权/缺少配置”错误。
func Unauthorized(message string) *ChannelError {
	if strings.TrimSpace(message) == "" {
		message = "渠道未授权或缺少配置"
	}
	return &ChannelError{Code: CodeUnauthorized, Message: message}
}

// Unsupported 构造“渠道不支持该能力”错误。
func Unsupported(message string) *ChannelError {
	if strings.TrimSpace(message) == "" {
		message = "渠道不支持该能力"
	}
	return &ChannelError{Code: CodeUnsupported, Message: message}
}

// Failed 构造“渠道调用失败（可重试）”错误。
func Failed(message string) *ChannelError {
	if strings.TrimSpace(message) == "" {
		message = "渠道调用失败"
	}
	return &ChannelError{Code: CodeFailed, Message: message}
}

// CodeOf 返回适配器错误码；非 ChannelError 返回空串。
func CodeOf(err error) string {
	var ce *ChannelError
	if errors.As(err, &ce) && ce != nil {
		return ce.Code
	}
	return ""
}

// IsPermanent 判断错误是否不可通过重试恢复（未授权/不支持）。
func IsPermanent(err error) bool {
	code := CodeOf(err)
	return code == CodeUnauthorized || code == CodeUnsupported
}

// MockFailMarker 是 mock 适配器模拟发布失败的确定性标记（标题或正文包含即失败）。
const MockFailMarker = "[mock:fail]"

// DeterministicRef 生成确定性外部单号：prefix-<sha256(parts 以 | 连接) 前 20 位大写十六进制>。
// 相同输入恒得相同单号，不包含时间/随机数。
func DeterministicRef(prefix string, parts ...string) string {
	normalized := make([]string, len(parts))
	for i, p := range parts {
		normalized[i] = strings.TrimSpace(p)
	}
	sum := sha256.Sum256([]byte(strings.Join(normalized, "|")))
	ref := strings.ToUpper(hex.EncodeToString(sum[:]))[:20]
	if strings.TrimSpace(prefix) == "" {
		prefix = "REF"
	}
	return prefix + "-" + ref
}

// ---- 请求/响应 DTO（边界类型） ----

// LoginRequest 是渠道登录/授权码换取会话的输入。
type LoginRequest struct {
	Code        string
	State       string
	AppID       string
	RedirectURI string
	Context     map[string]string
}

// LoginResult 是渠道登录结果（不包含原始 openid/手机号等敏感标识）。
type LoginResult struct {
	Provider        string
	ExternalUserRef string
	SessionRef      string
	ExpiresAt       time.Time
	Raw             map[string]any
}

// ShareRequest 是生成渠道分享素材的输入。
type ShareRequest struct {
	Provider   string
	MerchantID string
	TaskID     string
	ContentID  string
	SessionID  string
	DishID     string
	Title      string
	Body       string
	URL        string
	MediaURLs  []string
}

// ShareResult 是渠道分享素材结果。
type ShareResult struct {
	Provider  string
	ShareRef  string
	URL       string
	QRCodeURL string
	ExpiresAt time.Time
	Simulated bool
	Raw       map[string]any
}

// PaymentRequest 是渠道下单输入。
type PaymentRequest struct {
	Provider  string
	OrderID   string
	AmountFen int
	Subject   string
	NotifyURL string
	Metadata  map[string]string
}

// PaymentResult 是渠道下单结果（预支付参数）。
type PaymentResult struct {
	Provider   string
	PaymentRef string
	PrepayID   string
	Params     map[string]any
	ExpiresAt  time.Time
	Simulated  bool
}

// RefundRequest 是渠道退款输入。
type RefundRequest struct {
	Provider   string
	PaymentRef string
	RefundID   string
	AmountFen  int
	Reason     string
}

// RefundResult 是渠道退款结果。
type RefundResult struct {
	Provider   string
	RefundRef  string
	Status     string
	RefundedAt time.Time
	Simulated  bool
}

// PublishRequest 是渠道内容发布输入。
type PublishRequest struct {
	Provider          string
	TaskID            string
	ContentID         string
	AccountExternalID string
	Title             string
	Body              string
	MediaURLs         []string
	ScheduledAt       *time.Time
	Attribution       map[string]any
}

// PublishResult 是渠道内容发布结果。
type PublishResult struct {
	Provider    string
	PublishRef  string
	PublishURL  string
	PublishedAt time.Time
	Simulated   bool
	Raw         map[string]any
}

// AnalyticsRequest 是渠道数据分析输入。
type AnalyticsRequest struct {
	Provider          string
	ResourceType      string
	ResourceID        string
	AccountExternalID string
	From              time.Time
	To                time.Time
}

// AnalyticsResult 是渠道分析数据结果。
type AnalyticsResult struct {
	Provider   string
	ResourceID string
	Views      int
	Clicks     int
	Bookings   int
	GMVFen     int
	Simulated  bool
	Note       string
	Raw        map[string]any
}

// ChannelAdapter 是渠道适配器统一边界（架构 §4.7）。
type ChannelAdapter interface {
	Provider() string
	Capabilities() Capabilities
	Login(ctx context.Context, req LoginRequest) (LoginResult, error)
	Share(ctx context.Context, req ShareRequest) (ShareResult, error)
	CreatePayment(ctx context.Context, req PaymentRequest) (PaymentResult, error)
	Refund(ctx context.Context, req RefundRequest) (RefundResult, error)
	Publish(ctx context.Context, req PublishRequest) (PublishResult, error)
	Analytics(ctx context.Context, req AnalyticsRequest) (AnalyticsResult, error)
}
