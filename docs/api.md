# 接口说明（API 契约与统一约定）

> 版本：T02 契约骨架（I74-80，2026-12-21）；T05 增补权限链、功能开关、白名单与审计（I74-83，2026-12-22）；T06 增补登录、会话与跨平台身份绑定（I74-84，2026-12-22）；T09 交易场次（I74-87，2026-12-22）；T10 预订支付退款核销与 Worker（I74-88，2026-12-22）；T15 营业日计费、账单与代理收益账本（I74-93，2026-12-22）；T11 内容、共创、评价、举报申诉与分享归因（I74-89，2026-12-22）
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
| `DEPENDENCY_UNAVAILABLE` | 503 | 依赖不可用（如 `/readyz` 数据库检查失败、渠道服务返回异常/不可用） |
| `CHANNEL_UNAUTHORIZED` | 503 | 渠道未授权/缺少配置（如微信 `WECHAT_APP_ID`/`WECHAT_APP_SECRET` 未配置或 `code2session` 授权无效） |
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
  - 角色取自 `role_grant` 活跃授权（去重），末尾追加 `customer`，写入 `Session{UserID, Roles, TokenID}`；
  - **滑动续期（T06）**：每次成功解析将 `last_seen_at = now`、`expires_at = now + 30 天`（`TouchSession`），无独立 `/v1/auth/refresh` 接口。
- 会话上下文：`Session{UserID, Roles, TokenID}`，通过 `SessionFrom(c)` 获取；角色守卫 `RequireRoles(...)` / `RequireRole(...)`：无会话 401 `UNAUTHENTICATED`，角色不匹配 403 `FORBIDDEN`。
- 日志中 `user_id` 仅输出 `HashUserID`（SHA-256 前 12 位十六进制），不记录令牌原文。

### 3.0 登录、会话与身份绑定（T06，架构 §3.1 / §4.7）

实现：`services/api/internal/user/login.go`（`Login` / `ExchangeLoginCode` / `HashSessionToken`）、`services/api/internal/user/ratelimit.go`、`services/api/internal/user/service.go`（`BindIdentity` / `UnbindIdentity` / `ListIdentities` / `Logout` / `FreezeUser` / `UnfreezeUser`）、`services/api/internal/user/handlers.go`。

- 登录 `POST /v1/auth/login`（公开，`security: []`）：
  - `provider=password`：`username` + `password`；账号来自 `user_identity(provider='password', app_id='', external_subject=username)`，`credential_json` 为 `{"algo":"bcrypt","cost":12,"password_hash":"$2a$12$..."}`，bcrypt cost 12 校验（>72 字节密码直接失败）；成功/失败均不区分「账号不存在」与「密码错误」，统一 401 `账号或密码错误`。密码身份仅用于平台/商户/员工账号（由种子或管理流程写入，无自助注册接口）。
  - `provider=wechat_miniapp`（别名 `wechat_mini` 等价，存储规范为 `wechat_miniapp`）：必填 `app_id`（≤64）与 `code`；经 `ChannelAdapter.Login`（`internal/channel/adapters/wechat`）调用 `jscode2session` 换取 `openid`/`unionid`。缺少 `WECHAT_APP_ID`/`WECHAT_APP_SECRET`、`code2session` 返回 `errcode` 或空 `openid` → 503 `CHANNEL_UNAUTHORIZED`（`身份验证失败` / `渠道未返回有效身份标识`）；微信服务网络错误/非 2xx → 503 `DEPENDENCY_UNAVAILABLE`（`微信登录服务不可用`）；返回体非 JSON → 503 `DEPENDENCY_UNAVAILABLE`（`微信登录服务返回异常`）；`app_id` 与配置不一致 → 400 `VALIDATION_FAILED`。
  - `provider=wechat_oa`：同 `wechat_miniapp`（公众号场景，共用 `ChannelAdapter`）。
  - `provider=mock`：必填 `code`；经 mock 适配器将 `(app_id, code)` 确定性映射为 `external_subject`（`mock_<sha256 前缀>`），仅用于联调/测试。
  - 未知 provider（含 `douyin`/`kuaishou`/`meituan`）→ 400 `VALIDATION_FAILED`（`不支持的登录方式`，`details.fields[].field=provider`）；非内置 provider 同时受 `channel.external` 开关约束（关闭时 403 `FEATURE_DISABLED`）。空 `provider` → 400 `VALIDATION_FAILED`（`provider 不能为空`，且不消耗 IP 限流配额）。
  - 首次渠道登录：按 `(provider, app_id, external_subject)` 查 `user_identity`，不存在则在同一事务内创建 `user`（`status=active`，`display_name` 取适配器返回昵称）与 `user_identity`，并写 `auth.register` 审计；**同一 `(provider, app_id, external_subject)` 重复登录复用同一用户，不重复建用户/身份**；**不同 provider 的相同昵称/头像绝不自动合并**，各自创建独立 `user`（AC-12）。
  - 冻结或非 `active` 用户（含渠道首次登录命中的已冻结身份）→ 401 `登录状态已失效`，不签发会话、不写登录审计。
  - 成功响应 200 `LoginResponse`：`access_token`（随机 256 bit，32 字节 → 64 位十六进制明文，仅此一次返回）、`expires_at`（RFC3339 UTC，签发时间 + 30 天）、`roles`、`user`（`UserSummary`，`phone_masked` 掩码）、`merchant_context`。
- 会话 `auth_session`：
  - 服务端仅存 `token_hash = SHA-256 hex(token)`（`CHAR(64)`，`UNIQUE`），**令牌明文不落库**；`client_type` 按角色取 `admin`（`platform_admin`/`city_operator`/`city_agent`）/`merchant`（`merchant_owner`/`merchant_staff`）/`customer`。
  - 解析（T05 `app.SessionResolver.Resolve`）：`token_hash` 匹配、`revoked_at IS NULL`、`expires_at > now` 且用户 `status=active`；**滑动续期**：每次成功解析将 `last_seen_at = now`、`expires_at = now + 30 天`（`TouchSession`）。因此**无独立 `/v1/auth/refresh` 接口**——持续使用的会话自动顺延，停止使用 30 天后过期（契约 `openapi.yaml` 未定义刷新路由，本任务未新增路由）。
  - 登出 `POST /v1/auth/logout`（需会话）：将当前会话 `revoked_at = now`（幂等），返回 204 无响应体；之后携带该令牌访问任意受保护接口均 401 `令牌无效或已过期`。其他设备/会话不受影响。
  - 冻结用户 `POST /v1/admin/users/{id}/freeze`：同一事务内将 `user.status` 置 `frozen` 并撤销该用户全部未吊销会话（`revoked_at = now`），令旧令牌即时 401；`reason` 必填（≤255，空白视为空）→ 400 `VALIDATION_FAILED`（`冻结原因必填`）；用户不存在 404；已冻结 409 `用户已处于冻结状态`；需 `platform_admin` + `agent.grant`（`RouteAuthorizer`）。解冻 `POST /v1/admin/users/{id}/unfreeze`：恢复 `active`，**不恢复**已撤销的会话，需重新登录；未冻结 409 `用户未被冻结`；用户不存在 404。冻结/解冻均写 `user.freeze` / `user.unfreeze` 审计（`scope=platform`，`target_type=user`；冻结 `after` 含 `revoked_sessions` 数量）。
- 当前用户 `GET /v1/auth/me`（需会话）：返回 `id`、`status`、`nickname`、`avatar_url`、`phone_masked`、`roles`、`merchant_context` 等（不返回凭据、原始手机号、外部身份标识）。
- 身份列表 `GET /v1/auth/identities`（需会话）：返回当前用户的 `UserIdentity[]`（裸数组，`created_at ASC, id ASC`），字段 `id`、`user_id`、`provider`、`provider_uid`、可选 `app_id`、`bound_at`、`created_at`、`updated_at`；`provider_uid` 为渠道外部标识（phone 为原始手机号，仅本人可见）。
- 显式绑定 `POST /v1/auth/bind`（需会话）：`provider` + 对应凭据 + **`confirm_merge: true`**（缺失或为 false → 400 `绑定身份需用户显式确认`，`details.fields[].field=confirm_merge`，不写任何数据/审计）：
  - `provider=phone`：`phone` 必填（去空白非空）→ 直接创建/绑定手机号身份（`app_id=''`, `external_subject=phone`）；`app_id` 不用于 phone。
  - `provider=wechat_miniapp|wechat_oa`：`app_id`、`code` 必填（缺失 → 400 `绑定参数不完整`），经 `ChannelAdapter.Login` 换取 `openid`（失败映射同登录，绑定路径用 `身份验证失败`）。
  - 其他 provider → 400 `不支持的身份提供方`。
  - 冲突：同一用户已存在同一身份 → 409 `该登录方式已绑定到当前账号`；该身份已属于其他用户 → 409 `该身份已绑定到其他账号，不会自动合并；请由用户显式操作`（**不自动合并**，需用户显式操作；本接口只会在当前登录用户名下新增身份，不会把其他用户的身份/数据并入或并入其他用户）。
  - 成功 200 `UserIdentity`；写 `auth.identity.bind` 审计（`target_type=user_identity`，`target_id=新身份 ID`，`after.external_subject` 脱敏：phone 为 `139****678` 形式，其他为 `sha256:<前 12 位>`，并带 `external_subject_redacted:true`；**审计不存原始手机号/openid**）。
- 解绑 `DELETE /v1/auth/identities/{id}`（需会话）：仅能解绑当前用户名下的身份（不存在或不属于当前用户统一 404 `登录身份不存在`，不泄露归属）；**至少保留一种登录方式**（否则 409 `至少需要保留一种登录方式`）；物理删除 `user_identity` 行，成功 204；写 `auth.identity.unbind` 审计（`before` 为脱敏身份快照，`after` 为空）；不吊销当前会话。
- 限流（进程内滑动窗口，`internal/user/ratelimit.go`，时钟可注入；多实例部署需替换为共享存储）：
  - 单 IP：所有合法 `provider` 的登录尝试 10 次/分钟；第 11 次起 429 `RATE_LIMITED`（`message=操作过于频繁，请稍后再试`，`details.retry_after_seconds` 为最早记录滑出窗口的向上取整秒数，响应头 `Retry-After` 同值），不签发会话、不建用户、不写审计；
  - 同账号（`provider=password`，键为 `password:<username 小写>`）：连续失败 5 次/5 分钟；达到后即使密码正确也 429 `RATE_LIMITED`（`retry_after_seconds=300`）；成功登录清零失败计数；不存在的账号同样计数（不泄露账号存在性）。
