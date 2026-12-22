// Package acceptance 包含 I74-101（T23）独立验收测试脚本，覆盖架构基线 I74-74 的 AC-01~AC-16。
//
// 运行方式（需要独立测试库，库名必须以 _test 结尾）：
//
//	TEST_ACCEPTANCE_DATABASE_URL='mysql://user:pass@tcp(127.0.0.1:3306)/deliciousfood_test?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true' \
//	  go test -count=1 -p 1 ./tests/acceptance/...
//
// 或使用仓库根目录 `make test-acceptance`（默认回退到 TEST_DATABASE_URL）。
//
// 设计约定：
//   - 未设置 TEST_ACCEPTANCE_DATABASE_URL 时（如 CI 的 `go test ./...`）：不依赖数据库的静态断言照常执行
//     （TestAC16 完整执行；TestAC11 先执行静态契约/文档断言，失败即 FAIL，通过后在 acSetup 前 Skip 运行时部分），
//     其余用例经 acSetup Skip，避免与 tests/integration 并发争用同一测试库；
//   - 每个用例自行 resetSchema（up→down→up），用例之间无状态依赖，可重复执行；
//   - 仅使用 TEST_ 前缀数据与独立测试 fixture，不读写生产 seed；seed 用例仅验证生产种子口径本身；
//   - 当被测业务端点仍为骨架（HTTP 501 NOT_IMPLEMENTED）时，用例以显式 BLOCKED 记录，不视为通过也不视为失败；
//   - 断言口径以已确认需求为准：SaaS 6.6 元/660 分/有效营业日，订金默认 20%、默认无取消截止线、开席后/爽约不退、
//     商户取消/变更地点全退；旧的 9.9 元/990 分/首期免费口径不作为断言。
package acceptance
