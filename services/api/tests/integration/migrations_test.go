// Package integration 包含跨模块/依赖真实 MySQL 的集成测试。
//
// 运行方式：
//
//	TEST_DATABASE_URL='user:pass@tcp(127.0.0.1:3306)/deliciousfood_test?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true' \
//	  go test ./tests/...
//
// 未设置 TEST_DATABASE_URL 时自动跳过（CI 中通过 MySQL service container 注入）。
package integration

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/config"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/testutil"
	"github.com/imalvingao/DeliciousFood/services/api/migrations"
)

// dGroupTables 是迁移 0004_ops_city_agent 落地的 §2.2 D 组全部 5 张逻辑表。
var dGroupTables = []string{
	"agent_onboarding_lead",
	"operating_template",
	"training_task",
	"inspection_record",
	"service_ticket",
}

// aGroupTables 是迁移 0002_platform_org_auth 落地的 §2.2 A 组全部 15 张逻辑表。
var aGroupTables = []string{
	"platform",
	"city",
	"user",
	"agent",
	"merchant",
	"user_identity",
	"merchant_customer",
	"auth_session",
	"role_grant",
	"agent_city",
	"merchant_agent_binding",
	"feature_flag",
	"feature_flag_history",
	"pilot_whitelist",
	"audit_log",
}

// openDB 每次新建连接（golang-migrate Close 会关闭底层连接）。
func openDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := config.NormalizeDSN(testutil.DatabaseURL())
	if dsn == "" {
		t.Skip("未设置 TEST_DATABASE_URL/DATABASE_URL，跳过迁移集成测试")
	}
	gdb, err := db.Open(dsn, db.DefaultOptions())
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	return gdb
}

func withMigrator(t *testing.T, fn func(m *db.Migrator)) {
	t.Helper()
	gdb := openDB(t)
	mig, err := db.NewMigrator(gdb, migrations.FS)
	if err != nil {
		t.Fatalf("构造迁移器失败: %v", err)
	}
	defer func() { _ = mig.Close() }()
	fn(mig)
}

func tableExists(t *testing.T, gdb *gorm.DB, name string) bool {
	t.Helper()
	var n int64
	if err := gdb.Raw(
		"SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = ?",
		name,
	).Scan(&n).Error; err != nil {
		t.Fatalf("查询表是否存在失败: %v", err)
	}
	return n > 0
}

func triggerExists(t *testing.T, gdb *gorm.DB, name string) bool {
	t.Helper()
	var n int64
	if err := gdb.Raw(
		"SELECT COUNT(*) FROM information_schema.triggers WHERE trigger_schema = DATABASE() AND trigger_name = ?",
		name,
	).Scan(&n).Error; err != nil {
		t.Fatalf("查询触发器是否存在失败: %v", err)
	}
	return n > 0
}

// resetSchema 将测试库全量回滚后再迁移到最新版本（仅用于需要干净基线的集成测试）。
// 注意：会删除测试库全部业务表，禁止指向生产库。
func resetSchema(t *testing.T) {
	t.Helper()
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Down(); err != nil {
			t.Fatalf("重置：down 失败: %v", err)
		}
		if err := m.Up(); err != nil {
			t.Fatalf("重置：up 失败: %v", err)
		}
	})
}

