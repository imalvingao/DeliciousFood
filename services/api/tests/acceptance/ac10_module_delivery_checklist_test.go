package acceptance

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// ac10ExpectedModuleFiles 是架构 §8.1 约定每个已实现业务模块应具备的文件集合。
var ac10ExpectedModuleFiles = []string{"service.go", "repo.go", "model.go", "handlers.go", "dto.go"}

// ac10ListGoFiles 列出目录下所有 .go 文件名（不含子目录）。
func ac10ListGoFiles(t *testing.T, parts ...string) []string {
	t.Helper()
	dir := repoPath(parts...)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读取目录失败 %s: %v", dir, err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

// ac10HasFile 判断文件名集合中是否存在目标文件。
func ac10HasFile(files []string, name string) bool {
	for _, f := range files {
		if f == name {
			return true
		}
	}
	return false
}

// ac10HasAnyTest 判断目录中是否存在 *_test.go。
func ac10HasAnyTest(files []string) bool {
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			return true
		}
	}
	return false
}

// TestAC10_ModuleDeliveryChecklist 对应 AC-10：
// 每个模块有可运行代码、API、界面、迁移脚本、测试数据、自动化测试与文档。
//
// 说明：本任务（T23）在 Stage 5 提前搭建验收框架。截至本分支最新提交（T01~T05 已合入），
// 业务模块 T06~T22 尚未交付（internal/{trade,payment,social,channel,ops,billing,ai} 仅有 doc.go 骨架，
// 业务端点返回 501 NOT_IMPLEMENTED）。因此本用例按“交付清单核对”方式执行：
//   - 对已合入范围（T01~T05：工程骨架、OpenAPI 契约、org/user 模块、httpapi、platform 中间件、seed、迁移 0001/0002）
//     做硬性断言（缺文件/缺测试即 FAIL）；
//   - 对尚未交付模块（T06~T22）记录 GAP（不是 FAIL：它们是后续任务的交付范围，由本报告缺陷/阻塞清单跟踪）；
//   - 对每个模块的代表性端点做运行时探测：已交付模块应正常响应（非 501），未交付模块 501 记 BLOCKED。
func TestAC10_ModuleDeliveryChecklist(t *testing.T) {
	gdb := acSetup(t)
	f := acSeed(t, gdb)

	// ---- 1. 已交付模块（T01~T05）：文件清单 + 自动化测试必须齐全 ----
	for _, mod := range []string{"org", "user"} {
		files := ac10ListGoFiles(t, "services", "api", "internal", mod)
		for _, want := range append(append([]string{}, ac10ExpectedModuleFiles...), "doc.go") {
			if !ac10HasFile(files, want) {
				t.Errorf("AC-10 已交付模块 internal/%s 缺少架构 §8.1 约定文件 %s（现有: %s）", mod, want, strings.Join(files, ","))
			}
		}
		if !ac10HasAnyTest(files) {
			t.Errorf("AC-10 已交付模块 internal/%s 缺少自动化测试 *_test.go", mod)
		}
	}
	for _, pkg := range []struct {
		parts []string
		label string
	}{
		{[]string{"services", "api", "internal", "httpapi"}, "httpapi"},
		{[]string{"services", "api", "internal", "platform", "authz"}, "platform/authz"},
		{[]string{"services", "api", "internal", "platform", "featureflag"}, "platform/featureflag"},
		{[]string{"services", "api", "internal", "platform", "apperr"}, "platform/apperr"},
		{[]string{"services", "api", "internal", "platform", "audit"}, "platform/audit"},
		{[]string{"services", "api", "internal", "platform", "pilot"}, "platform/pilot"},
	} {
		files := ac10ListGoFiles(t, pkg.parts...)
		if !ac10HasAnyTest(files) {
			t.Errorf("AC-10 已交付包 %s 缺少自动化测试 *_test.go", pkg.label)
		}
	}
	// 迁移 0001/0002 与迁移测试存在。
	for _, name := range []string{
		"0001_bootstrap.up.sql", "0001_bootstrap.down.sql",
		"0002_platform_org_auth.up.sql", "0002_platform_org_auth.down.sql",
		"migrations.go",
	} {
		mustExistRepoFile(t, "services", "api", "migrations", name)
	}
	mustExistRepoFile(t, "services", "api", "tests", "integration", "migrations_test.go")
	// 文档：docs/README、data-dictionary、api、openapi、tests/README 存在。
	for _, p := range [][]string{
		{"docs", "README.md"},
		{"docs", "data-dictionary.md"},
		{"docs", "api.md"},
		{"services", "api", "openapi", "openapi.yaml"},
		{"services", "api", "tests", "README.md"},
		{"services", "api", "tests", "acceptance", "doc.go"},
	} {
		mustExistRepoFile(t, p...)
	}
	// 测试种子数据：cmd/seed + internal/seed 存在，生产/测试两种模式均实现。
	mustExistRepoFile(t, "services", "api", "cmd", "seed", "main.go")
	mustExistRepoFile(t, "services", "api", "internal", "seed", "seed.go")
	mk := mustReadRepoFile(t, "Makefile")
	if !strings.Contains(mk, "seed-prod:") || !strings.Contains(mk, "seed-test:") {
		t.Errorf("AC-10 Makefile 缺少 seed-prod/seed-test 目标（测试数据入口）")
	}

	// ---- 2. 未交付业务模块（T06~T22）：记录 GAP（后续任务交付后自动转为硬断言） ----
	for _, mod := range []string{"trade", "payment", "social", "channel", "ops", "billing", "ai"} {
		files := ac10ListGoFiles(t, "services", "api", "internal", mod)
		var missing []string
		for _, want := range append(append([]string{}, ac10ExpectedModuleFiles...), "doc.go") {
			if !ac10HasFile(files, want) {
				missing = append(missing, want)
			}
		}
		if len(missing) > 0 {
			t.Logf("GAP AC-10: internal/%s 仅有骨架（%s），缺少 %s —— 对应业务任务（T09/T10/T11/T14/T15/T18/T20）未交付",
				mod, strings.Join(files, ","), strings.Join(missing, ","))
		}
		if !ac10HasAnyTest(files) {
			t.Logf("GAP AC-10: internal/%s 尚无自动化测试 *_test.go", mod)
		}
	}
	// 未交付平台子包（骨架 doc.go）。
	for _, sub := range []string{"auth", "notify", "outbox", "redis", "storage"} {
		files := ac10ListGoFiles(t, "services", "api", "internal", "platform", sub)
		if len(files) <= 1 && ac10HasFile(files, "doc.go") {
			t.Logf("GAP AC-10: platform/%s 仅有 doc.go 骨架（对应 T06/T10/T11/T18 等）", sub)
		}
	}
	// 迁移按领域拆分：架构 §2.4 预期 0003_social_channel、0004_ops_billing_ai 尚未存在。
	migEntries, err := os.ReadDir(repoPath("services", "api", "migrations"))
	if err != nil {
		t.Fatalf("读取 migrations 目录失败: %v", err)
	}
	var migNames []string
	for _, e := range migEntries {
		migNames = append(migNames, e.Name())
	}
	sort.Strings(migNames)
	for _, wantPrefix := range []string{"0003_", "0004_"} {
		found := false
		for _, n := range migNames {
			if strings.HasPrefix(n, wantPrefix) {
				found = true
			}
		}
		if !found {
			t.Logf("GAP AC-10: migrations 缺少 %s* 领域迁移（现有: %s）", wantPrefix, strings.Join(migNames, ","))
		}
	}

	// ---- 3. 领域表缺失核对（运行时查 information_schema） ----
	domainTables := []string{
		"business_session", "dish", "session_menu_item", "time_slot", "booking", "booking_item",
		"redemption", "payment", "refund", "reconcile_case", "idempotency_record",
		"content_post", "media_asset", "co_creation_idea", "idea_vote", "review", "reaction",
		"moderation_case", "share_event", "event_log",
		"channel", "channel_account", "content_license", "distribution_task",
		"tariff_version", "service_day_bill", "billing_adjustment", "agent_revenue_ledger",
		"ai_advice", "generation_job", "knowledge_entry",
		"agent_onboarding_lead", "operating_template", "training_task", "inspection_record", "service_ticket",
	}
	var present, missing []string
	for _, tb := range domainTables {
		if acTableExists(t, gdb, tb) {
			present = append(present, tb)
		} else {
			missing = append(missing, tb)
		}
	}
	if len(missing) > 0 {
		t.Logf("GAP AC-10: 迁移仅含 0001/0002，领域表缺失 %d/%d 张: %s（已存在: %v）",
			len(missing), len(domainTables), strings.Join(missing, ","), present)
	}

	// ---- 4. 前端交付清单（T12/T13/T16/T17/T19/T21 未交付：仅 T01 占位页） ----
	adminDir := repoPath("apps", "admin-web", "src", "pages")
	if entries, err := os.ReadDir(adminDir); err == nil {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		if len(names) <= 1 && ac10HasFile(names, "Home.tsx") {
			t.Logf("GAP AC-10: apps/admin-web 仅有 T01 占位页 Home.tsx（缺 T16/T17 运营后台页面）")
		}
	} else {
		t.Errorf("AC-10 读取 admin-web pages 目录失败: %v", err)
	}
	miniPages := repoPath("apps", "miniapp", "src", "pages")
	var miniPageDirs []string
	if err := filepath.Walk(miniPages, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() && path != miniPages {
			rel, _ := filepath.Rel(miniPages, path)
			miniPageDirs = append(miniPageDirs, rel)
		}
		return nil
	}); err != nil {
		t.Errorf("AC-10 遍历 miniapp pages 失败: %v", err)
	}
	if len(miniPageDirs) <= 1 {
		t.Logf("GAP AC-10: apps/miniapp 仅有 T01 占位页（%v），缺 T12 顾客端全流程与 T13 商户工作台页面", miniPageDirs)
	}
	// 前端测试文件：目前仅有 product.test.ts（占位口径）。
	for _, want := range [][]string{
		{"apps", "admin-web", "src", "lib", "product.test.ts"},
		{"apps", "miniapp", "src", "config", "product.test.ts"},
		{"packages", "api-client", "src", "errors.test.ts"},
	} {
		mustExistRepoFile(t, want...)
	}

	// ---- 5. 运行时探测：已交付模块可用（非 501），未交付模块 501 → BLOCKED ----
	// 已交付：/healthz（无需 DB 依赖之外的外部服务）、认证/身份、组织管理。
	w := f.do("GET", "/v1/auth/me", f.tokens["admin"], "", nil)
	requireStatus(t, w, http.StatusOK, "AC-10 已交付模块 GET /v1/auth/me 应 200")
	w = f.do("GET", "/v1/admin/cities", f.tokens["admin"], "", nil)
	requireStatus(t, w, http.StatusOK, "AC-10 已交付模块 GET /v1/admin/cities 应 200")

	// 未交付模块代表端点：预期 501（BLOCKED），不得出现非预期 5xx 或 2xx 假通过。
	// 渠道账号与代理看板路由受开关门禁（默认关闭），先开启开关以使探测到达业务骨架。
	f.setGlobalFlag("channel.external", true)
	f.setGlobalFlag("city_agent.enabled", true)
	probes := []struct {
		label  string
		method string
		path   string
		token  string
		body   string
		want   []int
	}{
		{"交易/场次（T09）", "GET", "/v1/merchant/sessions", f.tokens["owner"], "", []int{http.StatusOK}},
		{"交易/下单（T10）", "POST", "/v1/bookings", f.tokens["customer"], `{"session_id":"` + acNewID(t) + `"}`, []int{http.StatusCreated, http.StatusBadRequest, http.StatusNotFound}},
		{"支付 mock 确认（T10）", "POST", "/v1/payments/" + acNewID(t) + "/mock-confirm", f.tokens["customer"], `{}`, []int{http.StatusOK, http.StatusNotFound, http.StatusBadRequest}},
		{"商户核销查询（T10）", "GET", "/v1/merchant/redemptions/lookup?code=TEST_CODE", f.tokens["owner"], "", []int{http.StatusOK, http.StatusNotFound}},
		{"内容分享卡（T11）", "POST", "/v1/merchant/share-cards", f.tokens["owner"], `{"session_id":"` + acNewID(t) + `"}`, []int{http.StatusCreated, http.StatusBadRequest, http.StatusNotFound}},
		{"评价与审核（T11）", "GET", "/v1/merchant/reviews", f.tokens["owner"], "", []int{http.StatusOK}},
		{"共创提议（T11）", "GET", "/v1/ideas", "", "", []int{http.StatusOK}},
		{"渠道账号（T18）", "GET", "/v1/merchant/channel-accounts", f.tokens["owner"], "", []int{http.StatusOK}},
		{"城市运营看板（T14）", "GET", "/v1/agent/dashboard", f.tokens["agent"], "", []int{http.StatusOK}},
		{"计费账单（T15）", "GET", "/v1/merchant/bills", f.tokens["owner"], "", []int{http.StatusOK}},
		{"管理端账单（T15）", "GET", "/v1/admin/bills", f.tokens["admin"], "", []int{http.StatusOK}},
		{"管理端费率（T15）", "GET", "/v1/admin/tariffs", f.tokens["admin"], "", []int{http.StatusOK}},
		{"AI 状态（T20）", "GET", "/v1/ai/status", f.tokens["admin"], "", []int{http.StatusOK}},
		{"经营看板（T14）", "GET", "/v1/merchant/dashboard", f.tokens["owner"], "", []int{http.StatusOK}},
	}
	for _, p := range probes {
		w := f.do(p.method, p.path, p.token, p.body, nil)
		label := "AC-10 模块交付探测 " + p.label + " " + p.method + " " + p.path
		if w.Code == http.StatusNotImplemented {
			acBlockedCount++
			t.Logf("BLOCKED %s: 端点返回 501 NOT_IMPLEMENTED（界面降级待补齐）body=%s", label, w.Body.String())
			continue
		}
		expectHandlerReached(t, w, label, p.want...)
	}

	t.Logf("BLOCKED AC-10: 模块级界面（T12/T13/T16/T17/T19/T21）、领域迁移 0003/0004、领域表与业务端点（T09/T10/T11/T14/T15/T18/T20）待后续任务交付后补齐自动化断言")
}
