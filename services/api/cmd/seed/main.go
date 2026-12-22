// Command seed 是幂等种子数据入口（架构 §2.3，T04）。
//
// 用法：
//
//	go run ./cmd/seed                 # 生产种子（默认）
//	go run ./cmd/seed --prod          # 生产种子：1 平台 1 城市 1 商户 + 平台运营 + 商户管理员 + 首期开关 + 660 分费率 v1 + 城市/商户白名单；不创建 agent
//	go run ./cmd/seed --test          # 测试种子：仅创建 TEST_ 前缀隔离数据（TEST_ 平台/TEST_CITY/TEST_MERCHANT）
//	go run ./cmd/seed --env=test      # 等价于 --test（--env=prod 等价于 --prod）
//
// 约定：
//   - 产品名称取 PRODUCT_NAME（当前占位“夜宵共创”），城市编码取 SEED_CITY_CODE（默认 CITY001，仅生产种子使用）；
//   - 管理员初始密码仅来自环境变量 SEED_PLATFORM_ADMIN_PASSWORD / SEED_MERCHANT_ADMIN_PASSWORD，
//     以 bcrypt(cost=12) 哈希写入 user_identity.credential_json，明文不打印、不记日志；
//     对应身份已存在时不再需要密码（幂等，不回写密码）；
//   - 重复执行幂等：已存在记录保持不变，仅输出新建/已存在计数；
//   - 首期计费口径以已确认裁决为准（660 分/有效营业日，fee_type=saas_day_fee，billing.saas_fee=true）；
//     生产种子同时创建 active v1 tariff_version 与城市/商户 pilot_whitelist（测试种子不创建）。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/config"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/seed"
)

func main() {
	os.Exit(run(os.Args[1:], os.Getenv))
}

// run 执行 CLI；返回退出码（0 成功，1 运行失败，2 参数错误）。
func run(args []string, getenv func(string) string) int {
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	prod := fs.Bool("prod", false, "生产种子（1 平台 1 城市 1 商户 + 平台运营 + 商户管理员 + 首期开关 + 费率 v1 + 白名单）")
	testSeed := fs.Bool("test", false, "测试种子（仅创建 TEST_ 前缀隔离数据，不写生产种子）")
	envFlag := fs.String("env", "", "运行模式：prod|test（等价于 --prod/--test）")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "seed: 不支持的参数: %s\n", strings.Join(fs.Args(), " "))
		return 2
	}
	if *prod && *testSeed {
		fmt.Fprintln(os.Stderr, "seed: --prod 与 --test 不能同时使用")
		return 2
	}
	mode := seed.ModeProd
	switch {
	case *testSeed:
		mode = seed.ModeTest
	case *prod:
		mode = seed.ModeProd
	}
	if *envFlag != "" {
		var envMode seed.Mode
		switch strings.TrimSpace(*envFlag) {
		case string(seed.ModeProd):
			envMode = seed.ModeProd
		case string(seed.ModeTest):
			envMode = seed.ModeTest
		default:
			fmt.Fprintf(os.Stderr, "seed: 非法 --env 值 %q（仅支持 prod|test）\n", *envFlag)
			return 2
		}
		if (*prod || *testSeed) && envMode != mode {
			fmt.Fprintln(os.Stderr, "seed: --env 与 --prod/--test 冲突")
			return 2
		}
		mode = envMode
	}

	cfg, err := config.LoadFrom(getenv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "seed: 配置校验失败: %v\n", err)
		return 1
	}
	dsn := config.NormalizeDSN(cfg.DatabaseURL)
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "seed: DATABASE_URL 未设置")
		return 1
	}
	gdb, err := db.Open(dsn, db.DefaultOptions())
	if err != nil {
		fmt.Fprintf(os.Stderr, "seed: 打开数据库失败: %v\n", err)
		return 1
	}
	if sqlDB, err := gdb.DB(); err == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	opts := seed.Options{
		Mode:                  mode,
		PlatformName:          cfg.ProductName,
		CityCode:              cfg.SeedCityCode,
		PlatformAdminPassword: getenv(seed.EnvPlatformAdminPassword),
		MerchantAdminPassword: getenv(seed.EnvMerchantAdminPassword),
	}
	res, err := seed.Run(context.Background(), gdb, opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "seed: 执行失败: %v\n", err)
		return 1
	}

	fmt.Printf("seed: 完成（mode=%s，新建 %d 条，已存在 %d 条）\n", res.Mode, res.CreatedTotal(), res.ExistingTotal())
	for _, entity := range seed.EntityOrder {
		c := res.Entities[entity]
		if c.Created == 0 && c.Existing == 0 {
			continue
		}
		fmt.Printf("  %-16s 新建=%d 已存在=%d\n", entity, c.Created, c.Existing)
	}
	fmt.Printf("  platform_id=%s city_id=%s merchant_id=%s\n", res.PlatformID, res.CityID, res.MerchantID)
	return 0
}
