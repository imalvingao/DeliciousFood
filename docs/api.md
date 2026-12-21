# 接口说明（API 契约与统一约定）

> 版本：T02 契约骨架（I74-80，2026-12-21）
> 契约唯一源：`services/api/openapi/openapi.yaml`（OpenAPI 3.0.3）
> 依据：系统架构设计 v0.1 §5（API 设计规范）与 §8（工程规范）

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

## 3. 认证与鉴权骨架

- 中间件实现：`services/api/internal/httpapi/auth.go`。
- 受保护操作：`AllOperations` 中除去 `PublicOperations`（OpenAPI 中 `security: []` 的 17 个公开操作）之外的全部操作。
- 公开操作（17）：`GET /healthz`、`GET /readyz`、`POST /v1/auth/login`、`GET /v1/cities`、`GET /v1/merchants/{id}/today`、`GET /v1/merchants/{id}`、`GET /v1/merchants/{id}/sessions`、`GET /v1/merchants/{id}/sessions/{sid}`、`GET /v1/merchants/{id}/contents`、`GET /v1/channels`、`POST /v1/payments/callback/{provider}`、`POST /v1/refunds/callback/{provider}`、`GET /v1/ideas`、`GET /v1/ideas/{id}`、`GET /v1/content`、`POST /v1/share-events`、`POST /v1/share-cards/{token}/resolve`。
- 缺少 `Authorization` 或格式非 `Bearer <token>`：返回 401 `UNAUTHENTICATED`。
- 令牌解析通过 `TokenResolver` 接口注入；T02 默认 `placeholderTokenResolver` 一律返回 401，T06 接入 `auth_session` 查询。
- 会话上下文：`Session{UserID, Roles, TokenID}`，通过 `SessionFrom(c)` 获取；角色守卫 `RequireRoles(...)` / `RequireRole(...)`：无会话 401 `UNAUTHENTICATED`，角色不匹配 403 `FORBIDDEN`（细粒度 `Authz.Require` 由 T05 实现）。
- 日志中 `user_id` 仅输出 `HashUserID`（SHA-256 前 12 位十六进制），不记录令牌原文。

---

## 4. 中间件链与占位处理器

请求处理顺序（`NewRouter`）：

1. `RequestID()`：复用/生成 `X-Request-Id`，写入 context 与响应头；
2. `AccessLog(logger)`：slog JSON 访问日志，字段 `msg=http_request`、`request_id`、`method`、`route`（未匹配为 `unmatched`）、`status`、`latency_ms`、可选 `user_id`（哈希）；
3. `Recovery(logger)`：捕获 panic，记录 `panic_recovered`（含堆栈）并返回 500 `INTERNAL_ERROR` 统一错误体；
4. `Auth(resolver)`：见 §3；
5. `Idempotency(opts)`：见 §5；
6. 生成的路由处理器（`RegisterHandlersWithOptions`，`ErrorHandler: bindErrorHandler`）。

其他统一处理：

- 未匹配路由（`NoRoute`）：404 `NOT_FOUND`（`接口不存在`）。
- 参数绑定错误（路径/查询/请求头）：oapi-codegen `ErrorHandler` 转为 400 `VALIDATION_FAILED` 并填充 `details.fields`；非 400 状态归一化为 500 `INTERNAL_ERROR`，不泄露底层细节。
- T02 阶段除 `/healthz`、`/readyz` 外，全部 204 个业务操作由 `Unimplemented` 占位实现返回 501 `NOT_IMPLEMENTED`（`接口尚未实现`）；`/healthz` 返回 200 `{"status":"ok"}`；`/readyz` 数据库可用返回 200 `{"status":"ok","checks":{"db":"ok"}}`，不可用返回 503 `DEPENDENCY_UNAVAILABLE`。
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

- `placeholderTokenResolver` 与内存幂等存储为 T02 骨架，生产由 T06（认证）与后续任务替换为持久化/共享存储实现。
- T02 阶段所有业务接口返回 501；具体实现按后续任务推进，每次实现需保持与契约一致并补充对应测试。
- `/readyz` 当前仅检查数据库连通性；Redis/对象存储检查由后续任务按依赖接入。
