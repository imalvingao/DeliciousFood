package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
)

// TestAC06_MigrationsUpDownUpAndSchemaGuards 对应 AC-06 的“迁移 up→down→up（空库）+ 数据库约束守护”：
//   - 空库 up：15 张业务表 + bootstrap_marker + audit_log 追加触发器存在；迁移版本为 2。
//   - down：全部业务表被清理（空库状态）。
//   - 再 up：可重复执行且结构一致。
//   - 约束：audit_log 禁止 UPDATE/DELETE（触发器 SIGNAL 45000）；唯一键（城市编码、开关 scope+key、白名单 scope、
//     商户-顾客、身份 (provider,app_id,external_subject)、role_grant active_key、会话 token_hash）与 CHECK 约束生效。
func TestAC06_MigrationsUpDownUpAndSchemaGuards(t *testing.T) {
	allTables := []string{
		"platform", "city", "user", "agent", "merchant", "user_identity", "merchant_customer",
		"auth_session", "role_grant", "agent_city", "merchant_agent_binding", "feature_flag",
		"feature_flag_history", "pilot_whitelist", "audit_log",
	}
	assertSchema := func(phase string, want bool) {
		t.Helper()
		gdb := acOpenDB(t)
		for _, tbl := range append([]string{"bootstrap_marker"}, allTables...) {
			if got := acTableExists(t, gdb, tbl); got != want {
				t.Errorf("AC-06 迁移 %s：表 %s 存在=%v, want %v", phase, tbl, got, want)
			}
		}
		wantTrig := map[string]bool{
			"trg_audit_log_no_update": want,
			"trg_audit_log_no_delete": want,
		}
		if !want {
			wantTrig = map[string]bool{}
		}
		for _, trig := range []string{"trg_audit_log_no_update", "trg_audit_log_no_delete"} {
			if got := acTriggerExists(t, gdb, trig); got != wantTrig[trig] {
				t.Errorf("AC-06 迁移 %s：触发器 %s 存在=%v, want %v", phase, trig, got, wantTrig[trig])
			}
		}
	}

	// 基线：先恢复到干净迁移态（表全清 + 从零 up 到最新）。
	acResetSchema(t)
	assertSchema("基线 up", true)
	// 清理本用例写入的测试夹具，保证后续用例可重复运行。
	defer acResetSchema(t)

	// down 回空库。
	acWithMigrator(t, func(m *db.Migrator) {
		if err := m.Down(); err != nil {
			t.Fatalf("AC-06 初始 down 失败: %v", err)
		}
		v, dirty, ok, err := m.Version()
		if err != nil {
			t.Fatalf("AC-06 读取迁移版本失败: %v", err)
		}
		if ok || dirty || v != 0 {
			t.Errorf("AC-06 空库版本应为无记录/非 dirty，got version=%d dirty=%v ok=%v", v, dirty, ok)
		}
	})
	assertSchema("down 后空库", false)

	// 空库 up（第 1 次）。
	acWithMigrator(t, func(m *db.Migrator) {
		if err := m.Up(); err != nil {
			t.Fatalf("AC-06 空库 up 失败: %v", err)
		}
		v, dirty, ok, err := m.Version()
		if err != nil {
			t.Fatalf("AC-06 读取迁移版本失败: %v", err)
		}
		if !ok || dirty || v != 9 {
			t.Errorf("AC-06 up 后版本应为 9 且非 dirty，got version=%d dirty=%v ok=%v", v, dirty, ok)
		}
		// 幂等：再次 Up 不报错。
		if err := m.Up(); err != nil {
			t.Errorf("AC-06 重复 up 应幂等无错: %v", err)
		}
	})
	assertSchema("up 第 1 次", true)

	// down → 空库；再 up → 结构一致（可重复）。
	acWithMigrator(t, func(m *db.Migrator) {
		if err := m.Down(); err != nil {
			t.Fatalf("AC-06 第 1 次 down 失败: %v", err)
		}
	})
	assertSchema("第 1 次 down 后", false)

	acWithMigrator(t, func(m *db.Migrator) {
		if err := m.Up(); err != nil {
			t.Fatalf("AC-06 第 2 次 up 失败: %v", err)
		}
	})
	assertSchema("第 2 次 up 后", true)

	// ---- 约束守护：基于新迁移库写入 fixture ----
	gdb := acOpenDB(t)
	f := acSeed(t, gdb)
	now := "2026-01-01 00:00:00.000"

	// 1) 城市编码在平台内唯一。
	_, err := gdb.Exec(`INSERT INTO city (id, platform_id, code, name, timezone, status, created_at, updated_at) VALUES (?, ?, 'TEST_ACC_CITY_A', 'TEST_重复编码', 'Asia/Shanghai', 'active', ?, ?)`,
		acNewID(t), f.platformID, now, now).Rows()
	if err == nil {
		t.Errorf("AC-06 重复 (platform_id, code) 应被唯一键拒绝")
	} else {
		t.Logf("AC-06 证据：重复城市编码被拒绝 err=%v", err)
	}

	// 2) feature_flag (scope_type, scope_id, feature_key) 唯一。
	acMustExec(t, gdb, `INSERT INTO feature_flag (id, scope_type, scope_id, feature_key, enabled, killed, config_version, created_at, updated_at) VALUES (?, 'city', ?, 'trade.payment', 1, 0, 1, ?, ?)`,
		acNewID(t), f.cityA, now, now)
	_, err = gdb.Exec(`INSERT INTO feature_flag (id, scope_type, scope_id, feature_key, enabled, killed, config_version, created_at, updated_at) VALUES (?, 'city', ?, 'trade.payment', 0, 0, 1, ?, ?)`,
		acNewID(t), f.cityA, now, now).Rows()
	if err == nil {
		t.Errorf("AC-06 重复 (scope_type, scope_id, feature_key) 应被唯一键拒绝")
	}

	// 3) pilot_whitelist (scope_type, scope_id) 唯一。
	acMustExec(t, gdb, `INSERT INTO pilot_whitelist (id, scope_type, scope_id, status, enabled, created_at, updated_at) VALUES (?, 'user', ?, 'active', 1, ?, ?)`,
		acNewID(t), f.custID, now, now)
	_, err = gdb.Exec(`INSERT INTO pilot_whitelist (id, scope_type, scope_id, status, enabled, created_at, updated_at) VALUES (?, 'user', ?, 'active', 1, ?, ?)`,
		acNewID(t), f.custID, now, now).Rows()
	if err == nil {
		t.Errorf("AC-06 重复白名单 (scope_type, scope_id) 应被唯一键拒绝")
	}

	// 4) merchant_customer (merchant_id, user_id) 唯一。
	acMustExec(t, gdb, `INSERT INTO merchant_customer (id, merchant_id, user_id, follow_status, created_at, updated_at) VALUES (?, ?, ?, 'followed', ?, ?)`,
		acNewID(t), f.merchantA1, f.custID, now, now)
	_, err = gdb.Exec(`INSERT INTO merchant_customer (id, merchant_id, user_id, follow_status, created_at, updated_at) VALUES (?, ?, ?, 'followed', ?, ?)`,
		acNewID(t), f.merchantA1, f.custID, now, now).Rows()
	if err == nil {
		t.Errorf("AC-06 重复 (merchant_id, user_id) 应被唯一键拒绝")
	}

	// 5) user_identity (provider, app_id, external_subject) 唯一。
	acMustExec(t, gdb, `INSERT INTO user_identity (id, user_id, provider, app_id, external_subject, created_at, updated_at) VALUES (?, ?, 'mock', '', 'TEST_subject', ?, ?)`,
		acNewID(t), f.custID, now, now)
	_, err = gdb.Exec(`INSERT INTO user_identity (id, user_id, provider, app_id, external_subject, created_at, updated_at) VALUES (?, ?, 'mock', '', 'TEST_subject', ?, ?)`,
		acNewID(t), f.cust2ID, now, now).Rows()
	if err == nil {
		t.Errorf("AC-06 重复身份 (provider, app_id, external_subject) 应被唯一键拒绝")
	}

	// 6) role_grant active_key：仅生效行唯一；撤销后可在同 scope 重新授予。
	_, err = gdb.Exec(`INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, granted_by, granted_at, created_at, updated_at) VALUES (?, ?, 'platform_admin', 'platform', '', 'active', ?, ?, ?, ?)`,
		acNewID(t), f.adminID, f.adminID, now, now, now).Rows()
	if err == nil {
		t.Errorf("AC-06 重复生效授权应被 active_key 唯一键拒绝")
	}
	acMustExec(t, gdb, `UPDATE role_grant SET status = 'revoked', revoked_at = ? WHERE id = ?`, now, acID(31))
	acMustExec(t, gdb, `INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, granted_by, granted_at, created_at, updated_at) VALUES (?, ?, 'platform_admin', 'platform', '', 'active', ?, ?, ?, ?)`,
		acNewID(t), f.adminID, f.adminID, now, now, now)
	// CHECK：platform 范围必须 scope_id=''；city 范围必须非空。
	_, err = gdb.Exec(`INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, granted_by, granted_at, created_at, updated_at) VALUES (?, ?, 'city_operator', 'city', '', 'active', ?, ?, ?, ?)`,
		acNewID(t), f.operatorID, f.adminID, now, now, now).Rows()
	if err == nil {
		t.Errorf("AC-06 city 授权 scope_id 为空应被 CHECK 拒绝")
	}

	// 7) auth_session token_hash 唯一。
	_, err = gdb.Exec(`INSERT INTO auth_session (id, user_id, token_hash, client_type, expires_at, created_at, updated_at) VALUES (?, ?, (SELECT token_hash FROM (SELECT token_hash FROM auth_session LIMIT 1) x), 'customer', ?, ?, ?)`,
		acNewID(t), f.custID, now, now, now).Rows()
	if err == nil {
		t.Errorf("AC-06 重复 token_hash 应被唯一键拒绝")
	}

	// 8) 审计日志仅追加：UPDATE/DELETE 被触发器拒绝。
	auditID := acNewID(t)
	acMustExec(t, gdb, `INSERT INTO audit_log (id, actor_type, action, target_type, target_id, created_at, updated_at) VALUES (?, 'system', 'TEST_audit_probe', 'probe', 'TEST_probe', ?, ?)`,
		auditID, now, now)
	err = gdb.Exec(`UPDATE audit_log SET action = 'TEST_tampered' WHERE id = ?`, auditID).Error
	if err == nil {
		t.Errorf("AC-06 audit_log UPDATE 应被触发器拒绝")
	} else if !strings.Contains(strings.ToLower(err.Error()), "append-only") {
		t.Errorf("AC-06 audit_log UPDATE 应返回 append-only 错误，got %v", err)
	}
	err = gdb.Exec(`DELETE FROM audit_log WHERE id = ?`, auditID).Error
	if err == nil {
		t.Errorf("AC-06 audit_log DELETE 应被触发器拒绝")
	} else if !strings.Contains(strings.ToLower(err.Error()), "append-only") {
		t.Errorf("AC-06 audit_log DELETE 应返回 append-only 错误，got %v", err)
	}
	if n := acCountRows(t, gdb, "audit_log", "id = ? AND action = 'TEST_audit_probe'", auditID); n != 1 {
		t.Errorf("AC-06 审计探针记录应仍存在 1 条，got %d", n)
	}

	// 9) CHECK：feature_flag 非法 scope_type 被拒绝。
	_, err = gdb.Exec(`INSERT INTO feature_flag (id, scope_type, scope_id, feature_key, enabled, killed, config_version, created_at, updated_at) VALUES (?, 'bogus', '', 'trade.payment', 1, 0, 1, ?, ?)`,
		acNewID(t), now, now).Rows()
	if err == nil {
		t.Errorf("AC-06 feature_flag 非法 scope_type 应被 CHECK 拒绝")
	}
}

