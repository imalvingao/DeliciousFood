-- 0004_ops_city_agent：城市运营与代理业务域（T14）——agent_onboarding_lead、operating_template、
-- training_task、inspection_record、service_ticket。
-- 依据：架构 v0.1 §2.2 D 组、§4.5；独立编号迁移，不修改 0001/0002/0003。
-- 说明：复用 0002 的 agent、agent_city、merchant_agent_binding；代理主体独立于平台。
--       为使商户跨城市迁移后历史场次仍保留发生时 city_id（§4.5 历史归属不可变），
--       本迁移将 business_session 的商户复合外键调整为 merchant(id) + city(id) 分别为 FK。

CREATE TABLE `agent_onboarding_lead` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `city_id` CHAR(26) NOT NULL COMMENT '所属城市 ID',
  `platform_id` CHAR(26) NOT NULL COMMENT '所属平台 ID',
  `agent_id` CHAR(26) NULL COMMENT '负责代理 ID（可空：平台/城市运营自建线索）',
  `merchant_name` VARCHAR(128) NOT NULL COMMENT '意向商户名称',
  `contact_name` VARCHAR(64) NULL COMMENT '联系人',
  `contact_phone` VARCHAR(32) NULL COMMENT '联系电话',
  `address` VARCHAR(255) NULL COMMENT '意向地址',
  `source` VARCHAR(64) NULL COMMENT '线索来源',
  `stage` VARCHAR(32) NOT NULL DEFAULT 'lead' COMMENT '阶段：lead/contacted/visited/onboarding/contract_signed/active/lost',
  `next_action_at` DATETIME(3) NULL COMMENT '下次跟进时间（UTC）',
  `owner_user_id` CHAR(26) NULL COMMENT '线索跟进负责人用户 ID',
  `notes` VARCHAR(1024) NULL COMMENT '备注',
  `converted_merchant_id` CHAR(26) NULL COMMENT '转化后的商户 ID',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  KEY `idx_agent_onboarding_lead_city_stage` (`city_id`, `stage`),
  KEY `idx_agent_onboarding_lead_agent` (`agent_id`),
  KEY `idx_agent_onboarding_lead_platform` (`platform_id`),
  CONSTRAINT `fk_agent_onboarding_lead_city` FOREIGN KEY (`city_id`) REFERENCES `city` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_agent_onboarding_lead_platform` FOREIGN KEY (`platform_id`) REFERENCES `platform` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_agent_onboarding_lead_agent` FOREIGN KEY (`agent_id`) REFERENCES `agent` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_agent_onboarding_lead_converted_merchant` FOREIGN KEY (`converted_merchant_id`) REFERENCES `merchant` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `chk_agent_onboarding_lead_stage` CHECK (`stage` IN ('lead','contacted','visited','onboarding','contract_signed','active','lost'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='代理招募线索与入驻进度';

CREATE TABLE `operating_template` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `platform_id` CHAR(26) NOT NULL COMMENT '所属平台 ID',
  `city_id` CHAR(26) NULL COMMENT '适用城市 ID（scope_type=city/merchant 时可空）',
  `merchant_id` CHAR(26) NULL COMMENT '适用商户 ID（scope_type=merchant 时必填）',
  `scope_type` VARCHAR(32) NOT NULL DEFAULT 'platform' COMMENT '作用域：platform/city/merchant',
  `scope_id` CHAR(26) NULL COMMENT '作用域 ID（platform 为空；city=城市 ID；merchant=商户 ID）',
  `title` VARCHAR(128) NOT NULL COMMENT '模板标题',
  `category` VARCHAR(32) NOT NULL COMMENT '分类：menu_publish/prep/pricing/deposit/co_creation/retention',
  `body_md` MEDIUMTEXT NOT NULL COMMENT '模板正文（Markdown/JSON 文本）',
  `status` VARCHAR(32) NOT NULL DEFAULT 'draft' COMMENT '状态：draft/pending_review/published/archived',
  `version` INT NOT NULL DEFAULT 1 COMMENT '版本号（每次发布/更新递增）',
  `reviewed_by` CHAR(26) NULL COMMENT '审核人用户 ID',
  `reviewed_at` DATETIME(3) NULL COMMENT '审核时间（UTC）',
  `published_at` DATETIME(3) NULL COMMENT '发布时间（UTC）',
  `created_by` CHAR(26) NULL COMMENT '创建人用户 ID',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  KEY `idx_operating_template_scope_status` (`scope_type`, `scope_id`, `status`),
  KEY `idx_operating_template_platform_category` (`platform_id`, `category`),
  CONSTRAINT `fk_operating_template_platform` FOREIGN KEY (`platform_id`) REFERENCES `platform` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_operating_template_city` FOREIGN KEY (`city_id`) REFERENCES `city` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_operating_template_merchant` FOREIGN KEY (`merchant_id`) REFERENCES `merchant` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `chk_operating_template_scope_type` CHECK (`scope_type` IN ('platform','city','merchant')),
  CONSTRAINT `chk_operating_template_category` CHECK (`category` IN ('menu_publish','prep','pricing','deposit','co_creation','retention')),
  CONSTRAINT `chk_operating_template_status` CHECK (`status` IN ('draft','pending_review','published','archived')),
  CONSTRAINT `chk_operating_template_version` CHECK (`version` >= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='运营模板（平台审核发布；平台/城市/商户作用域）';

CREATE TABLE `training_task` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `platform_id` CHAR(26) NOT NULL COMMENT '所属平台 ID',
  `city_id` CHAR(26) NULL COMMENT '所属城市 ID',
  `merchant_id` CHAR(26) NULL COMMENT '关联商户 ID',
  `owner_type` VARCHAR(32) NOT NULL DEFAULT 'agent' COMMENT '任务归属类型：agent/merchant',
  `owner_id` CHAR(26) NOT NULL COMMENT '任务归属主体 ID（代理 ID 或商户 ID）',
  `template_id` CHAR(26) NULL COMMENT '关联运营模板 ID',
  `title` VARCHAR(128) NOT NULL COMMENT '任务标题',
  `description` VARCHAR(1024) NULL COMMENT '任务描述',
  `assignee_user_id` CHAR(26) NULL COMMENT '执行人用户 ID',
  `due_at` DATETIME(3) NULL COMMENT '截止时间（UTC）',
  `status` VARCHAR(32) NOT NULL DEFAULT 'pending' COMMENT '状态：pending/in_progress/completed/overdue/cancelled',
  `feedback_json` JSON NULL COMMENT '完成反馈（JSON）',
  `completed_at` DATETIME(3) NULL COMMENT '完成时间（UTC）',
  `created_by` CHAR(26) NULL COMMENT '创建人用户 ID',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  KEY `idx_training_task_owner_status` (`owner_type`, `owner_id`, `status`),
  KEY `idx_training_task_city_due` (`city_id`, `due_at`),
  KEY `idx_training_task_merchant` (`merchant_id`),
  KEY `idx_training_task_assignee` (`assignee_user_id`),
  CONSTRAINT `fk_training_task_platform` FOREIGN KEY (`platform_id`) REFERENCES `platform` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_training_task_city` FOREIGN KEY (`city_id`) REFERENCES `city` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_training_task_merchant` FOREIGN KEY (`merchant_id`) REFERENCES `merchant` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_training_task_template` FOREIGN KEY (`template_id`) REFERENCES `operating_template` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `chk_training_task_owner_type` CHECK (`owner_type` IN ('agent','merchant')),
  CONSTRAINT `chk_training_task_status` CHECK (`status` IN ('pending','in_progress','completed','overdue','cancelled'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='培训任务（分配、反馈与完成）';

CREATE TABLE `inspection_record` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `city_id` CHAR(26) NOT NULL COMMENT '所属城市 ID',
  `merchant_id` CHAR(26) NOT NULL COMMENT '被巡检商户 ID',
  `agent_id` CHAR(26) NULL COMMENT '执行代理 ID（可空：城市运营/平台巡检）',
  `inspector_user_id` CHAR(26) NULL COMMENT '巡检人用户 ID',
  `inspected_at` DATETIME(3) NOT NULL COMMENT '巡检时间（UTC）',
  `checklist_json` JSON NULL COMMENT '检查项与结果详情（JSON）',
  `result` VARCHAR(32) NOT NULL DEFAULT 'pass' COMMENT '巡检结果：pass/rectify/fail',
  `rectification_note` VARCHAR(1024) NULL COMMENT '整改说明',
  `status` VARCHAR(32) NOT NULL DEFAULT 'submitted' COMMENT '记录状态（submitted/rectifying/closed）',
  `attachments_json` JSON NULL COMMENT '附件/媒体 URL（JSON）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  KEY `idx_inspection_record_merchant_inspected` (`merchant_id`, `inspected_at`),
  KEY `idx_inspection_record_city_inspected` (`city_id`, `inspected_at`),
  KEY `idx_inspection_record_agent` (`agent_id`),
  CONSTRAINT `fk_inspection_record_city` FOREIGN KEY (`city_id`) REFERENCES `city` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_inspection_record_merchant` FOREIGN KEY (`merchant_id`) REFERENCES `merchant` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_inspection_record_agent` FOREIGN KEY (`agent_id`) REFERENCES `agent` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `chk_inspection_record_result` CHECK (`result` IN ('pass','rectify','fail'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='巡检记录（检查项、结果与整改）';

CREATE TABLE `service_ticket` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `platform_id` CHAR(26) NOT NULL COMMENT '所属平台 ID',
  `city_id` CHAR(26) NOT NULL COMMENT '所属城市 ID',
  `merchant_id` CHAR(26) NOT NULL COMMENT '关联商户 ID',
  `agent_id` CHAR(26) NULL COMMENT '负责代理 ID（可空）',
  `ticket_no` VARCHAR(64) NOT NULL COMMENT '工单编号（全局唯一）',
  `type` VARCHAR(32) NOT NULL DEFAULT 'support' COMMENT '类型：complaint/support/exception_order/inspection_followup',
  `priority` VARCHAR(16) NOT NULL DEFAULT 'normal' COMMENT '优先级：low/normal/high/urgent',
  `title` VARCHAR(128) NOT NULL COMMENT '工单标题',
  `description` VARCHAR(2048) NULL COMMENT '问题描述',
  `status` VARCHAR(32) NOT NULL DEFAULT 'open' COMMENT '状态：open/assigned/in_progress/resolved/closed',
  `assignee_user_id` CHAR(26) NULL COMMENT '处理人用户 ID',
  `resolution` VARCHAR(1024) NULL COMMENT '处理结果/解决方案',
  `related_booking_id` CHAR(26) NULL COMMENT '关联订单 ID（可空；booking 由 T10 迁移建立，不建 FK）',
  `created_by` CHAR(26) NULL COMMENT '创建人用户 ID',
  `resolved_at` DATETIME(3) NULL COMMENT '解决时间（UTC）',
  `closed_at` DATETIME(3) NULL COMMENT '关闭时间（UTC）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_service_ticket_ticket_no` (`ticket_no`),
  KEY `idx_service_ticket_merchant_status` (`merchant_id`, `status`),
  KEY `idx_service_ticket_city_status` (`city_id`, `status`),
  KEY `idx_service_ticket_agent` (`agent_id`),
  CONSTRAINT `fk_service_ticket_platform` FOREIGN KEY (`platform_id`) REFERENCES `platform` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_service_ticket_city` FOREIGN KEY (`city_id`) REFERENCES `city` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_service_ticket_merchant` FOREIGN KEY (`merchant_id`) REFERENCES `merchant` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_service_ticket_agent` FOREIGN KEY (`agent_id`) REFERENCES `agent` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `chk_service_ticket_type` CHECK (`type` IN ('complaint','support','exception_order','inspection_followup')),
  CONSTRAINT `chk_service_ticket_priority` CHECK (`priority` IN ('low','normal','high','urgent')),
  CONSTRAINT `chk_service_ticket_status` CHECK (`status` IN ('open','assigned','in_progress','resolved','closed'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='服务工单（商户报障/投诉/巡检跟进）';

-- 商户跨城市迁移与历史归属：business_session.city_id 保留发生时城市，不再由商户当前城市复合外键约束。
ALTER TABLE `business_session`
  DROP FOREIGN KEY `fk_business_session_merchant_city`;
ALTER TABLE `business_session`
  ADD CONSTRAINT `fk_business_session_merchant` FOREIGN KEY (`merchant_id`) REFERENCES `merchant` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  ADD CONSTRAINT `fk_business_session_city` FOREIGN KEY (`city_id`) REFERENCES `city` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT;
