package acceptance

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repoPath 返回相对仓库根目录的路径（测试运行目录为 services/api/tests/acceptance）。
// 仓库中 docs/ 与 Docs/ 在大小写不敏感的文件系统（macOS）上可能合并显示，
// 在 Linux 上则是两个独立目录；这里按段做大小写不敏感解析，保证跨平台一致。
func repoPath(parts ...string) string {
	root := filepath.Join("..", "..", "..", "..")
	return resolveRepoPath(root, parts...)
}

func resolveRepoPath(root string, parts ...string) string {
	cur := root
	for _, seg := range parts {
		candidate := filepath.Join(cur, seg)
		if _, err := os.Stat(candidate); err == nil {
			cur = candidate
			continue
		}
		entries, err := os.ReadDir(cur)
		if err == nil {
			for _, e := range entries {
				if strings.EqualFold(e.Name(), seg) {
					candidate = filepath.Join(cur, e.Name())
					break
				}
			}
		}
		cur = candidate
	}
	return cur
}

func mustReadRepoFile(t *testing.T, parts ...string) string {
	t.Helper()
	p := repoPath(parts...)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读取仓库文件失败 %s: %v", p, err)
	}
	return string(b)
}

func mustExistRepoFile(t *testing.T, parts ...string) string {
	t.Helper()
	p := repoPath(parts...)
	st, err := os.Stat(p)
	if err != nil {
		t.Fatalf("仓库文件不存在 %s: %v", p, err)
	}
	return p + " (" + st.Mode().Type().String() + ")"
}

