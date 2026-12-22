package featureflag

import (
	"context"
	"strings"
)

// Action 是路由动作类型（FeatureGuard 按“动作类型”而非“模块开关”判定，架构 §3.2）。
type Action string

// 动作类型分类。
const (
	ActionRead        Action = "read"
	ActionWrite       Action = "write"
	ActionQuery       Action = "query"
	ActionRedeem      Action = "redeem"
	ActionRefund      Action = "refund"
	ActionCancel      Action = "cancel"
	ActionEntitlement Action = "entitlement"
)

// Dynamic 描述需要从请求中读取动态开关键的规则。
type Dynamic string

// 动态规则类型。
const (
	DynamicNone          Dynamic = ""
	DynamicAIAdvice      Dynamic = "ai_advice"      // body/query 的 assistant_type 映射 ai.material|ai.business|ai.city
	DynamicAIAny         Dynamic = "ai_any"         // ai.* 任一开启即放行（如按记录 id 查询的 AI 建议详情）
	DynamicLoginProvider Dynamic = "login_provider" // 登录 provider 非内置时映射 channel.external
)

// RoutePolicy 是单条路由的 FeatureGuard 策略。
type RoutePolicy struct {
	Method string
	Path   string
	// Key 是主开关键（为空表示该路由不受功能开关限制）。
	Key string
	// ExtraKeys 是额外必须开启的开关（不随 BypassOnDisable 豁免）。
	ExtraKeys []string
	// AnyOfKeys 是“至少开启其一”的开关集合。
	AnyOfKeys []string
	// BypassOnDisable 为 true 表示关闭时权利保留（核销/退款/查询/取消/权益动作）。
	BypassOnDisable bool
	// TrialNoPaymentException 仅用于 POST /v1/bookings：trade.payment=false 且
	// booking.trial_no_payment=true 时允许无款试预约（仍要求 trade.booking 开启）。
	TrialNoPaymentException bool
	// Action 是动作类型（用于审计与文档）。
	Action Action
	// Dynamic 指示动态开关键来源（见 Dynamic 常量）。
	Dynamic Dynamic
}

// Evaluation 是一次策略判定的结果。
type Evaluation struct {
	Allowed   bool
	DeniedKey string
	Killed    bool
	Decisions map[string]Decision
	// Bypassed 表示主开关已关闭但因“关闭时权利保留”放行。
	Bypassed bool
	// TrialNoPayment 表示为无款试预约放行（trade.payment=false + booking.trial_no_payment=true）。
	TrialNoPayment bool
}

// Evaluate 按策略与解析器判定路由是否放行。
//
// dynKey 由调用方根据请求动态解析：
//   - DynamicAIAdvice：AIAdviceKey(assistant_type)，为空表示参数缺失/非法（交由 handler 返回 400，不在此拦截）；
//   - DynamicLoginProvider：ExternalLoginKey(provider)，为空表示内置 provider（password/wechat_miniapp/wechat_mini/mock）。
func (p RoutePolicy) Evaluate(ctx context.Context, r *Resolver, scope Scope, dynKey string) Evaluation {
	ev := Evaluation{Allowed: true, Decisions: map[string]Decision{}}
	resolve := func(key string) Decision {
		if d, ok := ev.Decisions[key]; ok {
			return d
		}
		d := r.Resolve(ctx, scope, key)
		ev.Decisions[key] = d
		return d
	}
	deny := func(key string, d Decision) Evaluation {
		ev.Allowed = false
		ev.DeniedKey = key
		ev.Killed = d.Killed
		return ev
	}

	// /v1/ai/status 等无开关路由。
	primary := p.Key
	switch p.Dynamic {
	case DynamicAIAdvice:
		primary = dynKey
	case DynamicLoginProvider:
		primary = dynKey
	case DynamicAIAny:
		primary = ""
	}

	// 主开关。
	if primary != "" {
		d := resolve(primary)
		if !d.Enabled || d.Killed {
			switch {
			case p.TrialNoPaymentException && primary == TradePayment:
				// 无款试预约例外：trade.payment 关闭时仅在 booking.trial_no_payment 开启时放行。
				trial := resolve(BookingTrialNoPayment)
				if trial.Enabled && !trial.Killed {
					ev.TrialNoPayment = true
				} else {
					return deny(primary, d)
				}
			case p.BypassOnDisable:
				ev.Bypassed = true
			default:
				return deny(primary, d)
			}
		}
	}

	// 额外必需开关（不受 bypass 豁免）。
	for _, k := range p.ExtraKeys {
		d := resolve(k)
		if !d.Enabled || d.Killed {
			return deny(k, d)
		}
	}

	// 任一开启集合。
	if len(p.AnyOfKeys) > 0 {
		anyOK := false
		var firstKey string
		var firstDecision Decision
		for i, k := range p.AnyOfKeys {
			d := resolve(k)
			if i == 0 {
				firstKey, firstDecision = k, d
			}
			if d.Enabled && !d.Killed {
				anyOK = true
				break
			}
		}
		if !anyOK {
			return deny(firstKey, firstDecision)
		}
	}
	return ev
}

