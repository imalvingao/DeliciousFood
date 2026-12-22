-- 0006_billing_agent_revenue 回滚：按依赖逆序删除 T15 四张表。
SET FOREIGN_KEY_CHECKS = 0;
DROP TABLE IF EXISTS `agent_revenue_ledger`;
DROP TABLE IF EXISTS `billing_adjustment`;
DROP TABLE IF EXISTS `service_day_bill`;
DROP TABLE IF EXISTS `tariff_version`;
SET FOREIGN_KEY_CHECKS = 1;
