package db

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"

	"github.com/golang-migrate/migrate/v4"
	migratemysql "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"gorm.io/gorm"
)

// Migrator 封装 golang-migrate：迁移源来自内嵌 fs.FS（services/api/migrations）。
type Migrator struct {
	m *migrate.Migrate
}

// NewMigrator 使用给定 SQL 文件系统与 gorm 连接构建迁移器。
// 注意：golang-migrate 持有传入的 *sql.DB 并在 Close 时关闭它，因此 gorm 连接随之失效。
func NewMigrator(gdb *gorm.DB, sqlFS fs.FS) (*Migrator, error) {
	if gdb == nil {
		return nil, errors.New("db: 连接未初始化")
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		return nil, fmt.Errorf("db: 获取底层 sql.DB 失败: %w", err)
	}
	return NewMigratorWithSQLDB(sqlDB, sqlFS)
}

// NewMigratorWithSQLDB 使用已有 *sql.DB 构建迁移器（调用方负责连接生命周期由迁移器接管）。
func NewMigratorWithSQLDB(sqlDB *sql.DB, sqlFS fs.FS) (*Migrator, error) {
	src, err := iofs.New(sqlFS, ".")
	if err != nil {
		return nil, fmt.Errorf("db: 加载内嵌迁移失败: %w", err)
	}
	driver, err := migratemysql.WithInstance(sqlDB, &migratemysql.Config{
		MigrationsTable: "schema_migrations",
	})
	if err != nil {
		return nil, fmt.Errorf("db: 初始化 mysql 迁移驱动失败: %w", err)
	}
	m, err := migrate.NewWithInstance("iofs", src, "mysql", driver)
	if err != nil {
		return nil, fmt.Errorf("db: 初始化迁移器失败: %w", err)
	}
	m.Log = migrateLogger{}
	return &Migrator{m: m}, nil
}

type migrateLogger struct{}

func (migrateLogger) Printf(format string, v ...any) {
	// 迁移日志交由调用方 slog 输出；此处静默避免污染结构化日志。
}

func (migrateLogger) Verbose() bool { return false }

// Up 执行全部待执行迁移（幂等）。
func (m *Migrator) Up() error { return normalizeMigrateErr(m.m.Up()) }

// Down 回滚全部迁移（dangerous：仅在测试/全新环境使用）。
func (m *Migrator) Down() error { return normalizeMigrateErr(m.m.Down()) }

// Steps 向上（n>0）或向下（n<0）执行 n 步。
func (m *Migrator) Steps(n int) error { return normalizeMigrateErr(m.m.Steps(n)) }

// Version 返回当前版本与是否为 dirty 状态；无迁移记录时返回 (0, false, false)。
func (m *Migrator) Version() (version uint, dirty bool, ok bool, err error) {
	v, d, err := m.m.Version()
	if errors.Is(err, migrate.ErrNilVersion) {
		return 0, false, false, nil
	}
	if err != nil {
		return 0, false, false, err
	}
	return v, d, true, nil
}

// Force 将版本强制置为 v 并清除 dirty 标记（用于失败恢复）。
func (m *Migrator) Force(v int) error { return normalizeMigrateErr(m.m.Force(v)) }

// Close 关闭迁移器及其持有的数据库连接。
func (m *Migrator) Close() error {
	srcErr, dbErr := m.m.Close()
	if srcErr != nil {
		return srcErr
	}
	return dbErr
}

func normalizeMigrateErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, migrate.ErrNoChange) {
		return nil
	}
	return err
}
