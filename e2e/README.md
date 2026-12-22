# 端到端验收脚本（Playwright）

本目录是 T23 交付的独立验收脚本，覆盖 AC-04（H5 顾客端 / H5 商户端 / admin-web 与后端同一套 `/v1` API）以及跨端相关的 AC-06（越权）、AC-08（功能开关）、AC-11（6.60 元/660 分口径展示）、AC-12/AC-13（分享卡、核销与地点变更快照）等界面验收点。

> 与 `services/api/tests/acceptance` 的 Go 验收测试互补：Go 侧验证 API 契约、开关门禁、审计与种子数据；本目录验证真实浏览器中的页面行为与同一套 API 的联动。
> 约定：所有测试数据使用 `TEST_` 前缀或独立测试 seed，不污染生产 seed；文档与页面断言只使用已确认口径（6.60 元/有效营业日 = 660 分、订金规则等），**不得断言旧口径（9.9 元/990 分、首期免费）**。

## 目录结构

```
e2e/
  playwright.config.ts        # 三个 project：admin-web / h5-customer / h5-merchant（workers=1 串行）
  helpers.ts                  # API_BASE、探测、统一密码登录（access_token）、Taro/Admin 令牌注入
  specs/
    customer-h5.spec.ts       # H5 顾客端（首屏口径、分享卡浏览登录、规则确认/Mock 支付/我的预约、trade.payment 紧急关闭提示）
    merchant-h5.spec.ts       # H5 商户端（工作台 501 降级、账单 6.60 元、草稿发布与售罄、订单号/核销凭证核销、重复核销、地点变更）
    admin-web.spec.ts         # 运营后台（登录/首页口径/健康探针、渠道能力矩阵、开关切换/历史/紧急关闭、权限菜单与 403）
  README.md
```

## 前置条件

1. 隔离测试库（示例名 `deliciousfood_t24_e2e`，或任一 `*_test` 库）已应用迁移并初始化测试数据：
   - `go run ./cmd/migrate up`（当前迁移版本 9）
   - `go run ./cmd/seed --prod`（平台/城市/商户/6 个首期开关/费率/白名单）
   - `SEED_PLATFORM_ADMIN_PASSWORD='TEST_Platform#Passw0rd' SEED_MERCHANT_ADMIN_PASSWORD='TEST_Merchant#Passw0rd' go run ./cmd/seed --test`
   - 导入 `apps/miniapp/tests/integration/fixtures/test-customer.sql` 与 `t12-customer-flow.sql`
     （当前 `cmd/seed --test` 仅创建 `TEST_platform_admin` 与 `TEST_merchant_owner`；`TEST_customer` 由夹具补齐）。
     夹具含中文 `TEST_` 标题，使用 mysql CLI 导入时须加 `--default-character-set=utf8mb4`，否则中文会按默认字符集写入而出现页面乱码。
2. 后端 API 可访问（默认 `http://127.0.0.1:8080`，需 `GET /healthz` 返回 200；`PAYMENT_PROVIDER=mock`、`APP_ENV=test`）。
3. 前端可访问（推荐使用构建产物由静态服务器托管，`/api` 反向代理到 Go API）：
   - admin-web 默认 `http://127.0.0.1:5173`（`pnpm --filter admin-web build` 后托管 `apps/admin-web/dist`，或 `pnpm dev:admin`）
   - miniapp H5 默认 `http://127.0.0.1:10086`（`pnpm --filter miniapp build:h5` 后托管 `apps/miniapp/dist/h5`，或 `pnpm dev:miniapp:h5`）
   - 可用 `e2e/t21/serve-static.mjs` 分别托管两个 dist 并将 `/api` 代理到 API。
4. 已安装依赖与 Playwright 浏览器（仓库根 `package.json` 已声明 `@playwright/test@^1.66.1`）：

```bash
pnpm install --frozen-lockfile
# 配置使用完整 Chromium（channel: 'chromium'），并安装失败录像所需的 ffmpeg
pnpm exec playwright install chromium ffmpeg
```

## 运行

```bash
# 全量（三个 project，串行）
pnpm exec playwright test -c e2e/playwright.config.ts

# 仅 admin-web
pnpm exec playwright test -c e2e/playwright.config.ts --project=admin-web

# 仅 H5 顾客端
pnpm exec playwright test -c e2e/playwright.config.ts --project=h5-customer

# 仅 H5 商户端
pnpm exec playwright test -c e2e/playwright.config.ts --project=h5-merchant

# 指定单个用例
pnpm exec playwright test -c e2e/playwright.config.ts -g "6.60"
```

环境变量：

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `E2E_API_BASE` | `http://127.0.0.1:8080` | 后端 API 根地址（浏览器内请求由前端 `/api` 代理到同一 API） |
| `E2E_ADMIN_BASE` | `http://127.0.0.1:5173` | admin-web 根地址 |
| `E2E_H5_BASE` | `http://127.0.0.1:10086` | H5（miniapp H5 构建）根地址 |
| `E2E_PLATFORM_ADMIN_USERNAME/PASSWORD` | `TEST_platform_admin` / `TEST_Platform#Passw0rd` | 测试平台管理员 |
| `E2E_MERCHANT_USERNAME/PASSWORD` | `TEST_merchant_owner` / `TEST_Merchant#Passw0rd` | 测试商户管理员 |
| `E2E_CUSTOMER_USERNAME/PASSWORD` | `TEST_customer` / `TEST_Customer#Passw0rd` | 测试顾客 |

说明：

- 登录接口限流 10 次/分钟/IP；脚本仅在必要的浏览器登录用例与 API 前置中登录，其余用例复用令牌注入。
- `trade.payment` 与 `city_agent.enabled` 的紧急关闭用例会在结束时通过回滚恢复原状态；若中断导致残留，可执行回滚或重建测试库。
- `GET /v1/merchant/dashboard` 当前返回 `501 NOT_IMPLEMENTED`，商户工作台与 admin-web 商户看板按降级提示验证（不视为缺陷）。
- 全量共 12 个用例（admin-web 4、H5 顾客端 3、H5 商户端 5）。2026-12-22 首轮执行 11 passed / 1 failed，失败用例为「商户输入核销凭证 redeem_token 应能完整提交并核销」（`FieldInput` 未覆盖 Taro `Input` 默认 `maxLength=140`，截断 145 字符凭证）；D-01 修复（`fix/i74-128-redeem-token-input`，`c584cab`）合入后复验 **12 passed / 0 failed / 0 skipped**（13.0s），该用例保留为凭证完整输入回归。

## BLOCKED 语义（未交付模块不伪造通过）

脚本在进入页面断言前会先探测对应后端能力（`/healthz` 及关键接口）。若接口返回 `501 NOT_IMPLEMENTED` 或测试账号/夹具未就绪，用例会以 `test.skip(... "BLOCKED: ...")` 显式跳过，并在测试结果中标注原因，**不记为通过**。待对应模块合入或夹具就绪后重新运行即可真实执行。

## 产物

- `e2e/playwright-report/`（HTML 报告）
- `e2e/test-results/`（trace、失败截图、视频）

两者已在 `.gitignore` 中忽略。
