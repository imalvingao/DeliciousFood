# 接口说明（API 契约与统一约定）

> 版本：T02 契约骨架（I74-80，2026-12-21）；T05 增补权限链、功能开关、白名单与审计（I74-83，2026-12-22）
> 契约唯一源：`services/api/openapi/openapi.yaml`（OpenAPI 3.0.3）
> 依据：系统架构设计 v0.1 §3（权限链与功能开关）、§5（API 设计规范）与 §8（工程规范）

本文档说明接口契约的整体约定、错误码、中间件行为与生成管线；具体路径、参数与 Schema 以 `services/api/openapi/openapi.yaml` 为准。

---

## 1. 基础约定（架构 §5.1）

| 项 | 约定 |
|---|---|
| 基础路径 | 业务接口均在 `/v1` 下（`/healthz`、`/readyz` 为系统探针，不在 `/v1` 下） |
| 请求/响应格式 | `application/json; charset=utf-8`；时间使用 RFC3339（UTC），金额字段单位为分（`*_fen`） |
| 认证 | 除显式 `security: []` 的公开接口外，均需 `Authorization: Bearer <token>` |
| 请求追踪 | 请求可携带 `X-Request-Id`（≤64 字符，超长或缺失时服务端生成 26 位 ULID）；响应头回显 `X-Request-Id`，错误体 `error.request_id` 与之一致 |
| 分页 | 查询参数 `?page=1&page_size=20`（`page ≥ 1`，`page_size` 1–100）；响应体 `{ "items": [], "page": 1, "page_size": 20, "total": 0 }` |
| 成功响应 | 资源 JSON（200/201）；异步任务 202 返回 `{ "job_id", "status" }`；204 无响应体 |
| 幂等 | 写接口支持 `Idempotency-Key` 请求头或请求体 `idempotency_key`（最大 128 字符），见 §5 |
| 错误响应 | 统一错误体 `{ "error": { "code", "message", "details", "request_id" } }`，见 §2 |
| 版本演进 | 破坏性变更需 `/v2` 或兼容字段（§5.4）；任何接口变更必须先改 `openapi.yaml` 再 `make gen` |

---

## 2. 统一错误体与错误码（架构 §5.2）

```json
{
  "error": {
    "code": "VALIDATION_FAILED",
    "message": "请求参数校验失败",
    "details": { "fields": [{ "field": "page", "message": "页码必须大于等于 1" }] },
    "request_id": "01J..."
  }
}
```

- `code`：稳定业务错误码（见下表，定义于 `x-error-code-status` 与 `components.schemas.Error.code`）。
- `message`：面向调用方的中文提示，不透传数据库/内部错误细节。
- `details`：可选，按错误码提供结构化细节（如 `VALIDATION_FAILED` 的 `fields`）。
- `request_id`：与响应头 `X-Request-Id` 一致，用于日志检索。

| 错误码 | HTTP 状态 | 含义 |
|---|---|---|
| `VALIDATION_FAILED` | 400 | 请求参数/请求体校验失败（`details.fields`） |
| `UNAUTHENTICATED` | 401 | 缺少/无效/过期令牌 |
| `FORBIDDEN` | 403 | 已认证但无操作权限 |
| `FEATURE_DISABLED` | 403 | 功能开关未开启 |
| `WHITELIST_REQUIRED` | 403 | 邀请制/白名单阶段未开放 |
| `NOT_FOUND` | 404 | 资源不存在或不可见（含未匹配路由） |
| `CONFLICT` | 409 | 通用资源冲突 |
| `INVALID_STATE_TRANSITION` | 409 | 当前状态不允许该流转 |
| `STOCK_INSUFFICIENT` | 409 | 库存不足 |
| `SLOT_FULL` | 409 | 场次时段已约满 |
| `ALREADY_REDEEMED` | 409 | 已核销，禁止重复核销 |
| `IDEMPOTENCY_CONFLICT` | 409 | 同一幂等键携带了不同请求体 |
| `BOOKING_EXPIRED` | 409 | 预订已超时关闭/过期 |
| `SESSION_NOT_OPEN` | 409 | 场次尚未开放 |
| `DUPLICATE_REVIEW` | 409 | 重复评价 |
| `GONE` | 410 | 内容已失效/下架 |
| `RULE_VIOLATION` | 422 | 不满足业务规则 |
| `RATE_LIMITED` | 429 | 触发限流 |
| `INTERNAL_ERROR` | 500 | 服务内部错误（含 panic 兜底、非预期错误归一化） |
| `DEPENDENCY_UNAVAILABLE` | 503 | 依赖不可用（如 `/readyz` 数据库检查失败） |
| `NOT_IMPLEMENTED` | 501 | T02 契约骨架占位接口统一返回 |

