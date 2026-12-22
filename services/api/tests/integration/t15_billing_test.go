package integration

import (
	"net/http"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
)

// TestT15EffectiveDayAndSettlement 覆盖 AC-11/AC-02：
//   - 无场次/无有效订单（未支付）/非已发布场次不计费；
//   - 多场次同日仅生成 1 条账单；金额 660 分、fee_type=saas_day_fee；
//   - 城市本地 00:10 前不结算、00:10 后结算昨日；重复结算幂等；
//   - 旧口径 990 分不出现；商户/平台账单查询与权限隔离。
func TestT15EffectiveDayAndSettlement(t *testing.T) {
	e := t15Setup(t)
	f := e.f
	gdb := e.gdb
	owner := f.tokens["owner"]

	const (
		day1 = "2026-02-01"
		day2 = "2026-02-02"
		day3 = "2026-02-03"
		day4 = "2026-02-04"
	)

	// 2026-02-01：同一商户同日 2 个已发布场次且各有已支付订单 → 仅应生成 1 条账单。
	s1 := e.newSessionOnDay(t, day1, 3800, 5, 5)
	e.createAndPay(t, s1, 1, "TEST_T15_BOOK_D1_S1")
	s2 := e.newSessionOnDay(t, day1, 3800, 5, 5)
	e.createAndPay(t, s2, 1, "TEST_T15_BOOK_D1_S2")

	// 2026-02-03：已发布场次 + 已支付订单 → 应生成账单。
	s3 := e.newSessionOnDay(t, day3, 3800, 5, 5)
	e.createAndPay(t, s3, 1, "TEST_T15_BOOK_D3")

	// 2026-02-04：场次发布并已支付，但场次随后被取消 → 非“已发布场次”不计费。
	s4 := e.newSessionOnDay(t, day4, 3800, 5, 5)
	e.createAndPay(t, s4, 1, "TEST_T15_BOOK_D4")
	mustExec(t, gdb, `UPDATE business_session SET status = 'cancelled' WHERE id = ?`, s4.ID)

	// 2026-02-02：已发布场次但订单未支付 → 无有效订单不计费（放在所有 outbox 执行之后创建）。
	sUnpaid := e.newSessionOnDay(t, day2, 3800, 5, 5)
	unpaid := e.createUnpaid(t, sUnpaid, 1, "TEST_T15_BOOK_D2_UNPAID")
	unpaidStatus := t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", unpaid.Booking.ID)
	if unpaidStatus == paymentBookingStatusPaid {
		t.Fatalf("未支付订单状态不应为 paid，实际 %s", unpaidStatus)
	}

	// 城市本地（Asia/Shanghai）2026-02-02 00:09 = 2026-02-01 16:09 UTC：未到 00:10，跳过结算。
	e.setClock(t, time.Date(2026, 2, 1, 16, 9, 0, 0, time.UTC))
	res := e.settle(t)
	if res.BillsCreated != 0 {
		t.Fatalf("00:09 不应生成账单，bills_created=%d", res.BillsCreated)
	}
	if res.CitiesSkipped < 1 {
		t.Fatalf("00:09 应至少跳过当前未到门限城市，result=%+v", res)
	}
	if got := t15BillCount(t, gdb, f.merchantID, ""); got != 0 {
		t.Fatalf("00:09 后账单总数应为 0，实际 %d", got)
	}

	// 2026-02-02 00:10 Asia/Shanghai = 2026-02-01 16:10 UTC：结算昨日 2026-02-01。
	e.setClock(t, time.Date(2026, 2, 1, 16, 10, 0, 0, time.UTC))
	res = e.settle(t)
	if res.BillsCreated != 1 || res.BillsExisting != 0 {
		t.Fatalf("02-01 结算首次应创建 1 条账单，result=%+v", res)
	}
	if res.MerchantsEvaluated != 1 {
		t.Fatalf("02-01 有效营业日商户数应为 1（多场次聚合），result=%+v", res)
	}
	if got := t15BillCount(t, gdb, f.merchantID, day1); got != 1 {
		t.Fatalf("营业日 %s 账单数应为 1，实际 %d", day1, got)
	}
	bill1ID, amount, payable, adjustment, status := t15BillByDay(t, gdb, f.merchantID, day1)
	if amount != 660 || payable != 660 || adjustment != 0 || status != "pending" {
		t.Fatalf("账单金额/状态不符: amount=%d payable=%d adjustment=%d status=%s", amount, payable, adjustment, status)
	}
	wantBillNo := "SDF-20260201-" + f.merchantID
	p := t15PagePath("/v1/admin/bills", "business_day", day1)
	w := f.do(t, "GET", p, f.tokens["admin"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "管理员查询 02-01 账单")
	page := t09Decode[t15BillPage](t, w, "管理员查询 02-01 账单")
	if page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("管理员账单列表应为 1 条，实际 total=%d items=%d", page.Total, len(page.Items))
	}
	item := page.Items[0]
	if item.ID != bill1ID || item.FeeType != "saas_day_fee" || item.AmountFen != 660 || t15DerefStr(item.BillNo) != wantBillNo {
		t.Fatalf("账单 DTO 不符: %+v", item)
	}
	if item.TariffVersion == nil || *item.TariffVersion != 1 {
		t.Fatalf("首期默认费率版本应为 1，实际 %v", item.TariffVersion)
	}
	if item.BusinessDay != day1 || item.Status != "pending" || item.CityID == nil || *item.CityID != f.cityID {
		t.Fatalf("账单 DTO 基础字段不符: %+v", item)
	}
	// 首期 660 分默认费率版本（惰性 seed）与审计。
	if got := t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM tariff_version WHERE platform_id = ? AND fee_type = 'saas_day_fee' AND version = 1 AND amount_fen = 660 AND ratio_bp = 0 AND status = 'active'", f.platformID); got != 1 {
		t.Fatalf("默认费率版本 v1(660 分, ratio 0, active) 应存在，count=%d", got)
	}
	if got := t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM service_day_bill WHERE amount_fen = 990"); got != 0 {
		t.Fatalf("旧口径 990 分账单不应出现，count=%d", got)
	}
	if got := t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM tariff_version WHERE amount_fen = 990"); got != 0 {
		t.Fatalf("旧口径 990 分费率不应出现，count=%d", got)
	}
	auditGen := t15AssertAudit(t, f, "bill.generated", bill1ID, "")
	if auditGen.ActorType != "system" {
		t.Errorf("bill.generated 审计应为系统事件，实际 actor_type=%s", auditGen.ActorType)
	}
	seenSeed := f.countAudit(t, "tariff.seeded", "")
	if seenSeed < 1 {
		t.Errorf("应有 tariff.seeded 审计，实际 %d", seenSeed)
	}
	genCountBefore := f.countAudit(t, "bill.generated", "")

	// 重复结算：同一营业日幂等，不新增账单与审计。
	res = e.settle(t)
	if res.BillsCreated != 0 || res.BillsExisting != 1 {
		t.Fatalf("重复结算应全部命中既有账单，result=%+v", res)
	}
	if got := t15BillCount(t, gdb, f.merchantID, day1); got != 1 {
		t.Fatalf("重复结算后账单数应仍为 1，实际 %d", got)
	}
	if got := f.countAudit(t, "bill.generated", ""); got != genCountBefore {
		t.Fatalf("重复结算不应新增 bill.generated 审计: before=%d after=%d", genCountBefore, got)
	}

	// 2026-02-03 00:10 Asia/Shanghai：仅未支付订单的 02-02 不计费。
	e.setClock(t, time.Date(2026, 2, 2, 16, 10, 0, 0, time.UTC))
	res = e.settle(t)
	if res.BillsCreated != 0 {
		t.Fatalf("02-02 仅有未支付订单不应计费，result=%+v", res)
	}
	if got := t15BillCount(t, gdb, f.merchantID, day2); got != 0 {
		t.Fatalf("02-02 不应有账单，实际 %d", got)
	}

	// 2026-02-04 00:10 Asia/Shanghai：结算 02-03 → 1 条账单。
	e.setClock(t, time.Date(2026, 2, 3, 16, 10, 0, 0, time.UTC))
	res = e.settle(t)
	if res.BillsCreated != 1 {
		t.Fatalf("02-03 应创建 1 条账单，result=%+v", res)
	}
	if got := t15BillCount(t, gdb, f.merchantID, day3); got != 1 {
		t.Fatalf("02-03 账单数应为 1，实际 %d", got)
	}

	// 2026-02-05 00:10 Asia/Shanghai：结算 02-04，场次已取消 → 不计费。
	e.setClock(t, time.Date(2026, 2, 4, 16, 10, 0, 0, time.UTC))
	res = e.settle(t)
	if res.BillsCreated != 0 {
		t.Fatalf("02-04 场次已取消不应计费，result=%+v", res)
	}
	if got := t15BillCount(t, gdb, f.merchantID, day4); got != 0 {
		t.Fatalf("02-04 不应有账单，实际 %d", got)
	}
	if got := t15BillCount(t, gdb, f.merchantID, ""); got != 2 {
		t.Fatalf("最终账单总数应为 2（02-01 与 02-03），实际 %d", got)
	}

	// ---- 商户端账单查询 ----
	w = f.do(t, "GET", "/v1/merchant/bills", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "商户账单列表")
	mpage := t09Decode[t15BillPage](t, w, "商户账单列表")
	if mpage.Total != 2 || len(mpage.Items) != 2 {
		t.Fatalf("商户账单应为 2 条，实际 total=%d", mpage.Total)
	}
	if mpage.Items[0].BusinessDay != day3 || mpage.Items[1].BusinessDay != day1 {
		t.Errorf("商户账单应按营业日倒序: got=%s,%s", mpage.Items[0].BusinessDay, mpage.Items[1].BusinessDay)
	}
	if mpage.Items[0].MerchantID != f.merchantID || mpage.Items[0].AmountFen != 660 {
		t.Errorf("商户账单条目不符: %+v", mpage.Items[0])
	}
	// 商户员工可读
	w = f.do(t, "GET", "/v1/merchant/bills", f.tokens["staff"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "商户员工账单列表")
	// 顾客不可访问商户账单
	w = f.do(t, "GET", "/v1/merchant/bills", f.tokens["customer"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客访问商户账单")
	// 区间过滤
	w = f.do(t, "GET", t15PagePath("/v1/merchant/bills", "from", "2026-02-02", "to", day3), owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "商户账单区间过滤")
	mpage = t09Decode[t15BillPage](t, w, "商户账单区间过滤")
	if mpage.Total != 1 || mpage.Items[0].BusinessDay != day3 {
		t.Errorf("区间过滤结果不符: total=%d items=%+v", mpage.Total, mpage.Items)
	}
	// from > to 参数校验
	w = f.do(t, "GET", t15PagePath("/v1/merchant/bills", "from", day3, "to", day1), owner, "", nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "商户账单非法区间")

	// ---- 平台端账单查询与权限 ----
	for _, tok := range []string{owner, f.tokens["operator"], f.tokens["agent"], f.tokens["customer"]} {
		w = f.do(t, "GET", "/v1/admin/bills", tok, "", nil)
		t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "非管理员访问平台账单列表")
	}
	w = f.do(t, "GET", "/v1/admin/bills", "", "", nil)
	t09ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "未登录访问平台账单列表")
	// 城市/商户/营业日过滤
	w = f.do(t, "GET", t15PagePath("/v1/admin/bills", "city_id", f.cityID, "merchant_id", f.merchantID, "business_day", day3), f.tokens["admin"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "管理员组合过滤账单")
	page = t09Decode[t15BillPage](t, w, "管理员组合过滤账单")
	if page.Total != 1 || page.Items[0].BusinessDay != day3 {
		t.Errorf("组合过滤结果不符: total=%d items=%+v", page.Total, page.Items)
	}
	w = f.do(t, "GET", t15PagePath("/v1/admin/bills", "city_id", f.city2ID), f.tokens["admin"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "管理员按其他城市过滤")
	page = t09Decode[t15BillPage](t, w, "管理员按其他城市过滤")
	if page.Total != 0 || len(page.Items) != 0 {
		t.Errorf("其他城市账单应为空，实际 total=%d", page.Total)
	}
}

const paymentBookingStatusPaid = "paid"

// TestT15CityTimezoneCutoff 覆盖 AC-11 时间与时区要点：
// 结算门限 00:10 与“昨日营业日”按城市时区计算（注入时钟）。
// 纽约 2026-02-02 00:09（2026-02-02 05:09 UTC）不结算；00:10（05:10 UTC）结算 2026-02-01。
func TestT15CityTimezoneCutoff(t *testing.T) {
	e := t15Setup(t)
	f := e.f
	gdb := e.gdb
	const day = "2026-02-01"

	sess := e.newSessionOnDay(t, day, 3800, 5, 5)
	e.createAndPay(t, sess, 1, "TEST_T15_TZ_BOOK")

	mustExec(t, gdb, `UPDATE city SET timezone = 'America/New_York' WHERE id = ?`, f.cityID)

	// 纽约本地 2026-02-02 00:09（EST=UTC-5）→ 05:09 UTC：city1 未到门限跳过（city2 仍 Asia/Shanghai 且已过门限）。
	e.setClock(t, time.Date(2026, 2, 2, 5, 9, 0, 0, time.UTC))
	res := e.settle(t)
	if res.CitiesTotal != 2 {
		t.Fatalf("启用城市数应为 2，实际 %d", res.CitiesTotal)
	}
	if res.CitiesSkipped != 1 || res.CitiesDue != 1 {
		t.Fatalf("纽约 00:09 应跳过 city1（1 跳过 / 1 到期），result=%+v", res)
	}
	if res.BillsCreated != 0 {
		t.Fatalf("纽约 00:09 不应生成账单，result=%+v", res)
	}
	if got := t15BillCount(t, gdb, f.merchantID, day); got != 0 {
		t.Fatalf("纽约 00:09 账单数应为 0，实际 %d", got)
	}

	// 纽约本地 2026-02-02 00:10 → 05:10 UTC：到期并结算昨日 2026-02-01。
	e.setClock(t, time.Date(2026, 2, 2, 5, 10, 0, 0, time.UTC))
	res = e.settle(t)
	if res.CitiesSkipped != 0 || res.CitiesDue != 2 {
		t.Fatalf("纽约 00:10 应两城均到期，result=%+v", res)
	}
	if res.BillsCreated != 1 {
		t.Fatalf("纽约 00:10 应生成 1 条账单，result=%+v", res)
	}
	if got := t15BillCount(t, gdb, f.merchantID, day); got != 1 {
		t.Fatalf("纽约 00:10 后 2026-02-01 账单数应为 1，实际 %d", got)
	}

	// 非法时区回退 Asia/Shanghai：不 panic 且按上海 00:10 判定。
	mustExec(t, gdb, `UPDATE city SET timezone = 'Invalid/Zone' WHERE id = ?`, f.cityID)
	e.setClock(t, time.Date(2026, 2, 3, 5, 9, 0, 0, time.UTC)) // 上海 13:09 已过门限
	res = e.settle(t)
	if res.CitiesDue != 2 {
		t.Fatalf("非法时区应回退 Asia/Shanghai 并按门限判定，result=%+v", res)
	}
}

// TestT15TariffManagementAndFlag 覆盖费率版本管理与 billing.saas_fee 开关：
//   - 仅平台管理员可管理；版本号递增、active 版本自动退役并写 effective_to；
//   - amount/ratio/status/fee_type 校验；禁止旧口径 990 分费率；
//   - 开关关闭：POST /v1/admin/tariffs 403 FEATURE_DISABLED，结算跳过计费；GET 列表仍可读（bypass）；
//   - 开关恢复后按当前 active 费率版本计费。
func TestT15TariffManagementAndFlag(t *testing.T) {
	e := t15Setup(t)
	f := e.f
	gdb := e.gdb
	admin := f.tokens["admin"]

	// 非管理员不可访问费率管理。
	for _, tok := range []string{f.tokens["owner"], f.tokens["operator"], f.tokens["agent"], f.tokens["customer"]} {
		w := f.do(t, "GET", "/v1/admin/tariffs", tok, "", nil)
		t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "非管理员查询费率")
		w = f.do(t, "POST", "/v1/admin/tariffs", tok, `{"fee_type":"saas_day_fee","amount_fen":660}`, nil)
		t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "非管理员创建费率")
	}

	w := f.do(t, "GET", "/v1/admin/tariffs", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "初始费率列表")
	list := t09Decode[[]t15Tariff](t, w, "初始费率列表")
	if len(list) != 0 {
		t.Fatalf("初始费率列表应为空，实际 %d", len(list))
	}

	// 创建 v1 active：660 分、ratio 2000。
	w = f.do(t, "POST", "/v1/admin/tariffs", admin, `{"fee_type":"saas_day_fee","amount_fen":660,"ratio_bp":2000,"status":"active"}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "创建费率 v1")
	v1 := t09Decode[t15Tariff](t, w, "创建费率 v1")
	if v1.Version != 1 || v1.AmountFen != 660 || v1.Status != "active" || v1.FeeType != "saas_day_fee" {
		t.Fatalf("费率 v1 不符: %+v", v1)
	}
	if v1.RatioBp == nil || *v1.RatioBp != 2000 || v1.EffectiveFrom == nil || v1.EffectiveTo != nil {
		t.Fatalf("费率 v1 ratio/生效区间不符: %+v", v1)
	}
	t15AssertAudit(t, f, "tariff.created", v1.ID, f.adminID)

	// 创建 v2 active：v1 自动退役并写入 effective_to。
	w = f.do(t, "POST", "/v1/admin/tariffs", admin, `{"fee_type":"saas_day_fee","amount_fen":660,"ratio_bp":1500,"status":"active"}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "创建费率 v2")
	v2 := t09Decode[t15Tariff](t, w, "创建费率 v2")
	if v2.Version != 2 || v2.Status != "active" {
		t.Fatalf("费率 v2 不符: %+v", v2)
	}
	w = f.do(t, "GET", "/v1/admin/tariffs", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "费率列表 v1/v2")
	list = t09Decode[[]t15Tariff](t, w, "费率列表 v1/v2")
	if len(list) != 2 || list[0].Version != 1 || list[1].Version != 2 {
		t.Fatalf("费率列表顺序/数量不符: %+v", list)
	}
	if list[0].Status != "retired" || list[0].EffectiveTo == nil || list[1].Status != "active" || list[1].EffectiveTo != nil {
		t.Fatalf("v1 应退役且 v2 active: v1=%+v v2=%+v", list[0], list[1])
	}

	// 创建 draft v3：不退役当前 active v2。
	w = f.do(t, "POST", "/v1/admin/tariffs", admin, `{"fee_type":"saas_day_fee","amount_fen":660,"ratio_bp":100,"status":"draft"}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "创建费率草稿 v3")
	v3 := t09Decode[t15Tariff](t, w, "创建费率草稿 v3")
	if v3.Version != 3 || v3.Status != "draft" {
		t.Fatalf("费率起草 v3 不符: %+v", v3)
	}
	if got := t09QueryStr(t, gdb, "SELECT status AS v FROM tariff_version WHERE version = 2"); got != "active" {
		t.Fatalf("v3 draft 不应退役 v2，v2 状态=%s", got)
	}

	// 参数校验：计费类型/金额/比例/状态非法 → 400。
	invalid := []struct {
		name string
		body string
	}{
		{"unsupported_fee_type", `{"fee_type":"other_fee","amount_fen":660}`},
		{"empty_fee_type", `{"fee_type":"","amount_fen":660}`},
		{"negative_amount", `{"fee_type":"saas_day_fee","amount_fen":-1}`},
		{"negative_ratio", `{"fee_type":"saas_day_fee","amount_fen":660,"ratio_bp":-1}`},
		{"ratio_over_10000", `{"fee_type":"saas_day_fee","amount_fen":660,"ratio_bp":10001}`},
		{"invalid_status", `{"fee_type":"saas_day_fee","amount_fen":660,"status":"retired"}`},
	}
	for _, tc := range invalid {
		w = f.do(t, "POST", "/v1/admin/tariffs", admin, tc.body, nil)
		t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法费率参数 "+tc.name)
	}
	// 旧口径 990 分：不是禁止金额本身，但默认 seed 与首期口径必须是 660；这里确认没有任何 990 费率产生。
	if got := t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM tariff_version WHERE amount_fen = 990"); got != 0 {
		t.Fatalf("不应出现 990 分费率，实际 %d", got)
	}

	// 先准备有效营业日数据，再切换 billing.saas_fee 开关。
	sess := e.newSessionOnDay(t, "2026-02-01", 3800, 5, 5)
	e.createAndPay(t, sess, 1, "TEST_T15_TARIFF_BOOK")
	e.setClock(t, time.Date(2026, 2, 1, 16, 10, 0, 0, time.UTC))

	e.enableFlag(t, featureflag.BillingSaaSFee, false)
	// 关闭后：创建费率 403 FEATURE_DISABLED，查询仍允许（bypass）。
	w = f.do(t, "POST", "/v1/admin/tariffs", admin, `{"fee_type":"saas_day_fee","amount_fen":660,"ratio_bp":3000,"status":"active"}`, nil)
	_, det := t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "开关关闭创建费率")
	if det["feature_key"] != featureflag.BillingSaaSFee {
		t.Errorf("FEATURE_DISABLED feature_key=%v, want %s", det["feature_key"], featureflag.BillingSaaSFee)
	}
	w = f.do(t, "GET", "/v1/admin/tariffs", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "开关关闭查询费率（bypass）")
	// 结算按开关跳过计费。
	res := e.settle(t)
	if res.BillsCreated != 0 || res.BillsSkippedByFlag != 1 {
		t.Fatalf("billing.saas_fee 关闭时应跳过 1 个商户计费，result=%+v", res)
	}
	if got := t15BillCount(t, gdb, f.merchantID, "2026-02-01"); got != 0 {
		t.Fatalf("开关关闭时不应生成账单，实际 %d", got)
	}

	// 恢复开关 → 结算按当前 active 费率 v2（660 分、ratio 1500）生成账单。
	e.enableFlag(t, featureflag.BillingSaaSFee, true)
	res = e.settle(t)
	if res.BillsCreated != 1 || res.BillsSkippedByFlag != 0 {
		t.Fatalf("开关恢复后应生成 1 条账单，result=%+v", res)
	}
	billID, amount, payable, adjustment, status := t15BillByDay(t, gdb, f.merchantID, "2026-02-01")
	if amount != 660 || payable != 660 || adjustment != 0 || status != "pending" {
		t.Fatalf("账单金额/状态不符: amount=%d payable=%d adjustment=%d status=%s", amount, payable, adjustment, status)
	}
	if got := t09QueryInt(t, gdb, "SELECT tariff_version AS v FROM service_day_bill WHERE id = ?", billID); got != 2 {
		t.Fatalf("账单应快照当前 active 费率版本 2，实际 %d", got)
	}
}
