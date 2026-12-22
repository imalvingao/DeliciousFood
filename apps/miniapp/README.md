# apps/miniapp 小程序端（T03 + T08 + T12 + T13 + T21）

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

## 已交付功能（T13 商户工作台全流程）

| 模块 | 实现位置 | 说明 |
|---|---|---|
| 场次管理 | `src/pages/merchant/session-edit/index.tsx`、`src/services/merchant-trade.ts` | 场次列表/新建空白草稿/复制最近已发布场次（服务端次日起）、编辑标题/营业日/开始结束时间/地址/经纬度/备注、菜品库选品与价格数量、时段容量、保存草稿、发布校验与发布；地址变更/取消营业日走后端批量通知与退款链路 |
| 场次素材与分享 | `src/pages/merchant/session-media/index.tsx`、`src/services/merchant-content.ts`、`src/services/miniapp-api.ts` | 本地文件选择/字节读取、预签名直传、SHA-256 校验完成上传、素材列表与小图/视频预览、生成海报与分享卡并解析分享 token；原始二进制传输封装在 `miniapp-api.ts` |
| 订单与备菜 | `src/pages/merchant/orders/index.tsx`、`src/config/merchant.ts` | 按状态筛选订单、确认订单、查看订单详情；按场次查看备菜汇总（菜品数量/总份数）与时段容量、调整时段容量；切换场次时清理旧汇总并用请求序号防过期响应覆盖 |
| 核销 | `src/pages/merchant/redeem/index.tsx` | 输入 `booking_no` 或单点号 `redeem_token` 核销；重复核销 409 `ALREADY_REDEEMED` 展示“订单已核销，不可重复核销”；并发防重复提交（按钮 busy + ref 锁）并展示已核销提示 |
| 退款处理 | `src/pages/merchant/refunds/index.tsx` | 按订单号/状态查询可退款订单并发起退款，展示退款中/已退款/失败结果；已核销订单不可退款（403）错误归一化展示 |
| 地点变更通知与取消营业 | `src/pages/merchant/session-edit/index.tsx`、`src/pages/merchant/orders/index.tsx` | 场次地址变更提示并展示受影响订单自动退款结果；取消营业日批量退款结果与提示 |
| 商户看板 | `src/pages/merchant/dashboard/index.tsx` | 展示商户上下文、角色与权限过滤入口；调用 `GET /v1/merchant/dashboard` 展示指标；接口返回 501 时降级展示“经营看板暂未开放”提示（`dashboard-unavailable-notice`），不阻断其他入口 |
| 提议管理 | `src/pages/merchant/ideas/index.tsx` | 列表/状态筛选、查看提议、回复、接受并发布为场次（含列表刷新与错误展示） |
| 评价回复 | `src/pages/merchant/reviews/index.tsx` | 商户评价列表、查看评分/内容、提交回复并展示成功/错误提示 |
| 共享组件与规则 | `src/components/MerchantPageShell.tsx`、`src/components/FieldInput.tsx`、`src/config/merchant.ts` | 统一商户页面加载/错误/成功提示壳层，表单字段组件；状态中文标签、分转元、UTC 时间格式化/严格解析、草稿校验、核销输入识别、指标格式化、人数汇总等纯函数及单测 |

## 已交付功能（T21 商户 AI 助手）

| 模块 | 实现位置 | 说明 |
|---|---|---|
| 素材助手 | `src/pages/merchant/ai-material/index.tsx`、`src/components/AiAssistantWorkspace.tsx` | 群文案、海报文案、短视频脚本、直播提纲；选择任务、填写可选补充说明后生成并轮询结果；展示证据窗口、样本量、不确定性说明与“生成结果不会自动发布”提示；生成结果可编辑、重置、复制到剪贴板；提交是否采纳与效果说明反馈；展示历史建议并可回看 |
| 经营助手 | `src/pages/merchant/ai-business/index.tsx`、`src/components/AiAssistantWorkspace.tsx` | 备菜预测、发布时机、试做建议；与素材助手共用工作区交互（证据/不确定性/编辑复制/反馈/历史） |
| 工作台入口 | `src/pages/merchant/dashboard/index.tsx` | 读取 `GET /v1/ai/status`，按 `assistants.material` / `assistants.business` 开关显示或隐藏“AI 素材助手”“AI 经营助手”入口；状态请求失败时不显示入口，不阻断其他工作台功能 |
| AI 公共配置与纯函数 | `src/config/ai-assistant.ts`、`src/services/ai-assistant.ts` | 任务选项与输入标签、约束构造、降级文案（“AI 模型未配置，以下为模板化结果”）、证据窗口解析、结果文本格式化、助手开关判断；服务封装 `getAiStatus` / `createAiAdvice` / `getAiAdvice` / `listAiAdvice` / `feedbackAiAdvice` |
| 降级与开关 | `src/components/AiAssistantWorkspace.tsx` | 服务降级时页面横幅与结果区明确展示“AI 模型未配置，以下为模板化结果”及降级原因；助手开关关闭或接口未接入时展示提示且不提供生成；接口错误可重试 |

