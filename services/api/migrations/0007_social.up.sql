-- 0007_social：内容与社交域（T11）——media_asset、content_post、moderation_case、co_creation_idea、
-- idea_vote、idea_comment、review、reaction、share_event、event_log。
-- 依据：架构 v0.1 §2.2 C 组 / §4.4 / §4.7 / §4.8 与 I74-89 已确认口径；独立编号迁移，不修改 0001–0006。
-- 说明：
--   * event_log 归属 T11（0005 未创建）；列与 T09/T10 既有写入（trade.AppendEventLog）保持兼容，
--     event_type 不设封闭 CHECK，以容纳后续业务事件类型。
--   * share_event.user_ref / event_log.user_ref 仅存哈希后的用户引用，不存原始 openid 等外部主体标识。
--   * reaction.type 兼容 API 枚举（like/useful）与架构草案命名（helpful）；content_post.type 以 OpenAPI
--     ContentPostType 枚举（announcement/dish_story/event/note/video）为准。
--   * moderation_case.status 沿用架构草案（open/upheld/rejected/appealed/resolved），在 DTO 层映射为
--     OpenAPI ModerationCaseStatus（open/resolved/appealed/closed）。
--   * co_creation_idea.status 沿用架构草案（submitted/under_review/accepted/rejected/trial/launched/archived），
--     在 DTO 层将 under_review 映射为 OpenAPI CoCreationIdeaStatus 的 voting。