错误码常量定义于 `services/api/internal/platform/apperr`（`apperr.Codes()` 与契约测试双向校验，保持与 OpenAPI 一致）。

---

## 3. 认证与鉴权（T05 统一权限链）

- 认证中间件：`services/api/internal/httpapi/auth.go`；T05 会话解析：`services/api/internal/app/session_resolver.go`（`app.SessionResolver`）。
- 受保护操作：`AllOperations` 中除去 `PublicOperations`（OpenAPI 中 `security: []` 的 17 个公开操作）之外的全部操作。
- 公开操作（17）：`GET /healthz`、`GET /readyz`、`POST /v1/auth/login`、`GET /v1/cities`、`GET /v1/merchants/{id}/today`、`GET /v1/merchants/{id}`、`GET /v1/merchants/{id}/sessions`、`GET /v1/merchants/{id}/sessions/{sid}`、`GET /v1/merchants/{id}/contents`、`GET /v1/channels`、`POST /v1/payments/callback/{provider}`、`POST /v1/refunds/callback/{provider}`、`GET /v1/ideas`、`GET /v1/ideas/{id}`、`GET /v1/content`、`POST /v1/share-events`、`POST /v1/share-cards/{token}/resolve`。
- 缺少 `Authorization` 或格式非 `Bearer <token>`：返回 401 `UNAUTHENTICATED`。
- `app.SessionResolver.Resolve`（`TokenResolver` 实现，`cmd/api/main.go` 在 DB 可用时装配）：
  - 令牌为不透明令牌，服务端仅保存 `SHA-256 hex(token)`；
  - 查询 `auth_session`：`token_hash` 匹配、`revoked_at IS NULL` 且 `expires_at > now`，否则 401 `UNAUTHENTICATED`（`令牌无效或已过期`）；
  - 再查 `user`：不存在或 `status != active`（含已冻结）返回 401 `UNAUTHENTICATED`（`登录状态已失效`）；冻结用户时（`POST /v1/admin/users/{id}/freeze`）撤销该用户全部活跃 session，会话立即失效；
  - 角色取自 `role_grant` 活跃授权（去重），末尾追加 `customer`，写入 `Session{UserID, Roles, TokenID}`。
- 会话上下文：`Session{UserID, Roles, TokenID}`，通过 `SessionFrom(c)` 获取；角色守卫 `RequireRoles(...)` / `RequireRole(...)`：无会话 401 `UNAUTHENTICATED`，角色不匹配 403 `FORBIDDEN`。
- 日志中 `user_id` 仅输出 `HashUserID`（SHA-256 前 12 位十六进制），不记录令牌原文。

### 3.1 细粒度授权 `Authz.Require(permission, scope)`

实现：`services/api/internal/platform/authz/authz.go`（`Authorizer.Require` 与 `DBStore`，实时查询 `role_grant` 不缓存）；HTTP 路由映射：`services/api/internal/httpapi/t05_middleware.go`（`RouteAuthorizer`）。

判定链（每次请求实时执行）：

1. token → session（认证中间件，见上）；
2. `role_grant`：按 `user_id` 查 `status='active'` 的授权（`created_at ASC, id ASC`），范围 `scope_type ∈ {platform, city, merchant}`；
3. 作用域归属校验：授权的 `scope_id` 匹配请求作用域（`platform` 要求 `scope_id` 为空；`city`/`merchant` 要求 `scope_id` 等于请求的城市/商户 ID）；**请求作用域只取自授权决策、路径参数与已认证会话，绝不取自请求体**；
4. 代理角色附加校验：`city_agent` 需在 `agent_city` 有活跃城市授权（`status='active'` 且未被撤销），否则拒绝（`agent_city_inactive`）；
5. 权限点校验：按角色取有效权限集合（`platform_admin`/`city_operator`/`city_agent`/`merchant_owner` 为空配置表示全部；`merchant_staff` 为空时默认 `trade.redeem`，非空取 `permissions_json` 集合）；
6. 任一授权满足角色、作用域、权限 → 放行，授权决策写入请求上下文（`Decision{Allowed, GrantID, Role, ScopeType, ScopeID, Permissions}`）；否则拒绝。

