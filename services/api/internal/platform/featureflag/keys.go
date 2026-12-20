// Package featureflag 定义功能开关的规范键名。
//
// T01 只固化键名常量与校验辅助；开关的存储、平台→城市→商户合并、审计/回滚/紧急关闭、
// FeatureGuard 中间件由后续任务（T05）实现。
package featureflag

import "sort"

// 首期已确认的功能开关键名（规范键，禁止自造别名）。
const (
	TradePayment              = "trade.payment"
	TradeBooking              = "trade.booking"
	ContentPublish            = "content.publish"
	ContentCreation           = "content.creation"
	CoCreationEnabled         = "co_creation.enabled"
	ChannelExternal           = "channel.external"
	CityAgentEnabled          = "city_agent.enabled"
	CityOfficialAccountEnable = "city_official_account.enabled"
	BillingSaaSFee            = "billing.saas_fee"
	AgentRevenueEnabled       = "agent_revenue.enabled"
	AIMaterial                = "ai.material"
	AIBusiness                = "ai.business"
	AICity                    = "ai.city"
	PilotWhitelistOnly        = "pilot.whitelist_only"
	ReviewEnabled             = "review.enabled"
	ModerationAutoApprove     = "moderation.auto_approve"
	BookingTrialNoPayment     = "booking.trial_no_payment"
)

// KnownKeys 返回全部规范开关键（按字典序）。
func KnownKeys() []string {
	keys := []string{
		TradePayment,
		TradeBooking,
		ContentPublish,
		ContentCreation,
		CoCreationEnabled,
		ChannelExternal,
		CityAgentEnabled,
		CityOfficialAccountEnable,
		BillingSaaSFee,
		AgentRevenueEnabled,
		AIMaterial,
		AIBusiness,
		AICity,
		PilotWhitelistOnly,
		ReviewEnabled,
		ModerationAutoApprove,
		BookingTrialNoPayment,
	}
	sort.Strings(keys)
	return keys
}

var knownSet = func() map[string]struct{} {
	m := make(map[string]struct{})
	for _, k := range KnownKeys() {
		m[k] = struct{}{}
	}
	return m
}()

// IsKnown 判断 key 是否为规范开关键。
func IsKnown(key string) bool {
	_, ok := knownSet[key]
	return ok
}
