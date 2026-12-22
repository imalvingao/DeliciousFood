package payment

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/dberr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
)

const redeemTokenTTL = 10 * time.Minute

type redeemTokenPayload struct {
	BookingID string `json:"booking_id"`
	ExpiresAt int64  `json:"exp"`
}

// GenerateRedeemToken 为已确认订单生成短期签名核销凭证（仅下单顾客本人或平台管理员）。
func (s *Service) GenerateRedeemToken(ctx context.Context, access Access, bookingID string) (string, time.Time, error) {
	b, err := s.repo.GetBookingByID(ctx, bookingID)
	if err != nil {
		return "", time.Time{}, dberr.Map(err, "", "")
	}
	if b == nil {
		return "", time.Time{}, apperr.NotFound("订单不存在")
	}
	if !(access.IsAdmin || (access.UserID != "" && access.UserID == b.UserID)) {
		return "", time.Time{}, apperr.Forbidden("没有操作权限")
	}
	if b.Status == BookingStatusRedeemed {
		return "", time.Time{}, apperr.Gone("订单已核销")
	}
	if b.Status != BookingStatusConfirmed {
		return "", time.Time{}, apperr.InvalidStateTransition(b.Status, BookingStatusRedeemed, "仅已确认订单可生成核销凭证")
	}
	now := s.now()
	exp := now.Add(redeemTokenTTL)
	token, err := s.signRedeemToken(b.ID, exp)
	if err != nil {
		return "", time.Time{}, apperr.Internal("")
	}
	return token, exp, nil
}

func (s *Service) signRedeemToken(bookingID string, exp time.Time) (string, error) {
	payload, err := json.Marshal(redeemTokenPayload{BookingID: bookingID, ExpiresAt: exp.UTC().Unix()})
	if err != nil {
		return "", err
	}
	p := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(s.opts.TokenSecret))
	mac.Write([]byte(p))
	sig := hex.EncodeToString(mac.Sum(nil))
	return p + "." + sig, nil
}

func (s *Service) verifyRedeemToken(token string) (string, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", apperr.Validation("核销凭证格式非法")
	}
	mac := hmac.New(sha256.New, []byte(s.opts.TokenSecret))
	mac.Write([]byte(parts[0]))
	want := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(strings.ToLower(parts[1])), []byte(want)) {
		return "", apperr.Validation("核销凭证签名非法")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", apperr.Validation("核销凭证格式非法")
	}
	var p redeemTokenPayload
	if err := json.Unmarshal(raw, &p); err != nil || strings.TrimSpace(p.BookingID) == "" || p.ExpiresAt <= 0 {
		return "", apperr.Validation("核销凭证负载非法")
	}
	if s.now().Unix() >= p.ExpiresAt {
		return "", apperr.Gone("核销凭证已过期")
	}
	return p.BookingID, nil
}

func looksLikeRedeemToken(code string) bool {
	return strings.Count(strings.TrimSpace(code), ".") == 1
}

// RedemptionLookupResult 是商户核销查询结果。
type RedemptionLookupResult struct {
	Booking   CreateBookingView
	CanRedeem bool
	Reason    string
}

// MerchantLookup 商户扫码/输入凭证查询订单是否可核销。code 可为核销凭证（redeem_token）或订单号。
func (s *Service) MerchantLookup(ctx context.Context, access Access, code string) (*RedemptionLookupResult, error) {
	if access.MerchantID == "" || !access.merchantRole() {
		return nil, apperr.Forbidden("没有操作权限")
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, validationErr("核销码不能为空", map[string]string{"code": "必填"})
	}
	var b *Booking
	var err error
	if looksLikeRedeemToken(code) {
		var bookingID string
		bookingID, err = s.verifyRedeemToken(code)
		if err == nil {
			b, err = s.repo.GetBookingByID(ctx, bookingID)
		}
	} else {
		b, err = s.repo.GetBookingByBookingNo(ctx, code)
	}
	if err != nil {
		if ae := apperr.From(err); ae != nil && ae.Code != apperr.CodeInternalError {
			return nil, ae
		}
		return nil, dberr.Map(err, "", "")
	}
	if b == nil || b.MerchantID != access.MerchantID {
		return nil, apperr.NotFound("订单不存在")
	}
	view, err := s.buildBookingView(ctx, b)
	if err != nil {
		return nil, err
	}
	res := &RedemptionLookupResult{Booking: *view, CanRedeem: true}
	if b.Status == BookingStatusRedeemed || view.Redemption != nil {
		res.CanRedeem = false
		res.Reason = "订单已核销，不可重复核销"
	} else if b.Status != BookingStatusConfirmed {
		res.CanRedeem = false
		res.Reason = "订单当前状态不可核销: " + b.Status
	}
	return res, nil
}