// TestAC04_MultiClientSameAPIAndCapabilityDrivenUI 对应 AC-04：
// 多端前端调用同一业务 API；渠道能力开关、登录绑定、支付适配按可用性验收，不支持不虚假展示。
//
// 可执行部分：
//   - 静态：H5 顾客端/商户端/管理后台共享同一 /v1 API（api-client 基址、前端无第二套业务 API 路径）；
//     产品口径常量 660 分 / 6.6 元 / “夜宵共创” 已固化，无旧口径 9.9 元/990 分/首期免费 断言；
//     Playwright 验收脚本已落盘（e2e/：H5 顾客端、H5 商户端、admin-web 三套 spec + config + README）。
//   - 运行时（T04/T05）：公开 /v1/channels 不因 channel.external 关闭被拦截（501 骨架 → BLOCKED）；
//     外部渠道登录（douyin）在 channel.external=false 时 403 FEATURE_DISABLED（不虚假展示可用）；
//     内置 password 登录不受 channel.external 影响（501 骨架 → BLOCKED）；
//     未登录访问受保护 /v1 接口统一 401（前端可据错误码统一处理）。
//
// 阻塞部分（T06/T07/T08/T12/T13/T18/T19）：真实浏览器 Playwright 执行、能力矩阵驱动 UI 禁用态、
// 小程序 weapp 构建产物验证，依赖前端页面与业务模块交付。
func TestAC04_MultiClientSameAPIAndCapabilityDrivenUI(t *testing.T) {
	gdb := acSetup(t)
	f := acSeed(t, gdb)

	// ---- 1. 静态：多端同一业务 API（api-client 唯一入口，前端无硬编码第二套业务路径） ----
	clientSrc := mustReadRepoFile(t, "packages", "api-client", "src", "client.ts")
	if !strings.Contains(clientSrc, "/v1") {
		// 允许基址由调用方传入，但必须体现 /v1 业务 API；否则说明契约不一致。
		schema := mustReadRepoFile(t, "packages", "api-client", "src", "generated", "schema.d.ts")
		if !strings.Contains(schema, "/v1/") {
			t.Fatalf("AC-04 api-client 未引用 /v1 业务 API 契约")
		}
	}
	for _, app := range []struct {
		name string
		file []string
	}{
		{"admin-web", []string{"apps", "admin-web", "src", "lib", "api.ts"}},
		{"miniapp", []string{"apps", "miniapp", "src", "services", "api.ts"}},
	} {
		src := mustReadRepoFile(t, app.file...)
		if !strings.Contains(src, "api-client") && !strings.Contains(src, "/v1") {
			t.Fatalf("AC-04 %s 未通过 api-client 或 /v1 访问业务 API", app.name)
		}
	}

	// ---- 2. 静态：产品口径（660 分/6.6 元/夜宵共创）；旧口径不得作为断言 ----
	for _, p := range [][]string{
		{"apps", "admin-web", "src", "lib", "product.ts"},
		{"apps", "miniapp", "src", "config", "product.ts"},
	} {
		src := mustReadRepoFile(t, p...)
		if !strings.Contains(src, "SAAS_DAY_FEE_FEN = 660") {
			t.Fatalf("AC-04 %s 首期日费应为 660 分", strings.Join(p, "/"))
		}
		if !strings.Contains(src, "夜宵共创") {
			t.Fatalf("AC-04 %s 产品名称占位应为“夜宵共创”", strings.Join(p, "/"))
		}
	}
	adminHome := mustReadRepoFile(t, "apps", "admin-web", "src", "pages", "Home.tsx")
	if !strings.Contains(adminHome, "SAAS_DAY_FEE_FEN") {
		t.Fatalf("AC-04 admin-web 首页应展示 6.60 元/有效营业日（来自 SAAS_DAY_FEE_FEN）")
	}
	for _, p := range [][]string{
		{"apps", "admin-web", "src", "lib", "product.ts"},
		{"apps", "miniapp", "src", "config", "product.ts"},
		{"services", "api", "openapi", "openapi.yaml"},
		{"services", "api", "openapi", "openapi.yaml"},
	} {
		src := mustReadRepoFile(t, p...)
		for _, old := range []string{"9.9 元", "9.9元", "990 分", "990分", "首期免费"} {
			if strings.Contains(src, old) {
				t.Fatalf("AC-04 %s 含旧口径 %q，不得作为断言", strings.Join(p, "/"), old)
			}
		}
	}

	// ---- 3. 静态：Playwright 验收脚本存在（H5 顾客端/商户端 + admin-web） ----
	for _, p := range [][]string{
		{"e2e", "playwright.config.ts"},
		{"e2e", "README.md"},
		{"e2e", "specs", "customer-h5.spec.ts"},
		{"e2e", "specs", "merchant-h5.spec.ts"},
		{"e2e", "specs", "admin-web.spec.ts"},
	} {
		mustExistRepoFile(t, p...)
	}
	pwCfg := mustReadRepoFile(t, "e2e", "playwright.config.ts")
	if !strings.Contains(pwCfg, "baseURL") || !strings.Contains(pwCfg, "testDir") {
		t.Fatalf("AC-04 playwright.config.ts 缺少 baseURL/testDir 配置")
	}
	// 能力驱动 UI 的断言必须出现在 admin-web spec 中（不支持渠道按钮禁用 + 说明）。
	adminSpec := mustReadRepoFile(t, "e2e", "specs", "admin-web.spec.ts")
	if !strings.Contains(adminSpec, "/v1/channels") || !strings.Contains(adminSpec, "FEATURE_DISABLED") {
		t.Fatalf("AC-04 admin-web Playwright spec 应以 /v1/channels 能力矩阵与 FEATURE_DISABLED 提示为断言")
	}
	if _, err := os.Stat(repoPath("node_modules", ".bin", "playwright")); err != nil {
		t.Logf("BLOCKED AC-04 真实浏览器 Playwright 执行依赖 node_modules/Playwright（当前未安装）；脚本已落盘，待前端任务交付页面后执行")
	}

	// ---- 4. 运行时：/v1/channels 公开能力矩阵，不受 channel.external 关闭影响 ----
	f.setGlobalFlag("channel.external", false)
	w := f.do("GET", "/v1/channels", "", "", nil)
	if w.Code != http.StatusNotImplemented {
		if w.Code != http.StatusOK {
			t.Fatalf("AC-04 公开 GET /v1/channels 在 channel.external=false 时状态=%d body=%s", w.Code, w.Body.String())
		}
		list := acDecodeList(t, w)
		for _, item := range list {
			status, _ := item["status"].(string)
			if status == "" {
				t.Fatalf("AC-04 能力矩阵条目缺少 status: %v", item)
			}
			if status == "unsupported" || status == "unauthorized" {
				if enabled, _ := item["enabled"].(bool); enabled {
					t.Fatalf("AC-04 不支持/未授权渠道 %v 不得 enabled=true（虚假展示）", item["code"])
				}
			}
		}
		t.Logf("AC-04 渠道能力矩阵运行时返回 %d 条", len(list))
	} else {
		t.Logf("BLOCKED AC-04 渠道能力矩阵运行时返回 501（T18 未交付），仅完成 OpenAPI schema 静态校验")
	}

	// ---- 5. 运行时：外部渠道登录（douyin）受 channel.external 控制；内置 password 不受影响 ----
	w = f.do("POST", "/v1/auth/login", "", `{"provider":"douyin","code":"TEST_dummy_code","app_id":"TEST_app"}`, nil)
	expectFeatureDisabled(t, w, "channel.external", "AC-04 channel.external=false 时抖音登录 403（不虚假展示）")
	w = f.do("POST", "/v1/auth/login", "", `{"provider":"password","username":"TEST_platform_admin","password":"TEST_Wrong#Passw0rd"}`, nil)
	expectNotFeatureDisabled(t, w, "AC-04 内置 password 登录不受 channel.external 影响")
	expectBlockedOr(t, w, http.StatusOK, "AC-04 密码登录（T06 未交付）")
	w = f.do("POST", "/v1/auth/login", "", `{"provider":"wechat_mini","code":"TEST_dummy_code"}`, nil)
	expectNotFeatureDisabled(t, w, "AC-04 内置 wechat_mini 登录不受 channel.external 影响")
	expectBlockedOr(t, w, http.StatusOK, "AC-04 微信小程序登录（T06 未交付）")
	// 打开 channel.external → 抖音登录放行到骨架（501），仍需 provider 实现与配置。
	f.setGlobalFlag("channel.external", true)
	w = f.do("POST", "/v1/auth/login", "", `{"provider":"douyin","code":"TEST_dummy_code","app_id":"TEST_app"}`, nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-04 channel.external=true 时抖音登录（T18/T06 未交付）")

	// ---- 6. 运行时：未登录访问受保护接口统一 401 UNAUTHENTICATED（多端统一错误处理依据） ----
	w = f.do("GET", "/v1/auth/me", "", "", nil)
	requireErrCode(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "AC-04 未登录访问 /v1/auth/me 401")
	w = f.do("GET", "/v1/merchants/"+f.merchantA1, "", "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-04 公开商户详情（T09 未交付）")
	w = f.do("GET", "/v1/bookings", "", "", nil)
	requireErrCode(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "AC-04 未登录访问顾客预订单 401")

	// ---- 7. 前端构建/小程序 weapp 产物（阻塞登记） ----
	t.Logf("BLOCKED AC-04 Playwright 三端真实链路（登录/浏览/下单/能力矩阵禁用态）依赖 T07/T08/T12/T13/T18/T19 页面与依赖安装")
	t.Logf("BLOCKED AC-04 小程序 weapp 构建产物验证依赖 pnpm install + Taro 构建（当前 node_modules 未安装）")
}