拒绝原因（写入 `authz.denied` 审计 `after.reason`）：`no_grant`（无匹配授权/无授权）、`scope_mismatch`（范围不匹配）、`permission_missing`（缺少权限点）、`agent_city_inactive`（代理城市授权失效）。拒绝统一返回 403 `FORBIDDEN`（`没有操作权限`）；`Store` 读取出错返回 503 `DEPENDENCY_UNAVAILABLE`；无会话返回 401 `UNAUTHENTICATED`。

角色与路由规则（`routeAuthzRule`）：

| 路由前缀 | 允许角色 | 权限点要求 |
|---|---|---|
| `/v1/admin/*` | `platform_admin` | `/v1/admin/feature-flags*`、`/v1/admin/pilot-whitelist` → `flag.manage`；`/v1/admin/bills*`、`/v1/admin/tariffs*` → `billing.manage`；`/v1/admin/agents*`（非 GET）、`/v1/admin/role-grants*`、`/v1/admin/users/*`（非 GET）→ `agent.grant`；其余仅需角色 |
| `/v1/agent/*` | `city_operator`、`city_agent`（`platform_admin` 可代管，`RequireAgentCity` 对 `city_agent` 生效） | 角色 + 代理城市活跃授权 + 对应权限点 |
| `/v1/merchant/*` | GET：`merchant_owner`、`merchant_staff`；写：按资源细分 | `/v1/merchant/profile`、`/v1/merchant/staff*`、`/v1/merchant/ideas/*`、`/v1/merchant/channel-accounts` 仅 owner；`/v1/merchant/redemptions`、`/v1/merchant/redemptions/lookup`、`/v1/merchant/orders/:id/confirm` → `trade.redeem`；`/v1/merchant/contents*`、`/v1/merchant/content-posts/:id/reviews/:reviewId/reply`、`/v1/merchant/media/*`、`/v1/merchant/share-cards`、`/v1/merchant/reviews/:id/reply|report` → `content.publish`；`/v1/merchant/sessions*`、`/v1/merchant/time-slots*`、`/v1/merchant/session-menu-items*`、`/v1/merchant/dishes*` → `session.edit`；其余写接口按最小权限仅 owner |
| 其他受保护路由 | 任意有效会话（`customer` 默认具备） | 无额外角色/权限要求 |

权限点常量：`billing.manage`、`flag.manage`、`agent.grant`、`trade.redeem`、`trade.refund`、`content.publish`、`session.edit`。

### 3.2 功能开关（Feature Flag）

- 规范键（17 个，固化于 `services/api/internal/platform/featureflag/keys.go`，禁止自造别名）：`trade.payment`、`trade.booking`、`content.publish`、`content.creation`、`co_creation.enabled`、`channel.external`、`city_agent.enabled`、`city_official_account.enabled`、`billing.saas_fee`、`agent_revenue.enabled`、`ai.material`、`ai.business`、`ai.city`、`pilot.whitelist_only`、`review.enabled`、`moderation.auto_approve`、`booking.trial_no_payment`。
- 注册表与默认值（`registry.go`，DB 无任何覆盖行且无环境变量覆盖时生效）：

| 规范键 | 默认 | 说明 |
|---|---|---|
| `trade.payment` | true | 交易支付（新建支付单/发起支付）；关闭后已有订单查询/取消/退款/核销仍允许 |
| `trade.booking` | true | 交易预订（新下单、场次发布/复制/改期）；已有场次查询仍允许 |
| `content.publish` | true | 内容发布（新建/提交分发任务）；已有任务查看/撤回/人工回填仍允许 |
| `content.creation` | true | 内容创作（新建/编辑内容、素材上传） |
| `co_creation.enabled` | true | 共创（提议/投票/评论/商户响应）；首期生产 seed 置 false |
| `channel.external` | false | 外部渠道接入 |
| `city_agent.enabled` | false | 城市代理工作台 `/v1/agent/*` |
| `city_official_account.enabled` | false | 城市官方账号（代理渠道账号） |
| `billing.saas_fee` | true | SaaS 服务费计费（6.6 元/有效营业日 = 660 分） |
| `agent_revenue.enabled` | false | 代理收益与服务费分成 |
| `ai.material` / `ai.business` / `ai.city` | true | AI 物料/经营/城市运营助手 |
| `pilot.whitelist_only` | true | 仅白名单试点 |
| `review.enabled` | true | 评价与评价互动 |
| `moderation.auto_approve` | true | 内容审核自动通过 |
| `booking.trial_no_payment` | false | 无款试预约（仅 `trade.payment=false` 时生效） |

