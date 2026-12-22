# 数据字典（A 组：组织与身份数据模型）

> 版本：v0.3（T04 / I74-82，2026-12-21；T06 / I74-84 补充登录、会话与绑定口径；T09 / I74-87，2026-12-22；T14 / I74-92，2026-12-22；T10 / I74-88，2026-12-22；T15 / I74-93，2026-12-22；T11 / I74-89，2026-12-22；T20 / I74-98，2026-12-22）
> 依据：系统架构设计 v0.1 §2（数据模型与约束约定）、§2.2 A 组逻辑表、§4.5（商户转移）与 I74-93 计费/代理收益口径、I74-89 内容社交口径、§8.1（工程规范）
> 迁移文件：`services/api/migrations/0002_platform_org_auth.up.sql` / `.down.sql`（其余域见各节）
> 说明：本文件描述已落地的 A 组、B 组（交易场次与订单支付）、D 组（城市运营与代理业务）、账单/代理收益账本、内容/共创/评价/社交逻辑表及 AI 原生经营逻辑表。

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
T14 起 transfer-city 以“审批记录 + 审计 + 快照”实现（无独立实体表）：`audit_log` 的 `merchant.transfer_city` 记录 `before_json`/`after_json`（城市/代理变化）、`after_json.approval`（`approved_by`/`approved_role`/`approved_at`/`reason`/`request_id`）、`after_json.previous_binding`/`new_binding` 绑定快照及 `agent_covered_new_city`/`historical_city_preserved` 标记；`business_session` 的 `city_id` 保留发生时城市（0004 已将其商户复合外键拆分为 `merchant_id` 与 `city_id` 外键）。

## 5. 种子数据（`cmd/seed`）

生产种子（默认）：1 平台（名称取配置项 `PRODUCT_NAME`，当前占位“夜宵共创”）、1 城市（`SEED_CITY_CODE`，默认 `CITY001`）、1 商户（老板为商户管理员用户）、`platform_admin` 与 `merchant_owner` 授权各 1、`user_identity(provider=password)`、首期功能开关（`city_agent.enabled=false`、`channel.external=false`、`city_official_account.enabled=false`、`agent_revenue.enabled=false`、`pilot.whitelist_only=true`、`billing.saas_fee=true`）、1 条 `tariff_version`（`fee_type=saas_day_fee`、`version=1`、`amount_fen=660`、`ratio_bp=0`、`status=active`）、2 条 `pilot_whitelist`（首期城市与首期商户各 1 条 `active/enabled`，不预置 user 级）；不创建任何 agent。首次执行共新建 18 条记录，重复执行按自然键幂等（新建 0 / 已存在 18）。

测试种子（`--env=test` / `SEED_MODE=test`）：仅创建 `TEST_CITY`、`TEST_MERCHANT`（`TEST_` 前缀，共 9 条），不写生产种子，不创建首期开关/费率/白名单。

管理员初始密码经 `SEED_PLATFORM_ADMIN_PASSWORD` / `SEED_MERCHANT_ADMIN_PASSWORD` 注入，仅存 bcrypt（cost 12）摘要；留空时拒绝创建身份，不打印明文。T06 登录使用 `user_identity(provider=password, app_id='', external_subject=username)` 校验该摘要；测试夹具（`tests/integration`）按同样口径以 cost 12 种子密码身份。

## 6. 交易场次与菜单（B 组，T09）

> 迁移文件：`services/api/migrations/0003_trade_sessions.up.sql` / `.down.sql`（独立编号；`booking`/`booking_item`/`payment`/`refund`/`outbox_task`/`event_log` 由 T10/T11 迁移补充）。
> 模块：`services/api/internal/trade`。

| 表 | 说明 | 关键唯一约束 / 约束 |
|---|---|---|
| `dish` | 商户菜品库 | 主键 `id`；FK `merchant_id → merchant(id)`；`price_fen ≥ 0`；`status IN (active,inactive)`；索引 `(merchant_id,status)` |
| `business_session` | 营业场次 | 0003 建立时使用复合 FK `(merchant_id, city_id) → merchant(id, city_id)`；0004 调整为 `merchant_id → merchant(id)` 与 `city_id → city(id)` 两个外键，使商户跨城市迁移后历史场次 `city_id`（发生时城市）保持不变；CHECK `end_at > start_at`；`status IN (draft,published,cancelled,ended)`；`version` 乐观并发版本；`day` 为营业日 `DATE`；`rule_snapshot_json` 固化订金比例/取消截止/退款与爽约文案/规则版本 |
| `session_menu_item` | 场次菜单项（库存唯一事实源） | `UNIQUE(session_id, dish_id)`；FK `session_id → business_session(id)`、`merchant_id → merchant(id)`、`dish_id → dish(id)`；CHECK `capacity ≥ 0`、`sold_qty ≥ 0`、`sold_qty ≤ capacity`、`price_fen ≥ 0`；`is_sold_out` 由手动或 `sold_qty >= capacity` 自动置位；`status IN (active,inactive)`；`name_snapshot`/`description_snapshot` 保存下单前菜品快照 |
| `time_slot` | 营业场次时段 | `UNIQUE(session_id, start_time)`；FK `session_id → business_session(id)`、`merchant_id → merchant(id)`；CHECK `capacity ≥ 0`、`reserved_qty ≥ 0`、`reserved_qty ≤ capacity`、`end_time > start_time`；`reserved_qty` 按订单维度计数（1 单占 1）；`status IN (active,full,closed)` |

