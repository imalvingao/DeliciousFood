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

// TestMigrationsUpDownUpRepeatable 验证架构 §2.1/§7.1 要求：全量 up → 全量 down → 全量 up 可重复执行。
func TestMigrationsUpDownUpRepeatable(t *testing.T) {
	// 清理任何遗留状态：全量回滚（无迁移记录时 ErrNoChange 被归一化为 nil）。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Down(); err != nil {
			t.Fatalf("预清理 down 失败: %v", err)
		}
	})

	// 第 1 次 up：应应用 0001_bootstrap（version=1）。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Up(); err != nil {
			t.Fatalf("第 1 次 up 失败: %v", err)
		}
		v, dirty, ok, err := m.Version()
		if err != nil {
			t.Fatalf("读取版本失败: %v", err)
		}
		if !ok || v != 1 || dirty {
			t.Fatalf("version = (%d, dirty=%v, ok=%v), want (1, false, true)", v, dirty, ok)
		}
	})
	gdb := openDB(t)
	if !tableExists(t, gdb, "bootstrap_marker") {
		t.Fatalf("up 后 bootstrap_marker 表不存在")
	}
	if !tableExists(t, gdb, "schema_migrations") {
		t.Fatalf("schema_migrations 表不存在")
	}

	// 再次 up 必须幂等（ErrNoChange）。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Up(); err != nil {
			t.Fatalf("重复 up 应幂等，却失败: %v", err)
		}
	})

	// down 1 步：回滚 0001_bootstrap，表应被删除。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Steps(-1); err != nil {
			t.Fatalf("down 1 失败: %v", err)
		}
		v, dirty, ok, err := m.Version()
		if err != nil {
			t.Fatalf("读取版本失败: %v", err)
		}
		if ok || dirty || v != 0 {
			t.Fatalf("down 后 version = (%d, dirty=%v, ok=%v), want no version", v, dirty, ok)
		}
	})
	gdb = openDB(t)
	if tableExists(t, gdb, "bootstrap_marker") {
		t.Fatalf("down 后 bootstrap_marker 仍存在")
	}

	// 第 2 次 up：重新应用 0001_bootstrap。
	withMigrator(t, func(m *db.Migrator) {
		if err := m.Up(); err != nil {
			t.Fatalf("第 2 次 up 失败: %v", err)
		}
	})
	gdb = openDB(t)
	if !tableExists(t, gdb, "bootstrap_marker") {
		t.Fatalf("第 2 次 up 后 bootstrap_marker 不存在")
	}

	// 校验表字符集与排序规则（utf8mb4_0900_ai_ci）符合架构约定。
	var collation string
	if err := gdb.Raw(
		"SELECT table_collation FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'bootstrap_marker'",
	).Scan(&collation).Error; err != nil {
		t.Fatalf("查询排序规则失败: %v", err)
	}
	if collation != "utf8mb4_0900_ai_ci" {
		t.Errorf("bootstrap_marker collation = %q, want utf8mb4_0900_ai_ci", collation)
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
		if err != nil || !ok || dirty || v == 0 {
			t.Fatalf("version = (%d, %v, %v, %v)", v, dirty, ok, err)
		}
		if err := m.Force(int(v)); err != nil {
			t.Fatalf("force 失败: %v", err)
		}
	})
}