// AIAdviceKey 将 AI 助手的 assistant_type 映射为功能开关键；未知值返回空串。
func AIAdviceKey(assistantType string) string {
	switch strings.ToLower(strings.TrimSpace(assistantType)) {
	case "material":
		return AIMaterial
	case "business":
		return AIBusiness
	case "city":
		return AICity
	default:
		return ""
	}
}

// IsBuiltinLoginProvider 判断登录 provider 是否为首期内置渠道（不受 channel.external 限制）。
func IsBuiltinLoginProvider(provider string) bool {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "", "password", "wechat_miniapp", "wechat_mini", "mock":
		return true
	default:
		return false
	}
}

// ExternalLoginKey 返回登录 provider 对应的开关键：内置/空返回空串，否则返回 channel.external。
func ExternalLoginKey(provider string) string {
	if IsBuiltinLoginProvider(provider) {
		return ""
	}
	return ChannelExternal
}

func rp(method, path string, key string, action Action, mut ...func(*RoutePolicy)) RoutePolicy {
	p := RoutePolicy{Method: method, Path: path, Key: key, Action: action}
	for _, f := range mut {
		f(&p)
	}
	return p
}

func bypass(p *RoutePolicy) { p.BypassOnDisable = true }
func extra(keys ...string) func(*RoutePolicy) {
	return func(p *RoutePolicy) { p.ExtraKeys = append(p.ExtraKeys, keys...) }
}
func anyOf(keys ...string) func(*RoutePolicy) {
	return func(p *RoutePolicy) {
		p.AnyOfKeys = append(p.AnyOfKeys, keys...)
		// AnyOf 路由的主开关由集合决定。
		p.Key = ""
	}
}

func dynamic(kind Dynamic) func(*RoutePolicy) {
	return func(p *RoutePolicy) {
		p.Dynamic = kind
		p.Key = ""
	}
}

var aiAnyKeys = []string{AIMaterial, AIBusiness, AICity}