- 敏感信息：登录/权限判定链的失败原因不泄露具体字段；日志（`http_request`）仅含 `user_id` 的 SHA-256 前 12 位短哈希，不记录令牌、密码、手机号、openid/unionid/session_key、AppSecret；审计快照对 `external_subject` 脱敏；`auth_session.token_hash` 仅为明文令牌的 SHA-256。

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
  - `POST /v1/admin/feature-flags/kill`：紧急关闭，必填 `feature_key`，可选 `reason`；在 `platform` 作用域写入 `killed=true`（新建 `enabled=false, killed=true` 或保留原 `enabled` 置 `killed=true`，版本 +1）；新建时 `before_json` 记录该键的注册表默认状态（`enabled=FeatureFlag.DefaultValue(key), killed=false`），使 rollback 可恢复默认行为；历史动作 `kill`，审计动作 `feature_flag.kill`（`scope=platform`）；`killed=true` 在所有作用域最高优先；
  - `POST /v1/admin/feature-flags/{id}/rollback`：回滚到指定版本，必填 `version`（≥1），可选 `reason`；**回滚 = 以目标 `config_version` 的 `before_json` 恢复旧值并写入新版本**（`version+1`），不修改历史记录；紧急关闭后可传 kill 返回的 `version` 恢复关闭前状态/默认值（响应 `enabled=true, version+1`，DB `killed=0`）；目标版本无 `before_json` 返回 409 `CONFLICT`，开关/版本不存在返回 404 `NOT_FOUND`；历史动作 `rollback`，审计动作 `feature_flag.rollback`。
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
| `user.freeze` | 冻结用户（撤销全部活跃 session） | `scope_type="platform"`，`target_type="user"`，`target_id=用户 ID`，`before={status}`，`after={status:"frozen", revoked_sessions, reason}` |
| `user.unfreeze` | 解冻用户（不恢复旧会话） | `scope_type="platform"`，`target_type="user"`，`target_id=用户 ID`，`before={status:"frozen"}`，`after={status:"active"}` |
| `auth.login` | 登录成功（密码/渠道/mock；登录失败不写） | `actor_id=actor_role` 为用户及主角色，`target_type="user"`，`target_id=用户 ID`，`after={provider, client_type, session_id}`，含 `request_id`/`ip`；不含令牌明文 |
| `auth.register` | 渠道首次登录创建用户与身份 | `actor_id=新用户 ID`，`actor_role="customer"`，`target_type="user"`，`target_id=用户 ID`，`after={provider, identity_id, created_by_login:true}`；不含 openid/unionid |
| `auth.identity.bind` | 显式绑定身份（`POST /v1/auth/bind`） | `actor_role` 为当前会话主角色，`scope_type="user"`，`scope_id=用户 ID`，`target_type="user_identity"`，`target_id=身份 ID`，`after` 为脱敏身份快照（`external_subject` 掩码/`sha256:`+`external_subject_redacted:true`） |
| `auth.identity.unbind` | 解绑身份（`DELETE /v1/auth/identities/{id}`） | `scope_type="user"`，`scope_id=用户 ID`，`target_type="user_identity"`，`target_id=身份 ID`，`before` 为脱敏身份快照，`after` 为空 |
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
- T02 契约骨架阶段其余业务操作由 `Unimplemented` 占位实现返回 501 `NOT_IMPLEMENTED`（`接口尚未实现`）；T04 已实现 org/user 模块处理器，T05 已实现功能开关/白名单/审计管理接口，T06 已实现 `/v1/auth/*` 登录/登出/当前用户/绑定/身份列表/解绑与 `/v1/admin/users/{id}/freeze|unfreeze`；T09 已实现交易场次/菜单/库存/时段及公开查询/顾客确认与退款触发接口（见 §9）；T14 已实现城市运营与代理业务模块（线索、入驻转化、运营模板、培训任务、巡检记录、服务工单、代理看板，见 §10）；T10 已实现预订、支付（mock + 微信骨架）、超时释放、迟到回调对账、取消、退款、核销与 Worker（见 §11）；T15/T11 已实现营业日计费、账单、代理收益账本与内容/共创/评价/举报申诉/分享归因；其余数据面处理器随后续任务实现。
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

- `placeholderTokenResolver` 与内存幂等存储为 T02 骨架；T05 已接入 `app.SessionResolver`（`auth_session` 实时查询）与 `RoleGrant` 实时授权；T06 已接入登录/会话签发与吊销（`internal/user/login.go`，滑动续期 30 天，无独立刷新接口）。登录限流为进程内实现，多实例部署需替换为共享存储（如 Redis）。
- 业务数据面处理器（下单、内容发布、场次管理等）按后续任务推进，当前到达 handler 的已授权请求返回 501 `NOT_IMPLEMENTED`；每次实现需保持与契约一致并补充对应测试。
- `placeholderTokenResolver` 与内存幂等存储为 T02 骨架；T05 已接入 `app.SessionResolver`（`auth_session` 实时查询）与 `RoleGrant` 实时授权，生产令牌生命周期与登录流程仍由 T06（认证）完成。
- 业务数据面处理器（下单、内容发布、账单等）按后续任务推进，当前到达 handler 的已授权请求返回 501 `NOT_IMPLEMENTED`；每次实现需保持与契约一致并补充对应测试。
- T09 已落地 `internal/trade`（菜品库、营业场次、场次菜单项/库存、时段、备菜汇总、公开场次查询、订单变更确认与退款触发）；`booking`/`booking_item`/`payment`/`refund`/`outbox_task`/`event_log` 由 T10/T11 迁移建立，trade 模块对这些表按“表存在性守卫 + 原始 SQL”访问，缺表时安全降级（返回空/0，不报错）；T10 落地后取消营业/地点变更/确认/退款触发的跨表联动自动生效。
- 场次复制默认按上一已发布场次整体顺延 1 天；可选请求体 `{day?, start_at?, end_at?}` 覆盖目标日期/时间，并同步平移时段（`start_at` 覆盖按起止差平移，仅 `day` 覆盖按自然日差平移），不复制已售数量与时段已预订计数。
- 库存以 `session_menu_item`（`capacity`/`sold_qty`/`is_sold_out`）为唯一事实源，更新使用 `SELECT ... FOR UPDATE` 按主键顺序加锁；`AdjustSessionMenuItemSoldQty` 在 `sold_qty` 达到 `capacity` 时自动置 `is_sold_out=true`，释放库存仅回退 `sold_qty`，自动/手动售罄标记需由业务显式清除（`PATCH /v1/merchant/session-menu-items/{id}`）。时段容量按订单维度计数（1 单占 1 容量），满额置 `full`，释放后自动恢复 `active`。
- `/readyz` 当前仅检查数据库连通性；Redis/对象存储检查由后续任务按依赖接入。
- 功能开关解析每次请求实时读 DB（`LoadFlags` 单条 SQL，不做进程内缓存）；高并发场景下如需降低 DB 压力可后续增加短 TTL 缓存，但需保证 `killed=true` 及时生效。
- 授权与功能开关拒绝审计在请求事务之外独立写入；若数据库不可用则审计写入静默失败（不阻断主流程），需由数据库高可用与日志告警兜底。
- T14 已实现 `/v1/agent/*` 中城市运营与代理业务模块相关接口（看板、城市/商户只读、线索、模板、培训、巡检、工单）及 `/v1/admin/operating-templates*`；`/v1/agent/revenue*`、`/v1/agent/channel-accounts*`、`/v1/agent/content-pool`、`/v1/agent/distribution-tasks` 等仍为占位实现（501），受 `agent_revenue.enabled`/`city_official_account.enabled` 等开关控制。
- T10 已落地 `internal/payment` 与 `internal/worker`，迁移 `0005_bookings_payments_worker` 建表；支付渠道首期仅实现 mock 与微信骨架（未配置时 `CHANNEL_UNAUTHORIZED`，不接真实微信支付）；完整行为与接口见 §11。

---

## 9. 交易场次、菜单、库存与时段（T09）

- 模块：`services/api/internal/trade`（`model.go` / `repo.go` / `service.go` / `handlers.go` / `dto.go`），经 `internal/app/server.go` 转发接入 OpenAPI 路由。
- 迁移：`services/api/migrations/0003_trade_sessions.up.sql`（`dish`、`business_session`、`session_menu_item`、`time_slot`）。
- 权限：`/v1/merchant/*` 的 GET 允许 `merchant_owner` 与 `merchant_staff`；写接口（`sessions*`、`time-slots*`、`session-menu-items*`、`dishes*`）要求 `session.edit` 权限点（`merchant_owner` 默认具备，`merchant_staff` 默认不具备）；公开查询（`/v1/merchants/:id/today`、`/v1/merchants/:id/sessions*`）无需令牌；`POST /v1/bookings/:id/acknowledge-change`、`POST /v1/bookings/:id/refund` 需有效会话（顾客本人 / 商户 owner / 平台管理员）。
- 功能开关 `trade.booking`：新建、复制、发布场次受其控制（关闭返回 403 `FEATURE_DISABLED`，`details.feature_key="trade.booking"`）；已有场次查询/编辑/取消/地点变更/备菜汇总、时段查询/更新、菜单项更新与菜品库、公开查询为 `bypass_on_disable`，关闭时仍可用。

### 9.1 接口清单

| 方法与路径 | 说明 |
|---|---|
| `GET/POST /v1/merchant/dishes`、`PATCH /v1/merchant/dishes/{id}` | 菜品库分页/创建/更新（`name` 必填 ≤128，`price_fen ≥ 0`，`status ∈ active,inactive`） |
| `GET/POST /v1/merchant/sessions`、`GET/PATCH /v1/merchant/sessions/{id}` | 场次分页（`status`/`from`/`to` 过滤）/创建草稿/详情（含 `orders_summary`）/编辑草稿 |
| `POST /v1/merchant/sessions/copy` | 复制上一已发布场次为新草稿；请求体可选 `{day?, start_at?, end_at?}`；无已发布场次返回 404 `NOT_FOUND`（`该商户暂无已发布场次`） |
| `POST /v1/merchant/sessions/{id}/publish` | 发布草稿（校验见 9.2）；写入 `session_published` 事件（`dedup_key=session_published:<id>:<version>`） |
| `POST /v1/merchant/sessions/{id}/cancel` | 取消场次（可选 `{reason?}`，≤255 字符）；对未完成订单批量写全额退款记录、`notify_session_cancelled` outbox 与 `session_cancelled_notice`/`session_cancelled` 事件 |
| `PATCH /v1/merchant/sessions/{id}/location` | 地点变更（`address` 必填 ≤255，`lat ∈ [-90,90]`，`lng ∈ [-180,180]`，`reason` ≤255）；不修改历史 `booking.location_snapshot_json`，对已发布场次的有效订单写入 `booking.pending_change_notice_json`、`notify_session_changed` outbox 与 `session_location_changed` 事件 |
| `GET /v1/merchant/sessions/{id}/prep-summary` | 备菜汇总：按场次菜单项汇总已售数量（仅 `paid/confirmed/redeemed` 订单），按时段汇总订单数与人数；`total_qty` 为菜品容量 |
| `PATCH /v1/merchant/session-menu-items/{id}` | 局部更新场次菜单项：`price_fen`、`total_qty`（≥已售）、`is_sold_out`（无剩余库存时不可取消）、`status ∈ active,inactive` |
| `GET/PATCH /v1/merchant/time-slots` | 查询（`session_id` 可选）/批量更新时段；请求体支持 `[...]`、`{"items":[...]}`、`{"slots":[...]}`，每项 `{id, capacity?, status?}`，`capacity ≥ reserved_qty`，`status ∈ active,full,closed`；`active` 且容量耗尽自动置 `full` |
| `GET /v1/merchants/{id}/today`（公开） | 商户今日主页：按城市时区与 `business_day_cutoff_hours` 计算营业日；无当日场次时 `session=null`、`next_session` 为最近待开场；含默认规则快照 |
| `GET /v1/merchants/{id}/sessions`、`GET /v1/merchants/{id}/sessions/{sid}`（公开） | 仅返回 `published` 场次（列表不含 `items`/`slots`；详情含菜单项与时段）；草稿/跨商户/不存在返回 404 |
| `POST /v1/bookings/{id}/acknowledge-change` | 顾客本人确认已知悉变更：清空 `pending_change_notice_json` 并写 `booking_change_acknowledged` 事件 |
| `POST /v1/bookings/{id}/refund` | 触发退款：写入 `refund`（`status=pending`）、订单置 `refund_pending`，写 `booking_refund_requested` 事件与 `booking.refund_request` 审计；幂等键优先级 `Idempotency-Key` 头 > 查询参数 > 请求体 `idempotency_key`；退款执行由 T10 提供 |

