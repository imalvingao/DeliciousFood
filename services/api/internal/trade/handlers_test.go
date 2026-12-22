package trade

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/user"
)

// tradeStub 以嵌入 Service 接口的方式只覆盖测试用到的方法（未覆盖的方法被调用时 panic，便于发现意外调用）。
type tradeStub struct {
	Service

	lastActor *Actor
	lastMerch string

	listDishes          func(ctx context.Context, actor Actor, merchantID string, page Page) ([]Dish, int64, error)
	createDish          func(ctx context.Context, actor Actor, merchantID string, in DishInput) (*Dish, error)
	updateDish          func(ctx context.Context, actor Actor, merchantID, id string, in DishInput) (*Dish, error)
	listSessions        func(ctx context.Context, actor Actor, merchantID string, f SessionListFilter, page Page) ([]BusinessSession, int64, error)
	getSessionDetail    func(ctx context.Context, actor Actor, merchantID, id string) (*BusinessSessionDetailView, error)
	createSession       func(ctx context.Context, actor Actor, merchantID string, in SessionInput) (*BusinessSessionView, error)
	copySession         func(ctx context.Context, actor Actor, merchantID string, in CopySessionInput) (*BusinessSessionView, error)
	updateSession       func(ctx context.Context, actor Actor, merchantID, id string, in SessionInput) (*BusinessSessionView, error)
	publishSession      func(ctx context.Context, actor Actor, merchantID, id string) (*BusinessSessionView, error)
	cancelSession       func(ctx context.Context, actor Actor, merchantID, id, reason string) (*BusinessSessionView, error)
	changeLocation      func(ctx context.Context, actor Actor, merchantID, id string, in LocationInput) (*BusinessSessionView, error)
	updateMenuItem      func(ctx context.Context, actor Actor, merchantID, id string, patch MenuItemPatch) (*SessionMenuItem, error)
	listTimeSlots       func(ctx context.Context, actor Actor, merchantID string, sessionID *string) ([]TimeSlot, error)
	updateTimeSlots     func(ctx context.Context, actor Actor, merchantID string, patches []TimeSlotPatch) ([]TimeSlot, error)
	getPrepSummary      func(ctx context.Context, actor Actor, merchantID, id string) (*PrepSummaryView, error)
	getMerchantToday    func(ctx context.Context, merchantID string) (*MerchantTodayView, error)
	listPublicSessions  func(ctx context.Context, merchantID string, from, to *time.Time, page Page) ([]BusinessSession, int64, error)
	getPublicSession    func(ctx context.Context, merchantID, sessionID string) (*BusinessSessionView, error)
	acknowledgeChange   func(ctx context.Context, actor Actor, bookingID string) (*BookingView, error)
	requestBookingRefnd func(ctx context.Context, actor Actor, bookingID string, in RefundInput, isAdmin bool, access *RefundAccess) (*RefundBookingView, error)
}

func (s *tradeStub) record(actor Actor, merchantID string) {
	s.lastActor = &actor
	s.lastMerch = merchantID
}

func (s *tradeStub) ListDishes(ctx context.Context, actor Actor, merchantID string, page Page) ([]Dish, int64, error) {
	s.record(actor, merchantID)
	if s.listDishes != nil {
		return s.listDishes(ctx, actor, merchantID, page)
	}
	return []Dish{}, 0, nil
}

func (s *tradeStub) CreateDish(ctx context.Context, actor Actor, merchantID string, in DishInput) (*Dish, error) {
	s.record(actor, merchantID)
	if s.createDish != nil {
		return s.createDish(ctx, actor, merchantID, in)
	}
	return &Dish{ID: "01DISH", MerchantID: merchantID, Name: in.Name, PriceFen: in.PriceFen, Status: DishStatusActive}, nil
}

func (s *tradeStub) UpdateDish(ctx context.Context, actor Actor, merchantID, id string, in DishInput) (*Dish, error) {
	s.record(actor, merchantID)
	if s.updateDish != nil {
		return s.updateDish(ctx, actor, merchantID, id, in)
	}
	return &Dish{ID: id, MerchantID: merchantID, Name: in.Name, PriceFen: in.PriceFen, Status: DishStatusActive}, nil
}

func (s *tradeStub) ListSessions(ctx context.Context, actor Actor, merchantID string, f SessionListFilter, page Page) ([]BusinessSession, int64, error) {
	s.record(actor, merchantID)
	if s.listSessions != nil {
		return s.listSessions(ctx, actor, merchantID, f, page)
	}
	return []BusinessSession{}, 0, nil
}

func (s *tradeStub) GetSessionDetail(ctx context.Context, actor Actor, merchantID, id string) (*BusinessSessionDetailView, error) {
	s.record(actor, merchantID)
	if s.getSessionDetail != nil {
		return s.getSessionDetail(ctx, actor, merchantID, id)
	}
	return &BusinessSessionDetailView{Session: BusinessSession{ID: id, MerchantID: merchantID, Status: SessionStatusDraft}}, nil
}

func (s *tradeStub) CreateSession(ctx context.Context, actor Actor, merchantID string, in SessionInput) (*BusinessSessionView, error) {
	s.record(actor, merchantID)
	if s.createSession != nil {
		return s.createSession(ctx, actor, merchantID, in)
	}
	return &BusinessSessionView{Session: BusinessSession{ID: "01SESSION", MerchantID: merchantID, Status: SessionStatusDraft}}, nil
}

func (s *tradeStub) CopySession(ctx context.Context, actor Actor, merchantID string, in CopySessionInput) (*BusinessSessionView, error) {
	s.record(actor, merchantID)
	if s.copySession != nil {
		return s.copySession(ctx, actor, merchantID, in)
	}
	return &BusinessSessionView{Session: BusinessSession{ID: "01COPY", MerchantID: merchantID, Status: SessionStatusDraft}}, nil
}

func (s *tradeStub) UpdateSession(ctx context.Context, actor Actor, merchantID, id string, in SessionInput) (*BusinessSessionView, error) {
	s.record(actor, merchantID)
	if s.updateSession != nil {
		return s.updateSession(ctx, actor, merchantID, id, in)
	}
	return &BusinessSessionView{Session: BusinessSession{ID: id, MerchantID: merchantID}}, nil
}

func (s *tradeStub) PublishSession(ctx context.Context, actor Actor, merchantID, id string) (*BusinessSessionView, error) {
	s.record(actor, merchantID)
	if s.publishSession != nil {
		return s.publishSession(ctx, actor, merchantID, id)
	}
	return &BusinessSessionView{Session: BusinessSession{ID: id, MerchantID: merchantID, Status: SessionStatusPublished}}, nil
}

func (s *tradeStub) CancelSession(ctx context.Context, actor Actor, merchantID, id, reason string) (*BusinessSessionView, error) {
	s.record(actor, merchantID)
	if s.cancelSession != nil {
		return s.cancelSession(ctx, actor, merchantID, id, reason)
	}
	return &BusinessSessionView{Session: BusinessSession{ID: id, MerchantID: merchantID, Status: SessionStatusCancelled}}, nil
}

func (s *tradeStub) ChangeSessionLocation(ctx context.Context, actor Actor, merchantID, id string, in LocationInput) (*BusinessSessionView, error) {
	s.record(actor, merchantID)
	if s.changeLocation != nil {
		return s.changeLocation(ctx, actor, merchantID, id, in)
	}
	return &BusinessSessionView{Session: BusinessSession{ID: id, MerchantID: merchantID}}, nil
}

func (s *tradeStub) UpdateSessionMenuItem(ctx context.Context, actor Actor, merchantID, id string, patch MenuItemPatch) (*SessionMenuItem, error) {
	s.record(actor, merchantID)
	if s.updateMenuItem != nil {
		return s.updateMenuItem(ctx, actor, merchantID, id, patch)
	}
	return &SessionMenuItem{ID: id, Status: MenuItemStatusActive, Capacity: 10}, nil
}

func (s *tradeStub) ListTimeSlots(ctx context.Context, actor Actor, merchantID string, sessionID *string) ([]TimeSlot, error) {
	s.record(actor, merchantID)
	if s.listTimeSlots != nil {
		return s.listTimeSlots(ctx, actor, merchantID, sessionID)
	}
	return []TimeSlot{}, nil
}

