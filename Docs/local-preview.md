# 容器化验收预览（本机 + Tailscale 内网，I74-182）

> 基线：PR #24 集成分支 `feat/i74-102-full-integration-acceptance`（已验收头 `ce0835f`，含 D-01/D-02）。
> 定位：本机/Tailscale 内网验收预览环境交付（容器化、daemon 托管、隔离测试数据），**不扩大业务功能、不作生产发布**。
> 生产部署仍以 `infra/docker-compose.prod.yml` 与 `docs/runbook.md` 为准。

## 1. 组成与拓扑

`.multica/environments.toml` 声明环境 `local-preview`，由 Multica daemon 托管运行
`infra/docker-compose.preview.yml`（隔离 compose 项目 `df-preview-<checkout-hash>` 与独立数据卷）：

| 服务 | 镜像/构建 | 说明 |
|---|---|---|
| `mysql` | `mysql:8.0` | 预览独立 MySQL（不映射宿主机端口，仅 compose 内网） |
| `redis` | `redis:7-alpine` | 预览独立 Redis |
| `api` | `infra/Dockerfile.api` | Go API（Gin），`/healthz` `/readyz` `/v1/*` `/media/*` |
| `worker` | `infra/Dockerfile.api` | 后台任务（outbox/待支付超时/计费等） |
| `admin-web` | `infra/Dockerfile.admin-web` | 运营后台（React + AntD），Nginx 静态托管 |
| `h5-web` | `infra/Dockerfile.h5-web` + `infra/nginx.h5.conf` | **H5 顾客端/商户端**（Taro H5 构建产物），Nginx 托管并反代 `/api`、`/v1`、`/media` 到 `api` |
| `caddy` | `infra/Dockerfile.caddy` + `infra/Caddyfile` | 运营后台/API 反向代理（本预览用 HTTP，避免本机自签证书） |
| `fixture-refresh` | `mysql:8.0` + `infra/scripts/preview-refresh-loop.sh` + `infra/mysql/preview-refresh-fixture-times.sql` | 每 15 分钟刷新 `TEST_` 夹具场次/时段时间窗，保证 24h TTL 内始终可预约（只更新时间，不改库存/订单） |

端口（由 Multica 动态分配）：

- 容器发布仅监听 `127.0.0.1`（不对公网/LAN 暴露）：
  - `MULTICA_PORT`：运营后台/API 边缘（`/api/*`、`/v1/*`、`/healthz`、`/readyz` 经 Caddy 到 API）；
  - `MULTICA_PORT + 1`：H5 顾客端/商户端（`/api/*` 经 Nginx 到 API）。
- Tailscale 内网入口（检测到本机 Tailscale IPv4 时自动启用）：
  - `http://<tailnet-ip>:$MULTICA_PORT/`（运营后台 + 同源 API）；
  - `http://<tailnet-ip>:$((MULTICA_PORT + 1))/`（H5 顾客端/商户端 + 同源 `/api`）。
- 除容器外，`preview-start.sh` 会在同一 Multica environment 进程组内启动宿主机侧轻量 TCP 入口转发
  `infra/scripts/preview-tailnet-proxy.py`（不是新的应用服务，全部应用服务仍在容器中）：
  - 仅绑定本机当前 Tailscale IPv4（`100.64.0.0/10`），绝不绑定 `0.0.0.0`/LAN/公网；
  - 将 Tailscale IP 上的两个预览端口原样转发到 `127.0.0.1` 上的同端口容器入口（保留 Host 等 HTTP 头）；
  - **不调用 `tailscale serve` / `tailscale funnel`，不修改现有 Serve 路由、ACL 或账户权限**；
  - 进程退出即释放 Tailscale 地址上的监听端口，不产生持久路由。

`localhost` 地址仅能在运行环境的这台机器上打开；Tailscale 地址仅 tailnet 内设备可达。
Tailscale 未连接时启动脚本会记录警告并回退为仅 `localhost` 入口，连接后重启环境即可。

## 2. 启动、停止与重启

