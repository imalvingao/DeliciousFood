# apps/miniapp 小程序端（T03 + T08）

Taro 4.3.3 + React 18 + TypeScript 18，`weapp` 为主构建、`h5` 为预览/自动化测试（Taro H5 browser 路由）。所有接口统一经 `packages/api-client` 发出，页面内禁止直接 `fetch` / `Taro.request` 或硬编码接口路径。

## 已交付功能（T08）

| 模块 | 实现位置 | 说明 |
|---|---|---|
| 登录/授权面板 | `src/components/LoginPanel.tsx` | 账号密码（`provider=password`）、Mock 授权（`mock`）、微信授权（`wechat_miniapp`）；`GET /v1/channels` 返回 501 时提示渠道能力暂不可用，不阻断密码登录 |
| 登录态上下文 | `src/services/auth-context.tsx` | `POST /v1/auth/login` → 令牌写入 `df_auth_token` → `GET /v1/auth/me` 恢复用户/角色/商户上下文；401 自动清会话；退出调用 `POST /v1/auth/logout` 并清理本地令牌 |
| 角色入口分流 | `src/config/roles.ts`、`src/components/RouteGuard.tsx` | 顾客端 `pages/customer/*` 与商户工作台 `pages/merchant/*` 分流；受保护页未登录跳转对应登录入口并携带 `redirect`；无商户角色仅展示申请入驻提示；商户页按 `merchant_owner` / `merchant_staff` 角色与权限过滤，不展示无权限入口 |
| 顾客端首页 | `src/pages/customer/home/index.tsx` | 展示产品名称占位“夜宵共创”、SaaS 日费口径（6.60 元 / 有效营业日 = 660 分）与 `/healthz` 连通性；未登录提供 `login-entry`；已登录展示资料、顾客导航、个人中心入口与退出登录；仅具备商户上下文时展示商户工作台入口 |
| 个人中心 | `src/pages/customer/profile/index.tsx` | 账号资料（昵称/用户 ID/脱敏手机号/状态/角色）、我的订单入口（`pages/customer/bookings/index`）、我的提议入口（`pages/customer/ideas/index`）、商户入口或无商户角色提示、登录方式管理与退出登录 |
| 身份绑定/解绑 | `src/components/IdentityPanel.tsx`、`src/services/auth.ts` | `GET /v1/auth/identities`、`POST /v1/auth/bind`（必须显式 `confirm_merge: true`）、`DELETE /v1/auth/identities/{id}`；不自动合并其他账号身份；仅剩一种登录方式时禁止解绑 |
| 商户登录页 | `src/pages/merchant/login/index.tsx` | 未登录显示登录面板；已登录有商户权限显示进入工作台/退出；无商户角色仅显示申请入驻提示，无任何工作台入口或菜单 |
| 商户工作台首页 | `src/pages/merchant/dashboard/index.tsx` | 展示商户上下文、角色（商户老板/店员）、生效权限与按权限过滤的功能入口（场次编辑、场次素材、订单管理、核销、退款处理、提议管理、评价回复、营业日账单），支持切换顾客端与退出 |
| 营业日账单 | `src/pages/merchant/bills/index.tsx` | 展示 `saas_day_fee` 计费标准（6.60 元 / 有效营业日，660 分，按 `tariff_version` 版本计费）；`GET /v1/merchant/bills` 返回 501 时展示“账单明细暂未开放”降级提示，不展示 9.9 元 / 990 分 / 首期免费等旧口径 |
| 占位页面 | `src/components/RoutePlaceholder.tsx` | 按架构 §8.2 预置顾客端/商户端路由，均接入 `RouteGuard`，供 T12/T13 等后续任务实现 |

## 路由与访问控制

路由清单定义在 `src/config/routes.ts`，与 `src/app.config.ts` 的 `pages` 顺序一致：

- 顾客端（登录后可访问）：`pages/customer/home/index`、`booking/index`、`bookings/index`、`review/index`、`ideas/index`、`profile/index`。
- 商户端（`merchant_owner` / `merchant_staff` 且具备 `merchant_context.merchant_id`）：`pages/merchant/login/index`（公开登录入口）、`dashboard/index`、`session-edit/index`、`session-media/index`、`orders/index`、`redeem/index`、`refunds/index`、`ideas/index`、`reviews/index`、`bills/index`。

规则：

- 未登录访问受保护页：顾客页 → `/pages/customer/home/index?login=1&redirect=<encoded>`；商户页 → `/pages/merchant/login/index?redirect=<encoded>`。
- 已登录但无商户角色：渲染 `merchant-apply-notice`（申请入驻提示），不渲染工作台内容与菜单。
- 已登录商户角色但缺少商户上下文：渲染 `merchant-context-missing` 提示。
- 商户角色但缺少页面权限：渲染 `permission-denied`，不渲染页面内容。

