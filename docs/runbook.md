# 夜宵共创平台 生产运行手册（Runbook）

> 适用版本：T22（`feat/i74-100-prod-deploy-backup-seed`），依据系统架构设计 v0.1 §6。
> 适用范围：生产单机容器化部署（`infra/docker-compose.prod.yml`），覆盖首次部署、升级、回滚、备份恢复、紧急开关与日常检查。
>
> **容器化原则（强制）**：所有服务端运行环境必须容器化。API、Worker、管理后台、Caddy 边缘、MySQL、Redis、备份任务全部由 Docker Compose 容器运行；迁移、种子、校验、备份、恢复脚本均通过 `docker compose run/exec` 在容器内执行。
> 除 Docker Engine + Docker Compose v2 外，**不要**在宿主机安装或启动 Go、Node、MySQL、Redis、Nginx、Caddy 等服务。本文所有命令均在仓库根目录执行。

## 0. 约定与路径

```bash
# 生产编排统一命令前缀（下文简写为 ${DC} 时，请展开为下面这一长串）
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod <子命令>
```

| 路径 | 用途 |
|---|---|
| `infra/docker-compose.prod.yml` | 生产编排：mysql / redis / api / worker / admin-web / caddy / backup |
| `infra/.env.prod.example` | 生产环境变量模板（占位值，禁止直接上线） |
| `infra/.env.prod` | 本机生产环境变量（**已 gitignore**，权限 600，禁止提交；由模板复制后填写真实值） |
| `infra/Dockerfile.api` | API 镜像（内置 `api`/`worker`/`migrate`/`seed` 四个静态二进制，非 root 运行） |
| `infra/Dockerfile.admin-web` / `infra/nginx.conf` | 管理后台构建与 Nginx 静态站点 |
| `infra/Dockerfile.caddy` / `infra/Caddyfile` | Caddy 边缘（HTTPS/TLS + `/api` 前缀剥离与反向代理） |
| `infra/scripts/verify-seed.sh` | 首期生产种子/开关/费率/白名单核验 |
| `infra/scripts/smoke-prod.sh` | 生产编排冒烟（容器健康 + 经 Caddy HTTPS 健康检查） |
| `infra/scripts/backup.sh` / `backup-loop.sh` | 全量备份与每日循环（backup 容器内执行） |
| `infra/scripts/restore.sh` | 备份恢复（校验、防误覆盖、可查询性校验） |

## 1. 首次部署（干净机器）

### 1.1 前置条件

- Docker Engine（建议 24+）与 Docker Compose v2 插件可用：`docker version`、`docker compose version`。
- 放行对外端口：默认 `80`（HTTP，用于 ACME 签证书/跳转）与 `443`（HTTPS）；端口可通过 `HTTP_PORT` / `HTTPS_PORT` 调整。
- 生产域名已解析到本机（使用真实域名时）；仅本机验证可用默认 `SITE_ADDRESS=https://localhost`（Caddy 内部 CA 自签，浏览器/客户端会有证书提示）。
- 磁盘预留：MySQL 数据、备份卷至少保留数月空间；备份卷 `backup_data` 的保留策略见 §5。

### 1.2 准备生产环境变量

```bash
cp infra/.env.prod.example infra/.env.prod
chmod 600 infra/.env.prod
```

编辑 `infra/.env.prod`，**将所有 `change-me` 开头的占位值替换为真实强随机值**（建议 24 位以上，仅使用 URL 安全字符：字母、数字、`-`、`_`）：

- 生成随机值可任选一种方式（无需在宿主机安装额外软件）：
  - 宿主机已有 OpenSSL：`openssl rand -hex 24`
  - 或用容器：`docker run --rm alpine:3.20 sh -c 'head -c 24 /dev/urandom | od -An -tx1 | tr -d " \n"'`
- 必填密钥：`MYSQL_ROOT_PASSWORD`、`MYSQL_PASSWORD`、`REDIS_PASSWORD`、`JWT_SECRET`、`SESSION_SECRET`、`SEED_PLATFORM_ADMIN_PASSWORD`、`SEED_MERCHANT_ADMIN_PASSWORD`。
- 保持一致性：
  - `DATABASE_URL` 中的库名/用户/密码与 `MYSQL_DATABASE` / `MYSQL_USER` / `MYSQL_PASSWORD` 一致；容器内主机固定为 `mysql:3306`。
  - `REDIS_URL` 的密码与 `REDIS_PASSWORD` 一致；容器内主机固定为 `redis:6379`。
