package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// TestAC13_BookingCancelLocationChangeAndSnapshot 对应 AC-13：
// 重复核销/超卖防护、迟到回调对账、取消营业/地点变更通知与快照保留。
//
// 可执行部分：
//   - 静态（契约/文档）：
//     路径 /v1/merchant/sessions/{id}/cancel（POST，取消营业）、/v1/merchant/sessions/{id}/location（PATCH，变更地点）存在；
//     SessionLocationRequest 含 address/lat/lng/reason 且 address 必填；
//     /v1/bookings/{id}/acknowledge-change、/cancel、/refund 存在；
//     RuleSnapshot 含 deposit_ratio_bp（0-10000，默认 2000=20%）、cancel_cutoff_hours（>=0，0 表示不设截止，默认 0）、
//     refund_policy_text、missed_policy_text、rule_version 且全部 required；
//     OpenAPI 中不得出现与“默认 20%/不设截止”相冲突的“固定 9.9/990”旧口径。
//   - 运行时（T05 权限/开关策略，真实 MySQL 测试库）：
//     owner 变更地点 / 取消营业到达 501 骨架（BLOCKED，T09/T10 未交付）；
//     顾客确认变更 / 取消订单 / 申请退款到达 501 骨架（BLOCKED）；
//     未登录访问上述接口 401 UNAUTHENTICATED；
//     商户员工(staff，仅 trade.redeem)操作 session 取消/变更地点 → 403 FORBIDDEN（需 session.edit）；
//     顾客调用商户端取消/变更地点 → 403 FORBIDDEN；
//     关闭 trade.booking：owner 变更地点/取消营业 bypass 开关（仍 403 FORBIDDEN 由权限先拒绝，故用 admin 不适用——
//     以 owner 在 trade.booking=false 时得到 501/200 而非 FEATURE_DISABLED 验证 bypass）；
//     关闭 trade.payment：顾客确认变更/取消/退款 bypass 开关（到达 501 骨架，不被 FEATURE_DISABLED 拒绝）。
//
// 阻塞部分（T09/T10 未交付）：
//
//	取消营业 → 未完成订单进入取消/退款流程、已核销订单不变、写通知记录；
//	地点变更后历史 booking.location_snapshot_json 保持原价、新 change_notice 记录前后值、顾客确认/拒绝；
//	重复核销 / 并发核销 ALREADY_REDEEMED 409、超时未支付释放库存/时段；
//	迟到支付回调对账 reconcile_case、幂等回调不重复入账；
//	提前通知取消全额退（无截止线）、开席后/爽约不退、商户取消/变更地点全退、定金口径 rule_snapshot 校验。
func TestAC13_BookingCancelLocationChangeAndSnapshot(t *testing.T) {
	spec := mustReadRepoFile(t, "services", "api", "openapi", "openapi.yaml")

	// ---- 1. 静态：路径与契约 ----
	for _, p := range []string{
		"  /v1/merchant/sessions/{id}/cancel:",
		"  /v1/merchant/sessions/{id}/location:",
		"  /v1/bookings/{id}/acknowledge-change:",
		"  /v1/bookings/{id}/cancel:",
		"  /v1/bookings/{id}/refund:",
		"  /v1/bookings/{id}/redeem:",
	} {
		if !strings.Contains(spec, p) {
			t.Errorf("AC-13 OpenAPI 缺少路径 %s", strings.TrimSpace(strings.TrimSuffix(p, ":")))
		}
	}
	if !strings.Contains(spec, "summary: 变更场次地点（保留历史快照并通知）") {
		t.Errorf("AC-13 /v1/merchant/sessions/{id}/location 摘要应说明保留历史快照并通知")
	}
	if !strings.Contains(spec, "summary: 取消营业场次（批量退款）") {
		t.Errorf("AC-13 /v1/merchant/sessions/{id}/cancel 摘要应说明取消营业批量退款")
	}
	if !strings.Contains(spec, "summary: 顾客确认地点/时间变更") {
		t.Errorf("AC-13 /v1/bookings/{id}/acknowledge-change 摘要应为顾客确认地点/时间变更")
	}

	locBlock := ac12SchemaBlock(t, spec, "    SessionLocationRequest:")
	for _, want := range []string{"address", "lat", "lng", "reason", "新地址", "变更原因"} {
		if !strings.Contains(locBlock, want) {
			t.Errorf("AC-13 SessionLocationRequest 缺少 %q", want)
		}
	}
	if !ac12BlockHasRequired(locBlock, "address") {
		t.Errorf("AC-13 SessionLocationRequest 应将 address 声明为 required")
	}

	// RuleSnapshot：定金/取消/退款/爽约口径固化在契约中（已确认口径：默认 20%、无截止线=0）。
	ruleBlock := ac12SchemaBlock(t, spec, "    RuleSnapshot:")
	for _, want := range []string{
		"deposit_ratio_bp", "默认 2000 = 20%", "maximum: 10000",
		"cancel_cutoff_hours", "0 表示不设截止，默认 0",
		"refund_policy_text", "missed_policy_text", "rule_version",
	} {
		if !strings.Contains(ruleBlock, want) {
			t.Errorf("AC-13 RuleSnapshot 缺少口径 %q", want)
		}
	}
	for _, req := range []string{"deposit_ratio_bp", "cancel_cutoff_hours", "refund_policy_text", "missed_policy_text", "rule_version"} {
		if !ac12BlockHasRequired(ruleBlock, req) {
			t.Errorf("AC-13 RuleSnapshot 应将 %s 声明为 required", req)
		}
	}
	// 旧口径不得出现。
	for _, old := range []string{"990 分", "990分", "9.9 元", "9.9元"} {
		if strings.Contains(spec, old) {
			t.Errorf("AC-13 OpenAPI 含旧口径 %q，不得作为验收口径", old)
		}
	}
	// 契约差距：快照/通知/对账相关字段/模型在 OpenAPI 中缺失 → 记录 GAP。
	for _, missing := range []string{"location_snapshot", "change_notice", "ReconcileCase", "notification"} {
		if !strings.Contains(spec, missing) {
			t.Logf("GAP AC-13: OpenAPI 契约缺少 %s（地点快照不可变/变更通知/迟到回调对账的对外契约待 T09/T10/T11 补齐）", missing)
		}
	}

	// ---- 2. 运行时：权限与开关（骨架 501 → BLOCKED） ----
	gdb := acSetup(t)
	f := acSeed(t, gdb)
	owner := f.tokens["owner"]
	staff := f.tokens["staff"]
	admin := f.tokens["admin"]
	cust := f.tokens["customer"]
	probe := acID(930)
	bodyLoc := `{"address":"TEST_验收新地点","lat":31.23,"lng":121.47,"reason":"TEST_验收变更地点"}`

	// 未登录 → 401
	for _, tc := range []struct{ method, path string }{
		{"PATCH", "/v1/merchant/sessions/" + probe + "/location"},
		{"POST", "/v1/merchant/sessions/" + probe + "/cancel"},
		{"POST", "/v1/bookings/" + probe + "/acknowledge-change"},
		{"POST", "/v1/bookings/" + probe + "/cancel"},
		{"POST", "/v1/bookings/" + probe + "/refund"},
	} {
		w := f.do(tc.method, tc.path, "", `{}`, nil)
		requireErrCode(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "AC-13 未登录 "+tc.method+" "+tc.path+" 应 401")
	}

	// 顾客调用商户端 → 403 FORBIDDEN
	w := f.do("PATCH", "/v1/merchant/sessions/"+probe+"/location", cust, bodyLoc, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-13 顾客调用变更地点应 403")
	w = f.do("POST", "/v1/merchant/sessions/"+probe+"/cancel", cust, `{"reason":"TEST_越权"}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-13 顾客调用取消营业应 403")

	// 商户员工 -> 403 FORBIDDEN（需要 session.edit，staff 仅有 trade.redeem）
	w = f.do("PATCH", "/v1/merchant/sessions/"+probe+"/location", staff, bodyLoc, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-13 商户员工变更地点应 403（需 session.edit）")
	w = f.do("POST", "/v1/merchant/sessions/"+probe+"/cancel", staff, `{"reason":"TEST_越权"}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-13 商户员工取消营业应 403（需 session.edit）")

	// owner 正常调用 → 到达 501 骨架（T09/T10 未交付 → BLOCKED）
	w = f.do("PATCH", "/v1/merchant/sessions/"+probe+"/location", owner, bodyLoc, nil)
	expectBlockedOr(t, w, http.StatusNotFound, "AC-13 owner 变更场次地点 PATCH /v1/merchant/sessions/{id}/location（T09/T10 未交付）")
	w = f.do("POST", "/v1/merchant/sessions/"+probe+"/cancel", owner, `{"reason":"TEST_取消营业"}`, nil)
	expectBlockedOr(t, w, http.StatusNotFound, "AC-13 owner 取消营业 POST /v1/merchant/sessions/{id}/cancel（T09/T10 未交付）")
	w = f.do("POST", "/v1/bookings/"+probe+"/acknowledge-change", cust, `{}`, nil)
	expectBlockedOr(t, w, http.StatusNotFound, "AC-13 顾客确认变更 POST /v1/bookings/{id}/acknowledge-change（T09 未交付）")
	w = f.do("POST", "/v1/bookings/"+probe+"/cancel", cust, `{"reason":"TEST_提前通知取消"}`, nil)
	expectBlockedOr(t, w, http.StatusNotFound, "AC-13 顾客取消订单 POST /v1/bookings/{id}/cancel（T09 未交付）")
	w = f.do("POST", "/v1/bookings/"+probe+"/refund", owner, `{"reason":"TEST_商户取消退款"}`, nil)
	expectBlockedOr(t, w, http.StatusNotFound, "AC-13 商户发起退款 POST /v1/bookings/{id}/refund（T09 未交付）")

	// 关闭 trade.booking：owner 变更地点/取消营业应 bypass 开关（不被 FEATURE_DISABLED 拒绝）
	f.setGlobalFlag("trade.booking", false)
	w = f.do("PATCH", "/v1/merchant/sessions/"+probe+"/location", owner, bodyLoc, nil)
	expectNotFeatureDisabled(t, w, "AC-13 关闭 trade.booking 后 PATCH location 应 bypass")
	expectBlockedOr(t, w, http.StatusNotFound, "AC-13 关闭 trade.booking 后 PATCH location bypass（T09/T10 未交付）")
	w = f.do("POST", "/v1/merchant/sessions/"+probe+"/cancel", owner, `{"reason":"TEST_取消营业"}`, nil)
	expectNotFeatureDisabled(t, w, "AC-13 关闭 trade.booking 后 POST session cancel 应 bypass")
	expectBlockedOr(t, w, http.StatusNotFound, "AC-13 关闭 trade.booking 后 POST session cancel bypass（T09/T10 未交付）")

	// 关闭 trade.booking 时 staff 仍 403 FORBIDDEN（权限先于开关）
	w = f.do("PATCH", "/v1/merchant/sessions/"+probe+"/location", staff, bodyLoc, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-13 关闭开关时 staff 变更地点仍应 403")
	// 关闭 trade.booking 时 owner 新建场次（无 bypass）应 403 FEATURE_DISABLED。
	w = f.do("POST", "/v1/merchant/sessions", owner, `{"title":"TEST_场次"}`, nil)
	expectFeatureDisabled(t, w, "trade.booking", "AC-13 关闭 trade.booking 后 POST /v1/merchant/sessions 应 403")
	f.setGlobalFlag("trade.booking", true)

	// 关闭 trade.payment：顾客确认变更/取消/退款 bypass
	f.setGlobalFlag("trade.payment", false)
	w = f.do("POST", "/v1/bookings/"+probe+"/acknowledge-change", cust, `{}`, nil)
	expectNotFeatureDisabled(t, w, "AC-13 关闭 trade.payment 后 acknowledge-change 应 bypass")
	expectBlockedOr(t, w, http.StatusNotFound, "AC-13 关闭 trade.payment 后 acknowledge-change bypass（T09 未交付）")
	w = f.do("POST", "/v1/bookings/"+probe+"/cancel", cust, `{"reason":"TEST_提前通知取消"}`, nil)
	expectNotFeatureDisabled(t, w, "AC-13 关闭 trade.payment 后 booking cancel 应 bypass")
	expectBlockedOr(t, w, http.StatusNotFound, "AC-13 关闭 trade.payment 后 booking cancel bypass（T09 未交付）")
	w = f.do("POST", "/v1/bookings/"+probe+"/refund", owner, `{"reason":"TEST_商户取消退款"}`, nil)
	expectNotFeatureDisabled(t, w, "AC-13 关闭 trade.payment 后 booking refund 应 bypass")
	expectBlockedOr(t, w, http.StatusNotFound, "AC-13 关闭 trade.payment 后 booking refund bypass（T09 未交付）")
	// 关闭 trade.payment 时顾客下单（无 bypass）应 403 FEATURE_DISABLED。
	w = f.do("POST", "/v1/bookings", cust, `{"session_id":"`+acNewID(t)+`"}`, nil)
	expectFeatureDisabled(t, w, "trade.payment", "AC-13 关闭 trade.payment 后 POST /v1/bookings 应 403")
	f.setGlobalFlag("trade.payment", true)

	// 关闭 pilot 后 admin 无业务端点关联；此用例不重复 pilot 断言。
	_ = admin

	// ---- 3. 领域表与业务断言（T09/T10 未交付 → GAP/BLOCKED） ----
	for _, tbl := range []string{"business_session", "booking", "redemption", "payment", "refund", "reconcile_case"} {
		if !acTableExists(t, gdb, tbl) {
			t.Logf("GAP AC-13: 领域表 %s 尚未创建（T09/T10 未交付）", tbl)
		}
	}
	t.Logf("BLOCKED AC-13: 取消营业批量退款/通知记录、地点变更 booking.location_snapshot_json 不可变与 change_notice 前后值、重复/并发核销 ALREADY_REDEEMED、超时未支付释放库存时段、迟到支付回调对账 reconcile_case、提前通知全额退/开席后爽约不退/商户取消全退 —— 依赖 T09/T10（当前内部模块为骨架 501）")
}
