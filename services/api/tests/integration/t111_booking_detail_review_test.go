package integration

// I74-111（T12 GAP-01）：GET /v1/bookings/{id} 订单详情 review 字段回显回归测试。
//
// 覆盖：
//   - 评价前 detail.review 显式为 null；
//   - 核销后提交评价，顾客/所属商户/平台管理员查询订单详情均返回 review，
//     且 id、booking_id、merchant_id、user_id、rating、content、images、status 一致；
//   - 商户回复后订单详情实时反映 reply/replied_at；
//   - 其他顾客越权访问仍返回 403，未认证返回 401；
//   - 另一笔已核销但未评价的订单仍返回 null（评价不串单）。

import (
	"encoding/json"
	"net/http"
	"testing"
)

type t111BookingDetailResp struct {
	Booking t10Booking     `json:"booking"`
	Review  *t11ReviewResp `json:"review"`
}

func t111DecodeReviewField(t *testing.T, body []byte, label string) json.RawMessage {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatalf("%s: 解析响应字段失败: %v body=%s", label, err, string(body))
	}
	raw, ok := fields["review"]
	if !ok {
		t.Fatalf("%s: 响应缺少 review 字段 body=%s", label, string(body))
	}
	return raw
}

func TestT111BookingDetailReviewEcho(t *testing.T) {
	e := t11Setup(t)
	f := e.f
	gdb := f.gdb
	cust := f.tokens["customer"]
	cust2 := f.tokens["customer2"]
	owner := f.tokens["owner"]
	staff := f.tokens["staff"]
	admin := f.tokens["admin"]

	redeemedID, _ := e.redeemedBooking(t, "TEST_T111_BK_REVIEW")
	noReviewID, _ := e.redeemedBooking(t, "TEST_T111_BK_NOREVIEW")

	// ---- 评价前：review 为 null ----
	w := f.do(t, "GET", "/v1/bookings/"+redeemedID, cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "评价前查询订单详情")
	if raw := t111DecodeReviewField(t, w.Body.Bytes(), "评价前订单详情"); string(raw) != "null" {
		t.Fatalf("评价前 review 应为 null，实际 %s", string(raw))
	}
	detBefore := t09Decode[t111BookingDetailResp](t, w, "评价前订单详情")
	if detBefore.Review != nil {
		t.Fatalf("评价前 review 应为空，实际 %+v", detBefore.Review)
	}

	// ---- 越权访问：其他顾客 403，未认证 401 ----
	w = f.do(t, "GET", "/v1/bookings/"+redeemedID, cust2, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "其他顾客查询订单详情")
	w = f.do(t, "GET", "/v1/bookings/"+redeemedID, "", "", nil)
	t09ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "未认证查询订单详情")

	// ---- 提交评价 ----
	w = f.do(t, "POST", "/v1/bookings/"+redeemedID+"/review", cust,
		`{"rating":4,"content":"TEST_T111_订单详情评价","images":["https://img.test/t111-1.png"]}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "提交评价")
	rev := t09Decode[t11ReviewResp](t, w, "提交评价")
	if len(rev.ID) != 26 || rev.BookingID != redeemedID || rev.Rating != 4 {
		t.Fatalf("评价响应异常: %+v", rev)
	}

	assertDetailReview := func(token, label string) t11ReviewResp {
		t.Helper()
		resp := f.do(t, "GET", "/v1/bookings/"+redeemedID, token, "", nil)
		t09ExpectOK(t, resp, http.StatusOK, label)
		raw := t111DecodeReviewField(t, resp.Body.Bytes(), label)
		if string(raw) == "null" {
			t.Fatalf("%s: 已评价订单 review 不应为 null", label)
		}
		det := t09Decode[t111BookingDetailResp](t, resp, label)
		if det.Review == nil {
			t.Fatalf("%s: 已评价订单 review 不应为空", label)
		}
		if det.Booking.ID != redeemedID || det.Booking.Status != "redeemed" {
			t.Fatalf("%s: 订单字段异常: %+v", label, det.Booking)
		}
		r := *det.Review
		if r.ID != rev.ID {
			t.Errorf("%s: review.id=%q want %q", label, r.ID, rev.ID)
		}
		if r.BookingID != redeemedID {
			t.Errorf("%s: review.booking_id=%q want %q", label, r.BookingID, redeemedID)
		}
		if r.MerchantID != f.merchantID || r.UserID != f.custID {
			t.Errorf("%s: review 归属异常: merchant=%q user=%q", label, r.MerchantID, r.UserID)
		}
		if r.Rating != 4 {
			t.Errorf("%s: review.rating=%d want 4", label, r.Rating)
		}
		if r.Content == nil || *r.Content != "TEST_T111_订单详情评价" {
			t.Errorf("%s: review.content=%v", label, r.Content)
		}
		if r.Images == nil || len(*r.Images) != 1 || (*r.Images)[0] != "https://img.test/t111-1.png" {
			t.Errorf("%s: review.images=%v", label, r.Images)
		}
		if r.Status != "approved" {
			t.Errorf("%s: review.status=%q want approved", label, r.Status)
		}
		if r.CreatedAt.IsZero() {
			t.Errorf("%s: review.created_at 为空", label)
		}
		return r
	}

	// 顾客本人、所属商户（老板/员工）、平台管理员均可查看且内容一致。
	assertDetailReview(cust, "顾客查询已评价订单详情")
	assertDetailReview(owner, "商户老板查询已评价订单详情")
	assertDetailReview(staff, "商户员工查询已评价订单详情")
	assertDetailReview(admin, "平台管理员查询已评价订单详情")

	// ---- 越权访问仍被拒绝（评价后）----
	w = f.do(t, "GET", "/v1/bookings/"+redeemedID, cust2, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "评价后其他顾客查询订单详情")

	// ---- 另一笔未评价订单仍为 null（评价不串单）----
	w = f.do(t, "GET", "/v1/bookings/"+noReviewID, cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "未评价订单详情")
	if raw := t111DecodeReviewField(t, w.Body.Bytes(), "未评价订单详情"); string(raw) != "null" {
		t.Fatalf("未评价订单 review 应为 null，实际 %s", string(raw))
	}
	w = f.do(t, "GET", "/v1/bookings/"+noReviewID, cust2, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "其他顾客查询未评价订单详情")

	// ---- 商户回复后订单详情反映回复内容 ----
	w = f.do(t, "POST", "/v1/merchant/reviews/"+rev.ID+"/reply", owner, `{"content":"TEST_T111_商户回复"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "商户回复评价")
	replied := assertDetailReview(cust, "回复后顾客查询订单详情")
	if replied.Reply == nil || *replied.Reply != "TEST_T111_商户回复" {
		t.Fatalf("订单详情 review.reply=%v want TEST_T111_商户回复", replied.Reply)
	}
	if replied.RepliedAt == nil {
		t.Fatalf("订单详情 review.replied_at 为空")
	}

	// 数据库仅一条评价（唯一约束）保持不变。
	t09Equal(t, "review 行数唯一", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM review WHERE booking_id = ?", redeemedID), 1)
}