- 站点地址：
  - 正式域名示例：`SITE_ADDRESS=https://df.example.com`、`PUBLIC_BASE_URL=https://df.example.com`、`ADMIN_WEB_ORIGIN=https://df.example.com`，Caddy 自动通过 ACME 申请证书。
  - 本机/内网验证使用默认 `SITE_ADDRESS=https://localhost`（内部 CA 自签）。
- 产品名称：`PRODUCT_NAME=夜宵共创` 为当前配置占位；真实名称确认后只改配置，不改代码。管理后台构建时通过 `VITE_PRODUCT_NAME` 使用同一配置。
- 对象存储：首期单机可用 `BLOB_STORE=local`（持久卷 `blobs_data`）；生产建议改为 `BLOB_STORE=s3` 并填写 `S3_ENDPOINT`、`S3_BUCKET`、`S3_ACCESS_KEY`、`S3_SECRET_KEY`。
- 支付：生产禁止 `PAYMENT_PROVIDER=mock`；当前默认 `wechat`，未配置微信参数时相关能力按架构明确降级。
- 如服务器访问 `proxy.golang.org` 受限，可在 `infra/.env.prod` 设置 `GOPROXY=https://goproxy.cn,https://proxy.golang.org,direct`（模板已给出默认值）。
- 校验环境变量无残留占位值（正式启动前 `smoke-prod.sh` 也会强制检查）：

```bash
grep -n 'change-me' infra/.env.prod && echo '仍有占位值，禁止上线' || echo '环境变量占位值已清理'
```

### 1.3 构建镜像

```bash
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod build
```

将构建 `deliciousfood-api`、`deliciousfood-admin-web`、`deliciousfood-caddy` 镜像并拉取 MySQL/Redis 基础镜像（`api` 与 `worker` 共用 `deliciousfood-api` 镜像，只构建一次，worker 以 `pull_policy: never` 复用本地镜像）。若使用版本化发布，可在 `infra/.env.prod` 设置 `IMAGE_TAG=<release-tag>` 后再构建。

### 1.4 启动数据库依赖并执行迁移（先迁移，后启动业务服务）

> 必须按此顺序执行：先完成迁移与种子，再启动 api/worker/backup，避免 Worker 在表结构未就绪时轮询报错以及 backup 在空库上生成无效首份备份。

```bash
# 1) 仅启动 MySQL 与 Redis，等待健康
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod up -d mysql redis
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod ps

# 2) 在一次性 api 容器内执行全部迁移（迁移 SQL 通过 embed 打进 /app/migrate，无需挂载 SQL）
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod run --rm api /app/migrate up
# 预期输出：schema version: 9 dirty=false（重复执行幂等）
```

### 1.5 写入首期生产种子

```bash
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod run --rm api /app/seed --prod
# 预期首次输出：seed: 完成（mode=prod，新建 18 条，已存在 0 条）
# 记录输出中的 platform_id / city_id / merchant_id；重复执行应输出：新建 0 条，已存在 18 条
```

种子内容（首期口径）：

- 1 平台（名称取 `PRODUCT_NAME`，当前“夜宵共创”）、1 城市（`SEED_CITY_CODE`，默认 `CITY001`）、1 商户；**0 个代理**；
- 2 个用户：平台运营 `platform_admin`、商户管理员 `merchant_owner`（对应 `user_identity(provider=password)` 与角色授权）；
- 6 个平台级功能开关：`city_agent.enabled=false`、`channel.external=false`、`city_official_account.enabled=false`、`agent_revenue.enabled=false`、`pilot.whitelist_only=true`、`billing.saas_fee=true`；
- 1 条 `tariff_version`：`fee_type=saas_day_fee`、`version=1`、`amount_fen=660`（6.6 元/有效营业日）、`ratio_bp=0`、`status=active`；
- 2 条 `pilot_whitelist`：首期城市与首期商户各 1 条 `active/enabled`，不预置 user 级白名单；
- 测试种子（`--test`）只创建 `TEST_` 前缀隔离数据，**严禁在生产环境执行 `--test`**。

首次种子成功后，建议从 `infra/.env.prod` 中**清空** `SEED_PLATFORM_ADMIN_PASSWORD` 与 `SEED_MERCHANT_ADMIN_PASSWORD`（对应身份已存在时 seed 不再需要密码；清空后避免初始密码长期留在环境文件中）。修改环境文件后执行一次 `docker compose ... up -d` 让容器环境同步。

