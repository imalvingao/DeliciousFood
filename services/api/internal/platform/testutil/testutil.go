// Package testutil 提供集成测试辅助：testutil.SetupDB(t) 连接 TEST_DATABASE_URL 并执行迁移。
//
// 约定（架构 §7.1/§8.1）：测试库由环境变量 TEST_DATABASE_URL 指定（缺省回退 DATABASE_URL）；
// 使用 TEST_ 隔离数据，不触碰生产种子。T01 提供最小 SetupDB 实现供迁移集成测试使用。
package testutil

import (
	"os"
	"testing"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
)

// DatabaseURL 返回测试库 DSN；未配置时返回空串。
func DatabaseURL() string {
	if v := os.Getenv("TEST_DATABASE_URL"); v != "" {
		return v
	}
	return os.Getenv("DATABASE_URL")
}

// SetupDB 打开测试库连接；未配置 TEST_DATABASE_URL/DATABASE_URL 时跳过测试。
func SetupDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := DatabaseURL()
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
