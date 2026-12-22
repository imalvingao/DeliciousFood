-- 0005_bookings_payments_worker 回滚：按依赖逆序删除 T10 八张表。
SET FOREIGN_KEY_CHECKS = 0;
DROP TABLE IF EXISTS `outbox_task`;
DROP TABLE IF EXISTS `idempotency_record`;
DROP TABLE IF EXISTS `reconcile_case`;
DROP TABLE IF EXISTS `refund`;
DROP TABLE IF EXISTS `payment`;
DROP TABLE IF EXISTS `redemption`;
DROP TABLE IF EXISTS `booking_item`;
DROP TABLE IF EXISTS `booking`;
SET FOREIGN_KEY_CHECKS = 1;