// TestAC06_AuthzMatrixAndDenialOrder 对应 AC-06 的“越权矩阵全部 403/404”与 ACL 拒绝顺序：
// 401（未认证）→ 403 FORBIDDEN（角色/权限/范围不足）→ 403 FEATURE_DISABLED（功能开关）→ 403 WHITELIST_REQUIRED。
// 断言拒绝响应统一错误体、feature_key 明确，并写 authz.denied / feature_flag.denied 审计（含 reason/route/action）。
func TestAC06_AuthzMatrixAndDenialOrder(t *testing.T) {
	gdb := acSetup(t)
	f := acSeed(t, gdb)
	admin := f.tokens["admin"]

	// ---- 1. 未认证：受保护操作一律 401 UNAUTHENTICATED ----
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/v1/admin/feature-flags", ""},
		{"PUT", "/v1/admin/feature-flags", `{"scope_type":"global","feature_key":"trade.payment","enabled":false}`},
		{"GET", "/v1/agent/dashboard", ""},
		{"GET", "/v1/merchant/profile", ""},
		{"POST", "/v1/bookings", `{}`},
		{"GET", "/v1/bookings", ""},
		{"GET", "/v1/auth/me", ""},
		{"POST", "/v1/merchant/redemptions", `{}`},
		{"GET", "/v1/distribution-tasks", ""},
		{"POST", "/v1/ideas", `{}`},
	} {
		w := f.do(tc.method, tc.path, "", tc.body, nil)
		requireErrCode(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "AC-06 未认证 "+tc.method+" "+tc.path)
	}

	// ---- 2. 平台后台（/v1/admin/*）仅 platform_admin 可访问 ----
	adminProbes := []struct{ method, path, body string }{
		{"GET", "/v1/admin/feature-flags", ""},
		{"PUT", "/v1/admin/feature-flags", `{"scope_type":"global","feature_key":"trade.payment","enabled":false}`},
		{"GET", "/v1/admin/audit-logs", ""},
		{"POST", "/v1/admin/pilot-whitelist", `{"scope_type":"user","scope_id":"` + f.custID + `"}`},
		{"DELETE", "/v1/admin/pilot-whitelist?scope_type=user&scope_id=" + url.QueryEscape(f.custID), ""},
		{"GET", "/v1/admin/bills", ""},
		{"GET", "/v1/admin/agents", ""},
		{"POST", "/v1/admin/agents", `{}`},
		{"GET", "/v1/admin/role-grants", ""},
		{"GET", "/v1/admin/users", ""},
	}
	for _, role := range []string{"operator", "agent", "owner", "staff", "customer"} {
		for _, p := range adminProbes {
			w := f.do(p.method, p.path, f.tokens[role], p.body, nil)
			requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-06 "+role+" 访问管理端 "+p.method+" "+p.path)
		}
	}
	// 平台管理员自身可访问；越权审计记录 actor/role/route/权限点/reason。
	lastDeny := f.findAudit("action = ? AND actor_id = ?", "authz.denied", f.staffID)
	if lastDeny.TargetType == nil || *lastDeny.TargetType != "route" {
		t.Errorf("AC-06 authz.denied target_type 应为 route: got %v", acStr(lastDeny.TargetType))
	}
	if acStr(lastDeny.ActorRole) != "merchant_staff" {
		t.Errorf("AC-06 authz.denied actor_role=%q, want merchant_staff", acStr(lastDeny.ActorRole))
	}
	after := acDecodeAuditAfter(t, lastDeny)
	if after["reason"] != "no_grant" {
		t.Errorf("AC-06 authz.denied after.reason=%v, want no_grant (after=%v)", after["reason"], after)
	}
	if _, ok := after["permission"]; !ok {
		t.Errorf("AC-06 authz.denied after 应包含 permission 字段: %v", after)
	}
	if after["method"] == "" || after["route"] == "" {
		t.Errorf("AC-06 authz.denied after 应包含 method/route: %v", after)
	}
	w := f.do("GET", "/v1/admin/feature-flags?scope_type=global", admin, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-06 管理员查询开关列表")
	if list := acDecodeList(t, w); len(list) == 0 {
		t.Errorf("AC-06 管理员开关列表不应为空（至少含 pilot.whitelist_only 种子行）")
	}

	// ---- 3. 商户工作台（/v1/merchant/*）：角色、权限点、ownerOnly 规则 ----
	// 员工：可读所有 GET；写操作仅 trade.redeem 权限点；ownerOnly 写操作 FORBIDDEN。
	w = f.do("GET", "/v1/merchant/profile", f.tokens["staff"], "", nil)
	requireStatus(t, w, http.StatusOK, "AC-06 员工读取商户资料")
	w = f.do("PATCH", "/v1/merchant/profile", f.tokens["staff"], `{"description":"TEST_x"}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-06 员工改商户资料应 403（ownerOnly）")
	lastDeny = f.findAudit("action = ? AND actor_id = ?", "authz.denied", f.staffID)
	after = acDecodeAuditAfter(t, lastDeny)
	if acStr(lastDeny.TargetID) != "PATCH /v1/merchant/profile" || after["reason"] != "no_grant" {
		t.Errorf("AC-06 员工改资料拒绝审计不符: target=%q after=%v", acStr(lastDeny.TargetID), after)
	}
	// 员工写内容接口 → 403 且 reason=permission_missing（perm content.publish）。
	w = f.do("POST", "/v1/merchant/contents", f.tokens["staff"], `{}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-06 员工发内容应 403（缺 content.publish）")
	lastDeny = f.findAudit("action = ? AND actor_id = ? AND target_id = ?", "authz.denied", f.staffID, "POST /v1/merchant/contents")
	after = acDecodeAuditAfter(t, lastDeny)
	if after["reason"] != "permission_missing" || after["permission"] != "content.publish" {
		t.Errorf("AC-06 员工发内容拒绝审计不符: after=%v", after)
	}
	// 员工写场次（需 session.edit）→ 403；员工核销（trade.redeem 默认授予）→ 放行到 handler（501 骨架）。
	w = f.do("POST", "/v1/merchant/sessions", f.tokens["staff"], `{}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-06 员工开场次应 403（缺 session.edit）")
	w = f.do("POST", "/v1/merchant/redemptions", f.tokens["staff"], `{"booking_no":"TEST_REDEEM"}`, nil)
	expectHandlerReached(t, w, "AC-06 员工核销（默认 trade.redeem 授权，不存在的订单）", http.StatusOK, http.StatusNotFound)
	if w.Code == http.StatusForbidden {
		t.Errorf("AC-06 员工应具备默认 trade.redeem 权限，却被 403: %s", w.Body.String())
	}
	w = f.do("GET", "/v1/merchant/redemptions/lookup?code=TEST_REDEEM", f.tokens["staff"], "", nil)
	expectHandlerReached(t, w, "AC-06 员工核销查询（默认 trade.redeem，不存在的订单）", http.StatusOK, http.StatusNotFound)
	// 员工访问 ownerOnly 的渠道账号接口 → 403。
	w = f.do("POST", "/v1/merchant/channel-accounts", f.tokens["staff"], `{}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-06 员工写渠道账号应 403（ownerOnly）")
	// 顾客访问商户工作台 → 403 FORBIDDEN（authz 先于开关）。
	w = f.do("GET", "/v1/merchant/profile", f.tokens["customer"], "", nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-06 顾客访问商户工作台应 403")
	w = f.do("POST", "/v1/merchant/redemptions", f.tokens["customer"], `{}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-06 顾客调用核销应 403")
	// 商户老板访问平台管理端 → 403；管理员改商户 → 200。
	w = f.do("PATCH", "/v1/admin/merchants/"+f.merchantA1, f.tokens["owner"], `{"description":"TEST_越权"}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-06 商户老板改管理端商户应 403")
	w = f.do("PATCH", "/v1/admin/merchants/"+f.merchantA1, admin, `{"description":"TEST_管理端备注"}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 管理员改商户应 200")
	// 老板写本商户场次 → 放行到 handler 参数校验（trade.booking 默认开启）。
	w = f.do("POST", "/v1/merchant/sessions", f.tokens["owner"], `{}`, nil)
	expectHandlerReached(t, w, "AC-06 老板开场次（{} 参数校验）", http.StatusOK, http.StatusBadRequest)
	if w.Code == http.StatusForbidden {
		t.Errorf("AC-06 老板写本商户场次不应被 403: %s", w.Body.String())
	}

	// ---- 4. 城市代理/运营（/v1/agent/*）：授权通过但 city_agent.enabled 默认关闭 → 403 FEATURE_DISABLED ----
	for _, role := range []string{"agent", "operator", "admin"} {
		w := f.do("GET", "/v1/agent/dashboard", f.tokens[role], "", nil)
		expectFeatureDisabled(t, w, "city_agent.enabled", "AC-06 "+role+" 访问代理工作台（开关默认关闭）")
	}
	// 非代理/运营/管理员角色在授权层即被拒（403 FORBIDDEN，而非 FEATURE_DISABLED）。
	for _, role := range []string{"owner", "staff", "customer"} {
		w := f.do("GET", "/v1/agent/dashboard", f.tokens[role], "", nil)
		requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-06 "+role+" 访问代理工作台应 403 FORBIDDEN")
	}
	// 代理被拒时写入 feature_flag.denied 审计：feature_key/killed/method/route/action。
	lastFd := f.findAudit("action = ? AND actor_id = ?", "feature_flag.denied", f.agentID)
	fdAfter := acDecodeAuditAfter(t, lastFd)
	if fdAfter["feature_key"] != "city_agent.enabled" || fdAfter["killed"] != false ||
		fdAfter["method"] != "GET" || fdAfter["route"] != "/v1/agent/dashboard" || fdAfter["action"] != "read" {
		t.Errorf("AC-06 feature_flag.denied 审计不符: %v", fdAfter)
	}
	if acStr(lastFd.TargetID) != "GET /v1/agent/dashboard" || acStr(lastFd.ActorRole) != "city_agent" {
		t.Errorf("AC-06 feature_flag.denied target/role 不符: target=%q role=%q", acStr(lastFd.TargetID), acStr(lastFd.ActorRole))
	}

	f.setGlobalFlag("city_agent.enabled", true)
	for _, role := range []string{"agent", "operator", "admin"} {
		w := f.do("GET", "/v1/agent/dashboard", f.tokens[role], "", nil)
		expectBlockedOr(t, w, http.StatusOK, "AC-06 "+role+" 访问代理工作台（开关开启，T14 未交付）")
	}
	for _, role := range []string{"owner", "staff", "customer"} {
		w := f.do("GET", "/v1/agent/dashboard", f.tokens[role], "", nil)
		requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-06 "+role+" 即使开关开启也不得访问代理工作台")
	}
	// 代理城市授权失效 → 403 FORBIDDEN（reason=agent_city_inactive），在开关之前拒绝。
	acMustExec(t, gdb, `UPDATE agent_city SET status = 'revoked' WHERE id = ?`, acID(21))
	w = f.do("GET", "/v1/agent/dashboard", f.tokens["agent"], "", nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-06 代理城市授权失效应 403 FORBIDDEN")
	lastDeny = f.findAudit("action = ? AND actor_id = ?", "authz.denied", f.agentID)
	if reason := acDecodeAuditAfter(t, lastDeny)["reason"]; reason != "agent_city_inactive" {
		t.Errorf("AC-06 代理城市授权失效 reason=%v, want agent_city_inactive", reason)
	}
	acMustExec(t, gdb, `UPDATE agent_city SET status = 'active' WHERE id = ?`, acID(21))

	// ---- 5. 非 /v1/admin|/v1/agent|/v1/merchant 前缀：仅要求已认证会话，不按角色拒绝 ----
	w = f.do("POST", "/v1/bookings", f.tokens["customer"], `{"session_id":"`+acNewID(t)+`"}`, nil)
	expectHandlerReached(t, w, "AC-06 顾客下单（不完整/不存在场次）", http.StatusCreated, http.StatusBadRequest, http.StatusNotFound)
	if w.Code == http.StatusForbidden {
		t.Errorf("AC-06 顾客下单不应被 403: %s", w.Body.String())
	}
	w = f.do("GET", "/v1/bookings", f.tokens["customer"], "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-06 顾客订单列表（T08 未交付）")
	w = f.do("GET", "/v1/auth/me", f.tokens["customer"], "", nil)
	requireStatus(t, w, http.StatusOK, "AC-06 顾客读取自身会话")
	w = f.do("GET", "/v1/users/me/follows", f.tokens["customer"], "", nil)
	requireStatus(t, w, http.StatusOK, "AC-06 顾客读取关注列表")
	// 公开端点无需会话。
	for _, p := range []string{"/v1/cities", "/v1/channels", "/v1/content", "/v1/ideas"} {
		w := f.do("GET", p, "", "", nil)
		if w.Code == http.StatusUnauthorized || w.Code == http.StatusForbidden {
			t.Errorf("AC-06 公开端点 %s 不应要求认证: status=%d body=%s", p, w.Code, w.Body.String())
		}
	}
}

// TestAC06_FeatureFlagLifecycle 对应 AC-06 的“功能开关生命周期”：
// 写入按 scope 级 version 递增并写历史/审计；kill 一键全局关闭（最高优先级，仍写入审计）；rollback 按目标版本的 before 快照生成新版本；
// city/merchant 级覆盖仅作用于对应 scope；所有非法入参返回 400/404/409；所有写操作留 audit_log。
func TestAC06_FeatureFlagLifecycle(t *testing.T) {
	gdb := acSetup(t)
	f := acSeed(t, gdb)
	admin := f.tokens["admin"]

	// ---- 1. 更新：版本递增 + 历史快照 + 审计 ----
	w := f.putFlag("content.creation", false, "TEST_首次关闭")
	requireStatus(t, w, http.StatusOK, "AC-06 首次写入 content.creation=false")
	flag1 := acDecodeFlag(t, w)
	if flag1.ScopeType != "global" || flag1.ScopeID != "" || flag1.FeatureKey != "content.creation" || flag1.Enabled || flag1.Version != 1 {
		t.Errorf("AC-06 首次写入响应不符: %+v body=%s", flag1, w.Body.String())
	}
	if n := acCountRows(t, gdb, "feature_flag", "scope_type = 'platform' AND scope_id = '' AND feature_key = 'content.creation' AND enabled = 0 AND killed = 0 AND config_version = 1"); n != 1 {
		t.Errorf("AC-06 首次写入后 DB 行不符: count=%d", n)
	}
	w = f.putFlag("content.creation", true, "TEST_重新开启")
	requireStatus(t, w, http.StatusOK, "AC-06 二次写入 content.creation=true")
	flag2 := acDecodeFlag(t, w)
	if flag2.ID != flag1.ID || !flag2.Enabled || flag2.Version != 2 {
		t.Errorf("AC-06 二次写入应同 id、version=2、enabled=true: %+v (id1=%s)", flag2, flag1.ID)
	}
	// 历史：两条 update，第二条 before.enabled=false / after.enabled=true。
	w = f.do("GET", "/v1/admin/feature-flags/history?scope_type=global&feature_key=content.creation&page=1&page_size=50", admin, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-06 查询开关历史")
	hp := acDecodePage(t, w)
	if len(hp.Items) != 2 || hp.Total != 2 {
		t.Fatalf("AC-06 content.creation 历史应有 2 条: total=%d items=%d", hp.Total, len(hp.Items))
	}
	var v2 map[string]any
	for _, it := range hp.Items {
		if int(it["version"].(float64)) == 2 {
			v2 = it
		}
	}
	if v2 == nil {
		t.Fatalf("AC-06 历史缺少 version=2: %v", hp.Items)
	}
	if v2["action"] != "update" {
		t.Errorf("AC-06 历史 action=%v, want update", v2["action"])
	}
	oldV, _ := v2["old_value"].(map[string]any)
	newV, _ := v2["new_value"].(map[string]any)
	if oldV == nil || oldV["enabled"] != false || newV == nil || newV["enabled"] != true {
		t.Errorf("AC-06 历史 v2 快照不符: old=%v new=%v", oldV, newV)
	}
	if v2["changed_by"] != f.adminID || v2["reason"] != "TEST_重新开启" {
		t.Errorf("AC-06 历史 changed_by/reason 不符: changed_by=%v reason=%v", v2["changed_by"], v2["reason"])
	}
	// 创建版本 1 的 old_value 应为空（无 before）。
	for _, it := range hp.Items {
		if int(it["version"].(float64)) == 1 {
			if it["old_value"] != nil {
				t.Errorf("AC-06 版本 1 无 before 快照，old_value 应为 null: %v", it["old_value"])
			}
		}
	}
	// 审计：feature_flag.update 两条，target=flag id，actor=admin，scope=platform。
	if n := f.countAudit("feature_flag.update", f.adminID); n < 2 {
		t.Errorf("AC-06 feature_flag.update 审计应 >=2，got %d", n)
	}
	upd := f.findAudit("action = ? AND target_id = ?", "feature_flag.update", flag1.ID)
	if acStr(upd.ScopeType) != "platform" || acStr(upd.TargetType) != "feature_flag" {
		t.Errorf("AC-06 feature_flag.update 审计 scope/target 不符: scope=%q target=%q", acStr(upd.ScopeType), acStr(upd.TargetType))
	}
	updAfter := acDecodeAuditAfter(t, upd)
	if updAfter["enabled"] != true || updAfter["version"] != float64(2) {
		t.Errorf("AC-06 feature_flag.update after=%v", updAfter)
	}

	// ---- 2. kill：一键全局关闭（最高优先级）→ 路由 403 FEATURE_DISABLED + 审计 killed=true ----
	// 先确保 trade.payment 有平台行（v1），再 kill → v2。
	requireStatus(t, f.putFlag("trade.payment", true, "TEST_确保开启"), http.StatusOK, "AC-06 写入 trade.payment=true")
	w = f.do("POST", "/v1/admin/feature-flags/kill", admin, `{"feature_key":"trade.payment","reason":"TEST_紧急关闭"}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 kill trade.payment")
	killResp := acDecodeFlag(t, w)
	if killResp.FeatureKey != "trade.payment" || killResp.Version != 2 {
		t.Errorf("AC-06 kill 响应不符: %+v", killResp)
	}
	if n := acCountRows(t, gdb, "feature_flag", "scope_type = 'platform' AND feature_key = 'trade.payment' AND killed = 1 AND enabled = 1 AND config_version = 2"); n != 1 {
		t.Errorf("AC-06 kill 后 DB 应 killed=1 且保留 enabled=1、version=2: count=%d", n)
	}
	// 新下单 → 403 FEATURE_DISABLED trade.payment（即使 booking 开关开启）；并写 killed=true 审计。
	w = f.do("POST", "/v1/bookings", f.tokens["customer"], `{"session_id":"`+acNewID(t)+`"}`, nil)
	expectFeatureDisabled(t, w, "trade.payment", "AC-06 kill 后 POST /v1/bookings 应 403")
	lastFd := f.findAudit("action = ? AND actor_id = ?", "feature_flag.denied", f.custID)
	fdAfter := acDecodeAuditAfter(t, lastFd)
	if fdAfter["feature_key"] != "trade.payment" || fdAfter["killed"] != true || fdAfter["method"] != "POST" ||
		fdAfter["route"] != "/v1/bookings" || fdAfter["action"] != "write" {
		t.Errorf("AC-06 kill 后拒绝审计不符: %v", fdAfter)
	}
	// 权利保留动作（已有订单查询/取消/核销/退款）仍放行到 handler。
	for _, p := range []struct{ method, path string }{
		{"GET", "/v1/bookings"},
		{"GET", "/v1/bookings/" + acNewID(t)},
		{"POST", "/v1/bookings/" + acNewID(t) + "/cancel"},
		{"POST", "/v1/bookings/" + acNewID(t) + "/redeem"},
		{"POST", "/v1/bookings/" + acNewID(t) + "/refund"},
	} {
		w := f.do(p.method, p.path, f.tokens["customer"], `{}`, nil)
		expectNotFeatureDisabled(t, w, "AC-06 kill 后权利保留端点 "+p.method+" "+p.path)
	}
	// 未认证仍先 401（认证在开关之前）。
	w = f.do("POST", "/v1/bookings", "", `{}`, nil)
	requireErrCode(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "AC-06 开关关闭时未认证仍先 401")

	// ---- 3. rollback：回滚到 kill 之前版本（version 2 的 before）→ 恢复 enabled=true/killed=false，新版本 3 ----
	w = f.do("POST", "/v1/admin/feature-flags/"+killResp.ID+"/rollback", admin, `{"version":2,"reason":"TEST_回滚恢复"}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 回滚 trade.payment 到 v2")
	rb := acDecodeFlag(t, w)
	if rb.ID != killResp.ID || !rb.Enabled || rb.Version != 3 {
		t.Errorf("AC-06 回滚响应不符: %+v", rb)
	}
	if n := acCountRows(t, gdb, "feature_flag", "id = ? AND killed = 0 AND enabled = 1 AND config_version = 3", killResp.ID); n != 1 {
		t.Errorf("AC-06 回滚后 DB 应 killed=0/enabled=1/version=3: count=%d", n)
	}
	w = f.do("POST", "/v1/bookings", f.tokens["customer"], `{"session_id":"`+acNewID(t)+`"}`, nil)
	expectNotFeatureDisabled(t, w, "AC-06 回滚后 POST /v1/bookings 不再被开关拒绝")
	expectHandlerReached(t, w, "AC-06 回滚后下单（不完整/不存在场次）", http.StatusCreated, http.StatusBadRequest, http.StatusNotFound)
	// 回滚审计 + 历史 rollback 记录。
	rbAudit := f.findAudit("action = ? AND target_id = ?", "feature_flag.rollback", killResp.ID)
	if acDecodeAuditAfter(t, rbAudit)["version"] != float64(3) {
		t.Errorf("AC-06 feature_flag.rollback 审计 after=%v", acDecodeAuditAfter(t, rbAudit))
	}
	w = f.do("GET", "/v1/admin/feature-flags/history?scope_type=global&feature_key=trade.payment&page=1&page_size=50", admin, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-06 查询 trade.payment 历史")
	var sawRollback, sawKill bool
	for _, it := range acDecodePage(t, w).Items {
		if it["action"] == "rollback" {
			sawRollback = true
		}
		if it["action"] == "kill" {
			sawKill = true
		}
	}
	if !sawRollback || !sawKill {
		t.Errorf("AC-06 trade.payment 历史应包含 kill 与 rollback: rollback=%v kill=%v", sawRollback, sawKill)
	}
	// 回滚到无 before 的版本 1（首次创建）→ 409；version<1 → 400；不存在版本 → 404；不存在开关 → 404。
	w = f.do("POST", "/v1/admin/feature-flags/"+killResp.ID+"/rollback", admin, `{"version":1,"reason":"TEST_无快照"}`, nil)
	requireErrCode(t, w, http.StatusConflict, "CONFLICT", "AC-06 回滚到无 before 快照的版本应 409")
	w = f.do("POST", "/v1/admin/feature-flags/"+killResp.ID+"/rollback", admin, `{"version":0,"reason":"TEST_非法"}`, nil)
	requireErrCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "AC-06 回滚 version=0 应 400")
	w = f.do("POST", "/v1/admin/feature-flags/"+killResp.ID+"/rollback", admin, `{"version":999,"reason":"TEST_不存在"}`, nil)
	requireErrCode(t, w, http.StatusNotFound, "NOT_FOUND", "AC-06 回滚不存在版本应 404")
	w = f.do("POST", "/v1/admin/feature-flags/"+acNewID(t)+"/rollback", admin, `{"version":2,"reason":"TEST_不存在开关"}`, nil)
	requireErrCode(t, w, http.StatusNotFound, "NOT_FOUND", "AC-06 回滚不存在开关应 404")
	w = f.do("POST", "/v1/admin/feature-flags/"+killResp.ID+"/rollback", f.tokens["operator"], `{"version":2}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-06 非管理员回滚应 403")

	// 回滚 content.creation 到 v2：v2 的 before 快照是 v1 的 enabled=false（首次关闭），故生效 enabled=false。
	// 先再写一版 enabled=false（v3），然后回滚到 v2（restore v1 state enabled=false），生成新版本 4。
	w = f.putFlag("content.creation", false, "TEST_关闭")
	requireStatus(t, w, http.StatusOK, "AC-06 content.creation 关闭")
	w = f.do("POST", "/v1/admin/feature-flags/"+flag1.ID+"/rollback", admin, `{"version":2,"reason":"TEST_回滚到关闭态"}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 回滚 content.creation 到 v2 的 before（关闭态）")
	rb2 := acDecodeFlag(t, w)
	if rb2.Enabled || rb2.Version != 4 {
		t.Errorf("AC-06 content.creation 回滚结果应为 enabled=false version=4: %+v", rb2)
	}
	// content.creation 关闭时公开 GET /v1/content 为 bypass → 仍到 handler（501）；POST 被拒。
	w = f.do("GET", "/v1/content", "", "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-06 content.creation 关闭时公开内容列表（T11 未交付）")
	if w.Code == http.StatusForbidden {
		t.Errorf("AC-06 GET /v1/content 应 bypass 开关: %s", w.Body.String())
	}
	w = f.do("POST", "/v1/content", f.tokens["customer"], `{}`, nil)
	expectFeatureDisabled(t, w, "content.creation", "AC-06 content.creation 关闭时 POST /v1/content 应 403")

	// ---- 4. city / merchant 级覆盖：仅作用于对应 scope（经 FeatureGuard 按授权范围解析） ----
	w = f.do("PUT", "/v1/admin/feature-flags", admin,
		`{"scope_type":"city","scope_id":"`+f.cityA+`","feature_key":"trade.booking","enabled":false,"reason":"TEST_城市覆盖"}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 写入 city 级开关")
	cityFlag := acDecodeFlag(t, w)
	if cityFlag.ScopeType != "city" || cityFlag.ScopeID != f.cityA || cityFlag.Version != 1 {
		t.Errorf("AC-06 city 级开关响应不符: %+v", cityFlag)
	}
	w = f.do("GET", "/v1/admin/feature-flags?scope_type=city&scope_id="+url.QueryEscape(f.cityA), admin, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-06 查询 city 级开关列表")
	cityList := acDecodeList(t, w)
	if len(cityList) != 1 || cityList[0]["feature_key"] != "trade.booking" || cityList[0]["scope_id"] != f.cityA || cityList[0]["scope_type"] != "city" {
		t.Errorf("AC-06 city 级开关列表不符: %v", cityList)
	}
	// merchant A1 覆盖 trade.booking=false → owner（授权 scope=merchantA1）写场次被拒；GET 为 bypass 放行。
	w = f.do("PUT", "/v1/admin/feature-flags", admin,
		`{"scope_type":"merchant","scope_id":"`+f.merchantA1+`","feature_key":"trade.booking","enabled":false,"reason":"TEST_商户覆盖"}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 写入 merchant 级开关")
	mFlag := acDecodeFlag(t, w)
	if mFlag.ScopeType != "merchant" || mFlag.ScopeID != f.merchantA1 || mFlag.Version != 1 {
		t.Errorf("AC-06 merchant 级开关响应不符: %+v", mFlag)
	}
	w = f.do("POST", "/v1/merchant/sessions", f.tokens["owner"], `{}`, nil)
	expectFeatureDisabled(t, w, "trade.booking", "AC-06 merchantA1 覆盖关闭 trade.booking 后老板开场次应 403")
	lastFd = f.findAudit("action = ? AND actor_id = ?", "feature_flag.denied", f.ownerID)
	if acStr(lastFd.ScopeType) != "merchant" || acStr(lastFd.ScopeID) != f.merchantA1 {
		t.Errorf("AC-06 商户级开关拒绝审计 scope 应为 merchant/%s: got %q/%q", f.merchantA1, acStr(lastFd.ScopeType), acStr(lastFd.ScopeID))
	}
	w = f.do("GET", "/v1/merchant/sessions", f.tokens["owner"], "", nil)
	expectNotFeatureDisabled(t, w, "AC-06 商户级关闭 trade.booking 时 GET /v1/merchant/sessions 应 bypass")
	w = f.do("GET", "/v1/admin/feature-flags?scope_type=merchant&scope_id="+url.QueryEscape(f.merchantA1), admin, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-06 查询 merchant 级开关列表")
	mList := acDecodeList(t, w)
	if len(mList) != 1 || mList[0]["feature_key"] != "trade.booking" || mList[0]["scope_type"] != "merchant" || mList[0]["scope_id"] != f.merchantA1 {
		t.Errorf("AC-06 merchant 级开关列表不符: %v", mList)
	}
	// 清除 merchant 覆盖（重新开启）后恢复。
	w = f.do("PUT", "/v1/admin/feature-flags", admin,
		`{"scope_type":"merchant","scope_id":"`+f.merchantA1+`","feature_key":"trade.booking","enabled":true,"reason":"TEST_恢复"}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 恢复 merchant 级 trade.booking")
	if acDecodeFlag(t, w).Version != 2 {
		t.Errorf("AC-06 merchant 级恢复后 version 应为 2")
	}
	w = f.do("POST", "/v1/merchant/sessions", f.tokens["owner"], `{}`, nil)
	expectHandlerReached(t, w, "AC-06 恢复后老板开场次（{} 参数校验）", http.StatusOK, http.StatusBadRequest)
	if w.Code == http.StatusForbidden {
		t.Errorf("AC-06 merchant 级恢复后仍被开关拒绝: %s", w.Body.String())
	}

	// ---- 5. 校验与错误矩阵 ----
	badPut := []struct {
		body string
		code int
		must string
	}{
		{`{"scope_type":"bogus","feature_key":"trade.payment","enabled":true}`, 400, "不支持的开关范围类型"},
		{`{"scope_type":"global","scope_id":"` + f.cityA + `","feature_key":"trade.payment","enabled":true}`, 400, "global 范围不允许指定 scope_id"},
		{`{"scope_type":"city","feature_key":"trade.payment","enabled":true}`, 400, "该范围必须指定 scope_id"},
		{`{"scope_type":"city","scope_id":"` + strings.Repeat("A", 27) + `","feature_key":"trade.payment","enabled":true}`, 400, "scope_id 不合法"},
		{`{"scope_type":"global","feature_key":"","enabled":true}`, 400, "feature_key 不能为空"},
		{`{"scope_type":"global","feature_key":"not.a.real.key","enabled":true}`, 400, "未知的功能开关键"},
		{`{"scope_type":"global","feature_key":"trade.payment","enabled":true,"reason":"` + strings.Repeat("测", 256) + `"}`, 400, "原因长度不能超过 255 个字符"},
		{`{"scope_type":"city","scope_id":"` + acNewID(t) + `","feature_key":"trade.payment","enabled":true}`, 400, "城市不存在"},
		{`{"scope_type":"merchant","scope_id":"` + acNewID(t) + `","feature_key":"trade.payment","enabled":true}`, 400, "商户不存在"},
		{`not-json`, 400, "请求体不是合法 JSON"},
		{``, 400, "请求体不是合法 JSON"},
	}
	for i, tc := range badPut {
		w := f.do("PUT", "/v1/admin/feature-flags", admin, tc.body, nil)
		b := requireErrCode(t, w, tc.code, "VALIDATION_FAILED", fmt.Sprintf("AC-06 非法开关写入 #%d", i+1))
		if tc.must != "" && !strings.Contains(b.Error.Message, tc.must) {
			t.Errorf("AC-06 非法开关写入 #%d message=%q 应包含 %q", i+1, b.Error.Message, tc.must)
		}
	}
	// kill 未知键/空键/超长原因。
	w = f.do("POST", "/v1/admin/feature-flags/kill", admin, `{"feature_key":"not.a.real.key"}`, nil)
	requireErrCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "AC-06 kill 未知键应 400")
	w = f.do("POST", "/v1/admin/feature-flags/kill", admin, `{"feature_key":""}`, nil)
	requireErrCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "AC-06 kill 空键应 400")
	w = f.do("POST", "/v1/admin/feature-flags/kill", admin, `{"feature_key":"trade.payment","reason":"`+strings.Repeat("测", 256)+`"}`, nil)
	requireErrCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "AC-06 kill 超长原因应 400")
	// 列表/历史非法 scope_type。
	w = f.do("GET", "/v1/admin/feature-flags?scope_type=bogus", admin, "", nil)
	requireErrCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "AC-06 列表非法 scope_type 应 400")
	w = f.do("GET", "/v1/admin/feature-flags/history?scope_type=bogus", admin, "", nil)
	requireErrCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "AC-06 历史非法 scope_type 应 400")
	// kill 不存在行（从未写入的键 ai.city）→ 新建 killed 行（v1，无 before）。
	w = f.do("POST", "/v1/admin/feature-flags/kill", admin, `{"feature_key":"ai.city","reason":"TEST_首次即关闭"}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 kill 不存在的开关键（隐式创建 killed 行）")
	killNew := acDecodeFlag(t, w)
	if killNew.Version != 1 || killNew.Enabled {
		t.Errorf("AC-06 kill 新建行应为 v1/disabled: %+v", killNew)
	}
	if n := acCountRows(t, gdb, "feature_flag", "id = ? AND killed = 1 AND enabled = 0", killNew.ID); n != 1 {
		t.Errorf("AC-06 kill 新建行 DB 状态不符")
	}
	// 隐式创建行的 kill 历史记录了注册表默认状态作为 before，回滚 version=1 可恢复到默认（enabled=true, v2）。
	w = f.do("POST", "/v1/admin/feature-flags/"+killNew.ID+"/rollback", admin, `{"version":1,"reason":"TEST_恢复默认"}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-06 对隐式创建行回滚到默认状态")
	rbNew := acDecodeFlag(t, w)
	if !rbNew.Enabled || rbNew.Killed || rbNew.Version != 2 {
		t.Errorf("AC-06 隐式创建行回滚后应 enabled=true/killed=false/version=2: %+v", rbNew)
	}

	// ---- 6. 审计覆盖：update/kill/rollback 均有记录 ----
	if n := f.countAudit("feature_flag.kill", f.adminID); n < 2 {
		t.Errorf("AC-06 feature_flag.kill 审计应 >=2，got %d", n)
	}
	if n := f.countAudit("feature_flag.rollback", f.adminID); n < 2 {
		t.Errorf("AC-06 feature_flag.rollback 审计应 >=2，got %d", n)
	}
	if n := f.countAudit("feature_flag.update", f.adminID); n < 5 {
		t.Errorf("AC-06 feature_flag.update 审计应 >=5，got %d", n)
	}
}
