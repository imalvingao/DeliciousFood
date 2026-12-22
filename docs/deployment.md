# 夜宵共创平台 生产部署说明（T22）

> 版本：v1.0（2026-12-22），对应任务 I74-100 / T22，依据 issue I74-72「已确认规则」与系统架构设计 v0.1 §6（部署与非功能设计）、AC-07 / AC-08 / AC-16。
> 配套操作步骤见 `docs/runbook.md`；接口契约见 `docs/api.md`；数据结构见 `docs/data-dictionary.md`。

## 1. 交付范围与验收映射

| 交付物 | 位置 | 说明 |
|---|---|---|
| 生产编排 | `infra/docker-compose.prod.yml` | MySQL 8、Redis 7、API、Worker、管理后台（Nginx）、Caddy 边缘、备份循环 |
| API 镜像 | `infra/Dockerfile.api` | 多阶段构建，单镜像内置 `api`/`worker`/`migrate`/`seed`，非 root 运行 |
| 管理后台镜像 | `infra/Dockerfile.admin-web`、`infra/nginx.conf` | pnpm 构建 + Nginx 静态托管，产品名/API base 构建参数化 |
| 边缘与 TLS | `infra/Dockerfile.caddy`、`infra/Caddyfile` | HTTPS/TLS、安全响应头、`/api` 前缀剥离、SPA/API 分流 |
| 环境变量 | `infra/.env.prod.example`（生产模板）、`infra/.env.example`（开发全集） | 覆盖架构 §6.4 清单，生产模板占位值均以 `change-me` 开头 |
| 备份/恢复 | `infra/scripts/backup.sh`、`backup-loop.sh`、`restore.sh` | `mysqldump --single-transaction` + gzip + sha256；恢复前校验与防误覆盖 |
| 部署校验 | `infra/scripts/verify-seed.sh`、`smoke-prod.sh` | 首期种子/开关/费率/白名单核验与容器+HTTPS 冒烟 |
| 生产种子扩展 | `services/api/internal/seed/seed.go` | 首期 18 条记录：新增 `tariff_version`（660 分 `saas_day_fee` active v1）与城市/商户 `pilot_whitelist` |
| 运维/部署文档 | `docs/runbook.md`、`docs/deployment.md` | 首次部署、升级、回滚、备份恢复、紧急开关与故障排查 |
| 登录处理器整合 | `services/api/internal/user/login.go`、`ratelimit.go`、`internal/channel/loginadapter/**` | 移植 T06（`2f4b8d5`）密码/WeChat/mock 登录、会话签发与滑动续期、身份绑定、限流与冻结吊销；登录渠道适配器置于隔离包 `internal/channel/loginadapter`，保留 T18 `internal/channel/adapter` 领域适配器与现有模块不动；`/v1/auth/login` 真实登录已由生产栈演练验证 |
| 测试 | `services/api/tests/integration/seed_test.go`、`t22_prod_config_test.go`、`t06_auth_test.go` | 种子幂等/首期配置断言；关闭 `trade.payment`/`content.publish` 后既有订单权益及 rollback 回归；T06 登录/会话/绑定/限流/冻结回归 |

验收标准对应：

- **AC-07 干净机器部署与健康检查**：本机以空数据卷按 runbook 顺序拉起生产 compose，`smoke-prod.sh` 全部通过（详见 §8 演练记录）。
- **AC-08 首期运营裁剪与种子**：`seed --prod` 两次（第二次幂等）后 `verify-seed.sh` 通过：1 平台 / 1 城市 / 1 商户 / 0 代理；6 项开关正确；660 分费率 v1 active；城市+商户白名单各 1；0 条 user 白名单；无 `TEST_` 数据。
- **AC-16 文档与备份恢复演练**：`docs/runbook.md`/`docs/deployment.md` 完成；备份→恢复独立库演练成功，数据与首期配置一致；紧急开关关闭后的权益保留由 `TestT22EmergencyDisableKeepsExistingBookings` 集成测试验证。

## 2. 生产拓扑