### 9.2 状态机与发布校验

- 场次状态：`draft → published | cancelled`，`published → cancelled | ended`；草稿可编辑与变更地点，已发布不可再编辑草稿内容但可变更地点/取消；`cancelled`/`ended` 不支持变更地点。
- 发布校验（任一不满足返回 400 `VALIDATION_FAILED`，`message="场次发布校验失败"`，`details.fields` 逐项给出）：`day` 非零；`start_at < end_at`；至少 1 个 `on_sale` 菜品（`status=active` 且未售罄且 `capacity - sold_qty > 0`）；时段容量合计 > 0。非 `draft` 状态再次发布返回 409 `INVALID_STATE_TRANSITION`。
- 场次编辑（草稿）：替换 `items`/`slots` 时保留同菜品/同时段的已售与已预订计数；已售出菜品不可移除、容量不可小于已售；已预订时段不可移除、容量不可小于已预订。
- 库存与时段占用服务方法（供 T10 下单/取消/退款/过期在同一事务内复用）：`AdjustSessionMenuItemSoldQty(ctx, sessionMenuItemID, delta)`（超卖 409 `STOCK_INSUFFICIENT`，下架 409 `STOCK_INSUFFICIENT`）与 `ReserveTimeSlot(ctx, slotID, delta)`（满/关闭 409 `SLOT_FULL`），均对目标行 `SELECT ... FOR UPDATE`；批量时段更新按主键升序加锁避免死锁；写事务对 MySQL 1213/1205 瞬时并发错误自动重试（最多 5 次）。
- 审计动作：`dish.create|update`、`session.create|copy|update|publish|cancel|location_change`、`session_menu_item.update`、`time_slot.batch_update`、`booking.refund_request`；`audit_log` 统一记录 actor/scope/target/before/after，`event_log` 以 `dedup_key` 幂等写入。
- 说明：`business_session`/`session_menu_item`/`time_slot` 与 `booking` 等 T10/T11 表通过“表存在性守卫”解耦，迁移未包含对应表时取消/地点变更/确认/退款仍可执行但不产生跨表副作用；带订单的联动由集成测试以 stub 表验证（见 `tests/integration/t09_trade_test.go`、`t09_trade_flow_test.go`）。


---

## 10. 城市运营与代理业务（T14）

- 模块：`services/api/internal/ops`（`model.go` / `repo.go` / `service.go` / `handlers.go` / `dto.go`），经 `internal/app/server.go` 转发接入 OpenAPI 路由。
- 迁移：`services/api/migrations/0004_ops_city_agent.up.sql`（`agent_onboarding_lead`、`operating_template`、`training_task`、`inspection_record`、`service_ticket`；同时调整 `business_session` 外键以支持商户跨城市迁移时保留历史场次 `city_id`）。
- 权限与隔离：
  - `/v1/agent/*` 路由要求 `city_agent` 或 `city_operator`（`platform_admin` 可代管），并整体受功能开关 `city_agent.enabled` 控制；开关关闭时返回 403 `FEATURE_DISABLED`（`details.feature_key="city_agent.enabled"`）。
  - 授权范围以会话 `user_id` + DB `role_grant` / `agent` / `agent_city` 为权威：`platform_admin` 覆盖全部城市；`city_operator` 覆盖授权城市；`city_agent` 覆盖“有效 `city_agent` 授权城市 ∩ 本人有效代理主体（`agent.user_id=user_id AND agent.status=active`）当前有效 `agent_city` 城市”，并要求代理授权有效。
  - 城市代理仅可查询/操作本人代理与授权城市数据：线索按 `agent_id` 隔离；商户可见规则为“存在有效绑定则仅绑定代理可见；无有效绑定时同一授权城市内未绑定商户可见，若商户带 `agent_id` 则仅该代理可见”；巡检/工单按归属代理/本人提交/可见商户隔离；跨城市或跨代理资源统一返回 404（不泄露存在性），越权写返回 403/404。撤销 `role_grant` 或 `agent_city` 后同一 token 立即失效（403）。
  - `/v1/admin/operating-templates*` 要求 `platform_admin`；代理侧 `/v1/agent/templates` 仅返回当前主体可见的 `published` 模板。
- 接口清单：

| 方法与路径 | 说明 |
|---|---|
| `GET /v1/agent/dashboard` | 代理/运营看板：`agent`、`cities`、`merchant_count`、`active_merchant_count`、`pending_leads`、`open_tickets`、`revenue_summary`（T14 不实现分账结算，金额占位为 0），并补充 `leads_by_stage`、`training_by_status` |
| `GET /v1/agent/cities` | 当前主体授权城市列表 |
| `GET /v1/agent/merchants`、`GET /v1/agent/merchants/{id}` | 授权范围内商户分页/详情 |
| `GET/POST /v1/agent/leads`、`GET/PATCH /v1/agent/leads/{id}` | 线索分页（`stage` 过滤）/创建/详情/更新；创建兼容 `name` 作为 `merchant_name` 别名，备注兼容 `notes`/`note`，跟进时间兼容 `next_follow_up_at`/`next_action_at` |
| `POST /v1/agent/leads/{id}/stage` | 阶段推进（`{stage, note?}`），严格按线索状态机校验；备注追加至线索 `notes` 并写入审计 |
| `POST /v1/agent/leads/{id}/convert` | 线索转化入驻（可选 `{owner_user_id?, owner_phone?, merchant_name?, category?, description?, address?, phone?}`）：同一事务创建 `active` 商户（`onboarded_at=now`）、按需开通商户管理员账号（`user` + `phone` 身份 + `merchant_owner` 角色授权）、写入代理有效绑定（线索关联代理时），并更新线索为 `active` + `converted_merchant_id` |
| `GET /v1/agent/templates` | 已发布且当前主体可见的运营模板分页列表 |
| `GET/POST /v1/admin/operating-templates`、`POST /v1/admin/operating-templates/{id}/publish`、`POST /v1/admin/operating-templates/{id}/archive` | 平台运营模板列表/创建（默认 `draft`，可指定 `pending_review`；`content` 兼容 `body_md`；可指定 `scope_type∈platform,city,merchant` 与 `scope_id`/`city_id`/`merchant_id`）/发布（审核：写 `reviewed_by`/`reviewed_at`/`published_at`）/归档 |
| `GET/POST /v1/agent/training-tasks`、`PATCH /v1/agent/training-tasks/{id}` | 培训任务分页（`status` 过滤）/分配（支持 `owner_type=agent|merchant` + `owner_id`，未指定时按 `merchant_id`/`agent_id` 或代理本人推导；未显式传 `city_id` 时按代理有效授权城市推导，多城市歧义要求显式传入）/更新与反馈（`feedback` 兼容 `result`，写入 `feedback_json`；反馈默认将 `pending/in_progress/overdue` 置为 `completed` 并写 `completed_at`） |
| `GET/POST /v1/agent/inspections` | 巡检记录分页/提交（`merchant_id` 必填；兼容 `score`/`findings`/`media_urls`/`note` 与 `checklist`/`attachments`/`result`/`rectification_note`/`status`；未显式给 `result` 时按 `score`（≥90 pass、≥60 rectify、否则 fail）或 `findings` 推导） |
| `GET/POST /v1/agent/service-tickets`、`PATCH /v1/agent/service-tickets/{id}` | 服务工单分页（`status` 过滤）/创建（自动生成全局唯一 `ticket_no=ST-<ULID>`，`UNIQUE(ticket_no)` 兜底）/更新（标题/描述/优先级/处理人/解决方案/状态；`assignee_id` 兼容 `assignee_user_id`；指派/填写解决方案可自动推进状态，显式状态按状态机校验） |

- 状态机：
  - 线索阶段：`lead → contacted → visited → onboarding → contract_signed → active`；任一非终态可转 `lost`；`onboarding`/`contract_signed`/`active` 允许转化；已转化线索不可再变更阶段。非法迁移返回 409 `INVALID_STATE_TRANSITION`。
  - 运营模板：`draft`/`pending_review` → `published`（需平台审核）；`draft`/`pending_review`/`published` → `archived`；非法迁移 409。
  - 培训任务：`pending → in_progress|completed|cancelled`；`in_progress|overdue → completed|cancelled`；`completed|cancelled` 为终态。
  - 服务工单：`open → assigned|in_progress|closed`；`assigned → in_progress|closed`；`in_progress → resolved|closed`；`resolved → closed`；`closed` 为终态；`resolved`/`closed` 自动写 `resolved_at`/`closed_at`。
- 审计动作（均在同一事务写入 `audit_log`，含 before/after 快照）：`lead.create|update|stage|convert`、`operating_template.create|publish|archive`、`training_task.create|update`、`inspection_record.create`、`service_ticket.create|update`；转化闭环同时记录 `merchant.create`、`merchant.bind_agent`、`role_grant.grant`、`user.create`。撤销 `role_grant` 即时失效，`lead.convert` 的 `after_json` 固化商户/绑定/负责人快照。
- 商户城市归属迁移（`POST /v1/admin/merchants/{id}/transfer-city`，T04 实现并由 T14 增强）：以“审批记录 + 审计 + 快照”（无独立实体表）实现，`after_json.approval` 固化 `approved_by`/`approved_role`/`approved_at`/`reason`/`request_id`，同时记录 `previous_binding`/`new_binding` 快照与 `agent_covered_new_city`/`historical_city_preserved` 标记；旧绑定结束并保留发生时 `city_id`，代理覆盖新城市时新建绑定，否则清空商户 `agent_id`；已发生营业场次 `city_id` 保持不变（`0004` 将 `business_session` 的商户复合外键拆分为 `merchant_id` 与 `city_id` 两个外键）。历史订单/账单/结算归属不变（相关表由后续任务迁移落地后沿用同一原则）。
- 请求/响应兼容说明：OpenAPI 生成 DTO 字段有限，响应在保持 OpenAPI 字段名兼容的基础上补充架构字段：`agent_onboarding_lead` 的 `source`/`notes`/`next_action_at`/`owner_user_id`/`platform_id`，`operating_template` 的 `scope_type`/`scope_id`/`city_id`/`merchant_id`/`body_md`/`reviewed_by`/`reviewed_at`/`created_by`，`training_task` 的 `owner_type`/`owner_id`/`template_id`/`assignee_user_id`/`feedback`/`created_by`，`inspection_record` 的 `result`/`rectification_note`/`status`/`checklist`/`attachments`/`city_id`，`service_ticket` 的 `ticket_no`/`type`/`resolved_at`/`closed_at`/`resolution`/`city_id`/`created_by`。创建类接口按 OpenAPI 返回 201，更新/动作/查询返回 200。
- 测试：单元测试 `services/api/internal/ops/service_test.go`、`handlers_test.go`（状态机矩阵、校验器、可见性/范围、DTO/快照、请求解析别名与 401）；集成测试 `services/api/tests/integration/t14_ops_test.go`（开关关闭 403 `FEATURE_DISABLED`、跨城市/同城跨代理隔离、撤销授权即时 403、线索→阶段→转化开通商户闭环、模板审核发布归档、培训分配反馈、巡检推导、工单状态机与 `ticket_no` 唯一约束、看板聚合、transfer-city 历史归属与审批审计快照）；迁移往返测试 `tests/integration/migrations_test.go`（合并后迁移版本升至 version=5：up→down→up，含 T14 0004 与 T10 0005 逐级回滚断言）。
- 已知限制：T14 不包含代理收益账单/结算（`/v1/agent/revenue*` 已由 T15 实现，见 §12）；看板 `revenue_summary` 固定为 0；`0004` 回滚在库中已存在“迁移后商户城市与历史场次城市不一致”的数据时需先对账处理（历史不可改写的设计结果），干净数据与 CI 往返迁移正常。

