-- 0009_channel 回滚：按依赖逆序删除 T18 四张表（子表在前）。
SET FOREIGN_KEY_CHECKS = 0;
DROP TABLE IF EXISTS `distribution_task`;
DROP TABLE IF EXISTS `content_license`;
DROP TABLE IF EXISTS `channel_account`;
DROP TABLE IF EXISTS `channel`;
SET FOREIGN_KEY_CHECKS = 1;
