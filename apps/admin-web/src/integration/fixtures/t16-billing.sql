-- T16 集成测试账单夹具（仅用于隔离测试库，如 deliciousfood_i7494_e2e）。
-- 背景：T15 每日账单由 worker 按“有效营业日”自动生成，HTTP API 不提供建账接口；
-- 为在真实 Go API 上验证账单列表/详情、人工调整、确认、标记已支付与代理收益账本，
-- 本夹具为 cmd/seed --test 创建的 TEST_MERCHANT 准备 3 条不同营业日的 pending 账单（660 分）。
-- 幂等：每次导入会先清理该商户在夹具营业日上的 T16 账单、调整单与账本，再重新插入；
-- 需在运行 apps/admin-web 真实后端集成测试前导入（见 README 的“真实后端集成测试”）。
SET @merchant_id := (SELECT `id` FROM `merchant` WHERE `name` = 'TEST_MERCHANT' ORDER BY `created_at` ASC LIMIT 1);
SET @city_id := (SELECT `city_id` FROM `merchant` WHERE `id` = @merchant_id);
SET @platform_id := (SELECT `platform_id` FROM `merchant` WHERE `id` = @merchant_id);

-- HTTP 费率接口固定操作首个（生产）平台；TEST_MERCHANT 属于测试平台，因此夹具在测试平台
-- 预置同版本（v1）的 active 费率（660 分 / 2000 bp），供支付后代理收益记提按账单 tariff_version 取到费率。
INSERT INTO `tariff_version`
  (`id`, `platform_id`, `fee_type`, `version`, `amount_fen`, `ratio_bp`,
   `effective_from`, `effective_to`, `status`, `created_at`, `updated_at`)
SELECT '01JT16INTTARIFF00000000001', @platform_id, 'saas_day_fee', 1, 660, 2000,
       '2025-01-01 00:00:00.000', NULL, 'active', NOW(3), NOW(3)
WHERE @platform_id IS NOT NULL
ON DUPLICATE KEY UPDATE
  `amount_fen` = VALUES(`amount_fen`),
  `ratio_bp` = VALUES(`ratio_bp`),
  `effective_from` = VALUES(`effective_from`),
  `effective_to` = NULL,
  `status` = 'active',
  `updated_at` = NOW(3);
SET @tariff_version := 1;

DELETE l FROM `agent_revenue_ledger` l
JOIN `service_day_bill` b ON l.`bill_id` = b.`id`
WHERE b.`merchant_id` = @merchant_id
  AND b.`fee_type` = 'saas_day_fee'
  AND b.`business_day` IN ('2025-01-01', '2025-01-02', '2025-01-03');

DELETE a FROM `billing_adjustment` a
JOIN `service_day_bill` b ON a.`bill_id` = b.`id`
WHERE b.`merchant_id` = @merchant_id
  AND b.`fee_type` = 'saas_day_fee'
  AND b.`business_day` IN ('2025-01-01', '2025-01-02', '2025-01-03');

DELETE FROM `service_day_bill`
WHERE `merchant_id` = @merchant_id
  AND `fee_type` = 'saas_day_fee'
  AND `business_day` IN ('2025-01-01', '2025-01-02', '2025-01-03');

-- TEST_MERCHANT 与 TEST_CITY 属于 cmd/seed --test 创建的测试平台，而 HTTP 创建代理固定落在
-- 首个（生产）平台，无法通过公开接口在测试平台创建代理；因此夹具预置一个同平台代理，
-- 供集成测试通过真实接口验证“授予城市授权 → 绑定商户 → 支付入账”。每次导入重置其授权与绑定。
SET @platform_id := (SELECT `platform_id` FROM `merchant` WHERE `id` = @merchant_id);
SET @agent_id := '01JT16INTAGENT000000000001';

DELETE FROM `agent_revenue_ledger` WHERE `agent_id` = @agent_id;
DELETE FROM `merchant_agent_binding` WHERE `agent_id` = @agent_id;
UPDATE `merchant` SET `agent_id` = NULL, `updated_at` = NOW(3)
WHERE `id` = @merchant_id AND `agent_id` = @agent_id;
DELETE FROM `agent_city` WHERE `agent_id` = @agent_id;
DELETE FROM `agent` WHERE `id` = @agent_id;
INSERT INTO `agent` (`id`, `platform_id`, `name`, `status`, `created_at`, `updated_at`)
SELECT @agent_id, @platform_id, 'T16-INT-AGENT', 'active', NOW(3), NOW(3)
WHERE @merchant_id IS NOT NULL AND @platform_id IS NOT NULL;

INSERT INTO `service_day_bill`
  (`id`, `bill_no`, `merchant_id`, `city_id`, `business_day`, `fee_type`, `tariff_version`,
   `amount_fen`, `adjustment_fen`, `payable_fen`, `status`, `created_at`, `updated_at`)
SELECT '01JT16INTBILL0000000000001', 'T16-INT-BILL-ADJ', @merchant_id, @city_id, '2025-01-01',
       'saas_day_fee', @tariff_version, 660, 0, 660, 'pending', NOW(3), NOW(3)
WHERE @merchant_id IS NOT NULL;

INSERT INTO `service_day_bill`
  (`id`, `bill_no`, `merchant_id`, `city_id`, `business_day`, `fee_type`, `tariff_version`,
   `amount_fen`, `adjustment_fen`, `payable_fen`, `status`, `created_at`, `updated_at`)
SELECT '01JT16INTBILL0000000000002', 'T16-INT-BILL-PAY', @merchant_id, @city_id, '2025-01-02',
       'saas_day_fee', @tariff_version, 660, 0, 660, 'pending', NOW(3), NOW(3)
WHERE @merchant_id IS NOT NULL;

INSERT INTO `service_day_bill`
  (`id`, `bill_no`, `merchant_id`, `city_id`, `business_day`, `fee_type`, `tariff_version`,
   `amount_fen`, `adjustment_fen`, `payable_fen`, `status`, `created_at`, `updated_at`)
SELECT '01JT16INTBILL0000000000003', 'T16-INT-BILL-WAIVE', @merchant_id, @city_id, '2025-01-03',
       'saas_day_fee', @tariff_version, 660, 0, 660, 'pending', NOW(3), NOW(3)
WHERE @merchant_id IS NOT NULL;
