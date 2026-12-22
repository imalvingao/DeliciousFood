package trade

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// ---- 状态迁移 ----

func TestCanTransitionSession(t *testing.T) {
	cases := []struct {
		from, to string
		want     bool
	}{
		{SessionStatusDraft, SessionStatusPublished, true},
		{SessionStatusDraft, SessionStatusCancelled, true},
		{SessionStatusDraft, SessionStatusEnded, false},
		{SessionStatusDraft, SessionStatusDraft, false},
		{SessionStatusPublished, SessionStatusCancelled, true},
		{SessionStatusPublished, SessionStatusEnded, true},
		{SessionStatusPublished, SessionStatusPublished, false},
		{SessionStatusPublished, SessionStatusDraft, false},
		{SessionStatusCancelled, SessionStatusDraft, false},
		{SessionStatusCancelled, SessionStatusPublished, false},
		{SessionStatusEnded, SessionStatusCancelled, false},
		{"unknown", SessionStatusPublished, false},
		{"", SessionStatusDraft, false},
	}
	for _, tc := range cases {
		if got := CanTransitionSession(tc.from, tc.to); got != tc.want {
			t.Errorf("CanTransitionSession(%q,%q)=%v，期望 %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestCanTransitionBooking(t *testing.T) {
	cases := []struct {
		from, to string
		want     bool
	}{
		{BookingStatusPendingPayment, BookingStatusPaid, true},
		{BookingStatusPendingPayment, BookingStatusCancelled, true},
		{BookingStatusPendingPayment, BookingStatusExpired, true},
		{BookingStatusPendingPayment, BookingStatusConfirmed, false},
		{BookingStatusPendingPayment, BookingStatusRefundPending, false},
		{BookingStatusPaid, BookingStatusConfirmed, true},
		{BookingStatusPaid, BookingStatusCancelled, true},
		{BookingStatusPaid, BookingStatusRefundPending, true},
		{BookingStatusPaid, BookingStatusRedeemed, true},
		{BookingStatusPaid, BookingStatusRefunded, false},
		{BookingStatusConfirmed, BookingStatusRedeemed, true},
		{BookingStatusConfirmed, BookingStatusCancelled, true},
		{BookingStatusConfirmed, BookingStatusRefundPending, true},
		{BookingStatusConfirmed, BookingStatusClosedNoShow, true},
		{BookingStatusConfirmed, BookingStatusRefunded, false},
		{BookingStatusRefundPending, BookingStatusRefunded, true},
		{BookingStatusRefundPending, BookingStatusCancelled, false},
		{BookingStatusRedeemed, BookingStatusRefundPending, false},
		{BookingStatusRedeemed, BookingStatusCancelled, false},
		{BookingStatusCancelled, BookingStatusRefunded, false},
		{BookingStatusRefunded, BookingStatusRefundPending, false},
		{BookingStatusExpired, BookingStatusPaid, false},
		{"", BookingStatusPaid, false},
	}
	for _, tc := range cases {
		if got := CanTransitionBooking(tc.from, tc.to); got != tc.want {
			t.Errorf("CanTransitionBooking(%q,%q)=%v，期望 %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestCanTransitionSessionLocation(t *testing.T) {
	cases := map[string]bool{
		SessionStatusDraft:     true,
		SessionStatusPublished: true,
		SessionStatusCancelled: false,
		SessionStatusEnded:     false,
		"":                     false,
		"weird":                false,
	}
	for status, want := range cases {
		if got := CanTransitionSessionLocation(status); got != want {
			t.Errorf("CanTransitionSessionLocation(%q)=%v，期望 %v", status, got, want)
		}
	}
}

// ---- 营业日计算 ----

func TestComputeBusinessDay(t *testing.T) {
	// 上海时间 2026-03-10 05:30（UTC 2026-03-09 21:30），cutoff=6 → 本地 2026-03-09 23:30 → 营业日 2026-03-09。
	t1 := time.Date(2026, 3, 9, 21, 30, 0, 0, time.UTC)
	if got := computeBusinessDay(t1, "Asia/Shanghai", 6); got.Format("2006-01-02") != "2026-03-09" {
		t.Errorf("cutoff 前营业日 = %s，期望 2026-03-09", got.Format("2006-01-02"))
	}
	// 上海时间 2026-03-10 06:30（UTC 2026-03-09 22:30），cutoff=6 → 本地 2026-03-10 00:30 → 营业日 2026-03-10。
	t2 := time.Date(2026, 3, 9, 22, 30, 0, 0, time.UTC)
	if got := computeBusinessDay(t2, "Asia/Shanghai", 6); got.Format("2006-01-02") != "2026-03-10" {
		t.Errorf("cutoff 后营业日 = %s，期望 2026-03-10", got.Format("2006-01-02"))
	}
	// cutoff=0 时按自然日（上海）。
	t3 := time.Date(2026, 3, 9, 16, 30, 0, 0, time.UTC) // 上海 2026-03-10 00:30
	if got := computeBusinessDay(t3, "Asia/Shanghai", 0); got.Format("2006-01-02") != "2026-03-10" {
		t.Errorf("cutoff=0 营业日 = %s，期望 2026-03-10", got.Format("2006-01-02"))
	}
	// 返回值应为 UTC 零点。
	got := computeBusinessDay(t1, "Asia/Shanghai", 6)
	if got.Location() != time.UTC || got.Hour() != 0 || got.Minute() != 0 || got.Second() != 0 {
		t.Errorf("营业日应为 UTC 零点，得到 %v", got)
	}
	// 非法/空/"Local" 时区回退 Asia/Shanghai。
	for _, tz := range []string{"", "  ", "No/Such_Zone", "Local"} {
		got := computeBusinessDay(t1, tz, 6)
		if got.Format("2006-01-02") != "2026-03-09" {
			t.Errorf("时区 %q 回退结果 = %s，期望 2026-03-09", tz, got.Format("2006-01-02"))
		}
	}
	// 其他时区（纽约 UTC-5，3 月为 EST）：UTC 2026-01-10 02:00 → 本地 2026-01-09 21:00；cutoff 6 → 15:00 → 2026-01-09。
	tNY := time.Date(2026, 1, 10, 2, 0, 0, 0, time.UTC)
	if got := computeBusinessDay(tNY, "America/New_York", 6); got.Format("2006-01-02") != "2026-01-09" {
		t.Errorf("纽约时区营业日 = %s，期望 2026-01-09", got.Format("2006-01-02"))
	}
}

// ---- 规则快照 ----

func TestRuleSnapshotHelpers(t *testing.T) {
	def := defaultRuleSnapshot()
	if def.DepositRatioBp != 2000 || def.CancelCutoffHours != 0 || def.RuleVersion != "v1" {
		t.Fatalf("默认规则快照不符合已确认口径: %+v", def)
	}
	if def.RefundPolicyText == "" || def.MissedPolicyText == "" {
		t.Fatalf("默认规则文案不能为空: %+v", def)
	}
	raw := ruleSnapshotJSON(def)
	got, ok := parseRuleSnapshot(raw)
	if !ok || got != def {
		t.Fatalf("规则快照序列化/解析往返不一致: ok=%v got=%+v", ok, got)
	}
	// 空/非法/缺 rule_version 均返回 false。
	for _, bad := range [][]byte{nil, []byte(""), []byte("  "), []byte("not-json"), []byte(`{"deposit_ratio_bp":2000}`), []byte(`{}`)} {
		if _, ok := parseRuleSnapshot(bad); ok {
			t.Errorf("parseRuleSnapshot(%q) 期望 false", string(bad))
		}
	}
	if ruleSnapshotPtr(nil) != nil || ruleSnapshotPtr([]byte("bad")) != nil {
		t.Errorf("非法快照指针应为 nil")
	}
	p := ruleSnapshotPtr(raw)
	if p == nil || p.DepositRatioBp != 2000 || p.CancelCutoffHours != 0 || p.RuleVersion != "v1" {
		t.Fatalf("ruleSnapshotPtr 结果异常: %+v", p)
	}
	// 缺 rule_version 的 JSON 默认快照往返仍合法。
	emptyJSON := ruleSnapshotJSON(RuleSnapshot{})
	if _, ok := parseRuleSnapshot(emptyJSON); ok {
		t.Errorf("空 RuleVersion 的快照不应被 parseRuleSnapshot 接受")
	}
}

// ---- 校验辅助 ----

func TestValidationErrDetails(t *testing.T) {
	e := validationErr("参数错误", map[string]string{"name": "必填"})
	if e.Code != apperr.CodeValidationFailed || e.HTTPStatus != 400 {
		t.Fatalf("错误码/状态异常: %+v", e)
	}
	if e.Message != "参数错误" {
		t.Errorf("消息 = %q", e.Message)
	}
	fields, ok := e.Details["fields"].([]map[string]string)
	if !ok || len(fields) != 1 || fields[0]["field"] != "name" || fields[0]["message"] != "必填" {
		t.Fatalf("details.fields 结构异常: %#v", e.Details)
	}
	noFields := validationErr("无字段", nil)
	if _, exists := noFields.Details["fields"]; exists {
		t.Errorf("空字段不应写入 details.fields")
	}
}

func TestTrimStrPtrAndRuneLenAndItoa(t *testing.T) {
	if trimStrPtr(nil) != nil {
		t.Errorf("nil 输入应返回 nil")
	}
	blank := "   "
	if trimStrPtr(&blank) != nil {
		t.Errorf("空白字符串应返回 nil")
	}
	s := "  abc  "
	got := trimStrPtr(&s)
	if got == nil || *got != "abc" {
		t.Errorf("trimStrPtr = %v，期望 abc", got)
	}
	if runeLen("中文ab") != 4 {
		t.Errorf("runeLen 中文按字符计数，得到 %d", runeLen("中文ab"))
	}
	cases := map[int]string{0: "0", 1: "1", 9: "9", 10: "10", 123: "123", -7: "-7"}
	for n, want := range cases {
		if itoa(n) != want {
			t.Errorf("itoa(%d)=%q，期望 %q", n, itoa(n), want)
		}
	}
	lat := 91.0
	if e := validLatLng(&lat, nil); e == nil || e.Code != apperr.CodeValidationFailed {
		t.Errorf("纬度越界应返回校验错误，得到 %v", e)
	}
	lng := -181.0
	if e := validLatLng(nil, &lng); e == nil || e.Code != apperr.CodeValidationFailed {
		t.Errorf("经度越界应返回校验错误，得到 %v", e)
	}
	okLat, okLng := 31.23, 121.47
	if e := validLatLng(&okLat, &okLng); e != nil {
		t.Errorf("合法经纬度应通过: %v", e)
	}
	if e := validLatLng(nil, nil); e != nil {
		t.Errorf("空经纬度应通过: %v", e)
	}
}

func TestPageAndActorHelpers(t *testing.T) {
	p := Page{Page: 3, PageSize: 20}
	if p.Offset() != 40 || p.Limit() != 20 {
		t.Errorf("Page Offset/Limit = %d/%d，期望 40/20", p.Offset(), p.Limit())
	}
	a := Actor{ID: "u1", Role: "merchant_owner", RequestID: "req-1", IP: "127.0.0.1"}
	scopeType, scopeID := a.merchantScope("m1")
	if scopeType != ScopeMerchant || scopeID != "m1" {
		t.Errorf("merchantScope = %q,%q", scopeType, scopeID)
	}
	ev := a.event(scopeType, scopeID, "dish.create", EntityDish, "d1", map[string]any{"a": 1}, map[string]any{"a": 2})
	if ev.ActorID != "u1" || ev.ActorType != "user" || ev.ActorRole != "merchant_owner" || ev.Action != "dish.create" ||
		ev.ScopeType != ScopeMerchant || ev.ScopeID != "m1" || ev.TargetType != EntityDish || ev.TargetID != "d1" ||
		ev.RequestID != "req-1" || ev.IP != "127.0.0.1" {
		t.Fatalf("审计事件字段异常: %+v", ev)
	}
	if ev.Before == nil || ev.After == nil {
		t.Fatalf("before/after 应保留")
	}
}

func TestValidateDishInput(t *testing.T) {
	t.Run("合法且默认状态", func(t *testing.T) {
		in, e := validateDishInput(DishInput{Name: "  招牌烤鱼  ", PriceFen: 6800})
		if e != nil {
			t.Fatalf("应通过: %v", e)
		}
		if in.Name != "招牌烤鱼" || in.PriceFen != 6800 {
			t.Errorf("规范化后输入异常: %+v", in)
		}
	})
	t.Run("名称为空与超长", func(t *testing.T) {
		_, e := validateDishInput(DishInput{Name: "   "})
		if e == nil || e.Code != apperr.CodeValidationFailed || e.Message != "菜品参数校验失败" {
			t.Fatalf("应报校验错误: %v", e)
		}
		if fields, _ := e.Details["fields"].([]map[string]string); fields == nil || fields[0]["field"] != "name" {
			t.Errorf("应定位 name 字段: %#v", e.Details)
		}
		_, e = validateDishInput(DishInput{Name: strings.Repeat("菜", 129)})
		if e == nil {
			t.Fatalf("超过 128 字符应失败")
		}
		if _, e := validateDishInput(DishInput{Name: strings.Repeat("菜", 128)}); e != nil {
			t.Errorf("128 字符应通过: %v", e)
		}
	})
	t.Run("价格为负", func(t *testing.T) {
		_, e := validateDishInput(DishInput{Name: "a", PriceFen: -1})
		if e == nil || e.Code != apperr.CodeValidationFailed {
			t.Fatalf("负价格应失败: %v", e)
		}
	})
	t.Run("描述与图片超长", func(t *testing.T) {
		longDesc := strings.Repeat("x", 2001)
		longURL := "https://example.com/" + strings.Repeat("a", 512)
		_, e := validateDishInput(DishInput{Name: "a", Description: &longDesc, ImageURL: &longURL})
		if e == nil {
			t.Fatalf("超长描述/图片应失败")
		}
		fs := e.Details["fields"].([]map[string]string)
		found := map[string]bool{}
		for _, f := range fs {
			found[f["field"]] = true
		}
		if !found["description"] || !found["image_url"] {
			t.Errorf("应同时报告 description 与 image_url: %v", fs)
		}
	})
	t.Run("状态非法与 trim", func(t *testing.T) {
		bad := "paused"
		if _, e := validateDishInput(DishInput{Name: "a", Status: &bad}); e == nil {
			t.Fatalf("非法状态应失败")
		}
		ok := " inactive "
		in, e := validateDishInput(DishInput{Name: "a", Status: &ok})
		if e != nil || in.Status == nil || *in.Status != DishStatusInactive {
			t.Fatalf("状态应 trim 为 inactive: in=%+v err=%v", in, e)
		}
	})
}

func TestValidateSessionBasic(t *testing.T) {
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	valid := func() SessionInput {
		return SessionInput{
			Day:     time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
			StartAt: now,
			EndAt:   now.Add(4 * time.Hour),
		}
	}
	t.Run("最小合法输入", func(t *testing.T) {
		in, e := validateSessionBasic(valid())
		if e != nil {
			t.Fatalf("应通过: %v", e)
		}
		if in.Day.IsZero() || !in.StartAt.Equal(now) {
			t.Errorf("输入被破坏: %+v", in)
		}
	})
	t.Run("缺少必填字段", func(t *testing.T) {
		_, e := validateSessionBasic(SessionInput{})
		if e == nil || e.Message != "场次参数校验失败" {
			t.Fatalf("应报场次参数校验失败: %v", e)
		}
		fs := e.Details["fields"].([]map[string]string)
		got := map[string]bool{}
		for _, f := range fs {
			got[f["field"]] = true
		}
		for _, k := range []string{"day", "start_at", "end_at"} {
			if !got[k] {
				t.Errorf("应报告缺失字段 %s: %v", k, fs)
			}
		}
	})
	t.Run("结束时间不晚于开始时间", func(t *testing.T) {
		in := valid()
		in.EndAt = in.StartAt
		_, e := validateSessionBasic(in)
		if e == nil {
			t.Fatalf("end_at == start_at 应失败")
		}
		if fs := e.Details["fields"].([]map[string]string); fs[0]["field"] != "end_at" {
			t.Errorf("应定位 end_at: %v", fs)
		}
		in.EndAt = in.StartAt.Add(-time.Minute)
		if _, e := validateSessionBasic(in); e == nil {
			t.Fatalf("end_at < start_at 应失败")
		}
	})
	t.Run("可选字段长度与经纬度范围", func(t *testing.T) {
		in := valid()
		longTitle := strings.Repeat("场", 129)
		longAddr := strings.Repeat("址", 256)
		longNote := strings.Repeat("注", 513)
		lat := 90.1
		lng := -180.1
		in.Title, in.Address, in.Note, in.Lat, in.Lng = &longTitle, &longAddr, &longNote, &lat, &lng
		_, e := validateSessionBasic(in)
		if e == nil {
			t.Fatalf("超限输入应失败")
		}
		got := map[string]bool{}
		for _, f := range e.Details["fields"].([]map[string]string) {
			got[f["field"]] = true
		}
		for _, k := range []string{"title", "address", "note", "lat", "lng"} {
			if !got[k] {
				t.Errorf("应报告字段 %s: %v", k, e.Details)
			}
		}
	})
	t.Run("菜品与时段条目校验", func(t *testing.T) {
		in := valid()
		slotStart := now
		in.Items = []SessionItemInput{
			{DishID: "d1", PriceFen: 100, TotalQty: 5},
			{DishID: "d1", PriceFen: -1, TotalQty: -1},
			{DishID: "  "},
		}
		in.Slots = []SessionSlotInput{
			{StartAt: slotStart, EndAt: slotStart.Add(time.Hour), Capacity: 10},
			{StartAt: slotStart, EndAt: slotStart.Add(-time.Hour), Capacity: -5},
		}
		_, e := validateSessionBasic(in)
		if e == nil {
			t.Fatalf("条目校验应失败")
		}
		got := map[string]bool{}
		for _, f := range e.Details["fields"].([]map[string]string) {
			got[f["field"]] = true
		}
		for _, k := range []string{
			"items[1].dish_id", "items[1].price_fen", "items[1].total_qty", "items[2].dish_id",
			"slots[1].end_at", "slots[1].capacity", "slots[1].start_at",
		} {
			if !got[k] {
				t.Errorf("应报告字段 %s，实际: %v", k, e.Details)
			}
		}
	})
	t.Run("trim 可选字符串", func(t *testing.T) {
		in := valid()
		blank := "   "
		title := " 周五夜宵 "
		in.Title, in.Address, in.Note = &title, &blank, nil
		got, e := validateSessionBasic(in)
		if e != nil {
			t.Fatalf("应通过: %v", e)
		}
		if got.Title == nil || *got.Title != "周五夜宵" {
			t.Errorf("title 应 trim: %v", got.Title)
		}
		if got.Address != nil {
			t.Errorf("空白 address 应归一为 nil: %v", *got.Address)
		}
	})
}

func TestOnSale(t *testing.T) {
	cases := []struct {
		name string
		it   SessionMenuItem
		want bool
	}{
		{"正常在售", SessionMenuItem{Status: MenuItemStatusActive, Capacity: 5, SoldQty: 2}, true},
		{"售罄标志", SessionMenuItem{Status: MenuItemStatusActive, Capacity: 5, SoldQty: 2, IsSoldOut: true}, false},
		{"库存耗尽", SessionMenuItem{Status: MenuItemStatusActive, Capacity: 5, SoldQty: 5}, false},
		{"下架", SessionMenuItem{Status: MenuItemStatusInactive, Capacity: 5, SoldQty: 0}, false},
		{"零容量", SessionMenuItem{Status: MenuItemStatusActive, Capacity: 0, SoldQty: 0}, false},
	}
	for _, tc := range cases {
		if got := onSale(tc.it); got != tc.want {
			t.Errorf("%s: onSale=%v，期望 %v", tc.name, got, tc.want)
		}
	}
}

// ---- 时段更新请求体解析 ----

func TestParseTimeSlotPatches(t *testing.T) {
	t.Run("数组形态", func(t *testing.T) {
		body := `[{"id":"s1","capacity":10},{"id":"s2","status":"closed"},{"slot_id":"s3","capacity":null,"status":null}]`
		got, e := parseTimeSlotPatches([]byte(body))
		if e != nil {
			t.Fatalf("应通过: %v", e)
		}
		if len(got) != 3 {
			t.Fatalf("条数 = %d，期望 3", len(got))
		}
		if got[0].ID != "s1" || got[0].Capacity == nil || *got[0].Capacity != 10 || got[0].Status != nil {
			t.Errorf("第 1 项异常: %+v", got[0])
		}
		if got[1].ID != "s2" || got[1].Status == nil || *got[1].Status != "closed" || got[1].Capacity != nil {
			t.Errorf("第 2 项异常: %+v", got[1])
		}
		if got[2].ID != "s3" || got[2].Capacity != nil || got[2].Status != nil {
			t.Errorf("null 字段应忽略且支持 slot_id 别名: %+v", got[2])
		}
	})
	t.Run("对象 items/slots 形态", func(t *testing.T) {
		got, e := parseTimeSlotPatches([]byte(`{"items":[{"id":"a","capacity":3}]}`))
		if e != nil || len(got) != 1 || got[0].ID != "a" || *got[0].Capacity != 3 {
			t.Fatalf("items 形态解析异常: got=%+v err=%v", got, e)
		}
		got, e = parseTimeSlotPatches([]byte(`{"slots":[{"id":"b","capacity":4}]}`))
		if e != nil || len(got) != 1 || got[0].ID != "b" || *got[0].Capacity != 4 {
			t.Fatalf("slots 形态解析异常: got=%+v err=%v", got, e)
		}
		// items 优先于 slots。
		got, e = parseTimeSlotPatches([]byte(`{"items":[{"id":"i"}],"slots":[{"id":"s"}]}`))
		if e != nil || len(got) != 1 || got[0].ID != "i" {
			t.Fatalf("应优先 items: got=%+v err=%v", got, e)
		}
	})
	t.Run("错误场景", func(t *testing.T) {
		cases := []struct {
			name    string
			body    string
			msgPart string
		}{
			{"空体", "", "请求体不能为空"},
			{"空白体", "  \n ", "请求体不能为空"},
			{"空对象", "{}", "缺少时段列表"},
			{"空数组", "[]", "至少需要提供 1 个时段更新"},
			{"对象空列表", `{"items":[]}`, "至少需要提供 1 个时段更新"},
			{"非法 JSON 数组", "[{", "不是合法 JSON 数组"},
			{"非法 JSON 对象", `{"items":`, "不是合法 JSON"},
			{"items 非数组", `{"items":{}}`, "必须为数组"},
			{"基本类型", "123", "必须为 JSON 对象或数组"},
			{"项非对象", `["x"]`, "时段项必须为对象"},
			{"id 非字符串", `[{"id":123}]`, "时段 ID 必须为字符串"},
			{"slot_id 非字符串", `[{"slot_id":true}]`, "时段 ID 必须为字符串"},
			{"capacity 非整数", `[{"id":"s1","capacity":"ten"}]`, "capacity 必须为整数"},
			{"status 非字符串", `[{"id":"s1","status":1}]`, "status 必须为字符串"},
		}
		for _, tc := range cases {
			_, e := parseTimeSlotPatches([]byte(tc.body))
			if e == nil {
				t.Errorf("%s: 期望错误，得到 nil", tc.name)
				continue
			}
			if e.Code != apperr.CodeValidationFailed || e.HTTPStatus != 400 {
				t.Errorf("%s: 错误码/状态异常: %+v", tc.name, e)
			}
			if !strings.Contains(e.Message, tc.msgPart) {
				t.Errorf("%s: 消息 = %q，期望包含 %q", tc.name, e.Message, tc.msgPart)
			}
		}
	})
}

// ---- DTO 转换 ----

func TestDishDTO(t *testing.T) {
	desc := "描述"
	d := Dish{
		ID: "d1", MerchantID: "m1", Name: "烤鱼", Description: &desc, PriceFen: 5000,
		Status:    DishStatusActive,
		CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
	}
	v := DishDTO(d)
	if v.Id != "d1" || v.Name != "烤鱼" || v.PriceFen != 5000 || v.Status != httpapi.DishStatusActive || v.Description == nil || *v.Description != desc {
		t.Fatalf("DishDTO 异常: %+v", v)
	}
	if v.CreatedAt == nil || !v.CreatedAt.Equal(d.CreatedAt) {
		t.Errorf("CreatedAt 异常: %v", v.CreatedAt)
	}
	// 零时间应转为 nil。
	z := DishDTO(Dish{})
	if z.CreatedAt != nil || z.UpdatedAt != nil {
		t.Errorf("零时间应输出 nil: %v %v", z.CreatedAt, z.UpdatedAt)
	}
	list := DishListDTO(nil)
	if list == nil || len(list) != 0 {
		t.Errorf("DishListDTO(nil) 应返回非 nil 空切片")
	}
}

func TestSessionMenuItemDTO(t *testing.T) {
	now := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	t.Run("剩余量与售罄推导", func(t *testing.T) {
		it := SessionMenuItem{ID: "i1", SessionID: "s1", DishID: "d1", NameSnapshot: "烤串", PriceFen: 800,
			Capacity: 10, SoldQty: 3, IsSoldOut: false, Status: MenuItemStatusActive, CreatedAt: now, UpdatedAt: now}
		v := SessionMenuItemDTO(it)
		if v.TotalQty != 10 || v.SoldQty != 3 || v.RemainingQty == nil || *v.RemainingQty != 7 {
			t.Fatalf("数量字段异常: %+v", v)
		}
		if v.IsSoldOut == nil || *v.IsSoldOut {
			t.Fatalf("未售罄标志异常: %v", v.IsSoldOut)
		}
		if v.Status == nil || *v.Status != httpapi.SessionMenuItemStatusActive {
			t.Errorf("状态异常: %v", v.Status)
		}
	})
	t.Run("售罄标志或库存耗尽", func(t *testing.T) {
		it := SessionMenuItem{Capacity: 5, SoldQty: 5, Status: MenuItemStatusActive}
		v := SessionMenuItemDTO(it)
		if v.RemainingQty == nil || *v.RemainingQty != 0 || v.IsSoldOut == nil || !*v.IsSoldOut {
			t.Fatalf("库存耗尽应推导为售罄: remaining=%v soldOut=%v", v.RemainingQty, v.IsSoldOut)
		}
		it2 := SessionMenuItem{Capacity: 5, SoldQty: 1, IsSoldOut: true, Status: MenuItemStatusActive}
		if v2 := SessionMenuItemDTO(it2); v2.IsSoldOut == nil || !*v2.IsSoldOut || *v2.RemainingQty != 4 {
			t.Fatalf("手动售罄应保留: %+v", v2)
		}
		// 防御性：sold > capacity 时剩余量归 0。
		it3 := SessionMenuItem{Capacity: 2, SoldQty: 3}
		if v3 := SessionMenuItemDTO(it3); *v3.RemainingQty != 0 {
			t.Errorf("剩余量不应为负: %d", *v3.RemainingQty)
		}
	})
	if list := SessionMenuItemListDTO(nil); list == nil || len(list) != 0 {
		t.Errorf("SessionMenuItemListDTO(nil) 应返回非 nil 空切片")
	}
}

func TestTimeSlotDTO(t *testing.T) {
	start := time.Date(2026, 2, 1, 18, 0, 0, 0, time.FixedZone("CST", 8*3600))
	sl := TimeSlot{ID: "t1", SessionID: "s1", StartTime: start, EndTime: start.Add(2 * time.Hour),
		Capacity: 8, ReservedQty: 2, Status: SlotStatusActive, CreatedAt: start, UpdatedAt: start}
	v := TimeSlotDTO(sl)
	if v.Id != "t1" || v.Capacity != 8 || v.BookedCount == nil || *v.BookedCount != 2 {
		t.Fatalf("TimeSlotDTO 异常: %+v", v)
	}
	if !v.StartAt.Equal(start) || v.StartAt.Location() != time.UTC || v.EndAt.Location() != time.UTC {
		t.Errorf("时间应规范为 UTC: start=%v end=%v", v.StartAt, v.EndAt)
	}
	if v.Status != httpapi.TimeSlotStatusActive {
		t.Errorf("状态 = %q", v.Status)
	}
	if list := TimeSlotListDTO(nil); list == nil || len(list) != 0 {
		t.Errorf("TimeSlotListDTO(nil) 应返回非 nil 空切片")
	}
}

func TestBusinessSessionDTO(t *testing.T) {
	s := BusinessSession{
		ID: "s1", MerchantID: "m1", CityID: "c1",
		Day:              time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
		Title:            strPtr("夜宵场"),
		StartAt:          time.Date(2026, 3, 1, 11, 0, 0, 0, time.UTC),
		EndAt:            time.Date(2026, 3, 1, 15, 0, 0, 0, time.UTC),
		Status:           SessionStatusDraft,
		RuleSnapshotJSON: ruleSnapshotJSON(defaultRuleSnapshot()),
		CreatedAt:        time.Date(2026, 2, 20, 0, 0, 0, 0, time.UTC),
		UpdatedAt:        time.Date(2026, 2, 20, 0, 0, 0, 0, time.UTC),
	}
	// items/slots 为 nil 时不输出该字段。
	v := BusinessSessionDTO(s, nil, nil)
	if v.Id != "s1" || v.MerchantId != "m1" || v.CityId == nil || *v.CityId != "c1" {
		t.Fatalf("字段异常: %+v", v)
	}
	if v.Day.Time.Format("2006-01-02") != "2026-03-01" {
		t.Errorf("Day = %v", v.Day)
	}
	if v.RuleSnapshot == nil || v.RuleSnapshot.RuleVersion != "v1" || v.RuleSnapshot.DepositRatioBp != 2000 {
		t.Errorf("RuleSnapshot 异常: %+v", v.RuleSnapshot)
	}
	if v.Items != nil || v.Slots != nil {
		t.Errorf("nil 切片不应输出 items/slots")
	}
	// 空（非 nil）切片仍输出空数组。
	empty := []SessionMenuItem{}
	v2 := BusinessSessionDTO(s, empty, []TimeSlot{})
	if v2.Items == nil || len(*v2.Items) != 0 || v2.Slots == nil || len(*v2.Slots) != 0 {
		t.Errorf("非 nil 空切片应输出空数组")
	}
	// 非 nil 切片输出条目。
	v3 := BusinessSessionDTO(s, []SessionMenuItem{{ID: "i1", Capacity: 3}}, []TimeSlot{{ID: "t1", Capacity: 4}})
	if v3.Items == nil || len(*v3.Items) != 1 || v3.Slots == nil || len(*v3.Slots) != 1 {
		t.Errorf("应输出 items/slots: %+v", v3)
	}
	// 非法 rule_snapshot_json → RuleSnapshot nil。
	sBad := s
	sBad.RuleSnapshotJSON = []byte("bad")
	if vBad := BusinessSessionDTO(sBad, nil, nil); vBad.RuleSnapshot != nil {
		t.Errorf("非法规则快照应为 nil")
	}
	if list := BusinessSessionListDTO(nil); list == nil || len(list) != 0 {
		t.Errorf("BusinessSessionListDTO(nil) 应返回非 nil 空切片")
	}
}

func TestBusinessSessionDetailDTO(t *testing.T) {
	s := BusinessSession{ID: "s1", Status: SessionStatusPublished, Day: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}
	d := BusinessSessionDetailDTO(s, []SessionMenuItem{}, []TimeSlot{}, OrderSummary{PaidCount: 3, RedeemedCount: 1, RevenueFen: 12000})
	if d.Session.Id != "s1" {
		t.Fatalf("Session 异常: %+v", d.Session)
	}
	if d.OrdersSummary == nil || d.OrdersSummary.PaidCount == nil || *d.OrdersSummary.PaidCount != 3 ||
		d.OrdersSummary.RedeemedCount == nil || *d.OrdersSummary.RedeemedCount != 1 ||
		d.OrdersSummary.RevenueFen == nil || *d.OrdersSummary.RevenueFen != 12000 {
		t.Fatalf("OrdersSummary 异常: %+v", d.OrdersSummary)
	}
}

func TestPrepSummaryDTO(t *testing.T) {
	items := []SessionMenuItem{
		{ID: "i1", NameSnapshot: "烤鱼", Capacity: 10},
		{ID: "i2", NameSnapshot: "毛豆", Capacity: 20},
	}
	slots := []TimeSlot{{ID: "t1", Capacity: 5, ReservedQty: 2}, {ID: "t2", Capacity: 4}}
	itemSold := map[string]int{"i1": 4}
	slotSummary := map[string]SlotBookingRow{"t1": {SlotID: "t1", BookingCount: 3, PartyCount: 8}}
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	v := PrepSummaryDTO("s1", items, itemSold, slots, slotSummary, now)
	if v.SessionId != "s1" || v.GeneratedAt == nil || !v.GeneratedAt.Equal(now) {
		t.Fatalf("基础字段异常: %+v", v)
	}
	if len(v.SessionItemSummary) != 2 {
		t.Fatalf("菜品汇总条数 = %d", len(v.SessionItemSummary))
	}
	if v.SessionItemSummary[0].Name != "烤鱼" || v.SessionItemSummary[0].SoldQty != 4 || v.SessionItemSummary[0].TotalQty != 10 {
		t.Errorf("菜品汇总[0] 异常: %+v", v.SessionItemSummary[0])
	}
	if v.SessionItemSummary[1].Name != "毛豆" || v.SessionItemSummary[1].SoldQty != 0 || v.SessionItemSummary[1].TotalQty != 20 {
		t.Errorf("菜品汇总[1] 异常: %+v", v.SessionItemSummary[1])
	}
	if len(v.SlotSummary) != 2 {
		t.Fatalf("时段汇总条数 = %d", len(v.SlotSummary))
	}
	if v.SlotSummary[0].SlotId != "t1" || v.SlotSummary[0].BookingCount == nil || *v.SlotSummary[0].BookingCount != 3 || v.SlotSummary[0].PartyCount != 8 {
		t.Errorf("时段汇总[0] 异常: %+v", v.SlotSummary[0])
	}
	if v.SlotSummary[1].SlotId != "t2" || v.SlotSummary[1].BookingCount == nil || *v.SlotSummary[1].BookingCount != 0 || v.SlotSummary[1].PartyCount != 0 {
		t.Errorf("时段汇总[1] 异常: %+v", v.SlotSummary[1])
	}
}

func TestMerchantTodayDTO(t *testing.T) {
	m := MerchantRow{ID: "m1", CityID: "c1", Name: "TEST_商户", Category: strPtr("夜宵"), Address: strPtr("测试路 1 号")}
	rule := defaultRuleSnapshot()
	// 无当前场次与下一场次时，session/next_session 为显式 null。
	v := MerchantTodayDTO(m, nil, nil, nil, nil, rule)
	if v.Merchant.Id != "m1" || v.Merchant.CityId == nil || *v.Merchant.CityId != "c1" {
		t.Fatalf("Merchant 异常: %+v", v.Merchant)
	}
	if v.RuleSnapshot.RuleVersion != "v1" {
		t.Errorf("RuleSnapshot 异常: %+v", v.RuleSnapshot)
	}
	if v.Session == nil || !v.Session.IsNull() {
		t.Errorf("无场次时 session 应为显式 null")
	}
	if v.NextSession == nil || !v.NextSession.IsNull() {
		t.Errorf("无下一场次时 next_session 应为显式 null")
	}
	if v.Contents == nil || v.IdeasPreview == nil {
		t.Errorf("contents/ideas_preview 应为非 nil 空数组")
	}
	// 有场次与下一场次时输出值。
	cur := &BusinessSession{ID: "s1", Status: SessionStatusPublished, Day: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}
	next := &BusinessSession{ID: "s2", Status: SessionStatusPublished, Day: time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)}
	v2 := MerchantTodayDTO(m, cur, []SessionMenuItem{{ID: "i1"}}, []TimeSlot{{ID: "t1"}}, next, rule)
	if v2.Session == nil || v2.Session.IsNull() {
		t.Fatalf("session 应有值")
	}
	sv, err := v2.Session.Get()
	if err != nil || sv.Id != "s1" || sv.Items == nil || len(*sv.Items) != 1 || sv.Slots == nil || len(*sv.Slots) != 1 {
		t.Errorf("session 值异常: sv=%+v err=%v", sv, err)
	}
	if v2.NextSession == nil || v2.NextSession.IsNull() {
		t.Fatalf("next_session 应有值")
	}
	nv, err := v2.NextSession.Get()
	if err != nil || nv.Id != "s2" {
		t.Errorf("next_session 值异常: nv=%+v err=%v", nv, err)
	}
}

func TestBookingDTO(t *testing.T) {
	rule := defaultRuleSnapshot()
	slotID := "t1"
	b := BookingRow{
		ID: "b1", BookingNo: "BK001", MerchantID: "m1", UserID: "u1", SessionID: "s1", SlotID: &slotID,
		Status: BookingStatusConfirmed, PartySize: 4, DepositFen: 2000, TotalAmountFen: 10000, PayableAmountFen: 8000,
		RuleSnapshotJSON: ruleSnapshotJSON(rule), ContactName: strPtr("张三"), ContactPhone: strPtr("138****0000"), Remark: strPtr("少辣"),
		CreatedAt: time.Date(2026, 3, 1, 1, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 3, 1, 1, 0, 0, 0, time.UTC),
	}
	v := BookingDTO(b, []BookingItemRow{{ID: "bi1", BookingID: "b1", SessionMenuItemID: "i1", DishNameSnapshot: "烤鱼", Qty: 2, UnitPriceFen: 5000, AmountFen: 10000}})
	if v.Id != "b1" || v.BookingNo != "BK001" || v.Status != httpapi.BookingStatusConfirmed || v.PartySize != 4 {
		t.Fatalf("BookingDTO 基础字段异常: %+v", v)
	}
	if v.DepositAmountFen == nil || *v.DepositAmountFen != 2000 || v.ItemsAmountFen == nil || *v.ItemsAmountFen != 10000 || v.PayableAmountFen != 8000 {
		t.Errorf("金额字段异常: %+v", v)
	}
	if v.RuleSnapshot == nil || v.RuleSnapshot.RuleVersion != "v1" {
		t.Errorf("RuleSnapshot 异常: %+v", v.RuleSnapshot)
	}
	if v.Items == nil || len(*v.Items) != 1 || (*v.Items)[0].Name != "烤鱼" || (*v.Items)[0].SubtotalFen != 10000 || (*v.Items)[0].Qty != 2 {
		t.Errorf("Items 异常: %+v", v.Items)
	}
	// items 为 nil 时不输出 items；非法规则快照为 nil。
	b2 := b
	b2.RuleSnapshotJSON = []byte("bad")
	v2 := BookingDTO(b2, nil)
	if v2.Items != nil {
		t.Errorf("nil items 不应输出")
	}
	if v2.RuleSnapshot != nil {
		t.Errorf("非法规则快照应为 nil")
	}
	// 无 slots / 时间为零。
	b3 := BookingRow{ID: "b3", Status: BookingStatusPaid}
	v3 := BookingDTO(b3, []BookingItemRow{})
	if v3.SlotId != nil || v3.CreatedAt != nil || v3.Items == nil || len(*v3.Items) != 0 {
		t.Errorf("空值处理异常: %+v", v3)
	}
	// 可被 JSON 序列化。
	if _, err := json.Marshal(v); err != nil {
		t.Errorf("BookingDTO 应可 JSON 序列化: %v", err)
	}
}

func TestRefundDTO(t *testing.T) {
	now := time.Date(2026, 3, 1, 2, 0, 0, 0, time.UTC)
	ext := "wx_rf_1"
	reason := "顾客取消"
	r := RefundRow{ID: "r1", PaymentID: "p1", BookingID: "b1", AmountFen: 2000, Reason: &reason, Status: RefundStatusSuccess,
		ExternalRef: &ext, CompletedAt: &now, CreatedAt: now, UpdatedAt: now}
	v := RefundDTO(r)
	if v.Id != "r1" || v.AmountFen != 2000 || v.Status != httpapi.RefundStatusSucceeded {
		t.Fatalf("success 应映射为 succeeded: %+v", v)
	}
	if v.Reason == nil || *v.Reason != reason || v.ProviderRefundId == nil || *v.ProviderRefundId != ext {
		t.Errorf("透传字段异常: %+v", v)
	}
	if v.RefundedAt == nil || !v.RefundedAt.Equal(now) {
		t.Errorf("RefundedAt 异常: %v", v.RefundedAt)
	}
	// 其他状态原样映射。
	for _, st := range []string{RefundStatusPending, RefundStatusFailed, RefundStatusCancelled} {
		if got := RefundDTO(RefundRow{Status: st}); got.Status != httpapi.RefundStatus(st) {
			t.Errorf("状态 %s 应原样映射，得到 %s", st, got.Status)
		}
	}
}

func TestDTOHelpers(t *testing.T) {
	if timePtr(time.Time{}) != nil {
		t.Errorf("零时间应返回 nil")
	}
	tm := time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("X", 3600))
	v := timePtr(tm)
	if v == nil || v.Location() != time.UTC || !v.Equal(tm) {
		t.Errorf("timePtr 应转 UTC: %v", v)
	}
	if blankToNil(nil) != nil {
		t.Errorf("blankToNil(nil) 应为 nil")
	}
	blank := "  "
	if blankToNil(&blank) != nil {
		t.Errorf("blankToNil 空白应为 nil")
	}
	s := " x "
	if got := blankToNil(&s); got == nil || *got != "x" {
		t.Errorf("blankToNil trim 异常: %v", got)
	}
	if derefStr(nil) != "" || derefStr(&s) != " x " {
		t.Errorf("derefStr 异常")
	}
	if *intPtr(5) != 5 || !*boolPtr(true) || *strPtr("a") != "a" {
		t.Errorf("基础指针辅助异常")
	}
}
