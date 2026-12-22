// Package db 封装 GORM MySQL 连接与事务辅助（架构 §8.1）。
package db

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Options 控制连接池参数（架构 §6.2：MySQL max open 25）。
type Options struct {
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	// Logger 是应用统一的结构化日志器（slog JSON）；为空时回退到 os.Stdout 的 slog JSON（Warn 级别），
	// 保证 GORM/数据库日志不会以默认纯文本/ANSI 形式污染容器 stdout。
	Logger *slog.Logger
}

// DefaultOptions 返回默认连接池配置。
func DefaultOptions() Options {
	return Options{
		MaxOpenConns:    25,
		MaxIdleConns:    5,
		ConnMaxLifetime: 30 * time.Minute,
	}
}

// Open 打开 MySQL 连接（dsn 为 go-sql-driver 原生 DSN，经 config.NormalizeDSN 归一化）。
// 注意：Open 不主动 Ping，便于 API 进程在 DB 短暂不可用时仍能启动并由 /readyz 报告降级。
func Open(dsn string, opts Options) (*gorm.DB, error) {
	if dsn == "" {
		return nil, fmt.Errorf("db: DATABASE_URL 为空")
	}
	gdb, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		Logger:                 newGORMLogger(opts.Logger),
		SkipDefaultTransaction: true,
		NowFunc:                func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		return nil, fmt.Errorf("db: 打开连接失败: %w", err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		return nil, fmt.Errorf("db: 获取底层 sql.DB 失败: %w", err)
	}
	if opts.MaxOpenConns <= 0 {
		opts = DefaultOptions()
	}
	sqlDB.SetMaxOpenConns(opts.MaxOpenConns)
	sqlDB.SetMaxIdleConns(opts.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(opts.ConnMaxLifetime)
	return gdb, nil
}

// newGORMLogger 将 GORM 数据库日志接入 slog JSON（架构 §6.1/§8.1）：
//   - 禁用 ANSI/纯文本默认 logger，所有输出均为结构化 JSON；
//   - 使用参数化 SQL（不把查询参数值写入日志，降低 PII/令牌泄漏风险）；
//   - 预期未命中（record not found）保留为 JSON 错误日志，便于与业务侧日志统一采集；
//   - 慢查询阈值 200ms 及以上以 JSON WARN 输出。
func newGORMLogger(lg *slog.Logger) logger.Interface {
	if lg == nil {
		lg = slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelWarn}))
	}
	return logger.NewSlogLogger(lg, logger.Config{
		SlowThreshold:             200 * time.Millisecond,
		LogLevel:                  logger.Warn,
		Colorful:                  false,
		IgnoreRecordNotFoundError: false,
		ParameterizedQueries:      true,
	})
}

// Ping 在超时内 ping 数据库，用于 /readyz 与启动检查。
func Ping(ctx context.Context, gdb *gorm.DB, timeout time.Duration) error {
	if gdb == nil {
		return fmt.Errorf("db: 连接未初始化")
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return sqlDB.PingContext(ctx)
}

type txKey struct{}

// WithTx 在事务中执行 fn；若 ctx 中已携带事务（TxFrom 非 nil），复用该事务。
// 回滚由 fn 返回 error 或 panic 触发；业务错误（apperr）同样触发回滚。
func WithTx(ctx context.Context, gdb *gorm.DB, fn func(tx *gorm.DB) error) error {
	if existing := TxFrom(ctx); existing != nil {
		return fn(existing)
	}
	if gdb == nil {
		return fmt.Errorf("db: 连接未初始化")
	}
	return gdb.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(tx.WithContext(context.WithValue(ctx, txKey{}, tx)))
	})
}

// TxFrom 返回 ctx 中携带的事务；不存在则返回 nil。
func TxFrom(ctx context.Context) *gorm.DB {
	if ctx == nil {
		return nil
	}
	tx, _ := ctx.Value(txKey{}).(*gorm.DB)
	return tx
}

// Conn 返回 ctx 中携带的事务（若存在），否则返回默认连接 gdb。
func Conn(ctx context.Context, gdb *gorm.DB) *gorm.DB {
	if tx := TxFrom(ctx); tx != nil {
		return tx
	}
	if gdb == nil {
		return nil
	}
	return gdb.WithContext(ctx)
}