// TestMigrationsUpDownUpRepeatable 验证架构 §2.1/§7.1 要求：全量 up → 全量 down → 全量 up 可重复执行，
// 且 0002_platform_org_auth 的 A 组全部表/触发器随迁移建立与回滚。
func TestMigrationsUpDownUpRepeatable(t *testing.T) {
	// 清理任何遗留状态：全量回滚（无迁移记录时 ErrNoChange 被归一化为 nil）。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Down(); err != nil {
			t.Fatalf("预清理 down 失败: %v", err)
		}
	})

	t09Tables := []string{"dish", "business_session", "session_menu_item", "time_slot"}
	t10Tables := []string{"booking", "booking_item", "redemption", "payment", "refund", "reconcile_case", "idempotency_record", "outbox_task"}
	t15Tables := []string{"tariff_version", "service_day_bill", "billing_adjustment", "agent_revenue_ledger"}
	t11Tables := []string{"media_asset", "content_post", "moderation_case", "co_creation_idea", "idea_vote", "idea_comment", "review", "reaction", "share_event", "event_log"}
	t20Tables := []string{"generation_job", "ai_advice", "knowledge_entry"}
	t18Tables := []string{"channel", "channel_account", "content_license", "distribution_task"}

	// 第 1 次 up：应应用 0001..0009（含 0007_social、0008_ai、0009_channel，version=9）。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Up(); err != nil {
			t.Fatalf("第 1 次 up 失败: %v", err)
		}
		v, dirty, ok, err := m.Version()
		if err != nil {
			t.Fatalf("读取版本失败: %v", err)
		}
		if !ok || v != 9 || dirty {
			t.Fatalf("version = (%d, dirty=%v, ok=%v), want (9, false, true)", v, dirty, ok)
		}
	})
	gdb := openDB(t)
	if !tableExists(t, gdb, "bootstrap_marker") {
		t.Fatalf("up 后 bootstrap_marker 表不存在")
	}
	if !tableExists(t, gdb, "schema_migrations") {
		t.Fatalf("schema_migrations 表不存在")
	}
	for _, name := range aGroupTables {
		if !tableExists(t, gdb, name) {
			t.Fatalf("up 后 A 组表 %s 不存在", name)
		}
	}
	for _, name := range dGroupTables {
		if !tableExists(t, gdb, name) {
			t.Fatalf("up 后 D 组表 %s 不存在", name)
		}
	}
	for _, name := range append(append(append([]string{}, t09Tables...), t10Tables...), t15Tables...) {
		if !tableExists(t, gdb, name) {
			t.Fatalf("up 后交易表 %s 不存在", name)
		}
	}
	for _, name := range t11Tables {
		if !tableExists(t, gdb, name) {
			t.Fatalf("up 后内容社交表 %s 不存在", name)
		}
	}
	for _, name := range t20Tables {
		if !tableExists(t, gdb, name) {
			t.Fatalf("up 后 AI 表 %s 不存在", name)
		}
	}
	for _, name := range t18Tables {
		if !tableExists(t, gdb, name) {
			t.Fatalf("up 后渠道分发表 %s 不存在", name)
		}
	}
	for _, trg := range []string{"trg_audit_log_no_update", "trg_audit_log_no_delete"} {
		if !triggerExists(t, gdb, trg) {
			t.Fatalf("up 后审计追加写触发器 %s 不存在", trg)
		}
	}
	for _, idx := range []string{"uk_city_platform_code", "uk_merchant_id_city", "uk_merchant_id_platform",
		"uk_user_identity_provider_app_subject", "uk_merchant_customer_merchant_user", "uk_auth_session_token_hash",
		"uk_role_grant_active_key", "uk_merchant_agent_binding_active", "uk_feature_flag_scope_key", "uk_pilot_whitelist_scope",
		"uk_session_menu_item_session_dish", "uk_time_slot_session_start", "uk_service_ticket_ticket_no",
		"uk_booking_no", "uk_booking_merchant_idempotency", "uk_redemption_booking",
		"uk_payment_provider_external_ref", "uk_payment_pending_key",
		"uk_refund_refund_no", "uk_refund_merchant_idempotency", "uk_refund_provider_external_ref",
		"uk_reconcile_type_provider_external_ref", "uk_idempotency_scope_key", "uk_outbox_idempotency_key",
		"uk_tariff_version_platform_fee_version", "uk_service_day_bill_bill_no",
		"uk_service_day_bill_merchant_day_fee", "uk_billing_adjustment_bill_type_source",
		"uk_agent_revenue_ledger_agent_type_source",
		"uk_media_asset_storage_key", "uk_idea_vote_idea_user", "uk_review_booking",
		"uk_reaction_target_user_type", "uk_share_event_dedup_key", "uk_event_log_dedup_key",
		"uk_generation_job_idempotency_key",
		"uk_channel_provider", "uk_channel_account_channel_owner_external", "uk_distribution_task_idempotency_key"} {
		var n int64
		if err := gdb.Raw(
			"SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema = DATABASE() AND index_name = ? AND non_unique = 0",
			idx,
		).Scan(&n).Error; err != nil {
			t.Fatalf("查询唯一索引 %s 失败: %v", idx, err)
		}
		if n == 0 {
			t.Errorf("唯一索引 %s 不存在", idx)
		}
	}

	// 再次 up 必须幂等（ErrNoChange）。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Up(); err != nil {
			t.Fatalf("重复 up 应幂等，却失败: %v", err)
		}
	})

	// down 1 步：仅回滚 0009_channel，version 回到 8，T18 表删除，T20/T11/T15/T10/D 组/T09/A 组表保留。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Steps(-1); err != nil {
			t.Fatalf("down 1（至 v8）失败: %v", err)
		}
		v, dirty, ok, err := m.Version()
		if err != nil {
			t.Fatalf("读取版本失败: %v", err)
		}
		if !ok || v != 8 || dirty {
			t.Fatalf("down 1（至 v8）后 version = (%d, dirty=%v, ok=%v), want (8, false, true)", v, dirty, ok)
		}
	})
	gdb = openDB(t)
	for _, name := range t18Tables {
		if tableExists(t, gdb, name) {
			t.Fatalf("down 至 v8 后 T18 表 %s 仍存在", name)
		}
	}
	for _, name := range append(append(append([]string{}, aGroupTables...), dGroupTables...), append(append(append([]string{}, t09Tables...), t10Tables...), append(append(t15Tables, t11Tables...), t20Tables...)...)...) {
		if !tableExists(t, gdb, name) {
			t.Fatalf("down 至 v8 后表 %s 应保留", name)
		}
	}

	// 再 down 1 步：仅回滚 0008_ai，version 回到 7，T20 表删除，其余表保留。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Steps(-1); err != nil {
			t.Fatalf("down 1（至 v7）失败: %v", err)
		}
		v, dirty, ok, err := m.Version()
		if err != nil {
			t.Fatalf("读取版本失败: %v", err)
		}
		if !ok || v != 7 || dirty {
			t.Fatalf("down 1（至 v7）后 version = (%d, dirty=%v, ok=%v), want (7, false, true)", v, dirty, ok)
		}
	})
	gdb = openDB(t)
	for _, name := range t20Tables {
		if tableExists(t, gdb, name) {
			t.Fatalf("down 至 v7 后 AI 表 %s 仍存在", name)
		}
	}
	for _, name := range append(append(append([]string{}, aGroupTables...), dGroupTables...), append(append(append([]string{}, t09Tables...), t10Tables...), append(t15Tables, t11Tables...)...)...) {
		if !tableExists(t, gdb, name) {
			t.Fatalf("down 至 v7 后表 %s 应保留", name)
		}
	}

	// 再 down 1 步：仅回滚 0007_social，version 回到 6，T11 表删除，T15/T10/D 组/T09/A 组表保留。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Steps(-1); err != nil {
			t.Fatalf("down 1（至 v6）失败: %v", err)
		}
		v, dirty, ok, err := m.Version()
		if err != nil {
			t.Fatalf("读取版本失败: %v", err)
		}
		if !ok || v != 6 || dirty {
			t.Fatalf("down 1（至 v6）后 version = (%d, dirty=%v, ok=%v), want (6, false, true)", v, dirty, ok)
		}
	})
	gdb = openDB(t)
	for _, name := range t11Tables {
		if tableExists(t, gdb, name) {
			t.Fatalf("down 至 v6 后 T11 表 %s 仍存在", name)
		}
	}
	for _, name := range append(append(append([]string{}, aGroupTables...), dGroupTables...), append(append(append([]string{}, t09Tables...), t10Tables...), t15Tables...)...) {
		if !tableExists(t, gdb, name) {
			t.Fatalf("down 至 v6 后表 %s 应保留", name)
		}
	}

	// 再 down 1 步：仅回滚 0006_billing_agent_revenue，version 回到 5，T15 表删除，T10/D 组/T09/A 组表保留。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Steps(-1); err != nil {
			t.Fatalf("down 1（至 v5）失败: %v", err)
		}
		v, dirty, ok, err := m.Version()
		if err != nil {
			t.Fatalf("读取版本失败: %v", err)
		}
		if !ok || v != 5 || dirty {
			t.Fatalf("down 1 后 version = (%d, dirty=%v, ok=%v), want (5, false, true)", v, dirty, ok)
		}
	})
	gdb = openDB(t)
	for _, name := range t15Tables {
		if tableExists(t, gdb, name) {
			t.Fatalf("down 1 后 T15 表 %s 仍存在", name)
		}
	}
	for _, name := range append(append(append([]string{}, aGroupTables...), dGroupTables...), append(t09Tables, t10Tables...)...) {
		if !tableExists(t, gdb, name) {
			t.Fatalf("down 1 后表 %s 应保留", name)
		}
	}

	// 再 down 1 步：仅回滚 0005_bookings_payments_worker，version 回到 4，T10 表删除，D 组/T09/A 组表保留。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Steps(-1); err != nil {
			t.Fatalf("down 1（至 v4）失败: %v", err)
		}
		v, dirty, ok, err := m.Version()
		if err != nil {
			t.Fatalf("读取版本失败: %v", err)
		}
		if !ok || v != 4 || dirty {
			t.Fatalf("down 至 v4 后 version = (%d, dirty=%v, ok=%v), want (4, false, true)", v, dirty, ok)
		}
	})
	gdb = openDB(t)
	for _, name := range t10Tables {
		if tableExists(t, gdb, name) {
			t.Fatalf("down 至 v4 后 T10 表 %s 仍存在", name)
		}
	}
	for _, name := range append(append(append([]string{}, aGroupTables...), dGroupTables...), t09Tables...) {
		if !tableExists(t, gdb, name) {
			t.Fatalf("down 至 v4 后表 %s 应保留", name)
		}
	}

	// 再 down 1 步：回滚 0004_ops_city_agent，version 回到 3，D 组表删除，T09/A 组表保留，商户复合外键恢复。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Steps(-1); err != nil {
			t.Fatalf("down 1 步（至 v3）失败: %v", err)
		}
		v, dirty, ok, err := m.Version()
		if err != nil {
			t.Fatalf("读取版本失败: %v", err)
		}
		if !ok || v != 3 || dirty {
			t.Fatalf("down 至 v3 后 version = (%d, dirty=%v, ok=%v), want (3, false, true)", v, dirty, ok)
		}
	})
	gdb = openDB(t)
	for _, name := range dGroupTables {
		if tableExists(t, gdb, name) {
			t.Fatalf("down 至 v3 后 D 组表 %s 仍存在", name)
		}
	}
	for _, name := range append(append([]string{}, aGroupTables...), t09Tables...) {
		if !tableExists(t, gdb, name) {
			t.Fatalf("down 至 v3 后表 %s 应保留", name)
		}
	}
	var compositeFK int64
	if err := gdb.Raw(
		"SELECT COUNT(*) FROM information_schema.table_constraints WHERE table_schema = DATABASE() AND table_name = 'business_session' AND constraint_name = 'fk_business_session_merchant_city' AND constraint_type = 'FOREIGN KEY'",
	).Scan(&compositeFK).Error; err != nil {
		t.Fatalf("查询 business_session 复合外键失败: %v", err)
	}
	if compositeFK == 0 {
		t.Fatalf("down 至 v3 后 business_session 复合外键 fk_business_session_merchant_city 未恢复")
	}

	// 再 down 1 步：回滚 0003_trade_sessions，version 回到 2，交易表删除，A 组表保留。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Steps(-1); err != nil {
			t.Fatalf("down 1 步（至 v2）失败: %v", err)
		}
		v, dirty, ok, err := m.Version()
		if err != nil {
			t.Fatalf("读取版本失败: %v", err)
		}
		if !ok || v != 2 || dirty {
			t.Fatalf("down 至 v2 后 version = (%d, dirty=%v, ok=%v), want (2, false, true)", v, dirty, ok)
		}
	})
	gdb = openDB(t)
	for _, name := range t09Tables {
		if tableExists(t, gdb, name) {
			t.Fatalf("down 至 v2 后交易表 %s 仍存在", name)
		}
	}
	for _, name := range aGroupTables {
		if !tableExists(t, gdb, name) {
			t.Fatalf("down 至 v2 后 A 组表 %s 应保留", name)
		}
	}

	// 再 down 1 步：回滚 0002_platform_org_auth，version 回到 1，A 组表与触发器删除，bootstrap_marker 保留。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Steps(-1); err != nil {
			t.Fatalf("down 1 步（至 v1）失败: %v", err)
		}
		v, dirty, ok, err := m.Version()
		if err != nil {
			t.Fatalf("读取版本失败: %v", err)
		}
		if !ok || v != 1 || dirty {
			t.Fatalf("down 至 v1 后 version = (%d, dirty=%v, ok=%v), want (1, false, true)", v, dirty, ok)
		}
	})
	gdb = openDB(t)
	if !tableExists(t, gdb, "bootstrap_marker") {
		t.Fatalf("down 至 v1 后 bootstrap_marker 应保留")
	}
	for _, name := range aGroupTables {
		if tableExists(t, gdb, name) {
			t.Fatalf("down 至 v1 后 A 组表 %s 仍存在", name)
		}
	}
	if triggerExists(t, gdb, "trg_audit_log_no_update") {
		t.Fatalf("down 至 v1 后审计触发器仍存在")
	}

	// 继续 down 至空库：0001_bootstrap 回滚，bootstrap_marker 删除。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Down(); err != nil {
			t.Fatalf("全量 down 失败: %v", err)
		}
		v, dirty, ok, err := m.Version()
		if err != nil {
			t.Fatalf("读取版本失败: %v", err)
		}
		if ok || dirty || v != 0 {
			t.Fatalf("全量 down 后 version = (%d, dirty=%v, ok=%v), want no version", v, dirty, ok)
		}
	})
	gdb = openDB(t)
	if tableExists(t, gdb, "bootstrap_marker") {
		t.Fatalf("全量 down 后 bootstrap_marker 仍存在")
	}

	// 第 2 次 up：重新应用全部迁移（up → down → up 完成一轮循环）。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Up(); err != nil {
			t.Fatalf("第 2 次 up 失败: %v", err)
		}
		v, dirty, ok, err := m.Version()
		if err != nil || !ok || dirty || v != 9 {
			t.Fatalf("第 2 次 up 后 version = (%d, dirty=%v, ok=%v, err=%v), want (9,false,true,nil)", v, dirty, ok, err)
		}
	})
	gdb = openDB(t)
	if !tableExists(t, gdb, "bootstrap_marker") {
		t.Fatalf("第 2 次 up 后 bootstrap_marker 不存在")
	}
	for _, name := range append(append(append([]string{}, aGroupTables...), dGroupTables...), append(append(append([]string{}, t09Tables...), t10Tables...), append(append(t15Tables, t11Tables...), append(t20Tables, t18Tables...)...)...)...) {
		if !tableExists(t, gdb, name) {
			t.Fatalf("第 2 次 up 后表 %s 不存在", name)
		}
	}
	if !triggerExists(t, gdb, "trg_audit_log_no_delete") {
		t.Fatalf("第 2 次 up 后审计触发器不存在")
	}

	// 校验表字符集与排序规则（utf8mb4_0900_ai_ci）符合架构约定。
	charsetTables := []string{"bootstrap_marker", "merchant", "audit_log"}
	charsetTables = append(charsetTables, t09Tables...)
	charsetTables = append(charsetTables, dGroupTables...)
	charsetTables = append(charsetTables, t10Tables...)
	charsetTables = append(charsetTables, t15Tables...)
	charsetTables = append(charsetTables, t11Tables...)
	charsetTables = append(charsetTables, t20Tables...)
	charsetTables = append(charsetTables, t18Tables...)
	for _, tbl := range charsetTables {
		var collation string
		if err := gdb.Raw(
			"SELECT table_collation FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = ?",
			tbl,
		).Scan(&collation).Error; err != nil {
			t.Fatalf("查询 %s 排序规则失败: %v", tbl, err)
		}
		if collation != "utf8mb4_0900_ai_ci" {
			t.Errorf("%s collation = %q, want utf8mb4_0900_ai_ci", tbl, collation)
		}
	}

	// 写入一行并读取，验证列定义可用（CHAR(26) ULID + DATETIME(3)）。
	id := "01J0000000000000000000000A"
	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := gdb.Exec(
		"INSERT INTO bootstrap_marker (id, bootstrapped_at, created_at, updated_at) VALUES (?, ?, ?, ?)",
		id, now, now, now,
	).Error; err != nil {
		t.Fatalf("插入 bootstrap_marker 失败: %v", err)
	}
	var gotID string
	if err := gdb.Raw("SELECT id FROM bootstrap_marker WHERE id = ?", id).Scan(&gotID).Error; err != nil {
		t.Fatalf("读取 bootstrap_marker 失败: %v", err)
	}
	if gotID != id {
		t.Errorf("id = %q, want %q", gotID, id)
	}
	if err := gdb.Exec("DELETE FROM bootstrap_marker WHERE id = ?", id).Error; err != nil {
		t.Fatalf("清理 bootstrap_marker 失败: %v", err)
	}
}

// TestMigratorForceAndVersion 验证 version/force 子命令路径（dirty 恢复能力）。
func TestMigratorForceAndVersion(t *testing.T) {
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Up(); err != nil {
			t.Fatalf("up 失败: %v", err)
		}
		v, dirty, ok, err := m.Version()
		if err != nil || !ok || dirty || v != 9 {
			t.Fatalf("version = (%d, %v, %v, %v), want (9,false,true,nil)", v, dirty, ok, err)
		}
		if err := m.Force(int(v)); err != nil {
			t.Fatalf("force 失败: %v", err)
		}
	})
}
