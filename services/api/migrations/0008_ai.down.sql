-- 0008_ai 回滚：按依赖逆序删除 T20 三张 AI 表（ai_advice 外键引用 generation_job）。
SET FOREIGN_KEY_CHECKS = 0;
DROP TABLE IF EXISTS `knowledge_entry`;
DROP TABLE IF EXISTS `ai_advice`;
DROP TABLE IF EXISTS `generation_job`;
SET FOREIGN_KEY_CHECKS = 1;