## 已交付功能（T12 顾客端全流程）

复用 T08 登录态、角色分流与 `packages/api-client`；所有请求均经 `src/services/customer.ts` 调用 `api-client`，页面不直接发起请求。

| 模块 | 实现位置 | 说明 |
|---|---|---|
| 商户专属主页 | `src/components/MerchantHome.tsx`、`src/pages/customer/home/index.tsx` | 解析 `share_token`（携带登录态时加入入口白名单）；展示商户信息、今日场次/菜品预览、售罄与满时段状态、`rule_snapshot` 原文（规则版本、订金比例、抵扣/退款/爽约/截止时间）；支持关注/取消关注、复制分享链接并上报分享事件；未登录展示登录引导并保留 `share_token` 等上下文 |
| 预约下单 | `src/pages/customer/booking/index.tsx` | 选时段/人数/菜品（售罄禁用、满时段禁用提示）；试算菜品总额、订金（`ceil(total × bp / 10000)`）与到店尾款；规则确认步骤完整展示 `rule_snapshot` 抵扣/退款/爽约/截止时间/版本；提交订单携带 `Idempotency-Key`；支持 Mock 支付与微信支付占位；支付后轮询 `GET /v1/payments/{id}` 并显示订单号；处理 `STOCK_INSUFFICIENT`、`SLOT_FULL`、`BOOKING_EXPIRED`、`FEATURE_DISABLED`、`WHITELIST_REQUIRED` 等错误提示 |
| 我的订单/详情 | `src/pages/customer/bookings/index.tsx` | 订单列表（状态筛选、支付/退款状态）；订单详情展示并校验 `rule_snapshot` 与下单时一致、支付/退款记录、核销码与二维码 payload（`dfredeem://...`，支持刷新核销码）、地点变更通知（变更后地址、确认知悉、申请退款；已自动退款时提示无需重复申请）、取消/退款入口 |
| 订单评价 | `src/pages/customer/review/index.tsx` | 已核销订单提交评分（1–5）、内容、图片地址；展示评价成功与已提交内容；重复评价等错误提示 |
| 共创提议 | `src/pages/customer/ideas/index.tsx` | 提交提议（标题/说明）、投票/取消投票、评论、展示票数与评论数、状态/进度步骤、分享卡/分享链接 |
| 规则快照卡片 | `src/components/RuleSnapshotCard.tsx` | 规则确认页与订单详情复用的展示组件，直接渲染服务端 `rule_snapshot` 文案（不写死退订规则） |
| 错误提示组件与口径 | `src/components/CustomerErrorNotice.tsx`、`src/config/customer-flow.ts` | 统一错误码提示与稳定 testid（`slot-full-notice`、`stock-insufficient-notice`、`feature-disabled-notice`、`whitelist-required-notice` 等）、可重试判定、金额/状态/时间格式化与表单校验 |
| 服务层 | `src/services/customer.ts` | 封装商户今日主页/场次/关注/分享卡解析与事件上报、下单/订单/支付/退款/取消/变更知悉/核销码/评价、共创提议/投票/评论，全部经 `api-client` |

## 路由与访问控制

路由清单定义在 `src/config/routes.ts`，与 `src/app.config.ts` 的 `pages` 顺序一致：

- 顾客端（登录后可访问）：`pages/customer/home/index`、`booking/index`、`bookings/index`、`review/index`、`ideas/index`、`profile/index`。
- 商户端（`merchant_owner` / `merchant_staff` 且具备 `merchant_context.merchant_id`）：`pages/merchant/login/index`（公开登录入口）、`dashboard/index`、`session-edit/index`、`session-media/index`、`orders/index`、`redeem/index`、`refunds/index`、`ideas/index`、`reviews/index`、`bills/index`、`ai-material/index`、`ai-business/index`。

规则：

