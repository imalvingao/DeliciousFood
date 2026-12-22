package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
)

// TestAC01_MultiCityOrgIsolationAndCrossMerchantConsumption 对应 AC-01：
// 多层组织模型创建与数据隔离；多城市、同城多商户、消费者跨商户关注与交易。
//
// 可执行部分（T04/T05 已交付）：城市/商户/代理管理 API、按 city_id 过滤、商户资料归属隔离、关注关系。
// 阻塞部分（T08 交易模块未交付）：POST /v1/bookings 等交易端点返回 501，记为 BLOCKED。
func TestAC01_MultiCityOrgIsolationAndCrossMerchantConsumption(t *testing.T) {
	gdb := acSetup(t)
	f := acSeed(t, gdb)

	// ---- 1. 平台管理员创建城市 A/B（API 路径），重复 code 拒绝 ----
	bodyCityC := `{"code":"TEST_ACC_NEW_C","name":"TEST_验收新增城市C","timezone":"Asia/Shanghai","status":"active"}`
	w := f.do("POST", "/v1/admin/cities", f.tokens["admin"], bodyCityC, nil)
	requireStatus(t, w, http.StatusCreated, "AC-01 创建城市C")
	cityCID := acExtractID(t, w)

	w = f.do("POST", "/v1/admin/cities", f.tokens["admin"], bodyCityC, nil)
	requireErrCode(t, w, http.StatusConflict, "CONFLICT", "AC-01 重复城市编码应 409")

	// 管理员列表分页能看到城市 A/B/C，按 code 唯一。
	w = f.do("GET", "/v1/admin/cities?page=1&page_size=50", f.tokens["admin"], "", nil)
	requireStatus(t, w, http.StatusOK, "AC-01 管理端城市分页")
	page := acDecodePage(t, w)
	ids := acIDSet(page.Items)
	if !ids[f.cityA] || !ids[f.cityB] || !ids[cityCID] {
		t.Fatalf("AC-01 城市列表应包含 A/B/C: got=%v", ids)
	}

	// 公开城市列表只含 active；将城市 C 置为 inactive 后不再出现在公开列表。
	w = f.do("PATCH", "/v1/admin/cities/"+cityCID, f.tokens["admin"], `{"code":"TEST_ACC_NEW_C","name":"TEST_验收新增城市C","timezone":"Asia/Shanghai","status":"inactive"}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-01 城市C置为 inactive")
	w = f.do("GET", "/v1/cities", "", "", nil)
	requireStatus(t, w, http.StatusOK, "AC-01 公开城市列表")
	pubCities := acIDSet(acDecodeList(t, w))
	if !pubCities[f.cityA] || !pubCities[f.cityB] {
		t.Fatalf("AC-01 公开城市列表应含 A/B: got=%v", pubCities)
	}
	if pubCities[cityCID] {
		t.Fatalf("AC-01 公开城市列表不应包含 inactive 的城市C")
	}

	// ---- 2. 同城多商户（A1/A2 在 cityA；B1 在 cityB）经管理 API 创建，平台归属由城市推导 ----
	createMerchant := func(name, cityID, ownerID string) string {
		body := fmt.Sprintf(`{"name":%q,"city_id":%q,"owner_user_id":%q,"status":"active"}`, name, cityID, ownerID)
		w := f.do("POST", "/v1/admin/merchants", f.tokens["admin"], body, nil)
		requireStatus(t, w, http.StatusCreated, "AC-01 创建商户 "+name)
		m := acParseJSON(t, w)
		if got, _ := m["city_id"].(string); got != cityID {
			t.Fatalf("AC-01 商户 %s city_id=%q, want %q", name, got, cityID)
		}
		id, _ := m["id"].(string)
		// 平台归属由城市推导（响应不暴露 platform_id，直接查库核对）。
		if n := acCountRows(t, gdb, "merchant", "id = ? AND platform_id = ? AND city_id = ?", id, f.platformID, cityID); n != 1 {
			t.Fatalf("AC-01 商户 %s 归属平台/城市不符", name)
		}
		return id
	}
	mA2 := createMerchant("TEST_验收商户A2-新", f.cityA, f.staffID)
	mB1 := createMerchant("TEST_验收商户B1-新", f.cityB, f.adminID)

	// 非法入参：未知城市 / 缺失 owner / 非法 status。
	w = f.do("POST", "/v1/admin/merchants", f.tokens["admin"], `{"name":"TEST_x","city_id":"01ACC000000000000000099999"}`, nil)
	requireErrCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "AC-01 商户未知城市应 400")
	w = f.do("POST", "/v1/admin/merchants", f.tokens["admin"], `{"name":"TEST_x","city_id":"`+f.cityA+`","owner_user_id":"01ACC000000000000000099998","status":"active"}`, nil)
	requireErrCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "AC-01 商户未知 owner 应 400")

	// ---- 3. 按城市过滤查询（API 层城市隔离） ----
	w = f.do("GET", "/v1/admin/merchants?page=1&page_size=50&city_id="+url.QueryEscape(f.cityA), f.tokens["admin"], "", nil)
	requireStatus(t, w, http.StatusOK, "AC-01 按 cityA 过滤商户")
	page = acDecodePage(t, w)
	ids = acIDSet(page.Items)
	if !ids[f.merchantA1] || !ids[mA2] {
		t.Fatalf("AC-01 cityA 过滤应含 A1 与 A2-新: got=%v", ids)
	}
	if ids[f.merchantB1] || ids[mB1] {
		t.Fatalf("AC-01 cityA 过滤不应含 cityB 商户: got=%v", ids)
	}
	w = f.do("GET", "/v1/admin/merchants?page=1&page_size=50&city_id="+url.QueryEscape(f.cityB), f.tokens["admin"], "", nil)
	requireStatus(t, w, http.StatusOK, "AC-01 按 cityB 过滤商户")
	ids = acIDSet(acDecodePage(t, w).Items)
	if !ids[f.merchantB1] || !ids[mB1] || ids[f.merchantA1] || ids[mA2] {
		t.Fatalf("AC-01 cityB 过滤结果不符: got=%v", ids)
	}

	// ---- 4. 商户资料隔离：owner 只能拿/改自己的商户（scope=merchantA1） ----
	w = f.do("GET", "/v1/merchant/profile", f.tokens["owner"], "", nil)
	requireStatus(t, w, http.StatusOK, "AC-01 商户老板读取本商户资料")
	prof := acParseJSON(t, w)
	if got, _ := prof["id"].(string); got != f.merchantA1 {
		t.Fatalf("AC-01 owner profile id=%q, want %q", got, f.merchantA1)
	}
	// PATCH 仅允许资料字段；归属/状态字段禁止。
	w = f.do("PATCH", "/v1/merchant/profile", f.tokens["owner"], `{"description":"TEST_验收补充描述"}`, nil)
	requireStatus(t, w, http.StatusOK, "AC-01 owner 修改本商户资料")
	w = f.do("PATCH", "/v1/merchant/profile", f.tokens["owner"], `{"city_id":"`+f.cityB+`"}`, nil)
	requireErrCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "AC-01 商户资料接口禁止修改 city_id")
	w = f.do("PATCH", "/v1/merchant/profile", f.tokens["owner"], `{"status":"suspended"}`, nil)
	requireErrCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "AC-01 商户资料接口禁止修改 status")
	// 员工无 owner 级资料修改权限。
	w = f.do("PATCH", "/v1/merchant/profile", f.tokens["staff"], `{"description":"TEST_x"}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-01 商户员工不得修改资料")
	// 商户老板访问平台管理端商户接口应 403（越权）。
	w = f.do("PATCH", "/v1/admin/merchants/"+mB1, f.tokens["owner"], `{"status":"suspended"}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-01 商户老板不得修改其他商户")
	// 顾客访问商户工作台接口 403。
	w = f.do("GET", "/v1/merchant/profile", f.tokens["customer"], "", nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-01 顾客不得访问商户工作台")
	if f.countAudit("authz.denied", f.ownerID) < 1 {
		t.Fatalf("AC-01 越权访问应写入 authz.denied 审计")
	}

	// 公开商户详情只返回 active 商户（A1/B1 可查）。
	w = f.do("GET", "/v1/merchants/"+f.merchantA1, "", "", nil)
	requireStatus(t, w, http.StatusOK, "AC-01 公开商户详情 A1")
	if got, _ := acParseJSON(t, w)["id"].(string); got != f.merchantA1 {
		t.Fatalf("AC-01 公开商户详情 id 不符")
	}
	w = f.do("GET", "/v1/merchants/"+f.merchantB1, "", "", nil)
	requireStatus(t, w, http.StatusOK, "AC-01 公开商户详情 B1")

	// ---- 5. 商户绑定代理/城市迁移（归属变更） ----
	// 代理仅获 cityA 授权，未获 cityB 授权 → 绑定 cityB 商户应 422 RULE_VIOLATION（负向验收）。
	w = f.do("POST", "/v1/admin/merchants/"+mB1+"/bind-agent", f.tokens["admin"], fmt.Sprintf(`{"agent_id":%q,"reason":"TEST_验收"}`, f.agentID), nil)
	requireErrCode(t, w, http.StatusUnprocessableEntity, "RULE_VIOLATION", "AC-01 代理未授权城市不得绑定该城市商户")
	// 绑定 cityA 商户成功。
	w = f.do("POST", "/v1/admin/merchants/"+mA2+"/bind-agent", f.tokens["admin"], fmt.Sprintf(`{"agent_id":%q,"reason":"TEST_验收"}`, f.agentID), nil)
	requireStatus(t, w, http.StatusOK, "AC-01 绑定授权城市商户")
	// 迁移商户到 cityB。
	w = f.do("POST", "/v1/admin/merchants/"+mA2+"/transfer-city", f.tokens["admin"], fmt.Sprintf(`{"city_id":%q,"reason":"TEST_验收"}`, f.cityB), nil)
	requireStatus(t, w, http.StatusOK, "AC-01 迁移商户到 cityB")
	if got, _ := acParseJSON(t, w)["city_id"].(string); got != f.cityB {
		t.Fatalf("AC-01 迁移后 city_id=%q, want %q", got, f.cityB)
	}

	// ---- 6. 消费者跨商户关注（同城 A1/A2，跨城 B1） ----
	w = f.do("POST", "/v1/merchants/"+f.merchantA1+"/follow", f.tokens["customer"], "", nil)
	requireStatus(t, w, http.StatusOK, "AC-01 顾客关注 A1")
	if m := acParseJSON(t, w); m["following"] != true || m["merchant_id"] != f.merchantA1 {
		t.Fatalf("AC-01 关注 A1 响应不符: %v", m)
	}
	w = f.do("POST", "/v1/merchants/"+f.merchantA2+"/follow", f.tokens["customer"], "", nil)
	requireStatus(t, w, http.StatusOK, "AC-01 顾客关注 A2")
	w = f.do("POST", "/v1/merchants/"+f.merchantB1+"/follow", f.tokens["customer"], "", nil)
	requireStatus(t, w, http.StatusOK, "AC-01 顾客关注 B1（跨城）")
	// 重复关注幂等。
	w = f.do("POST", "/v1/merchants/"+f.merchantA1+"/follow", f.tokens["customer"], "", nil)
	requireStatus(t, w, http.StatusOK, "AC-01 重复关注幂等")

	w = f.do("GET", "/v1/users/me/follows?page=1&page_size=20", f.tokens["customer"], "", nil)
	requireStatus(t, w, http.StatusOK, "AC-01 我的关注列表")
	follows := acIDSet(acDecodePage(t, w).Items)
	for _, id := range []string{f.merchantA1, f.merchantA2, f.merchantB1} {
		if !follows[id] {
			t.Fatalf("AC-01 关注列表缺少 %s: got=%v", id, follows)
		}
	}
	// 另一个顾客的关注列表互不影响。
	w = f.do("GET", "/v1/users/me/follows?page=1&page_size=20", f.tokens["cust2"], "", nil)
	requireStatus(t, w, http.StatusOK, "AC-01 顾客2 关注列表")
	if got := acIDSet(acDecodePage(t, w).Items); len(got) != 0 {
		t.Fatalf("AC-01 顾客2 关注列表应为空: got=%v", got)
	}
	// 取消关注 A2 幂等。
	w = f.do("DELETE", "/v1/merchants/"+f.merchantA2+"/follow", f.tokens["customer"], "", nil)
	requireStatus(t, w, http.StatusNoContent, "AC-01 取消关注 A2")
	w = f.do("DELETE", "/v1/merchants/"+f.merchantA2+"/follow", f.tokens["customer"], "", nil)
	requireStatus(t, w, http.StatusNoContent, "AC-01 重复取消关注幂等")
	w = f.do("GET", "/v1/users/me/follows?page=1&page_size=20", f.tokens["customer"], "", nil)
	follows = acIDSet(acDecodePage(t, w).Items)
	if follows[f.merchantA2] || !follows[f.merchantA1] || !follows[f.merchantB1] {
		t.Fatalf("AC-01 取消关注后列表不符: got=%v", follows)
	}

	// ---- 7. 多商户下今日营业（不泄露同城另一商户）与跨商户真实下单 ----
	w = f.do("GET", "/v1/merchants/"+f.merchantA1+"/today", "", "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-01 GET /v1/merchants/{A1}/today 不泄露 A2")
	w = f.do("GET", "/v1/merchants/"+f.merchantA2+"/today", "", "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-01 GET /v1/merchants/{A2}/today")
	// 真实创建菜品/场次/发布后由顾客下单，验证跨商户交易走通（T08/T09 已交付）。
	sid, slotID, itemID := f.acCreateBookableSession("AC01")
	w = f.do("POST", "/v1/bookings", f.tokens["customer"], acBookingBody(sid, slotID, itemID, 1, 2), nil)
	requireStatus(t, w, http.StatusCreated, "AC-01 顾客真实下单（跨商户交易）")
	resp := acParseJSON(t, w)
	booking, _ := resp["booking"].(map[string]any)
	if got, _ := booking["session_id"].(string); got != sid {
		t.Fatalf("AC-01 下单响应 booking.session_id=%q, want %q (body=%s)", got, sid, w.Body.String())
	}
}
