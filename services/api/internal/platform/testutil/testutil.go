// Package testutil 提供集成测试辅助：testutil.SetupDB(t) 连接 TEST_DATABASE_URL 并执行迁移。
//
// 约定（架构 §7.1/§8.1）：测试库由环境变量 TEST_DATABASE_URL 指定（缺省回退 DATABASE_URL）；
// 使用 TEST_ 隔离数据，不触碰生产种子。
package testutil

import (
	"errors"
	"os"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/config"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/migrations"
)

// DatabaseURL 返回测试库 DSN；未配置时返回空串。
func DatabaseURL() string {
	if v := os.Getenv("TEST_DATABASE_URL"); v != "" {
		return v
	}
	return os.Getenv("DATABASE_URL")
}

// SetupDB 打开测试库连接（未执行迁移）；未配置 TEST_DATABASE_URL/DATABASE_URL 时跳过测试。
func SetupDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := config.NormalizeDSN(DatabaseURL())
	if dsn == "" {
		t.Skip("未设置 TEST_DATABASE_URL/DATABASE_URL，跳过需要 MySQL 的集成测试")
	}
	gdb, err := db.Open(dsn, db.DefaultOptions())
	if err != nil {
		t.Fatalf("连接测试数据库失败: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := gdb.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return gdb
}

// SetupMigratedDB 打开测试库连接并确保迁移已升至最新版本（幂等；已最新时不重复执行）。
func SetupMigratedDB(t *testing.T) *gorm.DB {
	t.Helper()
	gdb := SetupDB(t)
	m, err := newMigrator(t, gdb)
	if err != nil {
		t.Fatalf("初始化迁移器失败: %v", err)
	}
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("执行迁移失败: %v", err)
	}
	return gdb
}

func newMigrator(t *testing.T, gdb *gorm.DB) (*migrate.Migrate, error) {
	t.Helper()
	sqlDB, err := gdb.DB()
	if err != nil {
		return nil, err
	}
	driver, err := mysql.WithInstance(sqlDB, &mysql.Config{})
	if err != nil {
		return nil, err
	}
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return nil, err
	}
	return migrate.NewWithInstance("iofs", src, "mysql", driver)
}