- 未登录访问受保护页：顾客页 → `/pages/customer/home/index?login=1&redirect=<encoded>`；商户页 → `/pages/merchant/login/index?redirect=<encoded>`。
- 已登录但无商户角色：渲染 `merchant-apply-notice`（申请入驻提示），不渲染工作台内容与菜单。
- 已登录商户角色但缺少商户上下文：渲染 `merchant-context-missing` 提示。
- 商户角色但缺少页面权限：渲染 `permission-denied`，不渲染页面内容；店员权限由登录态 `merchant_context.permissions` / 角色默认权限与 `role_grant` 控制，owner 专属页面（场次编辑、素材、退款、提议、评价）不向未授权店员展示。

## 产品与计费口径

- SaaS 日费：660 分 / 有效营业日（展示为 `6.60 元 / 有效营业日`），`fee_type=saas_day_fee`，按 `tariff_version` 版本化；`UNIQUE(merchant_id, business_day, fee_type)`。
- 产品名称占位“夜宵共创”（`src/config/product.ts`；`TARO_APP_PRODUCT_NAME` 可覆盖）。
- 顾客端与商户端页面均不得展示旧口径 `9.9`、`990`、`首期免费`。

## 环境变量

见 `apps/miniapp/.env.example`（Taro 仅注入 `TARO_APP_` 前缀；未配置时 `config/index.ts` 注入空串默认值）：

- `TARO_APP_API_BASE_URL`：API 根地址（不含末尾斜杠）；留空时 H5 默认 `/api`、weapp 默认 `http://localhost:8080`。
- `TARO_APP_API_PROXY_TARGET`：H5 devServer 的 `/api` 代理目标，默认 `http://localhost:8080`（路径重写去掉 `/api` 前缀）。
- `TARO_APP_PRODUCT_NAME`：产品名称占位（默认“夜宵共创”）。
- `MINIAPP_API_BASE_URL`：仅集成测试使用，指定真实 Go API 地址（如 `http://127.0.0.1:18131`）；测试配置默认 `http://127.0.0.1:8080`。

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

当前基线（T21 交付）：单元测试 85/85 通过（10 个测试文件，含 `src/config/customer-flow.test.ts` 13 项、新增 `src/config/ai-assistant.test.ts`；路由清单 18 页 = 顾客端 6 + 商户端 12），组件测试 114/114 通过（9 个文件，含 `tests/components/customer-flow.test.tsx` 35 项与 `tests/components/merchant-ai-assistant.test.tsx` 12 项）。真实后端集成测试：T08 `auth-role-profile.integration.tsx` 6/6、T12 `customer-flow.integration.tsx` 7/7、T13 `merchant-workbench.integration.tsx` 4/4、T21 `ai-assistant.integration.tsx` 3/3（`AI_PROVIDER=mock` 与 `AI_PROVIDER` 留空降级两种模式各执行一次）。Playwright E2E 见 `e2e/t12-customer-flow.spec.ts`（5 条）与 `e2e/t21-miniapp.spec.ts`（2 条，T21 mock/degraded 各 2/2 通过）。

