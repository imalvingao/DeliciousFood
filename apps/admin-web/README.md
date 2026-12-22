# apps/admin-web 运营管理后台（T07 + T16 + T17 + T19 + T21）

React 18 + TypeScript + Vite 6 + Ant Design 5 + React Router 6 + TanStack Query 5。
所有请求统一经 `packages/api-client` 发出，页面内禁止直接 `fetch` 或硬编码 API 路径。

## 已交付功能（T07 / T16 / T17 / T19 / T21）

| 模块 | 路由 | 说明 |
|---|---|---|
| 登录与会话 | `/login` | 账号/密码登录（`POST /v1/auth/login` provider=password），`GET /v1/auth/me` 恢复角色上下文；令牌存 `localStorage`（`df_admin_token`）；退出调用 `POST /v1/auth/logout` 并清令牌 |
| 运营总览 | `/dashboard` | 按角色展示平台/城市/商户看板：平台管理员经 `GET /v1/admin/dashboard` 查看平台/城市指标与时间/城市筛选，并展示 `AgentDashboardPanel` 代理看板（`city_agent.enabled` 关闭时显示停用提示且不请求）；城市运营/代理经 `GET /v1/agent/dashboard`；商户经 `GET /v1/merchant/dashboard`。分母为 0 的指标显示“—”、说明原因且不出现 NaN。保留产品名、6.60 元/有效营业日口径、`/healthz` 与 `/readyz` 探针；接口返回 501/功能开关关闭时展示能力提示与空数据 |
| 城市运营 | `/cities` | 列表/分页、新建、编辑（编码/名称/时区/状态，表单校验与二次确认） |
| 商户管理 | `/merchants` | 列表/筛选、新建、编辑、绑定代理、转移城市（原因必填） |
| 代理管理 | `/agents` | 列表、新建、编辑、城市授权/收回 |
| 角色授权 | `/role-grants` | 列表/筛选、授予角色（范围/platform/city/merchant/agent）、撤销（原因必填） |
| 用户管理 | `/users` | 用户检索、冻结/解冻、授予角色 |
| 功能开关 | `/feature-flags` | 平台/城市/商户作用域列表与编辑、切换（确认 + 原因必填）、killed 紧急关闭、版本历史与回滚、试点白名单 `pilot_whitelist` 新增/移除、统一错误提示 |
| 审计日志 | `/audit-logs` | 按范围/动作/时间分页查询，详情抽屉展示 before/after JSON、actor、request_id |
| 内容审核与申诉 | `/moderation` | 审核工单（举报/申诉）列表与状态/对象类型筛选、处理弹窗（`uphold`/`reject`/`hide`/`restore`）与申诉裁决（`restore`/`hide`/`reject_content`/`uphold`/`reject`）；通过审计日志 `moderation.case.appeal`（`after_json.appeal_case_id`）与 `moderation.case.create` 关联申诉原单；内容审核队列（待审/已通过/已驳回/已隐藏）支持通过/驳回并必填审核理由；成功/失败均留痕提示 |
| 异常对账 | `/reconcile` | 对账异常列表（默认 `open`，可按 `resolved`/`ignored` 筛选），覆盖 `late_callback`/`amount_mismatch`/`orphan_callback`/`refund_failed` 本地类型筛选与金额汇总；处理弹窗选择 `resolved`/`ignored` 并必填处理说明（≤512 字），写入 `reconcile_case` 与 `audit_log` |
| 数据统计 | `/analytics` | 平台数据分析总览 `GET /v1/admin/analytics/overview`：指标卡、维度数据 JSON 展示；分母为 0 显示“—”与说明，空维度/接口未实现/开关关闭均优雅降级 |
| AI 建议复核 | `/ai-advice` | AI 服务状态卡（`GET /v1/ai/status`）与降级/关闭横幅；`ai.city` 开启时展示城市助手与内容计划入口（`city.recommendation` / `city.content_plan` / `city.training_task`），生成后轮询任务并展示结果与证据窗口/样本量/不确定性；AI 建议列表筛选（范围/助手/状态）、证据窗口/样本量/不确定性说明与“降级输出”标记；降级时明确展示“AI 模型未配置，以下为模板化结果”；详情抽屉；通过（可选说明）、驳回（理由必填 ≤255 字）、反馈（是否采纳/评分/效果说明）；开关关闭或接口未接入时提示且不伪造建议 |
| 知识条目管理 | `/knowledge` | 知识条目列表与状态筛选（草稿/待审核/已发布/已归档）、新建条目（分类/标题/内容/标签）；生命周期操作：提交审核（草稿→待审核）、驳回退回草稿（原因必填）、发布（待审核→已发布，版本递增）、归档（非归档→已归档）；二次确认与成功/失败提示，状态冲突（409）与校验错误统一展示 |
| 分发任务与渠道运营（T19 扩展） | `/distribution-tasks` | 在既有固定路由内以 4 个标签页承载（不新增路由）：**分发任务**（默认待审核 `pending_review`；状态筛选覆盖 draft/pending_review/approved/ready/rejected/published/failed/withdrawn；新建草稿（内容/生效账号/标题/正文/媒体 URL/计划时间/可选 license_id）；草稿/驳回/失败编辑；提交审核；失败任务重试；审核通过（说明可选）/驳回（理由必填 ≤512 字）与留痕提示；撤回；待发布任务人工发布结果回填（publish_ref/publish_url/计划外 published_at/可选 JSON result，校验链接含 `://` 与 JSON 对象）；详情弹窗与归因数据（`available=false` 仅展示缺失说明、不编造计数；`available=true` 展示曝光/点击/归因订单/交易额分转元）；**渠道能力矩阵**（`GET /v1/channels` 六类能力状态与备注、接口是否可用、外部/内部渠道标识）；**渠道账号矩阵**（列表/归属筛选、登记、编辑、撤回授权；仅提交 `access_token_ref`/`refresh_token_ref` 等令牌引用，禁止明文凭证字段；列表仅展示“••••••（已脱敏）”占位，不渲染 credential_ref 或令牌值）；**内容池与授权**（`GET /v1/content-pool` 按城市过滤与 `GET /v1/content-licenses` 列表、新增授权（city_operator/city_agent/merchant × city_pool/channel_distribution/internal，不支持 platform）、撤回授权并提示级联撤回未发布任务与已发布任务 `license_revoked` 通知）。`channel.external=false` 时渠道矩阵、账号矩阵与外部渠道任务按开关提示并只读展示（登记/编辑/撤回/任务写操作禁用，mock 等内部渠道不受影响）；`content.publish` 关闭时创建/提交由服务端拒绝并展示开关说明；接口未就绪（501）展示能力未接入提示且不伪造数据 |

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

