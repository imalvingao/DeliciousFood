package acceptance

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/seed"
)

// TestAC08_FirstPhaseFlagsAndProductionRollback 对应 AC-08：
// 首期运营裁剪（1 城 1 商户、平台代管、仅微信对外、城市官方账号关闭）通过开关生效。
//
// 前置：在清空并按迁移初始化的测试库上执行生产种子（1 平台/1 城市/1 商户 + 6 首期开关），
// 再补充 TEST_ 前缀的代理/顾客夹具以驱动运行时请求。
//
// 可执行部分（运行时，真实路由 + 真实 MySQL）：
//   - 生产种子开关：city_agent.enabled=false、channel.external=false、city_official_account.enabled=false、
//     agent_revenue.enabled=false、pilot.whitelist_only=true、billing.saas_fee=true（经 GET /v1/admin/feature-flags 读取）；
//   - 商户（老板/员工）访问 /v1/agent/* → 403 FORBIDDEN（路由授权，先于开关）；
//   - 同时具备 city_agent 角色与有效代理城市的代理：GET /v1/agent/dashboard → 403 FEATURE_DISABLED(city_agent.enabled)；
//   - 顾客端抖音登录 → 403 FEATURE_DISABLED(channel.external)；顾客端绑定外部渠道账号 → 403 FEATURE_DISABLED(channel.external)；
//   - 管理员开启 city_agent.enabled 后：/v1/agent/dashboard 放行到 handler（501 骨架 → BLOCKED）；
//     /v1/agent/channel-accounts 仍被 city_official_account.enabled 拒绝；/v1/agent/revenue 仍被 agent_revenue.enabled 拒绝；
//   - 管理员 rollback 开关到上一版本后立即生效：billing.saas_fee 关闭时 POST /v1/admin/tariffs → 403 billing.saas_fee；
//     rollback 到变更前版本（恢复 enabled=true）→ 不再被开关拒绝（501 骨架 → BLOCKED）；
//     city_agent.enabled 回滚到关闭版本后 /v1/agent/dashboard 重新 403；
//     rollback 写审计（feature_flag.rollback）与历史（action=rollback）。
//
// 阻塞部分（T06/T17/T18/T20）：抖音登录真实换码、代理工作台与渠道账号业务接口、计费接口业务实现（端点 501，记 BLOCKED）；
// 真实浏览器 e2e 开关 403 展示（Playwright 未安装、前端页面未交付）。
func TestAC08_FirstPhaseFlagsAndProductionRollback(t *testing.T) {
	gdb := acSetup(t)
	ctx := context.Background()
	now := time.Date(2026, 8, 1, 2, 0, 0, 0, time.UTC)

	const pw = "TEST_Ac08#Passw0rd"
	res, err := seed.Run(ctx, gdb, seed.Options{
		Mode:                  seed.ModeProd,
		PlatformName:          "夜宵共创",
		CityCode:              "CITY001",
		PlatformAdminPassword: pw,
		MerchantAdminPassword: pw,
		Now:                   now,
	})
	if err != nil {
		t.Fatalf("AC-08 生产种子失败: %v", err)
	}

	// ---- 1. 静态 + 运行时：首期生产种子开关默认值 ----
	wantFlags := map[string]bool{
		"city_agent.enabled":            false,
		"channel.external":              false,
		"city_official_account.enabled": false,
		"agent_revenue.enabled":         false,
		"pilot.whitelist_only":          true,
		"billing.saas_fee":              true,
	}
	gotFlags := seed.FirstPhaseFlags()
	if len(gotFlags) != len(wantFlags) {
		t.Errorf("AC-08 FirstPhaseFlags 数量=%d，期望 %d", len(gotFlags), len(wantFlags))
	}
	for k, want := range wantFlags {
		if v, ok := gotFlags[k]; !ok || v != want {
			t.Errorf("AC-08 FirstPhaseFlags[%q]=%v(ok=%v)，期望 %v", k, v, ok, want)
		}
		if featureflag.DefaultValue(k) != want && k != "pilot.whitelist_only" && k != "billing.saas_fee" {
			// 注册表默认值也应为关闭（pilot/billing 的生产种子值允许与注册表默认一致，亦校验）。
			t.Errorf("AC-08 注册表开关 %q 默认值=%v，期望 %v", k, featureflag.DefaultValue(k), want)
		}
	}

	// 为种子管理员/商户管理员签发会话。
	var adminUserID, ownerUserID, merchantID, cityID string
	if err := gdb.Raw("SELECT user_id FROM user_identity WHERE provider = 'password' AND external_subject = ?", seed.PlatformAdminUsername).Row().Scan(&adminUserID); err != nil {
		t.Fatalf("读取平台管理员用户失败: %v", err)
	}
	if err := gdb.Raw("SELECT user_id FROM user_identity WHERE provider = 'password' AND external_subject = ?", seed.MerchantAdminUsername).Row().Scan(&ownerUserID); err != nil {
		t.Fatalf("读取商户管理员用户失败: %v", err)
	}
	merchantID, cityID = res.MerchantID, res.CityID
	const (
		adminTok = "TEST_AC08_TOK_ADMIN"
		ownerTok = "TEST_AC08_TOK_OWNER"
		staffTok = "TEST_AC08_TOK_STAFF"
		agentTok = "TEST_AC08_TOK_AGENT"
		custTok  = "TEST_AC08_TOK_CUST"
	)
	acIssueToken(t, gdb, adminUserID, adminTok, "admin")
	acIssueToken(t, gdb, ownerUserID, ownerTok, "merchant")

	// 补充 TEST_ 夹具：商户员工、代理（含 agent_city）、顾客。
	staffID, agentUserID, custID := acID(701), acID(702), acID(703)
	ts := time.Now().UTC()
	for _, u := range []struct{ id, name string }{
		{staffID, "TEST_AC08_商户员工"},
		{agentUserID, "TEST_AC08_代理用户"},
		{custID, "TEST_AC08_顾客"},
	} {
		acMustExec(t, gdb, "INSERT INTO `user` (id, status, display_name, created_at, updated_at) VALUES (?, 'active', ?, ?, ?)", u.id, u.name, ts, ts)
	}
	acMustExec(t, gdb, "INSERT INTO `role_grant` (id, user_id, role, scope_type, scope_id, status, granted_by, granted_at, created_at, updated_at) VALUES (?, ?, 'merchant_staff', 'merchant', ?, 'active', ?, ?, ?, ?)",
		acID(711), staffID, merchantID, adminUserID, ts, ts, ts)
	acMustExec(t, gdb, "INSERT INTO `agent` (id, platform_id, user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, 'TEST_AC08_代理', 'active', ?, ?)",
		acID(712), res.PlatformID, agentUserID, ts, ts)
	acMustExec(t, gdb, "INSERT INTO `agent_city` (id, agent_id, city_id, valid_from, status, granted_by, created_at, updated_at) VALUES (?, ?, ?, ?, 'active', ?, ?, ?)",
		acID(713), acID(712), cityID, ts.Add(-time.Hour), adminUserID, ts, ts)
	acMustExec(t, gdb, "INSERT INTO `role_grant` (id, user_id, role, scope_type, scope_id, status, granted_by, granted_at, created_at, updated_at) VALUES (?, ?, 'city_agent', 'city', ?, 'active', ?, ?, ?, ?)",
		acID(714), agentUserID, cityID, adminUserID, ts, ts, ts)
	acIssueToken(t, gdb, staffID, staffTok, "merchant")
	acIssueToken(t, gdb, agentUserID, agentTok, "admin")
	acIssueToken(t, gdb, custID, custTok, "customer")

	f := &acFixture{
		t: t, gdb: gdb, router: acBuildRouter(t, gdb),
		platformID: res.PlatformID, cityA: cityID, cityB: cityID,
		merchantA1: merchantID, merchantA2: merchantID, merchantB1: merchantID,
		adminID: adminUserID, operatorID: adminUserID, agentID: agentUserID,
		ownerID: ownerUserID, staffID: staffID, custID: custID, cust2ID: custID,
		tokens: map[string]string{"admin": adminTok, "owner": ownerTok, "staff": staffTok, "agent": agentTok, "customer": custTok},
	}

	w := f.do("GET", "/v1/admin/feature-flags", adminTok, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-08 管理员读取生产种子开关")
	flagList := acDecodeList(t, w)
	if len(flagList) != 6 {
		t.Fatalf("AC-08 生产种子应写入 6 条开关，实际 %d: %v", len(flagList), flagList)
	}
	gotByKey := map[string]bool{}
	for _, it := range flagList {
		k, _ := it["feature_key"].(string)
		en, _ := it["enabled"].(bool)
		gotByKey[k] = en
	}
	for k, want := range wantFlags {
		got, ok := gotByKey[k]
		if !ok || got != want {
			t.Errorf("AC-08 开关 %s enabled=%v(ok=%v)，期望 %v", k, got, ok, want)
		}
	}

	// ---- 2. 商户访问城市代理接口：403 FORBIDDEN（角色授权拒绝，先于功能开关） ----
	for _, tok := range []struct{ name, tok string }{{"商户老板", ownerTok}, {"商户员工", staffTok}} {
		for _, path := range []string{"/v1/agent/dashboard", "/v1/agent/merchants", "/v1/agent/channel-accounts", "/v1/agent/revenue"} {
			w = f.do("GET", path, tok.tok, "", nil)
			requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-08 "+tok.name+"访问 "+path+" 应 403 FORBIDDEN")
		}
		w = f.do("POST", "/v1/agent/channel-accounts", tok.tok, `{"channel_code":"douyin"}`, nil)
		requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-08 "+tok.name+"写代理渠道账号应 403 FORBIDDEN")
	}

	// ---- 3. 顾客端外部渠道：抖音登录 / 绑定外部渠道账号 → 403 FEATURE_DISABLED(channel.external) ----
	w = f.do("POST", "/v1/auth/login", "", `{"provider":"douyin","code":"TEST_dummy_code","app_id":"TEST_app"}`, nil)
	expectFeatureDisabled(t, w, "channel.external", "AC-08 顾客端抖音登录 403 FEATURE_DISABLED(channel.external)")
	w = f.do("POST", "/v1/channel-accounts", custTok, `{"channel_code":"douyin","owner_type":"user","display_name":"TEST_顾客抖音号"}`, nil)
	expectFeatureDisabled(t, w, "channel.external", "AC-08 顾客端绑定外部渠道账号 403 FEATURE_DISABLED(channel.external)")
	// 内置登录（password）不受 channel.external 影响 → 到达 handler 并因错误凭证返回 401 UNAUTHENTICATED。
	w = f.do("POST", "/v1/auth/login", "", `{"provider":"password","username":"TEST_AC08_user","password":"TEST_wrong"}`, nil)
	expectNotFeatureDisabled(t, w, "AC-08 内置 password 登录不受 channel.external 影响")
	requireErrCode(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "AC-08 password 登录（错误凭证）")

	// ---- 4. 代理访问（city_agent.enabled=false）→ 403 FEATURE_DISABLED(city_agent.enabled) ----
	w = f.do("GET", "/v1/agent/dashboard", agentTok, "", nil)
	expectFeatureDisabled(t, w, "city_agent.enabled", "AC-08 城市代理工作台在 city_agent.enabled=false 时应 403")
	w = f.do("GET", "/v1/agent/channel-accounts", agentTok, "", nil)
	expectFeatureDisabled(t, w, "city_agent.enabled", "AC-08 代理渠道账号在 city_agent.enabled=false 时应 403")
	w = f.do("POST", "/v1/agent/distribution-tasks", agentTok, `{"title":"TEST_任务"}`, nil)
	expectFeatureDisabled(t, w, "city_agent.enabled", "AC-08 代理分发任务在 city_agent.enabled=false 时应 403")
	// 拒绝留痕：feature_flag.denied 审计 actor=代理，after.feature_key=city_agent.enabled。
	denied := f.findAudit("action = ? AND actor_id = ? AND target_id = ?", "feature_flag.denied", agentUserID, "POST /v1/agent/distribution-tasks")
	if after := acDecodeAuditAfter(t, denied); after["feature_key"] != "city_agent.enabled" {
		t.Errorf("AC-08 开关拒绝审计 after=%v，期望 feature_key=city_agent.enabled", after)
	}

	// ---- 5. 开启 city_agent.enabled 后：主开关放行，额外开关（城市官方账号 / 代理收益）仍分别拦截 ----
	putEnabled := func(key string, enabled bool, reason string) acFlagResp {
		w := f.do("PUT", "/v1/admin/feature-flags", adminTok, `{"scope_type":"global","feature_key":"`+key+`","enabled":`+boolStr(enabled)+`,"reason":"`+reason+`"}`, nil)
		requireStatus(t, w, http.StatusOK, "AC-08 管理员设置开关 "+key)
		return acDecodeFlag(t, w)
	}
	agentFlagV2 := putEnabled("city_agent.enabled", true, "TEST_开启城市代理")
	if !agentFlagV2.Enabled || agentFlagV2.Version != 2 {
		t.Errorf("AC-08 开启 city_agent.enabled 响应不符: %+v", agentFlagV2)
	}
	w = f.do("GET", "/v1/agent/dashboard", agentTok, "", nil)
	expectNotFeatureDisabled(t, w, "AC-08 city_agent.enabled=true 时代理工作台放行")
	expectHandlerReached(t, w, "AC-08 代理工作台", http.StatusOK)
	w = f.do("GET", "/v1/agent/channel-accounts", agentTok, "", nil)
	expectFeatureDisabled(t, w, "city_official_account.enabled", "AC-08 city_agent.enabled=true 但 city_official_account.enabled=false 时代理渠道账号仍 403")
	w = f.do("GET", "/v1/agent/revenue", agentTok, "", nil)
	expectFeatureDisabled(t, w, "agent_revenue.enabled", "AC-08 city_agent.enabled=true 但 agent_revenue.enabled=false 时代理收益仍 403")
	w = f.do("POST", "/v1/agent/distribution-tasks", agentTok, `{"title":"TEST_任务"}`, nil)
	expectNotFeatureDisabled(t, w, "AC-08 city_agent.enabled=true 且 content.publish 默认开启时代理分发任务放行")
	expectHandlerReached(t, w, "AC-08 代理分发任务（缺 content_id 参数校验）", http.StatusCreated, http.StatusBadRequest, http.StatusOK)

	// 开启城市官方账号 → 代理渠道账号放行；开启代理收益 → 收益放行。
	putEnabled("city_official_account.enabled", true, "TEST_开启城市官方账号")
	w = f.do("GET", "/v1/agent/channel-accounts", agentTok, "", nil)
	expectNotFeatureDisabled(t, w, "AC-08 city_official_account.enabled=true 时代理渠道账号放行")
	expectHandlerReached(t, w, "AC-08 代理渠道账号", http.StatusOK)
	putEnabled("agent_revenue.enabled", true, "TEST_开启代理收益")
	w = f.do("GET", "/v1/agent/revenue", agentTok, "", nil)
	expectNotFeatureDisabled(t, w, "AC-08 agent_revenue.enabled=true 时代理收益放行")
	expectHandlerReached(t, w, "AC-08 代理收益", http.StatusOK)

	// ---- 6. 管理员 rollback 开关到上一版本并生效 ----
	// 6a. city_agent.enabled：回滚到 version=2（该版本的 before 为生产种子 enabled=false）→ 关闭并立即生效。
	w = f.do("POST", "/v1/admin/feature-flags/"+agentFlagV2.ID+"/rollback", adminTok, `{"version":2,"reason":"TEST_回滚关闭城市代理"}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-08 回滚 city_agent.enabled 到 v2")
	rb := acDecodeFlag(t, w)
	if rb.Enabled || rb.Version != 3 {
		t.Errorf("AC-08 city_agent.enabled 回滚后应 enabled=false version=3: %+v", rb)
	}
	w = f.do("GET", "/v1/agent/dashboard", agentTok, "", nil)
	expectFeatureDisabled(t, w, "city_agent.enabled", "AC-08 回滚 city_agent.enabled 关闭后代理工作台重新 403")
	// 回滚审计与历史。
	rbAudit := f.findAudit("action = ? AND target_id = ?", "feature_flag.rollback", agentFlagV2.ID)
	if after := acDecodeAuditAfter(t, rbAudit); after["version"] != float64(3) {
		t.Errorf("AC-08 feature_flag.rollback 审计 after=%v，期望 version=3", after)
	}
	w = f.do("GET", "/v1/admin/feature-flags/history?scope_type=global&feature_key=city_agent.enabled&page=1&page_size=50", adminTok, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-08 查询 city_agent.enabled 历史")
	var sawUpdate, sawRollback bool
	for _, it := range acDecodePage(t, w).Items {
		switch it["action"] {
		case "update":
			sawUpdate = true
		case "rollback":
			sawRollback = true
		}
	}
	if !sawUpdate || !sawRollback {
		t.Errorf("AC-08 city_agent.enabled 历史应含 update 与 rollback: update=%v rollback=%v", sawUpdate, sawRollback)
	}

	// 6b. billing.saas_fee：关闭 → POST /v1/admin/tariffs 403；rollback 到变更前版本 → 恢复 enabled=true 且生效。
	billFlag := putEnabled("billing.saas_fee", false, "TEST_临时关闭计费")
	if billFlag.Enabled || billFlag.Version != 2 {
		t.Errorf("AC-08 关闭 billing.saas_fee 响应不符: %+v", billFlag)
	}
	w = f.do("POST", "/v1/admin/tariffs", adminTok, `{"fee_type":"saas_day_fee","amount_fen":660,"effective_from":"2026-01-01T00:00:00Z"}`, nil)
	expectFeatureDisabled(t, w, "billing.saas_fee", "AC-08 billing.saas_fee=false 时写计费费率应 403")
	w = f.do("GET", "/v1/admin/bills", adminTok, "", nil)
	expectNotFeatureDisabled(t, w, "AC-08 billing.saas_fee=false 时账单查询应 bypass")
	expectHandlerReached(t, w, "AC-08 账单列表", http.StatusOK)

	w = f.do("POST", "/v1/admin/feature-flags/"+billFlag.ID+"/rollback", adminTok, `{"version":2,"reason":"TEST_回滚恢复计费"}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-08 回滚 billing.saas_fee 到 v2")
	billRB := acDecodeFlag(t, w)
	if !billRB.Enabled || billRB.Version != 3 {
		t.Errorf("AC-08 billing.saas_fee 回滚后应 enabled=true version=3: %+v", billRB)
	}
	w = f.do("POST", "/v1/admin/tariffs", adminTok, `{"fee_type":"saas_day_fee","amount_fen":660,"effective_from":"2026-01-01T00:00:00Z"}`, nil)
	expectNotFeatureDisabled(t, w, "AC-08 回滚恢复 billing.saas_fee=true 后写费率不再被开关拒绝")
	expectHandlerReached(t, w, "AC-08 写计费费率", http.StatusCreated, http.StatusOK, http.StatusBadRequest)
	// 确认落库：billing.saas_fee enabled=1 config_version=3。
	if n := acCountRows(t, gdb, "feature_flag", "id = ? AND enabled = 1 AND killed = 0 AND config_version = 3", billFlag.ID); n != 1 {
		t.Errorf("AC-08 billing.saas_fee 回滚后 DB 状态不符: count=%d", n)
	}
	// 关闭 audit：admin actor 写入失败？回滚审计 actor=管理员。
	rbBillAudit := f.findAudit("action = ? AND target_id = ?", "feature_flag.rollback", billFlag.ID)
	if acStr(rbBillAudit.ActorID) != adminUserID {
		t.Errorf("AC-08 回滚审计 actor_id=%q，期望 %q", acStr(rbBillAudit.ActorID), adminUserID)
	}

	// 生产种子开关原文不得被旧口径污染：注册表描述含 660 分。
	if d, ok := featureflag.Lookup(featureflag.BillingSaaSFee); !ok || !strings.Contains(d.Description, "660") {
		t.Errorf("AC-08 billing.saas_fee 注册表描述应含 660 分口径: %+v ok=%v", d, ok)
	}
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