- 解析优先级（`resolver.go`）：`merchant` > `city` > `platform`；`config_json` 按 platform → city → merchant 浅合并；**任一作用域 `killed=true` 均强制关闭（最高优先）**；DB 无覆盖行时 `FEATURE_<KEY>` 环境变量覆盖（`config.FeatureOverrides`，如 `FEATURE_TRADE_PAYMENT=false`）优先，其次注册表默认值；未知 key 恒关闭；DB 读取失败时降级为默认值（不误全拦）。
- 路由策略（`policy.go`，覆盖全部 OpenAPI 操作）与 `FeatureGuard` 中间件（`t05_middleware.go`）：
  - 关闭（或 killed）返回 403 `FEATURE_DISABLED`，`error.details.feature_key` 为被拒绝的开关键，`message` 为 `该功能暂未开放`；并写 `feature_flag.denied` 审计（含 `feature_key`、`killed`、`method`、`route`、`action`）；
  - 请求作用域解析：授权决策的 `ScopeMerchant`/`ScopeCity` + 路径参数（`/v1/merchants/:id`、`/v1/admin/merchants/:id`、`/v1/agent/merchants/:id` 的 `:id` 作为商户；不取请求体）；
  - 动态键：`POST /v1/ai/advice` 按 body `assistant_type` 映射 `ai.material|ai.business|ai.city`；`POST /v1/auth/login` 对非内置 `provider` 映射 `channel.external`；`GET /v1/ai/advice*`、`/v1/ai/advice/:id/*` 等为 `ai.*` 任一开启（`AnyOfKeys`）；`/v1/agent/*` 全量受 `city_agent.enabled`，部分接口额外要求 `city_official_account.enabled`、`agent_revenue.enabled`、`content.publish`；
  - **bypass_on_disable**（关闭开关时仍允许的权利保留/存量处理动作）：
    - 关闭 `trade.payment`：`GET /v1/bookings`、`GET /v1/bookings/:id`、`POST /v1/bookings/:id/cancel`、`/acknowledge-change`、`/redeem`、`/redeem-token`、`/refund`、`GET /v1/merchant/orders`、`POST /v1/merchant/orders/:id/confirm`、`POST /v1/merchant/redemptions`、`GET /v1/merchant/redemptions/lookup`、`GET /v1/admin/bookings`、`POST /v1/admin/bookings/:id/refund` 均放行；
    - 关闭 `trade.booking`：已有场次/时段查询与编辑（`GET/PATCH /v1/merchant/sessions*`、`/time-slots`、`/session-menu-items`、`/v1/merchants/:id`、`/sessions*`、`/today` 等）放行；新建/复制/发布场次被拦截；`POST /v1/bookings` 额外要求 `trade.booking` 开启；
    - 关闭 `content.publish`：已有分发任务查看/编辑/归属/人工回填/撤回（`GET/PATCH /v1/distribution-tasks*`、`/:id/attribution`、`/:id/manual-publish`、`/:id/withdraw`、`GET /v1/admin/distribution-tasks*` 及其 approve/reject）放行；新建/提交被拦截；
    - 关闭 `content.creation`：已有内容查看/授权/互动/移除，以及 `GET /v1/merchant/contents` 放行；新建/编辑/上传被拦截（`POST/PATCH/DELETE /v1/merchant/contents*`、`/media/*` 全拦截）；
    - 关闭 `co_creation.enabled`：只读浏览（`GET /v1/ideas*`、`GET /v1/merchant/ideas`）放行；写入与商户响应被拦截；
    - 关闭 `billing.saas_fee`：账单/费率查询与存量确认/调整/核销（`GET /v1/merchant/bills`、`GET /v1/admin/bills`、`/v1/admin/bills/:id/*`、`GET /v1/admin/tariffs`）放行；新建费率被拦截；
    - **`booking.trial_no_payment` 例外**：`trade.payment=false` 且 `booking.trial_no_payment=true`（且未 killed）时，`POST /v1/bookings` 作为试预约放行；若 `trade.booking` 同时关闭仍被拦截（`trade.booking` 为必须开启的 `ExtraKeys`）。
