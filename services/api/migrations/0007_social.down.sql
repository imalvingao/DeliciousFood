-- 0007_social 回滚：按依赖逆序删除 T11 十张表（子表在前；moderation_case 自引用随表删除）。
SET FOREIGN_KEY_CHECKS = 0;
DROP TABLE IF EXISTS `idea_comment`;
DROP TABLE IF EXISTS `idea_vote`;
DROP TABLE IF EXISTS `reaction`;
DROP TABLE IF EXISTS `review`;
DROP TABLE IF EXISTS `moderation_case`;
DROP TABLE IF EXISTS `share_event`;
DROP TABLE IF EXISTS `event_log`;
DROP TABLE IF EXISTS `content_post`;
DROP TABLE IF EXISTS `co_creation_idea`;
DROP TABLE IF EXISTS `media_asset`;
SET FOREIGN_KEY_CHECKS = 1;
