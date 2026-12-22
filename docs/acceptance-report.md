# T24 全量集成验收报告（I74-102，当前版本）

> 任务：T24 / I74-102（测试工程师 QA）
> 分支：`feat/i74-102-full-integration-acceptance`，复验基线 `795db22`（已合入链：T19 `b0e186d`、T21 `b270f0c`、T22 `5e486fc`、I74-111 `a6c8a9d`、T23 `150fe48`；D-01 修复 `c584cab`/合并 `dcbf096`、D-02 修复 `4ba19fa`/合并 `795db22`）
> 日期：2026-12-23（CST）/ 2026-12-22（UTC 执行日志）
> 需求基线：I74-73《产品需求与验收标准基线》、I74-74《系统架构设计 v0.1》§4.5/§7/§10
> 口径：SaaS 服务费 **6.6 元/有效营业日 = 660 分**（`fee_type=saas_day_fee`）；产品名占位“夜宵共创”；所有测试数据仅使用 `TEST_` 前缀或独立测试库；部署、迁移、seed、备份恢复全部在 T22 容器化栈内执行。

---

## 1. 验收结论

**结论：通过（测试验收通过，无未解决的 P0/P1 缺陷；最终用户验收仍由 imalvingao 确认，不由 QA 代替）。**

主要原因：

1. **D-01（P1，核销凭证 H5 输入被截断）已修复并复核通过**：修复分支 `fix/i74-128-redeem-token-input`（`c584cab`，I74-128）为 `FieldInput` 增加可控 `maxLength` 透传，核销配置 `REDEEM_CODE_MAX_LENGTH=2048` 并同时覆盖 `redeem` 页与 `orders` 页输入；组件测试新增 145 字符凭证回归。合入后重新构建 H5，全量 Playwright E2E 的真实浏览器用例「商户输入核销凭证 redeem_token 应能完整提交并核销」通过，**E2E 12/12 PASS**。
2. **D-02（P3，runbook 管理后台说明过时）已修复并复核通过**：修复分支 `fix/i74-129-runbook-admin-web`（`4ba19fa`，I74-129）更新 `docs/runbook.md` §4.1 与 `docs/deployment.md`，明确当前 `admin-web` 镜像已包含登录页、权限路由与功能开关 UI 路径，并补充 T24 容器化验证记录；与 T24 实际镜像及浏览器验收一致。
3. **全量复验通过**：Go 验收脚本 **22/22 PASS**（AC-01~AC-16）；Playwright 12 个用例 **12 PASS / 0 FAIL / 0 SKIP**（admin-web 4/4、h5-customer 3/3、h5-merchant 5/5）；前端 lint/typecheck/单元测试（428 个用例）/构建全通过；T22 容器化生产栈在隔离项目 `df-t24-verify` 中完成镜像构建、7 容器启动、迁移（9，dirty=false）、生产 seed（18 条）、首期配置核验、HTTPS 冒烟、备份/恢复演练、应急关闭 `trade.payment` 与回滚、AI 降级 Worker 链路、渠道只读/外部写拦截验证。
4. **状态区分（如实报告）**：
   - **开发完成**：T01–T23 交付链与 D-01（I74-128）、D-02（I74-129）修复均已合入本分支；首期容器化部署与各模块实现可运行。
   - **测试通过**：本轮全部自动化验收与生产栈关键回归已实际执行并通过，D-01/D-02 已闭环；无未解决 P0/P1 缺陷。仍保留的非阻塞观察项/限制见 §5.1、§6.2。
   - **待用户验收**：最终验收由 imalvingao 确认，不由 QA 代替；正式对外收款前还需配置真实微信支付参数（当前按安全口径未配置，生产拒绝 mock）、正式域名/TLS、生产初始密码清理等上线前置事项，见 §7。

---

## 2. 测试范围、版本与环境

### 2.1 范围

| 项 | 内容 |
| --- | --- |
| 验收标准 | AC-01 ~ AC-16（需求与架构 §7.2/§10），重点 AC-04、AC-06、AC-07、AC-08、AC-11、AC-13、AC-14、AC-15、AC-16 |
| 联调场景 | 平台/商户/顾客三岗位：开关注册与应急关闭、白名单、审核/对账、账单与 tariff、AI 降级、渠道只读；顾客浏览→预订→订金→核销→评价/共创/分享；商户复制菜单→发布→备单→核销→地点变更/取消→退款→看板 |
| 首期配置 | 1 平台 / 1 城市 / 1 商户 / 0 代理；`city_agent.enabled=false`、`channel.external=false`、`city_official_account.enabled=false`、`agent_revenue.enabled=false`、`pilot.whitelist_only=true`、`billing.saas_fee=true` |
| 被测实现 | `services/api`、`apps/miniapp`（H5/weapp）、`apps/admin-web`、`packages/api-client`、`infra/`（Docker Compose 生产栈与脚本）、`docs/`、`e2e/`、`services/api/tests/acceptance/` |
| 交付物 | 本报告 T24 章节、缺陷清单与回归结果、首期上线检查清单；`e2e/README.md` 与验收脚本基线适配；PR 到 `main` |

### 2.2 版本与环境

| 项 | 值 |
| --- | --- |
| 分支 / 基线 | `feat/i74-102-full-integration-acceptance` / 复验基线 `795db22`（包含 T19 `b0e186d`、T21 `b270f0c`、T22 `5e486fc`、I74-111 `a6c8a9d`、T23 `150fe48`、D-01 `c584cab`、D-02 `4ba19fa`） |
| 迁移 | `services/api/migrations/0001`–`0009`；与 T22 分支 `origin/feat/i74-100-prod-deploy-backup-seed` 对比无差异，本轮未修改任何已合并迁移 |
| Go | go1.23.12 darwin/arm64 |
| Node / pnpm | node v26.15.0 / pnpm 10.28.2；Playwright 1.66.1（Chromium 完整版 `channel: chromium`） |
| 测试 MySQL | 8.0.40（127.0.0.1:13306），Go 验收库 `deliciousfood_test`；E2E 独立库 `deliciousfood_t24_e2e`（仅 `TEST_` 数据） |
| 生产栈验证 | Docker Engine 29.5.2 / Compose v5.8.1；隔离项目 `df-t24-verify`；镜像标签 `t24-verify`；临时 env `infra/.env.t24` 验证后已删除，未入库；服务全部为容器（mysql/redis/api/worker/admin-web/caddy/backup） |
| 验证方式 | 宿主机仅使用 Docker CLI/Compose 驱动容器；迁移/seed/校验/备份/恢复均通过 `docker compose ... run --rm` 在容器内执行；未启动任何宿主机 Go/Node/MySQL/Redis/代理服务 |

### 2.3 实际执行的测试命令与结果

```bash
# 1) Go 验收（复验 22/22 PASS，10.267s）
cd services/api
TEST_ACCEPTANCE_DATABASE_URL='deliciousfood:deliciousfood@tcp(127.0.0.1:13306)/deliciousfood_test?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true' \
  go test -count=1 -p 1 -v ./tests/acceptance/...

# 2) 前端静态检查、单元测试与构建（全部 PASS）
pnpm install --frozen-lockfile
pnpm run lint && pnpm run typecheck && pnpm run test
pnpm run build   # admin-web + miniapp build:weapp + build:h5

# 3) E2E（复验 12 用例：12 PASS / 0 FAIL / 0 SKIP）
# 隔离库 deliciousfood_t24_e2e 已 migrate up + seed --prod + seed --test + 导入 test-customer.sql / t12-customer-flow.sql
# 夹具含中文 TEST_ 标题，导入时须使用 --default-character-set=utf8mb4（否则 CLI 按 latin1 导入导致页面乱码）
pnpm exec playwright test -c e2e/playwright.config.ts

# 4) 容器化生产栈（隔离项目，验证后 down -v 清理）
docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.t24 build
docker compose ... up -d mysql redis
docker compose ... run --rm api /app/migrate up          # schema version: 9 dirty=false（重复执行幂等）
docker compose ... run --rm api /app/seed --prod         # 首次新建 18 条；重复 新建 0 / 已存在 18
docker compose ... up -d                                 # 7 容器 running，mysql/redis/api/admin-web/caddy healthy
bash infra/scripts/verify-seed.sh infra/docker-compose.prod.yml infra/.env.t24
bash infra/scripts/smoke-prod.sh infra/docker-compose.prod.yml infra/.env.t24
docker compose ... run --rm backup /scripts/backup.sh
docker compose ... run --rm backup /scripts/restore.sh /backups/<file>.sql.gz  # 未确认原地恢复被拒绝
docker compose ... run --rm -e RESTORE_DATABASE=deliciousfood_restore -e RESTORE_DROP_EXISTING=1 backup /scripts/restore.sh /backups/<file>.sql.gz
```

---

## 3. 需求覆盖矩阵

> 状态：PASS = 实际执行通过；FAIL = 实际执行失败并登记缺陷；BLOCKED = 因环境/交付阻塞未验证；未执行 = 本轮未单独执行。浏览器用例与 Go 验收互补，未把 BLOCKED/SKIP 计为通过。

| AC | 验收标准/检查点 | 实际结果 | 状态 | 证据 |
| --- | --- | --- | --- | --- |
| AC-01 | 四层组织、多城市/同城多商户隔离、跨商户交易 | Go `TestAC01_MultiCityOrgIsolationAndCrossMerchantConsumption` PASS；生产栈 1 平台/1 城市/1 商户 | PASS | Go 验收 22/22 日志；`verify-seed` 输出 |
| AC-02 | 城市代理授权与 `city_agent` 开关门禁 | Go `TestAC02` PASS；生产 seed 0 代理；平台管理员访问 `/v1/agent/dashboard` → 403 `FEATURE_DISABLED(city_agent.enabled)` | PASS | Go 日志；生产 API 实测 |
| AC-03 | 渠道账号矩阵、内容授权、发布工作流、归因、外部渠道开关 | Go `TestAC03` PASS；E2E admin 渠道能力矩阵通过；生产 `GET /v1/channels` 200，`POST /v1/channel-accounts` 与 `/v1/merchant/channel-accounts` 均 403 `FEATURE_DISABLED(channel.external)` | PASS | Go/E2E 日志；生产 API 实测 |
| AC-04 | 多端同一套 `/v1` API、三端页面与能力驱动 UI | Go `TestAC04` PASS；前端 lint/typecheck/unit/build PASS；E2E admin 4/4、顾客 3/3、商户 5/5（含 D-01 核销凭证修复回归）；生产 Caddy `/` 返回 admin-web HTML | PASS | 前端日志；E2E 复验结果；生产冒烟 |
| AC-05 | AI 统一接口、知识系统与降级 | Go `TestAC05` PASS；生产 `GET /v1/ai/status`：`configured=false, degraded=true, reason=provider_not_configured`；`POST /v1/ai/advice` 202，worker 消费后建议 `status=succeeded, degraded=true, provider=degraded`，模板输出含证据窗口/不确定性说明 | PASS | Go 日志；生产 API + worker 日志 |
| AC-06 | 迁移、权限/拒绝顺序、开关/白名单/幂等、`bypass_on_disable`、并发 | Go 7 个 `TestAC06_*` 函数 PASS；生产迁移 up→再次 up 均 `version 9 dirty=false`；生产 whitelist 2 条（city+merchant）；E2E 权限 403 用例通过 | PASS | Go 日志；生产 migrate/whitelist 实测 |
| AC-07 | 生产 seed 精确形态与测试 seed 隔离 | Go `TestAC07` PASS；生产 seed 首次 18 条、二次 0 新建/18 已存在；`verify-seed.sh` 通过，无 `TEST_` 数据 | PASS | 生产 seed/verify 日志 |
| AC-08 | 首期 6 开关、紧急关闭/回滚与门禁 | Go `TestAC08` + AC06 kill/rollback PASS；生产 6 开关取值正确；E2E 开关切换/历史/kill/rollback 通过；生产 `trade.payment` kill 后新下单 403、查询 200、回滚恢复 enabled=true/version=2 | PASS | Go/E2E 日志；生产 API/history 实测 |
| AC-09 | 工程初始化、Makefile/CI、构建产物与文档一致性 | Go `TestAC09` PASS；`pnpm lint/typecheck/test/build` 全部通过；PR 三 CI 任务在交付前确认 | PASS | Go 日志；前端日志；PR CI |
| AC-10 | 模块交付清单与主要模块可用性 | Go `TestAC10_ModuleDeliveryChecklist` PASS；三端构建与生产容器启动通过 | PASS | Go 日志；build/生产栈日志 |
| AC-11 | SaaS 660 分/有效营业日、账单与 tariff 版本化 | Go `TestAC11_SaaSBusinessDayBilling` PASS；生产 `GET /v1/admin/tariffs` 返回 active `saas_day_fee` 660 分 v1；商户/平台账单 API 200（生产空数据无有效营业日账单）；E2E 商户账单展示 6.60 元/660 分 | PASS | Go/E2E 日志；生产 API 实测 |
| AC-12 | 分享卡、归因、统一身份与事件最小化 | Go `TestAC12` PASS；E2E 顾客分享卡浏览→登录→选时段/菜品→规则确认→Mock 支付→我的预约通过 | PASS | Go/E2E 日志 |
| AC-13 | 预订/支付/取消/退款/地点变更快照/核销 | Go `TestAC13` PASS；E2E 顾客下单支付、商户订单号核销+重复核销 `ALREADY_REDEEMED`、地点变更提示+地址更新、**核销凭证 `redeem_token` 145 字符完整输入并核销**均通过（D-01 修复后复验） | PASS | Go/E2E 复验日志（12 passed，13.0s）；D-01 修复回归 |
| AC-14 | 评价、审核、举报申诉与留痕 | Go `TestAC14` PASS；生产 `GET /v1/admin/moderation-cases` 200（空数据） | PASS | Go 日志；生产 API 实测 |
| AC-15 | 共创提议、命名、同意与审核留痕 | Go `TestAC15` PASS | PASS | Go 日志 |
| AC-16 | 文档、数据字典、runbook、备份恢复演练与验收报告 | Go `TestAC16_DocsAndRunbook` PASS；生产备份/恢复演练 PASS；runbook §4.1 与 deployment 过时说明已由 `4ba19fa` 修复并复核一致 | PASS | Go 日志；生产备份/恢复日志；runbook §4.1 / deployment |

