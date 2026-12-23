package payment

import (
	"encoding/json"
	"time"

	"github.com/oapi-codegen/nullable"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
)

// 本文件负责 payment 模块领域模型 → OpenAPI 生成类型（httpapi.*）的 DTO 转换。

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	v := t.UTC()
	return &v
}

func nullableWithValue[T any](v T) nullable.Nullable[T] {
	return nullable.NewNullableWithValue(v)
}

func nullableNull[T any]() nullable.Nullable[T] {
	return nullable.NewNullNullable[T]()
}

// RuleSnapshotDTO 转换规则快照。
func RuleSnapshotDTO(rs RuleSnapshot) httpapi.RuleSnapshot {
	return httpapi.RuleSnapshot{
		DepositRatioBp:    rs.DepositRatioBp,
		CancelCutoffHours: rs.CancelCutoffHours,
		RefundPolicyText:  rs.RefundPolicyText,
		MissedPolicyText:  rs.MissedPolicyText,
		RuleVersion:       rs.RuleVersion,
	}
}

// BookingDTO 转换订单；items 为 nil 时不输出明细字段。
func BookingDTO(b Booking, items []BookingItem) httpapi.Booking {
	var rule *httpapi.RuleSnapshot
	if rs, ok := ParseRuleSnapshot(derefStr(b.RuleSnapshotJSON)); ok {
		v := RuleSnapshotDTO(rs)
		rule = &v
	}
	payable := b.TotalAmountFen - b.DepositFen
	if payable < 0 {
		payable = 0
	}
	view := httpapi.Booking{
		Id:                b.ID,
		BookingNo:         b.BookingNo,
		MerchantId:        b.MerchantID,
		UserId:            b.UserID,
		SessionId:         b.SessionID,
		SlotId:            b.SlotID,
		Status:            httpapi.BookingStatus(b.Status),
		PartySize:         b.PartySize,
		PayableAmountFen:  payable,
		DepositAmountFen:  intPtr(b.DepositFen),
		ItemsAmountFen:    intPtr(b.TotalAmountFen),
		RefundedAmountFen: intPtr(b.RefundedAmountFen),
		ContactName:       b.ContactName,
		ContactPhone:      b.ContactPhoneMasked,
		Remark:            b.Remark,
		RuleSnapshot:      rule,
		ExpiresAt:         b.ExpiresAt,
		PaidAt:            b.PaidAt,
		CancelledAt:       b.CancelledAt,
		RedeemedAt:        b.RedeemedAt,
		CreatedAt:         timePtr(b.CreatedAt),
		UpdatedAt:         timePtr(b.UpdatedAt),
	}
	if items != nil {
		list := make([]httpapi.BookingItem, 0, len(items))
		for _, it := range items {
			list = append(list, BookingItemDTO(it))
		}
		view.Items = &list
	}
	return view
}

// BookingItemDTO 转换订单明细。
func BookingItemDTO(it BookingItem) httpapi.BookingItem {
	return httpapi.BookingItem{
		Id:                it.ID,
		BookingId:         strPtr(it.BookingID),
		SessionMenuItemId: it.SessionMenuItemID,
		Name:              it.DishNameSnapshot,
		Qty:               it.Qty,
		UnitPriceFen:      it.UnitPriceFen,
		SubtotalFen:       it.AmountFen,
	}
}

// PaymentDTO 转换支付单；includeParams 为 true 时输出渠道下单参数。
func PaymentDTO(p Payment, includeParams bool) httpapi.Payment {
	out := httpapi.Payment{
		Id:            p.ID,
		BookingId:     p.BookingID,
		Provider:      httpapi.PaymentProvider(p.Provider),
		AmountFen:     p.AmountFen,
		Status:        httpapi.PaymentStatus(p.Status),
		TransactionId: p.TransactionID,
		PaidAt:        p.PaidAt,
		CreatedAt:     timePtr(p.CreatedAt),
		UpdatedAt:     timePtr(p.UpdatedAt),
	}
	if includeParams {
		params := map[string]interface{}{}
		if p.ParamsJSON != nil && *p.ParamsJSON != "" {
			_ = json.Unmarshal([]byte(*p.ParamsJSON), &params)
		}
		out.Params = &params
	}
	return out
}

// RefundDTO 转换退款单；DB status=success 对应 API succeeded。
func RefundDTO(r Refund) httpapi.Refund {
	status := httpapi.RefundStatus(r.Status)
	if r.Status == RefundStatusSuccess {
		status = httpapi.RefundStatusSucceeded
	}
	return httpapi.Refund{
		Id:               r.ID,
		BookingId:        r.BookingID,
		PaymentId:        r.PaymentID,
		AmountFen:        r.AmountFen,
		Reason:           r.Reason,
		Status:           status,
		ProviderRefundId: r.ExternalRef,
		RefundedAt:       r.CompletedAt,
		CreatedAt:        timePtr(r.CreatedAt),
		UpdatedAt:        timePtr(r.UpdatedAt),
	}
}

// RedemptionDTO 转换核销记录。
func RedemptionDTO(r Redemption) httpapi.Redemption {
	return httpapi.Redemption{
		Id:         r.ID,
		BookingId:  r.BookingID,
		MerchantId: strPtr(r.MerchantID),
		Code:       r.Code,
		RedeemedBy: r.RedeemedBy,
		RedeemedAt: r.RedeemedAt,
		CreatedAt:  timePtr(r.CreatedAt),
		UpdatedAt:  timePtr(r.UpdatedAt),
	}
}