补充约定：

- 场次 `rule_snapshot_json` 默认值（首期）：`deposit_ratio_bp=2000`（20%）、`cancel_cutoff_hours=0`、`refund_policy_text`（开席前顾客通过小程序取消并通知到商户全额退订金；商户取消或变更地点全额退订金）、`missed_policy_text`（开席后未到店/爽约不退订金）、`rule_version=v1`。
- 历史快照不可变：地点变更不修改既有 `booking.location_snapshot_json`，仅写 `booking.pending_change_notice_json`（含 `requires_acknowledgement`、`before`/`after`、`session_version`、`reason`、`changed_at`）。
- T09 对 T10/T11 表（`booking`、`booking_item`、`payment`、`refund`、`outbox_task`、`event_log`）采用运行时表存在性守卫 + 原始 SQL，迁移未建表时安全降级（返回空/0/安全跳过）；T10 迁移（0005）落地后按同一列投影启用联动；T09 集成测试使用最小 stub 表模拟 T10/T11 表。

## 7. 城市运营与代理业务（D 组，T14）

> 迁移文件：`services/api/migrations/0004_ops_city_agent.up.sql` / `.down.sql`（独立编号；表字符集 `utf8mb4_0900_ai_ci`、主键 `CHAR(26)` ULID、时间 `DATETIME(3)` UTC）。
> 模块：`services/api/internal/ops`。复用 0002 的 `agent`、`agent_city`、`merchant_agent_binding`（代理主体独立于平台；`role_grant` + `agent_city` 授权城市；同一商户仅一条有效绑定）。

| 表 | 说明 | 关键唯一约束 / 约束 |
|---|---|---|
| `agent_onboarding_lead` | 代理招募线索/入驻进度 | FK `city_id→city(id)`、`platform_id→platform(id)`、`agent_id→agent(id)`（可空）、`owner_user_id→user(id)`（可空）、`converted_merchant_id→merchant(id)`（可空）；`stage IN (lead,contacted,visited,onboarding,contract_signed,active,lost)`；索引 `(city_id,stage)`、`agent_id`、`platform_id` |
| `operating_template` | 运营模板（平台审核发布） | `scope_type IN (platform,city,merchant)`；`category IN (menu_publish,prep,pricing,deposit,co_creation,retention)`；`status IN (draft,pending_review,published,archived)`；`version ≥ 1`；FK `platform_id→platform(id)`、`city_id→city(id)`、`merchant_id→merchant(id)`、`reviewed_by/created_by→user(id)`（可空）；索引 `(scope_type,scope_id,status)`、`(platform_id,category)` |
| `training_task` | 培训任务（分配、反馈与完成） | `owner_type IN (agent,merchant)`；`status IN (pending,in_progress,completed,overdue,cancelled)`；FK `platform_id→platform(id)`、`city_id→city(id)`、`merchant_id→merchant(id)`、`template_id→operating_template(id)`、`assignee_user_id/created_by→user(id)`（可空）；`feedback_json` 保存完成反馈；索引 `(owner_type,owner_id,status)`、`(city_id,due_at)`、`merchant_id`、`assignee_user_id` |
| `inspection_record` | 巡检记录 | `result IN (pass,rectify,fail)`；`status IN (submitted,rectifying,closed)`；`checklist_json` 保存检查项/得分/发现项（兼容 OpenAPI `score`/`findings`/`note`）；`attachments_json` 保存媒体 URL/附件；FK `city_id→city(id)`、`merchant_id→merchant(id)`、`agent_id→agent(id)`（可空）、`inspector_user_id→user(id)`（可空）；索引 `(merchant_id,inspected_at)`、`(city_id,inspected_at)`、`agent_id` |
| `service_ticket` | 服务工单 | `UNIQUE(ticket_no)`（全局唯一 `uk_service_ticket_ticket_no`）；`type IN (complaint,support,exception_order,inspection_followup)`；`priority IN (low,normal,high,urgent)`；`status IN (open,assigned,in_progress,resolved,closed)`；FK `platform_id→platform(id)`、`city_id→city(id)`、`merchant_id→merchant(id)`、`agent_id→agent(id)`（可空）、`assignee_user_id/created_by→user(id)`（可空）；`related_booking_id` 不建 FK（`booking` 由后续迁移建立）；索引 `(merchant_id,status)`、`(city_id,status)`、`agent_id` |

补充约定：