// MerchantRedeemResult 是核销结果。
type MerchantRedeemResult struct {
	Booking    CreateBookingView
	Redemption Redemption
}

// MerchantRedeem 商户核销：支持订单号或签名核销凭证（凭证优先），同一订单仅可成功核销一次。
func (s *Service) MerchantRedeem(ctx context.Context, access Access, bookingNo, redeemToken string) (*MerchantRedeemResult, error) {
	if access.MerchantID == "" || !access.merchantRole() {
		return nil, apperr.Forbidden("没有操作权限")
	}
	bookingNo = strings.TrimSpace(bookingNo)
	redeemToken = strings.TrimSpace(redeemToken)
	if redeemToken != "" {
		bookingID, err := s.verifyRedeemToken(redeemToken)
		if err != nil {
			return nil, err
		}
		return s.redeemBooking(ctx, access, bookingID, redeemToken, RedeemMethodMerchantScan)
	}
	if bookingNo == "" {
		return nil, validationErr("请输入订单号或出示核销凭证", map[string]string{"booking_no": "与 redeem_token 至少填写一项"})
	}
	b, err := s.repo.GetBookingByBookingNo(ctx, bookingNo)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if b == nil || b.MerchantID != access.MerchantID {
		return nil, apperr.NotFound("订单不存在")
	}
	return s.redeemBooking(ctx, access, b.ID, bookingNo, RedeemMethodStaffConfirm)
}

// RedeemBookingByID 按订单 ID 核销（POST /v1/bookings/{id}/redeem）。
func (s *Service) RedeemBookingByID(ctx context.Context, access Access, bookingID, code string) (*MerchantRedeemResult, error) {
	if access.MerchantID == "" || !access.merchantRole() {
		return nil, apperr.Forbidden("没有操作权限")
	}
	// 按订单 ID 核销属于商户人工确认（staff_confirm）；顾客扫码核销走 POST /v1/merchant/redemptions。
	return s.redeemBooking(ctx, access, bookingID, strings.TrimSpace(code), RedeemMethodStaffConfirm)
}

func (s *Service) redeemBooking(ctx context.Context, access Access, bookingID, rawCode, method string) (*MerchantRedeemResult, error) {
	var result *MerchantRedeemResult
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		now := s.now()
		b, err := s.repo.LockBookingByID(txCtx, bookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if b == nil || b.MerchantID != access.MerchantID {
			return apperr.NotFound("订单不存在")
		}
		existing, err := s.repo.GetRedemptionByBooking(txCtx, b.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if b.Status == BookingStatusRedeemed || existing != nil {
			return apperr.AlreadyRedeemed("订单已核销，不可重复核销")
		}
		if b.Status != BookingStatusConfirmed {
			return apperr.InvalidStateTransition(b.Status, BookingStatusRedeemed, "仅已确认订单可核销")
		}
		hashInput := rawCode
		if hashInput == "" {
			hashInput = b.BookingNo
		}
		codeHash := hashRedeemCode(hashInput)
		shortCode := rawCode
		if runeLen(shortCode) > 32 {
			r := []rune(shortCode)
			shortCode = string(r[:32])
		}
		if shortCode == "" {
			shortCode = b.BookingNo
		}
		red := &Redemption{
			ID:         idgen.NewAt(now, nil),
			BookingID:  b.ID,
			MerchantID: b.MerchantID,
			CodeHash:   strPtr(codeHash),
			Code:       strPtr(shortCode),
			Method:     method,
			RedeemedBy: access.UserID,
			RedeemedAt: now,
			CreatedAt:  now,
			UpdatedAt:  now,
		}
		if err := s.repo.CreateRedemption(txCtx, red); err != nil {
			if dberr.IsDuplicate(err) {
				return apperr.AlreadyRedeemed("订单已核销，不可重复核销")
			}
			return mapWriteErr(err, "核销记录已存在", true)
		}
		if err := s.repo.UpdateBookingFields(txCtx, b.ID, map[string]any{
			"status": BookingStatusRedeemed, "redeemed_at": now, "updated_at": now,
		}); err != nil {
			return dberr.Map(err, "", "")
		}
		if err := audit.Record(txCtx, tx, access.event("merchant", b.MerchantID, "booking.redeem", "booking", b.ID,
			map[string]any{"status": b.Status},
			map[string]any{"status": BookingStatusRedeemed, "redemption_id": red.ID, "method": method, "redeemed_by": access.UserID})); err != nil {
			return err
		}
		updated, err := s.repo.GetBookingByID(txCtx, b.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if updated == nil {
			updated = b
			updated.Status = BookingStatusRedeemed
			updated.RedeemedAt = &now
		}
		view, err := s.buildBookingView(txCtx, updated)
		if err != nil {
			return err
		}
		result = &MerchantRedeemResult{Booking: *view, Redemption: *red}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
