# services/api/tests

集成测试与验收测试目录（架构 §1.3、§7.1）。

- `integration/`：服务端维护的集成测试（真实 MySQL，经 `TEST_DATABASE_URL` 注入；未配置时自动跳过）。
  - `migrations_test.go`：迁移全量 up → 全量 down → 全量 up 可重复性、utf8mb4_0900_ai_ci 校验。
- `acceptance/`：由 QA 维护的独立验收脚本（AC-01~AC-16），T23 交付；T01 阶段暂未建立。

运行：

```bash
# 仅单元测试（默认 go test ./... 不依赖外部服务）
cd services/api && go test ./...

# 含集成测试（需要 MySQL 8 测试库）
TEST_DATABASE_URL='deliciousfood:deliciousfood@tcp(127.0.0.1:3306)/deliciousfood?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true' \
  go test ./tests/... -v
```