环境由 daemon 托管，**本轮结束后仍继续运行**，直到 TTL（24h）到期或被停止：

```bash
multica env list --output json          # 查看环境名、URL、TTL/到期时间、日志路径
multica env start local-preview         # 启动（已运行则复用）
multica env stop local-preview          # 停止容器与网络（保留数据卷与运行期配置）
# 再次 multica env start local-preview 即可在保留数据的基础上重启
```

- `start` 脚本：`infra/scripts/preview-start.sh`（生成/复用 `.multica/preview-<env>.env` 随机密钥、构建镜像、迁移、写入隔离种子与夹具、启动 Tailscale 入口转发、预置分享卡入口、前台 `docker compose up` 保持运行）。
- `stop` 脚本：`infra/scripts/preview-stop.sh`（先停止本预览的 Tailscale 入口转发，再 `docker compose down --remove-orphans`，**不加 `-v`，不删除数据卷**）。
- 验收信息文件 `.multica/preview-<env>.info`（权限 600，含测试分享令牌，不打印到日志）：`tailnet_enabled`、`tailnet_ip`、`admin_url`、`h5_url`、`h5_customer_url`、`h5_merchant_url`、`admin_local_url`、`h5_local_url`、`share_landing_url`、`merchant_id`、`share_token`。
- 运行日志：Multica issue 侧栏 **Environments** 面板打开 `local-preview` 的日志（daemon 记录最近 500 行），或查看 `multica env list` 返回的 `log_path`。
- 彻底重置（会删除预览数据卷，需先 `multica env stop local-preview`）：删除 `.multica/preview-local-preview.env`、`.multica/preview-local-preview.info`、`.multica/preview-local-preview.tailnet.pid`，并移除 compose 项目 `df-preview-<hash>` 的命名卷；不影响既有 `deliciousfood-dev` 容器与数据卷。

### Tailscale 入口的清理与到期行为

- **正常停止/重启**：`multica env stop local-preview` 会先根据 `.multica/preview-<env>.tailnet.pid` 校验命令行确为 `preview-tailnet-proxy.py` 后终止该进程并删除 PID 文件，再停止容器；Tailscale 地址上的预览端口随即释放。
- **TTL 到期**：daemon 停止环境时会向整个 environment 进程组发送 `SIGTERM`/`SIGKILL`；转发进程与前台 `docker compose up` 同属该进程组，进程退出后监听端口释放。本方案**没有写入任何 Tailscale Serve/Funnel 配置**，因此不存在预览到期后仍保留、误指后续复用端口服务的持久路由。
- **手动核验/兜底**（如怀疑有残留）：
  - `pgrep -fl preview-tailnet-proxy.py` 确认无本预览转发进程；
  - `lsof -nP -iTCP:41000 -iTCP:41001` 确认 Tailscale IP 上无残留监听（端口按实际 `MULTICA_PORT` 替换）；
  - `tailscale serve status` 应保持原来的空配置/既有路由，本预览不会改动它；如确有本预览遗留的转发进程，按 PID `kill <pid>` 即可。
  - **不要执行 `tailscale serve reset`**：它会清除机器上其他已有 Serve 路由，与本预览无关且不应触达。

## 3. 验收数据（仅 `TEST_` 隔离数据，非生产数据）

启动脚本在**预览独立数据库**内依次执行：

1. `/app/migrate up`：迁移至 schema version 9；
2. `/app/seed --prod`：仅写入首期基线配置（平台/城市/商户占位行、6 个首期开关、660 分费率 v1、城市/商户白名单）——隔离预览库使用，不是生产数据；
3. `/app/seed --test`：写入 `TEST_` 前缀隔离租户与测试账号（`TEST_platform_admin`、`TEST_merchant_owner`）；
4. 导入仓库既有测试夹具 `apps/miniapp/tests/integration/fixtures/test-customer.sql` 与 `t12-customer-flow.sql`：
   - `TEST_customer` 顾客账号；
   - `TEST_MERCHANT` 商户、`TEST_主流程夜宵场` / `TEST_地点变更夜宵场` 营业场次（启动时及之后每 15 分钟按当前时间刷新场次/时段时间窗，保证 24h 预览期内始终未开始、可预约；只更新时间，不改菜单库存/售罄与订单）；
   - 菜品/菜单项（可售、售罄、限量）与时段（含可售与已满时段）。
