-- T12 顾客端全流程集成测试夹具（TEST_ 前缀；仅用于隔离测试库 deliciousfood_t12_test）。
-- 前置：已执行 `go run ./cmd/seed --test` 创建 TEST_MERCHANT，且已导入 test-customer.sql 创建 TEST_customer。
-- 说明：不修改服务端实现与种子；所有时间按运行时刻动态生成，保证场次处于当前营业日且未开始，可重复执行。
-- 场次规则快照使用可辨识的 TEST_ 文案，用于验证规则确认页/订单详情与后端 rule_snapshot 一致。

SET @merchant_id := (
  SELECT id FROM merchant WHERE name = 'TEST_MERCHANT' ORDER BY created_at ASC LIMIT 1
);
SET @city_id := (SELECT city_id FROM merchant WHERE id = @merchant_id);
SET @now := UTC_TIMESTAMP(3);
SET @start := DATE_ADD(@now, INTERVAL 2 HOUR);
SET @end := DATE_ADD(@start, INTERVAL 3 HOUR);
SET @slot1_start := DATE_ADD(@start, INTERVAL 15 MINUTE);
SET @slot1_end := DATE_ADD(@slot1_start, INTERVAL 90 MINUTE);
SET @slot2_start := DATE_ADD(@start, INTERVAL 120 MINUTE);
SET @slot2_end := DATE_ADD(@slot2_start, INTERVAL 60 MINUTE);
SET @chg_start := DATE_ADD(@now, INTERVAL 150 MINUTE);
SET @chg_end := DATE_ADD(@chg_start, INTERVAL 3 HOUR);
SET @chg_slot1_start := DATE_ADD(@chg_start, INTERVAL 15 MINUTE);
SET @chg_slot1_end := DATE_ADD(@chg_slot1_start, INTERVAL 90 MINUTE);
SET @chg_slot2_start := DATE_ADD(@chg_start, INTERVAL 120 MINUTE);
SET @chg_slot2_end := DATE_ADD(@chg_slot2_start, INTERVAL 60 MINUTE);
SET @day := DATE(DATE_SUB(CONVERT_TZ(@now, '+00:00', '+08:00'), INTERVAL 6 HOUR));

UPDATE merchant
SET category = 'TEST_夜宵',
    description = 'TEST_商户简介：深夜食堂与共创菜单',
    address = 'TEST_测试路 1 号',
    updated_at = @now
WHERE id = @merchant_id;

-- 菜品库
INSERT INTO dish (id, merchant_id, name, description, category, price_fen, status, created_at, updated_at)
VALUES
  ('01JT12DISHMAIN100000000000', @merchant_id, 'TEST_招牌烤串', 'TEST_招牌菜品', '烧烤', 8800, 'active', @now, @now),
  ('01JT12DISHMAIN200000000000', @merchant_id, 'TEST_限量糖水', 'TEST_限量售罄菜品', '甜品', 4800, 'active', @now, @now),
  ('01JT12DISHMAIN300000000000', @merchant_id, 'TEST_限量供应', 'TEST_限量库存菜品', '烧烤', 3800, 'active', @now, @now),
  ('01JT12DISHCHG1000000000000', @merchant_id, 'TEST_变更场菜品', 'TEST_地点变更场次菜品', '主食', 6800, 'active', @now, @now)
ON DUPLICATE KEY UPDATE
  merchant_id = VALUES(merchant_id), name = VALUES(name), description = VALUES(description),
  category = VALUES(category), price_fen = VALUES(price_fen), status = 'active', updated_at = @now;

-- 营业场次：主流程场次 + 地点变更场次
INSERT INTO business_session
  (id, merchant_id, city_id, day, title, start_at, end_at, address, status, note, rule_snapshot_json, published_at, version, created_at, updated_at)
VALUES
  ('01JT12MAINSESS000000000000', @merchant_id, @city_id, @day, 'TEST_主流程夜宵场', @start, @end, 'TEST_初始地点 A 座',
   'published', 'TEST_主流程场次', JSON_OBJECT(
     'deposit_ratio_bp', 2000,
     'cancel_cutoff_hours', 0,
     'refund_policy_text', 'TEST_开席前通过小程序通知商户取消并通知到商户的，全额退还订金。',
     'missed_policy_text', 'TEST_开席后未到店（爽约）的，订金不予退还。',
     'rule_version', 'v1'
   ), @now, 0, @now, @now),
  ('01JT12CHGSESS0000000000000', @merchant_id, @city_id, @day, 'TEST_地点变更夜宵场', @chg_start, @chg_end, 'TEST_初始地点 B 座',
   'published', 'TEST_地点变更场次', JSON_OBJECT(
     'deposit_ratio_bp', 3000,
     'cancel_cutoff_hours', 2,
     'refund_policy_text', 'TEST_变更场规则：开席前通知取消全额退还订金。',
     'missed_policy_text', 'TEST_变更场规则：爽约订金不予退还。',
     'rule_version', 'v1'
   ), @now, 0, @now, @now)
