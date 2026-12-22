package integration

// T09（营业场次、菜单、库存与时段）集成测试。
//
// 运行方式（真实 MySQL + 全量迁移）：
//
//	TEST_DATABASE_URL='user:pass@tcp(127.0.0.1:3306)/deliciousfood_test?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true' \
//	  go test -count=1 -run 'TestT09' ./tests/integration/ -v
//
// 说明：
//   - T09 只拥有 dish / business_session / session_menu_item / time_slot 四张表；
//     booking / booking_item / payment / refund / outbox_task / event_log 属于 T10/T11 迁移，
//     本测试以最小 stub 表（列与 internal/trade/repo.go 的投影一致）验证 T09 的读写与降级行为；
//   - 每个测试通过 resetSchema 建立干净基线并显式 cleanup 删除 stub 表，避免污染其他集成测试。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/app"
	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/clock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/pilot"
	"github.com/imalvingao/DeliciousFood/services/api/internal/trade"
)

// t09Fixed 是 T09 测试的固定时间：2026-02-01 08:00 UTC =
// Asia/Shanghai 16:00，按 cutoff=6h 计算营业日为 2026-02-01。
var t09Fixed = time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)

// t09ID 生成 T09 集成测试专用确定性 ID（CHAR(26)）。
func t09ID(n int) string { return fmt.Sprintf("01ITT09TRADE%014d", n) }

// ---- 响应结构（仅声明断言所需字段） ----

type t09ErrorBody struct {
	Error struct {
		Code    string         `json:"code"`
		Message string         `json:"message"`
		Details map[string]any `json:"details"`
	} `json:"error"`
}

type t09Dish struct {
	ID          string  `json:"id"`
	MerchantID  string  `json:"merchant_id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	ImageURL    *string `json:"image_url"`
	PriceFen    int     `json:"price_fen"`
	Status      string  `json:"status"`
}

type t09MenuItem struct {
	ID           string  `json:"id"`
	SessionID    string  `json:"session_id"`
	DishID       string  `json:"dish_id"`
	Name         string  `json:"name"`
	PriceFen     int     `json:"price_fen"`
	TotalQty     int     `json:"total_qty"`
	SoldQty      int     `json:"sold_qty"`
	RemainingQty *int    `json:"remaining_qty"`
	IsSoldOut    *bool   `json:"is_sold_out"`
	Status       *string `json:"status"`
}

type t09TimeSlot struct {
	ID          string `json:"id"`
	SessionID   string `json:"session_id"`
	StartAt     string `json:"start_at"`
	EndAt       string `json:"end_at"`
	Capacity    int    `json:"capacity"`
	BookedCount *int   `json:"booked_count"`
	Status      string `json:"status"`
}

type t09RuleSnapshot struct {
	DepositRatioBp    int    `json:"deposit_ratio_bp"`
	CancelCutoffHours int    `json:"cancel_cutoff_hours"`
	RefundPolicyText  string `json:"refund_policy_text"`
	MissedPolicyText  string `json:"missed_policy_text"`
	RuleVersion       string `json:"rule_version"`
}

type t09Session struct {
	ID           string           `json:"id"`
	MerchantID   string           `json:"merchant_id"`
	CityID       *string          `json:"city_id"`
	Day          string           `json:"day"`
	Title        *string          `json:"title"`
	StartAt      string           `json:"start_at"`
	EndAt        string           `json:"end_at"`
	Address      *string          `json:"address"`
	Lat          *float64         `json:"lat"`
	Lng          *float64         `json:"lng"`
	Status       string           `json:"status"`
	Note         *string          `json:"note"`
	RuleSnapshot *t09RuleSnapshot `json:"rule_snapshot"`
	PublishedAt  *string          `json:"published_at"`
	Items        []t09MenuItem    `json:"items"`
	Slots        []t09TimeSlot    `json:"slots"`
}

type t09SessionDetail struct {
	Session       t09Session `json:"session"`
	OrdersSummary struct {
		PaidCount     *int `json:"paid_count"`
		RedeemedCount *int `json:"redeemed_count"`
		RevenueFen    *int `json:"revenue_fen"`
	} `json:"orders_summary"`
}

type t09Page[T any] struct {
	Items    []T `json:"items"`
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
	Total    int `json:"total"`
}

type t09Booking struct {
	ID                string  `json:"id"`
	BookingNo         string  `json:"booking_no"`
	MerchantID        string  `json:"merchant_id"`
	UserID            string  `json:"user_id"`
	SessionID         string  `json:"session_id"`
	Status            string  `json:"status"`
	PartySize         int     `json:"party_size"`
	PayableAmountFen  int     `json:"payable_amount_fen"`
	DepositAmountFen  *int    `json:"deposit_amount_fen"`
	ItemsAmountFen    *int    `json:"items_amount_fen"`
	RefundedAmountFen *int    `json:"refunded_amount_fen"`
	CancelledAt       *string `json:"cancelled_at"`
}

type t09Refund struct {
	ID               string  `json:"id"`
	PaymentID        string  `json:"payment_id"`
	BookingID        string  `json:"booking_id"`
	AmountFen        int     `json:"amount_fen"`
	Reason           *string `json:"reason"`
	Status           string  `json:"status"`
	ProviderRefundID *string `json:"provider_refund_id"`
	RefundedAt       *string `json:"refunded_at"`
}

type t09RefundResp struct {
	Booking t09Booking `json:"booking"`
	Refund  t09Refund  `json:"refund"`
}

type t09PrepSummary struct {
	SessionID          string  `json:"session_id"`
	GeneratedAt        *string `json:"generated_at"`
	SessionItemSummary []struct {
		Name     string `json:"name"`
		SoldQty  int    `json:"sold_qty"`
		TotalQty int    `json:"total_qty"`
	} `json:"session_item_summary"`
	SlotSummary []struct {
		SlotID       string `json:"slot_id"`
		BookingCount *int   `json:"booking_count"`
		PartyCount   int    `json:"party_count"`
	} `json:"slot_summary"`
}

type t09Today struct {
	Merchant struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"merchant"`
	Session      json.RawMessage   `json:"session"`
	NextSession  json.RawMessage   `json:"next_session"`
	RuleSnapshot t09RuleSnapshot   `json:"rule_snapshot"`
	Contents     []json.RawMessage `json:"contents"`
	IdeasPreview []json.RawMessage `json:"ideas_preview"`
}

// ---- 断言/解码 helpers ----

func t09ExpectOK(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, label string) {
	t.Helper()
	if w.Code != wantStatus {
		t.Fatalf("%s: status=%d want=%d body=%s", label, w.Code, wantStatus, w.Body.String())
	}
}

func t09Err(t *testing.T, w *httptest.ResponseRecorder) (code, message string, details map[string]any) {
	t.Helper()
	var body t09ErrorBody
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析错误响应失败: %v body=%s", err, w.Body.String())
	}
	return body.Error.Code, body.Error.Message, body.Error.Details
}

func t09ExpectErr(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantCode, label string) (message string, details map[string]any) {
	t.Helper()
	code, msg, det := t09Err(t, w)
	if w.Code != wantStatus || code != wantCode {
		t.Fatalf("%s: status=%d code=%q message=%q want status=%d code=%q body=%s",
			label, w.Code, code, msg, wantStatus, wantCode, w.Body.String())
	}
	return msg, det
}

func t09Decode[T any](t *testing.T, w *httptest.ResponseRecorder, label string) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s: 解析响应失败: %v body=%s", label, err, w.Body.String())
	}
	return out
}

func t09AssertField(t *testing.T, details map[string]any, field, msgContains, label string) {
	t.Helper()
	raw, ok := details["fields"]
	if !ok {
		t.Errorf("%s: 缺少 details.fields: %v", label, details)
		return
	}
	list, ok := raw.([]any)
	if !ok {
		t.Errorf("%s: details.fields 类型异常: %T", label, raw)
		return
	}
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		f, _ := m["field"].(string)
		msg, _ := m["message"].(string)
		if f == field && (msgContains == "" || strings.Contains(msg, msgContains)) {
			return
		}
	}
	t.Errorf("%s: details.fields 未包含 field=%q message~%q: %v", label, field, msgContains, list)
}

func t09Equal[T comparable](t *testing.T, label string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %v, want %v", label, got, want)
	}
}

