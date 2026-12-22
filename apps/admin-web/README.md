# apps/admin-web 运营管理后台（T07）

React 18 + TypeScript + Vite 6 + Ant Design 5 + React Router 6 + TanStack Query 5。
所有请求统一经 `packages/api-client` 发出，页面内禁止直接 `fetch` 或硬编码 API 路径。

## 已交付功能（T07）

| 模块 | 路由 | 说明 |
|---|---|---|
| 登录与会话 | `/login` | 账号/密码登录（`POST /v1/auth/login` provider=password），`GET /v1/auth/me` 恢复角色上下文；令牌存 `localStorage`（`df_admin_token`）；退出调用 `POST /v1/auth/logout` 并清令牌 |
| 运营总览 | `/dashboard` | 产品名、6.60 元/有效营业日口径、`/healthz` 与 `/readyz` 探针 |
| 城市运营 | `/cities` | 列表/分页、新建、编辑（编码/名称/时区/状态，表单校验与二次确认） |
| 商户管理 | `/merchants` | 列表/筛选、新建、编辑、绑定代理、转移城市（原因必填） |
| 代理管理 | `/agents` | 列表、新建、编辑、城市授权/收回 |
| 角色授权 | `/role-grants` | 列表/筛选、授予角色（范围/platform/city/merchant/agent）、撤销（原因必填） |
| 用户管理 | `/users` | 用户检索、冻结/解冻、授予角色 |
| 功能开关 | `/feature-flags` | 平台/城市/商户作用域列表与编辑、切换（确认 + 原因必填）、killed 紧急关闭、版本历史与回滚、试点白名单 `pilot_whitelist` 新增/移除、统一错误提示 |
| 审计日志 | `/audit-logs` | 按范围/动作/时间分页查询，详情抽屉展示 before/after JSON、actor、request_id |
| 其他路由 | 其余 12 条 | 保持占位页（由后续任务交付） |

### 权限与路由保护

- `src/lib/permissions.ts` 定义角色及访问规则：
  - `/dashboard`：`BACKOFFICE_ROLES`（platform_admin / city_operator / city_agent / merchant_owner / merchant_staff）
  - 其余 19 条管理路由：仅 `platform_admin`
- `ProtectedLayout`：未登录重定向 `/login` 并记录来源；`AuthProvider` 恢复会话失败（401/403）清除令牌；顶栏提供退出登录。
- 菜单按可访问角色过滤；`RequireRouteAccess` 对无权路由直接渲染 403 `ForbiddenPage`（显示 `FORBIDDEN` 与当前路径），不发起受保护 API 请求。服务端仍按 `role_grant` 强制校验。
- 敏感操作（开关切换/killed/回滚、角色授予/撤销、商户绑定/转移、用户冻结、白名单移除）均有二次确认与成功/失败结果反馈。

### 统一错误提示

`src/lib/errors.ts` 将 `ApiError.code` 映射为统一中文提示：`FEATURE_DISABLED`、`WHITELIST_REQUIRED`、`FORBIDDEN` 等；`ApiErrorAlert` 展示错误码、中文提示、字段错误、原始 `request_id` 与重试按钮。

## 环境变量

见 `apps/admin-web/.env.example`：

- `VITE_PRODUCT_NAME`：产品名称占位（默认“夜宵共创”）
- `VITE_API_BASE_URL`：API 根地址，默认 `/api`（devServer 经代理转发）
- `VITE_API_PROXY_TARGET`：开发代理目标，默认 `http://localhost:8080`

## 构建与单元/组件测试

```bash
pnpm --filter admin-web typecheck
pnpm --filter admin-web test      # Vitest：单元测试 + jsdom 组件/路由集成测试（mock API）
pnpm --filter admin-web build
pnpm lint                         # 根目录 ESLint
```