- 单元测试覆盖：路由表与页面文件一致性、产品/计费口径格式化、角色权限与路由裁决、登录/绑定表单校验与 redirect 清洗、API 错误归一化、Token 存储与 Taro.request 适配、禁止页面直连请求静态检查、商户状态标签/金额与 UTC 时间格式化、场次草稿与时段校验、核销码识别、指标格式化与人数汇总；T12 覆盖订金/尾款计算、金额/比例/截止时间/时区格式化、状态映射、错误码固定提示与可重试标记、幂等键、预约/评价/提议表单校验与规则快照一致性谓词。
- 组件测试覆盖：T08 登录/渠道/权限/守卫/个人中心/绑定保护；T12 覆盖商户主页（分享卡、规则快照、售罄/满时段、关注/分享、登录引导）、预约与规则确认、支付轮询、订单列表/详情与变更通知/退款/核销码、评价提交、共创提议/投票/评论/进度、错误态与 `FEATURE_DISABLED`/`WHITELIST_REQUIRED` 提示；T13 场次新建复制发布与地址变更/取消、素材上传与分享卡、订单筛选/详情/备菜汇总/时段容量/核销重复与并发提示、退款处理、提议回复/接受发布、评价回复、看板 501/500/权限降级与角色权限过滤（新增 `merchant-session-edit.test.tsx`、`merchant-orders-redeem.test.tsx`、`merchant-refunds-media.test.tsx`、`merchant-ideas-reviews-dashboard.test.tsx`）；T21 素材/经营助手任务切换、输入校验、降级横幅与结果降级标记、证据窗口/样本量/不确定性、结果编辑/重置/复制、采纳与未采纳反馈、历史回看、接口错误重试、开关关闭/状态接口失败时工作台入口隐藏（`merchant-ai-assistant.test.tsx`）。
- 集成测试仅模拟 Taro 运行时与 `@tarojs/components`，其余使用真实 `packages/api-client`、真实 `fetch`、真实 Go API 与 MySQL；T08 覆盖健康探针、渠道 501/微信 503/错误密码 401/未登录 401、商户登录→me→logout 吊销、顾客真实 UI 登录与个人中心/退出、商户登录→工作台与账单降级、Mock 身份复用、显式绑定/重复绑定 409/跨账号冲突 409/解绑最后身份 409；T12 覆盖未登录分享卡落地浏览、登录后关注/分享/进入预约页、选时段/菜品→规则确认→Mock 支付→商户确认→核销码→商户核销→评价全链路、地点变更通知确认知悉/申请退款、`SLOT_FULL`/`STOCK_INSUFFICIENT` 抢占错误、共创提议提交/投票/评论；T13 覆盖真实页面链路：复制菜单→发布→接单→备菜汇总/时段→核销→重复核销已核销→地点变更通知/自动退款→手动退款→取消营业批量退款，素材上传与分享卡解析，评价回复与提议回复/接受/发布，店员 `role_grant` 权限控制与 `/v1/merchant/dashboard` 501 降级；T21 `ai-assistant.integration.tsx` 覆盖真实 Go API + worker：素材助手生成海报文案→轮询结果→证据窗口/样本量/不确定性/不自动发布→降级文案校验→编辑/复制/重置→采纳反馈持久化→历史回看；经营助手生成试做建议→未采纳反馈持久化；工作台根据 AI 状态展示素材/经营助手入口。

### 真实后端集成测试环境

使用隔离测试库（T13 示例名 `deliciousfood_t13_test`，每次测试前重建全新库，避免历史数据影响可重复性），不要复用并发任务共享的 `deliciousfood_test`，不要把口令写入仓库：

T13 集成测试使用独立 API 端口（如 `18131`）与隔离本地 blob 目录；启动前确认端口空闲，测试结束停止本次启动的 API 进程。登录接口限流 10 次/分钟/IP，T13 文件仅 2 次登录（owner + fixture customer），重启 API 可重置进程内限流。

```bash
# 1) 重建隔离库并授权（本地 MySQL 示例）
mysql -uroot -e "DROP DATABASE IF EXISTS deliciousfood_t13_test;
  CREATE DATABASE deliciousfood_t13_test CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
  GRANT ALL PRIVILEGES ON deliciousfood_t13_test.* TO 'deliciousfood'@'%'; FLUSH PRIVILEGES;"

export DATABASE_URL='mysql://deliciousfood:deliciousfood@tcp(127.0.0.1:13306)/deliciousfood_t13_test?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true'

# 2) 迁移并写入 TEST_ 测试种子（口令仅通过环境变量注入）
(cd services/api && go run ./cmd/migrate up)
(cd services/api && SEED_PLATFORM_ADMIN_PASSWORD='<本地口令>' SEED_MERCHANT_ADMIN_PASSWORD='TEST_Merchant#Passw0rd' go run ./cmd/seed --test)

# 3) 临时补齐 TEST_customer 夹具（当前 cmd/seed --test 未创建该账号；T04 seed 补齐后可省略）
mysql --default-character-set=utf8mb4 -uroot deliciousfood_t13_test < apps/miniapp/tests/integration/fixtures/test-customer.sql
# 夹具密码为 TEST_Customer#Passw0rd（bcrypt cost 12，仅测试账号，不用于生产）

# 4) 启动 API（独立端口；测试完成后停止该进程）
rm -rf /tmp/df-t13-blobs && mkdir -p /tmp/df-t13-blobs
(cd services/api && APP_ENV=development HTTP_ADDR=127.0.0.1:18131 BLOB_STORE=local BLOB_DIR=/tmp/df-t13-blobs PUBLIC_BASE_URL=http://127.0.0.1:18131 PAYMENT_PROVIDER=mock go run ./cmd/api)

# 5) 另开终端运行集成测试
MINIAPP_API_BASE_URL='http://127.0.0.1:18131' pnpm --filter miniapp exec vitest run --config vitest.integration.config.mts tests/integration/merchant-workbench.integration.tsx
```