### 1.6 启动全部服务并验收

```bash
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod up -d

# 容器健康 + 种子首期配置核验 + 经 Caddy HTTPS 的部署冒烟
bash infra/scripts/verify-seed.sh
bash infra/scripts/smoke-prod.sh
```

预期结果：

- `verify-seed.sh` 输出通过：1 平台 / 1 城市 / 1 商户 / 0 代理；6 项首期开关口径正确；`tariff_version=saas_day_fee` v1 active 660 分；城市+商户白名单各 1；无 `TEST_` 数据；平台名为配置值。
- `smoke-prod.sh` 输出检查通过：7 个容器 running（mysql/redis/api/admin-web/caddy 为 healthy，backup running），经 Caddy HTTPS（默认 `https://localhost`，容器内 `curl -k` 自签校验）：
  - `/healthz` → `{"status":"ok"}`
  - `/readyz` → `{"checks":{"db":"ok"},"status":"ok"}`
  - `/api/healthz` → `{"status":"ok"}`（验证 Caddy 剥离 `/api` 前缀）
  - `/` → 管理后台 HTML
- 查看服务日志确认为 JSON 结构化日志（api/worker）：

```bash
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod logs --tail=50 api worker
```

## 2. 升级流程

1. **获取新版本代码**并检查变更说明/环境变量增量；如模板新增变量，同步更新 `infra/.env.prod`（保持权限 600）。
2. **升级前备份**（无论是否涉及迁移都必须先有一份最新备份，便于回滚）：

```bash
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod run --rm backup /scripts/backup.sh
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod run --rm --entrypoint bash backup -lc 'ls -lh /backups | tail -5'
```

3. **构建新镜像**（建议使用新的 `IMAGE_TAG`，如 `2026-12-22-rc1`）：

```bash
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod build
```

4. **执行数据库迁移**（先迁移，后切换业务容器；迁移失败时不要继续启动新版本）：

```bash
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod run --rm api /app/migrate up
```

5. **滚动/重建业务容器并验收**：

```bash
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod up -d
bash infra/scripts/verify-seed.sh
bash infra/scripts/smoke-prod.sh
```

6. 观察 api/worker 日志与关键接口返回；如新版本需要新增种子（默认无需重复执行，seed 幂等），再执行 `run --rm api /app/seed --prod`。

> 若升级新增了破坏性/不可逆迁移，必须在上线前完成备份→独立库恢复演练（见 §5.4），并确认回滚方案。

## 3. 回滚流程

### 3.1 应用回滚（推荐优先）

保留上一版本镜像（同一 `IMAGE_TAG` 历史标签）与对应代码：

```bash
# 在 infra/.env.prod 中把 IMAGE_TAG 改为上一版本标签（例如 previous-release），然后：
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod up -d
bash infra/scripts/smoke-prod.sh
```

如上一版本镜像不在本机，用上一版本代码重新 `build` 同一标签后 `up -d`。

### 3.2 配置回滚

恢复升级前的 `infra/.env.prod`（例如 `cp infra/.env.prod.bak infra/.env.prod && chmod 600 infra/.env.prod`），然后：

```bash
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod up -d
bash infra/scripts/smoke-prod.sh
```

### 3.3 数据库回滚（谨慎）

优先走应用回滚；仅当新版本迁移造成数据/结构不兼容且无法前向修复时，才执行数据库回滚：

1. 先对当前状态另做一份备份（保留现场，见 §5.2）；
2. 停止写入流量（至少停止 api 与 worker）：

```bash
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod stop api worker
```

3. 使用升级前备份**原地恢复**（会重建业务库，必须显式确认，建议同时指定 `RESTORE_CONFIRM=yes`）：

```bash
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod \
  run --rm -e RESTORE_CONFIRM=yes -e RESTORE_DROP_EXISTING=1 \
  backup /scripts/restore.sh /backups/<升级前备份文件>.sql.gz
```

4. 启动服务并验收：

```bash
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod up -d
bash infra/scripts/verify-seed.sh
bash infra/scripts/smoke-prod.sh
```

5. 若数据库结构需回退到旧版本迁移，只有在确认旧版本代码兼容当前结构时才可执行 `migrate down <N>`；生产禁止未经审批的批量 down。无法确认时以备份恢复为准。

## 4. 紧急开关关闭（AC-16）

### 4.1 原则与可用入口

