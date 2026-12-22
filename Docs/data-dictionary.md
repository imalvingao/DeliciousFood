# 数据字典（A 组：组织与身份数据模型）

> 版本：v0.2（T04 / I74-82，2026-12-21；T06 / I74-84 补充登录、会话与身份绑定口径，2026-12-22）
> 依据：系统架构设计 v0.1 §2（数据模型与约束约定）、§2.2 A 组逻辑表、§4.5（商户转移）、§8.1（工程规范）
> 迁移文件：`services/api/migrations/0002_platform_org_auth.up.sql` / `.down.sql`
> 说明：本文件仅描述已落地的 A 组逻辑表；后续域（交易、内容、账单等）在各自迁移落地后补充。

## 1. 全局约定（架构 §2）

| 项 | 约定 |
|---|---|
| 主键 | `CHAR(26)` ULID（大写 Crockford Base32，由 `internal/platform/idgen` 生成，进程内单调递增） |
| 时间 | `DATETIME(3)`，统一存 UTC；`created_at` / `updated_at` 默认 `CURRENT_TIMESTAMP(3)` |
| 日期 | `day` / `business_day` 为对应城市时区的 `DATE`（A 组暂无日粒度列） |
| 金额 | `BIGINT` 分（`*_fen`，A 组暂无金额列） |
| 枚举 | `VARCHAR(32)` + `CHECK` 约束 |
| 外键 | `ON DELETE RESTRICT`；跨域引用（如 `cover_media_id`、`source_channel_id`）暂不建 FK，待对应迁移落地 |
| 扩展字段 | `*_json` 为 MySQL `JSON` |
| 平台归属 | 城市归属平台；商户经复合外键 `(city_id, platform_id) → city(id, platform_id)` 保证与城市同平台 |

## 2. 表清单

| 表 | 说明 | 关键唯一约束 / 约束 |
|---|---|---|
| `platform` | 平台（多城市 SaaS 运营主体） | `status IN (active,inactive,suspended)` |
| `city` | 城市 | `UNIQUE(platform_id, code)`、`UNIQUE(id, platform_id)`；`timezone` 默认 `Asia/Shanghai`；`business_day_cutoff_hours` 默认 6（CHECK ≤ 23） |
| `user` | 全局统一账号（不含商户归属列） | `status IN (active,frozen)`；`phone` 仅索引不唯一 |
| `user_identity` | 用户身份（T06：`password` 存 bcrypt cost 12 摘要；`phone` 以手机号为 `external_subject`、`app_id=''`；`wechat_miniapp`/`wechat_oa` 存 openid 为 `external_subject`，`union_id` 可空；不同 provider 相同昵称/头像不合并，绑定需用户显式同意） | `UNIQUE(provider, app_id, external_subject)`；`provider IN (wechat_mini,wechat_miniapp,wechat_oa,phone,password,mock)`；登录规范存储 `wechat_miniapp`（`wechat_mini` 仅作登录别名） |
| `auth_session` | 认证会话（仅存哈希；T06：令牌为 256 bit 随机数明文仅下发一次，DB 仅存 `SHA-256 hex(token)`；滑动续期 30 天，每次成功解析刷新 `last_seen_at`/`expires_at`；登出/冻结置 `revoked_at` 即时失效） | `UNIQUE(token_hash)`，`CHAR(64)` SHA-256 十六进制；`client_type IN (customer,merchant,admin)` |
| `role_grant` | 角色授权（保留历史） | `UNIQUE(active_key)` 生成列仅对 `status='active'` 非 NULL；`role IN (platform_admin,city_operator,city_agent,merchant_owner,merchant_staff,customer)`；`scope_type IN (platform,city,merchant)`；CHECK：`platform` 范围 `scope_id=''`，其余非空；`permissions_json` |
| `agent` | 城市代理 | `status IN (active,suspended,terminated)`；首期种子不创建 |
| `agent_city` | 代理-城市授权历时记录 | 同一 `(agent_id, city_id)` 时间不重叠（服务层校验 + 锁）；CHECK `valid_to > valid_from`（或 NULL） |
| `merchant` | 商户 | `UNIQUE(id, city_id)`、`UNIQUE(id, platform_id)`；复合 FK `(city_id, platform_id) → city(id, platform_id)`；`status IN (onboarding,active,suspended,closed)` |
| `merchant_agent_binding` | 商户-代理归属历时记录 | `UNIQUE(active_merchant_id)` 生成列保证同一商户仅一条 `valid_to IS NULL` 的有效绑定；复合 FK `(merchant_id, active_city_id) → merchant(id, city_id)` 保证有效绑定城市与商户当前城市一致 |
| `merchant_customer` | 商户-顾客关系 | `UNIQUE(merchant_id, user_id)`；user 不唯一（多商户）；`follow_status IN (none,followed,unfollowed)` |
| `feature_flag` | 功能开关 | `UNIQUE(scope_type, scope_id, feature_key)`；`config_json`、`config_version`（CHECK ≥ 1）、`enabled`、`killed`；`scope_type IN (platform,city,merchant)`；优先级 kill > 商户 > 城市 > 平台 |
| `feature_flag_history` | 功能开关变更历史 | 与 `feature_flag` 同事务写入；`action IN (update,kill,rollback)`；回滚=写新版本恢复 before |
| `pilot_whitelist` | 试点白名单 | `UNIQUE(scope_type, scope_id)`；`scope_type IN (city,merchant,user)`；`status IN (active,disabled,expired)` |
| `audit_log` | 审计日志（仅追加） | 触发器 `trg_audit_log_no_update` / `trg_audit_log_no_delete` 以 `SIGNAL 45000` 拒绝 UPDATE/DELETE；`actor_type IN (user,agent,system)` |