// ReconcileCaseDTO 转换对账异常工单。
func ReconcileCaseDTO(rc ReconcileCase) httpapi.ReconcileCase {
	return httpapi.ReconcileCase{
		Id:                rc.ID,
		Type:              httpapi.ReconcileCaseType(rc.Type),
		Provider:          strPtr(rc.Provider),
		PaymentId:         rc.PaymentID,
		BookingId:         rc.BookingID,
		ExpectedAmountFen: rc.ExpectedAmountFen,
		ActualAmountFen:   rc.ActualAmountFen,
		Status:            httpapi.ReconcileCaseStatus(rc.Status),
		Resolution:        rc.Resolution,
		ResolvedBy:        rc.ResolvedBy,
		ResolvedAt:        rc.ResolvedAt,
		CreatedAt:         timePtr(rc.CreatedAt),
		UpdatedAt:         timePtr(rc.UpdatedAt),
	}
}

// OutboxTaskDTO 转换 outbox 任务；DB running/succeeded 映射 API processing/done。
func OutboxTaskDTO(t OutboxTask) httpapi.OutboxTask {
	status := httpapi.OutboxTaskStatus(t.Status)
	switch t.Status {
	case OutboxStatusRunning:
		status = httpapi.OutboxTaskStatusProcessing
	case OutboxStatusSucceeded:
		status = httpapi.OutboxTaskStatusDone
	}
	out := httpapi.OutboxTask{
		Id:        t.ID,
		Topic:     t.TaskType,
		Status:    status,
		Attempts:  t.Attempts,
		LastError: t.LastError,
		NextRunAt: t.NextRunAt,
		DedupeKey: strPtr(t.IdempotencyKey),
		CreatedAt: timePtr(t.CreatedAt),
		UpdatedAt: timePtr(t.UpdatedAt),
	}
	if t.PayloadJSON != nil && *t.PayloadJSON != "" {
		payload := map[string]interface{}{}
		if err := json.Unmarshal([]byte(*t.PayloadJSON), &payload); err == nil {
			out.PayloadJson = &payload
		}
	}
	return out
}

// BookingDetailDTO 组装订单详情（payment/refund/redemption/review）。
func BookingDetailDTO(view CreateBookingView) httpapi.BookingDetail {
	detail := httpapi.BookingDetail{
		Booking:                       BookingDTO(view.Booking, view.Items),
		ChangeAcknowledgementRequired: boolPtr(view.ChangeAcknowledgementRequired),
	}
	if view.Payment != nil {
		detail.Payment = nullableWithValue(PaymentDTO(*view.Payment, false))
	} else {
		detail.Payment = nullableNull[httpapi.Payment]()
	}
	if view.Redemption != nil {
		detail.Redemption = nullableWithValue(RedemptionDTO(*view.Redemption))
	} else {
		detail.Redemption = nullableNull[httpapi.Redemption]()
	}
	refunds := make([]httpapi.Refund, 0, len(view.Refunds))
	for _, r := range view.Refunds {
		refunds = append(refunds, RefundDTO(r))
	}
	detail.Refunds = &refunds
	if view.Review != nil {
		detail.Review = nullableWithValue(*view.Review)
	} else {
		detail.Review = nullableNull[httpapi.Review]()
	}
	return detail
}

// CreateBookingResponseDTO 组装创建预订响应；无支付单（试预约/0 订金）时返回零值 payment 对象。
func CreateBookingResponseDTO(res *CreateBookingResult) httpapi.CreateBookingResponse {
	resp := httpapi.CreateBookingResponse{
		Booking: BookingDTO(res.Booking, res.Items),
	}
	resp.Payment.AmountFen = 0
	resp.Payment.Params = map[string]interface{}{}
	resp.Payment.PaymentId = ""
	resp.Payment.Provider = ""
	if res.Payment != nil {
		resp.Payment.AmountFen = res.Payment.AmountFen
		resp.Payment.PaymentId = res.Payment.ID
		resp.Payment.Provider = res.Payment.Provider
		if res.Params != nil {
			resp.Payment.Params = res.Params
		}
	}
	return resp
}

// RedeemBookingResponseDTO 组装核销响应。
func RedeemBookingResponseDTO(res *MerchantRedeemResult) httpapi.RedeemBookingResponse {
	return httpapi.RedeemBookingResponse{
		Booking:    BookingDTO(res.Booking.Booking, res.Booking.Items),
		Redemption: RedemptionDTO(res.Redemption),
	}
}

// RedemptionLookupResponseDTO 组装核销查询响应。
func RedemptionLookupResponseDTO(res *RedemptionLookupResult) httpapi.RedemptionLookupResponse {
	out := httpapi.RedemptionLookupResponse{
		Booking:              BookingDTO(res.Booking.Booking, res.Booking.Items),
		CanRedeem:            res.CanRedeem,
		RequiresOrderConfirm: boolPtr(res.RequiresOrderConfirm),
	}
	if res.Reason != "" {
		reason := res.Reason
		out.Reason = &reason
	}
	return out
}

func boolPtr(v bool) *bool { return &v }