- **API 路径（当前版本可用，推荐用于脚本化应急操作）**：使用平台管理员（`platform_admin`，具备 `flag.manage` 权限）通过 `POST /api/v1/auth/login`（或 `/v1/auth/login`）获取 access token，再调用功能开关管理 API 执行紧急关闭/回滚。所有操作写 `feature_flag_history` 与 `audit_log`（禁止直接改数据库绕过审计与历史）。详细 API 步骤见 §4.2–§4.4。
- **管理后台 UI 路径（当前版本可用）**：`admin-web` 镜像已包含登录页、权限路由与功能开关页面，由 Caddy 在生产站点同源提供（前端以 `VITE_API_BASE_URL=/api` 调用同一套 `/v1` API）。操作入口：浏览器访问站点根地址（默认 `https://localhost/`，正式环境为 `SITE_ADDRESS`）→ `/login` 以平台管理员账号密码登录 → 进入运营总览 `/dashboard` → 左侧菜单「平台配置 → 功能开关」（`/feature-flags`）；页面支持开关列表、按作用域编辑/切换、紧急关闭（`killed`）、版本历史与回滚及试点白名单维护，变更原因必填并写入历史与审计。无平台管理员权限的账号不显示该菜单，直访 `/feature-flags` 会被前端权限守卫拦截并展示 403 `FORBIDDEN`（服务端同样返回 403）。
  - T24 验证（2026-12-22）：生产 compose 栈中 `admin-web` 容器 healthy，经 Caddy 访问 `/` 返回管理后台页面（`smoke-prod.sh` 通过）；同轮真实浏览器 E2E 管理后台 4/4 通过，覆盖登录与运营总览、渠道能力矩阵、功能开关切换/历史/紧急关闭与回滚、无权限账号菜单隐藏与 403。
- 紧急关闭（`killed=true`）在所有作用域中优先级最高，立即对所有租户/城市/商户生效，无需重启服务。
- 关闭 `trade.payment` / `content.publish` 遵循“**已购权益保留**”：
  - `trade.payment=false`：暂停新建支付/新下单（未开启无款试预约时 `POST /v1/bookings` 返回 403 `FEATURE_DISABLED`）；但现有订单查询（`GET /v1/bookings/{id}`、商户/平台订单列表等）、取消、退款、核销与核销码相关接口**不受影响**（服务端路由标记 `bypass_on_disable`）。
  - `content.publish=false`：暂停新建/提交分发任务（`POST /v1/distribution-tasks`、`POST .../submit` 返回 403 `FEATURE_DISABLED`）；已有任务查看、撤回、人工发布结果登记等权益动作不受影响。

### 4.2 平台管理员登录（T06 契约）

`POST /api/v1/auth/login`（Caddy 剥离 `/api` 前缀后转发 `POST /v1/auth/login`，公开接口）：

- 请求体（`provider=password`）：
  ```json
  {"provider":"password","username":"platform_admin","password":"<平台管理员密码>"}
  ```
- 成功响应 200：`access_token`（明文仅返回一次，session 表仅存 SHA-256）、`expires_at`（签发后 30 天，滑动续期）、`roles`（平台管理员含 `platform_admin` 与默认 `customer`）、`user`、`merchant_context`（平台管理员为 `null`）。
- 密码为首次执行 `seed --prod` 时 `SEED_PLATFORM_ADMIN_PASSWORD` 设置的初始密码（已在首次 seed 后从 env 清空，应由运维妥善保管；登录失败/账号不存在统一 401，连续失败与单 IP 限流见 `docs/api.md` §3.0）。
- 示例（在仓库根目录、通过 Caddy 容器内 curl；输出仅保存在 shell 变量，不要写入日志/聊天）：

```bash
TOKEN=$(docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod exec -T caddy \
  curl -fsSk --noproxy '*' --resolve localhost:443:127.0.0.1 \
  -X POST https://localhost/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"provider":"password","username":"platform_admin","password":"<平台管理员密码>"}' \
  | sed -n 's/.*"access_token":"\([^"]*\)".*/\1/p')
[ -n "$TOKEN" ] || { echo '登录失败，请检查管理员密码/接口返回'; exit 1; }
```

> 若使用正式域名，把 `--resolve localhost:443:127.0.0.1` 与 URL 中的 `localhost` 替换为实际站点主机与端口（如 `SITE_ADDRESS=https://df.example.com`，443 端口）；响应字段以 `docs/api.md` §3.0 与 `/api/v1/auth/login` 实际返回为准。

### 4.3 执行紧急关闭