func t09DerefStr(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func t09DerefInt(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}

func t09DerefBool(p *bool) bool {
	if p == nil {
		return false
	}
	return *p
}

func t09ItemByDish(t *testing.T, items []t09MenuItem, dishID string) t09MenuItem {
	t.Helper()
	for _, it := range items {
		if it.DishID == dishID {
			return it
		}
	}
	t.Fatalf("场次菜单项未找到 dish_id=%s: %+v", dishID, items)
	return t09MenuItem{}
}

func t09ItemByID(t *testing.T, items []t09MenuItem, id string) t09MenuItem {
	t.Helper()
	for _, it := range items {
		if it.ID == id {
			return it
		}
	}
	t.Fatalf("场次菜单项未找到 id=%s: %+v", id, items)
	return t09MenuItem{}
}

func t09SlotByStart(t *testing.T, slots []t09TimeSlot, startAt string) t09TimeSlot {
	t.Helper()
	for _, sl := range slots {
		if sl.StartAt == startAt {
			return sl
		}
	}
	t.Fatalf("场次时段未找到 start_at=%s: %+v", startAt, slots)
	return t09TimeSlot{}
}

// ---- 请求体构造 helpers ----

func t09SessionBody(day, title, startAt, endAt, extra string) string {
	return fmt.Sprintf(`{"day":%q,"title":%q,"start_at":%q,"end_at":%q,"address":"TEST_地址","lat":31.23,"lng":121.47%s}`,
		day, title, startAt, endAt, extra)
}

func t09ItemsJSON(entries ...string) string {
	return `,"items":[` + strings.Join(entries, ",") + `]`
}

func t09ItemEntry(dishID string, priceFen, totalQty int) string {
	return fmt.Sprintf(`{"dish_id":%q,"price_fen":%d,"total_qty":%d}`, dishID, priceFen, totalQty)
}

func t09SlotsJSON(entries ...string) string {
	return `,"slots":[` + strings.Join(entries, ",") + `]`
}

func t09SlotEntry(startAt, endAt string, capacity int) string {
	return fmt.Sprintf(`{"start_at":%q,"end_at":%q,"capacity":%d}`, startAt, endAt, capacity)
}

func t09PlainBody(title, startAt, endAt string) string {
	return fmt.Sprintf(`{"day":"2026-02-01","title":%q,"start_at":%q,"end_at":%q,"address":"TEST_地址"}`, title, startAt, endAt)
}

// ---- HTTP 动作 helpers ----

func t09CreateDishHTTP(t *testing.T, f *t05Fixture, token, name string, priceFen int) t09Dish {
	t.Helper()
	body := fmt.Sprintf(`{"name":%q,"description":"TEST_描述","price_fen":%d,"status":"active"}`, name, priceFen)
	w := f.do(t, "POST", "/v1/merchant/dishes", token, body, nil)
	t09ExpectOK(t, w, http.StatusCreated, "创建菜品 "+name)
	return t09Decode[t09Dish](t, w, "创建菜品 "+name)
}

func t09CreateDraft(t *testing.T, f *t05Fixture, token, body string) t09Session {
	t.Helper()
	w := f.do(t, "POST", "/v1/merchant/sessions", token, body, nil)
	t09ExpectOK(t, w, http.StatusCreated, "创建草稿场次")
	return t09Decode[t09Session](t, w, "创建草稿场次")
}

func t09PublishOK(t *testing.T, f *t05Fixture, token, sid string) t09Session {
	t.Helper()
	w := f.do(t, "POST", "/v1/merchant/sessions/"+sid+"/publish", token, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "发布场次 "+sid)
	return t09Decode[t09Session](t, w, "发布场次 "+sid)
}

// t09StandardPublished 创建一个含 1 个菜品（capacity=itemCap）与 1 个时段（capacity=slotCap）并发布的场次。
func t09StandardPublished(t *testing.T, f *t05Fixture, dishID string, priceFen, itemCap, slotCap int) t09Session {
	t.Helper()
	body := t09SessionBody("2026-02-01", "TEST_标准场次", "2026-02-01T11:00:00Z", "2026-02-01T15:00:00Z",
		t09ItemsJSON(t09ItemEntry(dishID, priceFen, itemCap))+
			t09SlotsJSON(t09SlotEntry("2026-02-01T11:00:00Z", "2026-02-01T12:30:00Z", slotCap)))
	draft := t09CreateDraft(t, f, f.tokens["owner"], body)
	return t09PublishOK(t, f, f.tokens["owner"], draft.ID)
}

// ---- 服务与 DB helpers ----

func t09Service(gdb *gorm.DB) trade.Service {
	return trade.NewService(trade.NewRepo(gdb), gdb, clock.Fixed{T: t09Fixed})
}

func t09OwnerActor(f *t05Fixture) trade.Actor {
	return trade.Actor{ID: f.ownerID, Role: "merchant_owner", RequestID: "TEST_T09_REQ", IP: "127.0.0.1"}
}

func t09CustActor(f *t05Fixture) trade.Actor {
	return trade.Actor{ID: f.custID, Role: "customer", RequestID: "TEST_T09_REQ", IP: "127.0.0.1"}
}

func t09QueryStr(t *testing.T, gdb *gorm.DB, query string, args ...any) string {
	t.Helper()
	var rows []struct {
		V string `gorm:"column:v"`
	}
	if err := gdb.Raw(query, args...).Scan(&rows).Error; err != nil {
		t.Fatalf("查询失败 (%s): %v", query, err)
	}
	if len(rows) == 0 {
		t.Fatalf("查询无结果 (%s) args=%v", query, args)
	}
	return rows[0].V
}

func t09QueryNullStr(t *testing.T, gdb *gorm.DB, query string, args ...any) *string {
	t.Helper()
	var rows []struct {
		V *string `gorm:"column:v"`
	}
	if err := gdb.Raw(query, args...).Scan(&rows).Error; err != nil {
		t.Fatalf("查询失败 (%s): %v", query, err)
	}
	if len(rows) == 0 {
		t.Fatalf("查询无结果 (%s) args=%v", query, args)
	}
	return rows[0].V
}

func t09QueryInt(t *testing.T, gdb *gorm.DB, query string, args ...any) int {
	t.Helper()
	var rows []struct {
		V int `gorm:"column:v"`
	}
	if err := gdb.Raw(query, args...).Scan(&rows).Error; err != nil {
		t.Fatalf("查询失败 (%s): %v", query, err)
	}
	if len(rows) == 0 {
		t.Fatalf("查询无结果 (%s) args=%v", query, args)
	}
	return rows[0].V
}

// ---- 夹具（stub 表与种子数据） ----

type t09BookingSeed struct {
	ID                      string
	BookingNo               string
	MerchantID              string
	CityID                  string
	UserID                  string
	SessionID               string
	SlotID                  *string
	Status                  string
	DepositFen              int
	TotalAmountFen          int
	PartySize               int
	LocationSnapshotJSON    *string
	PendingChangeNoticeJSON *string
	PaidAt                  *time.Time
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

func t09BookingBase(f *t05Fixture, id, sessionID, status string) t09BookingSeed {
	return t09BookingSeed{
		ID:             id,
		BookingNo:      "TESTBK" + id[len(id)-8:],
		MerchantID:     f.merchantID,
		CityID:         f.cityID,
		UserID:         f.custID,
		SessionID:      sessionID,
		Status:         status,
		DepositFen:     2000,
		TotalAmountFen: 10000,
		PartySize:      2,
		CreatedAt:      t09Fixed.Add(-2 * time.Hour),
		UpdatedAt:      t09Fixed.Add(-time.Hour),
	}
}

func t09InsertBooking(t *testing.T, gdb *gorm.DB, b t09BookingSeed) {
	t.Helper()
	var slotID, loc, notice, paidAt any
	if b.SlotID != nil {
		slotID = *b.SlotID
	}
	if b.LocationSnapshotJSON != nil {
		loc = *b.LocationSnapshotJSON
	}
	if b.PendingChangeNoticeJSON != nil {
		notice = *b.PendingChangeNoticeJSON
	}
	if b.PaidAt != nil {
		paidAt = *b.PaidAt
	}
	created := b.CreatedAt
	if created.IsZero() {
		created = t09Fixed.Add(-2 * time.Hour)
	}
	updated := b.UpdatedAt
	if updated.IsZero() {
		updated = t09Fixed.Add(-time.Hour)
	}
	mustExec(t, gdb,
		`INSERT INTO booking (id, booking_no, merchant_id, city_id, user_id, session_id, slot_id, status, deposit_fen, total_amount_fen, `+
			`rule_snapshot_json, location_snapshot_json, pending_change_notice_json, session_start_at_snapshot, party_size, contact_name, `+
			`contact_phone_masked, remark, expires_at, paid_at, confirmed_at, cancelled_at, refunded_at, redeemed_at, created_at, updated_at) `+
			`VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.ID, b.BookingNo, b.MerchantID, b.CityID, b.UserID, b.SessionID, slotID, b.Status, b.DepositFen, b.TotalAmountFen,
		nil, loc, notice, nil, b.PartySize, "TEST_联系人", "13800000000", nil, nil, paidAt, nil, nil, nil, nil, created, updated)
}

func t09InsertPayment(t *testing.T, gdb *gorm.DB, id, bookingID, merchantID string, amountFen int) {
	t.Helper()
	mustExec(t, gdb,
		`INSERT INTO payment (id, booking_id, merchant_id, provider, amount_fen, status, paid_at, created_at) VALUES (?, ?, ?, ?, ?, 'paid', ?, ?)`,
		id, bookingID, merchantID, "wechat", amountFen, t09Fixed.Add(-time.Hour), t09Fixed.Add(-time.Hour))
}

func t09InsertBookingItem(t *testing.T, gdb *gorm.DB, id, bookingID, itemID, dishID, dishName string, qty, unitPriceFen int) {
	t.Helper()
	mustExec(t, gdb,
		`INSERT INTO booking_item (id, booking_id, session_menu_item_id, dish_id, dish_name_snapshot, qty, unit_price_fen, amount_fen) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, bookingID, itemID, dishID, dishName, qty, unitPriceFen, qty*unitPriceFen)
}

func t09BuildRouter(t *testing.T, gdb *gorm.DB) http.Handler {
	t.Helper()
	resolver := featureflag.NewResolver(gdb, nil)
	return httpapi.NewRouter(httpapi.Deps{
		DB:           gdb,
		Server:       app.NewServer(app.ServerDeps{DB: gdb, Clock: clock.Fixed{T: t09Fixed}}),
		Auth:         app.NewSessionResolver(gdb),
		Authorizer:   authz.NewDBAuthorizer(gdb),
		FeatureFlags: resolver,
		Pilot:        pilot.NewChecker(gdb, resolver),
		Audit:        gdb,
	})
}

func t09DropStubs(gdb *gorm.DB) {
	_ = gdb.Exec("SET FOREIGN_KEY_CHECKS = 0").Error
	for _, tbl := range []string{
		"redemption", "refund", "reconcile_case", "idempotency_record", "outbox_task",
		"event_log", "payment", "booking_item", "booking",
	} {
		_ = gdb.Exec("DROP TABLE IF EXISTS " + tbl).Error
	}
	_ = gdb.Exec("SET FOREIGN_KEY_CHECKS = 1").Error
}

// t09CreateStubs 建立 T10/T11 归属表的最小 stub（无外键，列与 internal/trade/repo.go 的 SQL 投影一致）。
func t09CreateStubs(t *testing.T, gdb *gorm.DB) {
	t.Helper()
	t09DropStubs(gdb)
	stmts := []string{
		"CREATE TABLE `booking` (" +
			"`id` CHAR(26) NOT NULL, `booking_no` VARCHAR(64) NOT NULL, `merchant_id` CHAR(26) NOT NULL, " +
			"`city_id` CHAR(26) NOT NULL, `user_id` CHAR(26) NOT NULL, `session_id` CHAR(26) NOT NULL, " +
			"`slot_id` CHAR(26) NULL, `status` VARCHAR(32) NOT NULL, `deposit_fen` INT NOT NULL DEFAULT 0, " +
			"`total_amount_fen` INT NOT NULL DEFAULT 0, `rule_snapshot_json` JSON NULL, `location_snapshot_json` JSON NULL, " +
			"`pending_change_notice_json` JSON NULL, `session_start_at_snapshot` DATETIME(3) NULL, " +
			"`party_size` INT NOT NULL DEFAULT 1, `contact_name` VARCHAR(64) NULL, `contact_phone_masked` VARCHAR(32) NULL, " +
			"`remark` VARCHAR(255) NULL, `expires_at` DATETIME(3) NULL, `paid_at` DATETIME(3) NULL, " +
			"`confirmed_at` DATETIME(3) NULL, `cancelled_at` DATETIME(3) NULL, `refunded_at` DATETIME(3) NULL, " +
			"`refund_from_status` VARCHAR(32) NULL, `inventory_released_at` DATETIME(3) NULL, " +
			"`redeemed_at` DATETIME(3) NULL, `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3), " +
			"`updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3), PRIMARY KEY (`id`)" +
			") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci",
		"CREATE TABLE `booking_item` (" +
			"`id` CHAR(26) NOT NULL, `booking_id` CHAR(26) NOT NULL, `session_menu_item_id` CHAR(26) NOT NULL, " +
			"`dish_id` CHAR(26) NOT NULL, `dish_name_snapshot` VARCHAR(128) NOT NULL, `qty` INT NOT NULL, " +
			"`unit_price_fen` INT NOT NULL, `amount_fen` INT NOT NULL, PRIMARY KEY (`id`)" +
			") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci",
		"CREATE TABLE `payment` (" +
			"`id` CHAR(26) NOT NULL, `booking_id` CHAR(26) NOT NULL, `merchant_id` CHAR(26) NOT NULL, " +
			"`provider` VARCHAR(32) NOT NULL, `amount_fen` INT NOT NULL, `status` VARCHAR(32) NOT NULL, " +
			"`paid_at` DATETIME(3) NULL, `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3), PRIMARY KEY (`id`)" +
			") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci",
		"CREATE TABLE `refund` (" +
			"`id` CHAR(26) NOT NULL, `payment_id` CHAR(26) NOT NULL, `booking_id` CHAR(26) NOT NULL, " +
			"`merchant_id` CHAR(26) NOT NULL, `provider` VARCHAR(32) NOT NULL, `external_ref` VARCHAR(128) NULL, " +
			"`refund_no` VARCHAR(64) NOT NULL, `amount_fen` INT NOT NULL, `reason` VARCHAR(255) NULL, " +
			"`status` VARCHAR(32) NOT NULL, `requested_by` VARCHAR(64) NOT NULL, `approved_by` VARCHAR(64) NULL, " +
			"`idempotency_key` VARCHAR(255) NOT NULL, `requested_at` DATETIME(3) NULL, `completed_at` DATETIME(3) NULL, " +
			"`created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3), " +
			"`updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3), PRIMARY KEY (`id`), " +
			"UNIQUE KEY `uk_refund_booking_key` (`booking_id`, `idempotency_key`)" +
			") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci",
		"CREATE TABLE `outbox_task` (" +
			"`id` CHAR(26) NOT NULL, `task_type` VARCHAR(64) NOT NULL, `aggregate_type` VARCHAR(64) NOT NULL, " +
			"`aggregate_id` CHAR(26) NOT NULL, `payload_json` JSON NULL, `idempotency_key` VARCHAR(255) NOT NULL, " +
			"`status` VARCHAR(32) NOT NULL, `attempts` INT NOT NULL DEFAULT 0, `max_attempts` INT NOT NULL DEFAULT 5, " +
			"`next_run_at` DATETIME(3) NULL, `created_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3), " +
			"`updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3), PRIMARY KEY (`id`), " +
			"UNIQUE KEY `uk_outbox_idempotency_key` (`idempotency_key`)" +
			") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci",
		"CREATE TABLE `event_log` (" +
			"`id` CHAR(26) NOT NULL, `platform_id` VARCHAR(26) NULL, `city_id` VARCHAR(26) NULL, " +
			"`merchant_id` VARCHAR(26) NULL, `session_id` CHAR(26) NULL, `user_ref` VARCHAR(64) NULL, " +
			"`source` VARCHAR(32) NOT NULL, `event_type` VARCHAR(64) NOT NULL, `properties_json` JSON NULL, " +
			"`occurred_at` DATETIME(3) NOT NULL, `dedup_key` VARCHAR(255) NULL, PRIMARY KEY (`id`), " +
			"UNIQUE KEY `uk_event_dedup_key` (`dedup_key`)" +
			") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci",
	}
	for _, s := range stmts {
		mustExec(t, gdb, s)
	}
}

// t09Setup 重置 schema、建立 stub 表并加载 T05 夹具（用户/角色/商户/城市）。
func t09Setup(t *testing.T) (*t05Fixture, *gorm.DB) {
	t.Helper()
	resetSchema(t)
	gdb := openDB(t)
	t09CreateStubs(t, gdb)
	t.Cleanup(func() { t09DropStubs(gdb) })
	f := t05Seed(t, gdb, t09Fixed)
	f.router = t09BuildRouter(t, gdb)
	return f, gdb
}

// ---- 1. 菜品库 CRUD 与权限 ----

func TestT09DishCRUD(t *testing.T) {
	f, _ := t09Setup(t)
	owner := f.tokens["owner"]

	w := f.do(t, "POST", "/v1/merchant/dishes", owner,
		`{"name":"TEST_招牌菜","description":"TEST_描述","price_fen":3800,"status":"active"}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "owner 创建菜品")
	d := t09Decode[t09Dish](t, w, "owner 创建菜品")
	t09Equal(t, "菜品 ID 长度", len(d.ID), 26)
	t09Equal(t, "菜品 merchant_id", d.MerchantID, f.merchantID)
	t09Equal(t, "菜品名称", d.Name, "TEST_招牌菜")
	t09Equal(t, "菜品价格", d.PriceFen, 3800)
	t09Equal(t, "菜品状态", d.Status, "active")
	t09Equal(t, "菜品描述", t09DerefStr(d.Description), "TEST_描述")
	t09Equal(t, "dish.create 审计", f.countAudit(t, "dish.create", f.ownerID), int64(1))

	// 分页查询
	w = f.do(t, "GET", "/v1/merchant/dishes?page=1&page_size=10", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "菜品列表")
	page := t09Decode[t09Page[t09Dish]](t, w, "菜品列表")
	t09Equal(t, "菜品总数", page.Total, 1)
	t09Equal(t, "菜品列表长度", len(page.Items), 1)
	t09Equal(t, "菜品列表首项", page.Items[0].ID, d.ID)

	// 更新
	w = f.do(t, "PATCH", "/v1/merchant/dishes/"+d.ID, owner,
		`{"name":"TEST_招牌菜改","price_fen":4200}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "更新菜品")
	upd := t09Decode[t09Dish](t, w, "更新菜品")
	t09Equal(t, "更新后名称", upd.Name, "TEST_招牌菜改")
	t09Equal(t, "更新后价格", upd.PriceFen, 4200)
	t09Equal(t, "未传 status 保持 active", upd.Status, "active")
	t09Equal(t, "dish.update 审计", f.countAudit(t, "dish.update", f.ownerID), int64(1))

	// 校验失败
	w = f.do(t, "POST", "/v1/merchant/dishes", owner, `{"name":"","price_fen":-1,"status":"bad"}`, nil)
	_, det := t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "菜品校验失败")
	t09AssertField(t, det, "name", "必填", "菜品校验 name")
	t09AssertField(t, det, "price_fen", "不能小于 0", "菜品校验 price_fen")
	t09AssertField(t, det, "status", "active / inactive", "菜品校验 status")

	// staff 无 session.edit 权限：写 403、读 200
	staff := f.tokens["staff"]
	w = f.do(t, "POST", "/v1/merchant/dishes", staff, `{"name":"TEST_员工菜","price_fen":100}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "staff 创建菜品")
	w = f.do(t, "PATCH", "/v1/merchant/dishes/"+d.ID, staff, `{"name":"TEST_X","price_fen":100}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "staff 更新菜品")
	w = f.do(t, "GET", "/v1/merchant/dishes", staff, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "staff 查询菜品")

	// 顾客 / 无令牌 / 不存在资源
	w = f.do(t, "GET", "/v1/merchant/dishes", f.tokens["customer"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "customer 访问商户菜品")
	w = f.do(t, "GET", "/v1/merchant/dishes", "", "", nil)
	t09ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "无令牌访问商户菜品")
	w = f.do(t, "PATCH", "/v1/merchant/dishes/"+t09ID(999), owner, `{"name":"TEST_x","price_fen":1}`, nil)
	msg, _ := t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "更新不存在菜品")
	t09Equal(t, "不存在菜品提示", msg, "菜品不存在")
}