---

## 11. 预订、支付、退款、核销与 Worker（T10）

- 模块：`services/api/internal/payment`（模型/仓储/服务/处理器/网关/DTO）与 `services/api/internal/worker`（outbox 重试与定时扫描）；经 `internal/app/server.go` 转发接入 OpenAPI 路由。Worker 二进制：`cmd/worker`。
- 迁移：`services/api/migrations/0005_bookings_payments_worker.up.sql`（`booking`、`booking_item`、`redemption`、`payment`、`refund`、`reconcile_case`、`idempotency_record`、`outbox_task`），独立编号，不修改 0001–0003。
- 订单状态机：`pending_payment → paid → confirmed → redeemed`，另有 `cancelled`、`expired`、`refund_pending`、`refunded`、`closed_no_show`；非法流转返回 409 `INVALID_STATE_TRANSITION`。
- 订金：`deposit_fen = ceil(Σ(qty × 成交单价) × deposit_ratio_bp / 10000)`（默认 `deposit_ratio_bp=2000`，即 20%；向上取整）；场次规则快照含 `deposit_ratio_bp`、`cancel_cutoff_hours`、`refund_policy_text`、`missed_policy_text`、`rule_version`。`payable_amount_fen = total_amount_fen - deposit_fen`。
- 试预约/无款：`booking.trial_no_payment=true` 且 `trade.payment=false` 时，下单直接置为 `confirmed`（跳过订金与支付单，`expires_at=null`）；`trade.payment=false` 且未开启试预约返回 403 `FEATURE_DISABLED`（`details.feature_key="trade.payment"`）。
- 并发与幂等：下单按 `session_menu_item_id` 主键升序 → `time_slot` 顺序 `SELECT ... FOR UPDATE`；库存不足 409 `STOCK_INSUFFICIENT`，时段满 409 `SLOT_FULL`；下单单事务写入订单、明细、规则/地点/开席时间快照、支付单（如有）、幂等记录与 outbox 任务；`(merchant_id, idempotency_key)` 唯一，重放校验规范化请求哈希，不一致返回 409 `IDEMPOTENCY_CONFLICT`。
- 库存/时段释放幂等：`booking.inventory_released_at` 标记确保同一订单只释放一次（取消、支付超时、未核销退款/场次地点变更自动退款等入口统一调用 `trade.Service.ReleaseBookingInventory`）。
- 支付网关：`PaymentGateway` 接口含 mock 与微信骨架。mock 真实走状态机：下单生成可预测外部单号 `MOCK-PAY-<payment_id>`，通过 `outbox_task(task_type=mock_payment_callback)` 异步投递签名回调；回调 HMAC-SHA256 签名头 `X-Mock-Signature`（密钥 `PAYMENT_MOCK_SECRET`），退款外部单号 `MOCK-REF-<refund_no>`。微信骨架配置 `WECHAT_APP_ID`/`WECHAT_MCH_ID`/`WECHAT_APIV3_KEY`；未配置时下单/退款/回调返回 503 `DEPENDENCY_UNAVAILABLE`（`details.channel_code="CHANNEL_UNAUTHORIZED"`），已配置时下单/退款返回 `CHANNEL_NOT_IMPLEMENTED`（首期不接真实渠道），回调使用 `X-Wechat-Signature` HMAC 验签骨架。`APP_ENV=production` 拒绝 mock 渠道启动。
- 支付回调 `POST /v1/payments/callback/{provider}`（公开，`security: []`）：验签失败 403；非法 JSON/缺外部单号/未知状态 400 `VALIDATION_FAILED`；`(provider, external_ref)` 去重，重复成功回调幂等；金额不一致写 `reconcile_case(type=amount_mismatch)` 且不推进支付；未知外部单号写 `orphan_callback` 工单；失败回调将支付单置 `failed` 并释放 `pending_key`；成功回调在 booking 行锁内处理：若订单已过期/已关闭（含回调到达时已超过 `expires_at`，先按超时释放）则记 `late_callback` 工单、自动按原路全额退款（系统发起/审批、`refund.execute` outbox）并将订单置 `refund_pending`。退款回调 `POST /v1/refunds/callback/{provider}` 同样验签/去重/金额校验，成功联动更新退款单、支付单、订单与 `refund.succeeded` 审计，失败写 `refund_failed` 工单并恢复订单状态。
- 支付超时与爽约：Worker 定时周期（默认每 10 秒，见 `cmd/worker/main.go`）扫描两类任务：① `pending_payment` 且 `expires_at <= now` 的订单，释放库存/时段并置 `expired`（与回调以 booking 行锁先到先得）；② 场次 `end_at <= now` 且场次状态为 `published`/`ended` 时，将未核销的 `paid/confirmed` 订单置 `closed_no_show`（`payment.Repo.MarkNoShows`）。
- 取消与退款规则（以订单 `rule_snapshot_json` 为准）：
  - 顾客提前通知取消：默认无截止时间（`cancel_cutoff_hours=0` 表示无截止），开席前取消全额退订金；若场次规则设置截止小时且取消时距开席不足截止线，则不退订金；开席后取消不退订金；取消均释放库存/时段。
  - 商户取消 / 平台管理员取消 / 场次地点变更：全额退订金；成交后已核销订单不可由顾客/商户直接退款，仅平台管理员可通过 `/v1/admin/bookings/{id}/refund` 发起并留审计。
  - 未核销订单商户 owner 可经 `POST /v1/bookings/{id}/refund` 退款；已核销订单该接口返回 403；累计退款金额不得超过支付金额（超限 422 `RULE_VIOLATION`）。
  - 场次取消/地点变更：对 `paid/confirmed` 有效订单批量自动创建 `pending` 退款单（`requested_by=system`、`approved_by=system`）、`refund.execute` outbox、通知任务与事件；退款经 Worker 调用渠道原路执行。
- 核销：仅 `confirmed` 订单可核销；`POST /v1/merchant/redemptions` 支持 `redeem_token`（`merchant_scan`，HMAC 签名凭证，10 分钟有效）或 `booking_no`（`staff_confirm`）；`POST /v1/bookings/{id}/redeem` 为按订单 ID 的 `staff_confirm`（可带 `code` 作为记录短码，≤32 字符，服务端仅存 SHA-256 `code_hash`）；`redemption.booking_id` 唯一 + `booking` 行锁保证单次成功，重复核销返回 409 `ALREADY_REDEEMED`。
- Worker：`internal/worker.Runner` 以 `FOR UPDATE SKIP LOCKED` 领取到期 `outbox_task`，先重排超时 `running` 任务（默认 5 分钟），在事务外执行任务（`mock_payment_callback`、`refund.execute`、`notify_session_cancelled`、`notify_session_changed`），成功置 `succeeded`；失败 `attempts+1`，指数退避（2s 起，每次翻倍，上限 5 分钟），达到 `max_attempts`（默认 5）置 `dead` 并写 `last_error`；`refund.execute` 死信会联动退款单 `failed`、`refund_failed` 工单并恢复订单状态。定时周期：outbox 默认每 5 秒处理一轮（每轮最多 20 条，`cmd/worker` 可通过 `WORKER_POLL_INTERVAL` 覆盖），支付超时释放与爽约关闭在同一定时周期内默认每 10 秒执行一轮；具体间隔见 `cmd/worker/main.go` 与 `internal/worker/runner.go`。

### 11.1 接口清单

| 方法与路径 | 说明 |
|---|---|
| `POST /v1/bookings` | 创建预订（`Idempotency-Key` 可选；请求体 `session_id`/`slot_id?`/`party_size`/`contact_name?`/`contact_phone?`/`remark?`/`items[{session_menu_item_id,qty}]`，`idempotency_key?`）；201 返回订单、明细、规则快照、支付单（试预约无支付单） |
| `GET /v1/bookings` | 顾客本人订单列表（分页，`status?`）；商户 owner/staff 可用 `GET /v1/merchant/orders`，平台管理员可用 `GET /v1/admin/bookings` |
| `GET /v1/bookings/{id}` | 订单详情（订单、明细、支付单、退款列表、核销记录、评价占位）；本人/所属商户/管理员可见 |
| `POST /v1/bookings/{id}/cancel` | 取消订单（`reason?`）；按规则快照判定退款，释放库存/时段；待支付订单置支付单 `expired`，可退款时进入 `refund_pending` 并写 `refund.execute` outbox |
| `POST /v1/bookings/{id}/refund` | 退款触发（T09 路由接入 T10 执行）：未核销由顾客本人/商户 owner/管理员发起，已核销仅平台管理员走下方专用接口；写 `refund(pending)` 与 `refund.execute` outbox |
| `POST /v1/bookings/{id}/redeem-token` | 生成核销凭证（顾客本人/商户 owner/管理员；仅 `confirmed`；已核销返回 410 `GONE`；返回 `redeem_token`、`expires_at`、`qr_payload`） |
| `POST /v1/bookings/{id}/redeem` | 商户按订单 ID 核销（`trade.redeem` 权限；`staff_confirm`，可带 `code`） |
| `POST /v1/payments/callback/{provider}` | 支付渠道回调（公开；验签、幂等、对账、迟到退款） |
| `POST /v1/refunds/callback/{provider}` | 退款渠道回调（公开；验签、幂等、对账、失败回退） |
| `POST /v1/payments/{id}/mock-confirm` | mock 渠道模拟确认支付（仅 mock 且非生产；订单相关方或管理员；幂等；404/403 校验） |
| `GET /v1/payments/{id}` | 查询支付单（订单可见性校验） |
| `GET /v1/merchant/orders` | 商户订单列表（owner/staff，分页，`status?`） |
| `POST /v1/merchant/orders/{id}/confirm` | 商户确认订单（owner/staff；`paid → confirmed`，审计 `booking.confirm`） |
| `GET /v1/merchant/redemptions/lookup` | 按 `booking_no` 或 `redeem_token` 查询可核销性（`trade.redeem`；返回 `can_redeem` 与不可核销原因） |
| `POST /v1/merchant/redemptions` | 商户核销（`trade.redeem`；`booking_no` 或 `redeem_token`） |
| `GET /v1/admin/reconcile-cases` | 对账工单列表（仅平台管理员；`status?`，分页） |
| `POST /v1/admin/reconcile-cases/{id}/resolve` | 对账工单处理（仅平台管理员；`status ∈ resolved,ignored` 默认 `resolved`，`resolution` 或 `conclusion` ≤512；已处理再处理 409） |
| `GET /v1/admin/bookings` | 平台管理员订单列表（分页，`status?`） |
| `POST /v1/admin/bookings/{id}/refund` | 平台管理员退款（支持已核销/爽约；`amount_fen?` 默认全部剩余可退，累计不得超支付金额；写 `booking.refund_request` 审计） |
| `GET /v1/admin/outbox-tasks` | outbox 任务列表（仅平台管理员；`status?`，分页；API 状态映射 `running→processing`、`succeeded→done`） |