### 3.1 三岗位联调场景覆盖

| 场景 | 实际覆盖与结果 | 状态 |
| --- | --- | --- |
| 顾客浏览→预订→订金→核销→评价/共创/分享 | E2E 覆盖浏览、分享卡、登录、选时段/菜品、规则确认、Mock 支付、我的预约、`trade.payment` 关闭提示；Go 验收覆盖评价、共创、分享归因、取消/退款/地点变更/核销；**核销凭证与订单号路径 E2E 均通过（D-01 已修复并复验）** | PASS |
| 商户复制菜单→发布→备单→核销→地点变更/取消→退款→看板 | E2E 覆盖草稿场次发布、售罄、订单号核销+重复核销、核销凭证核销、地点变更通知、工作台 501 降级、账单 6.60 元；Go 验收覆盖取消/退款、规则快照与地点变更；复制菜单/备单汇总由后端集成验收覆盖 | PASS |
| 平台开关/白名单/审核/对账/账单/tariff/AI 降级/渠道只读 | 生产 API 实测：开关 6 项+kill/rollback、白名单 2 条、moderation/reconcile 200、bills 200、tariff 660、AI status degraded + Worker 模板生成、channels 200 且外部渠道写 403；E2E admin 覆盖开关/权限/渠道矩阵 | PASS |
| 应急关闭 `trade.payment` 后已有订单流转 | 生产栈：kill → 新下单 403 `FEATURE_DISABLED`、`GET /v1/bookings`/`GET /v1/merchant/orders` 200、回滚恢复；Go `TestAC06_BypassOnDisableMatrix` 在测试库以真实订单覆盖查询/取消/退款/核销仍放行；E2E 顾客端展示 `FEATURE_DISABLED` 并回滚 | PASS（生产栈无存量订单，存量流转由测试库真实订单验证） |

---

## 4. 测试统计

| 测试集 | 总数 | 通过 | 失败 | 跳过/阻塞 | 未执行 | 说明 |
| --- | --- | --- | --- | --- | --- | --- |
| Go 集成验收（`services/api/tests/acceptance`） | 22 | 22 | 0 | 0 | 0 | AC-01~AC-16；`-p 1` 串行，复验 10.267s |
| Playwright E2E（`e2e/specs`） | 12 | 12 | 0 | 0 | 0 | admin-web 4/4、h5-customer 3/3、h5-merchant 5/5；复验 13.0s，含 D-01 修复用例 |
| 前端 lint | 1 | 1 | 0 | 0 | 0 | 清理 E2E 生成报告后 `eslint .` 退出码 0 |
| 前端 typecheck | 3 包 | 3 | 0 | 0 | 0 | api-client / admin-web / miniapp |
| 前端单元/组件测试 | 428 | 428 | 0 | 0 | 0 | api-client 15 node；admin-web 210（26 文件）；miniapp 85 node + 118 组件（10 文件，含 D-01 新增用例） |
| 前端构建 | 3 目标 | 3 | 0 | 0 | 0 | admin-web、miniapp weapp、miniapp h5 |
| 生产容器化部署检查 | 7 容器 + 迁移/seed/verify/smoke/备份/恢复/应急/AI/渠道 | 全部通过 | 0 | 0 | 0 | 仅 `df-t24-verify` 隔离栈；验证后已 `down -v` |

> 说明：E2E 全量执行于干净 `deliciousfood_t24_e2e` 库（migrate + prod/test seed + fixtures）；所有开关在用例结束/清理中恢复初始值（`city_agent.enabled=false`，`trade.payment` 默认开启无残留 kill）。

---

## 5. 缺陷清单与闭环

| 编号 | 标题 | 关联需求/AC | 严重程度 | 责任方 | 环境/版本 | 复现步骤 | 预期结果 | 实际结果（修复前 → 修复后） | 证据与影响 | 闭环状态 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| D-01 | 商户 H5 核销凭证输入被截断，`redeem_token` 无法提交 | AC-13 核销；商户工作台核销 | **P1（严重）** | 小程序/商户端开发（T13 / I74-128） | 修复前基线 `ed3880a`；独立 E2E 库+真实 API/H5（Chromium） | 1) 顾客创建并支付确认订单；2) 调用 `POST /v1/bookings/{id}/redeem-token` 取得凭证（长度 145）；3) 商户 H5 进入 `/pages/merchant/redeem/index`（或 `/pages/merchant/orders` 核销区）；4) 在 `redeem-code-input` 粘贴完整凭证；5) 观察输入值与提交 | 输入框完整保留 145 字符，提交后核销成功并展示 `bookingNo` | 修复前：输入框仅保留前 140 字符，提交被截断凭证返回 400 `VALIDATION_FAILED`“核销凭证签名非法”；`booking_no` 路径仍可用。修复后：`FieldInput` 支持 `maxLength` 透传，`redeem`/`orders` 两处设置 `REDEEM_CODE_MAX_LENGTH=2048`；真实浏览器输入 145 字符完整保留，提交核销成功，重复核销仍返回 `ALREADY_REDEEMED` | 修复提交 `c584cab`（PR #26，合入 `dcbf096`）；新增 `FieldInput`/`merchant-orders-redeem`/真实后端集成回归测试；复验 E2E 12/12 PASS，其中此前失败用例通过（13.0s） | **已修复并复核通过（I74-128）** |
| D-02 | Runbook §4.1 仍声称当前镜像 admin-web 为占位页、UI 路径不可用 | AC-16 文档/运行手册 | **P3（轻微）** | 运维/部署文档负责人（T22 / I74-129） | 修复前基线 `ed3880a`；`docs/runbook.md` §4.1 | 阅读 `docs/runbook.md` §4.1 与 `docs/deployment.md` 并对照实际镜像 | 文档与当前分支一致：管理后台登录/开关 UI 可用 | 修复前：文档写“当前分支不可用/占位 Home 页”；修复后：`docs/runbook.md` §4.1 明确 API 与 UI 路径均可用，补充 T24 容器化验证（admin-web healthy、Caddy `/` 页面、E2E admin 4/4），`docs/deployment.md` 同步更新 | 修复提交 `4ba19fa`（PR #25，合入 `795db22`）；复核文档内容与实际镜像/浏览器结果一致；不阻塞部署 | **已修复并复核通过（I74-129）** |

### 5.1 观察项（不作为本轮判定缺陷，建议后续评估）

- **O-01 功能开关列表 DTO 不返回 `killed`**：`GET /v1/admin/feature-flags` 的 `FeatureFlag` DTO 仅含 `enabled/version` 等字段，紧急关闭后需通过历史接口 `new_value.killed` 与受控接口行为验证；管理后台刷新后不能在列表直接标识“已 kill”。本轮 E2E 已按历史+行为验证并恢复，不阻塞门禁/回滚功能实现，但建议产品确认是否在 DTO 增补 `killed`。
- **O-02 生产支付外部依赖**：按安全口径生产 `PAYMENT_PROVIDER=wechat` 且未配置真实 `WECHAT_*` 参数，`GET /v1/channels` 显示 wechat 登录/支付/退款 `unauthorized`；`POST /v1/bookings` 在有订金且非试预约时会因支付渠道未配置返回 503（架构既定降级）。首期真实收款前必须完成真实渠道参数配置并另行验证，不能以 Mock 结果替代真实支付验收。
- **O-03 测试夹具**：`cmd/seed --test` 当前仅创建 `TEST_platform_admin`/`TEST_merchant_owner`，`TEST_customer` 需导入 `apps/miniapp/tests/integration/fixtures/test-customer.sql` 补齐；夹具含中文 `TEST_` 标题，须使用 `--default-character-set=utf8mb4` 导入（否则 mysql CLI 默认字符集会产生乱码，非产品缺陷）；已写入 `e2e/README.md`，不混入生产 seed。

---

## 6. 回归测试结果、容器化验证与遗留风险

### 6.1 回归测试结果（D-01/D-02 修复合入后复验）

- **Go 验收回归**：`go test -count=1 -p 1 -v ./tests/acceptance/...` → **22/22 PASS，0 FAIL，0 SKIP**（10.267s）。覆盖 AC-01~AC-16，含首期生产配置与回滚、bypass 矩阵、真实预订/支付/取消/退款/核销、地点变更快照、账单、AI 开关等。
- **Playwright 回归**：重建 admin-web / miniapp H5，干净 E2E 库（UTF-8 导入夹具）→ **12 PASS / 0 FAIL / 0 SKIP**（13.0s）；admin-web 4/4、h5-customer 3/3、h5-merchant 5/5。此前失败的 `merchant-h5.spec.ts`「商户输入核销凭证 redeem_token 应能完整提交并核销」复验通过（145 字符完整保留并核销成功），重复核销 `ALREADY_REDEEMED`、地点变更、订单号核销等均保持通过；E2E 过程中对 `city_agent.enabled`/`trade.payment` 的 kill 与 rollback 均恢复初始状态。
- **前端回归**：`pnpm run lint`、`pnpm run typecheck`、`pnpm run test`、`pnpm run build` 全部通过；共 **428** 个测试通过（api-client 15、admin-web 210、miniapp 85 node + 118 组件/10 文件，其中新增 D-01 145 字符核销输入回归用例）。
- **生产栈回归（合入修复后重新构建镜像）**：
  - 镜像构建 `t24-verify` 成功；7 容器全部运行（mysql/redis/api/admin-web/caddy healthy，worker/backup running）；
  - `migrate up` 输出 `schema version: 9 dirty=false`；`seed --prod` 首次新建 18 条；`verify-seed.sh` 通过：1 平台 / 1 城市 / 1 商户 / 0 代理、6 项首期开关口径正确、`tariff_version=saas_day_fee v1 active 660 分`、`pilot_whitelist=城市+商户各 1`、无 `TEST_` 数据、`platform_name=夜宵共创`；
  - `smoke-prod.sh` 通过：经 Caddy HTTPS 访问 `/healthz` 200、`/readyz` `{"checks":{"db":"ok"},"status":"ok"}`、`/api/healthz` 200、`/` admin-web HTML；
  - `api`/`worker` stdout 原始日志逐行 JSON 校验通过（api 27 行、worker 3 行，0 非法行）；
  - 备份文件 `/backups/deliciousfood_20261222T180206Z.sql.gz`（24K，sha256=`852cb9d2cfb389217eacf70e9d0a6c410828d96007db17abf52b67e1801ca9de`）；容器恢复至独立库 `deliciousfood_restore` 成功：`tables=55 platform=1 city=1 merchant=1 agent=0 feature_flag=6 tariff_660=1 whitelist=2`，与生产库一致（首轮已额外验证原地恢复未确认与篡改 sha 拒绝）；
  - 应急关闭：`POST /v1/admin/feature-flags/kill` `trade.payment` → 200；新下单 403 `FEATURE_DISABLED`；`GET /v1/bookings`、`GET /v1/merchant/orders` 200；`rollback` 到 kill version → 200（enabled=true，version=2）；回滚后新下单不再被开关拦截（进入参数校验 400）；
  - AI 降级：`GET /v1/ai/status` 为 `configured=false, degraded=true, reason=provider_not_configured`；`POST /v1/ai/advice` 202，worker 消费后建议 `status=succeeded, degraded=true, provider=degraded`，输出模板化内容，worker 日志 `outbox_cycle_done succeeded=1`；
  - 渠道只读/开关：`GET /v1/channels` 200，返回 mock/wechat/douyin/kuaishou/meituan 能力矩阵；`POST /v1/channel-accounts` 返回 403 `FEATURE_DISABLED(channel.external)`；
  - 生产栈验证完成后 `docker compose ... down -v` 退出 0，7 容器与所有隔离卷/网络已清理，临时 `infra/.env.t24` 已删除；未触碰 dev 容器/其他项目。

