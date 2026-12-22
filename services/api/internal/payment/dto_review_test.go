package payment

import (
	"encoding/json"
	"testing"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
)

func TestBookingDetailDTOReviewMapping(t *testing.T) {
	b := Booking{
		ID:             "B1",
		BookingNo:      "BK202602010001",
		MerchantID:     "M1",
		UserID:         "U1",
		SessionID:      "S1",
		SlotID:         strPtr("SL1"),
		Status:         BookingStatusRedeemed,
		PartySize:      2,
		TotalAmountFen: 3800,
		DepositFen:     760,
	}

	// 未评价：review 显式输出 null。
	noReview := BookingDetailDTO(CreateBookingView{Booking: b})
	if !noReview.Review.IsSpecified() || !noReview.Review.IsNull() {
		t.Fatalf("未评价订单 review 应为显式 null，实际 specified=%v null=%v", noReview.Review.IsSpecified(), noReview.Review.IsNull())
	}
	rawNo, err := json.Marshal(noReview)
	if err != nil {
		t.Fatalf("序列化未评价订单详情失败: %v", err)
	}
	var fieldsNo map[string]json.RawMessage
	if err := json.Unmarshal(rawNo, &fieldsNo); err != nil {
		t.Fatalf("解析未评价订单详情失败: %v", err)
	}
	if v, ok := fieldsNo["review"]; !ok || string(v) != "null" {
		t.Fatalf("未评价订单 JSON review 应为 null，实际 ok=%v value=%s", ok, string(v))
	}

	// 已评价：review 返回完整评价内容。
	content := "TEST_很好吃"
	images := []string{"https://img.test/1.png"}
	review := &httpapi.Review{
		Id:         "RV1",
		BookingId:  "B1",
		MerchantId: "M1",
		UserId:     "U1",
		Rating:     4,
		Content:    &content,
		Images:     &images,
		Status:     httpapi.ReviewStatusApproved,
	}
	withReview := BookingDetailDTO(CreateBookingView{Booking: b, Review: review})
	if withReview.Review.IsNull() || !withReview.Review.IsSpecified() {
		t.Fatalf("已评价订单 review 不应为 null")
	}
	got, err := withReview.Review.Get()
	if err != nil {
		t.Fatalf("读取 review 失败: %v", err)
	}
	if got.Id != "RV1" || got.BookingId != "B1" || got.Rating != 4 || got.Status != httpapi.ReviewStatusApproved {
		t.Fatalf("review 映射异常: %+v", got)
	}
	if got.Content == nil || *got.Content != content {
		t.Fatalf("review 内容映射异常: %+v", got.Content)
	}
	if got.Images == nil || len(*got.Images) != 1 || (*got.Images)[0] != images[0] {
		t.Fatalf("review 图片映射异常: %+v", got.Images)
	}
}