### 11.2 审计与事件

- 审计动作：`booking.cancel`、`booking.confirm`、`booking.redeem`、`booking.refund_request`、`booking.expire`、`booking.no_show`、`payment.succeeded`、`payment.failed`、`payment.late_callback`、`refund.succeeded`、`refund.failed`、`reconcile_case.resolve`。
- 关键 outbox 任务：`mock_payment_callback`、`refund.execute`、`notify_session_cancelled`、`notify_session_changed`；任务唯一键 `idempotency_key` 防重复入队。

---

## 12. 营业日计费、账单与代理收益账本（T15）

- 模块：`services/api/internal/billing`（模型/仓储/服务/处理器/DTO）；经 `internal/app/server.go` 接入路由与 `payment` 退款成功钩子，由 `internal/worker.Runner` 每日结算与 `cmd/worker` 定时触发。
- 迁移：`services/api/migrations/0006_billing_agent_revenue.up.sql`（`tariff_version`、`service_day_bill`、`billing_adjustment`、`agent_revenue_ledger`），独立编号，不修改 0001–0005。
- 计费口径：首期 SaaS 日费 `fee_type=saas_day_fee`，默认 `660` 分/有效营业日（费率版本 `tariff_version.amount_fen`）；`business_day` 取 `business_session.day`；有效营业日 = 当日存在 `published` 场次且该场次下至少 1 笔 `paid`/`confirmed`/`redeemed` 订单；无场次、仅未支付订单或场次取消的日期不产生账单。同一商户同一营业日同一费种仅一张账单（`UNIQUE(merchant_id, business_day, fee_type)`），多场次合并为一张。
- 自动结算：Worker 按城市时区在每日 `00:10` 之后（`IsSettlementDue` 含 `00:10` 边界）结算前一日 `business_day`；时区取 `city.timezone`（非法/空回退 `Asia/Shanghai`）；每商户受 `billing.saas_fee` 开关控制（关闭时跳过并记 `BillsSkippedByFlag`）；无有效费率版本时惰性创建 `saas_day_fee` v1（660 分、ratio 0、active）。同法重复执行幂等：已存在账单返回 `existed`，不重复计费。
- 费率版本：`tariff_version` 按 `UNIQUE(platform_id, fee_type, version)` 版本化；新建 `active` 版本会自动将原 `active` 版本置为 `retired` 并写 `effective_to`；`draft` 不生效。金额/比例等校验失败 400，越权 403。
- 账单状态机：
  - DB：`pending → confirmed → invoiced/paid`，`pending|confirmed → cancelled`（豁免/作废），`confirmed|invoiced → paid`。
  - API：`POST /v1/admin/bills/{id}/confirm`（`pending→confirmed`，已 confirmed 幂等）；`mark-paid`（`confirmed`/`invoiced→paid`，已 paid 幂等，标记后触发代理收益计提）；`waive`（`pending`/`confirmed→waived`，应付清零、生成 `approved` 的 `waive` 调整单，已 waived 幂等）。非法流转 409 `INVALID_STATE_TRANSITION`；不存在 404。
  - 契约映射：DB `invoiced` 在 API 中映射为 `confirmed`，DB `cancelled` 映射为 `waived`；OpenAPI 枚举 `disputed` 无对应 DB 状态，当前不产生。
- 账单调整：`billing_adjustment.type ∈ refund_adjust|waive|manual`，`status ∈ pending|approved|rejected`，金额可为负；`POST /v1/admin/bills/{id}/adjust` 立即生成 `manual` 且 `approved` 的调整并更新 `adjustment_fen`/`payable_fen`（调整后应付不得小于 0，金额 0 或原因为空/超 500 字 400，已豁免/作废账单调整 422 `RULE_VIOLATION`）。退款成功钩子在同一退款事务内检查该订单所属营业日是否仍有效：若失效，为对应账单创建 `pending` 的 `refund_adjust` 调整（金额 `-amount_fen`，来源 `refund/refund_id`），不直接改账单；重复回调由 `UNIQUE(bill_id, type, source_type, source_id)` 幂等。审批能力（`ApproveAdjustment` 通过后应用账单并同步代理收益；`RejectAdjustment` 拒绝）已在服务层完整实现并测试，但**当前 OpenAPI 契约未暴露独立调整单列表/审批接口**。
- 代理收益账本：`agent_revenue_ledger` 以 `UNIQUE(agent_id, type, source_id)` 幂等，`rule_snapshot_json` 固化计费基数、费率版本、`ratio_bp`、舍入方式等。类型：`accrual`（账单标记已付后按 `amount_fen = floor(payable_fen × ratio_bp / 10000)` 计提，前提 `agent_revenue.enabled=true` 且商户归属有效代理并覆盖账单城市）、`adjustment`（已付账单的人工调整按原快照比例同步计负向/正向收益）、`settlement`（结算登记）。状态机：`pending → confirmed → settled`，`pending|confirmed → reversed`；非法流转 409；已 settled 不可确认/冲销。
- 开关与权限：
  - `GET /v1/merchant/bills`：商户 owner/staff 可读；顾客 403。`GET/POST /v1/admin/tariffs`、`GET /v1/admin/bills`、账单确认/标记已付/豁免/调整：仅 `platform_admin`（需 `billing.manage`）；其中 `GET` 查询与存量账单操作不受 `billing.saas_fee` 影响，`POST /v1/admin/tariffs` 在 `billing.saas_fee=false` 时 403 `FEATURE_DISABLED`。
  - `GET /v1/agent/revenue`、`POST /v1/agent/revenue/settlement-requests`：需 `city_agent`/`city_operator`（`platform_admin` 可代管）且 `city_agent.enabled=true`，并额外要求 `agent_revenue.enabled=true`；关闭时 403 `FEATURE_DISABLED`（`details.feature_key` 为对应键）。`GET /v1/admin/agent-ledger`、确认/结算：仅 `platform_admin`，不受 `agent_revenue.enabled` 影响。
- 接口清单：

| 方法与路径 | 说明 |
|---|---|
| `GET /v1/merchant/bills` | 商户本人营业日账单分页（`from`/`to` 营业日闭区间，YYYY-MM-DD；非法区间 400） |
| `GET /v1/admin/tariffs` | 费率版本列表（按平台） |
| `POST /v1/admin/tariffs` | 新建费率版本（`fee_type=saas_day_fee`、`amount_fen ≥ 0`、`ratio_bp 0..10000`、`status ∈ draft|active`；新建 active 自动退役旧 active） |
| `GET /v1/admin/bills` | 平台账单分页（过滤 `city_id`/`merchant_id`/`business_day`） |
| `POST /v1/admin/bills/{id}/confirm` | 确认账单（幂等） |
| `POST /v1/admin/bills/{id}/mark-paid` | 标记已支付（幂等；触发代理收益计提） |
| `POST /v1/admin/bills/{id}/waive` | 豁免账单（body `{reason}`，1–500 字符；生成 waiver 调整单；幂等） |
| `POST /v1/admin/bills/{id}/adjust` | 人工调整账单（body `{adjustment_fen, reason}`；立即生效并写审计） |
| `GET /v1/agent/revenue` | 代理本人收益账本分页（仅返回本人代理主体，忽略外部 `agent_id` 过滤） |
| `POST /v1/agent/revenue/settlement-requests` | 代理登记结算申请（body `{city_id, merchant_id, amount_fen, note?}`；`amount_fen` 非零整数且不得为字符串，`note ≤ 500`；城市/商户须在授权范围，返回 201 的 `pending` 结算条目） |
| `GET /v1/admin/agent-ledger` | 平台代理收益账本分页（过滤 `agent_id`/`status`；`status` 接受 `pending|confirmed|settled|void` 及 DB 原生 `reversed`，其他 400） |
| `POST /v1/admin/agent-ledger/{id}/confirm` | 确认收益条目（`pending→confirmed`，已确认幂等） |
| `POST /v1/admin/agent-ledger/{id}/settle` | 标记收益已结算（`confirmed→settled`，已结算幂等） |

- 契约映射与未暴露能力：账本 DB `type` → API `source_type`：`accrual→saas_fee_share`、`adjustment→manual_adjustment`、`settlement→settlement`；DB `status=reversed` → API `void`。脱离 OpenAPI 契约的内部服务能力包括：调整单审批通过/拒绝（`ApproveAdjustment`/`RejectAdjustment`）、账单调整单查询、按城市/日期手动触发结算、账本冲销（`ReverseLedgerEntry`，`pending|confirmed → reversed`），后续如需对外使用应先补充契约并重新生成客户端。
- 审计动作：`tariff.seeded`、`tariff.created`、`bill.generated`（system）、`bill.confirmed`、`bill.paid`、`bill.waived`、`bill.adjusted`、`billing_adjustment.created`（system，退款调整）、`billing_adjustment.approved`、`billing_adjustment.rejected`、`agent_revenue.accrued`（system）、`agent_revenue.adjusted`、`agent_revenue.settlement_requested`、`agent_revenue.confirmed`、`agent_revenue.settled`、`agent_revenue.reversed`。
- 测试：单元测试 `services/api/internal/billing/model_test.go`（时区/结算边界/目标营业日/账单号/分成舍入与负数/状态机矩阵/原因长度/快照 JSON/DTO 映射）；集成测试 `services/api/tests/integration/t15_helpers_test.go`、`t15_billing_test.go`（有效营业日判定、多场次合并、660 分、重复结算幂等、00:09/00:10 与城市时区边界、费率版本与开关、权限与查询）、`t15_lifecycle_test.go`（账单流转幂等/非法流转/人工调整/豁免）、`t15_refund_test.go`（退款导致失效生成 pending `refund_adjust`、审批通过/拒绝幂等与状态机）、`t15_agent_revenue_test.go`（计提比例与舍入、负数调整、开关行为、代理隔离、账本状态机、结算登记校验与审计）、`tests/integration/migrations_test.go`（合并迁移链 version=7 往返，含 T15 4 张表与 T11 10 张表/唯一索引断言）。
- 已知限制：OpenAPI 未暴露调整单审批/账本冲销/账单手动生成接口（仅服务层能力）；`GET /v1/agent/dashboard` 的 `revenue_summary` 仍为 T14 占位 0（不在本任务范围）；代理收益计提基于账单 `payable_fen` 的当前费率比例，历史费率调整不回溯重算；`billing.saas_fee` 仅控制新费率创建与自动/手动计费，不阻断存量账单查询与处理。


## 13. 内容、共创、评价、举报申诉与分享归因（T11）