- 单元测试：`src/lib/{permissions,errors,product,auth,api,admin-api,format,metrics,adminDomain,t17-api,t19-api}.test.ts`、`src/router/routes.test.ts`、`src/lib/no-raw-fetch.test.ts`。其中 `admin-api.test.ts` 覆盖 T14/T15 前端 API 包装器，`format.test.ts` 覆盖分→元换算（660 分=6.60 元）、元→分及状态/阶段标签映射，`t19-api.test.ts` 覆盖 T19 渠道/内容授权/分发任务包装器。
- 组件/路由集成测试（jsdom + Testing Library，API 通过 `vi.mock('@/lib/api')` 隔离）：`src/router/permission-routing.test.tsx`（含 T16 角色/功能开关菜单与看板）、`src/pages/FeatureFlagsPage.test.tsx`、`src/pages/AdminPages.test.tsx`（城市/商户/代理/角色撤销/用户冻结与授权/审计详情）、`src/pages/OpsPages.test.tsx`（线索看板/模板/培训/巡检/工单）、`src/pages/BillingPages.test.tsx`（账单/费率/账本）、`src/components/AgentDashboardPanel.test.tsx`、`src/pages/ModerationPage.test.tsx`、`src/pages/ReconcilePage.test.tsx`、`src/pages/DashboardPage.test.tsx`、`src/pages/AnalyticsPage.test.tsx`、`src/pages/AiAdvicePage.test.tsx`、`src/pages/KnowledgePage.test.tsx`、`src/pages/DistributionTasksPage.test.tsx`（T17 复核 + T19 渠道矩阵/账号脱敏/内容池授权/任务全流程/AC-03 界面流程/归因与开关只读）。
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
10. T14/T15/T16（真实 API + 隔离库，需先导入 `fixtures/t16-billing.sql`）：代理看板、线索新建/编辑/阶段推进→转化商户、运营模板发布/归档、培训任务下发/反馈自动完成、巡检得分推导结果、工单创建/指派/解决；费率版本创建与唯一 active、660 分/`saas_day_fee` 账单、人工调整（-50 分→610 分及超额调整 400 校验）、确认/标记支付、绑定代理后支付自动记提 132 分收益、账本确认→结算、账单豁免；商户管理员访问城市运营与计费账本接口返回 403 `FORBIDDEN`；
11. T16 界面端到端：线索看板、模板、培训、巡检、工单展示真实后端数据；账单 660 分=6.60 元与详情、费率版本 vN/660 分/2000 bp、代理收益账本已结算/1.32 元/132 分；功能开关关闭时菜单隐藏且 `/v1/agent/*` 返回 403 `FEATURE_DISABLED`；
12. T17（真实 API + 隔离库）：内容待审 → 平台审核通过 → 举报 `open` 工单 → `uphold` 处理 → 商户申诉 → 审计日志关联 `appeal_case_id` → 申诉裁决 `restore`；mock 支付回调（HMAC 验签）生成 `orphan_callback` → 对账列表筛选 → 处理为 `ignored` → 审计与重复处理 409；
13. T17 界面端到端：`/moderation` 内容审核队列通过真实待审内容；`/reconcile` 通过界面弹窗处理真实孤儿回调工单；
14. T17 降级验证：`/v1/admin/dashboard`、`/v1/admin/analytics/overview`、`/v1/merchant/dashboard` 当前返回 501 `NOT_IMPLEMENTED` 时，相关页面显示“尚未接入”提示且不崩溃、不展示伪造数据；已交付的 `/v1/ai/*`、`/v1/channels`、`/v1/admin/distribution-tasks*`、`/v1/distribution-tasks*` 真实可达；
15. T21（真实 API + 隔离库 + 真实 worker）：AI 建议全链路（`/v1/ai/status`、城市助手内容计划生成/轮询、证据窗口与样本量、降级提示、列表筛选、通过/重复通过 409、反馈持久化、驳回校验与状态流转）、知识条目生命周期（新建草稿→提交审核→发布 v2→归档及重复操作 409、驳回退回草稿）；界面端到端覆盖 `/ai-advice` 城市助手生成与 `ai.city` 关闭隐藏、AI 建议列表通过/驳回/反馈、`/knowledge` 新建→提交→发布→归档；
16. T19（真实 API + 隔离库 + 界面）：渠道能力矩阵、渠道账号登记（仅令牌引用且响应/页面不泄露引用或明文）、内容池与授权（city_pool 授权可见与界面撤回后移出内容池）、`/distribution-tasks` 标签页新建草稿 → 提交审核 → 审核通过 → 待发布 → 人工发布回填 → 已发布 → 详情归因 `available=false` 不编造计数 → 渠道分发授权撤回后已发布任务保留 `published` 且 `publish_result.license_revoked=true` → 未发布任务授权撤回级联 `withdrawn` → 界面撤回任务；以及 `channel.external=false` 时渠道矩阵/账号矩阵只读提示、登记账号被 403 `FEATURE_DISABLED` 拒绝。

