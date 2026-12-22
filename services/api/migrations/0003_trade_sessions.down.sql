-- 0003_trade_sessions 回滚：按依赖逆序删除 T09 四张表。
SET FOREIGN_KEY_CHECKS = 0;
DROP TABLE IF EXISTS `time_slot`;
DROP TABLE IF EXISTS `session_menu_item`;
DROP TABLE IF EXISTS `business_session`;
DROP TABLE IF EXISTS `dish`;
SET FOREIGN_KEY_CHECKS = 1;