- 代理数据隔离：城市代理仅可访问本人代理主体（`agent.user_id` 关联且 `active`）与 `agent_city` 有效授权城市的数据；线索按 `agent_id`；商户按有效 `merchant_agent_binding`（无有效绑定时按同城未绑定或商户 `agent_id`）；巡检/工单按归属代理、提交人/处理人或可见商户；越权资源统一 404。
- 状态机：线索 `lead→contacted→visited→onboarding→contract_signed→active`（非终态可 `lost`；`onboarding`/`contract_signed`/`active` 可转化）；模板 `draft|pending_review→published`、`draft|pending_review|published→archived`；培训任务 `pending→in_progress|completed|cancelled`、`in_progress|overdue→completed|cancelled`；工单 `open→assigned|in_progress|closed`、`assigned→in_progress|closed`、`in_progress→resolved|closed`、`resolved→closed`。
- 线索转化：同一事务创建 `merchant`（`status=active`、`onboarded_at=now`）、写入 `merchant_agent_binding`（如线索归属有效代理且代理覆盖线索城市）、按需创建 `user` + `user_identity(provider=phone)` + `role_grant(role=merchant_owner, scope_type=merchant)`，并更新线索 `stage=active` 与 `converted_merchant_id`。
- 审计动作：`lead.create|update|stage|convert`、`operating_template.create|publish|archive`、`training_task.create|update`、`inspection_record.create`、`service_ticket.create|update`、`merchant.transfer_city`（含 `approval`/`previous_binding`/`new_binding` 快照）；转化闭环同时写 `merchant.create`、`merchant.bind_agent`、`role_grant.grant`、`user.create`。
- 迁移回滚说明：`0004` down 会先恢复 `business_session` 的商户复合外键 `(merchant_id, city_id) → merchant(id, city_id)` 再删除 D 组 5 张表；若库中已存在跨城市迁移后 `business_session.city_id ≠ merchant.city_id` 的历史数据（按设计保留历史归属），回滚会因复合外键校验失败，需先完成数据对账/归档后再回滚；CI 与干净库 up→down→up 可重复执行（由 `tests/integration/migrations_test.go` 验证）。

## 8. 预订、支付、退款、核销与 Worker（T10）

> 迁移文件：`services/api/migrations/0005_bookings_payments_worker.up.sql` / `.down.sql`（独立编号，不修改 0001–0004；`0004` 归 T14 城市运营与代理业务；`event_log` 仍归 T11）。
> 模块：`services/api/internal/payment`、`services/api/internal/worker`。

| 表 | 说明 | 关键唯一约束 / 约束 |
|---|---|---|
| `booking` | 预订订单 | `UNIQUE(booking_no)`、`UNIQUE(merchant_id, idempotency_key)`；FK `merchant_id/user_id/session_id/slot_id`；`status IN (pending_payment,paid,confirmed,redeemed,cancelled,expired,refund_pending,refunded,closed_no_show)`；`party_size ≥ 1`；`deposit_fen/total_amount_fen/refunded_amount_fen ≥ 0`；快照字段 `rule_snapshot_json`、`location_snapshot_json`、`session_start_at_snapshot`、`pending_change_notice_json`；`expires_at` 支付截止；`refund_from_status` 记录进入 `refund_pending` 前状态；`inventory_released_at` 保证库存/时段释放幂等；索引 `(user_id,status)`、`(merchant_id,session_id)`、`(session_id,status)`、`(status,expires_at)` |
| `booking_item` | 订单明细 | FK `booking_id → booking`、`session_menu_item_id → session_menu_item`；`qty ≥ 1`；`unit_price_fen`/`price_fen`/`amount_fen ≥ 0`；`dish_name_snapshot` 固化下单菜名；`price_fen` 与 `unit_price_fen` 同值（兼容 T10 口径） |
| `redemption` | 订单核销（单次） | `UNIQUE(booking_id)`；FK `booking_id`、`merchant_id`；`method IN (merchant_scan,staff_confirm)`；`code_hash` 存 SHA-256 十六进制，`code` 可选短码（≤32）；`redeemed_by`、`redeemed_at` |
| `payment` | 支付单 | `UNIQUE(provider, external_ref)`；`UNIQUE(pending_key)`（同一 booking 仅一个 pending 支付单，pending 时为 `booking_id`，终态置 NULL）；`provider IN (mock,wechat)`；`status IN (pending,paid,failed,expired,refunded,partially_refunded)`；`amount_fen ≥ 0`；`params_json` 保存渠道下单参数 |
| `refund` | 退款单 | `UNIQUE(refund_no)`、`UNIQUE(merchant_id, idempotency_key)`、`UNIQUE(provider, external_ref)`；FK `payment_id`、`booking_id`；`status IN (pending,processing,success,failed,cancelled)`（API 将 `success` 映射为 `succeeded`）；`amount_fen > 0`；`requested_by`/`approved_by` 记录发起/审批（系统为 `system`）；`completed_at` |
| `reconcile_case` | 对账异常工单 | `UNIQUE(type, provider, external_ref)`；`type` 覆盖 `late_callback`/`amount_mismatch`/`orphan_callback`/`refund_failed`；`status IN (open,resolved,ignored)`；`expected_amount_fen`/`actual_amount_fen`、`resolution`（≤512）、`resolved_by`/`resolved_at`、`payload_json` |
| `idempotency_record` | 幂等记录（持久化，供下单业务幂等） | `UNIQUE(scope, idempotency_key)`；`request_hash`、`response_status`、`response_body_json`、`expires_at` |
| `outbox_task` | Outbox 异步任务 | `UNIQUE(idempotency_key)`；`status IN (pending,running,succeeded,dead)`；`attempts ≥ 0`、`max_attempts ≥ 1`；`next_run_at`、`locked_by`、`locked_at`、`last_error`；索引 `(status,next_run_at)` |

