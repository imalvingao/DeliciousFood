-- 0001_bootstrap：T01 迁移工具链引导（仅验证 golang-migrate up/down/up 可重复执行）。
-- 业务表迁移由后续任务按编号顺延新增（如 0002_platform_org_auth 等），禁止修改本文件。
CREATE TABLE `bootstrap_marker` (
  `id` CHAR(26) NOT NULL COMMENT '主键（ULID）',
  `bootstrapped_at` DATETIME(3) NOT NULL COMMENT '初始化时间（UTC）',
  `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间（UTC）',
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间（UTC）',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='迁移工具链引导标记表（T01）';