```bash
# 紧急关闭支付（不删数据、可回滚；reason 记入审计；保存响应中的 id 与 version 供回滚）
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod exec -T caddy \
  curl -fsSk --noproxy '*' --resolve localhost:443:127.0.0.1 \
  -X POST https://localhost/api/v1/admin/feature-flags/kill \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"feature_key":"trade.payment","reason":"incident: pause new payments"}'

# 同理紧急关闭内容发布
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod exec -T caddy \
  curl -fsSk --noproxy '*' --resolve localhost:443:127.0.0.1 \
  -X POST https://localhost/api/v1/admin/feature-flags/kill \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"feature_key":"content.publish","reason":"incident: pause new publishing"}'
```

记下两个响应里的 `id` 与 `version`（用于 §4.4 回滚）。首期种子未创建 `trade.payment`/`content.publish` 开关时，首次 kill 会新建平台级开关（`enabled=false, killed=true, version=1`），并在历史中记录该键默认状态（`enabled=true, killed=false`）作为 `before_json`，因此可直接回滚恢复默认启用。

### 4.4 验证与恢复（回滚）

1. **验证关闭生效**：
   - 新动作被拦截：`POST /api/v1/bookings` 返回 403 `FEATURE_DISABLED`（`details.feature_key=trade.payment`）；`POST /api/v1/distribution-tasks` 返回 403 `FEATURE_DISABLED`（`details.feature_key=content.publish`）。
   - 已有权益仍可用：用已有订单验证 `GET /api/v1/bookings/{id}` 查询、`POST /api/v1/bookings/{id}/cancel`、`POST /api/v1/bookings/{id}/refund`、`POST /api/v1/bookings/{id}/redeem-token` + `POST /api/v1/merchant/redemptions` 均正常返回并完成业务状态（取消/退款由 worker 执行完成后订单为 `refunded`，核销为 `redeemed`）；`GET /api/v1/merchant/orders`、`GET /api/v1/admin/bookings` 列表正常。
   - 审计与历史：`feature_flag_history` 存在 `action=kill`，`audit_log` 存在 `feature_flag.kill`。
2. **回滚恢复**（管理后台可在「功能开关 → 版本历史与回滚」执行回滚并填写原因；以下为 API 步骤）：
   - 调用 `POST /api/v1/admin/feature-flags/{id}/rollback`，`version` 传入 **kill 响应返回的 `version`**（例如首次 kill 返回 version=1，则传 1），`reason` 说明恢复原因。
   - 预期响应 200：`enabled=true`、`version=kill_version+1`；数据库 `feature_flag` 对应行 `killed=0, enabled=1`；`feature_flag_history` 新增 `action=rollback`，`audit_log` 新增 `feature_flag.rollback`。
   - 示例：
     ```bash
     docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod exec -T caddy \
       curl -fsSk --noproxy '*' --resolve localhost:443:127.0.0.1 \
       -X POST https://localhost/api/v1/admin/feature-flags/<flag-id>/rollback \
       -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
       -d '{"version":<kill-version>,"reason":"incident resolved: restore default"}'
     ```
   - 恢复后验证：开关行 `enabled=1/killed=0`，新请求不再被 `FEATURE_DISABLED` 拦截（首期 `pilot.whitelist_only=true` 下未入白名单的顾客下单会按契约返回 403 `WHITELIST_REQUIRED`；无 `content.publish` 权限的顾客新建分发任务会返回 403 `FORBIDDEN`，均不再是 `FEATURE_DISABLED`）。

> 注意：`PUT /v1/admin/feature-flags` 用于显式修改开关启用值，但不会清除已有的 `killed=true`；紧急关闭后恢复请使用 rollback（或管理后台的回滚操作），不要用 PUT 尝试解除 kill。

### 4.5 本机生产栈应急演练记录（2026-12-22 返工验证）

在隔离生产 compose 栈（独立项目/卷/端口，临时 env 不入库）按 §4.2–§4.4 实际执行：