## 3. 枚举与取值

- `role_grant.role`：`platform_admin`、`city_operator`、`city_agent`、`merchant_owner`、`merchant_staff`、`customer`
- `role_grant.scope_type`：`platform`（`scope_id=''`）、`city`、`merchant`
- `merchant_staff` 可用权限点：`trade.redeem`、`content.publish`、`session.edit`（默认 `trade.redeem`）
- 功能开关 canonical keys（17）：`trade.payment`、`trade.booking`、`content.publish`、`content.creation`、`co_creation.enabled`、`channel.external`、`city_agent.enabled`、`city_official_account.enabled`、`billing.saas_fee`、`agent_revenue.enabled`、`ai.material`、`ai.business`、`ai.city`、`pilot.whitelist_only`、`review.enabled`、`moderation.auto_approve`、`booking.trial_no_payment`
- `audit_log.action` 约定（T05/T06）：访问审计 `http.post|put|patch|delete`；拒绝审计 `authz.denied`、`feature_flag.denied`、`pilot_whitelist.denied`；管理操作 `feature_flag.update|kill|rollback`、`pilot_whitelist.upsert|remove|auto_add`、`user.freeze`、`user.unfreeze`、`role_grant.grant|revoke`；认证操作 `auth.login`、`auth.register`、`auth.identity.bind`、`auth.identity.unbind`（字段与 `after_json` 结构见 `docs/api.md` §3.4；认证/绑定审计不得写入令牌、密码、原始手机号、openid/unionid）

## 4. 商户转移（架构 §4.5）

商户转移城市/代理时：旧绑定写 `valid_to=now`、`status='ended'`；新绑定 `valid_from=now`、`valid_to=NULL`。
历史订单/账单/结算不重算；历史绑定的 `city_id` 保留发生时城市，不随转移改写（由 `active_city_id` 生成列仅约束有效绑定实现）。

## 5. 种子数据（`cmd/seed`）

生产种子（默认）：1 平台（名称取配置项 `PRODUCT_NAME`，当前占位“夜宵共创”）、1 城市（`SEED_CITY_CODE`，默认 `CITY001`）、1 商户（老板为商户管理员用户）、`platform_admin` 与 `merchant_owner` 授权各 1、`user_identity(provider=password)`、首期功能开关（`city_agent.enabled=false`、`channel.external=false`、`city_official_account.enabled=false`、`agent_revenue.enabled=false`、`pilot.whitelist_only=true`、`billing.saas_fee=true`）；不创建任何 agent。

测试种子（`--env=test` / `SEED_MODE=test`）：仅创建 `TEST_CITY`、`TEST_MERCHANT`（`TEST_` 前缀），不写生产种子。

管理员初始密码经 `SEED_PLATFORM_ADMIN_PASSWORD` / `SEED_MERCHANT_ADMIN_PASSWORD` 注入，仅存 bcrypt（cost 12）摘要；留空时拒绝创建身份，不打印明文。T06 登录使用 `user_identity(provider=password, app_id='', external_subject=username)` 校验该摘要；测试夹具（`tests/integration`）按同样口径以 cost 12 种子密码身份。
