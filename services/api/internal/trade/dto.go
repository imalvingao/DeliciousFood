package trade

import (
	"strings"
	"time"

	"github.com/oapi-codegen/nullable"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
)

// 本文件负责 trade 模块领域模型 → OpenAPI 生成类型（httpapi.*）的 DTO 转换。

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	v := t.UTC()
	return &v
}

func strPtr(s string) *string { return &s }

func blankToNil(p *string) *string {
	if p == nil {
		return nil
	}
	v := strings.TrimSpace(*p)
	if v == "" {
		return nil
	}
	return &v
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func intPtr(v int) *int { return &v }

func boolPtr(v bool) *bool { return &v }

func nullableWithValue[T any](v T) nullable.Nullable[T] {
	return nullable.NewNullableWithValue(v)
}

func nullableNull[T any]() nullable.Nullable[T] {
	return nullable.NewNullNullable[T]()
}

// DishDTO 转换菜品。
func DishDTO(d Dish) httpapi.Dish {
	return httpapi.Dish{
		Id:          d.ID,
		MerchantId:  d.MerchantID,
		Name:        d.Name,
		Description: d.Description,
		ImageUrl:    d.ImageURL,
		PriceFen:    d.PriceFen,
		Status:      httpapi.DishStatus(d.Status),
		CreatedAt:   timePtr(d.CreatedAt),
		UpdatedAt:   timePtr(d.UpdatedAt),
	}
}

// DishListDTO 转换菜品列表（保证非 nil 切片）。
func DishListDTO(rows []Dish) []httpapi.Dish {
	out := make([]httpapi.Dish, 0, len(rows))
	for _, r := range rows {
		out = append(out, DishDTO(r))
	}
	return out
}

// SessionMenuItemDTO 转换场次菜单项；库存唯一事实源为 capacity/sold_qty（remaining=capacity-sold_qty）。
func SessionMenuItemDTO(it SessionMenuItem) httpapi.SessionMenuItem {
	remaining := it.Capacity - it.SoldQty
	if remaining < 0 {
		remaining = 0
	}
	status := httpapi.SessionMenuItemStatus(it.Status)
	return httpapi.SessionMenuItem{
		Id:           it.ID,
		SessionId:    it.SessionID,
		DishId:       it.DishID,
		Name:         it.NameSnapshot,
		PriceFen:     it.PriceFen,
		TotalQty:     it.Capacity,
		SoldQty:      it.SoldQty,
		RemainingQty: intPtr(remaining),
		IsSoldOut:    boolPtr(it.IsSoldOut || it.Capacity-it.SoldQty <= 0),
		Status:       &status,
		CreatedAt:    timePtr(it.CreatedAt),
		UpdatedAt:    timePtr(it.UpdatedAt),
	}
}

// SessionMenuItemListDTO 转换场次菜单项列表（保证非 nil 切片）。
func SessionMenuItemListDTO(rows []SessionMenuItem) []httpapi.SessionMenuItem {
	out := make([]httpapi.SessionMenuItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, SessionMenuItemDTO(r))
	}
	return out
}

// TimeSlotDTO 转换时段（booked_count 即 reserved_qty，按订单维度计数）。
func TimeSlotDTO(t TimeSlot) httpapi.TimeSlot {
	return httpapi.TimeSlot{
		Id:          t.ID,
		SessionId:   t.SessionID,
		StartAt:     t.StartTime.UTC(),
		EndAt:       t.EndTime.UTC(),
		Capacity:    t.Capacity,
		BookedCount: intPtr(t.ReservedQty),
		Status:      httpapi.TimeSlotStatus(t.Status),
		CreatedAt:   timePtr(t.CreatedAt),
		UpdatedAt:   timePtr(t.UpdatedAt),
	}
}

// TimeSlotListDTO 转换时段列表（保证非 nil 切片）。
func TimeSlotListDTO(rows []TimeSlot) []httpapi.TimeSlot {
	out := make([]httpapi.TimeSlot, 0, len(rows))
	for _, r := range rows {
		out = append(out, TimeSlotDTO(r))
	}
	return out
}

