package payment

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/dberr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
)

// ---- 回调事件处理 ----

// ProcessPaymentCallback 校验渠道支付回调签名并处理支付事件。
func (s *Service) ProcessPaymentCallback(ctx context.Context, provider string, raw []byte, headers http.Header) (*CallbackEvent, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	gw := s.Gateway(provider)
	if gw == nil {
		return nil, apperr.Validation("不支持的支付渠道")
	}
	if !gw.Configured() {
		return nil, mapGatewayErr(ErrChannelUnauthorized(provider))
	}
	ev, err := gw.VerifyCallback(ctx, raw, headers)
	if err != nil {
		return nil, mapCallbackVerifyErr(err)
	}
	if ev.Provider == "" {
		ev.Provider = provider
	}
	if err := s.ProcessPaymentEvent(ctx, ev); err != nil {
		return nil, err
	}
	return ev, nil
}

// ProcessRefundCallback 校验渠道退款回调签名并处理退款事件。
func (s *Service) ProcessRefundCallback(ctx context.Context, provider string, raw []byte, headers http.Header) (*CallbackEvent, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	gw := s.Gateway(provider)
	if gw == nil {
		return nil, apperr.Validation("不支持的支付渠道")
	}
	if !gw.Configured() {
		return nil, mapGatewayErr(ErrChannelUnauthorized(provider))
	}
	ev, err := gw.VerifyRefundCallback(ctx, raw, headers)
	if err != nil {
		return nil, mapCallbackVerifyErr(err)
	}
	if ev.Provider == "" {
		ev.Provider = provider
	}
	if err := s.ProcessRefundEvent(ctx, ev); err != nil {
		return nil, err
	}
	return ev, nil
}

func mapCallbackVerifyErr(err error) *apperr.E {
	if err == nil {
		return nil
	}
	var ge *GatewayError
	if errors.As(err, &ge) {
		switch ge.Code {
		case ChannelErrorUnauthorized, ChannelErrorNotImplemented:
			return mapGatewayErr(ge)
		case ChannelErrorInvalidCallback:
			if strings.Contains(ge.Message, "验签") {
				return apperr.Forbidden("回调验签失败")
			}
			return apperr.Validation(ge.Message)
		}
	}
	return dberr.Map(err, "", "")
}