```text
                    Internet / 内网客户端
                            │  HTTP:80 / HTTPS:443
                            ▼
                ┌───────────────────────┐
                │  caddy（边缘/TLS）      │  容器内 80/443；宿主机仅映射 HTTP_PORT/HTTPS_PORT
                │  - handle_path /api/* │  -> 剥离 /api 前缀转发 api:8080
                │  - /v1/* /healthz ... │  -> api:8080
                │  - 其它                │  -> admin-web:80（Nginx SPA）
                └───────┬───────┬───────┘
                        │       │
             ┌──────────▼─┐  ┌──▼────────────┐
             │ api:8080   │  │ admin-web:80  │
             │ (Gin, JSON)│  │ (Nginx 静态)   │
             └──┬──────┬──┘  └───────────────┘
        ┌───────▼┐  ┌──▼──────┐
        │ worker │  │ mysql   │  ← backup（mysql:8.0，循环 mysqldump）
        │ (后台)  │  │ redis   │     备份写入卷 backup_data:/backups
        └────────┘  └─────────┘
```

- 内部服务（mysql/redis/api/worker/admin-web/backup）均**不映射宿主机端口**，仅 compose 默认网络内可达。
- `api` 与 `worker` 共用同一镜像 `deliciousfood-api:${IMAGE_TAG}`，通过 `command` 区分 `/app/api` 与 `/app/worker`。
- Caddy 站点地址由 `SITE_ADDRESS` 控制：默认 `https://localhost` 使用 Caddy 内部 CA 自签（适合单机验证/内网）；正式域名（如 `https://df.example.com`）自动 ACME 签发/续期。Caddy 管理 API 仅监听容器回环 `localhost:2019`。
- `/api/*` 由 Caddy `handle_path` 剥离前缀后转发 API，与管理后台 `VITE_API_BASE_URL=/api` 对齐；`/v1/*`、`/healthz`、`/readyz` 直达 API；其余路径落到管理后台 SPA。

## 3. Compose 服务与卷

| 服务 | 镜像/构建 | 启动命令 | 对外端口 | 持久卷 | 健康检查 |
|---|---|---|---|---|---|
| `mysql` | `mysql:8.0`（utf8mb4_0900_ai_ci、UTC、`log-bin-trust-function-creators=1`、max_connections=200） | 默认 | 无 | `mysql_data:/var/lib/mysql` | `mysqladmin ping` |
| `redis` | `redis:7-alpine`（AOF + `requirepass`） | `redis-server ... --requirepass` | 无 | `redis_data:/data` | 带 `REDISCLI_AUTH` 的 `redis-cli ping` |
| `api` | 构建 `infra/Dockerfile.api`，镜像 `deliciousfood-api:${IMAGE_TAG:-local}` | `/app/api` | 无（经 Caddy） | `blobs_data:/app/blobs` | `wget /healthz`（容器内） |
| `worker` | 复用 `deliciousfood-api:${IMAGE_TAG:-local}`（不单独 build，`pull_policy: never`） | `/app/worker` | 无 | `blobs_data:/app/blobs` | 无（进程存活，日志 JSON） |
| `admin-web` | 构建 `infra/Dockerfile.admin-web` | Nginx | 无 | 无 | `wget /healthz`（Nginx JSON） |
| `caddy` | 构建 `infra/Dockerfile.caddy` | Caddy | `HTTP_PORT:80`、`HTTPS_PORT:443` | `caddy_data:/data`、`caddy_config:/config`、`./Caddyfile` 只读挂载 | `curl 127.0.0.1:2019/config/` |
| `backup` | `mysql:8.0` | `/bin/bash /scripts/backup-loop.sh` | 无 | `backup_data:/backups`、`./scripts:/scripts:ro` | 无（running；日志记录每次备份结果） |

一次性任务（通过 `run --rm` 复用 `api`/`backup` 服务镜像与配置）：

- 迁移：`run --rm api /app/migrate up|down|version|force`（golang-migrate，迁移 SQL 嵌入二进制）；
- 种子：`run --rm api /app/seed --prod`（或 `--test` 仅测试环境）；
- 手动备份：`run --rm backup /scripts/backup.sh`；
- 恢复：`run --rm backup /scripts/restore.sh /backups/<file>.sql.gz`。