func (s *tradeStub) UpdateTimeSlots(ctx context.Context, actor Actor, merchantID string, patches []TimeSlotPatch) ([]TimeSlot, error) {
	s.record(actor, merchantID)
	if s.updateTimeSlots != nil {
		return s.updateTimeSlots(ctx, actor, merchantID, patches)
	}
	return []TimeSlot{}, nil
}

func (s *tradeStub) GetPrepSummary(ctx context.Context, actor Actor, merchantID, id string) (*PrepSummaryView, error) {
	s.record(actor, merchantID)
	if s.getPrepSummary != nil {
		return s.getPrepSummary(ctx, actor, merchantID, id)
	}
	return &PrepSummaryView{SessionID: id}, nil
}

func (s *tradeStub) AdjustSessionMenuItemSoldQty(ctx context.Context, sessionMenuItemID string, delta int) (*SessionMenuItem, error) {
	panic("unexpected AdjustSessionMenuItemSoldQty")
}

func (s *tradeStub) ReserveTimeSlot(ctx context.Context, slotID string, delta int) (*TimeSlot, error) {
	panic("unexpected ReserveTimeSlot")
}

func (s *tradeStub) GetMerchantToday(ctx context.Context, merchantID string) (*MerchantTodayView, error) {
	if s.getMerchantToday != nil {
		return s.getMerchantToday(ctx, merchantID)
	}
	return &MerchantTodayView{Merchant: MerchantRow{ID: merchantID}, Rule: defaultRuleSnapshot()}, nil
}

func (s *tradeStub) ListPublicSessions(ctx context.Context, merchantID string, from, to *time.Time, page Page) ([]BusinessSession, int64, error) {
	if s.listPublicSessions != nil {
		return s.listPublicSessions(ctx, merchantID, from, to, page)
	}
	return []BusinessSession{}, 0, nil
}

func (s *tradeStub) GetPublicSession(ctx context.Context, merchantID, sessionID string) (*BusinessSessionView, error) {
	if s.getPublicSession != nil {
		return s.getPublicSession(ctx, merchantID, sessionID)
	}
	return &BusinessSessionView{Session: BusinessSession{ID: sessionID, MerchantID: merchantID, Status: SessionStatusPublished}}, nil
}

func (s *tradeStub) AcknowledgeBookingChange(ctx context.Context, actor Actor, bookingID string) (*BookingView, error) {
	if s.acknowledgeChange != nil {
		return s.acknowledgeChange(ctx, actor, bookingID)
	}
	return &BookingView{Booking: BookingRow{ID: bookingID}}, nil
}

func (s *tradeStub) RequestBookingRefund(ctx context.Context, actor Actor, bookingID string, in RefundInput, isAdmin bool, access *RefundAccess) (*RefundBookingView, error) {
	if s.requestBookingRefnd != nil {
		return s.requestBookingRefnd(ctx, actor, bookingID, in, isAdmin, access)
	}
	return &RefundBookingView{Booking: BookingRow{ID: bookingID}, Refund: RefundRow{ID: "01REFUND", Status: RefundStatusPending}}, nil
}

// tradeAccessStub 实现 AccessResolver。
type tradeAccessStub struct {
	adminErr   func(ctx context.Context, userID string) error
	merchant   func(ctx context.Context, userID string) (*user.MerchantAccess, error)
	adminCalls int
}

func (a *tradeAccessStub) AuthorizePlatformAdmin(ctx context.Context, userID string) error {
	a.adminCalls++
	if a.adminErr != nil {
		return a.adminErr(ctx, userID)
	}
	return apperr.Forbidden("没有操作权限")
}

func (a *tradeAccessStub) ResolveMerchantAccess(ctx context.Context, userID string) (*user.MerchantAccess, error) {
	if a.merchant != nil {
		return a.merchant(ctx, userID)
	}
	return nil, nil
}

func tradeOwnerAccess(merchantID string) *tradeAccessStub {
	return &tradeAccessStub{
		merchant: func(_ context.Context, userID string) (*user.MerchantAccess, error) {
			return &user.MerchantAccess{UserID: userID, MerchantID: merchantID, Role: user.RoleMerchantOwner}, nil
		},
	}
}

func tradeNewCtx(method, target, body string, sess *httpapi.Session) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	r.Header.Set("X-Request-Id", "req-trade-test")
	c.Request = r
	c.Set("multica.request_id", "req-trade-test")
	if sess != nil {
		c.Set("multica.session", sess)
	}
	return c, w
}

type tradeErrEnvelope struct {
	Error struct {
		Code      string          `json:"code"`
		Message   string          `json:"message"`
		RequestID string          `json:"request_id"`
		Details   json.RawMessage `json:"details"`
	} `json:"error"`
}

func tradeAssertErr(t *testing.T, w *httptest.ResponseRecorder, status int, code, msgContains string) tradeErrEnvelope {
	t.Helper()
	if w.Code != status {
		t.Fatalf("HTTP 状态 = %d，期望 %d；body=%s", w.Code, status, w.Body.String())
	}
	var env tradeErrEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("错误响应不是合法 JSON: %v；body=%s", err, w.Body.String())
	}
	if env.Error.Code != code {
		t.Fatalf("错误码 = %q，期望 %q", env.Error.Code, code)
	}
	if msgContains != "" && !strings.Contains(env.Error.Message, msgContains) {
		t.Fatalf("错误消息 = %q，期望包含 %q", env.Error.Message, msgContains)
	}
	if env.Error.RequestID != "req-trade-test" {
		t.Fatalf("request_id = %q，期望 req-trade-test", env.Error.RequestID)
	}
	return env
}

func tradeDecode(t *testing.T, w *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), dst); err != nil {
		t.Fatalf("响应不是合法 JSON: %v；body=%s", err, w.Body.String())
	}
}

var (
	tradeOwnerSess   = &httpapi.Session{UserID: "01OWNER", Roles: []string{user.RoleMerchantOwner}, TokenID: "tok-owner"}
	tradeCustomerSes = &httpapi.Session{UserID: "01CUST", Roles: []string{user.RoleCustomer}, TokenID: "tok-cust"}
	tradeAdminSess   = &httpapi.Session{UserID: "01ADMIN", Roles: []string{RolePlatformAdmin}, TokenID: "tok-admin"}
)

func TestTradeRequireMerchantAccess(t *testing.T) {
	svc := &tradeStub{}
	access := tradeOwnerAccess("01MERCHANT")
	h := NewHandler(svc, access)

	t.Run("无会话 401", func(t *testing.T) {
		c, w := tradeNewCtx(http.MethodGet, "/v1/merchant/dishes", "", nil)
		h.GetMerchantDishes(c, httpapi.GetMerchantDishesParams{})
		tradeAssertErr(t, w, 401, apperr.CodeUnauthenticated, "缺少认证令牌")
	})
	t.Run("无商户授权 403", func(t *testing.T) {
		h2 := NewHandler(svc, &tradeAccessStub{})
		c, w := tradeNewCtx(http.MethodGet, "/v1/merchant/dishes", "", tradeCustomerSes)
		h2.GetMerchantDishes(c, httpapi.GetMerchantDishesParams{})
		tradeAssertErr(t, w, 403, apperr.CodeForbidden, "没有操作权限")
	})
	t.Run("access 为 nil 时 403", func(t *testing.T) {
		h3 := NewHandler(svc, nil)
		c, w := tradeNewCtx(http.MethodGet, "/v1/merchant/dishes", "", tradeOwnerSess)
		h3.GetMerchantDishes(c, httpapi.GetMerchantDishesParams{})
		tradeAssertErr(t, w, 403, apperr.CodeForbidden, "没有操作权限")
	})
	t.Run("解析授权返回错误透传", func(t *testing.T) {
		h4 := NewHandler(svc, &tradeAccessStub{merchant: func(context.Context, string) (*user.MerchantAccess, error) {
			return nil, apperr.Forbidden("没有操作权限")
		}})
		c, w := tradeNewCtx(http.MethodGet, "/v1/merchant/dishes", "", tradeCustomerSes)
		h4.GetMerchantDishes(c, httpapi.GetMerchantDishesParams{})
		tradeAssertErr(t, w, 403, apperr.CodeForbidden, "")
	})
	t.Run("actor 取自会话与授权角色", func(t *testing.T) {
		var gotActor Actor
		var gotMerchant string
		svc2 := &tradeStub{listDishes: func(_ context.Context, actor Actor, merchantID string, _ Page) ([]Dish, int64, error) {
			gotActor = actor
			gotMerchant = merchantID
			return []Dish{{ID: "d1", MerchantID: merchantID, Name: "菜", PriceFen: 100, Status: DishStatusActive}}, 1, nil
		}}
		h5 := NewHandler(svc2, access)
		c, w := tradeNewCtx(http.MethodGet, "/v1/merchant/dishes?page=2&page_size=10", "", tradeOwnerSess)
		h5.GetMerchantDishes(c, httpapi.GetMerchantDishesParams{Page: intPtr(2), PageSize: intPtr(10)})
		if w.Code != 200 {
			t.Fatalf("状态 = %d body=%s", w.Code, w.Body.String())
		}
		if gotMerchant != "01MERCHANT" || gotActor.ID != "01OWNER" || gotActor.Role != user.RoleMerchantOwner || gotActor.RequestID != "req-trade-test" {
			t.Fatalf("actor/merchant 异常: actor=%+v merchant=%q", gotActor, gotMerchant)
		}
		var resp httpapi.PageResponse[httpapi.Dish]
		tradeDecode(t, w, &resp)
		if len(resp.Items) != 1 || resp.Total != 1 || resp.Page != 2 || resp.PageSize != 10 {
			t.Errorf("分页响应异常: %+v", resp)
		}
	})
	t.Run("非法分页参数 400", func(t *testing.T) {
		h6 := NewHandler(svc, access)
		c, w := tradeNewCtx(http.MethodGet, "/v1/merchant/dishes?page=-1", "", tradeOwnerSess)
		h6.GetMerchantDishes(c, httpapi.GetMerchantDishesParams{Page: intPtr(-1)})
		tradeAssertErr(t, w, 400, apperr.CodeValidationFailed, "分页参数校验失败")
	})
}