CREATE TABLE `media_asset` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `owner_user_id` CHAR(26) NOT NULL COMMENT '上传人用户 ID',
  `merchant_id` CHAR(26) NULL COMMENT '所属商户 ID（可空）',
  `city_id` CHAR(26) NULL COMMENT '所属城市 ID（可空）',
  `session_id` CHAR(26) NULL COMMENT '关联营业场次 ID（可空）',
  `kind` VARCHAR(16) NOT NULL DEFAULT 'image' COMMENT '媒体类型：image/video',
  `storage_key` VARCHAR(255) NOT NULL COMMENT '对象存储 Key（唯一）',
  `mime` VARCHAR(128) NOT NULL COMMENT 'MIME 类型',
  `size_bytes` BIGINT NOT NULL DEFAULT 0 COMMENT '声明/校验后的文件大小（字节）',
  `sha256` CHAR(64) NULL COMMENT '对象内容 SHA-256 十六进制（complete 校验后写入）',
  `width` INT NULL COMMENT '图片/视频宽度（像素，可空）',
  `height` INT NULL COMMENT '图片/视频高度（像素，可空）',
  `status` VARCHAR(16) NOT NULL DEFAULT 'uploading' COMMENT '状态：uploading/ready/rejected/deleted',
  `moderation_status` VARCHAR(16) NOT NULL DEFAULT 'pending' COMMENT '审核状态：pending/approved/rejected',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_media_asset_storage_key` (`storage_key`),
  KEY `idx_media_asset_merchant_created` (`merchant_id`, `created_at`),
  KEY `idx_media_asset_owner_created` (`owner_user_id`, `created_at`),
  CONSTRAINT `fk_media_asset_owner` FOREIGN KEY (`owner_user_id`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_media_asset_merchant` FOREIGN KEY (`merchant_id`) REFERENCES `merchant` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_media_asset_city` FOREIGN KEY (`city_id`) REFERENCES `city` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_media_asset_session` FOREIGN KEY (`session_id`) REFERENCES `business_session` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `chk_media_asset_kind` CHECK (`kind` IN ('image', 'video')),
  CONSTRAINT `chk_media_asset_status` CHECK (`status` IN ('uploading', 'ready', 'rejected', 'deleted')),
  CONSTRAINT `chk_media_asset_moderation_status` CHECK (`moderation_status` IN ('pending', 'approved', 'rejected')),
  CONSTRAINT `chk_media_asset_size` CHECK (`size_bytes` >= 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='媒体资产（签名直传 + complete 校验）';

CREATE TABLE `content_post` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `merchant_id` CHAR(26) NOT NULL COMMENT '商户 ID',
  `city_id` CHAR(26) NULL COMMENT '城市 ID（发布时由商户城市快照）',
  `session_id` CHAR(26) NULL COMMENT '关联营业场次 ID（可空）',
  `author_id` CHAR(26) NOT NULL COMMENT '作者用户 ID',
  `type` VARCHAR(32) NOT NULL DEFAULT 'note' COMMENT '内容类型（OpenAPI ContentPostType）：announcement/dish_story/event/note/video',
  `title` VARCHAR(200) NOT NULL COMMENT '标题',
  `body` TEXT NULL COMMENT '正文',
  `media_ids_json` JSON NULL COMMENT '媒体 ID 列表（JSON 数组）',
  `tags_json` JSON NULL COMMENT '标签列表（JSON 数组）',
  `review_status` VARCHAR(16) NOT NULL DEFAULT 'draft' COMMENT '审核状态：draft/pending/approved/rejected/hidden',
  `context` VARCHAR(32) NOT NULL DEFAULT 'merchant_feed' COMMENT '展示上下文：merchant_feed/city_pool',
  `pinned` TINYINT(1) NOT NULL DEFAULT 0 COMMENT '是否置顶',
  `like_count` INT NOT NULL DEFAULT 0 COMMENT '点赞数（reaction 聚合）',
  `published_at` DATETIME(3) NULL COMMENT '发布时间（UTC）',
  `deleted_at` DATETIME(3) NULL COMMENT '软删除/下架时间（UTC）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  KEY `idx_content_post_merchant_status_published` (`merchant_id`, `review_status`, `published_at`),
  KEY `idx_content_post_city_published` (`city_id`, `published_at`),
  KEY `idx_content_post_author` (`author_id`, `created_at`),
  CONSTRAINT `fk_content_post_merchant` FOREIGN KEY (`merchant_id`) REFERENCES `merchant` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_content_post_city` FOREIGN KEY (`city_id`) REFERENCES `city` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_content_post_session` FOREIGN KEY (`session_id`) REFERENCES `business_session` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_content_post_author` FOREIGN KEY (`author_id`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `chk_content_post_type` CHECK (`type` IN ('announcement', 'dish_story', 'event', 'note', 'video')),
  CONSTRAINT `chk_content_post_review_status` CHECK (`review_status` IN ('draft', 'pending', 'approved', 'rejected', 'hidden')),
  CONSTRAINT `chk_content_post_context` CHECK (`context` IN ('merchant_feed', 'city_pool')),
  CONSTRAINT `chk_content_post_like_count` CHECK (`like_count` >= 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='商户内容/动态';

CREATE TABLE `moderation_case` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `target_type` VARCHAR(32) NOT NULL COMMENT '对象类型：content_post/review/comment/idea/media/distribution_task/user_report/merchant',
  `target_id` CHAR(26) NOT NULL COMMENT '对象 ID',
  `merchant_id` CHAR(26) NULL COMMENT '关联商户 ID（可空）',
  `city_id` CHAR(26) NULL COMMENT '关联城市 ID（可空）',
  `reporter_id` CHAR(26) NULL COMMENT '举报人用户 ID（可空：系统/审核发现）',
  `report_reason` VARCHAR(512) NULL COMMENT '举报/审核原因',
  `evidence_urls_json` JSON NULL COMMENT '举报证据 URL 列表（JSON 数组）',
  `source` VARCHAR(16) NOT NULL DEFAULT 'user_report' COMMENT '来源：user_report/auto/moderation',
  `status` VARCHAR(16) NOT NULL DEFAULT 'open' COMMENT '状态：open/upheld/rejected/appealed/resolved',
  `resolution` VARCHAR(16) NULL COMMENT '处理结论：uphold/reject/hide/restore',
  `handling_note` VARCHAR(1000) NULL COMMENT '处理说明',
  `handled_by` CHAR(26) NULL COMMENT '处理人用户 ID',
  `appeal_of` CHAR(26) NULL COMMENT '申诉对应的原工单 ID（申诉案例设置）',
  `appellant_id` CHAR(26) NULL COMMENT '申诉人用户 ID',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `resolved_at` DATETIME(3) NULL COMMENT '处理完成时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  KEY `idx_moderation_case_target` (`target_type`, `target_id`),
  KEY `idx_moderation_case_status_created` (`status`, `created_at`),
  KEY `idx_moderation_case_merchant` (`merchant_id`, `created_at`),
  KEY `idx_moderation_case_appeal_of` (`appeal_of`),
  CONSTRAINT `fk_moderation_case_merchant` FOREIGN KEY (`merchant_id`) REFERENCES `merchant` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_moderation_case_city` FOREIGN KEY (`city_id`) REFERENCES `city` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_moderation_case_reporter` FOREIGN KEY (`reporter_id`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_moderation_case_handler` FOREIGN KEY (`handled_by`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_moderation_case_appeal_of` FOREIGN KEY (`appeal_of`) REFERENCES `moderation_case` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_moderation_case_appellant` FOREIGN KEY (`appellant_id`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `chk_moderation_case_target_type` CHECK (`target_type` IN ('content_post', 'review', 'comment', 'idea', 'media', 'distribution_task', 'user_report', 'merchant')),
  CONSTRAINT `chk_moderation_case_source` CHECK (`source` IN ('user_report', 'auto', 'moderation')),
  CONSTRAINT `chk_moderation_case_status` CHECK (`status` IN ('open', 'upheld', 'rejected', 'appealed', 'resolved')),
  CONSTRAINT `chk_moderation_case_resolution` CHECK (`resolution` IS NULL OR `resolution` IN ('uphold', 'reject', 'hide', 'restore'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='内容审核工单（举报/审核/申诉，全程留痕）';

CREATE TABLE `co_creation_idea` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `merchant_id` CHAR(26) NOT NULL COMMENT '商户 ID',
  `city_id` CHAR(26) NOT NULL COMMENT '城市 ID',
  `user_id` CHAR(26) NOT NULL COMMENT '提议顾客用户 ID',
  `title` VARCHAR(200) NOT NULL COMMENT '提议标题',
  `description` TEXT NOT NULL COMMENT '提议描述',
  `status` VARCHAR(16) NOT NULL DEFAULT 'submitted' COMMENT '状态：submitted/under_review/accepted/rejected/trial/launched/archived',
  `reply_body` VARCHAR(2000) NULL COMMENT '商户回复',
  `replied_by` CHAR(26) NULL COMMENT '回复人用户 ID',
  `replied_at` DATETIME(3) NULL COMMENT '回复时间（UTC）',
  `accepted_at` DATETIME(3) NULL COMMENT '采纳时间（UTC）',
  `trial_note` VARCHAR(1000) NULL COMMENT '试做说明',
  `dish_id` CHAR(26) NULL COMMENT '上架关联菜品 ID（launched 时写入）',
  `naming_proposal` VARCHAR(200) NULL COMMENT '命名提议/最终命名',
  `naming_consent_record_json` JSON NULL COMMENT '命名同意记录（user_id/consent_at/consent_text_version/naming）',
  `progress_updates_json` JSON NULL COMMENT '进度更新列表（JSON 数组）',
  `vote_count` INT NOT NULL DEFAULT 0 COMMENT '投票数（idea_vote 聚合）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  KEY `idx_co_creation_idea_merchant_status_created` (`merchant_id`, `status`, `created_at`),
  KEY `idx_co_creation_idea_user_created` (`user_id`, `created_at`),
  KEY `idx_co_creation_idea_city` (`city_id`, `created_at`),
  CONSTRAINT `fk_co_creation_idea_merchant` FOREIGN KEY (`merchant_id`) REFERENCES `merchant` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_co_creation_idea_city` FOREIGN KEY (`city_id`) REFERENCES `city` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_co_creation_idea_user` FOREIGN KEY (`user_id`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_co_creation_idea_dish` FOREIGN KEY (`dish_id`) REFERENCES `dish` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_co_creation_idea_replier` FOREIGN KEY (`replied_by`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `chk_co_creation_idea_status` CHECK (`status` IN ('submitted', 'under_review', 'accepted', 'rejected', 'trial', 'launched', 'archived')),
  CONSTRAINT `chk_co_creation_idea_vote_count` CHECK (`vote_count` >= 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='顾客共创提议（生命周期与命名同意留痕）';

CREATE TABLE `idea_vote` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `idea_id` CHAR(26) NOT NULL COMMENT '共创提议 ID',
  `user_id` CHAR(26) NOT NULL COMMENT '投票用户 ID',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idea_vote_idea_user` (`idea_id`, `user_id`),
  KEY `idx_idea_vote_user` (`user_id`),
  CONSTRAINT `fk_idea_vote_idea` FOREIGN KEY (`idea_id`) REFERENCES `co_creation_idea` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_idea_vote_user` FOREIGN KEY (`user_id`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='共创提议投票（同一用户同一提议唯一）';

CREATE TABLE `idea_comment` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `idea_id` CHAR(26) NOT NULL COMMENT '共创提议 ID',
  `user_id` CHAR(26) NOT NULL COMMENT '评论用户 ID',
  `parent_id` CHAR(26) NULL COMMENT '父评论 ID（可空）',
  `content` VARCHAR(1000) NOT NULL COMMENT '评论内容',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  KEY `idx_idea_comment_idea_created` (`idea_id`, `created_at`),
  KEY `idx_idea_comment_user` (`user_id`),
  KEY `idx_idea_comment_parent` (`parent_id`),
  CONSTRAINT `fk_idea_comment_idea` FOREIGN KEY (`idea_id`) REFERENCES `co_creation_idea` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_idea_comment_user` FOREIGN KEY (`user_id`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_idea_comment_parent` FOREIGN KEY (`parent_id`) REFERENCES `idea_comment` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='共创提议评论';

CREATE TABLE `review` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `booking_id` CHAR(26) NOT NULL COMMENT '订单 ID（唯一：每单仅可评价一次）',
  `merchant_id` CHAR(26) NOT NULL COMMENT '商户 ID',
  `user_id` CHAR(26) NOT NULL COMMENT '评价用户 ID',
  `rating` TINYINT NOT NULL COMMENT '评分 1-5',
  `body` VARCHAR(2000) NULL COMMENT '评价正文',
  `media_ids_json` JSON NULL COMMENT '图片/媒体 ID 列表（JSON 数组）',
  `status` VARCHAR(16) NOT NULL DEFAULT 'published' COMMENT '状态：published/pending/hidden',
  `reply_body` VARCHAR(1000) NULL COMMENT '商户回复',
  `replied_by` CHAR(26) NULL COMMENT '回复人用户 ID',
  `replied_at` DATETIME(3) NULL COMMENT '回复时间（UTC）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_review_booking` (`booking_id`),
  KEY `idx_review_merchant_status_created` (`merchant_id`, `status`, `created_at`),
  KEY `idx_review_user_created` (`user_id`, `created_at`),
  CONSTRAINT `fk_review_booking` FOREIGN KEY (`booking_id`) REFERENCES `booking` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_review_merchant` FOREIGN KEY (`merchant_id`) REFERENCES `merchant` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_review_user` FOREIGN KEY (`user_id`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_review_replier` FOREIGN KEY (`replied_by`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `chk_review_rating` CHECK (`rating` >= 1 AND `rating` <= 5),
  CONSTRAINT `chk_review_status` CHECK (`status` IN ('published', 'pending', 'hidden'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='商户评价（仅本人已核销订单可评价，单订单唯一）';

CREATE TABLE `reaction` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `target_type` VARCHAR(16) NOT NULL COMMENT '对象类型：content_post/review/idea/dish',
  `target_id` CHAR(26) NOT NULL COMMENT '对象 ID',
  `merchant_id` CHAR(26) NOT NULL COMMENT '关联商户 ID',
  `user_id` CHAR(26) NOT NULL COMMENT '用户 ID',
  `type` VARCHAR(16) NOT NULL DEFAULT 'like' COMMENT '反应类型：like/useful（兼容 helpful）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_reaction_target_user_type` (`target_type`, `target_id`, `user_id`, `type`),
  KEY `idx_reaction_target_type` (`target_type`, `target_id`),
  KEY `idx_reaction_user` (`user_id`, `created_at`),
  KEY `idx_reaction_merchant` (`merchant_id`),
  CONSTRAINT `fk_reaction_merchant` FOREIGN KEY (`merchant_id`) REFERENCES `merchant` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `fk_reaction_user` FOREIGN KEY (`user_id`) REFERENCES `user` (`id`) ON DELETE RESTRICT ON UPDATE RESTRICT,
  CONSTRAINT `chk_reaction_target_type` CHECK (`target_type` IN ('content_post', 'review', 'idea', 'dish')),
  CONSTRAINT `chk_reaction_type` CHECK (`type` IN ('like', 'useful', 'helpful'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='内容/评价/提议/菜品反应（点赞/有用）';

CREATE TABLE `share_event` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `platform_id` VARCHAR(26) NULL COMMENT '平台 ID',
  `city_id` VARCHAR(26) NULL COMMENT '城市 ID',
  `merchant_id` VARCHAR(26) NULL COMMENT '商户 ID',
  `channel_id` VARCHAR(26) NULL COMMENT '渠道 ID',
  `session_id` VARCHAR(26) NULL COMMENT '营业场次 ID（可空）',
  `user_ref` VARCHAR(64) NOT NULL COMMENT '用户引用（哈希后的分享人/访客标识，不存原始 openid）',
  `source` VARCHAR(32) NOT NULL COMMENT '来源（share_card/share_link/poster 等）',
  `event_type` VARCHAR(64) NOT NULL COMMENT '事件类型：share_card_view/landing/click/share_created/convert',
  `share_token` VARCHAR(1024) NULL COMMENT '签名分享令牌（可空）',
  `target_type` VARCHAR(32) NULL COMMENT '归因对象类型（content/post/ dish 等，可空）',
  `target_id` VARCHAR(64) NULL COMMENT '归因对象 ID（可空）',
  `occurred_at` DATETIME(3) NOT NULL COMMENT '事件发生时间（UTC）',
  `dedup_key` VARCHAR(255) NOT NULL COMMENT '事件去重键（唯一）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_share_event_dedup_key` (`dedup_key`),
  KEY `idx_share_event_merchant_occurred` (`merchant_id`, `occurred_at`),
  KEY `idx_share_event_city_occurred` (`city_id`, `occurred_at`),
  KEY `idx_share_event_session` (`session_id`, `occurred_at`),
  CONSTRAINT `chk_share_event_event_type` CHECK (`event_type` IN ('share_card_view', 'landing', 'click', 'share_created', 'convert'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='分享归因事件（dedup_key 幂等；user_ref 哈希）';

CREATE TABLE `event_log` (
  `id` CHAR(26) NOT NULL COMMENT 'ULID 主键',
  `platform_id` VARCHAR(26) NULL COMMENT '平台 ID',
  `city_id` VARCHAR(26) NULL COMMENT '城市 ID',
  `merchant_id` VARCHAR(26) NULL COMMENT '商户 ID',
  `channel_id` VARCHAR(26) NULL COMMENT '渠道 ID',
  `session_id` CHAR(26) NULL COMMENT '营业场次 ID',
  `user_ref` VARCHAR(64) NULL COMMENT '用户引用（哈希）',
  `source` VARCHAR(32) NOT NULL COMMENT '来源（system/user/share_card/...）',
  `event_type` VARCHAR(64) NOT NULL COMMENT '业务事件类型（不设封闭 CHECK，兼容交易/分享/共创/评价/分发等事件）',
  `properties_json` JSON NULL COMMENT '事件属性',
  `occurred_at` DATETIME(3) NOT NULL COMMENT '事件发生时间（UTC）',
  `dedup_key` VARCHAR(255) NULL COMMENT '事件去重键（唯一，允许多个 NULL）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event_log_dedup_key` (`dedup_key`),
  KEY `idx_event_log_merchant_type_occurred` (`merchant_id`, `event_type`, `occurred_at`),
  KEY `idx_event_log_city_type_occurred` (`city_id`, `event_type`, `occurred_at`),
  KEY `idx_event_log_session` (`session_id`, `occurred_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='业务事件日志（dedup_key 幂等）';
