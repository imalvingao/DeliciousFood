# 夜宵共创平台（DeliciousFood）

夜宵场景的顾客预订、商户营业、内容共创、渠道分发、运营计费与 AI 辅助一体化平台。

> 产品名称是配置项，当前占位 **「夜宵共创」**（小程序 `app.config.ts`、后台 `VITE_PRODUCT_NAME`、OpenAPI `info.title`）；正式名称确定后统一替换配置，不得在代码/种子中写死。

本仓库为 monorepo：Go 模块化单体服务端 `services/api` + pnpm workspace 前端（`apps/miniapp`、`apps/admin-web`、`packages/api-client`）+ 本地依赖编排 `infra/`。

---

## 1. 环境要求

| 工具 | 版本 | 说明 |
|---|---|---|
| Docker Desktop / Docker Engine（含 compose v2） | 最新稳定版 | `make dev-up` 启动 MySQL 8、Redis（可选 MinIO） |
| Go | 1.23+ | `services/api` 独立 module |
| Node.js | ≥ 20（推荐 22 LTS） | 前端 workspace |
| pnpm | 10.28.2 | 通过 `corepack enable` 启用（版本见根 `package.json` 的 `packageManager`） |
| GNU Make | 3.x / 4.x | 执行 `make <target>` |
| bash | 4+ | `infra/scripts/*.sh` |

快速检查：

```bash
docker --version && docker compose version
go version
node --version && corepack enable && pnpm --version
```

---

## 2. 快速开始（全新 clone）

```bash
git clone git@github.com:imalvingao/DeliciousFood.git
cd DeliciousFood

# 1) 生成本地环境变量（首次执行 make 目标时也会自动生成；infra/.env 已被 .gitignore 忽略，禁止提交）
cp infra/.env.example infra/.env

# 2) 安装前端依赖（生成/校验 api-client 与构建前端需要）
pnpm install

# 3) 启动本地依赖：MySQL 8（utf8mb4_0900_ai_ci）+ Redis；脚本会轮询直到两者就绪
make dev-up

# 4) 执行数据库迁移（golang-migrate，迁移文件内嵌于 services/api/migrations）
make migrate

# 5) 幂等种子入口（T04 已实现；默认生产种子，seed-test 仅写 TEST_ 前缀隔离数据）
make seed

# 6) 运行测试：Go 单元 + 集成测试（连 TEST_DATABASE_URL 指向的 deliciousfood_test）+ 前端测试
make test
```

启动 API 并验证健康检查：

```bash
# 加载 infra/.env 后运行（或使用任意 env 加载方式）
set -a; source infra/.env; set +a
cd services/api && go run ./cmd/api
# 另开终端：
curl -i http://localhost:8080/healthz
# HTTP/1.1 200 OK
# {"status":"ok"}

curl -i http://localhost:8080/readyz
# HTTP/1.1 200 OK
# {"status":"ok","checks":{"db":"ok"}}
```

> `source infra/.env` 时，DSN 值在示例文件中已用单引号包裹（值内含 `&`），可安全加载；也可直接用 `make run-api`（见下文 Makefile 目标）。

停止本地依赖：

```bash
make dev-down
```

可选 MinIO（`BLOB_STORE=s3` 时）：

```bash
make dev-up COMPOSE_PROFILES=minio
# 控制台 http://localhost:9001（账号见 infra/.env 的 MINIO_ROOT_USER / MINIO_ROOT_PASSWORD）
```

---

## 3. 常用命令（Makefile）