补充约定：

- 业务幂等：下单以 `(merchant_id, idempotency_key)` + `request_hash` 判重；退款以 `(merchant_id, idempotency_key)` 判重；渠道回调以 `(provider, external_ref)` 判重；核销以 `redemption.booking_id` 唯一约束 + booking 行锁保证单次成功。
- 支付/退款金额约束：累计成功/进行中退款金额不得超过支付单 `amount_fen`；部分退款期间订单保持/恢复 `refund_pending` 或原状态（`refund_from_status`）。
- outbox 重试：`next_run_at` 指数退避（2s 起翻倍，上限 5 分钟），达到 `max_attempts` 置 `dead`；`locked_by`/`locked_at` 用于 `FOR UPDATE SKIP LOCKED` 多 Worker 领取与超时重排。
- 迁移可逆：`0005*.down.sql` 在关闭外键检查后按依赖逆序删除上述 8 张表。

## 9. 营业日计费、账单与代理收益账本（T15）

> 迁移文件：`services/api/migrations/0006_billing_agent_revenue.up.sql` / `.down.sql`（独立编号，不修改 0001–0005；表字符集 `utf8mb4_0900_ai_ci`、主键 `CHAR(26)` ULID、时间 `DATETIME(3)` UTC）。
> 模块：`services/api/internal/billing`。计费口径：首期 SaaS 日费 660 分/有效营业日（`fee_type=saas_day_fee`）。

| 表 | 说明 | 关键唯一约束 / 约束 |
|---|---|---|
| `tariff_version` | 计费费率版本 | `UNIQUE(platform_id, fee_type, version)`；FK `platform_id→platform(id)`；CHECK `fee_type IN (saas_day_fee)`、`version ≥ 1`、`amount_fen ≥ 0`、`ratio_bp ∈ [0,10000]`、`status IN (draft,active,retired)`；`effective_from` 必填、`effective_to` 可空；同平台同费种仅一个 active（新建 active 自动退役旧 active） |
| `service_day_bill` | 商户营业日账单 | `UNIQUE(bill_no)`、`UNIQUE(merchant_id, business_day, fee_type)`；FK `merchant_id→merchant(id)`、`city_id→city(id)`；CHECK `fee_type IN (saas_day_fee)`、`status IN (pending,confirmed,waived,invoiced,paid,cancelled)`、`amount_fen ≥ 0`、`payable_fen ≥ 0`；`business_day` 取 `business_session.day`，`city_id`/`tariff_version` 为账单发生时快照；`amount_fen` 来自费率版本，`payable_fen = amount_fen + adjustment_fen`；索引 `(city_id,business_day)`、`status`、`(merchant_id,status)` |
| `billing_adjustment` | 账单调整单（退款调整/豁免/人工调整） | `UNIQUE(bill_id, type, source_type, source_id)`；FK `bill_id→service_day_bill(id)`、`approved_by→user(id)`（可空）；CHECK `type IN (refund_adjust,waive,manual)`、`status IN (pending,approved,rejected)`；`amount_fen` 可为负；`source_type IN (refund,bill,manual)`、`source_id` 为退款/账单/调整自身 ID；`reason` ≤ 500 字符；索引 `(bill_id,status)`、`status` |
| `agent_revenue_ledger` | 代理收益账本 | `UNIQUE(agent_id, type, source_id)`；FK `agent_id→agent(id)`、`city_id→city(id)`、`merchant_id→merchant(id)`、`bill_id→service_day_bill(id)`（可空）；CHECK `type IN (accrual,adjustment,settlement)`、`status IN (pending,confirmed,settled,reversed)`；`rule_snapshot_json` 固化计算规则（费率版本、`ratio_bp`、基数、舍入方式、来源/账单/营业日快照）；`base_amount_fen` 为净实收基数，`amount_fen` 可为负；`source_type IN (service_day_bill,billing_adjustment,settlement_request)`；`note` ≤ 500 字符；索引 `(agent_id,status)`、`(city_id,business_day)`、`bill_id` |

补充约定：