// RuleSnapshotDTO 转换规则快照为 OpenAPI 类型。
func RuleSnapshotDTO(rs RuleSnapshot) httpapi.RuleSnapshot {
	return httpapi.RuleSnapshot{
		DepositRatioBp:    rs.DepositRatioBp,
		CancelCutoffHours: rs.CancelCutoffHours,
		RefundPolicyText:  rs.RefundPolicyText,
		MissedPolicyText:  rs.MissedPolicyText,
		RuleVersion:       rs.RuleVersion,
	}
}

// BusinessSessionDTO 转换场次（含可选菜单项与时段）。
func BusinessSessionDTO(s BusinessSession, items []SessionMenuItem, slots []TimeSlot) httpapi.BusinessSession {
	view := httpapi.BusinessSession{
		Id:           s.ID,
		MerchantId:   s.MerchantID,
		CityId:       strPtr(s.CityID),
		Day:          openapi_types.Date{Time: s.Day.UTC()},
		Title:        s.Title,
		StartAt:      s.StartAt.UTC(),
		EndAt:        s.EndAt.UTC(),
		Address:      s.Address,
		Lat:          s.Lat,
		Lng:          s.Lng,
		Status:       httpapi.BusinessSessionStatus(s.Status),
		Note:         s.Note,
		RuleSnapshot: ruleSnapshotPtr(s.RuleSnapshotJSON),
		PublishedAt:  s.PublishedAt,
		CreatedAt:    timePtr(s.CreatedAt),
		UpdatedAt:    timePtr(s.UpdatedAt),
	}
	if items != nil {
		list := SessionMenuItemListDTO(items)
		view.Items = &list
	}
	if slots != nil {
		list := TimeSlotListDTO(slots)
		view.Slots = &list
	}
	return view
}

// BusinessSessionListDTO 转换场次列表（不含菜单项与时段）。
func BusinessSessionListDTO(rows []BusinessSession) []httpapi.BusinessSession {
	out := make([]httpapi.BusinessSession, 0, len(rows))
	for _, r := range rows {
		out = append(out, BusinessSessionDTO(r, nil, nil))
	}
	return out
}

// BusinessSessionDetailDTO 转换场次详情（含订单汇总）。
func BusinessSessionDetailDTO(s BusinessSession, items []SessionMenuItem, slots []TimeSlot, summary OrderSummary) httpapi.BusinessSessionDetail {
	paid := summary.PaidCount
	redeemed := summary.RedeemedCount
	revenue := summary.RevenueFen
	return httpapi.BusinessSessionDetail{
		Session: BusinessSessionDTO(s, items, slots),
		OrdersSummary: &struct {
			PaidCount     *int `json:"paid_count,omitempty"`
			RedeemedCount *int `json:"redeemed_count,omitempty"`
			RevenueFen    *int `json:"revenue_fen,omitempty"`
		}{
			PaidCount:     &paid,
			RedeemedCount: &redeemed,
			RevenueFen:    &revenue,
		},
	}
}

// PrepSummaryDTO 转换备菜汇总。
func PrepSummaryDTO(sessionID string, items []SessionMenuItem, itemSold map[string]int, slots []TimeSlot, slotSummary map[string]SlotBookingRow, now time.Time) httpapi.PrepSummary {
	itemSummary := make([]struct {
		Name     string `json:"name"`
		SoldQty  int    `json:"sold_qty"`
		TotalQty int    `json:"total_qty"`
	}, 0, len(items))
	for _, it := range items {
		itemSummary = append(itemSummary, struct {
			Name     string `json:"name"`
			SoldQty  int    `json:"sold_qty"`
			TotalQty int    `json:"total_qty"`
		}{Name: it.NameSnapshot, SoldQty: itemSold[it.ID], TotalQty: it.Capacity})
	}
	slotRows := make([]struct {
		BookingCount *int   `json:"booking_count,omitempty"`
		PartyCount   int    `json:"party_count"`
		SlotId       string `json:"slot_id"`
	}, 0, len(slots))
	for _, sl := range slots {
		row := slotSummary[sl.ID]
		bc := row.BookingCount
		slotRows = append(slotRows, struct {
			BookingCount *int   `json:"booking_count,omitempty"`
			PartyCount   int    `json:"party_count"`
			SlotId       string `json:"slot_id"`
		}{SlotId: sl.ID, BookingCount: &bc, PartyCount: row.PartyCount})
	}
	return httpapi.PrepSummary{
		SessionId:          sessionID,
		GeneratedAt:        timePtr(now),
		SessionItemSummary: itemSummary,
		SlotSummary:        slotRows,
	}
}