- 模块：`services/api/internal/social`（`model.go`/`repo.go`/`service*.go`/`handlers.go`/`dto.go`）；对象存储与分享令牌位于 `internal/platform/storage`（`LocalStore` 预签名直传/校验/公开读取、`S3Store` 骨架 503、`SignShareToken`/`ParseShareToken`）；经 `internal/app/server.go` 转发接入 OpenAPI 路由。
- 迁移：`services/api/migrations/0007_social.up.sql`（`media_asset`、`content_post`、`moderation_case`、`co_creation_idea`、`idea_vote`、`idea_comment`、`review`、`reaction`、`share_event`、`event_log`），独立编号，不修改 0001–0006。
- 媒体上传：`POST /v1/merchant/media/upload-url` 创建 `media_asset(status=uploading)` 并返回 15 分钟有效的预签名直传地址（本地存储 `PUT /v1/media/local/<key>?exp=&mime=&size=&sig=` 校验 HMAC、有效期、Content-Type 与 Content-Length；`BLOB_STORE=s3` 返回 503 `DEPENDENCY_UNAVAILABLE`）；客户端直传后 `POST /v1/merchant/media/{id}/complete`（`sha256` 可放请求体或查询参数）核对对象存在、大小、MIME（协议嗅探+扩展名回退）与 SHA-256，通过置 `ready`，不通过置 `rejected` 并返回 422 `RULE_VIOLATION`；`ready` 对象可通过 `url`（`/media/<key>`）读取，`rejected`/`deleted` 不可再 complete（409）。上传限制：图片 JPEG/PNG/WebP/GIF/HEIC/HEIF ≤10MiB，视频 MP4/QuickTime/WebM ≤100MiB。
- 内容发布与审核：草稿（`draft=true`）可随时保存；发布需 `content.publish` 开关开启（关闭时返回 403 `FEATURE_DISABLED`，`details.feature_key="content.publish"`），`moderation.auto_approve=true` 时直接 `approved` 并写 `published_at`，否则 `pending`（公众不可见）。公开列表仅返回未删除且 `approved` 的内容；`GET /v1/admin/contents` 与 `POST /v1/admin/contents/{id}/review` 支持 `approve`/`restore`→`approved`、`hide`/`uphold`→`hidden`、`reject`/`reject_content`→`rejected`，并生成 `moderation_case(source=moderation)` 与 `content.review` 审计。商户删除为软删除（`deleted_at`，幂等 204）。
- 内容与评价反应：`POST/DELETE /v1/content/{id}/reactions`、`POST /v1/reviews/{id}/reactions`，类型 `like`/`useful`（兼容 `helpful`），`reaction` 表 `UNIQUE(target_type,target_id,user_id,type)` 保证幂等；内容 `like_count` 由 `reaction(type=like)` 重算。
- 评价：`POST /v1/bookings/{id}/review` 仅订单本人且 `booking.status=redeemed` 可提交，否则 422 `RULE_VIOLATION`；每订单唯一（`uk_review_booking`），重复返回 409 `DUPLICATE_REVIEW`；评分 1–5、内容 ≤2000 字、图片 ≤9 张。低分（≤2）不会自动隐藏，一律落 `status=published`（DTO 映射 `approved`）；隐藏仅由举报/审核处置触发。商户 `POST /v1/merchant/reviews/{id}/reply`（或内容下评价回复路由）回复评价，`GET /v1/merchant/reviews` 查看本商户评价。
- 举报、审核与申诉：`POST /v1/moderation/reports`（举报对象 `content`/`review`/`idea`/`comment`/`user`/`merchant`，服务端校验对象存在并推导商户/城市，`source=user_report`、`status=open`）与商户 `POST /v1/merchant/reviews/{id}/report` 生成 `moderation_case`；平台管理员 `GET /v1/admin/moderation-cases?status=&target_type=` 列表、`POST /v1/admin/moderation-cases/{id}/resolve`（`uphold`/`reject`/`hide`/`restore`/`approve`/`reject_content`）处置目标（内容可见性、评价 published/hidden、媒体审核状态、共创状态）并记录 `resolution`、`handling_note`、`handled_by`、`resolved_at` 与 `moderation.case.resolve` 审计；`POST /v1/moderation/cases/{id}/appeal`（举报人/申诉人/目标所有人）新建 `moderation_case(appeal_of=原工单, appellant_id=申诉人, source=moderation, status=open)` 并将原工单置 `appealed`（申诉中的工单不可重复申诉）；平台管理员 `POST /v1/admin/moderation-cases/{id}/appeals/decide`（路径 id 可为申诉单或原单；裁决 `restore`/`approve`/`overturn`/`grant`→恢复，`hide`/`reject_content`→下架/驳回内容，`uphold`→维持处置，`reject`/`deny`/`dismiss`→驳回申诉维持原处置）同步落定申诉单与原单并写 `moderation.case.appeal_decide` 审计；`GET /v1/moderation/mine` 查看本人举报/申诉（`reporter_id` 或 `appellant_id`）。
- 共创：`POST /v1/ideas` 由顾客提交（服务端校验 `merchant_id` 存在并推导 `city_id`/`platform_id`，不信任伪造归属；`co_creation.enabled` 关闭返回 403 `FEATURE_DISABLED`），状态机 `submitted → accepted|rejected`、`accepted → trial|launched`、`trial → launched`，非法迁移 409 `INVALID_STATE_TRANSITION`；`POST/DELETE /v1/ideas/{id}/votes` 唯一投票（`uk_idea_vote_idea_user`，重复投票幂等返回最新计数），`POST /v1/ideas/{id}/comments` 支持 `parent_id` 回复；商户 owner `POST /v1/merchant/ideas/{id}/reply|accept|reject|trial|launch`；`launch` 必须同时提供非空 `consent_record` 与归属本商户的 `dish_id`（缺失返回 422 `RULE_VIOLATION`），写入 `naming_proposal`、`naming_consent_record_json`（含 `user_id`/`consent_at`/`consent_text_version`/`naming`/`consent_record`/`recorded_by`/`idea_id`）、`progress_updates_json`，并记 `idea.launch` 审计与 `idea_launched` 事件日志。公开列表默认排除 `archived`，`status=voting` 映射 `under_review`。
- 分享归因与事件：`POST /v1/merchant/share-cards`（`content.publish` 权限）生成本商户分享卡，签名 `share_token` 载荷 `{merchant_id, session_id?, content_id?, sharer_ref(哈希), channel_id, source, exp}`（默认 7 天），返回 `token`、`landing_url`、`image_url`、`expires_at`；`POST /v1/share-cards/{token}/resolve`（公开）校验签名/过期，返回 `valid`、归属与 `attribution`（`sharer_ref`/`channel`/`channel_id`/`source`/`merchant_id`/`session_id?`/`content_id?`），无效/过期返回 200 `valid=false`。`POST /v1/share-events`（公开/可选登录）`event_type ∈ share/view/click/booking` 映射 `share_event.event_type ∈ share_created/share_card_view/landing/click/convert` 与 `event_log`（`share_created`/`share_card_viewed`/`share_link_landing`/`share_link_click`/`share_converted`）：携带 token 时归属 `share_card`，否则 `source=channel`；`user_ref` 恒为 64 位 SHA-256 哈希（访客/用户/匿名，不落原始 openid、手机号、visitor_id），`metadata` 过滤敏感键（`openid`/`unionid`/`phone`/`mobile`/`visitor_id`/`session_key`/`access_token`/`token` 等）；`dedup_key` 优先取 `metadata.dedup_key`（`share_event:dk:`）或 `metadata.client_event_id`（`share_event:cid:`），否则按商户/场次/user_ref/事件/token 哈希/渠道/发生时间计算确定性哈希，`share_event` 与 `event_log` 均以 `UNIQUE(dedup_key)` + `INSERT IGNORE` 幂等，重放返回同一 `job_id`（已存在事件）。响应 202 `AcceptedResponse{job_id,status=accepted}`。
- 功能开关（服务层 + 路由层协同，按开关定义）：`content.creation` 关闭阻止新建/编辑内容与媒体上传，只读列表仍可访问；`content.publish` 关闭阻止新建发布、草稿转发布（保存草稿允许），已有已发布内容保留可见；`co_creation.enabled` 关闭阻止顾客提交/投票/评论/取消投票与商户回复/采纳/驳回/试做/上架，只读列表与详情仍可访问；`review.enabled` 关闭阻止评价提交、评价反应与商户回复，已有评价可读保留；`moderation.auto_approve=false` 时新发布内容进入 `pending`。
- 审计动作：`media.upload_url`、`media.complete`、`content.create`、`content.update`、`content.delete`、`content.review`、`review.create`、`review.reply`、`reaction.create`、`reaction.delete`、`idea.create`、`idea.vote`、`idea.unvote`、`idea.comment`、`idea.reply`、`idea.accepted`、`idea.rejected`、`idea.trial`、`idea.launch`、`share_card.create`、`moderation.case.create`、`moderation.case.resolve`、`moderation.case.appeal`、`moderation.case.appeal_decide`。

---

## 14. AI 统一接口、素材/经营/城市助手、知识系统与降级（T20）

- 模块：`services/api/internal/ai`（`model.go`/`tasks.go`/`provider*.go`/`safety.go`/`template.go`/`repo.go`/`service*.go`/`handlers.go`/`dto.go`）；经 `internal/app/server.go` 接入路由，Worker `internal/worker/runner.go` 新增 `ai.generate` 任务并调用 `ProcessGenerationJob`。
- 迁移：`services/api/migrations/0008_ai.up.sql`（`generation_job`、`ai_advice`、`knowledge_entry`），独立编号，不修改 0001–0007；`0008_ai.down.sql` 可逆。
- 统一 Provider 抽象：`Provider.Generate(ctx, GenerateRequest) (GenerateResponse, error)` 与 `Name()`；工厂 `NewProvider` 支持：
  - `AI_PROVIDER=""`（未配置）→ `DegradedProvider`（`degraded=true`、`notice="AI 模型未配置，以下为模板化结果"`、`degraded_reason=provider_not_configured`）。
  - `AI_PROVIDER=mock` → 确定性模板输出（`degraded=false`，`model_ref=mock:<task>`），用于开发与自动化测试。
  - `AI_PROVIDER=openai_compatible` → HTTP 调用 `POST {AI_API_BASE}/chat/completions`（可选 `Authorization: Bearer AI_API_KEY`，默认模型 `gpt-4o-mini`），解析 `choices[0].message.content` JSON 与 usage tokens；缺少 `AI_API_BASE`、不支持的 provider、网络/HTTP/解析失败或输出未通过安全校验时，重试 1 次后降级为模板化结果（`generation_job.status=degraded`，`model_ref=template`，`error_message` 记录脱敏原因 `provider_*`/`invalid_output`）。
- 相关环境变量（`infra/.env.example`）：`AI_PROVIDER`（空|`mock`|`openai_compatible`）、`AI_API_BASE`（`openai_compatible` 必填）、`AI_API_KEY`、`AI_MODEL`、`AI_DAILY_QUOTA`（默认 100，范围 1–100000，按作用域 UTC 自然日计数；超限返回 429 `RATE_LIMITED`）。
- 任务全集（`assistant_type` + 规范 `task_type`，均输出 `evidence` 与 `uncertainty_note`）：
  - 素材助手 `material`（作用域 `merchant`）：`material.copywriting`、`material.poster_copy`、`material.short_video_script`、`material.live_outline`。
  - 经营助手 `business`（作用域 `merchant`）：`business.prep_forecast`、`business.publish_timing`、`business.trial_suggestion`。
  - 城市助手 `city`（作用域 `city`）：`city.recommendation`、`city.content_plan`、`city.training_task`（首期城市助手默认关闭但能力完整实现）。
  - 知识助手 `knowledge`（作用域 `city`/`platform`）：`knowledge.summarize`，仅平台管理员可发起；跨商户聚合脱敏，样本商户数 `N<5` 时不返回明细/热门品类。
  - 兼容说明：为兼容验收脚本，服务层接受未带前缀的短任务名（如 `prep_forecast`），并落库规范全名；`task_type` 前缀与 `assistant_type` 不一致或未知值返回 400 `VALIDATION_FAILED`。
