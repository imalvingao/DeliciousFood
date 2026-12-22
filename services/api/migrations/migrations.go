// Package migrations 内嵌 services/api/migrations 下的全部 SQL 迁移脚本。
//
// 迁移文件命名规范（架构 §2.1）：NNNN_<domain>_<desc>.up.sql / .down.sql。
// 已合入 main 的迁移禁止修改；后续任务按编号顺延新增文件。
package migrations

import "embed"

// FS 内嵌全部 *.sql 迁移文件，供 cmd/migrate 与集成测试使用。
//
//go:embed *.sql
var FS embed.FS