| 目标 | 说明 |
|---|---|
| `make dev-up` | 启动 MySQL 8 / Redis（首次自动复制 `infra/.env.example` → `infra/.env`），并等待依赖就绪 |
| `make dev-down` / `dev-ps` / `dev-logs` | 停止 / 查看状态 / 查看日志 |
| `make migrate`（=`migrate-up`） | 执行全部待执行迁移（`go run ./cmd/migrate up`） |
| `make migrate-down 1` / `make migrate-down STEPS=2` | 回滚 N 步（默认 1） |
| `make migrate-down-all` | 回滚全部迁移（仅限测试库） |
| `make migrate-version` | 查看当前 schema 版本 |
| `make migrate-verify` | 全量 up → 全量 down → 全量 up（作用于 `TEST_DATABASE_URL`，CI 一致性检查） |
| `make seed` / `seed-prod` / `seed-test` | 幂等种子（默认生产种子；`seed-test` 仅建 `TEST_` 隔离数据；`--prod` 与 `--test` 互斥） |
| `make test` | `go test ./...`（含集成测试，若 `TEST_DATABASE_URL` 已配置）+ `pnpm test` |
| `make test-unit` | 仅 Go 单元测试（不加载 `infra/.env`，集成测试自动跳过） |
| `make test-integration` | 仅 Go 集成测试（真实 MySQL） |
| `make test-acceptance` | 独立验收测试 AC-01~AC-16（`TEST_ACCEPTANCE_DATABASE_URL`，默认回退 `TEST_DATABASE_URL`；串行 `-p 1`；未配置库时自动跳过） |
| `make test-js` | 前端测试（miniapp node:test、api-client node:test、admin-web vitest） |
| `make gen` | 由 `services/api/openapi/openapi.yaml` 生成 `services/api/internal/httpapi/openapi.gen.go`（oapi-codegen v2.4.1）与 `packages/api-client/src/generated/schema.d.ts` |
| `make gen-check` | 重新生成后校验工作区无差异（CI 使用） |
| `make lint` | `go vet ./...` + OpenAPI lint（redocly）+ `pnpm lint`（ESLint）+ `pnpm typecheck` |
| `make build` | `go build ./...` + admin-web 构建 + miniapp（weapp / h5）构建 |
| `make ci` | 本地按 CI 顺序执行：lint → test → migrate-verify → gen-check → build |
| `make clean` | 清理构建产物 |

Makefile 变量覆盖：`ENV_FILE=infra/.env`、`GO=go`、`PNPM=pnpm`、`OAPI_CODEGEN`（默认 `go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.4.1`）、`STEPS=2`、`COMPOSE_PROFILES=minio`。命令行显式传入的环境变量（如 `DATABASE_URL=...`）优先于 `infra/.env` 中的同名值。

---

## 4. 目录结构（架构 §1.3）

```text
/
├── apps/
│   ├── miniapp/                 # Taro 4 + React 18 + TS：src/pages/customer/**、src/pages/merchant/**、src/services（api/http-polyfill/token）、src/config（routes/product）、src/components
│   └── admin-web/               # React 18 + TS + Vite + AntD 5 + React Router + TanStack Query：src/pages、src/layouts、src/router、src/lib（api/auth/product）
├── packages/
│   └── api-client/              # openapi-typescript 生成脚本与占位导出：src/generated/schema.d.ts、src/client.ts、src/errors.ts
├── services/api/
│   ├── cmd/{api,worker,migrate,seed}/   # HTTP API / 空轮询 worker / 迁移 CLI / 种子占位
│   ├── internal/
│   │   ├── httpapi/             # 路由装配、中间件（请求 ID、访问日志、恢复、认证、幂等）、分页/校验辅助、契约测试、openapi.gen.go
│   │   ├── platform/            # config, db, featureflag, idgen, clock, obs, apperr, testutil 及 redis/storage/outbox/auth/audit/notify 骨架
│   │   ├── org/ user/ trade/ payment/ social/ channel/ ops/ billing/ ai/   # 领域模块骨架（doc.go）
│   │   └── app/                 # 应用装配骨架
│   ├── migrations/              # golang-migrate SQL（内嵌 go:embed）：0001_bootstrap.{up,down}.sql
│   ├── openapi/openapi.yaml     # 契约唯一源（169 路径 / 206 操作 + 统一错误/分页/安全组件）
│   ├── openapi/templates/gin/   # oapi-codegen 用户模板（ServerInterface / AllOperations / PublicOperations / Unimplemented）
│   ├── oapi-codegen.yaml        # oapi-codegen 配置（生成 internal/httpapi/openapi.gen.go）
│   └── tests/                   # integration/（真实 MySQL 集成测试）；acceptance/ 由 QA 维护
├── infra/
│   ├── docker-compose.dev.yml   # MySQL 8（utf8mb4_0900_ai_ci）、Redis、可选 MinIO
│   ├── mysql/init/              # 首次初始化创建 deliciousfood_test 测试库
│   ├── scripts/                 # wait-for-deps.sh 等
│   └── .env.example             # 环境变量全集（§6.4）
├── docs/                        # 架构设计、数据字典、接口说明、运行手册、验收报告
├── .github/workflows/ci.yml     # PR / main：后端 lint+test+迁移 up→down→up、OpenAPI lint+生成一致性、前端 typecheck+test+build
├── Makefile
├── pnpm-workspace.yaml, package.json, pnpm-lock.yaml, redocly.yaml
├── .gitignore, .editorconfig, README.md
```