- 管理接口（平台管理员 + `flag.manage` 权限，全部变更写 `feature_flag_history` 与 `audit_log`）：
  - `GET /v1/admin/feature-flags?scope_type=&scope_id=`：列表；`scope_type` 支持 `global`（映射 DB `platform`）/`city`/`merchant`；
  - `PUT /v1/admin/feature-flags`：写入开关，`FeatureFlagUpdateRequest` 必填 `feature_key`（17 个规范键之一）、`scope_type`（`global|city|merchant`；`global` 时 `scope_id` 必须为空，`city`/`merchant` 必须提供且 ≤26 字符并与目标存在性校验）、`enabled`；可选 `value_json`（对象）、`reason`（≤255 字符）。首次写入 `version=1`，更新 `version+1`（作用域内单调递增）；`value_json` 未传时清空配置。输出 `FeatureFlag`（`scope_type` 以 API 值 `global` 返回；`value_json` 省略空值）；历史动作 `update`，审计动作 `feature_flag.update`（`before_json`/`after_json` 为开关状态对象 `{enabled, killed, config_json, version}`）；
  - `GET /v1/admin/feature-flags/history?page=&page_size=&scope_type=&scope_id=&feature_key=`：变更历史分页（`FeatureFlagHistory`，含 `action ∈ {update, kill, rollback}`、`before_json`、`after_json`、`config_version`、`actor_id`、`reason`）；
  - `POST /v1/admin/feature-flags/kill`：紧急关闭，必填 `feature_key`，可选 `reason`；在 `platform` 作用域写入 `killed=true`（新建 `enabled=false, killed=true` 或保留原 `enabled` 置 `killed=true`，版本 +1）；历史动作 `kill`，审计动作 `feature_flag.kill`（`scope=platform`）；`killed=true` 在所有作用域最高优先；
  - `POST /v1/admin/feature-flags/{id}/rollback`：回滚到指定版本，必填 `version`（≥1），可选 `reason`；**回滚 = 以目标 `config_version` 的 `before_json` 恢复旧值并写入新版本**（`version+1`），不修改历史记录；目标版本无 `before_json` 返回 409 `CONFLICT`，开关/版本不存在返回 404 `NOT_FOUND`；历史动作 `rollback`，审计动作 `feature_flag.rollback`。
- 所有开关写操作在写事务内对 `(scope_type, scope_id, feature_key)` 加行锁（`SELECT ... FOR UPDATE`）并对 MySQL 死锁/锁等待超时（1213/1205）做有限重试，并发切换不产生中间态错误（唯一行、版本连续）。

### 3.3 试点白名单（Pilot Whitelist）

- 表：`pilot_whitelist`（`UNIQUE(scope_type, scope_id)`，`scope_type ∈ {city, merchant, user}`，`status ∈ {active, disabled, expired}`）；校验器：`services/api/internal/platform/pilot/pilot.go`（`pilot.Checker`）；中间件：`PilotWhitelist`（`t05_middleware.go`）。
- 生效条件：仅当 `pilot.whitelist_only=true`（按请求作用域解析）时生效；关闭时直接放行。
- 校验顺序：`user` → `merchant` → `city`，命中任一条 `status='active' AND enabled=1 AND (expires_at IS NULL OR expires_at > now)` 即放行；均未命中返回 403 `WHITELIST_REQUIRED`（`message` 为 `当前为邀请制阶段，暂未对你开放`，无 `details`），并写 `pilot_whitelist.denied` 审计（`after.reason="whitelist_required"`）。
- 适用范围（`pilotGatedRoute`，仅对已登录会话）：`GET/POST /v1/bookings`、`POST /v1/bookings/:id/review`、`POST /v1/ideas`、`POST /v1/ideas/:id/comments`、`POST/DELETE /v1/ideas/:id/votes`、`POST/DELETE /v1/merchants/:id/follow`、`POST/DELETE /v1/content/:id/reactions`、`POST /v1/reviews/:id/reactions`、`POST /v1/moderation/reports`、`POST /v1/moderation/cases/:id/appeal`、`GET /v1/moderation/mine`、`POST /v1/share-events`。公开浏览接口与特权角色会话（`platform_admin`/`city_operator`/`city_agent`/`merchant_owner`/`merchant_staff`）始终放行；无会话请求不在此拦截（由后续认证/处理器处理）。
- 分享入口自动放行：`POST /v1/share-cards/{token}/resolve`（公开接口）携带有效 `Authorization` 时，将该用户以 `note=share_token_entry` 自动写入/激活 `user` 白名单（`pilot_whitelist.auto_add` 审计）。
- 管理接口（平台管理员 + `flag.manage`）：
  - `GET /v1/admin/pilot-whitelist?page=&page_size=&scope_type=`：分页列表（`scope_type` 仅 `city|merchant|user`，其他 400）；
  - `POST /v1/admin/pilot-whitelist`：添加/重新激活（201），必填 `scope_type`、`scope_id`，可选 `note`（≤255）、`expires_at`（RFC3339）；已存在记录重新激活为 `active, enabled=1, expires_at=NULL`；目标（城市/商户/用户）不存在或 `scope_id` 为空/超长返回 400；审计 `pilot_whitelist.upsert`；
  - `DELETE /v1/admin/pilot-whitelist?scope_type=&scope_id=`：移除（204）；不存在返回 404 `NOT_FOUND`；审计 `pilot_whitelist.remove`。

