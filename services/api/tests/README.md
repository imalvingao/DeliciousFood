# services/api/tests

集成测试与验收测试目录（架构 §1.3、§7.1）。

- `integration/`：服务端维护的集成测试（真实 MySQL，经 `TEST_DATABASE_URL` 注入；未配置时自动跳过）。
  - `migrations_test.go`：迁移全量 up → 全量 down → 全量 up 可重复性、utf8mb4_0900_ai_ci 校验。
  - `constraints_test.go` / `org_user_service_test.go` / `seed_test.go` / `t05_middleware_test.go`：约束、组织与用户服务、种子、中间件。
- `acceptance/`：由 QA 维护的独立验收脚本（AC-01~AC-16，对应 I74-101 / T23）。
  - 每个用例自行 `resetSchema`（up→down→up），用例间无状态依赖，可重复执行；
  - 未设置 `TEST_ACCEPTANCE_DATABASE_URL` 时（如 CI `make test-go` 的 `go test ./...`）：不依赖数据库的静态断言照常执行（`TestAC16_DocsAndRunbook` 完整执行；`TestAC11_SaaSBusinessDayBilling` 先执行静态契约/文档断言，失败即 FAIL，通过后在 `acSetup` 前 Skip 运行时部分），其余用例经 `acSetup` Skip，不会与 integration 争用同一测试库；
  - 仓库路径经 `repoPath` 逐段大小写不敏感回溯解析（仅采纳最终文件存在的候选），兼容 Linux 上 `docs/` 与 `Docs/` 为两个独立目录的现状；
  - 仅使用 `TEST_` 前缀数据与独立测试 fixture，不读写生产 seed；
  - 被测业务端点仍为骨架（501 `NOT_IMPLEMENTED`）时以显式 `BLOCKED` / `GAP` 日志记录，不计为通过也不计为失败；
  - 断言口径以已确认需求为准：SaaS 6.6 元/有效营业日 = 660 分，订金默认 20%、默认无取消截止线、开席后/爽约不退、商户取消/变更地点全退。

运行：

```bash
# 仅单元测试（默认 go test ./... 不依赖外部服务）
cd services/api && go test ./...

# 含集成测试（需要 MySQL 8 测试库）
TEST_DATABASE_URL='deliciousfood:deliciousfood@tcp(127.0.0.1:3306)/deliciousfood?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true' \
  go test ./tests/... -v

# 独立验收测试（推荐；库名必须以 _test 结尾；串行执行）
TEST_ACCEPTANCE_DATABASE_URL='mysql://deliciousfood:deliciousfood@tcp(127.0.0.1:13306)/deliciousfood_test?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true' \
  go test -count=1 -p 1 ./tests/acceptance/... -v

# 或使用仓库根目录 Makefile（默认回退 TEST_DATABASE_URL；需 infra/.env 或显式变量）
make test-acceptance
```

验收结果与需求追溯见 `docs/acceptance-report.md`；前端 Playwright 脚本见 `e2e/README.md`。