- 有效营业日：当日存在 `published` 场次且该场次下有 `paid`/`confirmed`/`redeemed` 订单；Worker 按城市时区在每日 00:10 后结算前一日；唯一约束保证同商户同营业日同费种仅一张账单，多场次合并。
- 退款调整：退款成功后若该营业日不再有效，为已存在账单创建 `pending` 的 `refund_adjust`（金额为 `-bill.amount_fen`，来源 `refund` + 退款 ID），审批通过后才计入账单 `adjustment_fen`；重复退款/重放由唯一键幂等。
- 代理收益：`accrual` 在账单 `paid` 后按 `floor(payable_fen × ratio_bp / 10000)` 计提（要求 `agent_revenue.enabled=true` 且商户归属有效代理并覆盖账单城市）；`adjustment` 随已付账单人工调整按原快照比例同步生成；`settlement` 由代理登记、平台确认并结算。状态机 `pending→confirmed→settled`、`pending|confirmed→reversed`。
- 状态映射（API）：账单 DB `invoiced`→`confirmed`、`cancelled`→`waived`；账本 DB `reversed`→`void`；账本 `type`→API `source_type`：`accrual→saas_fee_share`、`adjustment→manual_adjustment`、`settlement→settlement`。
- 历史快照不可变：历史账单保留发生时 `city_id` 与 `tariff_version`，不因商户城市迁移或费率调整重算；账本 `rule_snapshot_json` 不可变。
- 迁移可逆：`0006*.down.sql` 在关闭外键检查后按依赖逆序删除 4 张表；干净库及 CI up→down→up 可重复执行（由 `tests/integration/migrations_test.go` 验证）。

## 10. 内容、共创、评价与社交（C 组，T11）

> 迁移文件：`services/api/migrations/0007_social.up.sql` / `.down.sql`（独立递增编号，不修改 0001–0006；down 在关闭外键检查后按依赖逆序删除 10 张表）。
> 模块：`services/api/internal/social`；对象存储与分享令牌：`services/api/internal/platform/storage`。

| 表 | 说明 | 关键唯一约束 / 约束 |
|---|---|---|
| `media_asset` | 媒体资产（预签名直传 + complete 校验） | `UNIQUE(storage_key)`；FK `owner_user_id/user`、`merchant_id`、`city_id`、`session_id`；`kind IN (image,video)`；`status IN (uploading,ready,rejected,deleted)`；`moderation_status IN (pending,approved,rejected)`；`size_bytes ≥ 0`；`sha256` 为 complete 后写入的 64 位哈希；`storage_key` 不含用户隐私；索引 `(merchant_id,created_at)`、`(owner_user_id,created_at)` |
| `content_post` | 商户内容/动态 | FK `merchant_id`、`city_id`、`session_id`、`author_id`；`type IN (announcement,dish_story,event,note,video)`；`review_status IN (draft,pending,approved,rejected,hidden)`；`context IN (merchant_feed,city_pool)`；`like_count ≥ 0`；`media_ids_json`/`tags_json` 为 JSON 数组；软删除 `deleted_at`；索引 `(merchant_id,review_status,published_at)`、`(city_id,published_at)`、`(author_id,created_at)` |
| `moderation_case` | 审核/举报/申诉工单（全程留痕） | FK `merchant_id`、`city_id`、`reporter_id`、`handled_by`、`appeal_of → moderation_case(id)`、`appellant_id`；`target_type IN (content_post,review,comment,idea,media,distribution_task,user_report,merchant)`；`source IN (user_report,auto,moderation)`；`status IN (open,upheld,rejected,appealed,resolved)`；`resolution IS NULL OR IN (uphold,reject,hide,restore)`；`report_reason` ≤512、`evidence_urls_json`、`handling_note` ≤1000；申诉单通过 `appeal_of` 关联原工单并记录 `appellant_id`；索引 `(target_type,target_id)`、`(status,created_at)`、`(merchant_id,created_at)`、`(appeal_of)` |
| `co_creation_idea` | 顾客共创提议（生命周期与命名同意留痕） | FK `merchant_id`、`city_id`、`user_id`、`dish_id → dish`、`replied_by`；`status IN (submitted,under_review,accepted,rejected,trial,launched,archived)`；`vote_count ≥ 0`；`accepted_at`、`trial_note`、`naming_proposal`、`naming_consent_record_json`（`user_id/consent_at/consent_text_version/naming/consent_record/recorded_by/idea_id`）、`progress_updates_json`（按时间追加，最多保留 50 条）；索引 `(merchant_id,status,created_at)`、`(user_id,created_at)`、`(city_id,created_at)` |
| `idea_vote` | 共创提议投票 | `UNIQUE(idea_id,user_id)`（`uk_idea_vote_idea_user`）；FK `idea_id`、`user_id`；索引 `(user_id)` |
| `idea_comment` | 共创提议评论/回复 | FK `idea_id`、`user_id`、`parent_id → idea_comment(id)`；`content` ≤1000；索引 `(idea_id,created_at)`、`(user_id)`、`(parent_id)` |
| `review` | 商户评价（仅本人已核销订单可评价） | `UNIQUE(booking_id)`（`uk_review_booking`）；FK `booking_id`、`merchant_id`、`user_id`、`replied_by`；`rating` CHECK 1–5；`status IN (published,pending,hidden)`；`body` ≤2000、`media_ids_json`（图片 URL 列表）；低分不因低分隐藏，初始一律 `published`；商户回复 `reply_body`/`replied_by`/`replied_at`；索引 `(merchant_id,status,created_at)`、`(user_id,created_at)` |
| `reaction` | 内容/评价/提议/菜品反应（点赞/有用） | `UNIQUE(target_type,target_id,user_id,type)`（`uk_reaction_target_user_type`）；FK `merchant_id`、`user_id`；`target_type IN (content_post,review,idea,dish)`；`type IN (like,useful,helpful)`；索引 `(target_type,target_id)`、`(user_id,created_at)`、`(merchant_id)` |
| `share_event` | 分享归因事件（`dedup_key` 幂等） | `UNIQUE(dedup_key)`（`uk_share_event_dedup_key`）；`user_ref` 为 64 位哈希，不存原始 openid/手机号；`event_type IN (share_card_view,landing,click,share_created,convert)`；`share_token`、`target_type`/`target_id`、`occurred_at`；索引 `(merchant_id,occurred_at)`、`(city_id,occurred_at)`、`(session_id,occurred_at)` |
| `event_log` | 业务事件日志（`dedup_key` 幂等，脱敏属性） | `UNIQUE(dedup_key)`（`uk_event_log_dedup_key`，允许多个 NULL）；`event_type` 不设封闭 CHECK 以兼容交易/分享/评价/共创/分发等事件；`properties_json` 脱敏；`user_ref` 哈希；索引 `(merchant_id,event_type,occurred_at)`、`(city_id,event_type,occurred_at)`、`(session_id,occurred_at)` |