ON DUPLICATE KEY UPDATE
  merchant_id = VALUES(merchant_id), city_id = VALUES(city_id), day = VALUES(day), title = VALUES(title),
  start_at = VALUES(start_at), end_at = VALUES(end_at), address = VALUES(address), status = 'published',
  note = VALUES(note), rule_snapshot_json = VALUES(rule_snapshot_json), published_at = VALUES(published_at),
  cancelled_at = NULL, cancel_reason = NULL, updated_at = @now;

-- 场次菜单项：可售、售罄（容量 1 已售 1）
INSERT INTO session_menu_item
  (id, session_id, merchant_id, dish_id, name_snapshot, description_snapshot, price_fen, capacity, sold_qty, is_sold_out, status, sort_order, created_at, updated_at)
VALUES
  ('01JT12MENUMAIN100000000000', '01JT12MAINSESS000000000000', @merchant_id, '01JT12DISHMAIN100000000000',
   'TEST_招牌烤串', 'TEST_招牌菜品', 8800, 100000, 5, 0, 'active', 1, @now, @now),
  ('01JT12MENUMAIN200000000000', '01JT12MAINSESS000000000000', @merchant_id, '01JT12DISHMAIN200000000000',
   'TEST_限量糖水', 'TEST_限量售罄菜品', 4800, 1, 1, 1, 'active', 2, @now, @now),
  ('01JT12MENUMAIN300000000000', '01JT12MAINSESS000000000000', @merchant_id, '01JT12DISHMAIN300000000000',
   'TEST_限量供应', 'TEST_限量库存菜品', 3800, 1, 0, 0, 'active', 3, @now, @now),
  ('01JT12MENUCHG1000000000000', '01JT12CHGSESS0000000000000', @merchant_id, '01JT12DISHCHG1000000000000',
   'TEST_变更场菜品', 'TEST_地点变更场次菜品', 6800, 100000, 5, 0, 'active', 1, @now, @now)
ON DUPLICATE KEY UPDATE
  session_id = VALUES(session_id), merchant_id = VALUES(merchant_id), dish_id = VALUES(dish_id),
  name_snapshot = VALUES(name_snapshot), description_snapshot = VALUES(description_snapshot),
  price_fen = VALUES(price_fen), capacity = VALUES(capacity), sold_qty = VALUES(sold_qty),
  is_sold_out = VALUES(is_sold_out), status = 'active', sort_order = VALUES(sort_order), updated_at = @now;

-- 时段：主流程场次含可售与已满（容量 1 已预留 1）；变更场次含两个可售时段
INSERT INTO time_slot
  (id, session_id, merchant_id, start_time, end_time, capacity, reserved_qty, status, created_at, updated_at)
VALUES
  ('01JT12SLOTMAIN100000000000', '01JT12MAINSESS000000000000', @merchant_id, @slot1_start, @slot1_end, 100000, 0, 'active', @now, @now),
  ('01JT12SLOTMAINFULL00000000', '01JT12MAINSESS000000000000', @merchant_id, @slot2_start, @slot2_end, 1, 1, 'full', @now, @now),
  ('01JT12SLOTMAINRACE10000000', '01JT12MAINSESS000000000000', @merchant_id,
   DATE_ADD(@start, INTERVAL 60 MINUTE), DATE_ADD(@start, INTERVAL 110 MINUTE), 1, 0, 'active', @now, @now),
  ('01JT12SLOTMAINRACE20000000', '01JT12MAINSESS000000000000', @merchant_id,
   DATE_ADD(@start, INTERVAL 150 MINUTE), DATE_ADD(@start, INTERVAL 175 MINUTE), 1, 0, 'active', @now, @now),
  ('01JT12SLOTCHG1000000000000', '01JT12CHGSESS0000000000000', @merchant_id, @chg_slot1_start, @chg_slot1_end, 100000, 0, 'active', @now, @now),
  ('01JT12SLOTCHG2000000000000', '01JT12CHGSESS0000000000000', @merchant_id, @chg_slot2_start, @chg_slot2_end, 100000, 0, 'active', @now, @now)
ON DUPLICATE KEY UPDATE
  session_id = VALUES(session_id), merchant_id = VALUES(merchant_id),
  start_time = VALUES(start_time), end_time = VALUES(end_time),
  capacity = VALUES(capacity), status = VALUES(status), updated_at = @now;

-- 竞态测试时段每次导入重置为可售（仅用于验证下单时后端返回 SLOT_FULL 的错误展示）
UPDATE time_slot
SET reserved_qty = 0, status = 'active', updated_at = @now
WHERE id IN ('01JT12SLOTMAINRACE10000000', '01JT12SLOTMAINRACE20000000');

-- 输出关键 ID，供测试断言与人工排查（不包含任何口令）
SELECT @merchant_id AS merchant_id, @city_id AS city_id,
       '01JT12MAINSESS000000000000' AS main_session_id,
       '01JT12CHGSESS0000000000000' AS change_session_id;