- `POST /api/v1/auth/login`（seed 平台管理员真实密码）返回 200，`roles=["platform_admin","customer"]`，取得 `access_token`；商户管理员与顾客密码登录同样 200。
- 调用 `POST /api/v1/admin/feature-flags/kill` 关闭 `trade.payment` 与 `content.publish`，均返回 200；数据库 `feature_flag`：`trade.payment`、`content.publish` 均 `enabled=0, killed=1, config_version=1`。
- 关闭状态下：`POST /api/v1/bookings` → 403 `FEATURE_DISABLED`（`trade.payment`）；`POST /api/v1/distribution-tasks` → 403 `FEATURE_DISABLED`（`content.publish`）。
- 关闭状态下已有订单：顾客订单详情 3 单均 200（`paid`/`paid`/`confirmed`），商户订单列表 total=3、平台订单列表 total=3；取消 → 200 `refund_pending`，worker 完成 → 订单 `refunded`/退款 `success`；商户退款 → 200 `refund_pending`，worker 完成 → 订单 `refunded`/退款 `success`；核销凭证 → 200，商户扫码核销 → 200，订单 `redeemed` 且核销记录 1 条。
- 回滚：对两开关按 kill 返回 `version=1` 调用 rollback，响应 200 `enabled=true, version=2`；数据库均 `enabled=1, killed=0, config_version=2`；回滚后新建订单/分发任务不再返回 `FEATURE_DISABLED`。`audit_log` 含 `feature_flag.kill`=2、`feature_flag.rollback`=2、`auth.login` 记录。
- 自动化回归：`TestT06Integration*`（登录/会话/绑定/限流/冻结）、`TestT05IntegrationWhitelistAndExternalLogin` 与 `TestT22EmergencyDisableKeepsExistingBookings`（含 rollback 断言）全部通过。

## 5. 备份与恢复

### 5.1 备份机制

- `backup` 服务使用 `mysql:8.0` 镜像，容器内循环执行 `/scripts/backup-loop.sh`：启动后立即执行首次备份，之后每隔 `BACKUP_INTERVAL_SECONDS`（默认 86400 秒 = 24 小时）执行一次；单次失败只记录日志，不中断循环。
- 备份文件写入命名卷 `backup_data` 的 `/backups`：`deliciousfood_YYYYMMDDTHHMMSSZ.sql.gz` 与同名 `.sha256`。
- 每次备份采用 `mysqldump --single-transaction --quick --skip-lock-tables --triggers --no-tablespaces --set-gtid-purged=OFF --default-character-set=utf8mb4` + `gzip -9`，写临时文件校验 gzip 后原子改名，并生成 sha256 摘要。
- 默认保留 `BACKUP_RETENTION_DAYS=7` 天，清理超期备份（按文件名匹配数据库名）。
- **异机/异地副本**：备份卷在容器/本机磁盘上，需由运维另行将备份文件拷贝到站外存储（如对象存储）。可用：
  ```bash
  docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod cp backup:/backups/<file>.sql.gz ./
  docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod cp backup:/backups/<file>.sql.gz.sha256 ./
  ```
- 首次部署顺序（§1.4）确保备份容器在迁移/种子完成后才启动，避免生成空库备份。若手工提前启动全部服务，首次备份可能对应空库；执行一次手动备份覆盖即可。

### 5.2 手动立即备份

```bash
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod run --rm backup /scripts/backup.sh
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod run --rm --entrypoint bash backup -lc 'ls -lh /backups'
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod logs --tail=50 backup
```

### 5.3 恢复步骤（原地恢复）

**恢复前检查**：确认备份文件完整性（脚本自动做 gzip 与 `.sha256` 校验，任何失败都不会改动数据库）；原地恢复会重建目标库，务必确认维护窗口与当前现场备份。

```bash
# 1) 停止业务写入
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod stop api worker

# 2) 选备份文件并原地恢复（会 DROP 并重建业务库）
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod \
  run --rm -e RESTORE_CONFIRM=yes -e RESTORE_DROP_EXISTING=1 \
  backup /scripts/restore.sh /backups/<file>.sql.gz

# 3) 启动并验收
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod up -d
bash infra/scripts/verify-seed.sh
bash infra/scripts/smoke-prod.sh
```

安全保护（脚本内置）：

- 目标库等于业务库 `MYSQL_DATABASE` 时必须 `RESTORE_CONFIRM=yes`，否则拒绝；
- 目标库已存在且含表时，必须 `RESTORE_DROP_EXISTING=1`（需 root 凭据重建）或 `RESTORE_CONFIRM=yes`（覆盖导入），否则拒绝；
- gzip 或 sha256 校验失败时直接退出，不会删库/建表；
- 导入完成后自动检查表数量及关键数据（platform/city/merchant/user/feature_flag/tariff_660）可查询。

### 5.4 备份→恢复演练（独立库，不影响业务库）

建议每次重大变更前或按周演练。演练恢复到独立数据库（例如 `deliciousfood_restore`），验证后可保留或删除：