// ---- 2. 草稿场次 CRUD 与校验 ----

func TestT09SessionDraftCRUD(t *testing.T) {
	f, _ := t09Setup(t)
	owner := f.tokens["owner"]
	d1 := t09CreateDishHTTP(t, f, owner, "TEST_菜A", 3800)
	d2 := t09CreateDishHTTP(t, f, owner, "TEST_菜B", 2800)
	d3 := t09CreateDishHTTP(t, f, owner, "TEST_菜C", 1500)

	// 缺 day
	w := f.do(t, "POST", "/v1/merchant/sessions", owner,
		`{"start_at":"2026-02-01T11:00:00Z","end_at":"2026-02-01T15:00:00Z"}`, nil)
	_, det := t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "缺 day 创建场次")
	t09AssertField(t, det, "day", "必填", "缺 day")

	// start_at >= end_at
	w = f.do(t, "POST", "/v1/merchant/sessions", owner,
		t09PlainBody("TEST_时间非法", "2026-02-01T15:00:00Z", "2026-02-01T11:00:00Z"), nil)
	_, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "start>=end 创建场次")
	t09AssertField(t, det, "end_at", "结束时间必须晚于开始时间", "start>=end")

	// 菜品不存在或不属于当前商户
	badBody := t09SessionBody("2026-02-01", "TEST_坏菜品", "2026-02-01T11:00:00Z", "2026-02-01T15:00:00Z",
		t09ItemsJSON(t09ItemEntry(t09ID(777), 3800, 5)))
	w = f.do(t, "POST", "/v1/merchant/sessions", owner, badBody, nil)
	_, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "菜品不存在创建场次")
	t09AssertField(t, det, "items[0].dish_id", "菜品不存在", "菜品不存在")

	// 创建草稿（含 2 个菜品与 2 个时段）
	body := t09SessionBody("2026-02-01", "TEST_周末场", "2026-02-01T11:00:00Z", "2026-02-01T15:00:00Z",
		t09ItemsJSON(t09ItemEntry(d1.ID, 3800, 10), t09ItemEntry(d2.ID, 2800, 5))+
			t09SlotsJSON(
				t09SlotEntry("2026-02-01T11:00:00Z", "2026-02-01T12:30:00Z", 4),
				t09SlotEntry("2026-02-01T13:00:00Z", "2026-02-01T14:30:00Z", 6)))
	sess := t09CreateDraft(t, f, owner, body)
	sid := sess.ID
	t09Equal(t, "场次 ID 长度", len(sid), 26)
	t09Equal(t, "初始状态", sess.Status, "draft")
	t09Equal(t, "day", sess.Day, "2026-02-01")
	t09Equal(t, "merchant_id", sess.MerchantID, f.merchantID)
	t09Equal(t, "city_id", t09DerefStr(sess.CityID), f.cityID)
	t09Equal(t, "title", t09DerefStr(sess.Title), "TEST_周末场")
	t09Equal(t, "start_at", sess.StartAt, "2026-02-01T11:00:00Z")
	t09Equal(t, "end_at", sess.EndAt, "2026-02-01T15:00:00Z")
	t09Equal(t, "address", t09DerefStr(sess.Address), "TEST_地址")
	if sess.Lat == nil || sess.Lng == nil {
		t.Fatalf("经纬度缺失: lat=%v lng=%v", sess.Lat, sess.Lng)
	}
	t09Equal(t, "lat", *sess.Lat, 31.23)
	t09Equal(t, "lng", *sess.Lng, 121.47)
	if sess.RuleSnapshot == nil {
		t.Fatalf("规则快照缺失")
	}
	t09Equal(t, "rule deposit_ratio_bp", sess.RuleSnapshot.DepositRatioBp, 2000)
	t09Equal(t, "rule cancel_cutoff_hours", sess.RuleSnapshot.CancelCutoffHours, 0)
	t09Equal(t, "rule_version", sess.RuleSnapshot.RuleVersion, "v1")
	if sess.RuleSnapshot.RefundPolicyText == "" || sess.RuleSnapshot.MissedPolicyText == "" {
		t.Errorf("规则快照退款/爽约文案为空: %+v", sess.RuleSnapshot)
	}
	t09Equal(t, "菜单项数量", len(sess.Items), 2)
	it1 := t09ItemByDish(t, sess.Items, d1.ID)
	it2 := t09ItemByDish(t, sess.Items, d2.ID)
	t09Equal(t, "d1 名称快照", it1.Name, "TEST_菜A")
	t09Equal(t, "d1 售价", it1.PriceFen, 3800)
	t09Equal(t, "d1 总库存", it1.TotalQty, 10)
	t09Equal(t, "d1 已售", it1.SoldQty, 0)
	t09Equal(t, "d1 剩余", t09DerefInt(it1.RemainingQty), 10)
	t09Equal(t, "d1 售罄", t09DerefBool(it1.IsSoldOut), false)
	t09Equal(t, "d1 状态", t09DerefStr(it1.Status), "active")
	t09Equal(t, "d2 总库存", it2.TotalQty, 5)
	t09Equal(t, "时段数量", len(sess.Slots), 2)
	t09Equal(t, "时段1 容量", sess.Slots[0].Capacity, 4)
	t09Equal(t, "时段1 已订", t09DerefInt(sess.Slots[0].BookedCount), 0)
	t09Equal(t, "时段1 状态", sess.Slots[0].Status, "active")
	t09Equal(t, "时段2 容量", sess.Slots[1].Capacity, 6)
	t09Equal(t, "session.create 审计", f.countAudit(t, "session.create", f.ownerID), int64(1))

	// 详情（含 orders_summary）
	w = f.do(t, "GET", "/v1/merchant/sessions/"+sid, owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "场次详情")
	detail := t09Decode[t09SessionDetail](t, w, "场次详情")
	t09Equal(t, "详情 session.id", detail.Session.ID, sid)
	t09Equal(t, "详情菜单项数量", len(detail.Session.Items), 2)
	t09Equal(t, "详情时段数量", len(detail.Session.Slots), 2)
	if detail.OrdersSummary.PaidCount == nil || detail.OrdersSummary.RedeemedCount == nil || detail.OrdersSummary.RevenueFen == nil {
		t.Fatalf("orders_summary 缺失: %+v", detail.OrdersSummary)
	}
	t09Equal(t, "orders paid_count", *detail.OrdersSummary.PaidCount, 0)
	t09Equal(t, "orders redeemed_count", *detail.OrdersSummary.RedeemedCount, 0)
	t09Equal(t, "orders revenue_fen", *detail.OrdersSummary.RevenueFen, 0)

	// 列表过滤
	w = f.do(t, "GET", "/v1/merchant/sessions?status=draft&page=1&page_size=10", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "草稿列表")
	lp := t09Decode[t09Page[t09Session]](t, w, "草稿列表")
	t09Equal(t, "草稿列表 total", lp.Total, 1)
	t09Equal(t, "草稿列表首项", lp.Items[0].ID, sid)
	w = f.do(t, "GET", "/v1/merchant/sessions?status=published", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "已发布列表")
	lp = t09Decode[t09Page[t09Session]](t, w, "已发布列表")
	t09Equal(t, "已发布列表 total", lp.Total, 0)
	w = f.do(t, "GET", "/v1/merchant/sessions?status=bogus", owner, "", nil)
	_, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法状态过滤")
	t09AssertField(t, det, "status", "draft / published", "非法状态过滤")

	// 草稿 PATCH 校验（start>=end）
	badPatch := t09SessionBody("2026-02-01", "TEST_非法", "2026-02-01T15:00:00Z", "2026-02-01T11:00:00Z",
		t09ItemsJSON(t09ItemEntry(d1.ID, 3800, 10)))
	w = f.do(t, "PATCH", "/v1/merchant/sessions/"+sid, owner, badPatch, nil)
	_, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "PATCH 草稿时间非法")
	t09AssertField(t, det, "end_at", "结束时间必须晚于开始时间", "PATCH 草稿时间非法")

	// 草稿 PATCH（替换菜单项与时段）
	patchBody := t09SessionBody("2026-02-01", "TEST_场次改", "2026-02-01T11:30:00Z", "2026-02-01T14:30:00Z",
		t09ItemsJSON(t09ItemEntry(d1.ID, 3900, 8), t09ItemEntry(d3.ID, 1500, 3))+
			t09SlotsJSON(
				t09SlotEntry("2026-02-01T11:00:00Z", "2026-02-01T12:30:00Z", 5),
				t09SlotEntry("2026-02-01T13:00:00Z", "2026-02-01T14:30:00Z", 7)))
	w = f.do(t, "PATCH", "/v1/merchant/sessions/"+sid, owner, patchBody, nil)
	t09ExpectOK(t, w, http.StatusOK, "更新草稿场次")
	upd := t09Decode[t09Session](t, w, "更新草稿场次")
	t09Equal(t, "更新后 title", t09DerefStr(upd.Title), "TEST_场次改")
	t09Equal(t, "更新后 start_at", upd.StartAt, "2026-02-01T11:30:00Z")
	t09Equal(t, "更新后菜单项数量", len(upd.Items), 2)
	newIt1 := t09ItemByDish(t, upd.Items, d1.ID)
	newIt3 := t09ItemByDish(t, upd.Items, d3.ID)
	t09Equal(t, "d1 保留原 ID", newIt1.ID, it1.ID)
	t09Equal(t, "d1 更新后售价", newIt1.PriceFen, 3900)
	t09Equal(t, "d1 更新后总库存", newIt1.TotalQty, 8)
	t09Equal(t, "d3 名称快照", newIt3.Name, "TEST_菜C")
	t09Equal(t, "d3 总库存", newIt3.TotalQty, 3)
	t09Equal(t, "更新后时段数量", len(upd.Slots), 2)
	t09Equal(t, "时段1 保留原 ID", upd.Slots[0].ID, sess.Slots[0].ID)
	t09Equal(t, "时段1 更新后容量", upd.Slots[0].Capacity, 5)
	t09Equal(t, "时段2 更新后容量", upd.Slots[1].Capacity, 7)
	t09Equal(t, "session.update 审计", f.countAudit(t, "session.update", f.ownerID), int64(1))

	// 发布后不可再编辑
	t09PublishOK(t, f, owner, sid)
	w = f.do(t, "PATCH", "/v1/merchant/sessions/"+sid, owner, patchBody, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "编辑已发布场次")

	// 不存在的场次
	w = f.do(t, "PATCH", "/v1/merchant/sessions/"+t09ID(999), owner, patchBody, nil)
	msg, _ := t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "编辑不存在场次")
	t09Equal(t, "不存在场次提示", msg, "场次不存在")
}