### 6.2 遗留风险与限制

1. **D-01/D-02 已闭环**：D-01 修复后 E2E 12/12、组件与集成测试回归通过；后续如调整 `FieldInput` 或核销输入需保留 145 字符凭证回归用例。D-02 文档已同步，无遗留阻塞缺陷。
2. **PC/小程序真实多端**：本轮 E2E 运行在 H5 构建（Chromium）；真实微信小程序运行时、真机摄像头扫码与微信登录/支付回调需在获得真实 appid/商户号/域名后另行验证（首期 `wechat` 渠道当前为未授权降级骨架）。
3. **生产栈存量订单应急流转**：隔离生产栈为首期空数据，`trade.payment` 关闭后的已有订单取消/退款/核销由 Go 验收在测试库真实订单上验证；生产上线后建议在试点首日另做一次真实订单演练并留存记录。
4. **并发幂等**：本轮 AC06 并发业务场景探测通过；同键高并发/网络重试仍建议上线后结合真实流量观察，避免仅依赖单机进程内幂等边界。
5. **测试数据隔离**：E2E 使用独立库 `deliciousfood_t24_e2e` 与夹具 SQL；生产 seed 与生产栈验证无 `TEST_` 数据、无测试残留（临时 env 已删除，临时 stack 已清理）。
6. **观察项与非阻塞改进**：`FeatureFlag` DTO 的 `killed` 展示见 O-01，建议产品/开发确认是否补充；生产真实微信支付/登录参数与正式域名需用户/运维配置后另行验收（见 §7 与 O-02）。

---

## 7. 首期上线检查清单

| 检查项 | 状态 | 证据/说明 |
| --- | --- | --- |
| 生产环境变量无 `change-me` 占位值，密钥/密码独立强随机且 `.env.prod` 未入库 | 通过（隔离验证） | `smoke-prod.sh` 占位值检查通过；仓库仅跟踪 `.env.example`/`.env.prod.example`；临时 `.env.t24` 已删除 |
| 镜像与容器化部署：api/worker/admin-web/caddy/MySQL/Redis/backup 全容器，Dockerfile + `docker-compose.prod.yml` 唯一部署方式 | 通过 | 7 容器全部运行；无宿主机服务进程；runbook 部署/备份/恢复命令均在容器内执行 |
| 迁移 `0001`–`0009` 未修改，`migrate up` 在容器内达到 version 9 且 dirty=false | 通过 | 容器迁移两次输出 `schema version: 9 dirty=false`；与 T22 分支迁移 diff 为空 |
| 生产 seed 精确：1 平台 / 1 城市 / 1 商户 / 0 代理 / 2 用户 / 6 开关 / 1 tariff / 2 whitelist；重复执行幂等；无 `TEST_` 数据 | 通过 | 首次 18 新建、二次 0/18；`verify-seed.sh` 全部通过 |
| 首期 6 开关取值：`city_agent.enabled=false`、`channel.external=false`、`city_official_account.enabled=false`、`agent_revenue.enabled=false`、`pilot.whitelist_only=true`、`billing.saas_fee=true` | 通过 | 生产 flags API/verify-seed |
| 17 个 canonical keys 固化（含 `trade.payment`、`trade.booking`、`booking.trial_no_payment` 等） | 通过 | Go `TestAC06_FeatureFlagLifecycle` 等覆盖 |
| 产品名称配置占位“夜宵共创”，seed 不硬编码旧名称 | 通过 | `verify-seed.sh` 输出 `platform_name=夜宵共创` |
| SaaS 计费：`fee_type=saas_day_fee`、660 分/有效营业日、仅有效营业日计费、同日一单唯一、tariff 版本化 | 通过 | Go `TestAC11`；生产 tariff active 660 v1；E2E 展示 6.60/660；生产空库无有效营业日账单 |
| 订金规则：默认 20%、无默认取消截止线、提前通知全退/开席后不退/商户取消或变更地点全退、`rule_snapshot` 字段齐全 | 通过 | Go AC06/AC13 与 `ac13` 快照断言通过 |
| 备份（gzip+sha256、保留策略）与独立库恢复演练，防误覆盖/防篡改保护 | 通过 | 生产备份 24K + sha256；原地恢复未确认拒绝；篡改 sha 拒绝；`deliciousfood_restore` 55 表与计数一致 |
| 应急关闭 `trade.payment` 可 kill/rollback，存量查询/取消/退款/核销放行 | 通过（生产栈新单拦截/读写/回滚已验证；存量流转测试库真实订单验证） | 生产 kill/rollback API + history；Go AC06 bypass 矩阵；E2E 顾客端提示与回滚 |
| AI 未配置时明确降级为模板结果，Worker 异步链路可用 | 通过 | 生产 `/v1/ai/status` degraded；advice 202 → worker 生成 degraded 模板建议 |
| 外部渠道关闭：`GET /v1/channels` 只读能力矩阵可见，外部渠道账号创建被拒 | 通过 | 生产 GET 200、POST 两个入口均 403 `FEATURE_DISABLED` |
| 日志、健康检查与冒烟：HTTPS 边缘 `/healthz`、`/readyz`、`/api/healthz`、管理后台 HTML；api/worker JSON 日志 | 通过 | `smoke-prod.sh` 全部通过；原始 stdout JSON 校验 0 非法行 |
| 自动化回归：Go 验收 22/22、Playwright 12/12、前端 lint/typecheck/test/build 全通过 | **通过** | D-01 修复后复验：Go 22/22（10.267s）、Playwright 12/12（13.0s，含 145 字符核销凭证用例）、前端 428 测试通过 |
| 文档：验收报告、缺陷清单、上线检查清单、runbook 与当前实现一致 | **通过** | `docs/runbook.md` §4.1 与 `docs/deployment.md` 已由 `4ba19fa` 修复并复核（D-02 关闭）；本报告已同步复验结果 |
| 真实外部依赖上线前确认：微信支付/登录参数、正式域名与 TLS、对象存储（如启用 S3）、生产管理员初始密码清理、备份异机副本 | **待用户/运维确认** | 当前生产栈按安全降级未配置真实渠道；需 imalvingao/运维提供真实凭证并另行验收 |
| 用户最终验收 | **待 imalvingao 确认** | QA 已于本轮完成测试验收并给出通过结论；D-01/D-02 已关闭，不代替用户确认上线 |

---

## 8. 下一步行动与协作

1. **QA（本角色）**：已在合入 D-01（`c584cab`）/ D-02（`4ba19fa`）后完成全量复验：Playwright **12/12 PASS**（含 145 字符 `redeem_token` 核销用例）、Go 验收 **22/22 PASS**、前端 lint/typecheck/428 测试/build 全通过、容器化生产栈关键回归通过；已更新本报告与上线检查清单，结论为**测试验收通过**，待 PR #24 CI 通过后置为 `in_review` 交付用户验收。
2. **开发/文档（I74-128 / I74-129）**：D-01 修复已复核通过，后续维护 `FieldInput`/核销输入时保留 145 字符凭证回归用例；D-02 修复已同步 `runbook.md`/`deployment.md`，无需进一步阻塞项处理。
3. **运维/产品（评估项）**：正式上线前配置真实微信渠道参数、正式域名/TLS、对象存储（如启用 S3）、生产管理员初始密码清理与备份异机副本；评估 O-01 是否为 FeatureFlag DTO 补充 `killed` 展示。
4. **用户（imalvingao）**：完成最终用户验收确认；真实支付/登录回调与小程序真机验收需在真实外部参数就绪后另行进行。

---

# 附录：T23 基线验收报告（历史快照，2026-12-22；结论已由 T24 取代）

> 以下为 T23 / I74-101 在业务实现尚未合入时的历史基线报告（v1.1），仅保留用于追溯验收脚本与 AC 口径演进；其“被测业务实现未交付/BLOCKED”等结论已过时，当前有效结论以本文件上方 T24 章节为准。

> 任务：T23 / I74-101（测试工程师 QA）
> 分支：`feat/i74-101-acceptance-tests`（基线 `818b2f7`，T01–T05 已合入；T06~T22 尚未交付）
> 报告版本：v1.1（2026-12-22；v1.0 后按 T23 核验意见返工：修正跨平台路径解析与无验收 DSN 时的静态断言行为，见 §6.2）
> 需求基线：I74-73《产品需求与验收标准基线》/ I74-74《系统架构设计 v0.1》§7.2、§10
> 口径说明：本报告只使用已确认口径——SaaS 服务费 **6.6 元/有效营业日 = 660 分**（`fee_type=saas_day_fee`）；订金默认 20%、默认无取消截止线、提前通知取消全额退、开席后/爽约不退、商户取消/变更地点全退；产品名称占位“夜宵共创”。旧计费口径（已作废）不作为任何断言。

---

## 1. 验收结论（结论先行）

**结论：不通过（当前交付范围未达到 AC-01~AC-16 完整验收条件）；验收脚本与文档已交付并可在干净环境重复运行。**

原因与状态界定：

1. **验收脚本本身已就绪并可重复执行**：`services/api/tests/acceptance` 共 22 个 Go 测试函数覆盖 AC-01~AC-16 全部 16 条验收标准，前端 Playwright 脚本（11 个用例，三端 project）已落盘于 `e2e/`。在干净测试库（每次用例 `resetSchema` up→down→up）上重复运行结果一致，无状态残留。
2. **被测业务实现尚未交付（阻塞）**：当前 HEAD 仅有 T01–T05（工程骨架、契约、组织/身份、权限/开关/白名单/审计）。业务包 `internal/{trade,payment,social,channel,ops,billing,ai}` 仅有 `doc.go` 骨架，领域迁移 0003/0004 缺失（36/36 张领域表未建），所有业务端点返回 `501 NOT_IMPLEMENTED`。因此脚本中针对业务语义的断言以 **BLOCKED** 显式记录（259 条），不伪造通过。
3. **契约/文档差距（GAP）**：OpenAPI 与已确认口径/架构细化要求存在字段缺失（如 `user_ref`、`location_snapshot`、`consent_record_json`、AI `degradation` 字段、`ReviewStatus.published/hidden` 等），以 **GAP** 记录（51 条），不影响已交付范围的断言。
4. **已有可执行范围内（T01–T05）的断言全部 PASS**：组织与多城市/同城多商户隔离、跨平台身份显式绑定、角色越权矩阵与 ACL 拒绝顺序、功能开关生命周期（更新/kill/rollback）、`bypass_on_disable` 矩阵、试点白名单、幂等、生产/测试种子隔离、首期开关与回滚、迁移 up→down→up 与 schema 约束、文档与工程一致性等均实际运行通过。
5. **环境限制导致的 BLOCKED**：本机无 Docker、未安装 `node_modules` 与 Playwright，`make dev-up`、`pnpm build`、Playwright 真实浏览器链路与 `weapp` 构建未实际运行；已如实记录为 BLOCKED，不记为通过。

---

## 2. 测试范围、版本与环境

### 2.1 范围

| 项 | 内容 |
| --- | --- |
| 验收标准 | AC-01 ~ AC-16（架构 §7.2 / §10；已按 I74-73 与已确认口径对齐：6.6 元/660 分、订金规则） |
| 追溯对象 | I74-73 需求编号 NE-01-01 ~ NE-10-03、NE-MVP-C01~C06 / S01~S06 / P01~P05；AC-A01~A17；AC-M01~M09 |
| 被测实现 | `services/api`（T01–T05 已合入范围）、`apps/miniapp`、`apps/admin-web`、`packages/api-client`、`infra/`、`docs/`、`e2e/` |
| 交付物 | `services/api/tests/acceptance/`（Go 验收脚本）、`e2e/`（Playwright 脚本）、`docs/acceptance-report.md`（本报告）、`services/api/tests/README.md`、`Makefile` `test-acceptance` 目标 |

### 2.2 版本与环境

| 项 | 值 |
| --- | --- |
| 分支 / HEAD | `feat/i74-101-acceptance-tests` / `818b2f7`（T01–T05 合入基线） |
| Go | go1.23.12 darwin/arm64 |
| MySQL | 8.0.40（127.0.0.1:13306，验收库 `deliciousfood_test`，隔离 DSN 要求库名以 `_test` 结尾） |
| Node / pnpm | v26.15.0 / pnpm 10.28.2（`node_modules` 未安装，前端构建与 Playwright 未执行） |
| Docker | 不可用（`infra/docker-compose.dev.yml` 未实际启动） |
| 测试数据 | 仅 `TEST_` 前缀城市/商户/用户与独立测试 fixture；生产种子仅由 `ac07`/`ac08` 在测试库内调用 `seed.Run` 验证，不触碰生产库 |

### 2.3 执行命令与可重复性

```bash
cd services/api
TEST_ACCEPTANCE_DATABASE_URL='mysql://deliciousfood:deliciousfood@tcp(127.0.0.1:13306)/deliciousfood_test?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true' \
  go test -count=1 -p 1 ./tests/acceptance/... -v
# 或：make test-acceptance（默认回退 TEST_DATABASE_URL）
```