---

## 5. 服务端（services/api）

### 5.1 运行进程

```bash
cd services/api

# 需要 DATABASE_URL（可来自 infra/.env）
go run ./cmd/api        # 默认监听 :8080（HTTP_ADDR）；GET /healthz、GET /readyz
go run ./cmd/worker     # 空轮询骨架，周期 WORKER_POLL_INTERVAL（默认 5s），SIGTERM 优雅退出
go run ./cmd/seed       # 幂等种子（默认生产种子）；--prod / --test 互斥
go run ./cmd/migrate up | down [n] | steps <n> | version | force <v>
```

- 配置全部来自环境变量（`internal/platform/config`），完整清单见 `infra/.env.example`。
- `APP_ENV=production` 时拒绝空密钥 / `change-me*` 开发占位密钥 / `PAYMENT_PROVIDER=mock`。
- 时间统一 UTC，DB 使用 `DATETIME(3)`；ID 采用 26 位 ULID（`CHAR(26)`）；金额用 `*_fen` BIGINT 分。
- 功能开关 canonical keys 定义在 `internal/platform/featureflag/keys.go`（含 `billing.saas_fee`、`pilot.whitelist_only` 等 17 个）；本地可用 `FEATURE_<KEY>` 环境变量临时覆盖。
- 首期口径：SaaS 服务费 6.6 元/有效营业日 = **660 分**，`fee_type=saas_day_fee`（代码常量 `SAAS_DAY_FEE_FEN = 660`）。

### 5.2 迁移

- 文件位于 `services/api/migrations/`，命名 `NNNN_<domain>_<desc>.up.sql` / `.down.sql`，内嵌进二进制（`go:embed`）。
- 已合并迁移不得修改；新增按域拆分、递增编号；编号冲突时先合并者占用，后续任务顺延。
- 验证可重复性：`make migrate-verify`（内部依次执行 `up` → `down` 全部 → `up`），CI 必跑。
- 生产库禁止执行 `down`；`make migrate-verify` 固定作用于 `TEST_DATABASE_URL`。

### 5.3 OpenAPI 与代码生成（T02 起）

```bash
# 修改 services/api/openapi/openapi.yaml 后：
make gen           # 重新生成 Go 服务端骨架（oapi-codegen v2.4.1）与 packages/api-client 类型
make gen-check     # 校验生成产物与已提交文件一致（CI 使用）
make lint          # 含 redocly lint
```

- OpenAPI 为唯一契约源（`services/api/openapi/openapi.yaml`，3.0.3）；生成配置见 `services/api/oapi-codegen.yaml` 与用户模板 `services/api/openapi/templates/gin/gin-interface.tmpl`。
- 生成产物（均随代码提交，**禁止手改**）：
  - `services/api/internal/httpapi/openapi.gen.go`：`ServerInterface`（206 操作/169 路径）、`AllOperations`、`PublicOperations`、`Unimplemented`（统一 501 占位）、参数绑定包装器与全部模型类型。
  - `packages/api-client/src/generated/schema.d.ts`：前端类型。