所有依赖使用 `depends_on.condition: service_healthy` 控制启动顺序（api/worker/backup 等待 mysql/redis 健康；caddy 等待 api/admin-web 健康）。

## 4. 镜像与构建说明

### 4.1 `infra/Dockerfile.api`

- 构建阶段 `golang:1.23-alpine`：先 `go mod download` 复用缓存，再 `CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w"` 编译 `/out/api`、`/out/worker`、`/out/migrate`、`/out/seed`。
- Go 模块代理：`ARG GOPROXY` 默认 `https://goproxy.cn,https://proxy.golang.org,direct`，可由 compose build args / `.env.prod` 的 `GOPROXY` 覆盖，适配不同网络环境。
- 运行阶段 `alpine:3.20`：安装 `ca-certificates`、`tzdata`、`wget`；创建非 root 用户 `app`（uid/gid 10001）；`/app` 下四个二进制，`/app/blobs` 与 `/backups` 归属 `app`；`ENV HTTP_ADDR=:8080 TZ=UTC`；`EXPOSE 8080`；`USER app`；默认 `CMD ["/app/api"]`。
- 迁移 SQL 通过 `//go:embed` 编入 `/app/migrate`，运行容器无需挂载 SQL 目录。

### 4.2 `infra/Dockerfile.admin-web` 与 `infra/nginx.conf`

- 构建阶段 `node:22-alpine` + `corepack` 激活 `pnpm@10.28.2`；按 workspace 过滤安装 `admin-web` 依赖（`--frozen-lockfile`），构建参数 `VITE_PRODUCT_NAME`（由 `PRODUCT_NAME` 注入，默认“夜宵共创”）与 `VITE_API_BASE_URL=/api`；执行 `pnpm --filter admin-web build`。
- 运行阶段 `nginx:1.27-alpine`：拷贝 `infra/nginx.conf` 与 `dist` 到 `/usr/share/nginx/html`；`/healthz` 返回 JSON `{"status":"ok"}`；`/assets/` 长期缓存；其余路径 SPA 回退 `index.html`（no-cache）。
- `apps/admin-web` 已包含登录页、权限路由与功能开关等管理页面（T07/T17 及 T16/T19/T21 页面已合并）；容器构建产物经 Nginx 托管并由 Caddy 同源提供，前端以 `VITE_API_BASE_URL=/api` 调用同一套 `/v1` API。管理后台 UI 与 API 路径均可用；T24 容器化验证与入口说明见 `runbook.md` §4.1。

### 4.3 `infra/Dockerfile.caddy` 与 `infra/Caddyfile`

- 基于 `caddy:2.8-alpine`，安装 `curl` 用于容器健康检查；站点 `{$SITE_ADDRESS:https://localhost}`；启用 `zstd gzip` 与安全响应头（`X-Content-Type-Options`、`X-Frame-Options`、`Referrer-Policy` 等）。
- 路由：`/api/*` → `handle_path` 剥离前缀 → `reverse_proxy api:8080`；`/healthz`、`/readyz`、`/v1/*` → API；其余 → `reverse_proxy admin-web:80`。

### 4.4 构建上下文

- `.dockerignore` 排除 `.git`、`.github`、`.claude`、`.multica`、文档、node_modules、构建产物、**所有环境文件（`infra/.env`、`infra/.env.*`）**、密钥/证书、备份与日志等，避免把本机密钥或无关文件打进镜像。
- compose 中 `build.context: ..` 以仓库根目录为上下文，`dockerfile` 指向 `infra/Dockerfile.*`。

## 5. 环境变量参考（架构 §6.4）

生产模板：`infra/.env.prod.example`（复制为 `infra/.env.prod` 并替换全部 `change-me*` 占位值；`chmod 600`，已被 `.gitignore` 忽略）。开发全集模板：`infra/.env.example`。

