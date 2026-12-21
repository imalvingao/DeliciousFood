// Package dberr 将 MySQL 驱动错误映射为统一的 apperr 业务错误。
//
// 约束（架构 §2）：唯一键/外键/CHECK 冲突在服务层统一以 409（Conflict）或 400（Validation）返回，
// 不向调用方泄漏底层 SQL 错误文本；原始错误仅保留在日志中。
package dberr

import (
	"errors"
	"strings"

	"github.com/go-sql-driver/mysql"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// MySQL 错误码（参见 MySQL 8.0 服务端错误码）。
const (
	CodeDuplicateEntry     = 1062
	CodeForeignKeyNotFound = 1452
	CodeForeignKeyParent   = 1451
	CodeCheckConstraint    = 3819
	CodeSignal             = 1644
	CodeDataTooLong        = 1406
	CodeTruncatedValue     = 1265
	CodeIncorrectValue     = 1366
	CodeNotNull            = 1048
	CodeLockWaitTimeout    = 1205
	CodeDeadlock           = 1213
)

// Map 将底层错误转换为 *apperr.E；非 MySQL 错误返回 apperr.Internal。
// conflictMsg 用于唯一键冲突提示，fkViolationMsg 用于外键引用缺失提示。
func Map(err error, conflictMsg, fkViolationMsg string) *apperr.E {
	if err == nil {
		return nil
	}
	var appErr *apperr.E
	if errors.As(err, &appErr) {
		return appErr
	}
	var me *mysql.MySQLError
	if !errors.As(err, &me) {
		return apperr.Internal("")
	}
	switch me.Number {
	case CodeDuplicateEntry:
		if conflictMsg == "" {
			conflictMsg = "数据已存在（唯一约束冲突）"
		}
		return apperr.Conflict(conflictMsg)
	case CodeForeignKeyNotFound:
		if fkViolationMsg == "" {
			fkViolationMsg = "关联资源不存在或归属不一致"
		}
		return apperr.Validation(fkViolationMsg)
	case CodeForeignKeyParent:
		return apperr.Conflict("存在关联数据，无法删除")
	case CodeCheckConstraint:
		return apperr.Validation("数据不满足约束条件")
	case CodeSignal:
		// 审计表触发器以 SIGNAL 拒绝 UPDATE/DELETE。
		if strings.Contains(me.Message, "append-only") {
			return apperr.Conflict("审计日志仅允许追加，禁止修改或删除")
		}
		return apperr.Validation("操作被数据库约束拒绝")
	case CodeDataTooLong, CodeTruncatedValue, CodeIncorrectValue, CodeNotNull:
		return apperr.Validation("数据格式或长度不符合要求")
	default:
		return apperr.Internal("")
	}
}

// IsDuplicate 判断是否为唯一键冲突。
func IsDuplicate(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == CodeDuplicateEntry
}

// IsRetryable 判断是否为可安全以新事务重试的瞬时并发错误（死锁 1213 / 锁等待超时 1205）。
// 调用方须在 dberr.Map 之前判断：Map 会把原始 MySQL 错误转换为不带 Unwrap 的业务错误。
func IsRetryable(err error) bool {
	var me *mysql.MySQLError
	if !errors.As(err, &me) {
		return false
	}
	return me.Number == CodeDeadlock || me.Number == CodeLockWaitTimeout
}