- CI 会执行 `make gen && git diff --exit-code -- packages/api-client/src/generated services/api/internal/httpapi/openapi.gen.go`，不一致即失败。
- 页面一律通过 `packages/api-client`（`createClient({ baseUrl, getToken })`）请求，禁止手写 `fetch`。
- `packages/api-client` 导出：`createApiClient(options)`（返回含 `health.getHealthz()` / `health.getReadyz()` 及全部类型化路径方法的客户端）、`ApiError`（`code/status/details/requestId/userMessage`）、`ERROR_MESSAGES`（错误码 → 中文提示）、`parseApiErrorBody` / `apiErrorFromBody` / `toApiError`、`executeApiCall` / `unwrapApiResult`。
- 错误映射：服务端统一错误体 `{"error":{"code","message","details","request_id"}}` 解析为 `ApiError`；网络异常映射 `NETWORK_ERROR`（status=0）；非 JSON 5xx 兜底 `INTERNAL_ERROR`；页面统一展示 `ApiError.userMessage`。
- 接口统一约定、错误码表、认证/幂等/分页中间件骨架与契约测试说明见 `docs/api.md`。

---

## 6. 前端

```bash
pnpm install

# 开发
pnpm dev:admin          # admin-web: http://localhost:5173（/api 代理到 VITE_API_PROXY_TARGET，默认 http://localhost:8080）
pnpm dev:miniapp:h5     # miniapp H5 watch 构建（预览端口默认 10086；/api 代理到 TARO_APP_API_PROXY_TARGET，默认 http://localhost:8080）
pnpm dev:miniapp:weapp  # miniapp 微信小程序 watch 构建（产物 apps/miniapp/dist/weapp，用微信开发者工具导入 apps/miniapp 目录，project.config.json 已指向 dist/weapp）

# 检查 / 测试 / 构建
pnpm lint               # ESLint 9 扁平配置（apps/* 与 packages/*）
pnpm typecheck          # api-client / admin-web / miniapp 全量 tsc --noEmit
pnpm test               # api-client node:test + admin-web vitest + miniapp node:test
pnpm build              # admin-web dist + miniapp weapp + miniapp h5
```

### 6.1 packages/api-client

- 唯一请求出口：`createApiClient({ baseUrl, getToken, fetch?, Request?, headers? })`；统一错误映射见 `src/errors.ts`；健康检查方法 `api.health.getHealthz()`（`GET /healthz`）与 `api.health.getReadyz()`（`GET /readyz`）。
- 类型来自 `src/generated/schema.d.ts`（由 `make gen` 生成，禁止手改）；当前 T02 之前的契约仅含 `HealthResponse` / `ReadyResponse`，业务模块类型随 OpenAPI 扩展由 `make gen` 刷新。
- 测试：`pnpm --filter api-client test`（mock fetch，覆盖成功、错误体映射、网络异常、鉴权头等）。

### 6.2 apps/miniapp（Taro 4 + React 18 + TS）

- 构建：`weapp` 为主构建、`h5` 为预览/测试；产物分别在 `apps/miniapp/dist/weapp`、`apps/miniapp/dist/h5`。
- 路由清单（`src/config/routes.ts`，与 `src/app.config.ts` 的 `pages` 顺序一致；占位页均含 `index.tsx` + `index.config.ts`）：
  - 顾客端：`pages/customer/home/index`（首页/今日，调用 `/healthz` 验证连通性）、`booking`（预约）、`bookings`（我的预约）、`review`（评价）、`ideas`（共创提议）、`profile`（我的）。
  - 商户端：`pages/merchant/login/index`、`dashboard`、`session-edit`、`session-media`、`orders`、`redeem`、`refunds`、`ideas`、`reviews`、`bills`。