## 产品与计费口径

- SaaS 日费：660 分 / 有效营业日（展示为 `6.60 元 / 有效营业日`），`fee_type=saas_day_fee`，按 `tariff_version` 版本化；`UNIQUE(merchant_id, business_day, fee_type)`。
- 产品名称占位“夜宵共创”（`src/config/product.ts`；`TARO_APP_PRODUCT_NAME` 可覆盖）。
- 顾客端与商户端页面均不得展示旧口径 `9.9`、`990`、`首期免费`。

## 环境变量

见 `apps/miniapp/.env.example`（Taro 仅注入 `TARO_APP_` 前缀；未配置时 `config/index.ts` 注入空串默认值）：

- `TARO_APP_API_BASE_URL`：API 根地址（不含末尾斜杠）；留空时 H5 默认 `/api`、weapp 默认 `http://localhost:8080`。
- `TARO_APP_API_PROXY_TARGET`：H5 devServer 的 `/api` 代理目标，默认 `http://localhost:8080`（路径重写去掉 `/api` 前缀）。
- `TARO_APP_PRODUCT_NAME`：产品名称占位（默认“夜宵共创”）。
- `MINIAPP_API_BASE_URL`：仅集成测试使用，指定真实 Go API 地址（如 `http://127.0.0.1:18086`）；测试配置默认 `http://127.0.0.1:8080`。

## 构建与静态检查

```bash
pnpm --filter miniapp typecheck
pnpm --filter miniapp build:weapp   # 产物 apps/miniapp/dist/weapp
pnpm --filter miniapp build:h5      # 产物 apps/miniapp/dist/h5
pnpm lint                           # 根目录 ESLint（含 apps/miniapp）
```

- H5 预览：`pnpm dev:miniapp:h5`，默认端口 10086，`/api/*` 经 devServer 代理到 `TARO_APP_API_PROXY_TARGET`。
- weapp 构建期通过 webpack `ProvidePlugin` 将 `Headers/Request/Response/FormData` 映射到 `src/services/http-polyfill.ts`，实际网络请求走 `Taro.request`；当前仅验证构建成功，真机/微信开发者工具联调需外部环境。

## 测试

```bash
pnpm --filter miniapp test:unit         # node:test 单元测试（src/**/*.test.ts）
pnpm --filter miniapp test:component    # Vitest + jsdom 组件测试（tests/components/*.test.tsx）
pnpm --filter miniapp test              # 单元 + 组件
pnpm --filter miniapp test:integration  # 真实 Go API + MySQL 集成测试（需按下节准备）
```

当前基线（2026-12-22）：单元测试 56/56 通过（7 个测试文件），组件测试 35/35 通过（3 个文件：`home-login.test.tsx`、`merchant-flow.test.tsx`、`guards-and-profile.test.tsx`），真实后端集成测试 6/6 通过（`auth-role-profile.integration.tsx`）。

- 单元测试覆盖：路由表与页面文件一致性、产品/计费口径格式化、角色权限与路由裁决、登录/绑定表单校验与 redirect 清洗、API 错误归一化、Token 存储与 Taro.request 适配、禁止页面直连请求静态检查等。
- 组件测试覆盖：首页登录/Mock/微信渠道降级与错误展示、商户登录/无商户角色提示/工作台权限过滤/账单 501 降级与 500 重试、未登录守卫重定向、个人中心资料与退出、身份绑定确认与解绑保护。
- 集成测试仅模拟 Taro 运行时与 `@tarojs/components`，其余使用真实 `packages/api-client`、真实 `fetch`、真实 Go API 与 MySQL；覆盖健康探针、渠道 501/微信 503/错误密码 401/未登录 401、商户登录→me→logout 吊销、顾客真实 UI 登录与个人中心/退出、商户登录→工作台与账单降级、Mock 身份复用、显式绑定/重复绑定 409/跨账号冲突 409/解绑最后身份 409。

### 真实后端集成测试环境

使用隔离测试库（示例名 `deliciousfood_t08_test`），不要复用并发任务共享的 `deliciousfood_test`，不要把口令写入仓库：