| 分组 | 变量 | 说明 / 生产要求 |
|---|---|---|
| 编排 | `COMPOSE_PROJECT_NAME` | 生产项目名，默认 `deliciousfood-prod`；演练/多实例可覆盖 |
| 编排 | `IMAGE_TAG` | 业务镜像标签，默认 `local`；发布建议用版本标签 |
| 编排 | `GOPROXY` | 构建期 Go 模块代理（可选覆盖） |
| 入口 | `SITE_ADDRESS` | Caddy 站点地址：正式域名 `https://<domain>` 或 `https://localhost`（内部 CA） |
| 入口 | `HTTP_PORT` / `HTTPS_PORT` | 宿主机映射端口，默认 80 / 443 |
| 入口 | `PUBLIC_BASE_URL` / `ADMIN_WEB_ORIGIN` | 对外 URL，需与站点地址一致 |
| 产品 | `PRODUCT_NAME` | 产品名配置项（当前占位“夜宵共创”，真实名称待确认后仅改配置） |
| 产品 | `SEED_CITY_CODE` | 首期城市编码，默认 `CITY001`（仅 `seed --prod` 使用） |
| 数据库 | `MYSQL_ROOT_PASSWORD` | MySQL root 强口令（迁移/恢复重建库需要） |
| 数据库 | `MYSQL_DATABASE` / `MYSQL_USER` / `MYSQL_PASSWORD` | 业务库名/账号/强口令 |
| 数据库 | `DATABASE_URL` | Go 服务 DSN，须与上面一致；容器内 `tcp(mysql:3306)` |
| 缓存 | `REDIS_PASSWORD` | Redis requirepass 强口令；`REDIS_URL` 内密码与之一致（容器内 `redis:6379`） |
| 缓存 | `REDIS_URL` | 应用连接串，如 `redis://:<pass>@redis:6379/0` |
| 安全 | `JWT_SECRET` / `SESSION_SECRET` | 强随机密钥；生产配置拒绝空值或 `change-me*` 占位值 |
| 存储 | `BLOB_STORE` | `local`（持久卷 `blobs_data`）或 `s3`（生产推荐） |
| 存储 | `S3_ENDPOINT` / `S3_BUCKET` / `S3_ACCESS_KEY` / `S3_SECRET_KEY` | `BLOB_STORE=s3` 时必填 |
| 应用 | `APP_ENV`（compose 固定 `production`）、`HTTP_ADDR`（`:8080`）、`LOG_LEVEL`（`info`） | 生产配置校验与全量 JSON 日志；api/worker 应用日志与 GORM/数据库日志均经 slog JSON 输出 stdout，无 ANSI 转义；GORM 使用参数化 SQL 不记录参数值 |
| 应用 | `BOOKING_PAYMENT_TIMEOUT_MINUTES` | 支付超时分钟数，默认 15 |
| AI | `AI_PROVIDER`（空=降级、`mock`、`openai_compatible`）、`AI_API_BASE`、`AI_API_KEY`、`AI_MODEL`、`AI_DAILY_QUOTA` | `openai_compatible` 需 `AI_API_BASE`；未配置时按契约明确降级 |
| 微信 | `WECHAT_APP_ID`、`WECHAT_APP_SECRET`、`WECHAT_MCH_ID`、`WECHAT_API_V3_KEY`、`WECHAT_CERT_SERIAL` | 未配置时对应能力降级 |
| 支付 | `PAYMENT_PROVIDER`、`MOCK_PAYMENT_SECRET` | 生产禁止 `PAYMENT_PROVIDER=mock` |
| 种子 | `SEED_PLATFORM_ADMIN_PASSWORD`、`SEED_MERCHANT_ADMIN_PASSWORD` | 仅首次创建管理员身份时需要，明文仅参与 bcrypt 哈希不落库/不打印；首次 seed 成功后建议从 env 清空 |
| 备份 | `BACKUP_INTERVAL_SECONDS`（默认 86400）、`BACKUP_RETENTION_DAYS`（默认 7） | backup 容器循环间隔与保留天数；备份目录固定 `/backups` |
| 开关覆盖 | `FEATURE_*`（可选，模板中注释） | 首期开关由生产种子写入 `feature_flag` 表；仅应急需要时经环境变量覆盖 |
| 开发专用 | `TEST_DATABASE_URL`、`BLOB_DIR`、`MOCK_PAYMENT_SECRET`、`MYSQL_PORT` 等 | 仅本地开发/测试使用，见 `infra/.env.example` / `infra/docker-compose.dev.yml` |