- API 访问层：`src/services/api.ts`（全局 `api` 单例、`fetchHealth()`、`tokenStore`）；工厂 `src/services/miniapp-api.ts` 不依赖 Taro 运行时，便于测试。
  - 所有接口经 `packages/api-client` 发出；页面内禁止直接 `fetch` / `Taro.request` 或硬编码 `/healthz` 等路径（`src/config/routes.test.ts` 有静态检查）。
  - `h5`：使用浏览器原生 `fetch`/`Request`，默认 `baseUrl=/api`，由 devServer 代理到 `TARO_APP_API_PROXY_TARGET`（默认 `http://localhost:8080`）。
  - `weapp`：无原生 `fetch`/`Headers`/`Request`/`Response`/`FormData`；构建期 `config/index.ts` 的 `mini.webpackChain` 通过 webpack `ProvidePlugin` 将上述自由标识符映射到 `src/services/http-polyfill.ts`（`MiniHeaders`/`MiniRequest`/`MiniResponse`/`MiniFormData`），底层网络请求由 `createTaroFetch` 适配到 `Taro.request`（`dataType: 'text'`）。因此 openapi-fetch 可在小程序包内正常运行。
- T08 已交付登录/授权（密码/Mock/微信渠道，`GET /v1/channels` 501 降级）、角色入口分流与权限守卫、个人中心（资料/我的订单/我的提议/身份绑定与解绑/退出）、商户工作台与营业日账单口径页，以及按 §8.2 预置且接入守卫的占位页；无商户角色仅提示申请入驻，不展示工作台入口/菜单。
- 登录态：`src/services/token.ts`（键 `df_auth_token`，基于 `Taro.getStorageSync/setStorageSync/removeStorageSync`），`Authorization: Bearer <token>` 由 api-client 中间件统一附加；`src/services/auth-context.tsx` 通过 `POST /v1/auth/login` → `GET /v1/auth/me` 恢复用户/角色/商户上下文，退出调用 `POST /v1/auth/logout` 并清理令牌；`src/config/roles.ts` 定义角色/权限与路由访问裁决。
- 环境变量（`apps/miniapp/.env.example`；Taro 仅注入 `TARO_APP_` 前缀）：
  - `TARO_APP_API_BASE_URL`：API 根地址（不含末尾斜杠）；留空时 h5 用 `/api`、weapp 用 `http://localhost:8080`。
  - `TARO_APP_API_PROXY_TARGET`：h5 devServer 的 `/api` 代理目标。
  - `TARO_APP_PRODUCT_NAME`：产品名称占位（默认“夜宵共创”）。
  - `MINIAPP_API_BASE_URL`：仅真实后端集成测试使用，指定 Go API 地址。
  - 未在 `.env` 中配置时，`config/index.ts` 的 `env` 为每个 `TARO_APP_*` 注入空串默认值，避免 weapp 包内出现未替换的 `process.env` 引用。
- H5 预览：`pnpm dev:miniapp:h5` 启动后访问 devServer（Taro 默认端口 10086；`/api/healthz` 代理到 Go API 的 `/healthz`）；首页调用 `fetchHealth()` 展示 loading / 成功 / 失败（失败展示 `ApiError.userMessage` 并可重试）。
- 测试：`pnpm --filter miniapp test`（`node --test --experimental-strip-types` 单元 56 条 + Vitest/jsdom 组件 35 条）；真实后端集成测试 `pnpm --filter miniapp test:integration`（6 条，使用真实 Go API + 隔离 MySQL，仅模拟 Taro 运行时/组件；环境准备见 `apps/miniapp/README.md`）。
- 详细功能、权限矩阵、集成环境准备、Playwright H5 冒烟结果与已知限制见 `apps/miniapp/README.md`。

### 6.3 apps/admin-web（React 18 + TS + Vite 6 + AntD 5 + React Router 6 + TanStack Query 5）

- 路由清单（`src/router/routes.ts`，依据架构 §8.2 共 20 条受保护路由）：
  `/dashboard`（运营总览，调用 `/healthz` 与 `/readyz`）、`/cities`、`/merchants`、`/agents`、`/role-grants`、`/users`、`/feature-flags`、`/moderation`、`/reconcile`、`/templates`、`/training`、`/tickets`、`/bills`、`/tariffs`、`/agent-ledger`、`/knowledge`、`/ai-advice`、`/distribution-tasks`、`/audit-logs`、`/analytics`；另有 `/login` 登录页。根路径与未匹配路径重定向到 `/dashboard`（未登录时再转 `/login`）。