- 异步流程与幂等：
  - `POST /v1/ai/advice` 校验参数/作用域/权限/开关后，在同一事务写入 `generation_job(queued)`、`outbox_task(ai.generate)` 与 `ai_advice.create` 审计；即时返回 **202** `AcceptedResponse{job_id, status}`（`queued`/`accepted`/`running`）。Worker 消费 outbox：`running → succeeded|degraded`（或参数/作用域异常时 `failed`），写入 `ai_advice`、`ai_advice.generated` 系统审计并回填 `generation_job.advice_id`，重复执行幂等。
  - `Idempotency-Key` 由幂等中间件与 `generation_job.idempotency_key` 双重保证：同用户同键同请求返回同一 `job_id`（重复请求不重复计数、不重复建任务），同键不同请求体返回 409 `IDEMPOTENCY_CONFLICT`；不同用户使用相同原始键互不影响。
  - 输出证据：`output_json.evidence{window_start,window_end,sample_size}` 为必填（窗口按任务 14/30 天与固定时钟推导，样本量来自只读统计），`uncertainty_note` 必填；模板与 Provider 输出均经过违禁表述（医疗功效、原产地/有机认证、好评承诺等）与知识脱敏校验。
  - 审计动作：`ai_advice.create`、`ai_advice.generated`（system/`ai-worker`）、`ai_advice.approve`、`ai_advice.reject`、`ai_advice.feedback`、`ai_knowledge.create`、`ai_knowledge.review`、`ai_knowledge.publish`、`ai_knowledge.archive`；审批/拒绝/反馈记录变更前后快照；AI 流程不写入交易、内容、价格、库存、开关等业务表。

---

## 15. 渠道适配器边界、账号矩阵、内容授权、发布工作流与归因（T18）

- 模块：`services/api/internal/channel`（`adapter/types.go`、`adapters/{mock,wechat,douyin,kuaishou,meituan}`、`model.go`/`repo.go`/`service*.go`/`dto.go`/`handlers.go`）；经 `internal/app/server.go` 接入 OpenAPI 路由，异步发布由 `internal/worker.Runner` 消费 `outbox_task`（`distribution_publish`）并回调 `ChannelService.ProcessPublishTask`/`HandlePublishDead`。
- 迁移：`services/api/migrations/0009_channel.up.sql`（`channel`、`channel_account`、`content_license`、`distribution_task`，并登记 mock/wechat/douyin/kuaishou/meituan 5 个内置渠道参考行），独立编号，不修改 0001–0008；`down` 在关闭外键检查后按依赖逆序删除 4 张表。
- `ChannelAdapter` 边界：统一接口含 `Provider()`、`Capabilities()`、`Login`、`Share`、`CreatePayment`、`Refund`、`Publish`、`Analytics`；适配器错误码 `CHANNEL_UNAUTHORIZED`（未配置/未授权）、`CHANNEL_UNSUPPORTED`（不支持）、`CHANNEL_FAILED`（可重试失败），业务层仅依赖 `internal/channel/adapter` 类型，不直接引用渠道 SDK。
  - 能力状态：`unsupported` / `unauthorized` / `sandbox` / `production`；`sandbox`/`production` 为可用（`usable`）。`GET /v1/channels` 返回 5 渠道固定顺序、各 6 项能力（`login`/`share`/`payment`/`refund`/`publish`/`analytics`）的 `capability_details` 与布尔 `capabilities`，并带 `is_external` 与 `enabled`（受 `channel.external` 开关影响）；无任何可用能力的渠道（如 douyin/kuaishou/meituan）`enabled=false`、`status=disabled`。
  - mock：本地/测试模拟，真实执行状态机；外部单号通过 `DeterministicRef(prefix, parts...)` 生成（`prefix-` + `SHA256(parts以|连接)` 前 20 位大写十六进制），不依赖时间/随机数；发布生成确定性 `MOCK-PUB-<hash>` 与 `https://mock.channel.local/publish/<ref>`；标题或正文含 `[mock:fail]` 时返回可重试失败；发布成功模拟异步回调。
  - wechat：真实接入骨架；缺少 `WECHAT_APP_ID`/`WECHAT_APP_SECRET`/支付商户配置或未授权时 `Login`/`CreatePayment`/`Refund` 返回 `CHANNEL_UNAUTHORIZED`；`Share` 为本地分享能力（`sandbox`）；`Publish`/`Analytics` 为 `unsupported`（无官方内容发布 API，走人工发布）。
  - douyin / kuaishou：占位实现，能力为 `unauthorized`/`unsupported`；meituan：仅登记渠道账号，不抓取、不登录/支付/发布，能力为 `unsupported`。
- 渠道账号矩阵（`channel_account`）：归属 `owner_type` DB 枚举 `platform`/`city`/`merchant`，API `platform`/`city_operator`/`city_agent`/`merchant`（城市类 API 类型存 `credential_meta_json.owner_api_type`，默认 `city_operator`）；`UNIQUE(channel_id, owner_type, owner_id, external_id)`。凭据仅保存引用：`credential_ref`（密钥管理引用）与 `credential_meta_json`（refs/scopes/expires_at），请求/响应/审计均不落明文且 DTO 不暴露 `credential_ref`；提交 `access_token`/`refresh_token`/`app_secret`/`password`/`openid` 等明文字段返回 400 `VALIDATION_FAILED`。提供 `access_token_ref` 时账号置 `active`/`authorized` 并写 `authorized_at`，否则为 `pending_auth`/`unauthorized`。撤回幂等（`revoked`/`expired`，重复撤回不重复审计）；`PATCH` 支持更新显示名/`external_account_id`/重新授权引用，状态枚举非法 400。通用入口按会话推断归属；`/v1/merchant/channel-accounts` 商户 owner only；`/v1/agent/channel-accounts` 受 `city_agent.enabled` + `city_official_account.enabled` 双重开关约束，城市代理不能登记 `city_operator` 类型。
- 内容授权（`content_license`）与内容池：`POST /v1/content/{id}/license` 创建授权（201），校验授权方/被授权方存在，`allowed_scope_json.scopes` 支持 `city_pool`/`channel_distribution`/`internal`，`licensee_type ∈ platform/city_operator/city_agent/merchant`（城市类 `licensee_id` 为城市 ID）；同内容/被授权方/范围重复 active 授权 409；字段非法 400，授权对象不存在 404。授权过期惰性判定（`expires_at` 到期返回/落库 `expired`）。`GET /v1/content-pool`（商户/城市角色/平台管理员）仅返回 `approved` 内容且存在 active 未过期且范围含 `city_pool` 的授权（城市角色进一步限定授权城市与 licensee 城市匹配，越权城市 403；平台管理员可全量并可过滤城市）；`GET /v1/agent/content-pool` 需城市角色。撤回授权 `POST /v1/content-licenses/{id}/revoke` 幂等：非 `published`/`withdrawn` 关联任务级联 `withdrawn`（`result_json` 记录 `license_revoked`/`withdrawn_reason`/`previous_status`），`published` 任务保留状态并记录 `license_revoked` 提示；撤回后内容立即从内容池移除且不能再创建任务（422 `RULE_VIOLATION`）。
- 分发任务状态机（`distribution_task`）：`draft → pending_review → approved | rejected`；`approved → ready → published | failed`；未发布（`draft`/`pending_review`/`approved`/`rejected`/`ready`/`failed`）可 `withdrawn`；`published → withdrawn`；`failed` 经 `PATCH` 编辑并重新 `submit`/`approve` 后可重试；非法流转 409 `INVALID_STATE_TRANSITION`。
  - 创建：`POST /v1/distribution-tasks`（`content.publish` 开关控制写入）校验内容 `approved`、渠道账号 `active`/`authorized`、归属与内容权限；未提供授权时创建隐式 `channel_distribution` 授权（审计 `content_license.create_implicit`）；`idempotency_key` 唯一，同调用者同请求体重放返回原任务，被其他归属占用返回 409 `CONFLICT`；响应带归因参数（`task_id`/`channel`/`utm_*`/`share_token`/`landing_url`/`sharer_ref`）。`PATCH` 仅草稿/驳回/失败态可改标题正文等；`submit` 进入 `pending_review`。
  - 审核与发布：仅 `platform_admin` 可 `approve`/`reject`（`POST /v1/admin/distribution-tasks/{id}/approve|reject`，`reject` 需原因）；`approve` 在同一事务内完成 `pending_review → approved → ready`。若适配器 `publish` 能力可用（`sandbox`/`production`，如 mock）则自动模式：写入 `outbox_task`（`task_type=distribution_publish`，幂等键 `distribution_publish:<taskID>:r<retryCount>`，`next_run_at=scheduled_at` 或当前时间）并由 worker 消费；若 `publish` 为 `unsupported`/`unauthorized`（如 wechat/douyin/kuaishou/meituan）则 `publish_mode=manual`、`manual_required=true`，`result_json` 生成发布素材/分享文案，可通过 `POST /v1/distribution-tasks/{id}/manual-publish` 回填 `publish_ref`/`publish_url`/`published_at`（标题/链接缺失或链接非法 400；非 ready 或重复回填 409；写 `distribution_task.manual_publish` 审计）。worker 发布成功置 `published`（确定性 `publish_ref`/`publish_url`、`published_at`、清空 `error_message`）；瞬态失败按重试策略（`BackoffDelay(attempt)=min(2s<<(attempt-1),5m)`，最多 5 次）重试，耗尽进入死信并置 `failed`；永久错误（`CHANNEL_UNAUTHORIZED`/`CHANNEL_UNSUPPORTED`）立即置 `failed`；worker 对已 `withdrawn` 任务不作操作。
  - 撤回与归因：`POST /v1/distribution-tasks/{id}/withdraw` 幂等检查状态（已撤回 409）；`GET /v1/distribution-tasks/{id}/attribution` 按归因 `share_token` 聚合 `share_event`：`views = share_card_view + landing`、`clicks = click`、`bookings = convert`、`gmv_fen` 当前固定 0；无事件时 `available=false` 并给 `note`，不编造数据。归因 token 载荷含 `merchant_id`/`content_id`/`task_id`/`channel_id`/`source=distribution`/`sharer_ref`（SHA-256）/`exp`（30 天），`landing_url=PublicBaseURL+"/share/"+token`。
