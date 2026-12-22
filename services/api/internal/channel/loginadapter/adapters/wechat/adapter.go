// Package wechat 提供微信渠道适配器骨架（架构 §4.7 / §8.1 T18）：
// 小程序登录 code2session 使用官方 jscode2session 接口；缺少配置（AppID/AppSecret）时
// Capabilities().Login 为 unauthorized，调用 Login 返回 channel.ErrUnauthorized（对外映射 CHANNEL_UNAUTHORIZED 503）。
// 不记录 AppSecret / code / openid 明文。
package wechat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	channel "github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// DefaultCode2SessionURL 是微信 jscode2session 官方地址。
const DefaultCode2SessionURL = "https://api.weixin.qq.com/sns/jscode2session"

// Config 是微信适配器配置（来自环境变量 WECHAT_APP_ID / WECHAT_APP_SECRET）。
type Config struct {
	AppID           string
	AppSecret       string
	Code2SessionURL string
	HTTPClient      *http.Client
}

// Adapter 是微信渠道适配器。
type Adapter struct {
	appID      string
	appSecret  string
	codeURL    string
	httpClient *http.Client
}

var _ channel.ChannelAdapter = (*Adapter)(nil)

// New 构造微信适配器；缺省 HTTP 客户端使用 3s 超时（架构 §6.2）。
func New(cfg Config) *Adapter {
	u := strings.TrimSpace(cfg.Code2SessionURL)
	if u == "" {
		u = DefaultCode2SessionURL
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 3 * time.Second}
	}
	return &Adapter{
		appID:      strings.TrimSpace(cfg.AppID),
		appSecret:  cfg.AppSecret,
		codeURL:    u,
		httpClient: client,
	}
}

// Provider 返回规范 provider 编码。
func (a *Adapter) Provider() string { return channel.ProviderWeChat }

// Configured 表示微信登录凭据是否齐备。
func (a *Adapter) Configured() bool {
	return a.appID != "" && strings.TrimSpace(a.appSecret) != ""
}

// Capabilities 返回微信能力矩阵：缺少配置时登录为 unauthorized；其余能力（支付/发布等）尚未接入，为 unsupported。
func (a *Adapter) Capabilities() channel.CapabilityMatrix {
	login := channel.Capability{Status: channel.StatusUnauthorized, Notes: "缺少 WECHAT_APP_ID/WECHAT_APP_SECRET 配置"}
	if a.Configured() {
		login = channel.Capability{Status: channel.StatusSandbox, Notes: "微信小程序 code2session（未配置商户支付/发布能力）"}
	}
	unsupported := channel.Capability{Status: channel.StatusUnsupported, Notes: "尚未接入官方 API"}
	return channel.CapabilityMatrix{
		Login:     login,
		Share:     unsupported,
		Payment:   channel.Capability{Status: channel.StatusUnauthorized, Notes: "缺少商户号/证书配置（支付 V3 由后续任务接入）"},
		Refund:    channel.Capability{Status: channel.StatusUnauthorized, Notes: "缺少商户号/证书配置"},
		Publish:   channel.Capability{Status: channel.StatusUnsupported, Notes: "无官方发布 API"},
		Analytics: channel.Capability{Status: channel.StatusUnsupported, Notes: "无官方分析 API"},
	}
}

// code2sessionResponse 是 jscode2session 响应体（仅解析所需字段）。
type code2sessionResponse struct {
	OpenID     string `json:"openid"`
	UnionID    string `json:"unionid"`
	SessionKey string `json:"session_key"`
	ErrCode    int    `json:"errcode"`
	ErrMsg     string `json:"errmsg"`
}

// Login 使用小程序 code 调用 code2session 换取 openid（作为 external_subject）与 unionid。
// 缺配置返回 ErrUnauthorized（不发起网络请求）；微信返回非 0 errcode 时返回 ErrUnauthorized；
// 网络/解析错误返回 apperr.DependencyUnavailable。
func (a *Adapter) Login(ctx context.Context, req channel.LoginRequest) (channel.LoginResult, error) {
	if !a.Configured() {
		return channel.LoginResult{}, channel.ErrUnauthorized
	}
	code := strings.TrimSpace(req.Code)
	if code == "" {
		return channel.LoginResult{}, apperr.Validation("授权码不能为空").WithDetails(map[string]any{
			"fields": []map[string]string{{"field": "code", "message": "必填"}},
		})
	}
	appID := a.appID
	if reqAppID := strings.TrimSpace(req.AppID); reqAppID != "" && reqAppID != a.appID {
		return channel.LoginResult{}, apperr.Validation("app_id 与配置不一致").WithDetails(map[string]any{
			"fields": []map[string]string{{"field": "app_id", "message": "与配置不一致"}},
		})
	}
	q := url.Values{}
	q.Set("appid", appID)
	q.Set("secret", a.appSecret)
	q.Set("js_code", code)
	q.Set("grant_type", "authorization_code")
	endpoint := a.codeURL + "?" + q.Encode()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return channel.LoginResult{}, apperr.DependencyUnavailable("微信登录服务不可用")
	}
	resp, err := a.httpClient.Do(httpReq)
	if err != nil {
		return channel.LoginResult{}, apperr.DependencyUnavailable("微信登录服务不可用")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return channel.LoginResult{}, apperr.DependencyUnavailable("微信登录服务不可用")
	}
	var body code2sessionResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return channel.LoginResult{}, apperr.DependencyUnavailable("微信登录服务返回异常")
	}
	if body.ErrCode != 0 {
		// errcode 40013/40163/40029 等均视为授权无效；不向客户端泄露 secret 或原始错误细节。
		return channel.LoginResult{}, channel.ErrUnauthorized
	}
	openID := strings.TrimSpace(body.OpenID)
	if openID == "" {
		return channel.LoginResult{}, channel.ErrUnauthorized
	}
	return channel.LoginResult{
		ExternalSubject: openID,
		UnionID:         strings.TrimSpace(body.UnionID),
	}, nil
}

func unsupported(name string) error {
	return fmt.Errorf("%w: wechat %s 尚未接入", channel.ErrUnsupported, name)
}

// Share 尚未接入（T18）。
func (a *Adapter) Share(_ context.Context, _ channel.ShareRequest) (channel.ShareResult, error) {
	return channel.ShareResult{}, unsupported("share")
}

// CreatePayment 缺少商户配置时返回 ErrUnauthorized（T18 接入支付 V3）。
func (a *Adapter) CreatePayment(_ context.Context, _ channel.PayRequest) (channel.PayResult, error) {
	return channel.PayResult{}, channel.ErrUnauthorized
}

// Refund 缺少商户配置时返回 ErrUnauthorized（T18 接入）。
func (a *Adapter) Refund(_ context.Context, _ channel.RefundRequest) (channel.RefundResult, error) {
	return channel.RefundResult{}, channel.ErrUnauthorized
}

// Publish 无官方发布 API，返回 ErrUnsupported（→ 人工发布）。
func (a *Adapter) Publish(_ context.Context, _ channel.PublishRequest) (channel.PublishResult, error) {
	return channel.PublishResult{}, unsupported("publish")
}

// Analytics 无官方分析 API，返回 available=false。
func (a *Adapter) Analytics(_ context.Context, _ channel.AnalyticsRequest) (channel.AnalyticsResult, error) {
	return channel.AnalyticsResult{Available: false, Reason: "微信渠道暂不支持官方分析数据"}, nil
}