func TestTradeDishHandlers(t *testing.T) {
	t.Run("创建菜品 201 且输入映射正确", func(t *testing.T) {
		var gotIn DishInput
		svc := &tradeStub{createDish: func(_ context.Context, _ Actor, merchantID string, in DishInput) (*Dish, error) {
			gotIn = in
			return &Dish{ID: "01DISH", MerchantID: merchantID, Name: in.Name, PriceFen: in.PriceFen, Status: *in.Status}, nil
		}}
		h := NewHandler(svc, tradeOwnerAccess("01MERCHANT"))
		c, w := tradeNewCtx(http.MethodPost, "/v1/merchant/dishes",
			`{"name":"烤鱼","description":"现烤","image_url":"https://img/1.png","price_fen":6800,"status":"inactive"}`, tradeOwnerSess)
		h.PostMerchantDishes(c)
		if w.Code != 201 {
			t.Fatalf("状态 = %d body=%s", w.Code, w.Body.String())
		}
		if gotIn.Name != "烤鱼" || gotIn.PriceFen != 6800 || gotIn.Status == nil || *gotIn.Status != "inactive" ||
			gotIn.Description == nil || *gotIn.Description != "现烤" || gotIn.ImageURL == nil || *gotIn.ImageURL != "https://img/1.png" {
			t.Errorf("输入映射异常: %+v", gotIn)
		}
		var resp httpapi.Dish
		tradeDecode(t, w, &resp)
		if resp.Id != "01DISH" || resp.Name != "烤鱼" || resp.Status != httpapi.DishStatusInactive {
			t.Errorf("响应异常: %+v", resp)
		}
	})
	t.Run("创建菜品校验错误透传", func(t *testing.T) {
		svc := &tradeStub{createDish: func(context.Context, Actor, string, DishInput) (*Dish, error) {
			return nil, validationErr("菜品参数校验失败", map[string]string{"name": "必填"})
		}}
		h := NewHandler(svc, tradeOwnerAccess("01MERCHANT"))
		c, w := tradeNewCtx(http.MethodPost, "/v1/merchant/dishes", `{"name":""}`, tradeOwnerSess)
		h.PostMerchantDishes(c)
		env := tradeAssertErr(t, w, 400, apperr.CodeValidationFailed, "菜品参数校验失败")
		if !strings.Contains(string(env.Error.Details), `"field":"name"`) {
			t.Errorf("details 应包含 name 字段: %s", string(env.Error.Details))
		}
	})
	t.Run("非法 JSON 400", func(t *testing.T) {
		h := NewHandler(&tradeStub{}, tradeOwnerAccess("01MERCHANT"))
		c, w := tradeNewCtx(http.MethodPost, "/v1/merchant/dishes", `{`, tradeOwnerSess)
		h.PostMerchantDishes(c)
		tradeAssertErr(t, w, 400, apperr.CodeValidationFailed, "")
	})
	t.Run("更新菜品传入 id 并透传", func(t *testing.T) {
		var gotID string
		svc := &tradeStub{updateDish: func(_ context.Context, _ Actor, merchantID, id string, in DishInput) (*Dish, error) {
			gotID = id
			return &Dish{ID: id, MerchantID: merchantID, Name: in.Name, PriceFen: in.PriceFen, Status: DishStatusActive}, nil
		}}
		h := NewHandler(svc, tradeOwnerAccess("01MERCHANT"))
		c, w := tradeNewCtx(http.MethodPatch, "/v1/merchant/dishes/d1", `{"name":"改名","price_fen":100}`, tradeOwnerSess)
		h.PatchMerchantDish(c, "d1")
		if w.Code != 200 || gotID != "d1" {
			t.Fatalf("状态 = %d id=%q body=%s", w.Code, gotID, w.Body.String())
		}
	})
	t.Run("更新不存在菜品 404", func(t *testing.T) {
		svc := &tradeStub{updateDish: func(context.Context, Actor, string, string, DishInput) (*Dish, error) {
			return nil, apperr.NotFound("菜品不存在")
		}}
		h := NewHandler(svc, tradeOwnerAccess("01MERCHANT"))
		c, w := tradeNewCtx(http.MethodPatch, "/v1/merchant/dishes/nope", `{"name":"x"}`, tradeOwnerSess)
		h.PatchMerchantDish(c, "nope")
		tradeAssertErr(t, w, 404, apperr.CodeNotFound, "菜品不存在")
	})
}

