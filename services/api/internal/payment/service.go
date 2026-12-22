package payment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/clock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/dberr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
	"github.com/imalvingao/DeliciousFood/services/api/internal/trade"
)

// Options 是支付/预订服务配置。
type Options struct {
	AppEnv         string
	Provider       string
	PaymentTimeout time.Duration
	MockSecret     string
	TokenSecret    string
	WeChat         WechatConfig
	WorkerID       string
}

// Access 是当前请求主体的授权信息（由 handler 解析会话与 role_grant 后传入）。
type Access struct {
	UserID          string
	Role            string
	IsAdmin         bool
	MerchantID      string
	IsMerchantOwner bool
	IsMerchantStaff bool
	CanRedeem       bool
	RequestID       string
	IP              string
}

func (a Access) merchantRole() bool { return a.IsMerchantOwner || a.IsMerchantStaff }

func (a Access) event(scopeType, scopeID, action, targetType, targetID string, before, after any) audit.Event {
	actorType := audit.ActorTypeUser
	actorID := a.UserID
	if actorID == "" {
		actorType = audit.ActorTypeSystem
		actorID = "system"
	}
	return audit.Event{
		ActorID:    actorID,
		ActorType:  actorType,
		ActorRole:  a.Role,
		ScopeType:  scopeType,
		ScopeID:    scopeID,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		Before:     before,
		After:      after,
		RequestID:  a.RequestID,
		IP:         a.IP,
	}
}

// RefundSuccessEvent 是退款成功事务内发布的领域事件（供计费等领域在同一事务内联动处理）。
type RefundSuccessEvent struct {
	MerchantID string
	BookingID  string
	SessionID  string
	RefundID   string
	PaymentID  string
	AmountFen  int
	Now        time.Time
}

// RefundSuccessHook 在退款单置为 success 的同一数据库事务内被调用；
// 返回错误将回滚整个退款事务（保证退款与计费调整一致性）。
type RefundSuccessHook func(ctx context.Context, tx *gorm.DB, ev RefundSuccessEvent) error

// Service 是预订/支付/退款/核销/对账领域服务。
type Service struct {
	repo      *Repo
	tradeRepo *trade.Repo
	tradeSvc  trade.Service
	gdb       *gorm.DB
	clk       clock.Clock
	opts      Options
	gateways  map[string]Gateway

	refundSuccessHook RefundSuccessHook
	reviewLoader      BookingReviewLoader
}

// BookingReviewLoader 按订单加载评价（由 social 域实现，组合根注入）。
type BookingReviewLoader interface {
	GetBookingReview(ctx context.Context, bookingID string) (*httpapi.Review, error)
}

// SetRefundSuccessHook 注册退款成功事务内钩子（可选；由组合根注入计费联动）。
func (s *Service) SetRefundSuccessHook(h RefundSuccessHook) {
	s.refundSuccessHook = h
}

// SetBookingReviewLoader 注册订单评价加载器（可选；由组合根注入 social 域实现）。
func (s *Service) SetBookingReviewLoader(l BookingReviewLoader) {
	s.reviewLoader = l
}

// NewService 构造领域服务。
func NewService(repo *Repo, tradeRepo *trade.Repo, tradeSvc trade.Service, gdb *gorm.DB, clk clock.Clock, opts Options) *Service {
	if clk == nil {
		clk = clock.System{}
	}
	if strings.TrimSpace(opts.AppEnv) == "" {
		opts.AppEnv = "development"
	}
	if strings.TrimSpace(opts.Provider) == "" {
		opts.Provider = ProviderMock
	}
	if opts.PaymentTimeout <= 0 {
		opts.PaymentTimeout = 15 * time.Minute
	}
	if opts.MockSecret == "" {
		opts.MockSecret = "mock-secret"
	}
	if opts.TokenSecret == "" {
		opts.TokenSecret = opts.MockSecret
	}
	mock := NewMockGateway(opts.MockSecret, func() time.Time { return clk.Now().UTC() })
	wechat := NewWechatGateway(opts.WeChat, func() time.Time { return clk.Now().UTC() })
	return &Service{
		repo:      repo,
		tradeRepo: tradeRepo,
		tradeSvc:  tradeSvc,
		gdb:       gdb,
		clk:       clk,
		opts:      opts,
		gateways: map[string]Gateway{
			ProviderMock:   mock,
			ProviderWechat: wechat,
		},
	}
}

func (s *Service) now() time.Time { return s.clk.Now().UTC() }