**敏感配置不入库**：数据库仅保存凭据引用（如渠道账号 `credential_ref`/`credential_meta_json` 引用与元数据，不存明文 token/密钥）；真实密码/密钥只存在于 `infra/.env.prod` 或密钥管理/环境变量；日志与响应均不暴露明文凭据。

## 6. 首期生产种子配置

`/app/seed --prod`（默认即 prod 模式）在单个事务内按自然键幂等写入，共 18 条记录（首次）：

| 实体 | 数量 | 内容 |
|---|---|---|
| `platform` | 1 | `name=PRODUCT_NAME`（当前“夜宵共创”，**不硬编码**“夜宵经济共创平台”） |
| `city` | 1 | `code=SEED_CITY_CODE`（默认 `CITY001`），归属平台 |
| `merchant` | 1 | 归属首期城市；owner 为商户管理员用户 |
| `user` / `user_identity` / `role_grant` | 2 / 2 / 2 | 平台管理员 `platform_admin`（`platform_admin` 授权）、商户管理员 `merchant_owner`（`merchant_owner` 授权）；密码仅 bcrypt(cost 12) 摘要 |
| `agent` | 0 | 首期不创建任何代理（平台代管） |
| `feature_flag` | 6 | 平台作用域：`city_agent.enabled=false`、`channel.external=false`、`city_official_account.enabled=false`、`agent_revenue.enabled=false`、`pilot.whitelist_only=true`、`billing.saas_fee=true` |
| `tariff_version` | 1 | `fee_type=saas_day_fee`、`version=1`、`amount_fen=660`（6.6 元/有效营业日）、`ratio_bp=0`、`status=active`、`effective_from=seed 时间`、`effective_to=NULL` |
| `pilot_whitelist` | 2 | 首期城市 1 条 + 首期商户 1 条：`status=active`、`enabled=1`、不过期；无 user 级白名单 |

- 计费口径与已确认裁决一致：首期 SaaS 日费 660 分/有效营业日，`fee_type=saas_day_fee`，按有效营业日、每商户每日每费种唯一账单；费率版本化，不修改历史版本。
- 测试种子 `--test`（`SEED_MODE=test`）仅创建 `TEST_` 前缀平台/城市/商户，不创建首期开关/费率/白名单，不写生产种子，不能混用；生产环境禁止执行 `--test`。
- 种子校验脚本：`infra/scripts/verify-seed.sh` 以容器内 mysql 查询断言以上全部数量与取值（含平台名等于配置且非禁用名、无 `TEST_` 城市/平台）。

## 7. 备份与恢复设计

- **循环备份**：`backup-loop.sh` 启动即执行 `backup.sh`，之后每 `BACKUP_INTERVAL_SECONDS` 执行；异常非致命并记录日志，支持 `SIGTERM/SIGINT` 优雅退出。
- **单次备份**：`mysqldump --single-transaction --quick --skip-lock-tables --triggers --no-tablespaces --set-gtid-purged=OFF --default-character-set=utf8mb4`，gzip -9 写临时文件 → `gzip -t` 校验 → 原子 `mv` → 生成 `.sha256` → 按 `BACKUP_RETENTION_DAYS` 清理超期文件；不锁业务写表（InnoDB 一致性快照）。
- **恢复保护**：先校验 gzip 与 `.sha256`（失败不改动任何库）；目标库等于业务库需 `RESTORE_CONFIRM=yes`；已有表的目标库需 `RESTORE_DROP_EXISTING=1`（root 重建）或 `RESTORE_CONFIRM=yes`；创建/重建库需要 `MYSQL_ROOT_PASSWORD`；导入后校验表数与关键实体计数。
- **演练方式**：恢复到独立库（`RESTORE_DATABASE=deliciousfood_restore`）验证，不触碰生产库；详细命令与安全用例见 `docs/runbook.md` §5.4。
- **兼容性说明**：MySQL 8.0.46 对部分触发器（本库 `audit_log` 追加写触发器）的 `SHOW CREATE TRIGGER` 返回带结尾分号 body，mysqldump 会生成 `/*!50003 TRIGGER ...; */;;`，直接导入报 1064。`restore.sh` 在导入流中以 `sed` 移除 `/*!50003 TRIGGER ... */` 注释内紧邻 `*/;;` 的结尾分号，不改变触发器语义，并在恢复后校验触发器存在。
- **未包含在 MySQL 备份中的内容**：`BLOB_STORE=local` 时 `blobs_data` 卷（媒体文件）需单独备份或迁移到 `BLOB_STORE=s3`；`backup_data` 卷建议异地副本；Redis 为缓存/辅助存储，数据可由 MySQL 重建。
- **备份策略**：单机默认每日全量、保留 7 天；生产上线前配置异机/异地拷贝；迁移/升级前必须手动备份（见 runbook §2）。