- 单元测试：`src/lib/{permissions,errors,product,auth,api,admin-api}.test.ts`、`src/router/routes.test.ts`、`src/lib/no-raw-fetch.test.ts`。
- 组件/路由集成测试（jsdom + Testing Library，API 通过 `vi.mock('@/lib/api')` 隔离）：`src/router/permission-routing.test.tsx`、`src/pages/FeatureFlagsPage.test.tsx`、`src/pages/AdminPages.test.tsx`（城市/商户/代理/角色撤销/用户冻结与授权/审计详情）。
- `vitest.config`（`vite.config.ts` 的 `test` 段）默认环境为 `node`；需要 DOM 的测试文件顶部标注 `// @vitest-environment jsdom`，`src/test/setup.ts` 补齐 `localStorage`/`matchMedia`/`ResizeObserver`/`scrollTo` 等 jsdom 能力。

## 真实后端集成测试

`src/integration/real-backend.integration.tsx` 使用真实 Go API、隔离 MySQL 库与真实 `packages/api-client` 请求链路，覆盖：

1. 平台管理员登录与 `/v1/auth/me` 会话、健康探针；
2. 城市/商户/代理创建、查询、更新、城市授权/收回；
3. 角色授权创建、查询、撤销；
4. 功能开关切换、版本历史、回滚、killed 紧急关闭；
5. 试点白名单新增/查询/移除；
6. 审计日志查询；
7. 商户管理员登录成功但访问后台管理接口返回 403 `FORBIDDEN`；
8. 未登录访问返回 401 `UNAUTHENTICATED`；
9. 界面端到端（jsdom 渲染真实 `AppRoutes`）：平台运营经登录页登录 → 总览探针 → 功能开关带原因确认切换；商户管理员菜单隐藏、直接访问 `/feature-flags` 显示 `FORBIDDEN`。

准备隔离环境（示例，勿使用共享/生产库，勿把口令写入仓库）：

```bash
# 1) 准备隔离库并迁移（以本地 docker MySQL 为例）
docker exec <mysql容器> mysql -uroot -p<root密码> -e \
  "CREATE DATABASE deliciousfood_i7485_e2e CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci; \
   GRANT ALL PRIVILEGES ON deliciousfood_i7485_e2e.* TO 'deliciousfood'@'%'; FLUSH PRIVILEGES;"

export DATABASE_URL='mysql://deliciousfood:deliciousfood@tcp(127.0.0.1:3306)/deliciousfood_i7485_e2e?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true'
export JWT_SECRET='<仅本地测试随机值>'
export SESSION_SECRET='<仅本地测试随机值>'
export APP_ENV=test
export HTTP_ADDR=127.0.0.1:18085
(cd services/api && go run ./cmd/migrate up)

# 2) 写入生产种子（含 6 个首期平台级开关）与测试种子（TEST_ 账号）
(cd services/api && SEED_PLATFORM_ADMIN_PASSWORD='<本地口令>' SEED_MERCHANT_ADMIN_PASSWORD='<本地口令>' go run ./cmd/seed --prod)
(cd services/api && SEED_PLATFORM_ADMIN_PASSWORD='<本地口令>' SEED_MERCHANT_ADMIN_PASSWORD='<本地口令>' go run ./cmd/seed --test)

# 3) 启动 API（另开终端或使用脚本管理进程，测试完成后务必停止）
(cd services/api && go run ./cmd/api)

# 4) 运行集成测试（凭据仅通过环境变量注入）
VITE_API_BASE_URL='http://127.0.0.1:18085' \
E2E_PLATFORM_USERNAME='platform_admin' \
E2E_PLATFORM_PASSWORD='<本地口令>' \
E2E_MERCHANT_USERNAME='merchant_owner' \
E2E_MERCHANT_PASSWORD='<本地口令>' \
pnpm --filter admin-web test:integration
```

- 测试数据均带 `T07` 前缀/时间戳唯一编码，白名单与角色授权在用例内清理；重复执行不依赖历史数据。
- 测试账号口令不写入仓库任何文件；禁止在 CI 日志中输出凭据。

## 已知限制

- 后端 `FeatureFlag` DTO 暂未返回 `killed` 字段，列表无法直接展示 killed 状态；前端在紧急关闭成功后展示结果提示，并通过版本历史与审计日志追溯。待服务端补充字段后可在列表中直接标记。
- 未内置 Playwright 浏览器端到端用例；真实浏览器验收由 T23 验收套件执行。本目录的真实后端测试在 jsdom 中渲染真实页面并通过真实 HTTP 请求验证。
- 其余 12 条业务路由仍为占位页，不在 T07 范围。
