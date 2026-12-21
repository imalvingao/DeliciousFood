// Command seed 是种子数据入口（T01 占位）。
//
// 说明：
//   - 生产种子（--prod：1 平台 1 城市 1 商户 + 平台运营 + 商户管理员 + 首期功能开关）与
//     测试种子（--test：TEST_ 隔离城市/商户，不混入生产种子）由 T04 在组织/身份/开关表落地后实现；
//   - 产品名称是配置项（当前占位“夜宵共创”），种子不得写死旧名称；
//   - 首期计费口径以已确认裁决为准（660 分/有效营业日，fee_type=saas_day_fee，billing.saas_fee=true）。
//
// 当前占位实现：校验参数、加载配置后直接成功退出（幂等、无副作用），确保 T01 阶段 `make seed` 可运行。
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/config"
)

func main() {
	prod := flag.Bool("prod", false, "生产种子（T04 实现；1 平台 1 城市 1 商户 + 首期开关）")
	testSeed := flag.Bool("test", false, "测试种子（T04 实现；仅创建 TEST_ 隔离数据）")
	flag.Parse()

	if *prod && *testSeed {
		fmt.Fprintln(os.Stderr, "seed: --prod 与 --test 不能同时使用")
		os.Exit(2)
	}
	if _, err := config.Load(); err != nil {
		fmt.Fprintf(os.Stderr, "seed: 配置校验失败: %v\n", err)
		os.Exit(1)
	}

	mode := "default"
	switch {
	case *prod:
		mode = "prod"
	case *testSeed:
		mode = "test"
	}
	fmt.Printf("seed: T01 占位入口（mode=%s），种子数据实现由 T04 交付；本轮未写入任何数据。\n", mode)
}