可重复性设计：

- 每个测试函数在开始时执行 `acResetSchema`（全量 up → 全量 down → 全量 up），用例间无状态依赖；
- 串行执行（`-p 1`，包内测试默认串行），避免共享测试库互相干扰；
- 未设置 `TEST_ACCEPTANCE_DATABASE_URL` 时（CI `make test-go` 的 `go test ./...`）：不依赖数据库的静态断言照常执行——`TestAC16_DocsAndRunbook` 完整执行并 PASS；`TestAC11_SaaSBusinessDayBilling` 先执行静态契约/文档断言（失败即 FAIL），通过后在 `acSetup` 之前 `t.Skip` 跳过依赖真实 MySQL 的运行时部分；其余 20 个测试函数经 `acSetup` → `acceptanceDSN` 跳过。这样既不削弱设置验收 DSN 时的真实断言，也保证 `go test ./...` 在 CI 稳定通过；
- 仓库路径解析 `resolveRepoPath` 先按原始大小写尝试完整路径，失败后逐段做大小写不敏感搜索并回溯，仅采纳最终文件真实存在的候选（Linux 大小写敏感文件系统上 `docs/` 与 `Docs/` 是两个目录，`data-dictionary.md` 位于 `Docs/`，解析会跳过不含该文件的 `docs/` 而选中 `Docs/`）；
- 运行记录：首轮（报告落盘前）21 PASS / 1 FAIL（仅 `TestAC16_DocsAndRunbook` 因本报告文件尚未创建而失败，属预期）；报告落盘并修正 AC-16 文件读取断言后连续四轮复跑均为 **22/22 PASS**；返工后本地复跑与 Linux 大小写敏感环境模拟复跑均为 **22/22 PASS**，无验收 DSN 时 `go test ./...` 通过（详见 §3 统计与 §6 复跑记录）。

---

## 3. 验收结果总览

### 3.1 测试统计

| 指标 | 首轮（报告前） | 复跑（报告后 ×4） | 返工后复跑（含 Linux 大小写敏感模拟） |
| --- | --- | --- | --- |
| Go 测试函数（顶层 Test） | 22 | 22 | 22 |
| PASS | 21 | 22 | 22 |
| FAIL | 1（AC-16 缺报告文件） | 0 | 0 |
| 日志 BLOCKED 条目（依赖未交付模块/环境） | 259 | 260 | 260 |
| 日志 GAP 条目（契约/文档/交付物缺口） | 51 | 60 | 60 |
| 日志 OBS 条目（观察项，不改判定） | 1 | 1 | 1 |
| 无验收 DSN 的 `go test ./...`（CI 形态） | — | — | PASS（acceptance：1 PASS / 21 SKIP；包 ok） |
| Playwright 用例（e2e/specs） | 11（未执行，环境缺依赖） | 11（未执行） | 11（未执行） |

> 说明：BLOCKED/GAP 是测试内的日志条目数（按探测点/缺口计数），不是测试函数失败；每个 AC 的测试函数在其“可执行部分”做硬断言，未交付部分显式记录 BLOCKED/GAP。

### 3.2 逐条 AC 状态汇总

| AC | 测试函数 | 状态 | PASS 断言要点 | BLOCKED | GAP |
| --- | --- | --- | --- | --- | --- |
| AC-01 | `TestAC01_MultiCityOrgIsolationAndCrossMerchantConsumption` | PASS（部分 BLOCKED） | 多城市/同城多商户创建与隔离、商户资料归属、关注关系、跨商户关注 | 3 | 0 |
| AC-02 | `TestAC02_CityAgentAuthorizationAndFeatureGates` | PASS（部分 BLOCKED） | 代理创建、城市授权/收回、`city_agent` 角色授予/撤销、收回后立即 403、三层开关与审计 | 13 | 0 |
| AC-03 | `TestAC03_ChannelAccountMatrixAndLicenseWorkflow` | PASS（部分 BLOCKED） | 渠道账号/内容/分发/归因端点的鉴权矩阵与开关判定、能力矩阵契约静态校验 | 23 | 0 |
| AC-04 | `TestAC04_MultiClientSameAPIAndCapabilityDrivenUI` | PASS（部分 BLOCKED） | 多端同一 `/v1` API、产品口径 660 分/6.6 元/“夜宵共创”、Playwright 脚本落盘、外部渠道登录被开关拒绝、未登录 401 | 7 | 0 |
| AC-05 | `TestAC05_AIAssistantContractAndFeatureGates` | PASS（部分 BLOCKED） | AI 开关默认开启、按 `assistant_type` 动态判定、anyOf 读取策略、未登录 401、契约字段静态校验 | 10 | 3 |
| AC-06 | 7 个 `TestAC06_*` 函数 | PASS（部分 BLOCKED） | 迁移 up→down→up、schema 约束、`bypass_on_disable` 矩阵、kill/rollback、白名单、幂等、越权矩阵与拒绝顺序、并发探测不崩溃 | 113 | 0（OBS 1） |
| AC-07 | `TestAC07_ProdSeedExactShapeAndTestSeedIsolation` | PASS | 生产种子 1/1/1/0 + 2 用户/2 身份/2 授权/6 开关、幂等、拒绝 `TEST_` 城市、测试种子仅新增 `TEST_` 数据 | 0 | 0 |
| AC-08 | `TestAC08_FirstPhaseFlagsAndProductionRollback` | PASS（部分 BLOCKED） | 生产 6 开关取值、商户访问代理接口 403、代理被 `city_agent.enabled` 拒绝、抖音登录被 `channel.external` 拒绝、回滚即时生效与审计 | 7 | 0 |
| AC-09 | `TestAC09_EngineeringInitMakefileCIConsistency` | PASS（部分 BLOCKED） | Makefile 目标、README 步骤、CI 三 job、生成产物头、基础设施文件、锁文件静态核对 | 1 | 0 |
| AC-10 | `TestAC10_ModuleDeliveryChecklist` | PASS（部分 BLOCKED，清单 GAP） | 已交付模块文件与测试齐全、代表性端点探测 | 15 | 23 |
| AC-11 | `TestAC11_SaaSBusinessDayBilling` | PASS（部分 BLOCKED，契约 GAP） | 660 分/6.6 元口径固化、`FeeType=saas_day_fee` 契约、`billing.saas_fee` 开关默认开启与关闭后写操作 403、账单类读/确认 bypass | 14 | 4 |
| AC-12 | `TestAC12_ShareAttributionAndIdentity` | PASS（部分 BLOCKED，契约 GAP） | 分享事件字段最小化（无 openid/phone/provider_uid）、身份显式绑定校验、重复绑定 409、解绑规则与审计 | 6 | 1 |
| AC-13 | `TestAC13_BookingCancelLocationChangeAndSnapshot` | PASS（部分 BLOCKED，契约 GAP） | 地点变更/取消营业/确认/取消/退款端点契约、`RuleSnapshot` 订金默认 20%/无截止线、权限与开关 bypass | 11 | 9 |
| AC-14 | `TestAC14_ReviewModerationAndAppeal` | PASS（部分 BLOCKED，契约 GAP） | `review.enabled` 开关（关闭拒绝提交、读取/举报/审核 bypass）、错误码契约、角色越权 403、未登录 401 | 14 | 7 |
| AC-15 | `TestAC15_CoCreationIdeaLifecycle` | PASS（部分 BLOCKED，契约 GAP） | `co_creation.enabled` 开关（关闭拒绝写、公开读/商户动作 bypass）、枚举与请求契约、员工/顾客越权 403、未登录 401 | 22 | 4 |
| AC-16 | `TestAC16_DocsAndRunbook` | PASS（复跑；部分 BLOCKED，交付物 GAP） | 文档存在与内容核对（错误码、数据字典表、AC 覆盖、口径、追溯、缺陷清单、状态标识）、tests/README、Makefile | 1 | 9 |

### 3.3 需求追溯映射（NE-xx ↔ AC-01~AC-16）

> 说明：AC 编号来自架构 §7.2/§10；NE 编号来自 I74-73 产品基线；AC-A01~A17 / AC-M01~M09 来自 I74-73 §3。映射用于双向追溯：每条 AC 对应的需求、每条 NE 需求所覆盖的 AC。

#### 3.3.1 AC → NE 映射

| AC | 对应 NE 需求 | 对应 I74-73 验收项 | 说明 |
| --- | --- | --- | --- |
| AC-01 | NE-01-01、NE-01-02、NE-01-03、NE-01-04、NE-01-05 | AC-A01、AC-A11、AC-A14 | 四层组织模型、多城市/同城多商户、消费者统一主体、跨城市迁移、角色与数据范围 |
| AC-02 | NE-05-01、NE-05-02、NE-05-03、NE-05-04、NE-05-05、NE-01-05 | AC-A02 | 代理主体与授权、商户归属转移、招募入驻、SOP/培训/巡检/工单、城市代理业绩账单 |
| AC-03 | NE-07-01、NE-07-02、NE-07-03、NE-07-04、NE-08-01 | AC-A03 | 渠道与账号登记、内容池与授权、发布工作流、内容治理与归因 |
| AC-04 | NE-02-04、NE-08-01、NE-08-02、NE-08-04、NE-02-01、NE-02-02、NE-02-03 | AC-A04、AC-M01~M07 | 统一业务 API、多端共享业务能力、多端工程、三端前端 |
| AC-05 | NE-09-01、NE-09-02、NE-09-03、NE-09-04、NE-09-05、NE-09-06 | AC-A05 | 素材/经营/城市助手、知识系统、人工确认留痕、AI 降级 |
| AC-06 | NE-01-06、NE-01-07、NE-01-08、NE-03-02、NE-03-05、NE-03-06、NE-03-07、NE-03-08、NE-03-09、NE-04-06、NE-10-01 | AC-A06、AC-A07、AC-A08、AC-A09、AC-A10、AC-A11、AC-A12、AC-A13 | 迁移与一致性、并发库存、支付/退款/核销幂等与迟到回调、地点变更、举报申诉、越权矩阵、账单重复、开关与已购权益 |
| AC-07 | NE-01-01、NE-01-03、NE-01-05、NE-10-03、NE-MVP-P01 | AC-A14、AC-M08 | 种子数据、消费者统一主体、数据范围、分析数据权限、生产初始化 1 城 1 商户 |
| AC-08 | NE-01-06、NE-05-01、NE-07-01、NE-06-03、NE-08-04 | AC-A13、AC-A14、AC-M08 | 功能开关、首期裁剪（城市代理/官方账号/外部渠道/代理收益关闭、白名单开启） |
| AC-09 | NE-01-07、NE-01-08、NE-02-04 | AC-A17 | 迁移、审计与异步任务、统一 API、工程初始化与 CI |
| AC-10 | NE-01-01 ~ NE-10-03 全模块（重点 NE-02-01/02/03 界面、NE-01-07 迁移） | AC-A17 | 每模块可运行代码、API、界面、迁移、测试数据、自动化测试与文档 |
| AC-11 | NE-06-01、NE-06-02、NE-06-03、NE-01-06 | AC-A12、AC-M09 | 营业日收费 6.6 元/660 分、代理收益账本、首期收费模式（按收费开关，6.6 元/有效营业日且同日一单） |
| AC-12 | NE-01-03、NE-08-03、NE-10-01、NE-04-02、NE-04-05 | AC-A16、AC-M03 | 统一用户主体、跨平台身份、事件体系（`user_ref` 哈希最小化）、分享卡与归因 |
| AC-13 | NE-03-01、NE-03-02、NE-03-03、NE-03-04、NE-03-05、NE-03-06、NE-03-07、NE-03-08、NE-03-09 | AC-A07、AC-A08、AC-A09、AC-M02、AC-M04、AC-M05 | 场次/地点/库存/时段、预订订单、订金支付、超时释放、迟到回调、核销、取消退款爽约、地点变更与取消营业 |
| AC-14 | NE-04-03、NE-04-06、NE-03-07 | AC-A10、AC-M03、AC-M06 | 评价与点赞（仅认证消费、低分不可仅因低分删除）、内容审核/举报/申诉与留痕 |
| AC-15 | NE-04-04、NE-04-05、NE-MVP-C06、NE-04-06 | AC-A15、AC-M03、AC-M06 | 共创提议、新品命名与同意、内容审核留痕 |
| AC-16 | NE-01-07、NE-01-08、NE-04-01、NE-09-05、NE-08-02 | AC-A17 | 数据字典、接口文档、运行/部署手册、备份恢复演练记录、验收报告 |

#### 3.3.2 NE → AC 反向索引（按模块）

