-- 0002_platform_org_auth 回滚：按依赖逆序删除 A 组全部逻辑表（触发器随表删除）。
SET FOREIGN_KEY_CHECKS = 0;
DROP TABLE IF EXISTS `audit_log`;
DROP TABLE IF EXISTS `pilot_whitelist`;
DROP TABLE IF EXISTS `feature_flag_history`;
DROP TABLE IF EXISTS `feature_flag`;
DROP TABLE IF EXISTS `merchant_agent_binding`;
DROP TABLE IF EXISTS `agent_city`;
DROP TABLE IF EXISTS `role_grant`;
DROP TABLE IF EXISTS `auth_session`;
DROP TABLE IF EXISTS `merchant_customer`;
DROP TABLE IF EXISTS `user_identity`;
DROP TABLE IF EXISTS `merchant`;
DROP TABLE IF EXISTS `agent`;
DROP TABLE IF EXISTS `city`;
DROP TABLE IF EXISTS `user`;
DROP TABLE IF EXISTS `platform`;
SET FOREIGN_KEY_CHECKS = 1;
