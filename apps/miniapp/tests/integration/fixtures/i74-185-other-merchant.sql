-- I74-185 E2E 夹具：为“错商户”核销拦截场景创建一个隔离的第二商户与 owner。
-- 前置：已执行 `go run ./cmd/seed --test` 创建 TEST_MERCHANT。
-- 幂等：全部按固定主键 + ON DUPLICATE KEY / NOT EXISTS 写入；仅用于隔离测试库。
-- 登录账号：TEST_other_merchant_owner / TEST_Customer#Passw0rd（复用 TEST_customer 的 bcrypt 测试哈希）。

SET @city_id := (
  SELECT city_id FROM merchant WHERE name = 'TEST_MERCHANT' ORDER BY created_at ASC LIMIT 1
);
SET @platform_id := (
  SELECT platform_id FROM merchant WHERE name = 'TEST_MERCHANT' ORDER BY created_at ASC LIMIT 1
);
SET @now := UTC_TIMESTAMP(3);

INSERT INTO user (id, status, display_name, created_at, updated_at)
VALUES ('01I74185OTHEROWNER00000001', 'active', 'TEST_其他商户老板', @now, @now)
ON DUPLICATE KEY UPDATE
  status = 'active', display_name = VALUES(display_name), updated_at = @now;

INSERT INTO user_identity
  (id, user_id, provider, app_id, external_subject, union_id, credential_json, created_at, updated_at)
VALUES (
  '01I74185OTHERIDENTITY00001',
  '01I74185OTHEROWNER00000001',
  'password',
  '',
  'TEST_other_merchant_owner',
  NULL,
  JSON_OBJECT(
    'algo', 'bcrypt',
    'cost', 12,
    'password_hash', '$2a$12$VIQMdRtZWqte2fbVLeQLBubvKGfSucNo8RsFIBwk8fggoy5.Hh/Em'
  ),
  @now,
  @now
)
ON DUPLICATE KEY UPDATE
  user_id = VALUES(user_id), credential_json = VALUES(credential_json), updated_at = @now;

INSERT INTO merchant
  (id, platform_id, city_id, owner_user_id, name, category, description, address, status, onboarded_at, created_at, updated_at)
VALUES (
  '01I74185OTHERMERCHANT00001',
  @platform_id,
  @city_id,
  '01I74185OTHEROWNER00000001',
  'TEST_OTHER_MERCHANT',
  'TEST_夜宵',
  'TEST_I74_185 错商户隔离夹具',
  'TEST_其他路 2 号',
  'active',
  @now,
  @now,
  @now
)
ON DUPLICATE KEY UPDATE
  owner_user_id = VALUES(owner_user_id), city_id = VALUES(city_id), platform_id = VALUES(platform_id),
  name = VALUES(name), status = 'active', updated_at = @now;

INSERT INTO role_grant
  (id, user_id, role, scope_type, scope_id, status, permissions_json, granted_by, granted_at, created_at, updated_at)
SELECT
  '01I74185OTHERGRANT00000001',
  '01I74185OTHEROWNER00000001',
  'merchant_owner',
  'merchant',
  '01I74185OTHERMERCHANT00001',
  'active',
  JSON_ARRAY('session.edit', 'trade.redeem', 'content.publish'),
  '01I74185OTHEROWNER00000001',
  @now,
  @now,
  @now
WHERE NOT EXISTS (
  SELECT 1 FROM role_grant
  WHERE active_key = '01I74185OTHEROWNER00000001:merchant_owner:merchant:01I74185OTHERMERCHANT00001'
);
