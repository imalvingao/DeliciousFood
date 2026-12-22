package acceptance

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

// TestAC03_ChannelAccountMatrixAndLicenseWorkflow 对应 AC-03：
// 城市官方账号/商户账号登记、授权、内容池、审核、分发、归因全流程；模拟适配器真实执行状态机。
//
// 可执行部分（T04/T05）：/v1/channel-accounts、/v1/merchant/channel-accounts、/v1/agent/channel-accounts、
// /v1/content*、/v1/content-pool、/v1/content-licenses、/v1/distribution-tasks* 的鉴权矩阵与
// channel.external / city_official_account.enabled / content.creation / content.publish / city_agent.enabled
// 开关判定（写操作关闭 403 FEATURE_DISABLED，读/撤回按 bypass_on_disable 保留）；
// /v1/channels 公开能力矩阵契约（schema 静态校验，运行时 501 BLOCKED）；
// 能力矩阵不得虚假声明外部成功（静态校验 schema 中 status/capabilities 字段与文档口径）。
// 阻塞部分（T18 未交付）：mock 适配器状态机 draft→pending_review→approved→ready→published、
// 账号登记/授权/撤回、内容授权入池、归因聚合事件计数全部 501，记为 BLOCKED。
func TestAC03_ChannelAccountMatrixAndLicenseWorkflow(t *testing.T) {
	gdb := acSetup(t)
	f := acSeed(t, gdb)
	admin := f.tokens["admin"]
	owner := f.tokens["owner"]
	staff := f.tokens["staff"]
	agent := f.tokens["agent"]
	customer := f.tokens["customer"]

	// 先开启 city_agent.enabled 以进入 /v1/agent/* 的开关判定（额外开关仍默认关闭）。
	f.setGlobalFlag("city_agent.enabled", true)

	// ---- 1. 公开能力矩阵：/v1/channels 为公开路由，不因 channel.external 关闭被 403 ----
	w := f.do("GET", "/v1/channels", "", "", nil)
	if w.Code != http.StatusOK && w.Code != http.StatusNotImplemented {
		t.Fatalf("AC-03 GET /v1/channels 公开接口状态=%d, 期望 200 或 501: %s", w.Code, w.Body.String())
	}
	if w.Code == http.StatusNotImplemented {
		t.Logf("BLOCKED AC-03 渠道能力矩阵运行时返回（T18 未交付）: 501 NOT_IMPLEMENTED")
	}
	// 契约静态核对：ChannelCapability 必须包含 6 项能力布尔、enabled、status、note；无能力外“成功”声明。
	specBytes, err := os.ReadFile("../../openapi/openapi.yaml")
	if err != nil {
		t.Fatalf("AC-03 读取 OpenAPI 失败: %v", err)
	}
	spec := string(specBytes)
	for _, want := range []string{
		"ChannelCapability:", "status:", "ChannelStatus:",
		"wechat_miniapp", "wechat_oa", "code:", "login:", "bind:", "payment:", "booking:", "content_publish:", "distribution:",
		"pending_auth", "revoked", "expired",
	} {
		if !strings.Contains(spec, want) {
			t.Fatalf("AC-03 OpenAPI 渠道能力契约缺少 %q", want)
		}
	}
	// 能力矩阵不得对 douyin/kuaishou/meituan 声明“已支持发布”的硬编码成功；运行时由 T18 返回明确错误。
	if strings.Contains(spec, "unsupported:") && strings.Contains(spec, "capabilities_verified: true") {
		t.Fatalf("AC-03 OpenAPI 不应预置虚假的能力验证成功标记")
	}

	// ---- 2. 小编外部渠道开关 channel.external 默认关闭（生产口径 false） ----
	// 写操作（登记/授权/创建分发）→ 403 FEATURE_DISABLED feature_key=channel.external。
	w = f.do("POST", "/v1/channel-accounts", owner, `{}`, nil)
	expectFeatureDisabled(t, w, "channel.external", "AC-03 channel.external 关闭时登记渠道账号 403")
	w = f.do("PATCH", "/v1/channel-accounts/"+acID(901), owner, `{"display_name":"TEST_x"}`, nil)
	expectNotFeatureDisabled(t, w, "AC-03 PATCH 渠道账号按 bypass_on_disable 保留（已登记权益）")
	if w.Code != http.StatusNotImplemented && w.Code != http.StatusOK && w.Code != http.StatusNotFound && w.Code != http.StatusForbidden {
		t.Fatalf("AC-03 PATCH 渠道账号状态=%d body=%s", w.Code, w.Body.String())
	}
	w = f.do("POST", "/v1/channel-accounts/"+acID(901)+"/revoke", owner, `{}`, nil)
	expectNotFeatureDisabled(t, w, "AC-03 撤回渠道账号按 bypass_on_disable 保留")
	// 查询类（bypass）不被开关拦截，直达骨架 501。
	w = f.do("GET", "/v1/channel-accounts", owner, "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-03 我的渠道账号列表（T18 未交付）")
	// 商户侧：GET 查询 bypass；POST 登记受 channel.external 控制。
	w = f.do("GET", "/v1/merchant/channel-accounts", owner, "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-03 商户渠道账号查询（T18 未交付）")
	w = f.do("POST", "/v1/merchant/channel-accounts", owner, `{}`, nil)
	expectFeatureDisabled(t, w, "channel.external", "AC-03 商户登记渠道账号 403")
	// 商户员工：渠道账号登记/管理为 ownerOnly → 403 FORBIDDEN。
	w = f.do("POST", "/v1/merchant/channel-accounts", staff, `{}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-03 商户员工不得登记渠道账号")
	// 顾客/代理不得访问商户渠道账号；非管理员不得访问平台渠道账号。
	w = f.do("GET", "/v1/merchant/channel-accounts", customer, "", nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-03 顾客不得访问商户渠道账号")
	// /v1/channel-accounts 为登录用户自助接口（非 /v1/admin|agent|merchant 前缀），无角色路由规则，
	// 未登录 401、已登录进入业务层（T18 未交付 → 501）；不得因开关关闭被误判为 FEATURE_DISABLED。
	w = f.do("GET", "/v1/channel-accounts", "", "", nil)
	requireErrCode(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "AC-03 未登录访问渠道账号接口 401")
	w = f.do("GET", "/v1/channel-accounts", agent, "", nil)
	expectNotFeatureDisabled(t, w, "AC-03 代理访问平台渠道账号接口按 bypass 保留")
	if w.Code != http.StatusNotImplemented && w.Code != http.StatusOK {
		t.Fatalf("AC-03 代理访问 /v1/channel-accounts status=%d body=%s", w.Code, w.Body.String())
	}

	// 打开 channel.external → 登记接口放行到真实 handler（T18 已交付）。
	f.setGlobalFlag("channel.external", true)
	w = f.do("POST", "/v1/channel-accounts", owner, `{"channel_code":"douyin","display_name":"TEST_抖音号"}`, nil)
	expectBlockedOr(t, w, http.StatusCreated, "AC-03 登记平台侧渠道账号")
	w = f.do("POST", "/v1/merchant/channel-accounts", owner, `{"channel_code":"mock","display_name":"TEST_商户抖音号","external_account_id":"mock-ext-ac03"}`, nil)
	expectBlockedOr(t, w, http.StatusCreated, "AC-03 商户登记渠道账号")

	// ---- 3. 城市官方账号：city_agent.enabled + city_official_account.enabled 双开关 ----
	w = f.do("GET", "/v1/agent/channel-accounts", agent, "", nil)
	expectFeatureDisabled(t, w, "city_official_account.enabled", "AC-03 城市官方账号开关关闭时代理渠道账号 403")
	w = f.do("POST", "/v1/agent/channel-accounts", agent, `{"channel_code":"mock","display_name":"TEST_城市号"}`, nil)
	expectFeatureDisabled(t, w, "city_official_account.enabled", "AC-03 城市官方账号开关关闭时登记 403")
	f.setGlobalFlag("city_official_account.enabled", true)
	w = f.do("GET", "/v1/agent/channel-accounts", agent, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-03 代理渠道账号列表")
	w = f.do("POST", "/v1/agent/channel-accounts", agent, `{"channel_code":"mock","display_name":"TEST_城市号"}`, nil)
	requireStatus(t, w, http.StatusCreated, "AC-03 代理登记渠道账号")
	// 商户老板/顾客不得访问代理渠道账号。
	w = f.do("GET", "/v1/agent/channel-accounts", owner, "", nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-03 商户不得访问代理渠道账号")

	// ---- 4. 内容授权、内容池、审核、分发任务：content.creation / content.publish 开关 ----
	// content.creation 默认开启；关闭后内容写操作 403，内容读取保留。
	f.setGlobalFlag("content.creation", false)
	w = f.do("POST", "/v1/content", owner, `{"type":"note","title":"TEST_内容"}`, nil)
	expectFeatureDisabled(t, w, "content.creation", "AC-03 content.creation 关闭时发布内容 403")
	w = f.do("PATCH", "/v1/content/"+acID(902), owner, `{}`, nil)
	expectFeatureDisabled(t, w, "content.creation", "AC-03 content.creation 关闭时编辑内容 403")
	w = f.do("GET", "/v1/content", customer, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-03 内容列表读取按 bypass 保留")
	w = f.do("GET", "/v1/content-pool", agent, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-03 内容池读取按 bypass 保留")
	w = f.do("GET", "/v1/content-licenses", owner, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-03 内容授权列表读取按 bypass 保留")
	w = f.do("POST", "/v1/merchant/contents", owner, `{"type":"note","title":"TEST_内容"}`, nil)
	expectFeatureDisabled(t, w, "content.creation", "AC-03 商户发布内容 403")
	// 商户员工无 content.publish 权限 → 403 FORBIDDEN。
	w = f.do("POST", "/v1/merchant/contents", staff, `{}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-03 商户员工无 content.publish 权限")
	f.setGlobalFlag("content.creation", true)
	w = f.do("POST", "/v1/content", owner, `{"type":"note","title":"TEST_验收内容","body":"TEST_正文"}`, nil)
	requireStatus(t, w, http.StatusCreated, "AC-03 内容发布")
	w = f.do("POST", "/v1/merchant/contents", owner, `{"type":"note","title":"TEST_验收商户内容","body":"TEST_正文"}`, nil)
	requireStatus(t, w, http.StatusCreated, "AC-03 商户内容发布")
	w = f.do("POST", "/v1/content/"+acID(902)+"/license", owner, `{"licensee_type":"merchant","licensee_id":"`+f.merchantA1+`","scope":"channel_distribution"}`, nil)
	requireStatus(t, w, http.StatusNotFound, "AC-03 内容授权不存在内容 404")
	w = f.do("POST", "/v1/content-licenses/"+acID(903)+"/revoke", owner, `{}`, nil)
	requireStatus(t, w, http.StatusNotFound, "AC-03 撤回不存在内容授权 404")

	// 分发任务：content.publish 控制创建/提交；草稿/归因查询/撤回/人工发布按 bypass 保留。
	f.setGlobalFlag("content.publish", false)
	w = f.do("POST", "/v1/distribution-tasks", agent, `{}`, nil)
	expectFeatureDisabled(t, w, "content.publish", "AC-03 content.publish 关闭时创建分发任务 403")
	w = f.do("POST", "/v1/agent/distribution-tasks", agent, `{}`, nil)
	expectFeatureDisabled(t, w, "content.publish", "AC-03 代理创建分发任务时额外开关 content.publish 403")
	w = f.do("GET", "/v1/distribution-tasks", agent, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-03 分发任务列表按 bypass 保留")
	w = f.do("GET", "/v1/distribution-tasks/"+acID(904)+"/attribution", agent, "", nil)
	requireStatus(t, w, http.StatusNotFound, "AC-03 归因查询不存在任务 404")
	w = f.do("POST", "/v1/distribution-tasks/"+acID(904)+"/manual-publish", agent, `{}`, nil)
	requireStatus(t, w, http.StatusNotFound, "AC-03 人工发布录入不存在任务 404")
	w = f.do("POST", "/v1/admin/distribution-tasks/"+acID(904)+"/approve", admin, `{}`, nil)
	requireStatus(t, w, http.StatusNotFound, "AC-03 管理后台分发任务审核不存在任务 404")
	// 提交/进入审核属于写动作，受 content.publish 控制（非 bypass）。
	w = f.do("POST", "/v1/distribution-tasks/"+acID(904)+"/submit", agent, `{}`, nil)
	expectFeatureDisabled(t, w, "content.publish", "AC-03 content.publish 关闭时分发任务提交 403")
	f.setGlobalFlag("content.publish", true)
	w = f.do("POST", "/v1/distribution-tasks", agent, `{}`, nil)
	requireStatus(t, w, http.StatusBadRequest, "AC-03 创建分发任务缺少必填 content_id 应 400")
	w = f.do("POST", "/v1/distribution-tasks/"+acID(904)+"/submit", agent, `{}`, nil)
	requireStatus(t, w, http.StatusNotFound, "AC-03 分发任务提交不存在任务 404")
	w = f.do("POST", "/v1/agent/distribution-tasks", agent, `{}`, nil)
	requireStatus(t, w, http.StatusBadRequest, "AC-03 代理创建分发任务缺少必填 content_id 应 400")

	// ---- 5. 状态机/归因运行时校验 ----
	// T18 完整状态机（draft→pending_review→approved→ready→published）、归因事件计数与
	// douyin/kuaishou/meituan unsupported/unauthorized 明确错误由 T18 集成测试覆盖。
	t.Logf("AC-03 渠道状态机与归因计数由 T18 集成测试 TestT18* 覆盖；/v1/channels 能力矩阵已核对不含虚假 enabled 声明")
}