```bash
# 1) 创建隔离库并授权（本地 MySQL 示例）
mysql -uroot -e "CREATE DATABASE IF NOT EXISTS deliciousfood_t08_test CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
  GRANT ALL PRIVILEGES ON deliciousfood_t08_test.* TO 'deliciousfood'@'%'; FLUSH PRIVILEGES;"

export DATABASE_URL='mysql://deliciousfood:deliciousfood@tcp(127.0.0.1:13306)/deliciousfood_t08_test?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true'

# 2) 迁移并写入 TEST_ 测试种子（口令仅通过环境变量注入）
(cd services/api && go run ./cmd/migrate up)
(cd services/api && SEED_PLATFORM_ADMIN_PASSWORD='<本地口令>' SEED_MERCHANT_ADMIN_PASSWORD='<本地口令>' go run ./cmd/seed --test)

# 3) 临时补齐 TEST_customer 夹具（当前 cmd/seed --test 未创建该账号；T04 seed 补齐后可省略）
mysql --default-character-set=utf8mb4 -uroot deliciousfood_t08_test < apps/miniapp/tests/integration/fixtures/test-customer.sql
# 夹具密码为 TEST_Customer#Passw0rd（bcrypt cost 12，仅测试账号，不用于生产）

# 4) 启动 API（独立端口；测试完成后停止该进程）
(cd services/api && HTTP_ADDR=127.0.0.1:18086 go run ./cmd/api)

# 5) 另开终端运行集成测试
MINIAPP_API_BASE_URL='http://127.0.0.1:18086' pnpm --filter miniapp test:integration
```

- 登录接口按 IP 每分钟限流 10 次；集成测试包含 8 次登录请求（含 401/409 分支），每次运行前重启 API 进程可重置窗口。
- 测试数据可重复执行：顾客夹具幂等插入；Mock 登录用例使用唯一授权码创建独立用户。

### H5 真实浏览器冒烟

T23 验收套件位于远程分支 `feat/i74-101-acceptance-tests` 的 `e2e/`（仓库当前未声明 `@playwright/test`，由后续集成任务补齐）。T08 交付时使用外部 Playwright + Chromium 对 `dist/h5` 静态构建（本地 HTTP 服务器 SPA fallback + `/api` 代理到 Go API）执行真实浏览器冒烟，10 步全部通过：

1. 首页展示“夜宵共创”、6.60 元口径、`/healthz` 正常，无旧口径；
2. 未登录访问个人中心重定向首页登录面板并携带 `redirect`；
3. 顾客账号密码登录后回跳个人中心，资料/订单入口/提议入口/无商户入口正确，订单与提议占位页可点击到达；
4. 个人中心退出登录回到未登录首页，本地令牌清理且旧令牌访问 `/v1/auth/me` 返回 401；
5. 首页 `login-entry` 登录顾客路径（与 T23 冒烟一致）展示会员态、顾客导航与申请入驻提示；
6. 无商户角色访问商户登录页/工作台仅显示申请入驻，无工作台入口或菜单；
7. 未登录访问商户受保护页重定向商户登录页并携带 `redirect`；
8. 商户账号密码登录进入 `merchant-workbench`，角色/权限与 8 个工作台入口正确；
9. 营业日账单页展示 6.60 元 / 660 分 / `saas_day_fee`，501 时展示降级提示且无错误态、无旧口径；
10. 商户退出后再次访问账单被重定向，登录后按 `redirect` 回跳账单页。

## 已知限制与上游缺口

- `cmd/seed --test` 目前仅创建 `TEST_platform_admin` 与 `TEST_merchant_owner`，缺少 T23 验收依赖的 `TEST_customer`；当前由 `tests/integration/fixtures/test-customer.sql` 临时补齐，待 T04 seed 修复后可移除该补偿说明。
- `/v1/channels`、`/v1/merchant/bills`、`/v1/merchant/dashboard` 当前为 501 `NOT_IMPLEMENTED` 占位；前端已按降级提示处理，账单明细待 T15 接口实现后自动展示。
- `POST /v1/auth/logout` 使用已吊销令牌会返回 401 `UNAUTHENTICATED`（中间件先于幂等处理），与 `docs/api.md` 所述“204 幂等”存在差异；前端退出逻辑按本地必退出处理，已反馈上游确认。
- T23 远程套件中 `e2e/helpers.ts` 读取 `body.token ?? body.session?.token`，而 T06 登录响应字段为 `access_token`；`merchant-h5.spec.ts` 中部分用例引用了未注册的 `/pages/merchant/sessions/index`（当前路由为 `/pages/merchant/session-edit/index`）。上述属上游验收脚本问题，待 T23/后续任务对齐。
- 共享库 `deliciousfood_test` 在被多个任务并发使用时可能被重置；本目录集成测试应按上节使用独立隔离库。
- weapp 真机/微信开发者工具运行需外部环境；本次仅验证 `build:weapp` 编译成功与 H5 真实浏览器链路。