| NE 模块 | 需求编号 | 对应 AC |
| --- | --- | --- |
| NE-01 组织与基础 | NE-01-01~08 | AC-01、AC-06、AC-07、AC-08、AC-09、AC-16 |
| NE-02 多端 | NE-02-01~04 | AC-04、AC-10、AC-16 |
| NE-03 预订与交易 | NE-03-01~10 | AC-06、AC-13、AC-14 |
| NE-04 内容与共创 | NE-04-01~06 | AC-06、AC-12、AC-14、AC-15、AC-16 |
| NE-05 城市代理 | NE-05-01~05 | AC-02、AC-08 |
| NE-06 营业日收费与收益 | NE-06-01~03 | AC-08、AC-11 |
| NE-07 渠道与账号矩阵 | NE-07-01~04 | AC-03、AC-08 |
| NE-08 渠道适配与多端工程 | NE-08-01~04 | AC-03、AC-04、AC-08、AC-12、AC-16 |
| NE-09 AI 辅助 | NE-09-01~06 | AC-05、AC-16 |
| NE-10 事件与分析 | NE-10-01~03 | AC-06、AC-07、AC-12 |
| NE-MVP-C01~C06 / S01~S06 / P01~P05 | 首期 MVP 场景 | AC-04、AC-07、AC-08、AC-13、AC-14、AC-15（AC-M01~M09 对应） |

#### 3.3.3 AC-A / AC-M 对应

| I74-73 验收项 | 对应 AC | 状态说明 |
| --- | --- | --- |
| AC-A01~A03、A05~A06、A10~A13、A15~A17 | AC-01、AC-02、AC-03、AC-05、AC-06、AC-07、AC-08、AC-11、AC-14、AC-15、AC-16 | 已建立自动化用例；业务语义部分 BLOCKED |
| AC-A04、AC-A07~A09、AC-A14 | AC-04、AC-06、AC-07、AC-08、AC-13 | 已建立自动化用例；Playwright 与业务语义 BLOCKED |
| AC-M01~M06 | AC-04、AC-13、AC-14、AC-15 | 前端页面未交付，Playwright 脚本已落盘并显式跳过 |
| AC-M07 | AC-04、AC-08 | admin-web 仅占位页；开关与权限 API 已通过 |
| AC-M08 | AC-08、AC-07 | 生产种子开关断言 PASS |
| AC-M09（首期收费态） | AC-11 | 按已确认口径 6.6 元/有效营业日 = 660 分，收费态 `billing.saas_fee=true`；免费试点态（关闭开关不生成新账单）的运行时断言待 T15 |

---

## 4. 逐条 AC 结果与证据

> 证据来源：`go test ./tests/acceptance/... -v` 的实际输出日志（`--- PASS` 行、`BLOCKED/GAP/OBS` 日志行、HTTP 请求日志）、静态文件核对结果。以下“证据”均为实际运行输出或实际文件内容；未实际执行的项明确标注“未执行/阻塞”。

### AC-01 多层组织模型与数据隔离

- **验收标准**：多城市、同城多商户、消费者跨商户关注与交易，互不可见。
- **状态**：PASS（可执行部分）；业务交易部分 BLOCKED。
- **实际结果（运行时）**：`TestAC01_MultiCityOrgIsolationAndCrossMerchantConsumption` PASS：
  - 平台管理员创建城市 A/B、商户 A1/A2（同城）/B1，`POST /v1/admin/cities` 201、重复编码 409；
  - `GET /v1/cities`、`GET /v1/admin/merchants` 按城市过滤；商户资料归属隔离（跨商户 `PATCH /v1/merchant/profile` 403）；
  - 顾客关注 A1/A2/B1 与取消关注、`GET /v1/users/me/follows` 200；商户-代理绑定/城市迁移接口 200；
  - 未授权角色访问管理端接口 403。
- **BLOCKED（3）**：`GET /v1/merchants/{A1}/today`、`GET /v1/merchants/{A2}/today` 不泄露断言、顾客跨商户 `POST /v1/bookings` 均因 T07/T08 未交付返回 501。
- **GAP**：无。

### AC-02 模拟城市代理全流程

- **验收标准**：代理招募、入驻、培训、维护、服务工单、业绩账单、结算登记；平台可收回授权并立即 403。
- **状态**：PASS（可执行部分）；业务流程部分 BLOCKED。
- **实际结果（运行时）**：`TestAC02_CityAgentAuthorizationAndFeatureGates` PASS：
  - 平台创建代理 `POST /v1/admin/agents` 201；代理城市授权/收回；`city_agent` 角色授予/撤销（要求先有有效代理城市授权）；
  - 授权收回后同一 token 访问 `GET /v1/agent/dashboard` 立即 403 `FORBIDDEN`（`agent_city_inactive`）；重新授权后到达 handler（501）；
  - `city_agent.enabled`、`agent_revenue.enabled`、`city_official_account.enabled` 三层开关与 `feature_flag.denied` 审计留痕。
- **BLOCKED（13）**：代理仪表盘、业绩账单、结算登记、代理渠道账号、招募线索、培训任务、巡检、服务工单等端点（T11/T12/T13 未交付）501；`agent_revenue_ledger` 金额 = 净到账服务费 × ratio_bp/10000 的运行时校验依赖 T12。
- **GAP**：无。

### AC-03 城市官方账号/商户账号登记、授权、内容池、审核、分发、归因

- **验收标准**：全流程；模拟适配器真实执行状态机；能力矩阵标注，不虚假声明外部成功。
- **状态**：PASS（可执行部分）；状态机与归因 BLOCKED。
- **实际结果（运行时/静态）**：`TestAC03_ChannelAccountMatrixAndLicenseWorkflow` PASS：
  - `/v1/channel-accounts`、`/v1/merchant/channel-accounts`、`/v1/agent/channel-accounts`、`/v1/content*`、`/v1/content-pool`、`/v1/content-licenses`、`/v1/distribution-tasks*` 鉴权矩阵（401/403 正确）；
  - `channel.external`、`city_official_account.enabled`、`content.creation`、`content.publish`、`city_agent.enabled` 开关判定：写操作关闭 403 `FEATURE_DISABLED`，读/撤回按 `bypass_on_disable` 保留；
  - `/v1/channels` 能力矩阵 schema 静态校验（`status`/`capabilities` 字段，不虚假声明外部成功）。
- **BLOCKED（23）**：mock 适配器状态机 `draft→pending_review→approved→ready→published`、账号登记/授权/撤回、内容授权入池、归因事件计数（T18/T11 未交付，501）；`douyin/kuaishou/meituan` 返回 `unsupported/unauthorized` 的运行时校验。
- **GAP**：无。

### AC-04 多端前端调用同一业务 API

- **验收标准**：H5 顾客端/商户端/admin-web 调用同一 `/v1` API；渠道能力开关、登录绑定、支付适配按可用性验收，不支持不虚假展示。
- **状态**：PASS（可执行部分）；真实浏览器链路 BLOCKED。
- **实际结果（静态/运行时）**：`TestAC04_MultiClientSameAPIAndCapabilityDrivenUI` PASS：
  - `packages/api-client`、`apps/admin-web/src/lib/api.ts`、`apps/miniapp/src/services/api.ts` 统一经 `api-client` 或 `/v1` 访问；
  - 产品口径 `SAAS_DAY_FEE_FEN = 660`、6.6 元、占位名“夜宵共创”已固化于 `apps/admin-web/src/lib/product.ts`、`apps/miniapp/src/config/product.ts`、`admin-web` 首页；不含旧计费口径；
  - `e2e/playwright.config.ts`、`e2e/README.md` 与三套 spec（customer-h5 / merchant-h5 / admin-web）已落盘；admin-web spec 含“不支持渠道按钮禁用并说明”的能力驱动 UI 断言；
  - 运行时：`channel.external=false` 时抖音登录 403 `FEATURE_DISABLED`（不虚假展示可用）；未登录访问受保护 `/v1` 接口 401。
- **BLOCKED（7）**：Playwright 真实浏览器执行（未安装 `node_modules`/Playwright）；`/v1/channels` 运行时 501；`password`/微信登录 501（T06）；`channel.external=true` 时抖音登录 501（T18/T06）；三端真实业务链路（T07/T08/T12/T13/T18/T19）；`weapp` 构建产物（需 `pnpm install`）。
- **GAP**：无。

### AC-05 AI 能力与降级

- **验收标准**：AI 生成、有依据建议、人工审批、反馈留痕可演示；配置缺失明确降级，非 5xx。
- **状态**：PASS（可执行部分）；AI 生成/审批/降级 BLOCKED。
- **实际结果（静态/运行时）**：`TestAC05_AIAssistantContractAndFeatureGates` PASS：
  - 契约静态：`/v1/ai/status` 含 `degraded` 枚举语义；`AiAdvice` 含 `evidence_window`/`sample_size`/`approval_status`/`approved_by`/`feedback`；`AiFeedbackRequest` 含 `adopted`；`assistant_type` 枚举 `material/business/city`；降级不以 5xx 定义；
  - 运行时：`ai.material`/`ai.business`/`ai.city` 默认开启；`POST /v1/ai/advice` 按 `assistant_type` 动态门禁（对应键关闭 → 403 `FEATURE_DISABLED`）；读取/审批/反馈/reject 为 anyOf（三者全关 → 403 且 `feature_key=ai.material`，任一开启放行到 handler）；`/v1/ai/status` 不受开关拦截；未登录 401。
- **BLOCKED（10）**：`AI_PROVIDER` 为空时 `status=degraded` 非 5xx 返回、mock 生成 `business.prep_forecast`（`evidence_window`/`sample_size`/`uncertainty_note`）、审批写 `approved_by` + 审计、feedback 写 `adopted`、不修改 `session_menu_item.price_fen/capacity` 的前后断言、未知 `assistant_type` 校验（T20 未交付，501）。
- **GAP（3）**：OpenAPI 契约尚未定义 `uncertainty_note`、`generation_job`、`output.degraded`（架构 AC-05 细化要求，待 T20 补齐契约）。

### AC-06 自动化测试矩阵（迁移/一致性/并发/幂等/越权/开关）

- **验收标准**：迁移、一致性、并发库存、支付退款核销幂等、地点变更、内容举报申诉、权限越权、账单重复、功能开关切换及关闭后已购权益均有自动化测试。
- **状态**：PASS（可执行部分：7 个测试函数全部 PASS）；并发业务语义与已购权益（核销/退款）BLOCKED。
- **实际结果（运行时）**：
  - `TestAC06_MigrationsUpDownUpAndSchemaGuards` PASS：全量 up→down→up 可重复；核心表/唯一约束/外键/CHECK/审计触发器校验；非法写入被拒绝；
  - `TestAC06_AuthzMatrixAndDenialOrder` PASS：拒绝顺序 401 → 403 `FORBIDDEN` → 403 `FEATURE_DISABLED` → 403 `WHITELIST_REQUIRED`；统一错误体；`authz.denied`/`feature_flag.denied` 审计含 `reason`/`route`/`action`/`feature_key`/`killed`；
  - `TestAC06_FeatureFlagLifecycle` PASS：按 scope 级 `config_version` 递增并写历史/审计；kill 一键全局关闭（最高优先级，写审计 `killed=true`）；rollback 按目标版本 `before` 快照生成新版本；city/merchant 级覆盖仅作用于对应 scope；非法入参 400/404/409；
  - `TestAC06_BypassOnDisableMatrix` PASS：关闭各开关后写操作 403 `FEATURE_DISABLED` 并写审计，“权利保留”动作（查询/取消/核销/退款/审批等）放行到 handler；`booking.trial_no_payment` 例外；动态键（登录 provider、AI `assistant_type`）；kill 后的 bypass；
  - `TestAC06_PilotWhitelist` PASS：`pilot.whitelist_only=true` 未命中 403 `WHITELIST_REQUIRED`（无 `details`，不泄露匹配范围）并写 `pilot_whitelist.denied` 审计；管理端 upsert/remove；user/merchant/city 维度、过期失效；特权角色不走顾客白名单；分享 token 入口自动加入 user 白名单；关闭后放行；
  - `TestAC06_Idempotency` PASS：`Idempotency-Key` 首次缓存 2xx 响应，重放带 `X-Idempotency-Replayed: true` 且不重复执行；同键不同体 409 `IDEMPOTENCY_CONFLICT`；语义等价视为同一请求；键长 >128 → 400；错误响应不缓存；GET 不参与；按用户隔离；并发不同键各自执行；
  - `TestAC06_ConcurrencyBusinessScenariosBlocked` PASS（并发探测不崩溃/不死锁，无 5xx）：并发业务语义（库存不超卖、时段容量、核销一次性、超时 vs 回调竞态）因端点 501 记录 BLOCKED。
- **BLOCKED（113）**：并发库存/时段/核销/超时 vs 回调；`trade.payment` 关闭后已有 `confirmed` 订单仍可 `redeem`/`refund`、新 `POST /v1/bookings` 403；支付回调重复、退款幂等、迟到回调 `reconcile_case`；举报→申诉全流程；账单同日唯一；内容发布/审核/分享 token resolve 等（T08/T09/T10/T11/T14/T15/T18 未交付）。
- **GAP**：无。
- **OBS（1）**：`POST /v1/share-events` 在 OpenAPI 中为公开操作（`security: []`），携带顾客令牌时不触发白名单门禁，status=501；如需限流/归属用户需在 handler 内解析可选会话。