## 8. T22 容器化演练记录（2026-12-22）

环境：本机 Docker Engine + Compose v2（colima），空数据卷、独立 `COMPOSE_PROJECT_NAME=deliciousfood-t22-drill`、宿主机映射端口 18080/18443、`SITE_ADDRESS=https://localhost`；真实/临时密钥仅写入被 gitignore 的临时 `infra/.env.prod`，演练结束后清理，无任何密钥入库。

| 步骤 | 命令/检查 | 结果 |
|---|---|---|
| 配置渲染 | `docker compose ... config -q` | 通过 |
| 镜像构建 | `docker compose ... build` | `deliciousfood-api:t22-drill`、`deliciousfood-admin-web:t22-drill`、`deliciousfood-caddy:t22-drill` 均构建成功；worker 复用 api 镜像 |
| 启动编排（按 runbook 顺序） | `up -d mysql redis` → `run --rm api /app/migrate up` → `seed --prod` → `up -d` | mysql/redis/api/admin-web/caddy healthy，worker/backup running |
| 迁移 | `run --rm api /app/migrate up` / `version` | `schema version: 9 dirty=false`（重复 `version` 一致） |
| 种子幂等 | `run --rm api /app/seed --prod` ×2 | 首次新建 18（platform 1、city 1、merchant 1、user 2、user_identity 2、role_grant 2、feature_flag 6、tariff_version 1、pilot_whitelist 2）；第二次新建 0、已存在 18 |
| 种子核验 | `bash infra/scripts/verify-seed.sh` | 通过：1 平台 / 1 城市 / 1 商户 / 0 代理；6 开关；660 分 v1；城市+商户白名单；无 `TEST_`；平台名“夜宵共创” |
| 冒烟检查 | `bash infra/scripts/smoke-prod.sh` | 容器与健康检查通过；`/healthz`、`/readyz`、`/api/healthz`（前缀剥离）、`/` 管理后台 HTML 均通过 |
| 结构化日志 | `compose logs --no-log-prefix api worker` + `jq -e .` | api 输出 slog JSON（`api_listening`、`http_request`），GORM 日志亦为 JSON（无 ANSI）；worker 输出 `worker_started` JSON，错误计数 0；backup 日志显示首份备份在种子后成功生成（24K） |
| 手动备份 | `run --rm backup /scripts/backup.sh` | 生成 `/backups/deliciousfood_20261222T155501Z.sql.gz`（24K）与 `.sha256`（`0589d498...ac7011`）；`gzip -t`/sha256 通过 |
| 恢复演练 | `RESTORE_DATABASE=deliciousfood_restore RESTORE_DROP_EXISTING=1 run --rm backup /scripts/restore.sh ...` | 成功：恢复库 55 表；platform=1、city=1、merchant=1、agent=0、user=2、feature_flag=6、tariff_660=1、pilot_whitelist=2；触发器 2 个；平台名“夜宵共创” |
| 恢复保护 | 原地无确认 / 已有表目标库无确认 / 篡改 sha256 | 均按预期拒绝；篡改场景未创建目标库（首次演练记录，脚本逻辑未变） |
| 集成测试 | `TestT22EmergencyDisableKeepsExistingBookings` | 通过（通过 `POST /v1/admin/feature-flags/kill` 紧急关闭 `trade.payment`/`content.publish` 并校验 DB `killed=1`）：新下单与新分发任务返回 403 `FEATURE_DISABLED`；既有订单查询/取消/退款/核销与已有任务查询均正常（详见测试报告） |

