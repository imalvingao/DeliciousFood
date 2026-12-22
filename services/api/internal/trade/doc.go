// Package trade 交易领域：营业场次（business_session）、菜品库（dish）、场次菜单项（session_menu_item）、
// 时段（time_slot），以及订单退款触发/变更确认（与 T10 的订单生命周期衔接）。
//
// 模块结构（架构 §8.1）：
//   - model.go    持久化模型与表名映射（dish / business_session / session_menu_item / time_slot 及只读投影）。
//   - dto.go      领域模型 ↔ OpenAPI 生成类型（httpapi）的转换。
//   - repo.go     GORM 仓储：读写、FOR UPDATE 行锁（按主键升序加锁避免死锁）、会话/时段聚合查询。
//   - service.go  业务规则：草稿创建、复制上一场次、编辑、发布校验、取消、地点变更通知、售罄、
//     备菜汇总、公开查询、订单确认与退款触发、库存/时段容量原子调整。
//   - handlers.go HTTP 处理器（20 个接口），授权以会话 + DB role_grant 为权威。
//
// 关键口径（T09）：
//   - 库存唯一事实源为 session_menu_item.capacity / sold_qty；售罄即 is_sold_out=true 或 capacity-sold_qty<=0。
//   - 时段容量按订单维度计数（time_slot.reserved_qty = 有效预订订单数，不含已取消/过期订单）。
//   - 地点变更不修改历史 booking.location_snapshot_json，仅写 booking.pending_change_notice_json、
//     outbox 通知与 event_log；顾客通过 acknowledge-change 确认。
//   - 取消营业场次时对未完成订单批量触发退款（refund 记录由本模块写入，退款执行由 T10 提供）。
package trade