- T07 已交付真实登录/会话保持与权限路由：`POST /v1/auth/login`（provider=password）→ 令牌写入 `localStorage`（`df_admin_token`）→ `GET /v1/auth/me` 恢复用户/角色/商户上下文；退出调用 `POST /v1/auth/logout` 并清令牌。`/dashboard` 对所有后台角色（platform_admin / city_operator / city_agent / merchant_owner / merchant_staff）可见，其余 19 条管理路由仅 `platform_admin`；`ProtectedLayout` 按角色过滤菜单，`RequireRouteAccess` 对无权路由渲染 403 `FORBIDDEN` 页面且不发起受保护请求。
- T07 业务页面：城市、商户（含绑定代理/转移城市）、代理（含城市授权/收回）、角色授权、用户（冻结/解冻/授予角色）、功能开关（列表/按作用域编辑/切换确认与原因/killed 紧急关闭/版本历史与回滚/试点白名单）、审计日志（查询与详情）；其余 12 条路由保持占位页。
- API 访问层：`src/lib/api.ts` 集中封装认证与后台接口（`api` 单例、`API_BASE_URL`、`fetchHealth()`、`fetchReadyz()` 等）；`src/lib/errors.ts` 统一映射 `FEATURE_DISABLED` / `WHITELIST_REQUIRED` / `FORBIDDEN` 等错误码提示；令牌存取见 `src/lib/auth.ts`；页面内禁止直接 `fetch` 与硬编码接口路径（`src/lib/no-raw-fetch.test.ts` 静态检查）。
- 环境变量（`apps/admin-web/.env.example`）：`VITE_PRODUCT_NAME`、`VITE_API_BASE_URL`（默认 `/api`）、`VITE_API_PROXY_TARGET`（devServer `/api` 代理目标，默认 `http://localhost:8080`）。
- 测试：`pnpm --filter admin-web test`（Vitest 单元 + jsdom 组件/路由集成，API mock 隔离）；真实后端集成测试 `pnpm --filter admin-web test:integration`（需先启动本地 API 并注入 `VITE_API_BASE_URL` 与 `E2E_*` 凭据，步骤见 `apps/admin-web/README.md`）。
- 详细页面说明、权限矩阵、测试与已知限制见 `apps/admin-web/README.md`。

### 6.4 工程检查

- ESLint：根目录 `eslint.config.mjs`（flat config），`pnpm lint` 覆盖 `apps/*` 与 `packages/*` 的 TS/TSX 源码，忽略构建产物与生成文件；CI 的 frontend job 依次执行 `pnpm lint`、`pnpm typecheck`、`pnpm test`、`pnpm build`。
- 首次构建前无需额外准备；`pnpm install` 已安装 workspace 依赖。

---

## 7. 环境变量与安全

- 完整清单与本地开发占位值见 `infra/.env.example`（架构 §6.4）：`APP_ENV`、`HTTP_ADDR`、`DATABASE_URL`、`TEST_DATABASE_URL`、`REDIS_URL`、`JWT_SECRET`、`SESSION_SECRET`、`BLOB_STORE`、`S3_*`、`PUBLIC_BASE_URL`、`ADMIN_WEB_ORIGIN`、`AI_*`、`WECHAT_*`、`PAYMENT_PROVIDER`、`MOCK_PAYMENT_SECRET`、`BACKUP_DIR`、`FEATURE_*`，以及 docker compose 本地参数（`MYSQL_*`、`REDIS_PORT`、`MINIO_*`）。
- `.env`、`infra/.env`、`*.pem`、`*.key` 已在 `.gitignore` 忽略；**禁止提交任何真实密钥**。示例文件中的 `change-me*` 值仅用于本地开发，生产环境会被配置校验拒绝。
- 测试数据统一使用 `TEST_` 前缀并在独立测试库 `deliciousfood_test` 中运行，不混入生产种子。
- 本地开发固定 `PAYMENT_PROVIDER=mock`；生产禁止 mock。

---

## 8. CI（.github/workflows/ci.yml）

在 PR 到 `main` 与 push 到 `main` 时运行三个 job：