- 登录接口按 IP 每分钟限流 10 次；T13 文件 2 次登录，T08 文件包含 8 次登录请求（含 401/409 分支），每次运行前重启 API 进程可重置窗口。
- 测试数据可重复执行：顾客夹具幂等插入；Mock 登录用例使用唯一授权码创建独立用户；T13 测试使用唯一后缀创建菜品/场次/订单，适配重复运行。

### T21 AI 助手真实后端集成测试环境

使用隔离库（示例名 `deliciousfood_t21_test`，已应用至 `0009` 迁移，含 T18 渠道迁移）并写入 `--prod` 与 `--test` 种子；AI 生成依赖异步 worker，需同时启动 API 与 worker（同一 `DATABASE_URL`，`WORKER_POLL_INTERVAL=200ms`）。`AI_PROVIDER=mock` 验证正常结果，`AI_PROVIDER` 留空验证模板降级结果（“AI 模型未配置，以下为模板化结果”）。本文件仅 1 次登录（`TEST_merchant_owner`），测试内通过 `data-testid` 与真实 API 校验，无 PII 或生产数据。实测 mock 3/3、degraded 3/3 通过。

```bash
export DATABASE_URL='mysql://deliciousfood:deliciousfood@tcp(127.0.0.1:3306)/deliciousfood_t21_test?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true'
export JWT_SECRET='<本地测试随机值>' SESSION_SECRET='<本地测试随机值>' MOCK_PAYMENT_SECRET='<本地测试随机值>'
export APP_ENV=test HTTP_ADDR=127.0.0.1:18141 BLOB_STORE=local BLOB_DIR=/tmp/df-t21-blobs PUBLIC_BASE_URL=http://127.0.0.1:18141
export PAYMENT_PROVIDER=mock AI_PROVIDER=mock WORKER_POLL_INTERVAL=200ms

(cd services/api && go run ./cmd/migrate up)
(cd services/api && SEED_PLATFORM_ADMIN_PASSWORD='<本地口令>' SEED_MERCHANT_ADMIN_PASSWORD='<本地口令>' go run ./cmd/seed --prod)
(cd services/api && SEED_PLATFORM_ADMIN_PASSWORD='<本地口令>' SEED_MERCHANT_ADMIN_PASSWORD='<本地口令>' go run ./cmd/seed --test)
(cd services/api && go run ./cmd/api)     # 终端 A
(cd services/api && go run ./cmd/worker)  # 终端 B

MINIAPP_API_BASE_URL='http://127.0.0.1:18141' pnpm --filter miniapp exec vitest run --config vitest.integration.config.mts tests/integration/ai-assistant.integration.tsx
```

- 降级模式：将 `AI_PROVIDER` 设为空串并重启 API 与 worker 后重复上述命令；页面会展示统一降级文案与原因。测试数据使用唯一后缀创建，可重复运行；临时禁用的开关与生成记录均在隔离库内。

### T12 顾客端集成测试环境

T12 使用独立隔离库 `deliciousfood_t12_test`，不污染 T08 或共享测试库：

```bash
MYSQL="$HOME/.local/share/toolchains/mysql80/mysql-8.0.40-macos14-arm64/bin/mysql"   # 按本机路径调整
$MYSQL -h127.0.0.1 -P13306 -uroot -e "CREATE DATABASE IF NOT EXISTS deliciousfood_t12_test CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
  GRANT ALL PRIVILEGES ON deliciousfood_t12_test.* TO 'deliciousfood'@'%'; FLUSH PRIVILEGES;"

# 1) 迁移并写入 TEST_ 种子（TEST_MERCHANT 等），再导入顾客与 T12 夹具（必须 utf8mb4）
(cd services/api && DATABASE_URL='mysql://deliciousfood:deliciousfood@tcp(127.0.0.1:13306)/deliciousfood_t12_test?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true' go run ./cmd/migrate up)
(cd services/api && DATABASE_URL='mysql://deliciousfood:deliciousfood@tcp(127.0.0.1:13306)/deliciousfood_t12_test?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true' SEED_PLATFORM_ADMIN_PASSWORD='<本地口令>' SEED_MERCHANT_ADMIN_PASSWORD='<本地口令>' go run ./cmd/seed --test)
$MYSQL -h127.0.0.1 -P13306 -uroot --default-character-set=utf8mb4 deliciousfood_t12_test < apps/miniapp/tests/integration/fixtures/test-customer.sql
$MYSQL -h127.0.0.1 -P13306 -uroot --default-character-set=utf8mb4 deliciousfood_t12_test < apps/miniapp/tests/integration/fixtures/t12-customer-flow.sql
# 夹具时间按导入时刻动态生成，每次集成测试前请重新导入 t12-customer-flow.sql

# 2) 启动 API（独立端口，PAYMENT_PROVIDER=mock；测试完成后停止该进程）
(cd services/api && \
  DATABASE_URL='mysql://deliciousfood:deliciousfood@tcp(127.0.0.1:13306)/deliciousfood_t12_test?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true' \
  HTTP_ADDR=127.0.0.1:18086 APP_ENV=test JWT_SECRET='<本地测试密钥>' SESSION_SECRET='<本地测试密钥>' \
  PAYMENT_PROVIDER=mock MOCK_PAYMENT_SECRET='<本地测试密钥>' PUBLIC_BASE_URL='http://127.0.0.1:18086' \
  go run ./cmd/api)

# 3) 运行单个集成文件（不要与 T08 文件共用同一 API 进程，避免触发登录限流 10 次/分钟）
MINIAPP_API_BASE_URL='http://127.0.0.1:18086' pnpm --dir apps/miniapp exec vitest run --config vitest.integration.config.mts tests/integration/customer-flow.integration.tsx
```

