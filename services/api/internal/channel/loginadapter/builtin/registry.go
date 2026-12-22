// Package builtin 是渠道适配器的默认装配（组合根）：
// 避免 internal/channel 与适配器实现之间形成导入环（适配器依赖 channel 的接口契约）。
package builtin

import (
	channel "github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter/adapters/douyin"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter/adapters/kuaishou"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter/adapters/meituan"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter/adapters/mock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter/adapters/wechat"
)

// WeChatConfig 是装配微信适配器所需的凭据（来自环境变量）。
type WeChatConfig struct {
	AppID     string
	AppSecret string
}

// NewDefaultRegistry 构造包含默认适配器集合的注册表：mock、wechat（可缺配置）、douyin/kuaishou/meituan 占位。
func NewDefaultRegistry(wx WeChatConfig) *channel.Registry {
	r := channel.NewRegistry()
	r.Register(mock.New())
	r.Register(wechat.New(wechat.Config{AppID: wx.AppID, AppSecret: wx.AppSecret}))
	r.Register(douyin.New())
	r.Register(kuaishou.New())
	r.Register(meituan.New())
	return r
}

// NewRegistryWithWeChat 允许注入自定义的微信适配器（测试用 code2session 桩服务时使用）。
func NewRegistryWithWeChat(cfg wechat.Config) *channel.Registry {
	r := channel.NewRegistry()
	r.Register(mock.New())
	r.Register(wechat.New(cfg))
	r.Register(douyin.New())
	r.Register(kuaishou.New())
	r.Register(meituan.New())
	return r
}