1. **backend**：Go 1.23（`go.mod` 版本）、服务容器 `mysql:8.0`，创建 `deliciousfood_test` 库；执行 `make lint-go`（go vet）、`make test-go`（`go test ./...` 含集成测试）、`make migrate-verify`（up → down → up）。
2. **openapi**：Go 1.23 + pnpm 10.28.2 + Node 22，`pnpm install --frozen-lockfile`、`pnpm lint:openapi`、`make gen` 后校验 `packages/api-client/src/generated` 与 `services/api/internal/httpapi/openapi.gen.go` 无 diff。
3. **frontend**：`pnpm install --frozen-lockfile`、`pnpm lint`、`pnpm typecheck`、`pnpm test`、`pnpm build`（admin-web + miniapp weapp + miniapp h5）。

本地等价执行：`make ci`（需先 `make dev-up`，且 `infra/.env` 中的 `TEST_DATABASE_URL` 指向测试库）。

---

## 9. 分支与提交约定

- 分支：`feat/<task-id>-<slug>` → PR 到 `main`；PR 描述包含任务编号、交付物件、验收标准编号、验证步骤。
- 每次提交通过 `go vet ./...`、`go test ./...`、`pnpm lint`、`pnpm typecheck`。
- 不提交密钥 / `.env` / 构建产物（`node_modules`、`dist`、`apps/miniapp/.temp` 等均已忽略）；迁移脚本与 `packages/api-client/src/generated` 生成产物随代码一并提交。
- 迁移增量编号：先合并者占用编号，其他任务顺延，不修改已合并迁移。

---

## 10. 已知占位与后续任务

| 项 | 当前状态（T01 / T03） | 后续 |
|---|---|---|
| `cmd/seed` | T04 已实现幂等生产/测试种子（产品名不写死、首期开关、660 分计费口径） | 业务模块交付后按需追加领域种子 |
| `cmd/worker` | 空轮询骨架（SIGTERM 优雅退出） | T10+ 注册 outbox handler、超时释放、账单定时任务 |
| 领域包 `internal/{org,user,trade,payment,social,channel,ops,billing,ai,app}` | `org`/`user` 已实现；其余业务包仍为 `doc.go` 骨架 | 各任务按 OpenAPI 契约实现 |
| `openapi.yaml` + `openapi.gen.go` + 中间件 | T02 已补齐 169 路径 / 206 操作契约骨架、oapi-codegen 流水线、统一错误/认证/幂等/分页/校验中间件；除 `/healthz`、`/readyz` 外处理器统一返回 501 `NOT_IMPLEMENTED` | 各业务任务按 OpenAPI 契约替换占位实现；T05/T06 接入鉴权与令牌解析、幂等持久化存储 |
| `packages/api-client` | 统一客户端、错误映射、健康检查方法；类型来自 T02 完整契约 `schema.d.ts`（169 路径 / 206 操作） | 各业务任务在 `src/client.ts` 按模块补充类型化方法 |
| `apps/miniapp` | T03 工程脚手架 + T08 登录/授权（密码/Mock/微信）、角色入口分流与权限守卫、个人中心（资料/订单入口/提议入口/身份绑定/退出）、商户工作台与营业日账单口径页；weapp/h5 均可构建；真实后端集成测试 6 条与 H5 真实浏览器冒烟 10 步通过 | 其余业务页面按任务补齐；weapp 真机/开发者工具联调需外部环境 |
| `apps/admin-web` | T03 工程脚手架 + T07 真实登录/会话保持、权限菜单/路由、城市/商户/代理/角色授权/用户/功能开关/审计日志页面；`/dashboard` 经 api-client 调用 `/healthz`、`/readyz` | 其余 12 条业务路由页面按任务补齐；后端 `FeatureFlag` DTO 补充 `killed` 字段后可在列表直接展示 killed 状态 |
| 微信小程序真机运行 | 已验证 weapp 产物包含 openapi-fetch 构建期 polyfill 替换；真机/微信开发者工具运行需外部环境 | 有开发者工具环境时做真机连通性验收 |
| `infra/docker-compose.prod.yml`、Dockerfile、备份脚本 | 未包含（T01 范围仅 dev 依赖） | 部署任务（T22） |