// Gateway 返回指定渠道适配器（未知返回 nil）。
func (s *Service) Gateway(provider string) Gateway {
	return s.gateways[strings.ToLower(strings.TrimSpace(provider))]
}

// GatewayForProvider 返回默认支付渠道适配器。
func (s *Service) GatewayForProvider() Gateway {
	return s.gateways[s.opts.Provider]
}

// Provider 返回默认支付渠道名。
func (s *Service) Provider() string { return s.opts.Provider }

// AppEnv 返回运行环境。
func (s *Service) AppEnv() string { return s.opts.AppEnv }

// ---- 通用辅助 ----

func validationErr(message string, fields map[string]string) *apperr.E {
	e := apperr.Validation(message)
	if len(fields) > 0 {
		list := make([]map[string]string, 0, len(fields))
		for k, v := range fields {
			list = append(list, map[string]string{"field": k, "message": v})
		}
		e = e.WithDetails(map[string]any{"fields": list})
	}
	return e
}

func runeLen(s string) int { return utf8.RuneCountInString(s) }

func strPtr(s string) *string { return &s }

func trimPtr(p *string) *string {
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

type txRetry struct {
	raw    error
	mapped *apperr.E
}

func (r *txRetry) Error() string { return r.raw.Error() }

const writeTxMaxAttempts = 5

func (s *Service) withWriteTx(ctx context.Context, fn func(tx *gorm.DB) error) error {
	var err error
	for attempt := 0; attempt < writeTxMaxAttempts; attempt++ {
		err = db.WithTx(ctx, s.gdb, fn)
		var r *txRetry
		if err == nil || !errors.As(err, &r) {
			return err
		}
	}
	var r *txRetry
	if errors.As(err, &r) {
		return r.mapped
	}
	return err
}

func mapWriteErr(err error, conflictMsg string, retryDuplicate bool) error {
	if err == nil {
		return nil
	}
	mapped := dberr.Map(err, conflictMsg, "")
	if dberr.IsRetryable(err) || (retryDuplicate && dberr.IsDuplicate(err)) {
		return &txRetry{raw: err, mapped: mapped}
	}
	return mapped
}

func mapGatewayErr(err error) *apperr.E {
	if err == nil {
		return nil
	}
	var ae *apperr.E
	if errors.As(err, &ae) {
		return ae
	}
	var ge *GatewayError
	if errors.As(err, &ge) {
		switch ge.Code {
		case ChannelErrorUnauthorized:
			return apperr.DependencyUnavailable("支付渠道未配置").WithDetails(map[string]any{
				"channel_code": ChannelErrorUnauthorized,
				"channel":      ge.Message,
			})
		case ChannelErrorNotImplemented:
			return apperr.NotImplemented("支付渠道尚未接入").WithDetails(map[string]any{
				"channel_code": ChannelErrorNotImplemented,
			})
		default:
			return apperr.DependencyUnavailable("支付渠道处理失败").WithDetails(map[string]any{
				"channel_code": ge.Code,
			})
		}
	}
	return apperr.DependencyUnavailable("支付渠道处理失败")
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// maskPhone 返回脱敏手机号（保留前 3 后 4 位）。
func maskPhone(raw string) string {
	p := strings.TrimSpace(raw)
	if len(p) <= 4 {
		if p == "" {
			return ""
		}
		return "****"
	}
	if len(p) <= 7 {
		return p[:1] + "****" + p[len(p)-1:]
	}
	return p[:3] + "****" + p[len(p)-4:]
}

// ---- 创建预订 ----

// CreateBookingItemInput 是下单菜品项。
type CreateBookingItemInput struct {
	SessionMenuItemID string
	Qty               int
}

// CreateBookingInput 是创建预订输入。
type CreateBookingInput struct {
	SessionID      string
	SlotID         string
	Items          []CreateBookingItemInput
	PartySize      int
	ContactName    string
	ContactPhone   string
	Remark         *string
	IdempotencyKey string
	RequestHash    string
	TrialNoPayment bool
}

// CreateBookingResult 是创建预订结果。
type CreateBookingResult struct {
	Booking Booking
	Items   []BookingItem
	Payment *Payment
	Params  map[string]any
}

// CreateBookingView 是订单聚合视图。
type CreateBookingView struct {
	Booking                       Booking
	Items                         []BookingItem
	Payment                       *Payment
	Refunds                       []Refund
	Redemption                    *Redemption
	Review                        *httpapi.Review
	ChangeAcknowledgementRequired bool
}

// CreateBooking 创建预订（单事务按主键顺序 FOR UPDATE 预占库存/时段）。
func (s *Service) CreateBooking(ctx context.Context, userID string, in CreateBookingInput) (*CreateBookingResult, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, apperr.Unauthenticated("缺少认证令牌")
	}
	fields := map[string]string{}
	in.SessionID = strings.TrimSpace(in.SessionID)
	in.SlotID = strings.TrimSpace(in.SlotID)
	in.ContactName = strings.TrimSpace(in.ContactName)
	in.ContactPhone = strings.TrimSpace(in.ContactPhone)
	if in.SessionID == "" {
		fields["session_id"] = "必填"
	}
	if in.SlotID == "" {
		fields["slot_id"] = "必填"
	}
	if in.PartySize < 1 {
		fields["party_size"] = "必须大于等于 1"
	}
	if in.ContactName == "" {
		fields["contact_name"] = "必填"
	} else if runeLen(in.ContactName) > 64 {
		fields["contact_name"] = "长度不能超过 64 个字符"
	}
	if in.ContactPhone == "" {
		fields["contact_phone"] = "必填"
	} else if runeLen(in.ContactPhone) > 32 {
		fields["contact_phone"] = "长度不能超过 32 个字符"
	}
	remark := trimPtr(in.Remark)
	if remark != nil && runeLen(*remark) > 255 {
		fields["remark"] = "长度不能超过 255 个字符"
	}
	if len(in.Items) == 0 {
		fields["items"] = "至少选择 1 个菜品"
	} else if len(in.Items) > 50 {
		fields["items"] = "菜品项不能超过 50 个"
	}
	for i, it := range in.Items {
		if strings.TrimSpace(it.SessionMenuItemID) == "" {
			fields["items["+strconv.Itoa(i)+"].session_menu_item_id"] = "必填"
		}
		if it.Qty < 1 {
			fields["items["+strconv.Itoa(i)+"].qty"] = "必须大于等于 1"
		}
	}
	key := strings.TrimSpace(in.IdempotencyKey)
	if key == "" {
		key = idgen.New()
	} else if len(key) > 128 {
		fields["idempotency_key"] = "长度不能超过 128 个字符"
	}
	if len(fields) > 0 {
		return nil, validationErr("创建预订参数校验失败", fields)
	}

	// 合并重复菜品项并按 session_menu_item_id 升序排列（加锁顺序固定，避免死锁）。
	merged := map[string]int{}
	order := []string{}
	for _, it := range in.Items {
		id := strings.TrimSpace(it.SessionMenuItemID)
		if _, ok := merged[id]; !ok {
			order = append(order, id)
		}
		merged[id] += it.Qty
	}
	sortStrings(order)

	session, err := s.tradeRepo.GetSessionByID(ctx, in.SessionID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if session == nil {
		return nil, apperr.NotFound("场次不存在")
	}
	now := s.now()
	if session.Status != trade.SessionStatusPublished {
		return nil, apperr.SessionNotOpen("场次未发布或已关闭")
	}
	if !now.Before(session.StartAt) {
		return nil, apperr.SessionNotOpen("场次已开席，无法预订")
	}
	merchant, err := s.tradeRepo.GetMerchantRow(ctx, session.MerchantID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if merchant == nil || merchant.Status != "active" {
		return nil, apperr.NotFound("商户不存在或不可用")
	}

	reqHash := strings.TrimSpace(in.RequestHash)
	if reqHash == "" {
		reqHash = s.computeCreateRequestHash(in)
	}

	// 幂等：相同 (merchant_id, idempotency_key) 且请求体一致时返回首次结果。
	if existing, err := s.repo.GetBookingByMerchantAndKey(ctx, session.MerchantID, key); err != nil {
		return nil, dberr.Map(err, "", "")
	} else if existing != nil {
		return s.replayCreateBooking(ctx, existing, userID, reqHash)
	}

	slot, err := s.tradeRepo.GetTimeSlotByID(ctx, in.SlotID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if slot == nil || slot.SessionID != session.ID || slot.MerchantID != session.MerchantID {
		return nil, apperr.NotFound("时段不存在")
	}
	menuItems, err := s.tradeRepo.ListSessionMenuItems(ctx, []string{session.ID})
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	menuMap := make(map[string]trade.SessionMenuItem, len(menuItems))
	for _, it := range menuItems {
		menuMap[it.ID] = it
	}
	type plannedItem struct {
		Menu     trade.SessionMenuItem
		Qty      int
		Subtotal int
	}
	planned := make([]plannedItem, 0, len(order))
	totalFen := 0
	fields = map[string]string{}
	for _, id := range order {
		mi, ok := menuMap[id]
		if !ok {
			fields["items"] = "包含不属于该场次的菜品"
			continue
		}
		qty := merged[id]
		sub := mi.PriceFen * qty
		totalFen += sub
		planned = append(planned, plannedItem{Menu: mi, Qty: qty, Subtotal: sub})
	}
	if len(fields) > 0 {
		return nil, validationErr("创建预订参数校验失败", fields)
	}

	ruleRaw := string(session.RuleSnapshotJSON)
	rule, _ := ParseRuleSnapshot(ruleRaw)
	ruleJSON, _ := json.Marshal(rule)
	locJSON, _ := json.Marshal(map[string]any{
		"address":    session.Address,
		"lat":        session.Lat,
		"lng":        session.Lng,
		"title":      session.Title,
		"session_id": session.ID,
	})
	depositFen := 0
	if !in.TrialNoPayment {
		depositFen = ComputeDepositFen(totalFen, rule.DepositRatioBp)
	}
	needsPayment := !in.TrialNoPayment && depositFen > 0

	bookingID := idgen.NewAt(now, nil)
	bookingNo := "BK" + bookingID
	booking := &Booking{
		ID:                     bookingID,
		BookingNo:              bookingNo,
		MerchantID:             session.MerchantID,
		CityID:                 session.CityID,
		UserID:                 userID,
		SessionID:              session.ID,
		SlotID:                 strPtr(slot.ID),
		Status:                 BookingStatusPendingPayment,
		PartySize:              in.PartySize,
		ContactName:            strPtr(in.ContactName),
		ContactPhoneMasked:     strPtr(maskPhone(in.ContactPhone)),
		Remark:                 remark,
		DepositFen:             depositFen,
		TotalAmountFen:         totalFen,
		RefundedAmountFen:      0,
		RuleSnapshotJSON:       strPtr(string(ruleJSON)),
		LocationSnapshotJSON:   strPtr(string(locJSON)),
		SessionStartAtSnapshot: &session.StartAt,
		IdempotencyKey:         key,
		RequestHash:            strPtr(reqHash),
		ExpiresAt:              nil,
		CreatedAt:              now,
		UpdatedAt:              now,
	}
	if needsPayment {
		exp := now.Add(s.opts.PaymentTimeout)
		booking.ExpiresAt = &exp
	} else {
		booking.Status = BookingStatusConfirmed
		booking.ConfirmedAt = &now
	}

	var payment *Payment
	var params map[string]any
	err = s.withWriteTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		// 行锁顺序：session_menu_item（主键升序）→ time_slot。
		for _, p := range planned {
			if _, err := s.tradeSvc.AdjustSessionMenuItemSoldQty(txCtx, p.Menu.ID, p.Qty); err != nil {
				return err
			}
		}
		if _, err := s.tradeSvc.ReserveTimeSlot(txCtx, slot.ID, 1); err != nil {
			return err
		}
		if err := s.repo.CreateBooking(txCtx, booking); err != nil {
			return mapWriteErr(err, "订单已存在", false)
		}
		for _, p := range planned {
			it := &BookingItem{
				ID:                idgen.NewAt(now, nil),
				BookingID:         booking.ID,
				SessionMenuItemID: p.Menu.ID,
				DishID:            p.Menu.DishID,
				DishNameSnapshot:  p.Menu.NameSnapshot,
				Qty:               p.Qty,
				UnitPriceFen:      p.Menu.PriceFen,
				PriceFen:          p.Menu.PriceFen,
				AmountFen:         p.Subtotal,
				CreatedAt:         now,
				UpdatedAt:         now,
			}
			if err := s.repo.CreateBookingItem(txCtx, it); err != nil {
				return mapWriteErr(err, "订单明细已存在", false)
			}
		}
		if needsPayment {
			gw := s.GatewayForProvider()
			if gw == nil {
				return apperr.DependencyUnavailable("支付渠道未配置").WithDetails(map[string]any{
					"channel_code": ChannelErrorUnauthorized,
				})
			}
			paymentID := idgen.NewAt(now, nil)
			gwRes, err := gw.CreatePayment(txCtx, CreatePaymentRequest{
				PaymentID:      paymentID,
				BookingID:      booking.ID,
				BookingNo:      booking.BookingNo,
				MerchantID:     booking.MerchantID,
				Provider:       gw.Name(),
				AmountFen:      depositFen,
				Subject:        "预订订金 " + booking.BookingNo,
				IdempotencyKey: "payment:" + booking.ID,
			})
			if err != nil {
				return mapGatewayErr(err)
			}
			paramsJSON, _ := json.Marshal(gwRes.Params)
			payment = &Payment{
				ID:          paymentID,
				BookingID:   booking.ID,
				MerchantID:  booking.MerchantID,
				Provider:    gw.Name(),
				AmountFen:   depositFen,
				Status:      PaymentStatusPending,
				ExternalRef: strPtr(gwRes.ExternalRef),
				PendingKey:  strPtr(booking.ID),
				ParamsJSON:  strPtr(string(paramsJSON)),
				CreatedAt:   now,
				UpdatedAt:   now,
			}
			if err := s.repo.CreatePayment(txCtx, payment); err != nil {
				return mapWriteErr(err, "支付单已存在", true)
			}
			params = gwRes.Params
			if gw.Name() == ProviderMock {
				payload, _ := json.Marshal(map[string]any{
					"payment_id":   payment.ID,
					"booking_id":   booking.ID,
					"external_ref": gwRes.ExternalRef,
					"provider":     ProviderMock,
				})
				task := &OutboxTask{
					ID:             idgen.NewAt(now, nil),
					TaskType:       TaskMockPaymentCallback,
					AggregateType:  "payment",
					AggregateID:    payment.ID,
					PayloadJSON:    strPtr(string(payload)),
					IdempotencyKey: "mock_payment_callback:" + payment.ID,
					Status:         OutboxStatusPending,
					Attempts:       0,
					MaxAttempts:    5,
					NextRunAt:      &now,
					CreatedAt:      now,
					UpdatedAt:      now,
				}
				if err := s.repo.EnqueueOutbox(txCtx, task); err != nil {
					return dberr.Map(err, "", "")
				}
			}
		}
		// 持久化幂等记录（同 scope+key 冲突忽略；booking 的 (merchant_id,idempotency_key) 为权威幂等约束）。
		if recHash := reqHash; recHash != "" {
			exp := now.Add(24 * time.Hour)
			rec := &IdempotencyRecord{
				ID:             idgen.NewAt(now, nil),
				Scope:          "POST /v1/bookings:" + userID + ":" + session.MerchantID,
				IdempotencyKey: key,
				RequestHash:    recHash,
				ExpiresAt:      &exp,
				CreatedAt:      now,
				UpdatedAt:      now,
			}
			if err := s.repo.InsertIdempotencyRecord(txCtx, rec); err != nil {
				return dberr.Map(err, "", "")
			}
		}
		return nil
	})
	if err != nil {
		// 并发同 key：唯一约束冲突后按幂等语义返回首次结果或 409。
		if ae := apperr.From(err); ae != nil && ae.Code == apperr.CodeConflict {
			if existing, gerr := s.repo.GetBookingByMerchantAndKey(ctx, session.MerchantID, key); gerr == nil && existing != nil {
				return s.replayCreateBooking(ctx, existing, userID, reqHash)
			}
			return nil, apperr.IdempotencyConflict("")
		}
		return nil, err
	}
	items, err := s.repo.ListBookingItems(ctx, booking.ID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	return &CreateBookingResult{Booking: *booking, Items: items, Payment: payment, Params: params}, nil
}

func (s *Service) computeCreateRequestHash(in CreateBookingInput) string {
	type item struct {
		ID  string `json:"session_menu_item_id"`
		Qty int    `json:"qty"`
	}
	items := make([]item, 0, len(in.Items))
	for _, it := range in.Items {
		items = append(items, item{ID: strings.TrimSpace(it.SessionMenuItemID), Qty: it.Qty})
	}
	payload := map[string]any{
		"session_id":    strings.TrimSpace(in.SessionID),
		"slot_id":       strings.TrimSpace(in.SlotID),
		"items":         items,
		"party_size":    in.PartySize,
		"contact_name":  strings.TrimSpace(in.ContactName),
		"contact_phone": strings.TrimSpace(in.ContactPhone),
		"remark":        trimPtr(in.Remark),
	}
	b, _ := json.Marshal(payload)
	return sha256Hex(string(b))
}

func (s *Service) replayCreateBooking(ctx context.Context, b *Booking, userID, reqHash string) (*CreateBookingResult, error) {
	if b.UserID != userID {
		return nil, apperr.IdempotencyConflict("")
	}
	if b.RequestHash == nil || *b.RequestHash != reqHash {
		return nil, apperr.IdempotencyConflict("")
	}
	items, err := s.repo.ListBookingItems(ctx, b.ID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	pay, err := s.repo.GetLatestPaymentByBooking(ctx, b.ID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	var params map[string]any
	if pay != nil && pay.ParamsJSON != nil && *pay.ParamsJSON != "" {
		_ = json.Unmarshal([]byte(*pay.ParamsJSON), &params)
	}
	return &CreateBookingResult{Booking: *b, Items: items, Payment: pay, Params: params}, nil
}

// ---- 订单查询 ----

// GetBookingView 查询订单聚合视图（已做权限校验）。
func (s *Service) GetBookingView(ctx context.Context, access Access, bookingID string) (*CreateBookingView, error) {
	b, err := s.repo.GetBookingByID(ctx, bookingID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if b == nil {
		return nil, apperr.NotFound("订单不存在")
	}
	if !canViewBooking(access, b) {
		return nil, apperr.Forbidden("没有操作权限")
	}
	view, err := s.buildBookingView(ctx, b)
	if err != nil {
		return nil, err
	}
	if s.reviewLoader != nil {
		review, err := s.reviewLoader.GetBookingReview(ctx, b.ID)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		view.Review = review
	}
	return view, nil
}

func canViewBooking(access Access, b *Booking) bool {
	if access.IsAdmin || (access.UserID != "" && access.UserID == b.UserID) {
		return true
	}
	return access.MerchantID != "" && access.MerchantID == b.MerchantID && access.merchantRole()
}

func (s *Service) buildBookingView(ctx context.Context, b *Booking) (*CreateBookingView, error) {
	items, err := s.repo.ListBookingItems(ctx, b.ID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	pay, err := s.repo.GetLatestPaymentByBooking(ctx, b.ID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	refunds, err := s.repo.ListRefundsByBooking(ctx, b.ID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	redemption, err := s.repo.GetRedemptionByBooking(ctx, b.ID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	ackRequired := false
	if b.PendingChangeNoticeJSON != nil {
		v := strings.TrimSpace(*b.PendingChangeNoticeJSON)
		if v != "" && v != "null" && v != "{}" {
			ackRequired = true
		}
	}
	return &CreateBookingView{
		Booking:                       *b,
		Items:                         items,
		Payment:                       pay,
		Refunds:                       refunds,
		Redemption:                    redemption,
		ChangeAcknowledgementRequired: ackRequired,
	}, nil
}

// ListCustomerBookings 顾客本人订单列表。
func (s *Service) ListCustomerBookings(ctx context.Context, userID string, status *string, from, to *time.Time, offset, limit int) ([]Booking, int64, error) {
	uid := userID
	rows, total, err := s.repo.ListBookings(ctx, BookingFilter{
		UserID: &uid, Status: status, From: from, To: to,
	}, offset, limit)
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// ListMerchantOrders 商户订单列表。
func (s *Service) ListMerchantOrders(ctx context.Context, access Access, sessionID, status, slotID *string, offset, limit int) ([]Booking, int64, error) {
	if access.MerchantID == "" || !access.merchantRole() {
		return nil, 0, apperr.Forbidden("没有操作权限")
	}
	mid := access.MerchantID
	rows, total, err := s.repo.ListBookings(ctx, BookingFilter{
		MerchantID: &mid, SessionID: sessionID, Status: status, SlotID: slotID,
	}, offset, limit)
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// ListAdminBookings 平台订单列表。
func (s *Service) ListAdminBookings(ctx context.Context, merchantID, status *string, offset, limit int) ([]Booking, int64, error) {
	rows, total, err := s.repo.ListBookings(ctx, BookingFilter{
		MerchantID: merchantID, Status: status,
	}, offset, limit)
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// BookingItems 查询订单明细（供 handler 组装列表视图）。
func (s *Service) BookingItems(ctx context.Context, bookingID string) ([]BookingItem, error) {
	items, err := s.repo.ListBookingItems(ctx, bookingID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	return items, nil
}

// BookingPayment 查询订单最新支付单（供 handler 组装列表视图）。
func (s *Service) BookingPayment(ctx context.Context, bookingID string) (*Payment, error) {
	p, err := s.repo.GetLatestPaymentByBooking(ctx, bookingID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	return p, nil
}

// ---- 取消订单 ----

// CancelResult 是取消订单结果。
type CancelResult struct {
	Booking CreateBookingView
	Refund  *Refund
}

// CancelBooking 取消订单：按规则快照判断是否退还订金，释放库存/时段，退款经 outbox 异步执行。
func (s *Service) CancelBooking(ctx context.Context, access Access, bookingID, reason string) (*CancelResult, error) {
	reason = strings.TrimSpace(reason)
	if runeLen(reason) > 255 {
		return nil, validationErr("取消原因长度不能超过 255 个字符", map[string]string{"reason": "长度超出限制"})
	}
	var result *CancelResult
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		b, err := s.repo.LockBookingByID(txCtx, bookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if b == nil {
			return apperr.NotFound("订单不存在")
		}
		merchantCancel := access.IsAdmin || (access.MerchantID != "" && access.MerchantID == b.MerchantID && access.IsMerchantOwner)
		customerCancel := access.UserID != "" && access.UserID == b.UserID
		if !merchantCancel && !customerCancel {
			return apperr.Forbidden("没有操作权限")
		}
		switch b.Status {
		case BookingStatusPendingPayment, BookingStatusPaid, BookingStatusConfirmed:
		default:
			return apperr.InvalidStateTransition(b.Status, BookingStatusCancelled, "")
		}
		now := s.now()
		// 幂等释放库存与时段（与下单相同的加锁顺序：菜单项主键升序 → 时段）。
		if err := s.tradeSvc.ReleaseBookingInventory(txCtx, b.ID); err != nil {
			return err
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
		previousStatus := b.Status
		var refund *Refund
		refundAmount := 0
		if pay != nil && (pay.Status == PaymentStatusPaid || pay.Status == PaymentStatusPartiallyRefunded) {
			activeRefunded, err := s.repo.SumActiveRefundFen(txCtx, b.ID)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			remaining := pay.AmountFen - activeRefunded
			if remaining < 0 {
				remaining = 0
			}
			eligible := merchantCancel
			if !merchantCancel {
				eligible = s.customerCancelRefundEligible(b, now)
			}
			if eligible && remaining > 0 {
				refundAmount = remaining
			}
		}
		if previousStatus == BookingStatusPendingPayment {
			if pay != nil && pay.Status == PaymentStatusPending {
				if err := s.repo.UpdatePaymentFields(txCtx, pay.ID, map[string]any{
					"status": PaymentStatusExpired, "pending_key": nil, "updated_at": now,
				}); err != nil {
					return dberr.Map(err, "", "")
				}
			}
		}
		updates := map[string]any{
			"cancelled_at": now,
			"updated_at":   now,
		}
		if reason != "" {
			updates["cancel_reason"] = reason
		}
		if refundAmount > 0 && pay != nil {
			key := "cancel:" + b.ID
			if existing, err := s.repo.GetRefundByMerchantAndKey(txCtx, b.MerchantID, key); err != nil {
				return dberr.Map(err, "", "")
			} else if existing != nil {
				key = "cancel:" + b.ID + ":" + idgen.NewAt(now, nil)
			}
			var reasonPtr *string
			if reason != "" {
				reasonPtr = strPtr(reason)
			} else {
				reasonPtr = strPtr("订单取消")
			}
			var approvedBy *string
			if merchantCancel {
				approvedBy = strPtr("system")
			}
			reqBy := access.UserID
			if reqBy == "" {
				reqBy = "system"
			}
			refund = &Refund{
				ID:             idgen.NewAt(now, nil),
				PaymentID:      pay.ID,
				BookingID:      b.ID,
				MerchantID:     b.MerchantID,
				Provider:       pay.Provider,
				RefundNo:       "RF" + idgen.NewAt(now, nil),
				AmountFen:      refundAmount,
				Reason:         reasonPtr,
				Status:         RefundStatusPending,
				RequestedBy:    reqBy,
				ApprovedBy:     approvedBy,
				IdempotencyKey: key,
				RequestedAt:    &now,
				CreatedAt:      now,
				UpdatedAt:      now,
			}
			if err := s.repo.CreateRefund(txCtx, refund); err != nil {
				return mapWriteErr(err, "退款记录已存在", true)
			}
			updates["status"] = BookingStatusRefundPending
			updates["refund_from_status"] = previousStatus
			if err := s.enqueueRefundExecute(txCtx, refund, now); err != nil {
				return err
			}
		} else {
			updates["status"] = BookingStatusCancelled
		}
		if err := s.repo.UpdateBookingFields(txCtx, b.ID, updates); err != nil {
			return dberr.Map(err, "", "")
		}
		after := map[string]any{"status": updates["status"], "reason": reason, "refund_amount_fen": refundAmount}
		if refund != nil {
			after["refund_id"] = refund.ID
		}
		if err := audit.Record(txCtx, tx, access.event("merchant", b.MerchantID, "booking.cancel", "booking", b.ID,
			map[string]any{"status": previousStatus}, after)); err != nil {
			return err
		}
		updated, err := s.repo.GetBookingByID(txCtx, b.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if updated == nil {
			updated = b
			updated.Status = updates["status"].(string)
		}
		view, err := s.buildBookingView(txCtx, updated)
		if err != nil {
			return err
		}
		result = &CancelResult{Booking: *view, Refund: refund}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// customerCancelRefundEligible 按订单规则快照判断顾客取消是否可退订金：
// 开席前且未超过可选截止线（cancel_cutoff_hours=0 表示不设截止）可退；开席后/超过截止不退。
func (s *Service) customerCancelRefundEligible(b *Booking, now time.Time) bool {
	rule, _ := ParseRuleSnapshot(derefStr(b.RuleSnapshotJSON))
	if b.SessionStartAtSnapshot == nil {
		return true
	}
	start := *b.SessionStartAtSnapshot
	if !now.Before(start) {
		return false
	}
	if rule.CancelCutoffHours > 0 {
		deadline := start.Add(-time.Duration(rule.CancelCutoffHours) * time.Hour)
		if now.After(deadline) {
			return false
		}
	}
	return true
}

func (s *Service) enqueueRefundExecute(ctx context.Context, refund *Refund, now time.Time) error {
	payload, _ := json.Marshal(map[string]any{
		"refund_id":  refund.ID,
		"booking_id": refund.BookingID,
		"payment_id": refund.PaymentID,
		"amount_fen": refund.AmountFen,
	})
	task := &OutboxTask{
		ID:             idgen.NewAt(now, nil),
		TaskType:       TaskRefundExecute,
		AggregateType:  "refund",
		AggregateID:    refund.ID,
		PayloadJSON:    strPtr(string(payload)),
		IdempotencyKey: "refund.execute:" + refund.ID,
		Status:         OutboxStatusPending,
		Attempts:       0,
		MaxAttempts:    5,
		NextRunAt:      &now,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.repo.EnqueueOutbox(ctx, task); err != nil {
		return dberr.Map(err, "", "")
	}
	return nil
}

// ConfirmMerchantOrder 商户确认订单（paid → confirmed，可选）。
func (s *Service) ConfirmMerchantOrder(ctx context.Context, access Access, bookingID string) (*CreateBookingView, error) {
	if access.MerchantID == "" || !access.merchantRole() {
		return nil, apperr.Forbidden("没有操作权限")
	}
	var view *CreateBookingView
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		b, err := s.repo.LockBookingByID(txCtx, bookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if b == nil || b.MerchantID != access.MerchantID {
			return apperr.NotFound("订单不存在")
		}
		if b.Status != BookingStatusPaid {
			return apperr.InvalidStateTransition(b.Status, BookingStatusConfirmed, "")
		}
		now := s.now()
		if err := s.repo.UpdateBookingFields(txCtx, b.ID, map[string]any{
			"status": BookingStatusConfirmed, "confirmed_at": now, "updated_at": now,
		}); err != nil {
			return dberr.Map(err, "", "")
		}
		if err := audit.Record(txCtx, tx, access.event("merchant", b.MerchantID, "booking.confirm", "booking", b.ID,
			map[string]any{"status": b.Status}, map[string]any{"status": BookingStatusConfirmed})); err != nil {
			return err
		}
		updated, err := s.repo.GetBookingByID(txCtx, b.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		view, err = s.buildBookingView(txCtx, updated)
		return err
	})
	if err != nil {
		return nil, err
	}
	return view, nil
}

// ---- 小工具 ----

func sortStrings(a []string) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

// hashRedeemCode 返回核销码/凭证的 SHA-256 摘要。
func hashRedeemCode(code string) string { return sha256Hex(code) }

type clockFunc func() time.Time

// Now 兼容 clock.Clock 接口（测试注入）。
func (f clockFunc) Now() time.Time { return f().UTC() }