### AC-07 隔离测试城市/商户与生产初始化

- **验收标准**：`make seed-prod` 后 1 平台/1 城市/1 商户/0 代理/2 管理员；验收脚本仅用 `TEST_` 前缀数据。
- **状态**：PASS。
- **实际结果（运行时）**：`TestAC07_ProdSeedExactShapeAndTestSeedIsolation` PASS：
  - 生产种子首次执行：实体计数恰为 1/1/1/0 + 2 用户/2 身份/2 授权/6 首期开关，写 1 条 `seed.apply(system)` 审计；名称/编码不含 `TEST_`；密码为 bcrypt cost=12 哈希，不明文落库/审计；
  - 重复执行幂等（`CreatedTotal=0`、`ExistingTotal=15`、`AuditWritten=false`，行数与 ID 不变）；
  - 拒绝 `TEST_` 前缀城市编码（参数校验失败，不写行）；
  - 同库执行测试种子仅新增 `TEST_` 平台/城市/商户/账号，不新增 `feature_flag`、不改变生产种子行；
  - 验收夹具 `acSeed` 全部 `TEST_` 前缀；验收 DSN 强制 `_test` 库名。
- **BLOCKED/GAP**：无（说明：未在真实干净机器上执行 `make seed-prod` 的 docker compose 流程，环境无 Docker；种子语义已由上述测试直接验证，compose 流程在 AC-09 中记为 BLOCKED）。

### AC-08 首期运营裁剪通过开关生效

- **验收标准**：`city_agent.enabled=false`、`channel.external=false`、`city_official_account.enabled=false`、`agent_revenue.enabled=false`；商户访问代理接口 403；顾客端抖音登录 403 `FEATURE_DISABLED`；管理员可 rollback 并生效。
- **状态**：PASS（可执行部分）；代理/登录/计费业务接口 BLOCKED。
- **实际结果（运行时）**：`TestAC08_FirstPhaseFlagsAndProductionRollback` PASS：
  - 生产种子 6 开关经 `GET /v1/admin/feature-flags` 读取符合首期配置（含 `pilot.whitelist_only=true`、`billing.saas_fee=true`）；
  - 商户（老板/员工）访问 `/v1/agent/*` → 403 `FORBIDDEN`（路由授权先于开关）；
  - 具 `city_agent` 角色且有效代理城市的代理：`GET /v1/agent/dashboard` → 403 `FEATURE_DISABLED(city_agent.enabled)`；
  - 顾客端抖音登录 / 绑定外部渠道账号 → 403 `FEATURE_DISABLED(channel.external)`；
  - 开启 `city_agent.enabled` 后 `/v1/agent/dashboard` 放行到 handler；`/v1/agent/channel-accounts` 仍被 `city_official_account.enabled` 拒绝；`/v1/agent/revenue` 仍被 `agent_revenue.enabled` 拒绝；
  - rollback 立即生效：`billing.saas_fee` 关闭 → `POST /v1/admin/tariffs` 403；rollback 恢复后不再被开关拒绝；`city_agent.enabled` 回滚到关闭版本后 `/v1/agent/dashboard` 重新 403；写 `feature_flag.rollback` 审计与历史。
- **BLOCKED（7）**：`password` 登录（T06）、代理工作台（T17）、代理分发任务/渠道账号（T18）、代理收益（T16）、账单列表（T16）、写计费费率（T16）等 501；真实浏览器 e2e 开关 403 展示（Playwright 未安装、前端页面未交付）。
- **GAP**：无。

### AC-09 工程初始化与 CI 一致性

- **验收标准**：monorepo 可构建、CI 绿、`make dev-up` 可用、OpenAPI 生成客户端一致。
- **状态**：PASS（静态核对）；实际执行 BLOCKED。
- **实际结果（静态）**：`TestAC09_EngineeringInitMakefileCIConsistency` PASS：
  - 根 `Makefile` 暴露 `dev-up/migrate-up/seed/test/test-go/test-integration/gen/gen-check/lint/build/ci` 及本任务新增 `test-acceptance`（默认回退 `TEST_DATABASE_URL`）；
  - `README.md` 含 `make dev-up → make migrate → make seed → make test` 步骤与依赖版本；
  - `.github/workflows/ci.yml` 含 backend（go vet / go test / 迁移 up-down-up，mysql:8.0 服务 + `TEST_DATABASE_URL`）、openapi（redocly lint + `make gen` 后 `git diff --exit-code`）、frontend（typecheck/test/build）三 job；
  - 生成产物存在且带“DO NOT EDIT”头（`services/api/internal/httpapi/openapi.gen.go`、`packages/api-client/src/generated/schema.d.ts`）；
  - 基础设施文件存在且 MySQL 8 服务带 healthcheck（`infra/docker-compose.dev.yml`、`infra/.env.example`、`infra/scripts/wait-for-deps.sh` 可执行位、`infra/mysql/init/01-create-test-db.sh`）；
  - 契约源 `services/api/openapi/openapi.yaml` + oapi-codegen 配置（版本固定 v2.4.1）+ 锁文件（`pnpm-lock.yaml`、`go.sum`）存在。
- **BLOCKED（1）**：`make dev-up`、`make migrate-up`、`make seed`、`make gen`、`make gen-check`、`pnpm install/typecheck/build/test` 与 GitHub Actions 运行结果——当前环境无 Docker 与 `node_modules`，无法实际运行；CI 绿需在 PR 上观察。

### AC-10 模块交付完整性

- **验收标准**：每个模块有可运行代码、API、界面、迁移脚本、测试数据、自动化测试与文档。
- **状态**：PASS（已交付范围硬断言）；未交付模块清单记录 GAP/BLOCKED。
- **实际结果（静态/运行时）**：`TestAC10_ModuleDeliveryChecklist` PASS：
  - 已交付 `internal/org`、`internal/user`：`service.go/repo.go/model.go/handlers.go/dto.go/doc.go` 齐全且有 `*_test.go`；`httpapi`、`platform/{authz,featureflag,apperr,audit,pilot}` 文件齐全；
  - 代表性端点探测：已交付端点正常响应（非 501），未交付端点 501 记 BLOCKED。
- **GAP（23）**：`internal/{trade,payment,social,channel,ops,billing,ai}` 仅有 `doc.go` 骨架且无自动化测试；`platform/{auth,notify,outbox,redis,storage}` 仅有 `doc.go`；迁移缺少 `0003_*`/`0004_*`；领域表缺失 36/36 张（`business_session,dish,session_menu_item,time_slot,booking,booking_item,redemption,payment,refund,reconcile_case,idempotency_record,content_post,media_asset,...`）；`apps/admin-web` 仅有 T01 占位页 `Home.tsx`；`apps/miniapp` 仅有 `pages/customer/home`；`docs/data-dictionary.md` 仅覆盖 A 组。
- **BLOCKED（15）**：`/v1/merchant/sessions`、`/v1/bookings`、`/v1/payments/{id}/mock-confirm`、`/v1/merchant/redemptions/lookup`、`/v1/merchant/share-cards`、`/v1/merchant/reviews`、`/v1/ideas`、`/v1/agent/dashboard`、`/v1/merchant/bills`、`/v1/admin/bills`、`/v1/admin/tariffs`、`/v1/ai/status`、`/v1/merchant/dashboard` 等（T06~T22 未交付）。

### AC-11 营业日收费（6.6 元/有效营业日 = 660 分）

- **验收标准**：同商户同日一单、不营业不收、退款调整；按已确认口径 6.6 元/有效营业日 = 660 分（`fee_type=saas_day_fee`）。
- **状态**：PASS（可执行部分）；计费语义 BLOCKED，契约/字典 GAP。
- **实际结果（静态/运行时）**：`TestAC11_SaaSBusinessDayBilling` PASS：
  - OpenAPI：`FeeType=saas_day_fee`、`ServiceDayBill` 含 `business_day/tariff_version/amount_fen/adjustment_fen/payable_fen/status`、`TariffVersionRequest` 含 `fee_type/amount_fen`、`BillAdjustRequest` 含 `adjustment_fen/reason`；
  - 660 分/6.6 元口径固化于 featureflag 注册表描述、`docs/api.md`、README、`openapi.yaml`；17 个 canonical keys 中 `billing.saas_fee` 存在且默认开启；文档/契约不含旧计费口径；
  - 运行时：默认开启时管理端/商户账单端点不被 `FEATURE_DISABLED` 拦截（到达 501 骨架）；关闭 `billing.saas_fee` 后 `POST /v1/admin/tariffs` 403 `FEATURE_DISABLED`，账单/费率查询与存量确认/调整/豁免/标记已付及 `GET /v1/merchant/bills` 按 bypass 放行；普通顾客访问 `GET /v1/admin/bills` 403 `FORBIDDEN`；未登录 401；商户员工可读 `GET /v1/merchant/bills`。
- **BLOCKED（14）**：有效营业日判定（已发布场次 + 至少一笔已支付/已确认/已核销订单；无场次不计费；跨午夜归日）、`UNIQUE(merchant_id, business_day, fee_type)` 并发幂等、`amount_fen=660`/`payable_fen` 计算、退款调整 `billing_adjustment`（全额/部分退款、负 `adjustment_fen`）、费率版本切换（`tariff_version`/`effective_from`）、`billing.saas_fee=false` 时定时任务不生成新账单（T15 未交付）。
- **GAP（4）**：`docs/data-dictionary.md` 尚未包含 `service_day_bill`/`tariff_version`/`billing_adjustment`/billing 组表结构；领域表 `service_day_bill`、`tariff_version`、`billing_adjustment` 尚未创建。

### AC-12 分享归因与数据最小化、跨平台身份不自动合并

- **验收标准**：`share_event.user_ref` 为哈希（无明文 openid/手机号）；不同 provider 相同昵称/头像产生两个独立 user；显式绑定后合并到同一 user 并留痕。
- **状态**：PASS（可执行部分）；分享事件落库/归因 BLOCKED，契约 GAP。
- **实际结果（静态/运行时）**：`TestAC12_ShareAttributionAndIdentity` PASS：
  - `ShareEventRequest` 含 `channel`（wechat/moments/miniapp/poster/other）、`event_type`（view/click/booking/share）、`visitor_id`、`occurred_at`、`metadata`；不含 openid/phone/provider_uid/user_ref 等身份原值；`POST /v1/share-events` 公开（`security: []`）；
  - `BindIdentityRequest` 含 `provider`（wechat_miniapp/wechat_oa/phone）、`confirm_merge` 且 provider 必填；`/v1/auth/bind`、`/v1/auth/identities`、`/v1/auth/identities/{id}` 存在；
  - 运行时：未登录绑定 401；未传 `confirm_merge=true` → 400 `VALIDATION_FAILED`（`details.fields` 含 `confirm_merge`）；`phone` 为空/不支持 provider → 400；微信类 provider 需授权码换取 → 501（BLOCKED）；显式确认绑定 phone 成功 200（不新建 user，审计 `auth.identity.bind` 含 `after` 快照）；同一手机号再次绑定当前用户 → 409；绑定到另一用户 → 409（不自动合并，用户数不变）；解绑他人 404；解绑本人 204 + 审计 `auth.identity.unbind`；仅剩一种登录方式解绑 → 409。
- **BLOCKED（6）**：`share_event` 落库与去重/归因（booking/click/view、`share_card_token` 归因、匿名 `visitor_id` 不落明文身份）、真实分享链路（分享卡 resolve → token → 事件上报）、两个 provider 相同昵称/头像产生两个独立 user 的端到端验证、微信授权码换取 `external_subject`（T06/T11 未交付）。
- **GAP（1）**：OpenAPI 契约缺少 `user_ref` 字段（仅 `visitor_id` 匿名访客标识），64 位哈希匿名引用契约待补齐。

### AC-13 重复核销/超卖防护、迟到回调对账、取消营业/地点变更通知与快照保留

- **验收标准**：取消营业 → 未完成订单进入取消/退款并写通知，已核销不变；变更地点后历史 `location_snapshot_json` 不变、`change_notice` 记录前后值；重复/并发核销 409 `ALREADY_REDEEMED`；超时释放；迟到回调对账。
- **状态**：PASS（可执行部分）；业务语义 BLOCKED，契约/表 GAP。
- **实际结果（静态/运行时）**：`TestAC13_BookingCancelLocationChangeAndSnapshot` PASS：
  - 契约：`POST /v1/merchant/sessions/{id}/cancel`、`PATCH /v1/merchant/sessions/{id}/location` 存在；`SessionLocationRequest` 含 `address`（必填）/`lat`/`lng`/`reason`；`/v1/bookings/{id}/acknowledge-change`、`/cancel`、`/refund` 存在；
  - `RuleSnapshot` 含 `deposit_ratio_bp`（0–10000，默认 2000=20%）、`cancel_cutoff_hours`（≥0，0 表示不设截止，默认 0）、`refund_policy_text`、`missed_policy_text`、`rule_version` 且全部 required；无与已确认口径冲突的旧计费表述；
  - 运行时：未登录上述接口 401；商户员工（仅 `trade.redeem`）操作取消/变更地点 403 `FORBIDDEN`（需 `session.edit`）；顾客调用商户端 403；关闭 `trade.booking` 时 owner 变更地点/取消营业按 bypass 到达 501 而非 `FEATURE_DISABLED`；关闭 `trade.payment` 时顾客确认变更/取消/退款 bypass 到达 501。
