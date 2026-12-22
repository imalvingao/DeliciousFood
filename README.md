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
| `make lint` | `go vet ./...` + OpenAPI lint（redocly）+ `pnpm typecheck` |
| `make build` | `go build ./...` + admin-web 构建 + miniapp（weapp / h5）构建 |
| `make ci` | 本地按 CI 顺序执行：lint → test → migrate-verify → gen-check → build |
| `make clean` | 清理构建产物 |

Makefile 变量覆盖：`ENV_FILE=infra/.env`、`GO=go`、`PNPM=pnpm`、`OAPI_CODEGEN`（默认 `go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.4.1`）、`STEPS=2`、`COMPOSE_PROFILES=minio`。命令行显式传入的环境变量（如 `DATABASE_URL=...`）优先于 `infra/.env` 中的同名值。

---

## 4. 目录结构（架构 §1.3）

```text
/
├── apps/
│   ├── miniapp/                 # Taro 4 + React 18 + TS：src/pages/customer/**、pages/merchant/**、services、components、store、config
│   └── admin-web/               # React 18 + TS + Vite + AntD 5 + React Router + TanStack Query：src/pages、components、router、api、auth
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
- 接口统一约定、错误码表、认证/幂等/分页中间件骨架与契约测试说明见 `docs/api.md`。

---

## 6. 前端

```bash
pnpm install

# 开发
pnpm dev:admin          # admin-web: http://localhost:5173（/api 代理到 VITE_API_PROXY_TARGET，默认 http://localhost:8080）
pnpm dev:miniapp:h5     # miniapp H5 watch 构建（产物 apps/miniapp/dist/h5）
pnpm dev:miniapp:weapp  # miniapp 微信小程序 watch 构建（产物 apps/miniapp/dist/weapp，用微信开发者工具导入 apps/miniapp 目录，project.config.json 已指向 dist/weapp）

# 构建 / 检查 / 测试
pnpm typecheck
pnpm test
pnpm build              # admin-web dist + miniapp weapp + miniapp h5
```

- `apps/miniapp`：Taro 4.3 + React 18 + TypeScript（webpack5 编译），入口页 `src/pages/customer/home/index`。
- `apps/admin-web`：React 18 + TypeScript + Vite 6 + Ant Design 5 + React Router 6 + TanStack Query 5，入口页 `src/pages/Home.tsx`。
- 前端环境变量见 `apps/admin-web/.env.example`（`VITE_PRODUCT_NAME`、`VITE_API_BASE_URL`、`VITE_API_PROXY_TARGET`）；小程序可使用 `TARO_APP_API_BASE_URL`、`TARO_APP_PRODUCT_NAME`。
- 当前两个前端均为 T01 最小可构建首页占位，完整页面由前端开发在后续任务补齐。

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
3. **frontend**：`pnpm install --frozen-lockfile`、`pnpm typecheck`、`pnpm test`、`pnpm build`（admin-web + miniapp weapp + miniapp h5）。

本地等价执行：`make ci`（需先 `make dev-up`，且 `infra/.env` 中的 `TEST_DATABASE_URL` 指向测试库）。

---

## 9. 分支与提交约定

- 分支：`feat/<task-id>-<slug>` → PR 到 `main`；PR 描述包含任务编号、交付物件、验收标准编号、验证步骤。
- 每次提交通过 `go vet ./...`、`go test ./...`、`pnpm typecheck`。
- 不提交密钥 / `.env` / 构建产物（`node_modules`、`dist`、`apps/miniapp/.temp` 等均已忽略）；迁移脚本与 `packages/api-client/src/generated` 生成产物随代码一并提交。
- 迁移增量编号：先合并者占用编号，其他任务顺延，不修改已合并迁移。

---

## 10. T01 阶段已知占位与后续任务

| 项 | T01 状态 | 后续 |
|---|---|---|
| `cmd/seed` | T04 已实现幂等生产/测试种子（产品名不写死、首期开关、660 分计费口径） | 业务模块交付后按需追加领域种子 |
| `cmd/worker` | 空轮询骨架（SIGTERM 优雅退出） | T10+ 注册 outbox handler、超时释放、账单定时任务 |
| 领域包 `internal/{org,user,trade,payment,social,channel,ops,billing,ai,app}` | `org`/`user` 已实现；其余业务包仍为 `doc.go` 骨架 | 各任务按 OpenAPI 契约实现 |
| `openapi.yaml` + `openapi.gen.go` + 中间件 | T02 已补齐 169 路径 / 206 操作契约骨架、oapi-codegen 流水线、统一错误/认证/幂等/分页/校验中间件；除 `/healthz`、`/readyz` 外处理器统一返回 501 `NOT_IMPLEMENTED` | 各业务任务按 OpenAPI 契约替换占位实现；T05/T06 接入鉴权与令牌解析、幂等持久化存储 |
| `apps/miniapp`、`apps/admin-web` | 最小可构建首页占位 | 前端开发按路由清单补齐页面与测试 |
| `infra/docker-compose.prod.yml`、Dockerfile、备份脚本 | 未包含（T01 范围仅 dev 依赖） | 部署任务（T22） |