5. 预置一张 `TEST_主流程夜宵场` 分享卡，导出 H5 顾客端分享入口链接（写入 `.multica/preview-<env>.info`，含访问令牌，权限 600，不打印到日志、不入库）。启用 Tailscale 时，`PUBLIC_BASE_URL` 使用 `http://<tailnet-ip>:$MULTICA_PORT`，因此 API 返回的分享卡 `landing_url` / `image_url` 与 H5 分享入口均使用实际 Tailscale 地址，不包含 `localhost`/`127.0.0.1`；H5 页面内“复制分享链接”使用当前浏览器 `window.location.origin`，从 Tailscale H5 地址访问时同样生成 Tailscale 链接。

测试角色账号（仅限本机/Tailscale 隔离预览使用的公开测试凭据，非生产密钥；同时见 `e2e/README.md`）：

| 角色 | 账号 | 测试密码 | 用途 |
|---|---|---|---|
| 平台运营 | `TEST_platform_admin` | `TEST_Platform#Passw0rd` | 运营后台登录（平台管理/开关/审核/账单等） |
| 商户老板 | `TEST_merchant_owner` | `TEST_Merchant#Passw0rd` | H5 商户端登录（商户工作台 `TEST_MERCHANT`） |
| 顾客 | `TEST_customer` | `TEST_Customer#Passw0rd` | H5 顾客端登录（分享卡浏览→预约→Mock 支付） |

> 运行时随机数据库/Redis/JWT/会话/Mock 支付密钥由 `preview-start.sh` 生成于 `.multica/preview-<env>.env`（权限 600，已 gitignore）；不提交、不打印到日志/评论。

## 4. 明确标记的 Mock / 降级项

| 项 | 预览配置 | 说明 |
|---|---|---|
| 支付 | `PAYMENT_PROVIDER=mock` | 支付步骤展示 **Mock 支付**（`/v1/payments/{id}/mock-confirm`）；`/v1/channels` 中 `mock` 渠道能力标记 `sandbox`；**不是真实支付** |
| 微信登录/支付 | 未配置 `WECHAT_*` | `/v1/channels` 中 `wechat` 的 `login`/`payment`/`refund` 为 `unauthorized`；**不宣称微信真机扫码或真实支付可用** |
| AI 助手 | `AI_PROVIDER` 为空 | `/v1/ai/status` 返回 `status=degraded`、`reason=provider_not_configured`；页面按降级提示 |
| 外部渠道 | 首期开关 `channel.external=false` 等 | 渠道矩阵只读展示能力与未授权原因 |
| 环境类型 | `APP_ENV=test` | 仅用于本机验收预览；生产配置会拒绝 `PAYMENT_PROVIDER=mock` 与占位密钥 |

## 5. 最短验收步骤（MacPro 通过 Tailscale 或 Mac mini 本机浏览器）

入口信息以 `.multica/preview-<env>.info` 与交付评论为准（`admin_url`、`h5_customer_url`、`h5_merchant_url`）。
启用 Tailscale 时，这些地址均为实际 Tailscale IPv4 地址（`http://<tailnet-ip>:<port>/...`）；
MacPro 需已登录同一 tailnet 且 Tailscale 在线；`admin_local_url` / `h5_local_url` 的 `localhost` 仅在 Mac mini 本机可用。

