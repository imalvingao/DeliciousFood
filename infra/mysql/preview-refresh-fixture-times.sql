-- 本地验收预览夹具场次/时段时间刷新（I74-182）
-- 目的：让 TEST_ 夹具场次在 24h 预览 TTL 内始终处于“当前营业日且未开始”，可持续预约验收。
-- 约束：只更新两个固定夹具场次（TEST_主流程夜宵场 / TEST_地点变更夜宵场）及其固定时段的时间窗与场次日期；
--       不修改菜单菜品、库存/售罄、订单、评价、共创、账单等业务数据；不涉及生产数据。
-- 由预览 compose 的 fixture-refresh 容器周期性执行（默认每 15 分钟）。

SET @merchant_id := (
  SELECT id FROM merchant WHERE name = 'TEST_MERCHANT' ORDER BY created_at ASC LIMIT 1
);
SET @now := UTC_TIMESTAMP(3);
SET @day := DATE(DATE_SUB(CONVERT_TZ(@now, '+00:00', '+08:00'), INTERVAL 6 HOUR));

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

UPDATE business_session
SET day = @day,
    start_at = @start,
    end_at = @end,
    status = 'published',
    cancelled_at = NULL,
    cancel_reason = NULL,
    updated_at = @now
WHERE id = '01JT12MAINSESS000000000000'
  AND merchant_id = @merchant_id;

UPDATE business_session
SET day = @day,
    start_at = @chg_start,
    end_at = @chg_end,
    status = 'published',
    cancelled_at = NULL,
    cancel_reason = NULL,
    updated_at = @now
WHERE id = '01JT12CHGSESS0000000000000'
  AND merchant_id = @merchant_id;

UPDATE time_slot
SET start_time = @slot1_start, end_time = @slot1_end, updated_at = @now
WHERE id = '01JT12SLOTMAIN100000000000' AND merchant_id = @merchant_id;

UPDATE time_slot
SET start_time = @slot2_start, end_time = @slot2_end, updated_at = @now
WHERE id = '01JT12SLOTMAINFULL00000000' AND merchant_id = @merchant_id;

UPDATE time_slot
SET start_time = DATE_ADD(@start, INTERVAL 60 MINUTE),
    end_time = DATE_ADD(@start, INTERVAL 110 MINUTE),
    updated_at = @now
WHERE id = '01JT12SLOTMAINRACE10000000' AND merchant_id = @merchant_id;

UPDATE time_slot
SET start_time = DATE_ADD(@start, INTERVAL 150 MINUTE),
    end_time = DATE_ADD(@start, INTERVAL 175 MINUTE),
    updated_at = @now
WHERE id = '01JT12SLOTMAINRACE20000000' AND merchant_id = @merchant_id;

UPDATE time_slot
SET start_time = @chg_slot1_start, end_time = @chg_slot1_end, updated_at = @now
WHERE id = '01JT12SLOTCHG1000000000000' AND merchant_id = @merchant_id;

UPDATE time_slot
SET start_time = @chg_slot2_start, end_time = @chg_slot2_end, updated_at = @now
WHERE id = '01JT12SLOTCHG2000000000000' AND merchant_id = @merchant_id;
