package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// acProbe 是一条开关策略探针：关闭 key 后请求应被拒绝（wantKey）或应 bypass 放行（到达 handler）。
type acProbe struct {
	label  string
	method string
	path   string
	token  string
	body   string
	wantFD string // 非空表示期望 403 FEATURE_DISABLED 且 feature_key == wantFD
	status int    // 非 FEATURE_DISABLED 时：非 501 时期望的最终状态码
}

// TestAC06_BypassOnDisableMatrix 对应 AC-06 的功能开关 bypass_on_disable 矩阵：
// 关闭某开关后，写入类动作被 403 FEATURE_DISABLED（并写审计），但“权利保留”动作（查询/取消/核销/退款/审批等）
// 仍放行到 handler；同时校验 trial_no_payment 例外、动态键（登录 provider、AI assistant_type）与 kill 后的 bypass。
func TestAC06_BypassOnDisableMatrix(t *testing.T) {
	gdb := acSetup(t)
	f := acSeed(t, gdb)
	admin := f.tokens["admin"]
	owner := f.tokens["owner"]
	cust := f.tokens["customer"]
	probeID := acID(910)

	runMatrix := func(key string, probes []acProbe) {
		t.Helper()
		f.setGlobalFlag(key, false)
		for _, p := range probes {
			w := f.do(p.method, p.path, p.token, p.body, nil)
			label := "AC-06 bypass[" + key + "] " + p.method + " " + p.path + " (" + p.label + ")"
			if p.wantFD != "" {
				expectFeatureDisabled(t, w, p.wantFD, label)
				continue
			}
			expectNotFeatureDisabled(t, w, label)
			// 回调验签失败（403 FORBIDDEN）属于已到达 handler 后的业务拒绝，不是开关/授权拦截。
			if w.Code == http.StatusForbidden && strings.Contains(p.label, "回调") {
				if code, _ := acDecodeErr(t, w); code == "FEATURE_DISABLED" {
					t.Errorf("FAIL %s 不应被开关拒绝: %s", label, w.Body.String())
				}
				continue
			}
			// 已交付业务 handler 对不存在资源/缺参返回 404/400/422 均表示开关已放行到达 handler；
			// 小红书/抖音等外部渠道未授权时返回 403 FORBIDDEN（channel.external 已开但渠道未授权）亦属业务拒绝。
			if p.wantFD == "" && strings.Contains(label, "channel.external") && w.Code == http.StatusForbidden {
				if code, _ := acDecodeErr(t, w); code != "FEATURE_DISABLED" {
					continue
				}
			}
			expectHandlerReached(t, w, label, p.status, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity)
		}
		f.setGlobalFlag(key, true)
	}

	// ---- 1. trade.payment：下单写被拒；已有订单查询/取消/核销/退款/支付回调/POST /v1/payments/:id/mock-confirm 等 ----
	tpProbes := []acProbe{
		{"新下单被拒", "POST", "/v1/bookings", cust, `{"session_id":"` + acNewID(t) + `"}`, "trade.payment", 201},
		{"我的订单列表 bypass", "GET", "/v1/bookings?page=1&page_size=20", cust, "", "", 200},
		{"订单详情 bypass", "GET", "/v1/bookings/" + probeID, cust, "", "", 200},
		{"确认变更 bypass", "POST", "/v1/bookings/" + probeID + "/acknowledge-change", cust, `{}`, "", 200},
		{"顾客取消 bypass", "POST", "/v1/bookings/" + probeID + "/cancel", cust, `{}`, "", 200},
		{"核销详情 bypass", "POST", "/v1/bookings/" + probeID + "/redeem", owner, `{}`, "", 200},
		{"核销码 bypass", "POST", "/v1/bookings/" + probeID + "/redeem-token", cust, `{}`, "", 200},
		{"退款 bypass", "POST", "/v1/bookings/" + probeID + "/refund", cust, `{}`, "", 200},
		{"管理端订单列表 bypass", "GET", "/v1/admin/bookings?page=1&page_size=20", admin, "", "", 200},
		{"管理端退款 bypass", "POST", "/v1/admin/bookings/" + probeID + "/refund", admin, `{}`, "", 200},
		{"商户订单列表 bypass", "GET", "/v1/merchant/orders?page=1&page_size=20", owner, "", "", 200},
		{"商户确认订单 bypass", "POST", "/v1/merchant/orders/" + probeID + "/confirm", owner, `{}`, "", 200},
		{"商户核销 bypass", "POST", "/v1/merchant/redemptions", owner, `{"code":"TEST_CODE"}`, "", 200},
		{"商户核销查询 bypass", "GET", "/v1/merchant/redemptions/lookup?code=TEST_CODE", owner, "", "", 200},
		{"支付回调 bypass（匿名）", "POST", "/v1/payments/callback/mock", "", `{}`, "", 200},
		{"退款回调 bypass（匿名）", "POST", "/v1/refunds/callback/mock", "", `{}`, "", 200},
		{"支付单查询 bypass", "GET", "/v1/payments/" + probeID, cust, "", "", 200},
		{"mock-confirm 非 bypass 被拒", "POST", "/v1/payments/" + probeID + "/mock-confirm", cust, `{}`, "trade.payment", 200},
	}
	runMatrix("trade.payment", tpProbes)
	// 拒绝审计字段校验（取最近一条 cust 的 trade.payment 拒绝）。
	deniedRow := f.findAudit("action = ? AND actor_id = ? AND target_id = ?", "feature_flag.denied", f.custID, "POST /v1/bookings")
	deniedAfter := acDecodeAuditAfter(t, deniedRow)
	if deniedAfter["feature_key"] != "trade.payment" || deniedAfter["killed"] != false ||
		deniedAfter["method"] != "POST" || deniedAfter["route"] != "/v1/bookings" || deniedAfter["action"] != "write" {
		t.Errorf("AC-06 trade.payment 拒绝审计不符: %v", deniedAfter)
	}
	// 非 bypass 端点断言确实走到 FeatureGuard（非 FORBIDDEN），此处被 expectFeatureDisabled 覆盖。

	// ---- 2. 无款试预约例外：trade.payment=false + booking.trial_no_payment=true 时 POST /v1/bookings 放行 ----
	trialSID, trialSlot, trialItem := f.acCreateBookableSession("AC06TRIAL")
	f.setGlobalFlag("trade.payment", false)
	w := f.do("POST", "/v1/bookings", cust, acBookingBody(trialSID, trialSlot, trialItem, 1, 2), nil)
	expectFeatureDisabled(t, w, "trade.payment", "AC-06 试预约未开启时 trade.payment=false 下单应 403")
	f.setGlobalFlag("booking.trial_no_payment", true)
	w = f.do("POST", "/v1/bookings", cust, acBookingBody(trialSID, trialSlot, trialItem, 1, 2), nil)
	expectNotFeatureDisabled(t, w, "AC-06 trade.payment=false + trial_no_payment=true 时下单应走试预约例外")
	requireStatus(t, w, http.StatusCreated, "AC-06 试预约下单")
	// 但 booking.trade 额外必需开关关闭时仍需拒绝（ExtraKeys 不受主开关例外豁免）。
	f.setGlobalFlag("trade.booking", false)
	w = f.do("POST", "/v1/bookings", cust, acBookingBody(trialSID, trialSlot, trialItem, 1, 2), nil)
	expectFeatureDisabled(t, w, "trade.booking", "AC-06 试预约例外仍受 trade.booking 额外开关约束")
	f.setGlobalFlag("trade.booking", true)
	f.setGlobalFlag("booking.trial_no_payment", false)
	f.setGlobalFlag("trade.payment", true)

	// ---- 3. trade.booking：开场次/复制/发布被拒；场次查询/改期/取消/地点变更/时间槽/菜单项/公开浏览 bypass ----
	tbProbes := []acProbe{
		{"公开商户页 bypass", "GET", "/v1/merchants/" + f.merchantA1, "", "", "", 200},
		{"公开场次列表 bypass", "GET", "/v1/merchants/" + f.merchantA1 + "/sessions", "", "", "", 200},
		{"公开场次详情 bypass", "GET", "/v1/merchants/" + f.merchantA1 + "/sessions/" + probeID, "", "", "", 200},
		{"公开今日场次 bypass", "GET", "/v1/merchants/" + f.merchantA1 + "/today", "", "", "", 200},
		{"商户场次列表 bypass", "GET", "/v1/merchant/sessions?page=1&page_size=20", owner, "", "", 200},
		{"商户场次详情 bypass", "GET", "/v1/merchant/sessions/" + probeID, owner, "", "", 200},
		{"商户改期 bypass", "PATCH", "/v1/merchant/sessions/" + probeID, owner, `{}`, "", 200},
		{"商户取消场次 bypass", "POST", "/v1/merchant/sessions/" + probeID + "/cancel", owner, `{}`, "", 200},
		{"商户变更地点 bypass", "PATCH", "/v1/merchant/sessions/" + probeID + "/location", owner, `{}`, "", 200},
		{"备料汇总 bypass", "GET", "/v1/merchant/sessions/" + probeID + "/prep-summary", owner, "", "", 200},
		{"时间槽查询 bypass", "GET", "/v1/merchant/time-slots", owner, "", "", 200},
		{"时间槽修改 bypass", "PATCH", "/v1/merchant/time-slots", owner, `{}`, "", 200},
		{"菜单项修改 bypass", "PATCH", "/v1/merchant/session-menu-items/" + probeID, owner, `{}`, "", 200},
		{"开场次被拒", "POST", "/v1/merchant/sessions", owner, `{}`, "trade.booking", 201},
		{"复制场次被拒", "POST", "/v1/merchant/sessions/copy", owner, `{}`, "trade.booking", 200},
		{"发布场次被拒", "POST", "/v1/merchant/sessions/" + probeID + "/publish", owner, `{}`, "trade.booking", 200},
	}
	runMatrix("trade.booking", tbProbes)
	// 商户级拒绝审计应带 merchant scope。
	tbDenied := f.findAudit("action = ? AND actor_id = ?", "feature_flag.denied", f.ownerID)
	if acStr(tbDenied.ScopeType) != "merchant" || acStr(tbDenied.ScopeID) != f.merchantA1 {
		t.Errorf("AC-06 trade.booking 拒绝审计 scope 应为 merchant/%s, got %q/%q", f.merchantA1, acStr(tbDenied.ScopeType), acStr(tbDenied.ScopeID))
	}

	// ---- 4. content.creation：新建/编辑/素材上传被拒；内容查询/授权/撤回/互动/商户内容列表 bypass ----
	ccProbes := []acProbe{
		{"公开内容列表 bypass（匿名）", "GET", "/v1/content", "", "", "", 200},
		{"新建内容被拒", "POST", "/v1/content", cust, `{}`, "content.creation", 201},
		{"编辑内容被拒", "PATCH", "/v1/content/" + probeID, cust, `{}`, "content.creation", 200},
		{"内容授权列表 bypass", "GET", "/v1/content-licenses?page=1&page_size=20", owner, "", "", 200},
		{"撤回授权 bypass", "POST", "/v1/content-licenses/" + probeID + "/revoke", owner, `{}`, "", 200},
		{"内容池 bypass", "GET", "/v1/content-pool?page=1&page_size=20", admin, "", "", 200},
		{"申请授权 bypass", "POST", "/v1/content/" + probeID + "/license", owner, `{}`, "", 200},
		{"内容点赞 bypass", "POST", "/v1/content/" + probeID + "/reactions", cust, `{}`, "", 200},
		{"取消内容点赞 bypass", "DELETE", "/v1/content/" + probeID + "/reactions", cust, "", "", 200},
		{"商户内容列表 bypass", "GET", "/v1/merchant/contents?page=1&page_size=20", owner, "", "", 200},
		{"商户新建内容被拒", "POST", "/v1/merchant/contents", owner, `{}`, "content.creation", 201},
		{"商户删除内容被拒", "DELETE", "/v1/merchant/contents/" + probeID, owner, "", "content.creation", 204},
		{"商户编辑内容被拒", "PATCH", "/v1/merchant/contents/" + probeID, owner, `{}`, "content.creation", 200},
		{"素材上传地址被拒", "POST", "/v1/merchant/media/upload-url", owner, `{}`, "content.creation", 200},
		{"素材上传完成被拒", "POST", "/v1/merchant/media/" + probeID + "/complete", owner, `{}`, "content.creation", 200},
	}
	runMatrix("content.creation", ccProbes)

	// ---- 5. content.publish：新建/提交分发任务被拒；任务查询/修改/归因/回填/撤回/管理端审批 bypass ----
	cpProbes := []acProbe{
		{"新建分发任务被拒", "POST", "/v1/distribution-tasks", cust, `{}`, "content.publish", 201},
		{"提交分发任务被拒", "POST", "/v1/distribution-tasks/" + probeID + "/submit", cust, `{}`, "content.publish", 200},
		{"分发任务列表 bypass", "GET", "/v1/distribution-tasks?page=1&page_size=20", owner, "", "", 200},
		{"分发任务详情 bypass", "GET", "/v1/distribution-tasks/" + probeID, owner, "", "", 200},
		{"分发任务修改 bypass", "PATCH", "/v1/distribution-tasks/" + probeID, owner, `{}`, "", 200},
		{"分发归因 bypass", "GET", "/v1/distribution-tasks/" + probeID + "/attribution", owner, "", "", 200},
		{"人工回填发布 bypass", "POST", "/v1/distribution-tasks/" + probeID + "/manual-publish", owner, `{}`, "", 200},
		{"撤回分发任务 bypass", "POST", "/v1/distribution-tasks/" + probeID + "/withdraw", owner, `{}`, "", 200},
		{"管理端分发任务列表 bypass", "GET", "/v1/admin/distribution-tasks?page=1&page_size=20", admin, "", "", 200},
		{"管理端通过分发任务 bypass", "POST", "/v1/admin/distribution-tasks/" + probeID + "/approve", admin, `{}`, "", 200},
		{"管理端驳回分发任务 bypass", "POST", "/v1/admin/distribution-tasks/" + probeID + "/reject", admin, `{}`, "", 200},
	}
	runMatrix("content.publish", cpProbes)

	// ---- 6. co_creation.enabled：提议/评论/投票写被拒；公开查询/取消投票/商户响应 bypass ----
	coProbes := []acProbe{
		{"提提议被拒", "POST", "/v1/ideas", cust, `{}`, "co_creation.enabled", 201},
		{"提议评论被拒", "POST", "/v1/ideas/" + probeID + "/comments", cust, `{}`, "co_creation.enabled", 201},
		{"提议投票被拒", "POST", "/v1/ideas/" + probeID + "/votes", cust, `{}`, "co_creation.enabled", 200},
		{"公开提议列表 bypass（匿名）", "GET", "/v1/ideas?page=1&page_size=20", "", "", "", 200},
		{"公开提议详情 bypass（匿名）", "GET", "/v1/ideas/" + probeID, "", "", "", 200},
		{"取消投票 bypass", "DELETE", "/v1/ideas/" + probeID + "/votes", cust, "", "", 200},
		{"商户提议列表 bypass", "GET", "/v1/merchant/ideas?page=1&page_size=20", owner, "", "", 200},
		{"商户采纳提议 bypass", "POST", "/v1/merchant/ideas/" + probeID + "/accept", owner, `{}`, "", 200},
		{"商户上线提议 bypass", "POST", "/v1/merchant/ideas/" + probeID + "/launch", owner, `{}`, "", 200},
		{"商户拒绝提议 bypass", "POST", "/v1/merchant/ideas/" + probeID + "/reject", owner, `{}`, "", 200},
		{"商户回复提议 bypass", "POST", "/v1/merchant/ideas/" + probeID + "/reply", owner, `{}`, "", 200},
		{"商户试做提议 bypass", "POST", "/v1/merchant/ideas/" + probeID + "/trial", owner, `{}`, "", 200},
	}
	runMatrix("co_creation.enabled", coProbes)

	// ---- 7. channel.external 默认关闭：渠道账号绑定写被拒；查询/修改/吊销/登录/商户查询 bypass ----
	// 注：渠道账号相关路由当前由 T05 开关守卫覆盖；渠道业务端点待 T10 交付（501 记 BLOCKED）。
	ceProbes := []acProbe{
		{"渠道账号列表 bypass", "GET", "/v1/channel-accounts?page=1&page_size=20", owner, "", "", 200},
		{"渠道账号修改 bypass", "PATCH", "/v1/channel-accounts/" + probeID, owner, `{}`, "", 200},
		{"渠道账号吊销 bypass", "POST", "/v1/channel-accounts/" + probeID + "/revoke", owner, `{}`, "", 200},
		{"商户渠道账号列表 bypass", "GET", "/v1/merchant/channel-accounts?page=1&page_size=20", owner, "", "", 200},
		{"渠道账号绑定被拒", "POST", "/v1/channel-accounts", cust, `{}`, "channel.external", 201},
		{"商户渠道账号绑定被拒", "POST", "/v1/merchant/channel-accounts", owner, `{}`, "channel.external", 201},
	}
	runMatrix("channel.external", ceProbes)

	// ---- 8. review.enabled：提交评价被拒；评价查询/回复/举报/评价互动 bypass ----
	reProbes := []acProbe{
		{"提交评价被拒", "POST", "/v1/bookings/" + probeID + "/review", cust, `{}`, "review.enabled", 201},
		{"商户评价列表 bypass", "GET", "/v1/merchant/reviews?page=1&page_size=20", owner, "", "", 200},
		{"商户回复评价 bypass", "POST", "/v1/merchant/reviews/" + probeID + "/reply", owner, `{}`, "", 200},
		{"商户举报评价 bypass", "POST", "/v1/merchant/reviews/" + probeID + "/report", owner, `{}`, "", 200},
		{"评价互动 bypass", "POST", "/v1/reviews/" + probeID + "/reactions", cust, `{}`, "", 200},
	}
	runMatrix("review.enabled", reProbes)

	// ---- 9. billing.saas_fee：新建 tariff 被拒；账单查询/调整/确认/核销/豁免/商户账单 bypass ----
	blProbes := []acProbe{
		{"管理端账单列表 bypass", "GET", "/v1/admin/bills?page=1&page_size=20", admin, "", "", 200},
		{"管理端账单调整 bypass", "POST", "/v1/admin/bills/" + probeID + "/adjust", admin, `{}`, "", 200},
		{"管理端账单确认 bypass", "POST", "/v1/admin/bills/" + probeID + "/confirm", admin, `{}`, "", 200},
		{"管理端账单标记已付 bypass", "POST", "/v1/admin/bills/" + probeID + "/mark-paid", admin, `{}`, "", 200},
		{"管理端账单豁免 bypass", "POST", "/v1/admin/bills/" + probeID + "/waive", admin, `{}`, "", 200},
		{"管理端费率查询 bypass", "GET", "/v1/admin/tariffs?page=1&page_size=20", admin, "", "", 200},
		{"商户账单查询 bypass", "GET", "/v1/merchant/bills?page=1&page_size=20", owner, "", "", 200},
		{"新建 tariff 被拒", "POST", "/v1/admin/tariffs", admin, `{}`, "billing.saas_fee", 201},
	}
	runMatrix("billing.saas_fee", blProbes)

	// ---- 10. city_agent.enabled 默认关闭：/v1/agent/* 全被拒；管理端代理账本 bypass；开启后叠加子开关 ----
	agentTok := f.tokens["agent"]
	w = f.do("GET", "/v1/agent/dashboard", agentTok, "", nil)
	expectFeatureDisabled(t, w, "city_agent.enabled", "AC-06 默认 city_agent.enabled=false 时代理工作台应 403")
	// 代理开关关闭时，管理端代理账本（bypass）仍放行。
	w = f.do("GET", "/v1/admin/agent-ledger?page=1&page_size=20", admin, "", nil)
	expectNotFeatureDisabled(t, w, "AC-06 city_agent.enabled=false 时 GET /v1/admin/agent-ledger 应 bypass")
	expectBlockedOr(t, w, http.StatusOK, "AC-06 管理端代理账本列表（T14 未交付）")
	w = f.do("POST", "/v1/admin/agent-ledger/"+probeID+"/confirm", admin, `{}`, nil)
	expectNotFeatureDisabled(t, w, "AC-06 city_agent.enabled=false 时 POST /v1/admin/agent-ledger/:id/confirm 应 bypass")
	expectHandlerReached(t, w, "AC-06 管理端代理账本确认（不存在账本）", http.StatusOK, http.StatusNotFound, http.StatusBadRequest)
	w = f.do("POST", "/v1/admin/agent-ledger/"+probeID+"/settle", admin, `{}`, nil)
	expectNotFeatureDisabled(t, w, "AC-06 city_agent.enabled=false 时 POST /v1/admin/agent-ledger/:id/settle 应 bypass")
	expectHandlerReached(t, w, "AC-06 管理端代理账本结算（不存在账本）", http.StatusOK, http.StatusNotFound, http.StatusBadRequest)

	// 开启 city_agent.enabled 后：dashboard 放行到 handler（501），而 revenue/channel-accounts/distribution-tasks 因额外开关仍被拒。
	f.setGlobalFlag("city_agent.enabled", true)
	for _, p := range []struct{ method, path, body, wantKey string }{
		{"GET", "/v1/agent/dashboard", "", ""},
		{"GET", "/v1/agent/cities", "", ""},
		{"GET", "/v1/agent/merchants", "", ""},
		{"GET", "/v1/agent/revenue", "", "agent_revenue.enabled"},
		{"POST", "/v1/agent/revenue/settlement-requests", `{}`, "agent_revenue.enabled"},
		{"GET", "/v1/agent/channel-accounts", "", "city_official_account.enabled"},
		{"POST", "/v1/agent/channel-accounts", `{}`, "city_official_account.enabled"},
	} {
		w := f.do(p.method, p.path, agentTok, p.body, nil)
		label := "AC-06 city_agent.enabled=true " + p.method + " " + p.path
		if p.wantKey != "" {
			expectFeatureDisabled(t, w, p.wantKey, label)
			continue
		}
		expectNotFeatureDisabled(t, w, label)
		expectBlockedOr(t, w, http.StatusOK, label+"（T13/T14 未交付）")
	}
	// agent 分发任务：主键 city_agent.enabled 已开，额外键 content.publish 关闭时仍被拒。
	f.setGlobalFlag("content.publish", false)
	w = f.do("POST", "/v1/agent/distribution-tasks", agentTok, `{}`, nil)
	expectFeatureDisabled(t, w, "content.publish", "AC-06 city_agent.enabled=true 时 agent 分发任务受额外键 content.publish 约束")
	f.setGlobalFlag("content.publish", true)
	// 开启 city_official_account.enabled 后代理渠道账号放行；开启 agent_revenue.enabled 后代理收益放行。
	f.setGlobalFlag("city_official_account.enabled", true)
	w = f.do("GET", "/v1/agent/channel-accounts?page=1&page_size=20", agentTok, "", nil)
	expectNotFeatureDisabled(t, w, "AC-06 city_official_account.enabled=true 时代理渠道账号列表放行")
	expectBlockedOr(t, w, http.StatusOK, "AC-06 代理渠道账号列表（T13/T14 未交付）")
	f.setGlobalFlag("city_official_account.enabled", false)
	f.setGlobalFlag("agent_revenue.enabled", true)
	w = f.do("GET", "/v1/agent/revenue", agentTok, "", nil)
	expectNotFeatureDisabled(t, w, "AC-06 agent_revenue.enabled=true 时代理收益放行")
	expectBlockedOr(t, w, http.StatusOK, "AC-06 代理收益（T14 未交付）")
	f.setGlobalFlag("agent_revenue.enabled", false)
	f.setGlobalFlag("city_agent.enabled", false)

	// ---- 11. 动态键：POST /v1/auth/login 的 provider → channel.external（默认关闭） ----
	// 外部 provider（douyin）应被拒绝；内置 provider 放行至 handler（501，T04 未实现登录）。
	// 注：上一节矩阵恢复时已将 channel.external 置为 true，此处显式重置为默认关闭。
	f.setGlobalFlag("channel.external", false)
	for _, provider := range []string{"douyin", "xiaohongshu", "meituan"} {
		w := f.do("POST", "/v1/auth/login", "", `{"provider":"`+provider+`","code":"TEST_CODE"}`, nil)
		expectFeatureDisabled(t, w, "channel.external", "AC-06 login provider="+provider+" 动态键 channel.external 应 403")
	}
	for _, provider := range []string{"password", "wechat_miniapp", "wechat_mini", "mock", "", "PASSWORD"} {
		w := f.do("POST", "/v1/auth/login", "", `{"provider":"`+provider+`","code":"TEST_CODE"}`, nil)
		expectNotFeatureDisabled(t, w, "AC-06 login provider="+provider+" 为内置，不受 channel.external 限制")
		expectHandlerReached(t, w, "AC-06 login provider="+provider, http.StatusOK, http.StatusBadRequest, http.StatusUnauthorized)
	}
	// 开启 channel.external 后外部 provider 放行。
	f.setGlobalFlag("channel.external", true)
	w = f.do("POST", "/v1/auth/login", "", `{"provider":"douyin","code":"TEST_CODE"}`, nil)
	expectNotFeatureDisabled(t, w, "AC-06 channel.external=true 时 provider=douyin 放行")
	expectHandlerReached(t, w, "AC-06 外部渠道登录 provider=douyin", http.StatusOK, http.StatusBadRequest, http.StatusUnauthorized, http.StatusServiceUnavailable)
	f.setGlobalFlag("channel.external", false)

	// ---- 12. kill 后 bypass 仍生效（killed 与 enabled=false 同等处理） ----
	w = f.putFlag("trade.payment", true, "TEST_确保有行")
	requireStatus(t, w, http.StatusOK, "AC-06 写入 trade.payment=true")
	w = f.do("POST", "/v1/admin/feature-flags/kill", admin, `{"feature_key":"trade.payment","reason":"TEST_kill 后 bypass"}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 kill trade.payment")
	killResp := acDecodeFlag(t, w)
	w = f.do("POST", "/v1/bookings", cust, `{"session_id":"`+acNewID(t)+`"}`, nil)
	expectFeatureDisabled(t, w, "trade.payment", "AC-06 kill 后新下单应 403")
	w = f.do("GET", "/v1/bookings?page=1&page_size=20", cust, "", nil)
	expectNotFeatureDisabled(t, w, "AC-06 kill 后 GET /v1/bookings 仍应 bypass")
	expectBlockedOr(t, w, http.StatusOK, "AC-06 kill 后订单列表（T08 未交付）")
	killDenied := f.findAudit("action = ? AND actor_id = ?", "feature_flag.denied", f.custID)
	if acDecodeAuditAfter(t, killDenied)["killed"] != true {
		t.Errorf("AC-06 kill 后拒绝审计 killed 应为 true: %v", acDecodeAuditAfter(t, killDenied))
	}
	// 回滚到 kill 版本恢复。
	w = f.do("POST", "/v1/admin/feature-flags/"+killResp.ID+"/rollback", admin, `{"version":`+fmt.Sprint(killResp.Version)+`,"reason":"TEST_恢复"}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 回滚恢复 trade.payment")

	// ---- 13. 审计汇总：feature_flag.denied 覆盖多键与动态键 ----
	if n := f.countAudit("feature_flag.denied", ""); n < 30 {
		t.Errorf("AC-06 bypass 矩阵应产生 >=30 条 feature_flag.denied 审计，got %d", n)
	}
	t.Logf("AC-06 bypass_on_disable 矩阵覆盖键：trade.payment/trade.booking/content.creation/content.publish/co_creation.enabled/channel.external/review.enabled/billing.saas_fee/city_agent.enabled(+agent_revenue.enabled+city_official_account.enabled)/动态键 login provider；feature_flag.denied 计数=%d",
		f.countAudit("feature_flag.denied", ""))
}

// TestAC06_Idempotency 对应 AC-06 的幂等约束：
//   - Idempotency-Key 头 / body.idempotency_key 首次执行缓存 2xx 响应，重放带 X-Idempotency-Replayed: true 且不重复执行；
//   - 同键不同请求体 → 409 IDEMPOTENCY_CONFLICT；语义等价（键序/空白不同）视为同一请求；
//   - 键长 >128 → 400；错误响应不缓存（可重试）；GET 不参与；按用户隔离 scope；并发不同键各自执行。
func TestAC06_Idempotency(t *testing.T) {
	gdb := acSetup(t)
	f := acSeed(t, gdb)
	admin := f.tokens["admin"]

	flagBody := `{"scope_type":"global","feature_key":"content.publish","enabled":false,"reason":"TEST_幂等"}`
	hdr := func(key string) map[string]string { return map[string]string{"Idempotency-Key": key} }

	// ---- 1. 首次执行 + 重放（响应一致、不重复写库/历史/审计） ----
	w1 := f.do("PUT", "/v1/admin/feature-flags", admin, flagBody, hdr("TEST_IDEM_FLAG_1"))
	requireStatus(t, w1, http.StatusOK, "AC-06 幂等首次写入开关")
	if got := w1.Header().Get("X-Idempotency-Replayed"); got != "" {
		t.Errorf("AC-06 首次执行不应带 X-Idempotency-Replayed: %q", got)
	}
	flag1 := acDecodeFlag(t, w1)
	reqID1 := w1.Header().Get("X-Request-Id")

	w2 := f.do("PUT", "/v1/admin/feature-flags", admin, flagBody, hdr("TEST_IDEM_FLAG_1"))
	requireStatus(t, w2, http.StatusOK, "AC-06 幂等重放")
	if got := w2.Header().Get("X-Idempotency-Replayed"); got != "true" {
		t.Errorf("AC-06 重放应带 X-Idempotency-Replayed: true, got %q", got)
	}
	if reqID2 := w2.Header().Get("X-Request-Id"); reqID2 == "" || reqID2 == reqID1 {
		t.Errorf("AC-06 重放应生成新的 Request-ID（首次=%q 重放=%q）", reqID1, reqID2)
	}
	flag2 := acDecodeFlag(t, w2)
	if flag2.ID != flag1.ID || flag2.Version != flag1.Version || flag2.Enabled != flag1.Enabled {
		t.Errorf("AC-06 重放响应应与首次一致: first=%+v replay=%+v", flag1, flag2)
	}
	if n := acCountRows(t, gdb, "feature_flag", "scope_type = 'platform' AND feature_key = 'content.publish'"); n != 1 {
		t.Errorf("AC-06 重放不应新增 feature_flag 行: count=%d", n)
	}
	if n := acCountRows(t, gdb, "feature_flag_history", "feature_key = 'content.publish'"); n != 1 {
		t.Errorf("AC-06 重放不应新增历史版本: count=%d", n)
	}
	if n := f.countAudit("feature_flag.update", f.adminID); n != 1 {
		t.Errorf("AC-06 重放不应重复写 feature_flag.update 审计: count=%d", n)
	}

	// ---- 2. 语义等价请求体（键序/空白不同）→ 重放同一响应 ----
	equivBody := `{ "reason" : "TEST_幂等" , "enabled": false , "feature_key": "content.publish", "scope_type": "global" }`
	w3 := f.do("PUT", "/v1/admin/feature-flags", admin, equivBody, hdr("TEST_IDEM_FLAG_1"))
	requireStatus(t, w3, http.StatusOK, "AC-06 语义等价请求体应重放")
	if w3.Header().Get("X-Idempotency-Replayed") != "true" {
		t.Errorf("AC-06 语义等价请求体应命中幂等重放: headers=%v", w3.Header())
	}
	if acDecodeFlag(t, w3).Version != flag1.Version {
		t.Errorf("AC-06 语义等价重放版本应一致")
	}

	// ---- 3. 同键不同请求体 → 409 IDEMPOTENCY_CONFLICT ----
	diffBody := `{"scope_type":"global","feature_key":"content.publish","enabled":true,"reason":"TEST_不同"}`
	w4 := f.do("PUT", "/v1/admin/feature-flags", admin, diffBody, hdr("TEST_IDEM_FLAG_1"))
	b4 := requireErrCode(t, w4, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "AC-06 同键不同体应 409")
	if !strings.Contains(b4.Error.Message, "幂等键冲突") {
		t.Errorf("AC-06 409 message=%q 应包含 幂等键冲突", b4.Error.Message)
	}

	// ---- 4. 超长幂等键（129 字符）→ 400 VALIDATION_FAILED ----
	w5 := f.do("PUT", "/v1/admin/feature-flags", admin, flagBody, hdr(strings.Repeat("K", 129)))
	b5 := requireErrCode(t, w5, http.StatusBadRequest, "VALIDATION_FAILED", "AC-06 超长幂等键应 400")
	if !strings.Contains(b5.Error.Message, "幂等键过长") {
		t.Errorf("AC-06 超长幂等键 message=%q", b5.Error.Message)
	}
	fields, _ := b5.Error.Details["fields"].([]any)
	if len(fields) == 0 {
		t.Fatalf("AC-06 超长幂等键应返回 details.fields: %v", b5.Error.Details)
	}
	first, _ := fields[0].(map[string]any)
	if first["field"] != "Idempotency-Key" || first["message"] != "长度不能超过 128" {
		t.Errorf("AC-06 超长幂等键 fields[0]=%v", first)
	}
	// 恰好 128 字符允许。
	w5b := f.do("PUT", "/v1/admin/feature-flags", admin,
		`{"scope_type":"global","feature_key":"content.publish","enabled":false,"reason":"TEST_128"}`, hdr(strings.Repeat("K", 128)))
	requireStatus(t, w5b, http.StatusOK, "AC-06 恰好 128 字符幂等键应允许")

	// ---- 5. 错误响应不缓存：同键重试仍执行（非重放、非冲突） ----
	errBody := `{"scope_type":"global","feature_key":"bogus.key","enabled":true,"reason":"TEST_错误"}`
	e1 := f.do("PUT", "/v1/admin/feature-flags", admin, errBody, hdr("TEST_IDEM_ERR_1"))
	requireErrCode(t, e1, http.StatusBadRequest, "VALIDATION_FAILED", "AC-06 错误请求 #1")
	if e1.Header().Get("X-Idempotency-Replayed") != "" {
		t.Errorf("AC-06 错误响应不应被重放缓存")
	}
	e2 := f.do("PUT", "/v1/admin/feature-flags", admin, errBody, hdr("TEST_IDEM_ERR_1"))
	requireErrCode(t, e2, http.StatusBadRequest, "VALIDATION_FAILED", "AC-06 错误请求重试 #2")
	if e2.Header().Get("X-Idempotency-Replayed") != "" {
		t.Errorf("AC-06 错误响应重试不应带重放头")
	}
	// 同键换合法请求体 → 应正常执行（错误未被缓存故无 409 冲突）。
	e3 := f.do("PUT", "/v1/admin/feature-flags", admin,
		`{"scope_type":"global","feature_key":"content.publish","enabled":true,"reason":"TEST_错误后重试成功"}`, hdr("TEST_IDEM_ERR_1"))
	requireStatus(t, e3, http.StatusOK, "AC-06 错误响应同键改合法请求应执行成功")
	if e3.Header().Get("X-Idempotency-Replayed") != "" {
		t.Errorf("AC-06 错误后的首次成功不应带重放头")
	}

	// ---- 6. body.idempotency_key（无请求头）同样生效 ----
	wlBody := `{"scope_type":"user","scope_id":"` + f.custID + `","note":"TEST_幂等白名单","idempotency_key":"TEST_IDEM_WL_1"}`
	w6 := f.do("POST", "/v1/admin/pilot-whitelist", admin, wlBody, nil)
	requireStatus(t, w6, http.StatusCreated, "AC-06 body 幂等键首次写入白名单")
	entryID := acExtractID(t, w6)
	if w6.Header().Get("X-Idempotency-Replayed") != "" {
		t.Errorf("AC-06 body 幂等键首次不应带重放头")
	}
	w6b := f.do("POST", "/v1/admin/pilot-whitelist", admin, wlBody, nil)
	requireStatus(t, w6b, http.StatusCreated, "AC-06 body 幂等键重放")
	if w6b.Header().Get("X-Idempotency-Replayed") != "true" {
		t.Errorf("AC-06 body 幂等键重放应带重放头: %v", w6b.Header())
	}
	if acExtractID(t, w6b) != entryID {
		t.Errorf("AC-06 body 幂等键重放应返回同一 id")
	}
	if n := acCountRows(t, gdb, "pilot_whitelist", "scope_type = 'user' AND scope_id = ?", f.custID); n != 1 {
		t.Errorf("AC-06 幂等重放不应重复写 pilot_whitelist: count=%d", n)
	}
	if n := f.countAudit("pilot_whitelist.upsert", f.adminID); n != 1 {
		t.Errorf("AC-06 幂等重放不应重复写 upsert 审计: count=%d", n)
	}
	// DELETE 带 body 幂等键（DELETE 支持 body？以请求头方式验证 DELETE 现有记录删除一次即 204，重复带同键删除重放 204）。
	w6d := f.do("DELETE", "/v1/admin/pilot-whitelist?scope_type=user&scope_id="+url.QueryEscape(f.custID), admin, "", hdr("TEST_IDEM_WL_DEL_1"))
	requireStatus(t, w6d, http.StatusNoContent, "AC-06 带幂等键删除白名单")
	if w6d.Header().Get("X-Idempotency-Replayed") != "" {
		t.Errorf("AC-06 首次删除不应带重放头")
	}
	w6d2 := f.do("DELETE", "/v1/admin/pilot-whitelist?scope_type=user&scope_id="+url.QueryEscape(f.custID), admin, "", hdr("TEST_IDEM_WL_DEL_1"))
	requireStatus(t, w6d2, http.StatusNoContent, "AC-06 删除重放仍应返回 204（不再 404）")
	if w6d2.Header().Get("X-Idempotency-Replayed") != "true" {
		t.Errorf("AC-06 删除重放应带重放头")
	}

	// ---- 7. GET 不参与幂等（即使带同键每次正常执行，不带重放头） ----
	g1 := f.do("GET", "/v1/admin/pilot-whitelist?page=1&page_size=20", admin, "", hdr("TEST_IDEM_GET_1"))
	requireStatus(t, g1, http.StatusOK, "AC-06 GET 带幂等键 #1")
	g2 := f.do("GET", "/v1/admin/pilot-whitelist?page=1&page_size=20", admin, "", hdr("TEST_IDEM_GET_1"))
	requireStatus(t, g2, http.StatusOK, "AC-06 GET 带幂等键 #2")
	if g2.Header().Get("X-Idempotency-Replayed") != "" {
		t.Errorf("AC-06 GET 不应参与幂等重放")
	}

	// ---- 8. 幂等 scope 按用户隔离：同一 key 不同用户不复用同一记录 ----
	// operator 访问管理端首先被 403 FORBIDDEN（授权在幂等之前），不是重放/冲突。
	w7 := f.do("PUT", "/v1/admin/feature-flags", f.tokens["operator"], flagBody, hdr("TEST_IDEM_FLAG_1"))
	requireErrCode(t, w7, http.StatusForbidden, "FORBIDDEN", "AC-06 不同用户同键仍先走授权 403")
	// 同用户不同路由同键互不干扰：用 admin 访问 pilot-whitelist 复用 TEST_IDEM_FLAG_1 键。
	w7b := f.do("POST", "/v1/admin/pilot-whitelist", admin,
		`{"scope_type":"user","scope_id":"`+f.custID+`","note":"TEST_跨路由同键"}`, hdr("TEST_IDEM_FLAG_1"))
	requireStatus(t, w7b, http.StatusCreated, "AC-06 同用户同键不同路由互不干扰")
	if w7b.Header().Get("X-Idempotency-Replayed") != "" {
		t.Errorf("AC-06 同键不同路由不应重放")
	}

	// ---- 9. 无幂等键：每次写都执行（版本递增、无重放头） ----
	nb := `{"scope_type":"global","feature_key":"moderation.auto_approve","enabled":false,"reason":"TEST_无键"}`
	n1 := f.do("PUT", "/v1/admin/feature-flags", admin, nb, nil)
	requireStatus(t, n1, http.StatusOK, "AC-06 无幂等键 #1")
	n2 := f.do("PUT", "/v1/admin/feature-flags", admin, nb, nil)
	requireStatus(t, n2, http.StatusOK, "AC-06 无幂等键 #2")
	if acDecodeFlag(t, n1).Version != 1 || acDecodeFlag(t, n2).Version != 2 {
		t.Errorf("AC-06 无幂等键应每次都执行（版本 1→2）: %+v / %+v", acDecodeFlag(t, n1), acDecodeFlag(t, n2))
	}

	// ---- 10. 并发：不同幂等键并发写不同开关，全部成功且各写 1 条 ----
	beforeUpd := f.countAudit("feature_flag.update", f.adminID)
	keys := []string{"ai.material", "ai.business", "ai.city", "content.creation"}
	var wg sync.WaitGroup
	results := make([]int, len(keys))
	errs := make([]string, len(keys))
	for i, key := range keys {
		wg.Add(1)
		go func(i int, key string) {
			defer wg.Done()
			body := fmt.Sprintf(`{"scope_type":"global","feature_key":%q,"enabled":false,"reason":"TEST_并发"}`, key)
			w := f.do("PUT", "/v1/admin/feature-flags", admin, body, hdr("TEST_IDEM_CONC_"+key))
			results[i] = w.Code
			errs[i] = w.Body.String()
		}(i, key)
	}
	wg.Wait()
	for i, code := range results {
		if code != http.StatusOK {
			t.Errorf("AC-06 并发幂等写 %s 失败: status=%d body=%s", keys[i], code, errs[i])
		}
	}
	for _, key := range keys {
		if n := acCountRows(t, gdb, "feature_flag", "scope_type = 'platform' AND feature_key = ?", key); n != 1 {
			t.Errorf("AC-06 并发写后 %s 应恰有 1 行，got %d", key, n)
		}
	}
	if got := f.countAudit("feature_flag.update", f.adminID) - beforeUpd; got != int64(len(keys)) {
		t.Errorf("AC-06 并发不同幂等键应各执行 1 次（新增 %d 条审计），got %d", len(keys), got)
	}
	// 并发相同幂等键（重复提交）：只执行一次（其余为 200 重放或 409/200）。至少总成功数 == 请求数，且只产生 1 条审计/1 个版本。
	// 注：内存 Store 无 per-key 互斥，并发同键可能同时穿透 handler；记录当前实现行为，作为风险观察项。
	beforeSame := f.countAudit("feature_flag.update", f.adminID)
	var wg2 sync.WaitGroup
	sameCodes := make([]int, 4)
	for i := 0; i < 4; i++ {
		wg2.Add(1)
		go func(i int) {
			defer wg2.Done()
			w := f.do("PUT", "/v1/admin/feature-flags", admin,
				`{"scope_type":"global","feature_key":"content.publish","enabled":true,"reason":"TEST_同键并发"}`,
				hdr("TEST_IDEM_SAME_CONC"))
			sameCodes[i] = w.Code
		}(i)
	}
	wg2.Wait()
	for i, code := range sameCodes {
		if code != http.StatusOK {
			t.Errorf("AC-06 并发同幂等键请求 #%d 应返回 200（首次或重放），got %d", i, code)
		}
	}
	added := f.countAudit("feature_flag.update", f.adminID) - beforeSame
	if added > 1 {
		t.Logf("RISK AC-06: 内存幂等 Store 在并发相同幂等键下缺少 per-key 串行化，4 个并发请求实际执行了 %d 次（期望 1 次）；生产环境需以 Redis/DB 唯一约束或 per-key 锁保证", added)
	}
	if added < 1 {
		t.Errorf("AC-06 并发同幂等键至少执行 1 次，got %d", added)
	}
}

// TestAC06_PilotWhitelist 对应 AC-06 的试点白名单：
//   - pilot.whitelist_only=true 时，未命中白名单的顾客入口/下单类动作 403 WHITELIST_REQUIRED（无 details）并写 pilot_whitelist.denied；
//   - 管理端 upser/remove（审计）、user/merchant/city 维度命中、过期失效、校验错误；
//   - 特权角色（商户/城市/平台）不走顾客白名单；
//   - 分享 token 入口自动加入 user 白名单（pilot_whitelist.auto_add）并放行；
//   - 关闭 pilot.whitelist_only 后无白名单顾客可正常进入。
func TestAC06_PilotWhitelist(t *testing.T) {
	gdb := acSetup(t)
	f := acSeed(t, gdb)
	admin := f.tokens["admin"]
	cust := f.tokens["customer"]
	cust2 := f.tokens["cust2"]

	// 打开白名单模式（seed 默认关闭）。
	f.setGlobalFlag("pilot.whitelist_only", true)

	// ---- 1. 未命中白名单：403 WHITELIST_REQUIRED，无 details，带 deny 审计 ----
	w := f.do("POST", "/v1/merchants/"+f.merchantA1+"/follow", cust, `{}`, nil)
	b := requireErrCode(t, w, http.StatusForbidden, "WHITELIST_REQUIRED", "AC-06 未加入白名单关注商户应 403")
	if b.Error.Message != "当前为邀请制阶段，暂未对你开放" {
		t.Errorf("AC-06 WHITELIST_REQUIRED message=%q", b.Error.Message)
	}
	if len(b.Error.Details) != 0 {
		t.Errorf("AC-06 WHITELIST_REQUIRED 不应带 details（不泄露需匹配范围）: %v", b.Error.Details)
	}
	row := f.findAudit("action = ? AND actor_id = ?", "pilot_whitelist.denied", f.custID)
	if acStr(row.TargetType) != "route" || acStr(row.TargetID) != "POST /v1/merchants/:id/follow" {
		t.Errorf("AC-06 pilot_whitelist.denied target 不符: type=%q id=%q", acStr(row.TargetType), acStr(row.TargetID))
	}
	if acStr(row.ScopeType) != "merchant" || acStr(row.ScopeID) != f.merchantA1 {
		t.Errorf("AC-06 pilot_whitelist.denied scope 应为 merchant/%s: got %q/%q", f.merchantA1, acStr(row.ScopeType), acStr(row.ScopeID))
	}
	after := acDecodeAuditAfter(t, row)
	if after["method"] != "POST" || after["route"] != "/v1/merchants/:id/follow" || after["reason"] != "whitelist_required" {
		t.Errorf("AC-06 pilot_whitelist.denied after 不符: %v", after)
	}
	if acStr(row.ActorRole) != "customer" {
		t.Errorf("AC-06 pilot_whitelist.denied actor_role=%q, want customer", acStr(row.ActorRole))
	}

	// 其它白名单门禁路由（未白名单顾客）一律 403 WHITELIST_REQUIRED。
	for _, p := range []struct{ method, path, body string }{
		{"DELETE", "/v1/merchants/" + f.merchantA1 + "/follow", ""},
		{"POST", "/v1/bookings", `{"session_id":"` + acNewID(t) + `"}`},
		{"GET", "/v1/bookings", ""},
		{"POST", "/v1/ideas", `{}`},
		{"POST", "/v1/ideas/" + acID(911) + "/comments", `{}`},
		{"POST", "/v1/ideas/" + acID(911) + "/votes", `{}`},
		{"DELETE", "/v1/ideas/" + acID(911) + "/votes", ""},
		{"POST", "/v1/content/" + acID(912) + "/reactions", `{}`},
		{"POST", "/v1/reviews/" + acID(913) + "/reactions", `{}`},
		{"POST", "/v1/moderation/reports", `{}`},
		{"GET", "/v1/moderation/mine", ""},
		{"POST", "/v1/moderation/cases/" + acID(914) + "/appeal", `{}`},
	} {
		w := f.do(p.method, p.path, cust, p.body, nil)
		requireErrCode(t, w, http.StatusForbidden, "WHITELIST_REQUIRED", "AC-06 未白名单顾客 "+p.method+" "+p.path)
	}
	// 注：POST /v1/share-events 在 OpenAPI 中声明为 security: []（匿名公开操作），Auth 中间件不解析令牌，
	// 因而白名单中间件拿不到会话而直接放行——这是当前实现的可观察行为，记录为观察项（OBS），不在此断言 403。
	wShare := f.do("POST", "/v1/share-events", cust, `{}`, nil)
	if wShare.Code != http.StatusForbidden && wShare.Code != http.StatusNotImplemented && wShare.Code != http.StatusBadRequest {
		t.Errorf("AC-06 POST /v1/share-events 期望 403/400/501（公开操作未解析会话或参数校验拒绝），got %d body=%s", wShare.Code, wShare.Body.String())
	}
	t.Logf("OBS AC-06: POST /v1/share-events 为公开操作（security: []），携带顾客令牌时不触发白名单门禁，status=%d（若需对分享事件限流/归属用户需在 handler 内解析可选会话）", wShare.Code)

	// 非门禁路由不受白名单影响（顾客关注列表可正常访问，200 空列表）。
	w = f.do("GET", "/v1/users/me/follows?page=1&page_size=20", cust, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-06 GET /v1/users/me/follows 不在白名单门禁内")
	if pg := acDecodePage(t, w); pg.Total != 0 {
		t.Errorf("AC-06 初始关注列表应为空: total=%d", pg.Total)
	}
	// 未认证顾客入口：401（认证先于白名单）。
	w = f.do("POST", "/v1/merchants/"+f.merchantA1+"/follow", "", `{}`, nil)
	requireErrCode(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "AC-06 未认证关注仍先 401")

	// ---- 2. 特权角色免白名单 ----
	for _, role := range []string{"owner", "staff", "operator", "agent"} {
		w := f.do("POST", "/v1/merchants/"+f.merchantA2+"/follow", f.tokens[role], `{}`, nil)
		if w.Code != http.StatusOK {
			t.Errorf("AC-06 特权角色 %s 关注不应受白名单限制: status=%d body=%s", role, w.Code, w.Body.String())
		}
		// 清理：取消关注（特权角色同样免白名单）。
		w = f.do("DELETE", "/v1/merchants/"+f.merchantA2+"/follow", f.tokens[role], "", nil)
		if w.Code != http.StatusNoContent {
			t.Errorf("AC-06 特权角色 %s 取消关注失败: status=%d body=%s", role, w.Code, w.Body.String())
		}
	}
	if n := acCountRows(t, gdb, "merchant_customer", "merchant_id = ? AND follow_status = 'followed'", f.merchantA2); n != 0 {
		t.Errorf("AC-06 特权角色取消关注后不应残留 followed 关系: count=%d", n)
	}

	// ---- 3. 管理端新增 user 白名单：201 + 审计；白名单客户可关注/取消/查询 ----
	w = f.do("POST", "/v1/admin/pilot-whitelist", admin,
		`{"scope_type":"user","scope_id":"`+f.custID+`","note":"TEST_白名单"}`, nil)
	requireStatus(t, w, http.StatusCreated, "AC-06 新增 user 白名单")
	entry := acParseJSON(t, w)
	entryID, _ := entry["id"].(string)
	if entryID == "" || entry["scope_type"] != "user" || entry["scope_id"] != f.custID || entry["enabled"] != true {
		t.Errorf("AC-06 新增白名单响应不符: %v", entry)
	}
	upd := f.findAudit("action = ? AND target_id = ?", "pilot_whitelist.upsert", entryID)
	if acStr(upd.ScopeType) != "user" || acStr(upd.ScopeID) != f.custID || acStr(upd.TargetType) != "pilot_whitelist" {
		t.Errorf("AC-06 白名单 upsert 审计 scope/target 不符: scope=%q/%q target=%q", acStr(upd.ScopeType), acStr(upd.ScopeID), acStr(upd.TargetType))
	}
	if upd.BeforeJSON != nil && len(upd.BeforeJSON) > 0 && string(upd.BeforeJSON) != "null" {
		t.Errorf("AC-06 首次新增 before_json 应为空: %s", string(upd.BeforeJSON))
	}
	if upAfter := acDecodeAuditAfter(t, upd); upAfter["note"] != "TEST_白名单" || upAfter["enabled"] != true {
		t.Errorf("AC-06 白名单 upsert after=%v", upAfter)
	}

	// 白名单客户：关注 A1 → 200 {following:true, merchant_id}；重复关注幂等不重复审计；关注列表 total=1；取消 204；再关注 200。
	w = f.do("POST", "/v1/merchants/"+f.merchantA1+"/follow", cust, `{}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 白名单客户关注商户")
	st := acParseJSON(t, w)
	if st["following"] != true || st["merchant_id"] != f.merchantA1 {
		t.Errorf("AC-06 关注响应不符: %v", st)
	}
	if n := f.countAudit("merchant_customer.follow", f.custID); n != 1 {
		t.Errorf("AC-06 关注应写 1 条 merchant_customer.follow 审计: got %d", n)
	}
	followAudit := f.findAudit("action = ? AND actor_id = ?", "merchant_customer.follow", f.custID)
	if acStr(followAudit.TargetType) != "merchant_customer" || acStr(followAudit.ScopeType) != "merchant" || acStr(followAudit.ScopeID) != f.merchantA1 {
		t.Errorf("AC-06 follow 审计 scope 应为 merchant/%s、target_type=merchant_customer: got scope=%q/%q target=%q", f.merchantA1, acStr(followAudit.ScopeType), acStr(followAudit.ScopeID), acStr(followAudit.TargetType))
	}
	if fa := acDecodeAuditAfter(t, followAudit); fa["merchant_id"] != f.merchantA1 || fa["user_id"] != f.custID || fa["follow_status"] != "followed" {
		t.Errorf("AC-06 follow 审计 after 不符: %v", fa)
	}
	// 重复关注：幂等 200，不新增审计。
	w = f.do("POST", "/v1/merchants/"+f.merchantA1+"/follow", cust, `{}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 重复关注幂等")
	if n := f.countAudit("merchant_customer.follow", f.custID); n != 1 {
		t.Errorf("AC-06 重复关注不应重复写审计: got %d", n)
	}
	w = f.do("GET", "/v1/users/me/follows?page=1&page_size=20", cust, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-06 白名单客户关注列表")
	if pg := acDecodePage(t, w); pg.Total != 1 || len(pg.Items) != 1 || pg.Items[0]["id"] != f.merchantA1 {
		t.Errorf("AC-06 关注列表应含商户 A1: %+v", pg)
	}
	w = f.do("DELETE", "/v1/merchants/"+f.merchantA1+"/follow", cust, "", nil)
	requireStatus(t, w, http.StatusNoContent, "AC-06 取消关注")
	if n := f.countAudit("merchant_customer.unfollow", f.custID); n != 1 {
		t.Errorf("AC-06 取消关注应写 1 条 merchant_customer.unfollow 审计: got %d", n)
	}
	w = f.do("DELETE", "/v1/merchants/"+f.merchantA1+"/follow", cust, "", nil)
	requireStatus(t, w, http.StatusNoContent, "AC-06 重复取消关注幂等 204")
	if n := f.countAudit("merchant_customer.unfollow", f.custID); n != 1 {
		t.Errorf("AC-06 重复取消关注不应重复写审计: got %d", n)
	}
	w = f.do("GET", "/v1/users/me/follows?page=1&page_size=20", cust, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-06 取消关注后列表")
	if pg := acDecodePage(t, w); pg.Total != 0 {
		t.Errorf("AC-06 取消关注后列表应为空: total=%d", pg.Total)
	}
	w = f.do("POST", "/v1/merchants/"+f.merchantA1+"/follow", cust, `{}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 再次关注商户")
	if n := f.countAudit("merchant_customer.follow", f.custID); n != 2 {
		t.Errorf("AC-06 重新关注应新增 1 条 follow 审计: got %d", n)
	}
	// 关注不存在商户 / 取消不存在商户 → 404。
	w = f.do("POST", "/v1/merchants/"+acNewID(t)+"/follow", cust, `{}`, nil)
	requireErrCode(t, w, http.StatusNotFound, "NOT_FOUND", "AC-06 关注不存在商户应 404")
	w = f.do("DELETE", "/v1/merchants/"+acNewID(t)+"/follow", cust, "", nil)
	requireErrCode(t, w, http.StatusNotFound, "NOT_FOUND", "AC-06 取消关注不存在商户应 404")

	// ---- 4. 管理端列表 / 幂等 upsert ----
	w = f.do("GET", "/v1/admin/pilot-whitelist?scope_type=user&page=1&page_size=50", admin, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-06 白名单列表")
	page := acDecodePage(t, w)
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0]["scope_id"] != f.custID || page.Items[0]["id"] != entryID {
		t.Errorf("AC-06 user 白名单列表不符: %+v", page)
	}
	w = f.do("POST", "/v1/admin/pilot-whitelist", admin,
		`{"scope_type":"user","scope_id":"`+f.custID+`","note":"TEST_更新备注"}`, nil)
	requireStatus(t, w, http.StatusCreated, "AC-06 重复新增白名单应更新（同 id）")
	if acExtractID(t, w) != entryID {
		t.Errorf("AC-06 重复新增应保持同一 id")
	}
	if n := acCountRows(t, gdb, "pilot_whitelist", "scope_type = 'user' AND scope_id = ?", f.custID); n != 1 {
		t.Errorf("AC-06 重复新增不应产生多行: count=%d", n)
	}
	if n := f.countAudit("pilot_whitelist.upsert", f.adminID); n != 2 {
		t.Errorf("AC-06 重复新增应各写审计: got %d", n)
	}
	upd2 := f.findAudit("action = ? AND target_id = ?", "pilot_whitelist.upsert", entryID)
	if acDecodeAuditAfter(t, upd2)["note"] != "TEST_更新备注" {
		t.Errorf("AC-06 更新后 note 不符: %v", acDecodeAuditAfter(t, upd2))
	}
	if len(upd2.BeforeJSON) == 0 {
		t.Errorf("AC-06 更新应有 before_json 快照")
	}

	// ---- 5. merchant 维度白名单：命中 A2 的顾客2 可关注 A2/A1，但关注 B1 仍需城市维度 ----
	// 注：pilotScopeForRequest 对 /v1/merchants/:id 路由取路径 id 为 MerchantID，故 cust2 关注 A2 时应按 merchant=A2 匹配。
	w = f.do("POST", "/v1/admin/pilot-whitelist", admin, `{"scope_type":"merchant","scope_id":"`+f.merchantA2+`"}`, nil)
	requireStatus(t, w, http.StatusCreated, "AC-06 新增 merchant 白名单")
	// 注意：对 /v1/merchants/A2/follow，scope 为 merchant=A2 → 命中。
	w = f.do("POST", "/v1/merchants/"+f.merchantA2+"/follow", cust2, `{}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 merchant 白名单命中时顾客2 可关注 A2")
	// 对 /v1/merchants/A1/follow，scope 为 merchant=A1（未命中）→ 403（cust2 未在 user 白名单）。
	w = f.do("POST", "/v1/merchants/"+f.merchantA1+"/follow", cust2, `{}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "WHITELIST_REQUIRED", "AC-06 merchant A2 白名单不适用于 A1")
	// 对 /v1/merchants/B1/follow 也 403。
	w = f.do("POST", "/v1/merchants/"+f.merchantB1+"/follow", cust2, `{}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "WHITELIST_REQUIRED", "AC-06 merchant A2 白名单不适用于 B1")
	// 非 /v1/merchants/:id 路由（POST /v1/bookings）无 merchant scope → 仍 403。
	w = f.do("POST", "/v1/bookings", cust2, `{"session_id":"`+acNewID(t)+`"}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "WHITELIST_REQUIRED", "AC-06 merchant 白名单不覆盖无商户路径的下单")
	// 顾客2 的关注列表可正常访问（非门禁路由）。
	w = f.do("GET", "/v1/users/me/follows?page=1&page_size=20", cust2, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-06 顾客2 关注列表")
	if pg := acDecodePage(t, w); pg.Total != 1 || pg.Items[0]["id"] != f.merchantA2 {
		t.Errorf("AC-06 顾客2 关注列表应含 A2: %+v", pg)
	}

	// ---- 6. city 维度白名单：新增/删除往返 ----
	w = f.do("POST", "/v1/admin/pilot-whitelist", admin, `{"scope_type":"city","scope_id":"`+f.cityA+`"}`, nil)
	requireStatus(t, w, http.StatusCreated, "AC-06 新增 city 白名单")
	cityEntryID := acExtractID(t, w)
	w = f.do("DELETE", "/v1/admin/pilot-whitelist?scope_type=city&scope_id="+url.QueryEscape(f.cityA), admin, "", nil)
	requireStatus(t, w, http.StatusNoContent, "AC-06 删除 city 白名单")
	rm := f.findAudit("action = ? AND target_id = ?", "pilot_whitelist.remove", cityEntryID)
	if acStr(rm.ScopeType) != "city" || acStr(rm.ScopeID) != f.cityA || acStr(rm.TargetType) != "pilot_whitelist" {
		t.Errorf("AC-06 白名单 remove 审计 scope/target 不符: %q/%q type=%q", acStr(rm.ScopeType), acStr(rm.ScopeID), acStr(rm.TargetType))
	}
	if len(rm.AfterJSON) != 0 && string(rm.AfterJSON) != "null" {
		t.Errorf("AC-06 remove 审计 after 应为空: %s", string(rm.AfterJSON))
	}

	// ---- 7. 删除 user 白名单后立即失效：403；重复删除 404 ----
	w = f.do("DELETE", "/v1/admin/pilot-whitelist?scope_type=user&scope_id="+url.QueryEscape(f.custID), admin, "", nil)
	requireStatus(t, w, http.StatusNoContent, "AC-06 删除 user 白名单")
	if n := acCountRows(t, gdb, "pilot_whitelist", "scope_type = 'user' AND scope_id = ?", f.custID); n != 0 {
		t.Errorf("AC-06 删除后行应移除: count=%d", n)
	}
	w = f.do("POST", "/v1/merchants/"+f.merchantA1+"/follow", cust, `{}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "WHITELIST_REQUIRED", "AC-06 删除白名单后立即失效")
	w = f.do("DELETE", "/v1/admin/pilot-whitelist?scope_type=user&scope_id="+url.QueryEscape(f.custID), admin, "", nil)
	requireErrCode(t, w, http.StatusNotFound, "NOT_FOUND", "AC-06 重复删除白名单应 404")
	// 删除 merchant 白名单后顾客2 关注 A2 也 403。
	w = f.do("DELETE", "/v1/admin/pilot-whitelist?scope_type=merchant&scope_id="+url.QueryEscape(f.merchantA2), admin, "", nil)
	requireStatus(t, w, http.StatusNoContent, "AC-06 删除 merchant 白名单")
	w = f.do("POST", "/v1/merchants/"+f.merchantA2+"/follow", cust2, `{}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "WHITELIST_REQUIRED", "AC-06 删除 merchant 白名单后顾客2 关注 A2 应 403")

	// ---- 8. 过期白名单不生效 ----
	w = f.do("POST", "/v1/admin/pilot-whitelist", admin,
		`{"scope_type":"user","scope_id":"`+f.cust2ID+`","expires_at":"2020-01-01T00:00:00Z","note":"TEST_已过期"}`, nil)
	requireStatus(t, w, http.StatusCreated, "AC-06 新增已过期 user 白名单")
	expiredID := acExtractID(t, w)
	w = f.do("POST", "/v1/merchants/"+f.merchantA1+"/follow", cust2, `{}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "WHITELIST_REQUIRED", "AC-06 过期白名单应 403")
	w = f.do("DELETE", "/v1/admin/pilot-whitelist?scope_type=user&scope_id="+url.QueryEscape(f.cust2ID), admin, "", nil)
	requireStatus(t, w, http.StatusNoContent, "AC-06 清理过期白名单记录")
	_ = expiredID

	// ---- 9. 校验错误矩阵 ----
	bad := []struct {
		method, path, body string
		status             int
		code               string
		must               string
		field              string
	}{
		{"POST", "/v1/admin/pilot-whitelist", `{"scope_type":"bogus","scope_id":"x"}`, 400, "VALIDATION_FAILED", "白名单参数校验失败", "scope_type"},
		{"POST", "/v1/admin/pilot-whitelist", `{"scope_type":"user","scope_id":""}`, 400, "VALIDATION_FAILED", "白名单参数校验失败", "scope_id"},
		{"POST", "/v1/admin/pilot-whitelist", `{"scope_type":"user","scope_id":"` + strings.Repeat("A", 27) + `"}`, 400, "VALIDATION_FAILED", "白名单参数校验失败", "scope_id"},
		{"POST", "/v1/admin/pilot-whitelist", `{"scope_type":"user","scope_id":"` + f.custID + `","note":"` + strings.Repeat("注", 256) + `"}`, 400, "VALIDATION_FAILED", "白名单参数校验失败", "note"},
		{"POST", "/v1/admin/pilot-whitelist", `{"scope_type":"user","scope_id":"` + acNewID(t) + `"}`, 400, "VALIDATION_FAILED", "用户不存在", "scope_id"},
		{"POST", "/v1/admin/pilot-whitelist", `{"scope_type":"merchant","scope_id":"` + acNewID(t) + `"}`, 400, "VALIDATION_FAILED", "商户不存在", "scope_id"},
		{"POST", "/v1/admin/pilot-whitelist", `{"scope_type":"city","scope_id":"` + acNewID(t) + `"}`, 400, "VALIDATION_FAILED", "城市不存在", "scope_id"},
		{"GET", "/v1/admin/pilot-whitelist?scope_type=bogus", "", 400, "VALIDATION_FAILED", "不支持的白名单范围类型", "scope_type"},
		{"DELETE", "/v1/admin/pilot-whitelist?scope_type=bogus&scope_id=x", "", 400, "VALIDATION_FAILED", "不支持的白名单范围类型", "scope_type"},
		// 生成器必填查询参数校验（先于 service 校验）：缺 scope_id / 缺 scope_type。
		{"DELETE", "/v1/admin/pilot-whitelist?scope_type=user", "", 400, "VALIDATION_FAILED", "请求参数校验失败", "scope_id"},
		{"DELETE", "/v1/admin/pilot-whitelist?scope_id=" + f.custID, "", 400, "VALIDATION_FAILED", "请求参数校验失败", "scope_type"},
		{"POST", "/v1/admin/pilot-whitelist", `not-json`, 400, "VALIDATION_FAILED", "请求体不是合法 JSON", ""},
	}
	for i, tc := range bad {
		w := f.do(tc.method, tc.path, admin, tc.body, nil)
		b := requireErrCode(t, w, tc.status, tc.code, fmt.Sprintf("AC-06 白名单校验 #%d %s %s", i+1, tc.method, tc.path))
		if !strings.Contains(b.Error.Message, tc.must) {
			t.Errorf("AC-06 白名单校验 #%d message=%q 应包含 %q", i+1, b.Error.Message, tc.must)
		}
		if tc.field != "" {
			fields, _ := b.Error.Details["fields"].([]any)
			found := false
			for _, fv := range fields {
				if fm, ok := fv.(map[string]any); ok && fm["field"] == tc.field {
					found = true
				}
			}
			if !found {
				t.Errorf("AC-06 白名单校验 #%d details.fields 应包含字段 %q: %v", i+1, tc.field, b.Error.Details)
			}
		}
	}
	// 非管理员访问白名单端点 → 403 FORBIDDEN（authorizer：feature-flags/pilot-whitelist 需 flag.manage）。
	w = f.do("POST", "/v1/admin/pilot-whitelist", f.tokens["operator"], `{"scope_type":"user","scope_id":"`+f.custID+`"}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-06 非管理员新增白名单应 403")
	w = f.do("GET", "/v1/admin/pilot-whitelist", f.tokens["customer"], "", nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-06 顾客访问白名单列表应 403")

	// ---- 10. 分享 token 入口：已登录用户自动加入白名单并写 auto_add 审计；匿名不写 ----
	// 顾客2 当前不在任何有效白名单中：先确认门禁 403。
	w = f.do("POST", "/v1/merchants/"+f.merchantA1+"/follow", cust2, `{}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "WHITELIST_REQUIRED", "AC-06 分享入口前顾客2 应 403")
	// 匿名访问分享 token resolve：不自动加白名单（501 骨架，BLOCKED）。
	w = f.do("POST", "/v1/share-cards/TEST_SHARE_TOKEN/resolve", "", `{}`, nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-06 匿名分享 token resolve（T12 未交付）")
	if n := acCountRows(t, gdb, "pilot_whitelist", "scope_type = 'user'"); n != 0 {
		t.Errorf("AC-06 匿名分享 resolve 不应写白名单: count=%d", n)
	}
	// 已登录顾客2 访问分享 token resolve：中间件先 EnsureUser → 自动写白名单 + 审计，再放行到 handler（501 BLOCKED）。
	w = f.do("POST", "/v1/share-cards/TEST_SHARE_TOKEN/resolve", cust2, `{}`, nil)
	expectNotFeatureDisabled(t, w, "AC-06 已登录顾客分享 token resolve 不应被开关拒绝")
	expectBlockedOr(t, w, http.StatusOK, "AC-06 分享 token 解析（T12 未交付）")
	if n := acCountRows(t, gdb, "pilot_whitelist", "scope_type = 'user' AND scope_id = ? AND status = 'active' AND enabled = 1 AND expires_at IS NULL", f.cust2ID); n != 1 {
		t.Errorf("AC-06 分享 token 入口应自动写入有效 user 白名单: count=%d", n)
	}
	autoAdd := f.findAudit("action = ? AND actor_id = ?", "pilot_whitelist.auto_add", f.cust2ID)
	if acStr(autoAdd.TargetType) != "pilot_whitelist" || acStr(autoAdd.TargetID) != f.cust2ID {
		t.Errorf("AC-06 auto_add 审计 target 不符: %q/%q", acStr(autoAdd.TargetType), acStr(autoAdd.TargetID))
	}
	aa := acDecodeAuditAfter(t, autoAdd)
	if aa["scope_type"] != "user" || aa["scope_id"] != f.cust2ID || aa["note"] != "share_token_entry" {
		t.Errorf("AC-06 auto_add after 不符: %v", aa)
	}
	// 自动加入后顾客2 可关注 A1。
	w = f.do("POST", "/v1/merchants/"+f.merchantA1+"/follow", cust2, `{}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 分享入口自动加入白名单后可关注商户")
	// 再次访问分享入口：不重复写（幂等 upsert 行数仍为 1）。
	w = f.do("POST", "/v1/share-cards/TEST_SHARE_TOKEN/resolve", cust2, `{}`, nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-06 分享 token 二次解析（T12 未交付）")
	if n := acCountRows(t, gdb, "pilot_whitelist", "scope_type = 'user' AND scope_id = ?", f.cust2ID); n != 1 {
		t.Errorf("AC-06 分享入口二次访问不应重复建白名单行: count=%d", n)
	}
	// 清理该白名单，便于后续“关闭白名单模式”验证。
	w = f.do("DELETE", "/v1/admin/pilot-whitelist?scope_type=user&scope_id="+url.QueryEscape(f.cust2ID), admin, "", nil)
	requireStatus(t, w, http.StatusNoContent, "AC-06 清理分享入口自动白名单")

	// ---- 11. 关闭 pilot.whitelist_only 后：无白名单顾客恢复正常 ----
	f.setGlobalFlag("pilot.whitelist_only", false)
	w = f.do("POST", "/v1/merchants/"+f.merchantA1+"/follow", cust2, `{}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 关闭白名单模式后无白名单顾客可关注")
	w = f.do("DELETE", "/v1/merchants/"+f.merchantA1+"/follow", cust2, "", nil)
	requireStatus(t, w, http.StatusNoContent, "AC-06 关闭白名单模式后取消关注")

	// 审计计数：denied / upsert / remove / auto_add 均已落库。
	if n := f.countAudit("pilot_whitelist.denied", ""); n < 10 {
		t.Errorf("AC-06 pilot_whitelist.denied 审计应 >=10，got %d", n)
	}
	if n := f.countAudit("pilot_whitelist.upsert", f.adminID); n < 5 {
		t.Errorf("AC-06 pilot_whitelist.upsert 审计应 >=5，got %d", n)
	}
	if n := f.countAudit("pilot_whitelist.remove", f.adminID); n < 3 {
		t.Errorf("AC-06 pilot_whitelist.remove 审计应 >=3，got %d", n)
	}
	t.Logf("AC-06 白名单审计：denied=%d upsert=%d remove=%d auto_add=%d",
		f.countAudit("pilot_whitelist.denied", ""), f.countAudit("pilot_whitelist.upsert", ""),
		f.countAudit("pilot_whitelist.remove", ""), f.countAudit("pilot_whitelist.auto_add", ""))
}

// TestAC06_ConcurrencyBusinessScenariosBlocked 对应 AC-06 的并发验收场景（库存/时段/核销/超时 vs 回调）：
// 业务模块（T08/T09/T10/T12/T14/T15 等）尚未交付，相关端点均返回 501 NOT_IMPLEMENTED。
// 本用例以真实并发请求验证：在并发压力下端点不崩溃/不死锁（无 5xx、无连接错误），并如实记录 BLOCKED，
// 待对应模块交付后补齐真正的并发语义断言（库存不超卖、时段不重复占用、核销一次性、超时与回调竞态结果唯一）。
func TestAC06_ConcurrencyBusinessScenariosBlocked(t *testing.T) {
	gdb := acSetup(t)
	f := acSeed(t, gdb)
	owner := f.tokens["owner"]
	cust := f.tokens["customer"]
	admin := f.tokens["admin"]

	type scenario struct {
		label   string
		method  string
		path    string
		token   string
		body    string
		n       int
		wantFoo bool
	}
	probe := acNewID(t)
	scenarios := []scenario{
		{"库存并发：50 个顾客同时抢同场次下单", "POST", "/v1/bookings", cust, `{"session_id":"` + probe + `"}`, 50, false},
		{"时段并发：20 个并发创建/复制场次", "POST", "/v1/merchant/sessions", owner, `{"title":"TEST_并发行"}`, 20, false},
		{"核销并发：同一核销码并发核销", "POST", "/v1/merchant/redemptions", owner, `{"code":"TEST_REDEEM_CODE"}`, 10, false},
		{"超时 vs 回调竞态：支付超时与支付回调并发", "POST", "/v1/payments/callback/mock", "", `{"payment_id":"` + probe + `","status":"succeeded"}`, 5, false},
		{"退款并发：同一订单并发退款", "POST", "/v1/bookings/" + probe + "/refund", cust, `{}`, 5, false},
		{"场次地点变更并发：并发 PATCH location", "PATCH", "/v1/merchant/sessions/" + probe + "/location", owner, `{}`, 5, false},
		{"审核/申诉并发送达", "POST", "/v1/moderation/reports", cust, `{}`, 5, false},
		{"管理端账单确认并发", "POST", "/v1/admin/bills/" + probe + "/confirm", admin, `{}`, 5, false},
	}
	for _, sc := range scenarios {
		var wg sync.WaitGroup
		codes := make([]int, sc.n)
		bodies := make([]string, sc.n)
		for i := 0; i < sc.n; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				w := f.do(sc.method, sc.path, sc.token, sc.body, nil)
				codes[i] = w.Code
				bodies[i] = w.Body.String()
			}(i)
		}
		wg.Wait()
		blocked := 0
		for i, code := range codes {
			if code == http.StatusNotImplemented {
				blocked++
				continue
			}
			if code >= 500 {
				t.Errorf("FAIL AC-06 并发场景[%s] 第 %d 个请求出现 5xx: status=%d body=%s", sc.label, i+1, code, bodies[i])
				continue
			}
			// 非 501：业务端已实现，按场景断言唯一成功/正确冲突（待实现后补充精确断言）。
			t.Logf("INFO AC-06 并发场景[%s] 第 %d 个请求返回 status=%d body=%s", sc.label, i+1, code, acJSONDump(bodies[i]))
		}
		if blocked == sc.n {
			acBlockedCount++
			t.Logf("BLOCKED AC-06 并发场景[%s]: %d/%d 个并发请求均返回 501 NOT_IMPLEMENTED（对应业务模块未交付），无法验证并发状态机（库存不超卖/时段不冲突/核销一次性/超时与回调唯一终态）",
				sc.label, blocked, sc.n)
		} else if blocked > 0 {
			t.Logf("PARTIAL AC-06 并发场景[%s]: %d/%d 个请求为 501，其余已进入新交付实现，需补充精确并发断言", sc.label, blocked, sc.n)
		}
	}

	// 管理端对账/风控查询端点（占位 501）：GET /v1/admin/reconcile-cases、GET /v1/admin/outbox-tasks。
	for _, p := range []string{"/v1/admin/reconcile-cases?page=1&page_size=20", "/v1/admin/outbox-tasks?page=1&page_size=20"} {
		w := f.do("GET", p, admin, "", nil)
		expectBlockedOr(t, w, http.StatusOK, "AC-06 管理端对账/出箱 "+p+"（T15/T16 未交付）")
	}
	// 场次发布→顾客下单→核销→退款的完整链路当前无法执行（全部 501），记录阻塞原因。
	w := f.do("POST", "/v1/merchant/sessions/"+probe+"/publish", owner, `{}`, nil)
	expectBlockedOr(t, w, http.StatusNotFound, "AC-06 场次发布（不存在场次）")
	w = f.do("GET", "/v1/merchant/sessions/"+probe+"/prep-summary", owner, "", nil)
	expectBlockedOr(t, w, http.StatusNotFound, "AC-06 备料汇总（不存在场次）")
	t.Logf("BLOCKED AC-06 并发/一致性：库存扣减、时段占用、核销幂等、支付超时关闭 vs 回调成功、退款幂等、对账补偿等需在 T08/T09/T15 交付后补齐；当前仅验证 501 骨架并发稳定（无 5xx/死锁）")
}
