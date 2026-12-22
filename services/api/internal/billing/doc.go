// Package billing 计费领域（T15）：按有效营业日计费、营业日账单、账单调整与代理收益账本。
//
// 口径（I74-93 已确认）：
//   - 首期 SaaS 日费 660 分/有效营业日（fee_type=saas_day_fee），由 billing.saas_fee 开关控制账单生成；
//   - 有效营业日 = 当日存在已发布营业场次（business_session.status=published）且至少 1 笔
//     已支付/已确认/已核销订单（booking.status ∈ paid/confirmed/redeemed）；
//   - 同商户 + 同营业日 + 同费种仅 1 条 service_day_bill（数据库唯一约束兜底幂等）；
//   - Worker 每日 00:10（城市时区）结算昨日；可注入时钟便于测试；
//   - 退款导致当日不再有效时生成 billing_adjustment(type=refund_adjust, -amount, pending) 待审核；
//   - 代理收益账本：accrual/adjustment/settlement，金额 = ratio_bp × 净实收 / 10000（向下取整到分），
//     由 agent_revenue.enabled 开关控制（首期默认 false，但完整实现）。
//
// 文件职责：model.go（模型/常量/纯规则函数）、repo.go（仓储/SQL）、service.go（业务编排/事务/审计）、
// dto.go（OpenAPI DTO 映射）、handlers.go（HTTP 处理器）、*_test.go（单元测试）。
package billing