- **BLOCKED（11）**：取消营业 → 未完成订单取消/退款/通知、已核销不变；地点变更后 `location_snapshot_json` 不可变与 `change_notice` 前后值、顾客确认/拒绝；重复/并发核销 409 `ALREADY_REDEEMED`；超时未支付释放库存/时段；迟到支付回调 `reconcile_case` 与幂等回调；提前通知取消全额退（无截止线）、开席后/爽约不退、商户取消/变更地点全退、订金规则 `rule_snapshot` 校验（T09/T10 未交付）。
- **GAP（9）**：OpenAPI 缺少 `location_snapshot`、`change_notice`、`notification` 契约；领域表 `business_session`、`booking`、`redemption`、`payment`、`refund`、`reconcile_case` 尚未创建。

### AC-14 评价仅认证消费、低分不可仅因低分删除、举报/申诉留痕

- **验收标准**：未核销评价 → 422 `RULE_VIOLATION`；核销后可评；1 星 `status=published` 不因低分隐藏；被举报 `uphold` 后 `hidden` 且 `moderation_case` 有 `handling_note/handled_by`；申诉生成新 case；`review` 唯一约束。
- **状态**：PASS（可执行部分）；业务语义 BLOCKED，契约/表 GAP。
- **实际结果（静态/运行时）**：`TestAC14_ReviewModerationAndAppeal` PASS：
  - 契约：`POST /v1/bookings/{id}/review`（摘要“仅 redeemed”）、`CreateReviewRequest`（`rating` 1–5 required）；错误码表含 `RULE_VIOLATION`(422)、`ALREADY_REDEEMED`(409)；`/v1/moderation/reports`(201)、`/v1/moderation/cases/{id}/appeal`(201)、`/v1/moderation/mine`(200)、`/v1/admin/moderation-cases`(200)、`/:id/resolve`(200)、`/:id/appeals/decide`(200) 存在；`ReportRequest`/`AppealRequest`/`ModerationResolveRequest` 字段齐全；`/v1/merchant/reviews`、`/:id/reply`、`/:id/report` 存在；
  - 运行时：关闭 `review.enabled` 时提交评价 403 `FEATURE_DISABLED(review.enabled)`（无 bypass），商户评价列表/回复/举报、点赞 `POST /v1/reviews/{id}/reactions` 仍 bypass 到达 501；开启后到达 501 骨架；商户员工（无 `content.publish`）回复/举报 403；顾客调用商户端 403；未登录 401；普通顾客调用管理端审核接口 403；管理端审核不受 `review.enabled` 影响。
- **BLOCKED（14）**：未核销订单评价 422 `RULE_VIOLATION`、核销后可评、每单唯一、1 星低分 `published` 不隐藏、举报 `uphold` 后 `hidden` 且工单记录处置说明/处理人、申诉新 case 与平台复核裁决、全程留痕（T11 未交付）。
- **GAP（7）**：`ReviewStatus` 枚举缺少 `published`/`hidden`（当前仅 pending/approved/rejected）；`ModerationCase` 缺少 `handling_note`/`handled_by`（当前为 `resolution_note`/`resolved_by`）；领域表 `review`、`moderation_case`、`booking` 尚未创建。

### AC-15 共创提议→回复→采纳→试做→上架→命名需同意

- **验收标准**：全流程状态可见；`launched` 时 `dish_id` 非空、`consent_record_json` 记录同意；无同意禁止昵称命名并 422；`idea_vote` 唯一；`POST /v1/ideas` 不信任客户端伪造 `merchant_id`。
- **状态**：PASS（可执行部分）；业务语义 BLOCKED，契约/表 GAP。
- **实际结果（静态/运行时）**：`TestAC15_CoCreationIdeaLifecycle` PASS：
  - 契约：`/v1/ideas`（GET 公开 / POST 顾客 201）、`/v1/ideas/{id}`（GET 公开 200）、`/v1/ideas/{id}/votes`（POST 200 / DELETE 204）、`/v1/ideas/{id}/comments`（POST 201）、`/v1/merchant/ideas`（GET）、`/v1/merchant/ideas/{id}/{reply,accept,reject,trial,launch}`（POST）存在；`IdeaStatus` 含 submitted/voting/accepted/rejected/trial/launched/archived；`CoCreationIdea` 含 `merchant_reply/reply_at/launched_dish_id/consent_record/vote_count/comment_count`；`IdeaCreateRequest`/`IdeaLaunchRequest`/`CommentRequest` 字段齐全；
  - 运行时：关闭 `co_creation.enabled` 时 `POST /v1/ideas`、投票、评论 403 `FEATURE_DISABLED(co_creation.enabled)`（无 bypass）；提议列表/详情（公开）与 DELETE votes、商户端 actions 按 bypass 到达 501；开启后到达 501 骨架；未登录写接口 401；商户员工调用回复/采纳/拒绝/试做/上架 403（ownerOnly）；顾客调用商户端 403。
- **BLOCKED（22）**：提议全流程 `submitted→reply→accepted→trial→launched`（`launched_dish_id` 非空、`consent_record_json` 落库）、无同意 422、重复投票唯一约束/幂等、取消投票票数回退、伪造 `merchant_id` 不信任、跨商户 404/403、审计留痕（T11 未交付）。
- **GAP（4）**：OpenAPI 仅声明 `consent_record`(string)，缺少 `consent_record_json` 结构化同意记录；领域表 `co_creation_idea`、`idea_vote`、`dish` 尚未创建。

### AC-16 文档与运行手册

- **验收标准**：`docs/` 含架构设计、数据字典、OpenAPI/接口说明、部署与运行手册（含备份恢复演练记录、生产配置说明）、验收报告；`infra/scripts/backup.sh` 与 `restore.sh` 演练可恢复出可查询数据。
- **状态**：PASS（文档评审可执行部分）；备份恢复演练与 T22/T14 交付物 BLOCKED/GAP。
- **实际结果（静态文档评审）**：`TestAC16_DocsAndRunbook` PASS（报告落盘后复跑）：
  - `docs/README.md` 引用 `acceptance-report`；`docs/api.md` 含 `FEATURE_DISABLED`、`WHITELIST_REQUIRED`、`RULE_VIOLATION`、`ALREADY_REDEEMED`、`NOT_IMPLEMENTED` 错误码；`docs/data-dictionary.md` 覆盖 `platform`、`city`、`merchant`、`audit_log`、`feature_flag`、`pilot_whitelist`；
  - 本报告覆盖 AC-01~AC-16、660 分/6.6 元口径、NE- 追溯映射、缺陷清单与阻塞说明，并含 PASS/BLOCKED/GAP 状态标识；`docs/acceptance-report.md`、`docs/api.md`、`docs/data-dictionary.md`、`services/api/openapi/openapi.yaml`、根 `README.md` 均不含旧计费口径；
  - `services/api/tests/README.md` 说明 `acceptance`、`TEST_ACCEPTANCE_DATABASE_URL`、`test-acceptance`；`Makefile` 提供 `test-acceptance:` 目标；
  - 运行时 `/healthz`、`/readyz` 200（测试服务健康）。
- **BLOCKED（1）**：备份→恢复演练（`backup.sh` → `restore.sh` 恢复出可查询数据并留存演练记录）依赖 T22 部署与备份脚本交付。
- **GAP（9）**：缺少 `docs/runbook.md`、`docs/deployment.md`（T22）、`docs/metrics.md`（T14）、`infra/docker-compose.prod.yml`、`infra/Caddyfile`、`infra/scripts/backup.sh`、`infra/scripts/restore.sh`、`services/api/Dockerfile`（T22）；`docs/` 尚未归档架构设计基线（当前见 issue I74-74 附件）。

---

## 5. 缺陷 / 缺口 / 观察项清单

> 说明：本任务交付的是验收脚本与报告；截至当前 HEAD，业务实现尚未交付（T06~T22 仍为阶段 5–9 的进行中/待办任务），因此以下条目以“缺口（GAP）/阻塞（BLOCKED）”登记并给出责任任务，便于协调人分派。严重程度按 QA 规范：P0 致命、P1 严重、P2 一般、P3 轻微。

| 编号 | 标题 | 关联 AC / 需求 | 严重程度 | 测试环境 | 复现步骤 | 预期结果 | 实际结果 | 责任方（任务） | 状态 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| DEF-AC-01 | 业务模块未交付导致业务端点均为 501 骨架（交易/场次/支付/内容/账单/AI/渠道/代理） | AC-01~AC-15；NE-03、NE-04、NE-05、NE-06、NE-07、NE-09 | P1 | 本地 go1.23.12 + MySQL 8.0.40（`deliciousfood_test`） | 运行 `go test ./tests/acceptance/... -v`；或 `POST /v1/bookings`、`GET /v1/merchant/sessions` 等 | 业务端点按 OpenAPI 实现并返回业务结果 | 端点返回 `501 NOT_IMPLEMENTED`，脚本记 BLOCKED（首轮 259 条，报告落盘后 260 条） | T06/T07/T08/T09/T10/T11/T14/T15/T18/T20（后端业务模块） | 待交付 |
| DEF-AC-02 | 领域迁移 0003/0004 缺失，36/36 张领域表未创建 | AC-06、AC-10、AC-11、AC-13、AC-14、AC-15；NE-01-07、NE-03、NE-04、NE-06 | P1 | 同上 | 检查 `services/api/migrations/` 与测试库表清单 | 全部逻辑表落库且约束齐全 | 仅 0001/0002，领域表缺失 36/36 | T09/T10/T11/T15（按域拆分迁移） | 待交付 |
| DEF-AC-03 | 业务模块（internal/{trade,payment,social,channel,ops,billing,ai}）仅 doc.go 骨架且无自动化测试 | AC-10；NE-01-07、NE-02~NE-10 | P1 | 同上 | `ls services/api/internal/<mod>` | 每模块含 service/repo/model/handlers/dto 与 `*_test.go` | 仅 `doc.go`；23 条 GAP | T09/T10/T11/T14/T15/T18/T20 | 待交付 |
| DEF-AC-04 | 前端页面未交付（admin-web 仅 Home.tsx；miniapp 仅 customer/home） | AC-04、AC-10；NE-02-01/02/03、NE-MVP-C/S | P1 | 同上（`node_modules` 未安装） | 检查 `apps/*/src/pages` | 三端页面与流程可用 | 仅 T01 占位页；Playwright 11 用例未执行 | T07/T08/T12/T13/T16/T17/T19/T21 | 待交付 |
| DEF-AC-05 | 缺少 `docs/runbook.md`、`docs/deployment.md`、`docs/metrics.md` 及生产部署/备份恢复脚本 | AC-16；NE-01-07、NE-01-08 | P2 | 静态文件检查 | 检查 `docs/`、`infra/`、`services/api/Dockerfile` | 文档与脚本齐全，备份恢复演练可恢复出可查询数据 | 缺失 8 项交付物；备份恢复演练 BLOCKED | T22（部署/备份）、T14（metrics） | 待交付 |
| DEF-AC-06 | OpenAPI 契约缺少 `user_ref`（仅 `visitor_id`） | AC-12；NE-10-01、NE-08-03 | P2 | 静态检查 `services/api/openapi/openapi.yaml` | 检索 `ShareEventRequest` 字段 | 含 64 位哈希 `user_ref`，无明文身份字段 | 仅 `visitor_id`，GAP | T11 / T02 契约维护 | 待修复 |
| DEF-AC-07 | OpenAPI 契约缺少 `location_snapshot`、`change_notice`、`notification` | AC-13；NE-03-09、NE-03-08 | P2 | 同上 | 检索 `Booking`/`RuleSnapshot` 及变更通知 schema | 契约含地点快照、变更通知、通知记录 | 缺少 3 个契约，GAP | T09/T10/T11 + T02 | 待修复 |
| DEF-AC-08 | `ReviewStatus` 缺 `published`/`hidden`；`ModerationCase` 缺 `handling_note`/`handled_by` | AC-14；NE-04-03、NE-04-06 | P2 | 同上 | 检查 `ReviewStatus`、`ModerationCase` schema | 与验收口径一致，可表达低分发布与被处置隐藏及处置留痕 | 枚举仅 pending/approved/rejected；字段为 resolution_note/resolved_by | T11 + T02 | 待修复 |
| DEF-AC-09 | OpenAPI 仅声明 `consent_record`(string)，缺 `consent_record_json` | AC-15；NE-04-05 | P2 | 同上 | 检查 `CoCreationIdea`/`IdeaLaunchRequest` | 结构化同意记录落库契约 | 仅字符串字段，GAP | T11 + T02 | 待修复 |
| DEF-AC-10 | OpenAPI AI 契约缺 `uncertainty_note`、`generation_job`、`output.degraded` | AC-05；NE-09-02、NE-09-06 | P2 | 同上 | 检查 `AiAdvice`/`AiAdviceRequest`/`/v1/ai/status` | 契约表达降级状态、生成任务、不确定性说明 | 缺少 3 项，GAP | T20 + T02 | 待修复 |
| DEF-AC-11 | `docs/data-dictionary.md` 未覆盖 billing 组表（`service_day_bill`/`tariff_version`/`billing_adjustment`）及 B/C 组领域表 | AC-11、AC-10；NE-01-07、NE-06-01 | P2 | 静态检查 | 阅读 `docs/data-dictionary.md` | 覆盖全部已落库表 | 仅 A 组；GAP | T15/T09/T10/T11/T14 随迁移补齐 | 待补齐 |
| DEF-AC-12 | 本机无法执行 `make dev-up`/`pnpm build`/Playwright/`weapp` 构建（无 Docker、无 `node_modules`、Playwright 未安装、根 `package.json` 未声明 `@playwright/test`） | AC-04、AC-09；NE-08-04 | P2 | 本地环境 | 执行 `make dev-up` 或 `pnpm exec playwright test` | 干净机器按 README 可复现 | 命令不可用；已记 BLOCKED，未伪造 | T01/T03（工程依赖与 Playwright 声明）、CI/环境 | 待环境/依赖补齐 |
| DEF-AC-13 | 备份→恢复演练未执行、架构基线未归档 `docs/` | AC-16；NE-01-07 | P2 | 同上 | 检查 `infra/scripts/` 与 `docs/` | 演练记录与基线文档在 `docs/` | 缺失；BLOCKED/GAP | T22、T02/T24 | 待交付 |
| OBS-AC-01 | `POST /v1/share-events` 为公开操作（`security: []`），携带顾客令牌时不触发白名单门禁 | AC-06；NE-01-06、NE-10-01 | P3 | 本地测试库 | 白名单开启时带顾客令牌调用 `POST /v1/share-events` | 若需归属用户/限流应在 handler 解析可选会话 | 直接用公开通道（当前 501） | T11（handler 内处理） | 观察项 |
| OBS-AC-02 | `e2e/helpers.ts` 的 `blocked()` 未被 spec 使用，spec 统一用 `test.skip(...)` 标注 BLOCKED | AC-04 | P3 | 静态检查 | 检索 `e2e/specs` | 统一阻塞语义 | `blocked()` 未调用（无功能影响） | T23 后续清理或前端任务统一 | 观察项 |
| OBS-AC-03 | 仓库中数据字典实际跟踪路径为 `Docs/data-dictionary.md`（大写 D），而 `docs/README.md`、README 与测试均按 `docs/data-dictionary.md` 引用；macOS 大小写不敏感文件系统上不可见，Linux 上会出现两个目录（始终是两份独立目录，`docs/` 下没有 data-dictionary.md） | AC-16、AC-09 | P3 | 静态检查 `git ls-tree`；Linux 大小写敏感文件系统（APFS 区分大小写卷模拟） | `git ls-tree -r HEAD --name-only \| grep -i data-dictionary`；在区分大小写卷上运行验收包 | 统一为 `docs/` 小写目录 | 验收脚本 `repoPath` 已改为逐段大小写不敏感回溯、仅采纳最终文件存在的候选，Linux 上能正确定位 `Docs/data-dictionary.md`（Run 7 验证 22/22 PASS）；`Docs/` 目录本身未重命名（避免与 T02/T04 冲突），建议后续任务统一路径 | T02/后续文档维护任务 | 观察项 |