// ProcessPaymentEvent 处理已验签的支付回调事件：
//   - 重复回调（已支付/已退款）幂等忽略；
//   - 外部单号不存在 → orphan_callback 对账工单；
//   - 金额不一致 → amount_mismatch 对账工单（不改变订单/支付状态）；
//   - 成功且订单已关闭/已超时 → 先释放库存/时段，记录 late_callback 并自动全额原路退款；
//   - 正常成功 → payment paid → booking paid。
func (s *Service) ProcessPaymentEvent(ctx context.Context, ev *CallbackEvent) error {
	if ev == nil {
		return apperr.Validation("回调事件为空")
	}
	provider := strings.ToLower(strings.TrimSpace(ev.Provider))
	if provider == "" {
		return apperr.Validation("回调缺少渠道标识")
	}
	return s.withWriteTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		now := s.now()
		pay, err := s.findPaymentForCallback(txCtx, provider, ev)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if pay == nil {
			// 孤儿回调：本地无对应支付单，落对账工单待人工处理。
			rc := &ReconcileCase{
				ID:              idgen.NewAt(now, nil),
				Type:            ReconcileOrphanCallback,
				Provider:        provider,
				ExternalRef:     firstNonEmpty(ev.ExternalRef, ev.RefundNo, ev.PaymentID, "unknown"),
				ActualAmountFen: intPtr(ev.AmountFen),
				Status:          ReconcileStatusOpen,
				PayloadJSON:     payloadJSONOrEmpty(ev.RawBody, ev),
				CreatedAt:       now,
				UpdatedAt:       now,
			}
			if err := s.repo.CreateReconcileCase(txCtx, rc); err != nil {
				return mapWriteErr(err, "对账工单已存在", true)
			}
			if err := audit.Record(txCtx, tx, s.systemEvent("payment", provider, "payment.callback_orphan", "reconcile_case", rc.ID,
				nil, map[string]any{"external_ref": rc.ExternalRef, "amount_fen": ev.AmountFen})); err != nil {
				return err
			}
			return nil
		}
		// 固定加锁顺序：booking → payment。
		b, err := s.repo.LockBookingByID(txCtx, pay.BookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if b == nil {
			return apperr.NotFound("订单不存在")
		}
		pay, err = s.repo.LockPaymentByID(txCtx, pay.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if pay == nil {
			return nil
		}
		// 重复回调幂等：已经支付/退款完成的支付单不再重复处理。
		switch pay.Status {
		case PaymentStatusPaid, PaymentStatusPartiallyRefunded, PaymentStatusRefunded:
			return nil
		}
		if ev.Status == "failed" {
			if pay.Status == PaymentStatusPending {
				if err := s.repo.UpdatePaymentFields(txCtx, pay.ID, map[string]any{
					"status": PaymentStatusFailed, "pending_key": nil, "updated_at": now,
				}); err != nil {
					return dberr.Map(err, "", "")
				}
				if err := audit.Record(txCtx, tx, s.systemEvent("merchant", b.MerchantID, "payment.failed", "payment", pay.ID,
					map[string]any{"status": pay.Status}, map[string]any{"status": PaymentStatusFailed})); err != nil {
					return err
				}
			}
			return nil
		}
		// 金额核对：不一致不推进状态，落 amount_mismatch 对账工单。
		if ev.AmountFen != pay.AmountFen {
			rc := &ReconcileCase{
				ID:                idgen.NewAt(now, nil),
				Type:              ReconcileAmountMismatch,
				Provider:          pay.Provider,
				ExternalRef:       firstNonEmpty(ev.ExternalRef, derefStr(pay.ExternalRef), pay.ID),
				PaymentID:         strPtr(pay.ID),
				BookingID:         strPtr(b.ID),
				ExpectedAmountFen: intPtr(pay.AmountFen),
				ActualAmountFen:   intPtr(ev.AmountFen),
				Status:            ReconcileStatusOpen,
				PayloadJSON:       payloadJSONOrEmpty(ev.RawBody, ev),
				CreatedAt:         now,
				UpdatedAt:         now,
			}
			if err := s.repo.CreateReconcileCase(txCtx, rc); err != nil {
				return mapWriteErr(err, "对账工单已存在", true)
			}
			if err := audit.Record(txCtx, tx, s.systemEvent("merchant", b.MerchantID, "payment.amount_mismatch", "reconcile_case", rc.ID,
				nil, map[string]any{"payment_id": pay.ID, "expected_amount_fen": pay.AmountFen, "actual_amount_fen": ev.AmountFen})); err != nil {
				return err
			}
			return nil
		}

		paidAt := now
		if ev.PaidAt != nil {
			paidAt = ev.PaidAt.UTC()
		}
		late := b.Status != BookingStatusPendingPayment ||
			(b.ExpiresAt != nil && !now.Before(*b.ExpiresAt))
		expiredByCallback := false
		if b.Status == BookingStatusPendingPayment && b.ExpiresAt != nil && !now.Before(*b.ExpiresAt) {
			// 回调晚于支付截止时间：先按超时释放库存/时段（与超时任务同一行锁，先到先得）。
			if err := s.expirePendingBookingLockedTx(txCtx, tx, b, now); err != nil {
				return err
			}
			expiredByCallback = true
		}

		payUpdates := map[string]any{
			"status":         PaymentStatusPaid,
			"paid_at":        paidAt,
			"pending_key":    nil,
			"transaction_id": firstNonEmpty(ev.TransactionID, "MOCK-TXN-"+pay.ID),
			"updated_at":     now,
		}
		if ev.ExternalRef != "" {
			payUpdates["external_ref"] = ev.ExternalRef
		}
		if err := s.repo.UpdatePaymentFields(txCtx, pay.ID, payUpdates); err != nil {
			return dberr.Map(err, "", "")
		}
		if !late {
			if err := s.repo.UpdateBookingFields(txCtx, b.ID, map[string]any{
				"status": BookingStatusPaid, "paid_at": paidAt, "updated_at": now,
			}); err != nil {
				return dberr.Map(err, "", "")
			}
			if err := audit.Record(txCtx, tx, s.systemEvent("merchant", b.MerchantID, "payment.succeeded", "payment", pay.ID,
				map[string]any{"booking_status": b.Status, "payment_status": pay.Status},
				map[string]any{"booking_status": BookingStatusPaid, "payment_status": PaymentStatusPaid, "amount_fen": pay.AmountFen})); err != nil {
				return err
			}
			return nil
		}

		// 迟到回调：订单已取消/超时/关闭或刚超时。记录 late_callback 并自动全额原路退款（剩余可退金额）。
		rc := &ReconcileCase{
			ID:                idgen.NewAt(now, nil),
			Type:              ReconcileLateCallback,
			Provider:          pay.Provider,
			ExternalRef:       firstNonEmpty(ev.ExternalRef, derefStr(pay.ExternalRef), pay.ID),
			PaymentID:         strPtr(pay.ID),
			BookingID:         strPtr(b.ID),
			ExpectedAmountFen: intPtr(pay.AmountFen),
			ActualAmountFen:   intPtr(ev.AmountFen),
			Status:            ReconcileStatusOpen,
			PayloadJSON:       payloadJSONOrEmpty(ev.RawBody, ev),
			CreatedAt:         now,
			UpdatedAt:         now,
		}
		if err := s.repo.CreateReconcileCase(txCtx, rc); err != nil {
			return mapWriteErr(err, "对账工单已存在", true)
		}
		activeRefunded, err := s.repo.SumActiveRefundFen(txCtx, b.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		remaining := pay.AmountFen - activeRefunded
		if remaining < 0 {
			remaining = 0
		}
		prevStatus := b.Status
		if expiredByCallback {
			prevStatus = BookingStatusExpired
		}
		if remaining > 0 {
			key := "late_callback:" + pay.ID
			if existing, err := s.repo.GetRefundByMerchantAndKey(txCtx, b.MerchantID, key); err != nil {
				return dberr.Map(err, "", "")
			} else if existing != nil {
				key = "late_callback:" + pay.ID + ":" + idgen.NewAt(now, nil)
			}
			refund := &Refund{
				ID:             idgen.NewAt(now, nil),
				PaymentID:      pay.ID,
				BookingID:      b.ID,
				MerchantID:     b.MerchantID,
				Provider:       pay.Provider,
				RefundNo:       "RF" + idgen.NewAt(now, nil),
				AmountFen:      remaining,
				Reason:         strPtr("支付超时或订单已关闭，自动原路退款"),
				Status:         RefundStatusPending,
				RequestedBy:    "system",
				ApprovedBy:     strPtr("system"),
				IdempotencyKey: key,
				RequestedAt:    &now,
				CreatedAt:      now,
				UpdatedAt:      now,
			}
			if err := s.repo.CreateRefund(txCtx, refund); err != nil {
				return mapWriteErr(err, "退款记录已存在", true)
			}
			if err := s.repo.UpdateBookingFields(txCtx, b.ID, map[string]any{
				"status": BookingStatusRefundPending, "refund_from_status": prevStatus, "updated_at": now,
			}); err != nil {
				return dberr.Map(err, "", "")
			}
			if err := s.enqueueRefundExecute(txCtx, refund, now); err != nil {
				return err
			}
		} else if (prevStatus == BookingStatusCancelled || prevStatus == BookingStatusExpired || prevStatus == BookingStatusClosedNoShow) &&
			activeRefunded > 0 {
			// 已有处理中的退款覆盖该支付单，保持退款流程继续。
			if err := s.repo.UpdateBookingFields(txCtx, b.ID, map[string]any{
				"status": BookingStatusRefundPending, "refund_from_status": prevStatus, "updated_at": now,
			}); err != nil {
				return dberr.Map(err, "", "")
			}
		}
		if err := audit.Record(txCtx, tx, s.systemEvent("merchant", b.MerchantID, "payment.late_callback", "payment", pay.ID,
			map[string]any{"booking_status": prevStatus},
			map[string]any{"booking_status": BookingStatusRefundPending, "refund_amount_fen": remaining, "reconcile_case_id": rc.ID})); err != nil {
			return err
		}
		return nil
	})
}

func (s *Service) findPaymentForCallback(ctx context.Context, provider string, ev *CallbackEvent) (*Payment, error) {
	ref := strings.TrimSpace(ev.ExternalRef)
	if ref == "" {
		ref = strings.TrimSpace(ev.RefundNo)
	}
	if ref != "" {
		p, err := s.repo.GetPaymentByProviderExternalRef(ctx, provider, ref)
		if err != nil {
			return nil, err
		}
		if p != nil {
			return p, nil
		}
	}
	if ev.PaymentID != "" {
		p, err := s.repo.GetPaymentByID(ctx, ev.PaymentID)
		if err != nil {
			return nil, err
		}
		if p != nil && p.Provider == provider && p.ExternalRef != nil && ref != "" && *p.ExternalRef == ref {
			return p, nil
		}
	}
	return nil, nil
}

// ProcessMockPaymentForTask 是 outbox 任务 mock_payment_callback：构造签名回调并走真实验签/处理链路。
func (s *Service) ProcessMockPaymentForTask(ctx context.Context, payload map[string]any) error {
	paymentID := strings.TrimSpace(stringFromAny(payload["payment_id"]))
	if paymentID == "" {
		return apperr.Validation("mock 支付回调任务缺少 payment_id")
	}
	pay, err := s.repo.GetPaymentByID(ctx, paymentID)
	if err != nil {
		return dberr.Map(err, "", "")
	}
	if pay == nil {
		return nil
	}
	switch pay.Status {
	case PaymentStatusPaid, PaymentStatusPartiallyRefunded, PaymentStatusRefunded, PaymentStatusFailed:
		return nil
	}
	extRef := ""
	if pay.ExternalRef != nil {
		extRef = *pay.ExternalRef
	}
	if extRef == "" {
		return apperr.Validation("支付单缺少渠道单号")
	}
	now := s.now()
	ev := CallbackEvent{
		Provider:      ProviderMock,
		PaymentID:     pay.ID,
		ExternalRef:   extRef,
		AmountFen:     pay.AmountFen,
		Status:        "success",
		TransactionID: "MOCK-TXN-" + pay.ID,
		PaidAt:        &now,
	}
	raw := BuildMockCallbackPayload(ev)
	headers := make(http.Header)
	headers.Set(MockSignatureHeader, SignMockPayload(s.opts.MockSecret, raw))
	_, err = s.ProcessPaymentCallback(ctx, ProviderMock, raw, headers)
	return err
}

// MockConfirmPayment 模拟支付确认：仅开发/测试环境的 mock 渠道可用。
func (s *Service) MockConfirmPayment(ctx context.Context, access Access, paymentID string) (*Payment, error) {
	if strings.EqualFold(s.opts.AppEnv, "production") {
		return nil, apperr.Forbidden("生产环境不支持模拟支付确认")
	}
	pay, err := s.repo.GetPaymentByID(ctx, paymentID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if pay == nil {
		return nil, apperr.NotFound("支付单不存在")
	}
	b, err := s.repo.GetBookingByID(ctx, pay.BookingID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if b == nil {
		return nil, apperr.NotFound("订单不存在")
	}
	if !canViewBooking(access, b) {
		return nil, apperr.Forbidden("没有操作权限")
	}
	if pay.Provider != ProviderMock {
		return nil, apperr.Validation("仅 mock 渠道支持模拟支付确认")
	}
	if pay.Status == PaymentStatusPaid || pay.Status == PaymentStatusPartiallyRefunded || pay.Status == PaymentStatusRefunded {
		return pay, nil
	}
	if pay.ExternalRef == nil || *pay.ExternalRef == "" {
		return nil, apperr.Validation("支付单缺少渠道单号")
	}
	now := s.now()
	ev := CallbackEvent{
		Provider:      ProviderMock,
		PaymentID:     pay.ID,
		ExternalRef:   *pay.ExternalRef,
		AmountFen:     pay.AmountFen,
		Status:        "success",
		TransactionID: "MOCK-TXN-" + pay.ID,
		PaidAt:        &now,
	}
	raw := BuildMockCallbackPayload(ev)
	headers := make(http.Header)
	headers.Set(MockSignatureHeader, SignMockPayload(s.opts.MockSecret, raw))
	if _, err := s.ProcessPaymentCallback(ctx, ProviderMock, raw, headers); err != nil {
		return nil, err
	}
	updated, err := s.repo.GetPaymentByID(ctx, pay.ID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	return updated, nil
}

// GetPayment 查询支付单（按订单可见性校验权限）。
func (s *Service) GetPayment(ctx context.Context, access Access, paymentID string) (*Payment, error) {
	pay, err := s.repo.GetPaymentByID(ctx, paymentID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if pay == nil {
		return nil, apperr.NotFound("支付单不存在")
	}
	b, err := s.repo.GetBookingByID(ctx, pay.BookingID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if b == nil || !canViewBooking(access, b) {
		return nil, apperr.Forbidden("没有操作权限")
	}
	return pay, nil
}

// ---- 超时释放与爽约关闭 ----

// expirePendingBookingLockedTx 在已锁定 booking 行的前提下释放库存/时段并置为 expired（不修改支付单）。
func (s *Service) expirePendingBookingLockedTx(ctx context.Context, tx *gorm.DB, b *Booking, now time.Time) error {
	if err := s.tradeSvc.ReleaseBookingInventory(ctx, b.ID); err != nil {
		return err
	}
	if err := s.repo.UpdateBookingFields(ctx, b.ID, map[string]any{
		"status": BookingStatusExpired, "refund_from_status": nil, "updated_at": now,
	}); err != nil {
		return dberr.Map(err, "", "")
	}
	if err := audit.Record(ctx, tx, s.systemEvent("merchant", b.MerchantID, "booking.expire", "booking", b.ID,
		map[string]any{"status": BookingStatusPendingPayment}, map[string]any{"status": BookingStatusExpired})); err != nil {
		return err
	}
	b.Status = BookingStatusExpired
	return nil
}

// ExpireBooking 尝试释放单个已到支付截止时间的订单（与回调竞争时以 booking 行锁先到先得）。
// 返回是否确实执行了过期释放。
func (s *Service) ExpireBooking(ctx context.Context, bookingID string) (bool, error) {
	expired := false
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		now := s.now()
		b, err := s.repo.LockBookingByID(txCtx, bookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if b == nil || b.Status != BookingStatusPendingPayment {
			return nil
		}
		if b.ExpiresAt == nil || now.Before(*b.ExpiresAt) {
			return nil
		}
		if err := s.expirePendingBookingLockedTx(txCtx, tx, b, now); err != nil {
			return err
		}
		// 该订单所有 pending 支付单一并置为 expired，并释放 pending_key 唯一槽位。
		payments, err := s.repo.ListPaymentsByBooking(txCtx, b.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		for _, p := range payments {
			if p.Status != PaymentStatusPending {
				continue
			}
			if err := s.repo.UpdatePaymentFields(txCtx, p.ID, map[string]any{
				"status": PaymentStatusExpired, "pending_key": nil, "updated_at": now,
			}); err != nil {
				return dberr.Map(err, "", "")
			}
		}
		expired = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return expired, nil
}

// ExpireDueBookings 扫描并释放所有已到支付截止时间的订单（每批最多 100 个）。
func (s *Service) ExpireDueBookings(ctx context.Context) (int, error) {
	now := s.now()
	ids, err := s.repo.ListPendingExpiredBookingIDs(ctx, now, 100)
	if err != nil {
		return 0, dberr.Map(err, "", "")
	}
	count := 0
	for _, id := range ids {
		ok, err := s.ExpireBooking(ctx, id)
		if err != nil {
			return count, err
		}
		if ok {
			count++
		}
	}
	return count, nil
}

// MarkNoShows 将已结束场次仍未核销的订单批量标记为爽约关闭（订金不退）。
func (s *Service) MarkNoShows(ctx context.Context) (int64, error) {
	n, err := s.repo.MarkNoShows(ctx, s.now())
	if err != nil {
		return 0, dberr.Map(err, "", "")
	}
	return n, nil
}

// ---- 退款执行 ----

// ExecuteRefund 执行单笔退款（由 outbox refund.execute 任务或内部逻辑调用）。
// 幂等：终态退款单直接跳过；渠道失败返回错误以触发 outbox 重试/死信。
func (s *Service) ExecuteRefund(ctx context.Context, refundID string) error {
	return s.withWriteTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		now := s.now()
		rf0, err := s.repo.GetRefundByID(txCtx, refundID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if rf0 == nil {
			return nil
		}
		if rf0.Status == RefundStatusSuccess || rf0.Status == RefundStatusFailed || rf0.Status == RefundStatusCancelled {
			return nil
		}
		b, err := s.repo.LockBookingByID(txCtx, rf0.BookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if b == nil {
			return apperr.NotFound("订单不存在")
		}
		pay, err := s.repo.LockPaymentByID(txCtx, rf0.PaymentID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if pay == nil {
			return apperr.NotFound("支付单不存在")
		}
		rf, err := s.repo.LockRefundByID(txCtx, rf0.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if rf == nil {
			return nil
		}
		if rf.Status == RefundStatusSuccess || rf.Status == RefundStatusFailed || rf.Status == RefundStatusCancelled {
			return nil
		}
		gw := s.Gateway(rf.Provider)
		if gw == nil || !gw.Configured() {
			// 渠道未配置/不可用：保留 pending 状态并返回错误，由 outbox 退避重试直至死信。
			if gw == nil {
				return &GatewayError{Code: ChannelErrorUnauthorized, Message: "支付渠道不存在: " + rf.Provider}
			}
			return ErrChannelUnauthorized(rf.Provider)
		}
		if err := s.repo.UpdateRefundFields(txCtx, rf.ID, map[string]any{
			"status": RefundStatusProcessing, "updated_at": now,
		}); err != nil {
			return dberr.Map(err, "", "")
		}
		reason := ""
		if rf.Reason != nil {
			reason = *rf.Reason
		}
		extPayRef := ""
		if pay.ExternalRef != nil {
			extPayRef = *pay.ExternalRef
		}
		res, err := gw.Refund(ctx, RefundRequest{
			RefundID:    rf.ID,
			RefundNo:    rf.RefundNo,
			PaymentID:   rf.PaymentID,
			Provider:    rf.Provider,
			ExternalRef: extPayRef,
			AmountFen:   rf.AmountFen,
			Reason:      reason,
		})
		if err != nil {
			// 渠道调用失败：整个事务回滚（退款保持 pending），返回错误交由 outbox 重试。
			return err
		}
		if res == nil {
			return &GatewayError{Code: ChannelErrorInvalidCallback, Message: "退款渠道返回为空"}
		}
		refundExt := ""
		if res.ExternalRef != "" {
			refundExt = res.ExternalRef
		}
		status := strings.ToLower(strings.TrimSpace(res.Status))
		switch status {
		case "", "success", "succeeded":
			if err := s.completeRefundSuccessTx(txCtx, tx, rf, pay, b, refundExt, now); err != nil {
				return err
			}
			return nil
		case "processing", "pending":
			updates := map[string]any{"status": RefundStatusProcessing, "updated_at": now}
			if refundExt != "" {
				updates["external_ref"] = refundExt
			}
			if err := s.repo.UpdateRefundFields(txCtx, rf.ID, updates); err != nil {
				return dberr.Map(err, "", "")
			}
			return nil
		case "failed", "fail":
			if err := s.markRefundFailedTx(txCtx, tx, rf, pay, b, refundExt, now, "渠道退款失败"); err != nil {
				return err
			}
			return nil
		default:
			return &GatewayError{Code: ChannelErrorInvalidCallback, Message: "退款渠道返回未知状态: " + status}
		}
	})
}

// completeRefundSuccessTx 将退款单置为 success，联动更新支付单与订单状态/累计退款金额。
// 调用方需已按 booking → payment → refund 顺序加锁。
func (s *Service) completeRefundSuccessTx(ctx context.Context, tx *gorm.DB, rf *Refund, pay *Payment, b *Booking, externalRef string, now time.Time) error {
	if rf.Status == RefundStatusSuccess {
		return nil
	}
	refUpdates := map[string]any{
		"status":       RefundStatusSuccess,
		"completed_at": now,
		"updated_at":   now,
	}
	if externalRef != "" {
		refUpdates["external_ref"] = externalRef
	}
	if err := s.repo.UpdateRefundFields(ctx, rf.ID, refUpdates); err != nil {
		return dberr.Map(err, "", "")
	}
	sumSuccess, err := s.repo.SumSuccessRefundFen(ctx, b.ID)
	if err != nil {
		return dberr.Map(err, "", "")
	}
	payStatus := PaymentStatusPartiallyRefunded
	if sumSuccess >= pay.AmountFen {
		payStatus = PaymentStatusRefunded
	}
	if err := s.repo.UpdatePaymentFields(ctx, pay.ID, map[string]any{
		"status": payStatus, "updated_at": now,
	}); err != nil {
		return dberr.Map(err, "", "")
	}
	bookingUpdates := map[string]any{
		"refunded_amount_fen": sumSuccess,
		"updated_at":          now,
	}
	if sumSuccess >= pay.AmountFen {
		bookingUpdates["status"] = BookingStatusRefunded
		bookingUpdates["refunded_at"] = now
		bookingUpdates["refund_from_status"] = nil
	} else {
		// 部分退款：若仍有其他待处理退款则保持 refund_pending，否则恢复到退款前状态。
		others, err := s.repo.ListRefundsByBooking(ctx, b.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		hasPendingOther := false
		for _, o := range others {
			if o.ID == rf.ID {
				continue
			}
			if o.Status == RefundStatusPending || o.Status == RefundStatusProcessing {
				hasPendingOther = true
				break
			}
		}
		if hasPendingOther {
			bookingUpdates["status"] = BookingStatusRefundPending
		} else {
			target := BookingStatusPaid
			if b.RefundFromStatus != nil && *b.RefundFromStatus != "" {
				target = *b.RefundFromStatus
			} else if b.Status != BookingStatusRefundPending {
				target = b.Status
			}
			if !CanTransitionBooking(b.Status, target) {
				target = BookingStatusPaid
			}
			bookingUpdates["status"] = target
			bookingUpdates["refund_from_status"] = nil
		}
	}
	if err := s.repo.UpdateBookingFields(ctx, b.ID, bookingUpdates); err != nil {
		return dberr.Map(err, "", "")
	}
	if s.refundSuccessHook != nil {
		ev := RefundSuccessEvent{
			MerchantID: b.MerchantID,
			BookingID:  b.ID,
			SessionID:  b.SessionID,
			RefundID:   rf.ID,
			PaymentID:  pay.ID,
			AmountFen:  rf.AmountFen,
			Now:        now.UTC(),
		}
		if err := s.refundSuccessHook(db.TxContext(ctx, tx), tx, ev); err != nil {
			return err
		}
	}
	after := map[string]any{
		"refund_id":           rf.ID,
		"refund_no":           rf.RefundNo,
		"amount_fen":          rf.AmountFen,
		"refunded_amount_fen": sumSuccess,
		"payment_status":      payStatus,
		"booking_status":      bookingUpdates["status"],
	}
	if err := audit.Record(ctx, tx, s.systemEvent("merchant", b.MerchantID, "refund.succeeded", "refund", rf.ID,
		map[string]any{"status": rf.Status}, after)); err != nil {
		return err
	}
	return nil
}

// markRefundFailedTx 将退款单置为 failed，恢复订单状态并记录 refund_failed 对账工单。
func (s *Service) markRefundFailedTx(ctx context.Context, tx *gorm.DB, rf *Refund, pay *Payment, b *Booking, externalRef string, now time.Time, reason string) error {
	refUpdates := map[string]any{
		"status":       RefundStatusFailed,
		"completed_at": now,
		"updated_at":   now,
	}
	if externalRef != "" {
		refUpdates["external_ref"] = externalRef
	}
	if err := s.repo.UpdateRefundFields(ctx, rf.ID, refUpdates); err != nil {
		return dberr.Map(err, "", "")
	}
	extRef := firstNonEmpty(externalRef, derefStr(rf.ExternalRef), rf.RefundNo)
	rc := &ReconcileCase{
		ID:                idgen.NewAt(now, nil),
		Type:              ReconcileRefundFailed,
		Provider:          rf.Provider,
		ExternalRef:       extRef,
		PaymentID:         strPtr(pay.ID),
		BookingID:         strPtr(b.ID),
		ExpectedAmountFen: intPtr(rf.AmountFen),
		ActualAmountFen:   intPtr(0),
		Status:            ReconcileStatusOpen,
		PayloadJSON:       strPtr(mustJSON(map[string]any{"refund_id": rf.ID, "refund_no": rf.RefundNo, "reason": reason})),
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := s.repo.CreateReconcileCase(ctx, rc); err != nil {
		return mapWriteErr(err, "对账工单已存在", true)
	}
	// 只有在该笔失败后不存在其他处理中退款时，才恢复订单状态。
	others, err := s.repo.ListRefundsByBooking(ctx, b.ID)
	if err != nil {
		return dberr.Map(err, "", "")
	}
	hasActiveOther := false
	for _, o := range others {
		if o.ID == rf.ID {
			continue
		}
		if o.Status == RefundStatusPending || o.Status == RefundStatusProcessing || o.Status == RefundStatusSuccess {
			hasActiveOther = true
			break
		}
	}
	if !hasActiveOther && b.Status == BookingStatusRefundPending {
		target := BookingStatusPaid
		if b.RefundFromStatus != nil && *b.RefundFromStatus != "" {
			target = *b.RefundFromStatus
		}
		if CanTransitionBooking(b.Status, target) {
			if err := s.repo.UpdateBookingFields(ctx, b.ID, map[string]any{
				"status": target, "refund_from_status": nil, "updated_at": now,
			}); err != nil {
				return dberr.Map(err, "", "")
			}
		}
	}
	if err := audit.Record(ctx, tx, s.systemEvent("merchant", b.MerchantID, "refund.failed", "refund", rf.ID,
		map[string]any{"status": rf.Status}, map[string]any{"status": RefundStatusFailed, "reason": reason, "reconcile_case_id": rc.ID})); err != nil {
		return err
	}
	return nil
}

// ProcessRefundEvent 处理已验签的退款回调事件。
func (s *Service) ProcessRefundEvent(ctx context.Context, ev *CallbackEvent) error {
	if ev == nil {
		return apperr.Validation("回调事件为空")
	}
	provider := strings.ToLower(strings.TrimSpace(ev.Provider))
	if provider == "" {
		return apperr.Validation("回调缺少渠道标识")
	}
	return s.withWriteTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		now := s.now()
		rf, err := s.findRefundForCallback(txCtx, provider, ev)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if rf == nil {
			rc := &ReconcileCase{
				ID:              idgen.NewAt(now, nil),
				Type:            ReconcileOrphanCallback,
				Provider:        provider,
				ExternalRef:     firstNonEmpty(ev.ExternalRef, ev.RefundNo, ev.PaymentID, "unknown"),
				ActualAmountFen: intPtr(ev.AmountFen),
				Status:          ReconcileStatusOpen,
				PayloadJSON:     payloadJSONOrEmpty(ev.RawBody, ev),
				CreatedAt:       now,
				UpdatedAt:       now,
			}
			if err := s.repo.CreateReconcileCase(txCtx, rc); err != nil {
				return mapWriteErr(err, "对账工单已存在", true)
			}
			return nil
		}
		b, err := s.repo.LockBookingByID(txCtx, rf.BookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if b == nil {
			return apperr.NotFound("订单不存在")
		}
		pay, err := s.repo.LockPaymentByID(txCtx, rf.PaymentID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if pay == nil {
			return apperr.NotFound("支付单不存在")
		}
		rf, err = s.repo.LockRefundByID(txCtx, rf.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if rf == nil {
			return nil
		}
		if rf.Status == RefundStatusSuccess || rf.Status == RefundStatusFailed || rf.Status == RefundStatusCancelled {
			return nil
		}
		if ev.AmountFen != rf.AmountFen {
			rc := &ReconcileCase{
				ID:                idgen.NewAt(now, nil),
				Type:              ReconcileAmountMismatch,
				Provider:          rf.Provider,
				ExternalRef:       firstNonEmpty(ev.ExternalRef, ev.RefundNo, rf.RefundNo),
				PaymentID:         strPtr(pay.ID),
				BookingID:         strPtr(b.ID),
				ExpectedAmountFen: intPtr(rf.AmountFen),
				ActualAmountFen:   intPtr(ev.AmountFen),
				Status:            ReconcileStatusOpen,
				PayloadJSON:       payloadJSONOrEmpty(ev.RawBody, ev),
				CreatedAt:         now,
				UpdatedAt:         now,
			}
			if err := s.repo.CreateReconcileCase(txCtx, rc); err != nil {
				return mapWriteErr(err, "对账工单已存在", true)
			}
			return nil
		}
		if ev.Status == "failed" {
			return s.markRefundFailedTx(txCtx, tx, rf, pay, b, firstNonEmpty(ev.ExternalRef, ev.RefundNo), now, "退款回调失败")
		}
		extRef := firstNonEmpty(ev.ExternalRef, ev.RefundNo, derefStr(rf.ExternalRef))
		return s.completeRefundSuccessTx(txCtx, tx, rf, pay, b, extRef, now)
	})
}

func (s *Service) findRefundForCallback(ctx context.Context, provider string, ev *CallbackEvent) (*Refund, error) {
	if ev.ExternalRef != "" {
		rf, err := s.repo.GetRefundByProviderExternalRef(ctx, provider, ev.ExternalRef)
		if err != nil {
			return nil, err
		}
		if rf != nil {
			return rf, nil
		}
	}
	if ev.RefundNo != "" {
		rf, err := s.repo.GetRefundByRefundNo(ctx, ev.RefundNo)
		if err != nil {
			return nil, err
		}
		if rf != nil && rf.Provider == provider {
			return rf, nil
		}
	}
	return nil, nil
}

// AdminRefund 平台管理员发起退款（未核销/已核销均可，需通过退款工单留存审计）。
// amountFen 为 0 且未指定时表示退还全部剩余可退金额；累计退款不得超过已支付金额。
func (s *Service) AdminRefund(ctx context.Context, access Access, bookingID string, amountFen int, amountProvided bool, reason, idempotencyKey string) (*Refund, *Booking, error) {
	if !access.IsAdmin {
		return nil, nil, apperr.Forbidden("仅平台管理员可操作")
	}
	reason = strings.TrimSpace(reason)
	if runeLen(reason) > 255 {
		return nil, nil, validationErr("退款原因长度不能超过 255 个字符", map[string]string{"reason": "长度超出限制"})
	}
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if runeLen(idempotencyKey) > 255 {
		return nil, nil, validationErr("幂等键长度不能超过 255 个字符", map[string]string{"idempotency_key": "长度超出限制"})
	}
	if amountProvided && amountFen < 0 {
		return nil, nil, validationErr("退款金额不能为负数", map[string]string{"amount_fen": "必须大于等于 0"})
	}
	var outRefund *Refund
	var outBooking *Booking
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		now := s.now()
		b, err := s.repo.LockBookingByID(txCtx, bookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if b == nil {
			return apperr.NotFound("订单不存在")
		}
		if idempotencyKey != "" {
			existing, err := s.repo.GetRefundByMerchantAndKey(txCtx, b.MerchantID, idempotencyKey)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			if existing != nil {
				if amountProvided && amountFen != 0 && amountFen != existing.AmountFen {
					return apperr.IdempotencyConflict("")
				}
				outRefund = existing
				cur, err := s.repo.GetBookingByID(txCtx, b.ID)
				if err != nil {
					return dberr.Map(err, "", "")
				}
				outBooking = cur
				return nil
			}
		}
		switch b.Status {
		case BookingStatusPaid, BookingStatusConfirmed, BookingStatusRedeemed, BookingStatusClosedNoShow:
		default:
			return apperr.InvalidStateTransition(b.Status, BookingStatusRefundPending, "当前订单状态不支持退款")
		}
		pay, err := s.repo.GetLatestPaymentByBooking(txCtx, b.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if pay != nil {
			pay, err = s.repo.LockPaymentByID(txCtx, pay.ID)
			if err != nil {
				return dberr.Map(err, "", "")
			}
		}
		if pay == nil || (pay.Status != PaymentStatusPaid && pay.Status != PaymentStatusPartiallyRefunded) {
			return apperr.InvalidStateTransition(b.Status, BookingStatusRefundPending, "订单没有可退款的支付记录")
		}
		activeRefunded, err := s.repo.SumActiveRefundFen(txCtx, b.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		remaining := pay.AmountFen - activeRefunded
		if remaining <= 0 {
			return apperr.RuleViolation("累计退款金额不能超过支付金额")
		}
		amount := amountFen
		if !amountProvided || amount == 0 {
			amount = remaining
		}
		if amount > remaining {
			return apperr.RuleViolation("累计退款金额不能超过支付金额")
		}
		key := idempotencyKey
		if key == "" {
			key = "admin:" + b.ID + ":" + idgen.NewAt(now, nil)
		}
		var reasonPtr *string
		if reason != "" {
			reasonPtr = strPtr(reason)
		} else {
			reasonPtr = strPtr("平台管理员退款")
		}
		refund := &Refund{
			ID:             idgen.NewAt(now, nil),
			PaymentID:      pay.ID,
			BookingID:      b.ID,
			MerchantID:     b.MerchantID,
			Provider:       pay.Provider,
			RefundNo:       "RF" + idgen.NewAt(now, nil),
			AmountFen:      amount,
			Reason:         reasonPtr,
			Status:         RefundStatusPending,
			RequestedBy:    access.UserID,
			ApprovedBy:     strPtr(access.UserID),
			IdempotencyKey: key,
			RequestedAt:    &now,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if err := s.repo.CreateRefund(txCtx, refund); err != nil {
			return mapWriteErr(err, "退款记录已存在", true)
		}
		previousStatus := b.Status
		// 未核销订单（paid/confirmed）进入退款流程即释放库存/时段；已核销/爽约不释放。
		if previousStatus == BookingStatusPaid || previousStatus == BookingStatusConfirmed {
			if err := s.tradeSvc.ReleaseBookingInventory(txCtx, b.ID); err != nil {
				return err
			}
		}
		if err := s.repo.UpdateBookingFields(txCtx, b.ID, map[string]any{
			"status": BookingStatusRefundPending, "refund_from_status": previousStatus, "updated_at": now,
		}); err != nil {
			return dberr.Map(err, "", "")
		}
		if err := s.enqueueRefundExecute(txCtx, refund, now); err != nil {
			return err
		}
		if err := audit.Record(txCtx, tx, access.event("merchant", b.MerchantID, "booking.refund_request", "booking", b.ID,
			map[string]any{"status": previousStatus},
			map[string]any{"status": BookingStatusRefundPending, "refund_id": refund.ID, "amount_fen": amount, "reason": reason})); err != nil {
			return err
		}
		updated, err := s.repo.GetBookingByID(txCtx, b.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		outRefund = refund
		outBooking = updated
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return outRefund, outBooking, nil
}

// ---- 对账工单与 outbox 查询 ----

// ListReconcileCases 平台管理员分页查询对账异常工单。
func (s *Service) ListReconcileCases(ctx context.Context, access Access, status *string, offset, limit int) ([]ReconcileCase, int64, error) {
	if !access.IsAdmin {
		return nil, 0, apperr.Forbidden("仅平台管理员可操作")
	}
	rows, total, err := s.repo.ListReconcileCases(ctx, status, offset, limit)
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// ResolveReconcileCase 平台管理员处理对账异常工单（open → resolved/ignored）。
func (s *Service) ResolveReconcileCase(ctx context.Context, access Access, caseID, status, resolution string) (*ReconcileCase, error) {
	if !access.IsAdmin {
		return nil, apperr.Forbidden("仅平台管理员可操作")
	}
	status = strings.ToLower(strings.TrimSpace(status))
	if status == "" {
		status = ReconcileStatusResolved
	}
	if status != ReconcileStatusResolved && status != ReconcileStatusIgnored {
		return nil, validationErr("处理状态非法", map[string]string{"status": "仅支持 resolved/ignored"})
	}
	resolution = strings.TrimSpace(resolution)
	if runeLen(resolution) > 512 {
		return nil, validationErr("处理结论长度不能超过 512 个字符", map[string]string{"resolution": "长度超出限制"})
	}
	var out *ReconcileCase
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		now := s.now()
		rc, err := s.repo.LockReconcileCaseByID(txCtx, caseID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if rc == nil {
			return apperr.NotFound("对账工单不存在")
		}
		if rc.Status != ReconcileStatusOpen {
			return apperr.InvalidStateTransition(rc.Status, status, "对账工单已处理")
		}
		updates := map[string]any{
			"status":      status,
			"resolved_by": access.UserID,
			"resolved_at": now,
			"updated_at":  now,
		}
		if resolution != "" {
			updates["resolution"] = resolution
		}
		if err := s.repo.UpdateReconcileCaseFields(txCtx, rc.ID, updates); err != nil {
			return dberr.Map(err, "", "")
		}
		if err := audit.Record(txCtx, tx, access.event("platform", "reconcile", "reconcile_case.resolve", "reconcile_case", rc.ID,
			map[string]any{"status": rc.Status}, map[string]any{"status": status, "resolution": resolution})); err != nil {
			return err
		}
		updated, err := s.repo.GetReconcileCaseByID(txCtx, rc.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		out = updated
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ListOutboxTasks 平台管理员分页查询 outbox 任务。
func (s *Service) ListOutboxTasks(ctx context.Context, access Access, status *string, offset, limit int) ([]OutboxTask, int64, error) {
	if !access.IsAdmin {
		return nil, 0, apperr.Forbidden("仅平台管理员可操作")
	}
	rows, total, err := s.repo.ListOutboxTasks(ctx, status, offset, limit)
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// HandleRefundExecutionDead 在 refund.execute 任务进入死信时调用：
// 将仍处于待处理/处理中的退款单置为 failed、恢复订单状态并记录 refund_failed 对账工单。
func (s *Service) HandleRefundExecutionDead(ctx context.Context, refundID, lastError string) error {
	return s.withWriteTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		now := s.now()
		rf0, err := s.repo.GetRefundByID(txCtx, refundID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if rf0 == nil {
			return nil
		}
		if rf0.Status == RefundStatusSuccess || rf0.Status == RefundStatusFailed || rf0.Status == RefundStatusCancelled {
			return nil
		}
		b, err := s.repo.LockBookingByID(txCtx, rf0.BookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if b == nil {
			return nil
		}
		pay, err := s.repo.LockPaymentByID(txCtx, rf0.PaymentID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if pay == nil {
			return nil
		}
		rf, err := s.repo.LockRefundByID(txCtx, rf0.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if rf == nil || rf.Status == RefundStatusSuccess || rf.Status == RefundStatusFailed || rf.Status == RefundStatusCancelled {
			return nil
		}
		return s.markRefundFailedTx(txCtx, tx, rf, pay, b, derefStr(rf.ExternalRef), now, firstNonEmpty(lastError, "退款任务超过最大重试次数"))
	})
}

// ---- 小工具 ----

func (s *Service) systemEvent(scopeType, scopeID, action, targetType, targetID string, before, after any) audit.Event {
	return audit.Event{
		ActorID:    "",
		ActorType:  audit.ActorTypeSystem,
		ScopeType:  scopeType,
		ScopeID:    scopeID,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		Before:     before,
		After:      after,
	}
}

func intPtr(v int) *int { return &v }

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil || len(b) == 0 {
		return "{}"
	}
	return string(b)
}

func payloadJSONOrEmpty(raw []byte, fallback any) *string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed != "" && json.Valid([]byte(trimmed)) {
		return strPtr(trimmed)
	}
	return strPtr(mustJSON(fallback))
}

func stringFromAny(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	}
	return ""
}