补充约定：

- 归属推导：`city_id`/`platform_id` 由 `merchant` 记录推导（共创提议、内容、媒体、审核工单、分享事件），不采用客户端传入的归属字段；共创 `POST /v1/ideas` 校验 `merchant_id` 存在，伪造/不存在返回 404。
- 审核处置口径：`moderation_case` 保留 DB 状态 `open/upheld/rejected/appealed/resolved`，DTO 映射 `open→open`、`appealed→appealed`、其余→`resolved`；`target_type` 在 DTO 层将 `content_post→content`、`user_report→user`。
- 命名同意：共创上线（`launched`）要求 `dish_id` 非空且归属本商户、`consent_record` 非空，否则 422 `RULE_VIOLATION`；同意记录写入 `naming_consent_record_json` 并追加进展日志。
- 事件去重：`share_event` 与 `event_log` 的 `dedup_key` 使用 `UNIQUE + INSERT IGNORE`，重放返回既有记录；`idea_submitted`/`idea_launched`/`review_created` 事件分别以 `idea_submitted:<id>`、`idea_launched:<id>`、`review_created:<id>` 作为幂等键。
- 迁移可逆：`0007_social.down.sql` 在 `FOREIGN_KEY_CHECKS=0` 下按 `event_log`、`share_event`、`reaction`、`review`、`idea_comment`、`idea_vote`、`co_creation_idea`、`moderation_case`、`content_post`、`media_asset` 逆序删除。

## 11. AI 原生经营、助手与知识（F 组，T20）

> 迁移文件：`services/api/migrations/0008_ai.up.sql` / `.down.sql`（独立递增编号，不修改 0001–0007；表字符集 `utf8mb4_0900_ai_ci`、主键 `CHAR(26)` ULID、时间 `DATETIME(3)` UTC）。
> 模块：`services/api/internal/ai`。AI 建议只写入本域 3 张表，不直接修改库存、价格、开关、内容等业务表，人工审批通过后才允许下游引用。