// ---- 3. 发布校验与幂等 ----

func TestT09SessionPublishValidation(t *testing.T) {
	f, gdb := t09Setup(t)
	owner := f.tokens["owner"]
	d1 := t09CreateDishHTTP(t, f, owner, "TEST_菜A", 3800)
	d2 := t09CreateDishHTTP(t, f, owner, "TEST_菜B", 2800)

	// 3.1 空场次：无菜品、无时段
	empty := t09CreateDraft(t, f, owner, t09PlainBody("TEST_空场次", "2026-02-01T11:00:00Z", "2026-02-01T15:00:00Z"))
	w := f.do(t, "POST", "/v1/merchant/sessions/"+empty.ID+"/publish", owner, "", nil)
	msg, det := t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "发布空场次")
	if !strings.Contains(msg, "场次发布校验失败") {
		t.Errorf("发布空场次 message=%q 未包含 场次发布校验失败", msg)
	}
	t09AssertField(t, det, "items", "可售", "发布空场次 items")
	t09AssertField(t, det, "slots", "容量大于 0", "发布空场次 slots")

	// 3.2 菜品库存 0 + 时段容量 0
	zeroBody := t09SessionBody("2026-02-01", "TEST_零库存", "2026-02-01T11:00:00Z", "2026-02-01T15:00:00Z",
		t09ItemsJSON(t09ItemEntry(d1.ID, 3800, 0))+
			t09SlotsJSON(t09SlotEntry("2026-02-01T11:00:00Z", "2026-02-01T12:30:00Z", 0)))
	zero := t09CreateDraft(t, f, owner, zeroBody)
	w = f.do(t, "POST", "/v1/merchant/sessions/"+zero.ID+"/publish", owner, "", nil)
	_, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "发布零库存场次")
	t09AssertField(t, det, "items", "可售", "发布零库存 items")
	t09AssertField(t, det, "slots", "容量大于 0", "发布零库存 slots")

	// 3.3 菜品下架 / 手动售罄后不可发布
	soldBody := t09SessionBody("2026-02-01", "TEST_待发布", "2026-02-01T11:00:00Z", "2026-02-01T15:00:00Z",
		t09ItemsJSON(t09ItemEntry(d1.ID, 3800, 5), t09ItemEntry(d2.ID, 2800, 5))+
			t09SlotsJSON(t09SlotEntry("2026-02-01T11:00:00Z", "2026-02-01T12:30:00Z", 3)))
	sold := t09CreateDraft(t, f, owner, soldBody)
	it1 := t09ItemByDish(t, sold.Items, d1.ID)
	it2 := t09ItemByDish(t, sold.Items, d2.ID)
	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+it1.ID, owner, `{"status":"inactive"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "下架场次菜品 d1")
	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+it2.ID, owner, `{"is_sold_out":true}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "手动售罄 d2")
	w = f.do(t, "POST", "/v1/merchant/sessions/"+sold.ID+"/publish", owner, "", nil)
	_, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "无可售菜品发布")
	t09AssertField(t, det, "items", "可售", "无可售菜品")

	// 3.4 恢复 d2 可售后发布成功
	w = f.do(t, "PATCH", "/v1/merchant/session-menu-items/"+it2.ID, owner, `{"is_sold_out":false}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "取消 d2 售罄")
	pub := t09PublishOK(t, f, owner, sold.ID)
	t09Equal(t, "发布后状态", pub.Status, "published")
	if pub.PublishedAt == nil || *pub.PublishedAt == "" {
		t.Errorf("发布后 published_at 为空")
	}
	t09Equal(t, "发布返回菜单项数量", len(pub.Items), 2)
	t09Equal(t, "发布返回时段数量", len(pub.Slots), 1)
	t09Equal(t, "DB 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM business_session WHERE id = ?", sold.ID), "published")
	t09Equal(t, "DB version", t09QueryInt(t, gdb, "SELECT version AS v FROM business_session WHERE id = ?", sold.ID), 1)
	if t09QueryNullStr(t, gdb, "SELECT CAST(published_at AS CHAR) AS v FROM business_session WHERE id = ?", sold.ID) == nil {
		t.Errorf("DB published_at 仍为 NULL")
	}
	// 审计与事件日志
	if row := f.findAudit(t, "action = ? AND target_id = ?", "session.publish", sold.ID); row.AfterJSON == nil {
		t.Errorf("session.publish 审计 after_json 为空")
	}
	t09Equal(t, "session.publish 审计数", f.countAudit(t, "session.publish", f.ownerID), int64(1))
	t09Equal(t, "session_published 事件数",
		t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'session_published' AND dedup_key = ?",
			"session_published:"+sold.ID+":1"), 1)
	evProps := t09QueryStr(t, gdb, "SELECT CAST(properties_json AS CHAR) AS v FROM event_log WHERE event_type = 'session_published' AND dedup_key = ?",
		"session_published:"+sold.ID+":1")
	if !strings.Contains(evProps, sold.ID) || !strings.Contains(evProps, f.merchantID) {
		t.Errorf("session_published properties 缺字段: %s", evProps)
	}

	// 3.5 重复发布 → 409 INVALID_STATE_TRANSITION，且不新增事件/审计
	w = f.do(t, "POST", "/v1/merchant/sessions/"+sold.ID+"/publish", owner, "", nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "重复发布")
	t09Equal(t, "重复发布后事件数",
		t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'session_published'"), 1)
	t09Equal(t, "重复发布后审计数", f.countAudit(t, "session.publish", f.ownerID), int64(1))
	t09Equal(t, "重复发布后 version", t09QueryInt(t, gdb, "SELECT version AS v FROM business_session WHERE id = ?", sold.ID), 1)

	// 3.6 发布不存在的场次
	w = f.do(t, "POST", "/v1/merchant/sessions/"+t09ID(999)+"/publish", owner, "", nil)
	msg, _ = t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "发布不存在场次")
	t09Equal(t, "发布不存在场次提示", msg, "场次不存在")
}

// ---- 4. 复制上一场次 ----

func TestT09SessionCopy(t *testing.T) {
	f, gdb := t09Setup(t)
	owner := f.tokens["owner"]
	d1 := t09CreateDishHTTP(t, f, owner, "TEST_菜A", 3800)

	// 4.1 无已发布场次
	body := t09SessionBody("2026-02-01", "TEST_源场次", "2026-02-01T11:00:00Z", "2026-02-01T15:00:00Z",
		t09ItemsJSON(t09ItemEntry(d1.ID, 3800, 5))+
			t09SlotsJSON(t09SlotEntry("2026-02-01T11:00:00Z", "2026-02-01T12:30:00Z", 4)))
	draft := t09CreateDraft(t, f, owner, body)
	w := f.do(t, "POST", "/v1/merchant/sessions/copy", owner, "", nil)
	msg, _ := t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "无已发布场次复制")
	if !strings.Contains(msg, "暂无已发布场次") {
		t.Errorf("无已发布场次复制 message=%q", msg)
	}

	// 4.2 发布源场次并占用部分库存/时段
	pub := t09PublishOK(t, f, owner, draft.ID)
	srcItem := t09ItemByDish(t, pub.Items, d1.ID)
	srcSlot := pub.Slots[0]
	svc := t09Service(gdb)
	ctx := context.Background()
	if _, err := svc.AdjustSessionMenuItemSoldQty(ctx, srcItem.ID, 3); err != nil {
		t.Fatalf("源场次占用库存失败: %v", err)
	}
	if _, err := svc.ReserveTimeSlot(ctx, srcSlot.ID, 2); err != nil {
		t.Fatalf("源场次占用时段失败: %v", err)
	}

	// 4.3 无请求体复制：日期/时间顺延 1 天，库存与时段占用清零
	w = f.do(t, "POST", "/v1/merchant/sessions/copy", owner, "", nil)
	t09ExpectOK(t, w, http.StatusCreated, "复制上一场次")
	cp := t09Decode[t09Session](t, w, "复制上一场次")
	if cp.ID == "" || cp.ID == pub.ID {
		t.Fatalf("复制场次 ID 异常: %q (源=%q)", cp.ID, pub.ID)
	}
	t09Equal(t, "复制后状态", cp.Status, "draft")
	t09Equal(t, "复制后 day", cp.Day, "2026-02-02")
	t09Equal(t, "复制后 start_at", cp.StartAt, "2026-02-02T11:00:00Z")
	t09Equal(t, "复制后 end_at", cp.EndAt, "2026-02-02T15:00:00Z")
	t09Equal(t, "复制后 title", t09DerefStr(cp.Title), "TEST_源场次")
	t09Equal(t, "复制后 address", t09DerefStr(cp.Address), "TEST_地址")
	t09Equal(t, "复制后菜单项数量", len(cp.Items), 1)
	cpItem := cp.Items[0]
	if cpItem.ID == srcItem.ID {
		t.Errorf("复制场次复用了源菜单项 ID: %s", cpItem.ID)
	}
	t09Equal(t, "复制后菜品名称快照", cpItem.Name, "TEST_菜A")
	t09Equal(t, "复制后售价", cpItem.PriceFen, 3800)
	t09Equal(t, "复制后总库存", cpItem.TotalQty, 5)
	t09Equal(t, "复制后已售清零", cpItem.SoldQty, 0)
	t09Equal(t, "复制后剩余=总库存", t09DerefInt(cpItem.RemainingQty), 5)
	t09Equal(t, "复制后非售罄", t09DerefBool(cpItem.IsSoldOut), false)
	t09Equal(t, "复制后菜品状态", t09DerefStr(cpItem.Status), "active")
	t09Equal(t, "复制后时段数量", len(cp.Slots), 1)
	cpSlot := cp.Slots[0]
	if cpSlot.ID == srcSlot.ID {
		t.Errorf("复制场次复用了源时段 ID: %s", cpSlot.ID)
	}
	t09Equal(t, "复制后时段 start_at", cpSlot.StartAt, "2026-02-02T11:00:00Z")
	t09Equal(t, "复制后时段 end_at", cpSlot.EndAt, "2026-02-02T12:30:00Z")
	t09Equal(t, "复制后时段容量", cpSlot.Capacity, 4)
	t09Equal(t, "复制后时段已订清零", t09DerefInt(cpSlot.BookedCount), 0)
	t09Equal(t, "复制后时段状态", cpSlot.Status, "active")
	t09Equal(t, "session.copy 审计", f.countAudit(t, "session.copy", f.ownerID), int64(1))
	// 源场次库存/时段占用不受影响
	t09Equal(t, "源菜单项 sold_qty", t09QueryInt(t, gdb, "SELECT sold_qty AS v FROM session_menu_item WHERE id = ?", srcItem.ID), 3)
	t09Equal(t, "源时段 reserved_qty", t09QueryInt(t, gdb, "SELECT reserved_qty AS v FROM time_slot WHERE id = ?", srcSlot.ID), 2)

	// 4.4 指定 day：顺延到目标日期（保留时分）
	w = f.do(t, "POST", "/v1/merchant/sessions/copy", owner, `{"day":"2026-02-05"}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "指定 day 复制")
	cpDay := t09Decode[t09Session](t, w, "指定 day 复制")
	t09Equal(t, "指定 day 复制 day", cpDay.Day, "2026-02-05")
	t09Equal(t, "指定 day 复制 start_at", cpDay.StartAt, "2026-02-05T11:00:00Z")
	t09Equal(t, "指定 day 复制 end_at", cpDay.EndAt, "2026-02-05T15:00:00Z")
	t09Equal(t, "指定 day 复制时段 start_at", cpDay.Slots[0].StartAt, "2026-02-05T11:00:00Z")
	t09Equal(t, "指定 day 复制时段 end_at", cpDay.Slots[0].EndAt, "2026-02-05T12:30:00Z")

	// 4.5 指定 start_at/end_at：覆盖会话时间并同步平移时段
	w = f.do(t, "POST", "/v1/merchant/sessions/copy", owner,
		`{"day":"2026-02-06","start_at":"2026-02-06T13:00:00Z","end_at":"2026-02-06T17:00:00Z"}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "指定时间复制")
	cpTime := t09Decode[t09Session](t, w, "指定时间复制")
	t09Equal(t, "指定时间复制 day", cpTime.Day, "2026-02-06")
	t09Equal(t, "指定时间复制 start_at", cpTime.StartAt, "2026-02-06T13:00:00Z")
	t09Equal(t, "指定时间复制 end_at", cpTime.EndAt, "2026-02-06T17:00:00Z")
	t09Equal(t, "指定时间复制时段 start_at", cpTime.Slots[0].StartAt, "2026-02-06T13:00:00Z")
	t09Equal(t, "指定时间复制时段 end_at", cpTime.Slots[0].EndAt, "2026-02-06T14:30:00Z")

	// 4.6 非法参数
	w = f.do(t, "POST", "/v1/merchant/sessions/copy", owner, `{"day":"2026/02/05"}`, nil)
	_, det := t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法 day 复制")
	t09AssertField(t, det, "day", "YYYY-MM-DD", "非法 day 复制")
	w = f.do(t, "POST", "/v1/merchant/sessions/copy", owner,
		`{"start_at":"2026-02-05T14:00:00Z","end_at":"2026-02-05T10:00:00Z"}`, nil)
	_, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "结束早于开始复制")
	t09AssertField(t, det, "end_at", "结束时间必须晚于开始时间", "结束早于开始复制")
	w = f.do(t, "POST", "/v1/merchant/sessions/copy", owner, `{bad json`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法 JSON 复制")
	w = f.do(t, "POST", "/v1/merchant/sessions/copy", owner, `{"start_at":123}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "start_at 类型错误复制")
}

