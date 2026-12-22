// Package billing 计费领域：service_day_bill（首期 660 分/有效营业日，fee_type=saas_day_fee，需在 T04 新增迁移中体现）、agent_revenue_ledger、tariff。
//
// T01 仅建立目录骨架与包声明；领域模型、服务、仓储、处理器与测试由后续任务按架构 §8.1
//（service.go / repo.go / model.go / handlers.go / dto.go / *_test.go）补全。
package billing