> 演练发现并已修复的问题：① compose 构建上下文需以仓库根目录为 `context: ..`；② Go 模块代理需支持 `GOPROXY` 覆盖（默认优先 `goproxy.cn` 并回退 `proxy.golang.org`）；③ MySQL 8.0.46 触发器 dump 结尾分号问题在 `restore.sh` 中兼容处理；④ `api` 与 `worker` 同时声明同一镜像 `build` 在经典构建器/无 buildx 环境会并发打标签报 `AlreadyExists`，已将 worker 改为复用 api 镜像（`pull_policy: never`）；另补充 verify-seed/restore 的 `--default-character-set=utf8mb4` 与 Redis 健康检查鉴权。早期演练还曾因先启动全量服务后迁移导致 worker 短暂输出缺表错误日志；按 runbook §1.4 先迁移后启动的顺序在干净复原演练中 worker 日志 0 错误。

### 8.1 T22 返工演练记录（2026-12-22，T06 登录整合后）

在隔离生产 compose 栈（`df-t22-rework`，独立卷/网络/端口，临时 `.env.prod` 演练后删除）按 runbook §4 执行真实 API：

| 步骤 | 实际结果 |
|---|---|
| 平台/商户/顾客密码登录 | `POST /api/v1/auth/login` 均 200，返回 `access_token`/`expires_at`/`roles`/`user`/`merchant_context`；平台管理员角色 `platform_admin,customer`，商户管理员 `merchant_owner,customer`，顾客 `customer` |
| 紧急关闭 | `POST /api/v1/admin/feature-flags/kill` 关闭 `trade.payment`、`content.publish` 均 200；DB 两行 `enabled=0, killed=1, config_version=1` |
| 关闭后拦截 | 新下单 `POST /api/v1/bookings` → 403 `FEATURE_DISABLED`（`trade.payment`）；新分发任务 `POST /api/v1/distribution-tasks` → 403 `FEATURE_DISABLED`（`content.publish`） |
| 关闭后已有订单权益 | 顾客订单详情 3 单 200（paid/paid/confirmed）；商户订单列表 total=3、平台订单列表 total=3；取消 → 200 `refund_pending` → worker 完成 `refunded`/退款 `success`；商户退款 → 200 `refund_pending` → worker 完成 `refunded`/退款 `success`；核销凭证 200 → 商户扫码核销 200 → `redeemed` 且 redemption 1 条 |
| 回滚恢复 | 按 kill 返回 `version=1` 调 `POST /api/v1/admin/feature-flags/{id}/rollback`，响应 200 `enabled=true, version=2`；DB 均 `enabled=1, killed=0, config_version=2`；回滚后新下单返回 `WHITELIST_REQUIRED`、新分发任务返回 `FORBIDDEN`（均不再 `FEATURE_DISABLED`） |
| 审计 | `audit_log`：`auth.login`=5、`feature_flag.kill`=2、`feature_flag.rollback`=2 |

> 说明：演练业务数据（顾客、场次/菜品/时段、3 笔 mock 已支付订单）为隔离演练库 SQL 夹具，仅用于验证应急关闭期间既有订单权益；未写入生产种子，不影响 `verify-seed.sh` 首期口径（演练前已通过 `verify-seed.sh` 与 `smoke-prod.sh`）。
> 修复：`KillFlag` 对首次创建的平台开关记录注册表默认状态作为 `before_json`，使未预置的 `trade.payment`/`content.publish` 也可通过 rollback 恢复默认启用（不再因无 before 快照返回 409）。

### 8.2 日志 JSON 返工演练记录（2026-12-22，GORM 日志接入 slog JSON 后）

在全新隔离生产 compose 栈（项目 `df-t22-logfix`、独立卷/网络、宿主端口 18082/18445，临时 `.env.prod` 演练后删除）构建并启动，按 runbook 执行 `migrate up`（`schema version: 9 dirty=false`）、`seed --prod`（18 条）、`smoke-prod.sh` 通过后，实际触发以下流程：

