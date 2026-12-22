-- 0009_channel：渠道矩阵与内容分发域（T18）——channel、channel_account、content_license、distribution_task。
-- 依据：架构 v0.1 §2.2 C 组 / §4.7 / §8.1 与 I74-96 已确认口径；独立编号迁移，不修改 0001–0007。
-- 说明：
--   * channel 为能力矩阵数据源（UNIQUE(provider)），capabilities_json 每项能力形如
--     {"status":"unsupported|unauthorized|sandbox|production","notes":"..."}；运行时由适配器与配置刷新。
--   * channel_account 凭据仅保存引用（credential_ref / credential_meta_json），禁止明文凭据落库。
--   * content_license.allowed_scope_json 形如 {"scopes":["city_pool"],"channels":[],"expires_at":null}。
--   * distribution_task 状态机：draft→pending_review→approved|rejected；approved→ready→published|failed；
--     未发布态可 withdrawn；published→withdrawn；failed 经重新提交/审批可重试。
--   * 迁移同时登记 5 个内置渠道（mock/wechat/douyin/kuaishou/meituan）的初始能力矩阵参考行。

CREATE TABLE `channel` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `provider` VARCHAR(32) NOT NULL COMMENT '渠道标识：mock/wechat/douyin/kuaishou/meituan',
  `name` VARCHAR(128) NOT NULL COMMENT '渠道名称',
  `capabilities_json` JSON NOT NULL COMMENT '能力矩阵：{login,share,payment,refund,publish,analytics} 每项 {status,notes}',
  `status` VARCHAR(16) NOT NULL DEFAULT 'active' COMMENT '渠道状态：active/inactive',
  `is_external` TINYINT(1) NOT NULL DEFAULT 0 COMMENT '是否外部渠道（受 channel.external 开关约束）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_channel_provider` (`provider`),
  CONSTRAINT `chk_channel_status` CHECK (`status` IN ('active', 'inactive'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='渠道能力矩阵（provider + capabilities_json）';

CREATE TABLE `channel_account` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `owner_type` VARCHAR(16) NOT NULL COMMENT '归属类型：platform/city/merchant',
  `owner_id` CHAR(26) NOT NULL COMMENT '归属主体 ID（平台/城市/商户 ID）',
  `channel_id` CHAR(26) NOT NULL COMMENT '渠道 ID',
  `display_name` VARCHAR(128) NOT NULL COMMENT '账号显示名',
  `external_id` VARCHAR(128) NOT NULL DEFAULT '' COMMENT '渠道侧账号 ID（external_account_id）',
  `auth_status` VARCHAR(16) NOT NULL DEFAULT 'unauthorized' COMMENT '授权状态：unauthorized/pending/authorized/expired/revoked',
  `credential_ref` VARCHAR(255) NULL COMMENT '凭据引用（仅引用密钥管理，不存明文）',
  `credential_meta_json` JSON NULL COMMENT '凭据元数据（refs/scopes/expires_at，不含明文）',
  `status` VARCHAR(16) NOT NULL DEFAULT 'pending_auth' COMMENT '账号状态：pending_auth/active/revoked/expired',
  `created_by` CHAR(26) NULL COMMENT '登记人用户 ID',
  `authorized_at` DATETIME(3) NULL COMMENT '授权完成时间（UTC）',
  `revoked_at` DATETIME(3) NULL COMMENT '撤回授权时间（UTC）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_channel_account_channel_owner_external` (`channel_id`, `owner_type`, `owner_id`, `external_id`),
  KEY `idx_channel_account_owner` (`owner_type`, `owner_id`),
  KEY `idx_channel_account_channel` (`channel_id`),
  CONSTRAINT `fk_channel_account_channel` FOREIGN KEY (`channel_id`) REFERENCES `channel` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_channel_account_creator` FOREIGN KEY (`created_by`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `chk_channel_account_owner_type` CHECK (`owner_type` IN ('platform', 'city', 'merchant')),
  CONSTRAINT `chk_channel_account_auth_status` CHECK (`auth_status` IN ('unauthorized', 'pending', 'authorized', 'expired', 'revoked')),
  CONSTRAINT `chk_channel_account_status` CHECK (`status` IN ('pending_auth', 'active', 'revoked', 'expired'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='渠道账号矩阵（平台/城市/商户自有账号；凭据仅引用）';

CREATE TABLE `content_license` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `content_id` CHAR(26) NOT NULL COMMENT '内容 ID（content_post）',
  `licensor_type` VARCHAR(16) NOT NULL COMMENT '授权方类型：user/merchant',
  `licensor_id` CHAR(26) NOT NULL COMMENT '授权方 ID',
  `licensee_type` VARCHAR(16) NOT NULL COMMENT '被授权方类型：platform/city_operator/city_agent/merchant',
  `licensee_id` CHAR(26) NOT NULL COMMENT '被授权方 ID（城市类为城市 ID）',
  `allowed_scope_json` JSON NOT NULL COMMENT '授权范围：{scopes:[city_pool|channel_distribution|internal],channels:[],expires_at}',
  `status` VARCHAR(16) NOT NULL DEFAULT 'active' COMMENT '授权状态：active/expired/revoked',
  `expires_at` DATETIME(3) NULL COMMENT '过期时间（UTC，可空）',
  `revoked_at` DATETIME(3) NULL COMMENT '撤回时间（UTC）',
  `created_by` CHAR(26) NULL COMMENT '创建人用户 ID',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  KEY `idx_content_license_content` (`content_id`),
  KEY `idx_content_license_licensee` (`licensee_type`, `licensee_id`),
  CONSTRAINT `fk_content_license_content` FOREIGN KEY (`content_id`) REFERENCES `content_post` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_content_license_creator` FOREIGN KEY (`created_by`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `chk_content_license_licensor_type` CHECK (`licensor_type` IN ('user', 'merchant')),
  CONSTRAINT `chk_content_license_licensee_type` CHECK (`licensee_type` IN ('platform', 'city_operator', 'city_agent', 'merchant')),
  CONSTRAINT `chk_content_license_status` CHECK (`status` IN ('active', 'expired', 'revoked'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='内容授权（内容池/渠道分发授权与撤回）';

CREATE TABLE `distribution_task` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `content_id` CHAR(26) NOT NULL COMMENT '内容 ID（content_post）',
  `license_id` CHAR(26) NOT NULL COMMENT '内容授权 ID（content_license）',
  `account_id` CHAR(26) NOT NULL COMMENT '渠道账号 ID（channel_account）',
  `channel_id` CHAR(26) NOT NULL COMMENT '渠道 ID（channel）',
  `owner_type` VARCHAR(16) NOT NULL COMMENT '任务归属类型：platform/city/merchant',
  `owner_id` CHAR(26) NOT NULL COMMENT '任务归属主体 ID',
  `city_id` CHAR(26) NULL COMMENT '发生时城市 ID（快照）',
  `merchant_id` CHAR(26) NULL COMMENT '关联商户 ID（快照）',
  `title` VARCHAR(200) NOT NULL COMMENT '发布标题',
  `body` TEXT NULL COMMENT '发布正文/文案',
  `media_ids_json` JSON NULL COMMENT '媒体 ID 列表（JSON 数组）',
  `status` VARCHAR(24) NOT NULL DEFAULT 'draft' COMMENT '状态：draft/pending_review/approved/rejected/ready/published/failed/withdrawn',
  `approval_status` VARCHAR(16) NOT NULL DEFAULT 'pending' COMMENT '审批结论：pending/approved/rejected',
  `approved_by` CHAR(26) NULL COMMENT '审核人用户 ID',
  `approved_at` DATETIME(3) NULL COMMENT '审核时间（UTC）',
  `reject_reason` VARCHAR(512) NULL COMMENT '驳回原因',
  `publish_ref` VARCHAR(255) NULL COMMENT '渠道侧发布 ID',
  `publish_url` VARCHAR(512) NULL COMMENT '发布链接',
  `result_json` JSON NULL COMMENT '发布结果/素材/撤回信息等扩展数据',
  `attribution_json` JSON NULL COMMENT '归因参数：task_id/share_token/landing_url/utm',
  `scheduled_at` DATETIME(3) NULL COMMENT '计划发布时间（UTC）',
  `published_at` DATETIME(3) NULL COMMENT '实际发布时间（UTC）',
  `error_message` VARCHAR(512) NULL COMMENT '失败原因',
  `retry_count` INT NOT NULL DEFAULT 0 COMMENT '重试次数',
  `idempotency_key` VARCHAR(128) NULL COMMENT '创建幂等键（唯一）',
  `submitted_by` CHAR(26) NULL COMMENT '提交审核人用户 ID',
  `created_by` CHAR(26) NULL COMMENT '创建人用户 ID',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_distribution_task_idempotency_key` (`idempotency_key`),
  KEY `idx_distribution_task_status_scheduled` (`status`, `scheduled_at`),
  KEY `idx_distribution_task_owner_created` (`owner_type`, `owner_id`, `created_at`),
  KEY `idx_distribution_task_content` (`content_id`),
  KEY `idx_distribution_task_account` (`account_id`),
  CONSTRAINT `fk_distribution_task_content` FOREIGN KEY (`content_id`) REFERENCES `content_post` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_distribution_task_license` FOREIGN KEY (`license_id`) REFERENCES `content_license` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_distribution_task_account` FOREIGN KEY (`account_id`) REFERENCES `channel_account` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_distribution_task_channel` FOREIGN KEY (`channel_id`) REFERENCES `channel` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_distribution_task_city` FOREIGN KEY (`city_id`) REFERENCES `city` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_distribution_task_merchant` FOREIGN KEY (`merchant_id`) REFERENCES `merchant` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_distribution_task_approved_by` FOREIGN KEY (`approved_by`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_distribution_task_submitted_by` FOREIGN KEY (`submitted_by`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_distribution_task_created_by` FOREIGN KEY (`created_by`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `chk_distribution_task_owner_type` CHECK (`owner_type` IN ('platform', 'city', 'merchant')),
  CONSTRAINT `chk_distribution_task_status` CHECK (`status` IN ('draft', 'pending_review', 'approved', 'rejected', 'ready', 'published', 'failed', 'withdrawn')),
  CONSTRAINT `chk_distribution_task_approval_status` CHECK (`approval_status` IN ('pending', 'approved', 'rejected')),
  CONSTRAINT `chk_distribution_task_retry_count` CHECK (`retry_count` >= 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='内容分发任务（审核→待发布→自动/人工发布→撤回/失败重试与归因）';

-- 内置渠道能力矩阵参考行（运行时由适配器配置刷新 capabilities_json；status 保留数据库值）。
INSERT INTO `channel` (`id`, `provider`, `name`, `capabilities_json`, `status`, `is_external`) VALUES
('01CHANNEL00000000000000001', 'mock', '模拟渠道（本地/测试）', JSON_OBJECT(
  'login', JSON_OBJECT('status', 'sandbox', 'notes', 'mock 适配器：本地/测试模拟，非真实接入'),
  'share', JSON_OBJECT('status', 'sandbox', 'notes', 'mock 适配器：本地/测试模拟，非真实接入'),
  'payment', JSON_OBJECT('status', 'sandbox', 'notes', 'mock 适配器：本地/测试模拟，非真实接入'),
  'refund', JSON_OBJECT('status', 'sandbox', 'notes', 'mock 适配器：本地/测试模拟，非真实接入'),
  'publish', JSON_OBJECT('status', 'sandbox', 'notes', 'mock 适配器：真实执行内部状态机，非真实接入'),
  'analytics', JSON_OBJECT('status', 'sandbox', 'notes', 'mock 适配器：模拟分析数据，非真实接入')
), 'active', 0),
('01CHANNEL00000000000000002', 'wechat', '微信', JSON_OBJECT(
  'login', JSON_OBJECT('status', 'unauthorized', 'notes', '未配置 WECHAT_APP_ID/WECHAT_APP_SECRET'),
  'share', JSON_OBJECT('status', 'sandbox', 'notes', '分享卡/二维码为本地能力，不依赖官方 API'),
  'payment', JSON_OBJECT('status', 'unauthorized', 'notes', '未配置微信支付商户号/APIv3 密钥'),
  'refund', JSON_OBJECT('status', 'unauthorized', 'notes', '未配置微信支付商户号/APIv3 密钥'),
  'publish', JSON_OBJECT('status', 'unsupported', 'notes', '微信小程序无官方内容发布 API，走人工发布'),
  'analytics', JSON_OBJECT('status', 'unsupported', 'notes', '未接入微信数据分析接口')
), 'active', 0),
('01CHANNEL00000000000000003', 'douyin', '抖音', JSON_OBJECT(
  'login', JSON_OBJECT('status', 'unauthorized', 'notes', '未配置抖音开放平台资质'),
  'share', JSON_OBJECT('status', 'unsupported', 'notes', '未接入抖音分享接口'),
  'payment', JSON_OBJECT('status', 'unsupported', 'notes', '未接入抖音支付接口'),
  'refund', JSON_OBJECT('status', 'unsupported', 'notes', '未接入抖音退款接口'),
  'publish', JSON_OBJECT('status', 'unauthorized', 'notes', '未取得抖音开放平台内容发布授权，走人工发布'),
  'analytics', JSON_OBJECT('status', 'unauthorized', 'notes', '未取得抖音开放平台数据授权')
), 'active', 1),
('01CHANNEL00000000000000004', 'kuaishou', '快手', JSON_OBJECT(
  'login', JSON_OBJECT('status', 'unauthorized', 'notes', '未配置快手开放平台资质'),
  'share', JSON_OBJECT('status', 'unsupported', 'notes', '未接入快手分享接口'),
  'payment', JSON_OBJECT('status', 'unsupported', 'notes', '未接入快手支付接口'),
  'refund', JSON_OBJECT('status', 'unsupported', 'notes', '未接入快手退款接口'),
  'publish', JSON_OBJECT('status', 'unauthorized', 'notes', '未取得快手开放平台内容发布授权，走人工发布'),
  'analytics', JSON_OBJECT('status', 'unauthorized', 'notes', '未取得快手开放平台数据授权')
), 'active', 1),
('01CHANNEL00000000000000005', 'meituan', '美团（仅登记）', JSON_OBJECT(
  'login', JSON_OBJECT('status', 'unsupported', 'notes', '美团仅作为外部店铺登记，不提供登录'),
  'share', JSON_OBJECT('status', 'unsupported', 'notes', '美团仅登记不抓取'),
  'payment', JSON_OBJECT('status', 'unsupported', 'notes', '美团仅登记不抓取'),
  'refund', JSON_OBJECT('status', 'unsupported', 'notes', '美团仅登记不抓取'),
  'publish', JSON_OBJECT('status', 'unsupported', 'notes', '美团仅登记不抓取/不发布'),
  'analytics', JSON_OBJECT('status', 'unsupported', 'notes', '美团仅登记不抓取')
), 'active', 1);