| 表 | 说明 | 关键唯一约束 / 约束 |
|---|---|---|
| `generation_job` | AI 异步生成任务 | `UNIQUE(idempotency_key)`（`uk_generation_job_idempotency_key`，`VARCHAR(191)`，用户原始键经 `u:<user_id>:k:<raw>` 规范化，超长退化为 SHA-256 `h:`）；`scope_type IN (merchant,city,platform)`、`assistant_type IN (material,business,city,knowledge)`、`status IN (queued,running,succeeded,failed,degraded)`；CHECK `tokens_in/tokens_out/cost_fen/retry_count ≥ 0`；`advice_id` 关联生成的建议、`requested_by` 记录发起用户；`task_type` 存规范全名（如 `business.prep_forecast`）；`input_hash` 为规范化输入 SHA-256（幂等重放校验同键同体）；`constraints_json` 仅存用户约束；`provider/model_ref/prompt_version/error_message` 留痕提供方、模型与降级原因；索引 `(scope_type,scope_id,created_at)`、`status`、`advice_id` |
| `ai_advice` | AI 生成建议与人工审批/反馈留痕 | FK `generation_job_id → generation_job(id)`（`ON DELETE RESTRICT`）；`status IN (generated,approved,rejected,expired,failed)`；`scope_type`/`assistant_type` 同 CHECK；`output_json` 必含 `evidence{window_start,window_end,sample_size}` 与 `uncertainty_note`，降级时含 `degraded=true`、`notice="AI 模型未配置，以下为模板化结果"` 与 `degraded_reason`；`evidence_window_json` 冗余证据窗口；`approved_by/approved_at`、`reject_reason`（≤512）、`feedback_json`（`{adopted,effect_note,rating,submitted_by,submitted_at}`）；索引 `(scope_type,scope_id,created_at)`、`(assistant_type,status)`、`generation_job_id` |
| `knowledge_entry` | 知识条目（跨商户聚合脱敏） | `status IN (draft,pending_review,published,archived)`；CHECK `version ≥ 1`；`platform_id`、`source_advice_id` 可空；`category` ≤64、`title` ≤200、`content_md` 为 Markdown；`tags_json`/`evidence_json` 为 JSON；`reviewed_by/reviewed_at`、`published_at`、`created_by` 留痕；索引 `(status,category,created_at)`、`platform_id` |

补充约定：

- 证据与不确定性：所有任务输出（含降级模板、mock、真实模型输出）必须通过安全校验，`evidence` 含非空 `window_start`/`window_end` 与非负整数 `sample_size`，`uncertainty_note` 非空，且包含各任务必需字段；样本量为 0 或低于阈值时在 `uncertainty_note` 追加提示。
- 合规红线：输出不得编造产地、医疗/保健功效、价格承诺、顾客好评/证言等违禁表述（服务层按禁用词表扫描），不得伪造真实商户/菜品/订单数据。
- 脱敏聚合：知识摘要（`knowledge.summarize`）基于城市/平台范围聚合统计，仅使用订单状态 `paid/confirmed/redeemed/closed_no_show` 的窗口数据；当有效样本商户数 `N < 5` 时抑制明细（不输出 top 品类、不输出任何单个商户/菜品标识），模板文案明确说明 N<5 保护。
- 降级语义：`AI_PROVIDER` 为空、配置不完整（如 `openai_compatible` 缺 `AI_API_BASE`）、不支持的 provider 或调用失败/输出非法时，Worker 将任务标记 `degraded`，建议以模板化输出写入并携带 `degraded=true`、`notice="AI 模型未配置，以下为模板化结果"`；核心交易链路不依赖 AI 可用性。
- 状态机：`generation_job` 为 `queued → running → succeeded|failed|degraded`；`ai_advice` 审批为 `generated → approved|rejected`（仅 `generated` 可审批，非法流转 409 `INVALID_STATE_TRANSITION`），反馈不改变建议状态；`knowledge_entry` 为 `draft|pending_review → pending_review`、`draft|pending_review → draft|archived`、`pending_review → published`、`draft|pending_review|published → archived`。
- 审计：`ai_advice.create`、`ai_advice.generated`（Worker 系统审计，actor `ai-worker`）、`ai_advice.approve`、`ai_advice.reject`、`ai_advice.feedback`、`ai_knowledge.create`、`ai_knowledge.review`、`ai_knowledge.publish`、`ai_knowledge.archive`，审批/拒绝/反馈均记录变更前后快照。
- 迁移可逆：`0008_ai.down.sql` 在关闭外键检查后按 `knowledge_entry`、`ai_advice`、`generation_job` 逆序删除；干净库及 CI up→down→up 可重复执行（由 `tests/integration/migrations_test.go` 与 `t20_ai_test.go` 验证）。

---

## 12. 渠道矩阵、内容授权与分发任务（C 组，T18）

> 迁移文件：`services/api/migrations/0009_channel.up.sql` / `.down.sql`（独立递增编号，不修改 0001–0008；表字符集 `utf8mb4_0900_ai_ci`、主键 `CHAR(26)` ULID、时间 `DATETIME(3)` UTC；down 在 `FOREIGN_KEY_CHECKS=0` 下按 `distribution_task`→`content_license`→`channel_account`→`channel` 逆序删除）。
> 模块：`services/api/internal/channel`，适配器实现位于 `internal/channel/adapters/{mock,wechat,douyin,kuaishou,meituan}`。