func TestTradeSessionHandlers(t *testing.T) {
	day := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	start := time.Date(2026, 5, 1, 11, 0, 0, 0, time.UTC)
	end := time.Date(2026, 5, 1, 15, 0, 0, 0, time.UTC)
	view := &BusinessSessionView{
		Session: BusinessSession{ID: "s1", MerchantID: "01MERCHANT", CityID: "c1", Day: day, StartAt: start, EndAt: end,
			Status: SessionStatusDraft, RuleSnapshotJSON: ruleSnapshotJSON(defaultRuleSnapshot()), CreatedAt: start, UpdatedAt: start},
		Items: []SessionMenuItem{{ID: "i1", SessionID: "s1", Capacity: 5}},
		Slots: []TimeSlot{{ID: "t1", SessionID: "s1", Capacity: 3, StartTime: start, EndTime: end}},
	}
	t.Run("创建场次映射 items/slots 与 Has 标志", func(t *testing.T) {
		var gotIn SessionInput
		svc := &tradeStub{createSession: func(_ context.Context, _ Actor, _ string, in SessionInput) (*BusinessSessionView, error) {
			gotIn = in
			return view, nil
		}}
		h := NewHandler(svc, tradeOwnerAccess("01MERCHANT"))
		body := `{"day":"2026-05-01","title":"夜宵场","address":"测试路 1 号","note":"备注入","start_at":"2026-05-01T11:00:00Z","end_at":"2026-05-01T15:00:00Z","lat":31.2,"lng":121.4,"items":[{"dish_id":"d1","price_fen":800,"total_qty":10}],"slots":[{"start_at":"2026-05-01T12:00:00Z","end_at":"2026-05-01T13:00:00Z","capacity":4}]}`
		c, w := tradeNewCtx(http.MethodPost, "/v1/merchant/sessions", body, tradeOwnerSess)
		h.PostMerchantSessions(c)
		if w.Code != 201 {
			t.Fatalf("状态 = %d body=%s", w.Code, w.Body.String())
		}
		if !gotIn.HasItems || !gotIn.HasSlots || len(gotIn.Items) != 1 || len(gotIn.Slots) != 1 {
			t.Fatalf("Items/Slots 映射异常: %+v", gotIn)
		}
		if gotIn.Items[0] != (SessionItemInput{DishID: "d1", PriceFen: 800, TotalQty: 10}) {
			t.Errorf("item 映射异常: %+v", gotIn.Items[0])
		}
		if gotIn.Slots[0].Capacity != 4 || !gotIn.Slots[0].StartAt.Equal(time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)) {
			t.Errorf("slot 映射异常: %+v", gotIn.Slots[0])
		}
		if gotIn.Day.Format("2006-01-02") != "2026-05-01" || !gotIn.StartAt.Equal(start) || gotIn.Title == nil || *gotIn.Title != "夜宵场" || gotIn.Lat == nil || *gotIn.Lat != 31.2 {
			t.Errorf("场次字段映射异常: %+v", gotIn)
		}
		if gotIn.Note == nil || *gotIn.Note != "备注入" {
			t.Errorf("note 映射异常: %v", gotIn.Note)
		}
		var resp httpapi.BusinessSession
		tradeDecode(t, w, &resp)
		if resp.Id != "s1" || resp.Items == nil || len(*resp.Items) != 1 || resp.Slots == nil || len(*resp.Slots) != 1 {
			t.Errorf("响应异常: %+v", resp)
		}
	})
	t.Run("未提供 items/slots 时 Has 为 false", func(t *testing.T) {
		var gotIn SessionInput
		svc := &tradeStub{createSession: func(_ context.Context, _ Actor, _ string, in SessionInput) (*BusinessSessionView, error) {
			gotIn = in
			return view, nil
		}}
		h := NewHandler(svc, tradeOwnerAccess("01MERCHANT"))
		c, w := tradeNewCtx(http.MethodPost, "/v1/merchant/sessions",
			`{"day":"2026-05-01","start_at":"2026-05-01T11:00:00Z","end_at":"2026-05-01T15:00:00Z"}`, tradeOwnerSess)
		h.PostMerchantSessions(c)
		if w.Code != 201 {
			t.Fatalf("状态 = %d body=%s", w.Code, w.Body.String())
		}
		if gotIn.HasItems || gotIn.HasSlots {
			t.Errorf("未提供 items/slots 时 Has 应为 false: %+v", gotIn)
		}
	})
	t.Run("显式空数组时 Has 为 true", func(t *testing.T) {
		var gotIn SessionInput
		svc := &tradeStub{createSession: func(_ context.Context, _ Actor, _ string, in SessionInput) (*BusinessSessionView, error) {
			gotIn = in
			return view, nil
		}}
		h := NewHandler(svc, tradeOwnerAccess("01MERCHANT"))
		c, w := tradeNewCtx(http.MethodPost, "/v1/merchant/sessions",
			`{"day":"2026-05-01","start_at":"2026-05-01T11:00:00Z","end_at":"2026-05-01T15:00:00Z","items":[],"slots":[]}`, tradeOwnerSess)
		h.PostMerchantSessions(c)
		if w.Code != 201 {
			t.Fatalf("状态 = %d body=%s", w.Code, w.Body.String())
		}
		if !gotIn.HasItems || !gotIn.HasSlots || len(gotIn.Items) != 0 || len(gotIn.Slots) != 0 {
			t.Errorf("显式空数组应 Has=true: %+v", gotIn)
		}
	})
	t.Run("复制场次空请求体与覆盖参数", func(t *testing.T) {
		var gotIn CopySessionInput
		svc := &tradeStub{copySession: func(_ context.Context, _ Actor, _ string, in CopySessionInput) (*BusinessSessionView, error) {
			gotIn = in
			return view, nil
		}}
		h := NewHandler(svc, tradeOwnerAccess("01MERCHANT"))
		c, w := tradeNewCtx(http.MethodPost, "/v1/merchant/sessions/copy", "", tradeOwnerSess)
		h.PostMerchantSessionsCopy(c)
		if w.Code != 201 || gotIn.Day != nil || gotIn.StartAt != nil || gotIn.EndAt != nil {
			t.Fatalf("空体复制应无覆盖参数: status=%d in=%+v body=%s", w.Code, gotIn, w.Body.String())
		}
		c, w = tradeNewCtx(http.MethodPost, "/v1/merchant/sessions/copy",
			`{"day":"2026-06-02","start_at":"2026-06-02T11:00:00Z","end_at":"2026-06-02T15:00:00Z"}`, tradeOwnerSess)
		h.PostMerchantSessionsCopy(c)
		if w.Code != 201 {
			t.Fatalf("状态 = %d body=%s", w.Code, w.Body.String())
		}
		if gotIn.Day == nil || gotIn.Day.Format("2006-01-02") != "2026-06-02" || gotIn.StartAt == nil || gotIn.EndAt == nil {
			t.Fatalf("覆盖参数解析异常: %+v", gotIn)
		}
		if !gotIn.StartAt.Equal(time.Date(2026, 6, 2, 11, 0, 0, 0, time.UTC)) || !gotIn.EndAt.Equal(time.Date(2026, 6, 2, 15, 0, 0, 0, time.UTC)) {
			t.Errorf("时间解析异常: %+v", gotIn)
		}
	})
	t.Run("复制场次非法 day 400", func(t *testing.T) {
		h := NewHandler(&tradeStub{}, tradeOwnerAccess("01MERCHANT"))
		c, w := tradeNewCtx(http.MethodPost, "/v1/merchant/sessions/copy", `{"day":"2026/06/02"}`, tradeOwnerSess)
		h.PostMerchantSessionsCopy(c)
		env := tradeAssertErr(t, w, 400, apperr.CodeValidationFailed, "复制场次参数校验失败")
		if !strings.Contains(string(env.Error.Details), "day") {
			t.Errorf("details 应定位 day: %s", string(env.Error.Details))
		}
	})
	t.Run("复制场次非对象体 400", func(t *testing.T) {
		h := NewHandler(&tradeStub{}, tradeOwnerAccess("01MERCHANT"))
		c, w := tradeNewCtx(http.MethodPost, "/v1/merchant/sessions/copy", `[]`, tradeOwnerSess)
		h.PostMerchantSessionsCopy(c)
		tradeAssertErr(t, w, 400, apperr.CodeValidationFailed, "")
	})
	t.Run("复制场次无已发布场次 404 透传", func(t *testing.T) {
		svc := &tradeStub{copySession: func(context.Context, Actor, string, CopySessionInput) (*BusinessSessionView, error) {
			return nil, apperr.NotFound("该商户暂无已发布场次")
		}}
		h := NewHandler(svc, tradeOwnerAccess("01MERCHANT"))
		c, w := tradeNewCtx(http.MethodPost, "/v1/merchant/sessions/copy", "", tradeOwnerSess)
		h.PostMerchantSessionsCopy(c)
		tradeAssertErr(t, w, 404, apperr.CodeNotFound, "暂无已发布场次")
	})
	t.Run("场次列表传入过滤条件", func(t *testing.T) {
		var gotFilter SessionListFilter
		svc := &tradeStub{listSessions: func(_ context.Context, _ Actor, _ string, f SessionListFilter, _ Page) ([]BusinessSession, int64, error) {
			gotFilter = f
			return []BusinessSession{}, 0, nil
		}}
		h := NewHandler(svc, tradeOwnerAccess("01MERCHANT"))
		st := "published"
		from := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
		to := time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC)
		c, w := tradeNewCtx(http.MethodGet, "/v1/merchant/sessions", "", tradeOwnerSess)
		h.GetMerchantSessions(c, httpapi.GetMerchantSessionsParams{Status: &st, From: &from, To: &to})
		if w.Code != 200 || gotFilter.Status == nil || *gotFilter.Status != "published" || gotFilter.From == nil || !gotFilter.From.Equal(from) || gotFilter.To == nil || !gotFilter.To.Equal(to) {
			t.Fatalf("过滤条件异常: status=%d filter=%+v", w.Code, gotFilter)
		}
	})
	t.Run("场次详情含订单汇总", func(t *testing.T) {
		svc := &tradeStub{getSessionDetail: func(_ context.Context, _ Actor, merchantID, id string) (*BusinessSessionDetailView, error) {
			return &BusinessSessionDetailView{
				Session: view.Session, Items: view.Items, Slots: view.Slots,
				Summary: OrderSummary{PaidCount: 2, RedeemedCount: 1, RevenueFen: 5000},
			}, nil
		}}
		h := NewHandler(svc, tradeOwnerAccess("01MERCHANT"))
		c, w := tradeNewCtx(http.MethodGet, "/v1/merchant/sessions/s1", "", tradeOwnerSess)
		h.GetMerchantSession(c, "s1")
		if w.Code != 200 {
			t.Fatalf("状态 = %d body=%s", w.Code, w.Body.String())
		}
		var resp httpapi.BusinessSessionDetail
		tradeDecode(t, w, &resp)
		if resp.Session.Id != "s1" || resp.OrdersSummary == nil || resp.OrdersSummary.PaidCount == nil || *resp.OrdersSummary.PaidCount != 2 ||
			resp.OrdersSummary.RevenueFen == nil || *resp.OrdersSummary.RevenueFen != 5000 {
			t.Errorf("详情响应异常: %+v", resp)
		}
	})
	t.Run("编辑/发布/取消/地点变更传参", func(t *testing.T) {
		var gotReason string
		svc := &tradeStub{
			cancelSession: func(_ context.Context, _ Actor, _ string, _ string, reason string) (*BusinessSessionView, error) {
				gotReason = reason
				return view, nil
			},
			changeLocation: func(_ context.Context, _ Actor, _ string, _ string, in LocationInput) (*BusinessSessionView, error) {
				gotReason = in.Address + "|" + *in.Reason
				return view, nil
			},
			publishSession: func(_ context.Context, _ Actor, _ string, id string) (*BusinessSessionView, error) {
				gotReason = "publish:" + id
				return view, nil
			},
		}
		h := NewHandler(svc, tradeOwnerAccess("01MERCHANT"))
		c, w := tradeNewCtx(http.MethodPost, "/v1/merchant/sessions/s1/cancel", `{"reason":"天气原因"}`, tradeOwnerSess)
		h.PostMerchantSessionCancel(c, "s1")
		if w.Code != 200 || gotReason != "天气原因" {
			t.Fatalf("取消传参异常: status=%d reason=%q", w.Code, gotReason)
		}
		// 取消空请求体也允许。
		gotReason = ""
		c, w = tradeNewCtx(http.MethodPost, "/v1/merchant/sessions/s1/cancel", "", tradeOwnerSess)
		h.PostMerchantSessionCancel(c, "s1")
		if w.Code != 200 || gotReason != "" {
			t.Fatalf("取消空体异常: status=%d reason=%q", w.Code, gotReason)
		}
		c, w = tradeNewCtx(http.MethodPatch, "/v1/merchant/sessions/s1/location", `{"address":"新地址","lat":31.1,"lng":121.2,"reason":"场地维修"}`, tradeOwnerSess)
		h.PatchMerchantSessionLocation(c, "s1")
		if w.Code != 200 || gotReason != "新地址|场地维修" {
			t.Fatalf("地点变更传参异常: status=%d reason=%q body=%s", w.Code, gotReason, w.Body.String())
		}
		c, w = tradeNewCtx(http.MethodPost, "/v1/merchant/sessions/s1/publish", "", tradeOwnerSess)
		h.PostMerchantSessionPublish(c, "s1")
		if w.Code != 200 || gotReason != "publish:s1" {
			t.Fatalf("发布传参异常: status=%d reason=%q", w.Code, gotReason)
		}
		// 发布校验失败透传。
		svc2 := &tradeStub{publishSession: func(context.Context, Actor, string, string) (*BusinessSessionView, error) {
			return nil, validationErr("场次发布校验失败", map[string]string{"items": "至少需要 1 个可售（on_sale）菜品"})
		}}
		h2 := NewHandler(svc2, tradeOwnerAccess("01MERCHANT"))
		c, w = tradeNewCtx(http.MethodPost, "/v1/merchant/sessions/s1/publish", "", tradeOwnerSess)
		h2.PostMerchantSessionPublish(c, "s1")
		tradeAssertErr(t, w, 400, apperr.CodeValidationFailed, "场次发布校验失败")
		// 状态迁移冲突透传。
		svc3 := &tradeStub{updateSession: func(context.Context, Actor, string, string, SessionInput) (*BusinessSessionView, error) {
			return nil, apperr.InvalidStateTransition("published", "draft", "")
		}}
		h3 := NewHandler(svc3, tradeOwnerAccess("01MERCHANT"))
		c, w = tradeNewCtx(http.MethodPatch, "/v1/merchant/sessions/s1",
			`{"day":"2026-05-01","start_at":"2026-05-01T11:00:00Z","end_at":"2026-05-01T15:00:00Z"}`, tradeOwnerSess)
		h3.PatchMerchantSession(c, "s1")
		tradeAssertErr(t, w, 409, apperr.CodeInvalidStateTransition, "")
	})
	t.Run("备菜汇总", func(t *testing.T) {
		svc := &tradeStub{getPrepSummary: func(_ context.Context, _ Actor, _, id string) (*PrepSummaryView, error) {
			return &PrepSummaryView{
				SessionID: id,
				Items:     []SessionMenuItem{{ID: "i1", NameSnapshot: "烤鱼", Capacity: 10}},
				ItemSold:  map[string]int{"i1": 3},
				Slots:     []TimeSlot{{ID: "t1", Capacity: 4}},
				SlotSummary: map[string]SlotBookingRow{
					"t1": {SlotID: "t1", BookingCount: 2, PartyCount: 6},
				},
				GeneratedAt: time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC),
			}, nil
		}}
		h := NewHandler(svc, tradeOwnerAccess("01MERCHANT"))
		c, w := tradeNewCtx(http.MethodGet, "/v1/merchant/sessions/s1/prep-summary", "", tradeOwnerSess)
		h.GetMerchantSessionPrepSummary(c, "s1")
		if w.Code != 200 {
			t.Fatalf("状态 = %d body=%s", w.Code, w.Body.String())
		}
		var resp httpapi.PrepSummary
		tradeDecode(t, w, &resp)
		if resp.SessionId != "s1" || len(resp.SessionItemSummary) != 1 || resp.SessionItemSummary[0].SoldQty != 3 ||
			len(resp.SlotSummary) != 1 || resp.SlotSummary[0].BookingCount == nil || *resp.SlotSummary[0].BookingCount != 2 || resp.SlotSummary[0].PartyCount != 6 {
			t.Errorf("备菜汇总响应异常: %+v", resp)
		}
	})
}

