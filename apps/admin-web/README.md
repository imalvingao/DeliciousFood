# apps/admin-web 运营管理后台（T07 / T16）

React 18 + TypeScript + Vite 6 + Ant Design 5 + React Router 6 + TanStack Query 5。
所有请求统一经 `packages/api-client` 发出，页面内禁止直接 `fetch` 或硬编码 API 路径。

## 已交付功能

### 平台基础能力（T07）

| 模块 | 路由 | 说明 |
|---|---|---|
| 登录与会话 | `/login` | 账号/密码登录（`POST /v1/auth/login` provider=password），`GET /v1/auth/me` 恢复角色上下文；令牌存 `localStorage`（`df_admin_token`）；退出调用 `POST /v1/auth/logout` 并清令牌 |
| 运营总览 | `/dashboard` | 产品名、6.60 元/有效营业日口径、`/healthz` 与 `/readyz` 探针；T16 接入代理看板（见下） |
| 城市运营 | `/cities` | 列表/分页、新建、编辑（编码/名称/时区/状态，表单校验与二次确认） |
| 商户管理 | `/merchants` | 列表/筛选、新建、编辑、绑定代理、转移城市（原因必填） |
| 代理管理 | `/agents` | 列表、新建、编辑、城市授权/收回 |
| 角色授权 | `/role-grants` | 列表/筛选、授予角色（范围/platform/city/merchant/agent）、撤销（原因必填） |
| 用户管理 | `/users` | 用户检索、冻结/解冻、授予角色 |
| 功能开关 | `/feature-flags` | 平台/城市/商户作用域列表与编辑、切换（确认 + 原因必填）、killed 紧急关闭、版本历史与回滚、试点白名单 `pilot_whitelist` 新增/移除、统一错误提示 |
| 审计日志 | `/audit-logs` | 按范围/动作/时间分页查询，详情抽屉展示 before/after JSON、actor、request_id |

### 城市运营与计费账本（T16）

| 模块 | 路由 | 说明 |
|---|---|---|
| 招募线索 | `/leads` | 线索看板（按阶段分列）与列表；新建/编辑、阶段推进（`lead→contacted→visited→onboarding→contract_signed→active`，可标记 `lost`）、线索转商户；后端状态冲突 409 统一展示 |
| 模板管理 | `/templates` | 运营模板列表/筛选、新建、查看内容、发布（draft/pending_review→published）、归档；覆盖菜单发布/备餐/定价/押金/共创/留存等分类与平台/城市/商户作用域 |
| 培训任务 | `/training` | 培训任务列表/筛选、下发（指定商户/代理主体）、状态推进、提交反馈（自动完成 pending/in_progress/overdue） |
| 巡检记录 | `/inspections` | 巡检列表/筛选、新建（0–100 分自动推导通过/待整改/不通过）、详情抽屉展示检查项/媒体/附件与整改说明 |
| 服务工单 | `/tickets` | 工单列表/状态筛选、新建（投诉/支持/异常订单/巡检跟进，优先级与指派）、状态流转与解决方案登记 |
| 营业日账单 | `/bills` | 列表（城市/商户/营业日筛选）、详情抽屉、确认、标记已支付、豁免（原因必填）、人工调整（元输入→分提交，校验非零且应付不为负；成功后立即生效并刷新）；金额同时展示“元”与“分”（660 分显示为 `6.60 元` / `660 分`） |
| 费率版本 | `/tariffs` | 版本列表、新建（`saas_day_fee`、元→分、分成基点 `ratio_bp` 显示 `bp（%）`、生效时间、draft/active）；新建 active 版本自动使旧 active 版本失效 |
| 代理收益账本 | `/agent-ledger` | 按代理/状态查询账本；展示来源类型、来源单据、营业日、带符号金额（元 + 分）、状态；待确认→已确认→已结算流转（含二次确认） |
| 运营总览扩展 | `/dashboard` | `AgentDashboardPanel` 展示代理看板：授权城市、商户数/活跃商户、待跟进线索、未关闭工单、待确认/已确认/已结算收益（元）、线索阶段分布、培训状态分布；`city_agent.enabled` 全局关闭时平台管理员看到停用提示，城市运营/代理按授权范围加载，其他角色不请求 |

### 权限、路由与功能开关