### 3.4 统一审计（Audit Log）

- 表：`audit_log`（仅追加，触发器拒绝对 UPDATE/DELETE）；写入封装：`services/api/internal/platform/audit/audit.go`（`Record` 事务内写入、`RecordStandalone` 独立连接写入供中间件使用，失败不阻断主流程）。
- 字段：`actor_id`、`actor_type`（`user|agent|system`）、`actor_role`、`scope_type`、`scope_id`、`action`、`target_type`、`target_id`、`before_json`、`after_json`、`request_id`、`ip`、`created_at`。
- 中间件记录的审计（`Audit` 中间件）：受保护的 **写请求**（POST/PUT/PATCH/DELETE，不含公开接口）在响应 2xx 后写一条 `action="http.<method小写>"`，`target_type="route"`，`target_id = "<METHOD> <路由模板>"`（即 Gin `FullPath()`，超过 64 字节截断），`after_json={method, route, status}`；`scope_type/scope_id` 取自授权决策（admin 路由：`platform`/空；merchant 路由：`merchant`/商户 ID；agent 路由：`city`/城市 ID）；GET 请求不写访问审计。
- 其他业务/拒绝审计动作：

| action | 触发 | 主要字段 |
|---|---|---|
| `authz.denied` | 路由授权拒绝（403 `FORBIDDEN`） | `actor_id/actor_role`，`target_id="<METHOD> <路由模板>"`，`after={method, route, permission, roles, reason}`（`reason ∈ no_grant|scope_mismatch|permission_missing|agent_city_inactive`） |
| `feature_flag.denied` | 功能开关关闭/killed 拒绝（403 `FEATURE_DISABLED`） | `scope_type/scope_id`（merchant 优先，其次 city），`target_id="<METHOD> <路由模板>"`，`after={feature_key, killed, method, route, action}` |
| `pilot_whitelist.denied` | 白名单未命中（403 `WHITELIST_REQUIRED`） | `target_id="<METHOD> <路由模板>"`，`after={method, route, reason:"whitelist_required"}` |
| `pilot_whitelist.auto_add` | 分享 token 入口自动加入用户白名单 | `target_type="pilot_whitelist"`，`target_id=user_id`，`after={scope_type:"user", scope_id, note:"share_token_entry"}` |
| `pilot_whitelist.upsert` / `pilot_whitelist.remove` | 管理端添加/移除白名单 | `target_type="pilot_whitelist"`，`target_id=白名单记录 ID` |
| `feature_flag.update` / `feature_flag.kill` / `feature_flag.rollback` | 开关写入/紧急关闭/回滚 | `target_type="feature_flag"`，`target_id=开关 ID`，`before_json/after_json` 为开关状态对象（kill 为 `platform` 作用域） |
| `user.freeze` | 冻结用户（撤销全部活跃 session） | `target_type="user"`，`target_id=用户 ID` |
| `role_grant.grant` / `role_grant.revoke` | 授予/撤销角色授权 | `scope_type/scope_id` 为授权范围（platform 时 `scope_id` 为空），`target_type="role_grant"`，`target_id=授权 ID` |

- 审计查询：`GET /v1/admin/audit-logs`（仅 `platform_admin`），参数 `page`、`page_size`、`scope_type`、`scope_id`、`action`、`from`、`to`（RFC3339），返回 `PageOfAuditLog`。

### 3.5 中间件判定顺序（拒绝优先级）

授权 → 功能开关 → 白名单 → 处理器。因此同一请求可能同时不满足多项时，返回顺序固定为：401 `UNAUTHENTICATED` → 403 `FORBIDDEN`（`authz.denied`）→ 403 `FEATURE_DISABLED`（`feature_flag.denied`）→ 403 `WHITELIST_REQUIRED`（`pilot_whitelist.denied`）。授权失败不会写 `feature_flag.denied`。

---

## 4. 中间件链与占位处理器

请求处理顺序（`NewRouter`，`services/api/internal/httpapi/router.go`）：

