// Package outbox 预留事务性发件箱（outbox_task）封装。
//
// 约定（架构 §8.1）：outbox.Enqueue(ctx, tx, task) 在业务事务内写入 outbox_task；
// worker 注册 task_type → handler，幂等处理并指数退避重试。具体实现由 T10 等后续任务补全。
package outbox