| 流程 | 实际结果 |
|---|---|
| 平台管理员密码登录（seed 真实初始密码） | 200，角色 `platform_admin,customer`，签发会话 |
| 首次 mock 登录（首次身份创建） | 200，创建顾客用户与 `user_identity`；重复 mock 登录 200 复用同一用户 |
| 未知密码账号登录 | 401；触发 `user_identity` record-not-found 查询（现为 JSON 行） |
| 不存在订单核销凭证 | 404；触发 `booking` record-not-found 查询（现为 JSON 行） |
| kill `trade.payment`、`content.publish` → rollback | 均 200；kill 后 `enabled=false/version=1`，rollback 后 `enabled=true/version=2`；触发 `feature_flag` 首次查询 record-not-found（亦为 JSON 行） |

日志逐行校验结果（`docker logs` 原始容器 stdout/stderr 与 `docker compose logs --no-color --no-log-prefix` 均一致）：

- `api`：**校验时 24 行全部为合法 JSON，0 行非法，ANSI 转义 0 行**（含健康检查持续追加的 `http_request` 行）；其中 INFO 17 行（`api_listening`、`http_request`）、ERROR 7 行均为结构化 GORM SQL 日志（含 7 行 `"error":"record not found"`，例如 `{"level":"ERROR","msg":"SQL executed","trace":{"duration":"0.210ms","sql":"SELECT * FROM user_identity WHERE provider = ? AND app_id = ? AND external_subject = ? ORDER BY ...","rows":0,"error":"record not found"}}`），SQL 参数已参数化（`?`）不泄漏值。
- `worker`：**1 行合法 JSON，0 行非法，ANSI 转义 0 行**（`worker_started`）。
- 校验命令：`docker logs df-t22-logfix-api-1 | jq -e .`、`docker logs df-t22-logfix-worker-1 | jq -e .` 均通过；此前 58 行 GORM 纯文本/ANSI `record not found` 日志已消除。
- 根因修复：`services/api/internal/platform/db/db.go` 用 `logger.NewSlogLogger` 替换 `logger.Default.LogMode(logger.Warn)`，并在 `cmd/api` / `cmd/worker` 将应用 JSON `slog.Logger` 注入 `db.Options.Logger`；新增 `TestGORMLoggerEmitsStructuredJSONWithoutANSI` 单测覆盖 error/warn JSON 输出、无 ANSI 与参数化 SQL。
- 演练栈与临时夹具/日志已清理（`down -v` 删除独立卷）；未影响开发环境。

## 9. 限制与注意事项

- 当前生产部署为单机 Docker Compose，无跨主机高可用；MySQL/Redis 数据卷位于本机，需磁盘/快照层面保障与异机备份。
- Caddy 默认 `SITE_ADDRESS=https://localhost` 为内部 CA 证书，仅适合单机/内网验证；正式上线需配置真实域名并放行 80/443（或使用 DNS 挑战）以完成 ACME 签发。
- `infra/.env.example` 仍面向本地开发（含 `PAYMENT_PROVIDER=mock` 与开发占位口令）；生产只使用 `infra/.env.prod.example` → `infra/.env.prod`，且 `smoke-prod.sh` 会拒绝任何残留 `change-me`。
- 生产种子管理员初始密码通过环境变量注入，首次执行后建议立即从 env 清空；如需重置密码需走后续密码管理流程（本任务范围外）。
- 验收测试分支（T23 / `feat/i74-101-acceptance-tests`）中既有种子数量断言基于旧口径（15 条）；本分支按已确认规则扩展到 18 条（新增费率与白名单）。T24 全量验收时需同步更新 T23/验收报告中的种子口径断言（本任务未修改 T23 分支文件）。
- 备份 `backup.sh` 仅覆盖 MySQL；若使用 `BLOB_STORE=local`，媒体对象存储卷需另行备份或改用 S3。
- T06 登录处理器已整合到本分支（`internal/user/login.go`、`ratelimit.go`、隔离登录适配器 `internal/channel/loginadapter/**`），生产栈实测 `POST /api/v1/auth/login` → kill → 权益验证 → rollback 全链路通过；管理后台 `admin-web` 镜像已包含 T07/T17 登录页、权限路由与功能开关页面，登录与功能开关 UI 路径均可用；T24 容器化验证与入口说明见 `runbook.md` §4.1。