1. `RequestID()`：复用/生成 `X-Request-Id`，写入 context 与响应头；
2. `AccessLog(logger)`：slog JSON 访问日志，字段 `msg=http_request`、`request_id`、`method`、`route`（未匹配为 `unmatched`）、`status`、`latency_ms`、可选 `user_id`（哈希）；
3. `Recovery(logger)`：捕获 panic，记录 `panic_recovered`（含堆栈）并返回 500 `INTERNAL_ERROR` 统一错误体；
4. `Auth(resolver)`：见 §3；
5. `RouteAuthorizer(authorizer, auditDB)`：T05 路由级授权（`Authz.Require`），见 §3.1；
6. `FeatureGuard(featureFlags, auditDB)`：T05 功能开关判定，见 §3.2；
7. `PilotWhitelist(pilot, auth, auditDB)`：T05 试点白名单校验与分享入口自动放行，见 §3.3；
8. `Audit(auditDB)`：T05 统一访问审计（受保护写请求 2xx 后记录），见 §3.4；
9. `Idempotency(opts)`：见 §5；
10. 生成的路由处理器（`RegisterHandlersWithOptions`，`ErrorHandler: bindErrorHandler`）。

- T05 中间件在对应依赖（`Deps.Authorizer`/`FeatureFlags`/`Pilot`/`Audit` 或 `DB`）为 nil 时完全 no-op，保证无 DB 的契约测试可用；`cmd/api/main.go` 在 DB 可用时通过 `app.RuntimeDeps(gdb, cfg.FeatureOverrides)` 装配 `Authorizer`、`FeatureFlags`、`Pilot`，并设置 `Deps.Audit = gdb`。
- 拒绝优先级：401 `UNAUTHENTICATED` → 403 `FORBIDDEN` → 403 `FEATURE_DISABLED` → 403 `WHITELIST_REQUIRED`（见 §3.5）。

其他统一处理：

- 未匹配路由（`NoRoute`）：404 `NOT_FOUND`（`接口不存在`）。
- 参数绑定错误（路径/查询/请求头）：oapi-codegen `ErrorHandler` 转为 400 `VALIDATION_FAILED` 并填充 `details.fields`；非 400 状态归一化为 500 `INTERNAL_ERROR`，不泄露底层细节。
- `/healthz` 返回 200 `{"status":"ok"}`；`/readyz` 数据库可用返回 200 `{"status":"ok","checks":{"db":"ok"}}`，不可用返回 503 `DEPENDENCY_UNAVAILABLE`。
- T02 契约骨架阶段其余业务操作由 `Unimplemented` 占位实现返回 501 `NOT_IMPLEMENTED`（`接口尚未实现`）；T04 已实现 org/user 模块处理器，T05 已实现功能开关/白名单/审计管理接口（数据面处理器随后续任务实现）。
- 请求体解析：`BindJSON(c, dst)` 失败返回 400 `VALIDATION_FAILED`；时间区间：`ParseTimeRange(c)` 解析 `from`/`to`（RFC3339，UTC），非法或 `from > to` 返回 400。
- 分页辅助：`NormalizePage` / `NewPage`（来自生成参数 `*int`）/ `ParsePage`（查询串）/ `NewPageResponse`，默认 `page=1, page_size=20`，上限 100，越界返回 400 `VALIDATION_FAILED`；`items` 为 nil 时输出 `[]`。

---

## 5. 幂等框架（架构 §5.1）

- 实现：`services/api/internal/httpapi/idempotency.go`。
- 生效范围：仅 `POST/PUT/PATCH/DELETE`，且存在 `Idempotency-Key` 请求头（去除首尾空白）或 JSON 请求体顶层字符串字段 `idempotency_key`；请求头优先于请求体。
- 契约中声明 `Idempotency-Key` 请求头的操作：`POST /v1/bookings`、`POST /v1/bookings/{id}/refund`、`POST /v1/admin/bookings/{id}/refund`；请求体字段 `idempotency_key` 声明于 `CreateBookingRequest`、`RefundBookingRequest`（可选）。
- 键长度上限 128 字符，超长返回 400 `VALIDATION_FAILED`。
- 作用域 `scope = method + route + userID`（通过 `IdempotencyOptions.UserScope` 注入用户标识），避免跨接口/跨用户串用。
- 请求体指纹：对 JSON 做语义规范化（键排序、忽略空白差异）后与 method + route 一起 SHA-256；非 JSON 按去首尾空白的原始字节计算。
- 行为：
  - 首次请求执行处理器，仅缓存 2xx 响应（状态码、响应头、响应体）；错误响应与 5xx 不缓存，允许客户端重试；
  - 相同 `(scope, key)` 且请求体指纹一致：重放首次响应，附加响应头 `X-Idempotency-Replayed: true`，`X-Request-Id` 使用当前请求的追踪号；
  - 相同 `(scope, key)` 但请求体指纹不同：返回 409 `IDEMPOTENCY_CONFLICT`；
  - 默认 TTL 24 小时（`IdempotencyOptions.TTL` 可覆盖）。