func TestTradeMenuItemAndTimeSlotHandlers(t *testing.T) {
	t.Run("更新菜单项售罄标志", func(t *testing.T) {
		var gotPatch MenuItemPatch
		svc := &tradeStub{updateMenuItem: func(_ context.Context, _ Actor, _ string, id string, patch MenuItemPatch) (*SessionMenuItem, error) {
			gotPatch = patch
			return &SessionMenuItem{ID: id, Capacity: 10, SoldQty: 4, IsSoldOut: true, Status: MenuItemStatusActive}, nil
		}}
		h := NewHandler(svc, tradeOwnerAccess("01MERCHANT"))
		c, w := tradeNewCtx(http.MethodPatch, "/v1/merchant/session-menu-items/i1",
			`{"is_sold_out":true,"price_fen":900,"total_qty":12,"status":"inactive"}`, tradeOwnerSess)
		h.PatchMerchantSessionMenuItem(c, "i1")
		if w.Code != 200 {
			t.Fatalf("状态 = %d body=%s", w.Code, w.Body.String())
		}
		if gotPatch.IsSoldOut == nil || !*gotPatch.IsSoldOut || gotPatch.PriceFen == nil || *gotPatch.PriceFen != 900 ||
			gotPatch.TotalQty == nil || *gotPatch.TotalQty != 12 || gotPatch.Status == nil || *gotPatch.Status != "inactive" {
			t.Fatalf("patch 映射异常: %+v", gotPatch)
		}
		var resp httpapi.SessionMenuItem
		tradeDecode(t, w, &resp)
		if resp.Id != "i1" || resp.RemainingQty == nil || *resp.RemainingQty != 6 || resp.IsSoldOut == nil || !*resp.IsSoldOut {
			t.Errorf("响应异常: %+v", resp)
		}
	})
	t.Run("时段列表传 session_id", func(t *testing.T) {
		var gotSession *string
		svc := &tradeStub{listTimeSlots: func(_ context.Context, _ Actor, _ string, sessionID *string) ([]TimeSlot, error) {
			gotSession = sessionID
			return []TimeSlot{{ID: "t1", Capacity: 3, ReservedQty: 1, Status: SlotStatusActive}}, nil
		}}
		h := NewHandler(svc, tradeOwnerAccess("01MERCHANT"))
		sid := "s1"
		c, w := tradeNewCtx(http.MethodGet, "/v1/merchant/time-slots?session_id=s1", "", tradeOwnerSess)
		h.GetMerchantTimeSlots(c, httpapi.GetMerchantTimeSlotsParams{SessionId: &sid})
		if w.Code != 200 || gotSession == nil || *gotSession != "s1" {
			t.Fatalf("session_id 传参异常: status=%d session=%v", w.Code, gotSession)
		}
		var resp []httpapi.TimeSlot
		tradeDecode(t, w, &resp)
		if len(resp) != 1 || resp[0].BookedCount == nil || *resp[0].BookedCount != 1 {
			t.Errorf("响应异常: %+v", resp)
		}
	})
	t.Run("时段批量更新多形态", func(t *testing.T) {
		var gotPatches []TimeSlotPatch
		svc := &tradeStub{updateTimeSlots: func(_ context.Context, _ Actor, _ string, patches []TimeSlotPatch) ([]TimeSlot, error) {
			gotPatches = patches
			return []TimeSlot{{ID: patches[0].ID, Capacity: 5, Status: SlotStatusActive}}, nil
		}}
		h := NewHandler(svc, tradeOwnerAccess("01MERCHANT"))
		bodies := []string{
			`[{"id":"t1","capacity":5}]`,
			`{"items":[{"id":"t1","capacity":5}]}`,
			`{"slots":[{"id":"t1","capacity":5}]}`,
		}
		for _, body := range bodies {
			gotPatches = nil
			c, w := tradeNewCtx(http.MethodPatch, "/v1/merchant/time-slots", body, tradeOwnerSess)
			h.PatchMerchantTimeSlots(c)
			if w.Code != 200 {
				t.Fatalf("body=%s 状态 = %d body=%s", body, w.Code, w.Body.String())
			}
			if len(gotPatches) != 1 || gotPatches[0].ID != "t1" || gotPatches[0].Capacity == nil || *gotPatches[0].Capacity != 5 {
				t.Fatalf("body=%s patch 解析异常: %+v", body, gotPatches)
			}
		}
		// 非法请求体 400 且不调用服务。
		gotPatches = nil
		c, w := tradeNewCtx(http.MethodPatch, "/v1/merchant/time-slots", `{}`, tradeOwnerSess)
		h.PatchMerchantTimeSlots(c)
		tradeAssertErr(t, w, 400, apperr.CodeValidationFailed, "缺少时段列表")
		if gotPatches != nil {
			t.Errorf("非法请求体不应调用服务")
		}
		// 服务错误透传（如容量小于已预订量）。
		svc2 := &tradeStub{updateTimeSlots: func(context.Context, Actor, string, []TimeSlotPatch) ([]TimeSlot, error) {
			return nil, validationErr("时段容量不能小于已预订数量", map[string]string{"id": "t1", "capacity": "不能小于已预订数量"})
		}}
		h2 := NewHandler(svc2, tradeOwnerAccess("01MERCHANT"))
		c, w = tradeNewCtx(http.MethodPatch, "/v1/merchant/time-slots", `[{"id":"t1","capacity":1}]`, tradeOwnerSess)
		h2.PatchMerchantTimeSlots(c)
		tradeAssertErr(t, w, 400, apperr.CodeValidationFailed, "时段容量不能小于已预订数量")
	})
}