// ---- 5. 取消场次（批量退款 + 通知 + 事件） ----

func TestT09SessionCancel(t *testing.T) {
	f, gdb := t09Setup(t)
	owner := f.tokens["owner"]
	d1 := t09CreateDishHTTP(t, f, owner, "TEST_菜A", 3800)
	pub := t09StandardPublished(t, f, d1.ID, 3800, 10, 5)
	sid := pub.ID
	slotID := pub.Slots[0].ID

	// 两张有效订单（paid/confirmed）+ 一张已核销订单（redeemed 不处理）
	b1 := t09BookingBase(f, t09ID(101), sid, "paid")
	b1.SlotID = &slotID
	b1.DepositFen = 1000
	t09InsertBooking(t, gdb, b1)
	t09InsertPayment(t, gdb, t09ID(201), b1.ID, f.merchantID, 1000)

	b2 := t09BookingBase(f, t09ID(102), sid, "confirmed")
	b2.SlotID = &slotID
	b2.DepositFen = 1200
	b2.TotalAmountFen = 12000
	t09InsertBooking(t, gdb, b2)
	t09InsertPayment(t, gdb, t09ID(202), b2.ID, f.merchantID, 1200)

	b3 := t09BookingBase(f, t09ID(103), sid, "redeemed")
	b3.SlotID = &slotID
	t09InsertBooking(t, gdb, b3)
	t09InsertPayment(t, gdb, t09ID(203), b3.ID, f.merchantID, 2000)

	// 取消原因超长（在资源查询之前校验）
	longReason := strings.Repeat("长", 256)
	w := f.do(t, "POST", "/v1/merchant/sessions/"+sid+"/cancel", owner, `{"reason":"`+longReason+`"}`, nil)
	_, det := t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "取消原因超长")
	t09AssertField(t, det, "reason", "长度", "取消原因超长")

	// 取消场次
	w = f.do(t, "POST", "/v1/merchant/sessions/"+sid+"/cancel", owner, `{"reason":"TEST_天气原因"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "取消场次")
	cancelled := t09Decode[t09Session](t, w, "取消场次")
	t09Equal(t, "取消后状态", cancelled.Status, "cancelled")
	t09Equal(t, "DB 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM business_session WHERE id = ?", sid), "cancelled")
	t09Equal(t, "DB version", t09QueryInt(t, gdb, "SELECT version AS v FROM business_session WHERE id = ?", sid), 2)
	t09Equal(t, "DB cancel_reason", t09QueryStr(t, gdb, "SELECT cancel_reason AS v FROM business_session WHERE id = ?", sid), "TEST_天气原因")
	if t09QueryNullStr(t, gdb, "SELECT CAST(cancelled_at AS CHAR) AS v FROM business_session WHERE id = ?", sid) == nil {
		t.Errorf("cancelled_at 为空")
	}

	// 有效订单被置为已退款
	for _, bid := range []string{b1.ID, b2.ID} {
		t09Equal(t, "订单状态 "+bid, t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid), "refunded")
		if t09QueryNullStr(t, gdb, "SELECT CAST(cancelled_at AS CHAR) AS v FROM booking WHERE id = ?", bid) == nil {
			t.Errorf("订单 %s cancelled_at 为空", bid)
		}
		if t09QueryNullStr(t, gdb, "SELECT CAST(refunded_at AS CHAR) AS v FROM booking WHERE id = ?", bid) == nil {
			t.Errorf("订单 %s refunded_at 为空", bid)
		}
	}
	// 已核销订单不受影响
	t09Equal(t, "已核销订单状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", b3.ID), "redeemed")
	// 退款记录（全额=支付金额，status=success，幂等键 session_cancel:<sid>:<bid>）
	for _, tc := range []struct {
		bookingID string
		paymentID string
		amount    int
	}{{b1.ID, t09ID(201), 1000}, {b2.ID, t09ID(202), 1200}} {
		key := "session_cancel:" + sid + ":" + tc.bookingID
		t09Equal(t, "退款金额 "+tc.bookingID, t09QueryInt(t, gdb, "SELECT amount_fen AS v FROM refund WHERE booking_id = ? AND idempotency_key = ?", tc.bookingID, key), tc.amount)
		t09Equal(t, "退款状态 "+tc.bookingID, t09QueryStr(t, gdb, "SELECT status AS v FROM refund WHERE booking_id = ? AND idempotency_key = ?", tc.bookingID, key), "success")
		t09Equal(t, "退款 payment_id "+tc.bookingID, t09QueryStr(t, gdb, "SELECT payment_id AS v FROM refund WHERE booking_id = ? AND idempotency_key = ?", tc.bookingID, key), tc.paymentID)
		t09Equal(t, "退款请求人 "+tc.bookingID, t09QueryStr(t, gdb, "SELECT requested_by AS v FROM refund WHERE booking_id = ? AND idempotency_key = ?", tc.bookingID, key), "system")
		if t09QueryNullStr(t, gdb, "SELECT CAST(completed_at AS CHAR) AS v FROM refund WHERE booking_id = ? AND idempotency_key = ?", tc.bookingID, key) == nil {
			t.Errorf("退款 %s completed_at 为空", tc.bookingID)
		}
	}
	t09Equal(t, "已核销订单无退款", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund WHERE booking_id = ?", b3.ID), 0)
	t09Equal(t, "总退款记录数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund"), 2)

	// outbox 通知
	for _, bid := range []string{b1.ID, b2.ID} {
		t09Equal(t, "outbox 通知数 "+bid,
			t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM outbox_task WHERE task_type = 'notify_session_cancelled' AND aggregate_type = 'booking' AND aggregate_id = ?", bid), 1)
		payload := t09QueryStr(t, gdb, "SELECT CAST(payload_json AS CHAR) AS v FROM outbox_task WHERE task_type = 'notify_session_cancelled' AND aggregate_id = ?", bid)
		if !strings.Contains(payload, bid) || !strings.Contains(payload, sid) || !strings.Contains(payload, "TEST_天气原因") {
			t.Errorf("outbox payload 缺字段: %s", payload)
		}
	}
	t09Equal(t, "outbox 总通知数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM outbox_task WHERE task_type = 'notify_session_cancelled'"), 2)

	// event_log
	t09Equal(t, "session_cancelled_notice 事件数",
		t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'session_cancelled_notice'"), 2)
	v := t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'session_cancelled' AND dedup_key = ?", "session_cancelled:"+sid+":2")
	t09Equal(t, "session_cancelled 事件数", v, 1)
	if row := f.findAudit(t, "action = ? AND target_id = ?", "session.cancel", sid); row.AfterJSON == nil {
		t.Errorf("session.cancel 审计 after_json 为空")
	}
	t09Equal(t, "session.cancel 审计数", f.countAudit(t, "session.cancel", f.ownerID), int64(1))

	// 重复取消 → 409
	w = f.do(t, "POST", "/v1/merchant/sessions/"+sid+"/cancel", owner, `{"reason":"TEST_再次取消"}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "重复取消场次")

	// 已取消场次禁止变更地点
	w = f.do(t, "PATCH", "/v1/merchant/sessions/"+sid+"/location", owner, `{"address":"TEST_新地址"}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "已取消场次变更地点")

	// 取消不存在的场次
	w = f.do(t, "POST", "/v1/merchant/sessions/"+t09ID(999)+"/cancel", owner, `{"reason":"TEST_x"}`, nil)
	msg, _ := t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "取消不存在场次")
	t09Equal(t, "取消不存在场次提示", msg, "场次不存在")

	// 草稿场次允许直接取消（无订单时不写退款/通知）
	d1b := t09CreateDraft(t, f, owner, t09PlainBody("TEST_草稿取消", "2026-02-01T16:00:00Z", "2026-02-01T18:00:00Z"))
	w = f.do(t, "POST", "/v1/merchant/sessions/"+d1b.ID+"/cancel", owner, `{"reason":"TEST_草稿取消"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "取消草稿场次")
	t09Equal(t, "草稿取消后状态", t09QueryStr(t, gdb, "SELECT status AS v FROM business_session WHERE id = ?", d1b.ID), "cancelled")
	t09Equal(t, "草稿取消无新增退款", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund"), 2)
	t09Equal(t, "草稿取消无新增通知", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM outbox_task"), 2)
}

// ---- 6. 地点变更（历史快照不可变 + 通知 + 事件） ----

func TestT09SessionLocationChange(t *testing.T) {
	f, gdb := t09Setup(t)
	owner := f.tokens["owner"]
	d1 := t09CreateDishHTTP(t, f, owner, "TEST_菜A", 3800)
	pub := t09StandardPublished(t, f, d1.ID, 3800, 10, 5)
	sid := pub.ID
	slotID := pub.Slots[0].ID

	// 先把已发布场次地址调整为“老地址”（此时尚无订单，不产生通知）
	w := f.do(t, "PATCH", "/v1/merchant/sessions/"+sid+"/location", owner, `{"address":"TEST_老地址","lat":31.11,"lng":121.11}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "预置场次老地址")
	t09Equal(t, "预置后 version", t09QueryInt(t, gdb, "SELECT version AS v FROM business_session WHERE id = ?", sid), 2)
	t09Equal(t, "预置不产生通知", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM outbox_task WHERE task_type = 'notify_session_changed'"), 0)

	// 已发布场次上已确认订单：带历史地点快照
	originalSnapshot := `{"address":"TEST_老地址","lat":31.11,"lng":121.11}`
	b1 := t09BookingBase(f, t09ID(111), sid, "confirmed")
	b1.SlotID = &slotID
	b1.LocationSnapshotJSON = &originalSnapshot
	t09InsertBooking(t, gdb, b1)
	// 已取消订单不属于 active，不写变更通知
	b2 := t09BookingBase(f, t09ID(112), sid, "cancelled")
	t09InsertBooking(t, gdb, b2)

	// 参数校验：空地址 / 经纬度越界
	w = f.do(t, "PATCH", "/v1/merchant/sessions/"+sid+"/location", owner, `{"address":"   "}`, nil)
	_, det := t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "地点变更空地址")
	if _, msg, _ := t09Err(t, w); !strings.Contains(msg, "地点变更参数校验失败") {
		t.Errorf("空地址 message=%q", msg)
	}
	t09AssertField(t, det, "address", "必填", "地点变更空地址")
	w = f.do(t, "PATCH", "/v1/merchant/sessions/"+sid+"/location", owner, `{"address":"TEST_x","lat":91}`, nil)
	_, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "地点变更纬度越界")
	t09AssertField(t, det, "lat", "-90 到 90", "纬度越界")
	w = f.do(t, "PATCH", "/v1/merchant/sessions/"+sid+"/location", owner, `{"address":"TEST_x","lng":181}`, nil)
	_, det = t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "地点变更经度越界")
	t09AssertField(t, det, "lng", "-180 到 180", "经度越界")

	// 变更地点
	w = f.do(t, "PATCH", "/v1/merchant/sessions/"+sid+"/location", owner,
		`{"address":"TEST_新地址","lat":32.22,"lng":122.22,"reason":"TEST_换场地"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "变更场次地点")
	changed := t09Decode[t09Session](t, w, "变更场次地点")
	t09Equal(t, "变更后 address", t09DerefStr(changed.Address), "TEST_新地址")
	if changed.Lat == nil || changed.Lng == nil {
		t.Fatalf("变更后经纬度缺失")
	}
	t09Equal(t, "变更后 lat", *changed.Lat, 32.22)
	t09Equal(t, "变更后 lng", *changed.Lng, 122.22)
	t09Equal(t, "场次 version", t09QueryInt(t, gdb, "SELECT version AS v FROM business_session WHERE id = ?", sid), 3)
	t09Equal(t, "DB address", t09QueryStr(t, gdb, "SELECT address AS v FROM business_session WHERE id = ?", sid), "TEST_新地址")

	// 历史订单地点快照不可变
	locAfter := t09QueryStr(t, gdb, "SELECT CAST(location_snapshot_json AS CHAR) AS v FROM booking WHERE id = ?", b1.ID)
	if !strings.Contains(locAfter, "TEST_老地址") || strings.Contains(locAfter, "TEST_新地址") {
		t.Errorf("booking.location_snapshot_json 被修改: %s", locAfter)
	}
	// pending_change_notice_json
	noticeStr := t09QueryNullStr(t, gdb, "SELECT CAST(pending_change_notice_json AS CHAR) AS v FROM booking WHERE id = ?", b1.ID)
	if noticeStr == nil || *noticeStr == "" {
		t.Fatalf("booking.pending_change_notice_json 未写入")
	}
	var notice struct {
		ChangedAt               string `json:"changed_at"`
		Reason                  string `json:"reason"`
		SessionID               string `json:"session_id"`
		SessionVersion          int    `json:"session_version"`
		RequiresAcknowledgement bool   `json:"requires_acknowledgement"`
		Before                  struct {
			Address string `json:"address"`
		} `json:"before"`
		After struct {
			Address string  `json:"address"`
			Lat     float64 `json:"lat"`
			Lng     float64 `json:"lng"`
		} `json:"after"`
	}
	if err := json.Unmarshal([]byte(*noticeStr), &notice); err != nil {
		t.Fatalf("pending_change_notice_json 非法: %v (%s)", err, *noticeStr)
	}
	t09Equal(t, "notice.requires_acknowledgement", notice.RequiresAcknowledgement, true)
	t09Equal(t, "notice.before.address", notice.Before.Address, "TEST_老地址")
	t09Equal(t, "notice.after.address", notice.After.Address, "TEST_新地址")
	t09Equal(t, "notice.after.lat", notice.After.Lat, 32.22)
	t09Equal(t, "notice.after.lng", notice.After.Lng, 122.22)
	t09Equal(t, "notice.session_id", notice.SessionID, sid)
	t09Equal(t, "notice.session_version", notice.SessionVersion, 3)
	t09Equal(t, "notice.reason", notice.Reason, "TEST_换场地")
	if notice.ChangedAt == "" {
		t.Errorf("notice.changed_at 为空")
	}
	// 已取消订单未写通知
	if p := t09QueryNullStr(t, gdb, "SELECT CAST(pending_change_notice_json AS CHAR) AS v FROM booking WHERE id = ?", b2.ID); p != nil {
		t.Errorf("已取消订单不应写入 pending_change_notice_json: %s", *p)
	}

	// outbox 与 event_log
	t09Equal(t, "notify_session_changed 通知数",
		t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM outbox_task WHERE task_type = 'notify_session_changed' AND aggregate_id = ?", b1.ID), 1)
	payload := t09QueryStr(t, gdb, "SELECT CAST(payload_json AS CHAR) AS v FROM outbox_task WHERE task_type = 'notify_session_changed' AND aggregate_id = ?", b1.ID)
	if !strings.Contains(payload, "TEST_新地址") || !strings.Contains(payload, "requires_acknowledgement") || !strings.Contains(payload, sid) {
		t.Errorf("notify_session_changed payload 缺字段: %s", payload)
	}
	t09Equal(t, "session_location_changed 事件数",
		t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'session_location_changed' AND dedup_key = ?",
			"session_location_changed:"+sid+":"+b1.ID+":3"), 1)
	evProps := t09QueryStr(t, gdb, "SELECT CAST(properties_json AS CHAR) AS v FROM event_log WHERE event_type = 'session_location_changed' AND dedup_key = ?",
		"session_location_changed:"+sid+":"+b1.ID+":3")
	if !strings.Contains(evProps, "TEST_老地址") || !strings.Contains(evProps, "TEST_新地址") {
		t.Errorf("session_location_changed properties 缺前后地址: %s", evProps)
	}
	if row := f.findAudit(t, "action = ? AND target_id = ?", "session.location_change", sid); row.AfterJSON == nil {
		t.Errorf("session.location_change 审计 after_json 为空")
	}
	t09Equal(t, "session.location_change 审计数", f.countAudit(t, "session.location_change", f.ownerID), int64(2))

	// 草稿场次地点变更：允许，不写订单通知
	draft := t09CreateDraft(t, f, owner, t09PlainBody("TEST_草稿地点", "2026-02-01T16:00:00Z", "2026-02-01T18:00:00Z"))
	w = f.do(t, "PATCH", "/v1/merchant/sessions/"+draft.ID+"/location", owner, `{"address":"TEST_草稿新地址"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "草稿场次变更地点")
	dChanged := t09Decode[t09Session](t, w, "草稿场次变更地点")
	t09Equal(t, "草稿变更后地址", t09DerefStr(dChanged.Address), "TEST_草稿新地址")
	t09Equal(t, "草稿变更后 version", t09QueryInt(t, gdb, "SELECT version AS v FROM business_session WHERE id = ?", draft.ID), 1)
	t09Equal(t, "草稿变更不新增通知", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM outbox_task WHERE task_type = 'notify_session_changed'"), 1)

	// 已结束场次禁止变更地点
	ended := t09CreateDraft(t, f, owner, t09PlainBody("TEST_已结束", "2026-02-01T19:00:00Z", "2026-02-01T21:00:00Z"))
	mustExec(t, gdb, "UPDATE business_session SET status = 'ended' WHERE id = ?", ended.ID)
	w = f.do(t, "PATCH", "/v1/merchant/sessions/"+ended.ID+"/location", owner, `{"address":"TEST_x"}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "已结束场次变更地点")

	// 不存在的场次
	w = f.do(t, "PATCH", "/v1/merchant/sessions/"+t09ID(999)+"/location", owner, `{"address":"TEST_x"}`, nil)
	msg, _ := t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "不存在场次变更地点")
	t09Equal(t, "不存在场次变更地点提示", msg, "场次不存在")
}