- 存储接口 `IdempotencyStore`（`Get`/`Put`，并发安全）；T02 提供进程内实现 `MemoryIdempotencyStore`（带 TTL 与 `PurgeExpired`），多实例部署时需替换为共享存储实现。

---

## 6. 代码生成管线（架构 §8.1）

```bash
# 修改 services/api/openapi/openapi.yaml 后执行（根目录）：
make gen
# = pnpm gen（openapi-typescript → packages/api-client/src/generated/schema.d.ts）
# + oapi-codegen v2.4.1（services/api/oapi-codegen.yaml → services/api/internal/httpapi/openapi.gen.go）

make gen-check   # 重新生成后要求工作区无差异（CI 检查）
make lint-openapi
```

- 生成配置：`services/api/oapi-codegen.yaml`（`package: httpapi`、`models: true`、`gin-server: true`、`nullable-type: true`、`name-normalizer: ToCamelCase`）。
- 用户模板：`services/api/openapi/templates/gin/gin-interface.tmpl`，在内置 gin-server 模板基础上额外生成 `AllOperations`、`PublicOperations` 与 `Unimplemented` 占位结构（统一调用 `notImplemented`）。
- 生成产物：`services/api/internal/httpapi/openapi.gen.go` 与 `packages/api-client/src/generated/schema.d.ts` 均随代码提交；**禁止手工修改**，一律改契约后重新生成。
- oapi-codegen 版本固定 `v2.4.1`（Makefile `OAPI_CODEGEN_VERSION`，CI 同版本）；本地已安装可执行文件时可 `OAPI_CODEGEN=oapi-codegen make gen`。
- CI `openapi` job：`pnpm lint:openapi` → `make gen` → `git diff --exit-code -- packages/api-client/src/generated services/api/internal/httpapi/openapi.gen.go`。

---

## 7. 契约测试与实现一致性（AC-04 / AC-09）

测试位置：`services/api/internal/httpapi/contract_test.go`（读取 `services/api/openapi/openapi.yaml` 与运行时路由/生成产物逐项比对）：

- 错误码表：`x-error-code-status` == `apperr.Codes()`/`apperr.StatusFor`，`Error.code` 枚举与 `Error.required`。
- 所有 4xx/5xx 响应均引用 `components.responses.*` 且最终指向 `ErrorResponse`。
- 路径/方法集合：OpenAPI 操作 == 生成 `AllOperations` == gin 运行时路由（`r.Routes()`）；公开操作集合一致。
- 健康检查：`/healthz` 仅 200 `HealthResponse`；`/readyz` 200 `ReadyResponse` + 503 `ServiceUnavailable`；运行时响应体与 Schema 一致。
- 分页 Schema：所有 `PageOf*` 的必填字段与边界；分页操作均声明 `page`/`page_size`。
- 路径参数必填 string；`Idempotency-Key` 头可选且 `maxLength: 128`；`CreateBookingRequest.idempotency_key` 可选。
- 运行时：除 `/healthz`、`/readyz` 外全部操作声明并返回 501；受保护操作无令牌返回 401 统一错误体；公开占位操作返回 501 统一错误体；持令牌访问受保护操作到达 501 占位；未知路由 404、非法查询参数 400 均为统一错误体；`X-Request-Id` 在响应头、错误体与日志中一致。

---

## 8. 已知限制与后续任务

- `placeholderTokenResolver` 与内存幂等存储为 T02 骨架；T05 已接入 `app.SessionResolver`（`auth_session` 实时查询）与 `RoleGrant` 实时授权，生产令牌生命周期与登录流程仍由 T06（认证）完成。
- 业务数据面处理器（下单、内容发布、场次管理等）按后续任务推进，当前到达 handler 的已授权请求返回 501 `NOT_IMPLEMENTED`；每次实现需保持与契约一致并补充对应测试。
- `/readyz` 当前仅检查数据库连通性；Redis/对象存储检查由后续任务按依赖接入。
- 功能开关解析每次请求实时读 DB（`LoadFlags` 单条 SQL，不做进程内缓存）；高并发场景下如需降低 DB 压力可后续增加短 TTL 缓存，但需保证 `killed=true` 及时生效。
- 授权与功能开关拒绝审计在请求事务之外独立写入；若数据库不可用则审计写入静默失败（不阻断主流程），需由数据库高可用与日志告警兜底。
- `/v1/agent/*` 等路由的处理器仍为占位实现，T05 仅保证权限链、开关与审计在其上生效。