> T17/T19/T21 真实后端依赖 T06（登录会话）、T07（组织/角色/开关/审计）、T10（支付/对账）、T11（内容/举报/申诉）、T14（代理看板）与 T20（AI 生成/建议/知识条目/worker）。当前分支已同步 T21 前端集成链头（包含 T12/T13/T16/T17/T21 与 T06 登录后端 `internal/channelauth`）；本次验证直接使用当前分支构建的 API 与 worker（隔离 MySQL 库，已迁移至 0009），前端使用当前分支代码，无需临时 detached worktree 或额外合并服务端代码。
>
> T21 AI 生成需同时启动 API 与 worker（同一 `DATABASE_URL`）；正常结果使用 `AI_PROVIDER=mock`，降级模板结果将 `AI_PROVIDER` 留空，并设置 `WORKER_POLL_INTERVAL=200ms` 缩短等待。集成测试在两种模式下均执行并通过。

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
export MOCK_PAYMENT_SECRET='<仅本地测试随机值，须与 E2E_MOCK_PAYMENT_SECRET 一致>'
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
E2E_MOCK_PAYMENT_SECRET='<与 API 启动时 MOCK_PAYMENT_SECRET 一致的本地测试值>' \
pnpm --filter admin-web test:integration

# T21 AI 生成需 API + worker 同时运行（另一终端启动 worker，环境变量与 API 相同）
(cd services/api && go run ./cmd/worker)
```

- T07/T17/T19 测试数据均带 `T07`/`T17`/`TEST_T19` 前缀与时间戳唯一编码，白名单、角色授权与临时修改的开关（`pilot.whitelist_only`、`moderation.auto_approve`、`channel.external`、`content.publish`）在用例内恢复；重复执行不依赖历史数据（登录令牌在 T17 用例内缓存，避免触发登录限流）。T19 用例需临时开启 `channel.external=true` 才能经 `POST /v1/channel-accounts` 登记测试账号（服务端开关策略对登记接口生效），用例结束在 `finally` 中恢复原值。**每次重新运行集成测试前请重新导入 `fixtures/t16-billing.sql`**（会重置 T15/T16 账单、代理与账本夹具，避免历史状态导致 610 分断言偏差）；若重复运行触发登录限流，重启 API 进程即可重置窗口。
- T21 与 T19 城市选择：隔离库同时存在 `seed --prod` 的示例城市与 `TEST_CITY`，城市内容池用例按内容归属商户的 `city_id` 选择对应有效城市，不取列表中第一个 active 城市。
- 测试账号口令不写入仓库任何文件；禁止在 CI 日志中输出凭据。

## 已知限制（T17 / T19）

- 当前分支后端 `/v1/admin/dashboard`、`/v1/admin/analytics/overview`、`/v1/merchant/dashboard` 仍返回 501 `NOT_IMPLEMENTED`；页面以“接口尚未接入”能力提示与空数据降级，不伪造指标或建议。`/v1/ai/*`、`/v1/channels`、渠道账号与授权、内容池、分发任务接口已由 T18/T20 后端实现并可联调。
- T19 界面沿用 `/distribution-tasks` 单一固定路由的 4 个标签页，未新增受保护路由；如需独立 URL 深链标签页需先调整架构 §8.2 路由清单与 `routes.test.ts`。
- `channel.external=false` 时账号登记/编辑/撤回与外部渠道任务写操作在前端只读禁用，服务端同时按功能开关策略拒绝（返回 403 `FEATURE_DISABLED` / `details.feature_key`）；mock 等内部渠道不受影响。
- 渠道能力矩阵与账号列表的“只读/禁用”判断依据 `GET /v1/channels` 返回的外部渠道禁用状态与 `channel.external` 备注；若渠道接口不可用，页面按空能力信息展示并依赖服务端兜底校验。
- 归因数据仅在存在分享/归因事件时由服务端返回 `available=true`；缺失时页面仅展示 `note` 与缺失提示，不展示或推算任何计数。归因交易额按“分 → 元”展示（`gmv_fen / 100`，保留两位小数）。
- 契约差异（前端侧兼容，未修改服务端）：`ReconcileCase` OpenAPI 枚举仍为旧集合（`payment_mismatch/...`），服务端实际返回 `late_callback/amount_mismatch/orphan_callback/refund_failed`，前端按 `string` 兼容并展示中文标签；`ModerationCase` DTO 暂未返回 `appeal_of`，前端通过 `GET /v1/admin/audit-logs?action=moderation.case.appeal` 的 `after_json.appeal_case_id` 与 `moderation.case.create` 的 `after_json.appeal_of` 建立申诉关联；`MetricCard.value` 契约声明为 `number`，前端兼容 `null`（分母为 0 时经 `formatMetric` 展示“— + 原因”，不出现 NaN）。
- 后端 `FeatureFlag` DTO 暂未返回 `killed` 字段，列表无法直接展示 killed 状态；前端在紧急关闭成功后展示结果提示，并通过版本历史与审计日志追溯。待服务端补充字段后可在列表中直接标记。
- Playwright 真实浏览器 E2E：T12 顾客端见根目录 `playwright.config.ts` 与 `apps/miniapp/e2e/t12-customer-flow.spec.ts`；T21 admin-web + miniapp H5 冒烟见 `playwright.t21.config.ts`、`e2e/t21/global-setup.mjs`、`apps/admin-web/e2e/t21-admin.spec.ts`、`apps/miniapp/e2e/t21-miniapp.spec.ts`（真实 Go API + worker、隔离库 0009、`TEST_` 账号、`dist` 静态产物，支持 `T21_E2E_AI_PROVIDER=mock|degraded`）。本目录的真实后端集成测试同样在 jsdom 中渲染真实页面并通过真实 HTTP 请求验证。
- T21 测试基线（合并 T12/T16/T17/T19 后实测）：`pnpm --filter admin-web test` 全量 26 个测试文件 / 210 条用例连续 3 次通过；真实后端集成 `real-backend.integration.tsx` 在 `AI_PROVIDER=mock` 与 `AI_PROVIDER` 留空降级两种模式各 23/23 通过（覆盖 T07/T16/T17/T19/T21）；Playwright T21 冒烟在 mock 与 degraded 两种模式各 5/5 通过（admin-web 3 条 + miniapp 2 条）。重新运行前需按上节重新导入 `t16-billing.sql` 并重启 API/worker。
- 校验断言稳定性：admin-web 内所有 AntD Form 必填/格式校验错误文案断言统一使用 `src/test/expectValidationText.ts`（显式 `waitFor`，10s 超时、50ms 轮询）等待异步校验结果，覆盖 T17/T19/T21 页面（`DistributionTasksPage`、`ModerationPage`、`AdminPages`、`BillingPages`、`ReconcilePage`、`AiAdvicePage`、`FeatureFlagsPage`、`KnowledgePage`、`OpsPages` 及登录路由测试），避免慢速 CI runner 下默认 1s `findByText` 超时；断言文案与业务校验强度不变。

### T21 Playwright 真实浏览器冒烟（admin-web + miniapp H5）

前置：隔离库已 `migrate up` 至 0009 并完成 `seed --prod` 与 `seed --test`（生成 `TEST_platform_admin` / `TEST_merchant_owner`），已构建 `apps/admin-web/dist` 与 `apps/miniapp/dist/h5`，已编译 API/worker（或配置 `T21_E2E_GO_BIN`）。不要将凭据写入仓库。

```bash
# 隔离库与构建（口令仅通过环境变量注入）
pnpm --filter admin-web build
pnpm --filter miniapp build:h5
(cd services/api && go build -o ../../.tmp-t21/bin/api ./cmd/api && go build -o ../../.tmp-t21/bin/worker ./cmd/worker)

T21_E2E_AI_PROVIDER=mock \
T21_E2E_DATABASE_URL='mysql://deliciousfood:deliciousfood@tcp(127.0.0.1:3306)/deliciousfood_t21_test?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true' \
T21_E2E_API_BIN="$PWD/.tmp-t21/bin/api" \
T21_E2E_WORKER_BIN="$PWD/.tmp-t21/bin/worker" \
pnpm exec playwright test -c playwright.t21.config.ts

# 降级模式：同一命令改为 T21_E2E_AI_PROVIDER=degraded
```

- `apps/admin-web/e2e/t21-admin.spec.ts`（3 条）：城市助手 + 内容计划、AI 建议列表/详情（证据窗口/样本量/不确定性/降级标记）、通过/驳回校验与审计/反馈、知识生命周期新建→提交→发布→归档。
- `apps/miniapp/e2e/t21-miniapp.spec.ts`（2 条）：素材助手 4 项任务 + 经营助手 3 项任务（证据/样本/不确定性/降级原文案/不自动发布）、结果编辑/复制/重置与反馈、开关关闭隐藏入口及直达页禁用提示。
- 可用环境变量：`T21_E2E_AI_PROVIDER`、`T21_E2E_API_PORT`（默认 18087）、`T21_E2E_ADMIN_WEB_PORT`（默认 4183）、`T21_E2E_MINIAPP_WEB_PORT`（默认 4184）、`T21_E2E_DATABASE_URL`、`T21_E2E_API_BIN`、`T21_E2E_WORKER_BIN`、`T21_E2E_GO_BIN`、`T21_E2E_JWT_SECRET`、`T21_E2E_SESSION_SECRET`、`T21_E2E_MOCK_PAYMENT_SECRET`、`T21_E2E_WORKER_POLL_INTERVAL`（默认 200ms）、`T21_E2E_SKIP_BUILD_CHECK=1`。测试结束时仅终止本次启动的精确子进程组并清理临时 blob 目录。实测 mock 5/5（24.1s）、degraded 5/5（24.4s）。
- 账单调整审批：当前 OpenAPI 与服务端仅提供即时生效的人工调整接口（无独立待审批/审批端点），因此前端调整弹窗明确提示“调整提交后立即生效（视为已完成审批）”并调用调整接口，由服务端记录 `approved_by` 与审计日志；未虚构独立审批流。待契约提供审批端点后再扩展待审批/审批界面。
