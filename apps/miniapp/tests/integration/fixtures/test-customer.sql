-- T08 集成测试顾客夹具（TEST_ 前缀，仅用于隔离测试库，如 deliciousfood_t08_test）。
-- 背景：cmd/seed --test 目前只创建 TEST_platform_admin 与 TEST_merchant_owner；
-- T08 顾客端登录/个人中心集成测试需要 TEST_customer / TEST_Customer#Passw0rd。
-- 幂等：按 password + external_subject='TEST_customer' 判重；不修改服务端种子实现。
INSERT INTO user (id, status, display_name, created_at, updated_at)
SELECT '01JT08TESTCUSTOMER00000001', 'active', '测试顾客', NOW(3), NOW(3)
WHERE NOT EXISTS (
  SELECT 1
  FROM user_identity
  WHERE provider = 'password'
    AND app_id = ''
    AND external_subject = 'TEST_customer'
);

INSERT INTO user_identity
  (id, user_id, provider, app_id, external_subject, union_id, credential_json, created_at, updated_at)
SELECT
  '01JT08TESTCUSTIDENTITY0001',
  u.id,
  'password',
  '',
  'TEST_customer',
  NULL,
  JSON_OBJECT(
    'algo', 'bcrypt',
    'cost', 12,
    'password_hash', '$2a$12$VIQMdRtZWqte2fbVLeQLBubvKGfSucNo8RsFIBwk8fggoy5.Hh/Em'
  ),
  NOW(3),
  NOW(3)
FROM user u
WHERE u.id = '01JT08TESTCUSTOMER00000001'
  AND NOT EXISTS (
    SELECT 1
    FROM user_identity
    WHERE provider = 'password'
      AND app_id = ''
      AND external_subject = 'TEST_customer'
  );