// MerchantPublicDTO 转换公开商户信息。
func MerchantPublicDTO(m MerchantRow) httpapi.MerchantPublic {
	return httpapi.MerchantPublic{
		Id:          m.ID,
		Name:        m.Name,
		Category:    m.Category,
		Description: m.Description,
		Address:     m.Address,
		CityId:      strPtr(m.CityID),
		Lat:         m.Lat,
		Lng:         m.Lng,
	}
}

// MerchantTodayDTO 转换商户今日主页（无当前场次时 session 为显式 null）。
func MerchantTodayDTO(m MerchantRow, session *BusinessSession, items []SessionMenuItem, slots []TimeSlot, next *BusinessSession, rule RuleSnapshot) httpapi.MerchantTodayResponse {
	resp := httpapi.MerchantTodayResponse{
		Merchant:     MerchantPublicDTO(m),
		RuleSnapshot: RuleSnapshotDTO(rule),
		Contents:     []httpapi.ContentPost{},
		IdeasPreview: []httpapi.CoCreationIdea{},
	}
	if session != nil {
		resp.Session = nullableWithValue(BusinessSessionDTO(*session, items, slots))
	} else {
		resp.Session = nullableNull[httpapi.BusinessSession]()
	}
	if next != nil {
		resp.NextSession = nullableWithValue(BusinessSessionDTO(*next, nil, nil))
	} else {
		resp.NextSession = nullableNull[httpapi.BusinessSession]()
	}
	return resp
}

// BookingDTO 转换订单（含规则快照与订单明细）。
func BookingDTO(b BookingRow, items []BookingItemRow) httpapi.Booking {
	var rule *httpapi.RuleSnapshot
	if rs, ok := parseRuleSnapshot(b.RuleSnapshotJSON); ok {
		v := RuleSnapshotDTO(rs)
		rule = &v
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
		PayableAmountFen:  b.PayableAmountFen,
		DepositAmountFen:  intPtr(b.DepositFen),
		ItemsAmountFen:    intPtr(b.TotalAmountFen),
		ContactName:       b.ContactName,
		ContactPhone:      b.ContactPhone,
		Remark:            b.Remark,
		RuleSnapshot:      rule,
		ExpiresAt:         b.ExpiresAt,
		PaidAt:            b.PaidAt,
		CancelledAt:       b.CancelledAt,
		RedeemedAt:        b.RedeemedAt,
		RefundedAmountFen: intPtr(b.RefundedAmountFen),
		CreatedAt:         timePtr(b.CreatedAt),
		UpdatedAt:         timePtr(b.UpdatedAt),
	}
	if items != nil {
		list := make([]httpapi.BookingItem, 0, len(items))
		for _, it := range items {
			list = append(list, httpapi.BookingItem{
				Id:                it.ID,
				BookingId:         strPtr(it.BookingID),
				SessionMenuItemId: it.SessionMenuItemID,
				Name:              it.DishNameSnapshot,
				Qty:               it.Qty,
				UnitPriceFen:      it.UnitPriceFen,
				SubtotalFen:       it.AmountFen,
			})
		}
		view.Items = &list
	}
	return view
}

// RefundDTO 转换退款单；DB status=success 对应 API succeeded。
func RefundDTO(r RefundRow) httpapi.Refund {
	status := httpapi.RefundStatus(r.Status)
	if r.Status == RefundStatusSuccess {
		status = httpapi.RefundStatusSucceeded
	}
	return httpapi.Refund{
		Id:               r.ID,
		PaymentId:        r.PaymentID,
		BookingId:        r.BookingID,
		AmountFen:        r.AmountFen,
		Reason:           r.Reason,
		Status:           status,
		ProviderRefundId: r.ExternalRef,
		RefundedAt:       r.CompletedAt,
		CreatedAt:        timePtr(r.CreatedAt),
		UpdatedAt:        timePtr(r.UpdatedAt),
	}
}
