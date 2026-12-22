package loginadapter

import (
	"sort"
	"strings"
)

// 渠道（适配器）规范编码。
const (
	ProviderMock     = "mock"
	ProviderWeChat   = "wechat"
	ProviderDouyin   = "douyin"
	ProviderKuaishou = "kuaishou"
	ProviderMeituan  = "meituan"
)

// 对外登录/身份 provider 编码（openapi LoginRequest.provider / user_identity.provider）。
const (
	LoginProviderPassword   = "password"
	LoginProviderWeChatMini = "wechat_miniapp"
	LoginProviderWeChatOA   = "wechat_oa"
	LoginProviderMock       = "mock"
)

// Registry 按 provider 编码索引渠道适配器。
type Registry struct {
	adapters map[string]ChannelAdapter
}

// NewRegistry 构造空注册表。
func NewRegistry() *Registry {
	return &Registry{adapters: map[string]ChannelAdapter{}}
}

// Register 注册适配器；provider 为空时忽略。
func (r *Registry) Register(a ChannelAdapter) {
	if a == nil {
		return
	}
	name := strings.TrimSpace(a.Provider())
	if name == "" {
		return
	}
	r.adapters[name] = a
}

// Get 按规范 provider 编码查找适配器。
func (r *Registry) Get(provider string) (ChannelAdapter, bool) {
	if r == nil {
		return nil, false
	}
	a, ok := r.adapters[canonicalProvider(provider)]
	return a, ok
}

// Providers 返回已注册的规范 provider 编码（升序）。
func (r *Registry) Providers() []string {
	if r == nil {
		return nil
	}
	out := make([]string, 0, len(r.adapters))
	for name := range r.adapters {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// canonicalProvider 将登录/绑定侧的 provider 别名归一为渠道适配器规范编码。
// 微信类（小程序 wechat_miniapp / wechat_mini、公众号 wechat_oa）共用 wechat 适配器。
func canonicalProvider(provider string) string {
	switch strings.TrimSpace(provider) {
	case "wechat", "wechat_mini", "wechat_miniapp", "wechat_oa":
		return ProviderWeChat
	case ProviderMock:
		return ProviderMock
	case ProviderDouyin:
		return ProviderDouyin
	case ProviderKuaishou:
		return ProviderKuaishou
	case ProviderMeituan:
		return ProviderMeituan
	default:
		return strings.TrimSpace(provider)
	}
}

// AdapterForLogin 按登录 provider 查找渠道适配器；仅支持渠道登录类 provider（mock / 微信类）。
// password 登录不经过渠道适配器（返回 false）；未知 provider 返回 false。
func (r *Registry) AdapterForLogin(provider string) (ChannelAdapter, bool) {
	switch strings.TrimSpace(provider) {
	case LoginProviderMock:
		return r.Get(ProviderMock)
	case "wechat_mini", LoginProviderWeChatMini, LoginProviderWeChatOA:
		return r.Get(ProviderWeChat)
	default:
		return nil, false
	}
}
