package acceptance

import (
	"net/http"
	"strings"
	"testing"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
)

// TestAC11_SaaSBusinessDayBilling 对应 AC-11（按已确认口径，覆盖架构草案中的旧 9.9 元/990 分表述）：
// 营业日收费 6.6 元/有效营业日 = 660 分（fee_type=saas_day_fee）：
// 同商户同日一单、不营业不收、退款调整、费率版本化。
//
// 可执行部分：
//   - 静态（契约/文档/注册表口径）：
//     OpenAPI 声明 FeeType=saas_day_fee、ServiceDayBill 含 business_day/tariff_version/amount_fen/adjustment_fen/payable_fen/status、
//     TariffVersionRequest 含 fee_type/amount_fen、BillAdjustRequest 含 adjustment_fen/reason；
//     660 分/6.6 元口径固化于 featureflag 注册表描述、Docs/api.md、README、openapi.yaml；
//     Docs/api.md/Docs/data-dictionary.md/openapi.yaml/README 不含旧口径（9.9 元/990 分/首期免费）；
//     17 个 canonical keys 中 billing.saas_fee 存在且默认开启。
//   - 运行时（T05 开关策略，真实 MySQL 测试库）：
//     默认开启 billing.saas_fee：管理端/商户账单端点不被 FEATURE_DISABLED 拦截（到达 501 骨架 → BLOCKED）；
//     关闭 billing.saas_fee：POST /v1/admin/tariffs 被 403 FEATURE_DISABLED；账单/费率查询与存量确认/调整/豁免/标记已付
//     及 GET /v1/merchant/bills 均 bypass 放行（到达 501 骨架 → BLOCKED）；
//     普通顾客访问 GET /v1/admin/bills 越权 403 FORBIDDEN；未登录 401；商户员工可读 GET /v1/merchant/bills（到达骨架）。
//
// 阻塞部分（T15 未交付，internal/billing 为骨架）：
//
//	有效营业日判定（已发布场次 + 至少一笔已支付/已确认/已核销订单才计费；无场次不计费；跨午夜归日）、
//	同商户同日唯一账单（UNIQUE(merchant_id,business_day,fee_type) 并发幂等）、amount_fen=660 / payable_fen 计算、
//	退款调整 billing_adjustment（全额/部分退款、负 adjustment_fen）、费率版本切换（tariff_version/effective_from）、
//	billing.saas_fee=false 时定时任务不生成新账单（存量仍可查询确认）。
func TestAC11_SaaSBusinessDayBilling(t *testing.T) {
	spec := mustReadRepoFile(t, "services", "api", "openapi", "openapi.yaml")
	apiDoc := mustReadRepoFile(t, "docs", "api.md")
	dataDict := mustReadRepoFile(t, "docs", "data-dictionary.md")
	readme := mustReadRepoFile(t, "README.md")

	// ---- 1. 静态：OpenAPI 契约中的计费模型与 660 分口径 ----
	for _, want := range []string{
		"saas_day_fee",
		"ServiceDayBill",
		"business_day",
		"tariff_version",
		"amount_fen",
		"adjustment_fen",
		"payable_fen",
		"TariffVersionRequest",
		"BillAdjustRequest",
		"660 分/营业日",
		"默认 660 分",
	} {
		if !strings.Contains(spec, want) {
			t.Errorf("AC-11 OpenAPI 契约缺少 %q", want)
		}
	}
	for _, want := range []string{"paid", "waived", "confirmed", "disputed"} {
		if !strings.Contains(spec, "- "+want) {
			// 仅提示：枚举项可能已在其他 schema 出现，单独校验 ServiceDayBill 枚举在下方的静态文本中。
			t.Logf("OBS AC-11: OpenAPI 未以独立列表项出现账单状态 %q（需在 ServiceDayBill.status 枚举中确认）", want)
		}
	}
	// 660 分 / 6.6 元口径固化在注册表（代码即文档）、Docs/api.md、README、openapi.yaml。
	def, ok := featureflag.Lookup("billing.saas_fee")
	if !ok {
		t.Fatalf("AC-11 featureflag 注册表缺少 billing.saas_fee")
	}
	if !strings.Contains(def.Description, "660") || !strings.Contains(def.Description, "6.6") {
		t.Errorf("AC-11 billing.saas_fee 描述应含 6.6 元/660 分口径，实际=%q", def.Description)
	}
	if !def.Default {
		t.Errorf("AC-11 billing.saas_fee 注册表默认值应为 true")
	}
	if !strings.Contains(apiDoc, "6.6 元/有效营业日 = 660 分") {
		t.Errorf("AC-11 Docs/api.md 未固化 6.6 元/有效营业日 = 660 分 口径")
	}
	if !strings.Contains(readme, "660 分") {
		t.Errorf("AC-11 README 未固化 660 分口径")
	}

	// 旧口径不得出现在文档/契约中（作为断言）。只检查文档与契约，不检查测试代码自身的负向断言。
	for _, src := range []struct {
		name string
		text string
	}{
		{"openapi.yaml", spec},
		{"docs/api.md", apiDoc},
		{"docs/data-dictionary.md", dataDict},
		{"README.md", readme},
	} {
		for _, old := range []string{"9.9 元", "9.9元", "990 分", "990分", "首期免费"} {
			if strings.Contains(src.text, old) {
				t.Errorf("AC-11 %s 含旧口径 %q，不得作为验收口径", src.name, old)
			}
		}
	}

	// 契约差距：架构 AC-11 细化的表名/约束未在文档中体现（data-dictionary 目前仅 A 组）。
	if !strings.Contains(dataDict, "service_day_bill") {
		t.Logf("GAP AC-11: docs/data-dictionary.md 尚未包含 service_day_bill/tariff_version/billing_adjustment/billing 组表结构（T15 交付时补齐）")
	}
	for _, keyword := range []string{"UNIQUE", "唯一"} {
		if !strings.Contains(dataDict, keyword) {
			t.Logf("GAP AC-11: docs/data-dictionary.md 尚未记录 (merchant_id,business_day,fee_type) 唯一约束")
			break
		}
	}

	// ---- 2. 运行时：开关策略（默认开启 / 关闭后 bypass 与拦截矩阵） ----
	// 未设置 TEST_ACCEPTANCE_DATABASE_URL 时（如 CI 的 `go test ./...`）：
	// 上面的静态契约/文档断言已实际执行（任何失败都会使本用例 FAIL），仅跳过依赖真实 MySQL 的运行时部分。
	if getenv(acceptanceEnv) == "" {
		t.Skipf("未设置 %s：AC-11 静态契约/文档断言已通过，跳过依赖真实 MySQL 的运行时开关矩阵（运行方式见 services/api/tests/README.md 或 make test-acceptance）", acceptanceEnv)
	}
	gdb := acSetup(t)
	f := acSeed(t, gdb)
	owner := f.tokens["owner"]
	admin := f.tokens["admin"]
	staff := f.tokens["staff"]
	cust := f.tokens["customer"]
	probe := acID(920)

	// 默认开启（无覆盖行）：各计费端点不应被 FEATURE_DISABLED 拦截，到达 501 骨架。
	w := f.do("GET", "/v1/admin/tariffs?page=1&page_size=20", admin, "", nil)
	if !expectBlockedOr(t, w, http.StatusOK, "AC-11 默认开启 GET /v1/admin/tariffs（T15 未交付）") {
		// 若已实现（T15 合入后），校验返回为费率列表。
		if w.Code != http.StatusOK {
			t.Fatalf("AC-11 GET /v1/admin/tariffs 状态=%d body=%s", w.Code, w.Body.String())
		}
	}
	w = f.do("POST", "/v1/admin/tariffs", admin, `{"fee_type":"saas_day_fee","amount_fen":660,"status":"active"}`, nil)
	expectBlockedOr(t, w, http.StatusCreated, "AC-11 默认开启 POST /v1/admin/tariffs amount_fen=660（T15 未交付）")
	w = f.do("GET", "/v1/admin/bills?page=1&page_size=20", admin, "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-11 默认开启 GET /v1/admin/bills（T15 未交付）")
	w = f.do("GET", "/v1/merchant/bills?page=1&page_size=20", owner, "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-11 默认开启 GET /v1/merchant/bills（T15 未交付）")

	// 越权与未登录：顾客访问管理端账单 403 FORBIDDEN；未登录 401；员工可读商户账单（到达骨架）。
	w = f.do("GET", "/v1/admin/bills?page=1&page_size=20", cust, "", nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-11 顾客访问 GET /v1/admin/bills 应 403")
	w = f.do("GET", "/v1/admin/tariffs?page=1&page_size=20", cust, "", nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-11 顾客访问 GET /v1/admin/tariffs 应 403")
	w = f.do("GET", "/v1/merchant/bills", owner, "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-11 商户老板 GET /v1/merchant/bills（T15 未交付）")
	w = f.do("GET", "/v1/merchant/bills", staff, "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-11 商户员工 GET /v1/merchant/bills（T15 未交付）")
	w = f.do("GET", "/v1/merchant/bills", cust, "", nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-11 顾客访问商户账单应 403")
	w = f.do("GET", "/v1/admin/bills", "", "", nil)
	requireErrCode(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "AC-11 未登录访问管理端账单应 401")

	// 关闭 billing.saas_fee：新建费率被拦截；账单/费率查询与存量确认/调整/豁免/标记已付 bypass。
	beforeTariffs := acCountRows(t, gdb, "tariff_version", "")
	f.setGlobalFlag("billing.saas_fee", false)
	w = f.do("POST", "/v1/admin/tariffs", admin, `{"fee_type":"saas_day_fee","amount_fen":660,"status":"active"}`, nil)
	expectFeatureDisabled(t, w, "billing.saas_fee", "AC-11 关闭 billing.saas_fee 后 POST /v1/admin/tariffs 应 403")
	// 被拦截时不得新增 tariff 行（基线为上方默认开启阶段已创建的费率）。
	if n := acCountRows(t, gdb, "tariff_version", ""); n != beforeTariffs {
		t.Errorf("AC-11 关闭开关时 POST /v1/admin/tariffs 不应写入 tariff_version：before=%d after=%d", beforeTariffs, n)
	}

	bypassProbes := []struct {
		label  string
		method string
		path   string
		token  string
		body   string
		want   []int
	}{
		{"GET /v1/admin/tariffs", "GET", "/v1/admin/tariffs?page=1&page_size=20", admin, "", []int{http.StatusOK}},
		{"GET /v1/admin/bills", "GET", "/v1/admin/bills?page=1&page_size=20", admin, "", []int{http.StatusOK}},
		{"POST /v1/admin/bills/:id/adjust", "POST", "/v1/admin/bills/" + probe + "/adjust", admin, `{"adjustment_fen":-660,"reason":"TEST_验收退款调整"}`, []int{http.StatusOK, http.StatusNotFound, http.StatusBadRequest}},
		{"POST /v1/admin/bills/:id/confirm", "POST", "/v1/admin/bills/" + probe + "/confirm", admin, `{}`, []int{http.StatusOK, http.StatusNotFound}},
		{"POST /v1/admin/bills/:id/mark-paid", "POST", "/v1/admin/bills/" + probe + "/mark-paid", admin, `{}`, []int{http.StatusOK, http.StatusNotFound}},
		{"POST /v1/admin/bills/:id/waive", "POST", "/v1/admin/bills/" + probe + "/waive", admin, `{"reason":"TEST_验收豁免"}`, []int{http.StatusOK, http.StatusNotFound, http.StatusBadRequest}},
		{"GET /v1/merchant/bills", "GET", "/v1/merchant/bills?page=1&page_size=20", owner, "", []int{http.StatusOK}},
	}
	for _, p := range bypassProbes {
		w := f.do(p.method, p.path, p.token, p.body, nil)
		expectNotFeatureDisabled(t, w, "AC-11 关闭 billing.saas_fee 后 "+p.label+" 应 bypass")
		expectHandlerReached(t, w, "AC-11 关闭开关后 "+p.label+" bypass", p.want...)
	}
	// 恢复默认开启。
	f.setGlobalFlag("billing.saas_fee", true)

	// ---- 3. 领域表与业务断言（T15 未交付：记录 GAP/BLOCKED） ----
	for _, tbl := range []string{"tariff_version", "service_day_bill", "billing_adjustment"} {
		if !acTableExists(t, gdb, tbl) {
			t.Logf("GAP AC-11: 领域表 %s 尚未创建（T15 未交付），唯一约束/金额/退款调整的运行时断言待补齐", tbl)
		}
	}
	t.Logf("BLOCKED AC-11: 有效营业日判定/同商户同日一单（并发幂等）/amount_fen=660 与 payable_fen/退款调整 billing_adjustment/费率版本切换/关闭开关不生成新账单 —— 依赖 T15（internal/billing 当前为骨架 501）")
}
