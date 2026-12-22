-- 0002_platform_org_auth：§2.2 A 组组织与身份数据模型（T04）。
-- 约定：ULID CHAR(26) 主键；DATETIME(3) 存 UTC；枚举 VARCHAR(32)+CHECK；FK ON DELETE RESTRICT；
-- role_grant.active_key 与 merchant_agent_binding.active_merchant_id 由生成列实现“仅生效行唯一”。
-- 禁止修改已合并迁移；后续域迁移从 0003 起顺延编号。

CREATE TABLE `platform` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `name` VARCHAR(128) NOT NULL COMMENT '平台名称（配置项，首期占位“夜宵共创”）',
  `status` VARCHAR(32) NOT NULL DEFAULT 'active' COMMENT '状态：active/inactive/suspended',
  `settings_json` JSON NULL COMMENT '平台扩展配置（JSON）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  KEY `idx_platform_status` (`status`),
  CONSTRAINT `chk_platform_status` CHECK (`status` IN ('active','inactive','suspended'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='平台（多城市 SaaS 运营主体）';

CREATE TABLE `city` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `platform_id` CHAR(26) NOT NULL COMMENT '所属平台 ID',
  `code` VARCHAR(32) NOT NULL COMMENT '城市编码（业务自然键，如 CITY001 / TEST_CITY）',
  `name` VARCHAR(128) NOT NULL COMMENT '城市名称',
  `timezone` VARCHAR(64) NOT NULL DEFAULT 'Asia/Shanghai' COMMENT 'IANA 时区（营业日计算依据）',
  `status` VARCHAR(32) NOT NULL DEFAULT 'active' COMMENT '状态：active/inactive',
  `business_day_cutoff_hours` TINYINT UNSIGNED NOT NULL DEFAULT 6 COMMENT '营业日切换小时（0-23，默认 6 表示 06:00 切日）',
  `config_json` JSON NULL COMMENT '城市扩展配置（JSON）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_city_platform_code` (`platform_id`, `code`),
  UNIQUE KEY `uk_city_id_platform` (`id`, `platform_id`),
  KEY `idx_city_status` (`status`),
  CONSTRAINT `fk_city_platform` FOREIGN KEY (`platform_id`) REFERENCES `platform` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `chk_city_status` CHECK (`status` IN ('active','inactive')),
  CONSTRAINT `chk_city_cutoff_hours` CHECK (`business_day_cutoff_hours` <= 23)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='城市（平台下多城市，城市编码平台内唯一）';

CREATE TABLE `user` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `status` VARCHAR(32) NOT NULL DEFAULT 'active' COMMENT '状态：active/frozen',
  `display_name` VARCHAR(128) NULL COMMENT '展示名称',
  `nickname` VARCHAR(128) NULL COMMENT '昵称',
  `phone` VARCHAR(32) NULL COMMENT '手机号（明文仅用于认证与脱敏输出，不对外返回明文）',
  `avatar_url` VARCHAR(512) NULL COMMENT '头像 URL',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  KEY `idx_user_status` (`status`),
  KEY `idx_user_phone` (`phone`),
  CONSTRAINT `chk_user_status` CHECK (`status` IN ('active','frozen'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='用户（全局统一账号，不含任何商户归属列）';

CREATE TABLE `agent` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `platform_id` CHAR(26) NOT NULL COMMENT '所属平台 ID',
  `user_id` CHAR(26) NULL COMMENT '关联登录用户 ID（可空）',
  `name` VARCHAR(128) NOT NULL COMMENT '代理名称',
  `status` VARCHAR(32) NOT NULL DEFAULT 'active' COMMENT '状态：active/suspended/terminated',
  `contact_name` VARCHAR(64) NULL COMMENT '联系人',
  `contact_phone` VARCHAR(32) NULL COMMENT '联系电话',
  `contact_json` JSON NULL COMMENT '联系人扩展信息（JSON）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  KEY `idx_agent_platform` (`platform_id`),
  KEY `idx_agent_user` (`user_id`),
  CONSTRAINT `fk_agent_platform` FOREIGN KEY (`platform_id`) REFERENCES `platform` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `fk_agent_user` FOREIGN KEY (`user_id`) REFERENCES `user` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `chk_agent_status` CHECK (`status` IN ('active','suspended','terminated'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='城市代理（运营主体，与平台分离；首期种子不创建任何代理）';

CREATE TABLE `merchant` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID，创建后不可变，商户主页 URL 使用）',
  `platform_id` CHAR(26) NOT NULL COMMENT '所属平台 ID',
  `city_id` CHAR(26) NOT NULL COMMENT '所属城市 ID',
  `owner_user_id` CHAR(26) NULL COMMENT '老板/商户管理员用户 ID',
  `name` VARCHAR(128) NOT NULL COMMENT '商户名称',
  `category` VARCHAR(64) NULL COMMENT '品类',
  `description` VARCHAR(512) NULL COMMENT '简介',
  `address` VARCHAR(255) NULL COMMENT '地址',
  `lat` DECIMAL(10,7) NULL COMMENT '纬度',
  `lng` DECIMAL(10,7) NULL COMMENT '经度',
  `phone` VARCHAR(32) NULL COMMENT '联系电话',
  `agent_id` CHAR(26) NULL COMMENT '绑定代理 ID（冗余展示字段，权威归属见 merchant_agent_binding）',
  `cover_media_id` CHAR(26) NULL COMMENT '封面媒体 ID（media_asset 由后续迁移创建，不建 FK）',
  `contact_json` JSON NULL COMMENT '联系方式扩展（JSON）',
  `onboarded_at` DATETIME(3) NULL COMMENT '入驻完成时间（UTC）',
  `status` VARCHAR(32) NOT NULL DEFAULT 'onboarding' COMMENT '状态：onboarding/active/suspended/closed',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_merchant_id_city` (`id`, `city_id`),
  UNIQUE KEY `uk_merchant_id_platform` (`id`, `platform_id`),
  KEY `idx_merchant_city_status` (`city_id`, `status`),
  KEY `idx_merchant_city_platform` (`city_id`, `platform_id`),
  KEY `idx_merchant_platform` (`platform_id`),
  KEY `idx_merchant_owner` (`owner_user_id`),
  KEY `idx_merchant_agent` (`agent_id`),
  CONSTRAINT `fk_merchant_city_platform` FOREIGN KEY (`city_id`, `platform_id`) REFERENCES `city` (`id`, `platform_id`) ON DELETE RESTRICT,
  CONSTRAINT `fk_merchant_owner` FOREIGN KEY (`owner_user_id`) REFERENCES `user` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `fk_merchant_agent` FOREIGN KEY (`agent_id`) REFERENCES `agent` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `chk_merchant_status` CHECK (`status` IN ('onboarding','active','suspended','closed'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='商户（归属城市与平台；复合外键保证 merchant.platform_id 与 city.platform_id 一致）';

CREATE TABLE `user_identity` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `user_id` CHAR(26) NOT NULL COMMENT '所属用户 ID',
  `provider` VARCHAR(32) NOT NULL COMMENT '身份提供方：wechat_mini/wechat_miniapp/wechat_oa/phone/password/mock',
  `app_id` VARCHAR(64) NOT NULL DEFAULT '' COMMENT '小程序/公众号 app_id；非微信 provider 用空串参与唯一键',
  `external_subject` VARCHAR(191) NOT NULL COMMENT '提供方内唯一标识（openid/手机号/账号等）',
  `union_id` VARCHAR(128) NULL COMMENT '微信 union_id（可空，不用于自动合并账号）',
  `credential_json` JSON NULL COMMENT '凭据摘要（如 bcrypt 哈希，禁止明文密码）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '绑定时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_identity_provider_app_subject` (`provider`, `app_id`, `external_subject`),
  KEY `idx_user_identity_user` (`user_id`),
  CONSTRAINT `fk_user_identity_user` FOREIGN KEY (`user_id`) REFERENCES `user` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `chk_user_identity_provider` CHECK (`provider` IN ('wechat_mini','wechat_miniapp','wechat_oa','phone','password','mock'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='用户身份（跨平台身份不自动合并；(provider,app_id,external_subject) 全局唯一）';

CREATE TABLE `merchant_customer` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `merchant_id` CHAR(26) NOT NULL COMMENT '商户 ID',
  `user_id` CHAR(26) NOT NULL COMMENT '用户 ID（多对多，禁止对 user 单列唯一）',
  `follow_status` VARCHAR(32) NOT NULL DEFAULT 'none' COMMENT '关注状态：none/followed/unfollowed',
  `first_seen_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '首次到访/触达时间（UTC）',
  `last_order_at` DATETIME(3) NULL COMMENT '最近下单时间（UTC）',
  `source_channel_id` CHAR(26) NULL COMMENT '来源渠道 ID（channel 由后续迁移创建，不建 FK）',
  `remark` VARCHAR(255) NULL COMMENT '商户侧备注',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_merchant_customer_merchant_user` (`merchant_id`, `user_id`),
  KEY `idx_merchant_customer_user_last_order` (`user_id`, `last_order_at`),
  KEY `idx_merchant_customer_merchant_follow` (`merchant_id`, `follow_status`),
  CONSTRAINT `fk_merchant_customer_merchant` FOREIGN KEY (`merchant_id`) REFERENCES `merchant` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `fk_merchant_customer_user` FOREIGN KEY (`user_id`) REFERENCES `user` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `chk_merchant_customer_follow_status` CHECK (`follow_status` IN ('none','followed','unfollowed'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='商户-顾客关系（关注/交易关系，同一用户可关联多个商户）';

CREATE TABLE `auth_session` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `user_id` CHAR(26) NOT NULL COMMENT '用户 ID',
  `token_hash` CHAR(64) NOT NULL COMMENT '会话令牌 SHA-256 十六进制摘要（64 位，不存明文）',
  `client_type` VARCHAR(32) NOT NULL DEFAULT 'customer' COMMENT '客户端类型：customer/merchant/admin',
  `expires_at` DATETIME(3) NOT NULL COMMENT '过期时间（UTC）',
  `revoked_at` DATETIME(3) NULL COMMENT '吊销时间（UTC）',
  `last_seen_at` DATETIME(3) NULL COMMENT '最近活跃时间（UTC）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_auth_session_token_hash` (`token_hash`),
  KEY `idx_auth_session_user` (`user_id`),
  KEY `idx_auth_session_user_expires` (`user_id`, `expires_at`),
  CONSTRAINT `fk_auth_session_user` FOREIGN KEY (`user_id`) REFERENCES `user` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `chk_auth_session_client_type` CHECK (`client_type` IN ('customer','merchant','admin'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='认证会话（仅存令牌哈希，支持吊销）';

CREATE TABLE `role_grant` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `user_id` CHAR(26) NOT NULL COMMENT '被授权用户 ID',
  `role` VARCHAR(32) NOT NULL COMMENT '角色：platform_admin/city_operator/city_agent/merchant_owner/merchant_staff/customer',
  `scope_type` VARCHAR(32) NOT NULL COMMENT '范围类型：platform/city/merchant',
  `scope_id` CHAR(26) NOT NULL DEFAULT '' COMMENT '范围 ID（platform 范围为空串；city/merchant 范围必填）',
  `status` VARCHAR(32) NOT NULL DEFAULT 'active' COMMENT '状态：active/revoked',
  `permissions_json` JSON NULL COMMENT '权限点列表（JSON）',
  `reason` VARCHAR(255) NULL COMMENT '授予原因',
  `granted_by` CHAR(26) NULL COMMENT '授予人用户 ID',
  `granted_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '授予时间（UTC）',
  `revoked_at` DATETIME(3) NULL COMMENT '撤销时间（UTC）',
  `revoked_by` CHAR(26) NULL COMMENT '撤销人用户 ID',
  `revoke_reason` VARCHAR(255) NULL COMMENT '撤销原因',
  `active_key` VARCHAR(160) GENERATED ALWAYS AS (CASE WHEN `status` = 'active' THEN CONCAT(`user_id`, ':', `role`, ':', `scope_type`, ':', `scope_id`) ELSE NULL END) STORED COMMENT '生效授权唯一键（仅 status=active 非 NULL；生成列）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_role_grant_active_key` (`active_key`),
  KEY `idx_role_grant_scope` (`scope_type`, `scope_id`),
  KEY `idx_role_grant_user` (`user_id`),
  KEY `idx_role_grant_user_status` (`user_id`, `status`),
  CONSTRAINT `fk_role_grant_user` FOREIGN KEY (`user_id`) REFERENCES `user` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `chk_role_grant_role` CHECK (`role` IN ('platform_admin','city_operator','city_agent','merchant_owner','merchant_staff','customer')),
  CONSTRAINT `chk_role_grant_scope_type` CHECK (`scope_type` IN ('platform','city','merchant')),
  CONSTRAINT `chk_role_grant_status` CHECK (`status` IN ('active','revoked')),
  CONSTRAINT `chk_role_grant_scope_id` CHECK ((`scope_type` = 'platform' AND `scope_id` = '') OR (`scope_type` <> 'platform' AND `scope_id` <> ''))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='角色授权（active_key 生成列唯一约束仅对生效行；撤销后保留历史留痕）';

CREATE TABLE `agent_city` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `agent_id` CHAR(26) NOT NULL COMMENT '代理 ID',
  `city_id` CHAR(26) NOT NULL COMMENT '城市 ID',
  `valid_from` DATETIME(3) NOT NULL COMMENT '授权生效时间（UTC）',
  `valid_to` DATETIME(3) NULL COMMENT '授权结束时间（UTC；NULL 表示仍生效）',
  `status` VARCHAR(32) NOT NULL DEFAULT 'active' COMMENT '状态：active/ended/revoked',
  `granted_by` CHAR(26) NULL COMMENT '授权人用户 ID',
  `grant_scope_json` JSON NULL COMMENT '授权范围（JSON，如回收范围等）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  KEY `idx_agent_city_agent` (`agent_id`),
  KEY `idx_agent_city_city` (`city_id`),
  KEY `idx_agent_city_agent_city_valid` (`agent_id`, `city_id`, `valid_from`, `valid_to`),
  CONSTRAINT `fk_agent_city_agent` FOREIGN KEY (`agent_id`) REFERENCES `agent` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `fk_agent_city_city` FOREIGN KEY (`city_id`) REFERENCES `city` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `chk_agent_city_status` CHECK (`status` IN ('active','ended','revoked')),
  CONSTRAINT `chk_agent_city_valid_range` CHECK (`valid_to` IS NULL OR `valid_to` > `valid_from`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='代理-城市授权历时记录（同一 agent_id+city_id 不允许时间重叠，由服务层校验+排他锁保证）';

CREATE TABLE `merchant_agent_binding` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `merchant_id` CHAR(26) NOT NULL COMMENT '商户 ID',
  `agent_id` CHAR(26) NOT NULL COMMENT '代理 ID',
  `city_id` CHAR(26) NOT NULL COMMENT '城市 ID（须与商户所属城市一致）',
  `valid_from` DATETIME(3) NOT NULL COMMENT '绑定生效时间（UTC）',
  `valid_to` DATETIME(3) NULL COMMENT '绑定结束时间（UTC；NULL 表示当前有效绑定）',
  `status` VARCHAR(32) NOT NULL DEFAULT 'active' COMMENT '状态：active/ended',
  `reason` VARCHAR(255) NULL COMMENT '绑定/解绑原因',
  `active_merchant_id` CHAR(26) GENERATED ALWAYS AS (CASE WHEN `valid_to` IS NULL THEN `merchant_id` ELSE NULL END) STORED COMMENT '有效绑定唯一键（同一商户仅一条 valid_to IS NULL；生成列）',
  `active_city_id` CHAR(26) GENERATED ALWAYS AS (CASE WHEN `valid_to` IS NULL THEN `city_id` ELSE NULL END) STORED COMMENT '有效绑定城市（valid_to IS NULL 时参与复合归属外键；历史绑定保留发生时城市，不随商户转移改写）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_merchant_agent_binding_active` (`active_merchant_id`),
  KEY `idx_merchant_agent_binding_merchant_valid` (`merchant_id`, `valid_from`),
  KEY `idx_merchant_agent_binding_merchant_city` (`merchant_id`, `city_id`),
  KEY `idx_merchant_agent_binding_active_city` (`merchant_id`, `active_city_id`),
  KEY `idx_merchant_agent_binding_agent` (`agent_id`),
  CONSTRAINT `fk_merchant_agent_binding_merchant` FOREIGN KEY (`merchant_id`) REFERENCES `merchant` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `fk_merchant_agent_binding_active_merchant_city` FOREIGN KEY (`merchant_id`, `active_city_id`) REFERENCES `merchant` (`id`, `city_id`) ON DELETE RESTRICT,
  CONSTRAINT `fk_merchant_agent_binding_agent` FOREIGN KEY (`agent_id`) REFERENCES `agent` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `fk_merchant_agent_binding_city` FOREIGN KEY (`city_id`) REFERENCES `city` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `chk_merchant_agent_binding_status` CHECK (`status` IN ('active','ended')),
  CONSTRAINT `chk_merchant_agent_binding_valid_range` CHECK (`valid_to` IS NULL OR `valid_to` > `valid_from`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='商户-代理归属绑定历时记录（同一商户仅一条 valid_to IS NULL 的有效绑定）';

CREATE TABLE `feature_flag` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `scope_type` VARCHAR(32) NOT NULL COMMENT '范围类型：platform/city/merchant',
  `scope_id` CHAR(26) NOT NULL DEFAULT '' COMMENT '范围 ID（platform 范围为空串；保证唯一键生效）',
  `feature_key` VARCHAR(64) NOT NULL COMMENT '功能开关规范键名（17 个 canonical key）',
  `enabled` TINYINT(1) NOT NULL DEFAULT 0 COMMENT '是否开启：0/1',
  `killed` TINYINT(1) NOT NULL DEFAULT 0 COMMENT '紧急关闭：0/1（优先级最高）',
  `config_json` JSON NULL COMMENT '扩展配置（JSON）',
  `config_version` INT NOT NULL DEFAULT 1 COMMENT '配置版本号（每次变更递增）',
  `updated_by` CHAR(26) NULL COMMENT '最后修改人用户 ID',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_feature_flag_scope_key` (`scope_type`, `scope_id`, `feature_key`),
  KEY `idx_feature_flag_scope` (`scope_type`, `scope_id`),
  KEY `idx_feature_flag_key` (`feature_key`),
  CONSTRAINT `chk_feature_flag_scope_type` CHECK (`scope_type` IN ('platform','city','merchant')),
  CONSTRAINT `chk_feature_flag_config_version` CHECK (`config_version` >= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='功能开关（作用域+键唯一；合并优先级：kill > 商户 > 城市 > 平台）';

CREATE TABLE `feature_flag_history` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `flag_id` CHAR(26) NOT NULL COMMENT '所属功能开关 ID',
  `scope_type` VARCHAR(32) NOT NULL COMMENT '范围类型：platform/city/merchant',
  `scope_id` CHAR(26) NOT NULL DEFAULT '' COMMENT '范围 ID（platform 范围为空串）',
  `feature_key` VARCHAR(64) NOT NULL COMMENT '功能开关规范键名',
  `action` VARCHAR(32) NOT NULL DEFAULT 'update' COMMENT '动作：update/kill/rollback',
  `before_json` JSON NULL COMMENT '变更前状态快照（JSON）',
  `after_json` JSON NULL COMMENT '变更后状态快照（JSON）',
  `config_version` INT NOT NULL COMMENT '变更后的配置版本号',
  `actor_id` CHAR(26) NULL COMMENT '操作人用户 ID',
  `reason` VARCHAR(255) NULL COMMENT '变更原因',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC，仅供 API 输出对齐）',
  PRIMARY KEY (`id`),
  KEY `idx_feature_flag_history_scope_key_created` (`scope_type`, `scope_id`, `feature_key`, `created_at`),
  KEY `idx_feature_flag_history_flag` (`flag_id`),
  CONSTRAINT `fk_feature_flag_history_flag` FOREIGN KEY (`flag_id`) REFERENCES `feature_flag` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `chk_feature_flag_history_action` CHECK (`action` IN ('update','kill','rollback')),
  CONSTRAINT `chk_feature_flag_history_scope_type` CHECK (`scope_type` IN ('platform','city','merchant'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='功能开关变更历史（与 feature_flag 同事务写入；回滚=写新版本恢复 before）';

CREATE TABLE `pilot_whitelist` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `scope_type` VARCHAR(32) NOT NULL COMMENT '范围类型：city/merchant/user',
  `scope_id` CHAR(26) NOT NULL COMMENT '范围 ID',
  `status` VARCHAR(32) NOT NULL DEFAULT 'active' COMMENT '状态：active/disabled/expired',
  `enabled` TINYINT(1) NOT NULL DEFAULT 1 COMMENT '是否启用：0/1（与 status 同步维护）',
  `expires_at` DATETIME(3) NULL COMMENT '过期时间（UTC；NULL 表示不过期）',
  `note` VARCHAR(255) NULL COMMENT '备注',
  `added_by` CHAR(26) NULL COMMENT '添加人用户 ID',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_pilot_whitelist_scope` (`scope_type`, `scope_id`),
  KEY `idx_pilot_whitelist_status` (`status`),
  CONSTRAINT `chk_pilot_whitelist_scope_type` CHECK (`scope_type` IN ('city','merchant','user')),
  CONSTRAINT `chk_pilot_whitelist_status` CHECK (`status` IN ('active','disabled','expired'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='试点白名单（首期白名单商户/入口；scope 唯一）';

CREATE TABLE `audit_log` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `actor_id` CHAR(26) NULL COMMENT '操作人/代理用户 ID（系统事件为空）',
  `actor_type` VARCHAR(32) NOT NULL DEFAULT 'user' COMMENT '操作人类型：user/agent/system',
  `actor_role` VARCHAR(64) NULL COMMENT '操作人角色（快照）',
  `scope_type` VARCHAR(32) NULL COMMENT '范围类型：platform/city/merchant/...',
  `scope_id` CHAR(26) NULL COMMENT '范围 ID',
  `action` VARCHAR(64) NOT NULL COMMENT '动作（如 feature_flag.update）',
  `target_type` VARCHAR(64) NULL COMMENT '目标对象类型',
  `target_id` VARCHAR(64) NULL COMMENT '目标对象 ID',
  `before_json` JSON NULL COMMENT '变更前（JSON）',
  `after_json` JSON NULL COMMENT '变更后（JSON）',
  `request_id` VARCHAR(64) NULL COMMENT '请求 ID（request_id 贯穿）',
  `ip` VARCHAR(64) NULL COMMENT '来源 IP',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC，仅插入时生成）',
  PRIMARY KEY (`id`),
  KEY `idx_audit_log_scope_created` (`scope_type`, `scope_id`, `created_at`),
  KEY `idx_audit_log_target` (`target_type`, `target_id`),
  KEY `idx_audit_log_action_created` (`action`, `created_at`),
  KEY `idx_audit_log_created` (`created_at`),
  CONSTRAINT `chk_audit_log_actor_type` CHECK (`actor_type` IN ('user','agent','system'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='审计日志（仅追加；禁止 UPDATE/DELETE，触发器强制）';

CREATE TRIGGER `trg_audit_log_no_update` BEFORE UPDATE ON `audit_log` FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'audit_log is append-only: UPDATE is forbidden';

CREATE TRIGGER `trg_audit_log_no_delete` BEFORE DELETE ON `audit_log` FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'audit_log is append-only: DELETE is forbidden';
