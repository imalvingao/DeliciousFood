# 端到端验收脚本（Playwright）

本目录是 T23 交付的独立验收脚本，覆盖 AC-04（H5 顾客端 / H5 商户端 / admin-web 与后端同一套 `/v1` API）以及跨端相关的 AC-06（越权）、AC-08（功能开关）、AC-11（6.60 元/660 分口径展示）、AC-13（核销与地点变更快照）、AC-05（AI 降级状态展示）等界面验收点。

> 与 `services/api/tests/acceptance` 的 Go 验收测试互补：Go 侧验证 API 契约、开关门禁、审计与种子数据；本目录验证真实浏览器中的页面行为与同一套 API 的联动。
> 约定：所有测试数据使用 `TEST_` 前缀或独立测试 seed，不污染生产 seed；文档与页面断言只使用已确认口径（6.60 元/有效营业日 = 660 分、订金规则等），**不得断言旧口径（9.9 元/990 分、首期免费）**。

## 目录结构

```
e2e/
  playwright.config.ts        # 三个 project：admin-web / h5-customer / h5-merchant
  helpers.ts                  # API_BASE、健康探测、密码登录、统一错误提示断言
  specs/
    customer-h5.spec.ts       # H5 顾客端（登录、浏览、下单、开关关闭提示）
    merchant-h5.spec.ts       # H5 商户端（账单 6.60 元、场次发布、核销、地点变更）
    admin-web.spec.ts         # 运营后台（首页口径、渠道能力矩阵、开关/回滚/紧急关闭、权限菜单）
  README.md
```

## 前置条件

1. 后端可访问（默认 `http://127.0.0.1:8080`，需 `GET /healthz` 返回 200）。
2. 前端可访问：
   - admin-web 默认 `http://127.0.0.1:5173`（`pnpm dev:admin`）
   - miniapp H5 默认 `http://127.0.0.1:10086`（`pnpm dev:miniapp:h5`）
3. 已安装依赖与 Playwright 浏览器：

```bash
pnpm install
pnpm exec playwright install --with-deps chromium
```

> 当前仓库根 `package.json` 尚未声明 `@playwright/test`（由前端集成任务补齐）。首次运行前可临时安装：
> `pnpm add -Dw @playwright/test@^1.49.0 && pnpm exec playwright install chromium`。

## 运行

```bash
# 全量（三个 project）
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
| `E2E_API_BASE` | `http://127.0.0.1:8080` | 后端 API 根地址 |
| `E2E_ADMIN_BASE` | `http://127.0.0.1:5173` | admin-web 根地址 |
| `E2E_H5_BASE` | `http://127.0.0.1:10086` | H5（miniapp H5 构建）根地址 |

测试账号（来自独立测试 seed，通过 `make seed-test` 写入；密码来自 `SEED_*_PASSWORD` 环境变量，默认示例值见脚本）：

- `TEST_customer` / `TEST_merchant_owner` / `TEST_platform_admin`

## BLOCKED 语义（未交付模块不伪造通过）

脚本在进入页面断言前会先探测对应后端能力（`/healthz` 及关键接口）。若接口返回 `501 NOT_IMPLEMENTED`（说明对应模块 T06/T07/T10/T15/T18 等尚未交付）或测试账号未就绪，用例会以 `test.skip(... "BLOCKED: ...")` 显式跳过，并在测试结果中标注 BLOCKED 原因，**不记为通过**。待对应模块合入后重新运行即可真实执行。

## 产物

- `e2e/playwright-report/`（HTML 报告）
- `e2e/test-results/`（trace、失败截图、视频）

两者已在 `.gitignore` 中忽略。