// routePolicies 覆盖全部 OpenAPI 操作（与 internal/httpapi AllOperations 一一对应）。
var routePolicies = func() []RoutePolicy {
	ps := []RoutePolicy{
		// 健康检查（公开）
		rp("GET", "/healthz", "", ActionRead),
		rp("GET", "/readyz", "", ActionRead),

		// ---------- 平台后台 /v1/admin ----------
		rp("GET", "/v1/admin/agent-ledger", AgentRevenueEnabled, ActionQuery, bypass),
		rp("POST", "/v1/admin/agent-ledger/:id/confirm", AgentRevenueEnabled, ActionEntitlement, bypass),
		rp("POST", "/v1/admin/agent-ledger/:id/settle", AgentRevenueEnabled, ActionEntitlement, bypass),
		rp("GET", "/v1/admin/agents", "", ActionRead),
		rp("POST", "/v1/admin/agents", "", ActionWrite),
		rp("PATCH", "/v1/admin/agents/:id", "", ActionWrite),
		rp("POST", "/v1/admin/agents/:id/cities", "", ActionWrite),
		rp("DELETE", "/v1/admin/agents/:id/cities/:cityId", "", ActionWrite),
		rp("GET", "/v1/admin/analytics/overview", "", ActionRead),
		rp("GET", "/v1/admin/audit-logs", "", ActionRead),
		rp("GET", "/v1/admin/bills", BillingSaaSFee, ActionQuery, bypass),
		rp("POST", "/v1/admin/bills/:id/adjust", BillingSaaSFee, ActionEntitlement, bypass),
		rp("POST", "/v1/admin/bills/:id/confirm", BillingSaaSFee, ActionEntitlement, bypass),
		rp("POST", "/v1/admin/bills/:id/mark-paid", BillingSaaSFee, ActionEntitlement, bypass),
		rp("POST", "/v1/admin/bills/:id/waive", BillingSaaSFee, ActionEntitlement, bypass),
		rp("GET", "/v1/admin/bookings", TradePayment, ActionQuery, bypass),
		rp("POST", "/v1/admin/bookings/:id/refund", TradePayment, ActionRefund, bypass),
		rp("GET", "/v1/admin/cities", "", ActionRead),
		rp("POST", "/v1/admin/cities", "", ActionWrite),
		rp("PATCH", "/v1/admin/cities/:id", "", ActionWrite),
		rp("GET", "/v1/admin/contents", "", ActionRead),
		rp("POST", "/v1/admin/contents/:id/review", "", ActionWrite),
		rp("GET", "/v1/admin/dashboard", "", ActionRead),
		rp("GET", "/v1/admin/distribution-tasks", ContentPublish, ActionQuery, bypass),
		rp("POST", "/v1/admin/distribution-tasks/:id/approve", ContentPublish, ActionEntitlement, bypass),
		rp("POST", "/v1/admin/distribution-tasks/:id/reject", ContentPublish, ActionEntitlement, bypass),
		rp("GET", "/v1/admin/feature-flags", "", ActionRead),
		rp("PUT", "/v1/admin/feature-flags", "", ActionWrite),
		rp("GET", "/v1/admin/feature-flags/history", "", ActionRead),
		rp("POST", "/v1/admin/feature-flags/kill", "", ActionWrite),
		rp("POST", "/v1/admin/feature-flags/:id/rollback", "", ActionWrite),
		rp("GET", "/v1/knowledge/entries", "", ActionRead),
		rp("GET", "/v1/admin/knowledge/entries", "", ActionRead),
		rp("POST", "/v1/admin/knowledge/entries", "", ActionWrite),
		rp("POST", "/v1/admin/knowledge/entries/:id/archive", "", ActionWrite),
		rp("POST", "/v1/admin/knowledge/entries/:id/publish", "", ActionWrite),
		rp("POST", "/v1/admin/knowledge/entries/:id/review", "", ActionWrite),
		rp("GET", "/v1/admin/merchants", "", ActionRead),
		rp("POST", "/v1/admin/merchants", "", ActionWrite),
		rp("GET", "/v1/admin/merchants/:id", "", ActionRead),
		rp("PATCH", "/v1/admin/merchants/:id", "", ActionWrite),
		rp("POST", "/v1/admin/merchants/:id/bind-agent", "", ActionWrite),
		rp("POST", "/v1/admin/merchants/:id/transfer-city", "", ActionWrite),
		rp("GET", "/v1/admin/moderation-cases", "", ActionRead),
		rp("POST", "/v1/admin/moderation-cases/:id/appeals/decide", "", ActionWrite),
		rp("POST", "/v1/admin/moderation-cases/:id/resolve", "", ActionWrite),
		rp("GET", "/v1/admin/operating-templates", "", ActionRead),
		rp("POST", "/v1/admin/operating-templates", "", ActionWrite),
		rp("POST", "/v1/admin/operating-templates/:id/archive", "", ActionWrite),
		rp("POST", "/v1/admin/operating-templates/:id/publish", "", ActionWrite),
		rp("GET", "/v1/admin/outbox-tasks", "", ActionRead),
		rp("DELETE", "/v1/admin/pilot-whitelist", "", ActionWrite),
		rp("GET", "/v1/admin/pilot-whitelist", "", ActionRead),
		rp("POST", "/v1/admin/pilot-whitelist", "", ActionWrite),
		rp("GET", "/v1/admin/reconcile-cases", "", ActionRead),
		rp("POST", "/v1/admin/reconcile-cases/:id/resolve", "", ActionWrite),
		rp("GET", "/v1/admin/role-grants", "", ActionRead),
		rp("POST", "/v1/admin/role-grants", "", ActionWrite),
		rp("POST", "/v1/admin/role-grants/:id/revoke", "", ActionWrite),
		rp("GET", "/v1/admin/tariffs", BillingSaaSFee, ActionQuery, bypass),
		rp("POST", "/v1/admin/tariffs", BillingSaaSFee, ActionWrite),
		rp("GET", "/v1/admin/users", "", ActionRead),
		rp("POST", "/v1/admin/users/:id/freeze", "", ActionWrite),
		rp("POST", "/v1/admin/users/:id/grant", "", ActionWrite),
		rp("POST", "/v1/admin/users/:id/unfreeze", "", ActionWrite),

		// ---------- 城市运营/代理 /v1/agent（整体受 city_agent.enabled） ----------
		rp("GET", "/v1/agent/channel-accounts", CityAgentEnabled, ActionRead, extra(CityOfficialAccountEnable)),
		rp("POST", "/v1/agent/channel-accounts", CityAgentEnabled, ActionWrite, extra(CityOfficialAccountEnable)),
		rp("GET", "/v1/agent/cities", CityAgentEnabled, ActionRead),
		rp("GET", "/v1/agent/content-pool", CityAgentEnabled, ActionRead),
		rp("GET", "/v1/agent/dashboard", CityAgentEnabled, ActionRead),
		rp("POST", "/v1/agent/distribution-tasks", CityAgentEnabled, ActionWrite, extra(ContentPublish)),
		rp("GET", "/v1/agent/inspections", CityAgentEnabled, ActionRead),
		rp("POST", "/v1/agent/inspections", CityAgentEnabled, ActionWrite),
		rp("GET", "/v1/agent/leads", CityAgentEnabled, ActionRead),
		rp("POST", "/v1/agent/leads", CityAgentEnabled, ActionWrite),
		rp("GET", "/v1/agent/leads/:id", CityAgentEnabled, ActionRead),
		rp("PATCH", "/v1/agent/leads/:id", CityAgentEnabled, ActionWrite),
		rp("POST", "/v1/agent/leads/:id/convert", CityAgentEnabled, ActionWrite),
		rp("POST", "/v1/agent/leads/:id/stage", CityAgentEnabled, ActionWrite),
		rp("GET", "/v1/agent/merchants", CityAgentEnabled, ActionRead),
		rp("GET", "/v1/agent/merchants/:id", CityAgentEnabled, ActionRead),
		rp("GET", "/v1/agent/revenue", CityAgentEnabled, ActionQuery, extra(AgentRevenueEnabled)),
		rp("POST", "/v1/agent/revenue/settlement-requests", CityAgentEnabled, ActionWrite, extra(AgentRevenueEnabled)),
		rp("GET", "/v1/agent/service-tickets", CityAgentEnabled, ActionRead),
		rp("POST", "/v1/agent/service-tickets", CityAgentEnabled, ActionWrite),
		rp("PATCH", "/v1/agent/service-tickets/:id", CityAgentEnabled, ActionWrite),
		rp("GET", "/v1/agent/templates", CityAgentEnabled, ActionRead),
		rp("GET", "/v1/agent/training-tasks", CityAgentEnabled, ActionRead),
		rp("POST", "/v1/agent/training-tasks", CityAgentEnabled, ActionWrite),
		rp("PATCH", "/v1/agent/training-tasks/:id", CityAgentEnabled, ActionWrite),

		// ---------- AI ----------
		rp("GET", "/v1/ai/advice", "", ActionQuery, anyOf(aiAnyKeys...)),
		rp("POST", "/v1/ai/advice", "", ActionWrite, dynamic(DynamicAIAdvice)),
		rp("GET", "/v1/ai/advice/:id", "", ActionRead, anyOf(aiAnyKeys...)),
		rp("POST", "/v1/ai/advice/:id/approve", "", ActionWrite, anyOf(aiAnyKeys...)),
		rp("POST", "/v1/ai/advice/:id/feedback", "", ActionWrite, anyOf(aiAnyKeys...)),
		rp("POST", "/v1/ai/advice/:id/reject", "", ActionWrite, anyOf(aiAnyKeys...)),
		rp("GET", "/v1/ai/status", "", ActionRead),

		// ---------- 认证与用户 ----------
		rp("POST", "/v1/auth/bind", "", ActionWrite),
		rp("GET", "/v1/auth/identities", "", ActionRead),
		rp("DELETE", "/v1/auth/identities/:id", "", ActionWrite),
		rp("POST", "/v1/auth/login", "", ActionWrite, dynamic(DynamicLoginProvider)),
		rp("POST", "/v1/auth/logout", "", ActionWrite),
		rp("GET", "/v1/auth/me", "", ActionRead),

		// ---------- 顾客交易 ----------
		rp("GET", "/v1/bookings", TradePayment, ActionQuery, bypass),
		rp("POST", "/v1/bookings", TradePayment, ActionWrite, func(p *RoutePolicy) {
			p.ExtraKeys = []string{TradeBooking}
			p.TrialNoPaymentException = true
		}),
		rp("GET", "/v1/bookings/:id", TradePayment, ActionQuery, bypass),
		rp("POST", "/v1/bookings/:id/acknowledge-change", TradePayment, ActionEntitlement, bypass),
		rp("POST", "/v1/bookings/:id/cancel", TradePayment, ActionCancel, bypass),
		rp("POST", "/v1/bookings/:id/redeem", TradePayment, ActionRedeem, bypass),
		rp("POST", "/v1/bookings/:id/redeem-token", TradePayment, ActionEntitlement, bypass),
		rp("POST", "/v1/bookings/:id/refund", TradePayment, ActionRefund, bypass),
		rp("POST", "/v1/bookings/:id/review", ReviewEnabled, ActionWrite),

		// ---------- 渠道账号 ----------
		rp("GET", "/v1/channel-accounts", ChannelExternal, ActionQuery, bypass),
		rp("POST", "/v1/channel-accounts", ChannelExternal, ActionWrite),
		rp("PATCH", "/v1/channel-accounts/:id", ChannelExternal, ActionWrite, bypass),
		rp("POST", "/v1/channel-accounts/:id/revoke", ChannelExternal, ActionEntitlement, bypass),
		rp("GET", "/v1/channels", "", ActionRead),
		rp("GET", "/v1/cities", "", ActionRead),

		// ---------- 内容 ----------
		rp("GET", "/v1/content", ContentCreation, ActionRead, bypass),
		rp("POST", "/v1/content", ContentCreation, ActionWrite),
		rp("GET", "/v1/content-licenses", ContentCreation, ActionQuery, bypass),
		rp("POST", "/v1/content-licenses/:id/revoke", ContentCreation, ActionEntitlement, bypass),
		rp("GET", "/v1/content-pool", ContentCreation, ActionQuery, bypass),
		rp("PATCH", "/v1/content/:id", ContentCreation, ActionWrite),
		rp("POST", "/v1/content/:id/license", ContentCreation, ActionEntitlement, bypass),
		rp("DELETE", "/v1/content/:id/reactions", ContentCreation, ActionEntitlement, bypass),
		rp("POST", "/v1/content/:id/reactions", ContentCreation, ActionEntitlement, bypass),

		// ---------- 分发任务 ----------
		rp("GET", "/v1/distribution-tasks", ContentPublish, ActionQuery, bypass),
		rp("POST", "/v1/distribution-tasks", ContentPublish, ActionWrite),
		rp("GET", "/v1/distribution-tasks/:id", ContentPublish, ActionQuery, bypass),
		rp("PATCH", "/v1/distribution-tasks/:id", ContentPublish, ActionWrite, bypass),
		rp("GET", "/v1/distribution-tasks/:id/attribution", ContentPublish, ActionQuery, bypass),
		rp("POST", "/v1/distribution-tasks/:id/manual-publish", ContentPublish, ActionEntitlement, bypass),
		rp("POST", "/v1/distribution-tasks/:id/submit", ContentPublish, ActionWrite),
		rp("POST", "/v1/distribution-tasks/:id/withdraw", ContentPublish, ActionEntitlement, bypass),

		// ---------- 共创 ----------
		rp("GET", "/v1/ideas", CoCreationEnabled, ActionRead, bypass),
		rp("POST", "/v1/ideas", CoCreationEnabled, ActionWrite),
		rp("GET", "/v1/ideas/:id", CoCreationEnabled, ActionRead, bypass),
		rp("POST", "/v1/ideas/:id/comments", CoCreationEnabled, ActionWrite),
		rp("DELETE", "/v1/ideas/:id/votes", CoCreationEnabled, ActionEntitlement, bypass),
		rp("POST", "/v1/ideas/:id/votes", CoCreationEnabled, ActionWrite),

		// ---------- 商户工作台 /v1/merchant ----------
		rp("GET", "/v1/merchant/bills", BillingSaaSFee, ActionQuery, bypass),
		rp("GET", "/v1/merchant/channel-accounts", ChannelExternal, ActionQuery, bypass),
		rp("POST", "/v1/merchant/channel-accounts", ChannelExternal, ActionWrite),
		rp("POST", "/v1/merchant/content-posts/:id/reviews/:reviewId/reply", "", ActionWrite),
		rp("GET", "/v1/merchant/contents", ContentCreation, ActionRead, bypass),
		rp("POST", "/v1/merchant/contents", ContentCreation, ActionWrite),
		rp("DELETE", "/v1/merchant/contents/:id", ContentCreation, ActionWrite),
		rp("PATCH", "/v1/merchant/contents/:id", ContentCreation, ActionWrite),
		rp("GET", "/v1/merchant/dashboard", "", ActionRead),
		rp("GET", "/v1/merchant/dishes", "", ActionRead),
		rp("POST", "/v1/merchant/dishes", "", ActionWrite),
		rp("PATCH", "/v1/merchant/dishes/:id", "", ActionWrite),
		rp("GET", "/v1/merchant/ideas", CoCreationEnabled, ActionRead, bypass),
		rp("POST", "/v1/merchant/ideas/:id/accept", CoCreationEnabled, ActionEntitlement, bypass),
		rp("POST", "/v1/merchant/ideas/:id/launch", CoCreationEnabled, ActionEntitlement, bypass),
		rp("POST", "/v1/merchant/ideas/:id/reject", CoCreationEnabled, ActionEntitlement, bypass),
		rp("POST", "/v1/merchant/ideas/:id/reply", CoCreationEnabled, ActionEntitlement, bypass),
		rp("POST", "/v1/merchant/ideas/:id/trial", CoCreationEnabled, ActionEntitlement, bypass),
		rp("POST", "/v1/merchant/media/upload-url", ContentCreation, ActionWrite),
		rp("POST", "/v1/merchant/media/:id/complete", ContentCreation, ActionWrite),
		rp("GET", "/v1/merchant/orders", TradePayment, ActionQuery, bypass),
		rp("POST", "/v1/merchant/orders/:id/confirm", TradePayment, ActionEntitlement, bypass),
		rp("GET", "/v1/merchant/profile", "", ActionRead),
		rp("PATCH", "/v1/merchant/profile", "", ActionWrite),
		rp("POST", "/v1/merchant/redemptions", TradePayment, ActionRedeem, bypass),
		rp("GET", "/v1/merchant/redemptions/lookup", TradePayment, ActionRedeem, bypass),
		rp("GET", "/v1/merchant/reviews", ReviewEnabled, ActionRead, bypass),
		rp("POST", "/v1/merchant/reviews/:id/reply", ReviewEnabled, ActionEntitlement, bypass),
		rp("POST", "/v1/merchant/reviews/:id/report", ReviewEnabled, ActionEntitlement, bypass),
		rp("PATCH", "/v1/merchant/session-menu-items/:id", TradeBooking, ActionWrite, bypass),
		rp("GET", "/v1/merchant/sessions", TradeBooking, ActionRead, bypass),
		rp("POST", "/v1/merchant/sessions", TradeBooking, ActionWrite),
		rp("POST", "/v1/merchant/sessions/copy", TradeBooking, ActionWrite),
		rp("GET", "/v1/merchant/sessions/:id", TradeBooking, ActionRead, bypass),
		rp("PATCH", "/v1/merchant/sessions/:id", TradeBooking, ActionWrite, bypass),
		rp("POST", "/v1/merchant/sessions/:id/cancel", TradeBooking, ActionCancel, bypass),
		rp("PATCH", "/v1/merchant/sessions/:id/location", TradeBooking, ActionWrite, bypass),
		rp("GET", "/v1/merchant/sessions/:id/prep-summary", TradeBooking, ActionQuery, bypass),
		rp("POST", "/v1/merchant/sessions/:id/publish", TradeBooking, ActionWrite),
		rp("POST", "/v1/merchant/share-cards", "", ActionWrite),
		rp("POST", "/v1/share-cards", "", ActionWrite),
		rp("GET", "/v1/merchant/staff", "", ActionRead),
		rp("POST", "/v1/merchant/staff", "", ActionWrite),
		rp("DELETE", "/v1/merchant/staff/:id", "", ActionWrite),
		rp("PATCH", "/v1/merchant/staff/:id", "", ActionWrite),
		rp("GET", "/v1/merchant/time-slots", TradeBooking, ActionRead, bypass),
		rp("PATCH", "/v1/merchant/time-slots", TradeBooking, ActionWrite, bypass),

		// ---------- 公开商户浏览 ----------
		rp("GET", "/v1/merchants/:id", TradeBooking, ActionRead, bypass),
		rp("GET", "/v1/merchants/:id/contents", "", ActionRead),
		rp("DELETE", "/v1/merchants/:id/follow", "", ActionWrite),
		rp("POST", "/v1/merchants/:id/follow", "", ActionWrite),
		rp("GET", "/v1/merchants/:id/sessions", TradeBooking, ActionRead, bypass),
		rp("GET", "/v1/merchants/:id/sessions/:sid", TradeBooking, ActionRead, bypass),
		rp("GET", "/v1/merchants/:id/today", TradeBooking, ActionRead, bypass),

		// ---------- 审核/举报 ----------
		rp("POST", "/v1/moderation/cases/:id/appeal", "", ActionWrite),
		rp("GET", "/v1/moderation/mine", "", ActionRead),
		rp("POST", "/v1/moderation/reports", "", ActionWrite),

		// ---------- 支付/退款 ----------
		rp("POST", "/v1/payments/callback/:provider", TradePayment, ActionEntitlement, bypass),
		rp("GET", "/v1/payments/:id", TradePayment, ActionQuery, bypass),
		rp("POST", "/v1/payments/:id/mock-confirm", TradePayment, ActionWrite),
		rp("POST", "/v1/refunds/callback/:provider", TradePayment, ActionEntitlement, bypass),

		// ---------- 评价互动/分享/关注 ----------
		rp("POST", "/v1/reviews/:id/reactions", ReviewEnabled, ActionEntitlement, bypass),
		rp("POST", "/v1/share-cards/:token/resolve", "", ActionRead),
		rp("POST", "/v1/share-events", "", ActionWrite),
		rp("GET", "/v1/users/me/follows", "", ActionRead),
	}
	return ps
}()