- 环境变量 `T12_MERCHANT_USERNAME/PASSWORD`、`T12_CUSTOMER_USERNAME/PASSWORD` 可覆盖夹具默认的 `TEST_` 测试账号；默认值仅用于隔离测试库。
- 夹具覆盖主流程场次、地点变更场次、满时段/竞态时段、售罄/限量菜品及可辨识的 `TEST_` 规则文案，用于验证规则确认页与订单详情展示的 `rule_snapshot` 与服务端一致。
- 涉及退款/地点变更的事务需要 MySQL `tmpdir` 可写；若沿用自定义启动参数遇到 `Can't create/write to file`，请确保对应临时目录存在。
- 若把两个集成文件一起执行（`pnpm test:integration`），T08 与 T12 合计登录次数会超过 10 次/分钟；请分别使用新启动的 API 进程运行。

### H5 真实浏览器冒烟

T23 验收套件位于远程分支 `feat/i74-101-acceptance-tests` 的 `e2e/`；仓库根目录现已声明 `@playwright/test` 并提供 T12 真实浏览器 E2E（见下节）。T08 交付时使用外部 Playwright + Chromium 对 `dist/h5` 静态构建（本地 HTTP 服务器 SPA fallback + `/api` 代理到 Go API）执行真实浏览器冒烟，10 步全部通过：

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

### Playwright E2E（T12 顾客端全流程）

仓库根目录 `playwright.config.ts` + `apps/miniapp/e2e/` 提供真实 Chromium（`channel: 'chromium'` 新 headless 模式）+ 真实 Go API + MySQL 隔离库 + `dist/h5` 静态构建的端到端测试：

- `e2e/global-setup.mjs`：导入 `t12-customer-flow.sql`，用 `T12_E2E_MYSQL_BIN` 查询 `SELECT id FROM merchant WHERE name='TEST_MERCHANT' ORDER BY created_at ASC LIMIT 1` 取得当前种子商户 ID 并写入 `e2e/.merchant-id` 供 spec 读取（`seed --test` 每次生成新 ULID，不硬编码；可用 `T12_E2E_MERCHANT_ID` 显式覆盖，文件已加入 `.gitignore` 并在测试结束清理），启动 Go API（`T12_E2E_API_BIN` 指定已编译二进制，否则 `go run ./cmd/api`），启动 `e2e/serve-h5.mjs` 托管 `dist/h5` 并将 `/api/*` 代理到 API；测试结束后按进程组终止本次启动的精确子进程。
- `e2e/serve-h5.mjs`：静态文件服务 + SPA fallback（无扩展名的 GET/HEAD 回退 `index.html`）+ `/api` 代理。
- `e2e/t12-customer-flow.spec.ts`（5 条串行用例）：
  1. 分享卡落地未登录浏览商户主页、登录引导、登录后关注/分享、进入预约页并验证售罄/满时段禁用；
  2. 全链路：登录 → 选时段/菜品 → 规则确认快照 → Mock 支付 → 成功页订单号 → 订单详情规则快照一致 → 商户确认 → 核销码 → 商户核销 → 刷新状态已核销 → 评价提交并在商户评价接口验证持久化；
  3. 地点变更通知：两笔已支付订单，商户修改场次地址后界面展示变更后地址/规则快照/退款处理中，确认知悉后通知消失；另一笔申请退款提示无需重复申请；
  4. 下单错误提示：API 抢占时段后前端提交展示 `SLOT_FULL`；API 抢占库存后前端提交展示 `STOCK_INSUFFICIENT`；
  5. 共创提议：提交提议、投票、评论并展示计数/进度。