```bash
# 1) 取当前最新备份（可先手动备份一份）
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod run --rm backup /scripts/backup.sh
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod run --rm --entrypoint bash backup -lc 'ls -lt /backups | head -5'

# 2) 恢复到独立库（会重建该演练库；需 root 凭据创建库）
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod \
  run --rm -e RESTORE_DATABASE=deliciousfood_restore -e RESTORE_DROP_EXISTING=1 \
  backup /scripts/restore.sh /backups/<file>.sql.gz

# 3) 校验恢复库数据可查询、数量与首期口径一致
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod exec -T mysql sh -c \
  'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -h127.0.0.1 -uroot --default-character-set=utf8mb4 -N -B -e "
   SELECT (SELECT COUNT(*) FROM deliciousfood_restore.platform),
          (SELECT COUNT(*) FROM deliciousfood_restore.city),
          (SELECT COUNT(*) FROM deliciousfood_restore.merchant),
          (SELECT COUNT(*) FROM deliciousfood_restore.agent),
          (SELECT COUNT(*) FROM deliciousfood_restore.feature_flag),
          (SELECT COUNT(*) FROM deliciousfood_restore.tariff_version WHERE fee_type=\"saas_day_fee\" AND version=1 AND status=\"active\" AND amount_fen=660),
          (SELECT COUNT(*) FROM deliciousfood_restore.pilot_whitelist),
          (SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA=\"deliciousfood_restore\");
  "'
# 预期：1 1 1 0 6 1 2 55
```

恢复演练安全校验（可定期抽查）：

- 不带 `RESTORE_CONFIRM=yes` 对业务库执行 → 拒绝；
- 对已有表的独立库不带 `RESTORE_DROP_EXISTING=1`/`RESTORE_CONFIRM=yes` → 拒绝；
- 篡改 `.sha256` → 在创建/重建目标库前失败，不产生目标库。

**演练记录（2026-12-22，T22 本机演练）**：

- 环境：生产 compose 独立项目 `deliciousfood-t22-drill`，容器镜像 `mysql:8.0`（8.0.46）、`redis:7-alpine`、`deliciousfood-api:t22-drill`、`deliciousfood-admin-web:t22-drill`、`deliciousfood-caddy:t22-drill`。
- 空卷干净启动：按 §1.4 顺序先 `up -d mysql redis` → `migrate up` → `seed --prod` ×2 → `up -d`；`verify-seed.sh`、`smoke-prod.sh` 全部通过；api/worker 日志为 JSON 且 worker 无错误；backup 容器首份备份在种子后生成（24K）。
- 备份：`/backups/deliciousfood_20261222T155501Z.sql.gz`（24K，sha256 `0589d498...ac7011`）；`backup_data` 卷可见同名 `.sha256`。
- 恢复独立库：`RESTORE_DATABASE=deliciousfood_restore RESTORE_DROP_EXISTING=1` → 校验通过，表数 55，platform=1、city=1、merchant=1、agent=0、feature_flag=6、tariff_660=1、pilot_whitelist=2，触发器 2 个，平台名“夜宵共创”。
- 安全保护：原地恢复无确认、已有表目标库无确认/重建、sha256 篡改三种场景均正确拒绝，且篡改场景未创建目标库。
- 兼容性处理：MySQL 8.0.46 的 `SHOW CREATE TRIGGER` 对 `trg_audit_log_no_update` 返回带结尾分号的 body，导致 `mysqldump` 生成 `...; */;;`；`restore.sh` 在导入流中仅移除 `/*!50003 TRIGGER ... */` 注释内紧邻 `*/;;` 的结尾分号（不改变语义），恢复后触发器数量为 2。

## 6. 日常监控与故障排查

### 6.1 健康检查与日志

```bash
# 查看容器状态与健康
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod ps

# 结构化 JSON 日志（api / worker 输出到 stdout，slog JSON）
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod logs -f --tail=100 api worker

# 逐行校验 JSON（去除 compose 服务名前缀与颜色；任何一行非 JSON 或含 ANSI 即失败）
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod logs --no-color --no-log-prefix api | jq -e .
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod logs --no-color --no-log-prefix worker | jq -e .
# 等价的容器原始 stdout/stderr 校验
docker logs "$(docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod ps -q api)" 2>&1 | jq -e .

# 冒烟（容器运行状态 + Caddy HTTPS 边缘健康检查）
bash infra/scripts/smoke-prod.sh

# 种子/首期配置巡检
bash infra/scripts/verify-seed.sh
```