- 外部渠道开关：`channel.external=false`（默认）时，`POST /v1/channel-accounts` 与 `POST /v1/merchant/channel-accounts` 在路由策略层整体返回 403 `FEATURE_DISABLED`；外部渠道（`is_external=true`）的任务创建/审批在开关关闭时同样返回 403 `FEATURE_DISABLED`，既有任务查询与撤回保持可用；内部渠道（mock）在开关关闭时仍可完成登记、任务与发布（模块完整、mock 可验证）。`content.publish` 关闭阻止任务创建/提交，但读取/撤回/归因不阻断。
- 分享卡扩展：`POST /v1/share-cards` 通用入口（商户内容权限，route policy `""` 写操作）支持按场次/内容/菜品生成分享卡，校验商户归属（`merchant_id`/`session_id`/`content_id`/`dish_id` 不存在或跨商户 404），`channel` 默认 `wechat`，支持 `dish_id` 载荷并在 `POST /v1/share-cards/{token}/resolve` 的 `attribution` 中回传 `dish_id`；写 `share_card.create` 审计。商户专属 `POST /v1/merchant/share-cards` 保持兼容。

- 接口清单：

| 方法与路径 | 说明 |
|---|---|
| `GET /v1/channels` | 渠道能力矩阵（公开；含 `is_external`/`enabled`/`capability_details`/`capabilities`） |
| `GET /v1/channel-accounts` | 渠道账号列表（按可见范围/过滤分页） |
| `POST /v1/channel-accounts` | 通用登记渠道账号（按会话推断归属；受 `channel.external` 拦截） |
| `PATCH /v1/channel-accounts/{id}` | 更新账号显示名/外部账号 ID/授权引用并激活/重新授权 |
| `POST /v1/channel-accounts/{id}/revoke` | 撤回渠道账号授权（幂等） |
| `GET/POST /v1/merchant/channel-accounts` | 商户渠道账号列表与登记（owner only；POST 受 `channel.external` 拦截） |
| `GET/POST /v1/agent/channel-accounts` | 城市运营/代理渠道账号列表与登记（受双重城市开关约束；POST 受 `channel.external` 拦截） |
| `POST /v1/content/{id}/license` | 创建内容授权（`licensee_type`/`licensee_id`/`scopes`/`expires_at?`，重复 409） |
| `GET /v1/content-licenses` | 授权列表（按内容/被授权方/状态过滤，按可见范围） |
| `POST /v1/content-licenses/{id}/revoke` | 撤回授权（幂等；级联撤回未发布任务） |
| `GET /v1/content-pool` | 内容池列表（按城市/被授权方/平台管理员过滤） |
| `GET /v1/agent/content-pool` | 城市角色内容池（城市范围校验） |
| `GET/POST /v1/distribution-tasks` | 分发任务列表与创建（创建受 `content.publish` 控制；支持 `idempotency_key`） |
| `GET/PATCH /v1/distribution-tasks/{id}` | 任务详情与草稿/驳回/失败态编辑 |
| `POST /v1/distribution-tasks/{id}/submit` | 提交审核（`draft|rejected|failed → pending_review`） |
| `POST /v1/distribution-tasks/{id}/withdraw` | 撤回任务（未发布/已发布状态规则） |
| `POST /v1/distribution-tasks/{id}/manual-publish` | 人工发布结果回填（`publish_ref`/`publish_url`） |
| `GET /v1/distribution-tasks/{id}/attribution` | 任务归因聚合（发布前 `available=false` + `note`） |
| `POST /v1/agent/distribution-tasks` | 城市角色创建分发任务（城市账号校验） |
| `GET /v1/admin/distribution-tasks` | 平台管理员分发任务列表（过滤状态/渠道/城市等） |
| `POST /v1/admin/distribution-tasks/{id}/approve` | 审核通过（仅平台管理员；`approved→ready` 同事务） |
| `POST /v1/admin/distribution-tasks/{id}/reject` | 审核驳回（需原因） |
| `POST /v1/share-cards` | 通用分享卡生成（支持 `dish_id`，商户内容权限） |
| `GET /v1/ai/status` | 需登录；返回 `configured`、`provider`、`degraded`、`reason`、`message`、`assistants{material,business,city}` 开关状态与整体状态；`AI_PROVIDER` 为空时 `configured=false`、`degraded=true`、`reason=provider_not_configured`、`message="AI 模型未配置，以下为模板化结果"`；三类开关均关闭时 `status=disabled`、`reason=assistants_disabled`。 |
| `POST /v1/ai/advice` | 需登录且具备作用域权限；请求 `{assistant_type, task_type, scope_type, scope_id, input_refs? ≤20, constraints? ≤16KB}`；返回 202 `{job_id,status}`；非法任务/作用域/输入 400，作用域不存在 404，越权 403，开关关闭 403 `FEATURE_DISABLED`（`details.feature_key` 为 `ai.material`/`ai.business`/`ai.city`；知识摘要不受开关限制但仅管理员），配额超限 429 `RATE_LIMITED`，幂等冲突 409。 |
| `GET /v1/ai/advice` | 建议分页列表；过滤 `scope_type/scope_id/assistant_type/status/page/page_size`；非管理员仅见自身可访问作用域且不返回 `knowledge` 建议；`status` 支持 `generated/approved/rejected/expired/succeeded/failed/pending`，`queued/running` 返回空列表，非法值 400。 |
| `GET /v1/ai/advice/{id}` | 建议详情；`id` 也可为尚未完成的 `job_id`（返回 `queued/running/failed` 合成的任务状态视图）；不存在 404。 |
| `POST /v1/ai/advice/{id}/approve` | 人工审批通过（可选 `{note}`）；需商户 owner（或平台管理员），仅 `generated` 可审批，重复/非法流转 409；写 `approved_by/approved_at` 与审计。 |
| `POST /v1/ai/advice/{id}/reject` | 人工拒绝（必填 `{reason}`，1–500 字符）；需商户 owner（或平台管理员），仅 `generated` 可拒绝；写 `reject_reason` 与审计。 |
| `POST /v1/ai/advice/{id}/feedback` | 提交人工反馈（`{adopted: bool, effect_note? ≤1000, rating? 1–5}`）；记录 `feedback_json` 与审计，不改变建议状态；非法参数 400。 |
| `GET /v1/knowledge/entries` | 需登录；公开已发布知识条目分页列表（过滤 `category/page/page_size`），仅返回 `published`；未发布内容不可见。 |
| `GET /v1/admin/knowledge/entries` | 仅平台管理员；知识条目分页管理列表，支持状态过滤（`draft/pending_review/published/archived` 及 `in_review`）、`category`。 |
| `POST /v1/admin/knowledge/entries` | 仅平台管理员；新建知识条目（`category ≤64`、`title ≤200`、`content_md ≤20000`、`tags ≤20 项且单项 ≤32`），初始 `draft`、`version=1`，返回 201 与管理审计。 |
| `POST /v1/admin/knowledge/entries/{id}/review` | 仅平台管理员；审核处置：`approve/restore`→`pending_review`，`reject/reject_content/uphold`→`draft`，`hide`→`archived`；`archived` 不可再流转（409）；记录审核人/时间与审计。 |
| `POST /v1/admin/knowledge/entries/{id}/publish` | 仅平台管理员；仅 `pending_review → published`，记录 `published_at`、`version+1` 与审计；其他状态 409。 |
| `POST /v1/admin/knowledge/entries/{id}/archive` | 仅平台管理员；非 `archived → archived`，重复归档 409；写审计。 |

- 审计动作：`channel_account.create`、`channel_account.update`、`channel_account.revoke`、`content_license.create`、`content_license.create_implicit`、`content_license.revoke`、`distribution_task.create`、`distribution_task.update`、`distribution_task.submit`、`distribution_task.approve`、`distribution_task.reject`、`distribution_task.withdraw`、`distribution_task.published`、`distribution_task.failed`、`distribution_task.manual_publish`、`share_card.create`。
- 测试：适配器契约测试 `services/api/internal/channel/adapters/contract_test.go`（同一套件覆盖 5 个适配器）；单元测试 `services/api/internal/channel/service_unit_test.go`（状态机矩阵、授权范围、归属映射、能力 DTO、确定性归因、DTO 不泄露凭据）；集成测试 `services/api/tests/integration/t18_channel_test.go`（内部/外部开关、账号生命周期与鉴权、内容授权/内容池/撤回级联、mock 自动发布与归因聚合、驳回/失败重试/人工回填、外部渠道发布拦截、菜品分享卡）；`tests/integration/migrations_test.go` 覆盖 0009 迁移 up/down/up、4 张表与关键唯一索引。
- 已知限制：外部渠道（wechat/douyin/kuaishou/meituan）未实现真实第三方 API 调用，paids/登录/发布以骨架或人工模式呈现；归因 `gmv_fen` 固定 0（无订单归因结算接入），仅统计分享事件计数；`GET /v1/channels` 的可用能力来自适配器实现（DB `capabilities_json` 参考行随适配器刷新）。
- 权限与作用域：平台管理员可访问全部作用域与管理知识条目；商户 owner 可读/写本商户建议并审批/拒绝，商户 staff 可发起/查看/反馈但不可审批/拒绝；城市运营者可访问本城市建议，代理仅在本城市存在有效 `agent_city` 授权时可访问；顾客无权访问 AI 接口。`GET /v1/ai/advice` 与详情按角色作用域隔离；`POST /v1/ai/advice`、列表与详情受 `ai.material`/`ai.business`/`ai.city` 开关约束（路由层 `anyOf` 与 `DynamicAIAdvice` + 服务层作用域级开关校验；开关支持平台/城市/商户级覆盖，关闭时返回 403 `FEATURE_DISABLED` 并写 `feature_flag.denied` 审计）。
- 状态与契约映射：`ai_advice` DB 状态保持 `generated/approved/rejected/expired/failed`，DTO 将 `generated/approved/rejected` 映射为 `succeeded`、`failed/expired` 映射为 `failed`，审批状态映射 `generated→pending`；未完成任务详情按 `generation_job.status` 返回 `queued/running/failed`。
- 测试：单元测试 `services/api/internal/ai/provider_test.go`（Provider 工厂/契约/mock/降级/OpenAI 兼容调用与异常）、`safety_test.go`（证据窗口与不确定性校验、违禁表述、知识 N<5 脱敏、11 类模板）、`tasks_test.go`（任务全集/作用域/开关键）、`service_unit_test.go`（状态/校验/过滤/映射/知识校验）；集成测试 `services/api/tests/integration/t20_ai_test.go`（真实 MySQL：未配置降级与核心交易不受影响、mock 全任务与证据窗口、审批/拒绝/反馈审计与业务表无副作用、权限与作用域隔离、功能开关、参数/配额/幂等、Provider 失败降级与知识条目生命周期）；`tests/integration/migrations_test.go` 验证 0008 up→down→up。
- 已知限制与说明：
  - 任务描述“交付物”条目提到 `POST /v1/ai/advice` 返回 200 且直接带 `output_json.degraded/notice`，与流程条目及 OpenAPI `AcceptedResponse` 的 202 异步模式冲突；本实现按 OpenAPI 与流程采用 **202 `{job_id,status}`**，降级结果通过 `GET /v1/ai/advice/{job_id}`（或执行 outbox 后生成的 advice 详情）读取 `degraded=true` 与 `notice`，并在 `generation_job.status=degraded` 留痕，需上游确认口径。
  - 外部 T23 验收脚本若以不存在的建议/任务 ID 调用审批/拒绝/反馈/详情并期望 200，本实现按 REST 语义返回 404；若携带未加前缀的短任务名（如 `prep_forecast`）则已兼容放行。
  - 真实 `openai_compatible` 调用仅在单测中以 fake HTTP Server 验证协议，集成测试使用 mock/降级/自定义非法 Provider，未连接真实外部模型服务。