| 表 | 说明 | 关键唯一约束 / 约束 |
|---|---|---|
| `channel` | 渠道能力矩阵数据源（内置 mock/wechat/douyin/kuaishou/meituan 5 行） | `UNIQUE(provider)`（`uk_channel_provider`）；`capabilities_json` 含 `{login,share,payment,refund,publish,analytics}` 每项 `{status,notes}`，`status ∈ unsupported,unauthorized,sandbox,production`；`is_external` 标记外部渠道（受 `channel.external` 开关约束）；`status ∈ (active,inactive)` |
| `channel_account` | 渠道账号矩阵（平台/城市/商户自有账号） | `UNIQUE(channel_id, owner_type, owner_id, external_id)`（`uk_channel_account_channel_owner_external`）；FK `channel_id→channel(id)`、`created_by→user(id)`；`owner_type ∈ (platform,city,merchant)`；`auth_status ∈ (unauthorized,pending,authorized,expired,revoked)`；`status ∈ (pending_auth,active,revoked,expired)`；凭据仅存 `credential_ref`（引用，不落明文）与 `credential_meta_json`（refs/scopes/expires_at/owner_api_type，不含明文）；索引 `(owner_type,owner_id)`、`channel_id` |
| `content_license` | 内容授权（内容池/渠道分发） | FK `content_id→content_post(id)`、`created_by→user(id)`；`licensor_type ∈ (user,merchant)`；`licensee_type ∈ (platform,city_operator,city_agent,merchant)`，`licensee_id` 为被授权主体 ID（城市类为城市 ID）；`allowed_scope_json` 形如 `{scopes:[city_pool|channel_distribution|internal],channels:[],expires_at}`；`status ∈ (active,expired,revoked)`；`expires_at` 可空；索引 `content_id`、`(licensee_type,licensee_id)` |
| `distribution_task` | 内容分发任务（审核、自动/人工发布、撤回、失败重试与归因） | `UNIQUE(idempotency_key)`（`uk_distribution_task_idempotency_key`，允许多个 NULL）；FK `content_id→content_post(id)`、`license_id→content_license(id)`、`account_id→channel_account(id)`、`channel_id→channel(id)`、`city_id→city(id)`、`merchant_id→merchant(id)`、`approved_by/submitted_by/created_by→user(id)`；`owner_type ∈ (platform,city,merchant)`；`status ∈ (draft,pending_review,approved,rejected,ready,published,failed,withdrawn)`；`approval_status ∈ (pending,approved,rejected)`；`retry_count ≥ 0`；`publish_ref`/`publish_url`/`result_json`/`attribution_json`/`scheduled_at`/`published_at`/`error_message` 记录发布与归因快照；索引 `(status,scheduled_at)`、`(owner_type,owner_id,created_at)`、`content_id`、`account_id` |

补充约定：

- 账号归属 API 映射：DB `owner_type=city` 在 DTO 层按 `credential_meta_json.owner_api_type` 映射为 `city_operator`（默认）或 `city_agent`；`platform`/`merchant` 原样映射。凭据引用 `credential_ref` 不进入任何 API 响应或审计 `after_json`。
- 内容授权与级联：`content_license` 过期按当前时间惰性判定为 `expired`；撤回授权将未 `published`/`withdrawn` 的关联任务置为 `withdrawn`（`result_json` 记录 `license_revoked`/`withdrawn_reason`/`previous_status`），`published` 任务保持状态并写 `license_revoked` 提示；创建分发任务时若缺少匹配授权则创建隐式 `channel_distribution` 授权并审计 `content_license.create_implicit`。
- 分发任务状态机：`draft → pending_review → approved | rejected`；`approved → ready → published | failed`；未发布态与 `published` 可 `withdrawn`；`failed` 经重新提交/审批可重试。`approve` 在同一事务内由 `pending_review` 推进到 `ready`。自动发布写入 `outbox_task(task_type=distribution_publish)`，幂等键 `distribution_publish:<taskID>:r<retryCount>`；人工发布回填 `publish_ref`/`publish_url`/`published_at`。mock 发布失败标记 `[mock:fail]`（标题或正文包含）；瞬态失败最多重试 5 次（退避 `min(2s<<(attempt-1),5m)`），耗尽置 `failed`；永久适配器错误（`CHANNEL_UNAUTHORIZED`/`CHANNEL_UNSUPPORTED`）立即失败。
- 归因：`distribution_task.attribution_json` 固化 `task_id`/`channel`/`utm_source`/`utm_medium`/`utm_campaign`/`utm_content`/`share_token`/`landing_url`/`sharer_ref`；归因查询按 token 聚合 `share_event`，`views=share_card_view+landing`、`clicks=click`、`bookings=convert`、`gmv_fen=0`；无事件返回 `available=false` 与温馨提示，不编造数据。
- 能力矩阵：mock 6 项均为 `sandbox`；wechat `login/payment/refund=unauthorized`、`share=sandbox`、`publish/analytics=unsupported`；douyin/kuaishou 为 `unauthorized`/`unsupported` 占位；meituan 全部 `unsupported`（仅登记，不抓取）。能力状态 `sandbox`/`production` 视为可用；`channel.external=false` 默认拦截渠道账号创建与外部渠道任务创建/审批。
- 迁移可逆：`0009_channel.down.sql` 删除 `distribution_task`、`content_license`、`channel_account`、`channel`；`tests/integration/migrations_test.go` 验证 up→down→up、version=9、4 张表与关键唯一索引。
