// Command migrate 是数据库迁移 CLI（golang-migrate + 内嵌 migrations/*.sql）。
//
// 用法：
//
//	go run ./cmd/migrate up            # 执行全部待执行迁移
//	go run ./cmd/migrate down 1        # 回滚 1 步（不带参数则回滚全部，仅限测试环境）
//	go run ./cmd/migrate steps 2       # 向上 2 步（负数向下）
//	go run ./cmd/migrate version       # 查看当前版本
//	go run ./cmd/migrate force <v>     # 修复 dirty 状态并强制设置版本
//
// 数据库连接来自 DATABASE_URL（支持 mysql:// 前缀与原生 DSN 两种写法）。
package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/config"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/migrations"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "migrate: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("用法: migrate <up|down [n]|steps <n>|version|force <v>>")
	}
	dsn := config.NormalizeDSN(os.Getenv("DATABASE_URL"))
	if dsn == "" {
		return errors.New("DATABASE_URL 未设置")
	}
	gdb, err := db.Open(dsn, db.DefaultOptions())
	if err != nil {
		return err
	}
	mig, err := db.NewMigrator(gdb, migrations.FS)
	if err != nil {
		return err
	}
	defer mig.Close()

	cmd := args[0]
	switch cmd {
	case "up":
		if err := mig.Up(); err != nil {
			return err
		}
	case "down":
		if len(args) >= 2 {
			n, err := strconv.Atoi(args[1])
			if err != nil || n <= 0 {
				return fmt.Errorf("down 参数必须为正整数: %q", args[1])
			}
			if err := mig.Steps(-n); err != nil {
				return err
			}
		} else {
			if err := mig.Down(); err != nil {
				return err
			}
		}
	case "steps":
		if len(args) < 2 {
			return errors.New("steps 需要整数参数")
		}
		n, err := strconv.Atoi(args[1])
		if err != nil {
			return fmt.Errorf("steps 参数非法: %q", args[1])
		}
		if err := mig.Steps(n); err != nil {
			return err
		}
	case "version":
		// 仅查看版本，不修改
	case "force":
		if len(args) < 2 {
			return errors.New("force 需要版本号参数")
		}
		v, err := strconv.Atoi(args[1])
		if err != nil {
			return fmt.Errorf("force 版本号非法: %q", args[1])
		}
		if err := mig.Force(v); err != nil {
			return err
		}
	default:
		return fmt.Errorf("未知子命令: %s", cmd)
	}

	v, dirty, ok, err := mig.Version()
	if err != nil {
		return err
	}
	if !ok {
		fmt.Println("schema version: none")
	} else {
		fmt.Printf("schema version: %d dirty=%v\n", v, dirty)
	}
	return nil
}
