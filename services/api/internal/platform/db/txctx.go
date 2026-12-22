package db

import (
	"context"

	"gorm.io/gorm"
)

// TxContext 返回携带事务 tx 的上下文，供 WithTx 回调内部调用仓储方法时使用，
// 使仓储经 Conn(ctx, gdb) 取得的连接与审计写入（audit.Record）处于同一事务。
//
//   - ctx 已携带事务（嵌套 WithTx）时原样返回；
//   - tx 由 WithTx 构造且其 Statement.Context 已携带事务时返回该上下文；
//   - 否则将 tx 写入派生上下文返回。
func TxContext(ctx context.Context, tx *gorm.DB) context.Context {
	if tx == nil || TxFrom(ctx) != nil {
		return ctx
	}
	if tx.Statement != nil && tx.Statement.Context != nil && TxFrom(tx.Statement.Context) != nil {
		return tx.Statement.Context
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, txKey{}, tx)
}