1. **运营后台**：打开 `admin_url` → 登录 `TEST_platform_admin` / `TEST_Platform#Passw0rd` → 应进入运营总览，可查看功能开关、城市/商户、账单、审核等菜单；首期关闭的城市代理/外部渠道能力按开关隐藏或提示。
2. **H5 顾客端**：打开 `h5_customer_url`（分享卡落地页）→ 应看到 `TEST_MERCHANT`、`TEST_主流程夜宵场`、菜单/售罄提示 → 点击登录并输入 `TEST_customer` / `TEST_Customer#Passw0rd` → 进入预约 → 选时段与 `TEST_招牌烤串` → 确认规则（20% 订金，88.00 元 / 订金 17.60 元 / 尾款 70.40 元）→ 提交 → **Mock 支付**确认 → 预订成功 → 我的预约可见订单。
3. **H5 商户端**：打开 `h5_merchant_url` → 登录 `TEST_merchant_owner` / `TEST_Merchant#Passw0rd` → 工作台/账单（展示 **6.60 元 / 有效营业日 = 660 分**、`saas_day_fee`；工作台看板若返回 501 会显示降级提示）→ 订单管理确认顾客订单 → 核销页输入订单号或核销凭证核销 → 重复核销提示 `ALREADY_REDEEMED`。
4. **自动化冒烟**（仓库根目录，读取信息文件执行真实 HTTP 检查，启用 Tailscale 时全程走 Tailscale 地址）：

```bash
python3 infra/scripts/preview-smoke.py local-preview
```

应输出全部 26 项 `PASS`：入口地址为实际 Tailscale 地址（非 localhost）、运营后台/H5 健康检查与首屏静态资源经 Tailscale 地址 HTTP 200、三角色登录、分享卡 API `landing_url`/H5 分享入口使用 Tailscale 地址且可经 H5 入口解析、顾客预订→Mock 支付→商户确认→核销→重复核销 409、AI 降级、Mock/微信渠道标记；脚本不打印密码与令牌。

5. **Tailscale 转发单元测试**（不依赖 Tailscale 在线，使用 `127.0.0.1` 临时端口）：

```bash
python3 -m unittest discover -s infra/scripts/tests -p 'test_preview_tailnet_proxy.py' -v
```

应 5 项全部 `OK`：GET 路径/请求头与 POST 正文透明转发、8 路并发连接、拒绝 `0.0.0.0` 通配绑定、SIGTERM 后释放监听端口。

6. **Tailscale 入口边界核验**（在 Mac mini 上）：确认监听仅出现在 Tailscale IPv4 与 `127.0.0.1`，没有 `0.0.0.0` 暴露：
   `lsof -nP -iTCP:$MULTICA_PORT -iTCP:$((MULTICA_PORT + 1))`（示例端口 `41000` / `41001`）。

## 6. 限制与未验证范围

- Tailscale 入口仅对同一 tailnet 内在线设备可达；本预览未启用公网 Funnel、未改 tailnet ACL/账户权限、未做 LAN/防火墙端口映射。本机自测可经本机 Tailscale IP 验证入口与业务链路；**MacPro 上的真实跨机浏览器访问仍需在 MacPro 打开上述 Tailscale 地址确认**（若节点离线或无法远程操作，交付评论会明确区分本机代理验证与待用户跨机验证）。
- Tailscale IP 变化后需重启环境以重新生成信息文件与转发监听；`localhost` 入口仍只在运行本环境的机器可打开。
- 未配置真实微信 AppID、HTTPS 域名、微信支付商户号/APIv3 密钥：**手机微信扫码、真实微信登录与真实支付未验证且不可用**。
- H5 为 Taro H5 构建；微信开发者工具真机/模拟器验收需要在具备正式 AppID 后另行构建导入（`pnpm --filter miniapp build:weapp`，产物 `apps/miniapp/dist/weapp`，导入 `apps/miniapp` 目录；当前 `project.config.json` AppID 为占位 `touristappid`）。
- 预览编排不含生产备份循环、真实对象存储（使用本地卷 `blobs_data`）与生产 HTTPS/TLS 边缘；这些按生产部署 runbook 另行验证。
- 本预览未修改任何业务代码与 OpenAPI 契约，仅新增本地预览编排/脚本/文档与 `.multica/environments.toml`。