- `src/lib/permissions.ts` 定义角色及访问规则：
  - `/dashboard`：`BACKOFFICE_ROLES`（platform_admin / city_operator / city_agent / merchant_owner / merchant_staff）
  - `/leads`、`/training`、`/inspections`、`/tickets`：`OPS_ROLES`（platform_admin 可代管，city_operator / city_agent 按授权城市/代理隔离）
  - 其余管理路由（含 `/bills`、`/tariffs`、`/agent-ledger`、`/templates`）：仅 `platform_admin`
- 菜单按角色与平台级功能开关共同过滤：`requiresFlags` 中任一全局开关关闭时隐藏对应菜单（`/leads`、`/training`、`/inspections`、`/tickets` 依赖 `city_agent.enabled`；`/bills`、`/tariffs` 依赖 `billing.saas_fee`；`/agent-ledger` 依赖 `agent_revenue.enabled`；`/templates` 不依赖上述开关）。
- `ProtectedLayout`：未登录重定向 `/login` 并记录来源；`AuthProvider` 恢复会话失败（401/403）清除令牌；顶栏提供退出登录。
- `RequireRouteAccess` 对无权路由直接渲染 403 `ForbiddenPage`（显示 `FORBIDDEN` 与当前路径），不发起受保护 API 请求。服务端仍按 `role_grant` 与功能开关强制校验（直访关闭菜单的页面由接口返回 `FEATURE_DISABLED` 并展示统一错误）。
- 敏感操作（开关切换/killed/回滚、角色授予/撤销、商户绑定/转移、用户冻结、白名单移除、账单确认/支付/豁免/调整、账本确认/结算）均有二次确认与成功/失败结果反馈。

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

- 单元测试：`src/lib/{permissions,errors,product,auth,api,admin-api,format}.test.ts`、`src/router/routes.test.ts`、`src/lib/no-raw-fetch.test.ts`。其中 `admin-api.test.ts` 覆盖 T14/T15 全部前端 API 包装器的 URL/方法/请求体，`format.test.ts` 覆盖分→元换算（660 分=6.60 元）、元→分及状态/阶段标签映射。
- 组件/路由集成测试（jsdom + Testing Library，API 通过 `vi.mock('@/lib/api')` 隔离）：`src/router/permission-routing.test.tsx`（含 T16 角色/功能开关菜单与看板）、`src/pages/FeatureFlagsPage.test.tsx`、`src/pages/AdminPages.test.tsx`、`src/pages/OpsPages.test.tsx`（线索看板/模板/培训/巡检/工单）、`src/pages/BillingPages.test.tsx`（账单/费率/账本）、`src/components/AgentDashboardPanel.test.tsx`。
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
9. 界面端到端（jsdom 渲染真实 `AppRoutes`）：平台运营经登录页登录 → 总览探针 → 功能开关带原因确认切换；商户管理员菜单隐藏、直接访问 `/feature-flags` 显示 `FORBIDDEN`；
10. T14 城市运营真实接口：代理看板、线索新建/编辑/阶段推进（含非法流转 409）→转化商户、运营模板发布/归档、培训任务下发/反馈自动完成、巡检得分推导结果、工单创建/指派/解决；
11. T15 计费与账本真实接口：费率版本创建与唯一 active、账单 660 分/`saas_day_fee` 读取、人工调整（-50 分→610 分及超额调整 400 校验）、确认/标记支付、绑定代理后支付自动记提 132 分收益、账本确认→结算、账单豁免；
12. T16 权限边界：商户管理员访问城市运营与计费账本接口返回 403 `FORBIDDEN`；
13. T16 界面端到端：线索看板、模板、培训、巡检、工单展示真实后端数据；
14. T16 界面端到端：账单 660 分=6.60 元与详情、费率版本 vN/660 分/2000 bp、代理收益账本已结算/1.32 元/132 分；
15. T16 功能开关关闭：平台管理员菜单按 `city_agent.enabled` / `agent_revenue.enabled` 隐藏对应菜单，直访 `/v1/agent/*` 返回 403 `FEATURE_DISABLED`。

准备隔离环境（示例，勿使用共享/生产库，勿把口令写入仓库）：