执行前置：

1. 已按上节「T12 顾客端集成测试环境」完成隔离库建库、`migrate up`、`seed --test`（生成 `TEST_MERCHANT` 与商户管理员 `TEST_merchant_owner`）及 `test-customer.sql`（生成 `TEST_customer`）；`global-setup.mjs` 每次运行会重新导入 `t12-customer-flow.sql`，但不会创建 `TEST_MERCHANT`/`TEST_customer` 账号。
2. E2E 默认测试账号与口令要求：
   - 商户：`T12_MERCHANT_USERNAME` 默认 `TEST_merchant_owner`，`T12_MERCHANT_PASSWORD` 默认 `TEST_Merchant#Passw0rd`（需与迁移后 `seed --test` 使用的 `SEED_MERCHANT_ADMIN_PASSWORD` 一致，可按需用环境变量覆盖两者）；
   - 顾客：`T12_CUSTOMER_USERNAME` 默认 `TEST_customer`，`T12_CUSTOMER_PASSWORD` 默认 `TEST_Customer#Passw0rd`（由 `test-customer.sql` 创建，可通过同名环境变量覆盖）。
3. 已构建 `apps/miniapp/dist/h5`、MySQL 可连通且 `deliciousfood_t12_test` 已迁移；确保 MySQL `tmpdir` 目录存在；`T12_E2E_MYSQL_BIN` 指向可用的 `mysql` 客户端。

全新隔离库可直接按以下顺序执行（所有数据均为 `TEST_` 前缀、仅用于隔离库）：

```bash
MYSQL="$HOME/.local/share/toolchains/mysql80/mysql-8.0.40-macos14-arm64/bin/mysql"
export DATABASE_URL='mysql://deliciousfood:deliciousfood@tcp(127.0.0.1:13306)/deliciousfood_t12_test?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true'

$MYSQL -h127.0.0.1 -P13306 -uroot -e "CREATE DATABASE IF NOT EXISTS deliciousfood_t12_test CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
  GRANT ALL PRIVILEGES ON deliciousfood_t12_test.* TO 'deliciousfood'@'%'; FLUSH PRIVILEGES;"
(cd services/api && go run ./cmd/migrate up)
(cd services/api && SEED_PLATFORM_ADMIN_PASSWORD='TEST_PlatformAdmin#Passw0rd' SEED_MERCHANT_ADMIN_PASSWORD='TEST_Merchant#Passw0rd' go run ./cmd/seed --test)
$MYSQL -h127.0.0.1 -P13306 -uroot --default-character-set=utf8mb4 deliciousfood_t12_test < apps/miniapp/tests/integration/fixtures/test-customer.sql

pnpm --filter miniapp build:h5
T12_E2E_API_BIN=/path/to/df-api \
T12_E2E_MYSQL_BIN="$MYSQL" \
pnpm exec playwright test
```

可用环境变量：`T12_E2E_DATABASE_URL`、`T12_E2E_DB_HOST`、`T12_E2E_DB_PORT`、`T12_E2E_DB_USER`、`T12_E2E_DB_PASSWORD`、`T12_E2E_DB_NAME`、`T12_E2E_MYSQL_BIN`、`T12_E2E_API_BIN`、`T12_E2E_API_PORT`（默认 18086）、`T12_E2E_WEB_PORT`（默认 4173）、`T12_E2E_BASE_URL`、`T12_E2E_MERCHANT_ID`（覆盖自动解析的 `TEST_MERCHANT` ID）、`T12_MERCHANT_USERNAME/PASSWORD`、`T12_CUSTOMER_USERNAME/PASSWORD`、`T12_E2E_SKIP_FIXTURE=1`。未安装 chromium-headless-shell 时配置已改用完整 Chromium（需先执行 `pnpm exec playwright install chromium`）。

### Playwright E2E（T21 AI 助手 + admin-web 冒烟）

根目录 `playwright.t21.config.ts` + `e2e/t21/global-setup.mjs` 提供真实 Chromium + 真实 Go API + worker + 隔离 MySQL 库（迁移至 0009）+ `apps/miniapp/dist/h5` 与 `apps/admin-web/dist` 静态构建的端到端测试：