- 日志 JSON 约定：`api` / `worker` 的应用日志与 GORM/数据库日志均经 `slog.NewJSONHandler` 输出到 stdout；`internal/platform/db` 使用 `logger.NewSlogLogger`（参数化 SQL，不记录查询参数值；错误/慢查询/`record not found` 均为带 `trace` 字段的 JSON 行），无 ANSI 颜色转义。`docker compose logs` 默认添加的 `api-1  | ` 服务名前缀由 compose 生成，不属于容器日志；逐行 JSON 校验请加 `--no-log-prefix` 或使用 `docker logs`。

- API 容器健康检查：容器内 `GET http://127.0.0.1:8080/healthz`；就绪探针 `/readyz` 校验 MySQL（返回 503 表示依赖异常）。
- 管理后台容器健康检查：`GET http://127.0.0.1/healthz`（Nginx 返回 `{"status":"ok"}`）。
- Caddy 健康检查：管理 API `http://127.0.0.1:2019/config/`。
- 备份容器：running 即可；通过 `logs backup` 确认每日 `[backup] 完成` 输出及清理数量。

### 6.2 常见问题

| 现象 | 排查与处理 |
|---|---|
| 启动时报配置校验失败：`JWT_SECRET`/`SESSION_SECRET` 使用占位值或 `PAYMENT_PROVIDER=mock` | 修改 `infra/.env.prod` 为真实强随机值与生产支付方式；不能绕过生产校验 |
| `smoke-prod.sh` 提示仍含 `change-me` | 按提示变量清理 `infra/.env.prod` 中残留占位值 |
| 迁移/种子连接数据库失败 | 先确认 `mysql` 容器 healthy；确认 `DATABASE_URL` 与 `MYSQL_*` 一致、密码为 URL 安全字符 |
| Worker 日志出现 `Table ... doesn't exist` | 尚未执行迁移或启动顺序反了；先执行 `run --rm api /app/migrate up`，再 `up -d`（见 §1.4） |
| Caddy 无法访问 API / 管理后台 | 查看 `logs caddy`、`logs api`、`logs admin-web`；确认 `${DC} ps` 各服务 healthy；确认 `SITE_ADDRESS` 与证书方式；本机自签需 `-k` |
| 镜像构建 `go mod download` 超时 | 在 `infra/.env.prod` 设置可用 `GOPROXY`（如 `https://goproxy.cn,direct` 或内网代理）后重试 `build` |
| 恢复导入报触发器语法错误（`near ' */'`） | 使用本仓库 `restore.sh`（已包含 MySQL 8.0.46 触发器注释兼容处理）；不要手工裸 `gunzip | mysql` 导入旧脚本生成的 dump |
| 本地对象存储文件丢失/备份未覆盖 | `backup.sh` 只备份 MySQL；`BLOB_STORE=local` 时需同时备份 `blobs_data` 卷或改用 `BLOB_STORE=s3` |
| 磁盘被备份占满 | 调整 `BACKUP_RETENTION_DAYS`，清理多余备份；转移异机副本后按需归档 |
| 备份容器启动过早出现空备份 | 按 §1.4 顺序（先迁移/种子再启动全量服务）；执行 §5.2 手动备份一次 |

### 6.3 关闭/维护

```bash
# 停止所有容器（保留数据卷）
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod down

# 仅停止业务写入（例如维护窗口）
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod stop api worker

# 注意：down -v 会删除所有数据卷（含 MySQL 与备份），生产禁止随意执行
```

## 7. 安全与合规要点

- `infra/.env.prod` 权限 600、已 gitignore；禁止提交真实密码/密钥；模板与仓库内不得出现真实凭据。
- 生产 API/Worker 以非 root 用户（uid 10001）运行；MySQL/Redis/Caddy 管理端/内部服务不映射宿主机端口，仅 Caddy 暴露 HTTP/HTTPS。
- 数据库只保存凭据引用字段（如渠道 `credential_ref`），不存明文密钥；初始管理员密码只在种子时以 bcrypt 摘要写入，明文不落库、不写日志。
- 对外仅开放 Caddy HTTPS；使用真实域名时由 Caddy 自动申请/续期证书；HTTP 默认重定向/由站点地址控制。
- 日志脱敏由服务端统一处理，禁止在排查时把包含 token/手机号/密码的日志原文粘贴到工单或聊天中。
- 生产种子禁止执行 `--test`；验收/演练所需 `TEST_` 数据仅存在于隔离测试环境。