```bash
# 1) 准备隔离库并迁移（以本地 docker MySQL 为例）
docker exec <mysql容器> mysql -uroot -p<root密码> -e \
  "CREATE DATABASE deliciousfood_i7494_e2e CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci; \
   GRANT ALL PRIVILEGES ON deliciousfood_i7494_e2e.* TO 'deliciousfood'@'%'; FLUSH PRIVILEGES;"

export DATABASE_URL='mysql://deliciousfood:deliciousfood@tcp(127.0.0.1:3306)/deliciousfood_i7494_e2e?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true'
export JWT_SECRET='<仅本地测试随机值>'
export SESSION_SECRET='<仅本地测试随机值>'
export APP_ENV=test
export HTTP_ADDR=127.0.0.1:18094
(cd services/api && go run ./cmd/migrate up)

# 2) 写入生产种子（含 6 个首期平台级开关）与测试种子（TEST_ 账号）
(cd services/api && SEED_PLATFORM_ADMIN_PASSWORD='<本地口令>' SEED_MERCHANT_ADMIN_PASSWORD='<本地口令>' go run ./cmd/seed --prod)
(cd services/api && SEED_PLATFORM_ADMIN_PASSWORD='<本地口令>' SEED_MERCHANT_ADMIN_PASSWORD='<本地口令>' go run ./cmd/seed --test)

# 3) 导入 T16 账单/代理夹具（仅隔离测试库；T15 worker 账单无 HTTP 建账接口，必须导入）
docker exec -i <mysql容器> mysql -uroot -p<root密码> deliciousfood_i7494_e2e \
  < apps/admin-web/src/integration/fixtures/t16-billing.sql

# 4) 启动 API（另开终端或使用脚本管理进程，测试完成后务必停止）
(cd services/api && go run ./cmd/api)

# 5) 运行集成测试（凭据仅通过环境变量注入）
VITE_API_BASE_URL='http://127.0.0.1:18094' \
E2E_PLATFORM_USERNAME='TEST_platform_admin' \
E2E_PLATFORM_PASSWORD='<本地口令>' \
E2E_MERCHANT_USERNAME='TEST_merchant_owner' \
E2E_MERCHANT_PASSWORD='<本地口令>' \
pnpm --filter admin-web test:integration
```

- `fixtures/t16-billing.sql` 为 `cmd/seed --test` 创建的 `TEST_MERCHANT` 幂等准备 3 条不同营业日的 pending 账单（2025-01-01/02/03，各 660 分）、测试平台 v1 active 费率（660 分 / 2000 bp）与同平台测试代理 `T16-INT-AGENT`；每次导入会清理并重建上述 T16 账单、调整单、收益账本、代理城市授权与商户绑定。重复执行前请重新导入该夹具。夹具仅用于隔离测试库，禁止对共享/生产库执行。
- T16 用例开始时会临时开启 `city_agent.enabled`、`billing.saas_fee`、`agent_revenue.enabled`（若存在 killed 紧急关闭则先通过版本历史回滚解除），`afterAll` 恢复为运行前的 enabled 值；因此必须使用隔离环境。
- 测试数据均带 `T07`/`T16` 前缀/时间戳唯一编码，角色授权等在用例内处理；重复执行不依赖历史数据。
- 测试账号口令不写入仓库任何文件；禁止在 CI 日志中输出凭据。

## 已知限制

- 后端 `FeatureFlag` DTO 暂未返回 `killed` 字段，列表无法直接展示 killed 状态；前端在紧急关闭成功后展示结果提示，并通过版本历史与审计日志追溯。待服务端补充字段后可在列表中直接标记。
- 未内置 Playwright 浏览器端到端用例；真实浏览器验收由 T23 验收套件执行。本目录的真实后端测试在 jsdom 中渲染真实页面并通过真实 HTTP 请求验证。
- 账单调整审批：当前 OpenAPI 与服务端仅提供即时生效的人工调整接口（无独立待审批/审批端点），因此前端调整弹窗明确提示“调整提交后立即生效（视为已完成审批）”并调用调整接口，由服务端记录 `approved_by` 与审计日志；未虚构独立审批流。待契约提供审批端点后再扩展待审批/审批界面。
- 其余 6 条业务路由仍为占位页：`/moderation`、`/distribution-tasks`、`/reconcile`、`/knowledge`、`/ai-advice`、`/analytics`。