var policyIndex = func() map[string]RoutePolicy {
	m := make(map[string]RoutePolicy, len(routePolicies))
	for _, p := range routePolicies {
		m[p.Method+" "+p.Path] = p
	}
	return m
}()

// Init 在包初始化时校验策略表无重复键且开关键均合法。
func init() {
	seen := make(map[string]struct{}, len(routePolicies))
	for _, p := range routePolicies {
		k := p.Method + " " + p.Path
		if _, dup := seen[k]; dup {
			panic("featureflag: 重复的路由策略 " + k)
		}
		seen[k] = struct{}{}
		validatePolicyKeys(p)
	}
}

func validatePolicyKeys(p RoutePolicy) {
	if p.Key != "" && !IsKnown(p.Key) {
		panic("featureflag: 路由策略使用未知开关键 " + p.Key + " @ " + p.Method + " " + p.Path)
	}
	for _, k := range p.ExtraKeys {
		if !IsKnown(k) {
			panic("featureflag: 路由策略使用未知开关键 " + k + " @ " + p.Method + " " + p.Path)
		}
	}
	for _, k := range p.AnyOfKeys {
		if !IsKnown(k) {
			panic("featureflag: 路由策略使用未知开关键 " + k + " @ " + p.Method + " " + p.Path)
		}
	}
}

// PolicyFor 返回路由的 FeatureGuard 策略；未配置返回 DefaultPolicy。
func PolicyFor(method, path string) (RoutePolicy, bool) {
	if p, ok := policyIndex[method+" "+path]; ok {
		return p, true
	}
	return DefaultPolicy(method, path), false
}

// DefaultPolicy 根据 HTTP 方法返回无开关限制的默认策略（读/写动作分类）。
func DefaultPolicy(method, path string) RoutePolicy {
	action := ActionRead
	switch method {
	case "POST", "PUT", "PATCH", "DELETE":
		action = ActionWrite
	}
	return RoutePolicy{Method: method, Path: path, Action: action}
}

// Policies 返回全部已配置路由策略的副本（按 method+path 字典序由调用方决定）。
func Policies() []RoutePolicy {
	out := make([]RoutePolicy, len(routePolicies))
	copy(out, routePolicies)
	return out
}