> 无 P0 缺陷。P1 均为“业务实现尚未交付”的阶段性问题（Stage 5 按计划推进），不视为已交付版本的实现缺陷，但当前不能给出通过验收。

---

## 6. 回归测试结果与遗留风险

### 6.1 本轮执行记录

| 轮次 | 时间 | 命令 | 结果 |
| --- | --- | --- | --- |
| Run 1 | 2026-12-22 08:37 | `go test ./tests/acceptance/... -count=1 -p 1 -v`（`TEST_ACCEPTANCE_DATABASE_URL` 指向 `deliciousfood_test`） | 21 PASS / 1 FAIL（仅 `TestAC16_DocsAndRunbook`：报告文件不存在），耗时 4.163s |
| Run 2 | 2026-12-22（报告落盘，修正 AC-16 为读取文件内容后） | 同上 | 22 PASS / 0 FAIL，耗时 4.201s |
| Run 3 | 2026-12-22（立即重复运行） | 同上 | 22 PASS / 0 FAIL，耗时 3.863s |
| Run 4 | 2026-12-22（`gofmt -w` 后） | 同上 | 22 PASS / 0 FAIL，耗时 4.119s |
| Run 5 | 2026-12-22（`repoPath` 跨平台大小写兼容修正后） | 同上 | 22 PASS / 0 FAIL，耗时 4.214s；BLOCKED 260 / GAP 60 / OBS 1 |
| Run 6 | 2026-12-22（提测前最终复跑） | 同上 | 22 PASS / 0 FAIL，耗时 3.983s；BLOCKED 260 / GAP 60 / OBS 1 |
| Run 7 | 2026-12-22（返工后，Linux 大小写敏感模拟：APFS 区分大小写卷上的仓库副本，`docs/` 与 `Docs/` 为独立目录） | `go test -count=1 -p 1 ./tests/acceptance/... -v`（同一 `deliciousfood_test`） | 22 PASS / 0 FAIL，耗时 4.017s；BLOCKED 260 / GAP 60 / OBS 1（与 Run 6 一致） |
| Run 8 | 2026-12-22（返工后，本地 macOS；`make test-acceptance`） | `make test-acceptance`（`TEST_ACCEPTANCE_DATABASE_URL` 指向 `deliciousfood_test`） | 22 PASS / 0 FAIL，耗时 4.022s；BLOCKED 260 / GAP 60 / OBS 1（`go test -v` 同结果，耗时 3.937s） |
| Run 9 | 2026-12-22（返工后，无验收 DSN，模拟 CI `make test-go`） | `go test ./...`（未设置 `TEST_ACCEPTANCE_DATABASE_URL`；本地 macOS 与 APFS 区分大小写卷副本各执行一次；`TEST_DATABASE_URL` 指向测试库） | 退出码 0；acceptance 包 `ok`（`TestAC16_DocsAndRunbook` PASS，其余 21 个 SKIP；无 FAIL）；integration 及其他包 PASS |

### 6.2 复跑记录

- Run 2~Run 6：`ok github.com/imalvingao/DeliciousFood/services/api/tests/acceptance`，22 个测试函数全部 PASS；各轮结果一致（无状态残留，`resetSchema` 生效）。
- Run 1 → Run 2 期间修正：`ac16_docs_runbook_test.go` 原先对 `docs/*.md` 调用 `mustExistRepoFile` 却把返回值当文件内容做 `strings.Contains`，导致所有内容断言失败；已改为 `mustReadRepoFile`（真实缺陷，已在提测前修复并复跑）。
- **v1.1 返工（T23 核验缺口 1）**：PR #5 首版 head `c7692a6` 的 CI Backend 任务在 Linux 上失败——`TestAC11_SaaSBusinessDayBilling` 与 `TestAC16_DocsAndRunbook` 报 `open ../../../../docs/data-dictionary.md: no such file or directory`。根因：仓库中数据字典实际跟踪在 `Docs/data-dictionary.md`（大写 D），Linux 大小写敏感文件系统上 `docs/` 与 `Docs/` 是两个目录；旧版 `resolveRepoPath` 逐段 `EqualFold` 找到第一个名为 `docs` 的目录即停止，未校验后续路径是否存在。修复：
  1. `ac04_frontend_same_api_test.go`：`resolveRepoPath` 改为先按原始大小写校验完整路径，失败后逐段枚举大小写不敏感候选并递归回溯，仅采用使最终文件真实存在的候选（`docs/README.md`、`api.md`、`acceptance-report.md` 仍解析到 `docs/`，`data-dictionary.md` 在 Linux 上解析到 `Docs/`）；未重命名 `Docs/`，路径不统一问题继续登记为 OBS-AC-03。
  2. `ac11_saas_billing_test.go`：在静态契约/文档断言与 `acSetup` 之间增加判定——未设置 `TEST_ACCEPTANCE_DATABASE_URL` 时静态断言已实际执行（失败即 FAIL），随后 `t.Skip` 跳过依赖真实 MySQL 的运行时开关矩阵；设置验收 DSN 时行为不变（全部 22 个用例真实执行）。
  3. 验证：Run 7（APFS 区分大小写卷上的仓库副本，`docs/` 与 `Docs/` 独立）有 DSN 22/22 PASS、无 DSN 时 acceptance 包 `ok`（acceptance 1 PASS / 21 SKIP）；Run 8 本地 macOS `make test-acceptance` 22/22 PASS；Run 9 本地与区分大小写副本无验收 DSN 执行 `go test ./...` 退出码 0（integration 等其他包 PASS）。
  4. CI 核验：返工提交推送至 PR #5 后，GitHub Actions 的 3 个任务（Backend / OpenAPI / Frontend）均为 success；Backend 日志中 `services/api/tests/acceptance` 包为 `ok`（无 DSN 时静态用例执行、运行时用例 Skip）。PR：https://github.com/imalvingao/DeliciousFood/pull/5 。
- 回归方式：后续每个业务模块合入后，重新执行 `make test-acceptance`；脚本内 BLOCKED 项会因端点不再返回 501 而自动进入真实断言；若断言失败即暴露缺陷并登记。

### 6.3 遗留风险

1. **BLOCKED 断言未覆盖**：库存并发、核销幂等、超时 vs 迟到回调、取消退款金额、账单唯一约束/660 分计算、评价/共创/分享归因、AI 降级等业务语义尚无运行时验证；模块交付后需一轮完整回归。
2. **契约与已确认口径的偏差**：DEF-AC-06~10 涉及的 OpenAPI 字段/枚举缺失可能导致前后端契约不一致，需在 T02 契约维护中统一。
3. **环境限制**：Docker/`node_modules` 缺失，编译构建、`make dev-up`、Playwright 与 `weapp` 构建未验证；需在干净环境/CI 中补跑。
4. **Playwright 脚本未执行**：11 个用例全部未运行；页面交付后需先安装 Playwright 依赖并实际执行，BLOCKED 用例不得视为通过。
5. **部署/备份恢复未演练**：T22 交付后需执行 `backup.sh → restore.sh` 演练并留存记录。

---

## 7. 下一步行动与协作

| 序号 | 行动 | 协作对象 | 依赖 |
| --- | --- | --- | --- |
| 1 | 交付 T06（认证登录与跨平台身份绑定，含微信授权码换码）、T09（场次/菜单/库存/时段） | 后端开发（对应任务智能体） | Stage 5 进行中 |
| 2 | 交付 T10（预订/支付/超时/回调/核销/退款）、T11（内容/共创/评价/举报/分享归因） | 后端开发 | T09 后 |
| 3 | 交付 T14（城市运营与代理解锁）、T15（营业日收费 660 分/退款调整/费率/收益账本）、T18（渠道适配/账号矩阵/分发/归因）、T20（AI 与降级） | 后端开发 | Stage 6–9 |
| 4 | 补齐 OpenAPI 契约差距（DEF-AC-06~10）并在 `make gen` 后校验生成一致 | T02 契约维护 / 对应业务任务 | 与 1–3 并行 |
| 5 | 交付前端页面（T07/T08/T12/T13/T16/T17/T19/T21）并声明 `@playwright/test` 依赖，实际运行 `e2e/` 三端用例 | 前端开发 | 对应 Stage 6–9 |
| 6 | 交付 T22 部署/备份恢复脚本与 `docs/runbook.md`、`docs/deployment.md`，执行备份恢复演练；T14 补 `docs/metrics.md` | 后端/运维、T22、T14 | Stage 9 |
| 7 | 模块合入后重跑 `make test-acceptance`，逐项关闭 BLOCKED/GAP，更新本报告并提交 T24 全量集成验收 | QA + 协调人 | 持续 |

---

## 附：验收脚本清单

- Go 验收脚本：`services/api/tests/acceptance/`（`harness_test.go` + `ac01`~`ac16` 测试文件，共 22 个顶层 Test）
- Playwright 脚本：`e2e/playwright.config.ts`、`e2e/helpers.ts`、`e2e/specs/{customer-h5,merchant-h5,admin-web}.spec.ts`（11 个用例）、`e2e/README.md`
- 运行说明：`services/api/tests/README.md`、根 `Makefile`（`test-acceptance`）
- 文档：`docs/README.md`、`docs/api.md`、`docs/data-dictionary.md`、本报告
