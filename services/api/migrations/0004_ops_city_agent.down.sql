-- 0004_ops_city_agent 回滚：恢复 business_session 商户复合外键，并删除 T14 五张表。
ALTER TABLE `business_session`
  DROP FOREIGN KEY `fk_business_session_city`,
  DROP FOREIGN KEY `fk_business_session_merchant`;
ALTER TABLE `business_session`
  ADD CONSTRAINT `fk_business_session_merchant_city` FOREIGN KEY (`merchant_id`, `city_id`) REFERENCES `merchant` (`id`, `city_id`) ON DELETE RESTRICT ON UPDATE RESTRICT;

SET FOREIGN_KEY_CHECKS = 0;
DROP TABLE IF EXISTS `service_ticket`;
DROP TABLE IF EXISTS `inspection_record`;
DROP TABLE IF EXISTS `training_task`;
DROP TABLE IF EXISTS `operating_template`;
DROP TABLE IF EXISTS `agent_onboarding_lead`;
SET FOREIGN_KEY_CHECKS = 1;
