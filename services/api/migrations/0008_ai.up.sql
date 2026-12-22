-- 0008_ai：T20 AI 原生经营（generation_job / ai_advice / knowledge_entry）。
--
-- 说明（架构 §2.2 F、§4.6）：
--   - generation_job 记录一次异步生成任务（幂等键唯一，状态 queued/running/succeeded/failed/degraded）；
--   - ai_advice 保存生成后的建议与人工审批/反馈留痕（status generated/approved/rejected/expired/failed）；
--   - knowledge_entry 保存知识条目（draft/pending_review/published/archived，跨商户聚合脱敏）；
--   - AI 建议只写本域三张表，绝不直接修改库存/价格/开关/内容等业务表，人工确认后才可被下游引用。

CREATE TABLE `generation_job` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `advice_id` CHAR(26) NULL COMMENT '生成完成后的 ai_advice ID（可空）',
  `scope_type` VARCHAR(16) NOT NULL COMMENT '作用域类型：merchant/city/platform',
  `scope_id` CHAR(26) NOT NULL COMMENT '作用域 ID',
  `assistant_type` VARCHAR(16) NOT NULL COMMENT '助手类型：material/business/city/knowledge',
  `task_type` VARCHAR(64) NOT NULL COMMENT '任务类型（规范全名，如 business.prep_forecast）',
  `input_refs_json` JSON NULL COMMENT '输入引用（session_id/content_id 等）',
  `constraints_json` JSON NULL COMMENT '用户约束（生成调用参数，不含系统注入数据）',
  `input_hash` CHAR(64) NULL COMMENT '规范化输入哈希（幂等重放校验）',
  `status` VARCHAR(16) NOT NULL DEFAULT 'queued' COMMENT '任务状态：queued/running/succeeded/failed/degraded',
  `provider` VARCHAR(32) NULL COMMENT '提供方名称（空/mock/openai_compatible）',
  `model_ref` VARCHAR(128) NULL COMMENT '模型引用（模型名/版本）',
  `prompt_version` VARCHAR(32) NULL COMMENT '提示词版本',
  `tokens_in` INT NOT NULL DEFAULT 0 COMMENT '输入 token 数',
  `tokens_out` INT NOT NULL DEFAULT 0 COMMENT '输出 token 数',
  `cost_fen` INT NOT NULL DEFAULT 0 COMMENT '估算成本（分）',
  `error_message` VARCHAR(512) NULL COMMENT '失败/降级原因（脱敏）',
  `retry_count` INT NOT NULL DEFAULT 0 COMMENT '重试次数',
  `idempotency_key` VARCHAR(191) NOT NULL COMMENT '幂等键（唯一）',
  `requested_by` CHAR(26) NULL COMMENT '发起用户 ID',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  `started_at` DATETIME(3) NULL COMMENT '开始执行时间（UTC）',
  `finished_at` DATETIME(3) NULL COMMENT '结束时间（UTC）',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_generation_job_idempotency_key` (`idempotency_key`),
  KEY `idx_generation_job_scope_created` (`scope_type`, `scope_id`, `created_at`),
  KEY `idx_generation_job_status` (`status`),
  KEY `idx_generation_job_advice` (`advice_id`),
  CONSTRAINT `chk_generation_job_scope_type` CHECK (`scope_type` IN ('merchant', 'city', 'platform')),
  CONSTRAINT `chk_generation_job_assistant_type` CHECK (`assistant_type` IN ('material', 'business', 'city', 'knowledge')),
  CONSTRAINT `chk_generation_job_status` CHECK (`status` IN ('queued', 'running', 'succeeded', 'failed', 'degraded')),
  CONSTRAINT `chk_generation_job_usage` CHECK (`tokens_in` >= 0 AND `tokens_out` >= 0 AND `cost_fen` >= 0 AND `retry_count` >= 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AI 生成任务（幂等键唯一；状态 queued/running/succeeded/failed/degraded）';

CREATE TABLE `ai_advice` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `scope_type` VARCHAR(16) NOT NULL COMMENT '作用域类型：merchant/city/platform',
  `scope_id` CHAR(26) NOT NULL COMMENT '作用域 ID',
  `assistant_type` VARCHAR(16) NOT NULL COMMENT '助手类型：material/business/city/knowledge',
  `task_type` VARCHAR(64) NOT NULL COMMENT '任务类型（规范全名）',
  `input_refs_json` JSON NULL COMMENT '输入引用',
  `output_json` JSON NOT NULL COMMENT '结构化输出（必含 evidence 与 uncertainty_note；降级时含 degraded=true 与 notice）',
  `evidence_window_json` JSON NULL COMMENT '证据窗口 {window_start, window_end, sample_size}',
  `provider` VARCHAR(32) NULL COMMENT 'AI 提供方',
  `model_ref` VARCHAR(128) NULL COMMENT '模型引用',
  `status` VARCHAR(16) NOT NULL DEFAULT 'generated' COMMENT '建议状态：generated/approved/rejected/expired/failed',
  `approved_by` CHAR(26) NULL COMMENT '审批人用户 ID',
  `approved_at` DATETIME(3) NULL COMMENT '审批通过时间（UTC）',
  `reject_reason` VARCHAR(512) NULL COMMENT '拒绝原因',
  `feedback_json` JSON NULL COMMENT '人工反馈 {adopted, effect_note, rating, submitted_by, submitted_at}',
  `generation_job_id` CHAR(26) NULL COMMENT '来源生成任务 ID',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  KEY `idx_ai_advice_scope_created` (`scope_type`, `scope_id`, `created_at`),
  KEY `idx_ai_advice_assistant_status` (`assistant_type`, `status`),
  KEY `idx_ai_advice_generation_job` (`generation_job_id`),
  CONSTRAINT `fk_ai_advice_generation_job` FOREIGN KEY (`generation_job_id`) REFERENCES `generation_job` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `chk_ai_advice_scope_type` CHECK (`scope_type` IN ('merchant', 'city', 'platform')),
  CONSTRAINT `chk_ai_advice_assistant_type` CHECK (`assistant_type` IN ('material', 'business', 'city', 'knowledge')),
  CONSTRAINT `chk_ai_advice_status` CHECK (`status` IN ('generated', 'approved', 'rejected', 'expired', 'failed'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AI 建议（人工审批与反馈留痕；不直接修改业务数据）';

CREATE TABLE `knowledge_entry` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `platform_id` CHAR(26) NULL COMMENT '平台 ID',
  `source_advice_id` CHAR(26) NULL COMMENT '来源 AI 建议 ID（可空）',
  `category` VARCHAR(64) NOT NULL COMMENT '分类',
  `title` VARCHAR(200) NOT NULL COMMENT '标题',
  `content_md` MEDIUMTEXT NOT NULL COMMENT '正文（Markdown；跨商户聚合脱敏）',
  `tags_json` JSON NULL COMMENT '标签数组',
  `evidence_json` JSON NULL COMMENT '证据/来源（聚合口径）',
  `status` VARCHAR(16) NOT NULL DEFAULT 'draft' COMMENT '状态：draft/pending_review/published/archived',
  `reviewed_by` CHAR(26) NULL COMMENT '审核人用户 ID',
  `reviewed_at` DATETIME(3) NULL COMMENT '审核时间（UTC）',
  `published_at` DATETIME(3) NULL COMMENT '发布时间（UTC）',
  `version` INT NOT NULL DEFAULT 1 COMMENT '版本号',
  `created_by` CHAR(26) NULL COMMENT '创建人用户 ID',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`),
  KEY `idx_knowledge_entry_status_category` (`status`, `category`, `created_at`),
  KEY `idx_knowledge_entry_platform` (`platform_id`),
  CONSTRAINT `chk_knowledge_entry_status` CHECK (`status` IN ('draft', 'pending_review', 'published', 'archived')),
  CONSTRAINT `chk_knowledge_entry_version` CHECK (`version` >= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='知识条目（draft/pending_review/published/archived；跨商户聚合脱敏）';
