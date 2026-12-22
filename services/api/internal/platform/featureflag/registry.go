package featureflag

import (
	"fmt"
	"sort"
	"strings"
)

// 开关分类（仅用于管理端展示与文档归类）。
const (
	CategoryTrade      = "trade"
	CategoryContent    = "content"
	CategoryChannel    = "channel"
	CategoryCityAgent  = "city_agent"
	CategoryBilling    = "billing"
	CategoryAI         = "ai"
	CategoryPilot      = "pilot"
	CategoryReview     = "review"
	CategoryModeration = "moderation"
	CategoryBooking    = "booking"
)

// Definition 描述一个规范功能开关的元数据（注册表条目）。
type Definition struct {
	Key         string
	Category    string
	Description string
	// Default 是数据库无任何覆盖记录时（以及环境变量 FeatureOverrides 未指定时）的生效默认值。
	// 首期默认值与生产种子（internal/seed FirstPhaseFlags）保持一致。
	Default bool
}

// registry 覆盖全部 17 个 canonical keys（与 KnownKeys 一一对应）。
var registry = map[string]Definition{
	TradePayment: {
		Key:         TradePayment,
		Category:    CategoryTrade,
		Description: "交易支付（新建支付单/发起支付）；关闭时已有订单查询/取消/退款/核销仍允许",
		Default:     true,
	},
	TradeBooking: {
		Key:         TradeBooking,
		Category:    CategoryTrade,
		Description: "交易预订（新下单、场次发布/复制/改期）；已有场次查询仍允许",
		Default:     true,
	},
	ContentPublish: {
		Key:         ContentPublish,
		Category:    CategoryContent,
		Description: "内容发布（新建/提交分发任务）；已有任务查看/撤回/人工回填仍允许",
		Default:     true,
	},
	ContentCreation: {
		Key:         ContentCreation,
		Category:    CategoryContent,
		Description: "内容创作（新建/编辑内容、素材上传）",
		Default:     true,
	},
	CoCreationEnabled: {
		Key:         CoCreationEnabled,
		Category:    CategoryContent,
		Description: "共创（顾客提议、投票、评论与商户响应）",
		Default:     true,
	},
	ChannelExternal: {
		Key:         ChannelExternal,
		Category:    CategoryChannel,
		Description: "外部渠道接入（渠道账号绑定/登录/发布）",
		Default:     false,
	},
	CityAgentEnabled: {
		Key:         CityAgentEnabled,
		Category:    CategoryCityAgent,
		Description: "城市代理工作台（/v1/agent/*）；关闭时全部代理接口 403 FEATURE_DISABLED",
		Default:     false,
	},
	CityOfficialAccountEnable: {
		Key:         CityOfficialAccountEnable,
		Category:    CategoryChannel,
		Description: "城市官方账号（代理渠道账号）；关闭时 /v1/agent/channel-accounts 不可用",
		Default:     false,
	},
	BillingSaaSFee: {
		Key:         BillingSaaSFee,
		Category:    CategoryBilling,
		Description: "SaaS 服务费计费（6.6 元/有效营业日 = 660 分）",
		Default:     true,
	},
	AgentRevenueEnabled: {
		Key:         AgentRevenueEnabled,
		Category:    CategoryCityAgent,
		Description: "代理收益与服务费分成（账本查看/结算申请/平台确认）",
		Default:     false,
	},
	AIMaterial: {
		Key:         AIMaterial,
		Category:    CategoryAI,
		Description: "AI 物料助手",
		Default:     true,
	},
	AIBusiness: {
		Key:         AIBusiness,
		Category:    CategoryAI,
		Description: "AI 经营助手",
		Default:     true,
	},
	AICity: {
		Key:         AICity,
		Category:    CategoryAI,
		Description: "AI 城市运营助手",
		Default:     true,
	},
	PilotWhitelistOnly: {
		Key:         PilotWhitelistOnly,
		Category:    CategoryPilot,
		Description: "仅白名单试点：未在白名单的商户/用户返回 403 WHITELIST_REQUIRED",
		Default:     true,
	},
	ReviewEnabled: {
		Key:         ReviewEnabled,
		Category:    CategoryReview,
		Description: "评价与评价互动",
		Default:     true,
	},
	ModerationAutoApprove: {
		Key:         ModerationAutoApprove,
		Category:    CategoryModeration,
		Description: "内容审核自动通过（false 时新内容为 pending，对公众不可见）",
		Default:     true,
	},
	BookingTrialNoPayment: {
		Key:         BookingTrialNoPayment,
		Category:    CategoryBooking,
		Description: "无款试预约（仅当 trade.payment=false 时生效，允许创建试预约）",
		Default:     false,
	},
}

// Registry 返回全部规范开关的定义（按规范键字典序）。
func Registry() []Definition {
	keys := KnownKeys()
	out := make([]Definition, 0, len(keys))
	for _, k := range keys {
		if d, ok := registry[k]; ok {
			out = append(out, d)
		}
	}
	return out
}

// Lookup 返回指定开关的定义。
func Lookup(key string) (Definition, bool) {
	d, ok := registry[key]
	return d, ok
}

// DefaultValue 返回开关的注册表默认值；未知键返回 false。
func DefaultValue(key string) bool {
	d, ok := registry[key]
	if !ok {
		return false
	}
	return d.Default
}

// ValidateRegistry 校验注册表完整覆盖 KnownKeys 且无多余/空描述条目。
func ValidateRegistry() error {
	known := KnownKeys()
	for _, k := range known {
		d, ok := registry[k]
		if !ok {
			return fmt.Errorf("featureflag: 注册表缺少规范键 %q", k)
		}
		if strings.TrimSpace(d.Description) == "" {
			return fmt.Errorf("featureflag: 注册表条目 %q 缺少描述", k)
		}
		if d.Key != k {
			return fmt.Errorf("featureflag: 注册表条目 %q 的 Key 不一致 (%q)", k, d.Key)
		}
	}
	if len(registry) != len(known) {
		extra := make([]string, 0)
		for k := range registry {
			if !IsKnown(k) {
				extra = append(extra, k)
			}
		}
		sort.Strings(extra)
		return fmt.Errorf("featureflag: 注册表包含未声明的键 %v", extra)
	}
	return nil
}
