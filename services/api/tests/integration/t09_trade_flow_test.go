package integration

// T09 集成测试（续）：菜单项/售罄、时段、备菜汇总、公开查询、顾客确认/退款触发、并发库存/时段、功能开关与授权。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/trade"
)

func t09RawIsNull(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return s == "" || s == "null"
}

func t09ExpectSvcErr(t *testing.T, err error, wantCode, label string) *apperr.E {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: 期望错误 %s，但返回 nil", label, wantCode)
	}
	ae := apperr.From(err)
	if ae.Code != wantCode {
		t.Fatalf("%s: code=%q message=%q want=%q raw=%v", label, ae.Code, ae.Message, wantCode, err)
	}
	return ae
}

func t09IntPtr(v int) *int { return &v }

// ---- 7. 场次菜单项更新与售罄边界 ----

func TestT09MenuItemUpdateAndSoldOut(t *testing.T) {
	f, gdb := t09Setup(t)
	owner := f.tokens["owner"]
	d1 := t09CreateDishHTTP(t, f, owner, "TEST_菜A", 3800)
	d2 := t09CreateDishHTTP(t, f, owner, "TEST_菜B", 2800)

	body := t09SessionBody("2026-02-01", "TEST_售罄场", "2026-02-01T11:00:00Z", "2026-02-01T15:00:00Z",
		t09ItemsJSON(t09ItemEntry(d1.ID, 3800, 5), t09ItemEntry(d2.ID, 2800, 2))+
			t09SlotsJSON(t09SlotEntry("2026-02-01T11:00:00Z", "2026-02-01T12:30:00Z", 3)))
	draft := t09CreateDraft(t, f, owner, body)
	pub := t09PublishOK(t, f, owner, draft.ID)
	sid := pub.ID
	slotID := pub.Slots[0].ID
	item1 := t09ItemByDish(t, pub.Items, d1.ID)
	item2 := t09ItemByDish(t, pub.Items, d2.ID)

	// 已确认订单（不受后续售罄影响）
	confirmed := t09BookingBase(f, t09ID(121), sid, "confirmed")
	confirmed.SlotID = &slotID
	t09InsertBooking(t, gdb, confirmed)
	t09InsertBookingItem(t, gdb, t09ID(221), confirmed.ID, item1.ID, d1.ID, "TEST_菜A", 2, 3800)

	svc := t09Service(gdb)
	ctx := context.Background()

	// 7.1 手动售罄后不可再预订
	w := f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+item1.ID, owner, `{"is_sold_out":true}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "手动售罄")
	soldOut := t09Decode[t09MenuItem](t, w, "手动售罄")
	t09Equal(t, "手动售罄 is_sold_out", t09DerefBool(soldOut.IsSoldOut), true)
	t09Equal(t, "手动售罄 remaining_qty", t09DerefInt(soldOut.RemainingQty), 5)
	t09Equal(t, "DB is_sold_out", t09QueryInt(t, gdb, "SELECT is_sold_out AS v FROM session_menu_item WHERE id = ?", item1.ID), 1)

	ae := t09ExpectSvcErr(t, func() error {
		_, err := svc.AdjustSessionMenuItemSoldQty(ctx, item1.ID, 1)
		return err
	}(), "STOCK_INSUFFICIENT", "售罄后占用库存")
	t09Equal(t, "售罄后占用提示", ae.Message, "库存不足")

	// 已确认订单与明细不受影响
	t09Equal(t, "已确认订单状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", confirmed.ID), "confirmed")
	t09Equal(t, "已确认订单明细数量", t09QueryInt(t, gdb, "SELECT qty AS v FROM booking_item WHERE id = ?", t09ID(221)), 2)
	t09Equal(t, "售罄后 sold_qty 未变", t09QueryInt(t, gdb, "SELECT sold_qty AS v FROM session_menu_item WHERE id = ?", item1.ID), 0)

	// 7.2 取消售罄后恢复可售
	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+item1.ID, owner, `{"is_sold_out":false}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "取消售罄")
	unSold := t09Decode[t09MenuItem](t, w, "取消售罄")
	t09Equal(t, "取消售罄 is_sold_out", t09DerefBool(unSold.IsSoldOut), false)

	// 7.3 库存占用直到售罄（自动置售罄）
	it, err := svc.AdjustSessionMenuItemSoldQty(ctx, item1.ID, 1)
	if err != nil {
		t.Fatalf("占用库存失败: %v", err)
	}
	t09Equal(t, "占用 1 后 sold_qty", it.SoldQty, 1)
	t09Equal(t, "占用 1 后未达容量", it.IsSoldOut, false)

	it, err = svc.AdjustSessionMenuItemSoldQty(ctx, item1.ID, 4)
	if err != nil {
		t.Fatalf("占满库存失败: %v", err)
	}
	t09Equal(t, "占满后 sold_qty", it.SoldQty, 5)
	t09Equal(t, "占满后自动售罄", it.IsSoldOut, true)
	t09Equal(t, "DB 占满后 is_sold_out", t09QueryInt(t, gdb, "SELECT is_sold_out AS v FROM session_menu_item WHERE id = ?", item1.ID), 1)

	ae = t09ExpectSvcErr(t, func() error {
		_, err := svc.AdjustSessionMenuItemSoldQty(ctx, item1.ID, 1)
		return err
	}(), "STOCK_INSUFFICIENT", "超库存占用")
	t09Equal(t, "超库存提示", ae.Message, "库存不足")

	// 7.4 无剩余库存时不能取消售罄 / 容量不能小于已售
	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+item1.ID, owner, `{"is_sold_out":false}`, nil)
	msg, det := t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "无剩余库存取消售罄")
	if !strings.Contains(msg, "已无剩余库存") {
		t.Errorf("无剩余库存取消售罄 message=%q", msg)
	}
	t09AssertField(t, det, "is_sold_out", "取消售罄", "无剩余库存取消售罄")

	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+item1.ID, owner, `{"total_qty":3}`, nil)
	msg, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "容量小于已售")
	if !strings.Contains(msg, "容量不能小于已售数量") {
		t.Errorf("容量小于已售 message=%q", msg)
	}
	t09AssertField(t, det, "total_qty", "不能小于已售数量", "容量小于已售")

	// 7.5 扩容 + 调价 + 取消售罄后继续售卖
	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+item1.ID, owner, `{"price_fen":3900,"total_qty":8}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "扩容调价")
	expanded := t09Decode[t09MenuItem](t, w, "扩容调价")
	t09Equal(t, "扩容后价格", expanded.PriceFen, 3900)
	t09Equal(t, "扩容后总库存", expanded.TotalQty, 8)
	t09Equal(t, "扩容后已售", expanded.SoldQty, 5)
	t09Equal(t, "扩容后剩余", t09DerefInt(expanded.RemainingQty), 3)

	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+item1.ID, owner, `{"is_sold_out":false}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "扩容后取消售罄")
	unSold = t09Decode[t09MenuItem](t, w, "扩容后取消售罄")
	t09Equal(t, "扩容取消售罄 is_sold_out", t09DerefBool(unSold.IsSoldOut), false)

	it, err = svc.AdjustSessionMenuItemSoldQty(ctx, item1.ID, 3)
	if err != nil {
		t.Fatalf("扩容后占用库存失败: %v", err)
	}
	t09Equal(t, "扩容后占满 sold_qty", it.SoldQty, 8)
	t09Equal(t, "扩容后占满 is_sold_out", it.IsSoldOut, true)

	// 7.6 释放库存（取消订单场景）：sold_qty 下降；重新上架后仍可继续售卖
	it, err = svc.AdjustSessionMenuItemSoldQty(ctx, item1.ID, -2)
	if err != nil {
		t.Fatalf("释放库存失败: %v", err)
	}
	t09Equal(t, "释放后 sold_qty", it.SoldQty, 6)
	t09Equal(t, "DB 释放后 sold_qty", t09QueryInt(t, gdb, "SELECT sold_qty AS v FROM session_menu_item WHERE id = ?", item1.ID), 6)
	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+item1.ID, owner, `{"is_sold_out":false}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "释放后取消售罄")
	it, err = svc.AdjustSessionMenuItemSoldQty(ctx, item1.ID, 1)
	if err != nil {
		t.Fatalf("释放后再次占用失败: %v", err)
	}
	t09Equal(t, "释放后再次占用 sold_qty", it.SoldQty, 7)
	// 过量释放下限为 0
	it, err = svc.AdjustSessionMenuItemSoldQty(ctx, item1.ID, -100)
	if err != nil {
		t.Fatalf("过量释放失败: %v", err)
	}
	t09Equal(t, "过量释放下限 0", it.SoldQty, 0)

	// 7.7 下架菜品不可预订
	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+item2.ID, owner, `{"status":"inactive"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "下架场次菜品")
	ae = t09ExpectSvcErr(t, func() error {
		_, err := svc.AdjustSessionMenuItemSoldQty(ctx, item2.ID, 1)
		return err
	}(), "STOCK_INSUFFICIENT", "下架菜品占用库存")
	if !strings.Contains(ae.Message, "已下架") {
		t.Errorf("下架菜品占用 message=%q", ae.Message)
	}
	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+item2.ID, owner, `{"status":"active"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "重新上架场次菜品")

	// 7.8 字段校验 / 404
	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+item2.ID, owner, `{"price_fen":-1}`, nil)
	_, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "负价格")
	t09AssertField(t, det, "price_fen", "不能小于 0", "负价格")
	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+item2.ID, owner, `{"total_qty":-1}`, nil)
	_, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "负库存")
	t09AssertField(t, det, "total_qty", "不能小于 0", "负库存")
	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+item2.ID, owner, `{"status":"bad"}`, nil)
	_, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法状态")
	t09AssertField(t, det, "status", "active / inactive", "非法状态")
	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+t09ID(888), owner, `{"price_fen":100}`, nil)
	msg, _ = t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "更新不存在菜单项")
	t09Equal(t, "更新不存在菜单项提示", msg, "场次菜品不存在")

	ae = t09ExpectSvcErr(t, func() error {
		_, err := svc.AdjustSessionMenuItemSoldQty(ctx, t09ID(888), 1)
		return err
	}(), "NOT_FOUND", "调整不存在菜单项")
	t09Equal(t, "调整不存在菜单项提示", ae.Message, "场次菜品不存在")
	ae = t09ExpectSvcErr(t, func() error {
		_, err := svc.AdjustSessionMenuItemSoldQty(ctx, t09ID(888), 0)
		return err
	}(), "NOT_FOUND", "delta=0 不存在菜单项")
	t09Equal(t, "delta=0 不存在提示", ae.Message, "场次菜品不存在")
	cur, err := svc.AdjustSessionMenuItemSoldQty(ctx, item2.ID, 0)
	if err != nil {
		t.Fatalf("delta=0 查询失败: %v", err)
	}
	t09Equal(t, "delta=0 返回当前项", cur.ID, item2.ID)
	t09Equal(t, "delta=0 返回容量", cur.Capacity, 2)

	// 已确认订单始终不受影响
	t09Equal(t, "最终订单状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", confirmed.ID), "confirmed")
	t09Equal(t, "最终订单明细数量", t09QueryInt(t, gdb, "SELECT qty AS v FROM booking_item WHERE id = ?", t09ID(221)), 2)
}

// ---- 8. 时段查询与批量更新 ----

func TestT09TimeSlots(t *testing.T) {
	f, gdb := t09Setup(t)
	owner := f.tokens["owner"]
	staff := f.tokens["staff"]
	d1 := t09CreateDishHTTP(t, f, owner, "TEST_菜A", 3800)

	body := t09SessionBody("2026-02-01", "TEST_时段场", "2026-02-01T11:00:00Z", "2026-02-01T15:00:00Z",
		t09ItemsJSON(t09ItemEntry(d1.ID, 3800, 5))+
			t09SlotsJSON(
				t09SlotEntry("2026-02-01T11:00:00Z", "2026-02-01T12:30:00Z", 3),
				t09SlotEntry("2026-02-01T13:00:00Z", "2026-02-01T14:30:00Z", 2)))
	draft := t09CreateDraft(t, f, owner, body)
	pub := t09PublishOK(t, f, owner, draft.ID)
	sid := pub.ID
	slot1 := t09SlotByStart(t, pub.Slots, "2026-02-01T11:00:00Z")
	slot2 := t09SlotByStart(t, pub.Slots, "2026-02-01T13:00:00Z")
	svc := t09Service(gdb)
	ctx := context.Background()

	// 8.1 查询（按 session_id 与全量）
	w := f.do(t, "GET", "/v1/merchant/time-slots?session_id="+sid, owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "查询场次时段")
	slots := t09Decode[[]t09TimeSlot](t, w, "查询场次时段")
	t09Equal(t, "时段数量", len(slots), 2)
	t09Equal(t, "时段1 ID", slots[0].ID, slot1.ID)
	t09Equal(t, "时段1 start_at", slots[0].StartAt, "2026-02-01T11:00:00Z")
	t09Equal(t, "时段1 end_at", slots[0].EndAt, "2026-02-01T12:30:00Z")
	t09Equal(t, "时段1 容量", slots[0].Capacity, 3)
	t09Equal(t, "时段1 booked_count", t09DerefInt(slots[0].BookedCount), 0)
	t09Equal(t, "时段1 状态", slots[0].Status, "active")
	t09Equal(t, "时段2 容量", slots[1].Capacity, 2)
	w = f.do(t, "GET", "/v1/merchant/time-slots", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "查询商户全部时段")
	allSlots := t09Decode[[]t09TimeSlot](t, w, "查询商户全部时段")
	t09Equal(t, "全部时段数量", len(allSlots), 2)
	w = f.do(t, "GET", "/v1/merchant/time-slots?session_id="+t09ID(999), owner, "", nil)
	msg, _ := t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "查询不存在场次时段")
	t09Equal(t, "不存在场次时段提示", msg, "场次不存在")

	// 8.2 数组形态批量更新
	w = f.do(t, "PATCH", "/v1/merchant/time-slots", owner,
		fmt.Sprintf(`[{"id":%q,"capacity":4},{"id":%q,"status":"closed"}]`, slot1.ID, slot2.ID), nil)
	t09ExpectOK(t, w, http.StatusOK, "批量更新时段（数组）")
	upd := t09Decode[[]t09TimeSlot](t, w, "批量更新时段（数组）")
	t09Equal(t, "更新后时段数量", len(upd), 2)
	var got1, got2 *t09TimeSlot
	for i := range upd {
		switch upd[i].ID {
		case slot1.ID:
			got1 = &upd[i]
		case slot2.ID:
			got2 = &upd[i]
		}
	}
	if got1 == nil || got2 == nil {
		t.Fatalf("批量更新返回缺少时段: %+v", upd)
	}
	t09Equal(t, "slot1 更新后容量", got1.Capacity, 4)
	t09Equal(t, "slot1 更新后状态", got1.Status, "active")
	t09Equal(t, "slot2 更新后状态", got2.Status, "closed")
	t09Equal(t, "time_slot.batch_update 审计", f.countAudit(t, "time_slot.batch_update", f.ownerID), int64(1))

	// 8.3 {"items": [...]} 形态
	w = f.do(t, "PATCH", "/v1/merchant/time-slots", owner,
		fmt.Sprintf(`{"items":[{"id":%q,"capacity":3}]}`, slot1.ID), nil)
	t09ExpectOK(t, w, http.StatusOK, "批量更新时段（items）")
	upd = t09Decode[[]t09TimeSlot](t, w, "批量更新时段（items）")
	t09Equal(t, "items 形态返回长度", len(upd), 1)
	t09Equal(t, "items 形态容量", upd[0].Capacity, 3)

	// 8.4 已预订约束：容量不能小于 reserved_qty
	if _, err := svc.ReserveTimeSlot(ctx, slot1.ID, 2); err != nil {
		t.Fatalf("预占时段失败: %v", err)
	}
	w = f.do(t, "PATCH", "/v1/merchant/time-slots", owner,
		fmt.Sprintf(`[{"id":%q,"capacity":1}]`, slot1.ID), nil)
	msg, det := t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "容量小于已订")
	if !strings.Contains(msg, "时段容量不能小于已预订数量") {
		t.Errorf("容量小于已订 message=%q", msg)
	}
	t09AssertField(t, det, "capacity", "不能小于已预订数量", "容量小于已订 capacity")
	t09AssertField(t, det, "id", slot1.ID, "容量小于已订 id")

	// 容量收紧到等于已预订 → 自动 full
	w = f.do(t, "PATCH", "/v1/merchant/time-slots", owner,
		fmt.Sprintf(`[{"id":%q,"capacity":2,"status":"active"}]`, slot1.ID), nil)
	t09ExpectOK(t, w, http.StatusOK, "容量收紧到等于已订")
	upd = t09Decode[[]t09TimeSlot](t, w, "容量收紧到等于已订")
	t09Equal(t, "收紧后容量", upd[0].Capacity, 2)
	t09Equal(t, "收紧后已订", t09DerefInt(upd[0].BookedCount), 2)
	t09Equal(t, "收紧后自动满", upd[0].Status, "full")

	// full 状态不可再预订
	ae := t09ExpectSvcErr(t, func() error {
		_, err := svc.ReserveTimeSlot(ctx, slot1.ID, 1)
		return err
	}(), "SLOT_FULL", "满时段预订")
	t09Equal(t, "满时段提示", ae.Message, "时段不可预订")

	// 8.5 closed 状态不可预订
	w = f.do(t, "PATCH", "/v1/merchant/time-slots", owner,
		fmt.Sprintf(`[{"id":%q,"status":"closed"}]`, slot1.ID), nil)
	t09ExpectOK(t, w, http.StatusOK, "关闭时段")
	upd = t09Decode[[]t09TimeSlot](t, w, "关闭时段")
	t09Equal(t, "关闭后状态", upd[0].Status, "closed")
	_ = t09ExpectSvcErr(t, func() error {
		_, err := svc.ReserveTimeSlot(ctx, slot1.ID, 1)
		return err
	}(), "SLOT_FULL", "关闭时段预订")

	// 8.6 重新开放并扩容 → 可继续预订直到满；释放后恢复 active
	w = f.do(t, "PATCH", "/v1/merchant/time-slots", owner,
		fmt.Sprintf(`[{"id":%q,"status":"active","capacity":3}]`, slot1.ID), nil)
	t09ExpectOK(t, w, http.StatusOK, "重新开放时段")
	upd = t09Decode[[]t09TimeSlot](t, w, "重新开放时段")
	t09Equal(t, "重新开放后状态", upd[0].Status, "active")
	t09Equal(t, "重新开放后容量", upd[0].Capacity, 3)
	t09Equal(t, "重新开放后已订", t09DerefInt(upd[0].BookedCount), 2)
	sl, err := svc.ReserveTimeSlot(ctx, slot1.ID, 1)
	if err != nil {
		t.Fatalf("重新开放后预订失败: %v", err)
	}
	t09Equal(t, "预订后 reserved_qty", sl.ReservedQty, 3)
	t09Equal(t, "预订后状态", sl.Status, "full")
	sl, err = svc.ReserveTimeSlot(ctx, slot1.ID, -1)
	if err != nil {
		t.Fatalf("释放时段失败: %v", err)
	}
	t09Equal(t, "释放后 reserved_qty", sl.ReservedQty, 2)
	t09Equal(t, "释放后恢复 active", sl.Status, "active")

	// delta=0 查询；不存在返回 404
	cur, err := svc.ReserveTimeSlot(ctx, slot1.ID, 0)
	if err != nil {
		t.Fatalf("delta=0 查询时段失败: %v", err)
	}
	t09Equal(t, "delta=0 时段 ID", cur.ID, slot1.ID)
	t09Equal(t, "delta=0 时段已订", cur.ReservedQty, 2)
	ae = t09ExpectSvcErr(t, func() error {
		_, err := svc.ReserveTimeSlot(ctx, t09ID(888), 1)
		return err
	}(), "NOT_FOUND", "预订不存在时段")
	t09Equal(t, "预订不存在时段提示", ae.Message, "时段不存在")
	ae = t09ExpectSvcErr(t, func() error {
		_, err := svc.ReserveTimeSlot(ctx, t09ID(888), 0)
		return err
	}(), "NOT_FOUND", "delta=0 不存在时段")
	t09Equal(t, "delta=0 不存在时段提示", ae.Message, "时段不存在")

	// 8.7 {"slots": [...]} 形态 + capacity=0 自动 full
	w = f.do(t, "PATCH", "/v1/merchant/time-slots", owner,
		fmt.Sprintf(`{"slots":[{"id":%q,"capacity":0,"status":"active"}]}`, slot2.ID), nil)
	t09ExpectOK(t, w, http.StatusOK, "批量更新时段（slots，容量 0）")
	upd = t09Decode[[]t09TimeSlot](t, w, "批量更新时段（slots，容量 0）")
	t09Equal(t, "容量 0 后容量", upd[0].Capacity, 0)
	t09Equal(t, "容量 0 自动 full", upd[0].Status, "full")
	w = f.do(t, "PATCH", "/v1/merchant/time-slots", owner,
		fmt.Sprintf(`{"slots":[{"id":%q,"capacity":2,"status":"active"}]}`, slot2.ID), nil)
	t09ExpectOK(t, w, http.StatusOK, "恢复时段2")

	// 8.8 参数校验
	cases := []struct {
		name     string
		body     string
		field    string
		msgPart  string
		msgCheck string
	}{
		{"空数组", `[]`, "items", "不能为空", "至少需要提供 1 个时段更新"},
		{"缺列表", `{}`, "items", "必填", "缺少时段列表"},
		{"空请求体", ``, "", "", "请求体不能为空"},
		{"非 JSON", `not-json`, "", "", "请求体必须为 JSON 对象或数组"},
		{"缺 id", `[{"capacity":1}]`, "items[0].id", "必填", ""},
		{"重复 id", fmt.Sprintf(`[{"id":%q,"capacity":2},{"id":%q,"capacity":3}]`, slot1.ID, slot1.ID), "items[1].id", "时段重复", ""},
		{"非法状态", fmt.Sprintf(`[{"id":%q,"status":"bad"}]`, slot1.ID), "items[0].status", "active / full / closed", ""},
		{"无字段", fmt.Sprintf(`[{"id":%q}]`, slot1.ID), "items[0]", "至少提供", ""},
		{"负容量", fmt.Sprintf(`[{"id":%q,"capacity":-1}]`, slot1.ID), "items[0].capacity", "不能小于 0", ""},
		{"容量类型错误", fmt.Sprintf(`[{"id":%q,"capacity":"x"}]`, slot1.ID), "items[0].capacity", "必须为整数", ""},
		{"items 非数组", `{"items":"bad"}`, "items", "必须为数组", ""},
	}
	for _, tc := range cases {
		w = f.do(t, "PATCH", "/v1/merchant/time-slots", owner, tc.body, nil)
		msg, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "时段参数校验-"+tc.name)
		if tc.msgCheck != "" && !strings.Contains(msg, tc.msgCheck) {
			t.Errorf("%s message=%q 未包含 %q", tc.name, msg, tc.msgCheck)
		}
		if tc.field != "" {
			t09AssertField(t, det, tc.field, tc.msgPart, tc.name)
		}
	}
	// 不存在的时段 ID → 404
	w = f.do(t, "PATCH", "/v1/merchant/time-slots", owner,
		fmt.Sprintf(`[{"id":%q,"capacity":1}]`, t09ID(888)), nil)
	msg, _ = t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "更新不存在时段")
	t09Equal(t, "更新不存在时段提示", msg, "时段不存在")

	// 8.9 权限：staff 读 200 / 写 403；无令牌 401
	w = f.do(t, "GET", "/v1/merchant/time-slots?session_id="+sid, staff, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "staff 查询时段")
	w = f.do(t, "PATCH", "/v1/merchant/time-slots", staff,
		fmt.Sprintf(`[{"id":%q,"capacity":5}]`, slot1.ID), nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "staff 更新时段")
	w = f.do(t, "GET", "/v1/merchant/time-slots", "", "", nil)
	t09ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "无令牌查询时段")
}

// ---- 9. 备菜汇总与订单汇总 ----

func TestT09PrepSummary(t *testing.T) {
	f, gdb := t09Setup(t)
	owner := f.tokens["owner"]
	d1 := t09CreateDishHTTP(t, f, owner, "TEST_菜A", 3800)
	d2 := t09CreateDishHTTP(t, f, owner, "TEST_菜B", 2800)

	body := t09SessionBody("2026-02-01", "TEST_备菜场", "2026-02-01T11:00:00Z", "2026-02-01T15:00:00Z",
		t09ItemsJSON(t09ItemEntry(d1.ID, 3800, 10), t09ItemEntry(d2.ID, 2800, 8))+
			t09SlotsJSON(
				t09SlotEntry("2026-02-01T11:00:00Z", "2026-02-01T12:30:00Z", 5),
				t09SlotEntry("2026-02-01T13:00:00Z", "2026-02-01T14:30:00Z", 5)))
	draft := t09CreateDraft(t, f, owner, body)
	pub := t09PublishOK(t, f, owner, draft.ID)
	sid := pub.ID
	item1 := t09ItemByDish(t, pub.Items, d1.ID)
	item2 := t09ItemByDish(t, pub.Items, d2.ID)
	slot1 := t09SlotByStart(t, pub.Slots, "2026-02-01T11:00:00Z").ID
	slot2 := t09SlotByStart(t, pub.Slots, "2026-02-01T13:00:00Z").ID

	// 有效订单：paid / confirmed / redeemed
	b1 := t09BookingBase(f, t09ID(131), sid, "paid")
	b1.SlotID = &slot1
	b1.PartySize = 2
	b1.TotalAmountFen = 3000
	t09InsertBooking(t, gdb, b1)
	t09InsertBookingItem(t, gdb, t09ID(231), b1.ID, item1.ID, d1.ID, "TEST_菜A", 2, 1500)
	t09InsertBookingItem(t, gdb, t09ID(232), b1.ID, item2.ID, d2.ID, "TEST_菜B", 1, 1000)

	b2 := t09BookingBase(f, t09ID(132), sid, "confirmed")
	b2.SlotID = &slot1
	b2.PartySize = 3
	b2.TotalAmountFen = 2000
	t09InsertBooking(t, gdb, b2)
	t09InsertBookingItem(t, gdb, t09ID(233), b2.ID, item1.ID, d1.ID, "TEST_菜A", 1, 2000)

	b3 := t09BookingBase(f, t09ID(133), sid, "redeemed")
	b3.SlotID = &slot2
	b3.PartySize = 4
	b3.TotalAmountFen = 4000
	t09InsertBooking(t, gdb, b3)
	t09InsertBookingItem(t, gdb, t09ID(234), b3.ID, item2.ID, d2.ID, "TEST_菜B", 3, 1333)

	// 无效订单：cancelled / expired（不计入）
	b4 := t09BookingBase(f, t09ID(134), sid, "cancelled")
	b4.SlotID = &slot1
	b4.PartySize = 5
	b4.TotalAmountFen = 5000
	t09InsertBooking(t, gdb, b4)
	t09InsertBookingItem(t, gdb, t09ID(235), b4.ID, item1.ID, d1.ID, "TEST_菜A", 10, 1500)

	b5 := t09BookingBase(f, t09ID(135), sid, "expired")
	b5.SlotID = &slot1
	b5.PartySize = 1
	b5.TotalAmountFen = 1000
	t09InsertBooking(t, gdb, b5)
	t09InsertBookingItem(t, gdb, t09ID(236), b5.ID, item2.ID, d2.ID, "TEST_菜B", 5, 1000)

	// 无时段订单：只计入菜品数量，不计入时段汇总
	b6 := t09BookingBase(f, t09ID(136), sid, "paid")
	b6.PartySize = 2
	b6.TotalAmountFen = 1500
	t09InsertBooking(t, gdb, b6)
	t09InsertBookingItem(t, gdb, t09ID(237), b6.ID, item1.ID, d1.ID, "TEST_菜A", 1, 1500)

	// 备菜汇总
	w := f.do(t, "GET", "/v1/merchant/sessions/"+sid+"/prep-summary", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "备菜汇总")
	sum := t09Decode[t09PrepSummary](t, w, "备菜汇总")
	t09Equal(t, "prep session_id", sum.SessionID, sid)
	if sum.GeneratedAt == nil || *sum.GeneratedAt == "" {
		t.Errorf("prep generated_at 为空")
	}
	t09Equal(t, "菜品汇总条数", len(sum.SessionItemSummary), 2)
	t09Equal(t, "菜品1 名称", sum.SessionItemSummary[0].Name, "TEST_菜A")
	t09Equal(t, "菜品1 总需求", sum.SessionItemSummary[0].TotalQty, 10)
	t09Equal(t, "菜品1 已售（仅 paid/confirmed/redeemed）", sum.SessionItemSummary[0].SoldQty, 4)
	t09Equal(t, "菜品2 名称", sum.SessionItemSummary[1].Name, "TEST_菜B")
	t09Equal(t, "菜品2 总需求", sum.SessionItemSummary[1].TotalQty, 8)
	t09Equal(t, "菜品2 已售（仅 paid/confirmed/redeemed）", sum.SessionItemSummary[1].SoldQty, 4)
	t09Equal(t, "时段汇总条数", len(sum.SlotSummary), 2)
	t09Equal(t, "时段1 ID", sum.SlotSummary[0].SlotID, slot1)
	t09Equal(t, "时段1 订单数", t09DerefInt(sum.SlotSummary[0].BookingCount), 2)
	t09Equal(t, "时段1 人数", sum.SlotSummary[0].PartyCount, 5)
	t09Equal(t, "时段2 ID", sum.SlotSummary[1].SlotID, slot2)
	t09Equal(t, "时段2 订单数", t09DerefInt(sum.SlotSummary[1].BookingCount), 1)
	t09Equal(t, "时段2 人数", sum.SlotSummary[1].PartyCount, 4)

	// 场次详情订单汇总
	w = f.do(t, "GET", "/v1/merchant/sessions/"+sid, owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "场次详情订单汇总")
	detail := t09Decode[t09SessionDetail](t, w, "场次详情订单汇总")
	if detail.OrdersSummary.PaidCount == nil || detail.OrdersSummary.RedeemedCount == nil || detail.OrdersSummary.RevenueFen == nil {
		t.Fatalf("orders_summary 缺失: %+v", detail.OrdersSummary)
	}
	t09Equal(t, "paid_count（paid/confirmed/redeemed）", *detail.OrdersSummary.PaidCount, 4)
	t09Equal(t, "redeemed_count", *detail.OrdersSummary.RedeemedCount, 1)
	t09Equal(t, "revenue_fen", *detail.OrdersSummary.RevenueFen, 10500)

	// 读权限：staff 200；无令牌 401；不存在场次 404
	w = f.do(t, "GET", "/v1/merchant/sessions/"+sid+"/prep-summary", f.tokens["staff"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "staff 查询备菜汇总")
	w = f.do(t, "GET", "/v1/merchant/sessions/"+sid+"/prep-summary", "", "", nil)
	t09ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "无令牌查询备菜汇总")
	w = f.do(t, "GET", "/v1/merchant/sessions/"+t09ID(999)+"/prep-summary", owner, "", nil)
	msg, _ := t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "不存在场次备菜汇总")
	t09Equal(t, "不存在场次备菜汇总提示", msg, "场次不存在")
}

// ---- 10. 今日主页与公开场次查询 ----

func TestT09TodayAndPublicSessions(t *testing.T) {
	f, gdb := t09Setup(t)
	owner := f.tokens["owner"]
	d1 := t09CreateDishHTTP(t, f, owner, "TEST_菜A", 3800)

	// 商户一：今日已发布场次（2026-02-01） + 次日已发布场次（2026-02-02） + 今日草稿
	todayBody := t09SessionBody("2026-02-01", "TEST_今日场", "2026-02-01T11:00:00Z", "2026-02-01T15:00:00Z",
		t09ItemsJSON(t09ItemEntry(d1.ID, 3800, 5))+
			t09SlotsJSON(t09SlotEntry("2026-02-01T11:00:00Z", "2026-02-01T12:30:00Z", 3)))
	todayDraft := t09CreateDraft(t, f, owner, todayBody)
	pubToday := t09PublishOK(t, f, owner, todayDraft.ID)

	nextBody := t09SessionBody("2026-02-02", "TEST_次日场", "2026-02-02T11:00:00Z", "2026-02-02T15:00:00Z",
		t09ItemsJSON(t09ItemEntry(d1.ID, 3800, 5))+
			t09SlotsJSON(t09SlotEntry("2026-02-02T11:00:00Z", "2026-02-02T12:30:00Z", 3)))
	nextDraft := t09CreateDraft(t, f, owner, nextBody)
	pubNext := t09PublishOK(t, f, owner, nextDraft.ID)

	draftSameDay := t09CreateDraft(t, f, owner,
		t09PlainBody("TEST_今日草稿", "2026-02-01T16:00:00Z", "2026-02-01T18:00:00Z"))

	// 商户二：仅有 2026-02-03 已发布场次（今日无场次）
	m2Sess := t09ID(301)
	mustExec(t, gdb,
		`INSERT INTO business_session (id, merchant_id, city_id, day, title, start_at, end_at, status, version, created_at, updated_at) `+
			`VALUES (?, ?, ?, '2026-02-03', 'TEST_商户二场次', ?, ?, 'published', 1, ?, ?)`,
		m2Sess, f.merchant2, f.city2ID,
		time.Date(2026, 2, 3, 11, 0, 0, 0, time.UTC), time.Date(2026, 2, 3, 15, 0, 0, 0, time.UTC),
		t09Fixed, t09Fixed)

	// 10.1 今日主页（公开，无令牌）
	w := f.do(t, "GET", "/v1/merchants/"+f.merchantID+"/today", "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "商户今日主页")
	today := t09Decode[t09Today](t, w, "商户今日主页")
	t09Equal(t, "今日主页 merchant.id", today.Merchant.ID, f.merchantID)
	t09Equal(t, "今日主页 merchant.name", today.Merchant.Name, "TEST_商户一")
	if t09RawIsNull(today.Session) {
		t.Fatalf("今日主页 session 为 null，期望今日已发布场次")
	}
	var todaySess t09Session
	if err := json.Unmarshal(today.Session, &todaySess); err != nil {
		t.Fatalf("解析 today.session 失败: %v", err)
	}
	t09Equal(t, "today.session.id", todaySess.ID, pubToday.ID)
	t09Equal(t, "today.session.status", todaySess.Status, "published")
	t09Equal(t, "today.session.day", todaySess.Day, "2026-02-01")
	t09Equal(t, "today.session 菜品数", len(todaySess.Items), 1)
	t09Equal(t, "today.session 时段数", len(todaySess.Slots), 1)
	if t09RawIsNull(today.NextSession) {
		t.Fatalf("今日主页 next_session 为 null")
	}
	var nextSess t09Session
	if err := json.Unmarshal(today.NextSession, &nextSess); err != nil {
		t.Fatalf("解析 today.next_session 失败: %v", err)
	}
	t09Equal(t, "next_session.id", nextSess.ID, pubNext.ID)
	t09Equal(t, "今日主页规则订金比例", today.RuleSnapshot.DepositRatioBp, 2000)
	t09Equal(t, "今日主页规则版本", today.RuleSnapshot.RuleVersion, "v1")
	t09Equal(t, "今日主页 contents 长度", len(today.Contents), 0)
	t09Equal(t, "今日主页 ideas_preview 长度", len(today.IdeasPreview), 0)

	// 10.2 今日无场次的商户：session=null，next_session=最近待开场
	w = f.do(t, "GET", "/v1/merchants/"+f.merchant2+"/today", "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "商户二今日主页")
	today2 := t09Decode[t09Today](t, w, "商户二今日主页")
	if !t09RawIsNull(today2.Session) {
		t.Errorf("商户二今日无场次，session 应为 null，实际: %s", string(today2.Session))
	}
	var m2Next t09Session
	if err := json.Unmarshal(today2.NextSession, &m2Next); err != nil {
		t.Fatalf("解析商户二 next_session 失败: %v (%s)", err, string(today2.NextSession))
	}
	t09Equal(t, "商户二 next_session.id", m2Next.ID, m2Sess)

	// 10.3 未知商户
	w = f.do(t, "GET", "/v1/merchants/"+t09ID(999)+"/today", "", "", nil)
	msg, _ := t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "未知商户今日主页")
	t09Equal(t, "未知商户今日主页提示", msg, "商户不存在")

	// 10.4 公开场次列表（仅 published，分页，不含 items/slots）
	w = f.do(t, "GET", "/v1/merchants/"+f.merchantID+"/sessions?page=1&page_size=10", "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "公开场次列表")
	page := t09Decode[t09Page[t09Session]](t, w, "公开场次列表")
	t09Equal(t, "公开场次 total（仅 published）", page.Total, 2)
	t09Equal(t, "公开场次条数", len(page.Items), 2)
	seen := map[string]bool{}
	for _, it := range page.Items {
		t09Equal(t, "公开场次状态", it.Status, "published")
		if it.ID == draftSameDay.ID {
			t.Errorf("公开场次列表包含草稿: %s", it.ID)
		}
		if it.Items != nil || it.Slots != nil {
			t.Errorf("公开场次列表不应包含 items/slots: %+v", it)
		}
		seen[it.ID] = true
	}
	if !seen[pubToday.ID] || !seen[pubNext.ID] {
		t.Errorf("公开场次列表缺少已发布场次: %+v", seen)
	}

	// 10.5 公开场次详情
	w = f.do(t, "GET", "/v1/merchants/"+f.merchantID+"/sessions/"+pubToday.ID, "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "公开场次详情")
	detail := t09Decode[t09Session](t, w, "公开场次详情")
	t09Equal(t, "公开场次详情 id", detail.ID, pubToday.ID)
	t09Equal(t, "公开场次详情 状态", detail.Status, "published")
	t09Equal(t, "公开场次详情 菜品数", len(detail.Items), 1)
	t09Equal(t, "公开场次详情 时段数", len(detail.Slots), 1)

	// 草稿、跨商户、不存在场次均 404
	for _, tc := range []struct {
		name   string
		merch  string
		sid    string
		wantMs string
	}{
		{"草稿场次", f.merchantID, draftSameDay.ID, "场次不存在"},
		{"跨商户场次", f.merchant2, pubToday.ID, "场次不存在"},
		{"不存在场次", f.merchantID, t09ID(999), "场次不存在"},
		{"商户二场次对商户一不可见", f.merchantID, m2Sess, "场次不存在"},
	} {
		w = f.do(t, "GET", "/v1/merchants/"+tc.merch+"/sessions/"+tc.sid, "", "", nil)
		m, _ := t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", tc.name)
		t09Equal(t, tc.name+" 提示", m, tc.wantMs)
	}

	// 未知商户公开列表
	w = f.do(t, "GET", "/v1/merchants/"+t09ID(999)+"/sessions", "", "", nil)
	msg, _ = t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "未知商户公开列表")
	t09Equal(t, "未知商户公开列表提示", msg, "商户不存在")
}

// ---- 11. 顾客确认地点变更通知 ----

func TestT09AcknowledgeChange(t *testing.T) {
	f, gdb := t09Setup(t)
	owner := f.tokens["owner"]
	cust := f.tokens["customer"]
	d1 := t09CreateDishHTTP(t, f, owner, "TEST_菜A", 3800)
	pub := t09StandardPublished(t, f, d1.ID, 3800, 10, 5)
	sid := pub.ID

	oldUpdated := t09Fixed.Add(-time.Hour)
	notice := `{"requires_acknowledgement":true,"after":{"address":"TEST_新地址"}}`
	b1 := t09BookingBase(f, t09ID(141), sid, "confirmed")
	b1.SlotID = &pub.Slots[0].ID
	b1.PendingChangeNoticeJSON = &notice
	b1.UpdatedAt = oldUpdated
	t09InsertBooking(t, gdb, b1)

	b2 := t09BookingBase(f, t09ID(142), sid, "paid")
	b2.UpdatedAt = t09Fixed.Add(-2 * time.Hour)
	t09InsertBooking(t, gdb, b2)

	// 无令牌 401
	w := f.do(t, "POST", "/v1/bookings/"+b1.ID+"/acknowledge-change", "", "", nil)
	t09ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "无令牌确认变更")

	// 非本人 403
	w = f.do(t, "POST", "/v1/bookings/"+b1.ID+"/acknowledge-change", owner, "", nil)
	msg, _ := t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "非本人确认变更")
	t09Equal(t, "非本人确认变更提示", msg, "没有操作权限")

	// 不存在订单 404
	w = f.do(t, "POST", "/v1/bookings/"+t09ID(999)+"/acknowledge-change", cust, "", nil)
	msg, _ = t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "不存在订单确认变更")
	t09Equal(t, "不存在订单确认变更提示", msg, "订单不存在")

	// 顾客本人确认：清空通知并记录事件
	w = f.do(t, "POST", "/v1/bookings/"+b1.ID+"/acknowledge-change", cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "顾客确认变更")
	bk := t09Decode[t09Booking](t, w, "顾客确认变更")
	t09Equal(t, "确认变更返回 id", bk.ID, b1.ID)
	t09Equal(t, "确认变更返回状态", bk.Status, "confirmed")
	t09Equal(t, "确认变更返回 user_id", bk.UserID, f.custID)
	t09Equal(t, "确认变更返回 merchant_id", bk.MerchantID, f.merchantID)
	t09Equal(t, "确认变更返回 session_id", bk.SessionID, sid)
	if p := t09QueryNullStr(t, gdb, "SELECT CAST(pending_change_notice_json AS CHAR) AS v FROM booking WHERE id = ?", b1.ID); p != nil {
		t.Errorf("确认后 pending_change_notice_json 未清空: %s", *p)
	}
	t09Equal(t, "确认后 updated_at", t09QueryStr(t, gdb, "SELECT DATE_FORMAT(updated_at, '%Y-%m-%d %H:%i:%s') AS v FROM booking WHERE id = ?", b1.ID), "2026-02-01 08:00:00")
	dedup := fmt.Sprintf("booking_change_ack:%s:%d", b1.ID, oldUpdated.UnixMilli())
	t09Equal(t, "booking_change_acknowledged 事件数",
		t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'booking_change_acknowledged' AND dedup_key = ?", dedup), 1)
	evProps := t09QueryStr(t, gdb, "SELECT CAST(properties_json AS CHAR) AS v FROM event_log WHERE event_type = 'booking_change_acknowledged' AND dedup_key = ?", dedup)
	if !strings.Contains(evProps, b1.ID) || !strings.Contains(evProps, sid) {
		t.Errorf("booking_change_acknowledged properties 缺字段: %s", evProps)
	}
	t09Equal(t, "booking_change_acknowledged 记录人",
		t09QueryStr(t, gdb, "SELECT user_ref AS v FROM event_log WHERE event_type = 'booking_change_acknowledged' AND dedup_key = ?", dedup), f.custID)

	// 无待确认通知的订单也允许确认（幂等无通知）
	w = f.do(t, "POST", "/v1/bookings/"+b2.ID+"/acknowledge-change", cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "无待确认通知订单确认")
	if p := t09QueryNullStr(t, gdb, "SELECT CAST(pending_change_notice_json AS CHAR) AS v FROM booking WHERE id = ?", b2.ID); p != nil {
		t.Errorf("无通知订单确认后 pending_change_notice_json 非空: %s", *p)
	}
	t09Equal(t, "booking_change_acknowledged 总事件数",
		t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'booking_change_acknowledged'"), 2)
}

// ---- 12. 退款触发（T09 写入退款记录，执行由 T10 提供） ----

func TestT09RefundTrigger(t *testing.T) {
	f, gdb := t09Setup(t)
	owner := f.tokens["owner"]
	cust := f.tokens["customer"]
	staff := f.tokens["staff"]
	admin := f.tokens["admin"]
	operator := f.tokens["operator"]
	d1 := t09CreateDishHTTP(t, f, owner, "TEST_菜A", 3800)
	pub := t09StandardPublished(t, f, d1.ID, 3800, 10, 5)
	sid := pub.ID
	slotID := pub.Slots[0].ID

	// b1: paid + payment 2000（顾客全额退款 + 幂等）
	b1 := t09BookingBase(f, t09ID(151), sid, "paid")
	b1.SlotID = &slotID
	t09InsertBooking(t, gdb, b1)
	t09InsertPayment(t, gdb, t09ID(251), b1.ID, f.merchantID, 2000)
	// b2: confirmed + payment 3000（部分退款）
	b2 := t09BookingBase(f, t09ID(152), sid, "confirmed")
	t09InsertBooking(t, gdb, b2)
	t09InsertPayment(t, gdb, t09ID(252), b2.ID, f.merchantID, 3000)
	// b3: paid 无支付记录
	b3 := t09BookingBase(f, t09ID(153), sid, "paid")
	t09InsertBooking(t, gdb, b3)
	// b4: paid + payment 1000（商户 owner 退款）
	b4 := t09BookingBase(f, t09ID(154), sid, "paid")
	t09InsertBooking(t, gdb, b4)
	t09InsertPayment(t, gdb, t09ID(254), b4.ID, f.merchantID, 1000)
	// b5: cancelled + payment 500（状态不可迁移）
	b5 := t09BookingBase(f, t09ID(155), sid, "cancelled")
	t09InsertBooking(t, gdb, b5)
	t09InsertPayment(t, gdb, t09ID(255), b5.ID, f.merchantID, 500)
	// b6: paid + payment 2500（金额校验 + 管理员退款）
	b6 := t09BookingBase(f, t09ID(156), sid, "paid")
	t09InsertBooking(t, gdb, b6)
	t09InsertPayment(t, gdb, t09ID(256), b6.ID, f.merchantID, 2500)

	// 12.1 无令牌 401
	w := f.do(t, "POST", "/v1/bookings/"+b1.ID+"/refund", "", `{}`, nil)
	t09ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "无令牌触发退款")

	// 12.2 未授权（城市运营 / 非 owner staff）403
	w = f.do(t, "POST", "/v1/bookings/"+b4.ID+"/refund", operator, `{}`, nil)
	msg, _ := t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "运营触发退款")
	t09Equal(t, "运营触发退款提示", msg, "没有操作权限")
	w = f.do(t, "POST", "/v1/bookings/"+b4.ID+"/refund", staff, `{}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "staff 触发退款")

	// 12.3 无支付记录 409
	w = f.do(t, "POST", "/v1/bookings/"+b3.ID+"/refund", cust, `{}`, nil)
	msg, _ = t09ExpectErr(t, w, http.StatusConflict, "CONFLICT", "无支付记录退款")
	t09Equal(t, "无支付记录退款提示", msg, "订单无可退款支付记录")

	// 12.4 金额与原因校验
	w = f.do(t, "POST", "/v1/bookings/"+b6.ID+"/refund", cust, `{"amount_fen":0}`, nil)
	_, det := t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "退款金额 0")
	t09AssertField(t, det, "amount_fen", "必须大于 0", "退款金额 0")
	w = f.do(t, "POST", "/v1/bookings/"+b6.ID+"/refund", cust, `{"amount_fen":-5}`, nil)
	_, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "退款金额为负")
	t09AssertField(t, det, "amount_fen", "必须大于 0", "退款金额为负")
	w = f.do(t, "POST", "/v1/bookings/"+b6.ID+"/refund", owner, `{"amount_fen":3000}`, nil)
	msg, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "退款金额超可退")
	if !strings.Contains(msg, "超过可退金额") {
		t.Errorf("退款金额超可退 message=%q", msg)
	}
	t09AssertField(t, det, "amount_fen", "超过可退金额", "退款金额超可退")
	longReason := strings.Repeat("退", 256)
	w = f.do(t, "POST", "/v1/bookings/"+b6.ID+"/refund", cust, `{"reason":"`+longReason+`"}`, nil)
	_, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "退款原因超长")
	t09AssertField(t, det, "reason", "长度", "退款原因超长")
	t09Equal(t, "校验失败后无退款记录", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund"), 0)

	// 12.5 顾客全额退款（幂等键来自 Idempotency-Key 头）
	refundBody := `{"reason":"TEST_顾客取消"}`
	w = f.do(t, "POST", "/v1/bookings/"+b1.ID+"/refund", cust, refundBody, map[string]string{"Idempotency-Key": "TEST_T09_REFUND_KEY_1"})
	t09ExpectOK(t, w, http.StatusOK, "顾客全额退款")
	rr := t09Decode[t09RefundResp](t, w, "顾客全额退款")
	t09Equal(t, "退款状态", rr.Refund.Status, "pending")
	t09Equal(t, "退款金额=支付金额", rr.Refund.AmountFen, 2000)
	t09Equal(t, "退款 booking_id", rr.Refund.BookingID, b1.ID)
	t09Equal(t, "退款 payment_id", rr.Refund.PaymentID, t09ID(251))
	t09Equal(t, "退款原因", t09DerefStr(rr.Refund.Reason), "TEST_顾客取消")
	if rr.Refund.RefundedAt != nil {
		t.Errorf("pending 退款不应有 refunded_at: %v", *rr.Refund.RefundedAt)
	}
	t09Equal(t, "退款后订单状态", rr.Booking.Status, "refund_pending")
	t09Equal(t, "退款后订单 id", rr.Booking.ID, b1.ID)
	t09Equal(t, "退款后订单 payable_amount_fen", rr.Booking.PayableAmountFen, 8000)
	t09Equal(t, "退款后订单 deposit_amount_fen", t09DerefInt(rr.Booking.DepositAmountFen), 2000)
	t09Equal(t, "退款后订单 items_amount_fen", t09DerefInt(rr.Booking.ItemsAmountFen), 10000)
	t09Equal(t, "DB 订单状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", b1.ID), "refund_pending")
	t09Equal(t, "DB 退款数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund WHERE booking_id = ?", b1.ID), 1)
	t09Equal(t, "DB 退款状态", t09QueryStr(t, gdb, "SELECT status AS v FROM refund WHERE id = ?", rr.Refund.ID), "pending")
	t09Equal(t, "DB 退款金额", t09QueryInt(t, gdb, "SELECT amount_fen AS v FROM refund WHERE id = ?", rr.Refund.ID), 2000)
	t09Equal(t, "DB 退款请求人", t09QueryStr(t, gdb, "SELECT requested_by AS v FROM refund WHERE id = ?", rr.Refund.ID), f.custID)
	t09Equal(t, "DB 退款幂等键", t09QueryStr(t, gdb, "SELECT idempotency_key AS v FROM refund WHERE id = ?", rr.Refund.ID), "TEST_T09_REFUND_KEY_1")
	t09Equal(t, "booking_refund_requested 事件数",
		t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'booking_refund_requested' AND dedup_key = ?",
			"refund_request:"+b1.ID+":TEST_T09_REFUND_KEY_1"), 1)
	if row := f.findAudit(t, "action = ? AND target_id = ?", "booking.refund_request", rr.Refund.ID); row == nil {
		t.Errorf("缺少 booking.refund_request 审计")
	} else {
		t09Equal(t, "审计 actor_id", t05Str(row.ActorID), f.custID)
		t09Equal(t, "审计 scope_type", t05Str(row.ScopeType), "merchant")
		t09Equal(t, "审计 scope_id", t05Str(row.ScopeID), f.merchantID)
		after := t05DecodeAuditAfter(t, row)
		t09Equal(t, "审计 after amount_fen", fmt.Sprint(after["amount_fen"]), "2000")
		t09Equal(t, "审计 after status", after["status"], "pending")
	}
	t09Equal(t, "退款审计数", f.countAudit(t, "booking.refund_request", f.custID), int64(1))

	// 12.6 幂等重放：同 key 同请求体返回首次结果，不重复写库/审计
	w = f.do(t, "POST", "/v1/bookings/"+b1.ID+"/refund", cust, refundBody, map[string]string{"Idempotency-Key": "TEST_T09_REFUND_KEY_1"})
	t09ExpectOK(t, w, http.StatusOK, "退款幂等重放")
	t09Equal(t, "重放标记", w.Header().Get("X-Idempotency-Replayed"), "true")
	rr2 := t09Decode[t09RefundResp](t, w, "退款幂等重放")
	t09Equal(t, "重放返回同一退款", rr2.Refund.ID, rr.Refund.ID)
	t09Equal(t, "重放未新增退款记录", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund WHERE booking_id = ?", b1.ID), 1)
	t09Equal(t, "重放未新增事件", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'booking_refund_requested'"), 1)
	t09Equal(t, "重放未新增审计", f.countAudit(t, "booking.refund_request", f.custID), int64(1))

	// 12.7 同 key 不同请求体：中间件与 service 层均返回 409 IDEMPOTENCY_CONFLICT
	w = f.do(t, "POST", "/v1/bookings/"+b1.ID+"/refund", cust, `{"amount_fen":1000,"reason":"TEST_顾客取消"}`,
		map[string]string{"Idempotency-Key": "TEST_T09_REFUND_KEY_1"})
	t09ExpectErr(t, w, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "同 key 不同请求体退款")
	_, err := t09Service(gdb).RequestBookingRefund(context.Background(), t09CustActor(f), b1.ID, trade.RefundInput{
		AmountFen:      t09IntPtr(1000),
		Reason:         strPtr("TEST_顾客取消"),
		IdempotencyKey: "TEST_T09_REFUND_KEY_1",
	}, false, nil)
	t09ExpectSvcErr(t, err, "IDEMPOTENCY_CONFLICT", "service 层同 key 不同金额")

	// 12.8 部分退款 + 已进入 refund_pending 后再次退款 409
	w = f.do(t, "POST", "/v1/bookings/"+b2.ID+"/refund", cust,
		`{"amount_fen":1000,"reason":"TEST_部分退","idempotency_key":"TEST_T09_REFUND_KEY_2"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "部分退款")
	part := t09Decode[t09RefundResp](t, w, "部分退款")
	t09Equal(t, "部分退款金额", part.Refund.AmountFen, 1000)
	t09Equal(t, "部分退款后订单状态", part.Booking.Status, "refund_pending")
	w = f.do(t, "POST", "/v1/bookings/"+b2.ID+"/refund", cust,
		`{"amount_fen":500,"idempotency_key":"TEST_T09_REFUND_KEY_2B"}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "refund_pending 再次退款")

	// 12.9 订单状态不可迁移（cancelled）409
	w = f.do(t, "POST", "/v1/bookings/"+b5.ID+"/refund", cust, `{}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "已取消订单退款")

	// 12.10 平台管理员退款（body idempotency_key）
	w = f.do(t, "POST", "/v1/bookings/"+b6.ID+"/refund", admin, `{"idempotency_key":"TEST_T09_REFUND_ADMIN"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "管理员退款")
	adm := t09Decode[t09RefundResp](t, w, "管理员退款")
	t09Equal(t, "管理员退款金额（全额）", adm.Refund.AmountFen, 2500)
	t09Equal(t, "管理员退款请求人", t09QueryStr(t, gdb, "SELECT requested_by AS v FROM refund WHERE id = ?", adm.Refund.ID), f.adminID)
	t09Equal(t, "管理员退款审计 actor", t05Str(f.findAudit(t, "action = ? AND target_id = ?", "booking.refund_request", adm.Refund.ID).ActorID), f.adminID)

	// 12.11 商户 owner 退款
	w = f.do(t, "POST", "/v1/bookings/"+b4.ID+"/refund", owner, `{"reason":"TEST_商户取消"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "商户 owner 退款")
	own := t09Decode[t09RefundResp](t, w, "商户 owner 退款")
	t09Equal(t, "商户退款金额", own.Refund.AmountFen, 1000)
	t09Equal(t, "商户退款请求人", t09QueryStr(t, gdb, "SELECT requested_by AS v FROM refund WHERE id = ?", own.Refund.ID), f.ownerID)
	t09Equal(t, "商户退款审计 actor", t05Str(f.findAudit(t, "action = ? AND target_id = ?", "booking.refund_request", own.Refund.ID).ActorID), f.ownerID)

	// 12.12 不存在订单 404；最终总审计数（b1 一次 + b2 + b6 + b4 = 4）
	w = f.do(t, "POST", "/v1/bookings/"+t09ID(999)+"/refund", cust, `{}`, nil)
	msg, _ = t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "不存在订单退款")
	t09Equal(t, "不存在订单退款提示", msg, "订单不存在")
	t09Equal(t, "退款记录总数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund"), 4)
	t09Equal(t, "退款审计总数", f.countAudit(t, "booking.refund_request", ""), int64(4))
}

// ---- 13. 并发占用库存与时段（不超卖/不超订） ----

func TestT09InventoryConcurrency(t *testing.T) {
	f, gdb := t09Setup(t)
	owner := f.tokens["owner"]
	d1 := t09CreateDishHTTP(t, f, owner, "TEST_菜A", 3800)
	pub := t09StandardPublished(t, f, d1.ID, 3800, 5, 4)
	sid := pub.ID
	itemID := pub.Items[0].ID
	slotID := pub.Slots[0].ID
	svc := t09Service(gdb)

	// 13.1 12 个并发请求争抢 5 份库存：恰好 5 个成功，其余 STOCK_INSUFFICIENT
	const itemWorkers = 12
	itemErrs := make([]error, itemWorkers)
	var wg sync.WaitGroup
	for i := 0; i < itemWorkers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, itemErrs[i] = svc.AdjustSessionMenuItemSoldQty(context.Background(), itemID, 1)
		}(i)
	}
	wg.Wait()
	itemOK, itemInsufficient, itemOther := 0, 0, 0
	for i, err := range itemErrs {
		switch {
		case err == nil:
			itemOK++
		default:
			ae := apperr.From(err)
			if ae.Code == "STOCK_INSUFFICIENT" {
				itemInsufficient++
			} else {
				itemOther++
				t.Errorf("库存并发第 %d 个请求返回非预期错误: code=%s message=%s raw=%v", i, ae.Code, ae.Message, err)
			}
		}
	}
	t09Equal(t, "库存并发成功数", itemOK, 5)
	t09Equal(t, "库存并发不足数", itemInsufficient, itemWorkers-5)
	t09Equal(t, "库存并发其他错误数", itemOther, 0)
	t09Equal(t, "库存并发后 sold_qty", t09QueryInt(t, gdb, "SELECT sold_qty AS v FROM session_menu_item WHERE id = ?", itemID), 5)
	t09Equal(t, "库存并发后 is_sold_out", t09QueryInt(t, gdb, "SELECT is_sold_out AS v FROM session_menu_item WHERE id = ?", itemID), 1)

	// 10 个并发请求争抢 4 个时段名额：恰好 4 个成功，其余 SLOT_FULL
	const slotWorkers = 10
	slotErrs := make([]error, slotWorkers)
	for i := 0; i < slotWorkers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, slotErrs[i] = svc.ReserveTimeSlot(context.Background(), slotID, 1)
		}(i)
	}
	wg.Wait()
	slotOK, slotFull, slotOther := 0, 0, 0
	for i, err := range slotErrs {
		switch {
		case err == nil:
			slotOK++
		default:
			ae := apperr.From(err)
			if ae.Code == "SLOT_FULL" {
				slotFull++
			} else {
				slotOther++
				t.Errorf("时段并发第 %d 个请求返回非预期错误: code=%s message=%s raw=%v", i, ae.Code, ae.Message, err)
			}
		}
	}
	t09Equal(t, "时段并发成功数", slotOK, 4)
	t09Equal(t, "时段并发满额数", slotFull, slotWorkers-4)
	t09Equal(t, "时段并发其他错误数", slotOther, 0)
	t09Equal(t, "时段并发后 reserved_qty", t09QueryInt(t, gdb, "SELECT reserved_qty AS v FROM time_slot WHERE id = ?", slotID), 4)
	t09Equal(t, "时段并发后状态", t09QueryStr(t, gdb, "SELECT status AS v FROM time_slot WHERE id = ?", slotID), "full")

	// HTTP 视角：售罄与时段满
	w := f.do(t, "GET", "/v1/merchant/sessions/"+sid, owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "并发后场次详情")
	detail := t09Decode[t09SessionDetail](t, w, "并发后场次详情")
	itemAfter := t09ItemByID(t, detail.Session.Items, itemID)
	t09Equal(t, "并发后接口 sold_qty", itemAfter.SoldQty, 5)
	t09Equal(t, "并发后接口 remaining_qty", t09DerefInt(itemAfter.RemainingQty), 0)
	t09Equal(t, "并发后接口 is_sold_out", t09DerefBool(itemAfter.IsSoldOut), true)
	t09Equal(t, "并发后接口 booked_count", t09DerefInt(detail.Session.Slots[0].BookedCount), 4)
	t09Equal(t, "并发后接口时段状态", detail.Session.Slots[0].Status, "full")

	// 13.2 释放后回补：库存下降、时段恢复 active
	it, err := svc.AdjustSessionMenuItemSoldQty(context.Background(), itemID, -2)
	if err != nil {
		t.Fatalf("并发后释放库存失败: %v", err)
	}
	t09Equal(t, "释放后 sold_qty", it.SoldQty, 3)
	t09Equal(t, "DB 释放后 sold_qty", t09QueryInt(t, gdb, "SELECT sold_qty AS v FROM session_menu_item WHERE id = ?", itemID), 3)
	// 自动/手动售罄标记需由业务显式解除后才能再次占用
	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+itemID, owner, `{"is_sold_out":false}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "释放后解除售罄")
	it, err = svc.AdjustSessionMenuItemSoldQty(context.Background(), itemID, 1)
	if err != nil {
		t.Fatalf("释放后再次占用失败: %v", err)
	}
	t09Equal(t, "释放后再次占用 sold_qty", it.SoldQty, 4)

	sl, err := svc.ReserveTimeSlot(context.Background(), slotID, -1)
	if err != nil {
		t.Fatalf("并发后释放时段失败: %v", err)
	}
	t09Equal(t, "释放后 reserved_qty", sl.ReservedQty, 3)
	t09Equal(t, "释放后时段恢复 active", sl.Status, "active")
	t09Equal(t, "DB 释放后时段状态", t09QueryStr(t, gdb, "SELECT status AS v FROM time_slot WHERE id = ?", slotID), "active")
	sl, err = svc.ReserveTimeSlot(context.Background(), slotID, -10)
	if err != nil {
		t.Fatalf("过量释放时段失败: %v", err)
	}
	t09Equal(t, "过量释放 reserved_qty 下限 0", sl.ReservedQty, 0)
	t09Equal(t, "过量释放后时段状态", sl.Status, "active")
	t09Equal(t, "DB 过量释放后 reserved_qty", t09QueryInt(t, gdb, "SELECT reserved_qty AS v FROM time_slot WHERE id = ?", slotID), 0)
}

// ---- 14. 功能开关（trade.booking）与授权矩阵 ----

func TestT09FeatureFlagAndAuthz(t *testing.T) {
	f, gdb := t09Setup(t)
	owner := f.tokens["owner"]
	staff := f.tokens["staff"]
	cust := f.tokens["customer"]
	d1 := t09CreateDishHTTP(t, f, owner, "TEST_菜A", 3800)

	pub := t09StandardPublished(t, f, d1.ID, 3800, 5, 3)
	sid := pub.ID
	itemID := pub.Items[0].ID
	slotID := pub.Slots[0].ID

	draftEdit := t09CreateDraft(t, f, owner,
		t09PlainBody("TEST_待编辑草稿", "2026-02-01T16:00:00Z", "2026-02-01T18:00:00Z"))
	draftCancel := t09CreateDraft(t, f, owner,
		t09PlainBody("TEST_待取消草稿", "2026-02-01T19:00:00Z", "2026-02-01T21:00:00Z"))
	pub2Body := t09SessionBody("2026-02-01", "TEST_第二已发布场", "2026-02-01T12:00:00Z", "2026-02-01T14:00:00Z",
		t09ItemsJSON(t09ItemEntry(d1.ID, 3800, 5))+
			t09SlotsJSON(t09SlotEntry("2026-02-01T12:00:00Z", "2026-02-01T13:30:00Z", 3)))
	pub2 := t09PublishOK(t, f, owner, t09CreateDraft(t, f, owner, pub2Body).ID)

	// 14.1 关闭 trade.booking
	w := f.t05PutFlag(t, "global", "", "trade.booking", false, "TEST_T09")
	t09ExpectOK(t, w, http.StatusOK, "关闭 trade.booking")
	flag := t05DecodeFlag(t, w)
	t09Equal(t, "开关 feature_key", flag.FeatureKey, "trade.booking")
	t09Equal(t, "开关 enabled", flag.Enabled, false)

	// 新建/复制/发布 被拦截 403 FEATURE_DISABLED
	deniedCases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"新建场次", "POST", "/v1/merchant/sessions",
			t09PlainBody("TEST_离线新建", "2026-02-02T11:00:00Z", "2026-02-02T15:00:00Z")},
		{"复制场次", "POST", "/v1/merchant/sessions/copy", ""},
		{"发布场次", "POST", "/v1/merchant/sessions/" + draftEdit.ID + "/publish", ""},
	}
	for _, tc := range deniedCases {
		w = f.do(t, tc.method, tc.path, owner, tc.body, nil)
		_, det := t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", tc.name)
		if det["feature_key"] != "trade.booking" {
			t.Errorf("%s details.feature_key=%v want trade.booking", tc.name, det["feature_key"])
		}
	}
	t09Equal(t, "feature_flag.denied 审计数", f.countAudit(t, "feature_flag.denied", f.ownerID), int64(3))

	// 14.2 已有场次查询/编辑/取消/地点/备菜/时段/菜品 与公开查询放行（bypass）
	bypassChecks := []struct {
		name   string
		method string
		path   string
		token  string
		body   string
		status int
	}{
		{"场次列表", "GET", "/v1/merchant/sessions", owner, "", http.StatusOK},
		{"场次详情", "GET", "/v1/merchant/sessions/" + sid, owner, "", http.StatusOK},
		{"编辑草稿", "PATCH", "/v1/merchant/sessions/" + draftEdit.ID, owner,
			t09PlainBody("TEST_离线编辑", "2026-02-01T16:00:00Z", "2026-02-01T18:00:00Z"), http.StatusOK},
		{"取消场次", "POST", "/v1/merchant/sessions/" + draftCancel.ID + "/cancel", owner, `{"reason":"TEST_离线取消"}`, http.StatusOK},
		{"变更地点", "PATCH", "/v1/merchant/sessions/" + pub2.ID + "/location", owner, `{"address":"TEST_离线新地址"}`, http.StatusOK},
		{"备菜汇总", "GET", "/v1/merchant/sessions/" + sid + "/prep-summary", owner, "", http.StatusOK},
		{"更新菜单项", "PATCH", "/v1/merchant/session-menu-items/" + itemID, owner, `{"price_fen":3900}`, http.StatusOK},
		{"查询时段", "GET", "/v1/merchant/time-slots?session_id=" + sid, owner, "", http.StatusOK},
		{"更新时段", "PATCH", "/v1/merchant/time-slots", owner, fmt.Sprintf(`[{"id":%q,"capacity":6}]`, slotID), http.StatusOK},
		{"公开今日主页", "GET", "/v1/merchants/" + f.merchantID + "/today", "", "", http.StatusOK},
		{"公开场次列表", "GET", "/v1/merchants/" + f.merchantID + "/sessions", "", "", http.StatusOK},
		{"公开场次详情", "GET", "/v1/merchants/" + f.merchantID + "/sessions/" + sid, "", "", http.StatusOK},
	}
	for _, tc := range bypassChecks {
		w = f.do(t, tc.method, tc.path, tc.token, tc.body, nil)
		t05ExpectNotFeatureDisabled(t, w, tc.name)
		t09ExpectOK(t, w, tc.status, tc.name)
	}
	// 菜品库不受 trade.booking 开关影响
	w = f.do(t, "POST", "/v1/merchant/dishes", owner, `{"name":"TEST_离线菜品","price_fen":500}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "关闭开关时创建菜品")

	// 14.3 授权顺序：授权失败（403 FORBIDDEN）先于功能开关（403 FEATURE_DISABLED）
	w = f.do(t, "POST", "/v1/merchant/sessions", staff,
		t09PlainBody("TEST_员工新建", "2026-02-02T11:00:00Z", "2026-02-02T15:00:00Z"), nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "staff 新建场次")
	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+itemID, staff, `{"price_fen":4000}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "staff 更新菜单项")
	w = f.do(t, "PATCH", "/v1/merchant/time-slots", staff, fmt.Sprintf(`[{"id":%q,"capacity":9}]`, slotID), nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "staff 更新时段")
	// staff 读允许
	w = f.do(t, "GET", "/v1/merchant/sessions", staff, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "staff 查询场次")
	w = f.do(t, "GET", "/v1/merchant/sessions/"+sid, staff, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "staff 查询场次详情")

	// 顾客访问商户接口 403；无令牌受保护接口 401；公开接口无令牌可访问
	w = f.do(t, "GET", "/v1/merchant/sessions", cust, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客访问商户场次")
	w = f.do(t, "POST", "/v1/merchant/sessions", "", `{}`, nil)
	t09ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "无令牌新建场次")
	w = f.do(t, "PATCH", "/v1/merchant/sessions/"+sid+"/location", "", `{"address":"TEST_x"}`, nil)
	t09ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "无令牌变更地点")
	w = f.do(t, "GET", "/v1/merchant/time-slots", "", "", nil)
	t09ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "无令牌查询时段")

	// 14.4 重新开启后可正常新建/复制/发布
	w = f.t05PutFlag(t, "global", "", "trade.booking", true, "TEST_T09")
	t09ExpectOK(t, w, http.StatusOK, "重新开启 trade.booking")
	flag = t05DecodeFlag(t, w)
	t09Equal(t, "开关恢复 enabled", flag.Enabled, true)

	newBody := t09SessionBody("2026-02-02", "TEST_恢复新建", "2026-02-02T11:00:00Z", "2026-02-02T15:00:00Z",
		t09ItemsJSON(t09ItemEntry(d1.ID, 3800, 5))+
			t09SlotsJSON(t09SlotEntry("2026-02-02T11:00:00Z", "2026-02-02T12:30:00Z", 3)))
	// 先把 draftEdit 补齐 items/slots 后发布
	w = f.do(t, "PATCH", "/v1/merchant/sessions/"+draftEdit.ID, owner, newBody, nil)
	t09ExpectOK(t, w, http.StatusOK, "恢复后补齐草稿")
	created := t09PublishOK(t, f, owner, draftEdit.ID)
	t09Equal(t, "恢复后发布成功", created.Status, "published")
	w = f.do(t, "POST", "/v1/merchant/sessions/copy", owner, "", nil)
	t09ExpectOK(t, w, http.StatusCreated, "恢复后复制场次")
	reCreated := t09CreateDraft(t, f, owner, newBody)
	t09Equal(t, "恢复后新建草稿状态", reCreated.Status, "draft")
	t09Equal(t, "恢复后新建草稿 ID 非空", len(reCreated.ID), 26)

	// 数据库层面核对：开启后 state 生效（feature_flag 行 enabled=1）
	t09Equal(t, "feature_flag 当前 enabled",
		t09QueryInt(t, gdb, "SELECT enabled AS v FROM feature_flag WHERE feature_key = 'trade.booking' AND scope_type = 'platform' ORDER BY config_version DESC LIMIT 1"), 1)
}