func TestTradePublicHandlers(t *testing.T) {
	t.Run("今日主页无场次返回显式 null", func(t *testing.T) {
		svc := &tradeStub{getMerchantToday: func(_ context.Context, merchantID string) (*MerchantTodayView, error) {
			return &MerchantTodayView{Merchant: MerchantRow{ID: merchantID, CityID: "c1", Name: "TEST_商户"}, Rule: defaultRuleSnapshot()}, nil
		}}
		h := NewHandler(svc, nil)
		c, w := tradeNewCtx(http.MethodGet, "/v1/merchants/m1/today", "", nil)
		h.GetMerchantToday(c, "m1")
		if w.Code != 200 {
			t.Fatalf("状态 = %d body=%s", w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"session":null`) || !strings.Contains(w.Body.String(), `"next_session":null`) {
			t.Errorf("响应应显式输出 null: %s", w.Body.String())
		}
		var resp httpapi.MerchantTodayResponse
		tradeDecode(t, w, &resp)
		if resp.Merchant.Id != "m1" || resp.Session == nil || !resp.Session.IsNull() || resp.NextSession == nil || !resp.NextSession.IsNull() {
			t.Errorf("响应异常: %+v", resp)
		}
	})
	t.Run("今日主页商户不存在 404", func(t *testing.T) {
		svc := &tradeStub{getMerchantToday: func(context.Context, string) (*MerchantTodayView, error) {
			return nil, apperr.NotFound("商户不存在")
		}}
		h := NewHandler(svc, nil)
		c, w := tradeNewCtx(http.MethodGet, "/v1/merchants/nope/today", "", nil)
		h.GetMerchantToday(c, "nope")
		tradeAssertErr(t, w, 404, apperr.CodeNotFound, "商户不存在")
	})
	t.Run("公开场次列表", func(t *testing.T) {
		var gotFrom, gotTo *time.Time
		svc := &tradeStub{listPublicSessions: func(_ context.Context, _ string, from, to *time.Time, _ Page) ([]BusinessSession, int64, error) {
			gotFrom, gotTo = from, to
			return []BusinessSession{{ID: "s1", Status: SessionStatusPublished, Day: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)}}, 1, nil
		}}
		h := NewHandler(svc, nil)
		from := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
		to := time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC)
		c, w := tradeNewCtx(http.MethodGet, "/v1/merchants/m1/sessions", "", nil)
		h.GetPublicMerchantSessions(c, "m1", httpapi.GetPublicMerchantSessionsParams{From: &from, To: &to})
		if w.Code != 200 || gotFrom == nil || !gotFrom.Equal(from) || gotTo == nil || !gotTo.Equal(to) {
			t.Fatalf("from/to 透传异常: status=%d from=%v to=%v", w.Code, gotFrom, gotTo)
		}
		var resp httpapi.PageResponse[httpapi.BusinessSession]
		tradeDecode(t, w, &resp)
		if len(resp.Items) != 1 || resp.Total != 1 {
			t.Errorf("响应异常: %+v", resp)
		}
	})
	t.Run("公开场次详情", func(t *testing.T) {
		svc := &tradeStub{getPublicSession: func(_ context.Context, merchantID, sid string) (*BusinessSessionView, error) {
			return &BusinessSessionView{Session: BusinessSession{ID: sid, MerchantID: merchantID, Status: SessionStatusPublished, Day: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)}}, nil
		}}
		h := NewHandler(svc, nil)
		c, w := tradeNewCtx(http.MethodGet, "/v1/merchants/m1/sessions/s1", "", nil)
		h.GetPublicMerchantSession(c, "m1", "s1")
		if w.Code != 200 {
			t.Fatalf("状态 = %d body=%s", w.Code, w.Body.String())
		}
		var resp httpapi.BusinessSession
		tradeDecode(t, w, &resp)
		if resp.Id != "s1" || resp.MerchantId != "m1" {
			t.Errorf("响应异常: %+v", resp)
		}
	})
	t.Run("非已发布场次 404", func(t *testing.T) {
		svc := &tradeStub{getPublicSession: func(context.Context, string, string) (*BusinessSessionView, error) {
			return nil, apperr.NotFound("场次不存在")
		}}
		h := NewHandler(svc, nil)
		c, w := tradeNewCtx(http.MethodGet, "/v1/merchants/m1/sessions/s1", "", nil)
		h.GetPublicMerchantSession(c, "m1", "s1")
		tradeAssertErr(t, w, 404, apperr.CodeNotFound, "场次不存在")
	})
}

func TestTradeBookingChangeAndRefundHandlers(t *testing.T) {
	t.Run("确认变更无会话 401", func(t *testing.T) {
		h := NewHandler(&tradeStub{}, nil)
		c, w := tradeNewCtx(http.MethodPost, "/v1/bookings/b1/acknowledge-change", "", nil)
		h.PostBookingAcknowledgeChange(c, "b1")
		tradeAssertErr(t, w, 401, apperr.CodeUnauthenticated, "缺少认证令牌")
	})
	t.Run("确认变更成功返回订单", func(t *testing.T) {
		var gotActor Actor
		svc := &tradeStub{acknowledgeChange: func(_ context.Context, actor Actor, bookingID string) (*BookingView, error) {
			gotActor = actor
			return &BookingView{
				Booking: BookingRow{ID: bookingID, UserID: "01CUST", Status: BookingStatusConfirmed},
				Items:   []BookingItemRow{{ID: "bi1", BookingID: bookingID, DishNameSnapshot: "烤鱼", Qty: 1, UnitPriceFen: 5000, AmountFen: 5000}},
			}, nil
		}}
		h := NewHandler(svc, nil)
		c, w := tradeNewCtx(http.MethodPost, "/v1/bookings/b1/acknowledge-change", "", tradeCustomerSes)
		h.PostBookingAcknowledgeChange(c, "b1")
		if w.Code != 200 {
			t.Fatalf("状态 = %d body=%s", w.Code, w.Body.String())
		}
		if gotActor.ID != "01CUST" || gotActor.Role != user.RoleCustomer {
			t.Errorf("actor 异常: %+v", gotActor)
		}
		var resp httpapi.Booking
		tradeDecode(t, w, &resp)
		if resp.Id != "b1" || resp.Items == nil || len(*resp.Items) != 1 {
			t.Errorf("响应异常: %+v", resp)
		}
	})
	t.Run("确认变更非本人 403", func(t *testing.T) {
		svc := &tradeStub{acknowledgeChange: func(context.Context, Actor, string) (*BookingView, error) {
			return nil, apperr.Forbidden("没有操作权限")
		}}
		h := NewHandler(svc, nil)
		c, w := tradeNewCtx(http.MethodPost, "/v1/bookings/b1/acknowledge-change", "", tradeCustomerSes)
		h.PostBookingAcknowledgeChange(c, "b1")
		tradeAssertErr(t, w, 403, apperr.CodeForbidden, "没有操作权限")
	})

	refundOK := func(captured *struct {
		actor   Actor
		in      RefundInput
		isAdmin bool
		access  *RefundAccess
	}) func(context.Context, Actor, string, RefundInput, bool, *RefundAccess) (*RefundBookingView, error) {
		return func(_ context.Context, actor Actor, bookingID string, in RefundInput, isAdmin bool, access *RefundAccess) (*RefundBookingView, error) {
			if captured != nil {
				captured.actor, captured.in, captured.isAdmin, captured.access = actor, in, isAdmin, access
			}
			return &RefundBookingView{
				Booking: BookingRow{ID: bookingID, Status: BookingStatusRefundPending},
				Refund:  RefundRow{ID: "01REFUND", PaymentID: "p1", BookingID: bookingID, AmountFen: 2000, Status: RefundStatusSuccess},
			}, nil
		}
	}

	t.Run("退款无会话 401", func(t *testing.T) {
		h := NewHandler(&tradeStub{}, tradeOwnerAccess("m1"))
		c, w := tradeNewCtx(http.MethodPost, "/v1/bookings/b1/refund", `{}`, nil)
		h.PostBookingRefund(c, "b1", httpapi.PostBookingRefundParams{})
		tradeAssertErr(t, w, 401, apperr.CodeUnauthenticated, "缺少认证令牌")
	})
	t.Run("退款平台管理员", func(t *testing.T) {
		var cap struct {
			actor   Actor
			in      RefundInput
			isAdmin bool
			access  *RefundAccess
		}
		access := &tradeAccessStub{adminErr: func(context.Context, string) error { return nil }}
		svc := &tradeStub{requestBookingRefnd: refundOK(&cap)}
		h := NewHandler(svc, access)
		c, w := tradeNewCtx(http.MethodPost, "/v1/bookings/b1/refund", `{"amount_fen":2000,"reason":"商户取消"}`, tradeAdminSess)
		c.Request.Header.Set("Idempotency-Key", "idem-hdr")
		c.Set("multica.idempotency.key", "idem-hdr")
		h.PostBookingRefund(c, "b1", httpapi.PostBookingRefundParams{})
		if w.Code != 200 {
			t.Fatalf("状态 = %d body=%s", w.Code, w.Body.String())
		}
		if !cap.isAdmin || cap.access != nil || cap.actor.Role != RolePlatformAdmin || cap.actor.ID != "01ADMIN" {
			t.Errorf("管理员上下文异常: %+v", cap)
		}
		if cap.in.AmountFen == nil || *cap.in.AmountFen != 2000 || cap.in.Reason == nil || *cap.in.Reason != "商户取消" || cap.in.IdempotencyKey != "idem-hdr" {
			t.Errorf("输入异常: %+v", cap.in)
		}
		var resp httpapi.RefundBookingResponse
		tradeDecode(t, w, &resp)
		if resp.Refund.Status != httpapi.RefundStatusSucceeded || resp.Refund.AmountFen != 2000 || resp.Booking.Id != "b1" {
			t.Errorf("响应异常: %+v", resp)
		}
	})
	t.Run("退款商户 owner", func(t *testing.T) {
		var cap struct {
			actor   Actor
			in      RefundInput
			isAdmin bool
			access  *RefundAccess
		}
		svc := &tradeStub{requestBookingRefnd: refundOK(&cap)}
		h := NewHandler(svc, tradeOwnerAccess("m1"))
		c, w := tradeNewCtx(http.MethodPost, "/v1/bookings/b1/refund", `{}`, tradeOwnerSess)
		h.PostBookingRefund(c, "b1", httpapi.PostBookingRefundParams{})
		if w.Code != 200 {
			t.Fatalf("状态 = %d body=%s", w.Code, w.Body.String())
		}
		if cap.isAdmin || cap.access == nil || cap.access.MerchantID != "m1" || !cap.access.IsOwner || cap.actor.Role != user.RoleMerchantOwner {
			t.Errorf("owner 上下文异常: %+v", cap)
		}
	})
	t.Run("退款商户 staff", func(t *testing.T) {
		var cap struct {
			actor   Actor
			in      RefundInput
			isAdmin bool
			access  *RefundAccess
		}
		access := &tradeAccessStub{merchant: func(_ context.Context, userID string) (*user.MerchantAccess, error) {
			return &user.MerchantAccess{UserID: userID, MerchantID: "m1", Role: user.RoleMerchantStaff}, nil
		}}
		svc := &tradeStub{requestBookingRefnd: refundOK(&cap)}
		h := NewHandler(svc, access)
		c, w := tradeNewCtx(http.MethodPost, "/v1/bookings/b1/refund", `{}`, tradeOwnerSess)
		h.PostBookingRefund(c, "b1", httpapi.PostBookingRefundParams{})
		if w.Code != 200 {
			t.Fatalf("状态 = %d body=%s", w.Code, w.Body.String())
		}
		if cap.access == nil || cap.access.IsOwner || cap.actor.Role != user.RoleMerchantStaff {
			t.Errorf("staff 上下文异常: %+v", cap)
		}
	})
	t.Run("退款普通顾客 access 为 nil", func(t *testing.T) {
		var cap struct {
			actor   Actor
			in      RefundInput
			isAdmin bool
			access  *RefundAccess
		}
		svc := &tradeStub{requestBookingRefnd: refundOK(&cap)}
		h := NewHandler(svc, &tradeAccessStub{})
		c, w := tradeNewCtx(http.MethodPost, "/v1/bookings/b1/refund", `{}`, tradeCustomerSes)
		h.PostBookingRefund(c, "b1", httpapi.PostBookingRefundParams{})
		if w.Code != 200 {
			t.Fatalf("状态 = %d body=%s", w.Code, w.Body.String())
		}
		if cap.isAdmin || cap.access != nil || cap.actor.ID != "01CUST" || cap.actor.Role != user.RoleCustomer {
			t.Errorf("顾客上下文异常: %+v", cap)
		}
	})
	t.Run("幂等键优先级 header > params > body", func(t *testing.T) {
		cases := []struct {
			name   string
			header string
			params *string
			body   string
			want   string
		}{
			{"header 优先", "hdr-key", strPtr("param-key"), `{"idempotency_key":"body-key"}`, "hdr-key"},
			{"params 优先于 body", "", strPtr(" param-key "), `{"idempotency_key":"body-key"}`, "param-key"},
			{"仅 body", "", nil, `{"idempotency_key":" body-key "}`, "body-key"},
			{"都没有则为空", "", nil, `{}`, ""},
		}
		for _, tc := range cases {
			var cap struct {
				actor   Actor
				in      RefundInput
				isAdmin bool
				access  *RefundAccess
			}
			svc := &tradeStub{requestBookingRefnd: refundOK(&cap)}
			h := NewHandler(svc, &tradeAccessStub{})
			c, w := tradeNewCtx(http.MethodPost, "/v1/bookings/b1/refund", tc.body, tradeCustomerSes)
			if tc.header != "" {
				c.Request.Header.Set("Idempotency-Key", tc.header)
				c.Set("multica.idempotency.key", tc.header)
			}
			h.PostBookingRefund(c, "b1", httpapi.PostBookingRefundParams{IdempotencyKey: tc.params})
			if w.Code != 200 {
				t.Fatalf("%s: 状态 = %d body=%s", tc.name, w.Code, w.Body.String())
			}
			if cap.in.IdempotencyKey != tc.want {
				t.Errorf("%s: 幂等键 = %q，期望 %q", tc.name, cap.in.IdempotencyKey, tc.want)
			}
		}
	})
	t.Run("退款解析管理员时未认证错误透传", func(t *testing.T) {
		access := &tradeAccessStub{adminErr: func(context.Context, string) error { return apperr.Unauthenticated("令牌无效或已过期") }}
		h := NewHandler(&tradeStub{}, access)
		c, w := tradeNewCtx(http.MethodPost, "/v1/bookings/b1/refund", `{}`, tradeCustomerSes)
		h.PostBookingRefund(c, "b1", httpapi.PostBookingRefundParams{})
		tradeAssertErr(t, w, 401, apperr.CodeUnauthenticated, "令牌无效或已过期")
	})
	t.Run("退款解析商户授权未认证错误透传", func(t *testing.T) {
		access := &tradeAccessStub{merchant: func(context.Context, string) (*user.MerchantAccess, error) {
			return nil, apperr.Unauthenticated("令牌无效或已过期")
		}}
		h := NewHandler(&tradeStub{}, access)
		c, w := tradeNewCtx(http.MethodPost, "/v1/bookings/b1/refund", `{}`, tradeCustomerSes)
		h.PostBookingRefund(c, "b1", httpapi.PostBookingRefundParams{})
		tradeAssertErr(t, w, 401, apperr.CodeUnauthenticated, "令牌无效或已过期")
	})
	t.Run("退款权限拒绝 403 透传", func(t *testing.T) {
		svc := &tradeStub{requestBookingRefnd: func(context.Context, Actor, string, RefundInput, bool, *RefundAccess) (*RefundBookingView, error) {
			return nil, apperr.Forbidden("没有操作权限")
		}}
		h := NewHandler(svc, &tradeAccessStub{})
		c, w := tradeNewCtx(http.MethodPost, "/v1/bookings/b1/refund", `{}`, tradeCustomerSes)
		h.PostBookingRefund(c, "b1", httpapi.PostBookingRefundParams{})
		tradeAssertErr(t, w, 403, apperr.CodeForbidden, "没有操作权限")
	})
	t.Run("退款非法金额 400 透传", func(t *testing.T) {
		svc := &tradeStub{requestBookingRefnd: func(context.Context, Actor, string, RefundInput, bool, *RefundAccess) (*RefundBookingView, error) {
			return nil, validationErr("退款金额必须大于 0", map[string]string{"amount_fen": "必须大于 0"})
		}}
		h := NewHandler(svc, &tradeAccessStub{})
		c, w := tradeNewCtx(http.MethodPost, "/v1/bookings/b1/refund", `{"amount_fen":0}`, tradeCustomerSes)
		h.PostBookingRefund(c, "b1", httpapi.PostBookingRefundParams{IdempotencyKey: strPtr("k")})
		tradeAssertErr(t, w, 400, apperr.CodeValidationFailed, "退款金额必须大于 0")
	})
	t.Run("幂等冲突 409 透传", func(t *testing.T) {
		svc := &tradeStub{requestBookingRefnd: func(context.Context, Actor, string, RefundInput, bool, *RefundAccess) (*RefundBookingView, error) {
			return nil, apperr.IdempotencyConflict("幂等键已用于不同请求")
		}}
		h := NewHandler(svc, &tradeAccessStub{})
		c, w := tradeNewCtx(http.MethodPost, "/v1/bookings/b1/refund", `{}`, tradeCustomerSes)
		h.PostBookingRefund(c, "b1", httpapi.PostBookingRefundParams{IdempotencyKey: strPtr("k")})
		tradeAssertErr(t, w, 409, apperr.CodeIdempotencyConflict, "")
	})
	t.Run("退款非法 JSON 400", func(t *testing.T) {
		h := NewHandler(&tradeStub{}, &tradeAccessStub{})
		c, w := tradeNewCtx(http.MethodPost, "/v1/bookings/b1/refund", `{`, tradeCustomerSes)
		h.PostBookingRefund(c, "b1", httpapi.PostBookingRefundParams{})
		tradeAssertErr(t, w, 400, apperr.CodeValidationFailed, "")
	})
}

func TestParseOptionalDay(t *testing.T) {
	v, ok := parseOptionalDay("2026-05-01")
	if !ok || v.Format("2006-01-02") != "2026-05-01" || v.Location() != time.UTC || v.Hour() != 0 {
		t.Fatalf("parseOptionalDay 正常值异常: %v ok=%v", v, ok)
	}
	for _, bad := range []string{"", "  ", "2026/05/01", "2026-13-01", "not-a-date", "2026-05-01T00:00:00Z"} {
		if _, ok := parseOptionalDay(bad); ok {
			t.Errorf("parseOptionalDay(%q) 期望 false", bad)
		}
	}
}

func TestTradeRequestMapping(t *testing.T) {
	// dishInputFromRequest
	st := httpapi.DishUpsertRequestStatus("inactive")
	desc := "desc"
	img := "https://img"
	din := dishInputFromRequest(httpapi.DishUpsertRequest{Name: "n", Description: &desc, ImageUrl: &img, PriceFen: 123, Status: &st})
	if din.Name != "n" || din.Description == nil || *din.Description != desc || din.ImageURL == nil || *din.ImageURL != img || din.PriceFen != 123 || din.Status == nil || *din.Status != "inactive" {
		t.Errorf("dishInputFromRequest 异常: %+v", din)
	}
	if din2 := dishInputFromRequest(httpapi.DishUpsertRequest{Name: "n"}); din2.Status != nil {
		t.Errorf("未提供 status 时应为 nil")
	}
	// sessionInputFromRequest
	day := openapi_types.Date{Time: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)}
	start := time.Date(2026, 5, 1, 11, 0, 0, 0, time.UTC)
	end := time.Date(2026, 5, 1, 15, 0, 0, 0, time.UTC)
	lat, lng := 31.0, 121.0
	title := "t"
	items := []struct {
		DishId   string `json:"dish_id"`
		PriceFen int    `json:"price_fen"`
		TotalQty int    `json:"total_qty"`
	}{{DishId: "d1", PriceFen: 100, TotalQty: 2}}
	slots := []struct {
		Capacity int       `json:"capacity"`
		EndAt    time.Time `json:"end_at"`
		StartAt  time.Time `json:"start_at"`
	}{{Capacity: 3, StartAt: start, EndAt: end}}
	sin := sessionInputFromRequest(httpapi.SessionUpsertRequest{Day: day, Title: &title, StartAt: start, EndAt: end, Lat: &lat, Lng: &lng, Items: &items, Slots: &slots})
	if !sin.HasItems || !sin.HasSlots || len(sin.Items) != 1 || sin.Items[0].DishID != "d1" || len(sin.Slots) != 1 || sin.Slots[0].Capacity != 3 ||
		sin.Day.Format("2006-01-02") != "2026-05-01" || sin.Title == nil || *sin.Title != "t" || sin.Lat == nil || *sin.Lat != 31 || sin.Lng == nil || *sin.Lng != 121 {
		t.Errorf("sessionInputFromRequest 异常: %+v", sin)
	}
	if empty := sessionInputFromRequest(httpapi.SessionUpsertRequest{Day: day, StartAt: start, EndAt: end}); empty.HasItems || empty.HasSlots {
		t.Errorf("未提供 items/slots 时 Has 应为 false")
	}
}