- `T21_E2E_AI_PROVIDER=mock|degraded` 控制正常/降级模式（degraded 时 `AI_PROVIDER` 置空），每次运行重启 API 与 worker（`WORKER_POLL_INTERVAL=200ms`）。
- `e2e/t21/serve-static.mjs`：分别托管 admin-web 与 miniapp H5 产物，SPA fallback，并将 `/api` 代理至本次启动的 API。
- `apps/miniapp/e2e/t21-miniapp.spec.ts`（2 条）：商户登录后工作台入口 → 素材助手 4 项任务与经营助手 3 项任务逐项生成（证据窗口/样本量/不确定性/降级统一文案/不自动发布校验）→ 编辑/复制（剪贴板）/重置与采纳反馈 → 内容数量前后不变证明不自动发布；第二个用例通过管理端 API 关闭 `ai.material` / `ai.business` 开关，验证工作台入口隐藏且直达页显示禁用提示，`finally` 恢复开关。
- `apps/admin-web/e2e/t21-admin.spec.ts`（3 条）：城市助手/内容计划、AI 建议列表详情/通过/驳回校验与审计/反馈、知识条目生命周期。

执行前置：隔离库已完成 `migrate up`（0009）、`seed --prod`、`seed --test`；已构建 `apps/admin-web/dist` 与 `apps/miniapp/dist/h5`；准备 API/worker 二进制或 `T21_E2E_GO_BIN`。命令与完整环境变量见 `apps/admin-web/README.md`（实测 mock 与 degraded 各 5/5 通过，其中 miniapp 各 2/2）。

## 已知限制与上游缺口

- 服务端 `GET /v1/bookings/{id}` 的 `BookingDetailDTO` 当前将 `review` 字段固定置空（`services/api/internal/payment/dto.go`），评价提交成功后订单详情无法从该接口回显已评价内容；前端组件已支持渲染 `detail.review`，当前通过本地成功态展示提交结果，真实后端测试通过 `GET /v1/merchant/reviews` 验证评价已持久化。该问题已反馈服务端/架构角色，前端未修改服务端实现。

- `cmd/seed --test` 目前仅创建 `TEST_platform_admin` 与 `TEST_merchant_owner`，缺少 T23 验收依赖的 `TEST_customer`；当前由 `tests/integration/fixtures/test-customer.sql` 临时补齐，待 T04 seed 修复后可移除该补偿说明。
- `/v1/merchant/dashboard` 当前分支服务端无实现（仅 Unimplemented 占位，返回 501 `NOT_IMPLEMENTED`）；前端看板页已按 `dashboard-unavailable-notice` 降级提示处理并保留其他入口，需服务端补齐指标接口后自动展示。`/v1/channels`、`/v1/merchant/bills` 历史 501 占位同样已降级处理，账单明细待 T15 接口实现后自动展示。AI 接口（T20）已接入真实后端。
- `POST /v1/merchant/media/{id}/complete` 服务端同时接受 query `sha256` 与 JSON body `{sha256}`，但当前 OpenAPI 生成类型未声明该参数；前端在 `merchant-content.ts` 按运行时契约透传 query 并做类型收窄，待接口契约补齐后可移除该补偿。
- 仓库已安装 `@playwright/test`，T12（`playwright.config.ts`）与 T21（`playwright.t21.config.ts`）真实浏览器 E2E 均位于仓库内；T13 集成测试仍以 H5 运行时（真实 `fetch` + 真实 Go API + MySQL）驱动页面 DOM 全流程。T23 远程验收分支 `feat/i74-101-acceptance-tests` 中的 e2e 规格存在登录响应字段 `access_token` 与旧路由 `/pages/merchant/sessions/index` 不一致，且尚未包含 T21 AI 助手流程，需 T23/后续任务对齐后再执行其远程套件。
- `POST /v1/auth/logout` 使用已吊销令牌会返回 401 `UNAUTHENTICATED`（中间件先于幂等处理），与 `docs/api.md` 所述“204 幂等”存在差异；前端退出逻辑按本地必退出处理，已反馈上游确认。
- T23 远程套件中 `e2e/helpers.ts` 读取 `body.token ?? body.session?.token`，而 T06 登录响应字段为 `access_token`；`merchant-h5.spec.ts` 中部分用例引用了未注册的 `/pages/merchant/sessions/index`（当前路由为 `/pages/merchant/session-edit/index`），分享 token 读取方式与本页展示也需对齐。上述属上游验收脚本问题，待 T23/后续任务对齐。
- 共享库 `deliciousfood_test` 在被多个任务并发使用时可能被重置；本目录集成测试应按上节使用独立隔离库。
- weapp 真机/微信开发者工具运行需外部环境；本次仅验证 `build:weapp` 编译成功与 H5 运行时链路。
