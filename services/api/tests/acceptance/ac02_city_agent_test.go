package acceptance

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
)

// TestAC02_CityAgentAuthorizationAndFeatureGates 对应 AC-02：
// 模拟城市代理招募、入驻、培训、维护、服务工单、业绩账单、结算登记；平台可收回授权。
//
// 可执行部分（T04/T05）：代理创建、城市授权/收回、city_agent 角色授予/撤销（要求先有有效代理城市授权）、
// 授权收回后同一 token 访问 /v1/agent/* 立即 403 FORBIDDEN（agent_city_inactive）、
// city_agent.enabled / agent_revenue.enabled / city_official_account.enabled 三层开关与审计留痕。
// 阻塞部分（T07~T12 业务模块未交付）：leads/training/inspection/tickets/revenue/settlement 端点 501，记为 BLOCKED。
func TestAC02_CityAgentAuthorizationAndFeatureGates(t *testing.T) {
	gdb := acSetup(t)
	f := acSeed(t, gdb)

	// 新建一个无任何授权的用户，作为新建代理的关联用户。
	newUserID := acID(41)
	acMustExec(t, gdb, `INSERT INTO user (id, status, display_name, created_at, updated_at) VALUES (?, 'active', 'TEST_验收新代理用户', ?, ?)`, newUserID, time.Now().UTC(), time.Now().UTC())
	newAgentToken := "TEST_ACC_TOK_NEW_AGENT"
	acIssueToken(t, gdb, newUserID, newAgentToken, "admin")

	// ---- 1. 创建代理（API）→ 初始 CityIds 为空 ----
	w := f.do("POST", "/v1/admin/agents", f.tokens["admin"], fmt.Sprintf(`{"name":"TEST_验收代理新","user_id":%q,"contact_name":"TEST_联系人","contact_phone":"TEST_13800000000","status":"active"}`, newUserID), nil)
	requireStatus(t, w, http.StatusCreated, "AC-02 创建代理")
	agentObj := acParseJSON(t, w)
	newAgentID, _ := agentObj["id"].(string)
	if newAgentID == "" {
		t.Fatalf("AC-02 创建代理响应缺少 id: %s", w.Body.String())
	}
	if cids, ok := agentObj["city_ids"].([]any); ok && len(cids) != 0 {
		t.Fatalf("AC-02 新代理不应已有城市授权: %v", cids)
	}
	// 关联用户不存在 → 400；未知角色/字段校验。
	w = f.do("POST", "/v1/admin/agents", f.tokens["admin"], `{"name":"TEST_x","user_id":"01ACC000000000000000099997"}`, nil)
	requireErrCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "AC-02 代理关联用户不存在应 400")

	// ---- 2. 角色授权前置条件：必须先有该城市的有效代理授权 ----
	grantBody := func(role, scopeType, scopeID string) string {
		return fmt.Sprintf(`{"user_id":%q,"role":%q,"scope_type":%q,"scope_id":%q,"reason":"TEST_验收授权"}`, newUserID, role, scopeType, scopeID)
	}
	w = f.do("POST", "/v1/admin/role-grants", f.tokens["admin"], grantBody(authz.RoleCityAgent, authz.ScopeCity, f.cityB), nil)
	requireErrCode(t, w, http.StatusUnprocessableEntity, "RULE_VIOLATION", "AC-02 无代理城市授权时不得授予 city_agent")

	// 授予 cityB 代理城市授权（valid_from 早于现在，保证有效）。
	validFrom := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	w = f.do("POST", "/v1/admin/agents/"+newAgentID+"/cities", f.tokens["admin"], fmt.Sprintf(`{"city_id":%q,"valid_from":%q}`, f.cityB, validFrom), nil)
	requireStatus(t, w, http.StatusOK, "AC-02 授予代理城市授权")
	if cids, ok := acParseJSON(t, w)["city_ids"].([]any); !ok || len(cids) != 1 || cids[0] != f.cityB {
		t.Fatalf("AC-02 城市授权后 city_ids 不符: %s", w.Body.String())
	}

	// 再次授予角色 → 201。
	w = f.do("POST", "/v1/admin/role-grants", f.tokens["admin"], grantBody(authz.RoleCityAgent, authz.ScopeCity, f.cityB), nil)
	requireStatus(t, w, http.StatusCreated, "AC-02 授予 city_agent 角色")
	grantID := acExtractID(t, w)
	if f.countAudit("role_grant.grant", f.adminID) < 1 {
		t.Fatalf("AC-02 角色授予应写入审计 role_grant.grant")
	}
	// 重复授予 → 409。
	w = f.do("POST", "/v1/admin/role-grants", f.tokens["admin"], grantBody(authz.RoleCityAgent, authz.ScopeCity, f.cityB), nil)
	requireErrCode(t, w, http.StatusConflict, "CONFLICT", "AC-02 重复授予应 409")

	// ---- 3. 开关关闭（默认 city_agent.enabled=false）→ 403 FEATURE_DISABLED（授权通过后才到开关） ----
	w = f.do("GET", "/v1/agent/dashboard", newAgentToken, "", nil)
	expectFeatureDisabled(t, w, "city_agent.enabled", "AC-02 city_agent 开关关闭时代理接口 403")
	if row := f.findAudit("action = ? AND actor_id = ?", "feature_flag.denied", newUserID); row == nil {
		t.Fatalf("AC-02 开关拒绝应写审计 feature_flag.denied")
	} else {
		after := acDecodeAuditAfter(t, row)
		if after["feature_key"] != "city_agent.enabled" {
			t.Fatalf("AC-02 feature_flag.denied feature_key=%v, want city_agent.enabled", after["feature_key"])
		}
		if acStr(row.TargetID) != "GET /v1/agent/dashboard" {
			t.Fatalf("AC-02 feature_flag.denied target_id=%q", acStr(row.TargetID))
		}
	}

	// 非代理角色即使开关打开也被 authz 拒绝（越权矩阵）：商户老板/顾客 → 403 FORBIDDEN。
	w = f.do("GET", "/v1/agent/dashboard", f.tokens["owner"], "", nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-02 商户老板访问代理接口应 403")
	w = f.do("GET", "/v1/agent/dashboard", f.tokens["customer"], "", nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-02 顾客访问代理接口应 403")
	if f.countAudit("authz.denied", f.ownerID) < 1 {
		t.Fatalf("AC-02 越权应写 authz.denied 审计")
	}

	// 打开 city_agent.enabled → 代理接口放行到骨架（501 BLOCKED）；城市运营也可访问。
	flags := f.setGlobalFlag("city_agent.enabled", true)
	if flags.Enabled != true || flags.FeatureKey != "city_agent.enabled" {
		t.Fatalf("AC-02 开启 city_agent.enabled 响应不符: %+v", flags)
	}
	w = f.do("GET", "/v1/agent/dashboard", newAgentToken, "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-02 代理仪表盘（T11 未交付）")
	w = f.do("GET", "/v1/agent/dashboard", f.tokens["operator"], "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-02 城市运营访问代理仪表盘（T11 未交付）")

	// ---- 4. 平台收回角色授权：同一 token 立即 403 ----
	w = f.do("POST", "/v1/admin/role-grants/"+grantID+"/revoke", f.tokens["admin"], `{"reason":"TEST_验收收回授权"}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-02 撤销角色授权")
	if f.countAudit("role_grant.revoke", f.adminID) < 1 {
		t.Fatalf("AC-02 撤销角色应写审计 role_grant.revoke")
	}
	w = f.do("GET", "/v1/agent/dashboard", newAgentToken, "", nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-02 撤销角色后同一 token 访问代理接口应 403")
	// 已撤销再撤销 → 409。
	w = f.do("POST", "/v1/admin/role-grants/"+grantID+"/revoke", f.tokens["admin"], `{"reason":"TEST_重复撤销"}`, nil)
	requireErrCode(t, w, http.StatusConflict, "CONFLICT", "AC-02 重复撤销应 409")
	// 空原因 → 400。
	w = f.do("POST", "/v1/admin/role-grants/"+grantID+"/revoke", f.tokens["admin"], `{"reason":""}`, nil)
	requireErrCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "AC-02 撤销原因必填")

	// 重新授予角色 → 恢复访问（501）。
	w = f.do("POST", "/v1/admin/role-grants", f.tokens["admin"], grantBody(authz.RoleCityAgent, authz.ScopeCity, f.cityB), nil)
	requireStatus(t, w, http.StatusCreated, "AC-02 重新授予 city_agent")
	w = f.do("GET", "/v1/agent/dashboard", newAgentToken, "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-02 重新授权后代理仪表盘（T11 未交付）")

	// ---- 5. 平台收回代理城市授权 → 同一 token 立即 403（reason=agent_city_inactive） ----
	w = f.do("DELETE", "/v1/admin/agents/"+newAgentID+"/cities/"+f.cityB, f.tokens["admin"], "", nil)
	requireStatus(t, w, http.StatusNoContent, "AC-02 收回代理城市授权")
	w = f.do("GET", "/v1/agent/dashboard", newAgentToken, "", nil)
	b := requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-02 收回城市授权后访问代理接口应 403")
	// 拒绝原因记录在审计 after_json（reason=agent_city_inactive）。
	row := f.findAudit("action = ? AND actor_id = ?", "authz.denied", newUserID)
	after := acDecodeAuditAfter(t, row)
	if after["reason"] != "agent_city_inactive" {
		t.Fatalf("AC-02 收回城市授权后拒绝原因=%v, want agent_city_inactive (body=%s)", after["reason"], w.Body.String())
	}
	if acStr(row.TargetID) != "GET /v1/agent/dashboard" {
		t.Fatalf("AC-02 authz.denied target_id=%q", acStr(row.TargetID))
	}
	_ = b
	// 恢复城市授权 → 又可用。
	w = f.do("POST", "/v1/admin/agents/"+newAgentID+"/cities", f.tokens["admin"], fmt.Sprintf(`{"city_id":%q,"valid_from":%q}`, f.cityB, validFrom), nil)
	requireStatus(t, w, http.StatusOK, "AC-02 重新授予代理城市")
	w = f.do("GET", "/v1/agent/dashboard", newAgentToken, "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-02 再次恢复代理访问（T11 未交付）")

	// ---- 6. 额外开关：agent_revenue.enabled 与 city_official_account.enabled ----
	w = f.do("GET", "/v1/agent/revenue", newAgentToken, "", nil)
	expectFeatureDisabled(t, w, "agent_revenue.enabled", "AC-02 agent_revenue 未开启时业绩接口 403")
	w = f.do("POST", "/v1/agent/revenue/settlement-requests", newAgentToken, `{}`, nil)
	expectFeatureDisabled(t, w, "agent_revenue.enabled", "AC-02 agent_revenue 未开启时结算申请 403")
	f.setGlobalFlag("agent_revenue.enabled", true)
	w = f.do("GET", "/v1/agent/revenue", newAgentToken, "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-02 代理业绩账单")
	w = f.do("POST", "/v1/agent/revenue/settlement-requests", newAgentToken,
		fmt.Sprintf(`{"city_id":%q,"merchant_id":%q,"amount_fen":660,"note":"TEST_结算登记"}`, f.cityB, f.merchantB1), nil)
	requireStatus(t, w, http.StatusCreated, "AC-02 代理结算登记")
	// 账本金额口径：净到账服务费 × ratio_bp / 10000 由 T15 集成测试 TestT15AgentRevenue 覆盖。
	t.Logf("AC-02 代理结算登记已返回 201；账本金额口径（净到账服务费×ratio_bp/10000）由 T15 集成测试覆盖")

	f.setGlobalFlag("city_official_account.enabled", false)
	w = f.do("GET", "/v1/agent/channel-accounts", newAgentToken, "", nil)
	expectFeatureDisabled(t, w, "city_official_account.enabled", "AC-02 城市官方账号开关未开启时 403")
	f.setGlobalFlag("city_official_account.enabled", true)
	w = f.do("GET", "/v1/agent/channel-accounts", newAgentToken, "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-02 代理渠道账号（T13 未交付）")

	// 主开关关闭时即使额外开关打开也拒绝，且 feature_key 为主开关。
	f.setGlobalFlag("city_agent.enabled", false)
	w = f.do("GET", "/v1/agent/channel-accounts", newAgentToken, "", nil)
	expectFeatureDisabled(t, w, "city_agent.enabled", "AC-02 city_agent 主开关关闭优先拒绝")

	// ---- 7. 代理全业务链路（招募→培训→巡检→工单）真实接口 ----
	f.setGlobalFlag("city_agent.enabled", true)
	f.setGlobalFlag("agent_revenue.enabled", true)
	for _, ep := range []struct {
		method, path, body, label string
		want                      int
	}{
		{"POST", "/v1/agent/leads", fmt.Sprintf(`{"name":"TEST_线索","city_id":%q}`, f.cityB), "招募线索", http.StatusCreated},
		{"GET", "/v1/agent/leads", "", "线索列表", http.StatusOK},
		{"POST", "/v1/agent/training-tasks", `{"title":"TEST_培训任务"}`, "培训任务", http.StatusCreated},
		{"POST", "/v1/agent/inspections", fmt.Sprintf(`{"merchant_id":%q}`, f.merchantB1), "巡检", http.StatusCreated},
		{"POST", "/v1/agent/service-tickets", fmt.Sprintf(`{"merchant_id":%q,"title":"TEST_服务工单","type":"support"}`, f.merchantB1), "服务工单", http.StatusCreated},
	} {
		w = f.do(ep.method, ep.path, newAgentToken, ep.body, nil)
		expectBlockedOr(t, w, ep.want, "AC-02 代理业务 "+ep.label)
	}
	// 平台可收回：已由第 4、5 步运行时验证。
}
